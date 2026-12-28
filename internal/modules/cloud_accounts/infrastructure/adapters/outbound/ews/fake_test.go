package ews

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5" //nolint:gosec // NTLMv2 is defined with HMAC-MD5; this is the protocol, not a choice of ours
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"

	"golang.org/x/crypto/md4" //nolint:staticcheck // test-only NTLM server: MD4 is the NT hash the protocol defines
)

const (
	fakeDomain    = "CONTOSO"
	fakeUser      = "ana"
	fakePassword  = "correct horse battery"
	ntlmSignature = "NTLMSSP\x00"
)

// capturedRequest is one request a fake server received after authentication.
type capturedRequest struct {
	Body          []byte
	Authorization string
}

// recorder keeps the requests a fake server received; the server goroutines and the test share it.
type recorder struct {
	mu   sync.Mutex
	reqs []capturedRequest
}

func (r *recorder) add(req capturedRequest) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, req)
}

func (r *recorder) all() []capturedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]capturedRequest(nil), r.reqs...)
}

// xmlNode is a generic view of a parsed document, so tests assert on the XML the adapter sent, not on its Go types.
type xmlNode struct {
	Name     xml.Name
	Attr     map[string]string
	Text     string
	Children []*xmlNode
}

func parseXMLDoc(data []byte) (*xmlNode, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	root := &xmlNode{}
	stack := []*xmlNode{root}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("not well-formed XML: %w", err)
		}
		top := stack[len(stack)-1]
		switch v := tok.(type) {
		case xml.StartElement:
			node := &xmlNode{Name: v.Name, Attr: map[string]string{}}
			for _, a := range v.Attr {
				node.Attr[a.Name.Local] = a.Value
			}
			top.Children = append(top.Children, node)
			stack = append(stack, node)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			top.Text += string(v)
		}
	}
	return root, nil
}

func mustParse(t *testing.T, data []byte) *xmlNode {
	t.Helper()
	doc, err := parseXMLDoc(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	return doc
}

// find returns the first element with the local name, depth first, or nil.
// findAll returns every node of the subtree whose local name is local, in document order.
func (n *xmlNode) findAll(local string) []*xmlNode {
	if n == nil {
		return nil
	}
	var out []*xmlNode
	if n.Name.Local == local {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, c.findAll(local)...)
	}
	return out
}

func (n *xmlNode) find(local string) *xmlNode {
	if n == nil {
		return nil
	}
	if n.Name.Local == local {
		return n
	}
	for _, c := range n.Children {
		if found := c.find(local); found != nil {
			return found
		}
	}
	return nil
}

// ntlmType2 builds the server challenge: the target name and an empty target info list.
func ntlmType2(challenge [8]byte) []byte {
	name := utf16le(fakeDomain)
	msg := type2Msg{
		Type:       2,
		TargetName: varFields{Len: uint16(len(name)), MaxLen: uint16(len(name)), Offset: 48},
		Flags:      0x00880205,
		Challenge:  challenge,
		TargetInfo: varFields{Len: 4, MaxLen: 4, Offset: uint32(48 + len(name))},
	}
	copy(msg.Signature[:], ntlmSignature)
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.LittleEndian, msg); err != nil {
		panic(err) // fixed-size struct; cannot fail
	}
	buf.Write(name)
	buf.Write([]byte{0, 0, 0, 0}) // MsvAvEOL
	return buf.Bytes()
}

type type2Msg struct {
	Signature  [8]byte
	Type       uint32
	TargetName varFields
	Flags      uint32
	Challenge  [8]byte
	Reserved   [8]byte
	TargetInfo varFields
}

type type3Msg struct {
	Signature   [8]byte
	Type        uint32
	LM          varFields
	NT          varFields
	Domain      varFields
	User        varFields
	Workstation varFields
	SessionKey  varFields
	Flags       uint32
}

type varFields struct {
	Len    uint16
	MaxLen uint16
	Offset uint32
}

func utf16le(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

func decodeUTF16LE(b []byte) string {
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		units = append(units, binary.LittleEndian.Uint16(b[i:]))
	}
	return string(utf16.Decode(units))
}

func field(raw []byte, vf varFields) ([]byte, bool) {
	start, end := int(vf.Offset), int(vf.Offset)+int(vf.Len)
	if start > end || end > len(raw) {
		return nil, false
	}
	return raw[start:end], true
}

// verifyType3 checks the NTLMv2 proof of an authenticate message against the known password and challenge.
func verifyType3(raw []byte, challenge [8]byte) bool {
	var msg type3Msg
	if err := binary.Read(bytes.NewReader(raw), binary.LittleEndian, &msg); err != nil {
		return false
	}
	if string(msg.Signature[:]) != ntlmSignature || msg.Type != 3 {
		return false
	}
	userRaw, ok1 := field(raw, msg.User)
	domainRaw, ok2 := field(raw, msg.Domain)
	ntRaw, ok3 := field(raw, msg.NT)
	if !ok1 || !ok2 || !ok3 || len(ntRaw) <= 16 {
		return false
	}
	user, domain := decodeUTF16LE(userRaw), decodeUTF16LE(domainRaw)
	if user != fakeUser || domain != fakeDomain {
		return false
	}
	hash := md4.New()
	hash.Write(utf16le(fakePassword))
	ntowf := hmacMD5(hash.Sum(nil), utf16le(strings.ToUpper(user)+domain))
	want := hmacMD5(ntowf, append(challenge[:], ntRaw[16:]...))
	return hmac.Equal(want, ntRaw[:16])
}

func hmacMD5(key []byte, data []byte) []byte {
	mac := hmac.New(md5.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

// ntlmServer plays the server side of NTLMv2 over HTTP. Its authentication belongs to the connection, as in IIS,
// so a client must keep one connection to reuse one handshake.
type ntlmServer struct {
	next       http.Handler
	mu         sync.Mutex
	pending    map[string][8]byte
	authed     map[string]bool
	remotes    map[string]bool
	handshakes int
}

func newNTLMServer(next http.Handler) *ntlmServer {
	return &ntlmServer{
		next:    next,
		pending: map[string][8]byte{},
		authed:  map[string]bool{},
		remotes: map[string]bool{},
	}
}

func (s *ntlmServer) counts() (handshakes int, connections int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handshakes, len(s.remotes)
}

func (s *ntlmServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.remotes[r.RemoteAddr] = true
	connAuthed := s.authed[r.RemoteAddr]
	s.mu.Unlock()

	auth := r.Header.Get("Authorization")
	if auth == "" && connAuthed {
		s.next.ServeHTTP(w, r)
		return
	}
	raw, ok := decodeNTLM(auth)
	if !ok {
		deny(w, r, "NTLM")
		return
	}
	switch binary.LittleEndian.Uint32(raw[8:12]) {
	case 1:
		var challenge [8]byte
		copy(challenge[:], "srv-chal")
		s.mu.Lock()
		s.pending[r.RemoteAddr] = challenge
		s.mu.Unlock()
		drain(r)
		w.Header().Set("WWW-Authenticate", "NTLM "+base64.StdEncoding.EncodeToString(ntlmType2(challenge)))
		unauthorized(w)
	case 3:
		s.mu.Lock()
		challenge, issued := s.pending[r.RemoteAddr]
		delete(s.pending, r.RemoteAddr)
		s.mu.Unlock()
		if !issued || !verifyType3(raw, challenge) {
			deny(w, r, "NTLM")
			return
		}
		s.mu.Lock()
		s.authed[r.RemoteAddr] = true
		s.handshakes++
		s.mu.Unlock()
		s.next.ServeHTTP(w, r)
	default:
		deny(w, r, "NTLM")
	}
}

func decodeNTLM(auth string) ([]byte, bool) {
	if !strings.HasPrefix(auth, "NTLM ") {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "NTLM "))
	if err != nil || len(raw) < 12 || string(raw[:8]) != ntlmSignature {
		return nil, false
	}
	return raw, true
}

// basicAuth accepts only the fixed Basic credentials of the tests and challenges every other request.
func basicAuth(next http.Handler) http.Handler {
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(fakeUser+":"+fakePassword))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == want {
			next.ServeHTTP(w, r)
			return
		}
		drain(r)
		w.Header().Set("WWW-Authenticate", `Basic realm="ews"`)
		unauthorized(w)
	})
}

// deny answers 401 with a body, so the client has to drain it before it reuses the connection.
func deny(w http.ResponseWriter, r *http.Request, scheme string) {
	drain(r)
	w.Header().Set("WWW-Authenticate", scheme)
	unauthorized(w)
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, "<html><body>Unauthorized page with some text to make the body non-empty</body></html>")
}

func drain(r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
}

// responder answers one EWS request with a status and a body.
type responder func(doc *xmlNode) (int, string)

// ewsFixture is an HTTPS EWS endpoint and the requests that reached its handler.
type ewsFixture struct {
	srv *httptest.Server
	rec *recorder
}

// newEWS starts an HTTPS EWS endpoint. wrap, when set, guards it (for example with NTLM or Basic).
// The recorder sees only the requests that reach the EWS handler.
func newEWS(t *testing.T, respond responder, wrap func(http.Handler) http.Handler) ewsFixture {
	t.Helper()
	rec := &recorder{}
	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read failed", http.StatusBadRequest)
			return
		}
		rec.add(capturedRequest{Body: body, Authorization: r.Header.Get("Authorization")})
		doc, err := parseXMLDoc(body)
		if err != nil {
			http.Error(w, "bad xml", http.StatusBadRequest)
			return
		}
		status, out := respond(doc)
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, out)
	})
	if wrap != nil {
		handler = wrap(handler)
	}
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	return ewsFixture{srv: srv, rec: rec}
}

func (f ewsFixture) endpoint() string {
	return f.srv.URL + "/EWS/Exchange.asmx"
}

// passwordClient copies the test server client (never mutating the shared one) and authenticates it.
func passwordClient(srv *httptest.Server, username string, password string) *http.Client {
	c := *srv.Client()
	c.Transport = NewPasswordTransport(srv.Client().Transport, username, password)
	return &c
}

const (
	soapOpen  = `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" xmlns:m="http://schemas.microsoft.com/exchange/services/2006/messages" xmlns:t="http://schemas.microsoft.com/exchange/services/2006/types"><s:Body>`
	soapClose = `</s:Body></s:Envelope>`
)

func envelope(body string) string {
	return soapOpen + body + soapClose
}

func findResponse(items string) string {
	return envelope(`<m:FindItemResponse><m:ResponseMessages><m:FindItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:RootFolder><t:Items>` + items + `</t:Items></m:RootFolder></m:FindItemResponseMessage></m:ResponseMessages></m:FindItemResponse>`)
}

// messageXML is a message as FindItem answers it: the summary fields, never the recipients.
func messageXML(id, subject, from, received string) string {
	return itemXML("Message", id, subject, from, received)
}

// itemXML is an item of the given kind (Message, MeetingRequest, ...) as FindItem answers it.
func itemXML(kind, id, subject, from, received string) string {
	return `<t:` + kind + `><t:ItemId Id="` + id + `" ChangeKey="1"/><t:Subject>` + subject +
		`</t:Subject><t:From><t:Mailbox><t:Name>Bob</t:Name><t:EmailAddress>` + from +
		`</t:EmailAddress></t:Mailbox></t:From><t:DateTimeReceived>` + received +
		`</t:DateTimeReceived><t:Preview>vista previa</t:Preview></t:` + kind + `>`
}

// respondSearch answers the searches the way Exchange does. FindItem refuses ToRecipients, which it does not return,
// and answers the items as given. GetItem answers each requested id with the recipients of recipients[id].
func respondSearch(items string, recipients map[string][]string) responder {
	return func(doc *xmlNode) (int, string) {
		if doc.find("GetItem") != nil {
			return http.StatusOK, getItemsOf(doc, recipients)
		}
		for _, field := range doc.findAll("FieldURI") {
			if field.Attr["FieldURI"] == "message:ToRecipients" {
				return http.StatusOK, errorResponse("FindItem", "ErrorInvalidPropertyRequest")
			}
		}
		return http.StatusOK, findResponse(items)
	}
}

// getItemsOf answers a GetItem of the ids in doc with one message per id, carrying the recipients of each id.
func getItemsOf(doc *xmlNode, recipients map[string][]string) string {
	var msgs strings.Builder
	for _, ref := range doc.findAll("ItemId") {
		id := ref.Attr["Id"]
		msgs.WriteString(`<m:GetItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Items><t:Message><t:ItemId Id="` +
			id + `" ChangeKey="1"/>` + toRecipients(recipients[id]) + `</t:Message></m:Items></m:GetItemResponseMessage>`)
	}
	return envelope(`<m:GetItemResponse><m:ResponseMessages>` + msgs.String() + `</m:ResponseMessages></m:GetItemResponse>`)
}

// toRecipients is the ToRecipients element of the addresses, or nothing when there are none.
func toRecipients(addresses []string) string {
	if len(addresses) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<t:ToRecipients>")
	for _, address := range addresses {
		b.WriteString("<t:Mailbox><t:EmailAddress>" + address + "</t:EmailAddress></t:Mailbox>")
	}
	b.WriteString("</t:ToRecipients>")
	return b.String()
}

func errorResponse(operation string, code string) string {
	return envelope(`<m:` + operation + `Response><m:ResponseMessages><m:` + operation + `ResponseMessage ResponseClass="Error"><m:ResponseCode>` + code +
		`</m:ResponseCode><m:MessageText>SECRET-TEXT</m:MessageText></m:` + operation + `ResponseMessage></m:ResponseMessages></m:` + operation + `Response>`)
}

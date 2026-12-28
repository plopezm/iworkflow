package ews

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

const (
	ewsVersion    = "Exchange2016"
	messagesNS    = "http://schemas.microsoft.com/exchange/services/2006/messages"
	envelopeOpen  = `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" xmlns:m="http://schemas.microsoft.com/exchange/services/2006/messages" xmlns:t="http://schemas.microsoft.com/exchange/services/2006/types"><s:Header><t:RequestServerVersion Version="` + ewsVersion + `"/></s:Header><s:Body>`
	envelopeClose = `</s:Body></s:Envelope>`
)

// The request types are marshalled with encoding/xml, so every user value is escaped as text or as an attribute and
// can never add an element. Element names are fixed in the tags; the prefixes are declared by envelopeOpen.

type findItem struct {
	XMLName         xml.Name        `xml:"m:FindItem"`
	Traversal       string          `xml:"Traversal,attr"`
	ItemShape       itemShape       `xml:"m:ItemShape"`
	View            pageView        `xml:"m:IndexedPageItemView"`
	SortOrder       *sortOrder      `xml:"m:SortOrder,omitempty"`
	ParentFolderIDs parentFolderIDs `xml:"m:ParentFolderIds"`
	QueryString     string          `xml:"m:QueryString,omitempty"`
}

type getItem struct {
	XMLName   xml.Name  `xml:"m:GetItem"`
	ItemShape itemShape `xml:"m:ItemShape"`
	ItemIDs   itemIDs   `xml:"m:ItemIds"`
}

type createItem struct {
	XMLName            xml.Name          `xml:"m:CreateItem"`
	MessageDisposition string            `xml:"MessageDisposition,attr"`
	SavedItemFolderID  savedItemFolderID `xml:"m:SavedItemFolderId"`
	Items              createdItems      `xml:"m:Items"`
}

type itemShape struct {
	BaseShape            string               `xml:"t:BaseShape"`
	BodyType             string               `xml:"t:BodyType,omitempty"`
	AdditionalProperties additionalProperties `xml:"t:AdditionalProperties"`
}

type additionalProperties struct {
	Fields []fieldURI `xml:"t:FieldURI"`
}

type fieldURI struct {
	URI string `xml:"FieldURI,attr"`
}

type pageView struct {
	MaxEntries int    `xml:"MaxEntriesReturned,attr"`
	Offset     int    `xml:"Offset,attr"`
	BasePoint  string `xml:"BasePoint,attr"`
}

type sortOrder struct {
	FieldOrder fieldOrder `xml:"t:FieldOrder"`
}

type fieldOrder struct {
	Order string   `xml:"Order,attr"`
	Field fieldURI `xml:"t:FieldURI"`
}

type parentFolderIDs struct {
	Folders []distinguishedFolderID `xml:"t:DistinguishedFolderId"`
}

type distinguishedFolderID struct {
	ID string `xml:"Id,attr"`
}

type savedItemFolderID struct {
	Folder distinguishedFolderID `xml:"t:DistinguishedFolderId"`
}

type itemIDs struct {
	Items []itemRef `xml:"t:ItemId"`
}

type itemRef struct {
	ID string `xml:"Id,attr"`
}

type createdItems struct {
	Message outgoingMessage `xml:"t:Message"`
}

type outgoingMessage struct {
	Subject string     `xml:"t:Subject"`
	Body    textBody   `xml:"t:Body"`
	To      *mailboxes `xml:"t:ToRecipients,omitempty"`
	Cc      *mailboxes `xml:"t:CcRecipients,omitempty"`
	Bcc     *mailboxes `xml:"t:BccRecipients,omitempty"`
}

type textBody struct {
	Type string `xml:"BodyType,attr"`
	Text string `xml:",chardata"`
}

type mailboxes struct {
	Items []mailbox `xml:"t:Mailbox"`
}

type mailbox struct {
	Address string `xml:"t:EmailAddress"`
}

// The response types match local names only: the SOAP envelope is checked by its namespace, the rest by name.

type responseEnvelope struct {
	XMLName xml.Name     `xml:"http://schemas.xmlsoap.org/soap/envelope/ Envelope"`
	Body    responseBody `xml:"http://schemas.xmlsoap.org/soap/envelope/ Body"`
}

type responseBody struct {
	Fault      *soapFault          `xml:"Fault"`
	FindItem   *findItemResponse   `xml:"FindItemResponse"`
	GetItem    *getItemResponse    `xml:"GetItemResponse"`
	CreateItem *createItemResponse `xml:"CreateItemResponse"`
}

type soapFault struct {
	Code string `xml:"faultcode"`
}

type findItemResponse struct {
	Messages []findItemResult `xml:"ResponseMessages>FindItemResponseMessage"`
}

type findItemResult struct {
	Class string    `xml:"ResponseClass,attr"`
	Code  string    `xml:"ResponseCode"`
	Items mailItems `xml:"RootFolder>Items"`
}

type getItemResponse struct {
	Messages []getItemResult `xml:"ResponseMessages>GetItemResponseMessage"`
}

type getItemResult struct {
	Class string    `xml:"ResponseClass,attr"`
	Code  string    `xml:"ResponseCode"`
	Items mailItems `xml:"Items"`
}

type createItemResponse struct {
	Messages []createItemResult `xml:"ResponseMessages>CreateItemResponseMessage"`
}

type createItemResult struct {
	Class string        `xml:"ResponseClass,attr"`
	Code  string        `xml:"ResponseCode"`
	Items []messageItem `xml:"Items>Message"`
}

type messageItem struct {
	XMLName xml.Name
	ItemID  struct {
		ID string `xml:"Id,attr"`
	} `xml:"ItemId"`
	Subject  string        `xml:"Subject"`
	From     *mailboxInfo  `xml:"From>Mailbox"`
	To       []mailboxInfo `xml:"ToRecipients>Mailbox"`
	Cc       []mailboxInfo `xml:"CcRecipients>Mailbox"`
	Received string        `xml:"DateTimeReceived"`
	Preview  string        `xml:"Preview"`
	Body     *messageBody  `xml:"Body"`
}

// mailItems is the content of an Items element. Exchange answers the meeting items of the inbox under their own names
// (MeetingRequest and so on), so every child element is read and mail() keeps the kinds that are mail.
type mailItems struct {
	Items []messageItem `xml:",any"`
}

// mail returns the items that are mail to a search or a read: a message and the meeting items of the inbox.
func (l mailItems) mail() []messageItem {
	var out []messageItem
	for _, item := range l.Items {
		if isMailKind(item.XMLName.Local) {
			out = append(out, item)
		}
	}
	return out
}

func isMailKind(name string) bool {
	switch name {
	case "Message", "MeetingRequest", "MeetingResponse", "MeetingCancellation", "MeetingMessage":
		return true
	}
	return false
}

type mailboxInfo struct {
	Name    string `xml:"Name"`
	Address string `xml:"EmailAddress"`
}

type messageBody struct {
	Type string `xml:"BodyType,attr"`
	Text string `xml:",chardata"`
}

// summaryShape is what a search asks for. FindItem does not return recipients (Exchange refuses message:ToRecipients in
// it), so a search reads them with recipientShape.
func summaryShape() itemShape {
	return itemShape{
		BaseShape: "IdOnly",
		AdditionalProperties: additionalProperties{Fields: []fieldURI{
			{URI: "item:Subject"},
			{URI: "message:From"},
			{URI: "item:DateTimeReceived"},
			{URI: "item:Preview"},
		}},
	}
}

// recipientShape asks GetItem for the To recipients of the ids it is given, and nothing else.
func recipientShape() itemShape {
	return itemShape{
		BaseShape:            "IdOnly",
		AdditionalProperties: additionalProperties{Fields: []fieldURI{{URI: "message:ToRecipients"}}},
	}
}

func fullShape() itemShape {
	shape := summaryShape()
	shape.BodyType = "Text"
	shape.AdditionalProperties.Fields = append(shape.AdditionalProperties.Fields,
		fieldURI{URI: "message:ToRecipients"}, fieldURI{URI: "message:CcRecipients"})
	return shape
}

func newCreateItem(disposition string, folder string, message models.OutgoingMail) createItem {
	return createItem{
		MessageDisposition: disposition,
		SavedItemFolderID:  savedItemFolderID{Folder: distinguishedFolderID{ID: folder}},
		Items: createdItems{Message: outgoingMessage{
			Subject: message.Subject(),
			Body:    textBody{Type: "Text", Text: message.Body()},
			To:      recipients(message.To()),
			Cc:      recipients(message.Cc()),
			Bcc:     recipients(message.Bcc()),
		}},
	}
}

func recipients(addresses []string) *mailboxes {
	if len(addresses) == 0 {
		return nil
	}
	list := &mailboxes{}
	for _, address := range addresses {
		list.Items = append(list.Items, mailbox{Address: address})
	}
	return list
}

// marshalEnvelope wraps one operation in the SOAP envelope.
func marshalEnvelope(operation any) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(envelopeOpen)
	if err := xml.NewEncoder(&buf).Encode(operation); err != nil {
		return nil, fmt.Errorf("%w: cannot encode the request", cerrors.ErrProvider)
	}
	buf.WriteString(envelopeClose)
	return buf.Bytes(), nil
}

// errSOAPFault means the SOAP reply is a fault: the server refused the request. Its text is never copied into the error.
var errSOAPFault = errors.New("SOAP fault")

// decodeBody parses a SOAP response and fails on a SOAP fault. The fault text is never copied into the error.
func decodeBody(data []byte) (responseBody, error) {
	var env responseEnvelope
	if err := xml.Unmarshal(data, &env); err != nil {
		return responseBody{}, fmt.Errorf("%w: unreadable SOAP response", cerrors.ErrProvider)
	}
	if env.Body.Fault != nil {
		return responseBody{}, fmt.Errorf("%w: %w", cerrors.ErrProvider, errSOAPFault)
	}
	return env.Body, nil
}

// checkResponse maps the ResponseCode of one operation to a business error.
func checkResponse(class string, code string) error {
	if code == "NoError" && class != "Error" {
		return nil
	}
	switch code {
	case "ErrorItemNotFound":
		return fmt.Errorf("%w: %s", cerrors.ErrNotFound, safeCode(code))
	case "ErrorAccessDenied", "ErrorImpersonateUserDenied":
		return fmt.Errorf("%w: %s", cerrors.ErrUnauthorized, safeCode(code))
	default:
		return fmt.Errorf("%w: EWS response %s", cerrors.ErrProvider, safeCode(code))
	}
}

// safeCode returns a response code only when it is a plain identifier; anything else is reported as unknown.
func safeCode(code string) string {
	if code == "" || len(code) > 64 || strings.IndexFunc(code, notLetter) >= 0 {
		return "unknown"
	}
	return code
}

func notLetter(r rune) bool {
	return (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
}

// summarize converts a message of a search or a read; a date that does not parse is a provider failure.
func summarize(item messageItem) (models.MailSummary, error) {
	date := time.Time{}
	if item.Received != "" {
		parsed, err := time.Parse(time.RFC3339, item.Received)
		if err != nil {
			return models.MailSummary{}, fmt.Errorf("%w: unreadable date", cerrors.ErrProvider)
		}
		date = parsed
	}
	return models.MailSummary{
		ID:      item.ItemID.ID,
		From:    formatMailbox(item.From),
		To:      addresses(item.To),
		Subject: item.Subject,
		Date:    date,
		Snippet: item.Preview,
	}, nil
}

func formatMailbox(m *mailboxInfo) string {
	if m == nil {
		return ""
	}
	if m.Name != "" && m.Address != "" {
		return m.Name + " <" + m.Address + ">"
	}
	return m.Address
}

func addresses(list []mailboxInfo) []string {
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, m.Address)
	}
	return out
}

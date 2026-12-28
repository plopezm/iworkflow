package google

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

const gmailUser = "/gmail/v1/users/me"

// maxConsecutiveFailures is how many provider failures in a row end a search. The provider is down by then, so the rest of
// the listing is counted as omitted instead of being fetched one message at a time.
const maxConsecutiveFailures = 3

// gmailHeaders are the headers a search needs to build a summary.
var gmailHeaders = []string{"From", "To", "Subject", "Date"}

type gmail struct {
	api apiClient
}

// NewMail returns the Gmail mailbox of the account behind client. An empty baseURL means https://gmail.googleapis.com.
func NewMail(client *http.Client, baseURL string) outbound.Mail {
	return &gmail{api: newAPIClient(client, baseURL, gmailDefaultBaseURL)}
}

// Search lists the matching messages and fetches each one's summary. A message that fails to load is left out and counted
// in Omitted; maxConsecutiveFailures provider failures in a row stop the fetches, and the messages not yet fetched are
// counted in Omitted too. A search where nothing loaded is an error.
func (g *gmail) Search(ctx context.Context, query string, limit int) (models.MailSearchResult, error) {
	values := url.Values{}
	if q := strings.TrimSpace(query); q != "" {
		values.Set("q", q)
	}
	values.Set("maxResults", strconv.Itoa(clampLimit(limit, models.MaxSearchResults)))
	data, err := g.api.call(ctx, http.MethodGet, gmailUser+"/messages", values, "", nil, maxResponseBytes)
	if err != nil {
		return models.MailSearchResult{}, fmt.Errorf("gmail search: %w", mapLimit(err))
	}
	var list struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := decodeJSON(data, &list); err != nil {
		return models.MailSearchResult{}, fmt.Errorf("gmail search: %w", err)
	}
	result := models.MailSearchResult{Messages: make([]models.MailSummary, 0, len(list.Messages))}
	var skipped error
	failures := 0
	for i, ref := range list.Messages {
		summary, err := g.metadata(ctx, ref.ID)
		if err != nil {
			if !skippable(ctx, err) {
				return models.MailSearchResult{}, fmt.Errorf("gmail search: %w", err)
			}
			if skipped == nil {
				skipped = err
			}
			result.Omitted++
			if errors.Is(err, cerrors.ErrProvider) {
				failures++
			} else {
				failures = 0
			}
			if failures == maxConsecutiveFailures {
				result.Omitted += len(list.Messages) - i - 1
				break
			}
			continue
		}
		failures = 0
		result.Messages = append(result.Messages, summary)
	}
	if len(result.Messages) == 0 && skipped != nil {
		return models.MailSearchResult{}, fmt.Errorf("gmail search: %w", skipped)
	}
	return result, nil
}

// skippable says whether a message that failed to load may be left out of a search: it was deleted between the listing
// and the fetch, or the provider failed for that message alone. A stopped context and any other failure, such as a
// refused credential, end the search instead.
func skippable(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	return errors.Is(err, cerrors.ErrNotFound) || errors.Is(err, cerrors.ErrProvider)
}

func (g *gmail) metadata(ctx context.Context, id string) (models.MailSummary, error) {
	escaped, err := pathID(id)
	if err != nil {
		return models.MailSummary{}, err
	}
	values := url.Values{"format": {"metadata"}}
	for _, name := range gmailHeaders {
		values.Add("metadataHeaders", name)
	}
	data, err := g.api.call(ctx, http.MethodGet, gmailUser+"/messages/"+escaped, values, "", nil, maxResponseBytes)
	if err != nil {
		return models.MailSummary{}, mapLimit(err)
	}
	var message gmailMessage
	if err := decodeJSON(data, &message); err != nil {
		return models.MailSummary{}, err
	}
	return message.summary(), nil
}

func (g *gmail) Read(ctx context.Context, id string) (models.MailMessage, error) {
	escaped, err := pathID(id)
	if err != nil {
		return models.MailMessage{}, fmt.Errorf("gmail read: %w", err)
	}
	data, err := g.api.call(ctx, http.MethodGet, gmailUser+"/messages/"+escaped, url.Values{"format": {"full"}}, "", nil, maxResponseBytes)
	if err != nil {
		return models.MailMessage{}, fmt.Errorf("gmail read: %w", mapLimit(err))
	}
	var message gmailMessage
	if err := decodeJSON(data, &message); err != nil {
		return models.MailMessage{}, fmt.Errorf("gmail read: %w", err)
	}
	text, err := g.text(ctx, escaped, message.Payload)
	if err != nil {
		return models.MailMessage{}, fmt.Errorf("gmail read: %w", err)
	}
	if len(text) > models.MaxTextBytes {
		return models.MailMessage{}, fmt.Errorf("gmail read: %w", cerrors.ErrTooLarge)
	}
	return models.MailMessage{
		MailSummary: message.summary(),
		Cc:          parseAddresses(message.header("Cc")),
		Body:        text,
	}, nil
}

func (g *gmail) CreateDraft(ctx context.Context, message models.OutgoingMail) (string, error) {
	payload, err := json.Marshal(map[string]any{"message": map[string]string{"raw": buildRaw(message)}})
	if err != nil {
		return "", fmt.Errorf("gmail draft: %w", cerrors.ErrProvider)
	}
	data, err := g.api.call(ctx, http.MethodPost, gmailUser+"/drafts", nil, "application/json", payload, maxResponseBytes)
	if err != nil {
		return "", fmt.Errorf("gmail draft: %w", mapLimit(err))
	}
	var draft struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(data, &draft); err != nil {
		return "", fmt.Errorf("gmail draft: %w", err)
	}
	if draft.ID == "" {
		return "", fmt.Errorf("gmail draft: %w: no draft id", cerrors.ErrProvider)
	}
	return draft.ID, nil
}

func (g *gmail) Send(ctx context.Context, message models.OutgoingMail) error {
	payload, err := json.Marshal(map[string]string{"raw": buildRaw(message)})
	if err != nil {
		return fmt.Errorf("gmail send: %w", cerrors.ErrProvider)
	}
	if err := g.api.send(ctx, gmailUser+"/messages/send", "application/json", payload); err != nil {
		return fmt.Errorf("gmail send: %w", err)
	}
	return nil
}

// mapLimit turns an over-limit JSON response into a provider failure; a text limit is handled by its caller.
func mapLimit(err error) error {
	if errors.Is(err, errOverLimit) {
		return fmt.Errorf("%w: response too large", cerrors.ErrProvider)
	}
	return err
}

// gmailMessage is the subset of a Gmail message the adapter reads.
type gmailMessage struct {
	ID           string    `json:"id"`
	Snippet      string    `json:"snippet"`
	InternalDate string    `json:"internalDate"`
	Payload      gmailPart `json:"payload"`
}

type gmailPart struct {
	MimeType string      `json:"mimeType"`
	Filename string      `json:"filename"`
	Headers  []gmailHdr  `json:"headers"`
	Body     gmailBody   `json:"body"`
	Parts    []gmailPart `json:"parts"`
}

type gmailHdr struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type gmailBody struct {
	Data         string `json:"data"`
	AttachmentID string `json:"attachmentId"`
}

func (m gmailMessage) header(name string) string { return m.Payload.header(name) }

func (m gmailMessage) summary() models.MailSummary {
	return models.MailSummary{
		ID:      m.ID,
		From:    decodeHeader(m.header("From")),
		To:      parseAddresses(m.header("To")),
		Subject: decodeHeader(m.header("Subject")),
		Date:    internalDate(m.InternalDate),
		Snippet: m.Snippet,
	}
}

func (p gmailPart) header(name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// text returns the plain-text body of the message, or the HTML body stripped to text when there is no plain part.
// messageID is the escaped id of the message, used to fetch bodies stored as attachments.
func (g *gmail) text(ctx context.Context, messageID string, p gmailPart) (string, error) {
	if plain, ok := findPart(p, "text/plain"); ok {
		return g.decodePartText(ctx, messageID, plain)
	}
	if html, ok := findPart(p, "text/html"); ok {
		raw, err := g.decodePartText(ctx, messageID, html)
		if err != nil {
			return "", err
		}
		return htmlToText(raw), nil
	}
	return "", nil
}

// findPart returns the first inline part of the wanted type, depth first. Attachments and everything inside them are skipped.
func findPart(p gmailPart, mimeType string) (gmailPart, bool) {
	if p.Filename != "" {
		return gmailPart{}, false
	}
	if strings.EqualFold(p.MimeType, mimeType) && len(p.Parts) == 0 {
		return p, true
	}
	for _, child := range p.Parts {
		if found, ok := findPart(child, mimeType); ok {
			return found, true
		}
	}
	return gmailPart{}, false
}

// decodePartText decodes the base64url body of a part, fetching it when Gmail stored it as an attachment, and
// converts it to UTF-8.
func (g *gmail) decodePartText(ctx context.Context, messageID string, p gmailPart) (string, error) {
	data := p.Body.Data
	if data == "" && p.Body.AttachmentID != "" {
		fetched, err := g.attachmentData(ctx, messageID, p.Body.AttachmentID)
		if err != nil {
			return "", err
		}
		data = fetched
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(data, "="))
	if err != nil {
		return "", fmt.Errorf("%w: the body cannot be decoded", cerrors.ErrProvider)
	}
	charset := ""
	if _, params, err := mime.ParseMediaType(p.header("Content-Type")); err == nil {
		charset = params["charset"]
	}
	return toUTF8(raw, charset), nil
}

// attachmentData fetches the base64url data of one message attachment. The response is bounded like any JSON response,
// and the caller bounds the decoded text.
func (g *gmail) attachmentData(ctx context.Context, messageID string, attachmentID string) (string, error) {
	escaped, err := pathID(attachmentID)
	if err != nil {
		return "", err
	}
	data, err := g.api.call(ctx, http.MethodGet, gmailUser+"/messages/"+messageID+"/attachments/"+escaped, nil, "", nil, maxResponseBytes)
	if err != nil {
		return "", mapLimit(err)
	}
	var attachment struct {
		Data string `json:"data"`
	}
	if err := decodeJSON(data, &attachment); err != nil {
		return "", err
	}
	return attachment.Data, nil
}

// asciiLabels are the WHATWG labels that name ASCII. Browsers decode them as windows-1252, but a sender that labels UTF-8
// as us-ascii is common, so for these labels valid UTF-8 keeps its text.
var asciiLabels = map[string]bool{
	"us-ascii": true, "ascii": true, "ansi_x3.4-1968": true, "iso646-us": true, "iso-ir-6": true,
	"cp367": true, "ibm367": true, "csascii": true, "us": true,
}

// toUTF8 decodes text with its charset, resolved with the WHATWG labels that browsers use (so ISO-8859-1 decodes as
// windows-1252). A missing or unknown charset keeps the text as UTF-8. The replacement encoding, which browsers use for
// ISO-2022 labels, would turn every byte into U+FFFD, so its text is kept as it is. Either way the result is valid UTF-8.
func toUTF8(raw []byte, charset string) string {
	if charset != "" {
		if enc, err := htmlindex.Get(charset); err == nil {
			switch {
			case enc == encoding.Replacement:
			case asciiLabels[strings.ToLower(strings.TrimSpace(charset))] && utf8.Valid(raw):
			default:
				if decoded, err := enc.NewDecoder().Bytes(raw); err == nil {
					return strings.ToValidUTF8(string(decoded), "�")
				}
			}
		}
	}
	return strings.ToValidUTF8(string(raw), "�")
}

func decodeHeader(value string) string {
	decoded, err := new(mime.WordDecoder).DecodeHeader(value)
	if err != nil {
		return value
	}
	return decoded
}

// parseAddresses returns each address of a header as "Name <address>" or "address".
func parseAddresses(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	list, err := mail.ParseAddressList(value)
	if err != nil {
		return []string{decodeHeader(value)}
	}
	out := make([]string, 0, len(list))
	for _, address := range list {
		if address.Name != "" {
			out = append(out, address.Name+" <"+address.Address+">")
			continue
		}
		out = append(out, address.Address)
	}
	return out
}

func internalDate(millis string) time.Time {
	ms, err := strconv.ParseInt(millis, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// buildRaw builds the RFC 5322 message Gmail expects, as base64url. The subject is MIME-encoded when it is not
// plain ASCII, the body is base64 so no line can break the message structure, and recipients were validated by
// models.NewOutgoingMail.
func buildRaw(message models.OutgoingMail) string {
	var b strings.Builder
	writeHeader(&b, "To", strings.Join(message.To(), ", "))
	if cc := message.Cc(); len(cc) > 0 {
		writeHeader(&b, "Cc", strings.Join(cc, ", "))
	}
	if bcc := message.Bcc(); len(bcc) > 0 {
		writeHeader(&b, "Bcc", strings.Join(bcc, ", "))
	}
	writeHeader(&b, "Subject", mime.QEncoding.Encode("utf-8", message.Subject()))
	writeHeader(&b, "MIME-Version", "1.0")
	writeHeader(&b, "Content-Type", "text/plain; charset=UTF-8")
	writeHeader(&b, "Content-Transfer-Encoding", "base64")
	b.WriteString("\r\n")
	writeBase64Lines(&b, message.Body())
	return base64.URLEncoding.EncodeToString([]byte(b.String()))
}

func writeHeader(b *strings.Builder, name string, value string) {
	b.WriteString(name)
	b.WriteString(": ")
	b.WriteString(value)
	b.WriteString("\r\n")
}

// writeBase64Lines writes body as base64 in lines of 76 characters, as RFC 2045 recommends.
func writeBase64Lines(b *strings.Builder, body string) {
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	const width = 76
	for start := 0; start < len(encoded); start += width {
		end := min(start+width, len(encoded))
		b.WriteString(encoded[start:end])
		b.WriteString("\r\n")
	}
}

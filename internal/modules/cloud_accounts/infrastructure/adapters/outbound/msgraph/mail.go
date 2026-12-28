package msgraph

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

const (
	mailFields     = "id,subject,from,toRecipients,receivedDateTime,bodyPreview"
	mailBodyFields = mailFields + ",ccRecipients,body"
	// plainTextPreference asks Outlook for the body as text instead of HTML.
	plainTextPreference = `outlook.body-content-type="text"`
)

// mail implements outbound.Mail over the Outlook mail API of Microsoft Graph.
type mail struct {
	api api
}

// NewMail returns the mailbox of the account behind client. An empty baseURL means the public Graph endpoint.
func NewMail(client *http.Client, baseURL string) outbound.Mail {
	return mail{api: newAPI(client, baseURL)}
}

type emailAddress struct {
	Address string `json:"address"`
}

type recipient struct {
	EmailAddress emailAddress `json:"emailAddress"`
}

type itemBody struct {
	ContentType string `json:"contentType"`
	Content     string `json:"content"`
}

type graphMessage struct {
	ID               string      `json:"id"`
	Subject          string      `json:"subject"`
	BodyPreview      string      `json:"bodyPreview"`
	ReceivedDateTime string      `json:"receivedDateTime"`
	From             *recipient  `json:"from"`
	ToRecipients     []recipient `json:"toRecipients"`
	CcRecipients     []recipient `json:"ccRecipients"`
	Body             *itemBody   `json:"body"`
}

type outgoingMessage struct {
	Subject       string      `json:"subject"`
	Body          itemBody    `json:"body"`
	ToRecipients  []recipient `json:"toRecipients"`
	CcRecipients  []recipient `json:"ccRecipients,omitempty"`
	BccRecipients []recipient `json:"bccRecipients,omitempty"`
}

type idResponse struct {
	ID string `json:"id"`
}

func jsonHeaders() http.Header {
	return http.Header{"Content-Type": {"application/json"}}
}

func (m mail) Search(ctx context.Context, query string, limit int) (models.MailSearchResult, error) {
	values := url.Values{}
	values.Set("$top", strconv.Itoa(clampLimit(limit)))
	values.Set("$select", mailFields)
	if phrase := searchPhrase(query); phrase != "" {
		// $search cannot be combined with $orderby; the result is sorted below.
		values.Set("$search", `"`+phrase+`"`)
	} else {
		values.Set("$orderby", "receivedDateTime desc")
	}

	var page struct {
		Value []graphMessage `json:"value"`
	}
	if err := m.api.exec(ctx, call{method: http.MethodGet, path: "/me/messages", query: values, out: &page}); err != nil {
		return models.MailSearchResult{}, err
	}
	out := make([]models.MailSummary, 0, len(page.Value))
	for _, msg := range page.Value {
		out = append(out, msg.summary())
	}
	slices.SortStableFunc(out, func(a, b models.MailSummary) int { return b.Date.Compare(a.Date) })
	return models.MailSearchResult{Messages: out}, nil
}

func (m mail) Read(ctx context.Context, id string) (models.MailMessage, error) {
	if id == "" {
		return models.MailMessage{}, fmt.Errorf("%w: empty message id", cerrors.ErrNotFound)
	}
	var msg graphMessage
	err := m.api.exec(ctx, call{
		method: http.MethodGet,
		path:   "/me/messages/" + url.PathEscape(id),
		query:  url.Values{"$select": {mailBodyFields}},
		header: http.Header{"Prefer": {plainTextPreference}},
		out:    &msg,
	})
	if err != nil {
		return models.MailMessage{}, err
	}
	text := ""
	if msg.Body != nil {
		text = msg.Body.Content
	}
	if len(text) > models.MaxTextBytes {
		return models.MailMessage{}, fmt.Errorf("%w: the message body exceeds %d bytes", cerrors.ErrTooLarge, models.MaxTextBytes)
	}
	return models.MailMessage{
		MailSummary: msg.summary(),
		Cc:          addresses(msg.CcRecipients),
		Body:        text,
	}, nil
}

func (m mail) CreateDraft(ctx context.Context, message models.OutgoingMail) (string, error) {
	payload, err := json.Marshal(newOutgoing(message))
	if err != nil {
		return "", fmt.Errorf("%w: encoding the draft", cerrors.ErrProvider)
	}
	var created idResponse
	err = m.api.exec(ctx, call{method: http.MethodPost, path: "/me/messages", body: payload, header: jsonHeaders(), out: &created})
	if err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", fmt.Errorf("%w: the draft has no id", cerrors.ErrProvider)
	}
	return created.ID, nil
}

func (m mail) Send(ctx context.Context, message models.OutgoingMail) error {
	payload, err := json.Marshal(struct {
		Message         outgoingMessage `json:"message"`
		SaveToSentItems bool            `json:"saveToSentItems"`
	}{Message: newOutgoing(message), SaveToSentItems: true})
	if err != nil {
		return fmt.Errorf("%w: encoding the message", cerrors.ErrProvider)
	}
	return m.api.exec(ctx, call{method: http.MethodPost, path: "/me/sendMail", body: payload, header: jsonHeaders(), sends: true})
}

func (g graphMessage) summary() models.MailSummary {
	return models.MailSummary{
		ID:      g.ID,
		From:    address(g.From),
		To:      addresses(g.ToRecipients),
		Subject: g.Subject,
		Date:    parseTime(g.ReceivedDateTime),
		Snippet: g.BodyPreview,
	}
}

func newOutgoing(m models.OutgoingMail) outgoingMessage {
	return outgoingMessage{
		Subject:       m.Subject(),
		Body:          itemBody{ContentType: "Text", Content: m.Body()},
		ToRecipients:  toRecipients(m.To()),
		CcRecipients:  toRecipients(m.Cc()),
		BccRecipients: toRecipients(m.Bcc()),
	}
}

func toRecipients(list []string) []recipient {
	out := make([]recipient, 0, len(list))
	for _, value := range list {
		out = append(out, recipient{EmailAddress: emailAddress{Address: value}})
	}
	return out
}

func address(r *recipient) string {
	if r == nil {
		return ""
	}
	return r.EmailAddress.Address
}

func addresses(list []recipient) []string {
	out := make([]string, 0, len(list))
	for _, r := range list {
		out = append(out, r.EmailAddress.Address)
	}
	return out
}

// searchPhrase turns user input into the inside of a quoted $search phrase. Quotes and backslashes would end the phrase
// early, and control characters have no meaning in one, so all of them become spaces. The value is then URL-encoded
// as one query parameter, so it cannot add parameters.
func searchPhrase(query string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, query)
	return strings.Join(strings.Fields(cleaned), " ")
}

// Package ews is the outbound adapter of the Mail port against on-premises Exchange Web Services (SOAP, Exchange 2016
// and later). The client it receives must already authenticate its requests (see NewPasswordTransport); the adapter
// never handles passwords or tokens itself.
package ews

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"time"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/transmit"
)

const (
	maxRedirects = 5
	draftsFolder = "drafts"
	sentFolder   = "sentitems"
	// traversalShallow is the only traversal a search may send: Exchange refuses Deep in FindItem.
	traversalShallow = "Shallow"
	// recipientsReadBudget bounds the GetItem that reads recipients. It is shorter than the client's own budget, so a slow read
	// gives up before it takes the messages already found with it.
	recipientsReadBudget = 30 * time.Second
)

// searchFolderIDs are the distinguished folders a search covers: received, sent and draft mail. The mailbox root holds no
// mail itself, so it is never searched.
func searchFolderIDs() parentFolderIDs {
	return parentFolderIDs{Folders: []distinguishedFolderID{{ID: "inbox"}, {ID: sentFolder}, {ID: draftsFolder}}}
}

var (
	errRedirectRefused  = errors.New("the EWS endpoint redirects to another host")
	errTooManyRedirects = errors.New("the EWS endpoint redirects too many times")
)

// mail is the Mail port over one EWS endpoint. A configuration error is kept and returned by every call.
type mail struct {
	client           *http.Client
	endpoint         string
	err              error
	recipientsBudget time.Duration
}

// NewMail returns the Mail port of one account. ewsURL must be https without credentials. The client is copied and
// refuses redirects to another host or to a non-https URL; when its transport is a NewPasswordTransport, that transport
// is bound to the host of ewsURL, so the credentials never reach another host.
func NewMail(client *http.Client, ewsURL string) outbound.Mail {
	endpoint, err := parseEndpoint(ewsURL)
	if err != nil {
		return &mail{err: err}
	}
	if client == nil {
		return &mail{err: fmt.Errorf("%w: no HTTP client", cerrors.ErrProvider)}
	}
	guarded := *client
	guarded.CheckRedirect = refuseOtherHosts(endpoint)
	if pinner, ok := guarded.Transport.(hostPinner); ok {
		if err := pinner.pinHost(authority(endpoint)); err != nil {
			return &mail{err: fmt.Errorf("%w: the client is bound to another host", cerrors.ErrProvider)}
		}
	}
	return &mail{client: &guarded, endpoint: endpoint.String(), recipientsBudget: recipientsReadBudget}
}

func parseEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, fmt.Errorf("%w: the EWS URL must be an https URL without credentials", cerrors.ErrProvider)
	}
	return u, nil
}

func refuseOtherHosts(endpoint *url.URL) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errTooManyRedirects
		}
		if req.URL.Scheme != "https" || authority(req.URL) != authority(endpoint) {
			return errRedirectRefused
		}
		return nil
	}
}

// Search returns the newest messages of the mailbox that match query, at most limit (clamped to 1..MaxSearchResults).
// The To recipients come from a second read with its own budget. When that read fails or some of its messages cannot be
// read, the messages are kept without those recipients and the result says so (RecipientsUnread).
func (m *mail) Search(ctx context.Context, query string, limit int) (models.MailSearchResult, error) {
	if m.err != nil {
		return models.MailSearchResult{}, m.err
	}
	size := clampLimit(limit)
	request := findItem{
		Traversal:       traversalShallow,
		ItemShape:       summaryShape(),
		View:            pageView{MaxEntries: size, Offset: 0, BasePoint: "Beginning"},
		ParentFolderIDs: searchFolderIDs(),
		QueryString:     query,
	}
	if query == "" {
		request.SortOrder = &sortOrder{FieldOrder: fieldOrder{Order: "Descending", Field: fieldURI{URI: "item:DateTimeReceived"}}}
	}
	data, err := m.post(ctx, "FindItem", request, false)
	if err != nil {
		return models.MailSearchResult{}, err
	}
	body, err := decodeBody(data)
	if err != nil {
		return models.MailSearchResult{}, err
	}
	if body.FindItem == nil || len(body.FindItem.Messages) == 0 {
		return models.MailSearchResult{}, fmt.Errorf("%w: unexpected FindItem response", cerrors.ErrProvider)
	}
	// Exchange answers one response message per parent folder.
	var summaries []models.MailSummary
	for _, result := range body.FindItem.Messages {
		if err := checkResponse(result.Class, result.Code); err != nil {
			return models.MailSearchResult{}, err
		}
		for _, item := range result.Items.mail() {
			summary, err := summarize(item)
			if err != nil {
				return models.MailSearchResult{}, err
			}
			summaries = append(summaries, summary)
		}
	}
	sort.SliceStable(summaries, func(i, j int) bool { return summaries[i].Date.After(summaries[j].Date) })
	if len(summaries) > size {
		summaries = summaries[:size]
	}
	unread, err := m.addRecipients(ctx, summaries)
	if err != nil {
		return models.MailSearchResult{}, err
	}
	return models.MailSearchResult{Messages: summaries, RecipientsUnread: unread}, nil
}

// addRecipients fills in the To recipients that FindItem does not return, with one GetItem for all the summaries. The read
// has its own budget. When it fails, runs out of its budget, or leaves some messages unread, the summaries that are not
// filled in keep no recipients and unread is true: the search itself succeeded. A caller that cancels the search gets an
// error instead, so a cancelled search never looks complete.
func (m *mail) addRecipients(ctx context.Context, summaries []models.MailSummary) (bool, error) {
	if len(summaries) == 0 {
		return false, nil
	}
	ids := make([]string, 0, len(summaries))
	for _, summary := range summaries {
		ids = append(ids, summary.ID)
	}
	readCtx, cancel := context.WithTimeout(ctx, m.recipientsBudget)
	defer cancel()
	recipients, unread, err := m.recipientsOf(readCtx, ids)
	if err != nil {
		if ctx.Err() != nil {
			return false, fmt.Errorf("search the recipients: %w", ctx.Err())
		}
		return true, nil
	}
	for i := range summaries {
		if to, ok := recipients[summaries[i].ID]; ok {
			summaries[i].To = to
		}
	}
	return unread, nil
}

// recipientsOf returns the To addresses of the messages ids, read with one GetItem. unread says that Exchange could not
// read some of them: an error response for one message, or no answer for it. A failed request is an error.
func (m *mail) recipientsOf(ctx context.Context, ids []string) (map[string][]string, bool, error) {
	refs := make([]itemRef, 0, len(ids))
	for _, id := range ids {
		refs = append(refs, itemRef{ID: id})
	}
	data, err := m.post(ctx, "GetItem", getItem{ItemShape: recipientShape(), ItemIDs: itemIDs{Items: refs}}, false)
	if err != nil {
		return nil, false, err
	}
	body, err := decodeBody(data)
	if err != nil {
		return nil, false, err
	}
	if body.GetItem == nil {
		return nil, false, fmt.Errorf("%w: unexpected GetItem response", cerrors.ErrProvider)
	}
	recipients := make(map[string][]string, len(ids))
	unread := false
	for _, result := range body.GetItem.Messages {
		if err := checkResponse(result.Class, result.Code); err != nil {
			unread = true
			continue
		}
		for _, item := range result.Items.mail() {
			recipients[item.ItemID.ID] = addresses(item.To)
		}
	}
	for _, id := range ids {
		if _, ok := recipients[id]; !ok {
			unread = true
		}
	}
	return recipients, unread, nil
}

// Read returns one whole message with its text body.
func (m *mail) Read(ctx context.Context, id string) (models.MailMessage, error) {
	if m.err != nil {
		return models.MailMessage{}, m.err
	}
	if id == "" {
		return models.MailMessage{}, fmt.Errorf("%w: empty id", cerrors.ErrNotFound)
	}
	data, err := m.post(ctx, "GetItem", getItem{ItemShape: fullShape(), ItemIDs: itemIDs{Items: []itemRef{{ID: id}}}}, false)
	if err != nil {
		return models.MailMessage{}, err
	}
	body, err := decodeBody(data)
	if err != nil {
		return models.MailMessage{}, err
	}
	if body.GetItem == nil || len(body.GetItem.Messages) != 1 {
		return models.MailMessage{}, fmt.Errorf("%w: unexpected GetItem response", cerrors.ErrProvider)
	}
	result := body.GetItem.Messages[0]
	if err := checkResponse(result.Class, result.Code); err != nil {
		return models.MailMessage{}, err
	}
	items := result.Items.mail()
	if len(items) != 1 {
		return models.MailMessage{}, fmt.Errorf("%w: GetItem returned no message", cerrors.ErrProvider)
	}
	item := items[0]
	summary, err := summarize(item)
	if err != nil {
		return models.MailMessage{}, err
	}
	text := ""
	if item.Body != nil {
		text = item.Body.Text
	}
	if len(text) > models.MaxTextBytes {
		return models.MailMessage{}, fmt.Errorf("%w: the message body is larger than %d bytes", cerrors.ErrTooLarge, models.MaxTextBytes)
	}
	return models.MailMessage{MailSummary: summary, Cc: addresses(item.Cc), Body: text}, nil
}

// CreateDraft stores the message in the drafts folder without sending it and returns the draft id.
func (m *mail) CreateDraft(ctx context.Context, message models.OutgoingMail) (string, error) {
	if m.err != nil {
		return "", m.err
	}
	data, err := m.post(ctx, "CreateItem", newCreateItem("SaveOnly", draftsFolder, message), false)
	if err != nil {
		return "", err
	}
	body, err := decodeBody(data)
	if err != nil {
		return "", err
	}
	if body.CreateItem == nil || len(body.CreateItem.Messages) != 1 {
		return "", fmt.Errorf("%w: unexpected CreateItem response", cerrors.ErrProvider)
	}
	result := body.CreateItem.Messages[0]
	if err := checkResponse(result.Class, result.Code); err != nil {
		return "", err
	}
	if len(result.Items) != 1 || result.Items[0].ItemID.ID == "" {
		return "", fmt.Errorf("%w: the draft has no id", cerrors.ErrProvider)
	}
	return result.Items[0].ItemID.ID, nil
}

// Send sends the message and keeps a copy in the sent items folder. A SOAP fault or an error response code is a definite
// refusal. Any other reply that is missing, unreadable or not a SOAP answer means the outcome is unknown.
func (m *mail) Send(ctx context.Context, message models.OutgoingMail) error {
	if m.err != nil {
		return m.err
	}
	data, err := m.post(ctx, "CreateItem", newCreateItem("SendAndSaveCopy", sentFolder, message), true)
	if err != nil {
		return err
	}
	body, err := decodeBody(data)
	if err != nil {
		if errors.Is(err, errSOAPFault) {
			return err
		}
		return transmit.Unknown(ctx, "the reply is not a SOAP message") //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
	}
	if body.CreateItem == nil || len(body.CreateItem.Messages) != 1 {
		return transmit.Unknown(ctx, "the reply has no CreateItem result") //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
	}
	result := body.CreateItem.Messages[0]
	return checkResponse(result.Class, result.Code)
}

// post sends one operation and returns the bounded response body. A 401 or 403 is an authorization failure; the
// response text of any failure is never returned. With sends set, a request that was written and got no usable reply
// (a lost connection, a gateway status, an unreadable or oversized body) is errors.ErrSendOutcomeUnknown. A 500 is
// returned to the caller, which reads it as a SOAP fault or not.
func (m *mail) post(ctx context.Context, operation string, request any, sends bool) ([]byte, error) {
	payload, err := marshalEnvelope(request)
	if err != nil {
		return nil, err
	}
	tracked, tracker := transmit.Track(ctx)
	req, err := http.NewRequestWithContext(tracked, http.MethodPost, m.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%w: cannot build the request", cerrors.ErrProvider)
	}
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("SOAPAction", `"`+messagesNS+"/"+operation+`"`)
	resp, err := m.client.Do(req)
	if err != nil {
		// A refused redirect is an answer of the endpoint that was not followed, so nothing was processed.
		refused := errors.Is(err, errRedirectRefused) || errors.Is(err, errTooManyRedirects)
		if sends && tracker.Sent() && !refused {
			return nil, transmit.Unknown(ctx, "the request was sent and no reply came back") //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
		}
		return nil, fmt.Errorf("%w: %w", cerrors.ErrProvider, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("%w: HTTP %d", cerrors.ErrUnauthorized, resp.StatusCode)
	case http.StatusOK, http.StatusInternalServerError:
	default:
		if sends && resp.StatusCode >= http.StatusInternalServerError {
			return nil, transmit.Unknown(ctx, fmt.Sprintf("HTTP %d", resp.StatusCode)) //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
		}
		return nil, fmt.Errorf("%w: HTTP %d", cerrors.ErrProvider, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxEnvelopeBytes+1))
	if err != nil {
		if sends {
			return nil, transmit.Unknown(ctx, "the reply cannot be read") //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
		}
		return nil, fmt.Errorf("%w: cannot read the response", cerrors.ErrProvider)
	}
	if len(data) > maxEnvelopeBytes {
		if sends {
			return nil, transmit.Unknown(ctx, "the reply is too large") //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
		}
		return nil, fmt.Errorf("%w: the response is too large", cerrors.ErrProvider)
	}
	return data, nil
}

func clampLimit(limit int) int {
	if limit < 1 {
		return 1
	}
	if limit > models.MaxSearchResults {
		return models.MaxSearchResults
	}
	return limit
}

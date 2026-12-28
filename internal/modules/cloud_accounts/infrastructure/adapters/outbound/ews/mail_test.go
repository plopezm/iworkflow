package ews

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

func respondFind(items string) responder {
	return respondSearch(items, nil)
}

// fieldURIs lists the properties a request asks for.
func fieldURIs(doc *xmlNode) []string {
	var out []string
	for _, node := range doc.findAll("FieldURI") {
		out = append(out, node.Attr["FieldURI"])
	}
	return out
}

// requestedIDs lists the item ids a request names.
func requestedIDs(doc *xmlNode) []string {
	var out []string
	for _, node := range doc.findAll("ItemId") {
		out = append(out, node.Attr["Id"])
	}
	return out
}

func TestSearchMapsItemsNewestFirst(t *testing.T) {
	t.Parallel()
	items := messageXML("AAMk-old", "Plan &amp; más", "old@contoso.com", "2026-12-20T10:00:00Z") +
		messageXML("AAMk-new", "Reunión", "new@contoso.com", "2026-12-26T09:30:00Z")
	recipients := map[string][]string{"AAMk-old": {"bob@contoso.com"}, "AAMk-new": {"bob@contoso.com"}}
	f := newEWS(t, respondSearch(items, recipients), nil)

	got, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "reunión", 10)

	require.NoError(t, err)
	require.Len(t, got.Messages, 2)
	assert.Equal(t, "AAMk-new", got.Messages[0].ID)
	assert.Equal(t, "Reunión", got.Messages[0].Subject)
	assert.Equal(t, "Bob <new@contoso.com>", got.Messages[0].From)
	assert.Equal(t, []string{"bob@contoso.com"}, got.Messages[0].To)
	assert.Equal(t, "vista previa", got.Messages[0].Snippet)
	assert.Equal(t, "AAMk-old", got.Messages[1].ID)
	assert.Equal(t, "Plan & más", got.Messages[1].Subject)
	assert.Equal(t, 2026, got.Messages[1].Date.Year())
}

func TestSearchBuildsFindItemRequestWithQuery(t *testing.T) {
	t.Parallel()
	f := newEWS(t, respondFind(""), nil)

	_, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "from:ana", 5)

	require.NoError(t, err)
	reqs := f.rec.all()
	require.Len(t, reqs, 1)
	doc := mustParse(t, reqs[0].Body)
	assert.Equal(t, "Exchange2016", doc.find("RequestServerVersion").Attr["Version"])
	require.NotNil(t, doc.find("FindItem"))
	assert.Equal(t, "5", doc.find("IndexedPageItemView").Attr["MaxEntriesReturned"])
	assert.Equal(t, "IdOnly", doc.find("BaseShape").Text)
	assert.Equal(t, "from:ana", doc.find("QueryString").Text)
}

// Exchange only accepts the Shallow, SoftDeleted and Associated traversals for FindItem: Deep is refused with a fault, so it
// must never be sent. The search covers the distinguished mail folders, not the mailbox root, which holds no mail.
func TestSearchSendsShallowTraversalOverInboxSentItemsAndDrafts(t *testing.T) {
	t.Parallel()
	f := newEWS(t, respondFind(""), nil)

	_, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", 5)

	require.NoError(t, err)
	reqs := f.rec.all()
	require.Len(t, reqs, 1)
	doc := mustParse(t, reqs[0].Body)
	find := doc.find("FindItem")
	require.NotNil(t, find)
	assert.Equal(t, "Shallow", find.Attr["Traversal"])
	assert.NotContains(t, string(reqs[0].Body), "Deep")
	var folders []string
	for _, node := range doc.findAll("DistinguishedFolderId") {
		folders = append(folders, node.Attr["Id"])
	}
	assert.Equal(t, []string{"inbox", "sentitems", "drafts"}, folders)
	assert.NotContains(t, folders, "msgfolderroot")
}

func TestSearchNeverSendsDeepTraversalWhateverTheQuery(t *testing.T) {
	t.Parallel()
	for _, query := range []string{"", "from:ana", "subject:plan"} {
		f := newEWS(t, respondFind(""), nil)
		_, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), query, 3)
		require.NoError(t, err)
		reqs := f.rec.all()
		require.Len(t, reqs, 1)
		assert.NotContains(t, string(reqs[0].Body), `Traversal="Deep"`, "query %q", query)
	}
}

func TestSearchWithEmptyQueryListsNewestOfTheMailbox(t *testing.T) {
	t.Parallel()
	f := newEWS(t, respondFind(""), nil)

	_, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", 3)

	require.NoError(t, err)
	doc := mustParse(t, f.rec.all()[0].Body)
	assert.Nil(t, doc.find("QueryString"))
	require.NotNil(t, doc.find("SortOrder"))
	assert.Equal(t, "Descending", doc.find("FieldOrder").Attr["Order"])
	assert.Equal(t, "item:DateTimeReceived", doc.find("SortOrder").find("FieldURI").Attr["FieldURI"])
}

func TestSearchClampsLimitToOneAndMaxResults(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		limit int
		want  string
	}{
		{"zero becomes one", 0, "1"},
		{"negative becomes one", -3, "1"},
		{"inside the range is kept", 7, "7"},
		{"above the maximum becomes the maximum", 1000, "50"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newEWS(t, respondFind(""), nil)

			_, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", tc.limit)

			require.NoError(t, err)
			doc := mustParse(t, f.rec.all()[0].Body)
			assert.Equal(t, tc.want, doc.find("IndexedPageItemView").Attr["MaxEntriesReturned"])
		})
	}
}

func TestSearchEscapesQueryAgainstXMLInjection(t *testing.T) {
	t.Parallel()
	f := newEWS(t, respondFind(""), nil)
	hostile := `</m:QueryString><m:Evil/><m:QueryString>`

	_, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), hostile, 5)

	require.NoError(t, err)
	doc := mustParse(t, f.rec.all()[0].Body)
	assert.Nil(t, doc.find("Evil"), "user input must not create elements")
	assert.Equal(t, hostile, doc.find("QueryString").Text)
}

func TestReadReturnsTextBodyAndRecipients(t *testing.T) {
	t.Parallel()
	item := `<m:GetItemResponse><m:ResponseMessages><m:GetItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Items>` +
		`<t:Message><t:ItemId Id="AAMk1" ChangeKey="1"/><t:Subject>Asunto</t:Subject>` +
		`<t:From><t:Mailbox><t:EmailAddress>ana@contoso.com</t:EmailAddress></t:Mailbox></t:From>` +
		`<t:ToRecipients><t:Mailbox><t:EmailAddress>bob@contoso.com</t:EmailAddress></t:Mailbox></t:ToRecipients>` +
		`<t:CcRecipients><t:Mailbox><t:EmailAddress>carol@contoso.com</t:EmailAddress></t:Mailbox></t:CcRecipients>` +
		`<t:DateTimeReceived>2026-12-26T09:30:00Z</t:DateTimeReceived>` +
		`<t:Body BodyType="Text">Hola &amp; adiós</t:Body></t:Message>` +
		`</m:Items></m:GetItemResponseMessage></m:ResponseMessages></m:GetItemResponse>`
	f := newEWS(t, func(*xmlNode) (int, string) { return http.StatusOK, envelope(item) }, nil)

	got, err := NewMail(f.srv.Client(), f.endpoint()).Read(context.Background(), "AAMk1")

	require.NoError(t, err)
	assert.Equal(t, "AAMk1", got.ID)
	assert.Equal(t, "Hola & adiós", got.Body)
	assert.Equal(t, []string{"carol@contoso.com"}, got.Cc)
	assert.Equal(t, []string{"bob@contoso.com"}, got.To)
	assert.Equal(t, "ana@contoso.com", got.From)
	doc := mustParse(t, f.rec.all()[0].Body)
	assert.Equal(t, "Text", doc.find("BodyType").Text)
	assert.Equal(t, "AAMk1", doc.find("ItemId").Attr["Id"])
}

func TestReadRejectsBodyAboveTheLimit(t *testing.T) {
	t.Parallel()
	huge := strings.Repeat("a", models.MaxTextBytes+1)
	item := `<m:GetItemResponse><m:ResponseMessages><m:GetItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Items>` +
		`<t:Message><t:ItemId Id="AAMk1" ChangeKey="1"/><t:Body BodyType="Text">` + huge + `</t:Body></t:Message>` +
		`</m:Items></m:GetItemResponseMessage></m:ResponseMessages></m:GetItemResponse>`
	f := newEWS(t, func(*xmlNode) (int, string) { return http.StatusOK, envelope(item) }, nil)

	_, err := NewMail(f.srv.Client(), f.endpoint()).Read(context.Background(), "AAMk1")

	assert.ErrorIs(t, err, cerrors.ErrTooLarge)
}

func TestReadMissingItemIsNotFound(t *testing.T) {
	t.Parallel()
	f := newEWS(t, func(*xmlNode) (int, string) { return http.StatusOK, errorResponse("GetItem", "ErrorItemNotFound") }, nil)

	_, err := NewMail(f.srv.Client(), f.endpoint()).Read(context.Background(), "gone")

	assert.ErrorIs(t, err, cerrors.ErrNotFound)
}

func TestReadEmptyIDIsNotFoundWithoutRequest(t *testing.T) {
	t.Parallel()
	f := newEWS(t, respondFind(""), nil)

	_, err := NewMail(f.srv.Client(), f.endpoint()).Read(context.Background(), "")

	assert.ErrorIs(t, err, cerrors.ErrNotFound)
	assert.Empty(t, f.rec.all())
}

func TestCreateDraftUsesSaveOnlyInDrafts(t *testing.T) {
	t.Parallel()
	draft := `<m:CreateItemResponse><m:ResponseMessages><m:CreateItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Items><t:Message><t:ItemId Id="AAMkDraft" ChangeKey="1"/></t:Message></m:Items></m:CreateItemResponseMessage></m:ResponseMessages></m:CreateItemResponse>`
	f := newEWS(t, func(*xmlNode) (int, string) { return http.StatusOK, envelope(draft) }, nil)
	msg := outgoing(t)

	id, err := NewMail(f.srv.Client(), f.endpoint()).CreateDraft(context.Background(), msg)

	require.NoError(t, err)
	assert.Equal(t, "AAMkDraft", id)
	doc := mustParse(t, f.rec.all()[0].Body)
	create := doc.find("CreateItem")
	require.NotNil(t, create)
	assert.Equal(t, "SaveOnly", create.Attr["MessageDisposition"])
	assert.Equal(t, "drafts", doc.find("DistinguishedFolderId").Attr["Id"])
	assertMessageFields(t, doc)
}

func TestSendUsesSendAndSaveCopyInSentItems(t *testing.T) {
	t.Parallel()
	sent := `<m:CreateItemResponse><m:ResponseMessages><m:CreateItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode></m:CreateItemResponseMessage></m:ResponseMessages></m:CreateItemResponse>`
	f := newEWS(t, func(*xmlNode) (int, string) { return http.StatusOK, envelope(sent) }, nil)

	err := NewMail(f.srv.Client(), f.endpoint()).Send(context.Background(), outgoing(t))

	require.NoError(t, err)
	doc := mustParse(t, f.rec.all()[0].Body)
	assert.Equal(t, "SendAndSaveCopy", doc.find("CreateItem").Attr["MessageDisposition"])
	assert.Equal(t, "sentitems", doc.find("DistinguishedFolderId").Attr["Id"])
	assertMessageFields(t, doc)
}

func TestCreateDraftOverNTLMReplaysTheBody(t *testing.T) {
	t.Parallel()
	draft := `<m:CreateItemResponse><m:ResponseMessages><m:CreateItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Items><t:Message><t:ItemId Id="AAMkNTLM" ChangeKey="1"/></t:Message></m:Items></m:CreateItemResponseMessage></m:ResponseMessages></m:CreateItemResponse>`
	f := newEWS(t, func(*xmlNode) (int, string) { return http.StatusOK, envelope(draft) }, func(h http.Handler) http.Handler {
		return newNTLMServer(h)
	})
	client := passwordClient(f.srv, fakeDomain+`\`+fakeUser, fakePassword)

	id, err := NewMail(client, f.endpoint()).CreateDraft(context.Background(), outgoing(t))

	require.NoError(t, err)
	assert.Equal(t, "AAMkNTLM", id)
	reqs := f.rec.all()
	require.Len(t, reqs, 1, "only the authenticated attempt reaches the EWS handler")
	assert.True(t, strings.HasPrefix(reqs[0].Authorization, "NTLM "))
	assertMessageFields(t, mustParse(t, reqs[0].Body))
}

func TestSearchOverBasicAuthenticates(t *testing.T) {
	t.Parallel()
	f := newEWS(t, respondFind(messageXML("AAMkB", "Hola", "a@contoso.com", "2026-12-26T09:30:00Z")), basicAuth)
	client := passwordClient(f.srv, fakeUser, fakePassword)

	got, err := NewMail(client, f.endpoint()).Search(context.Background(), "", 5)

	require.NoError(t, err)
	require.Len(t, got.Messages, 1)
	assert.Equal(t, "Hola", got.Messages[0].Subject)
}

func TestErrorMappingNeverLeaksResponseText(t *testing.T) {
	t.Parallel()
	fault := envelope(`<s:Fault><faultcode>s:Server</faultcode><faultstring>SECRET-TEXT</faultstring></s:Fault>`)
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"HTTP 401 is unauthorized", http.StatusUnauthorized, "SECRET-TEXT", cerrors.ErrUnauthorized},
		{"HTTP 403 is unauthorized", http.StatusForbidden, "SECRET-TEXT", cerrors.ErrUnauthorized},
		{"access denied is unauthorized", http.StatusOK, errorResponse("FindItem", "ErrorAccessDenied"), cerrors.ErrUnauthorized},
		{"impersonation denied is unauthorized", http.StatusOK, errorResponse("FindItem", "ErrorImpersonateUserDenied"), cerrors.ErrUnauthorized},
		{"item not found is not found", http.StatusOK, errorResponse("FindItem", "ErrorItemNotFound"), cerrors.ErrNotFound},
		{"other response code is provider", http.StatusOK, errorResponse("FindItem", "ErrorInternalServerError"), cerrors.ErrProvider},
		{"SOAP fault is provider", http.StatusInternalServerError, fault, cerrors.ErrProvider},
		{"HTTP 404 is provider, not a missing item", http.StatusNotFound, "SECRET-TEXT", cerrors.ErrProvider},
		{"unreadable body is provider", http.StatusOK, "<html>SECRET-TEXT</html>", cerrors.ErrProvider},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newEWS(t, func(*xmlNode) (int, string) { return tc.status, tc.body }, nil)

			_, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", 5)

			require.Error(t, err)
			assert.ErrorIs(t, err, tc.want)
			assert.NotContains(t, err.Error(), "SECRET-TEXT", "response text must never reach the error")
		})
	}
}

func TestResponseBodyIsBounded(t *testing.T) {
	t.Parallel()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		chunk := bytes.Repeat([]byte("a"), 64<<10)
		for i := 0; i < 160; i++ { // 10 MiB, above the envelope cap
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)

	_, err := NewMail(srv.Client(), srv.URL+"/EWS/Exchange.asmx").Search(context.Background(), "", 5)

	assert.ErrorIs(t, err, cerrors.ErrProvider)
}

func TestNewMailRefusesEndpointsThatAreNotPlainHTTPS(t *testing.T) {
	t.Parallel()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the adapter must not send a request to %s", r.URL)
	}))
	t.Cleanup(plain.Close)
	cases := map[string]string{
		"plain http":    plain.URL + "/EWS/Exchange.asmx",
		"user info":     "https://ana:" + fakePassword + "@exchange.contoso.com/EWS/Exchange.asmx",
		"no host":       "https:///EWS/Exchange.asmx",
		"not a url":     "://bad",
		"unknown":       "ftp://exchange.contoso.com/EWS",
		"with fragment": "https://exchange.contoso.com/EWS#x",
	}
	for name, endpoint := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mail := NewMail(plain.Client(), endpoint)

			_, err := mail.Search(context.Background(), "", 5)

			assert.ErrorIs(t, err, cerrors.ErrProvider)
			assert.NotContains(t, err.Error(), fakePassword)
		})
	}
}

func TestNewMailRefusesCrossHostRedirectWithoutSendingCredentials(t *testing.T) {
	t.Parallel()
	target := newEWS(t, respondFind(""), basicAuth)
	redirect := httptest.NewTLSServer(basicAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		drain(r)
		http.Redirect(w, r, target.endpoint(), http.StatusFound)
	})))
	t.Cleanup(redirect.Close)
	client := passwordClient(redirect, fakeUser, fakePassword)

	_, err := NewMail(client, redirect.URL+"/EWS/Exchange.asmx").Search(context.Background(), "", 5)

	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.Empty(t, target.rec.all(), "the other host must receive no request, so no credential")
}

func TestNewMailRefusesClientBoundToAnotherHost(t *testing.T) {
	t.Parallel()
	first := newEWS(t, respondFind(""), nil)
	second := newEWS(t, respondFind(""), nil)
	client := passwordClient(first.srv, fakeUser, fakePassword)
	_, err := NewMail(client, first.endpoint()).Search(context.Background(), "", 5)
	require.NoError(t, err)

	_, err = NewMail(client, second.endpoint()).Search(context.Background(), "", 5)

	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.Empty(t, second.rec.all())
}

func outgoing(t *testing.T) models.OutgoingMail {
	t.Helper()
	msg, err := models.NewOutgoingMail([]string{"bob@contoso.com"}, []string{"carol@contoso.com"}, []string{"dan@contoso.com"}, "Plan & más", "Hola <b>&amp;</b>")
	require.NoError(t, err)
	return msg
}

func assertMessageFields(t *testing.T, doc *xmlNode) {
	t.Helper()
	msg := doc.find("Message")
	require.NotNil(t, msg)
	assert.Equal(t, "Plan & más", msg.find("Subject").Text)
	assert.Equal(t, "Hola <b>&amp;</b>", msg.find("Body").Text)
	assert.Equal(t, "Text", msg.find("Body").Attr["BodyType"])
	assert.Equal(t, "bob@contoso.com", msg.find("ToRecipients").find("EmailAddress").Text)
	assert.Equal(t, "carol@contoso.com", msg.find("CcRecipients").find("EmailAddress").Text)
	assert.Equal(t, "dan@contoso.com", msg.find("BccRecipients").find("EmailAddress").Text)
}

// Exchange answers one FindItemResponseMessage per parent folder searched.
func TestSearchMergesTheResponseMessageOfEveryFolder(t *testing.T) {
	t.Parallel()
	message := func(items string) string {
		return `<m:FindItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:RootFolder><t:Items>` + items + `</t:Items></m:RootFolder></m:FindItemResponseMessage>`
	}
	body := envelope(`<m:FindItemResponse><m:ResponseMessages>` +
		message(messageXML("in", "a", "a@contoso.com", "2026-12-20T10:00:00Z")) +
		message(messageXML("sent", "b", "b@contoso.com", "2026-12-26T10:00:00Z")) +
		message("") + `</m:ResponseMessages></m:FindItemResponse>`)
	f := newEWS(t, func(*xmlNode) (int, string) { return http.StatusOK, body }, nil)

	got, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", 10)

	require.NoError(t, err)
	require.Len(t, got.Messages, 2)
	assert.Equal(t, "sent", got.Messages[0].ID)
	assert.Equal(t, "in", got.Messages[1].ID)
}

// Exchange does not return recipients in FindItem, so they come from one GetItem that asks for the found ids only.
func TestSearchFetchesRecipientsWithOneGetItemForTheFoundIDs(t *testing.T) {
	t.Parallel()
	items := messageXML("AAMk-old", "Plan", "old@contoso.com", "2026-12-20T10:00:00Z") +
		messageXML("AAMk-new", "Reunión", "new@contoso.com", "2026-12-26T09:30:00Z")
	recipients := map[string][]string{
		"AAMk-old": {"bob@contoso.com"},
		"AAMk-new": {"carol@contoso.com", "dan@contoso.com"},
	}
	f := newEWS(t, respondSearch(items, recipients), nil)

	got, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", 10)

	require.NoError(t, err)
	require.Len(t, got.Messages, 2)
	assert.False(t, got.RecipientsUnread, "every recipient read succeeded")
	assert.Equal(t, "AAMk-new", got.Messages[0].ID)
	assert.Equal(t, []string{"carol@contoso.com", "dan@contoso.com"}, got.Messages[0].To)
	assert.Equal(t, []string{"bob@contoso.com"}, got.Messages[1].To)
	reqs := f.rec.all()
	require.Len(t, reqs, 2, "one FindItem, then one GetItem for all the found ids")
	find := mustParse(t, reqs[0].Body)
	assert.NotContains(t, fieldURIs(find), "message:ToRecipients", "FindItem does not return recipients")
	get := mustParse(t, reqs[1].Body)
	assert.Equal(t, "IdOnly", get.find("BaseShape").Text)
	assert.Equal(t, []string{"message:ToRecipients"}, fieldURIs(get))
	assert.ElementsMatch(t, []string{"AAMk-new", "AAMk-old"}, requestedIDs(get))
}

// The recipients are an extra read: when that read fails, the search still returns its messages, without recipients.
func TestSearchKeepsItsResultsWhenTheRecipientsCannotBeRead(t *testing.T) {
	t.Parallel()
	fault := envelope(`<s:Fault><faultcode>s:Server</faultcode><faultstring>SECRET-TEXT</faultstring></s:Fault>`)
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"unreadable reply", http.StatusInternalServerError, "<html>SECRET-TEXT</html>"},
		{"SOAP fault", http.StatusInternalServerError, fault},
		{"access denied", http.StatusOK, errorResponse("GetItem", "ErrorAccessDenied")},
	}
	items := messageXML("AAMk-1", "Plan", "ana@contoso.com", "2026-12-26T09:30:00Z")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			search := respondSearch(items, nil)
			f := newEWS(t, func(doc *xmlNode) (int, string) {
				if doc.find("GetItem") != nil {
					return tc.status, tc.body
				}
				return search(doc)
			}, nil)

			got, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", 5)

			require.NoError(t, err)
			require.Len(t, got.Messages, 1)
			assert.True(t, got.RecipientsUnread, "the recipients could not be read and the result says so")
			assert.Equal(t, "AAMk-1", got.Messages[0].ID)
			assert.Equal(t, "Plan", got.Messages[0].Subject)
			assert.Empty(t, got.Messages[0].To)
		})
	}
}

// One item whose recipients are gone does not take the recipients of the other items with it.
func TestSearchRecipientsOfOneFailingItemDoNotHideTheOthers(t *testing.T) {
	t.Parallel()
	items := messageXML("AAMk-gone", "Borrado", "ana@contoso.com", "2026-12-26T09:30:00Z") +
		messageXML("AAMk-old", "Plan", "ana@contoso.com", "2026-12-20T10:00:00Z")
	getReply := envelope(`<m:GetItemResponse><m:ResponseMessages>` +
		`<m:GetItemResponseMessage ResponseClass="Error"><m:ResponseCode>ErrorItemNotFound</m:ResponseCode></m:GetItemResponseMessage>` +
		`<m:GetItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Items>` +
		`<t:Message><t:ItemId Id="AAMk-old" ChangeKey="1"/>` + toRecipients([]string{"bob@contoso.com"}) + `</t:Message>` +
		`</m:Items></m:GetItemResponseMessage></m:ResponseMessages></m:GetItemResponse>`)
	search := respondSearch(items, nil)
	f := newEWS(t, func(doc *xmlNode) (int, string) {
		if doc.find("GetItem") != nil {
			return http.StatusOK, getReply
		}
		return search(doc)
	}, nil)

	got, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", 5)

	require.NoError(t, err)
	require.Len(t, got.Messages, 2)
	assert.True(t, got.RecipientsUnread, "a message whose recipients were not read is reported")
	assert.Empty(t, got.Messages[0].To)
	assert.Equal(t, []string{"bob@contoso.com"}, got.Messages[1].To)
}

// Exchange keeps meeting requests, responses, cancellations and meeting messages in the inbox as items of their own kind.
func TestSearchIncludesMeetingItems(t *testing.T) {
	t.Parallel()
	kinds := []string{"Message", "MeetingRequest", "MeetingResponse", "MeetingCancellation", "MeetingMessage"}
	var items strings.Builder
	var want []string
	for _, kind := range kinds {
		id := "AAMk-" + kind
		items.WriteString(itemXML(kind, id, "Asunto "+kind, "ana@contoso.com", "2026-12-26T09:30:00Z"))
		want = append(want, id)
	}
	f := newEWS(t, respondSearch(items.String(), nil), nil)

	got, err := NewMail(f.srv.Client(), f.endpoint()).Search(context.Background(), "", 10)

	require.NoError(t, err)
	var ids []string
	for _, summary := range got.Messages {
		ids = append(ids, summary.ID)
	}
	assert.ElementsMatch(t, want, ids)
}

func TestReadReturnsMeetingItems(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"MeetingRequest", "MeetingResponse", "MeetingCancellation", "MeetingMessage"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			item := `<m:GetItemResponse><m:ResponseMessages><m:GetItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Items>` +
				`<t:` + kind + `><t:ItemId Id="AAMk-m" ChangeKey="1"/><t:Subject>Reunión</t:Subject><t:Body BodyType="Text">Hola &amp; adiós</t:Body></t:` + kind + `>` +
				`</m:Items></m:GetItemResponseMessage></m:ResponseMessages></m:GetItemResponse>`
			f := newEWS(t, func(*xmlNode) (int, string) { return http.StatusOK, envelope(item) }, nil)

			got, err := NewMail(f.srv.Client(), f.endpoint()).Read(context.Background(), "AAMk-m")

			require.NoError(t, err)
			assert.Equal(t, "AAMk-m", got.ID)
			assert.Equal(t, "Reunión", got.Subject)
			assert.Equal(t, "Hola & adiós", got.Body)
		})
	}
}

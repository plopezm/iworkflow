package app

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	botsmodels "iworkflow/internal/modules/bots/domain/models"
	cloudmodels "iworkflow/internal/modules/cloud_accounts/domain/models"
	cloudoutbound "iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/facade"
)

// fakeCloudMail records what the bot asked the mailbox and answers with fixed values.
type fakeCloudMail struct {
	searchQuery      string
	searchLimit      int
	omitted          int
	recipientsUnread bool
	sent             []cloudmodels.OutgoingMail
	drafts           []cloudmodels.OutgoingMail
}

func (m *fakeCloudMail) Search(_ context.Context, query string, limit int) (cloudmodels.MailSearchResult, error) {
	m.searchQuery, m.searchLimit = query, limit
	return cloudmodels.MailSearchResult{
		Messages:         []cloudmodels.MailSummary{{ID: "m-1", Subject: "Quarterly", From: "boss@example.com", Date: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}},
		Omitted:          m.omitted,
		RecipientsUnread: m.recipientsUnread,
	}, nil
}

func (m *fakeCloudMail) Read(_ context.Context, id string) (cloudmodels.MailMessage, error) {
	return cloudmodels.MailMessage{MailSummary: cloudmodels.MailSummary{ID: id, Subject: "Hi"}, Body: "body text"}, nil
}

func (m *fakeCloudMail) CreateDraft(_ context.Context, message cloudmodels.OutgoingMail) (string, error) {
	m.drafts = append(m.drafts, message)
	return "draft-1", nil
}

func (m *fakeCloudMail) Send(_ context.Context, message cloudmodels.OutgoingMail) error {
	m.sent = append(m.sent, message)
	return nil
}

// fakeCloudFiles answers the drive calls with fixed values.
type fakeCloudFiles struct {
	uploads []cloudmodels.NewFile
}

func (f *fakeCloudFiles) Search(context.Context, string, int) ([]cloudmodels.FileSummary, error) {
	return []cloudmodels.FileSummary{{ID: "f-1", Name: "plan.txt"}}, nil
}

func (f *fakeCloudFiles) ReadText(_ context.Context, id string) (cloudmodels.FileContent, error) {
	return cloudmodels.FileContent{FileSummary: cloudmodels.FileSummary{ID: id, Name: "plan.txt"}, Text: "plan"}, nil
}

func (f *fakeCloudFiles) Upload(_ context.Context, file cloudmodels.NewFile) (cloudmodels.FileSummary, error) {
	f.uploads = append(f.uploads, file)
	return cloudmodels.FileSummary{ID: "f-2", Name: file.Name()}, nil
}

// cloudFixture is the cloud access of the bot on fakes: its accounts, their mail and drive, and their secrets.
type cloudFixture struct {
	accounts []cloudmodels.Account
	mail     *fakeCloudMail
	files    *fakeCloudFiles
	secrets  []string
	opened   []string
}

func (f *cloudFixture) access() cloudAccess {
	return cloudAccess{
		listForBot: func(context.Context, string) ([]cloudmodels.Account, error) { return f.accounts, nil },
		open: func(_ context.Context, id string) (facade.Connection, error) {
			f.opened = append(f.opened, id)
			for _, account := range f.accounts {
				if account.ID() == id {
					var files cloudoutbound.Files
					if account.Kind() != cloudmodels.KindExchange {
						files = f.files
					}
					return facade.Connection{Account: account, Mail: f.mail, Files: files}, nil
				}
			}
			return facade.Connection{}, errors.New("no such account")
		},
		secrets: func(context.Context, string) ([]string, error) { return f.secrets, nil },
	}
}

func newCloudAccount(t *testing.T, id string, alias string, kind cloudmodels.Kind, auth cloudmodels.Auth, settings cloudmodels.Settings) cloudmodels.Account {
	t.Helper()
	account, err := cloudmodels.NewAccount(id, alias, kind, auth, settings)
	require.NoError(t, err)
	return account.WithConnection(true, "")
}

func gmailAccount(t *testing.T) cloudmodels.Account {
	return newCloudAccount(t, "acc-g", "gmail_work", cloudmodels.KindGoogle, cloudmodels.AuthOAuth, cloudmodels.Settings{ClientID: "c"})
}

func exchangeAccount(t *testing.T) cloudmodels.Account {
	return newCloudAccount(t, "acc-e", "exchange_pwd", cloudmodels.KindExchange, cloudmodels.AuthPassword, cloudmodels.Settings{
		EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "CORP\\bot",
	})
}

func actionNames(t *testing.T, integration botsIntegration) []string {
	t.Helper()
	var names []string
	for _, action := range integration.Actions() {
		names = append(names, action.Name())
	}
	return names
}

// botsIntegration is the adapter's view of an integration, the part the tests use.
type botsIntegration interface {
	ID() string
	Actions() []botsmodels.IntegrationAction
}

func TestEachAssignedAccountIsOneIntegrationWithItsMailAndDriveActions(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t), exchangeAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	listed, err := cloudBotSource{access: fixture.access()}.IntegrationsOf(context.Background(), "bot-1", "")
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, "gmail_work", listed[0].ID())
	assert.Equal(t, "exchange_pwd", listed[1].ID())

	assert.ElementsMatch(t,
		[]string{"mail_search", "mail_read", "mail_draft", "mail_send", "files_search", "files_read", "files_upload"},
		actionNames(t, listed[0]), "Google has Gmail and Drive")
	assert.ElementsMatch(t,
		[]string{"mail_search", "mail_read", "mail_draft", "mail_send"},
		actionNames(t, listed[1]), "an Exchange server has mail only")
}

func TestAnAccountIsListedAsConfiguredOnlyWhenConnected(t *testing.T) {
	connected := gmailAccount(t)
	disconnected := connected.WithConnection(false, "the sign-in was not completed, connect the account again")
	fixture := &cloudFixture{accounts: []cloudmodels.Account{disconnected}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}

	listed, err := cloudBotSource{access: fixture.access()}.IntegrationsOf(context.Background(), "bot-1", "")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	configured, err := listed[0].Configured(context.Background())
	require.NoError(t, err)
	assert.False(t, configured)
}

func TestTheSourceNarrowsToTheAliasItIsAskedFor(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t), exchangeAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	listed, err := cloudBotSource{access: fixture.access()}.IntegrationsOf(context.Background(), "bot-1", "exchange_pwd")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "exchange_pwd", listed[0].ID())
}

func TestTheSecretsOfAnAccountAreItsCredentialValues(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}, secrets: []string{"app-secret", "access-token"}}
	listed, err := cloudBotSource{access: fixture.access()}.IntegrationsOf(context.Background(), "bot-1", "")
	require.NoError(t, err)
	secrets, err := listed[0].(interface {
		Secrets(context.Context) ([]string, error)
	}).Secrets(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"app-secret", "access-token"}, secrets)
}

func TestMailSearchPassesTheQueryAndBoundedLimitAndReturnsJSON(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	integration := onlyCloudIntegration(t, fixture)

	out, err := integration.Execute(context.Background(), "mail_search", json.RawMessage(`{"query":"from:boss","limit":5}`))
	require.NoError(t, err)
	assert.Equal(t, "from:boss", fixture.mail.searchQuery)
	assert.Equal(t, 5, fixture.mail.searchLimit)
	assert.Contains(t, out, `"id":"m-1"`)
	assert.Contains(t, out, `"subject":"Quarterly"`)

	_, err = integration.Execute(context.Background(), "mail_search", json.RawMessage(`{"limit":500}`))
	require.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments, "a limit above the maximum is refused")
}

// The model must see when a search is incomplete: how many matches were left out, and whether some recipients were not read.
func TestMailSearchSaysWhenTheResultIsIncomplete(t *testing.T) {
	cases := []struct {
		name             string
		omitted          int
		recipientsUnread bool
	}{
		{"complete", 0, false},
		{"messages left out", 2, false},
		{"recipients not read", 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mail := &fakeCloudMail{omitted: c.omitted, recipientsUnread: c.recipientsUnread}
			fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t)}, mail: mail, files: &fakeCloudFiles{}}
			integration := onlyCloudIntegration(t, fixture)

			out, err := integration.Execute(context.Background(), "mail_search", json.RawMessage(`{"query":"from:boss"}`))
			require.NoError(t, err)
			var got struct {
				Messages         []map[string]any `json:"messages"`
				Incomplete       bool             `json:"incomplete"`
				Omitted          int              `json:"omitted"`
				RecipientsUnread bool             `json:"recipients_unread"`
			}
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			require.Len(t, got.Messages, 1, "the messages found are still returned")
			assert.Equal(t, "m-1", got.Messages[0]["id"])
			assert.Equal(t, c.omitted > 0, got.Incomplete)
			assert.Equal(t, c.omitted, got.Omitted)
			assert.Equal(t, c.recipientsUnread, got.RecipientsUnread)
		})
	}
}

func TestMailSendAndDraftRunOnlyWithValidRecipients(t *testing.T) {
	mail := &fakeCloudMail{}
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t)}, mail: mail, files: &fakeCloudFiles{}}
	integration := onlyCloudIntegration(t, fixture)

	_, err := integration.Execute(context.Background(), "mail_draft", json.RawMessage(`{"to":["ana@example.com"],"subject":"Hi","body":"text"}`))
	require.NoError(t, err)
	require.Len(t, mail.drafts, 1)
	assert.Equal(t, []string{"ana@example.com"}, mail.drafts[0].To())

	_, err = integration.Execute(context.Background(), "mail_send", json.RawMessage(`{"to":["bad address"],"subject":"Hi","body":"text"}`))
	require.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
	assert.Empty(t, mail.sent, "a refused message is never sent")
}

func TestFileUploadCreatesAFileAndReturnsItsSummary(t *testing.T) {
	files := &fakeCloudFiles{}
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t)}, mail: &fakeCloudMail{}, files: files}
	integration := onlyCloudIntegration(t, fixture)

	out, err := integration.Execute(context.Background(), "files_upload", json.RawMessage(`{"name":"notes.txt","content":"hello"}`))
	require.NoError(t, err)
	require.Len(t, files.uploads, 1)
	assert.Equal(t, "notes.txt", files.uploads[0].Name())
	assert.Contains(t, out, `"name":"notes.txt"`)
}

func TestTheResourceNamesTheRecipientsWhateverTheirOrder(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	integration := onlyCloudIntegration(t, fixture)
	shaped := regexp.MustCompile(`^[A-Za-z0-9._/@+-]{1,128}$`)

	first, err := integration.Resource("mail_send", json.RawMessage(`{"to":["ana@example.com","bo@example.com"],"subject":"A","body":"x"}`))
	require.NoError(t, err)
	reordered, err := integration.Resource("mail_send", json.RawMessage(`{"to":["bo@example.com","ana@example.com"],"subject":"B","body":"y"}`))
	require.NoError(t, err)
	other, err := integration.Resource("mail_send", json.RawMessage(`{"to":["cy@example.com"],"subject":"A","body":"x"}`))
	require.NoError(t, err)

	assert.Regexp(t, shaped, first)
	assert.Equal(t, first, reordered, "the same recipients are the same target")
	assert.NotEqual(t, first, other, "another recipient is another target, so an approval cannot be reused")
}

func TestTheResourceOfAWriteNamesTheAccountSoARecreatedAliasInheritsNoGrant(t *testing.T) {
	shaped := regexp.MustCompile(`^[A-Za-z0-9._/@+-]{1,128}$`)
	settings := cloudmodels.Settings{ClientID: "c"}
	deleted := newCloudAccount(t, "acc-old", "gmail_work", cloudmodels.KindGoogle, cloudmodels.AuthOAuth, settings)
	recreated := newCloudAccount(t, "acc-new", "gmail_work", cloudmodels.KindGoogle, cloudmodels.AuthOAuth, settings)
	before, err := newCloudIntegration(deleted, cloudAccess{})
	require.NoError(t, err)
	after, err := newCloudIntegration(recreated, cloudAccess{})
	require.NoError(t, err)

	cases := []struct {
		action string
		args   string
	}{
		{action: "mail_send", args: `{"to":["ana@example.com"],"subject":"A","body":"x"}`},
		{action: "mail_draft", args: `{"to":["ana@example.com"],"subject":"A","body":"x"}`},
		{action: "files_upload", args: `{"name":"notes.txt","content":"hello"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			oldResource, err := before.Resource(tc.action, json.RawMessage(tc.args))
			require.NoError(t, err)
			newResource, err := after.Resource(tc.action, json.RawMessage(tc.args))
			require.NoError(t, err)

			assert.Regexp(t, shaped, oldResource)
			assert.Regexp(t, shaped, newResource)
			assert.NotEqual(t, oldResource, newResource, "another account id is another target, so an allow-always grant does not carry over")
			again, err := before.Resource(tc.action, json.RawMessage(tc.args))
			require.NoError(t, err)
			assert.Equal(t, oldResource, again, "the same account and target keep the same resource")
		})
	}
}

func TestTheSummaryShowsRecipientsAndSubject(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	integration := onlyCloudIntegration(t, fixture)

	summary, err := integration.Summary("mail_send", json.RawMessage(`{"to":["ana@example.com"],"subject":"Invoice May","body":"x"}`))
	require.NoError(t, err)
	assert.Contains(t, summary, "ana@example.com")
	assert.Contains(t, summary, "Invoice May")
}

func TestTheAccountHasNoDriveActionsWhenItIsAnExchangeServer(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{exchangeAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	integration := onlyCloudIntegration(t, fixture)

	_, err := integration.Execute(context.Background(), "files_search", json.RawMessage(`{}`))
	require.ErrorIs(t, err, berrors.ErrUnknownIntegrationAction)
}

func onlyCloudIntegration(t *testing.T, fixture *cloudFixture) *cloudIntegration {
	t.Helper()
	listed, err := cloudBotSource{access: fixture.access()}.IntegrationsOf(context.Background(), "bot-1", "")
	require.NoError(t, err)
	require.NotEmpty(t, listed)
	integration, ok := listed[0].(*cloudIntegration)
	require.True(t, ok)
	return integration
}

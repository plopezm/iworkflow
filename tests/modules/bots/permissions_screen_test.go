package bots_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// requestFor makes the bot ask for a write outside its directory, as a tool does, and returns the id of the request.
func (e screenEnv) requestFor(t *testing.T, actor string, target string) guard.PendingID {
	t.Helper()
	err := e.guard.Authorize(context.Background(), guard.Request{Actor: actor, Action: guard.ActionWrite, Target: target})
	var required *guard.PermissionRequiredError
	require.True(t, errors.As(err, &required), "the bot is asked to decide: %v", err)
	return required.PendingID
}

// outsideFile is a path outside the bot's directory.
func outsideFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "notes.txt")
}

// screenSetup stores a provider and the bot "helper" with its own directory.
func screenSetup(t *testing.T) screenEnv {
	t.Helper()
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "helper", "Helper", t.TempDir(), false)
	return env
}

// The page polls its body: the container keeps its place and its polling attributes, and the answer morphs its contents.
func TestPermissionsPagePollsItsBodyWithMorphAndSync(t *testing.T) {
	env := screenSetup(t)
	page := env.render(t, env.handlers.PermissionsPage(context.Background()))

	assert.Contains(t, page, `data-bots-permissions`)
	assert.Contains(t, page, `id="bots-permissions-body"`, "the body is the element that polls")
	assert.Contains(t, page, `hx-get="/bots/permissions/panel"`, "the body polls itself")
	assert.Contains(t, page, `hx-trigger="every 3s [!document.hidden &amp;&amp; !this.classList.contains(&#39;htmx-request&#39;)], permissions-changed"`, "a hidden tab does not poll, but an answer still asks for a refresh")
	assert.Contains(t, page, `hx-swap="morph:innerHTML"`, "the poll morphs the contents, so no open control is lost")
	assert.Contains(t, page, `hx-sync="this:replace"`, "a newer fetch aborts an older one, so a late poll answer cannot bring back a decided request")
	assert.Contains(t, page, `hx-disinherit="hx-swap"`, "the controls inside do not inherit the swap")
}

// The poll answers with the body only: the container stays on the page.
func TestPermissionsPanelAnswersTheBodyOnly(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "data-bots-permissions", "the container is not repeated inside itself")
	assert.Contains(t, rec.Body.String(), "Permission requests")
	assert.NotContains(t, rec.Body.String(), "bots-permissions-status", "a good poll leaves the notice place alone")
}

// A failed read of the lists is answered out of band: the notice place shows the failure, and the body is still answered.
// Without this the poll morphs the lists to empty with no error, as if there were no requests.
func TestPollAnswersAReadFailureOutOfBand(t *testing.T) {
	env := screenSetup(t)
	_, err := env.db.ExecContext(context.Background(), "DROP TABLE bot_permission_requests")
	require.NoError(t, err)

	rec := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	answer := rec.Body.String()
	assert.Contains(t, answer, `id="bots-permissions-status"`, "the failure replaces the notice place")
	assert.Contains(t, answer, `hx-swap-oob="morph"`, "the notice place is replaced out of band")
	assert.Contains(t, answer, "no such table", "the failure is shown to the user")
	assert.Contains(t, answer, "Permission requests", "the body is still answered")
}

// A request that arrives while the screen is open shows up in the next answer of the poll, with the name of the bot.
func TestPollShowsARequestThatArrivedAfterTheScreenOpened(t *testing.T) {
	env := screenSetup(t)
	target := outsideFile(t)
	id := env.requestFor(t, "helper", target)

	rec := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `data-permission-request="`+string(id)+`"`)
	assert.Contains(t, rec.Body.String(), "Helper", "the request names the bot that asks")
	assert.Contains(t, rec.Body.String(), target)
}

// Allow once records the user's decision, grants the one request, and audits it.
func TestAllowOnceFromTheScreenGrantsOnceAndAudits(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	target := outsideFile(t)
	id := env.requestFor(t, "helper", target)

	rec := env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(id)+"/decision", url.Values{"decision": {"allow_once"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Decision recorded.")
	assert.NotContains(t, rec.Body.String(), `data-permission-request="`+string(id)+`"`, "the answered request leaves the open list")

	grant, found, err := env.permStore.Find(ctx, "helper", guard.ActionWrite, target)
	require.NoError(t, err)
	require.True(t, found)
	assert.True(t, grant.Once)
	assert.Equal(t, "user", grant.DecidedBy)
	require.NoError(t, env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionWrite, Target: target}))
	assert.Error(t, env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionWrite, Target: target}),
		"a one-time grant is spent by its first use")

	events := auditOf(t, env)
	assert.Contains(t, events, "resolved allow_once user")
}

// Allow always stays in force until the grant is revoked; deny refuses the request for good.
func TestAllowAlwaysAndDenyAreRemembered(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()

	always := outsideFile(t)
	idAlways := env.requestFor(t, "helper", always)
	env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(idAlways)+"/decision", url.Values{"decision": {"allow_always"}})
	for range 2 {
		require.NoError(t, env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionWrite, Target: always}))
	}

	denied := outsideFile(t)
	idDenied := env.requestFor(t, "helper", denied)
	env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(idDenied)+"/decision", url.Values{"decision": {"deny"}})
	err := env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionWrite, Target: denied})
	assert.ErrorIs(t, err, guard.ErrDenied, "a denied request is refused without asking again")
}

// A request answered twice is refused the second time, and the screen says so: the first decision stands.
func TestDecidingAnAnsweredRequestIsRefused(t *testing.T) {
	env := screenSetup(t)
	id := env.requestFor(t, "helper", outsideFile(t))
	first := env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(id)+"/decision", url.Values{"decision": {"deny"}})
	require.Equal(t, http.StatusOK, first.Code)

	second := env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(id)+"/decision", url.Values{"decision": {"allow_always"}})
	require.Equal(t, http.StatusOK, second.Code)
	assert.Contains(t, second.Body.String(), "already decided")
	assert.NotContains(t, second.Body.String(), "Decision recorded.")
}

// A decision the screen does not offer is refused before the book is asked, and the request stays open.
func TestUnknownDecisionIsRefusedAndTheRequestStaysOpen(t *testing.T) {
	env := screenSetup(t)
	id := env.requestFor(t, "helper", outsideFile(t))

	rec := env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(id)+"/decision", url.Values{"decision": {"allow_everything"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "invalid permission decision")
	open, err := env.permStore.Lookup(context.Background(), id)
	require.NoError(t, err)
	assert.True(t, open.Open(), "the request is still waiting for the user")
}

// A decision from another site never reaches the handler: the app's cross-site guard answers 403 and nothing changes.
func TestCrossSiteDecisionIsRefusedAndChangesNothing(t *testing.T) {
	env := screenSetup(t)
	id := env.requestFor(t, "helper", outsideFile(t))

	rec := env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(id)+"/decision", url.Values{"decision": {"allow_always"}},
		"Origin", "https://attacker.example")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	open, err := env.permStore.Lookup(context.Background(), id)
	require.NoError(t, err)
	assert.True(t, open.Open())
}

// Revoke removes the grant, audits it first, and the next use asks the user again.
func TestRevokeFromTheScreenRemovesTheGrantAndAudits(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	target := outsideFile(t)
	id := env.requestFor(t, "helper", target)
	env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(id)+"/decision", url.Values{"decision": {"allow_always"}})
	grant, found, err := env.permStore.Find(ctx, "helper", guard.ActionWrite, target)
	require.NoError(t, err)
	require.True(t, found)

	rec := env.do(t, http.MethodPost, "/bots/permissions/grants/"+grant.ID+"/revoke", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Grant revoked.")
	_, stillThere, err := env.permStore.Find(ctx, "helper", guard.ActionWrite, target)
	require.NoError(t, err)
	assert.False(t, stillThere)
	assert.Contains(t, auditOf(t, env), "revoked  user", "the revoke is in the trail, with its revoker")
	assert.Error(t, env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionWrite, Target: target}),
		"the action asks the user again")
}

// A revoke from another site is refused, and the grant stays.
func TestCrossSiteRevokeIsRefusedAndKeepsTheGrant(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	target := outsideFile(t)
	id := env.requestFor(t, "helper", target)
	env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(id)+"/decision", url.Values{"decision": {"allow_always"}})
	grant, _, err := env.permStore.Find(ctx, "helper", guard.ActionWrite, target)
	require.NoError(t, err)

	rec := env.do(t, http.MethodPost, "/bots/permissions/grants/"+grant.ID+"/revoke", nil, "Origin", "https://attacker.example")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	_, stillThere, err := env.permStore.Find(ctx, "helper", guard.ActionWrite, target)
	require.NoError(t, err)
	assert.True(t, stillThere)
}

// Revoking a grant that does not exist says so, and records the refusal.
func TestRevokingAnUnknownGrantSaysSo(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/permissions/grants/no-such-grant/revoke", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "permission grant not found")
}

// auditOf lists the events of the trail as "outcome decision decided_by", the part the tests compare.
func auditOf(t *testing.T, env screenEnv) string {
	t.Helper()
	events, err := env.audit.List(context.Background(), 100)
	require.NoError(t, err)
	out := ""
	for _, event := range events {
		out += string(event.Outcome) + " " + string(event.Decision) + " " + event.DecidedBy + "\n"
	}
	return out
}

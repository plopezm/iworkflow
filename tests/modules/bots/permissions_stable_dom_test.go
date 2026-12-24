package bots_test

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// Each request card, form and button has an id derived from the request, and each grant row has one from the grant. The
// poll morphs the rows by these ids: without them a focused button stays where it was when another row is removed, and
// Enter answers a different request.
func TestPermissionRowsHaveStableIDsDerivedFromTheirRequest(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	id := string(env.requestFor(t, "helper", outsideFile(t)))

	body := env.do(t, http.MethodGet, "/bots/permissions/panel", nil).Body.String()
	for _, want := range []string{
		`id="permission-request-` + id + `"`,
		`id="permission-actions-` + id + `"`,
		`id="permission-allow-once-` + id + `"`,
		`id="permission-allow-always-` + id + `"`,
		`id="permission-deny-` + id + `"`,
	} {
		assert.Contains(t, body, want)
	}

	require.NoError(t, env.guard.Resolve(ctx, guard.PendingID(id), guard.DecisionAllowAlways, "user"))
	grants, err := env.permStore.ListGrants(ctx, 10)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	grantID := grants[0].ID

	body = env.do(t, http.MethodGet, "/bots/permissions/panel", nil).Body.String()
	assert.Contains(t, body, `id="permission-decided-`+id+`"`, "the answered request is listed as decided")
	assert.Contains(t, body, `id="permission-grant-`+grantID+`"`, "the grant row has its own id")
	assert.Contains(t, body, `id="permission-grant-`+grantID+`-revoke"`, "the revoke button has its own id")
	assert.Contains(t, elementTag(t, body, "permission-grant-"+grantID+"-revoke"), `hx-sync="this:drop"`, "revoke has its own sync, not the body's queue")
}

// Each action is its own request with its own sync, `this:drop`: a double click sends one request (the second is dropped),
// and no answer waits behind another answer or behind the poll. A queue on the body lost answers: when the button of a
// queued answer had left the DOM, htmx dropped it and never started the rest of the queue. The poll keeps its drop on the
// body. The actions sit in a div, not a form: nothing is submitted with them.
func TestEachActionSendsIndependentlyWithItsOwnDropSync(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	page := env.render(t, env.handlers.PermissionsPage(ctx))
	assert.Contains(t, page, `id="bots-permissions-body"`)
	assert.Contains(t, elementTag(t, page, "bots-permissions-body"), `hx-sync="this:replace"`, "the body's fetches replace each other: an older one is aborted")

	id := string(env.requestFor(t, "helper", outsideFile(t)))
	body := env.do(t, http.MethodGet, "/bots/permissions/panel", nil).Body.String()
	assert.NotContains(t, body, `hx-target="#bots-permissions-body"`, "the answers do not morph the body: they only ask for its refresh")
	assert.NotContains(t, body, "<form", "the actions are not a form: nothing is submitted with them")
	assert.NotContains(t, body, ":queue", "no action waits in a queue")

	for decision, button := range map[string]string{"allow_once": "permission-allow-once-", "allow_always": "permission-allow-always-", "deny": "permission-deny-"} {
		tag := elementTag(t, body, button+id)
		assert.Contains(t, tag, `hx-sync="this:drop"`, "the button has its own drop sync")
		assert.Contains(t, tag, `hx-swap="none"`, "the answer swaps nothing: its notice comes out of band and the body refreshes on the event")
		assert.Contains(t, tag, `hx-post="/bots/permissions/requests/`+id+`/decision"`, "the button posts its own request")
		assert.Equal(t, map[string]string{"decision": decision}, hxVals(t, tag), "the decision travels with the button")
	}
}

// elementTag returns the opening tag of the element with the id.
func elementTag(t *testing.T, body string, id string) string {
	t.Helper()
	start := strings.Index(body, `id="`+id+`"`)
	require.GreaterOrEqual(t, start, 0, "the page has the element %s", id)
	end := strings.Index(body[start:], ">")
	require.GreaterOrEqual(t, end, 0)
	return body[start : start+end]
}

var hxValsAttr = regexp.MustCompile(`hx-vals="([^"]*)"`)

// hxVals decodes the hx-vals attribute of an opening tag.
func hxVals(t *testing.T, tag string) map[string]string {
	t.Helper()
	m := hxValsAttr.FindStringSubmatch(tag)
	require.NotNil(t, m, "the element carries its decision in hx-vals: %s", tag)
	var vals map[string]string
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(m[1])), &vals))
	return vals
}

// The notice of an action sits outside the body the poll replaces: the poll never clears it, and an action answers it
// out of band, so the notice stays until the next action.
func TestActionNoticeIsOutsideThePolledBody(t *testing.T) {
	env := screenSetup(t)
	id := string(env.requestFor(t, "helper", outsideFile(t)))

	rec := env.do(t, http.MethodPost, "/bots/permissions/requests/"+id+"/decision", url.Values{"decision": {"allow_once"}})
	require.Equal(t, http.StatusOK, rec.Code)
	answer := rec.Body.String()
	assert.Contains(t, answer, `id="bots-permissions-status"`)
	assert.Contains(t, answer, `hx-swap-oob="morph"`, "the notice replaces its place out of band")
	assert.Contains(t, answer, "Decision recorded.")

	poll := env.do(t, http.MethodGet, "/bots/permissions/panel", nil).Body.String()
	assert.NotContains(t, poll, "bots-permissions-status", "the poll does not carry the notice place")
	assert.NotContains(t, poll, "Decision recorded.", "the poll does not repeat the notice")

	page := env.render(t, env.handlers.PermissionsPage(context.Background()))
	status := strings.Index(page, `id="bots-permissions-status"`)
	body := strings.Index(page, `id="bots-permissions-body"`)
	require.GreaterOrEqual(t, status, 0)
	require.GreaterOrEqual(t, body, 0)
	assert.Less(t, status, body, "the notice place comes before the polled body, so it is not inside it")
}

// An answer swaps only its notice, out of band, and fires an event on the body that makes the body fetch the lists again. The
// body is the only element that morphs the lists, and the event is fired on the body itself, so the refresh still runs when
// the answering button has left the DOM. A poll never fires it.
func TestAnswersOnlyNoticeAndAskTheBodyToRefresh(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	target := outsideFile(t)
	id := env.requestFor(t, "helper", target)

	rec := env.do(t, http.MethodPost, "/bots/permissions/requests/"+string(id)+"/decision", url.Values{"decision": {"allow_always"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, `{"permissions-changed":{"target":"#bots-permissions-body"}}`, rec.Header().Get("HX-Trigger"))
	assert.Contains(t, rec.Body.String(), `hx-swap-oob="morph"`)
	assert.NotContains(t, rec.Body.String(), "Permission requests", "the answer does not carry the lists")
	assert.NotContains(t, rec.Body.String(), `id="bots-permissions-body"`)

	// A refused answer asks for the refresh too: the lists then show what the server has.
	rec = env.do(t, http.MethodPost, "/bots/permissions/requests/no-such-request/decision", url.Values{"decision": {"allow_once"}})
	assert.Equal(t, `{"permissions-changed":{"target":"#bots-permissions-body"}}`, rec.Header().Get("HX-Trigger"))

	grant, found, err := env.permStore.Find(ctx, "helper", guard.ActionWrite, target)
	require.NoError(t, err)
	require.True(t, found)
	rec = env.do(t, http.MethodPost, "/bots/permissions/grants/"+grant.ID+"/revoke", nil)
	assert.Equal(t, `{"permissions-changed":{"target":"#bots-permissions-body"}}`, rec.Header().Get("HX-Trigger"))
	assert.NotContains(t, rec.Body.String(), "Permission requests")

	poll := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	assert.Empty(t, poll.Header().Get("HX-Trigger"), "a poll never asks for a refresh")
}

// A refused answer is an out-of-band answer too: the place of the notice is replaced even when there is no notice text.
func TestActionAnswerAlwaysReplacesTheNoticePlace(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/permissions/requests/no-such-request/decision", url.Values{"decision": {"allow_once"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `id="bots-permissions-status"`)
	assert.Contains(t, rec.Body.String(), `hx-swap-oob="morph"`)
}

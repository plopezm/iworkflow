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
		`id="permission-form-` + id + `"`,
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
	assert.Contains(t, elementTag(t, body, "permission-grant-"+grantID+"-revoke"), `hx-sync="#bots-permissions-body:queue all"`, "revoke queues with the other answers")
}

// The poll and the actions share one sync queue: the body. The poll is dropped while an answer is pending. Every action
// queues with `queue all`: a plain queue keeps only the last waiting answer, so an earlier decision would never be sent.
// Each button is its own request: it carries the path and its decision in hx-vals, so a request that waits in the queue
// still sends its decision after its button has lost the focus.
func TestPollAndActionsShareOneSyncQueueOnTheBody(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	page := env.render(t, env.handlers.PermissionsPage(ctx))
	assert.Contains(t, page, `id="bots-permissions-body"`)
	assert.Contains(t, page, `hx-sync="#bots-permissions-body:drop"`, "the poll is dropped while an answer is pending")

	id := string(env.requestFor(t, "helper", outsideFile(t)))
	body := env.do(t, http.MethodGet, "/bots/permissions/panel", nil).Body.String()
	assert.Contains(t, body, `hx-sync="#bots-permissions-body:queue all"`, "every answer queues, none is replaced")
	assert.Contains(t, body, `hx-target="#bots-permissions-body"`, "the answers replace the body the poll replaces")
	assert.NotContains(t, body, `hx-sync="this:`, "no action keeps a queue of its own")
	assert.NotContains(t, body, `hx-sync="#bots-permissions-body:queue"`, "the plain queue loses answers")

	for decision, button := range map[string]string{"allow_once": "permission-allow-once-", "allow_always": "permission-allow-always-", "deny": "permission-deny-"} {
		tag := elementTag(t, body, button+id)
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
	assert.Contains(t, answer, `hx-swap-oob="true"`, "the notice replaces its place out of band")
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

// A refused answer is an out-of-band answer too: the place of the notice is replaced even when there is no notice text.
func TestActionAnswerAlwaysReplacesTheNoticePlace(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/permissions/requests/no-such-request/decision", url.Values{"decision": {"allow_once"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `id="bots-permissions-status"`)
	assert.Contains(t, rec.Body.String(), `hx-swap-oob="true"`)
}

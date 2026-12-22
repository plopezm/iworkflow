package inbound

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/relay_nodes/application"
	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/models"
)

const fingerprint string = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

var now time.Time = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

type fakeAdd struct {
	got []application.AddNodeInput
	err error
}

func (f *fakeAdd) Execute(_ context.Context, in application.AddNodeInput) (models.Node, error) {
	f.got = append(f.got, in)
	return models.Node{}, f.err
}

type fakeList struct{ nodes []models.Node }

func (f *fakeList) Execute(context.Context) ([]models.Node, error) { return f.nodes, nil }

type fakeRemove struct {
	ids []string
	err error
}

func (f *fakeRemove) Execute(_ context.Context, id string) error {
	f.ids = append(f.ids, id)
	return f.err
}

type fakeEnable struct {
	calls map[string]bool
	err   error
}

func (f *fakeEnable) Execute(_ context.Context, id string, enabled bool) error {
	if f.calls == nil {
		f.calls = map[string]bool{}
	}
	f.calls[id] = enabled
	return f.err
}

type fakeCheck struct {
	statuses []models.Status
	err      error
	calls    int
}

func (f *fakeCheck) Execute(context.Context) ([]models.Status, error) {
	f.calls++
	return f.statuses, f.err
}

// fakeMaster answers the master fingerprint the card shows, or the error of the identity read (ErrMasterIdentityMissing
// when the identity is not loaded).
type fakeMaster struct {
	fingerprint string
	err         error
}

func (f *fakeMaster) Execute(context.Context) (string, error) {
	return f.fingerprint, f.err
}

type fixture struct {
	add    *fakeAdd
	list   *fakeList
	remove *fakeRemove
	enable *fakeEnable
	check  *fakeCheck
	master *fakeMaster
	router http.Handler
}

const masterFingerprint string = "aa11bb22cc33dd44ee55ff6600112233445566778899aabbccddeeff00112233"

func newFixture(t *testing.T, nodes ...models.Node) *fixture {
	t.Helper()
	f := &fixture{add: &fakeAdd{}, list: &fakeList{nodes: nodes}, remove: &fakeRemove{}, enable: &fakeEnable{}, check: &fakeCheck{}, master: &fakeMaster{fingerprint: masterFingerprint}}
	router := chi.NewRouter()
	NewHandlers(UseCases{Add: f.add, List: f.list, Remove: f.remove, SetEnabled: f.enable, Check: f.check, Master: f.master}).Mount(router)
	f.router = router
	return f
}

func node(t *testing.T, id string, name string, address string, enabled bool) models.Node {
	t.Helper()
	n, err := models.NewNode(id, name, address, fingerprint, enabled, now)
	require.NoError(t, err)
	return n
}

func post(router http.Handler, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func get(router http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestCardShowsTheFormAndAnAutoRefreshingListThatMorphs(t *testing.T) {
	f := newFixture(t, node(t, "n1", "build box", "10.0.0.5:9443", true))

	rec := get(f.router, "/relay/nodes")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `hx-get="/relay/nodes/list"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, body, `hx-sync="this:replace"`)
	assert.Contains(t, body, `hx-disinherit="hx-swap"`)
	assert.Contains(t, body, `name="fingerprint"`)
	assert.Contains(t, body, "build box")
}

func TestListRendersOneRowPerNodeWithItsState(t *testing.T) {
	f := newFixture(t, node(t, "n1", "box", "h:1", true), node(t, "n2", "old", "h:2", false))
	f.check.statuses = []models.Status{
		{NodeID: "n1", State: models.StateUntrusted, Detail: "pin"},
		{NodeID: "n2", State: models.StateRevoked},
	}

	rec := get(f.router, "/relay/nodes/list")

	body := rec.Body.String()
	assert.Contains(t, body, `data-node-id="n1"`)
	assert.Contains(t, body, `data-node-state="untrusted"`)
	assert.Contains(t, body, `data-node-state="revoked"`)
	assert.Contains(t, body, `id="relay-node-n1"`)
}

func TestAddPassesTheFormToTheUseCaseAndRerendersTheCard(t *testing.T) {
	f := newFixture(t)

	rec := post(f.router, "/relay/nodes", url.Values{"name": {"box"}, "address": {"h:9"}, "fingerprint": {fingerprint}})

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []application.AddNodeInput{{Name: "box", Address: "h:9", Fingerprint: fingerprint}}, f.add.got)
}

func TestAddShowsTheValidationErrorAndKeepsWhatWasTyped(t *testing.T) {
	cases := map[string]error{
		"invalid-address":     nerrors.ErrInvalidAddress,
		"invalid-fingerprint": nerrors.ErrInvalidFingerprint,
		"invalid-name":        nerrors.ErrInvalidName,
		"duplicate":           nerrors.ErrDuplicate,
		"failed":              nerrors.ErrRepository,
	}
	for key, cause := range cases {
		t.Run(key, func(t *testing.T) {
			f := newFixture(t)
			f.add.err = cause

			rec := post(f.router, "/relay/nodes", url.Values{"name": {"typed"}, "address": {"h:9"}, "fingerprint": {"abc"}})

			body := rec.Body.String()
			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, body, `data-relay-error="`+key+`"`)
			assert.Contains(t, body, `value="typed"`)
		})
	}
}

func TestRemoveAndEnableCallTheUseCasesAndRerenderTheCard(t *testing.T) {
	f := newFixture(t)

	assert.Equal(t, http.StatusOK, post(f.router, "/relay/nodes/n1/delete", nil).Code)
	assert.Equal(t, []string{"n1"}, f.remove.ids)

	assert.Equal(t, http.StatusOK, post(f.router, "/relay/nodes/n2/enabled", url.Values{"enabled": {"false"}}).Code)
	assert.Equal(t, map[string]bool{"n2": false}, f.enable.calls)
	assert.Equal(t, http.StatusOK, post(f.router, "/relay/nodes/n2/enabled", url.Values{"enabled": {"true"}}).Code)
	assert.True(t, f.enable.calls["n2"])
}

func TestEnableRejectsAnUnknownValueWithoutCallingTheUseCase(t *testing.T) {
	f := newFixture(t)

	rec := post(f.router, "/relay/nodes/n1/enabled", url.Values{"enabled": {"maybe"}})

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Empty(t, f.enable.calls)
}

func TestRemoveOfAMissingNodeStillRerendersTheCard(t *testing.T) {
	f := newFixture(t)
	f.remove.err = nerrors.ErrNotFound

	rec := post(f.router, "/relay/nodes/ghost/delete", nil)

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestActionsAndTheCardNeverWaitForAProbe(t *testing.T) {
	f := newFixture(t, node(t, "n1", "box", "h:1", true))

	get(f.router, "/relay/nodes")
	post(f.router, "/relay/nodes", url.Values{"name": {"x"}, "address": {"h:9"}, "fingerprint": {fingerprint}})
	post(f.router, "/relay/nodes/n1/delete", nil)
	post(f.router, "/relay/nodes/n1/enabled", url.Values{"enabled": {"false"}})
	assert.Zero(t, f.check.calls)

	get(f.router, "/relay/nodes/list")
	assert.Equal(t, 1, f.check.calls)
}

// newLoggedRouter mounts the card on a router whose handlers log into the returned buffer.
func newLoggedRouter(t *testing.T, f *fixture) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	router := chi.NewRouter()
	NewHandlers(UseCases{Add: f.add, List: f.list, Remove: f.remove, SetEnabled: f.enable, Check: f.check, Master: f.master}).WithLogger(logger).Mount(router)
	return router, &logs
}

func TestFailedProbePassLogsAWarningAndTheListStillRenders(t *testing.T) {
	f := newFixture(t, node(t, "n1", "box", "h:1", true))
	f.check.err = errors.New("probe pass broke")
	router, logs := newLoggedRouter(t, f)

	rec := get(router, "/relay/nodes/list")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `data-node-id="n1"`)
	assert.Contains(t, logs.String(), "level=WARN")
	assert.Contains(t, logs.String(), "probe pass broke")
}

func TestStorageFailureOfAnActionLogsAnError(t *testing.T) {
	cases := map[string]struct {
		path string
		form url.Values
		arm  func(f *fixture)
	}{
		"add": {
			path: "/relay/nodes",
			form: url.Values{"name": {"box"}, "address": {"h:9"}, "fingerprint": {fingerprint}},
			arm:  func(f *fixture) { f.add.err = nerrors.ErrRepository },
		},
		"remove": {
			path: "/relay/nodes/n1/delete",
			arm:  func(f *fixture) { f.remove.err = nerrors.ErrRepository },
		},
		"enabled": {
			path: "/relay/nodes/n1/enabled",
			form: url.Values{"enabled": {"true"}},
			arm:  func(f *fixture) { f.enable.err = nerrors.ErrRepository },
		},
	}
	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tt.arm(f)
			router, logs := newLoggedRouter(t, f)

			rec := post(router, tt.path, tt.form)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, logs.String(), "level=ERROR")
		})
	}
}

func TestValidationErrorsAreNotLoggedAsStorageFailures(t *testing.T) {
	f := newFixture(t)
	f.add.err = nerrors.ErrInvalidName
	router, logs := newLoggedRouter(t, f)

	post(router, "/relay/nodes", url.Values{"name": {""}, "address": {"h:9"}, "fingerprint": {fingerprint}})

	assert.NotContains(t, logs.String(), "level=ERROR")
}

// A card built without the master identity use case still renders its rows, and says the fingerprint is unavailable.
func TestCardRendersWithoutAMasterIdentityUseCase(t *testing.T) {
	f := newFixture(t, node(t, "n1", "box", "h:1", true))
	router := chi.NewRouter()
	NewHandlers(UseCases{List: f.list, Check: f.check}).Mount(router)

	rec := get(router, "/relay/nodes")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "box")
	assert.Contains(t, rec.Body.String(), `data-relay-master-unavailable`)
}

// An identity that is not loaded is the expected state of this PC, not a fault: the card renders its rows and logs the
// state at Debug, not as a Warn on every render.
func TestNotLoadedMasterIdentityLogsAtDebugAndTheRowsStillRender(t *testing.T) {
	f := newFixture(t, node(t, "n1", "box", "h:1", true))
	f.master.err = nerrors.ErrMasterIdentityMissing
	router, logs := newLoggedRouter(t, f)

	rec := get(router, "/relay/nodes")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "box")
	assert.Contains(t, rec.Body.String(), `data-relay-master-unavailable`)
	assert.Contains(t, logs.String(), "level=DEBUG")
	assert.Contains(t, logs.String(), "relay master identity not loaded")
	assert.NotContains(t, logs.String(), "level=WARN")
}

// A failed read of the identity is a real fault: it is logged at Warn and the card still renders its rows.
func TestMasterIdentityReadFailureLogsAWarningAndTheRowsStillRender(t *testing.T) {
	f := newFixture(t, node(t, "n1", "box", "h:1", true))
	f.master.err = errors.New("identity read broke")
	router, logs := newLoggedRouter(t, f)

	rec := get(router, "/relay/nodes")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "box")
	assert.Contains(t, rec.Body.String(), `data-relay-master-unavailable`)
	assert.Contains(t, logs.String(), "level=WARN")
	assert.Contains(t, logs.String(), "identity read broke")
}

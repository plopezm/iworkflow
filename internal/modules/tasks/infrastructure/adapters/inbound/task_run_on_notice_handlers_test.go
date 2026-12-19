package inbound_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	httpinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
)

// runOnWorktree answers DirtyTree with dirty (or err) and records the repositories it was asked about; the other
// methods come from the embedded nil interface.
type runOnWorktree struct {
	outbound.Worktree
	dirty bool
	err   error
	asked []string
}

func (w *runOnWorktree) DirtyTree(_ context.Context, repo string) (bool, error) {
	w.asked = append(w.asked, repo)
	return w.dirty, w.err
}

// runOnGet serves target on the mounted board handlers with the workspace w1 at /repos/api.
func runOnGet(t *testing.T, worktree *runOnWorktree, target string) string {
	t.Helper()
	workspaces := sidebarWorkspaces{refs: []models.WorkspaceRef{{ID: "w1", Name: "api", Path: "/repos/api"}}}
	lifecycle := application.NewTaskLifecycle(lazyTasks{}, nil, lazyWorkspaceFinder{workspaces}, time.Now)
	uc := httpinbound.BoardUseCases{DirtyWorkspace: application.NewWorkspaceDirty(lifecycle, worktree)}
	router := chi.NewRouter()
	httpinbound.NewBoardHandlers(uc, time.Now).Mount(router)
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})
	req := httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

// A node with a dirty local repository shows the warning and the no-push notice; the check reads the repository of
// the workspace the form names.
func TestRunOnNoticeWarnsWhenTheNodeRunsAndTheWorkspaceIsDirty(t *testing.T) {
	t.Parallel()
	worktree := &runOnWorktree{dirty: true}

	body := runOnGet(t, worktree, "/board/tasks/run-on-notice?scope=abc123&node_id=node-ana&workspace_id=w1")

	assert.Contains(t, body, "The local repository has uncommitted changes")
	assert.Contains(t, body, "The agent on the node cannot push")
	assert.Equal(t, []string{"/repos/api"}, worktree.asked)
}

// A clean repository gets only the no-push notice.
func TestRunOnNoticeOnlyNotesThePushWhenTheWorkspaceIsClean(t *testing.T) {
	t.Parallel()
	worktree := &runOnWorktree{dirty: false}

	body := runOnGet(t, worktree, "/board/tasks/run-on-notice?scope=abc123&node_id=node-ana&workspace_id=w1")

	assert.NotContains(t, body, "uncommitted changes")
	assert.Contains(t, body, "The agent on the node cannot push")
}

// This PC: neither notice shows and the local repository is not read at all.
func TestRunOnNoticeShowsNothingForThisPC(t *testing.T) {
	t.Parallel()
	worktree := &runOnWorktree{dirty: true}

	body := runOnGet(t, worktree, "/board/tasks/run-on-notice?scope=abc123&node_id=&workspace_id=w1")

	assert.NotContains(t, body, "uncommitted changes")
	assert.NotContains(t, body, "cannot push")
	assert.Empty(t, worktree.asked, "a task on this PC does not check the repository for the node")
}

// A node chosen before the workspace is: no warning, and no check; the no-push notice still shows.
func TestRunOnNoticeWithoutAWorkspaceOnlyNotesThePush(t *testing.T) {
	t.Parallel()
	worktree := &runOnWorktree{dirty: true}

	body := runOnGet(t, worktree, "/board/tasks/run-on-notice?scope=abc123&node_id=node-ana")

	assert.NotContains(t, body, "uncommitted changes")
	assert.Contains(t, body, "The agent on the node cannot push")
	assert.Empty(t, worktree.asked)
}

// A failed check is logged and the notice shows without the warning: the warning never blocks the form, and the
// failure text does not reach the page.
func TestRunOnNoticeSurvivesAFailedDirtyCheck(t *testing.T) {
	t.Parallel()
	worktree := &runOnWorktree{err: errors.New("git broke")}

	body := runOnGet(t, worktree, "/board/tasks/run-on-notice?scope=abc123&node_id=node-ana&workspace_id=w1")

	assert.NotContains(t, body, "uncommitted changes")
	assert.NotContains(t, body, "git broke")
	assert.Contains(t, body, "The agent on the node cannot push")
}

// The edit page names its workspace in the path, and the refreshed notice keeps it and swaps itself with a morph
// without a load trigger.
func TestRunOnNoticeKeepsTheFixedWorkspaceAndMorphsItself(t *testing.T) {
	t.Parallel()
	worktree := &runOnWorktree{dirty: true}

	body := runOnGet(t, worktree, "/board/tasks/run-on-notice?scope=abc123&node_id=node-ana&fixed_workspace_id=w1")

	assert.Equal(t, []string{"/repos/api"}, worktree.asked)
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, body, `fixed_workspace_id=w1`)
	assert.NotContains(t, body, `hx-trigger="load`, "a refreshed notice never asks on load")
}

// When a request carries both a fixed workspace and a workspace select value, the fixed one (the task's own) is the
// one checked: the select's workspace w2 is unknown here, so reading it would fail and leave the repository unasked.
func TestRunOnNoticeFixedWorkspaceWinsOverTheSelectValue(t *testing.T) {
	t.Parallel()
	worktree := &runOnWorktree{dirty: true}

	body := runOnGet(t, worktree, "/board/tasks/run-on-notice?scope=abc123&node_id=node-ana&fixed_workspace_id=w1&workspace_id=w2")

	assert.Equal(t, []string{"/repos/api"}, worktree.asked, "the check reads the fixed workspace, not the select's")
	assert.Contains(t, body, "The local repository has uncommitted changes")
}

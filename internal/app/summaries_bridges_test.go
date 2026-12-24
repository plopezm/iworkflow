package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agentsettingsmodels "iworkflow/internal/modules/agent_settings/domain/models"
	codehostingmodels "iworkflow/internal/modules/code_hosting/domain/models"
	jiramodels "iworkflow/internal/modules/jira/domain/models"
	summariesoutbound "iworkflow/internal/modules/summaries/domain/ports/outbound"
	hooksoutbound "iworkflow/internal/modules/task_hooks/domain/ports/outbound"
	taskserrors "iworkflow/internal/modules/tasks/domain/errors"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	workspaceserrors "iworkflow/internal/modules/workspaces/domain/errors"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
)

type fakeActiveTasks struct {
	tasks []tasksmodels.Task
	err   error
}

func (f fakeActiveTasks) Execute(context.Context, *string) ([]tasksmodels.Task, error) {
	return f.tasks, f.err
}

// fakeDoneTasks serves the given pages in order and records the offsets it was asked for.
type fakeDoneTasks struct {
	pages   [][]tasksmodels.Task
	offsets []int64
}

func (f *fakeDoneTasks) Execute(_ context.Context, _ *string, limit int64, offset int64) ([]tasksmodels.Task, error) {
	f.offsets = append(f.offsets, offset)
	index := int(offset / limit)
	if index >= len(f.pages) {
		return nil, nil
	}
	return f.pages[index], nil
}

// fakeWorkspaces knows the workspaces of paths; any other id is not found.
type fakeWorkspaces struct {
	paths map[uuid.UUID]string
}

func (f fakeWorkspaces) Execute(_ context.Context, id workspacesmodels.WorkspaceID) (workspacesmodels.Workspace, error) {
	path, ok := f.paths[id.UUID()]
	if !ok {
		return workspacesmodels.Workspace{}, workspaceserrors.NotFound("")
	}
	return workspacesmodels.Workspace{ID: id, Path: path}, nil
}

type fakeJiraIssue struct {
	issue       *jiramodels.Issue
	err         error
	block       bool
	deadline    time.Time
	hasDeadline bool
}

func (f *fakeJiraIssue) Execute(ctx context.Context, _ string) (*jiramodels.Issue, error) {
	f.deadline, f.hasDeadline = ctx.Deadline()
	if f.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f.issue, f.err
}

type fakeMergeRequest struct {
	status *codehostingmodels.MergeRequestStatus
	err    error
}

func (f *fakeMergeRequest) Execute(context.Context, string) (*codehostingmodels.MergeRequestStatus, error) {
	return f.status, f.err
}

func summariesTask(workspaceID uuid.UUID, worktree string, updated time.Time) tasksmodels.Task {
	return tasksmodels.Task{
		ID:           tasksmodels.TaskIDFromUUID(uuid.New()),
		WorkspaceID:  workspaceID.String(),
		Title:        "title",
		Prompt:       "prompt",
		Status:       tasksmodels.StatusRunning,
		WorktreePath: worktree,
		UpdatedAt:    updated,
	}
}

func TestSummariesLinkResolutionOrder(t *testing.T) {
	t.Parallel()
	jiraIssue := &jiramodels.Issue{Remote: jiramodels.RemoteIssue{Key: "PROJ-1", URL: "https://jira.example/browse/PROJ-1"}}
	mergeRequest := &codehostingmodels.MergeRequestStatus{MergeRequest: codehostingmodels.MergeRequest{IID: 7, WebURL: "https://git.example/mr/7"}}
	jiraFails := errors.New("jira down")
	mergeFails := errors.New("gitlab down")
	tests := map[string]struct {
		jira    *fakeJiraIssue
		merge   *fakeMergeRequest
		want    summariesoutbound.Link
		wantErr bool
	}{
		"jira issue wins over the merge request": {
			jira:  &fakeJiraIssue{issue: jiraIssue},
			merge: &fakeMergeRequest{status: mergeRequest},
			want:  summariesoutbound.Link{Label: "PROJ-1", URL: "https://jira.example/browse/PROJ-1"},
		},
		"no jira issue falls back to the merge request": {
			jira:  &fakeJiraIssue{},
			merge: &fakeMergeRequest{status: mergeRequest},
			want:  summariesoutbound.Link{Label: "MR", URL: "https://git.example/mr/7"},
		},
		"jira error falls through to the merge request": {
			jira:  &fakeJiraIssue{err: jiraFails},
			merge: &fakeMergeRequest{status: mergeRequest},
			want:  summariesoutbound.Link{Label: "MR", URL: "https://git.example/mr/7"},
		},
		"merge request error falls through to nothing": {
			jira:  &fakeJiraIssue{},
			merge: &fakeMergeRequest{err: mergeFails},
			want:  summariesoutbound.Link{},
		},
		"no link at all is the zero link without error": {
			jira:  &fakeJiraIssue{},
			merge: &fakeMergeRequest{},
			want:  summariesoutbound.Link{},
		},
		"both failing is the zero link without error": {
			jira:  &fakeJiraIssue{err: jiraFails},
			merge: &fakeMergeRequest{err: mergeFails},
			want:  summariesoutbound.Link{},
		},
		"a merge request without web url is no link": {
			jira:  &fakeJiraIssue{},
			merge: &fakeMergeRequest{status: &codehostingmodels.MergeRequestStatus{}},
			want:  summariesoutbound.Link{},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resolver := newSummariesLinkResolver(tc.jira, tc.merge)
			link, err := resolver.Resolve(context.Background(), uuid.NewString())
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, link)
		})
	}
}

func TestSummariesLinkLookupIsBoundedByTenSeconds(t *testing.T) {
	t.Parallel()
	jira := &fakeJiraIssue{}
	merge := &fakeMergeRequest{}
	_, err := newSummariesLinkResolver(jira, merge).Resolve(context.Background(), uuid.NewString())
	require.NoError(t, err)
	require.True(t, jira.hasDeadline, "the jira lookup must carry a deadline")
	remaining := time.Until(jira.deadline)
	assert.LessOrEqual(t, remaining, summariesLinkTimeout)
	assert.Greater(t, remaining, summariesLinkTimeout-time.Second)
}

func TestSummariesLinkTimeoutFallsThroughToMergeRequest(t *testing.T) {
	t.Parallel()
	mergeRequest := &codehostingmodels.MergeRequestStatus{MergeRequest: codehostingmodels.MergeRequest{WebURL: "https://git.example/mr/9"}}
	resolver := newSummariesLinkResolver(&fakeJiraIssue{block: true}, &fakeMergeRequest{status: mergeRequest})
	resolver.timeout = 20 * time.Millisecond

	start := time.Now()
	link, err := resolver.Resolve(context.Background(), uuid.NewString())
	require.NoError(t, err)
	assert.Equal(t, summariesoutbound.Link{Label: "MR", URL: "https://git.example/mr/9"}, link)
	assert.Less(t, time.Since(start), 5*time.Second, "a hung lookup must not hold the summary")
}

func TestSummariesTaskDirectory(t *testing.T) {
	t.Parallel()
	existing := t.TempDir()
	missing := filepath.Join(t.TempDir(), "gone")
	workspaceID := uuid.New()
	unknownWorkspace := uuid.New()
	tests := map[string]struct {
		worktree  string
		wsPath    string
		workspace uuid.UUID
		wantDir   string
		wantKept  bool
	}{
		"existing worktree wins": {
			worktree: existing, wsPath: t.TempDir(), workspace: workspaceID, wantDir: existing, wantKept: true,
		},
		"missing worktree falls back to the workspace path": {
			worktree: missing, wsPath: existing, workspace: workspaceID, wantDir: existing, wantKept: true,
		},
		"backlog task without worktree uses the workspace path": {
			worktree: "", wsPath: existing, workspace: workspaceID, wantDir: existing, wantKept: true,
		},
		"no folder at all is skipped": {
			worktree: "", wsPath: missing, workspace: workspaceID, wantKept: false,
		},
		"unknown workspace without worktree is skipped": {
			worktree: "", wsPath: existing, workspace: unknownWorkspace, wantKept: false,
		},
		"unknown workspace with an existing worktree is kept": {
			worktree: existing, wsPath: existing, workspace: unknownWorkspace, wantDir: existing, wantKept: true,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := &summariesTaskSource{
				active:     fakeActiveTasks{tasks: []tasksmodels.Task{summariesTask(tc.workspace, tc.worktree, time.Now())}},
				done:       &fakeDoneTasks{},
				workspaces: fakeWorkspaces{paths: map[uuid.UUID]string{workspaceID: tc.wsPath}},
			}

			infos, err := source.List(context.Background())
			require.NoError(t, err)
			if !tc.wantKept {
				assert.Empty(t, infos)
				return
			}
			require.Len(t, infos, 1)
			assert.Equal(t, tc.wantDir, infos[0].Dir)
		})
	}
}

func TestSummariesListReadsEveryPageOfFinishedTasks(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	workspaceID := uuid.New()
	page := make([]tasksmodels.Task, 0, summariesPageSize)
	for range summariesPageSize {
		page = append(page, summariesTask(workspaceID, folder, time.Now()))
	}
	done := &fakeDoneTasks{pages: [][]tasksmodels.Task{page, {summariesTask(workspaceID, folder, time.Now()), summariesTask(workspaceID, folder, time.Now())}}}
	source := &summariesTaskSource{
		active:     fakeActiveTasks{tasks: []tasksmodels.Task{summariesTask(workspaceID, folder, time.Now())}},
		done:       done,
		workspaces: fakeWorkspaces{},
	}

	infos, err := source.List(context.Background())
	require.NoError(t, err)
	assert.Len(t, infos, 1+int(summariesPageSize)+2)
	assert.Equal(t, []int64{0, summariesPageSize}, done.offsets)
}

func TestSummariesListSkipsAPathThatIsAFile(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(folder, "file"), []byte("x"), 0o600))
	workspaceID := uuid.New()
	source := &summariesTaskSource{
		active:     fakeActiveTasks{tasks: []tasksmodels.Task{summariesTask(workspaceID, filepath.Join(folder, "file"), time.Now())}},
		done:       &fakeDoneTasks{},
		workspaces: fakeWorkspaces{},
	}

	infos, err := source.List(context.Background())
	require.NoError(t, err)
	assert.Empty(t, infos, "a file is not a folder an agent can run in")
}

type fakeGetTask struct {
	task tasksmodels.Task
	err  error
}

func (f fakeGetTask) Execute(context.Context, tasksmodels.TaskID) (tasksmodels.Task, error) {
	return f.task, f.err
}

func TestSummariesGetReturnsTheTaskWithItsFolder(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	task := summariesTask(uuid.New(), folder, time.Now())
	source := &summariesTaskSource{get: fakeGetTask{task: task}, workspaces: fakeWorkspaces{}}

	info, found, err := source.Get(context.Background(), task.ID.String())

	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, task.ID.String(), info.ID)
	assert.Equal(t, folder, info.Dir)
}

func TestSummariesGetTaskWithoutFolderHasNoDir(t *testing.T) {
	t.Parallel()
	task := summariesTask(uuid.New(), "", time.Now())
	source := &summariesTaskSource{get: fakeGetTask{task: task}, workspaces: fakeWorkspaces{}}

	info, found, err := source.Get(context.Background(), task.ID.String())

	require.NoError(t, err)
	require.True(t, found)
	assert.Empty(t, info.Dir)
}

func TestSummariesGetUnknownOrMalformedTaskIsNotFound(t *testing.T) {
	t.Parallel()
	source := &summariesTaskSource{get: fakeGetTask{err: taskserrors.NotFound("")}, workspaces: fakeWorkspaces{}}

	_, found, err := source.Get(context.Background(), uuid.NewString())
	require.NoError(t, err)
	assert.False(t, found)

	_, found, err = source.Get(context.Background(), "not-a-uuid")
	require.NoError(t, err)
	assert.False(t, found)
}

// The tasks module returns NotFound carrying the real identifier of the task, possibly wrapped; that is still not found.
func TestSummariesGetNotFoundCarryingTheRealTaskIDIsNotFound(t *testing.T) {
	t.Parallel()
	taskID := uuid.New()
	notFound := taskserrors.NotFound(taskID.String())
	tests := map[string]error{
		"bare":    notFound,
		"wrapped": fmt.Errorf("load task %s: %w", taskID, notFound),
	}
	for name, loadErr := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := &summariesTaskSource{get: fakeGetTask{err: loadErr}, workspaces: fakeWorkspaces{}}

			info, found, err := source.Get(context.Background(), taskID.String())

			require.NoError(t, err)
			assert.False(t, found)
			assert.Empty(t, info.ID)
		})
	}
}

func TestSummariesGetReturnsLoadFailures(t *testing.T) {
	t.Parallel()
	source := &summariesTaskSource{get: fakeGetTask{err: errors.New("database is locked")}, workspaces: fakeWorkspaces{}}

	_, _, err := source.Get(context.Background(), uuid.NewString())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "database is locked")
}

// fakeTaskEvents serves the given history and records the call it was asked for.
type fakeTaskEvents struct {
	events []tasksmodels.TaskEvent
	err    error
	gotID  tasksmodels.TaskID
	gotNil bool
	calls  *[]string
}

func (f *fakeTaskEvents) Execute(_ context.Context, id tasksmodels.TaskID, afterSeq *int64) ([]tasksmodels.TaskEvent, error) {
	f.gotID = id
	f.gotNil = afterSeq == nil
	if f.calls != nil {
		*f.calls = append(*f.calls, "read")
	}
	return f.events, f.err
}

func agentKind(event tasksmodels.AgentEvent) tasksmodels.TaskEventKind {
	return tasksmodels.AgentEventKind{Event: event}
}

// The replies are the non-empty agent messages, oldest first; other events are skipped.
func TestSummariesReplySourceReturnsTheAssistantMessagesInOrder(t *testing.T) {
	t.Parallel()
	taskID := uuid.New()
	events := &fakeTaskEvents{events: []tasksmodels.TaskEvent{
		{Kind: agentKind(tasksmodels.AssistantMessage{Text: "first"})},
		{Kind: agentKind(tasksmodels.AssistantMessage{Text: "   "})},
		{Kind: tasksmodels.StatusEventKind{Status: tasksmodels.StatusRunning}},
		{Kind: agentKind(tasksmodels.TextDelta{Delta: "partial"})},
		{Kind: agentKind(tasksmodels.AssistantMessage{Text: "<task_summary>\n- last\n</task_summary>"})},
	}}
	source := &summariesReplySource{events: events, flush: func() {}}

	texts, err := source.AssistantReplies(context.Background(), taskID.String())

	require.NoError(t, err)
	assert.Equal(t, []string{"first", "<task_summary>\n- last\n</task_summary>"}, texts)
	assert.Equal(t, tasksmodels.TaskIDFromUUID(taskID), events.gotID)
	assert.True(t, events.gotNil, "the whole history is read")
}

// The queued events are persisted before the history is read, so a task that has just finished is complete.
func TestSummariesReplySourceFlushesBeforeReadingTheHistory(t *testing.T) {
	t.Parallel()
	calls := []string{}
	events := &fakeTaskEvents{calls: &calls}
	source := &summariesReplySource{events: events, flush: func() { calls = append(calls, "flush") }}

	_, err := source.AssistantReplies(context.Background(), uuid.NewString())

	require.NoError(t, err)
	assert.Equal(t, []string{"flush", "read"}, calls)
}

func TestSummariesReplySourceWithoutMessagesIsEmpty(t *testing.T) {
	t.Parallel()
	source := &summariesReplySource{events: &fakeTaskEvents{}, flush: func() {}}

	texts, err := source.AssistantReplies(context.Background(), uuid.NewString())

	require.NoError(t, err)
	assert.Empty(t, texts)
}

func TestSummariesReplySourceRejectsAMalformedIdentifierAndReadFailures(t *testing.T) {
	t.Parallel()
	source := &summariesReplySource{events: &fakeTaskEvents{}, flush: func() {}}
	_, err := source.AssistantReplies(context.Background(), "not-a-uuid")
	require.Error(t, err)

	readFails := errors.New("database is locked")
	source = &summariesReplySource{events: &fakeTaskEvents{err: readFails}, flush: func() {}}
	_, err = source.AssistantReplies(context.Background(), uuid.NewString())
	require.ErrorIs(t, err, readFails)
}

// agentSessionStub answers every run with its result and error, and records the request.
type agentSessionStub struct {
	result  hooksoutbound.AgentSessionResult
	err     error
	request hooksoutbound.AgentSessionRequest
}

func (s *agentSessionStub) Run(_ context.Context, request hooksoutbound.AgentSessionRequest) (hooksoutbound.AgentSessionResult, error) {
	s.request = request
	return s.result, s.err
}

// The summary agent runs the prompt in the folder of the task and returns the text of the session.
func TestSummariesAgentRunsThePromptInTheFolder(t *testing.T) {
	t.Parallel()
	session := &agentSessionStub{result: hooksoutbound.AgentSessionResult{Text: "REQUEST: a\nSOLUTION: b"}}

	text, err := (&summariesAgent{session: session}).Run(context.Background(), "/wt/a", "prompt", summariesoutbound.AgentChoice{})

	require.NoError(t, err)
	assert.Equal(t, "REQUEST: a\nSOLUTION: b", text)
	assert.Equal(t, hooksoutbound.AgentSessionRequest{Dir: "/wt/a", Prompt: "prompt"}, session.request)
}

// A failed session or a session that cannot run is an error, never an empty answer.
func TestSummariesAgentReportsFailures(t *testing.T) {
	t.Parallel()
	tests := map[string]*agentSessionStub{
		"session failed": {result: hooksoutbound.AgentSessionResult{Failed: true, FailureReason: "boom"}},
		"run error":      {err: errors.New("no runtime")},
	}
	for name, session := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := (&summariesAgent{session: session}).Run(context.Background(), "/wt/a", "prompt", summariesoutbound.AgentChoice{})
			require.Error(t, err)
		})
	}
}

// The agent chosen for the summaries goes to the session; without a choice the session gets none and uses the default.
func TestSummariesAgentPassesTheChosenAgentModelAndEffort(t *testing.T) {
	t.Parallel()
	session := &agentSessionStub{result: hooksoutbound.AgentSessionResult{Text: "ok"}}

	_, err := (&summariesAgent{session: session}).Run(context.Background(), "/wt/a", "prompt", summariesoutbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "low"})

	require.NoError(t, err)
	assert.Equal(t, hooksoutbound.AgentSessionRequest{Dir: "/wt/a", Prompt: "prompt", Runtime: "pi", Model: "anthropic/haiku", Thinking: "low"}, session.request)
}

type runtimeListerStub []agentsettingsmodels.AgentRuntime

func (s runtimeListerStub) Execute(context.Context) []agentsettingsmodels.AgentRuntime { return s }

type modelCatalogStub struct {
	refs []agentsettingsmodels.ModelRef
	err  error
}

func (s modelCatalogStub) List(context.Context, agentsettingsmodels.AgentRuntime) ([]agentsettingsmodels.ModelRef, error) {
	return s.refs, s.err
}

// Only the installed runtimes that run hook sessions are offered.
func TestSummariesAgentCatalogOffersTheRuntimesThatRunSessions(t *testing.T) {
	t.Parallel()
	catalog := &summariesAgentCatalog{runtimes: runtimeListerStub{agentsettingsmodels.RuntimePi, agentsettingsmodels.RuntimeClaude, agentsettingsmodels.RuntimeAgy}}

	runtimes, err := catalog.Runtimes(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []string{"pi", "claude"}, runtimes)
}

// Models are offered as "provider/model", the form the session takes; a model without provider is its bare id.
func TestSummariesAgentCatalogListsModelsAsProviderSlashModel(t *testing.T) {
	t.Parallel()
	catalog := &summariesAgentCatalog{models: modelCatalogStub{refs: []agentsettingsmodels.ModelRef{{Provider: "anthropic", Model: "haiku"}, {Model: "sonnet"}}}}

	models, err := catalog.Models(context.Background(), "pi")

	require.NoError(t, err)
	assert.Equal(t, []string{"anthropic/haiku", "sonnet"}, models)
}

// The effort levels are those the runtime supports, as text; an unknown runtime has none, with no error.
func TestSummariesAgentCatalogOffersTheThinkingLevelsOfTheRuntime(t *testing.T) {
	t.Parallel()
	catalog := &summariesAgentCatalog{}

	claude, err := catalog.Thinking(context.Background(), "claude")
	require.NoError(t, err)
	assert.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, claude, "claude has no off or minimal effort")

	pi, err := catalog.Thinking(context.Background(), "pi")
	require.NoError(t, err)
	assert.Equal(t, []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, pi)

	cursor, err := catalog.Thinking(context.Background(), "cursor")
	require.NoError(t, err)
	assert.Empty(t, cursor, "cursor has no effort levels")

	unknown, err := catalog.Thinking(context.Background(), "ghost")
	require.NoError(t, err)
	assert.Empty(t, unknown, "an unknown runtime has no levels")
}

func TestSummariesAgentCatalogModelsEdgeCases(t *testing.T) {
	t.Parallel()
	unknown, err := (&summariesAgentCatalog{models: modelCatalogStub{}}).Models(context.Background(), "ghost")
	require.NoError(t, err)
	assert.Empty(t, unknown, "an unknown runtime has no models")

	_, err = (&summariesAgentCatalog{models: modelCatalogStub{err: errors.New("no cli")}}).Models(context.Background(), "pi")
	require.Error(t, err)
}

// A task that runs on an irelay node has its folder on the node, not on this PC: its worktree path is the node's, and the
// workspace folder is this PC's repository. No summary agent may run in either, even when the worktree path happens to exist
// here, so the task is skipped like one with no folder and its Get has no Dir.
func TestSummariesNodeTaskRunsNoAgentOnThisPC(t *testing.T) {
	t.Parallel()
	workspaceID := uuid.New()
	existing := t.TempDir()
	task := summariesTask(workspaceID, existing, time.Now())
	task.NodeID = "node-1"
	source := &summariesTaskSource{
		active:     fakeActiveTasks{tasks: []tasksmodels.Task{task}},
		done:       &fakeDoneTasks{},
		get:        fakeGetTask{task: task},
		workspaces: fakeWorkspaces{paths: map[uuid.UUID]string{workspaceID: existing}},
	}

	infos, err := source.List(context.Background())
	require.NoError(t, err)
	assert.Empty(t, infos, "a node task must not be described by an agent on this PC")

	info, found, err := source.Get(context.Background(), task.ID.String())
	require.NoError(t, err)
	require.True(t, found)
	assert.Empty(t, info.Dir, "a node task has no folder an agent can run in here")
}

package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	projecttreeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
)

// fakeSearchTasks answers the task of the search.
type fakeSearchTasks struct {
	task tasksmodels.Task
	err  error
}

func (f fakeSearchTasks) Execute(context.Context, tasksmodels.TaskID) (tasksmodels.Task, error) {
	return f.task, f.err
}

// fakeSearchRelated answers the related projects of the task.
type fakeSearchRelated struct {
	refs []tasksmodels.WorkspaceRef
}

func (f fakeSearchRelated) ExecuteUpTo(context.Context, tasksmodels.TaskID, int) ([]tasksmodels.WorkspaceRef, error) {
	return f.refs, nil
}

// fakeSearchFiles answers the file and content search of each project, by its wire scope. A scope in block waits for its
// context and then fails with the context error, as a slow node does.
type fakeSearchFiles struct {
	results map[string]projecttreemodels.SearchEverywhereResult
	errs    map[string]error
	block   map[string]bool
}

func (f fakeSearchFiles) Execute(ctx context.Context, scope projecttreemodels.ProjectScope, _ string) (projecttreemodels.SearchEverywhereResult, error) {
	if f.block[scope.Wire()] {
		<-ctx.Done()
		return projecttreemodels.SearchEverywhereResult{}, ctx.Err()
	}
	if err := f.errs[scope.Wire()]; err != nil {
		return projecttreemodels.SearchEverywhereResult{}, err
	}
	return f.results[scope.Wire()], nil
}

// fakeSearchSymbols answers the symbol search of each project and records the limit it was asked for. The search asks
// every project at the same time, so the record is guarded by a mutex.
type fakeSearchSymbols struct {
	symbols map[string][]projecttreemodels.Symbol
	errs    map[string]error

	mu     sync.Mutex
	limits []int
}

// recordedLimits returns a copy of the limits asked so far.
func (f *fakeSearchSymbols) recordedLimits() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.limits...)
}

func (f *fakeSearchSymbols) Execute(_ context.Context, scope projecttreemodels.ProjectScope, _ string, limit int) ([]projecttreemodels.Symbol, error) {
	f.mu.Lock()
	f.limits = append(f.limits, limit)
	f.mu.Unlock()
	if err := f.errs[scope.Wire()]; err != nil {
		return nil, err
	}
	return f.symbols[scope.Wire()], nil
}

// fakeSearchReader answers the preview of a file, by its wire scope.
type fakeSearchReader struct {
	content string
}

func (f fakeSearchReader) Execute(_ context.Context, _ projecttreemodels.ProjectScope, relative string) (projecttreemodels.ProjectFile, error) {
	return projecttreemodels.ProjectFile{Name: relative, Path: relative, Content: f.content}, nil
}

type searchFixture struct {
	task      tasksmodels.Task
	apiID     uuid.UUID
	apiScope  string
	taskScope string
	files     fakeSearchFiles
	symbols   *fakeSearchSymbols
	search    *taskSearch
}

func newSearchFixture(t *testing.T) searchFixture {
	t.Helper()
	taskID, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	task := tasksmodels.Task{ID: taskID, Title: "Arregla el login"}
	apiID := uuid.New()
	fixture := searchFixture{
		task:      task,
		apiID:     apiID,
		apiScope:  apiID.String(),
		taskScope: "task:" + taskID.String(),
		files: fakeSearchFiles{
			results: map[string]projecttreemodels.SearchEverywhereResult{},
			errs:    map[string]error{},
			block:   map[string]bool{},
		},
		symbols: &fakeSearchSymbols{symbols: map[string][]projecttreemodels.Symbol{}, errs: map[string]error{}},
	}
	fixture.search = newTaskSearch(taskSearchDeps{
		Tasks:   fakeSearchTasks{task: task},
		Related: fakeSearchRelated{refs: []tasksmodels.WorkspaceRef{{ID: apiID.String(), Name: "API"}}},
		Files:   fixture.files,
		Symbols: fixture.symbols,
		Reader:  fakeSearchReader{content: "one\ntwo\nthree\nfour\nfive\n"},
		Timeout: 5 * time.Second,
	})
	return fixture
}

func (f *searchFixture) withFiles(t *testing.T) {
	t.Helper()
	f.files.results[f.taskScope] = projecttreemodels.SearchEverywhereResult{
		Files: []projecttreemodels.FileHit{{Path: "src/main.go", Positions: []int{4, 5}, InName: true, Score: 9}},
		Content: []projecttreemodels.ContentFile{{Path: "src/main.go", Total: 1, Matches: []projecttreemodels.ContentMatch{
			{Line: 3, Col: 2, Len: 5, Snippet: "login"},
		}}},
	}
	f.files.results[f.apiScope] = projecttreemodels.SearchEverywhereResult{
		Files: []projecttreemodels.FileHit{{Path: "api/login.go", Positions: []int{0}, Score: 3}},
	}
}

func TestTaskSearchGroupsTheTaskAndItsRelatedProjectsWithPositionsAndEditorURLs(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.withFiles(t)
	symbol, err := projecttreemodels.NewSymbol("Login", projecttreemodels.KindFunction, "api/login.go", 7)
	require.NoError(t, err)
	fixture.symbols.symbols[fixture.apiScope] = []projecttreemodels.Symbol{symbol}

	result, err := fixture.search.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	require.Len(t, result.Projects, 2, "the task first, then its related projects")
	own, related := result.Projects[0], result.Projects[1]
	assert.True(t, own.IsTask)
	assert.Equal(t, "Arregla el login", own.Name)
	assert.Equal(t, fixture.taskScope, own.Scope)
	require.Len(t, own.Files, 1)
	assert.Equal(t, []int{4, 5}, own.Files[0].Positions)
	assert.True(t, own.Files[0].InName)
	assert.Equal(t, "/tasks/"+fixture.task.ID.String()+"/file?path=src%2Fmain.go&scope="+fixture.task.ID.String(), own.Files[0].EditorURL)
	require.Len(t, own.Content, 1)
	assert.Equal(t, 3, own.Content[0].Matches[0].Line)
	assert.Equal(t, 2, own.Content[0].Matches[0].Col)
	assert.Equal(t, 5, own.Content[0].Matches[0].Len)

	assert.False(t, related.IsTask)
	assert.Equal(t, "API", related.Name)
	assert.Equal(t, fixture.apiScope, related.Scope)
	require.Len(t, related.Files, 1)
	assert.Equal(t, "/tasks/"+fixture.task.ID.String()+"/related/"+fixture.apiScope+"/file?path=api%2Flogin.go&scope="+fixture.apiScope, related.Files[0].EditorURL,
		"a related project's file opens under the task, so the editor is guarded by the task's related projects")
	require.Len(t, related.Symbols, 1)
	assert.Equal(t, "Login", related.Symbols[0].Name)
	assert.Equal(t, 7, related.Symbols[0].Line)
}

func TestTaskSearchCapsSymbolsPerProject(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)

	_, err := fixture.search.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	limits := fixture.symbols.recordedLimits()
	require.NotEmpty(t, limits)
	for _, limit := range limits {
		assert.Equal(t, maxSearchSymbols, limit)
	}
}

// One project that fails does not hide the others: its group carries the node-offline flag and no results.
func TestTaskSearchKeepsTheResultsOfOtherProjectsWhenOneNodeIsOffline(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.withFiles(t)
	fixture.files.errs[fixture.apiScope] = projecttreeerrors.NodeOffline()

	result, err := fixture.search.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	own, related := result.Projects[0], result.Projects[1]
	assert.Len(t, own.Files, 1, "the task still shows its results")
	assert.True(t, related.NodeOffline)
	assert.False(t, related.Failed)
	assert.Empty(t, related.Files)
}

func TestTaskSearchReportsANodeThatNeedsAnUpdate(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.files.errs[fixture.apiScope] = projecttreeerrors.NodeNeedsUpdate()

	result, err := fixture.search.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	assert.True(t, result.Projects[1].NodeNeedsUpdate)
	assert.False(t, result.Projects[1].NodeOffline)
}

// A project that does not answer within the timeout is reported as timed out, and the rest of the search answers.
func TestTaskSearchTimesOutOneProjectAndAnswersTheRest(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.withFiles(t)
	fixture.files.block[fixture.apiScope] = true
	fixture.search.timeout = 30 * time.Millisecond

	result, err := fixture.search.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	assert.True(t, result.Projects[1].TimedOut)
	assert.Len(t, result.Projects[0].Files, 1)
}

func TestTaskSearchReportsAnIndexStillBeingBuilt(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.files.results[fixture.taskScope] = projecttreemodels.SearchEverywhereResult{Indexing: true}

	result, err := fixture.search.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	assert.True(t, result.Projects[0].Indexing)
	assert.False(t, result.Projects[1].Indexing)
}

// A failure that is not a known state is reported as failed, without its text reaching the caller.
func TestTaskSearchReportsAnUnknownFailureWithoutItsText(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.files.errs[fixture.taskScope] = errors.New("secret internal detail")

	result, err := fixture.search.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	assert.True(t, result.Projects[0].Failed)
	assert.False(t, result.Projects[0].NodeOffline)
}

func TestTaskSearchOfAnEmptyQueryAsksNothing(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)

	result, err := fixture.search.Search(context.Background(), fixture.task.ID, "   ")

	require.NoError(t, err)
	assert.Empty(t, result.Projects)
	assert.Empty(t, fixture.symbols.recordedLimits())
}

func TestTaskSearchRefusesAQueryOverTheLimit(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)

	_, err := fixture.search.Search(context.Background(), fixture.task.ID, strings.Repeat("a", maxSearchQuery+1))

	assert.ErrorIs(t, err, errSearchQueryTooLong)
}

func TestTaskPreviewReadsTheLinesAroundTheLine(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)

	preview, err := fixture.search.Preview(context.Background(), fixture.task.ID, fixture.apiScope, "api/login.go", 3, 1)

	require.NoError(t, err)
	assert.Equal(t, "api/login.go", preview.Path)
	assert.Equal(t, 6, preview.Total)
	require.Len(t, preview.Lines, 3)
	assert.Equal(t, TaskPreviewLine{Number: 2, Text: "two"}, preview.Lines[0])
	assert.Equal(t, TaskPreviewLine{Number: 3, Text: "three", Current: true}, preview.Lines[1])
	assert.Equal(t, TaskPreviewLine{Number: 4, Text: "four"}, preview.Lines[2])
}

// A preview reads only the task and its related projects: any other workspace is refused before the file is read.
func TestTaskPreviewRefusesAProjectThatIsNotRelated(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	other := uuid.New().String()

	_, err := fixture.search.Preview(context.Background(), fixture.task.ID, other, "secret.go", 1, 1)

	assert.ErrorIs(t, err, errSearchScopeNotRelated)
}

func TestTaskPreviewOfTheTaskItselfIsAllowedButAnotherTaskIsNot(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)

	_, err := fixture.search.Preview(context.Background(), fixture.task.ID, fixture.taskScope, "a.go", 1, 0)
	require.NoError(t, err)

	otherTask, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	_, err = fixture.search.Preview(context.Background(), fixture.task.ID, "task:"+otherTask.String(), "a.go", 1, 0)
	assert.ErrorIs(t, err, errSearchScopeNotRelated)
}

func TestTaskPreviewBoundsTheRadius(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)

	preview, err := fixture.search.Preview(context.Background(), fixture.task.ID, fixture.apiScope, "api/login.go", 1, 10000)

	require.NoError(t, err)
	assert.LessOrEqual(t, len(preview.Lines), 2*maxPreviewRadius+1)
}

// A node that does not answer in time is reported as timed out, not as offline (R3-002): the node error keeps the deadline,
// and the search reads the deadline before the offline state.
func TestTaskSearchReportsANodeTimeoutAsTimedOutNotOffline(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.files.errs[fixture.apiScope] = fmt.Errorf("%w: el nodo: %w", projecttreeerrors.NodeOffline(), context.DeadlineExceeded)

	result, err := fixture.search.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	related := result.Projects[1]
	assert.True(t, related.TimedOut)
	assert.False(t, related.NodeOffline)
	assert.False(t, related.Failed)
}

// The node call maps a refusal to the module's error. A deadline of the node is not an offline node: it keeps its own
// error, so the search can report it as a timeout (R3-002).
func TestNodeReadErrorKeepsADeadlineOutOfTheOfflineState(t *testing.T) {
	t.Parallel()

	err := nodeReadError("src/main.go", context.DeadlineExceeded)

	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.NotErrorIs(t, err, projecttreeerrors.NodeOffline())
}

// A connection that fails without a deadline is still an offline node.
func TestNodeReadErrorReportsAnUnreachableNodeAsOffline(t *testing.T) {
	t.Parallel()

	err := nodeReadError("src/main.go", errors.New("connection refused"))

	assert.ErrorIs(t, err, projecttreeerrors.NodeOffline())
}

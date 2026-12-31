package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	projecttreeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
	tasksstate "iworkflow/internal/modules/tasks/presentation/state"
)

// The port copies what the search answered: the files with their positions and editor URLs, the content matches, the symbols
// and the states of each project, in the order of the search.
func TestTaskSearchPortCopiesWhatEachProjectAnswered(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.withFiles(t)
	symbol, err := projecttreemodels.NewSymbol("Login", projecttreemodels.KindFunction, "api/login.go", 7)
	require.NoError(t, err)
	fixture.symbols.symbols[fixture.apiScope] = []projecttreemodels.Symbol{symbol}
	port := &taskSearchPort{inner: fixture.search}

	projects, err := port.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	require.Len(t, projects, 2)
	own := projects[0]
	assert.True(t, own.IsTask)
	assert.Equal(t, "Arregla el login", own.Name)
	assert.Equal(t, fixture.taskScope, own.Scope)
	require.Len(t, own.Files, 1)
	assert.Equal(t, []int{4, 5}, own.Files[0].Positions)
	assert.Equal(t, "/tasks/"+fixture.task.ID.String()+"/file?path=src%2Fmain.go&scope="+fixture.task.ID.String(), own.Files[0].URL)
	require.Len(t, own.Content, 1)
	assert.Equal(t, tasksstate.SearchMatch{Line: 3, Col: 2, Len: 5, Snippet: "login"}, own.Content[0].Matches[0])
	related := projects[1]
	assert.False(t, related.IsTask)
	require.Len(t, related.Symbols, 1)
	assert.Equal(t, tasksstate.SearchSymbol{Name: "Login", Kind: string(projecttreemodels.KindFunction), Path: "api/login.go", Line: 7,
		URL: "/tasks/" + fixture.task.ID.String() + "/related/" + fixture.apiScope + "/file?path=api%2Flogin.go&scope=" + fixture.apiScope}, related.Symbols[0])
}

// A file or content search cut at its limit keeps its truncation flags through the port, so the window can say the results
// are partial.
func TestTaskSearchPortCarriesTheTruncationOfEachProject(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.files.results[fixture.apiScope] = projecttreemodels.SearchEverywhereResult{FilesTruncated: true, ContentTruncated: true}
	port := &taskSearchPort{inner: fixture.search}

	projects, err := port.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	require.Len(t, projects, 2)
	assert.False(t, projects[0].FilesTruncated)
	assert.True(t, projects[1].FilesTruncated)
	assert.True(t, projects[1].ContentTruncated)
}

// A node that is offline keeps its flag through the port, so the window can say why the project has no results.
func TestTaskSearchPortKeepsTheStateOfAProject(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	fixture.files.errs[fixture.apiScope] = projecttreeerrors.NodeOffline()
	port := &taskSearchPort{inner: fixture.search}

	projects, err := port.Search(context.Background(), fixture.task.ID, "login")

	require.NoError(t, err)
	assert.True(t, projects[1].NodeOffline)
}

// A port that is not composed answers as unavailable instead of panicking.
func TestTaskSearchPortIsUnavailableUntilItIsComposed(t *testing.T) {
	t.Parallel()
	port := &taskSearchPort{}
	fixture := newSearchFixture(t)

	_, err := port.Search(context.Background(), fixture.task.ID, "login")

	assert.ErrorIs(t, err, errSearchUnavailable)
}

// The preview keeps the lines and marks the current one.
func TestTaskSearchPortMapsThePreviewLines(t *testing.T) {
	t.Parallel()
	fixture := newSearchFixture(t)
	port := &taskSearchPort{inner: fixture.search}

	preview, err := port.Preview(context.Background(), fixture.task.ID, fixture.apiScope, "api/login.go", 3, 1)

	require.NoError(t, err)
	assert.Equal(t, "api/login.go", preview.Path)
	require.Len(t, preview.Lines, 3)
	assert.Equal(t, tasksstate.SearchPreviewLine{Number: 3, Text: "three", Current: true}, preview.Lines[1])
}

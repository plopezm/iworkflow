package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/application"
	"iworkflow/internal/modules/project_tree/domain/models"
)

// everywhereRemote answers the node ports of one task worktree and records the scopes asked.
type everywhereRemote struct {
	files   []string
	content models.ContentResult
	err     error
	scopes  []models.ProjectScope
	queries []models.ContentQuery
}

func (f *everywhereRemote) Files(_ context.Context, scope models.ProjectScope) ([]string, error) {
	f.scopes = append(f.scopes, scope)
	return f.files, f.err
}

func (f *everywhereRemote) Search(_ context.Context, scope models.ProjectScope, query models.ContentQuery) (models.ContentResult, error) {
	f.scopes = append(f.scopes, scope)
	f.queries = append(f.queries, query)
	return f.content, f.err
}

// everywhereBlockingFiles lists root only after release is closed, and announces the start of each listing.
type everywhereBlockingFiles struct {
	files   []string
	started chan struct{}
	release chan struct{}
}

func (f *everywhereBlockingFiles) Files(_ context.Context, _ string) ([]string, error) {
	f.started <- struct{}{}
	<-f.release
	return f.files, nil
}

func contentFile(path string) models.ContentFile {
	return models.ContentFile{Path: path, Total: 1, Matches: []models.ContentMatch{{Line: 1, Col: 1, Len: 4, Snippet: "main()"}}}
}

func TestSearchEverywhereGroupsFuzzyFilesAndContentForOneRoot(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileSearch{files: []string{"docs/mainly.md", "src/main.rs", "README.md"}}
	content := &fakeContentSearch{result: models.ContentResult{Files: []models.ContentFile{contentFile("src/main.rs")}}}

	got, err := application.NewSearchEverywhere(roots, files, content, nil, nil).Execute(context.Background(), anyScope(), "main")

	require.NoError(t, err)
	require.Len(t, got.Files, 2)
	require.Equal(t, "src/main.rs", got.Files[0].Path)
	require.Equal(t, []int{4, 5, 6, 7}, got.Files[0].Positions)
	require.Equal(t, "docs/mainly.md", got.Files[1].Path)
	require.Equal(t, []models.ContentFile{contentFile("src/main.rs")}, got.Content)
	require.False(t, got.Indexing)
	require.False(t, got.FilesTruncated)
	require.False(t, got.ContentTruncated)
	require.Equal(t, []string{"/tmp/demo"}, files.roots)
	require.Equal(t, []string{"/tmp/demo"}, content.roots)
	require.Equal(t, "main", content.queries[0].Text(), "content is searched as a literal, case-insensitively")
	require.False(t, content.queries[0].Regex())
	require.False(t, content.queries[0].CaseSensitive())
}

func TestSearchEverywhereEmptyQueryReturnsNothingAndSearchesNothing(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileSearch{files: []string{"a.go"}}
	content := &fakeContentSearch{}

	got, err := application.NewSearchEverywhere(roots, files, content, nil, nil).Execute(context.Background(), anyScope(), "")

	require.NoError(t, err)
	require.Empty(t, got.Files)
	require.Empty(t, got.Content)
	require.Empty(t, files.roots)
	require.Empty(t, content.roots)
}

func TestSearchEverywhereUnknownScopeNeverSearches(t *testing.T) {
	roots := &fakeWorkspaceRoots{err: unknownScopeErr()}
	files := &fakeFileSearch{files: []string{"a.go"}}
	content := &fakeContentSearch{}

	_, err := application.NewSearchEverywhere(roots, files, content, nil, nil).Execute(context.Background(), anyScope(), "a")

	require.Error(t, err)
	require.Empty(t, files.roots)
	require.Empty(t, content.roots)
}

func TestSearchEverywhereNodeRootUsesTheRemotePortsOnly(t *testing.T) {
	scope := anyScope()
	roots := &fakeWorkspaceRoots{root: models.WorkspaceRoot{Name: "task", NodeID: "node-1"}}
	files := &fakeFileSearch{files: []string{"local.go"}}
	content := &fakeContentSearch{}
	remote := &everywhereRemote{
		files:   []string{"remote/main.go"},
		content: models.ContentResult{Files: []models.ContentFile{contentFile("remote/main.go")}},
	}

	got, err := application.NewSearchEverywhere(roots, files, content, remote, remote).Execute(context.Background(), scope, "main")

	require.NoError(t, err)
	require.Len(t, got.Files, 1)
	require.Equal(t, "remote/main.go", got.Files[0].Path)
	require.Equal(t, []models.ContentFile{contentFile("remote/main.go")}, got.Content)
	require.False(t, got.Indexing, "a node root has no local index to build")
	require.Empty(t, files.roots)
	require.Empty(t, content.roots)
	require.Equal(t, []models.ProjectScope{scope, scope}, remote.scopes)
}

func TestSearchEverywhereNodeRootWithoutRemoteFailsWithoutLocalFallback(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: models.WorkspaceRoot{Name: "task", NodeID: "node-1"}}
	files := &fakeFileSearch{files: []string{"local.go"}}
	content := &fakeContentSearch{}

	_, err := application.NewSearchEverywhere(roots, files, content, nil, nil).Execute(context.Background(), anyScope(), "local")

	require.Error(t, err)
	require.Empty(t, files.roots)
	require.Empty(t, content.roots)
}

func TestSearchEverywhereBoundsFilesAndContent(t *testing.T) {
	names := make([]string, 0, models.MaxEverywhereFiles+10)
	for i := range models.MaxEverywhereFiles + 10 {
		names = append(names, fmt.Sprintf("file%03d.go", i))
	}
	many := make([]models.ContentFile, 0, models.MaxEverywhereContentFiles+5)
	for i := range models.MaxEverywhereContentFiles + 5 {
		many = append(many, contentFile(fmt.Sprintf("c%03d.go", i)))
	}
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileSearch{files: names}
	content := &fakeContentSearch{result: models.ContentResult{Files: many, Truncated: false}}

	got, err := application.NewSearchEverywhere(roots, files, content, nil, nil).Execute(context.Background(), anyScope(), "go")

	require.NoError(t, err)
	require.Len(t, got.Files, models.MaxEverywhereFiles)
	require.True(t, got.FilesTruncated)
	require.Len(t, got.Content, models.MaxEverywhereContentFiles)
	require.True(t, got.ContentTruncated)
}

func TestSearchEverywhereReturnsContentErrors(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileSearch{files: []string{"a.go"}}
	content := &fakeContentSearch{err: errors.New("rg died")}

	_, err := application.NewSearchEverywhere(roots, files, content, nil, nil).Execute(context.Background(), anyScope(), "a")

	require.ErrorContains(t, err, "rg died")
}

func TestSearchEverywhereReportsIndexingWhileTheFirstBuildRuns(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &everywhereBlockingFiles{files: []string{"main.go"}, started: make(chan struct{}, 4), release: make(chan struct{})}
	content := &fakeContentSearch{}
	search := application.NewSearchEverywhere(roots, files, content, nil, nil)
	type outcome struct {
		result models.SearchEverywhereResult
		err    error
	}
	building := make(chan outcome, 1)
	go func() {
		result, err := search.Execute(context.Background(), anyScope(), "main")
		building <- outcome{result: result, err: err}
	}()
	<-files.started

	during, err := search.Execute(context.Background(), anyScope(), "main")
	require.NoError(t, err)
	require.True(t, during.Indexing)
	require.Empty(t, during.Files)

	close(files.release)
	done := <-building
	require.NoError(t, done.err)
	require.False(t, done.result.Indexing)
	require.Equal(t, "main.go", done.result.Files[0].Path)
}

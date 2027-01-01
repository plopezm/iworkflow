package application_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/application"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// fakeNavigation answers the local navigation of a root and records each call as a line.
type fakeNavigation struct {
	definitions models.DefinitionResult
	imports     models.ImportResult
	err         error
	calls       []string
}

func (f *fakeNavigation) Definitions(_ context.Context, root string, name string, file string) (models.DefinitionResult, error) {
	f.calls = append(f.calls, fmt.Sprintf("definitions %s %s %s", root, name, file))
	return f.definitions, f.err
}

func (f *fakeNavigation) Imports(_ context.Context, root string, file string, line int) (models.ImportResult, error) {
	f.calls = append(f.calls, fmt.Sprintf("imports %s %s %d", root, file, line))
	return f.imports, f.err
}

// fakeRemoteNavigation answers the navigation of a node and records each call as a line.
type fakeRemoteNavigation struct {
	definitions models.DefinitionResult
	imports     models.ImportResult
	err         error
	calls       []string
}

func (f *fakeRemoteNavigation) Definitions(_ context.Context, scope models.ProjectScope, name string, file string) (models.DefinitionResult, error) {
	f.calls = append(f.calls, fmt.Sprintf("definitions %s %s %s", scope.Wire(), name, file))
	return f.definitions, f.err
}

func (f *fakeRemoteNavigation) Imports(_ context.Context, scope models.ProjectScope, file string, line int) (models.ImportResult, error) {
	f.calls = append(f.calls, fmt.Sprintf("imports %s %s %d", scope.Wire(), file, line))
	return f.imports, f.err
}

// oneDefinition is a definition of Render in a.go, for the answers of the fakes.
func oneDefinition(t *testing.T) models.DefinitionResult {
	t.Helper()
	symbol, err := models.NewSymbol("Render", models.KindFunction, "a.go", 2)
	require.NoError(t, err)
	definition, err := models.NewDefinition(symbol, models.RankSameFile)
	require.NoError(t, err)
	return models.DefinitionResult{Definitions: []models.Definition{definition}}
}

// Go to definition checks the name and the file, then asks the adapter of the root: this PC's index, or the node of a task.
func TestFindDefinitionsChecksItsInputAndAsksTheRightAdapter(t *testing.T) {
	local := models.WorkspaceRoot{Name: "demo", Path: "/work/demo"}
	node := models.WorkspaceRoot{Name: "remote", Path: "/work/task", NodeID: "node-1"}
	tests := []struct {
		name      string
		root      models.WorkspaceRoot
		rootErr   error
		withNode  bool
		text      string
		file      string
		wantErr   error
		wantLocal []string
		wantNode  []string
	}{
		{name: "local root asks the local adapter", root: local, text: "Render", file: "a.go", wantLocal: []string{"definitions /work/demo Render a.go"}},
		{name: "node root asks the node", root: node, withNode: true, text: "Render", file: "a.go", wantNode: []string{"definitions " + models.TaskScope(uuid.Nil).Wire() + " Render a.go"}},
		{name: "a name of several words is refused before any search", root: local, text: "Render Page", wantErr: treeerrors.InvalidRequest("")},
		{name: "an empty name is refused", root: local, text: "  ", wantErr: treeerrors.InvalidRequest("")},
		{name: "a file that leaves the project is refused", root: local, text: "Render", file: "../x.go", wantErr: treeerrors.InvalidPath("")},
		{name: "no file means nothing ranks by file", root: local, text: "Render", file: "", wantLocal: []string{"definitions /work/demo Render "}},
		{name: "a root that cannot be resolved is reported", rootErr: treeerrors.WorkspaceNotFound(), text: "Render", wantErr: treeerrors.WorkspaceNotFound()},
		{name: "a node root without a node adapter fails", root: node, text: "Render", file: "a.go", wantErr: treeerrors.WorkspaceLookup("")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			roots := &fakeWorkspaceRoots{root: tt.root, err: tt.rootErr}
			localAdapter := &fakeNavigation{definitions: oneDefinition(t)}
			remoteAdapter := &fakeRemoteNavigation{definitions: oneDefinition(t)}
			var remote outbound.RemoteNavigationPort
			if tt.withNode {
				remote = remoteAdapter
			}
			useCase := application.NewFindDefinitions(roots, localAdapter, remote)
			scope := models.TaskScope(uuid.Nil)

			got, err := useCase.Execute(context.Background(), scope, tt.text, tt.file)

			if tt.wantErr != nil {
				require.Error(t, err)
				assert.ErrorIs(t, err, tt.wantErr)
				assert.Empty(t, localAdapter.calls)
				assert.Empty(t, remoteAdapter.calls)
				return
			}
			require.NoError(t, err)
			assert.Len(t, got.Definitions, 1)
			assert.Equal(t, tt.wantLocal, localAdapter.calls)
			assert.Equal(t, tt.wantNode, remoteAdapter.calls)
		})
	}
}

// Resolve import checks the file and the line, then asks the adapter of the root.
func TestResolveImportChecksItsInputAndAsksTheRightAdapter(t *testing.T) {
	local := models.WorkspaceRoot{Name: "demo", Path: "/work/demo"}
	node := models.WorkspaceRoot{Name: "remote", Path: "/work/task", NodeID: "node-1"}
	tests := []struct {
		name      string
		root      models.WorkspaceRoot
		file      string
		line      int
		wantErr   error
		wantLocal []string
		wantNode  bool
	}{
		{name: "local root asks the local adapter", root: local, file: "app/main.go", line: 3, wantLocal: []string{"imports /work/demo app/main.go 3"}},
		{name: "node root asks the node", root: node, file: "app/main.go", line: 3, wantNode: true},
		{name: "line zero is refused", root: local, file: "app/main.go", line: 0, wantErr: treeerrors.InvalidRequest("")},
		{name: "an empty file is refused", root: local, file: "", line: 3, wantErr: treeerrors.InvalidPath("")},
		{name: "a file outside the project is refused", root: local, file: "/etc/passwd", line: 1, wantErr: treeerrors.InvalidPath("")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			roots := &fakeWorkspaceRoots{root: tt.root}
			localAdapter := &fakeNavigation{imports: models.ImportResult{}}
			remoteAdapter := &fakeRemoteNavigation{imports: models.ImportResult{}}
			useCase := application.NewResolveImport(roots, localAdapter, remoteAdapter)
			scope := models.TaskScope(uuid.Nil)

			_, err := useCase.Execute(context.Background(), scope, tt.file, tt.line)

			if tt.wantErr != nil {
				require.Error(t, err)
				assert.ErrorIs(t, err, tt.wantErr)
				assert.Empty(t, localAdapter.calls)
				assert.Empty(t, remoteAdapter.calls)
				return
			}
			require.NoError(t, err)
			if tt.wantNode {
				assert.Equal(t, []string{fmt.Sprintf("imports %s %s %d", scope.Wire(), tt.file, tt.line)}, remoteAdapter.calls)
				assert.Empty(t, localAdapter.calls)
				return
			}
			assert.Equal(t, tt.wantLocal, localAdapter.calls)
		})
	}
}

// Find references is the whole-word content search of the name: case-sensitive, never a regular expression, and its
// matches are flattened into references with a limit.
func TestFindReferencesIsTheWholeWordContentSearch(t *testing.T) {
	match := func(line int, col int) models.ContentMatch {
		return models.ContentMatch{Line: line, Col: col, Len: 6, Snippet: "Render"}
	}
	tests := []struct {
		name          string
		files         []models.ContentFile
		truncated     bool
		wantCount     int
		wantTruncated bool
	}{
		{name: "every match is a reference", files: []models.ContentFile{{Path: "a.go", Total: 2, Matches: []models.ContentMatch{match(3, 6), match(5, 14)}}}, wantCount: 2},
		{name: "no match is no reference", files: nil, wantCount: 0},
		{name: "the search dropped files", files: []models.ContentFile{{Path: "a.go", Total: 1, Matches: []models.ContentMatch{match(3, 6)}}}, truncated: true, wantCount: 1, wantTruncated: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			searcher := &fakeContentSearch{result: models.ContentResult{Files: tt.files, Truncated: tt.truncated}}
			useCase := application.NewFindReferences(application.NewSearchProjectContent(&fakeWorkspaceRoots{root: models.WorkspaceRoot{Path: "/work/demo"}}, searcher, nil))

			got, err := useCase.Execute(context.Background(), models.WorkspaceScope(uuid.Nil), "Render")

			require.NoError(t, err)
			assert.Len(t, got.References, tt.wantCount)
			assert.Equal(t, tt.wantTruncated, got.Truncated)
			require.Len(t, searcher.queries, 1)
			query := searcher.queries[0]
			assert.Equal(t, "Render", query.Text())
			assert.True(t, query.WholeWord())
			assert.True(t, query.CaseSensitive())
			assert.False(t, query.Regex())
		})
	}
}

// A name of several words never reaches the content search.
func TestFindReferencesRefusesAMultiWordName(t *testing.T) {
	searcher := &fakeContentSearch{}
	useCase := application.NewFindReferences(application.NewSearchProjectContent(&fakeWorkspaceRoots{root: models.WorkspaceRoot{Path: "/work/demo"}}, searcher, nil))

	_, err := useCase.Execute(context.Background(), models.WorkspaceScope(uuid.Nil), "Render Page")

	require.Error(t, err)
	assert.Empty(t, searcher.queries)
}

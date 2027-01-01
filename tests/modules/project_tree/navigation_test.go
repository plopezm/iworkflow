package projecttree_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/infrastructure/di"
)

// Code navigation of a local workspace (T3, S6): the candidates of a go-to-definition, the references of a name and the
// files an import resolves to. The fixtures are git repositories, as a workspace is.

// navFixture builds the module with one workspace whose root is a git repository holding files. It returns the module,
// the scope of the workspace and its root.
func navFixture(t *testing.T, files map[string]string) (*di.Module, models.ProjectScope, string) {
	t.Helper()
	root := sxRepo(t, files)
	id := uuid.New()
	module := di.NewModule(di.Deps{
		Workspaces: mapLookup{id: {Name: "demo", Path: root}},
		Tasks:      mapLookup{},
	})
	t.Cleanup(module.CloseSymbols)
	return module, models.WorkspaceScope(id), root
}

// defText is "rank path:line" of every candidate, best first.
func defText(result models.DefinitionResult) []string {
	var out []string
	for _, definition := range result.Definitions {
		out = append(out, fmt.Sprintf("%s %s:%d", definition.Rank().Wire(), definition.Symbol().Path(), definition.Symbol().Line()))
	}
	return out
}

// locText is "path:line" of every file an import resolves to.
func locText(result models.ImportResult) []string {
	var out []string
	for _, target := range result.Targets {
		out = append(out, fmt.Sprintf("%s:%d", target.Path(), target.Line()))
	}
	return out
}

// goFixture is a Go module with a package that another file imports, a same-language file that does not, and a TypeScript file.
var goFixture = map[string]string{
	"go.mod":      "module m\n\ngo 1.22\n",
	"app/main.go": "package app\n\nimport \"m/lib\"\n\nfunc Render() {}\n\nfunc Use() { Render() }\n",
	"lib/util.go": "package lib\n\nfunc Render() {}\n",
	"other/x.go":  "package other\n\nfunc Render() {}\n",
	"web/view.ts": "export function Render() {}\n",
}

// A go-to-definition ranks the same file first, then an imported file, then a file of the same language, then the rest.
func TestDefinitionsRankSameFileThenImportsThenLanguage(t *testing.T) {
	module, scope, _ := navFixture(t, goFixture)

	tests := []struct {
		name string
		file string
		want []string
	}{
		{
			name: "from a file that imports the package",
			file: "app/main.go",
			want: []string{"same_file app/main.go:5", "imported lib/util.go:3", "same_language other/x.go:3", "other web/view.ts:1"},
		},
		{
			name: "without a file no candidate ranks by file",
			file: "",
			want: []string{"other app/main.go:5", "other lib/util.go:3", "other other/x.go:3", "other web/view.ts:1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := module.FindDefinitions.Execute(context.Background(), scope, "Render", tt.file)

			require.NoError(t, err)
			assert.Equal(t, tt.want, defText(got))
			assert.False(t, got.Truncated)
		})
	}
}

// A name nothing declares resolves to no candidate, and a name of several words is refused before any search.
func TestDefinitionsOfAnUnknownNameAreEmptyAndAMultiWordNameIsRefused(t *testing.T) {
	module, scope, _ := navFixture(t, goFixture)

	got, err := module.FindDefinitions.Execute(context.Background(), scope, "Missing", "app/main.go")
	require.NoError(t, err)
	assert.Empty(t, got.Definitions)

	_, err = module.FindDefinitions.Execute(context.Background(), scope, "Render Use", "app/main.go")
	require.Error(t, err)
	assert.ErrorIs(t, err, treeerrors.InvalidRequest(""))
}

// Find references searches the whole word on demand: Renderer is not a reference of Render.
func TestReferencesAreTheWholeWordMatchesOfAName(t *testing.T) {
	module, scope, _ := navFixture(t, map[string]string{
		"app/main.go":     "package app\n\nfunc Render() {}\n\nfunc Use() { Render() }\n",
		"app/renderer.go": "package app\n\nfunc Renderer() {}\n",
	})

	got, err := module.FindReferences.Execute(context.Background(), scope, "Render")

	require.NoError(t, err)
	var where []string
	for _, reference := range got.References {
		where = append(where, fmt.Sprintf("%s:%d", reference.Location().Path(), reference.Location().Line()))
	}
	assert.ElementsMatch(t, []string{"app/main.go:3", "app/main.go:5"}, where)
	assert.False(t, got.Truncated)
}

// importFixtures holds one project per language. Each case resolves one import line of one file.
var importFixtures = map[string]map[string]string{
	"go": {
		"go.mod":            "module m\n\ngo 1.22\n",
		"app/main.go":       "package app\n\nimport (\n\t\"fmt\"\n\t\"m/lib\"\n\t\"github.com/x/y\"\n)\n",
		"lib/util.go":       "package lib\n",
		"lib/util_test.go":  "package lib\n",
		"lib/view.templ":    "package lib\n",
		"lib/view_templ.go": "package lib\n",
	},
	"templ": {
		"go.mod":         "module m\n\ngo 1.22\n",
		"app/page.templ": "package app\n\nimport \"m/lib\"\n",
		"lib/util.go":    "package lib\n",
		"lib/view.templ": "package lib\n",
	},
	"javascript": {
		"web/a.ts":         "import { X } from './b';\nimport y from './dir';\nimport z from './c.js';\nimport r from 'react';\nimport s from '../up/s.js';\nimport d from './data.json';\nimport e from '../../../../etc/passwd';\n",
		"web/b.ts":         "export const X = 1\n",
		"web/dir/index.ts": "export default 1\n",
		"web/c.ts":         "export default 2\n",
		"up/s.tsx":         "export default 3\n",
		"web/data.json":    "{}\n",
	},
	"rust": {
		"Cargo.toml":      "[package]\nname = \"x\"\n",
		"src/main.rs":     "mod model;\nmod missing;\nuse crate::model::Item;\nuse std::io;\nuse crate::util::{a, b};\n",
		"src/model.rs":    "pub struct Item;\n",
		"src/util/mod.rs": "pub fn a() {}\n",
	},
	"python": {
		"pkg/__init__.py":     "",
		"pkg/core.py":         "def run():\n    pass\n",
		"pkg/app.py":          "import os\nfrom .core import run\nfrom pkg.sub import leaf\n",
		"pkg/sub/__init__.py": "",
		"pkg/sub/leaf.py":     "from ..core import run\n",
	},
	"java": {
		"src/main/java/com/foo/App.java":         "package com.foo;\nimport com.foo.util.Helper;\nimport java.util.List;\nimport static com.foo.util.Helper.run;\nimport com.foo.util.*;\n",
		"src/main/java/com/foo/util/Helper.java": "package com.foo.util;\n",
		"src/main/java/com/foo/util/Other.java":  "package com.foo.util;\n",
	},
	"dart": {
		"pubspec.yaml":       "name: app\n",
		"lib/app.dart":       "import 'package:app/src/model.dart';\nimport 'src/model.dart';\nimport 'package:http/http.dart';\nimport 'dart:io';\npart 'app.g.dart';\n",
		"lib/src/model.dart": "class Model {}\n",
		"lib/app.g.dart":     "part of 'app.dart';\n",
	},
}

// An import resolves to the project files it names: a Go package, a templ file, a relative JavaScript module with its
// extension or index file, a Rust module or path, a Python module, a Java class or package, and a Dart file or package.
// An external dependency resolves to nothing, without an error.
func TestImportsResolveToTheProjectFilesOfEachLanguage(t *testing.T) {
	tests := []struct {
		name string
		lang string
		file string
		line int
		want []string
	}{
		{name: "go package of the module", lang: "go", file: "app/main.go", line: 5, want: []string{"lib/util.go:1", "lib/view.templ:1"}},
		{name: "go standard package", lang: "go", file: "app/main.go", line: 4, want: nil},
		{name: "go external module", lang: "go", file: "app/main.go", line: 6, want: nil},
		{name: "templ imports a Go package", lang: "templ", file: "app/page.templ", line: 3, want: []string{"lib/util.go:1", "lib/view.templ:1"}},
		{name: "js relative file", lang: "javascript", file: "web/a.ts", line: 1, want: []string{"web/b.ts:1"}},
		{name: "js index file", lang: "javascript", file: "web/a.ts", line: 2, want: []string{"web/dir/index.ts:1"}},
		{name: "js extension written as js maps to ts", lang: "javascript", file: "web/a.ts", line: 3, want: []string{"web/c.ts:1"}},
		{name: "js bare package", lang: "javascript", file: "web/a.ts", line: 4, want: nil},
		{name: "js parent folder maps js to tsx", lang: "javascript", file: "web/a.ts", line: 5, want: []string{"up/s.tsx:1"}},
		{name: "js explicit extension", lang: "javascript", file: "web/a.ts", line: 6, want: []string{"web/data.json:1"}},
		{name: "js path that leaves the project", lang: "javascript", file: "web/a.ts", line: 7, want: nil},
		{name: "rust mod declaration", lang: "rust", file: "src/main.rs", line: 1, want: []string{"src/model.rs:1"}},
		{name: "rust mod without a file", lang: "rust", file: "src/main.rs", line: 2, want: nil},
		{name: "rust crate path", lang: "rust", file: "src/main.rs", line: 3, want: []string{"src/model.rs:1"}},
		{name: "rust standard path", lang: "rust", file: "src/main.rs", line: 4, want: nil},
		{name: "rust grouped use resolves the module", lang: "rust", file: "src/main.rs", line: 5, want: []string{"src/util/mod.rs:1"}},
		{name: "python external module", lang: "python", file: "pkg/app.py", line: 1, want: nil},
		{name: "python relative module", lang: "python", file: "pkg/app.py", line: 2, want: []string{"pkg/core.py:1"}},
		{name: "python absolute package", lang: "python", file: "pkg/app.py", line: 3, want: []string{"pkg/sub/__init__.py:1"}},
		{name: "python parent relative module", lang: "python", file: "pkg/sub/leaf.py", line: 1, want: []string{"pkg/core.py:1"}},
		{name: "java class of the source root", lang: "java", file: "src/main/java/com/foo/App.java", line: 2, want: []string{"src/main/java/com/foo/util/Helper.java:1"}},
		{name: "java standard class", lang: "java", file: "src/main/java/com/foo/App.java", line: 3, want: nil},
		{name: "java static member resolves its class", lang: "java", file: "src/main/java/com/foo/App.java", line: 4, want: []string{"src/main/java/com/foo/util/Helper.java:1"}},
		{name: "java wildcard resolves the package", lang: "java", file: "src/main/java/com/foo/App.java", line: 5, want: []string{"src/main/java/com/foo/util/Helper.java:1", "src/main/java/com/foo/util/Other.java:1"}},
		{name: "dart package of the pubspec", lang: "dart", file: "lib/app.dart", line: 1, want: []string{"lib/src/model.dart:1"}},
		{name: "dart relative file", lang: "dart", file: "lib/app.dart", line: 2, want: []string{"lib/src/model.dart:1"}},
		{name: "dart external package", lang: "dart", file: "lib/app.dart", line: 3, want: nil},
		{name: "dart sdk library", lang: "dart", file: "lib/app.dart", line: 4, want: nil},
		{name: "dart part file", lang: "dart", file: "lib/app.dart", line: 5, want: []string{"lib/app.g.dart:1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			module, scope, _ := navFixture(t, importFixtures[tt.lang])

			got, err := module.ResolveImport.Execute(context.Background(), scope, tt.file, tt.line)

			require.NoError(t, err)
			assert.Equal(t, tt.want, locText(got))
		})
	}
}

// A symbolic link that leaves the project is not followed: it resolves to nothing.
func TestImportOfASymbolicLinkLeavingTheProjectResolvesToNothing(t *testing.T) {
	module, scope, root := navFixture(t, map[string]string{
		"web/a.ts": "import l from './link';\n",
	})
	outside := filepath.Join(t.TempDir(), "secret.ts")
	require.NoError(t, os.WriteFile(outside, []byte("export default 1\n"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "web", "link.ts")))

	got, err := module.ResolveImport.Execute(context.Background(), scope, "web/a.ts", 1)

	require.NoError(t, err)
	assert.Empty(t, got.Targets)
}

// A line that starts no import resolves to nothing, and a file that does not exist is not found.
func TestImportOfALineWithoutAnImportAndOfAMissingFile(t *testing.T) {
	module, scope, _ := navFixture(t, importFixtures["go"])

	got, err := module.ResolveImport.Execute(context.Background(), scope, "app/main.go", 1)
	require.NoError(t, err)
	assert.Empty(t, got.Targets)

	_, err = module.ResolveImport.Execute(context.Background(), scope, "app/absent.go", 3)
	require.Error(t, err)
	assert.ErrorIs(t, err, treeerrors.PathNotFound(""))

	_, err = module.ResolveImport.Execute(context.Background(), scope, "../outside.go", 3)
	require.Error(t, err, "a path that leaves the project is refused")
}

// A task on a node: definitions and imports are answered by the node, which resolves them from its own files, and the
// references are read through the node's search. This PC reads no file of the task.
func TestRemoteTaskNavigationIsAnsweredByItsNode(t *testing.T) {
	node := &recordingNode{
		definitions: models.DefinitionResult{Definitions: []models.Definition{definitionOf(t, "Render", "app/main.go", 5, models.RankSameFile)}},
		imports:     models.ImportResult{Targets: []models.Location{locationOf(t, "lib/util.go", 1)}},
	}
	module, taskID, _ := remoteModule(t, node)
	ctx := context.Background()

	defs, err := module.FindDefinitions.Execute(ctx, models.TaskScope(taskID), "Render", "app/main.go")
	require.NoError(t, err)
	assert.Equal(t, []string{"same_file app/main.go:5"}, defText(defs))

	imports, err := module.ResolveImport.Execute(ctx, models.TaskScope(taskID), "app/main.go", 3)
	require.NoError(t, err)
	assert.Equal(t, []string{"lib/util.go:1"}, locText(imports))

	assert.Equal(t, []string{"Render|app/main.go", "app/main.go:3"}, node.navCalls, "each navigation asks the node once, with its own arguments")
	assert.Equal(t, 0, node.calls, "the navigation does not read the node's files through the file routes")
}

// A node that predates the navigation routes is named so the user updates it, for both the definitions and the imports.
func TestRemoteTaskNavigationOnAnOldNodeAsksToUpdateTheNode(t *testing.T) {
	node := &recordingNode{navErr: treeerrors.NodeNeedsUpdate()}
	module, taskID, _ := remoteModule(t, node)

	_, err := module.FindDefinitions.Execute(context.Background(), models.TaskScope(taskID), "Render", "")
	assert.ErrorIs(t, err, treeerrors.NodeNeedsUpdate())

	_, err = module.ResolveImport.Execute(context.Background(), models.TaskScope(taskID), "app/main.go", 1)
	assert.ErrorIs(t, err, treeerrors.NodeNeedsUpdate())
}

// definitionOf builds a definition of a function named name at path:line, with rank.
func definitionOf(t *testing.T, name string, path string, line int, rank models.DefinitionRank) models.Definition {
	t.Helper()
	symbol, err := models.NewSymbol(name, models.KindFunction, path, line)
	require.NoError(t, err)
	definition, err := models.NewDefinition(symbol, rank)
	require.NoError(t, err)
	return definition
}

// locationOf builds a location of path:line.
func locationOf(t *testing.T, path string, line int) models.Location {
	t.Helper()
	location, err := models.NewLocation(path, line)
	require.NoError(t, err)
	return location
}

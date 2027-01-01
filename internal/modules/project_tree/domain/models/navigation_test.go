package models_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
)

func TestNavigationNameAcceptsOneWordAndTrimsIt(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		want    string
		wantErr bool
	}{
		{name: "plain identifier", text: "Render", want: "Render"},
		{name: "surrounding spaces are trimmed", text: "  Render \n", want: "Render"},
		{name: "dollar sign is part of a JavaScript name", text: "$el", want: "$el"},
		{name: "empty", text: "", wantErr: true},
		{name: "blank", text: "   ", wantErr: true},
		{name: "two words", text: "Render Page", wantErr: true},
		{name: "tab inside", text: "a\tb", wantErr: true},
		{name: "longer than the limit", text: strings.Repeat("a", models.MaxSymbolQueryLength+1), wantErr: true},
		{name: "exactly the limit", text: strings.Repeat("a", models.MaxSymbolQueryLength), want: strings.Repeat("a", models.MaxSymbolQueryLength)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := models.NavigationName(tt.text)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestLocationRejectsPathsOutsideTheRootAndLinesBelowOne(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		line    int
		wantErr bool
	}{
		{name: "relative file", path: "internal/a.go", line: 3},
		{name: "first line", path: "a.go", line: 1},
		{name: "escapes the root", path: "../a.go", line: 1, wantErr: true},
		{name: "absolute", path: "/etc/passwd", line: 1, wantErr: true},
		{name: "empty path", path: "", line: 1, wantErr: true},
		{name: "line zero", path: "a.go", line: 0, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := models.NewLocation(tt.path, tt.line)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.path, got.Path())
			assert.Equal(t, tt.line, got.Line())
		})
	}
}

func TestLanguageOfGroupsExtensionsIntoOneLanguage(t *testing.T) {
	tests := map[string]string{
		"main.go":       "go",
		"view.templ":    "go",
		"app.tsx":       "javascript",
		"lib/util.mjs":  "javascript",
		"src/lib.rs":    "rust",
		"pkg/mod.py":    "python",
		"stub.pyi":      "python",
		"src/Main.java": "java",
		"lib/home.dart": "dart",
		"README.md":     "",
		"Makefile":      "",
		"Upper/CASE.GO": "go",
	}
	for path, want := range tests {
		assert.Equal(t, want, models.LanguageOf(path), path)
	}
}

func TestRankDefinitionPrefersTheSameFileThenImportsThenLanguage(t *testing.T) {
	from := "app/main.go"
	imported := map[string]bool{"lib/util.go": true}
	cases := []struct {
		name string
		path string
		want models.DefinitionRank
	}{
		{name: "same file", path: "app/main.go", want: models.RankSameFile},
		{name: "imported file", path: "lib/util.go", want: models.RankImported},
		{name: "same language elsewhere", path: "other/x.go", want: models.RankSameLanguage},
		{name: "other language", path: "web/x.ts", want: models.RankOther},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			symbol, err := models.NewSymbol("Render", models.KindFunction, tt.path, 4)
			require.NoError(t, err)
			assert.Equal(t, tt.want, models.RankDefinition(symbol, from, imported))
		})
	}
}

func TestSortDefinitionsOrdersByRankThenPathThenLine(t *testing.T) {
	defined := func(path string, line int, rank models.DefinitionRank) models.Definition {
		symbol, err := models.NewSymbol("Run", models.KindFunction, path, line)
		require.NoError(t, err)
		definition, err := models.NewDefinition(symbol, rank)
		require.NoError(t, err)
		return definition
	}
	defs := []models.Definition{
		defined("z/last.go", 1, models.RankOther),
		defined("b/two.go", 9, models.RankSameLanguage),
		defined("a/one.go", 20, models.RankSameLanguage),
		defined("a/one.go", 2, models.RankSameLanguage),
		defined("app/main.go", 7, models.RankSameFile),
	}

	models.SortDefinitions(defs)

	var got []string
	for _, d := range defs {
		got = append(got, fmt.Sprintf("%s %s:%d", d.Rank().Wire(), d.Symbol().Path(), d.Symbol().Line()))
	}
	assert.Equal(t, []string{
		"same_file app/main.go:7",
		"same_language a/one.go:2",
		"same_language a/one.go:20",
		"same_language b/two.go:9",
		"other z/last.go:1",
	}, got)
}

func TestNewDefinitionRejectsAnUnknownRank(t *testing.T) {
	symbol, err := models.NewSymbol("Run", models.KindFunction, "a.go", 1)
	require.NoError(t, err)
	_, err = models.NewDefinition(symbol, models.DefinitionRank(0))
	require.Error(t, err)
}

func TestParseDefinitionRankReadsTheWireNames(t *testing.T) {
	for _, rank := range []models.DefinitionRank{models.RankSameFile, models.RankImported, models.RankSameLanguage, models.RankOther} {
		got, ok := models.ParseDefinitionRank(rank.Wire())
		require.True(t, ok)
		assert.Equal(t, rank, got)
	}
	_, ok := models.ParseDefinitionRank("bogus")
	assert.False(t, ok)
}

func TestFlattenReferencesKeepsTheLimitAndReportsTruncation(t *testing.T) {
	files := []models.ContentFile{
		{Path: "a.go", Total: 2, Matches: []models.ContentMatch{{Line: 1, Col: 2, Len: 3, Snippet: "x"}, {Line: 4, Col: 1, Len: 3, Snippet: "y"}}},
		{Path: "b.go", Total: 1, Matches: []models.ContentMatch{{Line: 9, Col: 5, Len: 3, Snippet: "z"}}},
	}

	all := models.FlattenReferences(files, false, 10)
	assert.Equal(t, 3, len(all.References))
	assert.False(t, all.Truncated)

	cut := models.FlattenReferences(files, false, 2)
	assert.Len(t, cut.References, 2)
	assert.True(t, cut.Truncated)

	passed := models.FlattenReferences(files, true, 10)
	assert.True(t, passed.Truncated, "a content search that already dropped files reports it")
}

func TestFlattenReferencesReportsMatchesCappedPerFile(t *testing.T) {
	files := []models.ContentFile{{Path: "a.go", Total: 3, Matches: []models.ContentMatch{{Line: 1, Col: 2, Len: 3, Snippet: "x"}}}}

	assert.True(t, models.FlattenReferences(files, false, 10).Truncated)
}

package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
)

func TestNewSymbolAcceptsValidFields(t *testing.T) {
	symbol, err := models.NewSymbol("Greeter", models.KindStruct, "pkg/g.go", 4)
	require.NoError(t, err)
	require.Equal(t, "Greeter", symbol.Name())
	require.Equal(t, models.KindStruct, symbol.Kind())
	require.Equal(t, "pkg/g.go", symbol.Path())
	require.Equal(t, 4, symbol.Line())
}

func TestNewSymbolRejectsInvalidFields(t *testing.T) {
	tests := []struct {
		name string
		sym  string
		kind models.SymbolKind
		path string
		line int
	}{
		{"empty name", "", models.KindFunction, "a.go", 1},
		{"empty kind", "Foo", "", "a.go", 1},
		{"empty path", "Foo", models.KindFunction, "", 1},
		{"absolute path", "Foo", models.KindFunction, "/etc/a.go", 1},
		{"parent segment", "Foo", models.KindFunction, "../a.go", 1},
		{"dot segment", "Foo", models.KindFunction, "./a.go", 1},
		{"line zero", "Foo", models.KindFunction, "a.go", 0},
		{"negative line", "Foo", models.KindFunction, "a.go", -3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := models.NewSymbol(tt.sym, tt.kind, tt.path, tt.line)
			require.ErrorIs(t, err, models.ErrInvalidSymbol)
		})
	}
}

func TestNewSymbolQueryTrimsAndKeepsText(t *testing.T) {
	query, err := models.NewSymbolQuery("  Greeter ", 20)
	require.NoError(t, err)
	require.Equal(t, "Greeter", query.Text())
	require.Equal(t, 20, query.Limit())
}

func TestNewSymbolQueryRejectsBlankText(t *testing.T) {
	_, err := models.NewSymbolQuery("   ", 10)
	require.ErrorIs(t, err, treeerrors.InvalidSearch(""))
}

func TestNewSymbolQueryRejectsTooLongText(t *testing.T) {
	_, err := models.NewSymbolQuery(strings.Repeat("a", models.MaxSymbolQueryLength+1), 10)
	require.ErrorIs(t, err, treeerrors.InvalidSearch(""))
}

func TestNewSymbolQueryBoundsLimit(t *testing.T) {
	_, err := models.NewSymbolQuery("x", 0)
	require.ErrorIs(t, err, treeerrors.InvalidSearch(""))

	_, err = models.NewSymbolQuery("x", models.MaxSymbolResults+1)
	require.ErrorIs(t, err, treeerrors.InvalidSearch(""))

	query, err := models.NewSymbolQuery("x", models.MaxSymbolResults)
	require.NoError(t, err)
	require.Equal(t, models.MaxSymbolResults, query.Limit())
}

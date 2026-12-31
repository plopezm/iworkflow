package models_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
)

func TestSymbolNameScoreMatchesCaseInsensitively(t *testing.T) {
	score, ok := models.SymbolNameScore("GREETER", "greeter")
	require.True(t, ok)
	require.Positive(t, score)
}

func TestSymbolNameScoreRanksTiers(t *testing.T) {
	exact, okExact := models.SymbolNameScore("tree", "Tree")
	prefix, okPrefix := models.SymbolNameScore("tree", "TreeView")
	substring, okSub := models.SymbolNameScore("tree", "renderTree")
	subsequence, okSeq := models.SymbolNameScore("trv", "TreeView")
	typo, okTypo := models.SymbolNameScore("treee", "Tree")

	require.True(t, okExact && okPrefix && okSub && okSeq && okTypo)
	require.Greater(t, exact, prefix)
	require.Greater(t, prefix, substring)
	require.Greater(t, substring, subsequence)
	require.Greater(t, subsequence, typo)
}

func TestSymbolNameScoreRejectsNonMatches(t *testing.T) {
	tests := []struct {
		name  string
		query string
		sym   string
	}{
		{"unrelated", "xyz", "Greeter"},
		{"blank query", "   ", "Greeter"},
		{"empty query", "", "Greeter"},
		{"short typo is not approximated", "ab", "ac"},
		{"letters out of order", "rtg", "Greeter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok := models.SymbolNameScore(tt.query, tt.sym)
			require.False(t, ok)
		})
	}
}

func TestSymbolNameScoreAcceptsOneTypo(t *testing.T) {
	_, ok := models.SymbolNameScore("greter", "Greeter")
	require.True(t, ok)
}

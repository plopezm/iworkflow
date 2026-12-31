package application

import (
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
)

func TestFuzzyScoreMatchesASubsequenceWithPositions(t *testing.T) {
	_, positions, ok := fuzzyScore("src/main.rs", "smr")

	require.True(t, ok)
	require.Equal(t, []int{0, 4, 9}, positions)
}

func TestFuzzyScoreIsCaseInsensitive(t *testing.T) {
	_, positions, ok := fuzzyScore("README.md", "rdm")

	require.True(t, ok)
	require.Equal(t, []int{0, 3, 4}, positions)
}

func TestFuzzyScoreRejectsTextWithoutTheSubsequence(t *testing.T) {
	_, _, ok := fuzzyScore("a.rs", "zzz")

	require.False(t, ok)
}

func TestFuzzyScoreEmptyQueryMatchesWithoutPositions(t *testing.T) {
	score, positions, ok := fuzzyScore("a.rs", "")

	require.True(t, ok)
	require.Equal(t, 0, score)
	require.Empty(t, positions)
}

func TestFuzzyScorePrefersBoundaryAndConsecutiveRuns(t *testing.T) {
	tight, _, tightOK := fuzzyScore("config/server.go", "srv")
	scattered, _, scatteredOK := fuzzyScore("sxxrxxv.go", "srv")

	require.True(t, tightOK)
	require.True(t, scatteredOK)
	require.Greater(t, tight, scattered)
}

func TestFuzzyPositionsAreCharacterIndexesNotBytes(t *testing.T) {
	// "ñ" takes two bytes: the "o" of "año" is character 10 and byte 11.
	_, positions, ok := fuzzyScore("carpeta/año.md", "ao")

	require.True(t, ok)
	require.Equal(t, []int{8, 10}, positions)
}

func TestRankFuzzyPutsFileNameMatchesBeforePathOnlyMatches(t *testing.T) {
	hits := rankFuzzy([]string{"docs/main_notes/a.md", "src/main.rs"}, "main", 10)

	require.Len(t, hits, 2)
	require.Equal(t, "src/main.rs", hits[0].Path)
	require.True(t, hits[0].InName)
	require.Equal(t, []int{4, 5, 6, 7}, hits[0].Positions)
	require.Equal(t, "docs/main_notes/a.md", hits[1].Path)
	require.False(t, hits[1].InName)
}

func TestRankFuzzyOrdersTiesByLengthThenPath(t *testing.T) {
	hits := rankFuzzy([]string{"b/xa.go", "a/xa.go", "xa.go"}, "xa", 10)

	require.Equal(t, []string{"xa.go", "a/xa.go", "b/xa.go"}, hitPaths(hits))
}

func TestRankFuzzyKeepsOnlyTheLimitAndDropsNonMatches(t *testing.T) {
	hits := rankFuzzy([]string{"a1.go", "a2.go", "zzz.go", "a3.go"}, "a", 2)

	require.Equal(t, []string{"a1.go", "a2.go"}, hitPaths(hits))
}

func hitPaths(hits []models.FileHit) []string {
	paths := make([]string, 0, len(hits))
	for _, hit := range hits {
		paths = append(paths, hit.Path)
	}
	return paths
}

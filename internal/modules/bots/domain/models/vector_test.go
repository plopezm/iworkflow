package models_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

func TestCosine(t *testing.T) {
	same, ok := models.Cosine([]float32{1, 0}, []float32{1, 0})
	require.True(t, ok)
	assert.InDelta(t, 1.0, same, 1e-6)

	orthogonal, ok := models.Cosine([]float32{1, 0}, []float32{0, 1})
	require.True(t, ok)
	assert.InDelta(t, 0.0, orthogonal, 1e-6)

	partial, ok := models.Cosine([]float32{1, 1}, []float32{1, 0})
	require.True(t, ok)
	assert.InDelta(t, 1/math.Sqrt2, partial, 1e-6)

	zero, ok := models.Cosine([]float32{0, 0}, []float32{1, 0})
	require.True(t, ok, "a zero vector is comparable and scores 0")
	assert.Equal(t, 0.0, zero)
}

func TestCosineRefusesDifferentOrEmptyDimensions(t *testing.T) {
	_, ok := models.Cosine([]float32{1, 0}, []float32{1, 0, 0})
	assert.False(t, ok)
	_, ok = models.Cosine(nil, nil)
	assert.False(t, ok)
}

func TestFuseRanksRewardsKeysPresentInBothLists(t *testing.T) {
	fused := models.FuseRanks(60, []string{"a", "b", "c"}, []string{"c", "a", "d"})
	keys := make([]string, 0, len(fused))
	for _, entry := range fused {
		keys = append(keys, entry.Key)
	}
	assert.Equal(t, []string{"a", "c", "b", "d"}, keys)
	assert.Greater(t, fused[0].Score, fused[1].Score)
}

func TestFuseRanksWithNoListsIsEmpty(t *testing.T) {
	assert.Empty(t, models.FuseRanks(60, []string{}, nil))
}

package models

import (
	"math"
	"sort"
)

// Cosine returns the cosine similarity of two vectors. ok is false when the vectors cannot be compared (empty or of
// different dimensions). A zero vector is comparable and scores 0.
func Cosine(a []float32, b []float32) (score float64, ok bool) {
	if len(a) == 0 || len(a) != len(b) {
		return 0, false
	}
	var dot, normA, normB float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		normA += x * x
		normB += y * y
	}
	if normA == 0 || normB == 0 {
		return 0, true
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB)), true
}

// Fused is a key with its fused score.
type Fused[K comparable] struct {
	Key   K
	Score float64
}

// FuseRanks merges ranked lists with reciprocal rank fusion: a key scores the sum of 1/(k+rank) over the lists that
// hold it, rank counted from 1. Keys with equal scores keep the order in which they first appear, so the first list
// wins ties. Keys are not compared across lists by value, only by identity.
func FuseRanks[K comparable](k int, rankings ...[]K) []Fused[K] {
	scores := map[K]float64{}
	var order []K
	for _, ranking := range rankings {
		for rank, key := range ranking {
			if _, seen := scores[key]; !seen {
				order = append(order, key)
			}
			scores[key] += 1 / float64(k+rank+1)
		}
	}
	fused := make([]Fused[K], 0, len(order))
	for _, key := range order {
		fused = append(fused, Fused[K]{Key: key, Score: scores[key]})
	}
	sort.SliceStable(fused, func(i, j int) bool { return fused[i].Score > fused[j].Score })
	return fused
}

package models

import (
	"strings"
	"unicode/utf8"
)

// Score tiers of SymbolNameScore. Each tier is strictly above the next one even with its worst penalty.
const (
	scoreExact       int = 1000
	scorePrefix      int = 800
	scoreSubstring   int = 600
	scoreSubsequence int = 300
	scoreTypo        int = 200
	// maxSubstringPenalty caps how much a late substring position lowers its score.
	maxSubstringPenalty int = 100
	// maxSubsequencePenalty caps the gaps between matched letters.
	maxSubsequencePenalty int = 100
	// typoPenaltyPerEdit is subtracted for each edit of a typo match.
	typoPenaltyPerEdit int = 50
	// minTypoQuery is the shortest query that may match with typos, so short words do not match everything.
	minTypoQuery int = 4
	// maxTypoName bounds the names compared by edit distance.
	maxTypoName int = 256
)

// SymbolNameScore scores how well query matches name, ignoring letter case. Higher is better and the
// second result is false when the name does not match at all. Tiers, best first: exact name, prefix,
// substring, letters in order (camel-case initials such as "trv" for TreeView), and one or two typos for
// queries of at least minTypoQuery characters (pure).
func SymbolNameScore(query string, name string) (int, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	n := strings.ToLower(name)
	if q == "" {
		return 0, false
	}
	if n == q {
		return scoreExact, true
	}
	if strings.HasPrefix(n, q) {
		return scorePrefix, true
	}
	if pos := strings.Index(n, q); pos >= 0 {
		return scoreSubstring - min(utf8.RuneCountInString(n[:pos]), maxSubstringPenalty), true
	}
	if span, ok := subsequenceSpan(q, n); ok {
		return scoreSubsequence - min(span-utf8.RuneCountInString(q), maxSubsequencePenalty), true
	}
	if utf8.RuneCountInString(q) >= minTypoQuery && len(n) <= maxTypoName {
		distance := editDistance(q, n)
		if distance <= maxTypoDistance(q) {
			return scoreTypo - typoPenaltyPerEdit*distance, true
		}
	}
	return 0, false
}

// subsequenceSpan reports whether every rune of q appears in n in the same order, and the number of
// runes of n from the first matched rune to the last one (pure).
func subsequenceSpan(q string, n string) (int, bool) {
	want := []rune(q)
	first := -1
	last := -1
	next := 0
	for index, r := range []rune(n) {
		if next == len(want) {
			break
		}
		if r == want[next] {
			if first < 0 {
				first = index
			}
			last = index
			next++
		}
	}
	if next < len(want) {
		return 0, false
	}
	return last - first + 1, true
}

// maxTypoDistance allows one edit for short queries and two for longer ones (pure).
func maxTypoDistance(q string) int {
	if utf8.RuneCountInString(q) < 8 {
		return 1
	}
	return 2
}

// editDistance is the Levenshtein distance between two strings, counted in runes (pure).
func editDistance(a string, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	previous := make([]int, len(rb)+1)
	current := make([]int, len(rb)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		current[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous, current = current, previous
	}
	return previous[len(rb)]
}

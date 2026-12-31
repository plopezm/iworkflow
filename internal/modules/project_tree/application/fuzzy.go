package application

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// Weights of the approximate match. A match that starts a word (a separator or a camel hump before it) and a run
// of consecutive matches are rewarded; every skipped character between two matches is a small penalty.
const (
	scoreMatch       int = 16
	scoreBoundary    int = 10
	scoreConsecutive int = 15
	scoreGap         int = -1
)

// wordSeparators end a word: a match right after one of them starts a new word.
const wordSeparators string = "/._- "

// fuzzyScore reports how well query matches text as a case-insensitive subsequence (pure). It returns the score,
// the character indexes of the matched characters, and false when query is not a subsequence of text. An empty query
// matches every text with score 0. The alignment is the best one among those that start at the first occurrence of
// the query's first character and at every word start with that character, so a match starting a word beats one
// scattered from the first letter.
func fuzzyScore(text string, query string) (int, []int, bool) {
	runes := []rune(text)
	needle := []rune(strings.ToLower(query))
	if len(needle) == 0 {
		return 0, nil, true
	}
	folded := foldRunes(runes)
	first := slices.Index(folded, needle[0])
	if first < 0 {
		return 0, nil, false
	}
	starts := []int{first}
	for at := first + 1; at < len(folded); at++ {
		if folded[at] == needle[0] && isWordStart(runes, at) {
			starts = append(starts, at)
		}
	}
	bestScore := 0
	var bestPositions []int
	found := false
	for _, start := range starts {
		positions, ok := greedyPositions(folded, needle, start)
		if !ok {
			continue
		}
		score := alignmentScore(runes, positions)
		if !found || score > bestScore {
			bestScore, bestPositions, found = score, positions, true
		}
	}
	return bestScore, bestPositions, found
}

// greedyPositions matches needle left to right in folded, beginning at start (pure).
func greedyPositions(folded []rune, needle []rune, start int) ([]int, bool) {
	positions := make([]int, 0, len(needle))
	at := start
	for _, want := range needle {
		for at < len(folded) && folded[at] != want {
			at++
		}
		if at == len(folded) {
			return nil, false
		}
		positions = append(positions, at)
		at++
	}
	return positions, true
}

// alignmentScore scores the matched positions of text (pure).
func alignmentScore(runes []rune, positions []int) int {
	score := 0
	for i, at := range positions {
		score += scoreMatch
		if isWordStart(runes, at) {
			score += scoreBoundary
		}
		if i == 0 {
			continue
		}
		if gap := at - positions[i-1] - 1; gap == 0 {
			score += scoreConsecutive
		} else {
			score += gap * scoreGap
		}
	}
	return score
}

// isWordStart reports whether the character at index starts a word: the first character, a character after a
// separator, or an upper-case letter after a lower-case one (pure).
func isWordStart(runes []rune, index int) bool {
	if index == 0 {
		return true
	}
	previous := runes[index-1]
	if strings.ContainsRune(wordSeparators, previous) {
		return true
	}
	return unicode.IsLower(previous) && unicode.IsUpper(runes[index])
}

// foldRunes lower-cases every rune for comparison; the positions keep their index (pure).
func foldRunes(runes []rune) []rune {
	folded := make([]rune, len(runes))
	for i, r := range runes {
		folded[i] = unicode.ToLower(r)
	}
	return folded
}

// rankFuzzy returns the best limit files for query, ordered by: a match in the file name before a match only in a
// directory, then the higher score, then the shorter path, then the path. Files that do not match are dropped (pure).
func rankFuzzy(files []string, query string, limit int) []models.FileHit {
	hits := make([]models.FileHit, 0, len(files))
	for _, path := range files {
		if hit, ok := fuzzyHit(path, query); ok {
			hits = append(hits, hit)
		}
	}
	slices.SortFunc(hits, func(a models.FileHit, b models.FileHit) int {
		return cmp.Or(
			cmp.Compare(boolRank(a.InName), boolRank(b.InName)),
			cmp.Compare(b.Score, a.Score),
			cmp.Compare(len(a.Path), len(b.Path)),
			strings.Compare(a.Path, b.Path),
		)
	})
	return hits[:min(limit, len(hits))]
}

// fuzzyHit matches query against the file name of path first and against the whole path second. Positions index the
// whole path (pure).
func fuzzyHit(path string, query string) (models.FileHit, bool) {
	nameStart := strings.LastIndex(path, "/") + 1
	nameOffset := utf8.RuneCountInString(path[:nameStart])
	if score, positions, ok := fuzzyScore(path[nameStart:], query); ok {
		return models.FileHit{Path: path, Positions: shifted(positions, nameOffset), InName: true, Score: score}, true
	}
	if score, positions, ok := fuzzyScore(path, query); ok {
		return models.FileHit{Path: path, Positions: positions, InName: false, Score: score}, true
	}
	return models.FileHit{}, false
}

// shifted adds offset to every position, into a new slice (pure).
func shifted(positions []int, offset int) []int {
	if len(positions) == 0 {
		return nil
	}
	moved := make([]int, 0, len(positions))
	for _, at := range positions {
		moved = append(moved, at+offset)
	}
	return moved
}

// boolRank sorts true before false (pure).
func boolRank(inName bool) int {
	if inName {
		return 0
	}
	return 1
}

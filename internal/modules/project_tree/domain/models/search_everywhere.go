package models

// Limits of an everywhere search, so one query cannot flood the search window.
const (
	// MaxEverywhereFiles is the number of file hits one search returns.
	MaxEverywhereFiles int = 50
	// MaxEverywhereContentFiles is the number of files with content hits one search returns.
	MaxEverywhereContentFiles int = 20
)

// FileHit is a file whose path approximately matches the typed text. Positions are the 0-based character indexes
// of the path that matched, in order, for highlighting. InName reports whether the match is in the file name; a name
// match ranks before a match that is only in a directory.
type FileHit struct {
	Path      string
	Positions []int
	InName    bool
	Score     int
}

// SearchEverywhereResult groups the hits of one search by kind. Indexing is set when the file index of the root is
// still being built, so Files may be incomplete and the search should be asked again.
type SearchEverywhereResult struct {
	Files            []FileHit
	FilesTruncated   bool
	Content          []ContentFile
	ContentTruncated bool
	Indexing         bool
}

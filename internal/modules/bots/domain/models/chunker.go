package models

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// ChunkOptions bounds a chunk, in characters, and the overlap between the pieces of a paragraph too long for one chunk.
type ChunkOptions struct {
	MaxChars int
	Overlap  int
}

// DefaultChunkOptions are the sizes used when none are configured.
func DefaultChunkOptions() ChunkOptions { return ChunkOptions{MaxChars: 800, Overlap: 120} }

var paragraphBreak = regexp.MustCompile(`\n\s*\n`)

// ChunkText splits text into chunks of at most MaxChars characters, deterministically. Paragraphs (separated by blank
// lines) are packed together while they fit. A paragraph longer than MaxChars is cut into windows of MaxChars whose
// neighbours share Overlap characters, so a sentence cut in two is still found whole in one of the windows.
func ChunkText(text string, opts ChunkOptions) ([]string, error) {
	if opts.MaxChars <= 0 || opts.Overlap < 0 || opts.Overlap >= opts.MaxChars {
		return nil, fmt.Errorf("%w: chunks of %d characters with overlap %d", berrors.ErrInvalidMemory, opts.MaxChars, opts.Overlap)
	}
	var chunks []string
	current := ""
	flush := func() {
		if current != "" {
			chunks = append(chunks, current)
			current = ""
		}
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	for _, raw := range paragraphBreak.Split(normalized, -1) {
		paragraph := strings.TrimSpace(raw)
		if paragraph == "" {
			continue
		}
		if utf8.RuneCountInString(paragraph) > opts.MaxChars {
			flush()
			chunks = append(chunks, windows(paragraph, opts)...)
			continue
		}
		switch {
		case current == "":
			current = paragraph
		case utf8.RuneCountInString(current)+2+utf8.RuneCountInString(paragraph) <= opts.MaxChars:
			current += "\n\n" + paragraph
		default:
			flush()
			current = paragraph
		}
	}
	flush()
	return chunks, nil
}

// windows cuts a long paragraph into pieces of MaxChars runes, each starting Overlap runes before the previous one ends.
func windows(paragraph string, opts ChunkOptions) []string {
	runes := []rune(paragraph)
	step := opts.MaxChars - opts.Overlap
	var out []string
	for start := 0; ; start += step {
		end := min(start+opts.MaxChars, len(runes))
		out = append(out, string(runes[start:end]))
		if end == len(runes) {
			return out
		}
	}
}

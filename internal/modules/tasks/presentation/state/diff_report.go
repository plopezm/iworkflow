package state

import "strings"

// FilePatch is one file of the diff extracted from a unified patch.
type FilePatch struct {
	Name  string
	Lines []string
}

// SplitPatchByFile splits a unified patch into one chunk per `diff --git` header. Lines before the first header
// (or the whole patch when there is no header) are grouped into a nameless chunk so nothing is lost. An empty patch
// yields no chunks.
func SplitPatchByFile(patch string) []FilePatch {
	var files []FilePatch
	for _, line := range splitPatchLines(patch) {
		if strings.HasPrefix(line, "diff --git") {
			files = append(files, FilePatch{Name: FileNameFromHeader(line), Lines: []string{line}})
			continue
		}
		if len(files) == 0 {
			files = append(files, FilePatch{Name: "", Lines: []string{line}})
			continue
		}
		files[len(files)-1].Lines = append(files[len(files)-1].Lines, line)
	}
	return files
}

// FileNameFromHeader extracts the `b/` path of a `diff --git a/x b/x` header (the whole header when unparsable).
func FileNameFromHeader(header string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(header, "diff --git"))
	if index := strings.LastIndex(rest, " b/"); index >= 0 {
		return rest[index+3:]
	}
	return rest
}

// splitPatchLines splits a patch the way a unified diff reads it: lines end at a newline, an optional carriage
// return is stripped, and a final line ending does not open a new empty line.
func splitPatchLines(patch string) []string {
	lines := strings.Split(patch, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		result = append(result, strings.TrimSuffix(line, "\r"))
	}
	return result
}

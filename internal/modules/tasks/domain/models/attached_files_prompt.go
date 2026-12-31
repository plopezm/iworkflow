package models

import (
	"strings"
	"unicode"
)

// attachedFilesIntro opens the section that names the files of the task in the first prompt.
const attachedFilesIntro = "Archivos adjuntos (puedes leerlos en la ruta indicada):"

// untitledFile labels a file whose name is blank once cleaned.
const untitledFile = "archivo"

// AttachedFile is a file of the task the agent may read: the name the user gave it and its absolute path.
type AttachedFile struct {
	Name string
	Path string
}

// AttachedFilesPrompt lists the files of the task, one per line, each with the absolute path the agent reads it from. It
// is empty when there are no files. The name is untrusted: every control character and line separator becomes a space
// and the blanks are collapsed, so a name can never start a line of its own or inject text there.
func AttachedFilesPrompt(files []AttachedFile) string {
	if len(files) == 0 {
		return ""
	}
	var section strings.Builder
	section.WriteString(attachedFilesIntro)
	for _, file := range files {
		section.WriteString("\n- " + oneLine(file.Name, untitledFile) + ": " + plainPath(file.Path))
	}
	return section.String()
}

// oneLine turns a free text into a single line: separators and control characters become blanks, and the blanks are
// collapsed. A text that is blank once cleaned gets the fallback.
func oneLine(value string, fallback string) string {
	fields := strings.Fields(separatorsToBlanks(value))
	if len(fields) == 0 {
		return fallback
	}
	return strings.Join(fields, " ")
}

// plainPath keeps a path as it is, but never lets it break the line: separators become blanks, nothing else changes.
func plainPath(path string) string {
	return separatorsToBlanks(path)
}

// separatorsToBlanks replaces every control character and every line or paragraph separator with a blank.
func separatorsToBlanks(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return ' '
		}
		return r
	}, value)
}

package tools

import (
	"path/filepath"
	"strings"
)

// relativeError is an error whose text shows paths relative to the bot's directory. The model reads the text, and the
// host path of the directory tells it nothing it needs. The wrapped error is kept for errors.Is and errors.As.
type relativeError struct {
	msg string
	err error
}

func (e *relativeError) Error() string { return e.msg }

func (e *relativeError) Unwrap() error { return e.err }

// relativeTo returns err with every occurrence of root, and of the real location of root, cut from the paths in its
// text: a path inside the directory becomes relative to it, and the directory itself becomes ".". A path outside the
// directory is left as it is: the model asked for it, and the user granted it. A nil error stays nil.
func relativeTo(root string, err error) error {
	if err == nil || root == "" {
		return err
	}
	msg := err.Error()
	out := msg
	for _, base := range roots(root) {
		out = strings.ReplaceAll(out, base+string(filepath.Separator), "")
		out = replaceWhole(out, base, ".")
	}
	if out == msg {
		return err
	}
	return &relativeError{msg: out, err: err}
}

// roots lists the spellings of the directory: as configured and with its links resolved.
func roots(root string) []string {
	spellings := []string{filepath.Clean(root)}
	if real, err := filepath.EvalSymlinks(root); err == nil && real != spellings[0] {
		spellings = append(spellings, real)
	}
	return spellings
}

// replaceWhole replaces base with with, but only where base is not the start of a longer path element, so a sibling
// directory such as <root>-old is not cut.
func replaceWhole(s, base, with string) string {
	var out strings.Builder
	for {
		i := strings.Index(s, base)
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		end := i + len(base)
		if end < len(s) && s[end] != ' ' && s[end] != ':' && s[end] != ',' && s[end] != ')' && s[end] != '"' && s[end] != '\'' {
			out.WriteString(s[:end])
			s = s[end:]
			continue
		}
		out.WriteString(s[:i])
		out.WriteString(with)
		s = s[end:]
	}
}

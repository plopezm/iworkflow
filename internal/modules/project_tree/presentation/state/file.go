package state

import (
	"strings"

	coreui "iworkflow/internal/core/components"
	"iworkflow/internal/core/linediff"
	"iworkflow/internal/modules/project_tree/domain/models"
)

// FileView is the editor of one project file: the draft under edit, the content on disk, and the line
// marks of the draft against git HEAD.
type FileView struct {
	Scope models.ProjectScope
	Path  string
	// Routes are the endpoints the editor posts to. Empty means the project tree's own (see ProjectFileRoutes).
	Routes FileRoutes
	// Draft is the text in the editor.
	Draft string
	// Loaded is the content on disk now.
	Loaded string
	// Version is the digest of the raw bytes the editor loaded; a save checks it against the file on disk.
	Version string
	// Base is the ContentDigest of the content the editor loaded. The draft is dirty when its ContentDigest differs from
	// it, so a file that changed on disk under a clean draft does not make the draft dirty.
	Base string
	// Conflict is the digest of the version on disk when the file changed under a dirty draft; empty otherwise. It is
	// the version the overwrite action replaces.
	Conflict string
	// Marks holds one mark per line of Draft; empty while git has no base for the file.
	Marks []coreui.LineMark
	// Error is the message of a failed save. The draft stays in the editor.
	Error string
	// ImageURL is set when the file is an image: the page shows it instead of the editor.
	ImageURL string
	// LoadError replaces the editor when the file could not be read.
	LoadError string
}

// Name is the file name shown in the tab and in the editor.
func (v FileView) Name() string {
	return FileName(v.Path)
}

// ScopeWire is the scope in its wire form, for URLs and hidden fields.
func (v FileView) ScopeWire() string {
	return v.Scope.Wire()
}

// Key identifies the editor of this file in the DOM.
func (v FileView) Key() string {
	return ID("pt-file", v.ScopeWire(), v.Path)
}

// FrameID is the box that holds the editor of the file; a poll replaces it when the file changed under a clean draft.
func (v FileView) FrameID() string {
	return ID("pt-frame", v.ScopeWire(), v.Path)
}

// ConflictID is the slot that holds the notice of a conflict, outside the editor so the editor's swaps keep it.
func (v FileView) ConflictID() string {
	return ID("pt-conflict", v.ScopeWire(), v.Path)
}

// ReloadURL is the editor of the file as it is on disk: the reload and discard action.
func (v FileView) ReloadURL() string {
	return withQuery(v.routes().Body, scopeValues(v.ScopeWire(), v.Path))
}

// SaveURL is the endpoint the editor saves to.
func (v FileView) SaveURL() string { return v.routes().Save }

// StateURL is the endpoint the editor asks its state from.
func (v FileView) StateURL() string { return v.routes().State }

func (v FileView) routes() FileRoutes {
	if v.Routes.Body == "" {
		return ProjectFileRoutes()
	}
	return v.Routes
}

// Dirty reports whether the draft differs from the content the editor loaded. Line endings do not count, since the
// browser and the file may disagree on them without any change of the text.
func (v FileView) Dirty() bool {
	return ContentDigest(v.Draft) != v.Base
}

// ContentDigest is the digest of the text with LF line endings. The editor keeps it as its base, so a CRLF file the user
// did not touch is clean.
func ContentDigest(content string) string {
	return models.FileVersion(strings.ReplaceAll(content, "\r\n", "\n"))
}

// IsDirty reports whether the editor holds changes that are not on disk yet (pure).
func IsDirty(draft string, loaded string) bool {
	return draft != loaded
}

// MarksFor marks the lines of draft against base. A nil base (the file is not in git HEAD) has no
// marks (pure).
func MarksFor(base *string, draft string) []coreui.LineMark {
	if base == nil {
		return nil
	}
	marks := linediff.LineMarks(*base, draft)
	result := make([]coreui.LineMark, 0, len(marks))
	for _, mark := range marks {
		result = append(result, lineMark(mark))
	}
	return result
}

// lineMark maps a diff mark to the mark of the editor gutter (pure).
func lineMark(mark linediff.Mark) coreui.LineMark {
	switch mark {
	case linediff.Added:
		return coreui.LineAdded
	case linediff.Modified:
		return coreui.LineModified
	case linediff.Deleted:
		return coreui.LineDeleted
	default:
		return ""
	}
}

// MarkAt returns the mark of line i, or "" (unmarked) when there are fewer marks than lines (pure).
func MarkAt(marks []coreui.LineMark, i int) coreui.LineMark {
	if i < len(marks) {
		return marks[i]
	}
	return ""
}

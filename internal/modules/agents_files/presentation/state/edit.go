package state

import "iworkflow/internal/core/components"

// editFileName is the name the editor treats the stored file as: it decides the Markdown switch and the colors.
const editFileName = "AGENTS.md"

// EditView is the editor of one stored AGENTS.md: the draft under edit and the content on disk.
type EditView struct {
	ID          string
	Description string
	// Draft is the text in the editor; Loaded is the content on disk. The draft is dirty when they differ.
	Draft  string
	Loaded string
	// Error is the message of a failed save. The draft stays in the editor.
	Error string
	// LoadError replaces the editor when the file could not be read.
	LoadError string
}

// Dirty reports whether the draft differs from the content on disk.
func (v EditView) Dirty() bool { return v.Draft != v.Loaded }

// FormID identifies the editor form in the DOM.
func (v EditView) FormID() string { return "agents-edit-" + v.ID }

// ContentURL is the endpoint that saves the draft (POST) and returns the editor as it is on disk (GET).
func (v EditView) ContentURL() string { return "/agents-files/" + v.ID + "/content" }

// StateURL receives each change of the draft.
func (v EditView) StateURL() string { return v.ContentURL() + "/state" }

// EditPath is the dock path of the editor tab of a stored file.
func EditPath(id string) string { return "/agents-files/" + id + "/edit" }

// EditorProps maps the view onto the generic file editor of core.
func (v EditView) EditorProps() components.FileEditorProps {
	return components.FileEditorProps{
		ID:        v.FormID(),
		ToolbarID: v.FormID() + "-toolbar",
		GutterID:  v.FormID() + "-gutter",
		SaveURL:   v.ContentURL(),
		StateURL:  v.StateURL(),
		ReloadURL: v.ContentURL(),
		Path:      editFileName,
		Name:      editFileName,
		Draft:     v.Draft,
		Dirty:     v.Dirty(),
		Error:     v.Error,
	}
}

// Package state holds the immutable view-models of the summaries screens.
package state

import "net/url"

// Addresses of the summaries screen and of the fragments it loads.
const (
	PagePath       = "/summaries"
	CandidatesPath = PagePath + "/candidates"
	GeneratePath   = PagePath + "/generate"
	JobPath        = PagePath + "/job"
	FilesPath      = PagePath + "/files"
	// CaptureSettingPath loads the card of the summary block switch and receives its change.
	CaptureSettingPath = PagePath + "/settings"
	// NotesPath is the prefix of the notes tab of a task: NotesPattern is its dock pattern, NotesPathFor its address.
	NotesPath    = PagePath + "/notes"
	NotesPattern = NotesPath + "/{id}"
)

// CaptureSettingID is the id of the card of the summary block switch; a change swaps the whole card.
const CaptureSettingID = "summaries-capture-setting"

// FilesChanged is the event the job fragment raises when a generation ends, so the file list refreshes.
const FilesChanged = "summaries-changed"

// DateLayout is the format of the date inputs.
const DateLayout = "2006-01-02"

// Page is the whole screen: the range the form starts with and the switch of the summary block.
type Page struct {
	From    string
	To      string
	Capture Setting
}

// Setting is the switch that asks the agent for a summary block. Error is the message of a failed read or save.
type Setting struct {
	Enabled bool
	Error   string
}

// Task is one row of the preview.
type Task struct {
	ID      string
	Title   string
	Status  string
	Updated string
}

// Notes is the notes tab of one task. Error is the message of a failed load, NotFound tells the task does not exist;
// Request is the original request, shown only when the task has no points.
type Notes struct {
	Title    string
	Status   string
	Updated  string
	Points   []string
	Request  string
	NotFound bool
	Error    string
}

// Candidates is the preview of what a summary of the range would cover.
type Candidates struct {
	Done       []Task
	InProgress []Task
	// Error is the validation message of the range, if any.
	Error string
}

// Job is the generation progress panel.
type Job struct {
	Running  bool
	Finished bool
	Failed   bool
	Done     int
	Total    int
	Name     string
	Error    string
	// PollPath carries the state the client last saw, so the server raises FilesChanged only on the transition.
	PollPath string
}

// File is one generated summary.
type File struct {
	Name    string
	Created string
	Size    string
	View    string
	PDF     string
	MD      string
}

// Files is the list of generated summaries.
type Files struct {
	Items []File
}

// Viewer is the PDF panel.
type Viewer struct {
	Name string
	PDF  string
}

// FilePath is the address of one representation of a summary file: "pdf", "md" or "viewer".
func FilePath(name string, kind string) string {
	return FilesPath + "/" + url.PathEscape(name) + "/" + kind
}

// NotesPathFor is the address of the notes tab of a task.
func NotesPathFor(taskID string) string {
	return NotesPath + "/" + url.PathEscape(taskID)
}

// PollPathFor is the address the job panel polls, remembering the state the panel shows.
func PollPathFor(state string) string {
	return JobPath + "?prev=" + url.QueryEscape(state)
}

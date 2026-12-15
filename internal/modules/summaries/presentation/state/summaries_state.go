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
)

// FilesChanged is the event the job fragment raises when a generation ends, so the file list refreshes.
const FilesChanged = "summaries-changed"

// DateLayout is the format of the date inputs.
const DateLayout = "2006-01-02"

// Page is the whole screen: the range the form starts with.
type Page struct {
	From string
	To   string
}

// Task is one row of the preview.
type Task struct {
	Title   string
	Status  string
	Updated string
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

// PollPathFor is the address the job panel polls, remembering the state the panel shows.
func PollPathFor(state string) string {
	return JobPath + "?prev=" + url.QueryEscape(state)
}

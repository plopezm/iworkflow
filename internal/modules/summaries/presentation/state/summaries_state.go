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
	// CaptureSettingPath loads the card of the agent switch and receives its change.
	CaptureSettingPath = PagePath + "/settings"
)

// CaptureSettingID is the id of the card of the agent switch; a change swaps the whole card.
const CaptureSettingID = "summaries-capture-setting"

// FilesChanged is the event the job fragment raises when a generation ends, so the file list refreshes.
const FilesChanged = "summaries-changed"

// DateLayout is the format of the date inputs.
const DateLayout = "2006-01-02"

// Page is the whole screen: the range the form starts with and the agent switch.
type Page struct {
	From  string
	To    string
	Agent Setting
}

// Setting is the switch that makes the summaries use an agent. Error is the message of a failed read or save.
// Runtime, Model and Thinking are the agent chosen ("" is the default of the workspace); Runtimes, Models and
// ThinkingLevels (the effort levels, called thinking levels by the agents) are what can be chosen, and Models and ThinkingLevels are those of the chosen Runtime.
type Setting struct {
	Enabled        bool
	Runtime        string
	Model          string
	Thinking       string
	Runtimes       []string
	Models         []string
	ThinkingLevels []string
	Error          string
}

// Task is one row of the preview.
type Task struct {
	ID      string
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
	Delete  string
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

// FilePath is the address of one representation of a summary file: "pdf", "md" or "viewer"; an empty kind is the file itself.
func FilePath(name string, kind string) string {
	path := FilesPath + "/" + url.PathEscape(name)
	if kind == "" {
		return path
	}
	return path + "/" + kind
}

// PollPathFor is the address the job panel polls, remembering the state the panel shows.
func PollPathFor(state string) string {
	return JobPath + "?prev=" + url.QueryEscape(state)
}

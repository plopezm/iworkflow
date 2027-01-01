package models

// TaskFileSave is the outcome of a save of a file of a task. Committed is set when the save created a commit. CommitSkipped
// is set when the file was written but could not be committed because the irelay node of the task is an older build
// without the commit route: the save stands, and the user is told it is not committed.
type TaskFileSave struct {
	Committed     bool
	CommitSkipped bool
}

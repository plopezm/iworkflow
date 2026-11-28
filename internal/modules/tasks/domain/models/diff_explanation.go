package models

// FileExplanation is what the explainer said about one file of a diff. Summary explains the file as a whole; Hunks
// maps the 1-based ordinal of a hunk of the file (its n-th "@@" line) to the note that explains that hunk.
type FileExplanation struct {
	Summary string
	Hunks   map[int]string
}

// DiffExplanation is the progress of the explanation of a diff: an overview first, then one entry per file as the
// explainer answers. It is a snapshot; changing it never changes the job that produced it.
type DiffExplanation struct {
	// Overview is the summary and scheme of the changes, and why they were made. Empty until it is generated.
	Overview string
	// Files holds the explanation of the files already explained, by the name of the file in the patch.
	Files map[string]FileExplanation
	// FilesTotal, FilesDone and FilesFailed count the files of the patch, the ones already processed and the ones
	// whose explanation could not be generated.
	FilesTotal  int
	FilesDone   int
	FilesFailed int
	// Done is true once every file was processed. Failed is true when the overview could not be generated, which
	// ends the job.
	Done   bool
	Failed bool
}

// NoteFor returns the note of the n-th hunk (1-based) of a file, or empty when there is none.
func (e DiffExplanation) NoteFor(file string, hunk int) string {
	return e.Files[file].Hunks[hunk]
}

// SummaryFor returns the explanation of a file as a whole, or empty when there is none.
func (e DiffExplanation) SummaryFor(file string) string {
	return e.Files[file].Summary
}

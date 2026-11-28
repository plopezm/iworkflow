package state

// ReportRequest is what the user asked the printable diff report for.
type ReportRequest int

// The requests the diff report can be opened with.
const (
	ReportRequestNone ReportRequest = iota
	ReportRequestPlain
	ReportRequestExplained
)

// ReportPhaseKind is the screen state of the diff report. The Go screen state derives it from the request, the
// snapshot of the explanation job and the failure the handler found.
type ReportPhaseKind int

// The phases of the printable diff report.
const (
	// ReportPhaseIdle is no report open.
	ReportPhaseIdle ReportPhaseKind = iota
	// ReportPhasePlain is the report of the changes without explanations.
	ReportPhasePlain
	// ReportPhaseWaiting is the explained report before the overview is there: the progress dialog is shown.
	ReportPhaseWaiting
	// ReportPhaseProgress is the explained report with the overview and the bubbles that exist, while files remain.
	ReportPhaseProgress
	// ReportPhaseReady is the explained report once every file was explained.
	ReportPhaseReady
	// ReportPhaseFailed is an explained report that cannot continue; Error says why.
	ReportPhaseFailed
)

// FileNotes is the explanation of one file: its summary and the note of each hunk, by the 1-based ordinal of the
// hunk in the file.
type FileNotes struct {
	Summary string
	Hunks   map[int]string
}

// Explanation is the progress of the explanation job of a diff, as the report renders it. Overview is empty until
// the overview is generated; Total, Done and FilesFailed count the files; Complete is true once every file was
// processed, and Failed when the job ended without an overview.
type Explanation struct {
	Overview    string
	Files       map[string]FileNotes
	Total       int
	Done        int
	FilesFailed int
	Complete    bool
	Failed      bool
}

// NoteFor returns the note of the n-th hunk (1-based) of a file, or empty when there is none.
func (e Explanation) NoteFor(file string, hunk int) string {
	return e.Files[file].Hunks[hunk]
}

// SummaryFor returns the explanation of a file as a whole, or empty when there is none.
func (e Explanation) SummaryFor(file string) string {
	return e.Files[file].Summary
}

// ReportPhase is what the screen must show for the current report request.
type ReportPhase struct {
	Kind ReportPhaseKind
	// Explanation is the progress of the explanation, set when the report is the explained one.
	Explanation Explanation
	// Error is why the report could not be rendered, set when Kind is ReportPhaseFailed.
	Error string
}

// IsWaiting reports whether the agent has not produced the overview yet.
func (p ReportPhase) IsWaiting() bool { return p.Kind == ReportPhaseWaiting }

// IsBusy reports whether the progress dialog must be shown.
func (p ReportPhase) IsBusy() bool { return p.IsWaiting() }

// IsProgress reports whether the overview is there and files are still being explained.
func (p ReportPhase) IsProgress() bool { return p.Kind == ReportPhaseProgress }

// IsPolling reports whether the screen must ask again for the progress of the explanation.
func (p ReportPhase) IsPolling() bool { return p.IsWaiting() || p.IsProgress() }

// HasReport reports whether the report content can be rendered: the plain one and the explained one that has an
// overview, complete or not.
func (p ReportPhase) HasReport() bool {
	return p.Kind == ReportPhasePlain || p.Kind == ReportPhaseProgress || p.Kind == ReportPhaseReady
}

// IsPlain reports whether the report is the plain one: the content without the agent explanation.
func (p ReportPhase) IsPlain() bool { return p.Kind == ReportPhasePlain }

// IsReady reports whether every file of the explained report is explained.
func (p ReportPhase) IsReady() bool { return p.Kind == ReportPhaseReady }

// IsFailed reports whether the report failed and offers a close.
func (p ReportPhase) IsFailed() bool { return p.Kind == ReportPhaseFailed }

// PhaseFor maps the request, the snapshot of the explanation job (nil before the job is known) and the failure the
// handler found to the phase to render. A failure wins over the progress; the plain report ignores both.
func PhaseFor(request ReportRequest, explanation *Explanation, failure string) ReportPhase {
	switch request {
	case ReportRequestPlain:
		return ReportPhase{Kind: ReportPhasePlain}
	case ReportRequestExplained:
		if failure != "" || (explanation != nil && explanation.Failed) {
			return ReportPhase{Kind: ReportPhaseFailed, Error: failure}
		}
		if explanation == nil || (explanation.Overview == "" && !explanation.Complete) {
			return ReportPhase{Kind: ReportPhaseWaiting}
		}
		if explanation.Complete {
			return ReportPhase{Kind: ReportPhaseReady, Explanation: *explanation}
		}
		return ReportPhase{Kind: ReportPhaseProgress, Explanation: *explanation}
	default:
		return ReportPhase{Kind: ReportPhaseIdle}
	}
}

// DiffReport is the screen state of the printable diff report of a task: what was asked for, the last snapshot of
// its explanation job and the failure that stops it, when there is one.
type DiffReport struct {
	TaskID string
	// Request is what the user asked for; ReportRequestNone means no report is open.
	Request ReportRequest
	// Explanation is the last snapshot of the explanation job; nil until the job is known.
	Explanation *Explanation
	// Failure is why the explained report cannot continue, in the request language.
	Failure string
}

// Phase returns the phase the screen must show.
func (r DiffReport) Phase() ReportPhase {
	return PhaseFor(r.Request, r.Explanation, r.Failure)
}

// OpenPlain opens the plain report.
func (r DiffReport) OpenPlain() DiffReport {
	r.Request = ReportRequestPlain
	return r
}

// Close closes the report and forgets its explanation.
func (r DiffReport) Close() DiffReport {
	r.Request = ReportRequestNone
	r.Explanation = nil
	r.Failure = ""
	return r
}

// RequestExplanation opens the explained report, before the job has reported any progress.
func (r DiffReport) RequestExplanation() DiffReport {
	r.Request = ReportRequestExplained
	r.Explanation = nil
	r.Failure = ""
	return r
}

// WithExplanation records the snapshot of the explanation job the report renders.
func (r DiffReport) WithExplanation(explanation Explanation) DiffReport {
	r.Explanation = &explanation
	return r
}

// WithFailure records why the explained report cannot continue, so the report fails with it.
func (r DiffReport) WithFailure(message string) DiffReport {
	r.Failure = message
	return r
}

// ReportFile is one file of the report: its header lines and its hunks, each one with the number it has in the file.
type ReportFile struct {
	Name   string
	Header []string
	Hunks  []ReportHunk
}

// ReportHunk is one hunk of a file of the report; Number is its 1-based ordinal in the file (its n-th @@ line).
type ReportHunk struct {
	Number int
	Lines  []string
}

// SplitReportFiles groups the patch per file and each file per hunk. The lines before the first @@ line of a file are
// its header.
func SplitReportFiles(patch string) []ReportFile {
	var files []ReportFile
	for _, file := range SplitPatchByFile(patch) {
		report := ReportFile{Name: file.Name}
		for _, line := range file.Lines {
			if len(line) >= 2 && line[:2] == "@@" {
				report.Hunks = append(report.Hunks, ReportHunk{Number: len(report.Hunks) + 1, Lines: []string{line}})
				continue
			}
			if len(report.Hunks) == 0 {
				report.Header = append(report.Header, line)
				continue
			}
			last := &report.Hunks[len(report.Hunks)-1]
			last.Lines = append(last.Lines, line)
		}
		files = append(files, report)
	}
	return files
}

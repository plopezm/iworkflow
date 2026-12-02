package application

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	// explainConcurrency is how many files are explained at the same time: every call starts an agent process.
	explainConcurrency = 2
	// maxFilePatchBytes bounds the patch of one file in its prompt; the rest is cut so a huge file stays affordable.
	maxFilePatchBytes = 24000
	// maxOverviewPatchBytes bounds the patch that reaches the overview prompt.
	maxOverviewPatchBytes = 30000
	truncationMarker      = "\n[patch truncated]\n"
	// defaultCallTimeout bounds one agent run, so a hung session cannot keep the job in progress forever.
	defaultCallTimeout = 5 * time.Minute
)

// ExplainDiffInput is what a diff explanation is generated from. Language is the language code the explanations
// are written in.
type ExplainDiffInput struct {
	TaskID   models.TaskID
	Dir      string
	Title    string
	Language string
	Diff     models.TaskDiff
}

// explainJob is the progress of one run, shared between the run that writes it and the snapshots that read it.
type explainJob struct {
	cancel context.CancelFunc
	state  models.DiffExplanation
}

// ExplainDiff generates the explanation of the diff of a task step by step: an overview of the changes and why they
// were made first, then one explanation per file with a note per hunk. The runs are owned by the use case: Wait
// returns when every run ended, and Cancel stops the run of a task. Progress is read as snapshots.
type ExplainDiff struct {
	explainer outbound.DiffExplainer
	base      context.Context
	stop      context.CancelFunc
	runs      sync.WaitGroup
	mu        sync.Mutex
	jobs      map[string]*explainJob
	// callTimeout bounds every call to the explainer.
	callTimeout time.Duration
}

// NewExplainDiff builds the use case over the explainer that runs the agent.
func NewExplainDiff(explainer outbound.DiffExplainer) *ExplainDiff {
	base, stop := context.WithCancel(context.Background())
	return &ExplainDiff{explainer: explainer, base: base, stop: stop, jobs: map[string]*explainJob{}, callTimeout: defaultCallTimeout}
}

// Start begins the explanation of the diff in the background, replacing the run the task had.
func (u *ExplainDiff) Start(input ExplainDiffInput) {
	ctx, cancel := context.WithCancel(u.base)
	files := splitFilePatches(input.Diff.Patch)
	job := &explainJob{cancel: cancel, state: models.DiffExplanation{
		Files: map[string]models.FileExplanation{}, FilesTotal: len(files),
	}}
	key := input.TaskID.String()
	u.mu.Lock()
	if previous, ok := u.jobs[key]; ok {
		previous.cancel()
	}
	u.jobs[key] = job
	u.mu.Unlock()

	u.runs.Add(1)
	go func() {
		defer u.runs.Done()
		defer cancel()
		u.run(ctx, job, input, files)
	}()
}

// Snapshot returns the progress of the explanation of the task, or false when no run exists for it.
func (u *ExplainDiff) Snapshot(id models.TaskID) (models.DiffExplanation, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	job, ok := u.jobs[id.String()]
	if !ok {
		return models.DiffExplanation{}, false
	}
	return copyExplanation(job.state), true
}

// Cancel stops the run of the task and forgets its progress.
func (u *ExplainDiff) Cancel(id models.TaskID) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if job, ok := u.jobs[id.String()]; ok {
		job.cancel()
		delete(u.jobs, id.String())
	}
}

// Wait blocks until every run ended.
func (u *ExplainDiff) Wait() {
	u.runs.Wait()
}

// Close stops every run and waits for them.
func (u *ExplainDiff) Close() {
	u.stop()
	u.runs.Wait()
}

func (u *ExplainDiff) run(ctx context.Context, job *explainJob, input ExplainDiffInput, files []filePatch) {
	overview, err := u.explain(ctx, input.Dir, overviewPrompt(input))
	if ctx.Err() != nil {
		return
	}
	if err != nil || strings.TrimSpace(overview) == "" {
		slog.Warn("could not generate the overview of the diff", "task", input.TaskID.String(), "error", err)
		u.update(job, func(s *models.DiffExplanation) { s.Failed = true })
		return
	}
	u.update(job, func(s *models.DiffExplanation) { s.Overview = strings.TrimSpace(overview) })

	slots := make(chan struct{}, explainConcurrency)
	var group sync.WaitGroup
	for _, file := range files {
		slots <- struct{}{}
		group.Add(1)
		go func(file filePatch) {
			defer group.Done()
			defer func() { <-slots }()
			answer, err := u.explain(ctx, input.Dir, filePrompt(input, file))
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				slog.Warn("could not explain a file of the diff", "task", input.TaskID.String(), "file", file.Name, "error", err)
			}
			u.update(job, func(s *models.DiffExplanation) {
				s.FilesDone++
				if err != nil {
					s.FilesFailed++
					return
				}
				s.Files[file.Name] = parseFileExplanation(answer)
			})
		}(file)
	}
	group.Wait()
	if ctx.Err() != nil {
		return
	}
	u.update(job, func(s *models.DiffExplanation) { s.Done = true })
}

// explain runs one prompt, cut short after the call timeout.
func (u *ExplainDiff) explain(ctx context.Context, dir string, prompt string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, u.callTimeout)
	defer cancel()
	answer, err := u.explainer.Explain(callCtx, dir, prompt)
	if err != nil {
		return "", fmt.Errorf("explain diff: %w", err)
	}
	return answer, nil
}

func (u *ExplainDiff) update(job *explainJob, change func(*models.DiffExplanation)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	change(&job.state)
}

func copyExplanation(state models.DiffExplanation) models.DiffExplanation {
	files := make(map[string]models.FileExplanation, len(state.Files))
	for name, file := range state.Files {
		hunks := make(map[int]string, len(file.Hunks))
		for index, note := range file.Hunks {
			hunks[index] = note
		}
		files[name] = models.FileExplanation{Summary: file.Summary, Hunks: hunks}
	}
	state.Files = files
	return state
}

// filePatch is the part of a unified patch that belongs to one file.
type filePatch struct {
	Name string
	Text string
}

// splitFilePatches splits a patch per `diff --git` header and keeps the files that have at least one hunk.
func splitFilePatches(patch string) []filePatch {
	var files []filePatch
	var current *filePatch
	flush := func() {
		if current != nil && strings.Contains(current.Text, "\n@@") {
			files = append(files, *current)
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "diff --git") {
			flush()
			current = &filePatch{Name: fileNameFromHeader(line)}
		}
		if current != nil {
			current.Text += line + "\n"
		}
	}
	flush()
	return files
}

// fileNameFromHeader extracts the `b/` path of a `diff --git a/x b/x` header, as the report shows it.
func fileNameFromHeader(header string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(header, "diff --git"))
	if index := strings.LastIndex(rest, " b/"); index >= 0 {
		return rest[index+3:]
	}
	return rest
}

func truncatePatch(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut-- // never end in the middle of a multi-byte rune
	}
	return text[:cut] + truncationMarker
}

func overviewPrompt(input ExplainDiffInput) string {
	var b strings.Builder
	b.WriteString("OVERVIEW. You explain a code change to a reader who did not write it. Do not use tools and do not change any file.\n")
	fmt.Fprintf(&b, "Write in the language with code %q. Reply in markdown.\n", input.Language)
	b.WriteString("Produce: (1) a short paragraph with what changed and why; (2) a scheme: a bullet list grouping the changes by purpose, naming the files involved; (3) key decisions or risks, only if there are any. Keep it simple and brief.\n\n")
	fmt.Fprintf(&b, "Task: %s\n\nCommits:\n%s\n\nSummary of files:\n%s\n\nPatch:\n%s", input.Title,
		strings.Join(input.Diff.Commits, "\n"), input.Diff.Stat, truncatePatch(input.Diff.Patch, maxOverviewPatchBytes))
	return b.String()
}

func filePrompt(input ExplainDiffInput, file filePatch) string {
	var b strings.Builder
	b.WriteString("FILE. You explain the changes of one file to a reader who did not write them. Do not use tools and do not change any file.\n")
	fmt.Fprintf(&b, "Write in the language with code %q. Use plain, simple words, one or two short sentences per note.\n", input.Language)
	b.WriteString("Reply with only a JSON object: {\"summary\":\"what changed in this file and why\",\"hunks\":[{\"hunk\":1,\"note\":\"explains the first hunk\"}]}. ")
	b.WriteString("hunk is the 1-based position of the hunk (its n-th @@ line) in the patch below. Skip trivial hunks.\n\n")
	fmt.Fprintf(&b, "Task: %s\n\n%s", input.Title, truncatePatch(file.Text, maxFilePatchBytes))
	return b.String()
}

type fileAnswer struct {
	Summary string `json:"summary"`
	Hunks   []struct {
		Hunk int    `json:"hunk"`
		Note string `json:"note"`
	} `json:"hunks"`
}

// parseFileExplanation reads the JSON answer of the explainer, tolerating text or a code fence around it. An answer
// that is not JSON is kept as the summary of the file, so a free-text reply is not lost.
func parseFileExplanation(answer string) models.FileExplanation {
	text := strings.TrimSpace(answer)
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	var parsed fileAnswer
	if start < 0 || end <= start || json.Unmarshal([]byte(text[start:end+1]), &parsed) != nil {
		return models.FileExplanation{Summary: text, Hunks: map[int]string{}}
	}
	hunks := map[int]string{}
	for _, hunk := range parsed.Hunks {
		if note := strings.TrimSpace(hunk.Note); hunk.Hunk > 0 && note != "" {
			hunks[hunk.Hunk] = note
		}
	}
	return models.FileExplanation{Summary: strings.TrimSpace(parsed.Summary), Hunks: hunks}
}

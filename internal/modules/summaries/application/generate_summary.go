package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

const (
	explainTimeout  = 5 * time.Minute
	maxPromptRunes  = 4000
	maxChangesRunes = 6000
	fileDayLayout   = "2006-01-02"
)

// GeneratedSummary is the result of a generation.
type GeneratedSummary struct {
	Name string
}

// GenerateSummary writes the Markdown summary of the tasks of a range.
type GenerateSummary struct {
	candidates *ListCandidates
	tasks      outbound.TaskSource
	links      outbound.LinkResolver
	explainer  outbound.Explainer
	store      outbound.SummaryStore
	points     outbound.KeyPointStore
}

// NewGenerateSummary builds the use case. The key points are read from points: a task with saved key points is
// explained with them instead of the agent.
func NewGenerateSummary(tasks outbound.TaskSource, links outbound.LinkResolver, explainer outbound.Explainer, store outbound.SummaryStore, points outbound.KeyPointStore) *GenerateSummary {
	return &GenerateSummary{candidates: NewListCandidates(tasks), tasks: tasks, links: links, explainer: explainer, store: store, points: points}
}

// FileName is the name of the file of a range. Generating the same range again replaces it.
func FileName(rng models.Range) string {
	return "summary-" + rng.From().Format(fileDayLayout) + "_" + rng.To().Format(fileDayLayout) + ".md"
}

// Execute explains each task with the agent, one after another, and stores the document. A task whose
// explanation or link cannot be obtained still appears: its explanation falls back to the original request and
// its link is left out, so one failure does not lose the whole summary.
func (u *GenerateSummary) Execute(ctx context.Context, rng models.Range) (GeneratedSummary, error) {
	return u.ExecuteWithProgress(ctx, rng, nil)
}

// ProgressFunc reports how many of the total tasks are explained. It is called once with zero done as soon as the
// total is known, and again after each task.
type ProgressFunc func(done int, total int)

// ExecuteWithProgress is Execute that reports its progress; a nil progress is ignored.
func (u *GenerateSummary) ExecuteWithProgress(ctx context.Context, rng models.Range, progress ProgressFunc) (GeneratedSummary, error) {
	found, err := u.candidates.Execute(ctx, rng)
	if err != nil {
		return GeneratedSummary{}, err
	}
	total := len(found.Done) + len(found.InProgress)
	done := 0
	report := func() {
		if progress != nil {
			progress(done, total)
		}
	}
	report()
	doc := models.Document{Range: rng}
	for _, task := range found.Done {
		doc.Done = append(doc.Done, u.entry(ctx, task))
		done++
		report()
	}
	for _, task := range found.InProgress {
		doc.InProgress = append(doc.InProgress, u.entry(ctx, task))
		done++
		report()
	}
	name := FileName(rng)
	if err := u.store.Save(ctx, name, []byte(models.RenderMarkdown(doc))); err != nil {
		return GeneratedSummary{}, fmt.Errorf("save the summary: %w", err)
	}
	return GeneratedSummary{Name: name}, nil
}

// entry builds the entry of a task. Its explanation is the key points saved when the task finished, when there are
// some, and the agent's explanation otherwise: a failing store is treated as having none.
func (u *GenerateSummary) entry(ctx context.Context, task outbound.TaskInfo) models.Entry {
	entry := models.Entry{Title: task.Title}
	if link, err := u.links.Resolve(ctx, task.ID); err == nil {
		entry.LinkLabel, entry.LinkURL = link.Label, link.URL
	}
	if points, found, err := u.points.Get(ctx, task.ID); err == nil && found && strings.TrimSpace(points) != "" {
		entry.Explanation = strings.TrimSpace(points)
		return entry
	}
	changes, _ := u.tasks.Changes(ctx, task.ID) //nolint:errcheck // The changes only enrich the prompt; the request alone is enough.
	callCtx, cancel := context.WithTimeout(ctx, explainTimeout)
	defer cancel()
	text, err := u.explainer.Explain(callCtx, task.Dir, buildPrompt(task, changes))
	if err != nil || strings.TrimSpace(text) == "" {
		entry.Explanation = truncate(strings.TrimSpace(task.Prompt), maxPromptRunes)
		return entry
	}
	entry.Explanation = strings.TrimSpace(text)
	return entry
}

func buildPrompt(task outbound.TaskInfo, changes string) string {
	var prompt strings.Builder
	prompt.WriteString("Summarize this development task for a work report. Reply with at most two short paragraphs of plain text ")
	prompt.WriteString("(no headings, no lists, no code blocks): what the task is about and what was implemented. ")
	prompt.WriteString("Write in the language of the task request. Do not modify any file.\n\n")
	fmt.Fprintf(&prompt, "Task title: %s\nStatus: %s\n\nTask request:\n%s\n", task.Title, task.Status, truncate(strings.TrimSpace(task.Prompt), maxPromptRunes))
	if strings.TrimSpace(changes) != "" {
		fmt.Fprintf(&prompt, "\nCommits and changed files:\n%s\n", truncate(strings.TrimSpace(changes), maxChangesRunes))
	}
	return prompt.String()
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

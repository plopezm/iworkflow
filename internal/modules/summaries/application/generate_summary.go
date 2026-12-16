package application

import (
	"context"
	"fmt"
	"strings"

	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

const (
	maxPromptRunes = 4000
	fileDayLayout  = "2006-01-02"
)

// GeneratedSummary is the result of a generation.
type GeneratedSummary struct {
	Name string
}

// GenerateSummary writes the Markdown summary of the tasks of a range.
type GenerateSummary struct {
	candidates *ListCandidates
	links      outbound.LinkResolver
	settings   outbound.SettingStore
	store      outbound.SummaryStore
	points     outbound.KeyPointStore
}

// NewGenerateSummary builds the use case. It never runs an agent. While the summary block switch of settings is on,
// each task is described from the key points saved in points, else from its original request; while it is off, or
// cannot be read, every task is described from its original request only, so no notes are used.
func NewGenerateSummary(tasks outbound.TaskSource, links outbound.LinkResolver, settings outbound.SettingStore, store outbound.SummaryStore, points outbound.KeyPointStore) *GenerateSummary {
	return &GenerateSummary{candidates: NewListCandidates(tasks), links: links, settings: settings, store: store, points: points}
}

// FileName is the name of the file of a range. Generating the same range again replaces it.
func FileName(rng models.Range) string {
	return "summary-" + rng.From().Format(fileDayLayout) + "_" + rng.To().Format(fileDayLayout) + ".md"
}

// Execute describes each task from its saved notes and its request, and stores the document. A task whose
// link cannot be obtained still appears without it, so one failure does not lose the whole summary.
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
	withNotes := u.notesEnabled(ctx)
	doc := models.Document{Range: rng}
	for _, task := range found.Done {
		doc.Done = append(doc.Done, u.entry(ctx, task, withNotes))
		done++
		report()
	}
	for _, task := range found.InProgress {
		doc.InProgress = append(doc.InProgress, u.entry(ctx, task, withNotes))
		done++
		report()
	}
	name := FileName(rng)
	if err := u.store.Save(ctx, name, []byte(models.RenderMarkdown(doc))); err != nil {
		return GeneratedSummary{}, fmt.Errorf("save the summary: %w", err)
	}
	return GeneratedSummary{Name: name}, nil
}

// notesEnabled reads the summary block switch once per generation. A switch that cannot be read counts as off, so the
// summary is built from the prompts only.
func (u *GenerateSummary) notesEnabled(ctx context.Context) bool {
	enabled, err := u.settings.Enabled(ctx)
	return err == nil && enabled
}

// entry builds the entry of a task. With notes allowed, its explanation is the key points saved when the task finished
// when there are some; otherwise, and whenever notes are not allowed, it is the original request of the task. Stored
// key points are not read at all when notes are not allowed.
func (u *GenerateSummary) entry(ctx context.Context, task outbound.TaskInfo, withNotes bool) models.Entry {
	entry := models.Entry{Title: task.Title}
	if link, err := u.links.Resolve(ctx, task.ID); err == nil {
		entry.LinkLabel, entry.LinkURL = link.Label, link.URL
	}
	if !withNotes {
		entry.Explanation = truncate(strings.TrimSpace(task.Prompt), maxPromptRunes)
		return entry
	}
	if points, found, err := u.points.Get(ctx, task.ID); err == nil && found && strings.TrimSpace(points) != "" {
		entry.Explanation = strings.TrimSpace(points)
		return entry
	}
	entry.Explanation = truncate(strings.TrimSpace(task.Prompt), maxPromptRunes)
	return entry
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

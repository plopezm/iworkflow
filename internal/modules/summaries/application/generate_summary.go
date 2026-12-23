package application

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

const (
	fileDayLayout = "2006-01-02"
	// entryConcurrency is how many tasks are written by an agent at once.
	entryConcurrency = 3
	// entryTimeout bounds the agent run that writes one entry.
	entryTimeout = 5 * time.Minute
	// maxRequestRunes bounds the request of a task given to the agent.
	maxRequestRunes = 4000
	// maxMessagesRunes bounds the agent messages of a task given to the agent: the newest ones are kept.
	maxMessagesRunes = 8000
	// maxFallbackRunes bounds the request shown for a task the agent could not describe.
	maxFallbackRunes = 240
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
	replies    outbound.ReplySource
	agent      outbound.AgentRunner
	store      outbound.SummaryStore
}

// NewGenerateSummary builds the use case. While the switch of settings is on, each task is described by an agent that
// reads the request of the task and the messages its own agent wrote; while it is off, or cannot be read, only the
// request of the task is listed and no agent runs.
func NewGenerateSummary(tasks outbound.TaskSource, links outbound.LinkResolver, settings outbound.SettingStore, replies outbound.ReplySource, agent outbound.AgentRunner, store outbound.SummaryStore) *GenerateSummary {
	return &GenerateSummary{candidates: NewListCandidates(tasks), links: links, settings: settings, replies: replies, agent: agent, store: store}
}

// FileName is the name of the file of a range. Generating the same range again replaces it.
func FileName(rng models.Range) string {
	return "summary-" + rng.From().Format(fileDayLayout) + "_" + rng.To().Format(fileDayLayout) + ".md"
}

// Execute describes each task and stores the document. A task whose link or description cannot be obtained still
// appears, so one failure does not lose the whole summary.
func (u *GenerateSummary) Execute(ctx context.Context, rng models.Range) (GeneratedSummary, error) {
	return u.ExecuteWithProgress(ctx, rng, nil)
}

// ProgressFunc reports how many of the total tasks are explained. It is called once with zero done as soon as the
// total is known, and again after each task.
type ProgressFunc func(done int, total int)

// ExecuteWithProgress is Execute that reports its progress; a nil progress is ignored. It fails when ctx ends before
// every task is described.
func (u *GenerateSummary) ExecuteWithProgress(ctx context.Context, rng models.Range, progress ProgressFunc) (GeneratedSummary, error) {
	found, err := u.candidates.Execute(ctx, rng)
	if err != nil {
		return GeneratedSummary{}, err
	}
	tasks := append(append([]outbound.TaskInfo{}, found.Done...), found.InProgress...)
	total := len(tasks)
	var mu sync.Mutex
	done := 0
	report := func() {
		if progress != nil {
			progress(done, total)
		}
	}
	report()
	useAgent := u.agentEnabled(ctx)
	choice := u.agentChoice(ctx)
	entries := make([]models.Entry, total)
	var group errgroup.Group
	group.SetLimit(entryConcurrency)
	for index, task := range tasks {
		group.Go(func() error {
			entry, err := u.entry(ctx, task, useAgent, choice)
			if err != nil {
				return err
			}
			mu.Lock()
			defer mu.Unlock()
			entries[index] = entry
			done++
			report()
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return GeneratedSummary{}, fmt.Errorf("describe the tasks: %w", err)
	}
	doc := models.Document{Range: rng}
	doc.Done = entries[:len(found.Done)]
	doc.InProgress = entries[len(found.Done):]
	name := FileName(rng)
	if err := u.store.Save(ctx, name, []byte(models.RenderMarkdown(doc))); err != nil {
		return GeneratedSummary{}, fmt.Errorf("save the summary: %w", err)
	}
	return GeneratedSummary{Name: name}, nil
}

// agentEnabled reads the switch once per generation. A switch that cannot be read counts as off, so no agent runs.
func (u *GenerateSummary) agentEnabled(ctx context.Context) bool {
	enabled, err := u.settings.Enabled(ctx)
	return err == nil && enabled
}

// agentChoice reads the agent once per generation. A choice that cannot be read counts as none, so the default of
// the workspace runs.
func (u *GenerateSummary) agentChoice(ctx context.Context) outbound.AgentChoice {
	choice, err := u.settings.Choice(ctx)
	if err != nil {
		return outbound.AgentChoice{}
	}
	return choice
}

// entry builds the entry of a task. Without the agent it lists the request of the task only. The only error is the
// end of ctx: any other failure leaves the entry with the start of the request and no solution.
func (u *GenerateSummary) entry(ctx context.Context, task outbound.TaskInfo, useAgent bool, choice outbound.AgentChoice) (models.Entry, error) {
	entry := models.Entry{Title: task.Title, Workspace: task.Workspace}
	if section, ok := models.SectionOf(task.Status); ok && section == models.SectionDone {
		entry.Finished = task.UpdatedAt
	}
	if link, err := u.links.Resolve(ctx, task.ID); err == nil {
		entry.LinkLabel, entry.LinkURL = link.Label, link.URL
	}
	entry.Request = truncate(firstLine(task.Prompt), maxFallbackRunes)
	if !useAgent {
		entry.AgentOff = true
		return entry, nil
	}
	if err := ctx.Err(); err != nil {
		return models.Entry{}, fmt.Errorf("describe task %s: %w", task.ID, err)
	}
	replies, err := u.replies.AssistantReplies(ctx, task.ID)
	if err != nil {
		replies = nil
	}
	runCtx, cancel := context.WithTimeout(ctx, entryTimeout)
	defer cancel()
	answer, err := u.agent.Run(runCtx, task.Dir, BuildEntryPrompt(task.Prompt, replies), choice)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return models.Entry{}, fmt.Errorf("describe task %s: %w", task.ID, ctxErr)
	}
	if err != nil {
		return entry, nil
	}
	if request, solution, ok := ParseEntryAnswer(answer); ok {
		entry.Request, entry.Solution = request, solution
	}
	return entry, nil
}

// BuildEntryPrompt is the prompt of the agent that writes the entry of a task: the request and the newest messages of
// the agent that did the work, cut to a bounded size.
func BuildEntryPrompt(request string, replies []string) string {
	var out strings.Builder
	out.WriteString("You write one entry of a work summary. Below are the request of a task and the messages the agent that did the work wrote.\n")
	out.WriteString("Answer with exactly two lines and nothing else:\n")
	out.WriteString("REQUEST: <one short sentence: what the user wanted>\n")
	out.WriteString("SOLUTION: <one short sentence: what was done to solve it>\n")
	out.WriteString("Write both sentences in the language of the request. Use only the text below: do not run commands and do not change any file.\n\n")
	out.WriteString("Request:\n")
	out.WriteString(truncate(strings.TrimSpace(request), maxRequestRunes))
	out.WriteString("\n\nAgent messages (oldest first):\n")
	out.WriteString(newestMessages(replies, maxMessagesRunes))
	return out.String()
}

// newestMessages joins the newest messages that fit in limit runes, oldest first. A message that does not fit whole
// is cut to its end.
func newestMessages(replies []string, limit int) string {
	kept := []string{}
	left := limit
	for index := len(replies) - 1; index >= 0 && left > 0; index-- {
		text := strings.TrimSpace(replies[index])
		runes := []rune(text)
		if len(runes) > left {
			text = "…" + string(runes[len(runes)-left:])
			runes = []rune(text)
		}
		kept = append([]string{text}, kept...)
		left -= len(runes)
	}
	if len(kept) == 0 {
		return "(none)"
	}
	return strings.Join(kept, "\n\n---\n\n")
}

// ParseEntryAnswer reads the REQUEST and SOLUTION lines of the answer of the agent. A field may go on over the lines
// that follow it. The boolean is false unless both fields have text.
func ParseEntryAnswer(answer string) (string, string, bool) {
	const requestTag, solutionTag = "REQUEST:", "SOLUTION:"
	var request, solution []string
	current := (*[]string)(nil)
	for _, line := range strings.Split(answer, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(strings.ReplaceAll(line, "**", "")), "-> "))
		upper := strings.ToUpper(trimmed)
		switch {
		case strings.HasPrefix(upper, requestTag):
			request, current = []string{strings.TrimSpace(trimmed[len(requestTag):])}, &request
		case strings.HasPrefix(upper, solutionTag):
			solution, current = []string{strings.TrimSpace(trimmed[len(solutionTag):])}, &solution
		case current != nil && trimmed != "":
			*current = append(*current, trimmed)
		}
	}
	requestText := strings.TrimSpace(strings.Join(request, " "))
	solutionText := strings.TrimSpace(strings.Join(solution, " "))
	if requestText == "" || solutionText == "" {
		return "", "", false
	}
	return requestText, solutionText, true
}

// firstLine is the first non-blank line of the text, trimmed.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

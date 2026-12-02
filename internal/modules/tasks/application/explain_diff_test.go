package application

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

const twoFilePatch = `diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,2 +1,2 @@
-old
+new
@@ -10,2 +10,2 @@
-x
+y
diff --git a/b.go b/b.go
--- a/b.go
+++ b/b.go
@@ -1 +1 @@
-p
+q
`

type explainerFake struct {
	mu      sync.Mutex
	prompts []string
	answer  func(prompt string) (string, error)
}

func (f *explainerFake) Explain(ctx context.Context, dir string, prompt string) (string, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, prompt)
	f.mu.Unlock()
	return f.answer(prompt)
}

func (f *explainerFake) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.prompts...)
}

func explainInput(t *testing.T) ExplainDiffInput {
	t.Helper()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	return ExplainDiffInput{
		TaskID: id, Dir: t.TempDir(), Title: "Rename the thing", Language: "es",
		Diff: models.TaskDiff{Stat: " a.go | 4 ++--\n b.go | 2 +-", Patch: twoFilePatch, Commits: []string{"abc1234 rename"}},
	}
}

func TestExplainDiffGeneratesTheOverviewFirstAndThenOneNotePerFile(t *testing.T) {
	explainer := &explainerFake{answer: func(prompt string) (string, error) {
		switch {
		case strings.Contains(prompt, "OVERVIEW"):
			return "## Scheme\n- rename", nil
		case strings.Contains(prompt, "a.go"):
			return `{"summary":"renames a","hunks":[{"hunk":1,"note":"first"},{"hunk":2,"note":"second"}]}`, nil
		default:
			return "```json\n{\"summary\":\"renames b\",\"hunks\":[{\"hunk\":1,\"note\":\"only\"}]}\n```", nil
		}
	}}
	use := NewExplainDiff(explainer)
	input := explainInput(t)

	use.Start(input)
	use.Wait()

	prompts := explainer.recorded()
	require.Len(t, prompts, 3)
	assert.Contains(t, prompts[0], "OVERVIEW")
	assert.Contains(t, prompts[0], "Rename the thing")
	assert.Contains(t, prompts[0], "abc1234 rename")
	assert.Contains(t, prompts[0], "a.go | 4")
	assert.Contains(t, prompts[0], "es")
	snapshot, ok := use.Snapshot(input.TaskID)
	require.True(t, ok)
	assert.Equal(t, "## Scheme\n- rename", snapshot.Overview)
	assert.Equal(t, 2, snapshot.FilesTotal)
	assert.Equal(t, 2, snapshot.FilesDone)
	assert.Equal(t, 0, snapshot.FilesFailed)
	assert.True(t, snapshot.Done)
	assert.False(t, snapshot.Failed)
	assert.Equal(t, "renames a", snapshot.SummaryFor("a.go"))
	assert.Equal(t, "first", snapshot.NoteFor("a.go", 1))
	assert.Equal(t, "second", snapshot.NoteFor("a.go", 2))
	assert.Equal(t, "only", snapshot.NoteFor("b.go", 1))
}

func TestExplainDiffKeepsAFreeTextAnswerAsTheSummaryOfTheFile(t *testing.T) {
	explainer := &explainerFake{answer: func(prompt string) (string, error) {
		if strings.Contains(prompt, "OVERVIEW") {
			return "overview", nil
		}
		return "this file only renames things", nil
	}}
	use := NewExplainDiff(explainer)
	input := explainInput(t)

	use.Start(input)
	use.Wait()

	snapshot, _ := use.Snapshot(input.TaskID)
	assert.Equal(t, "this file only renames things", snapshot.SummaryFor("a.go"))
	assert.Empty(t, snapshot.NoteFor("a.go", 1))
	assert.Equal(t, 2, snapshot.FilesDone)
}

func TestExplainDiffFailsWithoutExplainingFilesWhenTheOverviewFails(t *testing.T) {
	explainer := &explainerFake{answer: func(string) (string, error) { return "", errors.New("no agent") }}
	use := NewExplainDiff(explainer)
	input := explainInput(t)

	use.Start(input)
	use.Wait()

	assert.Len(t, explainer.recorded(), 1)
	snapshot, ok := use.Snapshot(input.TaskID)
	require.True(t, ok)
	assert.True(t, snapshot.Failed)
	assert.False(t, snapshot.Done)
}

func TestExplainDiffCountsAFailedFileAndKeepsExplainingTheRest(t *testing.T) {
	explainer := &explainerFake{answer: func(prompt string) (string, error) {
		switch {
		case strings.Contains(prompt, "OVERVIEW"):
			return "overview", nil
		case strings.Contains(prompt, "diff --git a/a.go"):
			return "", errors.New("boom")
		default:
			return `{"summary":"ok","hunks":[]}`, nil
		}
	}}
	use := NewExplainDiff(explainer)
	input := explainInput(t)

	use.Start(input)
	use.Wait()

	snapshot, _ := use.Snapshot(input.TaskID)
	assert.True(t, snapshot.Done)
	assert.False(t, snapshot.Failed)
	assert.Equal(t, 2, snapshot.FilesDone)
	assert.Equal(t, 1, snapshot.FilesFailed)
	assert.Equal(t, "ok", snapshot.SummaryFor("b.go"))
	assert.Empty(t, snapshot.SummaryFor("a.go"))
}

func TestExplainDiffCutsAHugePatchOfAFileInThePrompt(t *testing.T) {
	huge := "diff --git a/big.go b/big.go\n@@ -1 +1 @@\n+" + strings.Repeat("x", maxFilePatchBytes*2) + "\n"
	explainer := &explainerFake{answer: func(string) (string, error) { return "ok", nil }}
	use := NewExplainDiff(explainer)
	input := explainInput(t)
	input.Diff.Patch = huge

	use.Start(input)
	use.Wait()

	prompts := explainer.recorded()
	require.Len(t, prompts, 2)
	assert.Less(t, len(prompts[1]), maxFilePatchBytes+2000)
	assert.Contains(t, prompts[1], "[patch truncated]")
}

func TestExplainDiffCancelStopsTheJobAndForgetsIt(t *testing.T) {
	started := make(chan struct{}, 1)
	explainer := &blockingExplainer{started: started}
	use := NewExplainDiff(explainer)
	input := explainInput(t)

	use.Start(input)
	<-started
	use.Cancel(input.TaskID)
	use.Wait()

	_, ok := use.Snapshot(input.TaskID)
	assert.False(t, ok)
}

type blockingExplainer struct{ started chan struct{} }

func (b *blockingExplainer) Explain(ctx context.Context, _ string, _ string) (string, error) {
	b.started <- struct{}{}
	<-ctx.Done()
	return "", ctx.Err()
}

func TestExplainDiffStartingAgainReplacesThePreviousRun(t *testing.T) {
	explainer := &explainerFake{answer: func(prompt string) (string, error) { return "text " + prompt[:8], nil }}
	use := NewExplainDiff(explainer)
	input := explainInput(t)

	use.Start(input)
	use.Wait()
	first, _ := use.Snapshot(input.TaskID)
	input.Diff.Patch = "diff --git a/z.go b/z.go\n@@ -1 +1 @@\n+z\n"
	use.Start(input)
	use.Wait()
	second, _ := use.Snapshot(input.TaskID)

	assert.Equal(t, 2, first.FilesTotal)
	assert.Equal(t, 1, second.FilesTotal)
	assert.Contains(t, second.Files, "z.go")
}

func TestTruncatePatchNeverSplitsAMultiByteRune(t *testing.T) {
	text := strings.Repeat("é", 10) // two bytes per rune

	cut := truncatePatch(text, 5)

	assert.True(t, utf8.ValidString(cut), "the cut must end on a rune boundary")
	assert.Contains(t, cut, "[patch truncated]")
}

func TestExplainDiffGivesUpOnACallThatNeverAnswers(t *testing.T) {
	explainer := &blockingExplainer{started: make(chan struct{}, 4)}
	use := NewExplainDiff(explainer)
	use.callTimeout = 20 * time.Millisecond
	input := explainInput(t)

	use.Start(input)
	use.Wait()

	snapshot, ok := use.Snapshot(input.TaskID)
	require.True(t, ok)
	assert.True(t, snapshot.Failed, "a hung overview call ends the job instead of keeping it in progress")
}

func TestExplainDiffWrapsAnExplainerFailureAndKeepsItMatchable(t *testing.T) {
	failure := errors.New("agent exited with status 1")
	use := NewExplainDiff(&explainerFake{answer: func(string) (string, error) { return "", failure }})

	_, err := use.explain(context.Background(), t.TempDir(), "prompt")

	require.Error(t, err)
	assert.ErrorIs(t, err, failure, "the wrapped failure stays matchable with errors.Is")
	assert.Contains(t, err.Error(), "explain diff", "the failure names the step that failed")
}

func TestExplainDiffCloseCancelsTheRunsAndWaitsForThem(t *testing.T) {
	started := make(chan struct{}, 1)
	use := NewExplainDiff(&blockingExplainer{started: started})
	use.Start(explainInput(t))
	<-started

	use.Close() // returns only once the blocked run ended, because its context was canceled

	use.Wait()
}

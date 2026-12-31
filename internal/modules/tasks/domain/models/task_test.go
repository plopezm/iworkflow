package models_test

import (
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

func newTaskWith(status models.TaskStatus, dialogs ...models.PendingDialog) models.Task {
	now := time.Now().UTC()
	return models.Task{
		ID:             mustTaskID(),
		WorkspaceID:    "ws",
		Title:          "t",
		Prompt:         "p",
		Branch:         "iwf/t",
		BaseBranch:     "main",
		WorktreePath:   "/wt/t",
		Status:         status,
		Priority:       models.DefaultTaskPriority,
		PendingDialogs: dialogs,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
}

func mustTaskID() models.TaskID {
	id, err := models.NewTaskID()
	if err != nil {
		panic(err)
	}
	return id
}

func TestSlugifyNormalizesAccentsAndSymbols(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "anade-login-oauth-github", models.Slugify("  Añade Login: OAuth/GitHub!! "))
	assert.Equal(t, "task", models.Slugify("¿¿??"))
}

func TestSlugifyIsBounded(t *testing.T) {
	t.Parallel()
	slug := models.Slugify(repeat("a", 200))
	assert.LessOrEqual(t, len(slug), 40)
}

func TestNamesEmbedTheUniqueID(t *testing.T) {
	t.Parallel()
	unique := uuid.New()
	assert.Equal(t, "iwf/fix-bug-"+unique.String(), models.BranchName("Fix bug", unique))
	assert.Equal(t, "fix-bug-"+unique.String()[:8], models.WorktreeDirName("Fix bug", unique))
	assert.Equal(t, "my-app-ws-1", models.WorkspaceDirName("My App", "ws-1"))
}

// shortSlug cuts by bytes, which is only safe while Slugify emits ASCII.
func TestSlugifyEmitsOnlyASCII(t *testing.T) {
	t.Parallel()
	for _, title := range []string{"日本語のタスク", "ñandú ÁÉÍÓÚ ü", "emoji 🚀 title", "Ünïcödé ß œ"} {
		for _, character := range models.Slugify(title) {
			assert.Less(t, character, rune(0x80), "%q slugifies to non-ASCII", title)
		}
	}
}

func TestDirNamesAreShortenedForMultibyteTitles(t *testing.T) {
	t.Parallel()
	unique := uuid.MustParse("9f3e1a2b-4c5d-6e7f-8091-a2b3c4d5e6f7")
	name := models.WorktreeDirName("ñandú ñandú ñandú ñandú ñandú ñandú", unique)
	assert.Equal(t, "nandu-nandu-nandu-na-9f3e1a2b", name)
	assert.True(t, utf8.ValidString(name))
}

func TestDirNamesAreShortened(t *testing.T) {
	t.Parallel()
	unique := uuid.MustParse("9f3e1a2b-4c5d-6e7f-8091-a2b3c4d5e6f7")
	long := "Arregla el login cuando el usuario tiene un nombre larguísimo"

	task := models.WorktreeDirName(long, unique)
	assert.Equal(t, "arregla-el-login-cua-9f3e1a2b", task, "slug cut to 20 characters, suffix to 8")
	assert.NotContains(t, task, "--")

	// A cut that lands on a separator does not leave a dangling hyphen.
	assert.Equal(t, "abcdefghijklmnopqrs-9f3e1a2b", models.WorktreeDirName("abcdefghijklmnopqrs tuv", unique))

	workspace := models.WorkspaceDirName("Mi workspace con nombre muy largo", "58640059-d470-4627-8683-50c0b8fb7a6a")
	assert.Equal(t, "mi-workspace-con-58640059", workspace)
	assert.LessOrEqual(t, len(workspace)+1+len(task), 60)
}

func TestIsTaskBranchRecognizesIwfAndLegacyBranches(t *testing.T) {
	t.Parallel()
	assert.True(t, models.IsTaskBranch("iwf/x"))
	assert.True(t, models.IsTaskBranch("pi/x"), "legacy branches are still recognized")
	assert.False(t, models.IsTaskBranch("pix"))
	assert.False(t, models.IsTaskBranch("main"))
}

func TestNewTaskDerivesTitleFromFirstPromptLine(t *testing.T) {
	t.Parallel()
	task, err := models.NewTask{
		WorkspaceID: " ws ",
		Title:       "  ",
		Prompt:      "  Arregla el test\nmás detalles",
	}.Validated()
	require.NoError(t, err)
	assert.Equal(t, "Arregla el test", task.Title)
	assert.Equal(t, "ws", task.WorkspaceID)
}

func TestNewTaskRejectsZeroLimits(t *testing.T) {
	t.Parallel()
	zero := uint32(0)
	_, err := models.NewTask{
		WorkspaceID: "ws", Title: "t", Prompt: "p",
		Limits: models.ResourceLimits{MemoryMB: &zero},
	}.Validated()
	assert.ErrorIs(t, err, werrors.InvalidLimits())
}

func TestNewTaskKeepsPriorityWhenValidated(t *testing.T) {
	t.Parallel()
	task, err := models.NewTask{WorkspaceID: "ws", Title: "t", Prompt: "p", Priority: models.PriorityUrgent}.Validated()
	require.NoError(t, err)
	assert.Equal(t, models.PriorityUrgent, task.Priority)
}

func TestNewTaskRejectsAnEmptyAttachment(t *testing.T) {
	t.Parallel()
	_, err := models.NewTask{
		WorkspaceID: "ws", Title: "t", Prompt: "p",
		Attachments: []models.FileAttachment{{Name: "a.bmp", MimeType: "image/bmp", Data: ""}},
	}.Validated()
	assert.ErrorIs(t, err, werrors.InvalidAttachment(""))
}

func TestNewTaskKeepsValidAttachments(t *testing.T) {
	t.Parallel()
	image := models.FileAttachment{Name: "a.png", MimeType: "image/png", Data: "aGk="}
	task, err := models.NewTask{WorkspaceID: "ws", Title: "t", Prompt: "p", Attachments: []models.FileAttachment{image}}.Validated()
	require.NoError(t, err)
	assert.Equal(t, []models.FileAttachment{image}, task.Attachments)
}

func TestNewTaskRequiresPrompt(t *testing.T) {
	t.Parallel()
	_, err := models.NewTask{WorkspaceID: "ws", Title: "t", Prompt: " \n "}.Validated()
	assert.ErrorIs(t, err, werrors.EmptyPrompt())
}

func TestNewTaskRejectsTooLongTitle(t *testing.T) {
	t.Parallel()
	_, err := models.NewTask{WorkspaceID: "ws", Title: repeat("x", 121), Prompt: "p"}.Validated()
	assert.ErrorIs(t, err, werrors.InvalidTitle())
}

func TestValidatedTrimsTheRequestedBaseBranch(t *testing.T) {
	t.Parallel()
	branch := "  origin/develop "
	task, err := models.NewTask{WorkspaceID: "ws", Title: "t", Prompt: "p", BaseBranch: &branch}.Validated()
	require.NoError(t, err)
	require.NotNil(t, task.BaseBranch)
	assert.Equal(t, "origin/develop", *task.BaseBranch)
}

func TestValidatedDropsABlankBaseBranch(t *testing.T) {
	t.Parallel()
	branch := "   "
	task, err := models.NewTask{WorkspaceID: "ws", Title: "t", Prompt: "p", BaseBranch: &branch}.Validated()
	require.NoError(t, err)
	assert.Nil(t, task.BaseBranch)
}

func TestStatusRoundTripsThroughString(t *testing.T) {
	t.Parallel()
	for _, status := range models.AllTaskStatuses {
		parsed, err := models.ParseTaskStatus(string(status))
		require.NoError(t, err)
		assert.Equal(t, status, parsed)
	}
	_, err := models.ParseTaskStatus("nope")
	assert.Error(t, err)
}

func TestAgentEventsDriveLiveStatuses(t *testing.T) {
	t.Parallel()
	next, detail, ok := models.StatusStarting.AfterAgentEvent(models.RunStarted{})
	assert.True(t, ok)
	assert.Equal(t, models.StatusRunning, next)
	assert.Nil(t, detail)

	next, _, ok = models.StatusRunning.AfterAgentEvent(models.RunSettled{})
	assert.True(t, ok)
	assert.Equal(t, models.StatusIdle, next)

	_, _, ok = models.StatusRunning.AfterAgentEvent(models.RunStarted{})
	assert.False(t, ok)

	code := int32(1)
	next, detail, ok = models.StatusIdle.AfterAgentEvent(models.ProcessExited{Code: &code})
	assert.True(t, ok)
	assert.Equal(t, models.StatusInterrupted, next)
	require.NotNil(t, detail)
	assert.Contains(t, *detail, "código 1")
}

func TestAgentEventsDoNotTouchNonLiveStatuses(t *testing.T) {
	t.Parallel()
	exited := models.ProcessExited{Code: int32Ptr(0)}
	_, _, ok := models.StatusFinishing.AfterAgentEvent(exited)
	assert.False(t, ok)
	_, _, ok = models.StatusDiscarded.AfterAgentEvent(exited)
	assert.False(t, ok)
	_, _, ok = models.StatusAwaitingReview.AfterAgentEvent(models.RunStarted{})
	assert.False(t, ok)
}

func TestUsageLimitEventParksTheRunningTask(t *testing.T) {
	t.Parallel()
	next, detail, ok := models.StatusRunning.AfterAgentEvent(models.UsageLimitReached{Message: "límite"})
	assert.True(t, ok)
	assert.Equal(t, models.StatusRateLimited, next)
	require.NotNil(t, detail)
	assert.Equal(t, "límite", *detail)
}

func TestStatusRules(t *testing.T) {
	t.Parallel()
	assert.True(t, models.StatusIdle.AcceptsMessages())
	assert.False(t, models.StatusAwaitingReview.AcceptsMessages())
	assert.True(t, models.StatusConflict.CanMerge())
	assert.True(t, models.StatusConflict.CanResume())
	assert.False(t, models.StatusMerged.CanDiscard())
	assert.False(t, models.StatusFinishing.CanDiscard())
}

func TestResetIsNotAllowedInBacklogMergedOrFinishing(t *testing.T) {
	t.Parallel()
	assert.False(t, models.StatusBacklog.CanReset())
	assert.False(t, models.StatusMerged.CanReset())
	assert.False(t, models.StatusFinishing.CanReset())
	assert.True(t, models.StatusDiscarded.CanReset())
	assert.True(t, models.StatusRunning.CanReset())
	assert.True(t, models.StatusConflict.CanReset())
}

func TestOnlyBacklogCanStartEditOrDelete(t *testing.T) {
	t.Parallel()
	assert.True(t, models.StatusBacklog.CanStart())
	assert.True(t, models.StatusBacklog.CanEdit())
	assert.True(t, models.StatusBacklog.CanDelete())
	assert.False(t, models.StatusBacklog.CanDiscard())
	assert.False(t, models.StatusIdle.CanStart())
	assert.False(t, models.StatusIdle.CanEdit())
	assert.False(t, models.StatusIdle.CanDelete())
}

func TestBacklogHasNoLiveAgentAndIsNotClosed(t *testing.T) {
	t.Parallel()
	assert.False(t, models.StatusBacklog.HasLiveAgent())
	assert.False(t, models.StatusBacklog.IsClosed())
	assert.False(t, models.StatusBacklog.CanFinish())
	assert.False(t, models.StatusBacklog.CanResume())
	assert.False(t, models.StatusBacklog.CanMerge())
}

func TestWorktreeExistsUnlessBacklogMergedOrDiscarded(t *testing.T) {
	t.Parallel()
	for _, status := range models.AllTaskStatuses {
		expected := status != models.StatusBacklog && status != models.StatusMerged && status != models.StatusDiscarded
		assert.Equal(t, expected, status.HasWorktree(), string(status))
	}
}

func TestOnlyBacklogMergedAndDiscardedAreInactive(t *testing.T) {
	t.Parallel()
	for _, status := range []models.TaskStatus{models.StatusBacklog, models.StatusMerged, models.StatusDiscarded} {
		assert.True(t, status.IsInactive())
	}
	for _, status := range []models.TaskStatus{
		models.StatusStarting, models.StatusRunning, models.StatusIdle, models.StatusFinishing,
		models.StatusAwaitingReview, models.StatusConflict, models.StatusFailed, models.StatusInterrupted,
	} {
		assert.False(t, status.IsInactive())
	}
}

func TestCanViewDiffForOpenTasksExceptBacklog(t *testing.T) {
	t.Parallel()
	for _, status := range models.AllTaskStatuses {
		expected := !status.IsClosed() && status != models.StatusBacklog
		assert.Equal(t, expected, newTaskWith(status).CanViewDiff(), string(status))
	}
}

func TestCanViewDiffForMergedOnlyWithRange(t *testing.T) {
	t.Parallel()
	merged := newTaskWith(models.StatusMerged)
	assert.False(t, merged.CanViewDiff())
	merged.DiffRange = &models.DiffRange{BaseSHA: "a", HeadSHA: "b"}
	assert.True(t, merged.CanViewDiff())
	discarded := newTaskWith(models.StatusDiscarded)
	discarded.DiffRange = merged.DiffRange
	assert.False(t, discarded.CanViewDiff())
}

func TestStageMapsBacklogMergedDiscardedAndReview(t *testing.T) {
	t.Parallel()
	now := time.Now()
	assert.Equal(t, models.StageBacklog, newTaskWith(models.StatusBacklog).StageAt(now))
	assert.Equal(t, models.StageDone, newTaskWith(models.StatusMerged).StageAt(now))
	assert.Equal(t, models.StageDone, newTaskWith(models.StatusDiscarded).StageAt(now))
	assert.Equal(t, models.StageReview, newTaskWith(models.StatusAwaitingReview).StageAt(now))
}

func TestStageMapsIdleConflictFailedAndInterruptedToAttention(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, status := range []models.TaskStatus{models.StatusIdle, models.StatusConflict, models.StatusFailed, models.StatusInterrupted} {
		assert.Equal(t, models.StageAttention, newTaskWith(status).StageAt(now), string(status))
	}
}

func TestStageMapsLiveStatusesToWorkingUnlessPendingDialogs(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, status := range []models.TaskStatus{models.StatusStarting, models.StatusRunning, models.StatusFinishing} {
		assert.Equal(t, models.StageWorking, newTaskWith(status).StageAt(now), string(status))
		blocked := newTaskWith(status, models.NewPendingDialog("d1", nil))
		assert.Equal(t, models.StageAttention, blocked.StageAt(now), string(status))
	}
}

func TestIdleWithActiveSubagentsIsWorkingUnlessDialogPending(t *testing.T) {
	t.Parallel()
	now := time.Now()
	idle := newTaskWith(models.StatusIdle)
	idle.Subagents = models.NewSubagentActivity(2, 0)
	assert.Equal(t, models.StageWorking, idle.StageAt(now))
	assert.False(t, idle.NeedsAttentionAt(now))

	blocked := newTaskWith(models.StatusIdle, models.NewPendingDialog("d1", nil))
	blocked.Subagents = models.NewSubagentActivity(2, 0)
	assert.Equal(t, models.StageAttention, blocked.StageAt(now))

	onlyWaiting := newTaskWith(models.StatusIdle)
	onlyWaiting.Subagents = models.NewSubagentActivity(0, 1)
	assert.Equal(t, models.StageAttention, onlyWaiting.StageAt(now))
}

func TestNeedsAttentionIsTrueOnlyForAttentionAndReviewStages(t *testing.T) {
	t.Parallel()
	now := time.Now()
	assert.True(t, newTaskWith(models.StatusIdle).NeedsAttentionAt(now))
	assert.True(t, newTaskWith(models.StatusAwaitingReview).NeedsAttentionAt(now))
	assert.True(t, newTaskWith(models.StatusRunning, models.NewPendingDialog("d1", nil)).NeedsAttentionAt(now))
	assert.False(t, newTaskWith(models.StatusRunning).NeedsAttentionAt(now))
	assert.False(t, newTaskWith(models.StatusBacklog).NeedsAttentionAt(now))
	assert.False(t, newTaskWith(models.StatusMerged).NeedsAttentionAt(now))
}

func TestExpiredPendingDialogsDoNotCountTowardsAttention(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	expired := models.NewPendingDialog("d1", &now)
	task := newTaskWith(models.StatusRunning, expired)

	assert.Equal(t, 0, task.PendingDialogCountAt(now))
	assert.Equal(t, models.StageWorking, task.StageAt(now))
	assert.False(t, task.NeedsAttentionAt(now))

	before := now.Add(-time.Millisecond)
	assert.Equal(t, 1, task.PendingDialogCountAt(before))
	assert.Equal(t, models.StageAttention, task.StageAt(before))
	assert.True(t, task.NeedsAttentionAt(before))
}

func repeat(text string, times int) string {
	result := ""
	for range times {
		result += text
	}
	return result
}

func int32Ptr(value int32) *int32 {
	return &value
}

// Related projects are normalized: blanks and the task's own workspace are dropped, duplicates keep the first place.
func TestValidatedNormalizesRelatedProjects(t *testing.T) {
	t.Parallel()
	own := uuid.NewString()
	first := uuid.NewString()
	second := uuid.NewString()
	tests := []struct {
		name string
		ids  []string
		want []string
	}{
		{name: "nothing", ids: nil, want: nil},
		{name: "keeps order", ids: []string{second, first}, want: []string{second, first}},
		{name: "trims and drops blanks", ids: []string{"  " + first + " ", "", "   "}, want: []string{first}},
		{name: "drops duplicates keeping the first", ids: []string{first, second, first}, want: []string{first, second}},
		{name: "drops the own workspace", ids: []string{own, first}, want: []string{first}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			validated, err := models.NewTask{WorkspaceID: own, Title: "t", Prompt: "p", RelatedProjectIDs: tt.ids}.Validated()

			require.NoError(t, err)
			assert.Equal(t, tt.want, validated.RelatedProjectIDs)
		})
	}
}

// A related project that is not a UUID rejects the whole input.
func TestValidatedRejectsNonUUIDRelatedProject(t *testing.T) {
	t.Parallel()
	_, err := models.NewTask{WorkspaceID: uuid.NewString(), Title: "t", Prompt: "p", RelatedProjectIDs: []string{uuid.NewString(), "no-es-uuid"}}.Validated()

	assert.ErrorIs(t, err, werrors.InvalidRelatedProject("no-es-uuid"))
}

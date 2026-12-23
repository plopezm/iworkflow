package state

import (
	"strings"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
)

// InvolvedProject is one editable project of a task: the name of its workspace and the base branch its branch starts from.
type InvolvedProject struct {
	Name    string
	Branch  string
	Primary bool
}

// TaskDetailView is what the detail page of one task shows. Scope is the page instance: its element ids and its
// action targets carry it, so two tabs of the same task never share an id in one document. Notice is the answer
// of the last action on the page, empty when there is none. CanMessage says whether the agent takes messages, which
// is when the composer is shown.
type TaskDetailView struct {
	Scope      string
	Task       dto.TaskDTO
	Notice     string
	CanMessage bool
	// ResultPending reports that the result of the task awaits its copy on the master (S10). The status shows the label.
	ResultPending bool
	// CanBtw says the runtime of the task answers btw side questions. False hides the btw entry and the thread. Btw is the
	// ghost thread of the task; its zero value means there is none. The use case builds it, not this package.
	CanBtw bool
	Btw    BtwThreadView
	// BtwList is the btw entry of the actions: whether it is offered, and the answers still being written.
	BtwList BtwListSummary
	// WorkspaceName is the name of the workspace of the task, shown under the title. It is empty when the workspace
	// could not be read: the header then shows no workspace line.
	WorkspaceName string
	// WorkspaceColor is the palette key of the workspace of the task; empty means none.
	WorkspaceColor string
	// Attachments are the images of the task; AttachmentsError says why they could not be read.
	Attachments      []dto.TaskAttachmentDTO
	AttachmentsError string
	// Transcript is the conversation of the task; TranscriptError says why the history could not be read.
	Transcript      Transcript
	TranscriptError string
	// RelatedProjects are the projects the task may relate to, with the stored ones marked. It is empty when the task is
	// closed, when no other project exists or when the list could not be read: the section is then not shown.
	RelatedProjects []RelatedProjectChoice
	// InvolvedProjects are the editable projects of the task: its own workspace first, then the extra ones. It is empty for
	// a single-project task, and then the section is not shown.
	InvolvedProjects []InvolvedProject
	// MergeCleanupOnly is true when merging the task only removes its worktree, because its merge request was already
	// merged on the provider: the merge action is then labelled as a clean up.
	MergeCleanupOnly bool
	// MergeBranchDiffers is true when the branch has commits its merge request does not carry: the clean up warns that
	// they are lost.
	MergeBranchDiffers bool
	// HookStrip is the status strip of the hooks of the task. It is nil when there is nothing to show: no hook of the
	// workspace, or no hooks wired.
	HookStrip *HookStrip
	// MemoryPanel is the Memory panel of the task: the recent memories of its Engram project. It is nil when Engram does not
	// answer, when the project has no memories, or when the memories could not be read: the panel is then not shown.
	MemoryPanel *MemoryPanel
	// ViewMode is the stored view mode of the task: ViewModeTerminal shows the agent's own terminal UI, anything else the chat.
	ViewMode string
	// TerminalSessionID is the terminal session of the agent, live or ended. Empty when the task has none, or when its
	// terminal view is not offered; the area then shows the chat, or the placeholder while the terminal starts.
	TerminalSessionID string
	// TerminalStarting is true while a terminal task is starting and its session does not exist yet.
	TerminalStarting bool
}

// branchMaxChars is the longest branch the header shows; a longer one is cut in the middle.
const branchMaxChars = 36

// resumeClockLength is the length of the "YYYY-MM-DDTHH:MM" part of an RFC 3339 time.
const resumeClockLength = 16

// ShortBranch shortens a branch for the header. It drops a trailing identifier (a UUID, or one hex chunk of eight
// digits or more) and cuts what is left to branchMaxChars characters, keeping both ends.
func ShortBranch(branch string) string {
	base := dropIdentifierSuffix(branch)
	chars := []rune(base)
	if len(chars) <= branchMaxChars {
		return base
	}
	keep := branchMaxChars - 1
	head := (keep + 1) / 2
	tail := keep - head
	return string(chars[:head]) + "…" + string(chars[len(chars)-tail:])
}

// dropIdentifierSuffix removes the last one to five dash-separated chunks when they read as an identifier. The
// longest suffix wins, as a UUID has five chunks.
func dropIdentifierSuffix(branch string) string {
	pieces := strings.Split(branch, "-")
	for chunks := 5; chunks >= 1; chunks-- {
		if len(pieces) < chunks+1 {
			continue
		}
		suffix := strings.Join(pieces[len(pieces)-chunks:], "-")
		if isIdentifier(suffix) && (chunks > 1 || len(suffix) >= 8) {
			return strings.Join(pieces[:len(pieces)-chunks], "-")
		}
	}
	return branch
}

// isIdentifier reports whether value is a hex run of eight digits or more, dashes aside.
func isIdentifier(value string) bool {
	digits := 0
	for _, char := range value {
		switch {
		case char == '-':
		case (char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F'):
			digits++
		default:
			return false
		}
	}
	return digits >= 8
}

// ResumeClock is the time of an automatic resume, shown to the minute with a space for the "T" separator. A value
// too short to hold a time is returned as it is.
func ResumeClock(at string) string {
	if len(at) < resumeClockLength {
		return at
	}
	return strings.ReplaceAll(at[:resumeClockLength], "T", " ")
}

package state

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"unicode"
	"unicode/utf8"

	dto "iworkflow/internal/modules/code_hosting/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/code_hosting/presentation/components"
)

// Notice is a confirmation shown above the panel after an action.
type Notice uint8

const (
	// NoNotice shows nothing.
	NoNotice Notice = iota
	// NoticePushed confirms that the branch reached origin.
	NoticePushed
)

// PanelData is what the merge request panel of a task shows after a read or an action.
type PanelData struct {
	TaskID string
	// WorkspaceID is the project of a multi-project task the panel shows; empty is the primary one.
	WorkspaceID string
	// Title keeps the title typed in the creation form when that action fails.
	Title string
	// Status is the request of the task; nil when it has none or the read failed.
	Status *dto.MergeRequestStatusDTO
	// NoRequest is set when the read succeeded and the task has no request: the form that opens one
	// is shown. A failed read leaves it false, so the panel shows only the error.
	NoRequest bool
	// Err is the message of a failed read or action.
	Err    string
	Notice Notice
	// Confirming shows the merge confirmation instead of the merge button.
	Confirming bool
	// Sync is how far the branch is from origin.
	Sync SyncData
	// PushFailed marks Err as the failure of a push: the sync strip shows it, with a retry.
	PushFailed bool
	// PollCount is how many automatic reloads of the panel came before this one; a read without it (a
	// manual refresh or an action) starts the count again.
	PollCount int
}

// SyncData is the distance between the task branch and origin.
type SyncData struct {
	// Unavailable is set when the count could not be read: the strip then offers the push alone.
	Unavailable bool
	// Known is false when origin has no copy of the branch; Ahead is then meaningless.
	Known bool
	// Ahead is the number of commits origin does not have.
	Ahead int
}

// Sync strip states.
const (
	syncAhead       = "ahead"
	syncUnpublished = "unpublished"
	syncUnknown     = "unknown"
	syncPushed      = "pushed"
	syncSynced      = "synced"
	syncFailed      = "failed"
)

// syncProps builds the strip. A failed push wins over everything, a push that just worked over the count
// (the branch is, by definition, at origin), and the rest follow the count.
func syncProps(ctx context.Context, taskID string, workspaceID string, data PanelData) components.SyncProps {
	props := components.SyncProps{
		TaskID:      taskID,
		WorkspaceID: workspaceID,
		Action:      msgPushBranch.T(ctx),
		Pushing:     msgSyncPushing.T(ctx),
		Hint:        msgSaveHint.T(ctx),
	}
	switch {
	case data.PushFailed:
		props.State = syncFailed
		props.Text = msgSyncFailed.Fmt(ctx, map[string]string{"error": data.Err})
		props.Action = msgRetry.T(ctx)
	case data.Notice == NoticePushed:
		props.State = syncPushed
		props.Text = msgPushDone.T(ctx)
		props.Action = ""
	case data.Sync.Unavailable, !data.Sync.Known && data.Status != nil:
		// An open request means the provider has the branch, so a missing tracking ref only means that
		// this clone never recorded it: the distance is unknown, not "never pushed".
		props.State = syncUnknown
		props.Text = msgSyncUnknown.T(ctx)
	case !data.Sync.Known:
		props.State = syncUnpublished
		props.Text = msgSyncUnpublished.T(ctx)
	case data.Sync.Ahead > 0:
		props.State = syncAhead
		props.Count = strconv.Itoa(data.Sync.Ahead)
		props.Text = msgSyncAhead.Fmt(ctx, map[string]string{"count": props.Count})
		if data.Sync.Ahead == 1 {
			props.Text = msgSyncAheadOne.T(ctx)
		}
	default:
		props.State = syncSynced
		props.Text = msgSyncUpToDate.T(ctx)
		props.Action = ""
	}
	return props
}

// MergeRequestPanel builds the body of the merge request panel of a task.
func MergeRequestPanel(ctx context.Context, data PanelData) components.TaskMergeRequestBodyProps {
	props := components.TaskMergeRequestBodyProps{
		TaskID:       data.TaskID,
		WorkspaceID:  data.WorkspaceID,
		RefreshLabel: msgRefresh.T(ctx),
		Error:        data.Err,
	}
	if data.PushFailed {
		props.Error = ""
	}
	switch {
	case data.Status != nil:
		props.Status = statusProps(ctx, data.TaskID, data.WorkspaceID, *data.Status, data.Confirming, data.PollCount)
		props.Status.Sync = syncProps(ctx, data.TaskID, data.WorkspaceID, data)
	case data.NoRequest:
		props.Create = &components.CreateRequestProps{
			Intro:            msgNoMRYet.T(ctx),
			TitleLabel:       msgTitleShort.T(ctx),
			TitlePlaceholder: msgTitlePlaceholder.T(ctx),
			Title:            data.Title,
			Note:             msgNoPushNote.T(ctx),
			Action:           msgCreateMR.T(ctx),
			Sync:             syncProps(ctx, data.TaskID, data.WorkspaceID, data),
		}
	}
	return props
}

// maxPolls bounds the automatic reloads of a panel whose request keeps running: 30 reloads every 10s are
// about five minutes. A merge status GitLab never settles then stops the polling instead of running forever.
const maxPolls = 30

// statusProps builds the view of an existing request. Actions are offered only while it is open. pollCount is
// the number of automatic reloads before this one.
func statusProps(ctx context.Context, taskID string, workspaceID string, status dto.MergeRequestStatusDTO, confirming bool, pollCount int) *components.MergeRequestStatusProps {
	provider := status.Provider
	request := status.MergeRequest
	abbrev := requestAbbrev(provider)
	open := request.IsOpen()
	phase, phaseBadge := phaseOf(ctx, request, status.Pipeline)
	// The panel wants reloads while the open request is still being checked. The cap decides whether it
	// polls or pauses, so both fields derive from this one predicate and cannot drift apart.
	wantsPolls := open && !confirming && phase == phaseCIRunning
	polling := wantsPolls && pollCount < maxPolls
	// The reloads stop at the cap while the CI still runs: the panel says so, so the user knows to refresh.
	pollPaused := ""
	if wantsPolls && !polling {
		pollPaused = msgPollPaused.T(ctx)
	}
	return &components.MergeRequestStatusProps{
		TaskID:            taskID,
		WorkspaceID:       workspaceID,
		Heading:           requestPrefix(provider) + strconv.FormatUint(request.IID, 10) + " " + request.Title,
		Branches:          fmt.Sprintf("%s → %s · %s", request.SourceBranch, request.TargetBranch, status.ProjectPath),
		Phase:             phase,
		PhaseBadge:        phaseBadge,
		WebURL:            request.WebURL,
		OpenLabel:         msgOpenRequestIn.Fmt(ctx, map[string]string{"abbrev": abbrev, "provider": providerLabel(provider)}),
		Pipeline:          pipelineProps(ctx, provider, status.Pipeline),
		NoPipeline:        msgNoPipeline.T(ctx),
		Open:              open,
		MergeReady:        phase == phaseReady,
		Confirm:           open && confirming,
		ConfirmMessage:    msgMergeConfirm.Fmt(ctx, map[string]string{"abbrev": abbrev, "provider": providerLabel(provider)}),
		RemoveBranchLabel: msgRemoveSourceBranch.T(ctx),
		SquashLabel:       msgSquashCommits.T(ctx),
		MergeLabel:        msgMerge.T(ctx),
		MergeButton:       msgMergeRequestButton.Fmt(ctx, map[string]string{"abbrev": abbrev}),
		MergedNotice:      msgMergedDone.T(ctx),
		Merged:            phase == phaseMerged,
		Polling:           polling,
		PollPath:          components.MergeRequestPollPath(taskID, workspaceID, pollCount+1),
		PollPaused:        pollPaused,
	}
}

// Phases of a request: the one state the panel shows instead of the request, merge and conflict badges.
const (
	phaseReady     = "ready"
	phaseCIRunning = "ci_running"
	phaseCIFailed  = "ci_failed"
	phaseConflicts = "conflicts"
	phaseBlocked   = "blocked"
	phaseMerged    = "merged"
	phaseClosed    = "closed"
)

// phaseOf folds the state of the request, its merge status, its conflicts and its pipeline into one
// phase and its label. The order is the order of urgency: a merged or closed request is settled;
// conflicts and a failed pipeline need the user; a running pipeline asks to wait; a merge status that
// is not a plain "can be merged" (approvals, discussions...) is shown as it arrives.
func phaseOf(ctx context.Context, request dto.MergeRequestDTO, pipeline *dto.PipelineDTO) (string, components.BadgeProps) {
	switch stageOf(request.State) {
	case stageMerged:
		return phaseMerged, badge(msgPhaseMerged.T(ctx), "ok")
	case stageClosed:
		return phaseClosed, badge(msgPhaseClosed.T(ctx), "muted")
	}
	pipelineStatus := ""
	if pipeline != nil {
		pipelineStatus = pipeline.Status
	}
	switch {
	case request.HasConflicts || request.MergeStatus == "conflict":
		return phaseConflicts, badge(msgPhaseConflicts.T(ctx), "error")
	case pipelineStatus == "failed":
		return phaseCIFailed, badge(msgPhaseCIFailed.T(ctx), "error")
	case isPipelineActive(pipelineStatus) || request.MergeStatus == "ci_still_running" || request.MergeStatus == "checking" || request.MergeStatus == "unchecked":
		return phaseCIRunning, badge(msgPhaseCIRunning.T(ctx), "info")
	}
	switch request.MergeStatus {
	case "", "mergeable", "can_be_merged":
		return phaseReady, badge(msgPhaseReady.T(ctx), "ok")
	default:
		return phaseBlocked, badge(upperFirst(statusLabel(ctx, request.MergeStatus)), "warn")
	}
}

// isPipelineActive reports whether the pipeline is still on its way.
func isPipelineActive(status string) bool {
	switch status {
	case "running", "pending", "created", "preparing", "waiting_for_resource", "scheduled":
		return true
	default:
		return false
	}
}

// upperFirst capitalizes the first letter of a label that is shown alone.
func upperFirst(text string) string {
	r, size := utf8.DecodeRuneInString(text)
	if r == utf8.RuneError {
		return text
	}
	return string(unicode.ToUpper(r)) + text[size:]
}

// pipelineProps builds the CI run of a request; nil when it has none. The failed jobs go first and
// open the list: a green run stays a single collapsed line.
func pipelineProps(ctx context.Context, provider string, pipeline *dto.PipelineDTO) *components.PipelineProps {
	if pipeline == nil {
		return nil
	}
	jobs := make([]components.PipelineJobProps, 0, len(pipeline.Jobs))
	passed := 0
	failed := 0
	for _, job := range pipeline.Jobs {
		if job.Status == "success" {
			passed++
		}
		if job.Status == "failed" {
			failed++
		}
		jobs = append(jobs, components.PipelineJobProps{
			Status:     badge(statusLabel(ctx, job.Status), statusVariant(job.Status)),
			Name:       job.Name,
			StageLabel: "(" + job.Stage + ")",
			WebURL:     job.WebURL,
			LogLabel:   "log",
		})
	}
	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].Status.Variant == "error" && jobs[j].Status.Variant != "error" })
	return &components.PipelineProps{
		Title:     pipelineNoun(provider) + " #" + strconv.FormatUint(pipeline.ID, 10),
		Status:    badge(statusLabel(ctx, pipeline.Status), statusVariant(pipeline.Status)),
		Summary:   msgJobsSummary.Fmt(ctx, map[string]string{"passed": strconv.Itoa(passed), "total": strconv.Itoa(len(jobs))}),
		WebURL:    pipeline.WebURL,
		OpenLabel: msgOpenIn.Fmt(ctx, map[string]string{"provider": providerLabel(provider)}),
		Expanded:  failed > 0,
		Jobs:      jobs,
	}
}

func badge(text string, variant string) components.BadgeProps {
	return components.BadgeProps{Text: text, Variant: variant}
}

// Stages of a request: not opened yet, open, merged or closed without merging.
const (
	stageOpen = iota
	stageMerged
	stageClosed
)

func stageOf(state string) int {
	switch state {
	case "merged":
		return stageMerged
	case "opened", "open":
		return stageOpen
	default:
		return stageClosed
	}
}

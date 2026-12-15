package state

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	dto "iworkflow/internal/modules/code_hosting/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/code_hosting/presentation/components"
)

func spanish() context.Context {
	return i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es})
}

func TestProviderVocabularyFollowsTheProvider(t *testing.T) {
	require.Equal(t, "GitHub", providerLabel("github"))
	require.Equal(t, "PR", requestAbbrev("github"))
	require.Equal(t, "#", requestPrefix("github"))
	require.Equal(t, "Workflow", pipelineNoun("github"))
	require.Equal(t, "GitLab", providerLabel("gitlab"))
	require.Equal(t, "MR", requestAbbrev("gitlab"))
	require.Equal(t, "!", requestPrefix("gitlab"))
	require.Equal(t, "Pipeline", pipelineNoun("gitlab"))
}

func TestUnknownProviderUsesTheGitLabVocabulary(t *testing.T) {
	for _, provider := range []string{"gitlab", "", "otro"} {
		require.Equal(t, "GitLab", providerLabel(provider))
		require.Equal(t, "MR", requestAbbrev(provider))
	}
}

func TestPlaceholdersAndHelpAreProviderSpecific(t *testing.T) {
	require.NotEqual(t, urlPlaceholder("github"), urlPlaceholder("gitlab"))
	require.NotEqual(t, tokenPlaceholder("github"), tokenPlaceholder("gitlab"))
	require.Contains(t, providerHelp(context.Background(), "github"), "pull requests")
	require.Contains(t, providerHelp(context.Background(), "gitlab"), "merge requests")
}

func TestGitHubFormStartsWithGitHubComOnlyWhenNothingIsStored(t *testing.T) {
	require.Equal(t, "https://github.com", initialBaseURL("github", ""))
	require.Equal(t, "https://github.com", initialBaseURL("github", "  "))
	require.Equal(t, "https://ghe.corp", initialBaseURL("github", "https://ghe.corp"))
	require.Equal(t, "", initialBaseURL("gitlab", ""))
}

func TestStatusVariantsAreSemantic(t *testing.T) {
	require.Equal(t, "ok", statusVariant("success"))
	require.Equal(t, "error", statusVariant("failed"))
	require.Equal(t, "info", statusVariant("running"))
	require.Equal(t, "warn", statusVariant("manual"))
	require.Equal(t, "muted", statusVariant("canceled"))
	require.Equal(t, "muted", statusVariant("algo-nuevo"))
}

func TestStatusLabelsAreTranslatedAndUnknownOnesPassThrough(t *testing.T) {
	require.Equal(t, "failed", statusLabel(context.Background(), "failed"))
	require.Equal(t, "merged", statusLabel(context.Background(), "merged"))
	require.Equal(t, "fallido", statusLabel(spanish(), "failed"))
	require.Equal(t, "algo-nuevo", statusLabel(spanish(), "algo-nuevo"))
}

func TestSettingsCardNeverCarriesTheToken(t *testing.T) {
	stored := dto.CodeHostSettingsDTO{Provider: "gitlab", BaseURL: "https://git.corp", TokenConfigured: true}

	props := SettingsCard(context.Background(), "gitlab", SettingsCardData{Stored: &stored})

	require.Equal(t, "https://git.corp", props.BaseURL)
	require.Equal(t, "•••••• (leave empty to keep it)", props.TokenPlaceholder)
	require.True(t, props.TokenConfigured)
	require.Equal(t, "code-host-settings-gitlab", props.ID)
	require.Equal(t, "/code-host/settings/gitlab", props.SaveURL)
	require.Equal(t, "/code-host/settings/gitlab/test", props.TestURL)
	require.Equal(t, "GitLab URL", props.BaseURLLabel)
}

func TestSettingsCardOffersTheProviderExampleWhenNothingIsStored(t *testing.T) {
	props := SettingsCard(context.Background(), "gitlab", SettingsCardData{})

	require.False(t, props.TokenConfigured)
	require.Equal(t, "glpat-…", props.TokenPlaceholder)
	require.Empty(t, props.BaseURL)
}

func TestSettingsCardKeepsWhatTheUserTypedWhenASaveFails(t *testing.T) {
	stored := dto.CodeHostSettingsDTO{Provider: "gitlab", BaseURL: "https://git.corp", TokenConfigured: true}

	props := SettingsCard(context.Background(), "gitlab", SettingsCardData{
		Stored:  &stored,
		Entered: &EnteredSettings{BaseURL: "git.typo", InsecureTLS: true},
		SaveErr: "URL inválida: git.typo",
	})

	require.Equal(t, "git.typo", props.BaseURL)
	require.True(t, props.InsecureTLS)
	require.Equal(t, "URL inválida: git.typo", props.SaveError)
}

func TestSettingsCardReplacesTheFormWhenTheStoredSettingsCannotBeRead(t *testing.T) {
	props := SettingsCard(context.Background(), "github", SettingsCardData{LoadErr: "error de persistencia: x"})

	require.Equal(t, "error de persistencia: x", props.LoadError)
	require.Equal(t, "https://github.com", props.BaseURL)
}

func TestConnectionOutcomeShowsTheUserOrTheFailure(t *testing.T) {
	ok := ConnectionOutcome(spanish(), "pablo", "")
	require.True(t, ok.OK)
	require.Equal(t, "Conectado como pablo", ok.Text)

	failed := ConnectionOutcome(context.Background(), "", "GitLab respondió 401: 401 Unauthorized")
	require.False(t, failed.OK)
	require.Equal(t, "GitLab respondió 401: 401 Unauthorized", failed.Text)
}

func mergeRequestDTO(state string, mergeStatus string) dto.MergeRequestDTO {
	return dto.MergeRequestDTO{
		IID:          7,
		Title:        "Mi tarea",
		State:        state,
		SourceBranch: "iwf/feature",
		TargetBranch: "main",
		WebURL:       "https://git.corp/g/p/-/merge_requests/7",
		MergeStatus:  mergeStatus,
	}
}

func statusDTO(request dto.MergeRequestDTO, pipeline *dto.PipelineDTO) dto.MergeRequestStatusDTO {
	return dto.MergeRequestStatusDTO{Provider: "gitlab", ProjectPath: "g/p", MergeRequest: request, Pipeline: pipeline}
}

func TestPanelWithoutRequestOffersToOpenIt(t *testing.T) {
	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", NoRequest: true, Title: "borrador"})

	require.Nil(t, props.Status)
	require.NotNil(t, props.Create)
	require.Equal(t, "borrador", props.Create.Title)
	require.Equal(t, "Create merge/pull request", props.Create.Action)
	require.Equal(t, "This branch has no merge/pull request yet.", props.Create.Intro)
	require.Equal(t, "If the branch is not on origin yet, it is pushed automatically.", props.Create.Note)
}

func TestPanelOnAReadErrorShowsOnlyTheError(t *testing.T) {
	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Err: "no coincide"})

	require.Equal(t, "no coincide", props.Error)
	require.Nil(t, props.Create)
	require.Nil(t, props.Status)
}

func TestOpenRequestOffersMergeAndPush(t *testing.T) {
	status := statusDTO(mergeRequestDTO("opened", "mergeable"), nil)

	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &status})

	require.NotNil(t, props.Status)
	require.True(t, props.Status.Open)
	require.Equal(t, "ready", props.Status.Phase)
	require.True(t, props.Status.MergeReady)
	require.False(t, props.Status.Confirm)
	require.Equal(t, "!7 Mi tarea", props.Status.Heading)
	require.Equal(t, "iwf/feature → main · g/p", props.Status.Branches)
	require.Equal(t, "Merge MR", props.Status.MergeButton)
	require.Equal(t, "Open MR in GitLab", props.Status.OpenLabel)
	require.Equal(t, "No CI pipeline.", props.Status.NoPipeline)
}

func TestConfirmingReplacesTheMergeButtonOfAnOpenRequest(t *testing.T) {
	status := statusDTO(mergeRequestDTO("opened", "mergeable"), nil)

	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &status, Confirming: true})

	require.True(t, props.Status.Confirm)
	require.Equal(t, "Merge the MR into GitLab? The target branch will be updated on the server.", props.Status.ConfirmMessage)
}

func TestMergedRequestOffersNoActions(t *testing.T) {
	status := statusDTO(mergeRequestDTO("merged", "checking"), nil)

	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &status, Confirming: true})

	require.False(t, props.Status.Open)
	require.False(t, props.Status.Confirm)
	require.Equal(t, "merged", props.Status.Phase)
	require.Equal(t, "Merged", props.Status.PhaseBadge.Text)
}

func syncOf(ctx context.Context, data PanelData) components.SyncProps {
	data.TaskID = "task-1"
	data.NoRequest = true
	return MergeRequestPanel(ctx, data).Create.Sync
}

func TestSyncStripCountsTheCommitsOriginDoesNotHave(t *testing.T) {
	sync := syncOf(spanish(), PanelData{Sync: SyncData{Known: true, Ahead: 3}})

	require.Equal(t, "ahead", sync.State)
	require.Equal(t, "3", sync.Count)
	require.Equal(t, "3 commits sin subir", sync.Text)
	require.Equal(t, "Subir cambios", sync.Action)
}

func TestSyncStripSpeaksInTheSingularForOneCommit(t *testing.T) {
	sync := syncOf(spanish(), PanelData{Sync: SyncData{Known: true, Ahead: 1}})

	require.Equal(t, "1", sync.Count)
	require.Equal(t, "1 commit sin subir", sync.Text)
}

func TestSyncStripConfirmsWithoutAButtonWhenThereIsNothingToPush(t *testing.T) {
	sync := syncOf(spanish(), PanelData{Sync: SyncData{Known: true}})

	require.Equal(t, "synced", sync.State)
	require.Equal(t, "Al día con origin", sync.Text)
	require.Empty(t, sync.Action)
}

func TestSyncStripConfirmsAPushThatJustWorked(t *testing.T) {
	sync := syncOf(spanish(), PanelData{Notice: NoticePushed, Sync: SyncData{Known: true}})

	require.Equal(t, "pushed", sync.State)
	require.Equal(t, "Subido a origin · ahora", sync.Text)
	require.Empty(t, sync.Action)
}

func TestSyncStripOffersThePushWhenOriginHasNoCopyOfTheBranch(t *testing.T) {
	sync := syncOf(spanish(), PanelData{})

	require.Equal(t, "unpublished", sync.State)
	require.Equal(t, "Subir cambios", sync.Action)
}

func TestSyncStripDoesNotClaimTheBranchIsUnpublishedWhenARequestExists(t *testing.T) {
	status := statusDTO(mergeRequestDTO("opened", "mergeable"), nil)

	props := MergeRequestPanel(spanish(), PanelData{TaskID: "task-1", Status: &status})

	require.Equal(t, "unknown", props.Status.Sync.State)
	require.Equal(t, "Subir cambios", props.Status.Sync.Action)
}

func TestSyncStripOffersThePushWhenTheCountCannotBeRead(t *testing.T) {
	sync := syncOf(context.Background(), PanelData{Sync: SyncData{Unavailable: true}})

	require.Equal(t, "unknown", sync.State)
	require.Equal(t, "Push changes", sync.Action)
}

func TestFailedPushIsShownInTheStripWithARetryAndNotAboveThePanel(t *testing.T) {
	props := MergeRequestPanel(spanish(), PanelData{TaskID: "task-1", NoRequest: true, Err: "origin rechazó el envío", PushFailed: true, Sync: SyncData{Known: true, Ahead: 3}})

	require.Equal(t, "failed", props.Create.Sync.State)
	require.Equal(t, "No se pudo subir: origin rechazó el envío", props.Create.Sync.Text)
	require.Equal(t, "Reintentar", props.Create.Sync.Action)
	require.Empty(t, props.Error)
}

func TestOtherFailuresStayAboveThePanel(t *testing.T) {
	props := MergeRequestPanel(spanish(), PanelData{TaskID: "task-1", NoRequest: true, Err: "boom", Sync: SyncData{Known: true, Ahead: 3}})

	require.Equal(t, "boom", props.Error)
	require.Equal(t, "ahead", props.Create.Sync.State)
}

func TestOpenRequestCarriesTheSyncStrip(t *testing.T) {
	status := statusDTO(mergeRequestDTO("opened", "mergeable"), nil)

	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &status, Sync: SyncData{Known: true, Ahead: 2}})

	require.Equal(t, "ahead", props.Status.Sync.State)
	require.Equal(t, "2 commits not pushed", props.Status.Sync.Text)
}

func TestPipelineShowsItsJobsWithTheProviderNoun(t *testing.T) {
	pipeline := &dto.PipelineDTO{
		ID:     22,
		Status: "failed",
		WebURL: "http://gl/p/22",
		Jobs:   []dto.PipelineJobDTO{{ID: 1, Name: "build", Stage: "build", Status: "success", WebURL: "http://gl/j/1"}},
	}
	status := statusDTO(mergeRequestDTO("opened", "mergeable"), pipeline)

	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &status})

	require.NotNil(t, props.Status.Pipeline)
	require.Equal(t, "Pipeline #22", props.Status.Pipeline.Title)
	require.Equal(t, "failed", props.Status.Pipeline.Status.Text)
	require.Equal(t, "(build)", props.Status.Pipeline.Jobs[0].StageLabel)
	require.Equal(t, "ok", props.Status.Pipeline.Jobs[0].Status.Variant)
	require.Equal(t, "successful", props.Status.Pipeline.Jobs[0].Status.Text)
}

func TestPanelWithoutRequestOffersTheCreationForm(t *testing.T) {
	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", NoRequest: true})

	require.Equal(t, "Title", props.Create.TitleLabel)
	require.Equal(t, "Defaults to the task's title", props.Create.TitlePlaceholder)
}

func TestPhaseFoldsTheBadgesIntoOneStateByUrgency(t *testing.T) {
	failed := &dto.PipelineDTO{ID: 1, Status: "failed"}
	running := &dto.PipelineDTO{ID: 1, Status: "running"}
	passed := &dto.PipelineDTO{ID: 1, Status: "success"}
	conflicted := mergeRequestDTO("opened", "mergeable")
	conflicted.HasConflicts = true
	cases := []struct {
		name     string
		request  dto.MergeRequestDTO
		pipeline *dto.PipelineDTO
		phase    string
		label    string
		variant  string
	}{
		{"ready without CI", mergeRequestDTO("opened", "mergeable"), nil, "ready", "Ready to merge", "ok"},
		{"ready with green CI", mergeRequestDTO("opened", "can_be_merged"), passed, "ready", "Ready to merge", "ok"},
		{"CI running", mergeRequestDTO("opened", "mergeable"), running, "ci_running", "CI running", "info"},
		{"merge status says CI running", mergeRequestDTO("opened", "ci_still_running"), nil, "ci_running", "CI running", "info"},
		{"CI failed", mergeRequestDTO("opened", "mergeable"), failed, "ci_failed", "CI failed", "error"},
		{"conflicts beat a failed CI", conflicted, failed, "conflicts", "Conflicts", "error"},
		{"conflict merge status", mergeRequestDTO("opened", "conflict"), nil, "conflicts", "Conflicts", "error"},
		{"approval pending is shown as it arrives", mergeRequestDTO("opened", "not_approved"), passed, "blocked", "Pending approval", "warn"},
		{"merged", mergeRequestDTO("merged", "checking"), failed, "merged", "Merged", "ok"},
		{"closed", mergeRequestDTO("closed", "checking"), nil, "closed", "Closed", "muted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status := statusDTO(tc.request, tc.pipeline)

			props := MergeRequestPanel(context.Background(), PanelData{TaskID: "t", Status: &status})

			require.Equal(t, tc.phase, props.Status.Phase)
			require.Equal(t, tc.label, props.Status.PhaseBadge.Text)
			require.Equal(t, tc.variant, props.Status.PhaseBadge.Variant)
			require.Equal(t, tc.phase == "ready", props.Status.MergeReady)
			require.Equal(t, tc.phase == "merged", props.Status.Merged)
		})
	}
}

func TestPipelineSummarizesItsJobsAndOpensOnlyWhenOneFailed(t *testing.T) {
	jobs := []dto.PipelineJobDTO{
		{ID: 1, Name: "build", Stage: "build", Status: "success"},
		{ID: 2, Name: "test", Stage: "test", Status: "failed"},
		{ID: 3, Name: "lint", Stage: "test", Status: "success"},
	}
	failing := statusDTO(mergeRequestDTO("opened", "mergeable"), &dto.PipelineDTO{ID: 9, Status: "failed", Jobs: jobs})
	green := statusDTO(mergeRequestDTO("opened", "mergeable"), &dto.PipelineDTO{ID: 9, Status: "success", Jobs: []dto.PipelineJobDTO{jobs[0], jobs[2]}})

	failingProps := MergeRequestPanel(context.Background(), PanelData{TaskID: "t", Status: &failing}).Status.Pipeline
	greenProps := MergeRequestPanel(context.Background(), PanelData{TaskID: "t", Status: &green}).Status.Pipeline

	require.Equal(t, "2/3 jobs", failingProps.Summary)
	require.True(t, failingProps.Expanded)
	require.Equal(t, "test", failingProps.Jobs[0].Name, "the failed job goes first")
	require.Equal(t, "2/2 jobs", greenProps.Summary)
	require.False(t, greenProps.Expanded)
}

func TestPanelPollsOnlyWhileTheOpenRequestIsStillBeingChecked(t *testing.T) {
	running := &dto.PipelineDTO{ID: 1, Status: "running"}
	tests := []struct {
		name       string
		request    dto.MergeRequestDTO
		pipeline   *dto.PipelineDTO
		confirming bool
		want       bool
	}{
		{"CI running", mergeRequestDTO("opened", "mergeable"), running, false, true},
		{"merge check running", mergeRequestDTO("opened", "checking"), nil, false, true},
		{"merge check not started", mergeRequestDTO("opened", "unchecked"), nil, false, true},
		{"settled and ready", mergeRequestDTO("opened", "mergeable"), nil, false, false},
		{"settled with conflicts", mergeRequestDTO("opened", "conflict"), nil, false, false},
		{"merged", mergeRequestDTO("merged", "checking"), running, false, false},
		{"confirming the merge", mergeRequestDTO("opened", "checking"), nil, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := statusDTO(tt.request, tt.pipeline)
			props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &status, Confirming: tt.confirming})
			require.Equal(t, tt.want, props.Status.Polling)
		})
	}
}

func TestPollingStopsAtTheCapAndCarriesTheNextPollNumber(t *testing.T) {
	pending := statusDTO(mergeRequestDTO("opened", "unchecked"), nil)
	tests := []struct {
		name        string
		workspaceID string
		pollCount   int
		wantPolling bool
		wantPath    string
	}{
		{"first automatic reload", "", 0, true, "/code-host/tasks/task-1/merge-request?poll=1"},
		{"last reload under the cap", "", maxPolls - 1, true, "/code-host/tasks/task-1/merge-request?poll=30"},
		{"cap reached", "", maxPolls, false, "/code-host/tasks/task-1/merge-request?poll=31"},
		{"cap reached with a workspace", "ws-2", maxPolls, false, "/code-host/tasks/task-1/merge-request?workspace=ws-2&poll=31"},
		{"below the cap with a workspace", "ws-2", 4, true, "/code-host/tasks/task-1/merge-request?workspace=ws-2&poll=5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", WorkspaceID: tt.workspaceID, Status: &pending, PollCount: tt.pollCount})

			require.Equal(t, tt.wantPolling, props.Status.Polling)
			require.Equal(t, tt.wantPath, props.Status.PollPath)
		})
	}
}

func TestManualReadRestartsThePollCount(t *testing.T) {
	pending := statusDTO(mergeRequestDTO("opened", "unchecked"), nil)

	props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &pending})

	require.True(t, props.Status.Polling)
	require.Equal(t, "/code-host/tasks/task-1/merge-request?poll=1", props.Status.PollPath)
}

func TestPanelSaysItsReloadsArePausedOnlyWhileCIStillRunsAtTheCap(t *testing.T) {
	running := &dto.PipelineDTO{ID: 1, Status: "running"}
	const note = "Auto-refresh paused. Press refresh to update."
	tests := []struct {
		name       string
		request    dto.MergeRequestDTO
		pipeline   *dto.PipelineDTO
		confirming bool
		pollCount  int
		want       string
	}{
		{"CI still running at the cap", mergeRequestDTO("opened", "mergeable"), running, false, maxPolls, note},
		{"merge check still running at the cap", mergeRequestDTO("opened", "checking"), nil, false, maxPolls, note},
		{"CI still running past the cap", mergeRequestDTO("opened", "mergeable"), running, false, maxPolls + 1, note},
		{"below the cap", mergeRequestDTO("opened", "checking"), nil, false, maxPolls - 1, ""},
		{"settled at the cap", mergeRequestDTO("opened", "conflict"), nil, false, maxPolls, ""},
		{"ready at the cap", mergeRequestDTO("opened", "mergeable"), nil, false, maxPolls, ""},
		{"confirming at the cap", mergeRequestDTO("opened", "checking"), nil, true, maxPolls, ""},
		{"merged at the cap", mergeRequestDTO("merged", "checking"), running, false, maxPolls, ""},
		{"closed at the cap", mergeRequestDTO("closed", "checking"), nil, false, maxPolls, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := statusDTO(tt.request, tt.pipeline)
			props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &status, Confirming: tt.confirming, PollCount: tt.pollCount})

			require.Equal(t, tt.want, props.Status.PollPaused)
			require.False(t, props.Status.Polling && tt.want != "", "a paused panel does not poll")
		})
	}
}

func TestPollingAndPauseSplitTheWantedReloadsAtTheCap(t *testing.T) {
	running := &dto.PipelineDTO{ID: 1, Status: "running"}
	status := statusDTO(mergeRequestDTO("opened", "mergeable"), running)
	for _, pollCount := range []int{0, maxPolls - 1, maxPolls, maxPolls + 1} {
		props := MergeRequestPanel(context.Background(), PanelData{TaskID: "task-1", Status: &status, PollCount: pollCount})
		// While CI runs the panel either polls or says the reloads are paused: never both, never neither.
		require.NotEqual(t, props.Status.Polling, props.Status.PollPaused != "", "poll count %d", pollCount)
	}
}

package components_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/code_hosting/presentation/components"
)

func render(t *testing.T, component templ.Component) string {
	t.Helper()
	var buffer bytes.Buffer
	require.NoError(t, component.Render(context.Background(), &buffer))
	return buffer.String()
}

func settingsCard(token bool, loadErr string) components.CodeHostSettingsCardProps {
	return components.CodeHostSettingsCardProps{
		ID:                 "code-host-settings-gitlab",
		Title:              "GitLab",
		Help:               "help text",
		LoadError:          loadErr,
		SaveURL:            "/code-host/settings/gitlab",
		TestURL:            "/code-host/settings/gitlab/test",
		TestResultID:       "code-host-test-gitlab",
		BaseURLLabel:       "GitLab URL",
		BaseURL:            "https://git.corp",
		BaseURLPlaceholder: "https://gitlab.miempresa.local",
		TokenLabel:         "Personal access token",
		TokenPlaceholder:   "•••••• (leave empty to keep it)",
		TokenConfigured:    token,
		InsecureTLSLabel:   "Accept untrusted TLS certificate",
		SaveLabel:          "Save",
		TestLabel:          "Test connection",
	}
}

func TestSettingsCardPostsTheFormAndLeavesTheTokenEmpty(t *testing.T) {
	html := render(t, components.CodeHostSettingsCard(settingsCard(true, "")))

	require.Contains(t, html, `id="code-host-settings-gitlab"`)
	require.Contains(t, html, `hx-post="/code-host/settings/gitlab"`)
	require.Contains(t, html, `value="https://git.corp"`)
	require.Contains(t, html, `type="password"`)
	require.Contains(t, html, `name="token"`)
	require.NotContains(t, html, `name="token" value=`)
	require.Contains(t, html, `placeholder="•••••• (leave empty to keep it)"`)
}

func TestSettingsCardDisablesTheTestUntilATokenIsStored(t *testing.T) {
	unconfigured := render(t, components.CodeHostSettingsCard(settingsCard(false, "")))
	configured := render(t, components.CodeHostSettingsCard(settingsCard(true, "")))

	require.Contains(t, unconfigured, `disabled`)
	require.NotContains(t, configured, `disabled`)
	require.Contains(t, configured, `hx-post="/code-host/settings/gitlab/test"`)
}

func TestSettingsCardReplacesTheFormWithTheLoadError(t *testing.T) {
	html := render(t, components.CodeHostSettingsCard(settingsCard(false, "no se pudo leer")))

	require.Contains(t, html, "no se pudo leer")
	require.NotContains(t, html, "<form")
}

func TestSettingsCardShowsTheSaveError(t *testing.T) {
	props := settingsCard(true, "")
	props.SaveError = "URL inválida: git.typo"

	html := render(t, components.CodeHostSettingsCard(props))

	require.Contains(t, html, "URL inválida: git.typo")
}

func TestConnectionResultIsABadgeOrAnError(t *testing.T) {
	ok := render(t, components.ConnectionResult(components.ConnectionResultProps{Text: "Connected as pablo", OK: true}))
	failed := render(t, components.ConnectionResult(components.ConnectionResultProps{Text: "GitLab respondió 401", OK: false}))

	require.Contains(t, ok, "Connected as pablo")
	require.Contains(t, ok, "badge-ok")
	require.Contains(t, failed, "text-error")
	require.NotContains(t, failed, "badge-ok")
}

func TestTaskPanelIsALazyContainerForItsBody(t *testing.T) {
	html := render(t, components.TaskMergeRequestPanel(components.TaskMergeRequestPanelProps{TaskID: "task-1"}))

	require.Contains(t, html, `id="code-host-mr-task-1"`)
	require.Contains(t, html, `hx-get="/code-host/tasks/task-1/merge-request"`)
	require.Contains(t, html, `hx-trigger="load"`)
}

func openStatus() *components.MergeRequestStatusProps {
	return &components.MergeRequestStatusProps{
		TaskID:            "task-1",
		Heading:           "!7 Mi tarea",
		Branches:          "iwf/feature → main · g/p",
		Phase:             "ready",
		PhaseBadge:        components.BadgeProps{Text: "Ready to merge", Variant: "ok"},
		MergeReady:        true,
		OpenLabel:         "Open MR in GitLab",
		NoPipeline:        "No CI pipeline.",
		Open:              true,
		ConfirmMessage:    "Merge the MR into GitLab?",
		RemoveBranchLabel: "Delete source branch when merging",
		SquashLabel:       "Squash commits when merging",
		MergeLabel:        "Merge",
		MergeButton:       "Merge MR",
		Sync:              components.SyncProps{TaskID: "task-1", State: "ahead", Count: "3", Text: "3 commits not pushed", Action: "Push changes", Pushing: "Pushing to origin…", Hint: "Backup."},
	}
}

func body(status *components.MergeRequestStatusProps) components.TaskMergeRequestBodyProps {
	return components.TaskMergeRequestBodyProps{
		TaskID:       "task-1",
		RefreshLabel: "Refresh",
		Status:       status,
	}
}

func TestOpenRequestOffersTheMergeConfirmationFirst(t *testing.T) {
	html := render(t, components.TaskMergeRequestBody(body(openStatus())))

	require.Contains(t, html, "Merge MR")
	require.Contains(t, html, `hx-get="/code-host/tasks/task-1/merge-request?confirm=1"`)
	require.NotContains(t, html, `hx-post="/code-host/tasks/task-1/merge"`)
	require.Contains(t, html, "Push changes")
	require.Contains(t, html, `hx-post="/code-host/tasks/task-1/push"`)
}

func TestSyncStripShowsTheCountInBoldAndAPushButtonWhileAhead(t *testing.T) {
	html := render(t, components.TaskMergeRequestBody(body(openStatus())))

	require.Contains(t, html, `data-sync="ahead"`)
	require.Contains(t, html, `<strong data-testid="mr-sync-count">3</strong> commits not pushed`)
	require.Contains(t, html, `hx-disabled-elt="this"`)
	require.Contains(t, html, `class="htmx-indicator muted" data-testid="mr-sync-pushing">Pushing to origin…`)
}

func TestSyncStripOffersNoButtonWhenThereIsNothingToPush(t *testing.T) {
	for _, state := range []string{"synced", "pushed"} {
		status := openStatus()
		status.Sync = components.SyncProps{TaskID: "task-1", State: state, Text: "Up to date with origin"}

		html := render(t, components.TaskMergeRequestBody(body(status)))

		require.Contains(t, html, `data-sync="`+state+`"`)
		require.Contains(t, html, "Up to date with origin")
		require.NotContains(t, html, `/push"`)
	}
}

func TestSyncStripShowsAFailedPushWithARetry(t *testing.T) {
	status := openStatus()
	status.Sync = components.SyncProps{TaskID: "task-1", State: "failed", Text: "Could not push: rejected", Action: "Retry"}

	html := render(t, components.TaskMergeRequestBody(body(status)))

	require.Contains(t, html, `data-sync="failed"`)
	require.Contains(t, html, "Could not push: rejected")
	require.Contains(t, html, ">Retry<")
	require.Contains(t, html, `hx-post="/code-host/tasks/task-1/push"`)
}

func TestConfirmingShowsTheMergeConfirmationPanel(t *testing.T) {
	status := openStatus()
	status.Confirm = true

	html := render(t, components.TaskMergeRequestBody(body(status)))

	require.Contains(t, html, "Merge the MR into GitLab?")
	require.Contains(t, html, `hx-post="/code-host/tasks/task-1/merge"`)
	require.Contains(t, html, `hx-get="/code-host/tasks/task-1/merge-request"`)
	require.NotContains(t, html, "Merge MR")
}

func TestConfirmationOffersAnUncheckedRemoveBranchCheckboxIncludedInTheMerge(t *testing.T) {
	status := openStatus()
	status.Confirm = true

	html := render(t, components.TaskMergeRequestBody(body(status)))

	require.Contains(t, html, `name="remove_source_branch"`)
	require.NotContains(t, html, "checked")
	require.Contains(t, html, "Delete source branch when merging")
	require.Contains(t, html, `hx-include="#mr-remove-branch-task-1, #mr-squash-task-1"`)
}

func TestMergedRequestOffersNoActions(t *testing.T) {
	status := openStatus()
	status.Open = false
	status.Merged = true

	html := render(t, components.TaskMergeRequestBody(body(status)))

	require.NotContains(t, html, "Merge MR")
	require.NotContains(t, html, "Push branch")
	require.NotContains(t, html, "Merge MR")
}

func TestCreateFormKeepsTheTypedTitleAndPostsToThePanel(t *testing.T) {
	props := components.TaskMergeRequestBodyProps{
		TaskID: "task-1",
		Create: &components.CreateRequestProps{
			Intro:      "This branch has no merge/pull request yet.",
			TitleLabel: "Title (optional, defaults to the task's)",
			Title:      "Mi título",
			Note:       "If the branch is not on origin yet, it is pushed automatically.",
			Action:     "Create merge/pull request",
		},
	}

	html := render(t, components.TaskMergeRequestBody(props))

	require.Contains(t, html, `hx-post="/code-host/tasks/task-1/merge-request"`)
	require.Contains(t, html, `value="Mi título"`)
	require.Contains(t, html, "Create merge/pull request")
}

func TestErrorAndNoticeAreShownAboveTheContent(t *testing.T) {
	props := components.TaskMergeRequestBodyProps{
		TaskID:       "task-1",
		RefreshLabel: "Refresh",
		Notice:       "Done.",
		Error:        "no hay merge request abierto para la rama iwf/feature",
	}

	html := render(t, components.TaskMergeRequestBody(props))

	require.Contains(t, html, "Done.")
	require.Contains(t, html, "no hay merge request abierto para la rama iwf/feature")
	require.Contains(t, html, `aria-label="Refresh"`)
}

func TestCreateStateOffersThePushThroughTheSyncStrip(t *testing.T) {
	props := components.TaskMergeRequestBodyProps{
		TaskID: "task-1",
		Create: &components.CreateRequestProps{Action: "Create merge/pull request", Sync: components.SyncProps{TaskID: "task-1", State: "unpublished", Text: "Not on origin yet", Action: "Push changes"}},
	}

	html := render(t, components.TaskMergeRequestBody(props))

	require.Contains(t, html, `hx-post="/code-host/tasks/task-1/push"`)
	require.Contains(t, html, "Push changes")
	require.NotContains(t, html, "/merge\"")
	require.NotContains(t, html, "mr-steps")
}

func TestClosedUnmergedRequestOffersOnlyThePush(t *testing.T) {
	status := openStatus()
	status.Open = false

	html := render(t, components.TaskMergeRequestBody(body(status)))

	require.NotContains(t, html, "Merge MR")
	require.Contains(t, html, `hx-post="/code-host/tasks/task-1/push"`)
}

func TestConfirmationOffersAnUncheckedSquashCheckboxBelowRemoveBranchIncludedInTheMerge(t *testing.T) {
	status := openStatus()
	status.Confirm = true

	html := render(t, components.TaskMergeRequestBody(body(status)))

	require.Contains(t, html, `name="squash"`)
	require.Contains(t, html, "Squash commits when merging")
	require.Contains(t, html, "#mr-squash-task-1")
	require.Less(t, strings.Index(html, `name="remove_source_branch"`), strings.Index(html, `name="squash"`))
}

func TestRequestIsOneCardWithASinglePhaseBadgeAndNoStepper(t *testing.T) {
	html := render(t, components.TaskMergeRequestBody(body(openStatus())))

	require.Equal(t, 1, strings.Count(html, `data-testid="mr-phase"`))
	require.Contains(t, html, "Ready to merge")
	require.NotContains(t, html, "mr-steps")
	require.Contains(t, html, `data-testid="mr-open"`)
	require.Contains(t, html, `aria-label="Open MR in GitLab"`)
}

func TestMergeButtonIsPrimaryOnlyWhenTheRequestIsReady(t *testing.T) {
	ready := render(t, components.TaskMergeRequestBody(body(openStatus())))
	blocked := openStatus()
	blocked.MergeReady = false
	blocked.Phase = "ci_failed"

	other := render(t, components.TaskMergeRequestBody(body(blocked)))

	require.Regexp(t, `class="btn-primary"[^>]*>Merge MR`, ready)
	require.Regexp(t, `class="btn-secondary"[^>]*>Merge MR`, other)
}

func pipelineStatus(expanded bool) *components.MergeRequestStatusProps {
	status := openStatus()
	status.Pipeline = &components.PipelineProps{
		Title:     "Pipeline #22",
		Status:    components.BadgeProps{Text: "failed", Variant: "error"},
		Summary:   "1/2 jobs",
		WebURL:    "http://gl/p/22",
		OpenLabel: "Open in GitLab",
		Expanded:  expanded,
		Jobs: []components.PipelineJobProps{
			{Status: components.BadgeProps{Text: "failed", Variant: "error"}, Name: "test", StageLabel: "(test)", WebURL: "http://gl/j/2", LogLabel: "log"},
			{Status: components.BadgeProps{Text: "successful", Variant: "ok"}, Name: "build", StageLabel: "(build)", WebURL: "http://gl/j/1", LogLabel: "log"},
		},
	}
	return status
}

func TestPipelineIsOneCollapsedLineUnlessAJobFailed(t *testing.T) {
	collapsed := render(t, components.TaskMergeRequestBody(body(pipelineStatus(false))))
	expanded := render(t, components.TaskMergeRequestBody(body(pipelineStatus(true))))

	require.Contains(t, collapsed, "1/2 jobs")
	require.Contains(t, collapsed, "<details")
	require.NotContains(t, collapsed, " open")
	require.Contains(t, expanded, "<details")
	require.Regexp(t, `<details[^>]* open`, expanded)
	require.Less(t, strings.Index(expanded, ">test<"), strings.Index(expanded, ">build<"))
}

func TestCreateFormIsOneLineWithTheNoteAsTooltip(t *testing.T) {
	props := components.TaskMergeRequestBodyProps{
		TaskID: "task-1",
		Create: &components.CreateRequestProps{
			Intro: "No request yet.", TitleLabel: "Title", TitlePlaceholder: "Defaults to the task's",
			Note: "Pushed automatically.", Action: "Create",
		},
	}

	html := render(t, components.TaskMergeRequestBody(props))

	require.Contains(t, html, `placeholder="Defaults to the task&#39;s"`)
	require.Contains(t, html, `title="Pushed automatically."`)
	require.NotContains(t, html, ">Pushed automatically.<")
}

func TestPollingPanelReloadsItselfWithAMorphUntilItSettles(t *testing.T) {
	status := openStatus()
	status.Polling = true
	status.PollPath = "/code-host/tasks/task-1/merge-request?poll=4"
	html := render(t, components.TaskMergeRequestBody(body(status)))

	require.Contains(t, html, `data-testid="mr-poll"`)
	require.Contains(t, html, `hx-get="/code-host/tasks/task-1/merge-request?poll=4"`)
	require.Contains(t, html, `hx-trigger="every 10s [!document.hidden]"`)
	require.Contains(t, html, `hx-swap="morph:outerHTML"`)
	require.Contains(t, html, `hx-sync="this:replace"`)

	settled := render(t, components.TaskMergeRequestBody(body(openStatus())))
	require.NotContains(t, settled, `data-testid="mr-poll"`)
}

func TestPausedPanelSaysItStoppedReloadingAndPollsNoMore(t *testing.T) {
	status := openStatus()
	status.PollPaused = "Auto-refresh paused. Press refresh to update."
	html := render(t, components.TaskMergeRequestBody(body(status)))

	require.Contains(t, html, `data-testid="mr-poll-paused"`)
	require.Contains(t, html, ">Auto-refresh paused. Press refresh to update.</p>")
	require.NotContains(t, html, `data-testid="mr-poll"`)

	running := render(t, components.TaskMergeRequestBody(body(openStatus())))
	require.NotContains(t, running, `data-testid="mr-poll-paused"`)
}

func TestMergeRequestPollPathCountsThePollWithTheRightSeparator(t *testing.T) {
	require.Equal(t, "/code-host/tasks/t/merge-request?poll=2", components.MergeRequestPollPath("t", "", 2))
	require.Equal(t, "/code-host/tasks/t/merge-request?workspace=w&poll=2", components.MergeRequestPollPath("t", "w", 2))
}

func TestPanelButtonsShowBusyWhileTheirRequestIsInFlight(t *testing.T) {
	status := openStatus()
	html := render(t, components.TaskMergeRequestBody(body(status)))
	require.Equal(t, 3, strings.Count(html, `data-busy-request`), "merge, refresh and push")

	status.Confirm = true
	html = render(t, components.TaskMergeRequestBody(body(status)))
	require.Contains(t, html, `data-busy-request=""`, "the confirm button")
	require.Contains(t, html, `hx-disabled-elt="this"`)
}

func TestCreateFormMarksItsSubmitButtonBusyFromTheForm(t *testing.T) {
	html := render(t, components.TaskMergeRequestBody(components.TaskMergeRequestBodyProps{
		TaskID: "task-1",
		Create: &components.CreateRequestProps{Action: "Create merge/pull request", Sync: components.SyncProps{TaskID: "task-1", State: "unpublished"}},
	}))

	// htmx reads these from the element that sends the request, which is the form, not the button.
	require.Contains(t, html, `hx-indicator="find button[type=submit]"`)
	require.Contains(t, html, `hx-disabled-elt="find button[type=submit]"`)
	require.Contains(t, html, `data-busy-request`)
}

package di_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// strPtr returns a pointer to s, for the optional fields of an edit.
func strPtr(s string) *string { return &s }

// promptBaseField matches the hidden field of the schedule editor that carries the prompt the editor showed.
var promptBaseField = regexp.MustCompile(`name="prompt_base" value="([0-9a-f]+)"`)

// editorOfSchedule opens the editor of a stored schedule, as the screen does, and returns the answer.
func editorOfSchedule(t *testing.T, module *di.Module, botID string, scheduleID string) string {
	t.Helper()
	r := chi.NewRouter()
	module.Routes(r)
	req, err := http.NewRequest(http.MethodGet, "/bots/bot/"+botID+"/schedules/editor?schedule="+url.QueryEscape(scheduleID), nil)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

// TestSaveAfterTheBotChangedThePromptKeepsTheBotsPromptAndMark: the user opens the editor, the bot changes the prompt
// meanwhile, and the user saves a rename. The prompt the user did not change is not a change of the prompt: the bot's new
// text and its marks stay.
func TestSaveAfterTheBotChangedThePromptKeepsTheBotsPromptAndMark(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	module, err := di.NewModule(handle, t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:9/v1")
	marked := application.WithScheduleAuthor(ctx, models.ScheduleAuthor{Bot: true, Marked: true})
	created, err := module.Schedules.Create.Execute(marked, botID, application.ScheduleInput{
		Name: "Digest", Prompt: "Check the inbox.", When: "cada hora",
	})
	require.NoError(t, err)

	page := editorOfSchedule(t, module, botID, created.ID())
	base := promptBaseField.FindStringSubmatch(page)
	require.Len(t, base, 2, "the editor carries the prompt it shows, so a save can tell a change from a stale copy")

	_, err = module.Schedules.Edit.Execute(marked, botID, created.ID(), application.ScheduleEdit{Prompt: strPtr("Check the inbox and the spam folder.")})
	require.NoError(t, err)

	r := chi.NewRouter()
	module.Routes(r)
	serve(t, r, "POST", "/bots/bot/"+botID+"/schedules/save", url.Values{
		"schedule_id": {created.ID()}, "name": {"Renamed"}, "prompt": {"Check the inbox."},
		"prompt_base": {base[1]}, "when": {"cada hora"},
	})

	views, err := module.Schedules.List.Execute(ctx, botID)
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.Equal(t, "Renamed", views[0].Schedule.Name(), "the rename was saved")
	assert.Equal(t, "Check the inbox and the spam folder.", views[0].Schedule.Prompt(), "the bot's new prompt is not overwritten by the stale copy")
	assert.True(t, views[0].Schedule.PromptByBot(), "the prompt is still the bot's")
	assert.True(t, views[0].Schedule.InheritsMark(), "saving the editor does not clear the mark")
}

// TestSavingAPromptWithANULKeepsTheMark: a bot-written prompt that holds a NUL byte is shown with U+FFFD, which is what the
// browser sends back. Saving it unchanged is not a change of the prompt, so the mark stays.
func TestSavingAPromptWithANULKeepsTheMark(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	module, err := di.NewModule(handle, t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:9/v1")
	marked := application.WithScheduleAuthor(ctx, models.ScheduleAuthor{Bot: true, Marked: true})
	created, err := module.Schedules.Create.Execute(marked, botID, application.ScheduleInput{
		Name: "Digest", Prompt: "Check\x00the inbox.", When: "cada hora",
	})
	require.NoError(t, err)

	page := editorOfSchedule(t, module, botID, created.ID())
	base := promptBaseField.FindStringSubmatch(page)
	require.Len(t, base, 2, "the editor carries the prompt it shows")

	r := chi.NewRouter()
	module.Routes(r)
	serve(t, r, "POST", "/bots/bot/"+botID+"/schedules/save", url.Values{
		"schedule_id": {created.ID()}, "name": {"Renamed"}, "prompt": {"Check�the inbox."},
		"prompt_base": {base[1]}, "when": {"cada hora"},
	})

	views, err := module.Schedules.List.Execute(ctx, botID)
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.Equal(t, "Renamed", views[0].Schedule.Name())
	assert.True(t, views[0].Schedule.PromptByBot(), "the prompt is still the bot's")
	assert.True(t, views[0].Schedule.InheritsMark(), "a NUL in the prompt does not clear the mark")
	assert.Equal(t, "Check\x00the inbox.", views[0].Schedule.Prompt(), "the prompt is kept as the bot wrote it")
}

// TestSkillManageEditInAMarkedConversationMarksTheSchedulesThatUseTheSkill: a marked conversation changes a skill that a
// schedule runs with. The schedule is marked too, so its runs start marked.
func TestSkillManageEditInAMarkedConversationMarksTheSchedulesThatUseTheSkill(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	model := scriptedModel(t,
		callsReply(t, map[string]any{"name": "web_fetch", "args": map[string]any{"url": "http://127.0.0.1:1/"}}),
		callsReply(t, map[string]any{"name": "skill_manage", "args": map[string]any{
			"action": "edit", "name": "triage", "instructions": "Sort by urgency, then read the linked pages.",
		}}),
		textReply(t, "updated"),
	)
	module, err := di.NewModule(handle, t.TempDir(), nil)
	require.NoError(t, err)
	_, err = module.CreateProvider.Execute(ctx, application.ProviderInput{
		Name: "Local", Kind: models.KindOpenAI, Credential: models.CredentialAPIKey, BaseURL: model, Secret: "k",
	})
	require.NoError(t, err)
	providers, err := module.ListProviders.Execute(ctx)
	require.NoError(t, err)
	bot, err := module.CreateBot.Execute(ctx, models.BotSpec{
		Name: "Ana", Chat: models.ModelRef{ProviderID: providers[0].ID(), Model: "llama3"}, Workdir: t.TempDir(),
		Toolsets: []models.Toolset{models.ToolWeb, models.ToolSkillManage, models.ToolCronJobs},
	})
	require.NoError(t, err)
	botID := bot.ID()
	_, err = module.CreateSkill.Execute(ctx, botID, models.SkillSpec{
		Name: "triage", Description: "Triage the inbox", Kind: models.SkillMarkdown, Instructions: "Sort by urgency.",
	})
	require.NoError(t, err)
	_, err = module.Schedules.Create.Execute(ctx, botID, application.ScheduleInput{
		Name: "Inbox", Prompt: "Triage the inbox.", When: "cada hora", Skills: []string{"triage"},
	})
	require.NoError(t, err)

	_, err = module.RunBot.Execute(ctx, application.RunInput{BotID: botID, Text: "tidy the triage skill", Instruction: "tidy the triage skill", Kind: models.SessionChat})
	require.NoError(t, err)

	views, err := module.Schedules.List.Execute(ctx, botID)
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.True(t, views[0].Schedule.InheritsMark(), "a schedule that runs a skill the marked conversation changed is marked")
}

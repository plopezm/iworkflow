package di_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// lineEndings are the three ways a prompt's line break can be written.
var lineEndings = []struct{ name, nl string }{{"lf", "\n"}, {"crlf", "\r\n"}, {"cr", "\r"}}

// TestRenamingWithOnlyALineEndingChangeKeepsTheProvenance: the screen saves the prompt it shows. A save that renames a
// schedule and resends the same prompt with other line endings is not a change of the prompt, whatever way the prompt is
// stored (a legacy row may hold CRLF or a lone CR).
func TestRenamingWithOnlyALineEndingChangeKeepsTheProvenance(t *testing.T) {
	for _, stored := range lineEndings {
		for _, posted := range lineEndings {
			t.Run("stored-"+stored.name+"-posted-"+posted.name, func(t *testing.T) {
				ctx := context.Background()
				handle := dbtest.New(t)
				module, err := di.NewModule(handle, t.TempDir(), nil)
				require.NoError(t, err)
				botID := scheduleBot(t, ctx, module, "http://127.0.0.1:9/v1")
				text := "Check the inbox." + stored.nl + "Report what is urgent."
				marked := application.WithScheduleAuthor(ctx, models.ScheduleAuthor{Bot: true, Marked: true})
				created, err := module.Schedules.Create.Execute(marked, botID, application.ScheduleInput{
					Name: "Digest", Prompt: text, When: "cada hora",
				})
				require.NoError(t, err)
				// A row stored before the line endings were normalized keeps the text as it was written.
				_, err = handle.ExecContext(ctx, `UPDATE bot_schedules SET prompt = ? WHERE id = ?`,
					"Check the inbox."+stored.nl+"Report what is urgent.", created.ID())
				require.NoError(t, err)

				r := chi.NewRouter()
				module.Routes(r)
				serve(t, r, "POST", "/bots/bot/"+botID+"/schedules/save", url.Values{
					"schedule_id": {created.ID()}, "name": {"Renamed"},
					"prompt": {"Check the inbox." + posted.nl + "Report what is urgent."}, "when": {"cada hora"},
				})

				views, err := module.Schedules.List.Execute(ctx, botID)
				require.NoError(t, err)
				require.Len(t, views, 1)
				assert.Equal(t, "Renamed", views[0].Schedule.Name(), "the rename was saved")
				assert.True(t, views[0].Schedule.PromptByBot(), "the prompt is still the bot's")
				assert.True(t, views[0].Schedule.InheritsMark(), "the mark is kept")
				assert.False(t, strings.Contains(views[0].Schedule.Prompt(), "\r"), "the prompt is read back in one form")
			})
		}
	}
}

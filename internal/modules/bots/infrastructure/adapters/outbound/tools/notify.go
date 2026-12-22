package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// nameNotify is the tool that shows a notification in the app.
const nameNotify string = "notify"

// notifySchema is the JSON Schema of the notify arguments.
const notifySchema string = `{"type":"object","properties":{` +
	`"title":{"type":"string","description":"A short headline, one line."},` +
	`"body":{"type":"string","description":"The text of the notification; line breaks are allowed."}` +
	`},"required":["title","body"]}`

// NewNotifyTools offers notify to a bot with the notify toolset. The notification is stored for the bot that sent it and
// shown in the app; it is the bot's own message, not a web page, so it is not wrapped as untrusted.
func NewNotifyTools(notify *application.Notify) application.ToolProviderFunc {
	return func(bot models.Bot) []outbound.Tool {
		botID := bot.ID()
		return []outbound.Tool{&botTool{
			name:        nameNotify,
			description: "Show a notification in the app for the user: a headline and a text. Use it to report the result of a scheduled run or something the user asked to be told.",
			toolset:     models.ToolNotify,
			schema:      json.RawMessage(notifySchema),
			run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					Title string `json:"title"`
					Body  string `json:"body"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return "", err
				}
				note, err := notify.Execute(ctx, botID, in.Title, in.Body)
				if err != nil {
					return "", fmt.Errorf("notify: %w", err)
				}
				return fmt.Sprintf("notification saved (%s)", note.ID()), nil
			},
		}}
	}
}

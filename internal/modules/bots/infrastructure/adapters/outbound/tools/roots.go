package tools

import (
	"context"
	"fmt"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// NewBotRoots returns the guard's root lookup for bots: the root of an actor is the directory assigned to the bot
// with that id, read from the bot repository on every call, so a changed directory applies to the next action.
func NewBotRoots(bots outbound.BotRepository) guard.RootLookup {
	return func(ctx context.Context, actor string) (string, error) {
		bot, err := bots.GetBot(ctx, actor)
		if err != nil {
			return "", fmt.Errorf("read bot %s: %w", actor, err)
		}
		return bot.Workdir(), nil
	}
}

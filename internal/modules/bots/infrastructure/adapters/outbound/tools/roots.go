package tools

import (
	"context"
	"fmt"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// WorkspaceGrants says which workspaces a bot may see now. The application's workspace access use case implements it.
type WorkspaceGrants interface {
	Granted(ctx context.Context, botID string) ([]models.GrantedWorkspace, error)
}

// NewBotExtraRoots returns the guard's extra roots for bots: the workspaces the user assigned to each bot, read on every call,
// so a change applies to the next action. A workspace that is no longer assigned, or whose path is now refused, grants nothing.
func NewBotExtraRoots(grants WorkspaceGrants) guard.ExtraRootLookup {
	return func(ctx context.Context, actor string) ([]guard.ExtraRoot, error) {
		granted, err := grants.Granted(ctx, actor)
		if err != nil {
			return nil, fmt.Errorf("read the workspaces of %s: %w", actor, err)
		}
		roots := make([]guard.ExtraRoot, 0, len(granted))
		for _, workspace := range granted {
			roots = append(roots, guard.ExtraRoot{Path: workspace.Path, Write: workspace.Write})
		}
		return roots, nil
	}
}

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

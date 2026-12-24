package tools

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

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

// NewBotWorkspaceGrants returns the workspaces of the bot as the run lists them, each marked Inside when it is the bot's directory or
// lies in it. The directory comes from the same lookup the guard uses and is resolved to its real path the way the guard resolves
// it, so a directory reached through a link is judged the same way. When the directory cannot be read the listing fails: the
// workspaces are then not listed, rather than listed as outside the directory.
func NewBotWorkspaceGrants(grants WorkspaceGrants, roots guard.RootLookup) WorkspaceGrants {
	return botWorkspaceGrants{grants: grants, roots: roots}
}

// botWorkspaceGrants is the workspace listing of a bot with each workspace marked Inside (see NewBotWorkspaceGrants).
type botWorkspaceGrants struct {
	grants WorkspaceGrants
	roots  guard.RootLookup
}

// Granted implements WorkspaceGrants.
func (b botWorkspaceGrants) Granted(ctx context.Context, botID string) ([]models.GrantedWorkspace, error) {
	granted, err := b.grants.Granted(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("read the workspaces of %s: %w", botID, err)
	}
	if len(granted) == 0 {
		return granted, nil
	}
	root, err := b.roots(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("read the directory of %s: %w", botID, err)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve the directory of %s: %w", botID, err)
	}
	marked := make([]models.GrantedWorkspace, 0, len(granted))
	for _, workspace := range granted {
		workspace.Inside = within(real, workspace.Path)
		marked = append(marked, workspace)
	}
	return marked, nil
}

// within reports whether child equals parent or lies under it. Both are clean absolute paths.
func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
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

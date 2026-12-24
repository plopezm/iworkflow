package outbound

import (
	"context"

	"iworkflow/internal/modules/bots/domain/models"
)

// WorkspaceRef is a registered workspace as the bots module sees it: its id, its name and the real path of its root.
type WorkspaceRef struct {
	ID   string
	Name string
	Path string
}

// WorkspaceCatalog lists the registered workspaces. The bots module never imports the workspaces module: the composition
// root (internal/app) implements this port over the workspaces use cases.
type WorkspaceCatalog interface {
	ListWorkspaces(ctx context.Context) ([]WorkspaceRef, error)
}

// WorkspaceAccessRepository stores which workspaces each bot may see, by id, and whether it may write to them. The
// assignments of a bot are removed with the bot.
type WorkspaceAccessRepository interface {
	// ListWorkspaceAccess returns the assignments of the bot, in id order. A bot without any returns an empty list.
	ListWorkspaceAccess(ctx context.Context, botID string) ([]models.WorkspaceAccess, error)
	// ReplaceWorkspaceAccess replaces every assignment of the bot with access, atomically. It fails with ErrBotNotFound when
	// the bot does not exist.
	ReplaceWorkspaceAccess(ctx context.Context, botID string, access []models.WorkspaceAccess) error
}

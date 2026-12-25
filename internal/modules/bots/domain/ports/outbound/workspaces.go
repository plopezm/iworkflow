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
	// Missing says the folder of the workspace does not exist any more.
	Missing bool
}

// WorkspaceCatalog lists the registered workspaces. The bots module never imports the workspaces module: the composition
// root (internal/app) implements this port over the workspaces use cases.
type WorkspaceCatalog interface {
	ListWorkspaces(ctx context.Context) ([]WorkspaceRef, error)
}

// WorkspaceRegistry is what the workspaces tool needs to register a folder: it resolves the repository of a folder and registers
// the root of one. The composition root (internal/app) implements it over the workspaces use cases.
type WorkspaceRegistry interface {
	// ResolveRoot returns the real path of the root of the git repository that holds the folder path. It fails when the folder is
	// missing, is not absolute, or lies in no repository. It changes nothing.
	ResolveRoot(ctx context.Context, path string) (string, error)
	// Register registers root, a repository root, as a workspace called name, with the defaults of the app. It never initializes a
	// folder: one that is not a ready repository fails.
	Register(ctx context.Context, root string, name string) (WorkspaceRef, error)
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

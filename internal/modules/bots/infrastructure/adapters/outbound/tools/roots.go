package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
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

// ErrBotDirectoryChanged reports that the bot's directory is not the folder the bot was saved with: it is missing, or its
// configured path now leads somewhere else. The bot's directory grants nothing until the bot is saved again.
var ErrBotDirectoryChanged error = errors.New("the bot's directory changed since the bot was saved; save the bot again to use it")

// ErrBotDirectoryMissing reports that the bot's directory does not exist any more. It is not a change of the directory: the
// folder is gone, and the bot grants nothing until the folder is back or the bot is saved with another one.
var ErrBotDirectoryMissing error = errors.New("the bot's directory is missing")

// NewBotRoots returns the guard's root lookup for bots: the root of an actor is the real path of the directory assigned to the
// bot with that id, read from the bot repository on every call. The directory is used only while its configured path still
// leads to the real path recorded when the bot was saved (see verifiedDirectory), so the file tools, the bash sandbox, the skill
// runs and the run prompt all refuse a directory that was replaced by a link, moved or deleted. dataDir is the real path of the app
// data folder: a directory that is, holds or lies inside it is refused at every use, including one saved before the folder rule.
func NewBotRoots(bots outbound.BotRepository, dataDir string) guard.RootLookup {
	return func(ctx context.Context, actor string) (string, error) {
		bot, err := bots.GetBot(ctx, actor)
		if err != nil {
			return "", fmt.Errorf("read bot %s: %w", actor, err)
		}
		return verifiedDirectory(ctx, bots, bot, dataDir)
	}
}

// verifiedDirectory returns the real path of the bot's directory when the configured path still leads to the recorded real path.
// A bot saved before the record existed has none: its first use records the real path it has now, and the directory is granted.
// Any other directory is ErrBotDirectoryChanged, and nothing is recorded for it. A directory that holds or lies inside the data
// folder is refused before the record is read or written.
func verifiedDirectory(ctx context.Context, bots outbound.BotRepository, bot models.Bot, dataDir string) (string, error) {
	current, err := filepath.EvalSymlinks(bot.Workdir())
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%w: %s does not exist; put the folder back or save the bot with a folder that exists: %w", ErrBotDirectoryMissing, bot.Workdir(), err)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %s cannot be found: %w", ErrBotDirectoryChanged, bot.Workdir(), err)
	}
	if err := models.CheckBotFolder(current, dataDir); err != nil {
		return "", fmt.Errorf("%w; change the bot's directory and save the bot again", err)
	}
	if recorded := bot.RealWorkdir(); recorded != "" {
		if current != recorded {
			return "", fmt.Errorf("%w: %s leads to %s, not to %s saved with the bot", ErrBotDirectoryChanged, bot.Workdir(), current, recorded)
		}
		return current, nil
	}
	stored, err := bots.RecordDirectory(ctx, bot.ID(), bot.Workdir(), current)
	if err != nil {
		return "", fmt.Errorf("record the directory of bot %s: %w", bot.ID(), err)
	}
	if !stored {
		return "", fmt.Errorf("%w: %s changed while it was recorded", ErrBotDirectoryChanged, bot.Workdir())
	}
	return current, nil
}

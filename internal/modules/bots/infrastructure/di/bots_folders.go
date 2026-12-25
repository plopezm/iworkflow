package di

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// botFolders judges the directory of a bot before the bot is saved: it must not be or contain the app data folder, nor lie
// inside it (see models.CheckBotFolder). The directory is judged by its real path, so a link cannot hide the data folder.
type botFolders struct {
	data string
}

// newBotFolders reads the data folder through its links, as the workspace policy does.
func newBotFolders(dataDir string) (botFolders, error) {
	data, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		return botFolders{}, fmt.Errorf("resolve the data folder: %w", err)
	}
	return botFolders{data: data}, nil
}

// Check implements application.BotFolders. A directory whose real path cannot be read is refused: it is not guessed at.
func (b botFolders) Check(_ context.Context, workdir string) error {
	real, err := realPath(workdir)
	if err != nil {
		return fmt.Errorf("%w: the bot's directory %s cannot be resolved: %w", berrors.ErrInvalidBot, workdir, err)
	}
	if err := models.CheckBotFolder(real, b.data); err != nil {
		return fmt.Errorf("check the bot's directory: %w", err)
	}
	return nil
}

// realPath returns the real path of path. A part that does not exist yet is judged by the real path of its nearest existing
// ancestor. A link that leads nowhere is an error, since its target is unknown.
func realPath(path string) (string, error) {
	rest := ""
	current := filepath.Clean(path)
	for {
		real, err := filepath.EvalSymlinks(current)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("resolve %s: %w", current, err)
		}
		if _, statErr := os.Lstat(current); statErr == nil {
			return "", fmt.Errorf("%s is a link that leads nowhere", current)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("resolve %s: %w", current, err)
		}
		rest = filepath.Join(filepath.Base(current), rest)
		current = parent
	}
}

package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// localSources reads the files and folders of the knowledge sources of the web screens. It is the reading of the knowledge
// tool (readFileSource, readFolderSource) with the same guard, roots, protections and limits, so a path the tool refuses the
// screen refuses too.
type localSources struct {
	reach KnowledgeReach
}

// NewLocalSources reads files and folders for the knowledge sources through reach. A path outside the bot's directory and its
// assigned workspaces is refused, never asked, and a protected file is never read.
func NewLocalSources(reach KnowledgeReach) application.LocalSources {
	return localSources{reach: reach}
}

// access is the file access of one bot, the one the knowledge tool uses.
func (s localSources) access(botID string) fileAccess {
	return fileAccess{actor: botID, guard: s.reach.Guard, roots: s.reach.Roots}
}

// Locate judges the path before anything is read: it must be allowed, not protected, and a regular file or a folder. It names
// the kind of the source and its real path.
func (s localSources) Locate(ctx context.Context, botID string, path string) (models.KnowledgeKind, string, error) {
	t, err := allowedRead(ctx, s.access(botID), path)
	if err != nil {
		return "", "", err
	}
	rel, err := filepath.Rel(t.root, t.real)
	if err != nil {
		return "", "", fmt.Errorf("relate %s to the bot's directory: %w", path, err)
	}
	if guard.SecretPath(rel) {
		return "", "", kinded(application.ErrSourceProtected, fmt.Errorf("%s is a protected file and is never ingested", path))
	}
	info, err := os.Stat(t.real)
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", path, err)
	}
	switch {
	case info.IsDir():
		return models.KnowledgeFolder, t.real, nil
	case info.Mode().IsRegular():
		return models.KnowledgeFile, t.real, nil
	}
	return "", "", kinded(application.ErrSourceNotFileOrFolder, fmt.Errorf("%s is neither a file nor a folder", path))
}

// Read returns the text of a located path, read as the knowledge tool reads it. Its notes say what was left out or cut.
func (s localSources) Read(ctx context.Context, botID string, kind models.KnowledgeKind, path string) (application.LocalSource, error) {
	access := s.access(botID)
	if kind == models.KnowledgeFile {
		source, err := readFileSource(ctx, access, path)
		if err != nil {
			return application.LocalSource{}, err
		}
		return application.LocalSource{Text: source.text, Notes: source.notes}, nil
	}
	source, err := readFolderSource(ctx, access, path)
	if err != nil {
		return application.LocalSource{}, err
	}
	return application.LocalSource{Items: source.items, Notes: source.notes}, nil
}

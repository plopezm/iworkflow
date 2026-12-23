// Package files stores the generated summaries as files in the data folder.
package files

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	sumerrors "iworkflow/internal/modules/summaries/domain/errors"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

const (
	extension = ".md"
	dirMode   = 0o700
	fileMode  = 0o600
)

// FileStore keeps the summaries in one folder, which is created on the first save.
type FileStore struct {
	dir string
}

var _ outbound.SummaryStore = (*FileStore)(nil)

// NewFileStore builds a store over the folder.
func NewFileStore(dir string) *FileStore {
	return &FileStore{dir: dir}
}

// Save writes the file, replacing one with the same name.
func (s *FileStore) Save(ctx context.Context, name string, content []byte) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("save summary: %w", err)
	}
	if err := validName(name); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, dirMode); err != nil {
		return fmt.Errorf("create the summaries folder: %w", err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, name), content, fileMode); err != nil {
		return fmt.Errorf("write summary: %w", err)
	}
	return nil
}

// List returns the summaries, newest first. A folder that does not exist yet holds none.
func (s *FileStore) List(ctx context.Context) ([]outbound.StoredSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list summaries: %w", err)
	}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the summaries folder: %w", err)
	}
	var found []outbound.StoredSummary
	for _, entry := range entries {
		if entry.IsDir() || validName(entry.Name()) != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("stat summary: %w", err)
		}
		found = append(found, outbound.StoredSummary{Name: entry.Name(), CreatedAt: info.ModTime(), Size: info.Size()})
	}
	sort.SliceStable(found, func(i int, j int) bool { return found[i].CreatedAt.After(found[j].CreatedAt) })
	return found, nil
}

// Read returns the content of a summary.
func (s *FileStore) Read(ctx context.Context, name string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read summary: %w", err)
	}
	if err := validName(name); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return nil, fmt.Errorf("read summary: %w", err)
	}
	return data, nil
}

// Delete removes a summary. A missing file yields an error that matches fs.ErrNotExist.
func (s *FileStore) Delete(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("delete summary: %w", err)
	}
	if err := validName(name); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(s.dir, name)); err != nil {
		return fmt.Errorf("delete summary: %w", err)
	}
	return nil
}

func validName(name string) error {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || !strings.HasSuffix(name, extension) || name == extension {
		return sumerrors.ErrInvalidName
	}
	return nil
}

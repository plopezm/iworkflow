package symbols

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
)

// indexFormat is the version of the index file. A file of another version is discarded and built again from git.
const indexFormat int = 1

// indexFileSuffix names the index file of a workspace: one binary file per workspace, `<key>.idx`.
const indexFileSuffix string = ".idx"

// diskIndex is the persisted form of a workspace index: the blobs, the base listing and the overlays. The stat cache and the
// refresh counts are memory only.
type diskIndex struct {
	Format   int
	Key      string
	Main     string
	Blobs    map[string]blobFacts
	Base     map[string]string
	Overlays map[string]map[string]string
}

// indexFilePath is the file of the workspace key inside dir.
func indexFilePath(dir string, key string) string {
	return filepath.Join(dir, key+indexFileSuffix)
}

// loadIndex reads the index of key from dir. A missing file gives an empty index. A file that cannot be decoded, has
// another format or belongs to another key is discarded and gives an empty index, so it is built again from git.
// An empty dir keeps the index in memory only.
func loadIndex(dir string, key string) *workspaceIndex {
	if dir == "" {
		return newWorkspaceIndex(key)
	}
	path := indexFilePath(dir, key)
	//nolint:gosec // path is the index file of a workspace key inside the data folder; the key is a hex digest.
	data, err := os.ReadFile(path)
	if err != nil {
		return newWorkspaceIndex(key)
	}
	var disk diskIndex
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&disk); err != nil || disk.Format != indexFormat || disk.Key != key {
		_ = os.Remove(path) // the file is a cache: a bad one is replaced by a rebuild, and nothing else depends on it
		return newWorkspaceIndex(key)
	}
	index := newWorkspaceIndex(key)
	index.main = disk.Main
	if disk.Base != nil {
		index.base = disk.Base
	}
	for root, overlay := range disk.Overlays {
		index.overlays[root] = overlay
	}
	for id, facts := range disk.Blobs {
		index.blobs[id] = facts
	}
	return index
}

// saveIndex writes the index to dir as one file, through a temporary file that is then renamed over it, so a crash never
// leaves half of an index. It reads the index under its read lock, and the caller serializes it with the refreshes.
func saveIndex(dir string, index *workspaceIndex) error {
	if dir == "" {
		return nil
	}
	index.mu.RLock()
	disk := diskIndex{
		Format:   indexFormat,
		Key:      index.key,
		Main:     index.main,
		Blobs:    index.blobs,
		Base:     index.base,
		Overlays: index.overlays,
	}
	var buf bytes.Buffer
	err := gob.NewEncoder(&buf).Encode(disk)
	index.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("encode the symbol index: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create the symbol index folder: %w", err)
	}
	temp, err := os.CreateTemp(dir, index.key+"-*.tmp")
	if err != nil {
		return fmt.Errorf("create the symbol index file: %w", err)
	}
	tempName := temp.Name()
	if _, err := temp.Write(buf.Bytes()); err != nil {
		_ = temp.Close()
		_ = os.Remove(tempName)
		return fmt.Errorf("write the symbol index: %w", err)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return fmt.Errorf("close the symbol index: %w", err)
	}
	if err := os.Rename(tempName, indexFilePath(dir, index.key)); err != nil {
		_ = os.Remove(tempName)
		return fmt.Errorf("replace the symbol index: %w", err)
	}
	return nil
}

// removeIndexFile deletes the index file of key, if there is one.
func removeIndexFile(dir string, key string) error {
	if dir == "" {
		return nil
	}
	if err := os.Remove(indexFilePath(dir, key)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete the symbol index: %w", err)
	}
	return nil
}

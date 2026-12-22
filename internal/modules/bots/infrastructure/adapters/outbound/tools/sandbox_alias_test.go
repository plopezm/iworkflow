package tools

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAliasSandboxMount(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(t.TempDir(), "bot")
	existing := t.TempDir()

	assert.Equal(t, root, aliasMount(root, missing, missing))
	assert.Equal(t, filepath.Join(root, "a.txt"), aliasMount(root, missing, missing+"/a.txt"))
	assert.Equal(t, missing+"x/a", aliasMount(root, missing, missing+"x/a"))
	assert.Equal(t, existing, aliasMount(root, existing, existing), "a real host directory is not hidden")
	assert.Equal(t, existing+"/a.txt", aliasMount(root, existing, existing+"/a.txt"))
}

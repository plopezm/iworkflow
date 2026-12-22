package tools

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelativeToCutsTheBotDirectoryFromPaths(t *testing.T) {
	root := "/data/bots/b1"
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"file inside", "open /data/bots/b1/notes/a.txt: no such file", "open notes/a.txt: no such file"},
		{"the directory itself", "stat /data/bots/b1: not a directory", "stat .: not a directory"},
		{"directory then colon", "root /data/bots/b1: gone", "root .: gone"},
		{"a sibling is not cut", "open /data/bots/b1-old/a.txt: denied", "open /data/bots/b1-old/a.txt: denied"},
		{"outside path is kept", "open /etc/hosts: denied", "open /etc/hosts: denied"},
		{"two paths", "link /data/bots/b1/a to /data/bots/b1/b", "link a to b"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := relativeTo(root, errors.New(tc.in))

			assert.EqualError(t, got, tc.want)
		})
	}
}

func TestRelativeToKeepsTheErrorChainAndNil(t *testing.T) {
	require.NoError(t, relativeTo("/data/bots/b1", nil))
	original := &fs.PathError{Op: "open", Path: "/data/bots/b1/x", Err: fs.ErrNotExist}

	got := relativeTo("/data/bots/b1", original)

	require.ErrorIs(t, got, fs.ErrNotExist)
	var pathErr *fs.PathError
	require.ErrorAs(t, got, &pathErr)
	assert.EqualError(t, got, "open x: file does not exist")
}

func TestRelativeToLeavesAnErrorWithoutTheDirectoryAsItIs(t *testing.T) {
	original := errors.New("nothing to cut")

	assert.Same(t, original, relativeTo("/data/bots/b1", original))
}

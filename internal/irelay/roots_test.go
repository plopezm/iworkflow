package irelay

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// realDir returns a fresh temporary directory without symlinks in its path, as NewRoots stores them.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

// rootFixture is one allowed root holding dir/file.txt, plus a directory outside it that a symlink can target.
func rootFixture(t *testing.T) (root string, outside string, roots Roots) {
	t.Helper()
	root = realDir(t)
	outside = realDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "dir", "sub"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, "dir", "file.txt"), []byte("x"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("s"), 0o600))
	roots, err := NewRoots([]string{root})
	require.NoError(t, err)
	return root, outside, roots
}

func TestNewRootsValidatesEachDirectory(t *testing.T) {
	file := filepath.Join(realDir(t), "f")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))

	tests := []struct {
		name    string
		dirs    func(t *testing.T) []string
		wantErr string
	}{
		{name: "one directory", dirs: func(t *testing.T) []string { return []string{realDir(t)} }},
		{name: "several directories", dirs: func(t *testing.T) []string { return []string{realDir(t), realDir(t)} }},
		{name: "none", dirs: func(*testing.T) []string { return nil }, wantErr: "at least one"},
		{name: "empty string", dirs: func(*testing.T) []string { return []string{""} }, wantErr: "empty"},
		{name: "relative", dirs: func(*testing.T) []string { return []string{"rel"} }, wantErr: "absolute"},
		{name: "missing", dirs: func(t *testing.T) []string { return []string{filepath.Join(realDir(t), "gone")} }, wantErr: "does not exist"},
		{name: "file", dirs: func(*testing.T) []string { return []string{file} }, wantErr: "not a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewRoots(tt.dirs(t))
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestResolveRejectsMalformedPathsOnEveryOS(t *testing.T) {
	_, _, roots := rootFixture(t)

	// Each case is rejected before any file is touched, so the error is always ErrInvalidPath.
	tests := []struct {
		name string
		rel  string
	}{
		{name: "unix absolute", rel: "/etc/passwd"},
		{name: "windows absolute with forward slashes", rel: "C:/Windows/system.ini"},
		{name: "drive letter without slash", rel: "c:file.txt"},
		{name: "backslash separator", rel: `dir\file.txt`},
		{name: "backslash UNC", rel: `\\server\share\x`},
		{name: "backslash traversal", rel: `dir\..\..\etc`},
		{name: "parent segment", rel: "../etc"},
		{name: "parent in the middle", rel: "dir/../../etc"},
		{name: "trailing parent", rel: "dir/.."},
		{name: "parent only", rel: ".."},
		{name: "NUL byte", rel: "dir/file\x00.txt"},
		{name: "control character", rel: "dir/fi\x01le"},
		{name: "DEL character", rel: "dir/fi\x7fle"},
		{name: "alternate data stream", rel: "dir/file.txt:stream"},
		{name: "empty middle segment", rel: "dir//file.txt"},
		{name: "trailing slash", rel: "dir/"},
		{name: "leading slash double", rel: "//dir"},
		{name: "dot segment in the middle", rel: "dir/./file.txt"},
		{name: "windows reserved CON", rel: "CON"},
		{name: "windows reserved nul lowercase", rel: "dir/nul"},
		{name: "windows reserved with extension", rel: "dir/AUX.txt"},
		{name: "windows reserved COM1", rel: "COM1"},
		{name: "windows reserved lpt9 with extension", rel: "lpt9.log"},
		{name: "windows reserved COM superscript", rel: "COM¹"},
		{name: "trailing dot in name", rel: "dir/file."},
		{name: "trailing space in name", rel: "dir/file "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := roots.Resolve(tt.rel)

			require.Error(t, err)
			assert.True(t, errors.Is(err, ErrInvalidPath), "got %v", err)
			assert.Empty(t, got)
		})
	}
}

func TestResolveConfinesToTheRoot(t *testing.T) {
	root, _, roots := rootFixture(t)

	tests := []struct {
		name string
		rel  string
		want string
	}{
		{name: "root itself", rel: ".", want: root},
		{name: "empty path is the root", rel: "", want: root},
		{name: "existing file", rel: "dir/file.txt", want: filepath.Join(root, "dir", "file.txt")},
		{name: "existing directory", rel: "dir/sub", want: filepath.Join(root, "dir", "sub")},
		{name: "new file in existing directory", rel: "dir/new.txt", want: filepath.Join(root, "dir", "new.txt")},
		{name: "new file under new directories", rel: "new/deep/file.txt", want: filepath.Join(root, "new", "deep", "file.txt")},
		{name: "name with dots that is not a segment", rel: "dir/..hidden", want: filepath.Join(root, "dir", "..hidden")},
		{name: "unicode name", rel: "dir/ñandú.md", want: filepath.Join(root, "dir", "ñandú.md")},
		{name: "name that starts with a reserved word", rel: "dir/console.txt", want: filepath.Join(root, "dir", "console.txt")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := roots.Resolve(tt.rel)

			require.NoError(t, err)
			assert.Equal(t, filepath.FromSlash(tt.want), got)
		})
	}
}

func TestResolveRejectsSymlinksThatEscapeTheRoot(t *testing.T) {
	root, outside, roots := rootFixture(t)
	symlink := func(t *testing.T, target string, link string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	symlink(t, outside, "escape-dir")
	symlink(t, filepath.Join(outside, "secret.txt"), "escape-file")
	symlink(t, filepath.Join(outside, "missing.txt"), "escape-dangling")
	symlink(t, filepath.Join(root, "dir"), "inside-dir")

	tests := []struct {
		name string
		rel  string
		want error
	}{
		{name: "existing file through escaping directory", rel: "escape-dir/secret.txt", want: ErrOutsideRoots},
		{name: "new file through escaping directory", rel: "escape-dir/new.txt", want: ErrOutsideRoots},
		{name: "escaping file symlink", rel: "escape-file", want: ErrOutsideRoots},
		{name: "dangling symlink pointing outside", rel: "escape-dangling", want: ErrOutsideRoots},
		{name: "dangling symlink pointing outside, as parent", rel: "escape-dangling/x", want: ErrOutsideRoots},
		{name: "symlink to a directory inside the root is allowed", rel: "inside-dir/file.txt", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := roots.Resolve(tt.rel)

			if tt.want == nil {
				require.NoError(t, err)
				assert.Equal(t, filepath.Join(root, "dir", "file.txt"), got)
				return
			}
			require.Error(t, err)
			assert.ErrorIs(t, err, tt.want)
			assert.Empty(t, got)
		})
	}
}

func TestResolveSelectsTheRootThatHoldsTheFile(t *testing.T) {
	first, second := realDir(t), realDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(second, "only-here.txt"), []byte("x"), 0o600))
	roots, err := NewRoots([]string{first, second})
	require.NoError(t, err)

	got, err := roots.Resolve("only-here.txt")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(second, "only-here.txt"), got)

	created, err := roots.Resolve("brand-new.txt")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(first, "brand-new.txt"), created, "a path that exists nowhere goes under the first root")
}

func TestResolveUsesTheRealPathOfARootGivenThroughASymlink(t *testing.T) {
	real := realDir(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	roots, err := NewRoots([]string{link})
	require.NoError(t, err)

	got, err := roots.Resolve("a.txt")

	require.NoError(t, err)
	assert.Equal(t, filepath.Join(real, "a.txt"), got)
}

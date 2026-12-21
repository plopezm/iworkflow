package guard_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"iworkflow/internal/core/guard"

	"github.com/stretchr/testify/require"
)

// realDir returns dir with every symbolic link resolved, so expectations match what the guard returns.
func realDir(t *testing.T, dir string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return resolved
}

func mkdirs(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		require.NoError(t, os.MkdirAll(p, 0o755))
	}
}

func writeFile(t *testing.T, p string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte("x"), 0o600))
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	require.NoError(t, os.Symlink(target, link))
}

// confineCase builds a layout under base and returns the root and the path to confine.
// want is the expected real location relative to base; empty when the path must be refused.
type confineCase struct {
	name             string
	setup            func(t *testing.T, base string) (root, path string)
	want             string
	wantErr          error
	wantOpaqueErrAny bool
}

func TestConfine(t *testing.T) {
	cases := []confineCase{
		{
			name: "relative file inside root",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(data, "a.txt"))
				return data, "a.txt"
			},
			want: "data/a.txt",
		},
		{
			name: "dot segments and repeated slashes",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, filepath.Join(data, "a", "b"))
				return data, "./a//b/./c.txt"
			},
			want: "data/a/b/c.txt",
		},
		{
			name: "dot-dot that stays inside",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, filepath.Join(data, "a"))
				return data, "a/../a.txt"
			},
			want: "data/a.txt",
		},
		{
			name: "root itself",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, data)
				return data, "."
			},
			want: "data",
		},
		{
			name: "absolute path inside root",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(data, "f.txt"))
				return data, filepath.Join(data, "f.txt")
			},
			want: "data/f.txt",
		},
		{
			name: "relative dot-dot escapes root",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, data)
				return data, "../x.txt"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "absolute path elsewhere",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(base, "other", "x.txt"))
				mkdirs(t, data)
				return data, filepath.Join(base, "other", "x.txt")
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "dot-dot climbs out through existing directories",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, filepath.Join(data, "a"), filepath.Join(base, "other"))
				return data, "a/../../other/x"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "symlink to a file outside",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(base, "secret.txt"))
				symlink(t, filepath.Join(base, "secret.txt"), filepath.Join(data, "link"))
				return data, "link"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "symlink to a directory outside, file below it",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, filepath.Join(base, "out"))
				writeFile(t, filepath.Join(base, "out", "x.txt"))
				symlink(t, filepath.Join(base, "out"), filepath.Join(data, "link"))
				return data, "link/x.txt"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "symlink then dot-dot resolves physically, not lexically",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, filepath.Join(base, "out", "sub"))
				symlink(t, filepath.Join(base, "out", "sub"), filepath.Join(data, "link"))
				return data, "link/../x.txt"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "dangling symlink whose target is outside",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, filepath.Join(base, "out"))
				symlink(t, filepath.Join(base, "out", "new.txt"), filepath.Join(data, "link"))
				return data, "link"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "dangling symlink into a missing directory outside",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				symlink(t, filepath.Join(base, "nope", "new.txt"), filepath.Join(data, "link"))
				return data, "link"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "symlink chain that ends outside",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(base, "secret.txt"))
				symlink(t, filepath.Join(data, "c2"), filepath.Join(data, "c1"))
				symlink(t, filepath.Join(base, "secret.txt"), filepath.Join(data, "c2"))
				return data, "c1"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "symlink inside root to a file inside root",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(data, "real.txt"))
				symlink(t, "real.txt", filepath.Join(data, "link"))
				return data, "link"
			},
			want: "data/real.txt",
		},
		{
			name: "dangling symlink inside root",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, data)
				symlink(t, filepath.Join(data, "future.txt"), filepath.Join(data, "link"))
				return data, "link"
			},
			want: "data/future.txt",
		},
		{
			name: "directory symlink inside root",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(data, "d", "x.txt"))
				symlink(t, "d", filepath.Join(data, "l"))
				return data, "l/x.txt"
			},
			want: "data/d/x.txt",
		},
		{
			name: "root is a symbolic link",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(data, "a.txt"))
				symlink(t, data, filepath.Join(base, "rootlink"))
				return filepath.Join(base, "rootlink"), "a.txt"
			},
			want: "data/a.txt",
		},
		{
			name: "prefix sibling shares the root name",
			setup: func(t *testing.T, base string) (string, string) {
				bot1 := filepath.Join(base, "data", "bot1")
				writeFile(t, filepath.Join(base, "data", "bot10", "x.txt"))
				mkdirs(t, bot1)
				return bot1, filepath.Join(base, "data", "bot10", "x.txt")
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "dot-dot in the missing tail escapes",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, data)
				return data, "missing/../../x.txt"
			},
			wantErr: guard.ErrOutsideRoot,
		},
		{
			name: "dot-dot in the missing tail that stays inside",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, data)
				return data, "missing/../a.txt"
			},
			want: "data/a.txt",
		},
		{
			name: "missing tail under an existing directory inside root",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, filepath.Join(data, "a"))
				return data, "a/new.txt"
			},
			want: "data/a/new.txt",
		},
		{
			name: "symlink loop",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				symlink(t, filepath.Join(data, "l2"), filepath.Join(data, "l1"))
				symlink(t, filepath.Join(data, "l1"), filepath.Join(data, "l2"))
				return data, "l1"
			},
			wantErr: guard.ErrInvalidPath,
		},
		{
			name: "file used as a directory is not inside and not an escape",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				writeFile(t, filepath.Join(data, "a.txt"))
				return data, "a.txt/x"
			},
			wantOpaqueErrAny: true,
		},
		{
			name: "empty path",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, data)
				return data, ""
			},
			wantErr: guard.ErrInvalidPath,
		},
		{
			name: "NUL byte in path",
			setup: func(t *testing.T, base string) (string, string) {
				data := filepath.Join(base, "data")
				mkdirs(t, data)
				return data, "a\x00b"
			},
			wantErr: guard.ErrInvalidPath,
		},
		{
			name: "empty root",
			setup: func(t *testing.T, base string) (string, string) {
				return "", "a.txt"
			},
			wantErr: guard.ErrInvalidRoot,
		},
		{
			name: "filesystem root",
			setup: func(t *testing.T, base string) (string, string) {
				return "/", "etc"
			},
			wantErr: guard.ErrInvalidRoot,
		},
		{
			name: "relative root",
			setup: func(t *testing.T, base string) (string, string) {
				return "data", "a.txt"
			},
			wantErr: guard.ErrInvalidRoot,
		},
		{
			name: "NUL byte in root",
			setup: func(t *testing.T, base string) (string, string) {
				return filepath.Join(base, "data") + "\x00", "a.txt"
			},
			wantErr: guard.ErrInvalidRoot,
		},
		{
			name: "missing root",
			setup: func(t *testing.T, base string) (string, string) {
				return filepath.Join(base, "absent"), "a.txt"
			},
			wantErr: guard.ErrInvalidRoot,
		},
		{
			name: "root is a file",
			setup: func(t *testing.T, base string) (string, string) {
				writeFile(t, filepath.Join(base, "file"))
				return filepath.Join(base, "file"), "a.txt"
			},
			wantErr: guard.ErrInvalidRoot,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := realDir(t, t.TempDir())
			root, path := tc.setup(t, base)

			got, err := guard.Confine(root, path)

			switch {
			case tc.wantOpaqueErrAny:
				require.Error(t, err)
				require.False(t, errors.Is(err, guard.ErrOutsideRoot), "must not be reported as an escape")
				require.Empty(t, got)
			case tc.wantErr != nil:
				require.ErrorIs(t, err, tc.wantErr)
				if !errors.Is(tc.wantErr, guard.ErrOutsideRoot) {
					require.NotErrorIs(t, err, guard.ErrOutsideRoot, "invalid input must not be reported as an escape")
				}
				require.Empty(t, got)
			default:
				require.NoError(t, err)
				require.Equal(t, filepath.Join(base, tc.want), got)
			}
		})
	}
}

func TestConfineRejectsInvalidInputDistinctlyFromEscape(t *testing.T) {
	base := realDir(t, t.TempDir())
	data := filepath.Join(base, "data")
	mkdirs(t, data)

	_, err := guard.Confine(data, "a\x00b")
	require.ErrorIs(t, err, guard.ErrInvalidPath)
	require.NotErrorIs(t, err, guard.ErrOutsideRoot)

	_, err = guard.Confine("", "a.txt")
	require.ErrorIs(t, err, guard.ErrInvalidRoot)
	require.NotErrorIs(t, err, guard.ErrOutsideRoot)
}

func TestOpen(t *testing.T) {
	t.Run("creates and reads a file inside root", func(t *testing.T) {
		base := realDir(t, t.TempDir())
		root := filepath.Join(base, "data")
		mkdirs(t, root)

		file, err := guard.Open(root, "new.txt", os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		require.NoError(t, err)
		_, err = file.WriteString("hola")
		require.NoError(t, err)
		require.NoError(t, file.Close())

		content, err := os.ReadFile(filepath.Join(root, "new.txt"))
		require.NoError(t, err)
		require.Equal(t, "hola", string(content))
	})

	t.Run("writing through an outside symlink is refused and leaves the target untouched", func(t *testing.T) {
		base := realDir(t, t.TempDir())
		root := filepath.Join(base, "data")
		outside := filepath.Join(base, "secret.txt")
		writeFile(t, outside)
		symlink(t, outside, filepath.Join(root, "link.txt"))

		file, err := guard.Open(root, "link.txt", os.O_WRONLY|os.O_TRUNC, 0o600)
		require.ErrorIs(t, err, guard.ErrOutsideRoot)
		require.Nil(t, file)

		content, err := os.ReadFile(outside)
		require.NoError(t, err)
		require.Equal(t, "x", string(content))
	})

	t.Run("dot-dot in the missing tail is refused and nothing is created outside", func(t *testing.T) {
		base := realDir(t, t.TempDir())
		root := filepath.Join(base, "data")
		mkdirs(t, root)

		file, err := guard.Open(root, "missing/../../escaped.txt", os.O_CREATE|os.O_WRONLY, 0o600)
		require.ErrorIs(t, err, guard.ErrOutsideRoot)
		require.Nil(t, file)
		require.NoFileExists(t, filepath.Join(base, "escaped.txt"))
	})

	t.Run("a path outside root is never opened even if it exists", func(t *testing.T) {
		base := realDir(t, t.TempDir())
		root := filepath.Join(base, "data")
		mkdirs(t, root)
		outside := filepath.Join(base, "other.txt")
		writeFile(t, outside)

		file, err := guard.Open(root, outside, os.O_RDONLY, 0)
		require.ErrorIs(t, err, guard.ErrOutsideRoot)
		require.Nil(t, file)
	})
}

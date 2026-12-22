package bots_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
)

const secretText string = "TOP-SECRET"

// secretOutside creates a file outside the bot's directory and returns its path.
func secretOutside(t *testing.T, f toolFixture) string {
	t.Helper()
	path := filepath.Join(f.outside, "secret.txt")
	writeTestFile(t, path, secretText)
	return path
}

// relativeToOutside returns a relative path from the bot's directory to target.
func relativeToOutside(t *testing.T, f toolFixture, target string) string {
	t.Helper()
	rel, err := filepath.Rel(f.root, target)
	require.NoError(t, err)
	return rel
}

func TestReadReturnsNumberedLinesAndHonoursOffsetAndLimit(t *testing.T) {
	f := newToolFixture(t)
	writeTestFile(t, filepath.Join(f.root, "a.txt"), "one\ntwo\nthree\nfour\n")

	out, err := f.call("read", map[string]any{"path": "a.txt", "offset": 2, "limit": 2})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "2\ttwo\n3\tthree\n"), out)
	assert.NotContains(t, out, "one")
	assert.Contains(t, out, "offset=4", "a read that stops early says where to continue")
}

func TestReadCapsLinesAndSaysWhenTruncated(t *testing.T) {
	f := newToolFixture(t)
	var b strings.Builder
	for i := 1; i <= 2500; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	writeTestFile(t, filepath.Join(f.root, "long.txt"), b.String())

	out, err := f.call("read", map[string]any{"path": "long.txt"})
	require.NoError(t, err)
	assert.Contains(t, out, "2000\tline 2000\n")
	assert.NotContains(t, out, "2001\tline 2001")
	assert.Contains(t, out, "truncated")
	assert.Contains(t, out, "offset=2001")
}

func TestReadCapsBytesAndSaysWhenTruncated(t *testing.T) {
	f := newToolFixture(t)
	line := strings.Repeat("a", 10<<10) + "\n"
	writeTestFile(t, filepath.Join(f.root, "wide.txt"), strings.Repeat(line, 10))

	out, err := f.call("read", map[string]any{"path": "wide.txt"})
	require.NoError(t, err)
	assert.Contains(t, out, "truncated")
	assert.LessOrEqual(t, len(out), 64<<10+512, "the output stays near the 64 KiB cap")
}

func TestReadRefusesBinaryFiles(t *testing.T) {
	f := newToolFixture(t)
	writeTestFile(t, filepath.Join(f.root, "image.bin"), "PNG\x00\x01binary")

	_, err := f.call("read", map[string]any{"path": "image.bin"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "binary")
}

func TestReadRefusesADirectory(t *testing.T) {
	f := newToolFixture(t)
	require.NoError(t, os.Mkdir(filepath.Join(f.root, "sub"), 0o755))

	_, err := f.call("read", map[string]any{"path": "sub"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a regular file")
}

func TestReadBlocksTraversalAndSymlinkEscape(t *testing.T) {
	f := newToolFixture(t)
	secret := secretOutside(t, f)

	out, err := f.call("read", map[string]any{"path": relativeToOutside(t, f, secret)})
	require.Error(t, err)
	assert.NotContains(t, out, secretText)
	assert.Contains(t, err.Error(), "outside this bot's directory")

	require.NoError(t, os.Symlink(secret, filepath.Join(f.root, "link")))
	out, err = f.call("read", map[string]any{"path": "link"})
	require.Error(t, err)
	assert.NotContains(t, out, secretText)
	assert.NotContains(t, err.Error(), secretText)
}

func TestWriteCreatesFilesAndParentsInsideTheDirectory(t *testing.T) {
	f := newToolFixture(t)

	out, err := f.call("write", map[string]any{"path": "docs/new/a.md", "content": "hello"})
	require.NoError(t, err)
	assert.Contains(t, out, "wrote 5 bytes")
	got, err := os.ReadFile(filepath.Join(f.root, "docs", "new", "a.md"))
	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
}

func TestWriteRejectsOversizedContentAndKeepsTheOldFile(t *testing.T) {
	f := newToolFixture(t)
	writeTestFile(t, filepath.Join(f.root, "keep.txt"), "old")

	_, err := f.call("write", map[string]any{"path": "keep.txt", "content": strings.Repeat("x", 1<<20+1)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "1 MiB")
	got, readErr := os.ReadFile(filepath.Join(f.root, "keep.txt"))
	require.NoError(t, readErr)
	assert.Equal(t, "old", string(got))
	assert.Equal(t, []string{"keep.txt"}, entryNames(t, f.root), "no temporary file is left behind")
}

func TestWriteRequiresContent(t *testing.T) {
	f := newToolFixture(t)

	_, err := f.call("write", map[string]any{"path": "x.txt"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "content is required")
	assert.NoFileExists(t, filepath.Join(f.root, "x.txt"))
}

func TestWriteOutsideTheDirectoryAsksOnceAndTouchesNothing(t *testing.T) {
	f := newToolFixture(t)
	target := filepath.Join(f.outside, "x.txt")

	_, err := f.call("write", map[string]any{"path": target, "content": "x"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "outside this bot's directory")
	assert.Contains(t, err.Error(), string(f.pendingFor(guard.ActionWrite, target)), "the message names the pending request")
	assert.Contains(t, err.Error(), "do not retry")
	assert.Equal(t, 1, f.requestCount(), "one call creates exactly one pending request")
	assert.Equal(t, toolBotID, f.audit.Events()[0].Actor, "the bot id is the actor the guard audits")
	assert.Empty(t, entryNames(t, f.outside))
}

func TestWriteThroughASymlinkEscapeLeavesTheOutsideFileAlone(t *testing.T) {
	f := newToolFixture(t)
	secret := secretOutside(t, f)
	require.NoError(t, os.Symlink(secret, filepath.Join(f.root, "leak")))

	_, err := f.call("write", map[string]any{"path": "leak", "content": "evil"})
	require.Error(t, err)
	got, readErr := os.ReadFile(secret)
	require.NoError(t, readErr)
	assert.Equal(t, secretText, string(got))
}

func TestEditReplacesOneUniqueMatch(t *testing.T) {
	f := newToolFixture(t)
	writeTestFile(t, filepath.Join(f.root, "a.txt"), "hello world")

	out, err := f.call("edit", map[string]any{"path": "a.txt", "old": "world", "new": "there"})
	require.NoError(t, err)
	assert.Contains(t, out, "replaced 1")
	got, readErr := os.ReadFile(filepath.Join(f.root, "a.txt"))
	require.NoError(t, readErr)
	assert.Equal(t, "hello there", string(got))
}

func TestEditReplaceAllReportsTheCount(t *testing.T) {
	f := newToolFixture(t)
	writeTestFile(t, filepath.Join(f.root, "a.txt"), "x x x")

	out, err := f.call("edit", map[string]any{"path": "a.txt", "old": "x", "new": "y", "replace_all": true})
	require.NoError(t, err)
	assert.Contains(t, out, "replaced 3")
	got, readErr := os.ReadFile(filepath.Join(f.root, "a.txt"))
	require.NoError(t, readErr)
	assert.Equal(t, "y y y", string(got))
}

func TestEditFailuresLeaveTheFileByteIdentical(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"empty old", map[string]any{"old": "", "new": "z"}, "old"},
		{"not found", map[string]any{"old": "missing", "new": "z"}, "not found"},
		{"ambiguous", map[string]any{"old": "a", "new": "z"}, "matches 2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newToolFixture(t)
			path := filepath.Join(f.root, "a.txt")
			original := []byte("a b a\x20\xff")
			require.NoError(t, os.WriteFile(path, original, 0o644))
			args := map[string]any{"path": "a.txt"}
			for k, v := range tc.args {
				args[k] = v
			}

			_, err := f.call("edit", args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			got, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			assert.Equal(t, original, got, "a failed edit leaves the file byte-identical")
			assert.Equal(t, []string{"a.txt"}, entryNames(t, f.root), "no temporary file is left behind")
		})
	}
}

func TestEditThroughASymlinkEscapeLeavesTheOutsideFileAlone(t *testing.T) {
	f := newToolFixture(t)
	secret := secretOutside(t, f)
	require.NoError(t, os.Symlink(secret, filepath.Join(f.root, "leak")))

	_, err := f.call("edit", map[string]any{"path": "leak", "old": secretText, "new": "pwned"})
	require.Error(t, err)
	got, readErr := os.ReadFile(secret)
	require.NoError(t, readErr)
	assert.Equal(t, secretText, string(got))
}

func TestGrantedOutsidePathWorksOnlyForTheGrantedFile(t *testing.T) {
	f := newToolFixture(t)
	granted := filepath.Join(f.outside, "granted.txt")
	sibling := filepath.Join(f.outside, "sibling.txt")
	writeTestFile(t, granted, "granted")
	writeTestFile(t, sibling, "sibling")

	_, err := f.call("read", map[string]any{"path": granted})
	require.Error(t, err)
	f.allow(guard.ActionRead, granted, guard.DecisionAllowAlways)

	out, err := f.call("read", map[string]any{"path": granted})
	require.NoError(t, err)
	assert.Contains(t, out, "granted")

	out, err = f.call("read", map[string]any{"path": sibling})
	require.Error(t, err)
	assert.Empty(t, out, "the sibling's content is never returned")
	assert.Contains(t, err.Error(), "pending request", "the sibling needs its own grant")
}

func TestOneTimeGrantIsSpentByTheRead(t *testing.T) {
	f := newToolFixture(t)
	granted := filepath.Join(f.outside, "once.txt")
	writeTestFile(t, granted, "once")

	_, err := f.call("read", map[string]any{"path": granted})
	require.Error(t, err)
	f.allow(guard.ActionRead, granted, guard.DecisionAllowOnce)

	out, err := f.call("read", map[string]any{"path": granted})
	require.NoError(t, err)
	assert.Contains(t, out, "once")

	_, err = f.call("read", map[string]any{"path": granted})
	require.Error(t, err, "a one-time grant does not cover a second read")
}

func TestGrantedOutsideWriteReplacesOnlyTheGrantedFile(t *testing.T) {
	f := newToolFixture(t)
	granted := filepath.Join(f.outside, "granted.txt")
	sibling := filepath.Join(f.outside, "sibling.txt")
	writeTestFile(t, granted, "old")
	writeTestFile(t, sibling, "keep")

	_, err := f.call("edit", map[string]any{"path": granted, "old": "old", "new": "new"})
	require.Error(t, err)
	f.allow(guard.ActionEdit, granted, guard.DecisionAllowAlways)

	_, err = f.call("edit", map[string]any{"path": granted, "old": "old", "new": "new"})
	require.NoError(t, err)
	got, readErr := os.ReadFile(granted)
	require.NoError(t, readErr)
	assert.Equal(t, "new", string(got))
	got, readErr = os.ReadFile(sibling)
	require.NoError(t, readErr)
	assert.Equal(t, "keep", string(got))
}

func TestToolSchemasAreJSONSchemaObjects(t *testing.T) {
	f := newToolFixture(t, passThroughSandbox{})
	for _, name := range []string{"read", "write", "edit", "bash"} {
		tool := f.tool(name)
		var schema map[string]any
		require.NoError(t, json.Unmarshal(tool.Schema(), &schema), name)
		assert.Equal(t, "object", schema["type"], name)
		_, hasProperties := schema["properties"].(map[string]any)
		assert.True(t, hasProperties, name)
		_, hasRequired := schema["required"].([]any)
		assert.True(t, hasRequired, name)
		assert.NotEmpty(t, tool.Description(), name)
	}
}

func TestRegistryOffersToolsOnlyWhenTheirToolsetIsEnabled(t *testing.T) {
	f := newToolFixture(t)
	names := func(bot models.Bot) []string {
		var out []string
		for _, tool := range f.registry.For(context.Background(), bot) {
			out = append(out, tool.Name())
		}
		return out
	}
	none := newToolBot(t, f.root)
	fsOnly := newToolBot(t, f.root, models.ToolFS)
	bashOnly := newToolBot(t, f.root, models.ToolBash)

	assert.Empty(t, names(none))
	assert.ElementsMatch(t, []string{"read", "write", "edit"}, names(fsOnly))
	assert.ElementsMatch(t, []string{"bash"}, names(bashOnly))
}

func TestConcurrentEditsOfOneFileDoNotLoseUpdates(t *testing.T) {
	f := newToolFixture(t)
	const edits = 16
	var original, want strings.Builder
	for i := range edits {
		fmt.Fprintf(&original, "x%02d\n", i)
		fmt.Fprintf(&want, "y%02d\n", i)
	}
	path := filepath.Join(f.root, "shared.txt")
	writeTestFile(t, path, original.String())

	var wg sync.WaitGroup
	for i := range edits {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.call("edit", map[string]any{
				"path": path, "old": fmt.Sprintf("x%02d", i), "new": fmt.Sprintf("y%02d", i),
			})
			assert.NoError(t, err)
		}()
	}
	wg.Wait()

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, want.String(), string(data), "every edit lands")
}

func TestPathDenialDoesNotRevealTheBotDirectory(t *testing.T) {
	f := newToolFixture(t)
	secret := secretOutside(t, f)

	_, err := f.call("read", map[string]any{"path": secret})

	require.Error(t, err)
	assert.NotContains(t, err.Error(), f.root)
}

func TestToolErrorsShowPathsRelativeToTheBotDirectory(t *testing.T) {
	f := newToolFixture(t)
	writeTestFile(t, filepath.Join(f.root, "blocker"), "a file, not a directory")
	cases := []struct {
		name string
		tool string
		args map[string]any
	}{
		{"read of a missing file", "read", map[string]any{"path": "notes/missing.txt"}},
		{"read by absolute path", "read", map[string]any{"path": filepath.Join(f.root, "notes", "missing.txt")}},
		{"write under a file", "write", map[string]any{"path": filepath.Join(f.root, "blocker", "x.txt"), "content": "x"}},
		{"edit of a missing file", "edit", map[string]any{"path": filepath.Join(f.root, "missing.txt"), "old": "a", "new": "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.call(tc.tool, tc.args)

			require.Error(t, err)
			assert.NotContains(t, err.Error(), f.root, "the model does not need the host path of the bot directory")
		})
	}
}

func TestToolErrorKeepsTheRelativeFileName(t *testing.T) {
	f := newToolFixture(t)

	_, err := f.call("read", map[string]any{"path": filepath.Join(f.root, "notes", "missing.txt")})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "notes/missing.txt")
}

func TestFileToolsAcceptTheSandboxPathOfTheBotDirectory(t *testing.T) {
	f := newToolFixture(t)
	writeTestFile(t, filepath.Join(f.root, "notes.txt"), "from the bot directory")

	out, err := f.call("read", map[string]any{"path": guard.SandboxRoot + "/notes.txt"})

	require.NoError(t, err, "the sandbox spelling is not a path outside the directory")
	assert.Contains(t, out, "from the bot directory")
	assert.Zero(t, f.requestCount(), "no permission was asked for a path inside the directory")

	_, err = f.call("write", map[string]any{"path": guard.SandboxRoot + "/new.txt", "content": "x"})
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(f.root, "new.txt"))
}

func TestSandboxPathAliasStillGoesThroughTheGuard(t *testing.T) {
	f := newToolFixture(t)
	secret := secretOutside(t, f)

	_, err := f.call("read", map[string]any{"path": guard.SandboxRoot + "/" + relativeToOutside(t, f, secret)})

	require.Error(t, err, "a path that climbs out of the directory is still outside it")
	assert.NotContains(t, err.Error(), secretText)
}

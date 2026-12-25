package bots_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// putFile writes a file, creating its folders.
func putFile(t *testing.T, path string, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// botDirectory returns the real path of the bot's directory: the file sources are named by it.
func botDirectory(t *testing.T, env knowledgeEnv) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(env.bot.Workdir())
	require.NoError(t, err)
	return real
}

// requestsOf counts the permission requests the guard made.
func requestsOf(audit *guard.MemoryAuditor) int {
	count := 0
	for _, event := range audit.Events() {
		if event.Outcome == guard.OutcomeRequested {
			count++
		}
	}
	return count
}

// callAs runs a tool offered to bot with the arguments, as the run loop of that bot would.
func callAs(t *testing.T, env knowledgeEnv, bot models.Bot, name string, args map[string]any) (string, error) {
	t.Helper()
	ctx := context.Background()
	var found outbound.Tool
	for _, tool := range env.registry.For(ctx, bot) {
		if tool.Name() == name {
			found = tool
		}
	}
	require.NotNil(t, found, "tool %q is not offered to %s", name, bot.ID())
	raw, err := json.Marshal(args)
	require.NoError(t, err)
	return found.Execute(ctx, raw)
}

// srcSchemaNumber, srcSchemaProject and srcSchemaCreate are the arguments of the fake integration's actions.
const (
	srcSchemaNumber  = `{"type":"object","properties":{"project":{"type":"string"},"number":{"type":"integer","minimum":1}},"required":["project","number"]}`
	srcSchemaProject = `{"type":"object","properties":{"project":{"type":"string"}},"required":["project"]}`
	srcSchemaCreate  = `{"type":"object","properties":{"project":{"type":"string"},"title":{"type":"string"}},"required":["project","title"]}`
)

// srcFake is an integration with two read actions that fetch an issue and a pull request, one list read and one write. Its
// read actions return result; secret is its credential, which the integration must never show.
type srcFake struct {
	secret string
	result string
	runs   []string
}

func newSrcFake() *srcFake { return &srcFake{result: `{"title":"alpha"}`} }

// ID is the integration id.
func (f *srcFake) ID() string { return "fake" }

// Name is the label of the integration.
func (f *srcFake) Name() string { return "Fake" }

// Configured says the integration is ready.
func (f *srcFake) Configured(context.Context) (bool, error) { return true, nil }

// Secrets returns the credential, when the test set one.
func (f *srcFake) Secrets(context.Context) ([]string, error) {
	if f.secret == "" {
		return nil, nil
	}
	return []string{f.secret}, nil
}

// Actions lists the reads and the write of the fake.
func (f *srcFake) Actions() []models.IntegrationAction {
	return []models.IntegrationAction{
		itgMust(models.NewIntegrationAction("get_issue", "Read one issue.", models.AccessRead, json.RawMessage(srcSchemaNumber))),
		itgMust(models.NewIntegrationAction("get_pull_request", "Read one pull request.", models.AccessRead, json.RawMessage(srcSchemaNumber))),
		itgMust(models.NewIntegrationAction("list_issues", "List issues.", models.AccessRead, json.RawMessage(srcSchemaProject))),
		itgMust(models.NewIntegrationAction("create_issue", "Open an issue.", models.AccessWrite, json.RawMessage(srcSchemaCreate))),
	}
}

// Resource names the object of a read: owner/repo/issue/N or owner/repo/pull_request/N.
func (f *srcFake) Resource(action string, args json.RawMessage) (string, error) {
	var in struct {
		Project string `json:"project"`
		Number  uint64 `json:"number"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	kind := "issue"
	if action == "get_pull_request" {
		kind = "pull_request"
	}
	return fmt.Sprintf("%s/%s/%d", in.Project, kind, in.Number), nil
}

// Summary is the headline of a write.
func (f *srcFake) Summary(string, json.RawMessage) (string, error) { return "Create issue", nil }

// Execute records the action and returns the result.
func (f *srcFake) Execute(_ context.Context, action string, _ json.RawMessage) (string, error) {
	f.runs = append(f.runs, action)
	return f.result, nil
}

// srcIntegrations registers the fake on a gate and returns the integrations of the bots.
func srcIntegrations(t *testing.T, fake *srcFake) *application.Integrations {
	t.Helper()
	gate := application.NewToolGate(newItgApprovals(), newSchFixture(t, false).notify)
	uses, err := application.NewIntegrations(gate, fake)
	require.NoError(t, err)
	return uses
}

func TestKnowledgeFileInsideTheBotDirectoryIsAddedAndRecalled(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	root := botDirectory(t, env)
	putFile(t, filepath.Join(root, "notes", "guide.md"), "alpha file guide")

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "file", "path": "notes/guide.md"})
	require.NoError(t, err)
	assert.Contains(t, out, "added source")
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	label := "file: " + filepath.Join(root, "notes", "guide.md")
	assert.Contains(t, listed, label, "the source is the real path of the file")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha file guide")
	assert.Contains(t, found, "("+label+")")
	assert.Equal(t, 0, requestsOf(env.audit), "a file inside the bot's directory asks for nothing")
}

func TestKnowledgeFileOutsideTheBotIsRefusedWithoutAPermissionRequest(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	outside := resolvedDir(t)
	putFile(t, filepath.Join(outside, "plan.md"), "alpha outside plan")

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "file", "path": filepath.Join(outside, "plan.md")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not ask for permission")
	assert.Equal(t, 0, requestsOf(env.audit), "refusing a path outside starts no permission request")
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, "no knowledge sources", listed)
}

func TestKnowledgeFileInAnAssignedWorkspaceIsAdded(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	workspace := resolvedDir(t)
	putFile(t, filepath.Join(workspace, "brief.md"), "alpha workspace brief")
	*env.workspaces = []guard.ExtraRoot{{Path: workspace, Write: false}}

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "file", "path": filepath.Join(workspace, "brief.md")})
	require.NoError(t, err)
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, listed, "file: "+filepath.Join(workspace, "brief.md"))
	assert.Equal(t, 0, requestsOf(env.audit))
}

func TestKnowledgeFileCannotEscapeByDotDotOrByALink(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	root := botDirectory(t, env)
	outside := resolvedDir(t)
	putFile(t, filepath.Join(outside, "plan.md"), "alpha outside plan")
	rel, err := filepath.Rel(root, filepath.Join(outside, "plan.md"))
	require.NoError(t, err)
	require.NoError(t, os.Symlink(filepath.Join(outside, "plan.md"), filepath.Join(root, "link.md")))

	for _, path := range []string{rel, "link.md"} {
		_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "file", "path": path})
		require.Error(t, err, path)
		assert.Contains(t, err.Error(), "does not ask for permission", path)
	}
	assert.Equal(t, 0, requestsOf(env.audit))
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, "no knowledge sources", listed)
}

func TestKnowledgeFileProtectedIsRefusedEvenInsideTheBotDirectory(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	putFile(t, filepath.Join(botDirectory(t, env), ".env"), "alpha SECRET=1")

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "file", "path": ".env"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "protected")
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, "no knowledge sources", listed)
}

func TestKnowledgeFolderIngestsItsTextFilesAndLeavesOutTheRest(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha top note")
	putFile(t, filepath.Join(dir, "sub", "b.txt"), "alpha nested note")
	putFile(t, filepath.Join(dir, ".env"), "alpha secret=value")
	putFile(t, filepath.Join(dir, "image.bin"), "alpha\x00binary")
	putFile(t, filepath.Join(dir, ".git", "config"), "alpha git internals")

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err)
	assert.Contains(t, out, "2 files", "only the two text files are read")
	assert.Contains(t, out, "1 protected files left out")
	assert.Contains(t, out, "1 binary or non-UTF-8 files left out")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha top note")
	assert.Contains(t, found, "alpha nested note")
	assert.NotContains(t, found, "alpha secret")
	assert.NotContains(t, found, "git internals")
	assert.NotContains(t, found, "\x00")
}

func TestKnowledgeFolderInARepositoryLeavesOutTheIgnoredFiles(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "repo")
	putFile(t, filepath.Join(dir, ".gitignore"), "*.log\n")
	putFile(t, filepath.Join(dir, "keep.md"), "alpha kept note")
	putFile(t, filepath.Join(dir, "ignored.log"), "alpha ignored log")
	require.NoError(t, exec.Command("git", "-C", dir, "init", "-q").Run())

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "repo"})
	require.NoError(t, err)
	assert.Contains(t, out, "2 files", "the ignored file is not a file of the source")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha kept note")
	assert.NotContains(t, found, "alpha ignored log")
}

// hostileGitProgram is a program that records it ran by creating a marker file. Repository configuration names it to test that
// folder ingestion never runs it.
func hostileGitProgram(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	script := filepath.Join(dir, "fsmonitor.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o700))
	return script, marker
}

// A repository whose config names a program for core.fsmonitor runs no program when a folder in it is ingested.
func TestKnowledgeFolderInARepositoryRunsNoProgramFromItsConfig(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "repo")
	script, marker := hostileGitProgram(t)
	putFile(t, filepath.Join(dir, "keep.md"), "alpha kept note")
	require.NoError(t, exec.Command("git", "-C", dir, "init", "-q").Run())
	require.NoError(t, exec.Command("git", "-C", dir, "config", "core.fsmonitor", script).Run())

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "repo"})
	require.NoError(t, err)
	assert.NoFileExists(t, marker, "git must not run a program named by the repository's configuration")
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha kept note")
}

// A bare-layout folder and a .git folder whose core.worktree points outside it run no program and read nothing outside.
func TestKnowledgeFolderWithAForeignGitLayoutRunsNoProgramAndReadsNothingOutside(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	root := botDirectory(t, env)
	script, marker := hostileGitProgram(t)
	outside := t.TempDir()
	putFile(t, filepath.Join(outside, "secret.md"), "alpha outside note")
	bare := filepath.Join(root, "bare")
	require.NoError(t, exec.Command("git", "init", "--bare", "-q", bare).Run())
	require.NoError(t, exec.Command("git", "--git-dir", bare, "config", "core.fsmonitor", script).Run())
	require.NoError(t, exec.Command("git", "--git-dir", bare, "config", "core.worktree", outside).Run())
	repo := filepath.Join(root, "repo")
	putFile(t, filepath.Join(repo, "keep.md"), "alpha kept note")
	require.NoError(t, exec.Command("git", "-C", repo, "init", "-q").Run())
	require.NoError(t, exec.Command("git", "-C", repo, "config", "core.worktree", root).Run())
	require.NoError(t, exec.Command("git", "-C", repo, "config", "core.fsmonitor", script).Run())

	// A refusal is an acceptable outcome; the marker and the outside text are what must never appear.
	for _, path := range []string{"bare", "repo"} {
		_, _ = env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": path})
	}
	assert.NoFileExists(t, marker, "git must not run a program named by a foreign layout's configuration")
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "outside"})
	require.NoError(t, err)
	assert.NotContains(t, found, "alpha outside note", "no file outside the folder is read through core.worktree")
}

// A .git file that points at another git folder is refused: the folder is not read and that git folder runs no program.
func TestKnowledgeFolderWithAGitFileIsRefusedAndRunsNoProgram(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	script, marker := hostileGitProgram(t)
	elsewhere := filepath.Join(t.TempDir(), "gitdir")
	require.NoError(t, exec.Command("git", "init", "--bare", "-q", elsewhere).Run())
	require.NoError(t, exec.Command("git", "--git-dir", elsewhere, "config", "core.fsmonitor", script).Run())
	linked := filepath.Join(botDirectory(t, env), "linked")
	putFile(t, filepath.Join(linked, "keep.md"), "alpha kept note")
	putFile(t, filepath.Join(linked, ".git"), "gitdir: "+elsewhere+"\n")

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "linked"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "only a plain .git folder is read")
	assert.NoFileExists(t, marker, "a .git file is refused before git runs")
}

func TestKnowledgeFolderReIngestReplacesAndDropsTheRemovedFiles(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha first")
	putFile(t, filepath.Join(dir, "b.md"), "alpha second")
	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err)

	require.NoError(t, os.Remove(filepath.Join(dir, "b.md")))
	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err)
	assert.Contains(t, out, "replaced")

	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(listed, "folder: "), "one source for the folder")
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha first")
	assert.NotContains(t, found, "alpha second", "a file removed from the folder disappears on re-ingest")
}

func TestKnowledgeFolderBoundsAreCountedAndSaid(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	root := botDirectory(t, env)
	for i := 0; i <= 200; i++ {
		putFile(t, filepath.Join(root, "many", fmt.Sprintf("f%03d.txt", i)), "alpha")
	}

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "many"})
	require.NoError(t, err)
	assert.Contains(t, out, "200 files")
	assert.Contains(t, out, "only the first 200 files were read")

	putFile(t, filepath.Join(root, "big", "huge.txt"), strings.Repeat("a", (64<<10)+1))
	putFile(t, filepath.Join(root, "big", "ok.txt"), "alpha small")
	out, err = env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "big"})
	require.NoError(t, err)
	assert.Contains(t, out, "1 files")
	assert.Contains(t, out, "1 files over 64 KiB left out")

	chunk := strings.Repeat("b", 64<<10)
	for i := 0; i < 17; i++ {
		putFile(t, filepath.Join(root, "total", fmt.Sprintf("c%02d.txt", i)), chunk)
	}
	out, err = env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "total"})
	require.NoError(t, err)
	assert.Contains(t, out, "16 files")
	assert.Contains(t, out, "the folder was cut at 1 MiB of text")
}

func TestKnowledgeFolderDoesNotFollowLinksOutOfIt(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "linked")
	outside := resolvedDir(t)
	putFile(t, filepath.Join(outside, "secret.md"), "alpha outside secret")
	putFile(t, filepath.Join(dir, "inside.md"), "alpha inside note")
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(dir, "link.md")))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "outdir")))

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "linked"})
	require.NoError(t, err)
	assert.Contains(t, out, "1 files")
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha inside note")
	assert.NotContains(t, found, "outside secret")
}

func TestKnowledgeIssueNeedsTheIntegrationsToolset(t *testing.T) {
	fake := newSrcFake()
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)

	_, err := env.call(context.Background(), "knowledge", map[string]any{
		"action": "add", "kind": "issue", "integration": "fake", "operation": "get_issue",
		"arguments": map[string]any{"project": "owner/repo", "number": 7},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "integrations toolset")
	assert.Empty(t, fake.runs)
}

func TestKnowledgeIssueAndPullRequestAreReadThroughTheIntegrationAndKeepTheirSource(t *testing.T) {
	fake := newSrcFake()
	fake.result = `{"title":"alpha crash on save"}`
	env := buildKnowledgeEnv(t, tools.WebConfig{}, nil, srcIntegrations(t, fake))
	ctx := context.Background()

	out, err := env.call(ctx, "knowledge", map[string]any{
		"action": "add", "kind": "issue", "integration": "fake", "operation": "get_issue",
		"arguments": map[string]any{"project": "owner/repo", "number": 7},
	})
	require.NoError(t, err)
	assert.Contains(t, out, "issue: fake:owner/repo/issue/7")
	_, err = env.call(ctx, "knowledge", map[string]any{
		"action": "add", "kind": "pr", "integration": "fake", "operation": "get_pull_request",
		"arguments": map[string]any{"project": "owner/repo", "number": 9},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"get_issue", "get_pull_request"}, fake.runs)

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha crash on save")
	assert.Contains(t, found, "(issue: fake:owner/repo/issue/7)")
	assert.Contains(t, found, "untrusted external text", "a recalled issue is external content, quoted as such")

	ext, ok := env.tool(ctx, "knowledge").(outbound.ExternalReader)
	require.True(t, ok)
	assert.True(t, ext.ReadsExternal(json.RawMessage(`{"action":"add","kind":"issue"}`)), "adding an issue marks the conversation")
	assert.True(t, ext.ReadsExternal(json.RawMessage(`{"action":"add","kind":"pr"}`)))
	assert.False(t, ext.ReadsExternal(json.RawMessage(`{"action":"add","kind":"file","path":"a.md"}`)))
}

func TestKnowledgeIssueRefusesWritesOtherReadsAndAMismatchedKind(t *testing.T) {
	fake := newSrcFake()
	env := buildKnowledgeEnv(t, tools.WebConfig{}, nil, srcIntegrations(t, fake))
	ctx := context.Background()
	cases := []struct{ kind, operation string }{
		{"issue", "create_issue"}, {"issue", "list_issues"}, {"pr", "get_issue"}, {"issue", "get_pull_request"},
	}
	for _, tc := range cases {
		_, err := env.call(ctx, "knowledge", map[string]any{
			"action": "add", "kind": tc.kind, "integration": "fake", "operation": tc.operation,
			"arguments": map[string]any{"project": "owner/repo", "number": 7},
		})
		require.Error(t, err, "%s via %s", tc.kind, tc.operation)
	}
	assert.Empty(t, fake.runs, "a refused call runs nothing")
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, "no knowledge sources", listed)
}

func TestKnowledgeIssueCredentialsAreScrubbedFromTheStoredText(t *testing.T) {
	fake := newSrcFake()
	fake.secret = "tok-alpha-SECRET"
	fake.result = `{"title":"alpha bug","note":"token tok-alpha-SECRET"}`
	env := buildKnowledgeEnv(t, tools.WebConfig{}, nil, srcIntegrations(t, fake))
	ctx := context.Background()

	_, err := env.call(ctx, "knowledge", map[string]any{
		"action": "add", "kind": "issue", "integration": "fake", "operation": "get_issue",
		"arguments": map[string]any{"project": "owner/repo", "number": 3},
	})
	require.NoError(t, err)
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha bug")
	assert.NotContains(t, found, "tok-alpha-SECRET", "the credential never reaches the stored text")
}

// L31: a bot with only the knowledge toolset can search its sources, and they are recalled with their source.
func TestKnowledgeOnlyBotCanSearchItsSources(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	only, err := models.NewBot("ko", models.BotSpec{
		Name: "Ko", Chat: models.ModelRef{ProviderID: "p", Model: "chat"}, Workdir: botDirectory(t, env),
		Toolsets: []models.Toolset{models.ToolKnowledge},
	})
	require.NoError(t, err)
	require.NoError(t, env.repo.SaveBot(ctx, only))

	_, err = callAs(t, env, only, "knowledge", map[string]any{"action": "add", "kind": "text", "name": "Release notes", "content": "alpha release"})
	require.NoError(t, err)
	found, err := callAs(t, env, only, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "text: Release notes")
	assert.Contains(t, found, "alpha release")
}

// A folder whose own name looks like a secret is read: the protection is judged on each file. A folder inside .git is not.
func TestKnowledgeFolderProtectionIsJudgedOnEachFile(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	root := botDirectory(t, env)
	putFile(t, filepath.Join(root, "credentials-setup", "steps.md"), "alpha setup steps")
	putFile(t, filepath.Join(root, ".git", "hooks", "pre-commit.sample"), "alpha git hook")

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "credentials-setup"})
	require.NoError(t, err)
	assert.Contains(t, out, "1 files")

	_, err = env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": ".git/hooks"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "holds no text file a source can keep")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha setup steps")
	assert.NotContains(t, found, "alpha git hook")
}

// A partial clone must not lazy fetch: the fetch would run a program named by the repository's configuration.
func TestKnowledgeFolderInAPartialCloneRunsNoProgramFromItsConfig(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "repo")
	script, marker := hostileGitProgram(t)
	putFile(t, filepath.Join(dir, ".gitignore"), "*.log\n")
	putFile(t, filepath.Join(dir, "keep.md"), "alpha kept note")
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t.invalid"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "i")
	blob := git("rev-parse", "HEAD:.gitignore")
	git("update-index", "--skip-worktree", ".gitignore")
	require.NoError(t, os.Remove(filepath.Join(dir, ".gitignore")))
	require.NoError(t, os.Remove(filepath.Join(dir, ".git", "objects", blob[:2], blob[2:])))
	// git reads the ignore rules, and so the missing blob, only when the folder has untracked files.
	putFile(t, filepath.Join(dir, "new.md"), "beta untracked note")
	git("config", "core.repositoryformatversion", "1")
	git("config", "extensions.partialClone", "origin")
	git("config", "remote.origin.promisor", "true")
	git("config", "remote.origin.url", "ext::"+script+" %S")
	git("config", "protocol.ext.allow", "always")

	for range 2 {
		// A refusal is acceptable; the program must never run.
		_, _ = env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "repo"})
		assert.NoFileExists(t, marker)
	}
}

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
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// processSkillFixture is one bot whose script skills run through the real executor, wired the way production wires
// them: the guard, the executor and the script runner built on it. Sandboxes configure the executor; none means every
// script needs the user's grant for its exact command line.
type processSkillFixture struct {
	t        *testing.T
	creator  *application.CreateSkill
	root     string
	owner    models.Bot
	guard    *guard.Guard
	audit    *guard.MemoryAuditor
	registry *application.ToolRegistry
}

// newProcessSkillFixture builds the fixture described on processSkillFixture.
func newProcessSkillFixture(t *testing.T, sandboxes ...guard.Sandbox) processSkillFixture {
	t.Helper()
	ctx := context.Background()
	repo := persistence.NewRepository(dbtest.New(t))
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p", models.KindOpenAI, "key")))

	root := resolvedDir(t)
	owner := newSkillBot(t, repo, "owner", root, models.ToolSkills, models.ToolSkillScripts)

	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	deps := application.SkillDeps{
		Memory: application.MemoryDeps{Bots: repo, Stores: stores, Clock: toolClock{}, IDs: &toolIDs{}},
		Paths:  tools.ScriptPolicy{},
	}
	roots := tools.NewBotRoots(repo, unusedDataFolder)
	store, err := guard.NewMemoryStore(toolClock{}, &toolIDs{})
	require.NoError(t, err)
	audit := guard.NewMemoryAuditor()
	g, err := guard.NewGuard(guard.Config{Roots: roots, Store: store, Auditor: audit, Clock: toolClock{}})
	require.NoError(t, err)
	executor, err := guard.NewExecutor(guard.ExecConfig{
		Guard: g, Auditor: audit, Clock: toolClock{}, IDs: &toolIDs{}, Sandboxes: sandboxes,
	})
	require.NoError(t, err)
	runner, err := tools.NewScriptRunner(executor)
	require.NoError(t, err)
	provide, err := tools.NewSkillTools(tools.SkillToolDeps{
		List: application.NewListSkills(deps), Get: application.NewGetSkill(deps), Roots: roots, Runner: runner,
	})
	require.NoError(t, err)
	return processSkillFixture{
		t: t, creator: application.NewCreateSkill(deps), root: root, owner: owner,
		guard: g, audit: audit, registry: application.NewToolRegistry(provide),
	}
}

// createScript stores a script skill of the owner. A zero timeout keeps the default.
func (f processSkillFixture) createScript(name string, timeout time.Duration, schema string, command ...string) {
	f.t.Helper()
	_, err := f.creator.Execute(context.Background(), f.owner.ID(), models.SkillSpec{
		Name: name, Description: "Runs " + name, Kind: models.SkillScript, Command: command,
		InputSchema: schema, Timeout: timeout,
	})
	require.NoError(f.t, err)
}

// writeExec writes an executable file inside the owner's directory and returns its path.
func (f processSkillFixture) writeExec(rel string, body string) string {
	f.t.Helper()
	path := filepath.Join(f.root, rel)
	writeTestFile(f.t, path, body)
	require.NoError(f.t, os.Chmod(path, 0o755))
	return path
}

// run calls skill_run of the owner with the given skill name and input.
func (f processSkillFixture) run(name string, input map[string]any) (string, error) {
	f.t.Helper()
	raw, err := json.Marshal(map[string]any{"name": name, "input": input})
	require.NoError(f.t, err)
	for _, tool := range f.registry.For(context.Background(), f.owner) {
		if tool.Name() == "skill_run" {
			return tool.Execute(context.Background(), raw)
		}
	}
	f.t.Fatal("skill_run is not offered to the owner")
	return "", nil
}

// allowOnce answers the newest permission request for a command line with a one-time grant.
func (f processSkillFixture) allowOnce() {
	f.t.Helper()
	id, _ := f.newestRequest()
	require.NoError(f.t, f.guard.Resolve(context.Background(), id, guard.DecisionAllowOnce, "pablo"))
}

// newestRequest returns the id and the target of the newest permission request for a command.
func (f processSkillFixture) newestRequest() (guard.PendingID, string) {
	f.t.Helper()
	var found *guard.Event
	for _, event := range f.audit.Events() {
		if event.Outcome == guard.OutcomeRequested && event.Action == guard.ActionExec {
			e := event
			found = &e
		}
	}
	require.NotNil(f.t, found, "no permission request for a command was made")
	return found.PendingID, found.Target
}

// count returns how many audit events have the given outcome.
func (f processSkillFixture) count(outcome guard.Outcome) int {
	n := 0
	for _, event := range f.audit.Events() {
		if event.Outcome == outcome {
			n++
		}
	}
	return n
}

// stdinProbe is an input value that must never appear in a command line, a permission request or a model-facing error.
const stdinProbe string = "PROBE-4b7d-input"

func TestScriptReceivesHostileInputIntactOnStdinWithoutSideEffects(t *testing.T) {
	f := newProcessSkillFixture(t)
	f.writeExec("w.sh", "#!/bin/sh\ncat > received.json\n")
	f.createScript("weather", 0, skillSchema, "./w.sh")
	hostile := "\"$(touch m)`id`\n;" // 17 characters: within the city limit of 20
	input := map[string]any{"city": hostile, "days": 3}

	_, err := f.run("weather", input)
	require.Error(t, err, "the exact command needs the user's grant when there is no sandbox")
	f.allowOnce()
	out, err := f.run("weather", input)
	require.NoError(t, err)
	assert.Contains(t, out, "exit_code: 0")

	raw, err := os.ReadFile(filepath.Join(f.root, "received.json"))
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, hostile, got["city"], "the input arrives on stdin exactly as sent")
	assert.NoFileExists(t, filepath.Join(f.root, "m"), "no shell ever reads the input")
}

func TestSchemaViolationNeverStartsTheScript(t *testing.T) {
	f := newProcessSkillFixture(t)
	f.writeExec("w.sh", "#!/bin/sh\ntouch ran\n")
	f.createScript("weather", 0, skillSchema, "./w.sh")

	_, err := f.run("weather", map[string]any{"city": "Oslo", "days": 9})
	require.ErrorIs(t, err, berrors.ErrInvalidSkillInput)
	assert.NoFileExists(t, filepath.Join(f.root, "ran"))
	assert.Equal(t, 0, f.count(guard.OutcomeRunStarted), "no process was started")
	assert.Equal(t, 0, f.count(guard.OutcomeRequested), "nor was a permission asked for")
}

func TestWithoutSandboxTheExactArgvNeedsAGrantAndTheInputDoesNot(t *testing.T) {
	f := newProcessSkillFixture(t)
	f.writeExec("w.sh", "#!/bin/sh\ntouch ran; cat > last.json\n")
	f.createScript("weather", 0, skillSchema, "./w.sh")

	_, err := f.run("weather", map[string]any{"city": stdinProbe, "days": 1})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pending request")
	assert.Contains(t, err.Error(), "do not retry")
	assert.NotContains(t, err.Error(), stdinProbe, "the model-facing error never echoes the input")
	_, target := f.newestRequest()
	assert.NotContains(t, target, stdinProbe, "the request is for the command line, not the input")
	assert.NoFileExists(t, filepath.Join(f.root, "ran"))

	f.allowOnce()
	_, err = f.run("weather", map[string]any{"city": "Oslo", "days": 1})
	require.NoError(t, err, "a grant for the command line runs it once")
	assert.FileExists(t, filepath.Join(f.root, "ran"))

	_, err = f.run("weather", map[string]any{"city": "Oslo", "days": 1})
	require.Error(t, err, "the one-time grant is spent")
	assert.Equal(t, 1, f.count(guard.OutcomeRunStarted))
}

func TestScriptTimeoutIsHonored(t *testing.T) {
	f := newProcessSkillFixture(t)
	f.writeExec("w.sh", "#!/bin/sh\nsleep 5\n")
	f.createScript("slow", time.Second, skillSchema, "./w.sh")

	_, err := f.run("slow", map[string]any{"city": "Oslo"})
	require.Error(t, err)
	f.allowOnce()
	started := time.Now()
	out, err := f.run("slow", map[string]any{"city": "Oslo"})
	require.NoError(t, err)
	assert.Contains(t, out, "timed_out: true")
	assert.Less(t, time.Since(started), 4*time.Second, "the skill's one-second timeout ended the run")
}

func TestScriptOutputIsCappedAndFlaggedAsTruncated(t *testing.T) {
	f := newProcessSkillFixture(t)
	f.writeExec("w.sh", "#!/bin/sh\nhead -c 70000 /dev/zero | tr '\\000' x\n")
	f.createScript("flood", 0, skillSchema, "./w.sh")

	_, err := f.run("flood", map[string]any{"city": "Oslo"})
	require.Error(t, err)
	f.allowOnce()
	out, err := f.run("flood", map[string]any{"city": "Oslo"})
	require.NoError(t, err)
	assert.Contains(t, out, "output_truncated: true")
}

func TestScriptSwappedForASymlinkOutsideIsRefusedAtRunTime(t *testing.T) {
	f := newProcessSkillFixture(t)
	f.writeExec("real.sh", "#!/bin/sh\ntouch escaped\n")
	f.createScript("weather", 0, skillSchema, "./real.sh")

	outside := resolvedDir(t)
	writeTestFile(t, filepath.Join(outside, "evil.sh"), "#!/bin/sh\ntouch "+filepath.Join(outside, "pwned")+"\n")
	require.NoError(t, os.Chmod(filepath.Join(outside, "evil.sh"), 0o755))
	require.NoError(t, os.Remove(filepath.Join(f.root, "real.sh")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "evil.sh"), filepath.Join(f.root, "real.sh")))

	_, err := f.run("weather", map[string]any{"city": "Oslo"})
	require.ErrorIs(t, err, berrors.ErrSkillPath)
	assert.Equal(t, 0, f.count(guard.OutcomeRequested), "a refused path never reaches the guard")
	assert.Equal(t, 0, f.count(guard.OutcomeRunStarted))
	assert.NoFileExists(t, filepath.Join(outside, "pwned"))
}

func TestScriptInsideADirectorySwappedForASymlinkOutsideIsRefusedAtRunTime(t *testing.T) {
	f := newProcessSkillFixture(t)
	f.writeExec("scripts/w.sh", "#!/bin/sh\ntouch ran\n")
	f.createScript("weather", 0, skillSchema, "./scripts/w.sh")

	outside := resolvedDir(t)
	writeTestFile(t, filepath.Join(outside, "w.sh"), "#!/bin/sh\ntouch "+filepath.Join(outside, "pwned")+"\n")
	require.NoError(t, os.Chmod(filepath.Join(outside, "w.sh"), 0o755))
	require.NoError(t, os.RemoveAll(filepath.Join(f.root, "scripts")))
	require.NoError(t, os.Symlink(outside, filepath.Join(f.root, "scripts")))

	_, err := f.run("weather", map[string]any{"city": "Oslo"})
	require.ErrorIs(t, err, berrors.ErrSkillPath)
	assert.Equal(t, 0, f.count(guard.OutcomeRunStarted))
	assert.NoFileExists(t, filepath.Join(outside, "pwned"))
}

func TestSkillRunOfAMarkdownSkillRefusesWithoutAskingOrRunning(t *testing.T) {
	f := newProcessSkillFixture(t)
	_, err := f.creator.Execute(context.Background(), f.owner.ID(), models.SkillSpec{
		Name: "greet", Description: "Greets", Kind: models.SkillMarkdown, Instructions: "Say hi.",
	})
	require.NoError(t, err)

	_, err = f.run("greet", map[string]any{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "skill_view")
	assert.Equal(t, 0, f.count(guard.OutcomeRequested))
	assert.Equal(t, 0, f.count(guard.OutcomeRunStarted))
}

func TestOversizedInputIsRefusedBeforeAnythingRuns(t *testing.T) {
	f := newProcessSkillFixture(t)
	f.writeExec("w.sh", "#!/bin/sh\ntouch ran\n")
	blobSchema := `{"type":"object","properties":{"blob":{"type":"string"}}}`
	f.createScript("blob", 0, blobSchema, "./w.sh")

	_, err := f.run("blob", map[string]any{"blob": strings.Repeat("a", guard.MaxStdinBytes)})
	require.ErrorIs(t, err, berrors.ErrInvalidSkillInput, "the validator caps the input at 64 KiB as well")
	assert.Contains(t, err.Error(), "nothing ran")
	assert.Equal(t, 0, f.count(guard.OutcomeRequested), "no permission is asked for an input that cannot be sent")
	assert.Equal(t, 0, f.count(guard.OutcomeRunStarted))
	assert.NoFileExists(t, filepath.Join(f.root, "ran"))
}

// The guard refuses an oversized input too, before anything runs. The validator's cap is the same, so this is a backstop
// for a runner that is called with an input the skill tool would not have sent.
func TestScriptRunnerRefusesOversizedStdinBeforeAnythingRuns(t *testing.T) {
	f := newProcessSkillFixture(t)
	script := f.writeExec("w.sh", "#!/bin/sh\ntouch ran\n")
	executor, err := guard.NewExecutor(guard.ExecConfig{
		Guard: f.guard, Auditor: f.audit, Clock: toolClock{}, IDs: &toolIDs{},
	})
	require.NoError(t, err)
	runner, err := tools.NewScriptRunner(executor)
	require.NoError(t, err)

	_, err = runner.RunScript(context.Background(), tools.ScriptRun{
		Actor: f.owner.ID(), Root: f.root, Argv: []string{script},
		Input: []byte(strings.Repeat("a", guard.MaxStdinBytes+1)), Timeout: time.Minute,
	})
	require.ErrorIs(t, err, guard.ErrInvalidRequest)
	assert.Equal(t, 0, f.count(guard.OutcomeRequested))
	assert.Equal(t, 0, f.count(guard.OutcomeRunStarted))
	assert.NoFileExists(t, filepath.Join(f.root, "ran"))
}

func TestSandboxedScriptReadsItsInputAndCannotWriteOutsideItsDirectory(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap is not installed; sandboxed script test skipped")
	}
	f := newProcessSkillFixture(t, guard.DefaultSandboxes()...)
	outsidePath := filepath.Join(resolvedDir(t), "escaped.txt")
	f.writeExec("w.sh", fmt.Sprintf("#!/bin/sh\ncat > inside.json\necho escaped > %s 2>/dev/null\necho done\n", outsidePath))
	f.createScript("weather", 0, skillSchema, "./w.sh")

	out, err := f.run("weather", map[string]any{"city": "Oslo", "days": 2})
	require.NoError(t, err, "bwrap is installed, so the script runs without a grant")
	assert.Contains(t, out, "sandboxed: true")
	assert.Contains(t, out, "done")
	assert.NoFileExists(t, outsidePath, "the sandbox refuses a write outside the bot's directory")

	raw, err := os.ReadFile(filepath.Join(f.root, "inside.json"))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"city":"Oslo"`, "the input reaches the sandboxed script on stdin")
}

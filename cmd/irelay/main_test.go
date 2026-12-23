package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const masterFingerprint string = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// clearEnv blanks every IRELAY_ variable for the test so the host environment cannot leak into the config.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"IRELAY_LISTEN", "IRELAY_DATA_DIR", "IRELAY_MASTER_FINGERPRINT", "IRELAY_ROOTS", "IRELAY_NAME"} {
		t.Setenv(name, "")
	}
}

func fakeEnv(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestParseConfigUsesEnvironmentAsFallback(t *testing.T) {
	roots := []string{filepath.Join("a", "root"), filepath.Join("b", "root")}
	env := fakeEnv(map[string]string{
		"IRELAY_LISTEN":             "127.0.0.1:1234",
		"IRELAY_DATA_DIR":           "data-dir",
		"IRELAY_MASTER_FINGERPRINT": masterFingerprint,
		"IRELAY_ROOTS":              strings.Join(roots, string(os.PathListSeparator)),
		"IRELAY_NAME":               "box",
	})

	cfg, showVersion, err := parseConfig(nil, env, io.Discard)

	require.NoError(t, err)
	assert.False(t, showVersion)
	assert.Equal(t, "127.0.0.1:1234", cfg.Listen)
	assert.Equal(t, "data-dir", cfg.DataDir)
	assert.Equal(t, masterFingerprint, cfg.MasterFingerprint)
	assert.Equal(t, roots, cfg.Roots)
	assert.Equal(t, "box", cfg.Name)
}

func TestParseConfigFlagsOverrideEnvironment(t *testing.T) {
	env := fakeEnv(map[string]string{
		"IRELAY_LISTEN": ":1111",
		"IRELAY_ROOTS":  filepath.Join("env", "root"),
	})
	args := []string{
		"--listen", "127.0.0.1:2222",
		"--root", filepath.Join("flag", "one"),
		"--root", filepath.Join("flag", "two"),
	}

	cfg, _, err := parseConfig(args, env, io.Discard)

	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:2222", cfg.Listen)
	assert.Equal(t, []string{filepath.Join("flag", "one"), filepath.Join("flag", "two")}, cfg.Roots)
}

func TestParseConfigDefaultsWithoutEnvironment(t *testing.T) {
	cfg, _, err := parseConfig(nil, fakeEnv(nil), io.Discard)

	require.NoError(t, err)
	assert.Equal(t, ":9443", cfg.Listen)
	assert.Empty(t, cfg.Roots)
}

func TestParseConfigReadsTheTransferLimitsFromEnvironmentAndFlags(t *testing.T) {
	env := fakeEnv(map[string]string{
		"IRELAY_MAX_BUNDLE_BYTES": "4096",
		"IRELAY_GIT_TIMEOUT":      "45s",
		"IRELAY_TRANSFER_TIMEOUT": "3m",
	})

	cfg, _, err := parseConfig(nil, env, io.Discard)
	require.NoError(t, err)
	assert.Equal(t, int64(4096), cfg.Limits.MaxBundleBytes)
	assert.Equal(t, 45*time.Second, cfg.Limits.GitTimeout)
	assert.Equal(t, 3*time.Minute, cfg.Limits.TransferTimeout)

	cfg, _, err = parseConfig([]string{"--max-bundle-bytes=512", "--git-timeout=5s"}, env, io.Discard)
	require.NoError(t, err)
	assert.Equal(t, int64(512), cfg.Limits.MaxBundleBytes, "the flag wins over the environment")
	assert.Equal(t, 5*time.Second, cfg.Limits.GitTimeout)
	assert.Equal(t, 3*time.Minute, cfg.Limits.TransferTimeout)
}

func TestParseConfigDefaultsTheBundleCapToTwoGiB(t *testing.T) {
	cfg, _, err := parseConfig(nil, fakeEnv(nil), io.Discard)

	require.NoError(t, err)
	assert.Equal(t, int64(2<<30), cfg.Limits.MaxBundleBytes)
}

func TestParseConfigRejectsALimitThatIsNotAValue(t *testing.T) {
	_, _, err := parseConfig(nil, fakeEnv(map[string]string{"IRELAY_MAX_BUNDLE_BYTES": "two gigabytes"}), io.Discard)

	require.ErrorContains(t, err, "IRELAY_MAX_BUNDLE_BYTES")
}

func TestParseConfigReportsVersionRequest(t *testing.T) {
	_, showVersion, err := parseConfig([]string{"--version"}, fakeEnv(nil), io.Discard)

	require.NoError(t, err)
	assert.True(t, showVersion)
}

func TestRunPrintsTheProtocolVersion(t *testing.T) {
	clearEnv(t)
	var stdout, stderr bytes.Buffer

	code := run(context.Background(), []string{"--version"}, &stdout, &stderr)

	assert.Equal(t, 0, code)
	assert.Contains(t, stdout.String(), "protocol version "+strconv.Itoa(relayproto.ProtocolVersion))
	assert.Empty(t, stderr.String())
}

func TestRunRejectsAnInvalidConfigWithExitCodeTwo(t *testing.T) {
	clearEnv(t)
	var stdout, stderr bytes.Buffer

	code := run(context.Background(), []string{"--data-dir", t.TempDir(), "--root", t.TempDir()}, &stdout, &stderr)

	assert.Equal(t, 2, code)
	assert.Contains(t, stderr.String(), "master fingerprint")
	assert.Empty(t, stdout.String())
}

func TestRunPrintsTheFingerprintBlockAndStopsWhenCancelled(t *testing.T) {
	clearEnv(t)
	dataDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer

	code := run(ctx, []string{
		"--listen", "127.0.0.1:0",
		"--data-dir", dataDir,
		"--root", t.TempDir(),
		"--master-fingerprint", masterFingerprint,
		"--name", "node-1",
	}, &stdout, &stderr)

	assert.Equal(t, 0, code, "stderr: %s", stderr.String())
	out := stdout.String()
	assert.Contains(t, out, "Paste this fingerprint in iworkflow > Settings > Relay nodes")
	assert.Contains(t, out, "Listen:")
	assert.Contains(t, out, "Fingerprint:")
	assert.Regexp(t, "[0-9a-f]{64}", out)
}

func TestRunPrintsUsageToTheInjectedStderrAndExitsZeroForHelp(t *testing.T) {
	for _, flagName := range []string{"--help", "-h"} {
		t.Run(flagName, func(t *testing.T) {
			clearEnv(t)
			var stdout, stderr bytes.Buffer

			code := run(context.Background(), []string{flagName}, &stdout, &stderr)

			assert.Equal(t, 0, code)
			assert.Contains(t, stderr.String(), "-listen")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestRunRejectsAnUnknownFlagWithUsageOnTheInjectedStderr(t *testing.T) {
	clearEnv(t)
	var stdout, stderr bytes.Buffer

	code := run(context.Background(), []string{"--no-such-flag"}, &stdout, &stderr)

	assert.Equal(t, 2, code)
	assert.Contains(t, stderr.String(), "flag provided but not defined: -no-such-flag")
	assert.Contains(t, stderr.String(), "-listen")
	assert.Empty(t, stdout.String())
}

func TestRunPrintsNoStartupBlockWhenTheListenAddressIsTaken(t *testing.T) {
	clearEnv(t)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, taken.Close()) })
	var stdout, stderr bytes.Buffer

	code := run(context.Background(), []string{
		"--listen", taken.Addr().String(),
		"--data-dir", t.TempDir(),
		"--root", t.TempDir(),
		"--master-fingerprint", masterFingerprint,
		"--name", "node-1",
	}, &stdout, &stderr)

	assert.Equal(t, 1, code)
	assert.Empty(t, stdout.String(), "no block may be printed before the port is bound")
	assert.Contains(t, stderr.String(), "listen on "+taken.Addr().String())
}

func TestRunPrintsTheRealPortWhenListeningOnPortZero(t *testing.T) {
	clearEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer

	code := run(ctx, []string{
		"--listen", "127.0.0.1:0",
		"--data-dir", t.TempDir(),
		"--root", t.TempDir(),
		"--master-fingerprint", masterFingerprint,
		"--name", "node-1",
	}, &stdout, &stderr)

	assert.Equal(t, 0, code, "stderr: %s", stderr.String())
	match := regexp.MustCompile(`Listen:\s+127\.0\.0\.1:([0-9]+)`).FindStringSubmatch(stdout.String())
	require.Len(t, match, 2, "stdout: %s", stdout.String())
	assert.NotEqual(t, "0", match[1], "port 0 must show the port the node actually bound")
}

// The agent programs the node may run from an operator path come from IRELAY_AGENT_BIN (name=path entries, comma-separated)
// and from repeated --agent-bin flags. A flag replaces the environment entry of the same name, and the others are kept.
func TestParseConfigReadsTheAgentBinsFromEnvironmentAndFlags(t *testing.T) {
	env := fakeEnv(map[string]string{"IRELAY_AGENT_BIN": "pi=/opt/pi,claude=/env/claude"})
	args := []string{"--agent-bin", "claude=/flag/claude"}

	cfg, _, err := parseConfig(args, env, io.Discard)

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"claude": "/flag/claude", "pi": "/opt/pi"}, cfg.AgentBins)
}

// Without any override the node keeps resolving programs on its PATH only.
func TestParseConfigHasNoAgentBinsByDefault(t *testing.T) {
	cfg, _, err := parseConfig(nil, fakeEnv(nil), io.Discard)

	require.NoError(t, err)
	assert.Empty(t, cfg.AgentBins)
}

// An environment entry without a path is refused with the format it expects, not silently dropped.
func TestParseConfigRejectsAnAgentBinEntryWithoutAPath(t *testing.T) {
	_, _, err := parseConfig(nil, fakeEnv(map[string]string{"IRELAY_AGENT_BIN": "claude"}), io.Discard)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "name=path")
}

// A --agent-bin name with a space before the = is refused: the name would never match a program, and the entry would be
// silently ignored.
func TestParseConfigRejectsAnAgentBinNameWithASpace(t *testing.T) {
	_, _, err := parseConfig([]string{"--agent-bin", "claude =/opt/claude"}, fakeEnv(nil), io.Discard)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "space")
}

// An override that cannot run is warned about at startup, naming the program and the path, so the operator sees it
// before a launch is refused.
func TestWarnUnusableAgentBinsNamesTheProgramAndThePath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "pi")
	var out strings.Builder

	warnUnusableAgentBins(&out, map[string]string{"pi": missing})

	assert.Contains(t, out.String(), "warning")
	assert.Contains(t, out.String(), "pi")
	assert.Contains(t, out.String(), missing)
}

// No warning when every override can run.
func TestWarnUnusableAgentBinsIsSilentForUsableOverrides(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "pi")
	require.NoError(t, os.WriteFile(bin, []byte("x"), 0o755))
	var out strings.Builder

	warnUnusableAgentBins(&out, map[string]string{"pi": bin})

	assert.Empty(t, out.String())
}

// The node warns about an unusable override before it starts: run prints the warning to its error output and still starts the
// node, which then prints the fingerprint block.
func TestRunWarnsAboutAnUnusableAgentBinAndStillStarts(t *testing.T) {
	clearEnv(t)
	missing := filepath.Join(t.TempDir(), "pi")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer

	code := run(ctx, []string{
		"--listen", "127.0.0.1:0",
		"--data-dir", t.TempDir(),
		"--root", t.TempDir(),
		"--master-fingerprint", masterFingerprint,
		"--name", "node-1",
		"--agent-bin", "pi=" + missing,
	}, &stdout, &stderr)

	assert.Equal(t, 0, code, "stderr: %s", stderr.String())
	assert.Contains(t, stderr.String(), "warning: the agent program pi is set to "+missing)
	assert.Contains(t, stdout.String(), "Paste this fingerprint in iworkflow > Settings > Relay nodes")
}

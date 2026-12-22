package guard_test

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"iworkflow/internal/core/guard"

	"github.com/stretchr/testify/require"
)

// sandboxedFixture builds the executor with the platform's sandboxes. It skips only when bwrap is not installed; when
// bwrap is installed and its self-test fails, the test fails, because a broken sandbox must not pass silently.
func sandboxedFixture(t *testing.T) execFixture {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap is not installed; bubblewrap tests skipped")
	}
	fx := newExecFixture(t, guard.DefaultSandboxes()...)
	return fx
}

// requireSandboxed runs spec and requires the sandbox to be in use, so the asserted behaviour is the sandbox's.
func requireSandboxed(t *testing.T, fx execFixture, spec guard.Spec) guard.Result {
	t.Helper()
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err, "bwrap is installed, so the command must run without a grant")
	require.True(t, res.Sandboxed, "bwrap is installed and passed its self-test, so the run must be confined")
	return res
}

func TestBubblewrapRunsWithoutPermissionAndWritesOnlyInsideRoot(t *testing.T) {
	fx := sandboxedFixture(t)
	res := requireSandboxed(t, fx, command(fx.fixture, "echo ok && touch inside.txt"))
	require.Equal(t, 0, res.ExitCode)
	require.Equal(t, "ok\n", res.Stdout)
	require.FileExists(t, filepath.Join(fx.root, "inside.txt"), "the root is writable")
}

func TestBubblewrapCannotWriteOutsideRoot(t *testing.T) {
	fx := sandboxedFixture(t)
	outside := filepath.Join(fx.base, "outside", "pwned.txt")
	requireSandboxed(t, fx, command(fx.fixture, "touch "+outside))
	require.NoFileExists(t, outside, "a write outside the root must never reach the host")
}

func TestBubblewrapCannotReadSecretOutsideItsBinds(t *testing.T) {
	const token = "TOP-SECRET-TOKEN-4f2a"
	fx := sandboxedFixture(t)
	secret := filepath.Join(fx.base, "outside", "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte(token), 0o600))

	res := requireSandboxed(t, fx, command(fx.fixture, "cat "+secret))
	require.NotEqual(t, 0, res.ExitCode, "the secret file is not visible inside the sandbox")
	require.NotContains(t, res.Stdout, token)
}

func TestBubblewrapNetworkIsCutOffUnlessAllowed(t *testing.T) {
	if _, err := os.Stat("/usr/bin/bash"); err != nil {
		t.Skip("/usr/bin/bash is needed to test a TCP connection; skipped")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var accepting sync.WaitGroup
	accepting.Add(1)
	go func() {
		defer accepting.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		accepting.Wait()
	})
	port := ln.Addr().(*net.TCPAddr).Port
	connect := fmt.Sprintf("/usr/bin/bash -c 'exec 3<>/dev/tcp/127.0.0.1/%d && echo connected'", port)

	fx := sandboxedFixture(t)
	denied := requireSandboxed(t, fx, command(fx.fixture, connect))
	require.NotEqual(t, 0, denied.ExitCode, "without AllowNetwork the sandbox has no route to the host's loopback")
	require.NotContains(t, denied.Stdout, "connected")

	spec := command(fx.fixture, connect)
	spec.AllowNetwork = true
	allowNetworkOnce(t, fx, spec)
	allowed := requireSandboxed(t, fx, spec)
	require.Equal(t, 0, allowed.ExitCode, "positive control: with AllowNetwork the same connection works")
	require.Equal(t, "connected\n", allowed.Stdout)
}

func TestBubblewrapEnvironmentIsScrubbed(t *testing.T) {
	const secretName = "IWF_GUARD_TEST_BWRAP_SECRET"
	t.Setenv(secretName, "bwrap-secret-value-9913")
	fx := sandboxedFixture(t)

	res := requireSandboxed(t, fx, command(fx.fixture, "env"))
	require.NotContains(t, res.Stdout, "bwrap-secret-value-9913")
	require.NotContains(t, res.Stdout, secretName)
	require.Contains(t, res.Stdout, "PATH=/usr/bin:/bin")
	require.Contains(t, res.Stdout, "HOME="+guard.SandboxRoot)
}

func TestBubblewrapKillsItsWholeProcessTree(t *testing.T) {
	fx := sandboxedFixture(t)
	hb := filepath.Join(fx.root, "hb")
	// The command sees the directory at the fixed path; the test reads the same file at its host path.
	spec := command(fx.fixture, heartbeatCommand(filepath.Join(guard.SandboxRoot, "hb"), "sleep 30"))
	spec.Timeout = 400 * time.Millisecond

	res := requireSandboxed(t, fx, spec)
	require.True(t, res.TimedOut)
	assertNoSurvivor(t, hb)
}

func TestBubblewrapConcurrentRunsStayConfined(t *testing.T) {
	fx := sandboxedFixture(t)
	spec := command(fx.fixture, "echo confined")

	const runs = 6
	var wg sync.WaitGroup
	results := make([]guard.Result, runs)
	errs := make([]error, runs)
	for i := range runs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = fx.exec.Run(context.Background(), spec)
		}()
	}
	wg.Wait()
	for i := range runs {
		require.NoError(t, errs[i])
		require.True(t, results[i].Sandboxed)
		require.True(t, strings.HasPrefix(results[i].Stdout, "confined"))
	}
}

func TestBubblewrapShowsTheBotDirectoryAtAFixedPath(t *testing.T) {
	fx := sandboxedFixture(t)

	res := requireSandboxed(t, fx, command(fx.fixture, "pwd; echo $HOME; ls "+fx.root+" >/dev/null 2>&1; echo host-path-status=$?"))

	require.Contains(t, res.Stdout, guard.SandboxRoot+"\n"+guard.SandboxRoot+"\n", "pwd and HOME are the fixed path")
	require.NotContains(t, res.Stdout, fx.root, "the output never names the host directory")
	require.NotContains(t, res.Stdout, "host-path-status=0", "the host path of the directory does not exist inside the sandbox")
}

func TestBubblewrapStillWritesToTheRealDirectoryThroughTheFixedPath(t *testing.T) {
	fx := sandboxedFixture(t)

	requireSandboxed(t, fx, command(fx.fixture, "echo hi > "+guard.SandboxRoot+"/via-fixed.txt"))

	require.FileExists(t, filepath.Join(fx.root, "via-fixed.txt"))
}

func TestBubblewrapRunsAnArgvAddressedByTheHostPath(t *testing.T) {
	fx := sandboxedFixture(t)
	script := filepath.Join(fx.root, "hello.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho hello from $(pwd)\n"), 0o755))
	spec := guard.Spec{Actor: "bot1", Root: fx.root, Argv: []string{script}}

	res := requireSandboxed(t, fx, guard.Spec{Actor: spec.Actor, Root: spec.Root, Argv: spec.Argv})

	require.Equal(t, 0, res.ExitCode, "stderr: %s", res.Stderr)
	require.Equal(t, "hello from "+guard.SandboxRoot+"\n", res.Stdout)
}

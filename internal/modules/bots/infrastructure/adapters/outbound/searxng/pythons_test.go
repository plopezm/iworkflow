//go:build unix

package searxng

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindPythonsReportsTheContextNotAMissingPython(t *testing.T) {
	r := testEngine(t, "true", release)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := r.findPythons(canceled)
	require.ErrorIs(t, err, context.Canceled)
	assert.NotContains(t, err.Error(), "Python 3.10 or newer with venv is needed")

	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	_, err = r.findPythons(expired)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.NotContains(t, err.Error(), "Python 3.10 or newer with venv is needed")
}

func TestFindPythonsReportsTheContextWhenACandidateHangs(t *testing.T) {
	r := testEngine(t, "true", release)
	// A python that never answers --version: the deadline ends the probe, which is not a reason to call python missing.
	hang := filepath.Join(r.dir, "python-hang")
	write(t, hang, "#!/bin/sh\nexec sleep 30\n")
	require.NoError(t, os.Chmod(hang, 0o700))
	r.pythons = []string{hang}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := r.findPythons(ctx)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.NotContains(t, err.Error(), "Python 3.10 or newer with venv is needed")
}

func TestInstallStopsWithTheContextAndInstallsNothing(t *testing.T) {
	r := testEngine(t, "true", release)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	err := r.Install(canceled)

	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, r.callCount(t, " venv "))
	assert.NoDirExists(t, r.root)
}

// link is a second name for a python, as python3 and python3.14 are.
func link(t *testing.T, python string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "python3.14")
	require.NoError(t, os.Symlink(python, name))
	return name
}

func TestFindPythonsTriesEachInterpreterOnce(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = []string{r.python, link(t, r.python)}

	pythons, err := r.findPythons(context.Background())

	require.NoError(t, err)
	require.Len(t, pythons, 1, "two names of one interpreter: the first one is kept")
	assert.Equal(t, r.python, pythons[0].path)
}

func TestInstallDoesNotRetryTheSameInterpreter(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.14.10")
	r.setPipFails(t, true)
	r.pythons = []string{r.python, link(t, r.python)}

	err := r.Install(context.Background())

	require.ErrorContains(t, err, "install the requirements")
	assert.Equal(t, 1, strings.Count(err.Error(), "with Python 3.14.10"), err.Error())
}

func TestInstallTriesAnotherInterpreterOfTheSameVersion(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.14.10")
	r.setPipFails(t, true)
	// A separate installation with the same version: it may have what the first one lacks.
	r.pythons = []string{r.python, secondPython(t, "Python 3.14.10")}

	require.NoError(t, r.Install(context.Background()))
}

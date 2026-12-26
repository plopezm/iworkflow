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
	assert.NotContains(t, err.Error(), "python3 is needed")

	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	_, err = r.findPythons(expired)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.NotContains(t, err.Error(), "python3 is needed")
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
	assert.NotContains(t, err.Error(), "python3 is needed")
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

func TestFindPythonsTriesEachVersionOnce(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.14.10")
	r.pythons = []string{r.python, secondPython(t, "Python 3.14.10")}

	pythons, err := r.findPythons(context.Background())

	require.NoError(t, err)
	require.Len(t, pythons, 1, "python3 and python3.14 report the same version: the first one is kept")
	assert.Equal(t, r.python, pythons[0].path)
}

func TestInstallDoesNotRetryTheSameVersionWithAnotherPython(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.14.10")
	r.setPipFails(t, true)
	// The second python would install fine; it reports the same version, so it is not tried.
	r.pythons = []string{r.python, secondPython(t, "Python 3.14.10")}

	err := r.Install(context.Background())

	require.ErrorContains(t, err, "install the requirements")
	assert.Equal(t, 1, strings.Count(err.Error(), "with Python 3.14.10"), err.Error())
}

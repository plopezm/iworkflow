//go:build unix

package api_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/clilogin"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// A status command that hangs past the bound of the providers screen is ended with its process: the kind is shown as failed, with
// the reason, the screen waits no longer than the bound, and no process of the command survives. The fake `claude` is found
// through PATH, the way the adapter looks the CLI up.
func TestHangingStatusCommandIsEndedAtTheScreenBound(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "status.pid")
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 60\n"), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	status := application.NewSubscriptionStatus(nil, api.NewSubscriptionLogins(clilogin.NewRunner()))
	started := time.Now()

	sessions := status.ExecuteKinds(context.Background(), []models.ProviderKind{models.KindClaudeCode})

	assert.Less(t, time.Since(started), application.SessionBound+3*time.Second, "the screen waits at most the bound")
	session := sessions[models.KindClaudeCode]
	assert.Equal(t, models.SubscriptionFailed, session.Session.State, "the row shows the kind as failed")
	require.Error(t, session.Err)
	assert.Contains(t, session.Err.Error(), "did not answer", "the row says why")
	requireGone(t, readPID(t, pidFile))
}

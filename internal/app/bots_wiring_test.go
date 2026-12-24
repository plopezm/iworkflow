package app

import (
	"context"
	"io"
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/listen"
	"iworkflow/internal/core/restart"
)

// The bot schedules run from Start until Shutdown, which stops them and waits for them to return.
func TestBotSchedulesRunFromStartUntilShutdown(t *testing.T) {
	application, err := New(context.Background(), Deps{
		DB:        dbtest.New(t),
		Config:    NewTestConfig(t),
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		StaticDir: t.TempDir(),
		Listen:    listen.Info{Addr: netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), 3000)},
		Restart:   restart.NewHandle(),
	})
	require.NoError(t, err)
	require.NoError(t, application.Start(context.Background()))
	require.Eventually(t, application.bots.Scheduler.Running, 5*time.Second, 5*time.Millisecond, "the scheduler never started")

	require.NoError(t, application.Shutdown(context.Background()))
	assert.False(t, application.bots.Scheduler.Running(), "Shutdown returned before the scheduler stopped")
}

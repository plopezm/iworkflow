package bots_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// unmarkedWebState is the web state of conversations that read nothing: no conversation is marked and no address is seen.
type unmarkedWebState struct{}

func (unmarkedWebState) Marked(context.Context, string, string) (bool, error) { return false, nil }

func (unmarkedWebState) Seen(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func (unmarkedWebState) RecordSeen(context.Context, string, string, []string) error { return nil }

// webGateClock and webGateIDs are the guard's clock and identifiers in the tests of the web tools.
type webGateClock struct{}

func (webGateClock) Now() time.Time { return time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC) }

type webGateIDs struct {
	mu sync.Mutex
	n  int
}

func (s *webGateIDs) NewID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	return fmt.Sprintf("gate-%d", s.n)
}

// webGuard is a guard with an in-memory store, for the web tools of the tests.
func webGuard(t *testing.T) *guard.Guard {
	t.Helper()
	store, err := guard.NewMemoryStore(webGateClock{}, &webGateIDs{})
	require.NoError(t, err)
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return t.TempDir(), nil },
		Store: store, Auditor: guard.NewMemoryAuditor(), Clock: webGateClock{},
	})
	require.NoError(t, err)
	return g
}

// mustWebTools builds the web tools with the guard and the web state of the tests, unless the config sets them.
func mustWebTools(t *testing.T, cfg tools.WebConfig, opts ...netguard.Option) application.ToolProviderFunc {
	t.Helper()
	if cfg.Guard == nil {
		cfg.Guard = webGuard(t)
	}
	if cfg.State == nil {
		cfg.State = unmarkedWebState{}
	}
	provider, err := tools.NewWebTools(cfg, opts...)
	require.NoError(t, err)
	return provider
}

// mustHTTPTools builds the http_request tool with the guard and the web state of the tests.
func mustHTTPTools(t *testing.T, cfg tools.HTTPConfig, opts ...netguard.Option) application.ToolProviderFunc {
	t.Helper()
	if cfg.Guard == nil {
		cfg.Guard = webGuard(t)
	}
	if cfg.State == nil {
		cfg.State = unmarkedWebState{}
	}
	provider, err := tools.NewHTTPTools(cfg, opts...)
	require.NoError(t, err)
	return provider
}

// mustCronJobTools builds cronjob_manage for tests that have no conversation: nothing in them has read the web.
func mustCronJobTools(t *testing.T, uses application.ScheduleUseCases) application.ToolProviderFunc {
	t.Helper()
	provider, err := tools.NewCronJobTools(uses, unmarkedWebState{})
	require.NoError(t, err)
	return provider
}

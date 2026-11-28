package notify_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/notify"
)

func TestHubShowToastDeliversEveryToastToEverySubscriberInOrder(t *testing.T) {
	t.Parallel()
	hub := notify.NewHub()
	first, cancelFirst := hub.Subscribe()
	defer cancelFirst()
	second, cancelSecond := hub.Subscribe()
	defer cancelSecond()

	hub.ShowToast("uno")
	hub.ShowToast("uno")

	require.Len(t, first.Ready(), 1)
	toasts := first.DrainToasts()
	require.Equal(t, []notify.Toast{{Seq: 1, Text: "uno"}, {Seq: 2, Text: "uno"}}, toasts,
		"toasts are never coalesced: each one is shown, with its own sequence")
	require.Equal(t, toasts, second.DrainToasts())
	require.Empty(t, first.DrainToasts(), "drain clears the pending toasts")
}

func TestHubToastsDoNotDisturbTheNoticeNames(t *testing.T) {
	t.Parallel()
	hub := notify.NewHub()
	sub, cancel := hub.Subscribe()
	defer cancel()

	hub.ShowToast("hola")
	hub.Publish("agent-settings")

	require.Equal(t, []string{"agent-settings"}, sub.Drain())
	require.Equal(t, []notify.Toast{{Seq: 1, Text: "hola"}}, sub.DrainToasts())
}

func TestHubKeepsOnlyTheNewestPendingToastsOfAStalledSubscriber(t *testing.T) {
	t.Parallel()
	hub := notify.NewHub()
	sub, cancel := hub.Subscribe()
	defer cancel()

	for i := 1; i <= 25; i++ {
		hub.ShowToast(fmt.Sprintf("aviso %d", i))
	}

	toasts := sub.DrainToasts()
	require.Len(t, toasts, 20, "a stalled page keeps a bounded queue")
	require.Equal(t, "aviso 6", toasts[0].Text, "the oldest ones are dropped")
	require.Equal(t, "aviso 25", toasts[len(toasts)-1].Text)
}

func TestHubShowToastIgnoresANilHubAndCancelledSubscribers(t *testing.T) {
	t.Parallel()
	var nilHub *notify.Hub
	nilHub.ShowToast("nadie escucha")

	hub := notify.NewHub()
	sub, cancel := hub.Subscribe()
	cancel()
	hub.ShowToast("cancelado")

	require.Empty(t, sub.DrainToasts())
}

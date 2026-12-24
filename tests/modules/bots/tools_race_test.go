package bots_test

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// flipLink points root/link alternately at two targets, as fast as it can, until stop is closed.
func flipLink(t *testing.T, link, a, b string, stop <-chan struct{}, done *sync.WaitGroup) {
	t.Helper()
	defer done.Done()
	tmp := link + ".tmp"
	targets := []string{a, b}
	for i := 0; ; i++ {
		select {
		case <-stop:
			return
		default:
		}
		_ = os.Remove(tmp)
		if os.Symlink(targets[i%2], tmp) == nil {
			_ = os.Rename(tmp, link)
		}
	}
}

func TestReadNeverReachesAnOutsideFileWhenASymlinkFlipsUnderIt(t *testing.T) {
	f := newToolFixture(t)
	inside := filepath.Join(f.root, "in.txt")
	writeTestFile(t, inside, "INSIDE")
	secret := secretOutside(t, f)
	link := filepath.Join(f.root, "link")
	require.NoError(t, os.Symlink(inside, link))

	stop := make(chan struct{})
	var flipper sync.WaitGroup
	flipper.Add(1)
	go flipLink(t, link, inside, secret, stop, &flipper)

	var leaked atomic.Bool
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		out, _ := f.call("read", map[string]any{"path": "link"})
		if containsSecret(out) {
			leaked.Store(true)
			break
		}
	}
	close(stop)
	flipper.Wait()
	require.False(t, leaked.Load(), "a read must never return a file outside the directory without a grant")
}

func TestWriteNeverReachesAnOutsideFileWhenASymlinkFlipsUnderIt(t *testing.T) {
	f := newToolFixture(t)
	inside := filepath.Join(f.root, "in.txt")
	writeTestFile(t, inside, "INSIDE")
	victim := filepath.Join(f.outside, "victim.txt")
	writeTestFile(t, victim, "ORIGINAL")
	link := filepath.Join(f.root, "link")
	require.NoError(t, os.Symlink(inside, link))

	stop := make(chan struct{})
	var flipper sync.WaitGroup
	flipper.Add(1)
	go flipLink(t, link, inside, victim, stop, &flipper)

	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		_, _ = f.call("write", map[string]any{"path": "link", "content": "PWNED"})
		got, err := os.ReadFile(victim)
		require.NoError(t, err)
		if string(got) != "ORIGINAL" {
			break
		}
	}
	close(stop)
	flipper.Wait()
	got, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "ORIGINAL", string(got), "a write must never reach a file outside the directory without a grant")
}

func containsSecret(s string) bool {
	return len(s) >= len(secretText) && indexOf(s, secretText) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

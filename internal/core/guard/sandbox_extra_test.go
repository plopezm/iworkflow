package guard

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBubblewrapMountsExtraRootsByMode: an assigned workspace is bound read-only, or writable when its write flag is set,
// at its own mount point under /workspaces. The bot's directory keeps its writable bind at /bot.
func TestBubblewrapMountsExtraRootsByMode(t *testing.T) {
	bwrap, err := NewBubblewrap("/usr/bin/bwrap")
	require.NoError(t, err)
	argv, err := bwrap.Wrap(Confinement{
		Root:  "/data/bot1",
		Extra: []Mount{{Path: "/data/ws", Write: false}, {Path: "/data/ws2", Write: true}},
	}, []string{"/bin/true"})
	require.NoError(t, err)

	layout := parseBwrap(t, argv)
	assert.Contains(t, layout.readonly, [2]string{"/data/ws", "/workspaces/1"}, "a read-only workspace is bound read-only")
	assert.NotContains(t, layout.writable, [2]string{"/data/ws", "/workspaces/1"}, "a read-only workspace is never writable")
	assert.Contains(t, layout.writable, [2]string{"/data/ws2", "/workspaces/2"}, "a writable workspace is bound writable")
	assert.Contains(t, layout.writable, [2]string{"/data/bot1", SandboxRoot}, "the bot's directory stays the writable root")
}

// TestBubblewrapRefusesAnUnsafeExtraRoot: an extra root must be a clean absolute path, and the filesystem root is refused.
func TestBubblewrapRefusesAnUnsafeExtraRoot(t *testing.T) {
	bwrap, err := NewBubblewrap("/usr/bin/bwrap")
	require.NoError(t, err)
	for _, path := range []string{"relative/ws", "/", "/data/ws/../x", "/data/ws/"} {
		_, err := bwrap.Wrap(Confinement{Root: "/data/bot1", Extra: []Mount{{Path: path}}}, []string{"/bin/true"})
		assert.Error(t, err, "%q must be refused as a mount", path)
	}
}

// TestSeatbeltAllowsExtraRootsByMode: a read-only workspace gets read rules only; a writable one also gets write rules.
func TestSeatbeltAllowsExtraRootsByMode(t *testing.T) {
	profile, err := seatbeltProfile(Confinement{
		Root:  "/data/bot1",
		Extra: []Mount{{Path: "/data/ws", Write: false}, {Path: "/data/ws2", Write: true}},
	})
	require.NoError(t, err)

	assert.Contains(t, profile, `(allow file-read* (subpath "/data/ws"))`)
	assert.False(t, strings.Contains(profile, `file-write* (subpath "/data/ws")`), "a read-only workspace has no write rule")
	assert.Contains(t, profile, `(allow file-read* file-write* (subpath "/data/ws2"))`)
}

// TestSeatbeltRefusesAQuotedExtraRoot: a quote, a backslash or a control character would change the profile, so it is refused.
func TestSeatbeltRefusesAQuotedExtraRoot(t *testing.T) {
	_, err := seatbeltProfile(Confinement{Root: "/data/bot1", Extra: []Mount{{Path: `/data/w"s`}}})
	assert.Error(t, err)
}

//go:build unix

package guard

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSealInheritedFDsFailsClosedWhenNoDescriptorDirectoryReads(t *testing.T) {
	saved := fdDirs
	t.Cleanup(func() { fdDirs = saved })
	fdDirs = []string{"/nonexistent-fd-dir-a", "/nonexistent-fd-dir-b"}

	require.Error(t, sealInheritedFDs())
}

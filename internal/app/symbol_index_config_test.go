package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	projecttreesymbols "iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
)

// The local app gets no signal for the changes made outside it (an editor, a script, git in a terminal). Its index must
// therefore refresh a root by age, as a node does, or those changes stay invisible until an unrelated signal arrives.
func TestLocalSymbolIndexRefreshesByAgeWithoutASignal(t *testing.T) {
	dataDir := t.TempDir()
	config := localSymbolsConfig(dataDir)
	require.Equal(t, projecttreesymbols.DefaultIndexDir(dataDir), config.IndexDir)
	require.Positive(t, config.IndexMaxAge, "a local index needs a bounded age: no signal reaches it for outside changes")
	require.LessOrEqual(t, config.IndexMaxAge, time.Minute)
}

package fs_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/fs"
)

// A root with no local path (a task that runs on an irelay node has none) is refused. Resolving "" to the working
// directory would list the master's own folder for that task.
func TestListOfAnEmptyRootIsRefusedNotTheWorkingDirectory(t *testing.T) {
	t.Parallel()
	contents, err := fs.NewDirectoryReader().List(context.Background(), "", "")
	require.Error(t, err, "an empty root has no local path and must never list the working directory")
	require.Empty(t, contents.Entries)
}

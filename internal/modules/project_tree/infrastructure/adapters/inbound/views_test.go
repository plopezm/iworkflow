package inbound

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/project_tree/application"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// fakeRoots resolves every scope to a worktree on a node, so the changes are asked of the node.
type fakeRoots struct{}

func (fakeRoots) Resolve(_ context.Context, _ models.ProjectScope) (models.WorkspaceRoot, error) {
	return models.WorkspaceRoot{Name: "task", Path: "/worktree", NodeID: "node-1"}, nil
}

// fakeRemote refuses the changes with the truncated-list refusal, as a node with too many changes does.
type fakeRemote struct{}

func (fakeRemote) Changes(_ context.Context, _ models.ProjectScope) ([]models.GitChange, error) {
	return nil, treeerrors.RemoteChangesTruncated()
}

// unusedGit is the local git of this PC. It is never asked for a node worktree, so its methods are not implemented: a
// call would panic on the nil interface.
type unusedGit struct {
	outbound.GitStatusPort
}

// The changes panel shows a refusal of the node in the language of the request: gitView turns the refusal into the load
// error the panel renders, so the translated text reaches the page.
func TestGitViewShowsTheTranslatedRefusalOfTheNode(t *testing.T) {
	uc := UseCases{GitChanges: application.NewListProjectGitChanges(fakeRoots{}, unusedGit{}, fakeRemote{})}
	h := NewHandlers(uc)
	scope := models.WorkspaceScope(uuid.New())

	for _, locale := range []i18n.Locale{i18n.Es, i18n.En} {
		ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})

		view := h.gitView(ctx, scope)

		require.Empty(t, view.Groups)
		assert.Equal(t, msgRemoteChangesTruncated.In(locale), view.LoadError, string(locale))
	}
}

package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// enabledAna is the one irelay node the catalog of these tests lists.
var enabledAna = outbound.NodeOption{ID: "node-ana", Name: "Ana"}

func nodeCatalogWithAna() *fakeNodeCatalog {
	return &fakeNodeCatalog{nodes: []outbound.NodeOption{enabledAna}}
}

// A new task names the node it runs on; an empty node is this PC and needs no lookup; a node that is not available
// (unknown, disabled, or no catalog at all) refuses the create and stores nothing.
func TestCreateTaskValidatesTheNode(t *testing.T) {
	t.Parallel()
	failure := errors.New("registry unavailable")
	tests := []struct {
		name        string
		node        string
		catalog     outbound.NodeCatalog
		wantStored  string
		wantInvalid bool
		wantErr     error
		wantLookups int
	}{
		{name: "this PC needs no lookup", node: "", catalog: nodeCatalogWithAna(), wantStored: "", wantLookups: 0},
		{name: "an enabled node is stored", node: "node-ana", catalog: nodeCatalogWithAna(), wantStored: "node-ana", wantLookups: 1},
		{name: "an unknown or disabled node is refused", node: "node-zz", catalog: nodeCatalogWithAna(), wantInvalid: true, wantLookups: 1},
		{name: "no catalog means no nodes", node: "node-ana", catalog: nil, wantInvalid: true},
		{name: "a catalog failure stores nothing", node: "node-ana", catalog: &fakeNodeCatalog{err: failure}, wantErr: failure, wantLookups: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := newFakeRepository()
			useCase, _ := createUseCase(repo, &fakeStarter{}, &fakeAttachments{}, &fakeStorage{})
			if tc.catalog != nil {
				useCase.SetNodeCatalog(tc.catalog)
			}
			input := newInput("haz algo")
			input.NodeID = tc.node

			created, err := useCase.Execute(context.Background(), input)

			switch {
			case tc.wantInvalid:
				require.ErrorIs(t, err, werrors.ErrInvalidNode)
				assert.Zero(t, repo.insertCalls, "a refused node stores no task")
			case tc.wantErr != nil:
				require.ErrorIs(t, err, tc.wantErr)
				assert.Zero(t, repo.insertCalls, "a failing lookup stores no task")
			default:
				require.NoError(t, err)
				assert.Equal(t, tc.wantStored, created.Task.NodeID)
				assert.Equal(t, tc.wantStored, repo.tasks[created.Task.ID].NodeID)
			}
			if catalog, ok := tc.catalog.(*fakeNodeCatalog); ok {
				assert.Equal(t, tc.wantLookups, catalog.lookups)
			}
		})
	}
}

// The node of a task is edited with the other details, and only while the task is in backlog.
func TestUpdateTaskValidatesTheNode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		status      models.TaskStatus
		node        string
		wantStored  string
		wantInvalid bool
		wantErr     bool
	}{
		{name: "an enabled node is stored in backlog", status: models.StatusBacklog, node: "node-ana", wantStored: "node-ana"},
		{name: "an empty node sends the task back to this PC", status: models.StatusBacklog, node: "", wantStored: ""},
		{name: "an unknown node is refused and nothing changes", status: models.StatusBacklog, node: "node-zz", wantInvalid: true},
		{name: "the node is not editable once the task left backlog", status: models.StatusRunning, node: "node-ana", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := newTask(tc.status)
			repo := newFakeRepository(task)
			lifecycle, _ := newLifecycle(repo)
			useCase := application.NewUpdateTask(lifecycle, &fakeAttachments{}, &fakeStorage{}, newUUID)
			catalog := nodeCatalogWithAna()
			useCase.SetNodeCatalog(catalog)

			_, err := useCase.Execute(context.Background(), task.ID, application.UpdateInput{
				Title:    "t",
				Prompt:   "p",
				Priority: models.DefaultTaskPriority,
				NodeID:   tc.node,
			})

			switch {
			case tc.wantInvalid:
				require.ErrorIs(t, err, werrors.ErrInvalidNode)
			case tc.wantErr:
				require.Error(t, err)
			default:
				require.NoError(t, err)
			}
			assert.Equal(t, tc.wantStored, repo.tasks[task.ID].NodeID)
		})
	}
}

// A task that runs on an irelay node is refused by the start before it is claimed, so it never runs on this PC by
// mistake. The claim is the first write of the start: none happens, and the task stays in backlog.
func TestStartTaskRefusesARemoteTaskBeforeClaiming(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	fx := newStartFixture(task)
	worktreeBefore := fx.repo.tasks[task.ID].WorktreePath

	_, err := fx.start(fixedUUID(uuid.New())).Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Zero(t, fx.repo.claims, "a remote task is never claimed on this PC")
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
	assert.Equal(t, worktreeBefore, fx.repo.tasks[task.ID].WorktreePath, "no worktree is planned for it")
}

// The node write comes first: when it fails, the details are not written either, so nothing is half-applied.
func TestUpdateTaskNodeWriteFailureLeavesTheDetailsUnwritten(t *testing.T) {
	t.Parallel()
	failure := errors.New("disco lleno")
	task := newTask(models.StatusBacklog)
	repo := newFakeRepository(task)
	repo.setNodeErr = failure
	lifecycle, _ := newLifecycle(repo)
	useCase := application.NewUpdateTask(lifecycle, &fakeAttachments{}, &fakeStorage{}, newUUID)
	useCase.SetNodeCatalog(nodeCatalogWithAna())

	_, err := useCase.Execute(context.Background(), task.ID, application.UpdateInput{
		Title:    "nuevo título",
		Prompt:   "p",
		Priority: models.DefaultTaskPriority,
		NodeID:   "node-ana",
	})

	require.ErrorIs(t, err, failure)
	assert.Zero(t, repo.updateDetailsCalls, "the details must not be written when the node write fails")
	assert.Equal(t, task.Title, repo.tasks[task.ID].Title)
	assert.Empty(t, repo.tasks[task.ID].NodeID)
}

// A node write that finds the task out of backlog (it left between the load and the write) is refused with the
// not-editable error, and the details are not written. The task never reports a node that was not stored.
func TestUpdateTaskNodeNotStoredIsNotEditable(t *testing.T) {
	t.Parallel()
	notStored := false
	task := newTask(models.StatusBacklog)
	repo := newFakeRepository(task)
	repo.setNodeResult = &notStored
	lifecycle, _ := newLifecycle(repo)
	useCase := application.NewUpdateTask(lifecycle, &fakeAttachments{}, &fakeStorage{}, newUUID)
	useCase.SetNodeCatalog(nodeCatalogWithAna())

	updated, err := useCase.Execute(context.Background(), task.ID, application.UpdateInput{
		Title:    "nuevo título",
		Prompt:   "p",
		Priority: models.DefaultTaskPriority,
		NodeID:   "node-ana",
	})

	require.ErrorIs(t, err, werrors.InvalidState("editar", models.StatusBacklog.String()))
	assert.Empty(t, updated.NodeID, "no task is returned with a node that was never stored")
	assert.Zero(t, repo.updateDetailsCalls, "the details must not be written when the node is refused")
	assert.Equal(t, task.Title, repo.tasks[task.ID].Title)
}

// When the details write fails after the node was written, the node is put back: the failed update changes nothing.
func TestUpdateTaskDetailsFailureRestoresTheNode(t *testing.T) {
	t.Parallel()
	failure := errors.New("transacción revertida")
	task := newTask(models.StatusBacklog)
	repo := newFakeRepository(task)
	repo.updateDetailsRelatedErr = failure
	lifecycle, _ := newLifecycle(repo)
	useCase := application.NewUpdateTask(lifecycle, &fakeAttachments{}, &fakeStorage{}, newUUID)
	useCase.SetNodeCatalog(nodeCatalogWithAna())

	_, err := useCase.Execute(context.Background(), task.ID, application.UpdateInput{
		Title:    "nuevo título",
		Prompt:   "p",
		Priority: models.DefaultTaskPriority,
		NodeID:   "node-ana",
	})

	require.ErrorIs(t, err, failure)
	assert.Empty(t, repo.tasks[task.ID].NodeID, "the node written first must be restored")
}

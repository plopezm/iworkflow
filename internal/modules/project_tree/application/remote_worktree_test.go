package application_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/application"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
)

// callLog records, in order, every call the local adapters and the node received, so a test can assert that one side
// was reached and the other never was.
type callLog struct {
	calls []string
}

func (l *callLog) add(format string, args ...any) {
	l.calls = append(l.calls, fmt.Sprintf(format, args...))
}

// localSpy is the local filesystem and git adapters: every port method is recorded as "local.<op>(<root>...)".
type localSpy struct {
	log *callLog
}

func (s localSpy) Read(_ context.Context, root string, relative string) (models.ProjectFile, error) {
	s.log.add("local.read(%s,%s)", root, relative)
	return models.ProjectFile{}, nil
}

func (s localSpy) Write(_ context.Context, root string, relative string, _ string) error {
	s.log.add("local.write(%s,%s)", root, relative)
	return nil
}

func (s localSpy) Changes(_ context.Context, root string) ([]models.GitChange, error) {
	s.log.add("local.changes(%s)", root)
	return nil, nil
}

func (s localSpy) BaseContent(_ context.Context, root string, relative string) (*string, error) {
	s.log.add("local.base(%s,%s)", root, relative)
	return nil, nil
}

func (s localSpy) Stage(_ context.Context, root string, _ []string) error {
	s.log.add("local.stage(%s)", root)
	return nil
}

func (s localSpy) Unstage(_ context.Context, root string, _ []string) error {
	s.log.add("local.unstage(%s)", root)
	return nil
}

func (s localSpy) Discard(_ context.Context, root string, _ []string) error {
	s.log.add("local.discard(%s)", root)
	return nil
}

func (s localSpy) Commit(_ context.Context, root string, _ string) error {
	s.log.add("local.commit(%s)", root)
	return nil
}

func (s localSpy) CheckImage(_ context.Context, root string, relative string) error {
	s.log.add("local.checkImage(%s,%s)", root, relative)
	return nil
}

func (s localSpy) ReadImage(_ context.Context, root string, relative string) (models.ProjectImage, error) {
	s.log.add("local.readImage(%s,%s)", root, relative)
	return models.ProjectImage{}, nil
}

func (s localSpy) Files(_ context.Context, root string) ([]string, error) {
	s.log.add("local.files(%s)", root)
	return nil, nil
}

func (s localSpy) Search(_ context.Context, root string, _ models.ContentQuery) (models.ContentResult, error) {
	s.log.add("local.search(%s)", root)
	return models.ContentResult{}, nil
}

// nodeSpy is the node of a remote task: every call is recorded as "node.<op>(<scope>,<relative>)" and answers the fields
// the test sets.
type nodeSpy struct {
	log     *callLog
	file    models.ProjectFile
	base    *string
	changes []models.GitChange
	files   []string
	content models.ContentResult
	image   models.ProjectImage
	symbols []models.Symbol
	err     error
}

func (n *nodeSpy) ReadFile(_ context.Context, scope models.ProjectScope, relative string) (models.ProjectFile, error) {
	n.log.add("node.read(%s,%s)", scope.Wire(), relative)
	return n.file, n.err
}

func (n *nodeSpy) BaseContent(_ context.Context, scope models.ProjectScope, relative string) (*string, error) {
	n.log.add("node.base(%s,%s)", scope.Wire(), relative)
	return n.base, n.err
}

func (n *nodeSpy) Changes(_ context.Context, scope models.ProjectScope) ([]models.GitChange, error) {
	n.log.add("node.changes(%s)", scope.Wire())
	return n.changes, n.err
}

func (n *nodeSpy) Files(_ context.Context, scope models.ProjectScope) ([]string, error) {
	n.log.add("node.files(%s)", scope.Wire())
	return n.files, n.err
}

func (n *nodeSpy) Search(_ context.Context, scope models.ProjectScope, _ models.ContentQuery) (models.ContentResult, error) {
	n.log.add("node.search(%s)", scope.Wire())
	return n.content, n.err
}

func (n *nodeSpy) CheckImage(_ context.Context, scope models.ProjectScope, relative string) error {
	n.log.add("node.checkImage(%s,%s)", scope.Wire(), relative)
	return n.err
}

func (n *nodeSpy) ReadImage(_ context.Context, scope models.ProjectScope, relative string) (models.ProjectImage, error) {
	n.log.add("node.readImage(%s,%s)", scope.Wire(), relative)
	return n.image, n.err
}

func (n *nodeSpy) WriteFile(_ context.Context, scope models.ProjectScope, relative string, _ string, version string, overwrite string) error {
	n.log.add("node.write(%s,%s,%s,%s)", scope.Wire(), relative, version, overwrite)
	return n.err
}

func (n *nodeSpy) SearchSymbols(_ context.Context, scope models.ProjectScope, query models.SymbolQuery) ([]models.Symbol, error) {
	n.log.add("node.symbols(%s,%s,%d)", scope.Wire(), query.Text(), query.Limit())
	return n.symbols, n.err
}

// nodeTask is the task whose root is on a node: one fixed identifier, so the expected calls can name it.
var nodeTask = models.TaskScope(uuid.MustParse("3f1c5a2e-8b7d-4c1e-9a6b-2d4e6f8a0b1c"))

// nodeScope is the scope of the task whose root is on a node.
func nodeScope() models.ProjectScope {
	return nodeTask
}

// Reading a file of a node root goes to the node with the scope and the relative path, and the local adapter never runs.
func TestReadProjectFileOfANodeRootReadsThroughTheNode(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log, file: models.ProjectFile{Name: "main.go", Path: "app/main.go", Content: "package app"}}

	file, err := application.NewReadProjectFile(&fakeWorkspaceRoots{root: nodeRoot()}, localSpy{log: log}, node).Execute(context.Background(), nodeScope(), "app/main.go")

	require.NoError(t, err)
	assert.Equal(t, "package app", file.Content)
	assert.Equal(t, []string{"node.read(task:" + nodeTask.ID().String() + ",app/main.go)"}, log.calls)
}

// An escaping or empty file path is refused before it reaches the node, with the same error the local root gives.
func TestReadProjectFileOfANodeRootRefusesBadPathsBeforeTheNode(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log}
	use := application.NewReadProjectFile(&fakeWorkspaceRoots{root: nodeRoot()}, localSpy{log: log}, node)

	_, escaping := use.Execute(context.Background(), nodeScope(), "../secrets")
	_, empty := use.Execute(context.Background(), nodeScope(), "")

	require.Error(t, escaping)
	require.ErrorIs(t, empty, treeerrors.NotAFile(""))
	assert.Empty(t, log.calls)
}

// A node root with no node reader fails: nothing falls back to this PC.
func TestReadProjectFileOfANodeRootWithoutANodeFails(t *testing.T) {
	log := &callLog{}

	_, err := application.NewReadProjectFile(&fakeWorkspaceRoots{root: nodeRoot()}, localSpy{log: log}, nil).Execute(context.Background(), nodeScope(), "a.txt")

	require.Error(t, err)
	assert.Empty(t, log.calls)
}

// The editor baseline of a node root is the HEAD content the node reports; the empty path has no baseline and asks nothing.
func TestReadProjectFileBaseOfANodeRootReadsHeadThroughTheNode(t *testing.T) {
	log := &callLog{}
	head := "committed"
	node := &nodeSpy{log: log, base: &head}
	use := application.NewReadProjectFileBase(&fakeWorkspaceRoots{root: nodeRoot()}, localSpy{log: log}, node)

	content, err := use.Execute(context.Background(), nodeScope(), "a.txt")
	require.NoError(t, err)
	require.NotNil(t, content)
	assert.Equal(t, "committed", *content)

	none, err := use.Execute(context.Background(), nodeScope(), "")
	require.NoError(t, err)
	assert.Nil(t, none)
	assert.Equal(t, []string{"node.base(task:" + nodeTask.ID().String() + ",a.txt)"}, log.calls)
}

// An image of a node root is checked and read through the node. A file that is not an image is refused before the node.
func TestReadProjectImageOfANodeRootChecksAndReadsThroughTheNode(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log, image: models.ProjectImage{Content: []byte{1}}}
	use := application.NewReadProjectImage(&fakeWorkspaceRoots{root: nodeRoot()}, localSpy{log: log}, node)

	require.ErrorIs(t, use.Check(context.Background(), nodeScope(), "notes.txt"), treeerrors.NotAFile("notes.txt"))
	require.NoError(t, use.Check(context.Background(), nodeScope(), "pic.png"))
	image, err := use.Execute(context.Background(), nodeScope(), "pic.png")

	require.NoError(t, err)
	assert.Equal(t, "image/png", image.ContentType)
	assert.Equal(t, []byte{1}, image.Content)
	task := "task:" + nodeTask.ID().String()
	assert.Equal(t, []string{"node.checkImage(" + task + ",pic.png)", "node.readImage(" + task + ",pic.png)"}, log.calls)
}

// The git panel of a node root lists the changes the node reports.
func TestListProjectGitChangesOfANodeRootReadsThroughTheNode(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log, changes: []models.GitChange{{Path: "a.txt", Kind: models.GitChangeModified, Unstaged: true}}}

	changes, err := application.NewListProjectGitChanges(&fakeWorkspaceRoots{root: nodeRoot()}, localSpy{log: log}, node).Execute(context.Background(), nodeScope())

	require.NoError(t, err)
	assert.Equal(t, node.changes, changes)
	assert.Equal(t, []string{"node.changes(task:" + nodeTask.ID().String() + ")"}, log.calls)
}

// The `@` suggestions of a node root are ranked over the node listing.
func TestSearchProjectFilesOfANodeRootRanksTheNodeListing(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log, files: []string{"docs/readme.md", "src/main.go"}}

	matches, err := application.NewSearchProjectFiles(&fakeWorkspaceRoots{root: nodeRoot()}, localSpy{log: log}, node).Execute(context.Background(), nodeScope(), "main")

	require.NoError(t, err)
	assert.Equal(t, []string{"src/main.go"}, matches)
	assert.Equal(t, []string{"node.files(task:" + nodeTask.ID().String() + ")"}, log.calls)
}

// The content search of a node root is run on the node and its result is returned as the node answered it.
func TestSearchProjectContentOfANodeRootSearchesOnTheNode(t *testing.T) {
	log := &callLog{}
	result := models.ContentResult{Files: []models.ContentFile{{Path: "a.txt", Total: 1}}}
	node := &nodeSpy{log: log, content: result}
	query, err := models.NewContentQuery("needle", false, false, false)
	require.NoError(t, err)

	got, err := application.NewSearchProjectContent(&fakeWorkspaceRoots{root: nodeRoot()}, localSpy{log: log}, node).Execute(context.Background(), nodeScope(), query)

	require.NoError(t, err)
	assert.Equal(t, result, got)
	assert.Equal(t, []string{"node.search(task:" + nodeTask.ID().String() + ")"}, log.calls)
}

// Every change of a node root is refused with the read-only error, and neither the node nor this PC is asked to change
// anything: the worktree of a remote task is changed by its agent only.
func TestEveryWriteOfANodeRootIsRefused(t *testing.T) {
	roots := func() *fakeWorkspaceRoots { return &fakeWorkspaceRoots{root: nodeRoot()} }
	cases := map[string]func(log *callLog) error{
		"stage": func(log *callLog) error {
			return application.NewStageProjectPaths(roots(), localSpy{log: log}).Execute(context.Background(), nodeScope(), []string{"a.txt"})
		},
		"unstage": func(log *callLog) error {
			return application.NewUnstageProjectPaths(roots(), localSpy{log: log}).Execute(context.Background(), nodeScope(), []string{"a.txt"})
		},
		"discard": func(log *callLog) error {
			return application.NewDiscardProjectPaths(roots(), localSpy{log: log}).Execute(context.Background(), nodeScope(), []string{"a.txt"})
		},
		"commit": func(log *callLog) error {
			return application.NewCommitProjectChanges(roots(), localSpy{log: log}).Execute(context.Background(), nodeScope(), "msg")
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			log := &callLog{}

			err := run(log)

			require.ErrorIs(t, err, treeerrors.RemoteReadOnly())
			assert.Empty(t, log.calls)
		})
	}
}

// PRESERVE: a local root keeps its behaviour and never reaches the node, for every operation the node routes or refuses.
func TestLocalRootsNeverReachTheNode(t *testing.T) {
	local := func() *fakeWorkspaceRoots { return &fakeWorkspaceRoots{root: workspaceRoot()} }
	cases := map[string]struct {
		run  func(log *callLog, node *nodeSpy) error
		want string
	}{
		"read": {func(log *callLog, node *nodeSpy) error {
			_, err := application.NewReadProjectFile(local(), localSpy{log: log}, node).Execute(context.Background(), anyScope(), "a.txt")
			return err
		}, "local.read(/tmp/demo,a.txt)"},
		"base": {func(log *callLog, node *nodeSpy) error {
			_, err := application.NewReadProjectFileBase(local(), localSpy{log: log}, node).Execute(context.Background(), anyScope(), "a.txt")
			return err
		}, "local.base(/tmp/demo,a.txt)"},
		"image": {func(log *callLog, node *nodeSpy) error {
			_, err := application.NewReadProjectImage(local(), localSpy{log: log}, node).Execute(context.Background(), anyScope(), "a.png")
			return err
		}, "local.readImage(/tmp/demo,a.png)"},
		"changes": {func(log *callLog, node *nodeSpy) error {
			_, err := application.NewListProjectGitChanges(local(), localSpy{log: log}, node).Execute(context.Background(), anyScope())
			return err
		}, "local.changes(/tmp/demo)"},
		"files": {func(log *callLog, node *nodeSpy) error {
			_, err := application.NewSearchProjectFiles(local(), localSpy{log: log}, node).Execute(context.Background(), anyScope(), "a")
			return err
		}, "local.files(/tmp/demo)"},
		"search": {func(log *callLog, node *nodeSpy) error { return runLocalSearch(log, node, local()) }, "local.search(/tmp/demo)"},
		"save": {func(log *callLog, node *nodeSpy) error {
			return application.NewWriteProjectFile(local(), localSpy{log: log}, node).Execute(context.Background(), anyScope(), "a.txt", "x", models.FileVersion(""), "")
		}, "local.read(/tmp/demo,a.txt) local.write(/tmp/demo,a.txt)"},
		"stage": {func(log *callLog, node *nodeSpy) error {
			return application.NewStageProjectPaths(local(), localSpy{log: log}).Execute(context.Background(), anyScope(), nil)
		}, "local.stage(/tmp/demo)"},
		"unstage": {func(log *callLog, node *nodeSpy) error {
			return application.NewUnstageProjectPaths(local(), localSpy{log: log}).Execute(context.Background(), anyScope(), nil)
		}, "local.unstage(/tmp/demo)"},
		"discard": {func(log *callLog, node *nodeSpy) error {
			return application.NewDiscardProjectPaths(local(), localSpy{log: log}).Execute(context.Background(), anyScope(), []string{"a.txt"})
		}, "local.discard(/tmp/demo)"},
		"commit": {func(log *callLog, node *nodeSpy) error {
			return application.NewCommitProjectChanges(local(), localSpy{log: log}).Execute(context.Background(), anyScope(), "msg")
		}, "local.commit(/tmp/demo)"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			log := &callLog{}
			node := &nodeSpy{log: log}

			require.NoError(t, tc.run(log, node))
			// want lists the calls in order, separated by spaces; a save reads the file it checks before it writes.
			assert.Equal(t, strings.Fields(tc.want), log.calls)
		})
	}
}

// runLocalSearch runs the content search of a root; the query is built with the module's own validation.
func runLocalSearch(log *callLog, node *nodeSpy, roots *fakeWorkspaceRoots) error {
	query, err := models.NewContentQuery("needle", false, false, false)
	if err != nil {
		return fmt.Errorf("build the query: %w", err)
	}
	_, err = application.NewSearchProjectContent(roots, localSpy{log: log}, node).Execute(context.Background(), anyScope(), query)
	return err
}

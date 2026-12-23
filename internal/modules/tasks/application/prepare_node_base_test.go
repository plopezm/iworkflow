package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// fakeNodeBundler records the call and answers with a preset bundle or error.
type fakeNodeBundler struct {
	bundle outbound.NodeBundle
	err    error

	calls    int
	repo     string
	base     string
	tips     []string
	dirAsked string
}

func (f *fakeNodeBundler) BundleBase(_ context.Context, repo string, base string, knownTips []string, dir string) (outbound.NodeBundle, error) {
	f.calls++
	f.repo = repo
	f.base = base
	f.tips = knownTips
	f.dirAsked = dir
	return f.bundle, f.err
}

func TestPrepareNodeBaseReturnsBundleTipAndKind(t *testing.T) {
	tests := []struct {
		name   string
		bundle outbound.NodeBundle
		base   string
	}{
		{
			name:   "remote-tracking base reports origin",
			bundle: outbound.NodeBundle{Path: "/tmp/x/base.bundle", Tip: "aaaa", Kind: outbound.BaseOrigin},
			base:   "origin/develop",
		},
		{
			name:   "local base reports local",
			bundle: outbound.NodeBundle{Path: "/tmp/y/base.bundle", Tip: "bbbb", Kind: outbound.BaseLocal},
			base:   "develop",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			port := &fakeNodeBundler{bundle: tt.bundle}
			repo := application.TaskRepo{RepoPath: "/repos/demo", BaseBranch: tt.base}

			got, err := application.PrepareNodeBase(context.Background(), port, repo, []string{"known"}, "/tmp/owned")

			require.NoError(t, err)
			require.Equal(t, application.PreparedNodeBase{BundlePath: tt.bundle.Path, Tip: tt.bundle.Tip, Kind: tt.bundle.Kind}, got)
		})
	}
}

func TestPrepareNodeBaseForwardsTheRepoBaseTipsAndFolder(t *testing.T) {
	port := &fakeNodeBundler{bundle: outbound.NodeBundle{Path: "/tmp/owned/base.bundle", Tip: "t", Kind: outbound.BaseLocal}}
	repo := application.TaskRepo{RepoPath: "/repos/demo", BaseBranch: "develop"}
	tips := []string{"tip-1", "tip-2"}

	_, err := application.PrepareNodeBase(context.Background(), port, repo, tips, "/tmp/owned")

	require.NoError(t, err)
	require.Equal(t, 1, port.calls)
	require.Equal(t, "/repos/demo", port.repo)
	require.Equal(t, "develop", port.base)
	require.Equal(t, tips, port.tips)
	require.Equal(t, "/tmp/owned", port.dirAsked)
}

func TestPrepareNodeBaseReturnsPortErrorsUnchanged(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "missing base", err: outbound.ErrNodeBaseMissing},
		{name: "refresh failed", err: werrors.NodeBaseRefreshFailed("origin/develop")},
		{name: "empty bundle", err: outbound.ErrNodeBundleEmpty},
		{name: "other failure", err: errors.New("fetch refused")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			port := &fakeNodeBundler{err: tt.err}
			repo := application.TaskRepo{RepoPath: "/repos/demo", BaseBranch: "develop"}

			got, err := application.PrepareNodeBase(context.Background(), port, repo, nil, "/tmp/owned")

			require.ErrorIs(t, err, tt.err)
			require.Equal(t, application.PreparedNodeBase{}, got)
		})
	}
}

func TestPrepareNodeBaseRejectsABlankBaseWithoutCallingThePort(t *testing.T) {
	tests := []struct {
		name string
		repo application.TaskRepo
		dir  string
	}{
		{name: "blank base", repo: application.TaskRepo{RepoPath: "/repos/demo", BaseBranch: "  "}, dir: "/tmp/owned"},
		{name: "blank repo", repo: application.TaskRepo{RepoPath: "", BaseBranch: "develop"}, dir: "/tmp/owned"},
		{name: "blank folder", repo: application.TaskRepo{RepoPath: "/repos/demo", BaseBranch: "develop"}, dir: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			port := &fakeNodeBundler{}

			_, err := application.PrepareNodeBase(context.Background(), port, tt.repo, nil, tt.dir)

			require.Error(t, err)
			require.Equal(t, 0, port.calls)
		})
	}
}

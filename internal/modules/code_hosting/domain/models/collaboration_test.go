package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
)

func TestValidateProjectPathAcceptsOwnerRepoForGitHubAndNamespacesForGitLab(t *testing.T) {
	require.NoError(t, models.ValidateProjectPath(models.GitHub, "acme/app.v2"))
	require.NoError(t, models.ValidateProjectPath(models.GitLab, "acme/app"))
	require.NoError(t, models.ValidateProjectPath(models.GitLab, "group/sub/app"))
}

func TestValidateProjectPathRejectsMalformedPaths(t *testing.T) {
	cases := []struct {
		name     string
		provider models.HostingProvider
		project  string
	}{
		{"empty", models.GitHub, ""},
		{"github without owner", models.GitHub, "repo"},
		{"github with nested groups", models.GitHub, "a/b/c"},
		{"gitlab without namespace", models.GitLab, "repo"},
		{"empty segment", models.GitLab, "a//b"},
		{"dot segment", models.GitLab, "a/../b"},
		{"space", models.GitLab, "a/b c"},
		{"query characters", models.GitLab, "a/b?x=1"},
		{"leading slash", models.GitLab, "/a/b"},
		{"too long", models.GitLab, "a/" + strings.Repeat("b", 300)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := models.ValidateProjectPath(tc.provider, tc.project)
			require.ErrorIs(t, err, codeerrors.InvalidProjectPath(tc.provider, tc.project))
		})
	}
}

func TestNewPageBoundsNumberAndSize(t *testing.T) {
	page, err := models.NewPage(3, 50)
	require.NoError(t, err)
	require.Equal(t, 3, page.Number())
	require.Equal(t, 50, page.Size())

	for _, bad := range [][2]int{{0, 20}, {1, 0}, {1, 51}, {1001, 20}, {-1, 20}} {
		_, err := models.NewPage(bad[0], bad[1])
		require.ErrorIs(t, err, codeerrors.InvalidInput(""), "page %d size %d must be refused", bad[0], bad[1])
	}
}

func TestParseListStateAcceptsOnlyOpenClosedAll(t *testing.T) {
	for _, valid := range []string{"open", "closed", "all"} {
		state, err := models.ParseListState(valid)
		require.NoError(t, err)
		require.Equal(t, valid, string(state))
	}
	_, err := models.ParseListState("merged")
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))
}

func TestNewIssueDraftNeedsATitleOfAtMost255Runes(t *testing.T) {
	draft, err := models.NewIssueDraft("  Bug  ", "body")
	require.NoError(t, err)
	require.Equal(t, "Bug", draft.Title)
	require.Equal(t, "body", draft.Description)

	_, err = models.NewIssueDraft("   ", "")
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))
	_, err = models.NewIssueDraft(strings.Repeat("é", 256), "")
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))
}

func TestValidateCommentBodyRefusesEmptyAndHugeBodies(t *testing.T) {
	require.NoError(t, models.ValidateCommentBody("hola"))
	require.ErrorIs(t, models.ValidateCommentBody(" \n "), codeerrors.InvalidInput(""))
	require.ErrorIs(t, models.ValidateCommentBody(strings.Repeat("x", 65537)), codeerrors.InvalidInput(""))
}

func TestValidateNewMergeRequestChecksBranchesAndTitle(t *testing.T) {
	valid := models.NewMergeRequest{SourceBranch: "iwf/x", TargetBranch: "main", Title: "T", Description: ""}
	require.NoError(t, models.ValidateNewMergeRequest(valid))

	same := valid
	same.TargetBranch = "iwf/x"
	require.ErrorIs(t, models.ValidateNewMergeRequest(same), codeerrors.SameSourceAndTarget(""))

	noTitle := valid
	noTitle.Title = " "
	require.ErrorIs(t, models.ValidateNewMergeRequest(noTitle), codeerrors.InvalidInput(""))

	badBranch := valid
	badBranch.SourceBranch = "bad branch"
	require.ErrorIs(t, models.ValidateNewMergeRequest(badBranch), codeerrors.InvalidInput(""))

	dotDot := valid
	dotDot.TargetBranch = "ma..in"
	require.ErrorIs(t, models.ValidateNewMergeRequest(dotDot), codeerrors.InvalidInput(""))
}

package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/code_hosting/application"
	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
)

// collabFixture wires the fakes for the collaboration use cases: settings for the given providers and one client for both.
func collabFixture(settings ...models.CodeHostSettings) (*fakeClient, *fakeSettingsRepository, *fakeClientFactory) {
	client := &fakeClient{}
	repository := &fakeSettingsRepository{stored: settings}
	return client, repository, &fakeClientFactory{fallback: client}
}

func page(t *testing.T, number int, size int) models.Page {
	t.Helper()
	value, err := models.NewPage(number, size)
	require.NoError(t, err)
	return value
}

func TestCollaborationUseCasesRefuseAnUnconfiguredProvider(t *testing.T) {
	client, repository, clients := collabFixture()
	ctx := context.Background()

	_, err := application.NewListIssues(repository, clients).Execute(ctx, models.GitHub, "acme/app", models.StateOpen, page(t, 1, 20))

	require.ErrorIs(t, err, codeerrors.NotConfigured(models.GitHub))
	require.Empty(t, client.calls, "an unconfigured provider is never called")
}

func TestListIssuesPassesTheStateAndThePageToTheProvider(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))
	client.issues = []models.Issue{{Number: 3, Title: "Bug"}}

	issues, err := application.NewListIssues(repository, clients).Execute(context.Background(), models.GitHub, "acme/app", models.StateClosed, page(t, 2, 10))

	require.NoError(t, err)
	require.Equal(t, []models.Issue{{Number: 3, Title: "Bug"}}, issues)
	require.Equal(t, []string{"ListIssues acme/app closed 2/10"}, client.calls)
}

func TestListIssuesRejectsAnInvalidProjectBeforeCallingTheProvider(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))

	_, err := application.NewListIssues(repository, clients).Execute(context.Background(), models.GitHub, "app", models.StateOpen, page(t, 1, 20))

	require.ErrorIs(t, err, codeerrors.InvalidProjectPath(models.GitHub, "app"))
	require.Empty(t, client.calls)
}

func TestGetRepositoryReadsTheConfiguredProvider(t *testing.T) {
	client, repository, clients := collabFixture(gitlabSettings(t))
	client.repo = models.Repository{Project: "grupo/proyecto", DefaultBranch: "main"}

	repo, err := application.NewGetRepository(repository, clients).Execute(context.Background(), models.GitLab, "grupo/proyecto")

	require.NoError(t, err)
	require.Equal(t, "main", repo.DefaultBranch)
	require.Equal(t, []string{"GetRepository grupo/proyecto"}, client.calls)
}

func TestListRepositoriesPassesThePage(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))
	client.repos = []models.Repository{{Project: "acme/app"}}

	repos, err := application.NewListRepositories(repository, clients).Execute(context.Background(), models.GitHub, page(t, 4, 5))

	require.NoError(t, err)
	require.Equal(t, []models.Repository{{Project: "acme/app"}}, repos)
	require.Equal(t, []string{"ListRepositories 4/5"}, client.calls)
}

func TestGetIssueRefusesNumberZeroWithoutCallingTheProvider(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))

	_, err := application.NewGetIssue(repository, clients).Execute(context.Background(), models.GitHub, "acme/app", 0)

	require.ErrorIs(t, err, codeerrors.InvalidInput(""))
	require.Empty(t, client.calls)
}

func TestCreateIssueSendsTheValidatedDraftAndRefusesABlankTitle(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))
	client.issue = models.Issue{Number: 8}
	ctx := context.Background()

	created, err := application.NewCreateIssue(repository, clients).Execute(ctx, models.GitHub, "acme/app", models.NewIssue{Title: "Nuevo", Description: "cuerpo"})

	require.NoError(t, err)
	require.Equal(t, uint64(8), created.Number)
	require.Equal(t, []models.NewIssue{{Title: "Nuevo", Description: "cuerpo"}}, client.drafts)

	_, err = application.NewCreateIssue(repository, clients).Execute(ctx, models.GitHub, "acme/app", models.NewIssue{Title: "  "})
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))
	require.Len(t, client.drafts, 1, "a blank title never reaches the provider")
}

func TestCommentOnRefusesAnEmptyBodyAndAnUnknownKind(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))
	ctx := context.Background()

	_, err := application.NewCommentOn(repository, clients).Execute(ctx, models.GitHub, "acme/app", models.ThreadIssue, 3, " ")
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))

	_, err = application.NewCommentOn(repository, clients).Execute(ctx, models.GitHub, "acme/app", models.ThreadKind("merge"), 3, "hola")
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))

	require.Empty(t, client.calls)
}

func TestCommentOnPostsToTheRequestedThread(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))
	client.comment = models.Comment{ID: 99}

	comment, err := application.NewCommentOn(repository, clients).Execute(context.Background(), models.GitHub, "acme/app", models.ThreadChange, 7, "hola")

	require.NoError(t, err)
	require.Equal(t, uint64(99), comment.ID)
	require.Equal(t, []string{"CreateComment acme/app change 7"}, client.calls)
	require.Equal(t, []string{"hola"}, client.comments)
}

func TestOpenMergeRequestRefusesTheSameBranchWithoutCallingTheProvider(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))

	_, err := application.NewOpenMergeRequest(repository, clients).Execute(context.Background(), models.GitHub, "acme/app", models.NewMergeRequest{
		SourceBranch: "main", TargetBranch: "main", Title: "T",
	})

	require.ErrorIs(t, err, codeerrors.SameSourceAndTarget(""))
	require.Empty(t, client.created)
}

func TestOpenMergeRequestCreatesTheRequestOnTheProvider(t *testing.T) {
	client, repository, clients := collabFixture(githubSettings(t))
	client.createdMR = mergeRequest(12, "opened")

	change, err := application.NewOpenMergeRequest(repository, clients).Execute(context.Background(), models.GitHub, "acme/app", models.NewMergeRequest{
		SourceBranch: "iwf/x", TargetBranch: "main", Title: "Cambio",
	})

	require.NoError(t, err)
	require.Equal(t, uint64(12), change.IID)
	require.Equal(t, "iwf/x", client.created[0].SourceBranch)
}

func TestReadMergeRequestReturnsTheProviderState(t *testing.T) {
	client, repository, clients := collabFixture(gitlabSettings(t))
	client.mergedMR = mergeRequest(7, "opened")

	change, err := application.NewReadMergeRequest(repository, clients).Execute(context.Background(), models.GitLab, project, 7)

	require.NoError(t, err)
	require.Equal(t, uint64(7), change.IID)
	require.True(t, change.IsOpen())
}

func TestListMergeRequestsReturnsTheChangesOfThePage(t *testing.T) {
	client, repository, clients := collabFixture(gitlabSettings(t))
	client.changes = []models.MergeRequest{mergeRequest(5, "merged")}

	changes, err := application.NewListMergeRequests(repository, clients).Execute(context.Background(), models.GitLab, project, models.StateAll, page(t, 1, 20))

	require.NoError(t, err)
	require.Len(t, changes, 1)
	require.Equal(t, []string{"ListMergeRequests grupo/proyecto all 1/20"}, client.calls)
}

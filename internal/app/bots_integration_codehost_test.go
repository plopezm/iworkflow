package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	botsmodels "iworkflow/internal/modules/bots/domain/models"
	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	codehostapp "iworkflow/internal/modules/code_hosting/application"
	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	codehostmodels "iworkflow/internal/modules/code_hosting/domain/models"
	codehostoutbound "iworkflow/internal/modules/code_hosting/domain/ports/outbound"
	codehostapi "iworkflow/internal/modules/code_hosting/infrastructure/adapters/outbound/api"
	codehostdi "iworkflow/internal/modules/code_hosting/infrastructure/di"
)

const chToken = "tok-secret-123"

// chSettings is an in-memory settings store with the given providers configured.
type chSettings struct {
	stored []codehostmodels.CodeHostSettings
}

func (s *chSettings) Get(_ context.Context, provider codehostmodels.HostingProvider) (*codehostmodels.CodeHostSettings, error) {
	for _, settings := range s.stored {
		if settings.Provider() == provider {
			found := settings
			return &found, nil
		}
	}
	return nil, nil
}

func (s *chSettings) List(_ context.Context) ([]codehostmodels.CodeHostSettings, error) {
	return append([]codehostmodels.CodeHostSettings(nil), s.stored...), nil
}

func (s *chSettings) Save(_ context.Context, _ codehostmodels.CodeHostSettings) error { return nil }

var _ codehostoutbound.CodeHostSettingsRepository = (*chSettings)(nil)

// chServer is a fake provider that answers every request with the given body and records what it saw.
type chServer struct {
	server   *httptest.Server
	mutex    sync.Mutex
	requests []chRequest
}

type chRequest struct {
	method        string
	uri           string
	authorization string
	privateToken  string
	body          string
}

func newChServer(t *testing.T, status int, body string) *chServer {
	t.Helper()
	fake := &chServer{}
	fake.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		raw, _ := io.ReadAll(request.Body)
		fake.mutex.Lock()
		fake.requests = append(fake.requests, chRequest{
			method:        request.Method,
			uri:           request.RequestURI,
			authorization: request.Header.Get("Authorization"),
			privateToken:  request.Header.Get("PRIVATE-TOKEN"),
			body:          string(raw),
		})
		fake.mutex.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = writer.Write([]byte(body))
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (s *chServer) seen() []chRequest {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return append([]chRequest(nil), s.requests...)
}

// chServices builds the code_hosting use cases the adapters use, over the given settings store and the real clients.
func chServices(repository codehostoutbound.CodeHostSettingsRepository) codeHostServices {
	clients := codehostapi.NewClientFactory(codehostapi.NewClientManager())
	return codeHostServices{
		settings:    codehostapp.NewGetCodeHostSettings(repository),
		listRepos:   codehostapp.NewListRepositories(repository, clients),
		getRepo:     codehostapp.NewGetRepository(repository, clients),
		listIssues:  codehostapp.NewListIssues(repository, clients),
		getIssue:    codehostapp.NewGetIssue(repository, clients),
		createIssue: codehostapp.NewCreateIssue(repository, clients),
		listChanges: codehostapp.NewListMergeRequests(repository, clients),
		readChange:  codehostapp.NewReadMergeRequest(repository, clients),
		openChange:  codehostapp.NewOpenMergeRequest(repository, clients),
		comment:     codehostapp.NewCommentOn(repository, clients),
	}
}

func chSettingsFor(t *testing.T, provider codehostmodels.HostingProvider, baseURL string) codehostmodels.CodeHostSettings {
	t.Helper()
	settings, err := codehostmodels.NewCodeHostSettings(provider, baseURL, chToken, false)
	require.NoError(t, err)
	return settings
}

// chIntegrations lists both adapters with the services over one fake server.
func chIntegrations(t *testing.T, server *chServer) (botsoutbound.Integration, botsoutbound.Integration) {
	t.Helper()
	gitHubStore := &chSettings{stored: []codehostmodels.CodeHostSettings{chSettingsFor(t, codehostmodels.GitHub, server.server.URL)}}
	gitLabStore := &chSettings{stored: []codehostmodels.CodeHostSettings{chSettingsFor(t, codehostmodels.GitLab, server.server.URL)}}
	gitHub, err := newGitHubIntegration(chServices(gitHubStore))
	require.NoError(t, err)
	gitLab, err := newGitLabIntegration(chServices(gitLabStore))
	require.NoError(t, err)
	return gitHub, gitLab
}

// chActionNames returns the names of the actions of an adapter.
func chActionNames(integration botsoutbound.Integration) map[string]botsmodels.IntegrationAccess {
	names := map[string]botsmodels.IntegrationAccess{}
	for _, action := range integration.Actions() {
		names[action.Name()] = action.Access()
	}
	return names
}

// chSampleArgs is one valid argument set per action of the GitHub adapter, and per noun of the GitLab one.
func chSampleArgs(action string, noun string) string {
	switch action {
	case "list_repos":
		return `{"page":1,"per_page":5}`
	case "get_repo":
		return `{"project":"acme/app"}`
	case "list_issues", "list_" + noun + "s":
		return `{"project":"acme/app","page":1,"per_page":5}`
	case "get_issue", "get_" + noun:
		return `{"project":"acme/app","number":3}`
	case "create_issue":
		return `{"project":"acme/app","title":"T","description":"d"}`
	case "comment":
		return `{"project":"acme/app","kind":"issue","number":3,"body":"hola"}`
	case "create_" + noun:
		return `{"project":"acme/app","source_branch":"iwf/x","target_branch":"main","title":"T"}`
	}
	return `{}`
}

func TestCodeHostActionsAreExactlyReadAndCollaborate(t *testing.T) {
	gitHub, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))

	require.Equal(t, map[string]botsmodels.IntegrationAccess{
		"list_repos":          botsmodels.AccessRead,
		"get_repo":            botsmodels.AccessRead,
		"list_issues":         botsmodels.AccessRead,
		"get_issue":           botsmodels.AccessRead,
		"create_issue":        botsmodels.AccessWrite,
		"comment":             botsmodels.AccessWrite,
		"list_pull_requests":  botsmodels.AccessRead,
		"get_pull_request":    botsmodels.AccessRead,
		"create_pull_request": botsmodels.AccessWrite,
	}, chActionNames(gitHub))
	require.Equal(t, map[string]botsmodels.IntegrationAccess{
		"list_repos":           botsmodels.AccessRead,
		"get_repo":             botsmodels.AccessRead,
		"list_issues":          botsmodels.AccessRead,
		"get_issue":            botsmodels.AccessRead,
		"create_issue":         botsmodels.AccessWrite,
		"comment":              botsmodels.AccessWrite,
		"list_merge_requests":  botsmodels.AccessRead,
		"get_merge_request":    botsmodels.AccessRead,
		"create_merge_request": botsmodels.AccessWrite,
	}, chActionNames(gitLab))
}

func TestCodeHostActionSchemasAcceptTheirSampleArgumentsAndRefuseUnknownKeys(t *testing.T) {
	gitHub, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))
	for _, integration := range []botsoutbound.Integration{gitHub, gitLab} {
		noun := "pull_request"
		if integration.ID() == "gitlab" {
			noun = "merge_request"
		}
		for _, action := range integration.Actions() {
			sample := json.RawMessage(chSampleArgs(action.Name(), noun))
			require.NoError(t, botsmodels.ValidateActionArguments(action.Schema(), sample), "%s %s", integration.ID(), action.Name())
			unknown := json.RawMessage(`{"project":"acme/app","bogus":1}`)
			require.Error(t, botsmodels.ValidateActionArguments(action.Schema(), unknown), "%s %s must refuse unknown keys", integration.ID(), action.Name())
		}
	}
}

func TestCodeHostResourceNamesTheTargetAndPassesTheScopeGrammar(t *testing.T) {
	gitHub, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))
	allowed := regexp.MustCompile(`^[A-Za-z0-9._/@+-]+$`)
	cases := []struct {
		integration botsoutbound.Integration
		action      string
		args        string
		want        string
	}{
		{gitHub, "create_issue", `{"project":"acme/app","title":"T"}`, "acme/app"},
		{gitHub, "create_pull_request", `{"project":"acme/app","source_branch":"a","target_branch":"b","title":"T"}`, "acme/app"},
		{gitHub, "comment", `{"project":"acme/app","kind":"issue","number":3,"body":"x"}`, "acme/app/issue/3"},
		{gitHub, "comment", `{"project":"acme/app","kind":"pull_request","number":3,"body":"x"}`, "acme/app/pull_request/3"},
		{gitLab, "comment", `{"project":"group/sub/app","kind":"merge_request","number":3,"body":"x"}`, "group/sub/app/merge_request/3"},
	}
	for _, tc := range cases {
		resource, err := tc.integration.Resource(tc.action, json.RawMessage(tc.args))
		require.NoError(t, err)
		require.Equal(t, tc.want, resource)
		require.Regexp(t, allowed, resource)
		_, err = guard.ToolRequestTarget(tc.integration.ID()+"."+tc.action, nil)
		require.Error(t, err, "a scope needs the ':' separator, so the bare action is never a valid scope")
		_, err = guard.ToolRequestTarget("integration:"+tc.integration.ID()+"."+tc.action+":"+resource, []byte(tc.args))
		require.NoError(t, err)
	}
}

func TestCodeHostResourcesOfDifferentTargetsNeverCollide(t *testing.T) {
	gitHub, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))
	targets := []struct {
		integration botsoutbound.Integration
		action      string
		args        string
	}{
		{gitHub, "comment", `{"project":"acme/app","kind":"issue","number":3,"body":"x"}`},
		{gitHub, "comment", `{"project":"acme/app","kind":"issue","number":33,"body":"x"}`},
		{gitHub, "comment", `{"project":"acme/app","kind":"pull_request","number":3,"body":"x"}`},
		{gitHub, "create_issue", `{"project":"acme/app","title":"T"}`},
		{gitHub, "create_issue", `{"project":"acme/other","title":"T"}`},
		{gitLab, "comment", `{"project":"acme/app","kind":"issue","number":3,"body":"x"}`},
		{gitLab, "comment", `{"project":"acme/app","kind":"merge_request","number":3,"body":"x"}`},
		{gitLab, "comment", `{"project":"acme/app/issue","kind":"issue","number":3,"body":"x"}`},
	}
	// The gate scope is integration:<id>.<action>:<resource>, so two targets collide only when all three parts are equal.
	seen := map[string]int{}
	for index, target := range targets {
		resource, err := target.integration.Resource(target.action, json.RawMessage(target.args))
		require.NoError(t, err)
		scope := target.integration.ID() + "." + target.action + ":" + resource
		if previous, collides := seen[scope]; collides {
			t.Fatalf("targets %d and %d share the scope %q", previous, index, scope)
		}
		seen[scope] = index
	}
}

func TestCodeHostResourceRefusesAnInvalidProject(t *testing.T) {
	gitHub, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))
	_, err := gitHub.Resource("create_issue", json.RawMessage(`{"project":"acme","title":"T"}`))
	require.ErrorIs(t, err, codeerrors.InvalidProjectPath(codehostmodels.GitHub, "acme"))
	_, err = gitLab.Resource("comment", json.RawMessage(`{"project":"a/../b","kind":"issue","number":3,"body":"x"}`))
	require.Error(t, err)
	_, err = gitLab.Resource("comment", json.RawMessage(`{"project":"a/b","kind":"issue","number":0,"body":"x"}`))
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))
}

func TestCodeHostSummaryNamesTheWriteAndItsTarget(t *testing.T) {
	gitHub, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))
	summary, err := gitHub.Summary("create_issue", json.RawMessage(`{"project":"acme/app","title":"T"}`))
	require.NoError(t, err)
	require.Equal(t, "Create issue in acme/app", summary)

	summary, err = gitLab.Summary("comment", json.RawMessage(`{"project":"grp/app","kind":"merge_request","number":3,"body":"x"}`))
	require.NoError(t, err)
	require.Equal(t, "Comment on merge_request #3 in grp/app", summary)
}

func TestCodeHostPagingIsBoundedBeforeAnyCall(t *testing.T) {
	server := newChServer(t, 200, `[]`)
	gitHub, _ := chIntegrations(t, server)

	for _, args := range []string{
		`{"project":"acme/app","per_page":500}`,
		`{"project":"acme/app","page":-1}`,
	} {
		_, err := gitHub.Execute(context.Background(), "list_issues", json.RawMessage(args))
		require.Error(t, err, args)
	}
	require.Empty(t, server.seen(), "an out-of-bounds page never reaches the provider")
}

func TestCodeHostNotConfiguredIsNotListedAndNeverCalled(t *testing.T) {
	server := newChServer(t, 200, `[]`)
	gitHub, err := newGitHubIntegration(chServices(&chSettings{}))
	require.NoError(t, err)

	configured, err := gitHub.Configured(context.Background())
	require.NoError(t, err)
	require.False(t, configured)

	secrets, err := gitHub.Secrets(context.Background())
	require.NoError(t, err)
	require.Empty(t, secrets)

	_, err = gitHub.Execute(context.Background(), "get_repo", json.RawMessage(`{"project":"acme/app"}`))
	require.ErrorIs(t, err, codeerrors.NotConfigured(codehostmodels.GitHub))
	require.Empty(t, server.seen())
}

func TestCodeHostSecretsReturnTheTokenAndResultsNeverCarryIt(t *testing.T) {
	server := newChServer(t, 200, `{"full_name":"acme/app","description":"d","default_branch":"main","html_url":"http://x/acme/app","private":false}`)
	gitHub, _ := chIntegrations(t, server)

	secrets, err := gitHub.Secrets(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{chToken}, secrets)

	result, err := gitHub.Execute(context.Background(), "get_repo", json.RawMessage(`{"project":"acme/app"}`))
	require.NoError(t, err)
	require.NotContains(t, result, chToken)
	require.JSONEq(t, `{"project":"acme/app","description":"d","default_branch":"main","web_url":"http://x/acme/app","private":false}`, result)
}

func TestCodeHostUnknownActionIsRefused(t *testing.T) {
	gitHub, _ := chIntegrations(t, newChServer(t, 200, `[]`))
	_, err := gitHub.Execute(context.Background(), "merge_pull_request", json.RawMessage(`{"project":"acme/app","number":1}`))
	require.Error(t, err)
	_, err = gitHub.Resource("merge_pull_request", json.RawMessage(`{"project":"acme/app","number":1}`))
	require.Error(t, err)
}

func TestCodeHostServicesComeFromTheCodeHostingModule(t *testing.T) {
	module := codehostdi.NewModule(codehostdi.Deps{})

	services := codeHostServicesOf(module)
	gitHub, err := newGitHubIntegration(services)

	require.NoError(t, err)
	require.NotNil(t, services.settings)
	require.NotNil(t, services.openChange)
	require.NotNil(t, services.comment)
	require.Equal(t, "github", gitHub.ID())
	require.Len(t, gitHub.Actions(), 9)
}

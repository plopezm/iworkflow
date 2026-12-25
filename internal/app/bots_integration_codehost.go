//nolint:wrapcheck // Use-case and domain errors are returned unwrapped to Execute, which names the provider and the action; their text is user-visible.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	botsmodels "iworkflow/internal/modules/bots/domain/models"
	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	codehostapp "iworkflow/internal/modules/code_hosting/application"
	codehostmodels "iworkflow/internal/modules/code_hosting/domain/models"
	codehostdi "iworkflow/internal/modules/code_hosting/infrastructure/di"
)

// maxCodeHostResourceBytes bounds the resource of a write. It is the same bound the bots apply to every write's resource (the
// integrations' resource grammar allows 128 bytes), so a resource is refused here, before it is asked, and never after the user
// has decided.
const maxCodeHostResourceBytes int = 128

// errCodeHostUnknownAction is returned for an action the adapter does not declare.
var errCodeHostUnknownAction = errors.New("unknown integration action")

// codeHostVerbs are the operations of a code hosting adapter, independent of the provider's vocabulary. The model sees them
// under names that depend on the provider's noun for a pull or merge request (see nameOf).
var codeHostVerbs = []string{
	"list_repos", "get_repo", "list_issues", "get_issue", "create_issue", "comment",
	"list_changes", "get_change", "create_change",
}

// codeHostServices are the code_hosting use cases an adapter maps its actions to. The composition root builds them once.
type codeHostServices struct {
	settings    *codehostapp.GetCodeHostSettings
	listRepos   *codehostapp.ListRepositories
	getRepo     *codehostapp.GetRepository
	listIssues  *codehostapp.ListIssues
	getIssue    *codehostapp.GetIssue
	createIssue *codehostapp.CreateIssue
	listChanges *codehostapp.ListMergeRequests
	readChange  *codehostapp.ReadMergeRequest
	openChange  *codehostapp.OpenMergeRequest
	comment     *codehostapp.CommentOn
}

// codeHostServicesOf takes the use cases the code_hosting module exposes for the integrations.
func codeHostServicesOf(module *codehostdi.Module) codeHostServices {
	return codeHostServices{
		settings:    module.GetSettings,
		listRepos:   module.ListRepositories,
		getRepo:     module.GetRepository,
		listIssues:  module.ListIssues,
		getIssue:    module.GetIssue,
		createIssue: module.CreateIssue,
		listChanges: module.ListMergeRequests,
		readChange:  module.ReadMergeRequest,
		openChange:  module.OpenMergeRequest,
		comment:     module.CommentOn,
	}
}

// codeHostIntegration is one code hosting provider seen by the bots' integrations tool. It maps each typed action to a
// code_hosting use case; it never merges, closes or deletes anything, because no action exposes those use cases.
type codeHostIntegration struct {
	id       string
	name     string
	provider codehostmodels.HostingProvider
	// noun is the provider's word for a pull or merge request, used in the action names ("pull_request" or "merge_request").
	noun     string
	label    string
	services codeHostServices
	actions  []botsmodels.IntegrationAction
}

var _ botsoutbound.Integration = (*codeHostIntegration)(nil)

// newCodeHostIntegration builds the adapter and validates its action definitions.
func newCodeHostIntegration(id string, name string, provider codehostmodels.HostingProvider, noun string, services codeHostServices) (botsoutbound.Integration, error) {
	integration := &codeHostIntegration{
		id:       id,
		name:     name,
		provider: provider,
		noun:     noun,
		// The label is the readable form of the noun: "pull request" or "merge request".
		label:    replaceUnderscores(noun),
		services: services,
	}
	actions, err := integration.buildActions()
	if err != nil {
		return nil, fmt.Errorf("integration %s: %w", id, err)
	}
	integration.actions = actions
	return integration, nil
}

// ID is the stable name the model uses.
func (c *codeHostIntegration) ID() string { return c.id }

// Name is the label the user reads.
func (c *codeHostIntegration) Name() string { return c.name }

// Configured reports whether the provider has a saved URL and token.
func (c *codeHostIntegration) Configured(ctx context.Context) (bool, error) {
	settings, err := c.services.settings.Execute(ctx, c.provider)
	if err != nil {
		return false, fmt.Errorf("%s: %w", c.id, err)
	}
	return settings != nil, nil
}

// Actions returns a copy of the typed actions.
func (c *codeHostIntegration) Actions() []botsmodels.IntegrationAction {
	return append([]botsmodels.IntegrationAction(nil), c.actions...)
}

// Secrets returns the saved token, so the tool removes it from every result and error.
func (c *codeHostIntegration) Secrets(ctx context.Context) ([]string, error) {
	settings, err := c.services.settings.Execute(ctx, c.provider)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.id, err)
	}
	if settings == nil {
		return nil, nil
	}
	return []string{settings.Token()}, nil
}

// Resource names the object a write touches: the project, and for a comment the thread and its number. Two different objects
// never get the same resource, so an "allow always" grant covers only that object.
func (c *codeHostIntegration) Resource(action string, args json.RawMessage) (string, error) {
	verb, ok := c.verbOf(action)
	if !ok {
		return "", fmt.Errorf("%w: %s", errCodeHostUnknownAction, action)
	}
	parsed, err := parseCodeHostArgs(args)
	if err != nil {
		return "", err
	}
	if err := codehostmodels.ValidateProjectPath(c.provider, parsed.Project); err != nil {
		return "", fmt.Errorf("%s: %w", c.id, err)
	}
	resource := parsed.Project
	switch verb {
	case "get_issue", "get_change", "comment":
		if err := codehostmodels.ValidateNumber(parsed.Number); err != nil {
			return "", err
		}
	}
	switch verb {
	case "get_issue":
		resource = c.numbered(resource, "issue", parsed.Number)
	case "get_change":
		resource = c.numbered(resource, c.noun, parsed.Number)
	case "comment":
		segment, err := c.threadSegment(parsed.Kind)
		if err != nil {
			return "", err
		}
		resource = c.numbered(resource, segment, parsed.Number)
	}
	if len(resource) > maxCodeHostResourceBytes {
		return "", fmt.Errorf("%s: the target is too long for an approval", c.id)
	}
	return resource, nil
}

// Summary is the headline of a write, shown with its arguments to the user.
func (c *codeHostIntegration) Summary(action string, args json.RawMessage) (string, error) {
	verb, ok := c.verbOf(action)
	if !ok {
		return "", fmt.Errorf("%w: %s", errCodeHostUnknownAction, action)
	}
	parsed, err := parseCodeHostArgs(args)
	if err != nil {
		return "", err
	}
	switch verb {
	case "create_issue":
		return "Create issue in " + parsed.Project, nil
	case "create_change":
		return fmt.Sprintf("Open %s in %s: %s -> %s", c.label, parsed.Project, parsed.SourceBranch, parsed.TargetBranch), nil
	case "comment":
		return fmt.Sprintf("Comment on %s #%d in %s", parsed.Kind, parsed.Number, parsed.Project), nil
	}
	return fmt.Sprintf("Run %s on %s", action, parsed.Project), nil
}

// Execute runs one action with the arguments the model sent, after the tool has checked them against the schema. Errors name
// the provider and the action; the tool removes the token from them.
func (c *codeHostIntegration) Execute(ctx context.Context, action string, args json.RawMessage) (string, error) {
	verb, ok := c.verbOf(action)
	if !ok {
		return "", fmt.Errorf("%w: %s", errCodeHostUnknownAction, action)
	}
	parsed, err := parseCodeHostArgs(args)
	if err != nil {
		return "", err
	}
	if c.provider == codehostmodels.GitLab {
		if err := refuseGitLabQuickActions(verb, parsed); err != nil {
			return "", fmt.Errorf("%s %s: %w", c.id, action, err)
		}
	}
	result, err := c.run(ctx, verb, parsed)
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", c.id, action, err)
	}
	return result, nil
}

// run dispatches a verb to its use case and renders the answer as JSON for the model.
func (c *codeHostIntegration) run(ctx context.Context, verb string, args codeHostArgs) (string, error) {
	switch verb {
	case "list_repos":
		page, err := pageOf(args)
		if err != nil {
			return "", err
		}
		repos, err := c.services.listRepos.Execute(ctx, c.provider, page)
		if err != nil {
			return "", err
		}
		views := make([]codeHostRepoView, 0, len(repos))
		for _, repo := range repos {
			views = append(views, codeHostRepoView{Project: repo.Project, Description: repo.Description, DefaultBranch: repo.DefaultBranch, WebURL: repo.WebURL, Private: repo.Private})
		}
		return marshalCodeHost(codeHostPage[codeHostRepoView]{Items: views, Page: page.Number(), PerPage: page.Size()})
	case "get_repo":
		repo, err := c.services.getRepo.Execute(ctx, c.provider, args.Project)
		if err != nil {
			return "", err
		}
		return marshalCodeHost(codeHostRepoView{Project: repo.Project, Description: repo.Description, DefaultBranch: repo.DefaultBranch, WebURL: repo.WebURL, Private: repo.Private})
	case "list_issues":
		state, err := stateOf(args)
		if err != nil {
			return "", err
		}
		page, err := pageOf(args)
		if err != nil {
			return "", err
		}
		issues, err := c.services.listIssues.Execute(ctx, c.provider, args.Project, state, page)
		if err != nil {
			return "", err
		}
		views := make([]codeHostIssueView, 0, len(issues))
		for _, issue := range issues {
			views = append(views, issueView(issue))
		}
		return marshalCodeHost(codeHostPage[codeHostIssueView]{Items: views, Page: page.Number(), PerPage: page.Size()})
	case "get_issue":
		issue, err := c.services.getIssue.Execute(ctx, c.provider, args.Project, args.Number)
		if err != nil {
			return "", err
		}
		return marshalCodeHost(issueView(issue))
	case "create_issue":
		issue, err := c.services.createIssue.Execute(ctx, c.provider, args.Project, codehostmodels.NewIssue{Title: args.Title, Description: args.Description})
		if err != nil {
			return "", err
		}
		return marshalCodeHost(issueView(issue))
	case "comment":
		kind, err := c.threadKind(args.Kind)
		if err != nil {
			return "", err
		}
		comment, err := c.services.comment.Execute(ctx, c.provider, args.Project, kind, args.Number, args.Body)
		if err != nil {
			return "", err
		}
		return marshalCodeHost(map[string]any{"id": comment.ID, "kind": args.Kind, "number": args.Number})
	case "list_changes":
		state, err := stateOf(args)
		if err != nil {
			return "", err
		}
		page, err := pageOf(args)
		if err != nil {
			return "", err
		}
		changes, err := c.services.listChanges.Execute(ctx, c.provider, args.Project, state, page)
		if err != nil {
			return "", err
		}
		views := make([]codeHostChangeView, 0, len(changes))
		for _, change := range changes {
			views = append(views, changeView(change))
		}
		return marshalCodeHost(codeHostPage[codeHostChangeView]{Items: views, Page: page.Number(), PerPage: page.Size()})
	case "get_change":
		change, err := c.services.readChange.Execute(ctx, c.provider, args.Project, args.Number)
		if err != nil {
			return "", err
		}
		return marshalCodeHost(changeView(change))
	case "create_change":
		request := codehostmodels.NewMergeRequest{
			SourceBranch: args.SourceBranch,
			TargetBranch: args.TargetBranch,
			Title:        args.Title,
			Description:  args.Description,
		}
		change, err := c.services.openChange.Execute(ctx, c.provider, args.Project, request)
		if err != nil {
			return "", err
		}
		return marshalCodeHost(changeView(change))
	}
	return "", fmt.Errorf("%w: %s", errCodeHostUnknownAction, verb)
}

// nameOf is the action name the model sees for a verb.
func (c *codeHostIntegration) nameOf(verb string) string {
	switch verb {
	case "list_changes":
		return "list_" + c.noun + "s"
	case "get_change":
		return "get_" + c.noun
	case "create_change":
		return "create_" + c.noun
	}
	return verb
}

// verbOf maps an action name back to its verb.
func (c *codeHostIntegration) verbOf(action string) (string, bool) {
	for _, verb := range codeHostVerbs {
		if c.nameOf(verb) == action {
			return verb, true
		}
	}
	return "", false
}

// threadKind maps the kind argument of a comment to the code_hosting thread: "issue" or the provider's noun.
func (c *codeHostIntegration) threadKind(kind string) (codehostmodels.ThreadKind, error) {
	segment, err := c.threadSegment(kind)
	if err != nil {
		return "", err
	}
	if segment == "issue" {
		return codehostmodels.ThreadIssue, nil
	}
	return codehostmodels.ThreadChange, nil
}

// threadSegment validates the kind argument and returns the word that names it in a resource.
func (c *codeHostIntegration) threadSegment(kind string) (string, error) {
	if kind == "issue" || kind == c.noun {
		return kind, nil
	}
	return "", fmt.Errorf("%s: the thread must be issue or %s", c.id, c.noun)
}

// numbered appends "/<segment>/<number>" to a resource.
func (c *codeHostIntegration) numbered(resource string, segment string, number uint64) string {
	return resource + "/" + segment + "/" + strconv.FormatUint(number, 10)
}

// buildActions defines the typed actions the model sees, with their schema.
func (c *codeHostIntegration) buildActions() ([]botsmodels.IntegrationAction, error) {
	properties := codeHostProperties(c.noun, c.label)
	actions := make([]botsmodels.IntegrationAction, 0, len(codeHostVerbs))
	for _, verb := range codeHostVerbs {
		definition := codeHostDefinitionOf(verb, c.label)
		schema, err := codeHostSchema(definition.required, pickProperties(properties, definition.keys...))
		if err != nil {
			return nil, fmt.Errorf("the schema of %s: %w", verb, err)
		}
		action, err := botsmodels.NewIntegrationAction(c.nameOf(verb), definition.description, definition.access, schema)
		if err != nil {
			return nil, err
		}
		actions = append(actions, action)
	}
	return actions, nil
}

// codeHostDefinition is the public contract of one action.
type codeHostDefinition struct {
	description string
	access      botsmodels.IntegrationAccess
	required    []string
	keys        []string
}

// codeHostDefinitionOf is the description, access and arguments of a verb. The label is the readable request noun.
func codeHostDefinitionOf(verb string, label string) codeHostDefinition {
	switch verb {
	case "list_repos":
		return codeHostDefinition{"List one page of the repositories the token can read.", botsmodels.AccessRead, nil, []string{"page", "per_page"}}
	case "get_repo":
		return codeHostDefinition{"Read one repository.", botsmodels.AccessRead, []string{"project"}, []string{"project"}}
	case "list_issues":
		return codeHostDefinition{"List one page of the issues of a project. Pull requests are not included.", botsmodels.AccessRead, []string{"project"}, []string{"project", "state", "page", "per_page"}}
	case "get_issue":
		return codeHostDefinition{"Read one issue of a project.", botsmodels.AccessRead, []string{"project", "number"}, []string{"project", "number"}}
	case "create_issue":
		return codeHostDefinition{"Open an issue in a project. Needs the user's approval; never closes or deletes.", botsmodels.AccessWrite, []string{"project", "title"}, []string{"project", "title", "description"}}
	case "comment":
		return codeHostDefinition{"Comment on an issue or on a " + label + ". Needs the user's approval; never edits or deletes.", botsmodels.AccessWrite, []string{"project", "kind", "number", "body"}, []string{"project", "kind", "number", "body"}}
	case "list_changes":
		return codeHostDefinition{"List one page of the " + label + "s of a project in a state.", botsmodels.AccessRead, []string{"project"}, []string{"project", "state", "page", "per_page"}}
	case "get_change":
		return codeHostDefinition{"Read one " + label + " of a project.", botsmodels.AccessRead, []string{"project", "number"}, []string{"project", "number"}}
	case "create_change":
		return codeHostDefinition{"Open a " + label + " from a branch into another. Needs the user's approval; never merges.", botsmodels.AccessWrite, []string{"project", "source_branch", "target_branch", "title"}, []string{"project", "source_branch", "target_branch", "title", "description"}}
	}
	return codeHostDefinition{}
}

// codeHostProperties are the arguments the actions share, with their JSON Schema.
func codeHostProperties(noun string, label string) map[string]map[string]any {
	return map[string]map[string]any{
		"project":       {"type": "string", "description": "Project: owner/repo on GitHub, namespace/project on GitLab."},
		"number":        {"type": "integer", "description": "Number of the issue or request, from 1."},
		"title":         {"type": "string", "description": "Title, required, at most 255 characters."},
		"description":   {"type": "string", "description": "Body text. May be empty."},
		"body":          {"type": "string", "description": "Comment text, required, at most 65536 bytes."},
		"kind":          {"type": "string", "description": "Thread to comment on: an issue or a " + label + ".", "enum": []string{"issue", noun}},
		"state":         {"type": "string", "description": "Which ones to list: open, closed or all. Default open.", "enum": []string{"open", "closed", "all"}},
		"page":          {"type": "integer", "description": "Page number, from 1. Default 1."},
		"per_page":      {"type": "integer", "description": "Entries per page, from 1 to 50. Default 20."},
		"source_branch": {"type": "string", "description": "Branch with the changes."},
		"target_branch": {"type": "string", "description": "Branch the changes go into."},
	}
}

// pickProperties returns the named properties.
func pickProperties(properties map[string]map[string]any, keys ...string) map[string]map[string]any {
	picked := make(map[string]map[string]any, len(keys))
	for _, key := range keys {
		picked[key] = properties[key]
	}
	return picked
}

// codeHostSchema is the JSON Schema of an action: an object with the required keys and no others.
func codeHostSchema(required []string, properties map[string]map[string]any) (json.RawMessage, error) {
	if required == nil {
		required = []string{}
	}
	raw, err := json.Marshal(map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	})
	if err != nil {
		return nil, fmt.Errorf("encode the schema: %w", err)
	}
	return raw, nil
}

// codeHostArgs is every argument an action may take; each action reads only the ones its schema declares.
type codeHostArgs struct {
	Project      string `json:"project"`
	Number       uint64 `json:"number"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Body         string `json:"body"`
	Kind         string `json:"kind"`
	State        string `json:"state"`
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	Page         int    `json:"page"`
	PerPage      int    `json:"per_page"`
}

// parseCodeHostArgs decodes the arguments. A number that is not a positive integer does not decode.
func parseCodeHostArgs(args json.RawMessage) (codeHostArgs, error) {
	var parsed codeHostArgs
	if err := json.Unmarshal(args, &parsed); err != nil {
		return codeHostArgs{}, fmt.Errorf("the arguments do not match the schema: %w", err)
	}
	return parsed, nil
}

// pageOf reads the paging arguments: page 1 and 20 entries when omitted, and the bounds of codehostmodels.NewPage otherwise.
func pageOf(args codeHostArgs) (codehostmodels.Page, error) {
	number := args.Page
	if number == 0 {
		number = 1
	}
	size := args.PerPage
	if size == 0 {
		size = codehostmodels.DefaultPageSize
	}
	return codehostmodels.NewPage(number, size)
}

// stateOf reads the state argument, open when omitted.
func stateOf(args codeHostArgs) (codehostmodels.ListState, error) {
	if args.State == "" {
		return codehostmodels.StateOpen, nil
	}
	return codehostmodels.ParseListState(args.State)
}

// codeHostRepoView is what the model reads of a repository. It never carries a credential.
type codeHostRepoView struct {
	Project       string `json:"project"`
	Description   string `json:"description"`
	DefaultBranch string `json:"default_branch"`
	WebURL        string `json:"web_url"`
	Private       bool   `json:"private"`
}

// codeHostIssueView is what the model reads of an issue.
type codeHostIssueView struct {
	Number      uint64 `json:"number"`
	Title       string `json:"title"`
	Description string `json:"description"`
	State       string `json:"state"`
	Author      string `json:"author"`
	WebURL      string `json:"web_url"`
}

// codeHostChangeView is what the model reads of a pull or merge request.
type codeHostChangeView struct {
	Number       uint64 `json:"number"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	State        string `json:"state"`
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	WebURL       string `json:"web_url"`
}

// codeHostPage is one bounded page of entries.
type codeHostPage[T any] struct {
	Items   []T `json:"items"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
}

func issueView(issue codehostmodels.Issue) codeHostIssueView {
	return codeHostIssueView{
		Number:      issue.Number,
		Title:       issue.Title,
		Description: issue.Description,
		State:       issue.State,
		Author:      issue.Author,
		WebURL:      issue.WebURL,
	}
}

func changeView(change codehostmodels.MergeRequest) codeHostChangeView {
	return codeHostChangeView{
		Number:       change.IID,
		Title:        change.Title,
		Description:  change.Description,
		State:        change.State,
		SourceBranch: change.SourceBranch,
		TargetBranch: change.TargetBranch,
		WebURL:       change.WebURL,
	}
}

// marshalCodeHost renders a result for the model.
func marshalCodeHost(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode the result: %w", err)
	}
	return string(raw), nil
}

// replaceUnderscores turns "merge_request" into "merge request".
func replaceUnderscores(value string) string {
	out := []rune(value)
	for index, r := range out {
		if r == '_' {
			out[index] = ' '
		}
	}
	return string(out)
}

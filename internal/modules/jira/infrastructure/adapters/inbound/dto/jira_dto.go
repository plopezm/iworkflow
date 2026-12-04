// Package dto holds the data shapes that cross the HTTP boundary of the jira module. Domain models
// never reach the browser: every answer is mapped to one of these structs first.
package dto

import (
	"strings"
	"time"

	"iworkflow/internal/modules/jira/application"
	"iworkflow/internal/modules/jira/domain/models"
)

// ConnectionDTO is the connection as the browser sees it. The token is never part of it.
type ConnectionDTO struct {
	BaseURL            string  `json:"base_url"`
	AcceptInvalidCerts bool    `json:"accept_invalid_certs"`
	LastSyncAt         *string `json:"last_sync_at"`
	LastSyncError      *string `json:"last_sync_error"`
}

// SaveConnectionDTO is the payload of the connection form. A blank token keeps the stored one.
type SaveConnectionDTO struct {
	BaseURL            string `json:"base_url"`
	Token              string `json:"token"`
	AcceptInvalidCerts bool   `json:"accept_invalid_certs"`
}

// IssueFilterDTO is the filter of the issue list. An empty status or state does not filter.
type IssueFilterDTO struct {
	Search     string  `json:"search"`
	Status     *string `json:"status"`
	LocalState *string `json:"local_state"`
}

// IssueDTO is one imported issue.
type IssueDTO struct {
	Key           string   `json:"key"`
	Summary       string   `json:"summary"`
	Description   string   `json:"description"`
	Status        string   `json:"status"`
	IssueType     string   `json:"issue_type"`
	Priority      *string  `json:"priority"`
	Assignee      *string  `json:"assignee"`
	Reporter      *string  `json:"reporter"`
	Labels        []string `json:"labels"`
	EpicKey       *string  `json:"epic_key"`
	ParentKey     *string  `json:"parent_key"`
	URL           string   `json:"url"`
	JiraUpdatedAt string   `json:"jira_updated_at"`
	LocalState    string   `json:"local_state"`
	TaskID        *string  `json:"task_id"`
}

// StatusCountDTO is how many issues of an epic are in one Jira status.
type StatusCountDTO struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

// EpicGroupDTO is an Epic with its child issues. The group without an Epic has the key "none".
type EpicGroupDTO struct {
	Key string `json:"key"`
	// Epic is the imported Epic issue; nil when only its key is known or for the group without Epic.
	Epic     *IssueDTO        `json:"epic"`
	Children []IssueDTO       `json:"children"`
	Done     int              `json:"done"`
	Counts   []StatusCountDTO `json:"counts"`
}

// EpicListDTO is the Jira page grouped by Epic.
type EpicListDTO struct {
	Groups   []EpicGroupDTO `json:"groups"`
	Statuses []string       `json:"statuses"`
	Total    int            `json:"total"`
}

// LaneDTO is one lane of the Jira page.
type LaneDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	JQL       string `json:"jql"`
	IsDefault bool   `json:"is_default"`
	Collapsed bool   `json:"collapsed"`
}

// LaneListingDTO is a lane with its filtered issues and their unfiltered count.
type LaneListingDTO struct {
	Lane   LaneDTO    `json:"lane"`
	Issues []IssueDTO `json:"issues"`
	Total  int        `json:"total"`
}

// IssueListDTO is the whole Jira page.
type IssueListDTO struct {
	Lanes    []LaneListingDTO `json:"lanes"`
	Statuses []string         `json:"statuses"`
	Total    int              `json:"total"`
}

// SavedLaneDTO is a stored lane with the failure of its first sync, if any.
type SavedLaneDTO struct {
	Lane      LaneDTO `json:"lane"`
	SyncError *string `json:"sync_error"`
}

// SyncOutcomeDTO summarises a sync.
type SyncOutcomeDTO struct {
	Total       int      `json:"total"`
	Added       int      `json:"added"`
	FailedLanes []string `json:"failed_lanes"`
	// TruncatedLanes are the lanes with more issues in Jira than the import limit.
	TruncatedLanes []string `json:"truncated_lanes"`
}

// CommentDTO is one comment of an issue.
type CommentDTO struct {
	ID        string `json:"id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

// RemoteLinkDTO is one web link attached to an issue.
type RemoteLinkDTO struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

// RemoteLinksFromDomain maps a slice of domain links.
func RemoteLinksFromDomain(links []models.RemoteLink) []RemoteLinkDTO {
	result := make([]RemoteLinkDTO, 0, len(links))
	for _, l := range links {
		result = append(result, RemoteLinkDTO{URL: l.URL, Title: l.Title})
	}
	return result
}

// TransitionDTO is one status change Jira allows.
type TransitionDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ToStatus string `json:"to_status"`
}

// WorkspaceDTO is a workspace a conversion can target.
type WorkspaceDTO struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	BaseBranch string `json:"base_branch"`
	Path       string `json:"path"`
}

// ConversionBranchDTO is a branch a converted task can start from.
type ConversionBranchDTO struct {
	Name     string `json:"name"`
	IsRemote bool   `json:"is_remote"`
}

// BranchDTO is an alias for ConversionBranchDTO.
type BranchDTO = ConversionBranchDTO

// JiraIssueDTO aliases IssueDTO for presentation consistency.
type JiraIssueDTO = IssueDTO

// JiraCommentDTO aliases CommentDTO for presentation consistency.
type JiraCommentDTO = CommentDTO

// JiraTransitionDTO aliases TransitionDTO for presentation consistency.
type JiraTransitionDTO = TransitionDTO

// ConversionPreparationDTO is what the conversion screen shows before the user confirms.
type ConversionPreparationDTO struct {
	Issue      IssueDTO       `json:"issue"`
	Title      string         `json:"title"`
	Prompt     string         `json:"prompt"`
	Priority   string         `json:"priority"`
	Workspaces []WorkspaceDTO `json:"workspaces"`
	// RelatedProjectIDs are the projects chosen before a failed conversion, kept when the form is shown again.
	RelatedProjectIDs []string `json:"related_project_ids,omitempty"`
	// ProjectIDs and ProjectBaseBranches are the editable projects chosen before a failed conversion, with the base
	// branch of each one, kept when the form is shown again.
	ProjectIDs          []string          `json:"project_ids,omitempty"`
	ProjectBaseBranches map[string]string `json:"project_base_branches,omitempty"`
}

// ConvertIssueDTO is the user-confirmed mapping of an issue onto a task.
type ConvertIssueDTO struct {
	Key               string   `json:"key"`
	WorkspaceID       string   `json:"workspace_id"`
	BaseBranch        *string  `json:"base_branch"`
	Title             string   `json:"title"`
	Prompt            string   `json:"prompt"`
	Priority          string   `json:"priority"`
	StartNow          bool     `json:"start_now"`
	RelatedProjectIDs []string `json:"related_project_ids"`
	// ProjectIDs are the editable projects, in the order chosen; ProjectBaseBranches maps each one to its base branch.
	ProjectIDs          []string          `json:"project_ids"`
	ProjectBaseBranches map[string]string `json:"project_base_branches"`
}

// ConvertedIssueDTO is the created task and the non-fatal problems around it.
type ConvertedIssueDTO struct {
	TaskID     string  `json:"task_id"`
	StartError *string `json:"start_error"`
}

// ConnectionFromDomain maps the stored connection. The token is dropped here, on purpose.
func ConnectionFromDomain(connection models.Connection) ConnectionDTO {
	return ConnectionDTO{
		BaseURL:            connection.BaseURL(),
		AcceptInvalidCerts: connection.AcceptInvalidCerts(),
		LastSyncAt:         formatOptionalTime(connection.LastSyncAt()),
		LastSyncError:      connection.LastSyncError(),
	}
}

// ToSaveInput maps the connection form to the use case input.
func (d SaveConnectionDTO) ToSaveInput() application.SaveConnectionInput {
	return application.SaveConnectionInput{
		BaseURL:            d.BaseURL,
		Token:              d.Token,
		AcceptInvalidCerts: d.AcceptInvalidCerts,
	}
}

// ToDomain maps the filter form to the domain filter. A blank status is no filter.
func (d IssueFilterDTO) ToDomain() models.IssueFilter {
	filter := models.IssueFilter{Search: d.Search}
	if d.Status != nil && strings.TrimSpace(*d.Status) != "" {
		status := *d.Status
		filter.Status = &status
	}
	if d.LocalState != nil {
		state := parseLocalStateStrict(*d.LocalState)
		if state != nil {
			filter.LocalState = state
		}
	}
	return filter
}

// IssueFromDomain maps one issue to its DTO.
func IssueFromDomain(issue models.Issue) IssueDTO {
	remote := issue.Remote
	labels := remote.Labels
	if labels == nil {
		labels = []string{}
	}
	return IssueDTO{
		Key:           remote.Key,
		Summary:       remote.Summary,
		Description:   remote.Description,
		Status:        remote.Status,
		IssueType:     remote.IssueType,
		Priority:      remote.Priority,
		Assignee:      remote.Assignee,
		Reporter:      remote.Reporter,
		Labels:        labels,
		EpicKey:       remote.EpicKey,
		ParentKey:     remote.ParentKey,
		URL:           remote.URL,
		JiraUpdatedAt: remote.JiraUpdatedAt.Format(time.RFC3339),
		LocalState:    issue.LocalState.String(),
		TaskID:        issue.TaskID,
	}
}

// EpicGroupFromDomain maps one epic group.
func EpicGroupFromDomain(group models.EpicGroup) EpicGroupDTO {
	children := make([]IssueDTO, 0, len(group.Children))
	for _, child := range group.Children {
		children = append(children, IssueFromDomain(child))
	}
	counts := make([]StatusCountDTO, 0)
	for _, count := range group.StatusCounts() {
		counts = append(counts, StatusCountDTO{Status: count.Status, Count: count.Count})
	}
	var epic *IssueDTO
	if group.Epic != nil {
		mapped := IssueFromDomain(*group.Epic)
		epic = &mapped
	}
	return EpicGroupDTO{Key: group.Key, Epic: epic, Children: children, Done: group.Done(), Counts: counts}
}

// EpicsFromDomain maps the epic listing.
func EpicsFromDomain(listing application.EpicListing) EpicListDTO {
	groups := make([]EpicGroupDTO, 0, len(listing.Groups))
	for _, group := range listing.Groups {
		groups = append(groups, EpicGroupFromDomain(group))
	}
	return EpicListDTO{Groups: groups, Statuses: listing.Statuses, Total: listing.Total}
}

// LaneFromDomain maps a lane to its DTO.
func LaneFromDomain(lane models.Lane) LaneDTO {
	return LaneDTO{ID: lane.ID, Name: lane.Name, JQL: lane.JQL, IsDefault: lane.IsDefault, Collapsed: lane.Collapsed}
}

// ListingFromDomain maps the Jira page to its DTO.
func ListingFromDomain(listing application.IssueListing) IssueListDTO {
	lanes := make([]LaneListingDTO, 0, len(listing.Lanes))
	for _, lane := range listing.Lanes {
		issues := make([]IssueDTO, 0, len(lane.Issues))
		for _, issue := range lane.Issues {
			issues = append(issues, IssueFromDomain(issue))
		}
		lanes = append(lanes, LaneListingDTO{Lane: LaneFromDomain(lane.Lane), Issues: issues, Total: lane.Total})
	}
	return IssueListDTO{Lanes: lanes, Statuses: listing.Statuses, Total: listing.Total}
}

// SavedLaneFromDomain maps a stored lane and its first sync outcome.
func SavedLaneFromDomain(saved application.SavedLane) SavedLaneDTO {
	return SavedLaneDTO{Lane: LaneFromDomain(saved.Lane), SyncError: saved.SyncError}
}

// SyncOutcomeFromDomain maps the outcome of a sync.
func SyncOutcomeFromDomain(outcome application.SyncOutcome) SyncOutcomeDTO {
	failed := outcome.FailedLanes
	if failed == nil {
		failed = []string{}
	}
	truncated := outcome.TruncatedLanes
	if truncated == nil {
		truncated = []string{}
	}
	return SyncOutcomeDTO{Total: outcome.Total, Added: outcome.Added, FailedLanes: failed, TruncatedLanes: truncated}
}

// CommentFromDomain maps a comment.
func CommentFromDomain(comment models.Comment) CommentDTO {
	return CommentDTO{ID: comment.ID, Author: comment.Author, Body: comment.Body, CreatedAt: comment.CreatedAt.Format(time.RFC3339)}
}

// TransitionFromDomain maps a transition.
func TransitionFromDomain(transition models.Transition) TransitionDTO {
	return TransitionDTO{ID: transition.ID, Name: transition.Name, ToStatus: transition.ToStatus}
}

// PreparationFromDomain maps the conversion screen data.
func PreparationFromDomain(prepared application.ConversionPreparation) ConversionPreparationDTO {
	workspaces := make([]WorkspaceDTO, 0, len(prepared.Workspaces))
	for _, workspace := range prepared.Workspaces {
		workspaces = append(workspaces, WorkspaceDTO{ID: workspace.ID, Name: workspace.Name, BaseBranch: workspace.BaseBranch, Path: workspace.Path})
	}
	return ConversionPreparationDTO{
		Issue:      IssueFromDomain(prepared.Issue),
		Title:      prepared.Draft.Title,
		Prompt:     prepared.Draft.Prompt,
		Priority:   prepared.Draft.Priority.String(),
		Workspaces: workspaces,
	}
}

// ToConversionRequest maps the confirmed mapping. An unknown priority falls back to normal.
func (d ConvertIssueDTO) ToConversionRequest() models.ConversionRequest {
	return models.ConversionRequest{
		Key:               d.Key,
		WorkspaceID:       d.WorkspaceID,
		BaseBranch:        d.BaseBranch,
		Title:             d.Title,
		Prompt:            d.Prompt,
		Priority:          models.ParsePriorityHint(d.Priority),
		StartNow:          d.StartNow,
		RelatedProjectIDs: d.RelatedProjectIDs,
		Projects:          conversionProjects(d.ProjectIDs, d.ProjectBaseBranches),
	}
}

// conversionProjects pairs each editable project id, in order, with its base branch; a project without one starts from
// the base branch of its workspace.
func conversionProjects(ids []string, baseBranches map[string]string) []models.ConversionProject {
	projects := make([]models.ConversionProject, 0, len(ids))
	for _, id := range ids {
		projects = append(projects, models.ConversionProject{WorkspaceID: id, BaseBranch: baseBranches[id]})
	}
	return projects
}

// ConvertedFromDomain maps the conversion result.
func ConvertedFromDomain(converted application.ConvertedIssue) ConvertedIssueDTO {
	return ConvertedIssueDTO{TaskID: converted.TaskID, StartError: converted.StartError}
}

// BranchesFromDomain maps domain branch options to conversion branch DTOs.
func BranchesFromDomain(options []models.BranchOption) []ConversionBranchDTO {
	branches := make([]ConversionBranchDTO, 0, len(options))
	for _, opt := range options {
		branches = append(branches, ConversionBranchDTO{
			Name:     opt.Name,
			IsRemote: opt.Remote,
		})
	}
	return branches
}

// CommentsFromDomain maps a slice of domain comments.
func CommentsFromDomain(comments []models.Comment) []CommentDTO {
	result := make([]CommentDTO, 0, len(comments))
	for _, c := range comments {
		result = append(result, CommentFromDomain(c))
	}
	return result
}

// TransitionsFromDomain maps a slice of domain transitions.
func TransitionsFromDomain(transitions []models.Transition) []TransitionDTO {
	result := make([]TransitionDTO, 0, len(transitions))
	for _, t := range transitions {
		result = append(result, TransitionFromDomain(t))
	}
	return result
}

// parseLocalStateStrict accepts only the three stored states; anything else means no filter.
func parseLocalStateStrict(value string) *models.IssueLocalState {
	for _, state := range []models.IssueLocalState{
		models.IssueLocalStateNew,
		models.IssueLocalStateConverted,
		models.IssueLocalStateIgnored,
	} {
		if state.String() == value {
			return &state
		}
	}
	return nil
}

func formatOptionalTime(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.Format(time.RFC3339)
	return &formatted
}

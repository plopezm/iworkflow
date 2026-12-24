//nolint:wrapcheck // Jira use case errors are returned unwrapped: their text is shown to the user and must stay identical.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	botsapp "iworkflow/internal/modules/bots/application"
)

// Bounds of what one action returns to the model.
const (
	// jiraBotMaxDescriptionRunes caps the description a read returns; the rest is marked as cut.
	jiraBotMaxDescriptionRunes int = 4000
	// jiraBotMaxTransitions caps the transitions a list returns.
	jiraBotMaxTransitions int = 100
)

// Execute runs one action with the arguments the model sent (already checked against the schema). Each action goes through
// its Jira use case, so the same checks and the same connection apply as in the Jira screens.
func (j *jiraBotIntegration) Execute(ctx context.Context, action string, args json.RawMessage) (string, error) {
	switch action {
	case jiraBotActionSearch:
		return j.executeSearch(ctx, args)
	case jiraBotActionRead:
		return j.executeRead(ctx, args)
	case jiraBotActionTransitions:
		return j.executeTransitions(ctx, args)
	case jiraBotActionComment:
		return j.executeComment(ctx, args)
	case jiraBotActionCreate:
		return j.executeCreate(ctx, args)
	case jiraBotActionTransition:
		return j.executeTransition(ctx, args)
	default:
		return "", fmt.Errorf("acción de Jira desconocida: %s", action)
	}
}

type jiraBotIssueLine struct {
	Key       string `json:"key"`
	Summary   string `json:"summary"`
	Status    string `json:"status"`
	IssueType string `json:"issue_type"`
	Priority  string `json:"priority,omitempty"`
	Assignee  string `json:"assignee,omitempty"`
}

func (j *jiraBotIntegration) executeSearch(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		JQL        string `json:"jql"`
		StartAt    int    `json:"start_at"`
		MaxResults int    `json:"max_results"`
	}
	if err := jiraBotDecode(args, &in); err != nil {
		return "", err
	}
	page, err := j.search.Execute(ctx, in.JQL, in.StartAt, in.MaxResults)
	if err != nil {
		return "", err
	}
	lines := make([]jiraBotIssueLine, 0, len(page.Issues))
	for _, issue := range page.Issues {
		lines = append(lines, jiraBotIssueLine{
			Key:       issue.Key,
			Summary:   issue.Summary,
			Status:    issue.Status,
			IssueType: issue.IssueType,
			Priority:  jiraBotText(issue.Priority),
			Assignee:  jiraBotText(issue.Assignee),
		})
	}
	return jiraBotEncode(struct {
		Issues      []jiraBotIssueLine `json:"issues"`
		StartAt     int                `json:"start_at"`
		NextStartAt int                `json:"next_start_at"`
		Total       int                `json:"total"`
		HasMore     bool               `json:"has_more"`
	}{Issues: lines, StartAt: page.StartAt, NextStartAt: page.NextStartAt, Total: page.Total, HasMore: page.HasMore()})
}

func (j *jiraBotIntegration) executeRead(ctx context.Context, args json.RawMessage) (string, error) {
	key, err := jiraBotIssueKey(args)
	if err != nil {
		return "", err
	}
	secrets, err := j.Secrets(ctx)
	if err != nil {
		return "", err
	}
	issue, err := j.read.Execute(ctx, key)
	if err != nil {
		return "", err
	}
	// The description is scrubbed before it is cut, so the cut never leaves part of a credential in the answer.
	description, cut := jiraBotTruncate(botsapp.ScrubResult(secrets, issue.Description), jiraBotMaxDescriptionRunes)
	labels := issue.Labels
	if labels == nil {
		labels = []string{}
	}
	return jiraBotEncode(struct {
		Key            string   `json:"key"`
		Summary        string   `json:"summary"`
		Status         string   `json:"status"`
		IssueType      string   `json:"issue_type"`
		Priority       string   `json:"priority,omitempty"`
		Assignee       string   `json:"assignee,omitempty"`
		Reporter       string   `json:"reporter,omitempty"`
		Labels         []string `json:"labels"`
		Description    string   `json:"description"`
		DescriptionCut bool     `json:"description_cut"`
	}{
		Key:            issue.Key,
		Summary:        issue.Summary,
		Status:         issue.Status,
		IssueType:      issue.IssueType,
		Priority:       jiraBotText(issue.Priority),
		Assignee:       jiraBotText(issue.Assignee),
		Reporter:       jiraBotText(issue.Reporter),
		Labels:         labels,
		Description:    description,
		DescriptionCut: cut,
	})
}

func (j *jiraBotIntegration) executeTransitions(ctx context.Context, args json.RawMessage) (string, error) {
	key, err := jiraBotIssueKey(args)
	if err != nil {
		return "", err
	}
	transitions, err := j.transitions.Execute(ctx, key)
	if err != nil {
		return "", err
	}
	cut := len(transitions) > jiraBotMaxTransitions
	if cut {
		transitions = transitions[:jiraBotMaxTransitions]
	}
	type line struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		ToStatus string `json:"to_status"`
	}
	lines := make([]line, 0, len(transitions))
	for _, transition := range transitions {
		lines = append(lines, line{ID: transition.ID, Name: transition.Name, ToStatus: transition.ToStatus})
	}
	return jiraBotEncode(struct {
		Key         string `json:"key"`
		Transitions []line `json:"transitions"`
		Cut         bool   `json:"cut"`
	}{Key: key, Transitions: lines, Cut: cut})
}

func (j *jiraBotIntegration) executeComment(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Key  string `json:"key"`
		Body string `json:"body"`
	}
	if err := jiraBotDecode(args, &in); err != nil {
		return "", err
	}
	if err := j.comment.Execute(ctx, in.Key, in.Body); err != nil {
		return "", err
	}
	return jiraBotEncode(struct {
		Key       string `json:"key"`
		Commented bool   `json:"commented"`
	}{Key: in.Key, Commented: true})
}

func (j *jiraBotIntegration) executeCreate(ctx context.Context, args json.RawMessage) (string, error) {
	draft, err := jiraBotDraft(args)
	if err != nil {
		return "", err
	}
	key, err := j.create.Execute(ctx, draft)
	if err != nil {
		return "", err
	}
	return jiraBotEncode(struct {
		Key string `json:"key"`
	}{Key: key})
}

func (j *jiraBotIntegration) executeTransition(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Key          string `json:"key"`
		TransitionID string `json:"transition_id"`
	}
	if err := jiraBotDecode(args, &in); err != nil {
		return "", err
	}
	if err := j.transition.Execute(ctx, in.Key, in.TransitionID); err != nil {
		return "", err
	}
	return jiraBotEncode(struct {
		Key          string `json:"key"`
		TransitionID string `json:"transition_id"`
		Transitioned bool   `json:"transitioned"`
	}{Key: in.Key, TransitionID: in.TransitionID, Transitioned: true})
}

// jiraBotText dereferences an optional Jira field; a missing one is the empty text.
func jiraBotText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// jiraBotTruncate keeps at most limit characters and reports whether it cut the text.
func jiraBotTruncate(text string, limit int) (string, bool) {
	if utf8.RuneCountInString(text) <= limit {
		return text, false
	}
	runes := []rune(text)
	return string(runes[:limit]), true
}

// jiraBotEncode renders a result as JSON for the model.
func jiraBotEncode(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("codificar el resultado de Jira: %w", err)
	}
	return string(raw), nil
}

package dto

import (
	"fmt"
	"net/http"
	"strings"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// BotForm is the form of the bot editor. Toolsets are the values of the checked boxes, Status is "active" or "paused"
// (empty means active). The text the user typed is kept as sent: the use case validates it.
type BotForm struct {
	Name                string
	SystemPrompt        string
	ChatProviderID      string
	ChatModel           string
	Effort              string
	EmbeddingProviderID string
	EmbeddingModel      string
	Workdir             string
	Toolsets            []string
	Status              string
	// Workspaces are the ids of the workspaces ticked as visible; WorkspacesWrite are those ticked as writable.
	Workspaces      []string
	WorkspacesWrite []string
}

// DecodeBotForm reads the bot form of the request. A malformed body and an unknown status are the only errors: every
// other value is for the use case to refuse.
func DecodeBotForm(r *http.Request) (BotForm, error) {
	if err := r.ParseForm(); err != nil {
		return BotForm{}, fmt.Errorf("read the bot form: %w", err)
	}
	form := BotForm{
		Name:                strings.TrimSpace(r.PostForm.Get("name")),
		SystemPrompt:        r.PostForm.Get("system_prompt"),
		ChatProviderID:      strings.TrimSpace(r.PostForm.Get("chat_provider")),
		ChatModel:           strings.TrimSpace(r.PostForm.Get("chat_model")),
		Effort:              strings.TrimSpace(r.PostForm.Get("effort")),
		EmbeddingProviderID: strings.TrimSpace(r.PostForm.Get("embedding_provider")),
		EmbeddingModel:      strings.TrimSpace(r.PostForm.Get("embedding_model")),
		Workdir:             strings.TrimSpace(r.PostForm.Get("workdir")),
		Status:              strings.TrimSpace(r.PostForm.Get("status")),
	}
	for _, toolset := range r.PostForm["toolsets"] {
		if value := strings.TrimSpace(toolset); value != "" {
			form.Toolsets = append(form.Toolsets, value)
		}
	}
	form.Workspaces = trimmedValues(r.PostForm["workspace"])
	form.WorkspacesWrite = trimmedValues(r.PostForm["workspace_write"])
	switch form.Status {
	case "", "active", "paused":
	default:
		return BotForm{}, fmt.Errorf("the status %q is neither active nor paused", form.Status)
	}
	return form, nil
}

// WorkspaceAccess is the assignment the form asks for: each visible workspace, writable only when its write box is ticked as
// well. A write box without its visible box is ignored, so a workspace is never writable without being seen.
func (f BotForm) WorkspaceAccess() ([]models.WorkspaceAccess, error) {
	writable := make(map[string]bool, len(f.WorkspacesWrite))
	for _, id := range f.WorkspacesWrite {
		writable[id] = true
	}
	access := make([]models.WorkspaceAccess, 0, len(f.Workspaces))
	for _, id := range f.Workspaces {
		item, err := models.NewWorkspaceAccess(id, writable[id])
		if err != nil {
			return nil, fmt.Errorf("read the workspace form: %w", err)
		}
		access = append(access, item)
	}
	return access, nil
}

// trimmedValues returns the values without the blank ones, trimmed.
func trimmedValues(values []string) []string {
	var out []string
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// Input is the use case input of the form.
func (f BotForm) Input() application.BotInput {
	toolsets := make([]models.Toolset, 0, len(f.Toolsets))
	for _, toolset := range f.Toolsets {
		toolsets = append(toolsets, models.Toolset(toolset))
	}
	return application.BotInput{
		Name:         f.Name,
		SystemPrompt: f.SystemPrompt,
		Chat:         models.ModelRef{ProviderID: f.ChatProviderID, Model: f.ChatModel},
		Embedding:    models.ModelRef{ProviderID: f.EmbeddingProviderID, Model: f.EmbeddingModel},
		Effort:       models.Effort(f.Effort),
		Workdir:      f.Workdir,
		Toolsets:     toolsets,
		Paused:       f.Status == "paused",
	}
}

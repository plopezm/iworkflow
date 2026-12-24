package dto

import (
	"fmt"
	"net/http"
	"strings"

	"iworkflow/internal/modules/bots/domain/models"
)

// MemoryForm is the form of the memory editor. ID names the memory being edited; empty means a new one. The content is
// kept as typed: the use case validates it.
type MemoryForm struct {
	ID      string
	Content string
}

// DecodeMemoryForm reads the memory form of the request. A malformed body is the only error.
func DecodeMemoryForm(r *http.Request) (MemoryForm, error) {
	if err := r.ParseForm(); err != nil {
		return MemoryForm{}, fmt.Errorf("read the memory form: %w", err)
	}
	return MemoryForm{
		ID:      strings.TrimSpace(r.PostForm.Get("memory_id")),
		Content: r.PostForm.Get("content"),
	}, nil
}

// SkillForm is the form of the markdown skill editor. Original is the name of the stored skill being edited, empty for a
// new one. The text is kept as typed: the use case validates it.
type SkillForm struct {
	Original     string
	Name         string
	Description  string
	Instructions string
}

// DecodeSkillForm reads the skill form of the request. A malformed body is the only error.
func DecodeSkillForm(r *http.Request) (SkillForm, error) {
	if err := r.ParseForm(); err != nil {
		return SkillForm{}, fmt.Errorf("read the skill form: %w", err)
	}
	return SkillForm{
		Original:     strings.TrimSpace(r.PostForm.Get("original")),
		Name:         strings.TrimSpace(r.PostForm.Get("name")),
		Description:  strings.TrimSpace(r.PostForm.Get("description")),
		Instructions: r.PostForm.Get("instructions"),
	}, nil
}

// Spec is the markdown skill the form describes. Only markdown skills are written from the screen.
func (f SkillForm) Spec() models.SkillSpec {
	return models.SkillSpec{
		Name:         f.Name,
		Description:  f.Description,
		Kind:         models.SkillMarkdown,
		Instructions: f.Instructions,
	}
}

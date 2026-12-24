package dto

import (
	"fmt"
	"net/http"
	"strings"

	"iworkflow/internal/modules/bots/application"
)

// ScheduleForm is the form of the schedule editor. ID names the schedule being edited; empty means a new one. The texts and
// the skill names are kept as typed: the use case validates them, and a refused save shows them again.
type ScheduleForm struct {
	ID     string
	Name   string
	Prompt string
	// PromptBase is the digest of the prompt the editor showed, as sent by the form (see models.PromptBase); empty when the
	// form does not send it.
	PromptBase string
	When       string
	Skills     []string
}

// DecodeScheduleForm reads the schedule form of the request. A malformed body is the only error.
func DecodeScheduleForm(r *http.Request) (ScheduleForm, error) {
	if err := r.ParseForm(); err != nil {
		return ScheduleForm{}, fmt.Errorf("read the schedule form: %w", err)
	}
	return ScheduleForm{
		ID:         strings.TrimSpace(r.PostForm.Get("schedule_id")),
		Name:       r.PostForm.Get("name"),
		Prompt:     r.PostForm.Get("prompt"),
		PromptBase: strings.TrimSpace(r.PostForm.Get("prompt_base")),
		When:       r.PostForm.Get("when"),
		Skills:     append([]string(nil), r.PostForm["skills"]...),
	}, nil
}

// Input is the new schedule the form describes.
func (f ScheduleForm) Input() application.ScheduleInput {
	return application.ScheduleInput{Name: f.Name, Prompt: f.Prompt, When: f.When, Skills: f.Skills}
}

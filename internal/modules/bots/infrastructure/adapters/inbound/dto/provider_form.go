// Package dto decodes the forms of the bots screens into the inputs of the use cases.
package dto

import (
	"fmt"
	"net/http"
	"strings"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// ProviderForm is the form of the provider editor. Secret is the value typed in the password field: it is only ever sent
// to the use case, never echoed back to the screen.
type ProviderForm struct {
	ID          string
	Name        string
	Kind        string
	Credential  string
	BaseURL     string
	Secret      string
	ClearSecret bool
}

// DecodeProviderForm reads the provider form of the request. A malformed body is the only error.
func DecodeProviderForm(r *http.Request) (ProviderForm, error) {
	if err := r.ParseForm(); err != nil {
		return ProviderForm{}, fmt.Errorf("read the provider form: %w", err)
	}
	return ProviderForm{
		ID:          strings.TrimSpace(r.PostForm.Get("id")),
		Name:        strings.TrimSpace(r.PostForm.Get("name")),
		Kind:        strings.TrimSpace(r.PostForm.Get("kind")),
		Credential:  strings.TrimSpace(r.PostForm.Get("credential")),
		BaseURL:     strings.TrimSpace(r.PostForm.Get("base_url")),
		Secret:      r.PostForm.Get("secret"),
		ClearSecret: r.PostForm.Get("clear_secret") == "1",
	}, nil
}

// Input is the use case input of the form. An empty Credential keeps the stored kind on update. A subscription provider (Claude
// Code, Codex) has no credential (its CLI keeps the login), and the editor always sends the default key for it, so that default
// is dropped. Any other chosen credential is passed on, so the domain refuses it rather than ignoring the user's choice.
func (f ProviderForm) Input() application.ProviderInput {
	credential := models.CredentialKind(f.Credential)
	if models.IsSubscription(models.ProviderKind(f.Kind)) && (credential == "" || credential == models.CredentialAPIKey) {
		credential = ""
	}
	return application.ProviderInput{
		Name:        f.Name,
		Kind:        models.ProviderKind(f.Kind),
		Credential:  credential,
		BaseURL:     f.BaseURL,
		Secret:      f.Secret,
		ClearSecret: f.ClearSecret,
	}
}

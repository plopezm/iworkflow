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
// Code, Codex) has no key and no base URL (its CLI keeps the login), and the editor hides those fields for it while still
// submitting them, so the form drops them. The editor also always sends the default key kind for it, which is dropped too. Any
// other credential is passed on: a subscription kind has none, so the domain refuses it, and a stored token is never discarded
// silently. The other kinds pass on what the user chose, so the use case and the domain check it.
func (f ProviderForm) Input() application.ProviderInput {
	kind := models.ProviderKind(f.Kind)
	if models.IsSubscription(kind) {
		credential := models.CredentialKind(f.Credential)
		if credential == models.CredentialAPIKey {
			credential = ""
		}
		return application.ProviderInput{Name: f.Name, Kind: kind, Credential: credential}
	}
	return application.ProviderInput{
		Name:        f.Name,
		Kind:        kind,
		Credential:  models.CredentialKind(f.Credential),
		BaseURL:     f.BaseURL,
		Secret:      f.Secret,
		ClearSecret: f.ClearSecret,
	}
}

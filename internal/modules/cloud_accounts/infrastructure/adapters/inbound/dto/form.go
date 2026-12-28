// Package dto maps the forms of the cloud accounts Settings screen to the input of its use cases. A secret goes to the use
// case that stores it in the vault and never into what the screen redraws: Entered carries the fields that are not secrets.
package dto

import (
	"net/url"
	"strconv"
	"strings"

	"iworkflow/internal/modules/cloud_accounts/application"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/presentation/state"
)

// CreateForm is the form that adds an account: the input of the use case, and the password of a password account, which the
// use case that stores passwords takes separately.
type CreateForm struct {
	Input    application.CreateAccountInput
	Password string
}

// CreateFromForm reads the form that adds an account. A port that is not a number reads as 0, which the domain refuses for an
// AD FS account; the other kinds ignore it.
func CreateFromForm(form url.Values) CreateForm {
	port, err := strconv.Atoi(strings.TrimSpace(form.Get("redirect_port")))
	if err != nil {
		port = 0
	}
	return CreateForm{
		Input: application.CreateAccountInput{
			Alias: strings.TrimSpace(form.Get("alias")),
			Kind:  models.Kind(form.Get("kind")),
			Auth:  models.Auth(form.Get("auth")),
			Settings: models.Settings{
				ClientID:     form.Get("client_id"),
				Tenant:       form.Get("tenant"),
				AuthorityURL: form.Get("authority_url"),
				ResourceURI:  form.Get("resource_uri"),
				RedirectPort: port,
				EWSURL:       form.Get("ews_url"),
				UserName:     form.Get("user_name"),
			},
			ClientSecret: form.Get("client_secret"),
		},
		Password: form.Get("password"),
	}
}

// EnteredFromForm reads what the form keeps when it is redrawn. It reads no secret.
func EnteredFromForm(form url.Values) state.Entered {
	return state.Entered{
		Alias:        form.Get("alias"),
		ClientID:     form.Get("client_id"),
		Tenant:       form.Get("tenant"),
		AuthorityURL: form.Get("authority_url"),
		ResourceURI:  form.Get("resource_uri"),
		RedirectPort: form.Get("redirect_port"),
		EWSURL:       form.Get("ews_url"),
		UserName:     form.Get("user_name"),
	}
}

// PasswordFromForm reads the password of a password account, exactly as typed: a password is never trimmed.
func PasswordFromForm(form url.Values) string {
	return form.Get("password")
}

// ClientSecretFromForm reads the client secret of an OAuth account, exactly as typed: a secret is never trimmed.
func ClientSecretFromForm(form url.Values) string {
	return form.Get("client_secret")
}

// BotIDsFromForm reads the bots an account is assigned to: the checked boxes, blank values dropped.
func BotIDsFromForm(form url.Values) []string {
	var ids []string
	for _, raw := range form["bot"] {
		if id := strings.TrimSpace(raw); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

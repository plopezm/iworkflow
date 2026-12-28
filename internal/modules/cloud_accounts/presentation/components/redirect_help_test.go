package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
)

// The setup help names the redirect URI the provider app must register. It must be the same URI the form shows, in every
// language, so a user who copies it from the help registers the URI the client sends.
func TestSetupHelpNamesTheRedirectURIInEveryLanguage(t *testing.T) {
	cases := []struct {
		name string
		msg  i18n.Msg
		want string
	}{
		{name: "google", msg: msgRedirectGoogle, want: "http://127.0.0.1/callback"},
		{name: "microsoft", msg: msgRedirectMicrosoft, want: "http://localhost/callback"},
	}
	for _, tc := range cases {
		for lang, text := range map[string]string{"en": tc.msg.En, "es": tc.msg.Es, "zh": tc.msg.Zh, "de": tc.msg.De, "fr": tc.msg.Fr} {
			assert.Contains(t, text, tc.want, "%s help in %s", tc.name, lang)
		}
	}
	// The AD FS placeholder for the port is translated, so only the scheme and the path are fixed in every language.
	assert.Contains(t, msgRedirectADFS.En, "http://localhost:<port>/callback")
	for lang, text := range map[string]string{"en": msgRedirectADFS.En, "es": msgRedirectADFS.Es, "zh": msgRedirectADFS.Zh, "de": msgRedirectADFS.De, "fr": msgRedirectADFS.Fr} {
		assert.Contains(t, text, "http://localhost:", "adfs help in %s", lang)
		assert.Contains(t, text, "/callback", "adfs help in %s", lang)
	}
}

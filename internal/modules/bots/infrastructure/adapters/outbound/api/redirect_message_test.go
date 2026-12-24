package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// redirectMessage sends one chat call to a source that answers with the status and Location, and returns the error
// text the caller sees. The named targets are never contacted: the test hosts do not even resolve.
func redirectMessage(t *testing.T, status int, location string) string {
	t.Helper()
	source := serve(t, redirectTo(status, func(string) string { return location }))
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, source.URL+"/v1", testSecret)

	err := chatWithClient(t, provider, &http.Client{Timeout: 5 * time.Second}, (&recordingSleeper{}).Sleep)

	var statusErr *berrors.ProviderStatusError
	require.ErrorAs(t, err, &statusErr)
	return err.Error()
}

func TestRedirectMessageNamesTheTargetForEveryLocationForm(t *testing.T) {
	cases := []struct {
		name     string
		location string
		want     string
		notWant  []string
	}{
		{
			name:     "relative location keeps path, drops query",
			location: "/v2/chat?key=queryKEY",
			want:     "/v2/chat",
			notWant:  []string{"queryKEY", "key="},
		},
		{
			name:     "absolute location keeps scheme, host and path",
			location: "https://other.example/v2/x?token=tokQ1",
			want:     "https://other.example/v2/x",
			notWant:  []string{"tokQ1", "token="},
		},
		{
			name:     "protocol-relative location takes the source scheme",
			location: "//other.example:8443/p",
			want:     "http://other.example:8443/p",
		},
		{
			name:     "userinfo and query are never printed",
			location: "https://user:pw123@other.example/p?x=1",
			want:     "https://other.example/p",
			notWant:  []string{"pw123", "user:", "@other", "x=1"},
		},
		{
			name:     "the secret in the path is scrubbed",
			location: "/v1/" + testSecret,
			want:     "/v1/[redacted]",
			notWant:  []string{testSecret},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := redirectMessage(t, http.StatusTemporaryRedirect, tc.location)

			assert.Contains(t, msg, "answered with a redirect")
			assert.Contains(t, msg, "update the base URL of the provider to")
			assert.Contains(t, msg, tc.want)
			for _, bad := range tc.notWant {
				assert.NotContains(t, msg, bad)
			}
		})
	}
}

func TestRedirectMessageSaysWhenLocationIsMissingOrInvalid(t *testing.T) {
	for _, location := range []string{"", "http://[::1"} {
		msg := redirectMessage(t, http.StatusFound, location)

		assert.Contains(t, msg, "answered with a redirect")
		assert.Contains(t, msg, "Location header is missing or invalid")
		assert.Contains(t, msg, "check the base URL of the provider")
	}
}

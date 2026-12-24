package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// formSecret carries what the transforms touch: a slash, a plus, a question mark, a space, the HTML specials, a quote,
// an apostrophe and a non-ASCII rune. Its length is not a multiple of three, so the padded and unpadded base64 differ.
const formSecret = "sk/Test+1?a b<&>\"'é"

var percentEscape = regexp.MustCompile(`%[0-9A-F]{2}`)

// lowerPercentHex lowercases the hex digits of a percent-escaped text, as some encoders do ("%2f" for "/").
func lowerPercentHex(escaped string) string {
	return percentEscape.ReplaceAllStringFunc(escaped, strings.ToLower)
}

// jsonWithoutHTML is the JSON string body of text, escaping only what JSON requires.
func jsonWithoutHTML(text string) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(text)
	encoded := strings.TrimSpace(buf.String())
	return encoded[1 : len(encoded)-1]
}

// TestSecretIsScrubbedInEveryTransformedForm covers the mechanical transforms a server may echo: base64 in four
// variants, Basic auth with an empty or the secret as username, case changes, percent escapes, the JSON slash escape
// and HTML entities. Each echoed form must be replaced whole, with no fragment left.
func TestSecretIsScrubbedInEveryTransformedForm(t *testing.T) {
	forms := []struct {
		name string
		echo string
	}{
		{"base64 standard padded", base64.StdEncoding.EncodeToString([]byte(formSecret))},
		{"base64 url-safe padded", base64.URLEncoding.EncodeToString([]byte(formSecret))},
		{"base64 standard unpadded", base64.RawStdEncoding.EncodeToString([]byte(formSecret))},
		{"base64 url-safe unpadded", base64.RawURLEncoding.EncodeToString([]byte(formSecret))},
		{"basic auth base64 of empty user", "Basic " + base64.StdEncoding.EncodeToString([]byte(":"+formSecret))},
		{"basic auth base64 of secret as user", "Basic " + base64.StdEncoding.EncodeToString([]byte(formSecret+":"))},
		{"basic auth url-safe unpadded", "Basic " + base64.RawURLEncoding.EncodeToString([]byte(":"+formSecret))},
		{"upper-cased", strings.ToUpper(formSecret)},
		{"lower-cased", strings.ToLower(formSecret)},
		{"query-escaped with lowercase hex", lowerPercentHex(url.QueryEscape(formSecret))},
		{"path-escaped (%20)", url.PathEscape(formSecret)},
		{"path-escaped with lowercase hex", lowerPercentHex(url.PathEscape(formSecret))},
		{"json slash escape", strings.ReplaceAll(jsonWithoutHTML(formSecret), "/", `\/`)},
		{"html entities", strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;").Replace(formSecret)},
	}
	for _, tc := range forms {
		t.Run(tc.name, func(t *testing.T) {
			require.NotEqual(t, base64.StdEncoding.EncodeToString([]byte(formSecret)), base64.RawStdEncoding.EncodeToString([]byte(formSecret)), "the fixture must make padding visible")
			server := serve(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusUnauthorized, "bad key "+tc.echo)
			})
			provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", formSecret)

			err := chatSend(t, provider)

			var statusErr *berrors.ProviderStatusError
			require.ErrorAs(t, err, &statusErr)
			assert.Equal(t, "bad key [redacted]", statusErr.Message, "the whole echoed form is replaced")
			assert.NotContains(t, err.Error(), tc.echo)
		})
	}
}

// TestLongSecretIsScrubbedQuickly checks a 4096-byte secret: its raw and base64 forms are replaced, in a sane time. The
// secret has no surrounding space, because models.NewProvider trims it.
func TestLongSecretIsScrubbedQuickly(t *testing.T) {
	secret := strings.Repeat("Ab/+c?d*", 512)
	require.Len(t, secret, 4096)
	echo := "raw=" + secret + " b64=" + base64.StdEncoding.EncodeToString([]byte(secret))
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusUnauthorized, echo)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", secret)

	start := time.Now()
	err := chatSend(t, provider)
	elapsed := time.Since(start)

	var statusErr *berrors.ProviderStatusError
	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, "raw=[redacted] b64=[redacted]", statusErr.Message)
	assert.Less(t, elapsed, 5*time.Second, "scrubbing a 4096-byte secret must not be slow")
}

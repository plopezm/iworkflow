package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestScrubIsSinglePassAndNeverRescansRedactedText(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusUnauthorized, "bad key a")
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "a")

	err := chatSend(t, provider)

	var statusErr *berrors.ProviderStatusError
	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, "b[redacted]d key [redacted]", statusErr.Message, "each occurrence is replaced once")
	assert.NotContains(t, err.Error(), "[red[", "redacted text is never scanned again")
}

// escapeAsJSON writes every rune that is non-ASCII or a quote, <, > or & as \u escapes, the way an encoder does when it
// echoes a secret inside a JSON string. Hex digits are lowercase or uppercase.
func escapeAsJSON(text string, upper bool) string {
	format := `\u%04x`
	if upper {
		format = `\u%04X`
	}
	var b strings.Builder
	for _, r := range text {
		if r < 0x80 && !strings.ContainsRune(`"<>&`, r) {
			b.WriteRune(r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&b, format, unit)
		}
	}
	return b.String()
}

func TestSecretIsScrubbedInEveryUnicodeEscapeForm(t *testing.T) {
	secrets := []string{`q"uo'te`, `<&>x`, `é☃日本`}
	for _, secret := range secrets {
		for _, upper := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s upper=%t", secret, upper), func(t *testing.T) {
				server := serve(t, func(w http.ResponseWriter, r *http.Request) {
					writeJSON(w, http.StatusUnauthorized, "bad key "+escapeAsJSON(secret, upper))
				})
				provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", secret)

				err := chatSend(t, provider)

				var statusErr *berrors.ProviderStatusError
				require.ErrorAs(t, err, &statusErr)
				assert.Equal(t, "bad key [redacted]", statusErr.Message, "the whole escaped secret is replaced, no fragment left")
			})
		}
	}
}

func TestSecretIsScrubbedWhenEncoderEscapesOnlyNonASCII(t *testing.T) {
	// Some encoders (Python's ensure_ascii) escape non-ASCII runes but keep the JSON escape of a quote.
	echo := "bad key " + "\x5cu00e9" + "\x5c\"x"
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusUnauthorized, echo)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", `é"x`)

	err := chatSend(t, provider)

	var statusErr *berrors.ProviderStatusError
	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, "bad key [redacted]", statusErr.Message)
}

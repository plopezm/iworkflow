package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// When the exceptions of a bot cannot be read, its page says so: an unreadable list is not shown as an empty one.
func TestBotPageShowsAFailureWhenItsExceptionsCannotBeRead(t *testing.T) {
	env := screenSetup(t)
	_, err := env.db.ExecContext(context.Background(), "DROP TABLE bot_fetch_exceptions")
	require.NoError(t, err)

	rec := env.do(t, http.MethodGet, "/bots/bot/helper/screen", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "no such table", "the read failure is shown")
	assert.NotContains(t, rec.Body.String(), "No exceptions: the bot reaches no private network.", "an unreadable list is not shown as empty")
}

// The port of an exception is blank (any port) or a whole number from 0 to 65535, spaces around it allowed. Each accepted
// spelling is stored with the port it names.
func TestExceptionPortAcceptedSpellingsAreStoredWithTheirPort(t *testing.T) {
	cases := []struct {
		port string
		want int
		host string
	}{
		{port: "", want: 0, host: "192.168.50.11"},
		{port: " 8080 ", want: 8080, host: "192.168.50.12"},
		{port: "0", want: 0, host: "192.168.50.13"},
		{port: "65535", want: 65535, host: "192.168.50.14"},
	}
	for _, tc := range cases {
		t.Run("port "+tc.port, func(t *testing.T) {
			env := screenSetup(t)
			rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {tc.host}, "port": {tc.port}})
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), "Exception added.")
			stored, err := env.web.ListFetchExceptions(context.Background(), "helper")
			require.NoError(t, err)
			assert.Equal(t, []outbound.FetchException{{Host: tc.host, Port: tc.want}}, stored)
		})
	}
}

// A port that is not a whole number in range is refused on the screen, nothing is stored, and the draft stays in the form.
func TestExceptionPortRefusedSpellingsKeepTheDraft(t *testing.T) {
	for _, port := range []string{"abc", "-1", "65536", "1.5", "8080x", "0x50"} {
		t.Run("port "+port, func(t *testing.T) {
			env := screenSetup(t)
			rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {"192.168.50.20"}, "port": {port}})
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), "The port must be a number from 0 to 65535.")
			assert.Contains(t, rec.Body.String(), `value="192.168.50.20"`, "the host typed stays in the form")
			assert.Contains(t, rec.Body.String(), `value="`+port+`"`, "the port typed stays in the form")
			assert.NotContains(t, rec.Body.String(), "Exception added.")
			stored, err := env.web.ListFetchExceptions(context.Background(), "helper")
			require.NoError(t, err)
			assert.Empty(t, stored)
		})
	}
}

// A refused exception (here the machine itself) keeps the host and the port in the form, so the user can correct them.
func TestRefusedExceptionKeepsTheHostAndPortInTheForm(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {"localhost"}, "port": {"8080"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "invalid fetch exception")
	assert.Contains(t, rec.Body.String(), `value="localhost"`)
	assert.Contains(t, rec.Body.String(), `value="8080"`)
}

// A removal with a port that is not a number is refused on the screen and removes nothing.
func TestDeleteExceptionWithAMalformedPortRemovesNothing(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {"192.168.50.30"}, "port": {"8080"}})
	require.Equal(t, http.StatusOK, rec.Code)

	rec = env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/delete", url.Values{"host": {"192.168.50.30"}, "port": {"abc"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "The port must be a number from 0 to 65535.")
	stored, err := env.web.ListFetchExceptions(context.Background(), "helper")
	require.NoError(t, err)
	assert.Equal(t, []outbound.FetchException{{Host: "192.168.50.30", Port: 8080}}, stored)
}

package preferences_test

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound"
)

// loginScript returns the body of the one inline script of the login page.
func loginScript(t *testing.T, page string) string {
	t.Helper()
	open := regexp.MustCompile(`<script>`).FindStringIndex(page)
	require.NotNil(t, open, "the login page carries an inline script that makes the form update in place")
	rest := page[open[1]:]
	end := strings.Index(rest, "</script>")
	require.GreaterOrEqual(t, end, 0)
	return rest[:end]
}

// The login form is still a native POST: the script only upgrades it, so a client without scripts gets the same form.
func TestLoginPageKeepsTheNativeFormAsTheFallback(t *testing.T) {
	token := newToken(t)
	server := newGuardedServer(t, inbound.NewAccessGuard(token, true))
	page := server.do(t, http.MethodGet, "/hello", "", map[string]string{"Accept": "text/html"})
	require.Equal(t, http.StatusUnauthorized, page.status)
	require.Contains(t, page.body, `<form method="post" action="/access-login">`)
	require.Contains(t, page.body, `<input id="token" name="token" type="password"`)
}

// The page is self-contained: one inline script, no external resource, so nothing outside the guard is reachable before sign-in.
func TestLoginPageLoadsNothingFromOutside(t *testing.T) {
	token := newToken(t)
	server := newGuardedServer(t, inbound.NewAccessGuard(token, true))
	page := server.do(t, http.MethodGet, "/hello", "", map[string]string{"Accept": "text/html"})
	require.Equal(t, 1, strings.Count(page.body, "<script"), "exactly one script element")
	require.NotContains(t, page.body, "<script src")
	require.NotContains(t, page.body, "<link")
	require.NotContains(t, page.body, "src=")
}

// The script sends the form to its own action and never reads or stores the token outside the form.
func TestLoginScriptSubmitsOnlyThroughTheFormAndNeverTouchesStorageOrCookies(t *testing.T) {
	token := newToken(t)
	server := newGuardedServer(t, inbound.NewAccessGuard(token, true))
	page := server.do(t, http.MethodGet, "/hello", "", map[string]string{"Accept": "text/html"})
	script := loginScript(t, page.body)

	require.Contains(t, script, "fetch(form.action", "the request goes to the form's own action")
	require.Contains(t, script, "redirect: 'manual'", "a successful sign-in is not followed by the script itself")
	require.Contains(t, script, "form.submit()", "any answer the script does not expect falls back to the native form")
	for _, forbidden := range []string{"document.cookie", "localStorage", "sessionStorage", "eval(", "Function(", "innerHTML", "http://", "https://", "//"} {
		require.NotContains(t, script, forbidden, "the script must not use %q", forbidden)
	}
}

// Nothing the request carries is reflected into the page: the error page holds no token, the script neither.
func TestLoginPageNeverEchoesATokenIntoTheMarkup(t *testing.T) {
	token := newToken(t)
	server := newGuardedServer(t, inbound.NewAccessGuard(token, true))
	bad := server.do(t, http.MethodPost, "/access-login", "token=typed-by-the-user", map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "text/html",
	})
	require.Equal(t, http.StatusUnauthorized, bad.status)
	require.NotContains(t, bad.body, "typed-by-the-user")
	require.NotContains(t, bad.body, token.Value())
	require.Equal(t, 1, strings.Count(bad.body, "<script"))
}

// TestWriteLoginPageFixture writes the login page the server renders to the path in IWF_LOGIN_PAGE_FIXTURE, so the browser
// check end2end/login_morph_smoke.cjs runs the real markup and script. Without the variable the test is skipped.
func TestWriteLoginPageFixture(t *testing.T) {
	path := os.Getenv("IWF_LOGIN_PAGE_FIXTURE")
	if path == "" {
		t.Skip("set IWF_LOGIN_PAGE_FIXTURE to write the login page fixture")
	}
	token := newToken(t)
	server := newGuardedServer(t, inbound.NewAccessGuard(token, true))
	page := server.do(t, http.MethodGet, "/hello", "", map[string]string{"Accept": "text/html", "Cookie": "iw-lang=es"})
	require.Equal(t, http.StatusUnauthorized, page.status)
	// The answer of a wrong token (the 401 page with the message) is written next to it, as <path>.invalid.
	wrong := server.do(t, http.MethodPost, "/access-login", "token=nope", map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "text/html",
		"Cookie":       "iw-lang=es",
	})
	require.Equal(t, http.StatusUnauthorized, wrong.status)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(page.body), 0o600))
	require.NoError(t, os.WriteFile(path+".invalid", []byte(wrong.body), 0o600))
}

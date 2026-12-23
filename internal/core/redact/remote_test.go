package redact

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Git output can carry a remote URL with its credentials: the userinfo and the token-like query values never reach a log
// line or an error text, and the rest of the text is kept.
func TestRemoteTextHidesURLUserinfoAndTokenQueries(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"userinfo with password":            "fatal: unable to access 'https://deploy:S3cret@git.example.test/r.git/': Could not resolve host",
		"userinfo name only":                "https://octocat@host/x",
		"token query value":                 "https://h/x.git?access_token=QTOK&ref=main",
		"api key before a fragment":         "https://h/x?ref=main&api_key=K1#frag",
		"unescaped slash in password":       "fatal: unable to access 'https://deploy:S3/cret@git.example.test/r.git/': Could not resolve host",
		"scp style user and password":       "fatal: 'deploy:S3cret@git.example.test:org/repo.git' not found",
		"cookie bearer and session":         "https://h/x?cookie=C1&bearer=B1&sessionid=S1&ref=main",
		"no credentials":                    "remote: Password authentication not supported; see https://h/docs",
		"scp style without a password":      "remote: git@github.com:org/repo.git",
		"plain repository":                  "fatal: repository 'https://h/x.git/' not found",
		"quotes in password":                `fatal: unable to access 'https://deploy:S3'cr"et@h/r.git/': no`,
		"quote in scp password":             "fatal: 'deploy:S3'cret@h:org/repo.git' not found",
		"at sign in a token query":          "https://h/x.git?access_token=ab@cd&ref=main",
		"at sign in a token, with userinfo": "https://deploy:p@ss@h/x?token=a@b",
		"question mark in password":         "fatal: unable to access 'https://deploy:S3?cr@h/r.git/': no",
		"slash in password, query":          "https://deploy:S3/cr@h/x?ref=main",
		"at sign in a token and a fragment": "https://h/x?password=p@w#top",
	}
	want := map[string]string{
		"userinfo with password":            "fatal: unable to access 'https://***@git.example.test/r.git/': Could not resolve host",
		"userinfo name only":                "https://***@host/x",
		"token query value":                 "https://h/x.git?access_token=***&ref=main",
		"api key before a fragment":         "https://h/x?ref=main&api_key=***#frag",
		"unescaped slash in password":       "fatal: unable to access 'https://***@git.example.test/r.git/': Could not resolve host",
		"scp style user and password":       "fatal: '***@git.example.test:org/repo.git' not found",
		"cookie bearer and session":         "https://h/x?cookie=***&bearer=***&sessionid=***&ref=main",
		"no credentials":                    "remote: Password authentication not supported; see https://h/docs",
		"scp style without a password":      "remote: git@github.com:org/repo.git",
		"plain repository":                  "fatal: repository 'https://h/x.git/' not found",
		"quotes in password":                "fatal: unable to access 'https://***@h/r.git/': no",
		"quote in scp password":             "fatal: '***@h:org/repo.git' not found",
		"at sign in a token query":          "https://h/x.git?access_token=***&ref=main",
		"at sign in a token, with userinfo": "https://***@h/x?token=***",
		"question mark in password":         "fatal: unable to access 'https://***@h/r.git/': no",
		"slash in password, query":          "https://***@h/x?ref=main",
		"at sign in a token and a fragment": "https://h/x?password=***#top",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, want[name], RemoteText(text))
		})
	}
}

// A URL without a password keeps its host and path when a credential-like query value holds an @. A colon in the path is not
// the colon of a password, and neither is the colon inside the brackets of an IPv6 host.
func TestRemoteTextKeepsACredentialLessURLWithAColonInItsPathOrIPv6Host(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"colon in the path, token query with at": "https://h/path:x?token=ab@cd",
		"IPv6 host, token query with at":         "https://[::1]/x?token=ab@cd",
		"IPv6 host and port, token query":        "https://[::1]:8080/x?token=ab@cd",
		"port, then another query with at":       "https://h:8080?ref=1&key=x@y",
		"digits then fragment in a password":     "https://deploy:12#ab?key=zz@h/r.git",
	}
	want := map[string]string{
		"colon in the path, token query with at": "https://h/path:x?token=***",
		"IPv6 host, token query with at":         "https://[::1]/x?token=***",
		"IPv6 host and port, token query":        "https://[::1]:8080/x?token=***",
		"port, then another query with at":       "https://***",
		"digits then fragment in a password":     "https://***",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, want[name], RemoteText(text))
		})
	}
}

// An scp-style credential in the same word as a URL with a password query is hidden too. The URL redaction keeps the text
// before its scheme, so the scp rule must run on that text as well.
func TestRemoteTextHidesAnScpCredentialJoinedBeforeAPasswordURL(t *testing.T) {
	t.Parallel()
	text := "'deploy:S3cret@h:org/r.git'https://deploy:S3?key=x@h/r.git'"
	require.Equal(t, "'***@h:org/r.git'https://***'", RemoteText(text))
}

// A password that holds a credential-like query name (?key=, &token=) must not show its start: the userinfo of the URL ends
// at the @ that follows the query, so the whole URL after its scheme is hidden. A port, or a query without a password,
// keeps the rest of the URL as before.
func TestRemoteTextHidesAPasswordThatHoldsAQueryName(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"key query inside a password":       "fatal: unable to access 'https://deploy:S3?key=x@h/r.git/': no",
		"token query inside a password":     "https://deploy:S3?token=ab@cd",
		"numeric password, query and at":    "https://deploy:12345?key=x@h/r.git",
		"port then token query with at":     "https://h:8080/x?token=ab@cd",
		"no port and query with at":         "https://h:8080?token=ab@cd",
		"password with a slash and a query": "https://deploy:S/3?key=x@h/r.git",
	}
	want := map[string]string{
		"key query inside a password":       "fatal: unable to access 'https://***': no",
		"token query inside a password":     "https://***",
		"numeric password, query and at":    "https://***",
		"port then token query with at":     "https://h:8080/x?token=***",
		"no port and query with at":         "https://***",
		"password with a slash and a query": "https://***",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, want[name], RemoteText(text))
		})
	}
}

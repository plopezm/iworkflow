package models

import (
	"net/url"
	"regexp"
	"strings"
)

// webAddressInText finds the http and https addresses written in a text. It stops at whitespace and at the quotes and
// brackets that usually close a link, and the punctuation after an address is not part of it.
var webAddressInText = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)

// WebAddress returns the canonical form of an absolute http or https address with a host and no credentials, the form in
// which the bot compares addresses. It reports false for anything else.
func WebAddress(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	return u.String(), true
}

// WebAddressesInText returns the canonical addresses written in a text, in order and without repetition.
func WebAddressesInText(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, found := range webAddressInText.FindAllString(text, -1) {
		found = strings.TrimRight(found, ".,;:!?)]}*")
		canonical, ok := WebAddress(found)
		if !ok || seen[canonical] {
			continue
		}
		seen[canonical] = true
		out = append(out, canonical)
	}
	return out
}

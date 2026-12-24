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
		canonical, ok := WebAddress(trimTrailingPunctuation(found))
		if !ok || seen[canonical] {
			continue
		}
		seen[canonical] = true
		out = append(out, canonical)
	}
	return out
}

// trimTrailingPunctuation drops the punctuation that ends a sentence around an address. A closing bracket is dropped only
// when it does not balance an opening one inside the address, so "Foo_(bar)" keeps its bracket and "(see http://h/a)."
// loses both the period and the bracket that closes the sentence.
func trimTrailingPunctuation(s string) string {
	for s != "" {
		last := s[len(s)-1]
		switch last {
		case '.', ',', ';', ':', '!', '?', '*':
			s = s[:len(s)-1]
		case ')', ']', '}':
			opening := map[byte]string{')': "(", ']': "[", '}': "{"}[last]
			if strings.Count(s, opening) >= strings.Count(s, string(last)) {
				return s
			}
			s = s[:len(s)-1]
		default:
			return s
		}
	}
	return s
}

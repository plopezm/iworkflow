package guard

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// httpDetailSeparator splits the target of an http request into the request itself and the detail a one-time answer covers.
// A URL never holds a raw line break, so the separator cannot be confused with it.
const httpDetailSeparator string = "\n"

// HTTPRequestTarget returns the target of an ActionHTTPRequest request. It is the method and the URL, then the detail of what
// the request sends: the Accept and Content-Type values, and the body by its length and SHA-256, never the body itself.
// A one-time answer covers exactly this target; an answer that allows always takes only the method and the URL (see
// HTTPRequestBase). body is nil for a request without a body.
func HTTPRequestTarget(method string, rawURL string, accept string, contentType string, body *string) string {
	detail := "accept=" + strconv.Quote(accept) + " content-type=" + strconv.Quote(contentType)
	if body == nil {
		detail += " body=none"
	} else {
		sum := sha256.Sum256([]byte(*body))
		detail += fmt.Sprintf(" body=%d bytes sha256=%s", len(*body), hex.EncodeToString(sum[:]))
	}
	return method + " " + rawURL + httpDetailSeparator + detail
}

// GrantTargetFor returns the target a grant stores for the decision on a request with the target. An always answer to an
// http request stores the method and the URL only, so it covers every body and header of them (see Covers); a one-time
// answer stores the whole target. Every other answer stores the target as it is.
func GrantTargetFor(action Action, decision Decision, target string) string {
	if action == ActionHTTPRequest && decision == DecisionAllowAlways {
		return HTTPRequestBase(target)
	}
	if action == ActionTool && decision == DecisionAllowAlways {
		return ToolScopeOf(target)
	}
	return target
}

// HTTPRequestBase returns the method and the URL of an http request target: what an always answer covers.
func HTTPRequestBase(target string) string {
	base, _, _ := strings.Cut(target, httpDetailSeparator)
	return base
}

// HTTPRequestDetail returns the detail of an http request target, or "" when the target has none.
func HTTPRequestDetail(target string) string {
	_, detail, _ := strings.Cut(target, httpDetailSeparator)
	return detail
}

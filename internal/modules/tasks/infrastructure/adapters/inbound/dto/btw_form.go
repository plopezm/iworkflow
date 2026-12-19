package dto

import (
	"fmt"
	"net/http"
)

// maxBtwFormBytes caps the body of the btw form. The domain bounds the question itself; this only keeps a huge body
// out before it is parsed.
const maxBtwFormBytes = 64 << 10

// ParseBtwQuestion reads the message field of the btw form as the browser sent it. The body is capped; the question is
// validated by the domain, so an empty or long question reaches the use case unchanged.
func ParseBtwQuestion(w http.ResponseWriter, r *http.Request) (string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBtwFormBytes)
	if err := r.ParseForm(); err != nil {
		return "", fmt.Errorf("read the btw form: %w", err)
	}
	return r.PostForm.Get("message"), nil
}

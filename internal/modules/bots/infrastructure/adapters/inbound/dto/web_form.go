package dto

import (
	"fmt"
	"net/http"
	"strings"
)

// WebSearchForm is the form of the web search screen. APIKey is the value typed in the password field: it goes only to the
// use case and is never echoed back. An empty key keeps the stored one.
type WebSearchForm struct {
	Provider string
	BaseURL  string
	APIKey   string
	ClearKey bool
}

// DecodeWebSearchForm reads the web search form of the request. A malformed body is the only error.
func DecodeWebSearchForm(r *http.Request) (WebSearchForm, error) {
	if err := r.ParseForm(); err != nil {
		return WebSearchForm{}, fmt.Errorf("read the web search form: %w", err)
	}
	return WebSearchForm{
		Provider: r.PostForm.Get("provider"),
		BaseURL:  r.PostForm.Get("base_url"),
		APIKey:   r.PostForm.Get("api_key"),
		ClearKey: r.PostForm.Get("clear_key") == "1",
	}, nil
}

// ExceptionForm is the form that adds or removes a network exception of a bot. PortText is kept as typed, so a refused
// port is shown again as it was written.
type ExceptionForm struct {
	Host     string
	PortText string
}

// DecodeExceptionForm reads the exception form of the request. A malformed body is the only error.
func DecodeExceptionForm(r *http.Request) (ExceptionForm, error) {
	if err := r.ParseForm(); err != nil {
		return ExceptionForm{}, fmt.Errorf("read the exception form: %w", err)
	}
	return ExceptionForm{Host: r.PostForm.Get("host"), PortText: strings.TrimSpace(r.PostForm.Get("port"))}, nil
}

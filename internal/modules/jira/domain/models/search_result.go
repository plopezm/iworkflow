package models

// SearchPage is one window of a JQL search, for callers that page by themselves (the bot's tools).
type SearchPage struct {
	Issues []RemoteIssue
	// StartAt is the index of the first issue of the window.
	StartAt int
	// Total is the number of issues the search matches on the server.
	Total int
	// NextStartAt is the index to ask for next. It is valid when HasMore is true.
	NextStartAt int
}

// HasMore reports whether the search has issues after this window.
func (p SearchPage) HasMore() bool { return p.NextStartAt < p.Total }

// SearchResult is the answer of one JQL search.
type SearchResult struct {
	Issues []RemoteIssue
	// Truncated is true when Jira has more issues than the import limit let through.
	Truncated bool
}

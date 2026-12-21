package outbound

import "context"

// FetchException lets a bot reach one host that the default block of local and private destinations would refuse. The
// host is compared exactly; a zero port means any port of that host. The domain keeps its own type: the adapter turns
// it into the network guard's rule.
type FetchException struct {
	Host string
	Port int
}

// FetchExceptions lists the exceptions of one bot for web_fetch. A later screen stores them; the default grants none.
type FetchExceptions interface {
	// AllowedFor returns the exceptions of the bot. It never fails: a bot without a list gets none.
	AllowedFor(ctx context.Context, botID string) []FetchException
}

// SearchResult is one hit of a web search: a title, a page address and a short snippet, all as the provider sent them.
type SearchResult struct {
	Title   string
	URL     string
	Snippet string
}

// SearchProvider searches the web. Implementations are interchangeable: SearXNG, Brave, Tavily and Exa.
type SearchProvider interface {
	// Search returns at most limit results for the query. The caller validates limit and query.
	Search(ctx context.Context, query string, limit int) ([]SearchResult, error)
}

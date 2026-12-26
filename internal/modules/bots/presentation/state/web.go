package state

// WebHostID is the element of the web search screen, which every action replaces. It is not the providers host: the two
// tabs can be open together.
const WebHostID = "bots-web"

// WebPath is the web search tab.
const (
	WebPath       = "/bots/web"
	WebSavePath   = "/bots/web/save"
	WebDeletePath = "/bots/web/delete"
	// WebStatusPath answers the state of the managed search instance: the content of WebInstanceID, refreshed by the tab.
	WebStatusPath = "/bots/web/status"
	// WebLocalEnablePath and WebLocalDisablePath turn the managed search instance on and off from the tab.
	WebLocalEnablePath  = "/bots/web/local/enable"
	WebLocalDisablePath = "/bots/web/local/disable"
)

// WebInstanceID is the element that shows the managed search instance. It listens for the refresh and keeps its place: only
// its content is morphed.
const WebInstanceID = "bots-web-instance"

// SearchPhase is where the managed search instance stands, as the tab shows it. It mirrors the phases the app reports.
type SearchPhase string

// The phases the web search tab shows.
const (
	SearchOff        SearchPhase = "off"
	SearchDisabled   SearchPhase = "disabled"
	SearchNotEnabled SearchPhase = "not_enabled"
	SearchInstalling SearchPhase = "installing"
	SearchStarting   SearchPhase = "starting"
	SearchRunning    SearchPhase = "running"
	SearchFailed     SearchPhase = "failed"
)

// SearchInstance is the managed search instance on the screen. URL is set while it runs; Detail only after a failure.
type SearchInstance struct {
	Phase  SearchPhase
	URL    string
	Detail string
}

// Notices of the web search screen and of the network exceptions.
const (
	// NoticeWebSaved confirms a saved web search configuration.
	NoticeWebSaved Notice = "web_saved"
	// NoticeWebDeleted confirms that web search is off.
	NoticeWebDeleted Notice = "web_deleted"
	// NoticeExceptionAdded confirms an added network exception.
	NoticeExceptionAdded Notice = "exception_added"
	// NoticeExceptionDeleted confirms a removed network exception.
	NoticeExceptionDeleted Notice = "exception_deleted"
	// NoticeLocalEnabled confirms that the managed search instance is turned on; it installs when a bot needs it.
	NoticeLocalEnabled Notice = "local_enabled"
	// NoticeLocalDisabled confirms that the managed search instance is turned off.
	NoticeLocalDisabled Notice = "local_disabled"
)

// WebSearchForm is the web search form. The key is never part of it: the field starts empty and HasKey says whether one
// is stored. ClearKey keeps the "remove the stored key" choice of a refused save.
type WebSearchForm struct {
	Configured bool
	Provider   string
	BaseURL    string
	HasKey     bool
	ClearKey   bool
}

// WebScreen is the web search screen with the outcome of the last action and the managed search instance. LocalOn is the
// stored answer to the managed search: the toggle shows it, so it does not wait for the supervisor to read the answer.
type WebScreen struct {
	Settings WebSearchForm
	Instance SearchInstance
	LocalOn  bool
	Notice   Notice
	Failure  string
}

// ExceptionRow is one network exception of a bot. Port is 0 for any port; PortText is the port as the screen shows it.
type ExceptionRow struct {
	Host     string
	Port     int
	PortText string
}

// BotExceptionAddURL is the endpoint that adds an exception to one bot.
func BotExceptionAddURL(id string) string { return botURL(id, "/exceptions/add") }

// BotExceptionDeleteURL is the endpoint that removes an exception of one bot.
func BotExceptionDeleteURL(id string) string { return botURL(id, "/exceptions/delete") }

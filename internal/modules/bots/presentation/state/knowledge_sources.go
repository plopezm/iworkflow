package state

// KnowledgeSourcesID is the id of the sources card of the knowledge tab. Its refresh replaces the card with the same id.
const KnowledgeSourcesID = "bot-knowledge-sources"

// KnowledgePickerID is the id of the picker that adds a source from the server. It sits beside the card, not in it, so a refresh
// of the card never closes it.
const KnowledgePickerID = "bot-knowledge-picker"

// BotKnowledgeSourcesURL is the sources card of one bot.
func BotKnowledgeSourcesURL(id string) string { return botURL(id, "/knowledge/sources") }

// BotKnowledgePickerURL is the picker that adds a file or a folder of the server as a source of one bot.
func BotKnowledgePickerURL(id string) string { return botURL(id, "/knowledge/picker") }

// KnowledgeJobStatus is where a background ingest stands on the card.
type KnowledgeJobStatus string

const (
	// KnowledgeJobRunning is an ingest in progress.
	KnowledgeJobRunning KnowledgeJobStatus = "running"
	// KnowledgeJobDone is an ingest that stored its source.
	KnowledgeJobDone KnowledgeJobStatus = "done"
	// KnowledgeJobFailed is an ingest that stored nothing.
	KnowledgeJobFailed KnowledgeJobStatus = "failed"
)

// KnowledgeSourcesScreen is the sources card of the knowledge tab of one bot: the sources it keeps and the background ingests
// of this run, with the warnings of their reading.
type KnowledgeSourcesScreen struct {
	BotID   string
	Sources []KnowledgeSourceRow
	Jobs    []KnowledgeJobRow
	Failure string
}

// KnowledgeSourceRow is a source the bot keeps: its kind (as the store names it) and its locator.
type KnowledgeSourceRow struct {
	Kind    string
	Locator string
}

// KnowledgeJobRow is one background ingest. Notes are the warnings of the reading and of the store; Err is why it failed.
type KnowledgeJobRow struct {
	Kind    string
	Locator string
	State   KnowledgeJobStatus
	Notes   []string
	Err     string
}

// Running reports whether an ingest of the card is still in progress, which is when the card refreshes itself.
func (s KnowledgeSourcesScreen) Running() bool {
	for _, job := range s.Jobs {
		if job.State == KnowledgeJobRunning {
			return true
		}
	}
	return false
}

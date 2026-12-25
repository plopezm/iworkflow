package state

// BtwStatus is where one btw question stands.
type BtwStatus string

const (
	// BtwStreaming is a turn whose answer is still arriving.
	BtwStreaming BtwStatus = "streaming"
	// BtwDone is a turn that was answered in full.
	BtwDone BtwStatus = "done"
	// BtwFailed is a turn that could not be answered; its Error says why.
	BtwFailed BtwStatus = "failed"
)

// BtwTurnView is one btw question and what came back for it. Answer grows while the turn streams.
type BtwTurnView struct {
	Question string
	Answer   string
	Status   BtwStatus
	Error    string
}

// BtwPath is the route a btw question of the composer is posted to.
func BtwPath(taskID string) string {
	return "/tasks/" + taskID + "/btw"
}

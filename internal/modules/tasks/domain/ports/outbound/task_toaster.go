package outbound

// TaskToaster shows a short message about a terminal-mode task on every open page, as a toast. Showing does not fail.
// The text is already final: the use case has collapsed, prefixed and bounded it.
type TaskToaster interface {
	ShowToast(text string)
}

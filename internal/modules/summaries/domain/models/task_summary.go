package models

import "strings"

// The tags of the summary block the agent ends its final message with. The block is plain text in the agent's
// answer: the summaries module reads it from the saved messages of the task, so no agent run is needed.
const (
	SummaryOpenTag  = "<task_summary>"
	SummaryCloseTag = "</task_summary>"
)

// PromptInstruction is appended to the prompts the user sends to the agent of a task. It asks the agent to end its
// final message with the summary block the work summaries read.
const PromptInstruction = "When you finish this task, end your final message with a summary block: the line " +
	SummaryOpenTag + ", then 3 to 6 one-line bullets that start with \"- \" and describe what you implemented, " +
	"written in the language of the request, then the line " + SummaryCloseTag + ". Write nothing after the closing tag."

// ExtractSummary returns the trimmed content of the last well-formed summary block of text that has content. A block
// is well-formed when its opening tag is followed by a closing tag; an unclosed opening tag is ignored. The boolean
// is false when there is no such block.
func ExtractSummary(text string) (string, bool) {
	end := len(text)
	for {
		closeAt := strings.LastIndex(text[:end], SummaryCloseTag)
		if closeAt < 0 {
			return "", false
		}
		openAt := strings.LastIndex(text[:closeAt], SummaryOpenTag)
		if openAt < 0 {
			return "", false
		}
		if content := strings.TrimSpace(text[openAt+len(SummaryOpenTag) : closeAt]); content != "" {
			return content, true
		}
		// An empty block does not count: the search goes on before it.
		end = openAt
	}
}

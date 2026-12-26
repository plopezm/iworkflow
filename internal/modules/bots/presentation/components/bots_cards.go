package components

import "strings"

// promptLine is the first non-blank line of a system prompt, trimmed: what a bot's card shows of its prompt. It is empty when
// the prompt has no text.
func promptLine(prompt string) string {
	for _, line := range strings.Split(prompt, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

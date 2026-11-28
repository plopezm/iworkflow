package application

import (
	"strings"
	"sync"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
)

const (
	// toastMaxRunes bounds the text of a toast. The agent writes it, so a long one must not fill the page.
	toastMaxRunes = 300
	// toastCoalesceWindow is how long an identical notice of one task is shown only once.
	toastCoalesceWindow = 5 * time.Second
)

// terminalNoticeText is the text of the toast of a notice: its words, single-spaced, prefixed with the title of the
// task when it has one, and bounded to toastMaxRunes (the last rune is the ellipsis). Empty when there is no message.
func terminalNoticeText(title, message string) string {
	text := strings.Join(strings.Fields(message), " ")
	if text == "" {
		return ""
	}
	if taskTitle := strings.Join(strings.Fields(title), " "); taskTitle != "" {
		text = taskTitle + ": " + text
	}
	runes := []rune(text)
	if len(runes) <= toastMaxRunes {
		return text
	}
	return string(runes[:toastMaxRunes-1]) + "…"
}

// noticeCoalescer remembers the last toast of each task that was shown, so a noisy repeat (an idle prompt that
// comes back every few seconds) shows once per window. Only consecutive identical texts coalesce.
type noticeCoalescer struct {
	mu     sync.Mutex
	window time.Duration
	shown  map[models.TaskID]shownToast
}

type shownToast struct {
	text string
	at   time.Time
}

func newNoticeCoalescer(window time.Duration) *noticeCoalescer {
	return &noticeCoalescer{window: window, shown: make(map[models.TaskID]shownToast)}
}

// admit reports whether the text should be shown now, and records it when it is. Entries older than the window are
// dropped on each call, so the map holds only the tasks that showed a toast recently.
func (c *noticeCoalescer) admit(id models.TaskID, text string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for other, last := range c.shown {
		if now.Sub(last.at) >= c.window {
			delete(c.shown, other)
		}
	}
	if last, ok := c.shown[id]; ok && last.text == text {
		return false
	}
	c.shown[id] = shownToast{text: text, at: now}
	return true
}

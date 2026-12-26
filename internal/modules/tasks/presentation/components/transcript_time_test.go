package components

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestTranscriptBodyShowsTheTimeOfMessagesOnly(t *testing.T) {
	at := time.Date(2026, 12, 24, 19, 52, 0, 0, time.Local)
	var html strings.Builder

	require.NoError(t, TranscriptBody("t1", state.Transcript{Items: []state.TranscriptItem{
		state.UserItem{Text: "hi", At: at},
		state.AssistantItem{Text: "hello", At: at},
		state.ToolItem{Name: "bash"},
		state.DialogItem{Resolved: true, At: at},
		state.UserItem{Text: "without time"},
	}}).Render(context.Background(), &html))

	assert.Equal(t, 3, strings.Count(html.String(), `<time class="posit" datetime="`+at.Format(time.RFC3339)+`">24/12 19:52</time>`))
	assert.Equal(t, 3, strings.Count(html.String(), "<time"))
	// Each note closes its bubble, which then closes its transcript item.
	assert.Equal(t, 3, strings.Count(html.String(), "</time></div></div>"))
	assert.Equal(t, 5, strings.Count(html.String(), `class="tr-item"`))
}

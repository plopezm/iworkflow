package components

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// bots_history.js finds an open history with a selector of its own, so the rendered section must keep matching it: else the
// header is never sent and an open history stops refreshing, with every other test still passing.
func TestRenderedHistoryMatchesTheSelectorOfBotsHistoryJS(t *testing.T) {
	js, err := os.ReadFile("../../../../../web/static/js/bots_history.js")
	require.NoError(t, err)
	found := regexp.MustCompile("querySelector\\?\\.\\(`\\[([a-z-]+)\\]\\[id=\"([^\"]*)\\$\\{botId\\}\"\\]`\\)").FindStringSubmatch(string(js))
	require.NotNil(t, found, "the history selector of bots_history.js changed shape")
	attribute, prefix := found[1], found[2]

	html := renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a"}))
	section := regexp.MustCompile(`<section [^>]*>`).FindString(html)
	require.NotEmpty(t, section)
	assert.Contains(t, section, ` id="`+prefix+`bot-a"`)
	assert.Contains(t, strings.Fields(strings.TrimSuffix(section, ">")), attribute)
}

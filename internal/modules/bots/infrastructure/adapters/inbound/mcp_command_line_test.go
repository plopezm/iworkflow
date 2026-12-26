package inbound

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The command line on the screen shows exactly what runs: a word with a space, a quote, a tab or nothing at all is quoted, and a
// plain word is shown as it is, command included.
func TestCommandLineQuotesEveryWordThatIsAmbiguous(t *testing.T) {
	line := commandLine("/opt/my tools/server", []string{"a b", "", `x"y`, "plain", "--k=v", "tab\there"})

	assert.Equal(t, `"/opt/my tools/server" "a b" "" "x\"y" plain --k=v "tab\there"`, line)
}

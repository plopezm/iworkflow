package runtime

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func codePtr(code int32) *int32 { return &code }

func TestStderrTailKeepsTheLastLines(t *testing.T) {
	tail := &stderrTail{}
	for i := 0; i < stderrTailLines+5; i++ {
		tail.add("line " + strings.Repeat("x", i))
	}
	tail.add("   ")

	lines := strings.Split(tail.text(), "\n")

	assert.Len(t, lines, stderrTailLines)
	assert.Equal(t, "line "+strings.Repeat("x", stderrTailLines+4), lines[len(lines)-1])
}

func TestStderrTailTruncatesALongLine(t *testing.T) {
	tail := &stderrTail{}
	tail.add(strings.Repeat("a", stderrLineMax*2))

	assert.LessOrEqual(t, len(tail.text()), stderrLineMax+len("…"))
}

func TestStderrTailTruncatesWithoutSplittingARune(t *testing.T) {
	tail := &stderrTail{}
	// "é" takes two bytes: with one ASCII byte first, the byte limit falls in the middle of a rune.
	tail.add("a" + strings.Repeat("é", stderrLineMax))

	text := tail.text()

	assert.True(t, utf8.ValidString(text), "the kept line must be valid UTF-8")
	assert.True(t, strings.HasSuffix(text, "…"))
	assert.LessOrEqual(t, len(text), stderrLineMax+len("…"))
}

func TestFailureMessage(t *testing.T) {
	tests := []struct {
		name   string
		code   *int32
		stderr string
		want   string
	}{
		{"clean exit", codePtr(0), "noise", ""},
		{"killed by signal", nil, "noise", ""},
		{"command not found", codePtr(127), "sh: gentle-shell: not found", "se esperaba «gentle-shell» en el PATH (código 127):\nsh: gentle-shell: not found"},
		{"not executable", codePtr(126), "", "«gentle-shell» no se puede ejecutar (código 126)"},
		{"other failure with stderr", codePtr(1), "boom", "el agente terminó con error (código 1):\nboom"},
		{"other failure without stderr", codePtr(2), "", "el agente terminó con error (código 2)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := failureMessage("gentle-shell", tt.code, tt.stderr)
			if tt.want == "" {
				assert.Empty(t, got)
				return
			}
			assert.Contains(t, got, tt.want)
		})
	}
}

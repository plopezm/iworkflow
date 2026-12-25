package application

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// git pads the names of a --stat listing to one width, so a short name is followed by several spaces.
func TestCutFileNoteFindsAPaddedStatName(t *testing.T) {
	note := cutFileNote(" a.go              | 2 +-\n much/longer/name.go | 4 ++--\n", "a.go")

	assert.Contains(t, note, "is changed")
}

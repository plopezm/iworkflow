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

func TestCutFileNoteFindsARenamedFileByItsNewName(t *testing.T) {
	for _, stat := range []string{" old.go => new.go | 2 +-\n", " dir/{old.go => new.go} | 2 +-\n"} {
		file := "new.go"
		if stat[1] == 'd' {
			file = "dir/new.go"
		}
		assert.Contains(t, cutFileNote(stat, file), "is changed", stat)
	}
}

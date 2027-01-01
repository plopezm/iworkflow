package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

func TestOpenPathLineReadsTheLineOfAChatPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw  string
		want int
	}{
		{raw: "src/a.go:12", want: 12},
		{raw: "src/a.go:12:4", want: 12},
		{raw: "  src/a.go:7  ", want: 7},
		{raw: "src/a.go", want: 0},
		{raw: "src/a.go:0", want: 0},
		{raw: "src/a.go:x", want: 0},
		{raw: "/tmp/notes:3/a.md", want: 0},
		{raw: "src/a.go:99999999999999999999999", want: 0},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, models.OpenPathLine(tc.raw), tc.raw)
	}
}

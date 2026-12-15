package inbound

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// The panel reads its reload count from the query of the poll request. A missing, negative or malformed
// value must count as zero, so a manual read starts the count again instead of stopping early.
func TestPollOfReadsTheReloadCountAndCountsAnythingElseAsZero(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"missing", "", 0},
		{"other parameters only", "?workspace=ws-1", 0},
		{"empty value", "?poll=", 0},
		{"negative", "?poll=-3", 0},
		{"malformed", "?poll=abc", 0},
		{"fractional", "?poll=1.5", 0},
		{"out of range", "?poll=99999999999999999999999", 0},
		{"zero", "?poll=0", 0},
		{"first automatic reload", "?poll=1", 1},
		{"valid with a workspace", "?workspace=ws-1&poll=7", 7},
		{"last reload under the cap", "?poll=30", 30},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/code-host/tasks/task-1/merge-request"+tt.query, nil)

			require.Equal(t, tt.want, pollOf(req))
		})
	}
}

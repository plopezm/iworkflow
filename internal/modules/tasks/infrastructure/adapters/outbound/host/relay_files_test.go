package host

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// The file calls of a node turn each refusal into the tasks error the editor shows: a route the node lacks needs an update,
// a refusal about the path or the file is the file error, and a node that does not answer is not ready.
func TestNodeFileErrorMapsEachRefusalToItsTasksError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want error
	}{
		{name: "route missing", err: &relayproto.RemoteError{Status: http.StatusNotFound, Code: relayproto.CodeInternal}, want: werrors.ErrNodeNeedsUpdate},
		{name: "invalid path", err: &relayproto.RemoteError{Status: http.StatusBadRequest, Code: relayproto.CodeInvalidPath}, want: werrors.InvalidFilePath("a.go")},
		{name: "outside the worktree", err: &relayproto.RemoteError{Status: http.StatusBadRequest, Code: relayproto.CodeOutsideRoots}, want: werrors.InvalidFilePath("a.go")},
		{name: "not text", err: &relayproto.RemoteError{Status: http.StatusUnprocessableEntity, Code: relayproto.CodeNotText}, want: werrors.FileNotEditable("a.go")},
		{name: "too large", err: &relayproto.RemoteError{Status: http.StatusRequestEntityTooLarge, Code: relayproto.CodeFileTooLarge}, want: werrors.FileNotEditable("a.go")},
		{name: "unreachable", err: errors.New("connection refused"), want: werrors.ErrNodeNotReady},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := nodeFileError("a.go", tt.err)
			assert.ErrorIs(t, got, tt.want)
		})
	}
}

// A refusal the mapping does not know keeps its text in the chain, without becoming one of the file errors.
func TestNodeFileErrorKeepsAnUnknownRefusal(t *testing.T) {
	t.Parallel()
	refusal := &relayproto.RemoteError{Status: http.StatusInternalServerError, Code: relayproto.CodeInternal}

	got := nodeFileError("a.go", fmt.Errorf("wrapped: %w", refusal))

	assert.ErrorIs(t, got, refusal)
	assert.NotErrorIs(t, got, werrors.ErrNodeNeedsUpdate)
}

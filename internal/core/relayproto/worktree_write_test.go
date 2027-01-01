package relayproto_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/relayproto"
)

// A 404 without a protocol body is the router's answer for a route the node does not serve: it is the only refusal that
// means the node needs an update. A refusal the node means, with its own code, is not.
func TestIsRouteMissingOnlyForTheRouterAnswer(t *testing.T) {
	cases := map[string]struct {
		err  error
		want bool
	}{
		"router 404":          {err: &relayproto.RemoteError{Status: http.StatusNotFound, Code: relayproto.CodeInternal, Message: "Not Found"}, want: true},
		"wrapped router 404":  {err: fmt.Errorf("write: %w", &relayproto.RemoteError{Status: http.StatusNotFound, Code: relayproto.CodeInternal}), want: true},
		"coded 404 not_found": {err: &relayproto.RemoteError{Status: http.StatusNotFound, Code: relayproto.CodeNotFound}},
		"coded 404 path":      {err: &relayproto.RemoteError{Status: http.StatusNotFound, Code: relayproto.CodeInvalidPath}},
		"internal 500":        {err: &relayproto.RemoteError{Status: http.StatusInternalServerError, Code: relayproto.CodeInternal}},
		"not a refusal":       {err: errors.New("relay request: connection refused")},
		"no error":            {err: nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, relayproto.IsRouteMissing(tc.err))
		})
	}
}

// The digest of a file is SHA-256 in lower-case hex, the same digest the project_tree module computes for a local file.
func TestFileVersionIsTheSHA256OfTheContent(t *testing.T) {
	assert.Equal(t, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", relayproto.FileVersion(""))
	assert.Equal(t, "3bfc269594ef649228e9a74bab00f042efc91d5acc6fbee31a382e80d42388fe", relayproto.FileVersion("v1"))
}

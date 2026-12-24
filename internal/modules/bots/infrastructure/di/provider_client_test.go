package di_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/infrastructure/di"
)

// TestProviderClientTransportIsAPlainHTTPTransport: the redirect guarantee of api.NewTransport holds only while the
// transport does not follow redirects by itself. The default client's transport is a plain *http.Transport, which never
// does, and it carries no redirect policy of its own.
func TestProviderClientTransportIsAPlainHTTPTransport(t *testing.T) {
	client := di.NewProviderClient()

	transport, ok := client.Transport.(*http.Transport)
	require.True(t, ok, "the provider client uses a plain *http.Transport, got %T", client.Transport)
	assert.NotNil(t, transport.DialContext, "the dial has an explicit timeout")
	assert.Nil(t, client.CheckRedirect, "the redirect refusal is applied by api.NewTransport, not by the default client")
}

package di_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/relay_nodes/infrastructure/di"
)

const bridgedFingerprint string = "aa11bb22cc33dd44ee55ff6600112233445566778899aabbccddeeff00112233"

// bridgedIdentity stands in for the port the composition root bridges to the master identity.
type bridgedIdentity struct {
	fingerprint string
	err         error
}

func (b bridgedIdentity) Fingerprint(context.Context) (string, error) {
	return b.fingerprint, b.err
}

func cardOf(t *testing.T, module *di.Module) *httptest.ResponseRecorder {
	t.Helper()
	router := chi.NewRouter()
	module.Routes(router)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/relay/nodes", nil))
	return rec
}

// The card shows the fingerprint of the identity the composition root bridged to the module through the port.
func TestCardShowsTheFingerprintOfTheBridgedMasterIdentity(t *testing.T) {
	module := di.NewModule(di.Deps{DB: dbtest.New(t), MasterIdentity: bridgedIdentity{fingerprint: bridgedFingerprint}})

	rec := cardOf(t, module)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `value="`+bridgedFingerprint+`"`)
}

// An identity that cannot be read leaves the card saying so, and the card still renders.
func TestCardSaysTheFingerprintIsUnavailableWhenTheBridgedIdentityFails(t *testing.T) {
	module := di.NewModule(di.Deps{DB: dbtest.New(t), MasterIdentity: bridgedIdentity{err: errors.New("not loaded")}})

	rec := cardOf(t, module)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `data-relay-master-unavailable`)
	assert.NotContains(t, rec.Body.String(), `id="relay-master-fingerprint"`)
}

// A bridged identity that is not loaded answers an empty fingerprint with no error: the card says so, exactly as it does
// without a bridge.
func TestCardSaysTheFingerprintIsUnavailableWhenTheBridgedIdentityIsNotLoaded(t *testing.T) {
	module := di.NewModule(di.Deps{DB: dbtest.New(t), MasterIdentity: bridgedIdentity{}})

	rec := cardOf(t, module)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `data-relay-master-unavailable`)
	assert.NotContains(t, rec.Body.String(), `id="relay-master-fingerprint"`)
}

// Without a bridged identity the module reports the fingerprint as unavailable rather than panicking.
func TestCardSaysTheFingerprintIsUnavailableWithoutABridgedIdentity(t *testing.T) {
	module := di.NewModule(di.Deps{DB: dbtest.New(t)})

	rec := cardOf(t, module)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `data-relay-master-unavailable`)
}

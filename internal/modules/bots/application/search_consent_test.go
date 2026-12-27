package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
)

// failingConsent fails every read and write.
type failingConsent struct{}

var errConsentStore = errors.New("disk gone")

func (failingConsent) GetSearchConsent(context.Context) (bool, bool, error) {
	return false, false, errConsentStore
}
func (failingConsent) SaveSearchConsent(context.Context, bool) error { return errConsentStore }
func (failingConsent) ChooseSearchConsent(context.Context, bool) (bool, error) {
	return false, errConsentStore
}

func TestGetLocalSearchConsentReportsTheStoredAnswer(t *testing.T) {
	cases := map[string]struct {
		store *consentStore
		want  application.SearchConsentAnswer
	}{
		"never answered": {store: &consentStore{}, want: application.SearchConsentAnswer{}},
		"yes":            {store: &consentStore{answered: true, enabled: true}, want: application.SearchConsentAnswer{Answered: true, Enabled: true}},
		"no":             {store: &consentStore{answered: true}, want: application.SearchConsentAnswer{Answered: true}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := application.NewGetLocalSearchConsent(tc.store).Execute(context.Background())
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestChooseLocalSearchNeverOverwritesAnAnswer(t *testing.T) {
	store := &consentStore{}
	choose := application.NewChooseLocalSearch(store)

	stored, err := choose.Execute(context.Background(), true)
	require.NoError(t, err)
	assert.True(t, stored)

	// A second answer, from another tab or a late click, keeps the first one.
	stored, err = choose.Execute(context.Background(), false)
	require.NoError(t, err)
	assert.False(t, stored)
	assert.True(t, store.enabled)
}

func TestSetLocalSearchReplacesTheAnswer(t *testing.T) {
	store := &consentStore{answered: true, enabled: true}
	set := application.NewSetLocalSearch(store, nil)

	require.NoError(t, set.Execute(context.Background(), false))
	assert.True(t, store.answered)
	assert.False(t, store.enabled)

	require.NoError(t, set.Execute(context.Background(), true))
	assert.True(t, store.enabled)
}

// fakeNudger answers Apply with the channel it is given, and counts the calls.
type fakeNudger struct {
	calls int
	ack   <-chan struct{}
}

func (n *fakeNudger) Apply() <-chan struct{} {
	n.calls++
	return n.ack
}

// Turning the search on or off waits until the supervisor has read the answer, so the screen that follows shows the phase
// of the answer.
func TestSetLocalSearchWaitsForTheSupervisorToReadTheAnswer(t *testing.T) {
	store := &consentStore{}
	ack := make(chan struct{})
	close(ack)
	nudger := &fakeNudger{ack: ack}

	require.NoError(t, application.NewSetLocalSearch(store, nudger).Execute(context.Background(), true))

	assert.Equal(t, 1, nudger.calls)
	assert.True(t, store.enabled)
}

// A supervisor that does not answer does not hold the request forever.
func TestSetLocalSearchDoesNotWaitForeverForTheSupervisor(t *testing.T) {
	store := &consentStore{}
	nudger := &fakeNudger{ack: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	started := time.Now()
	require.NoError(t, application.NewSetLocalSearch(store, nudger).Execute(ctx, false))
	assert.Less(t, time.Since(started), 2*time.Second)
}

func TestSearchConsentUseCasesReportStoreFailures(t *testing.T) {
	ctx := context.Background()

	_, err := application.NewGetLocalSearchConsent(failingConsent{}).Execute(ctx)
	require.ErrorIs(t, err, errConsentStore)

	_, err = application.NewChooseLocalSearch(failingConsent{}).Execute(ctx, true)
	require.ErrorIs(t, err, errConsentStore)

	err = application.NewSetLocalSearch(failingConsent{}, nil).Execute(ctx, false)
	require.ErrorIs(t, err, errConsentStore)
}

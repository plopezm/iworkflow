package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// SearchConsentAnswer is the stored answer to the first-run question. Answered is false while nobody has answered; Enabled is
// the answer when there is one.
type SearchConsentAnswer struct {
	Answered bool
	Enabled  bool
}

// GetLocalSearchConsent reads the answer to the first-run question about the managed search instance.
type GetLocalSearchConsent struct{ store outbound.SearchConsentStore }

// NewGetLocalSearchConsent builds the use case.
func NewGetLocalSearchConsent(store outbound.SearchConsentStore) *GetLocalSearchConsent {
	return &GetLocalSearchConsent{store: store}
}

// Execute returns the stored answer.
func (u *GetLocalSearchConsent) Execute(ctx context.Context) (SearchConsentAnswer, error) {
	enabled, answered, err := u.store.GetSearchConsent(ctx)
	if err != nil {
		return SearchConsentAnswer{}, fmt.Errorf("read the search consent: %w", err)
	}
	return SearchConsentAnswer{Answered: answered, Enabled: enabled}, nil
}

// ChooseLocalSearch stores the answer of the first-run dialog. An answer already stored (the web search tab, or another tab
// answering at the same moment) is kept: it reports false then.
type ChooseLocalSearch struct{ store outbound.SearchConsentStore }

// NewChooseLocalSearch builds the use case.
func NewChooseLocalSearch(store outbound.SearchConsentStore) *ChooseLocalSearch {
	return &ChooseLocalSearch{store: store}
}

// Execute stores enabled when no answer is stored yet.
func (u *ChooseLocalSearch) Execute(ctx context.Context, enabled bool) (bool, error) {
	stored, err := u.store.ChooseSearchConsent(ctx, enabled)
	if err != nil {
		return false, fmt.Errorf("store the search consent: %w", err)
	}
	return stored, nil
}

// SetLocalSearch turns the managed search instance on or off from the web search tab. Turning it off stops it, or cancels
// its install, once the supervisor reads the answer.
type SetLocalSearch struct{ store outbound.SearchConsentStore }

// NewSetLocalSearch builds the use case.
func NewSetLocalSearch(store outbound.SearchConsentStore) *SetLocalSearch {
	return &SetLocalSearch{store: store}
}

// Execute replaces the stored answer.
func (u *SetLocalSearch) Execute(ctx context.Context, enabled bool) error {
	if err := u.store.SaveSearchConsent(ctx, enabled); err != nil {
		return fmt.Errorf("save the search consent: %w", err)
	}
	return nil
}

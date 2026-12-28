package models

import "time"

// TokenSet is the OAuth credential of an account. It lives only in the vault.
type TokenSet struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

// Valid says whether the access token is still usable at now, keeping skew as a safety margin. An unknown expiry is not
// valid.
func (t TokenSet) Valid(now time.Time, skew time.Duration) bool {
	return t.AccessToken != "" && !t.ExpiresAt.IsZero() && now.Add(skew).Before(t.ExpiresAt)
}

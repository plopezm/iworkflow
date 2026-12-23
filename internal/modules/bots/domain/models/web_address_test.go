package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/domain/models"
)

// TestWebAddressesInTextKeepsBalancedBrackets: a closing bracket that closes one inside the address is part of it, so the
// address written with it is the one the user meant and is seen; the address without it is a different one.
func TestWebAddressesInTextKeepsBalancedBrackets(t *testing.T) {
	balanced := models.WebAddressesInText("see https://h.example/Foo_(bar)")
	assert.Equal(t, []string{"https://h.example/Foo_(bar)"}, balanced)

	unbalanced := models.WebAddressesInText("see https://h.example/Foo_(bar")
	assert.Equal(t, []string{"https://h.example/Foo_(bar"}, unbalanced)
	assert.NotContains(t, balanced, "https://h.example/Foo_(bar", "the address with the bracket is not the one without it")
}

// TestWebAddressesInTextStripsClosingPunctuation: a bracket that closes a parenthesis around the link is not part of it,
// and the other trailing punctuation is still trimmed.
func TestWebAddressesInTextStripsClosingPunctuation(t *testing.T) {
	assert.Equal(t, []string{"http://h.example/a"}, models.WebAddressesInText("(see http://h.example/a)."))
	assert.Equal(t, []string{"http://h.example/a"}, models.WebAddressesInText("go to http://h.example/a, then stop!"))
	assert.Equal(t, []string{"http://h.example/a"}, models.WebAddressesInText("[http://h.example/a]"))
	assert.Equal(t, []string{"https://h.example/Foo_(bar)"}, models.WebAddressesInText("((https://h.example/Foo_(bar)))"),
		"only the brackets that do not balance inside the address are stripped")
}

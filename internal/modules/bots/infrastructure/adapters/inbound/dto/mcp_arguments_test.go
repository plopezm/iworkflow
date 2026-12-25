package dto

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Arguments are read as they are typed: a space is part of an argument, and an empty line inside the list is an empty argument
// the server receives, not one dropped without a word. Only the empty lines at the end, the line break that ends the text, go.
func TestMCPArgumentsAreReadAsTyped(t *testing.T) {
	assert.Equal(t, []string{" --flag ", "", "value"}, splitMCPLines(" --flag \n\nvalue\n"))
	assert.Equal(t, []string{"a", "b"}, splitMCPLines("a\r\nb\r\n\r\n"), "a carriage return is not part of the argument")
	assert.Nil(t, splitMCPLines(""))
}

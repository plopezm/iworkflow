package folderpicker

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func entry(name string) Entry {
	return Entry{Name: name, Path: "/x/" + name}
}

func TestFilterEntriesIsCaseInsensitiveAndTrimmed(t *testing.T) {
	entries := []Entry{entry("Alpha"), entry("beta")}

	assert.Equal(t, []Entry{entry("Alpha")}, FilterEntries(entries, "  ALP "))
}

func TestFilterEntriesWithEmptyNeedleKeepsEverything(t *testing.T) {
	entries := []Entry{entry("a"), entry("b")}

	assert.Len(t, FilterEntries(entries, ""), 2)
}

func TestFilterEntriesWithoutMatchesIsEmptyNotNil(t *testing.T) {
	filtered := FilterEntries([]Entry{entry("a")}, "zzz")

	assert.NotNil(t, filtered)
	assert.Empty(t, filtered)
}

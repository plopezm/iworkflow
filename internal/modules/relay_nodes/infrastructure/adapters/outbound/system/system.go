// Package system holds the clock and identifier adapters of the relay_nodes module.
package system

import (
	"time"

	"github.com/google/uuid"

	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
)

// Clock tells the time through the function it is built with, so tests can fix it.
type Clock struct {
	now func() time.Time
}

var _ outbound.Clock = Clock{}

// NewClock builds the clock; now is the source of the time.
func NewClock(now func() time.Time) Clock {
	return Clock{now: now}
}

// Now returns the time the clock reads.
func (c Clock) Now() time.Time {
	return c.now()
}

// UUIDGenerator creates the identifiers of the nodes as random version 4 UUIDs.
type UUIDGenerator struct{}

var _ outbound.IDGenerator = UUIDGenerator{}

// NewUUIDGenerator builds the generator.
func NewUUIDGenerator() UUIDGenerator {
	return UUIDGenerator{}
}

// NewID returns a new random UUID in its canonical text form.
func (UUIDGenerator) NewID() string {
	return uuid.NewString()
}

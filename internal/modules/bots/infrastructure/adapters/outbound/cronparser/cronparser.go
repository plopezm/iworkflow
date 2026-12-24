// Package cronparser implements the cron port with robfig/cron/v3. The library is used only to read expressions and to
// compute their next firing; the scheduler keeps the time (through its injected clock), so the library's own loop,
// which reads the system clock, is never started.
package cronparser

import (
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // zone names resolve even on machines without a zone database

	robfig "github.com/robfig/cron/v3"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Parser reads cron expressions. The zero value is ready to use.
type Parser struct{}

var _ outbound.CronParser = Parser{}

// New returns the parser.
func New() Parser { return Parser{} }

// Parse reads a five-field expression (minute hour day-of-month month day-of-week) evaluated in loc. Descriptors such
// as @daily and @every, and any other number of fields, are refused.
func (Parser) Parse(expression string, loc *time.Location) (outbound.CronSchedule, error) {
	if loc == nil {
		return nil, fmt.Errorf("cron: no time zone")
	}
	fields := strings.Fields(expression)
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron: %q is not a five-field expression", expression)
	}
	// The library reads a TZ= prefix up to the first space and panics without one; the zone is the caller's anyway.
	if strings.Contains(expression, "=") {
		return nil, fmt.Errorf("cron: %q must not set a time zone", expression)
	}
	schedule, err := robfig.ParseStandard(expression)
	if err != nil {
		return nil, fmt.Errorf("cron: %w", err)
	}
	// A wildcard or step in the minute or hour asks for a pace, not an appointment (the rule of Vixie cron).
	interval := strings.ContainsAny(fields[0], "*/") || strings.ContainsAny(fields[1], "*/")
	return firing{schedule: schedule, loc: loc, interval: interval}, nil
}

// LoadLocation resolves an IANA zone name. "Local" is the machine's zone.
func (Parser) LoadLocation(name string) (*time.Location, error) {
	if name == "Local" {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("time zone %q: %w", name, err)
	}
	return loc, nil
}

// maxRepeats bounds how many candidates Next skips looking for a firing after a repeated wall-clock hour. A repeat is at
// most one hour of wall-clock time, so a few thousand candidates of a per-minute expression is far more than enough.
const maxRepeats = 5000

// firing adapts a library schedule to the port: the expression is read in its zone, whatever zone the instant has.
type firing struct {
	schedule robfig.Schedule
	loc      *time.Location
	interval bool
}

// Next returns the first firing strictly after the instant, in the instant's own zone. When the clocks go back, an
// appointment that happens twice (02:30 on the autumn change in Europe/Madrid) fires once: the second pass is skipped,
// while interval expressions keep firing through it. It is skipped because its wall-clock reading is not after the reading of the instant. Times that did not happen are never candidates.
func (f firing) Next(after time.Time) time.Time {
	local := after.In(f.loc)
	candidate := f.schedule.Next(local)
	for i := 0; !f.interval && !candidate.IsZero() && i < maxRepeats; i++ {
		if candidate.After(local) && naiveAfter(candidate, local) {
			break
		}
		candidate = f.schedule.Next(candidate)
	}
	return candidate.In(after.Location())
}

// naiveAfter compares two instants by their wall-clock readings in their zone, ignoring the offset.
func naiveAfter(a time.Time, b time.Time) bool {
	return naive(a).After(naive(b))
}

// naive is the wall-clock reading of the instant as a UTC time.
func naive(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}

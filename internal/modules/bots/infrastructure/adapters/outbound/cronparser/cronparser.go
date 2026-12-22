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
	if fields := strings.Fields(expression); len(fields) != 5 {
		return nil, fmt.Errorf("cron: %q is not a five-field expression", expression)
	}
	schedule, err := robfig.ParseStandard(expression)
	if err != nil {
		return nil, fmt.Errorf("cron: %w", err)
	}
	return firing{schedule: schedule, loc: loc}, nil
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

// firing adapts a library schedule to the port: the expression is read in its zone, whatever zone the instant has.
type firing struct {
	schedule robfig.Schedule
	loc      *time.Location
}

// Next returns the first firing strictly after the instant, in the instant's own zone.
func (f firing) Next(after time.Time) time.Time {
	return f.schedule.Next(after.In(f.loc)).In(after.Location())
}

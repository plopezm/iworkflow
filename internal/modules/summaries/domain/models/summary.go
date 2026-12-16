// Package models holds the entities and value objects of the work summaries. It is pure Go: no I/O.
package models

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInvalidRange is returned when the end day of a range precedes its first day.
var ErrInvalidRange = errors.New("the end date must not be before the start date")

const (
	dayLayout = "2006-01-02"
	// statusMerged is the persisted status of a task integrated into its base branch.
	statusMerged = "merged"
	// statusBacklog and statusDiscarded are the statuses a summary leaves out.
	statusBacklog   = "backlog"
	statusDiscarded = "discarded"
)

// Section groups the tasks of a summary.
type Section int

// Sections of a summary, in display order.
const (
	// SectionDone holds the tasks integrated into their base branch.
	SectionDone Section = iota + 1
	// SectionInProgress holds the started tasks that have no final status.
	SectionInProgress
)

// SectionOf classifies a persisted task status. Backlog tasks never started and discarded tasks produced no
// work to report, so they belong to no section.
func SectionOf(status string) (Section, bool) {
	switch status {
	case statusMerged:
		return SectionDone, true
	case statusBacklog, statusDiscarded:
		return 0, false
	default:
		return SectionInProgress, true
	}
}

// Range is a span of days, both ends included.
type Range struct {
	from time.Time
	to   time.Time
}

// NewRange builds a range from its first and last day. The time of day of both is ignored.
func NewRange(from time.Time, to time.Time) (Range, error) {
	start := startOfDay(from)
	end := startOfDay(to)
	if end.Before(start) {
		return Range{}, ErrInvalidRange
	}
	return Range{from: start, to: end}, nil
}

// WorkWeek is the range from the Monday to the Friday of the week of the given day. A Saturday or a Sunday belongs
// to the week that just ended.
func WorkWeek(day time.Time) Range {
	offset := (int(day.Weekday()) + 6) % 7 // days since Monday
	monday := startOfDay(day).AddDate(0, 0, -offset)
	return Range{from: monday, to: monday.AddDate(0, 0, 4)}
}

// From is the first day of the range.
func (r Range) From() time.Time { return r.from }

// To is the last day of the range.
func (r Range) To() time.Time { return r.to }

// Contains reports whether the instant falls on any day of the range, in the location of its ends.
func (r Range) Contains(at time.Time) bool {
	day := startOfDay(at.In(r.from.Location()))
	return !day.Before(r.from) && !day.After(r.to)
}

func startOfDay(value time.Time) time.Time {
	year, month, day := value.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, value.Location())
}

// Entry is one task of a summary: what was asked for and what was done, one sentence each. Solution is empty when
// no solution could be written. AgentOff is true when the entry was written without an agent, so no solution is
// expected. LinkURL is the Jira issue when the task has one, otherwise the merge request; both
// are empty when it has neither.
type Entry struct {
	Title     string
	Request   string
	Solution  string
	AgentOff  bool
	LinkLabel string
	LinkURL   string
}

// Document is the content of a generated summary.
type Document struct {
	Range      Range
	Done       []Entry
	InProgress []Entry
}

// RenderMarkdown writes the document as Markdown, the working format shared with the agent.
func RenderMarkdown(doc Document) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# Work summary\n\n%s – %s\n\n", doc.Range.From().Format(dayLayout), doc.Range.To().Format(dayLayout))
	writeSection(&out, "Done", doc.Done)
	writeSection(&out, "In progress", doc.InProgress)
	return out.String()
}

func writeSection(out *strings.Builder, title string, entries []Entry) {
	fmt.Fprintf(out, "## %s\n\n", title)
	if len(entries) == 0 {
		out.WriteString("_No tasks._\n\n")
		return
	}
	for _, entry := range entries {
		fmt.Fprintf(out, "### %s\n\n", entry.Title)
		if entry.LinkURL != "" {
			fmt.Fprintf(out, "[%s](%s)\n\n", entry.LinkLabel, entry.LinkURL)
		}
		if text := strings.TrimSpace(entry.Request); text != "" {
			fmt.Fprintf(out, "Request: %s\n\n", text)
		}
		if text := strings.TrimSpace(entry.Solution); text != "" {
			fmt.Fprintf(out, "Solution: %s\n\n", text)
		} else if !entry.AgentOff {
			out.WriteString("_Solution not available._\n\n")
		}
	}
}

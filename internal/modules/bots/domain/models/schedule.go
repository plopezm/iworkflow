package models

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// MaxScheduleSkills is how many skills one schedule may attach.
const MaxScheduleSkills = 10

// Limits of a schedule.
const (
	maxScheduleNameLength   = 120
	maxSchedulePromptLength = 4000
	maxScheduleSkillLength  = 64
	maxCronLength           = 100
	maxTimezoneLength       = 64
)

// ScheduleKind says how a schedule fires.
type ScheduleKind string

const (
	// ScheduleRecurring fires on a five-field cron expression.
	ScheduleRecurring ScheduleKind = "recurring"
	// ScheduleOnce fires one time, at RunAt, and is then completed.
	ScheduleOnce ScheduleKind = "once"
)

// ScheduleSpec is the editable data of a schedule. Cron is read for recurring schedules, RunAt for one-shot ones.
type ScheduleSpec struct {
	Name   string
	Prompt string
	Kind   ScheduleKind
	Cron   string
	RunAt  time.Time
	// Timezone is the IANA zone the cron expression is read in ("Local" is the machine's zone).
	Timezone string
	// Skills are the names of the bot's skills attached to every run, in the order given, without duplicates.
	Skills []string
	Paused bool
}

// Schedule is a prompt a bot runs by itself: once at a time, or on a cron expression, with zero or more skills attached.
// It belongs to one bot. A paused schedule never fires; a completed one (a one-shot that ran) never fires again until it
// is edited. A Schedule is immutable: every change returns a new value.
type Schedule struct {
	id        string
	botID     string
	name      string
	prompt    string
	kind      ScheduleKind
	cron      string
	runAt     time.Time
	timezone  string
	skills    []string
	paused    bool
	completed bool
	// promptByBot says the prompt was written by the bot (through cronjob_manage). Its text never seeds the seen addresses.
	promptByBot bool
	// inheritsMark says every run of the schedule starts with the web mark: the bot made or changed it after reading the web.
	inheritsMark bool
	createdAt    time.Time
	updatedAt    time.Time
}

// ScheduleAuthor says who changes a schedule: the user through the screens (the zero value), or the bot through
// cronjob_manage. Marked is true when the bot acts in a conversation or run that has read web content.
type ScheduleAuthor struct {
	Bot    bool
	Marked bool
}

// NewSchedule validates the spec and builds a schedule created at now. The id and the bot id must be safe names.
func NewSchedule(id string, botID string, spec ScheduleSpec, now time.Time) (Schedule, error) {
	if err := ValidateID(id); err != nil {
		return Schedule{}, fmt.Errorf("%w: %w", berrors.ErrInvalidSchedule, err)
	}
	if err := ValidateID(botID); err != nil {
		return Schedule{}, fmt.Errorf("%w: %w", berrors.ErrInvalidSchedule, err)
	}
	clean, err := cleanSpec(spec)
	if err != nil {
		return Schedule{}, err
	}
	return Schedule{
		id: id, botID: botID, name: clean.Name, prompt: clean.Prompt, kind: clean.Kind, cron: clean.Cron,
		runAt: clean.RunAt, timezone: clean.Timezone, skills: clean.Skills, paused: clean.Paused,
		createdAt: now, updatedAt: now,
	}, nil
}

// RestoreSchedule rebuilds a stored schedule, validating it again.
func RestoreSchedule(id string, botID string, spec ScheduleSpec, completed bool, createdAt time.Time, updatedAt time.Time) (Schedule, error) {
	schedule, err := NewSchedule(id, botID, spec, createdAt)
	if err != nil {
		return Schedule{}, err
	}
	schedule.completed = completed
	schedule.updatedAt = updatedAt
	return schedule, nil
}

// Edit returns the schedule with the spec replaced at now. The id, the bot, the creation time and the paused state are
// kept. A completed one-shot stays completed when its timing is unchanged, so renaming it never runs it again; a new
// time makes it pending again.
func (s Schedule) Edit(spec ScheduleSpec, now time.Time) (Schedule, error) {
	spec.Paused = s.paused
	fresh, err := NewSchedule(s.id, s.botID, spec, s.createdAt)
	if err != nil {
		return Schedule{}, err
	}
	fresh.updatedAt = now
	fresh.promptByBot, fresh.inheritsMark = s.promptByBot, s.inheritsMark
	sameTiming := s.kind == fresh.kind && s.runAt.Equal(fresh.runAt)
	fresh.completed = s.completed && sameTiming
	return fresh, nil
}

// Pause stops the schedule from firing.
func (s Schedule) Pause(now time.Time) Schedule {
	s.paused = true
	s.updatedAt = now
	return s
}

// Resume lets the schedule fire again. A completed one-shot cannot be resumed: running it now is the way to use it again.
func (s Schedule) Resume(now time.Time) (Schedule, error) {
	if s.completed {
		return Schedule{}, berrors.ErrScheduleCompleted
	}
	s.paused = false
	s.updatedAt = now
	return s, nil
}

// Complete marks a one-shot schedule as done after it fired. A recurring schedule is never completed.
func (s Schedule) Complete(now time.Time) Schedule {
	if s.kind == ScheduleOnce {
		s.completed = true
		s.updatedAt = now
	}
	return s
}

// ID is the identifier of the schedule.
func (s Schedule) ID() string { return s.id }

// cleanPrompt is the stored form of a prompt: surrounding space trimmed and every line break written as a line feed, so the
// same text is the same prompt whichever way its line breaks were typed.
func cleanPrompt(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	return strings.ReplaceAll(strings.ReplaceAll(prompt, "\r\n", "\n"), "\r", "\n")
}

// PromptShown is the prompt as a form shows it and sends it back: a NUL byte, which a form cannot carry, becomes U+FFFD, and
// the line breaks are the ones of cleanPrompt. A save compares the text it receives with this form, never with the raw
// stored bytes.
func PromptShown(prompt string) string {
	return cleanPrompt(strings.ReplaceAll(prompt, "\x00", "\uFFFD"))
}

// PromptBase is the digest of the prompt as the editor showed it (see PromptShown). The editor sends it back with the
// text, so a save tells apart a text the user changed from a stale copy of a prompt the bot has changed meanwhile.
func PromptBase(prompt string) string {
	sum := sha256.Sum256([]byte(PromptShown(prompt)))
	return hex.EncodeToString(sum[:])
}

// SamePrompt reports whether two prompt texts are the same prompt as a form shows them. Line breaks, surrounding space and a
// NUL byte (shown as U+FFFD) do not count.
func SamePrompt(a string, b string) bool {
	return PromptShown(a) == PromptShown(b)
}

// PromptByBot reports whether the bot wrote the prompt, so the prompt does not count as the user's words.
func (s Schedule) PromptByBot() bool { return s.promptByBot }

// InheritsMark reports whether every run of the schedule starts with the web mark.
func (s Schedule) InheritsMark() bool { return s.inheritsMark }

// WithProvenance returns the schedule with the two provenance flags as given. It restores them from the store.
func (s Schedule) WithProvenance(promptByBot bool, inheritsMark bool) Schedule {
	s.promptByBot, s.inheritsMark = promptByBot, inheritsMark
	return s
}

// ChangedBy returns the schedule after a change by author. promptChanged says the prompt text was set or changed. The
// user's change of the prompt makes it the user's again and clears both flags; the user's other changes keep them. The
// bot's change marks the schedule when the bot acts from a marked conversation, and the bot never clears a flag. When the
// bot changes the prompt, the prompt is the bot's.
func (s Schedule) ChangedBy(author ScheduleAuthor, promptChanged bool) Schedule {
	if !author.Bot {
		if promptChanged {
			s.promptByBot, s.inheritsMark = false, false
		}
		return s
	}
	s.inheritsMark = s.inheritsMark || author.Marked
	if promptChanged {
		s.promptByBot = true
	}
	return s
}

// ProvenanceChange says which of the two provenance flags a change moves. The flags move only in these ways: the user's
// prompt change clears both, and the bot's changes set them. A change that names no flag leaves the stored flags alone.
type ProvenanceChange struct {
	// Clear clears both flags: the user changed the prompt, so it is the user's again.
	Clear bool
	// PromptByBot sets the flag that the bot wrote the prompt.
	PromptByBot bool
	// InheritsMark sets the flag that every run starts with the web mark.
	InheritsMark bool
}

// Provenance returns the flag change of a change made by the author. promptChanged says the prompt text was set or changed.
// The user's other changes move nothing; the bot's change marks the schedule only when the bot acts from a marked conversation.
func (a ScheduleAuthor) Provenance(promptChanged bool) ProvenanceChange {
	if !a.Bot {
		return ProvenanceChange{Clear: promptChanged}
	}
	return ProvenanceChange{PromptByBot: promptChanged, InheritsMark: a.Marked}
}

// ScheduleWrite is one change of a stored schedule, written in one statement. PromptChanged says the change sets the prompt
// text: only then is the prompt written, so a change that does not name the prompt never writes an old one. Provenance moves
// the flags of the same statement.
type ScheduleWrite struct {
	PromptChanged bool
	Provenance    ProvenanceChange
}

// None reports whether the change moves no flag.
func (c ProvenanceChange) None() bool {
	return !c.Clear && !c.PromptByBot && !c.InheritsMark
}

// BotID is the bot that owns the schedule.
func (s Schedule) BotID() string { return s.botID }

// Name is the label of the schedule.
func (s Schedule) Name() string { return s.name }

// Prompt is what the bot is asked to do on each run.
func (s Schedule) Prompt() string { return s.prompt }

// Kind says whether the schedule is recurring or one-shot.
func (s Schedule) Kind() ScheduleKind { return s.kind }

// Cron is the five-field expression of a recurring schedule; empty for a one-shot one.
func (s Schedule) Cron() string { return s.cron }

// RunAt is the instant of a one-shot schedule; zero for a recurring one.
func (s Schedule) RunAt() time.Time { return s.runAt }

// Timezone is the IANA zone the cron expression is read in.
func (s Schedule) Timezone() string { return s.timezone }

// Skills returns a copy of the names of the attached skills.
func (s Schedule) Skills() []string { return append([]string(nil), s.skills...) }

// Paused reports whether the schedule is stopped by the user.
func (s Schedule) Paused() bool { return s.paused }

// Completed reports whether a one-shot schedule already ran.
func (s Schedule) Completed() bool { return s.completed }

// Active reports whether the schedule may fire: neither paused nor completed.
func (s Schedule) Active() bool { return !s.paused && !s.completed }

// CreatedAt is when the schedule was created.
func (s Schedule) CreatedAt() time.Time { return s.createdAt }

// UpdatedAt is when the schedule last changed. The scheduler uses it to notice edits.
func (s Schedule) UpdatedAt() time.Time { return s.updatedAt }

func cleanSpec(spec ScheduleSpec) (ScheduleSpec, error) {
	name := strings.TrimSpace(spec.Name)
	prompt := cleanPrompt(spec.Prompt)
	timezone := strings.TrimSpace(spec.Timezone)
	switch {
	case name == "":
		return ScheduleSpec{}, invalidSchedule("the name is required")
	case utf8.RuneCountInString(name) > maxScheduleNameLength:
		return ScheduleSpec{}, invalidSchedule(fmt.Sprintf("the name is longer than %d characters", maxScheduleNameLength))
	case hasControl(name):
		return ScheduleSpec{}, invalidSchedule("the name holds a control character")
	case prompt == "":
		return ScheduleSpec{}, invalidSchedule("the prompt is required")
	case utf8.RuneCountInString(prompt) > maxSchedulePromptLength:
		return ScheduleSpec{}, invalidSchedule(fmt.Sprintf("the prompt is longer than %d characters", maxSchedulePromptLength))
	case timezone == "" || len(timezone) > maxTimezoneLength || hasControl(timezone):
		return ScheduleSpec{}, invalidSchedule("the time zone is required")
	}
	skills, err := cleanSkills(spec.Skills)
	if err != nil {
		return ScheduleSpec{}, err
	}
	clean := ScheduleSpec{
		Name: name, Prompt: prompt, Kind: spec.Kind, Timezone: timezone, Skills: skills, Paused: spec.Paused,
	}
	switch spec.Kind {
	case ScheduleRecurring:
		expression := strings.Join(strings.Fields(spec.Cron), " ")
		if len(strings.Fields(expression)) != 5 {
			return ScheduleSpec{}, invalidSchedule("a recurring schedule needs a five-field cron expression")
		}
		if len(expression) > maxCronLength {
			return ScheduleSpec{}, invalidSchedule("the cron expression is too long")
		}
		clean.Cron = expression
	case ScheduleOnce:
		if spec.RunAt.IsZero() {
			return ScheduleSpec{}, invalidSchedule("a one-shot schedule needs the instant it runs")
		}
		clean.RunAt = spec.RunAt.UTC()
	default:
		return ScheduleSpec{}, invalidSchedule(fmt.Sprintf("%q is not a schedule kind", spec.Kind))
	}
	return clean, nil
}

func cleanSkills(names []string) ([]string, error) {
	if len(names) > MaxScheduleSkills {
		return nil, invalidSchedule(fmt.Sprintf("a schedule takes at most %d skills", MaxScheduleSkills))
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		switch {
		case name == "":
			return nil, invalidSchedule("a skill name is empty")
		case utf8.RuneCountInString(name) > maxScheduleSkillLength || hasControl(name):
			return nil, invalidSchedule("a skill name is too long or holds a control character")
		case seen[name]:
			continue
		}
		seen[name] = true
		clean = append(clean, name)
	}
	return clean, nil
}

func hasControl(text string) bool {
	for _, r := range text {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func invalidSchedule(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidSchedule, reason)
}

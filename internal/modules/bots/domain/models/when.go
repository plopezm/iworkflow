package models

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// When is the timing of a schedule read from the text the user wrote: a recurring cron expression, or one instant.
type When struct {
	Kind  ScheduleKind
	Cron  string
	RunAt time.Time
	// Summary says in plain words what was understood, so the user can check it before the schedule is saved.
	Summary string
}

// whenHelp lists the forms ParseWhen reads, for the message of a refused text.
const whenHelp = "use a five-field cron expression, or phrases such as \"cada día a las 9:00\", \"cada lunes a las 8\", " +
	"\"cada 15 minutos\", \"cada hora\", \"entre semana a las 7\", \"en 10 minutos\", \"mañana a las 9:00\", \"2026-12-25 10:00\", " +
	"or the English forms \"every day at 9am\", \"every 2 hours\", \"in 2 hours\", \"tomorrow at 8:30\""

// timeOfDay is a clock time: 24-hour, or 12-hour with am/pm, optionally with minutes. It is captured as one group.
const timeOfDay = `(\d{1,2}(?::\d{2})?(?: ?(?:am|pm|h))?)`

// clockPrefix is the optional word before a clock time: "a las", "a la", "a", or "at".
const clockPrefix = `(?: (?:a las|a la|a|at))?`

// dayNames maps weekday words, without accents, to cron's day of week (0 is Sunday).
var dayNames = map[string]int{
	"domingo": 0, "sunday": 0,
	"lunes": 1, "monday": 1,
	"martes": 2, "tuesday": 2,
	"miercoles": 3, "wednesday": 3,
	"jueves": 4, "thursday": 4,
	"viernes": 5, "friday": 5,
	"sabado": 6, "saturday": 6,
}

// whenRule is one recognized phrase: its pattern, and what it builds from the captured groups.
type whenRule struct {
	pattern *regexp.Regexp
	build   func(groups []string, now time.Time) (When, error)
}

// whenRules are tried in order; the phrase is normalized first (lower case, no accents, single spaces).
var whenRules = []whenRule{
	{regexp.MustCompile(`^(?:cada|every) (\d{1,2}) (?:minutos?|minutes?|min)$`), buildEveryMinutes},
	{regexp.MustCompile(`^(?:cada|every) (\d{1,2}) (?:horas?|hours?|h)$`), buildEveryHours},
	{regexp.MustCompile(`^(?:cada|every) (?:hora|hour)$`), func([]string, time.Time) (When, error) {
		return recurring("0 * * * *", "every hour"), nil
	}},
	{regexp.MustCompile(`^(?:cada dia|todos los dias|diariamente|every day|daily)` + clockPrefix + ` ` + timeOfDay + `$`), buildDaily},
	{regexp.MustCompile(`^(?:cada|every) (lunes|martes|miercoles|jueves|viernes|sabado|domingo|monday|tuesday|wednesday|thursday|friday|saturday|sunday)` + clockPrefix + ` ` + timeOfDay + `$`), buildWeekly},
	{regexp.MustCompile(`^(?:entre semana|laborables|every weekday|weekdays|cada dia laborable)` + clockPrefix + ` ` + timeOfDay + `$`), buildWorkdays},
	{regexp.MustCompile(`^(?:en|in) (\d{1,6}) (?:minutos?|minutes?|min)$`), buildInMinutes},
	{regexp.MustCompile(`^(?:en|in) (\d{1,4}) (?:horas?|hours?|h)$`), buildInHours},
	{regexp.MustCompile(`^(?:manana|tomorrow)` + clockPrefix + ` ` + timeOfDay + `$`), buildTomorrow},
	{regexp.MustCompile(`^(?:hoy|today)` + clockPrefix + ` ` + timeOfDay + `$`), buildToday},
	{regexp.MustCompile(`^(?:a las|a la|a|at) ` + timeOfDay + `$`), buildNextClock},
	{regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}) (\d{1,2}:\d{2})$`), buildDated},
}

var clockPattern = regexp.MustCompile(`^(\d{1,2})(?::(\d{2}))?(?: ?(am|pm|h))?$`)

// ParseWhen reads the timing of a schedule from the text the user wrote, against now (the instant of the request, in the
// zone the schedule is read in). It recognizes a fixed set of phrases in Spanish and English, and five-field cron
// expressions. Anything else is refused with the forms it does read. A one-shot time must lie in the future.
func ParseWhen(text string, now time.Time) (When, error) {
	normalized := normalizeWhen(text)
	if normalized == "" {
		return When{}, invalidWhen("the schedule is empty; " + whenHelp)
	}
	for _, rule := range whenRules {
		match := rule.pattern.FindStringSubmatch(normalized)
		if match == nil {
			continue
		}
		return rule.build(match[1:], now)
	}
	if fields := strings.Fields(normalized); len(fields) == 5 {
		// The cron library validates the expression; this only says it is the cron form.
		expression := strings.Join(fields, " ")
		return When{Kind: ScheduleRecurring, Cron: expression, Summary: "cron " + expression}, nil
	}
	return When{}, invalidWhen(fmt.Sprintf("%q is not a schedule; %s", strings.TrimSpace(text), whenHelp))
}

func normalizeWhen(text string) string {
	lowered := strings.ToLower(strings.TrimSpace(text))
	folded := strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n").Replace(lowered)
	return strings.Join(strings.Fields(folded), " ")
}

// evenMinutes are the intervals that repeat evenly inside an hour: cron's */n restarts at every hour, so only a divisor of
// 60 keeps the gaps equal. Any other interval would drift (45 minutes gives gaps of 45 and 15), so it is refused.
const evenMinutes = "1, 2, 3, 4, 5, 6, 10, 12, 15, 20 or 30"

// evenHours are the intervals that repeat evenly inside a day, for the same reason as evenMinutes.
const evenHours = "1, 2, 3, 4, 6, 8 or 12"

func buildEveryMinutes(groups []string, _ time.Time) (When, error) {
	n, err := atoiIn(groups[0], 1, 59, "minutes")
	if err != nil {
		return When{}, err
	}
	if n == 1 {
		return recurring("* * * * *", "every minute"), nil
	}
	if 60%n != 0 {
		return When{}, invalidWhen(fmt.Sprintf("every %d minutes cannot run at even gaps; use %s minutes", n, evenMinutes))
	}
	return recurring(fmt.Sprintf("*/%d * * * *", n), fmt.Sprintf("every %d minutes", n)), nil
}

func buildEveryHours(groups []string, _ time.Time) (When, error) {
	n, err := atoiIn(groups[0], 1, 23, "hours")
	if err != nil {
		return When{}, err
	}
	if n == 1 {
		return recurring("0 * * * *", "every hour"), nil
	}
	if 24%n != 0 {
		return When{}, invalidWhen(fmt.Sprintf("every %d hours cannot run at even gaps; use %s hours", n, evenHours))
	}
	return recurring(fmt.Sprintf("0 */%d * * *", n), fmt.Sprintf("every %d hours", n)), nil
}

func buildDaily(groups []string, _ time.Time) (When, error) {
	hour, minute, err := parseClock(groups[0])
	if err != nil {
		return When{}, err
	}
	return recurring(fmt.Sprintf("%d %d * * *", minute, hour), "every day at "+clockText(hour, minute)), nil
}

func buildWeekly(groups []string, _ time.Time) (When, error) {
	day, ok := dayNames[groups[0]]
	if !ok {
		return When{}, invalidWhen(fmt.Sprintf("%q is not a day of the week", groups[0]))
	}
	hour, minute, err := parseClock(groups[1])
	if err != nil {
		return When{}, err
	}
	return recurring(fmt.Sprintf("%d %d * * %d", minute, hour, day), fmt.Sprintf("every %s at %s", groups[0], clockText(hour, minute))), nil
}

func buildWorkdays(groups []string, _ time.Time) (When, error) {
	hour, minute, err := parseClock(groups[0])
	if err != nil {
		return When{}, err
	}
	return recurring(fmt.Sprintf("%d %d * * 1-5", minute, hour), "every weekday at "+clockText(hour, minute)), nil
}

func buildInMinutes(groups []string, now time.Time) (When, error) {
	n, err := atoiIn(groups[0], 1, 100000, "minutes")
	if err != nil {
		return When{}, err
	}
	return once(now.Add(time.Duration(n)*time.Minute), fmt.Sprintf("once in %d minutes", n)), nil
}

func buildInHours(groups []string, now time.Time) (When, error) {
	n, err := atoiIn(groups[0], 1, 8760, "hours")
	if err != nil {
		return When{}, err
	}
	return once(now.Add(time.Duration(n)*time.Hour), fmt.Sprintf("once in %d hours", n)), nil
}

func buildTomorrow(groups []string, now time.Time) (When, error) {
	hour, minute, err := parseClock(groups[0])
	if err != nil {
		return When{}, err
	}
	at := time.Date(now.Year(), now.Month(), now.Day()+1, hour, minute, 0, 0, now.Location())
	return once(at, "once tomorrow at "+clockText(hour, minute)), nil
}

func buildToday(groups []string, now time.Time) (When, error) {
	hour, minute, err := parseClock(groups[0])
	if err != nil {
		return When{}, err
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !at.After(now) {
		return When{}, invalidWhen(fmt.Sprintf("today at %s has already passed", clockText(hour, minute)))
	}
	return once(at, "once today at "+clockText(hour, minute)), nil
}

func buildNextClock(groups []string, now time.Time) (When, error) {
	hour, minute, err := parseClock(groups[0])
	if err != nil {
		return When{}, err
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !at.After(now) {
		at = at.AddDate(0, 0, 1)
	}
	return once(at, "once at "+clockText(hour, minute)+" (the next time it is that hour)"), nil
}

func buildDated(groups []string, now time.Time) (When, error) {
	at, err := time.ParseInLocation("2006-01-02 15:04", groups[0]+" "+groups[1], now.Location())
	if err != nil {
		return When{}, invalidWhen(fmt.Sprintf("%q is not a date and time", groups[0]+" "+groups[1]))
	}
	if !at.After(now) {
		return When{}, invalidWhen("that time has already passed")
	}
	return once(at, "once on "+at.Format("2006-01-02 15:04")), nil
}

// parseClock reads a clock time: 24-hour ("17:00", "9h"), or 12-hour with am or pm ("9am", "9:30 pm").
func parseClock(text string) (int, int, error) {
	match := clockPattern.FindStringSubmatch(text)
	if match == nil {
		return 0, 0, invalidWhen(fmt.Sprintf("%q is not a time of day", text))
	}
	hour, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, 0, invalidWhen(fmt.Sprintf("%q is not a time of day", text))
	}
	minute := 0
	if match[2] != "" {
		minute, _ = strconv.Atoi(match[2])
	}
	if minute > 59 {
		return 0, 0, invalidWhen(fmt.Sprintf("%q has minutes beyond 59", text))
	}
	switch match[3] {
	case "am", "pm":
		if hour < 1 || hour > 12 {
			return 0, 0, invalidWhen(fmt.Sprintf("%q is not a 12-hour time", text))
		}
		if hour == 12 {
			hour = 0
		}
		if match[3] == "pm" {
			hour += 12
		}
	default:
		if hour > 23 {
			return 0, 0, invalidWhen(fmt.Sprintf("%q is not a time of day", text))
		}
	}
	return hour, minute, nil
}

func atoiIn(text string, low int, high int, unit string) (int, error) {
	n, err := strconv.Atoi(text)
	if err != nil || n < low || n > high {
		return 0, invalidWhen(fmt.Sprintf("%s must be between %d and %d", unit, low, high))
	}
	return n, nil
}

func clockText(hour int, minute int) string {
	return fmt.Sprintf("%02d:%02d", hour, minute)
}

func recurring(expression string, summary string) When {
	return When{Kind: ScheduleRecurring, Cron: expression, Summary: summary + " (cron " + expression + ")"}
}

func once(at time.Time, summary string) When {
	return When{Kind: ScheduleOnce, RunAt: at, Summary: summary}
}

func invalidWhen(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidSchedule, reason)
}

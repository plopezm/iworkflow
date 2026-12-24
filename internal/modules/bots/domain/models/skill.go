package models

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// SkillKind says how a skill is used: the model reads its markdown instructions, or the bot runs its script.
type SkillKind string

const (
	// SkillMarkdown is a skill whose instructions the model loads on demand.
	SkillMarkdown SkillKind = "markdown"
	// SkillScript is a skill whose command the bot runs with the model's input on stdin.
	SkillScript SkillKind = "script"
)

// Limits of a skill.
const (
	maxSkillDescriptionLength = 200
	maxSkillInstructionsBytes = 32 << 10
	maxSkillSchemaBytes       = 16 << 10
	maxSkillArgs              = 32
	// DefaultSkillTimeout bounds a script run that does not set its own timeout.
	DefaultSkillTimeout = 60 * time.Second
	// MaxSkillTimeout is the longest timeout a script skill may set.
	MaxSkillTimeout = 10 * time.Minute
)

// skillNamePattern is the shape of a skill name: 1 to 48 characters, lower case letters, digits, '_' and '-', starting
// with a letter or a digit. The name is also the identifier the model uses to call the skill.
var skillNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

// isInterpreter reports whether a bare command name (one without a path) may start a script: a shell or an
// interpreter, resolved on the PATH when the script runs. Any other command must be a path inside the bot's directory.
func isInterpreter(name string) bool {
	switch name {
	case "sh", "bash", "python3", "node":
		return true
	}
	return false
}

// isReservedSkillName reports whether a name belongs to a built-in tool, so a skill can never shadow one.
func isReservedSkillName(name string) bool {
	switch name {
	case "memory", "memory_save", "memory_search", "session_search", "skill_manage", "cronjob_manage", "notify", "http_request",
		"read", "write", "edit", "bash", "web_search", "web_fetch", "skills_list", "skill_view", "skill_run":
		return true
	}
	return false
}

// SkillSpec is the editable data of a skill. Markdown skills set Instructions; script skills set Command, InputSchema
// and, optionally, Timeout.
type SkillSpec struct {
	Name        string
	Description string
	Kind        SkillKind
	// Instructions is the markdown text the model reads (markdown skills only).
	Instructions string
	// Command is the argv of the script: Command[0] is a path inside the bot's directory or a bare interpreter name
	// (sh, bash, python3, node); the other elements are arguments. It runs without a shell (script skills only).
	Command []string
	// InputSchema is the JSON object schema of the input the model sends, validated before the script runs.
	InputSchema string
	// Timeout ends the script run. Zero means DefaultSkillTimeout.
	Timeout time.Duration
}

// Skill is a named capability of a bot: markdown instructions the model loads on demand, or a script the bot runs with
// input the model sends. A Skill is immutable; its name is its identity within the bot.
type Skill struct {
	name         string
	description  string
	kind         SkillKind
	instructions string
	command      []string
	inputSchema  string
	timeout      time.Duration
	updatedAt    time.Time
}

// NewSkill validates the spec and builds the skill, stamped with updatedAt. The name is 1 to 48 characters of a-z,
// 0-9, '_' and '-', and must not be the name of a built-in tool. The description is trimmed and must be 1 to 200
// characters on one line: no control character and no line or paragraph separator. A markdown skill has instructions of at most 32 KiB and nothing else. A script skill has a command of 1 to
// 32 arguments, an input schema the validator understands (at most 16 KiB) and a timeout: zero means 60 seconds, and
// the timeout must be a whole number of seconds up to 10 minutes.
func NewSkill(spec SkillSpec, updatedAt time.Time) (Skill, error) {
	if skillNamePattern.MatchString(spec.Name) && isReservedSkillName(spec.Name) {
		return Skill{}, invalidSkill(fmt.Sprintf("the name %q is reserved for a built-in tool", spec.Name))
	}
	return ReviseSkill(spec, updatedAt)
}

// ReviseSkill validates a skill the way NewSkill does, except for the reserved names. It builds the new content of a skill
// that exists already, and the rows the file stores: a skill created before a name was reserved keeps that name, so the
// user can still read, edit and delete it. A new skill never goes through here.
func ReviseSkill(spec SkillSpec, updatedAt time.Time) (Skill, error) {
	if !skillNamePattern.MatchString(spec.Name) {
		return Skill{}, invalidSkill("the name must be 1 to 48 characters: a-z, 0-9, '_' or '-', starting with a letter or a digit")
	}
	description := strings.TrimSpace(spec.Description)
	switch {
	case description == "":
		return Skill{}, invalidSkill("the description is required")
	case utf8.RuneCountInString(description) > maxSkillDescriptionLength:
		return Skill{}, invalidSkill("the description is too long")
	case hasControlCharacter(description):
		return Skill{}, invalidSkill("the description must be one line: no control character or line break")
	}
	skill := Skill{name: spec.Name, description: description, kind: spec.Kind, updatedAt: updatedAt}
	var err error
	switch spec.Kind {
	case SkillMarkdown:
		err = skill.setMarkdown(spec)
	case SkillScript:
		err = skill.setScript(spec)
	default:
		err = invalidSkill(fmt.Sprintf("the kind %q must be markdown or script", spec.Kind))
	}
	if err != nil {
		return Skill{}, err
	}
	return skill, nil
}

func (s *Skill) setMarkdown(spec SkillSpec) error {
	switch {
	case strings.TrimSpace(spec.Instructions) == "":
		return invalidSkill("a markdown skill needs instructions")
	case len(spec.Instructions) > maxSkillInstructionsBytes:
		return invalidSkill("the instructions are too large: at most 32 KiB")
	case len(spec.Command) > 0:
		return invalidSkill("a markdown skill has no command")
	case spec.InputSchema != "":
		return invalidSkill("a markdown skill has no input schema")
	case spec.Timeout != 0:
		return invalidSkill("a markdown skill has no timeout")
	}
	s.instructions = spec.Instructions
	return nil
}

func (s *Skill) setScript(spec SkillSpec) error {
	if spec.Instructions != "" {
		return invalidSkill("a script skill has no instructions")
	}
	if err := checkCommand(spec.Command); err != nil {
		return err
	}
	timeout, err := resolveSkillTimeout(spec.Timeout)
	if err != nil {
		return err
	}
	if spec.InputSchema == "" {
		return invalidSkill("a script skill needs an input schema")
	}
	if len(spec.InputSchema) > maxSkillSchemaBytes {
		return invalidSkill("the input schema is too large: at most 16 KiB")
	}
	if err := CheckSkillSchema(spec.InputSchema); err != nil {
		return err
	}
	s.command = append([]string(nil), spec.Command...)
	s.inputSchema = spec.InputSchema
	s.timeout = timeout
	return nil
}

// checkCommand validates the argv of a script skill. It checks the shape and the bare-name allowlist; the paths are
// judged against the bot's directory by the adapter that owns the file system.
func checkCommand(command []string) error {
	switch {
	case len(command) == 0:
		return invalidSkill("a script skill needs a command")
	case len(command) > maxSkillArgs:
		return invalidSkill("the command has at most 32 arguments")
	case strings.TrimSpace(command[0]) == "":
		return invalidSkill("the command's first element is empty")
	}
	for _, arg := range command {
		if strings.ContainsRune(arg, 0) {
			return invalidSkill(fmt.Sprintf("the command argument %q contains a NUL byte", arg))
		}
	}
	if !strings.Contains(command[0], "/") && !isInterpreter(command[0]) {
		return invalidSkill(fmt.Sprintf("the bare command %q is not in the allowlist (sh, bash, python3, node); name a path inside the bot's directory instead", command[0]))
	}
	return nil
}

func resolveSkillTimeout(timeout time.Duration) (time.Duration, error) {
	switch {
	case timeout == 0:
		return DefaultSkillTimeout, nil
	case timeout < 0 || timeout > MaxSkillTimeout:
		return 0, invalidSkill("the timeout must be above zero and at most 10 minutes")
	case timeout%time.Second != 0:
		return 0, invalidSkill("the timeout must be a whole number of seconds")
	}
	return timeout, nil
}

// RestoreSkill rebuilds a stored skill, validating it again.
func RestoreSkill(spec SkillSpec, updatedAt time.Time) (Skill, error) {
	return ReviseSkill(spec, updatedAt)
}

// Name is the identifier of the skill within its bot.
func (s Skill) Name() string { return s.name }

// Description says what the skill is for, in one line.
func (s Skill) Description() string { return s.description }

// Kind is markdown or script.
func (s Skill) Kind() SkillKind { return s.kind }

// Instructions is the markdown text of a markdown skill; empty for a script skill.
func (s Skill) Instructions() string { return s.instructions }

// Command returns a copy of the argv of a script skill; nil for a markdown skill.
func (s Skill) Command() []string { return append([]string(nil), s.command...) }

// InputSchema is the JSON schema of the input of a script skill; empty for a markdown skill.
func (s Skill) InputSchema() string { return s.inputSchema }

// Timeout is how long a script run may take; zero for a markdown skill.
func (s Skill) Timeout() time.Duration { return s.timeout }

// UpdatedAt is when the skill was last created or changed.
func (s Skill) UpdatedAt() time.Time { return s.updatedAt }

// isControlCharacter reports whether r is a C0 or C1 control character, DEL, or a Unicode line or paragraph separator.
func isControlCharacter(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// hasControlCharacter reports whether text holds a control character or a line or paragraph separator.
func hasControlCharacter(text string) bool {
	return strings.IndexFunc(text, isControlCharacter) >= 0
}

// FlattenControlCharacters returns text with every control character and line or paragraph separator replaced by a
// space, so that it can be printed on one line whatever it holds.
func FlattenControlCharacters(text string) string {
	return strings.Map(func(r rune) rune {
		if isControlCharacter(r) {
			return ' '
		}
		return r
	}, text)
}

func invalidSkill(reason string) error { return fmt.Errorf("%w: %s", berrors.ErrInvalidSkill, reason) }

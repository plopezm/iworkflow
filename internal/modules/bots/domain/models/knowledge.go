package models

import (
	"fmt"
	"strings"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// MaxKnowledgeSources is how many sources one bot keeps. Removing one makes room for another.
const MaxKnowledgeSources int = 50

// MaxKnowledgeLength is the longest source, in characters. A source is stored as one memory, which holds at most this many.
const MaxKnowledgeLength int = maxMemoryLength

// maxKnowledgeNameLength is the longest name of a text source, in characters.
const maxKnowledgeNameLength int = 200

// KnowledgeKind is how a source was given: as text the bot or the user wrote, or as a web page.
type KnowledgeKind string

const (
	// KnowledgeText is a text: a note with a name.
	KnowledgeText KnowledgeKind = "text"
	// KnowledgeURL is a web page, identified by its canonical address.
	KnowledgeURL KnowledgeKind = "url"
)

// KnowledgeLocator returns the locator of a source of the kind: the trimmed name of a text, or the canonical address of a
// web page. Two sources of one kind with the same locator are the same source. It fails with ErrInvalidKnowledge.
func KnowledgeLocator(kind KnowledgeKind, raw string) (string, error) {
	switch kind {
	case KnowledgeText:
		name := strings.TrimSpace(raw)
		switch {
		case name == "":
			return "", invalidKnowledge("the name of a text source is required")
		case utf8.RuneCountInString(name) > maxKnowledgeNameLength:
			return "", invalidKnowledge(fmt.Sprintf("the name is longer than %d characters", maxKnowledgeNameLength))
		}
		return name, nil
	case KnowledgeURL:
		canonical, ok := WebAddress(raw)
		if !ok {
			return "", invalidKnowledge("the address must be an absolute http or https address without credentials")
		}
		return canonical, nil
	}
	return "", invalidKnowledge(fmt.Sprintf("%q is not a kind of source", kind))
}

// KnowledgeSource is a text or a web page the bot ingested. Its id is the id of the memory that holds its text.
type KnowledgeSource struct {
	id      string
	kind    KnowledgeKind
	locator string
}

// NewKnowledgeSource validates a source. The locator must already be in its canonical form (see KnowledgeLocator).
func NewKnowledgeSource(id string, kind KnowledgeKind, locator string) (KnowledgeSource, error) {
	if err := ValidateID(id); err != nil {
		return KnowledgeSource{}, err
	}
	canonical, err := KnowledgeLocator(kind, locator)
	if err != nil {
		return KnowledgeSource{}, err
	}
	if canonical != locator {
		return KnowledgeSource{}, invalidKnowledge("the locator is not in its canonical form")
	}
	return KnowledgeSource{id: id, kind: kind, locator: locator}, nil
}

// ID is the id of the source, which is the id of its memory.
func (s KnowledgeSource) ID() string { return s.id }

// Kind says how the source was given.
func (s KnowledgeSource) Kind() KnowledgeKind { return s.kind }

// Locator is the name of a text source or the canonical address of a web page.
func (s KnowledgeSource) Locator() string { return s.locator }

// Label names the source for the model and the user: its kind and its locator. The zero source has no label.
func (s KnowledgeSource) Label() string {
	if s.kind == "" {
		return ""
	}
	return string(s.kind) + ": " + s.locator
}

func invalidKnowledge(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidKnowledge, reason)
}

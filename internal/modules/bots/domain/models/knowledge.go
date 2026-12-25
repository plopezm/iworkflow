package models

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// MaxKnowledgeSources is how many sources one bot keeps. Removing one makes room for another.
const MaxKnowledgeSources int = 50

// MaxKnowledgeLength is the longest source, in characters. A source is stored as one memory, which holds at most this many.
const MaxKnowledgeLength int = maxMemoryLength

// maxKnowledgeNameLength is the longest name of a text source, in characters.
const maxKnowledgeNameLength int = 200

// maxKnowledgeIntegrationLength is the longest locator of an issue or a request, in bytes.
const maxKnowledgeIntegrationLength int = 256

// integrationLocator is an integration id, a colon, and the resource the integration names for the object (see
// outbound.Integration.Resource): letters, digits and ._/@+- only.
var integrationLocator = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}:[A-Za-z0-9._/@+-]+$`)

// KnowledgeKind is how a source was given: as text the bot or the user wrote, as a web page, as a file or a folder of the
// bot's directory or an assigned workspace, or as an issue or a pull request read through an integration.
type KnowledgeKind string

const (
	// KnowledgeText is a text: a note with a name.
	KnowledgeText KnowledgeKind = "text"
	// KnowledgeURL is a web page, identified by its canonical address.
	KnowledgeURL KnowledgeKind = "url"
	// KnowledgeFile is one file, identified by its real path.
	KnowledgeFile KnowledgeKind = "file"
	// KnowledgeFolder is a folder of files, identified by its real path.
	KnowledgeFolder KnowledgeKind = "folder"
	// KnowledgeIssue is an issue read through an integration, identified by the integration and the resource it names.
	KnowledgeIssue KnowledgeKind = "issue"
	// KnowledgePR is a pull or merge request read through an integration, identified like an issue.
	KnowledgePR KnowledgeKind = "pr"
)

// External reports whether the text of the kind comes from outside the bot: a web page, or an issue or a request read
// through an integration. Such a source marks the conversation that adds or recalls it as having read external content.
func (k KnowledgeKind) External() bool {
	return k == KnowledgeURL || k == KnowledgeIssue || k == KnowledgePR
}

// KnowledgeLocator returns the locator of a source of the kind: the trimmed name of a text, the canonical address of a web
// page, the real absolute path of a file or a folder, or "integration:resource" for an issue or a request. Two sources of one
// kind with the same locator are the same source. It fails with ErrInvalidKnowledge.
func KnowledgeLocator(kind KnowledgeKind, raw string) (string, error) {
	switch kind {
	case KnowledgeText:
		name := strings.TrimSpace(raw)
		switch {
		case name == "":
			return "", invalidKnowledge("the name of a text source is required")
		case utf8.RuneCountInString(name) > maxKnowledgeNameLength:
			return "", invalidKnowledge(fmt.Sprintf("the name is longer than %d characters", maxKnowledgeNameLength))
		case strings.IndexFunc(name, unicode.IsControl) >= 0:
			return "", invalidKnowledge("the name cannot contain control characters, such as a line break")
		}
		return name, nil
	case KnowledgeURL:
		canonical, ok := WebAddress(raw)
		if !ok {
			return "", invalidKnowledge("the address must be an absolute http or https address without credentials")
		}
		return canonical, nil
	case KnowledgeFile, KnowledgeFolder:
		if raw == "" || strings.IndexFunc(raw, unicode.IsControl) >= 0 || !filepath.IsAbs(raw) || filepath.Clean(raw) != raw {
			return "", invalidKnowledge("the path must be the clean absolute path of the file or folder, without control characters")
		}
		return raw, nil
	case KnowledgeIssue, KnowledgePR:
		if len(raw) > maxKnowledgeIntegrationLength || !integrationLocator.MatchString(raw) {
			return "", invalidKnowledge("the locator must be the integration and the resource of the issue or request")
		}
		return raw, nil
	}
	return "", invalidKnowledge(fmt.Sprintf("%q is not a kind of source", kind))
}

// KnowledgeSource is a text, a web page, a file, a folder, an issue or a request the bot ingested. Its id is the id of the
// memory that holds its text.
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

// Locator is the name of a text, the canonical address of a web page, the real path of a file or a folder, or the integration
// and resource of an issue or a request.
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

// FolderFile is one file of a folder source: the memory that holds its text and its name under the folder.
type FolderFile struct {
	MemoryID string
	Name     string
}

// FolderMember says which folder source a file memory belongs to, and the name of the file under the folder.
type FolderMember struct {
	FolderID string
	Name     string
}

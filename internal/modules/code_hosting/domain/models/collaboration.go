//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package models

import (
	"strings"
	"unicode/utf8"

	"iworkflow/internal/modules/code_hosting/domain/errors"
)

// Bounds of the collaboration actions: lists are paged and every input has a limit, so one call never returns or sends an
// unbounded amount of data.
const (
	// MaxPageSize is the largest page a list may ask for.
	MaxPageSize int = 50
	// DefaultPageSize is the page size when the caller gives none.
	DefaultPageSize int = 20
	// MaxPage is the highest page number a list may ask for.
	MaxPage int = 1000
	// maxTitleRunes bounds the title of an issue or a request.
	maxTitleRunes int = 255
	// maxCommentBytes bounds the body of a comment.
	maxCommentBytes int = 65536
	// maxProjectBytes bounds a project path, which is part of an approval scope.
	maxProjectBytes int = 255
	// maxBranchBytes bounds a branch name.
	maxBranchBytes int = 255
)

// ListState selects the requests or issues a list returns.
type ListState string

const (
	// StateOpen lists the open ones.
	StateOpen ListState = "open"
	// StateClosed lists the closed ones.
	StateClosed ListState = "closed"
	// StateAll lists every one.
	StateAll ListState = "all"
)

// ParseListState accepts only open, closed and all.
func ParseListState(raw string) (ListState, error) {
	switch ListState(raw) {
	case StateOpen, StateClosed, StateAll:
		return ListState(raw), nil
	}
	return "", errors.InvalidInput("state must be open, closed or all")
}

// Page is one page of a list: its number (from 1) and its size.
type Page struct {
	number int
	size   int
}

// NewPage validates the bounds of a page. A page number from 1 to MaxPage and a size from 1 to MaxPageSize are accepted.
func NewPage(number int, size int) (Page, error) {
	if number < 1 || number > MaxPage {
		return Page{}, errors.InvalidInput("page must be between 1 and 1000")
	}
	if size < 1 || size > MaxPageSize {
		return Page{}, errors.InvalidInput("per_page must be between 1 and 50")
	}
	return Page{number: number, size: size}, nil
}

// Number is the page number, from 1.
func (p Page) Number() int { return p.number }

// Size is the number of entries the page asks for.
func (p Page) Size() int { return p.size }

// ThreadKind is the conversation a comment goes to: an issue, or a pull or merge request.
type ThreadKind string

const (
	// ThreadIssue is an issue.
	ThreadIssue ThreadKind = "issue"
	// ThreadChange is a pull request (GitHub) or a merge request (GitLab).
	ThreadChange ThreadKind = "change"
)

// Repository is the provider-neutral view of a repository.
type Repository struct {
	Project       string
	Description   string
	DefaultBranch string
	WebURL        string
	Private       bool
}

// Issue is the provider-neutral view of an issue. State is `open` or `closed`.
type Issue struct {
	Number      uint64
	Title       string
	Description string
	State       string
	Author      string
	WebURL      string
}

// NewIssue is the content of an issue to create.
type NewIssue struct {
	Title       string
	Description string
}

// NewIssueDraft validates an issue to create: the title is trimmed, required and at most 255 characters. The description is
// kept as it was typed.
func NewIssueDraft(title string, description string) (NewIssue, error) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > maxTitleRunes {
		return NewIssue{}, errors.InvalidInput("the title is required and must be at most 255 characters")
	}
	return NewIssue{Title: trimmed, Description: description}, nil
}

// Comment is a comment the provider stored; ID is its number on the provider.
type Comment struct {
	ID uint64
}

// ValidateProjectPath checks the project of a request before it reaches the provider. The path uses letters, digits, '.', '_'
// and '-' separated by '/', with no empty or dot segments. GitHub needs exactly owner/repo; GitLab needs a namespace and a
// project, so at least one '/'.
func ValidateProjectPath(provider HostingProvider, project string) error {
	valid := project != "" && len(project) <= maxProjectBytes
	segments := strings.Split(project, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			valid = false
		}
		for _, r := range segment {
			if !isProjectRune(r) {
				valid = false
			}
		}
	}
	if provider == GitHub && len(segments) != 2 {
		valid = false
	}
	if provider == GitLab && len(segments) < 2 {
		valid = false
	}
	if !valid {
		return errors.InvalidProjectPath(provider, project)
	}
	return nil
}

// ValidateNumber refuses the number 0: issues and requests are numbered from 1.
func ValidateNumber(number uint64) error {
	if number == 0 {
		return errors.InvalidInput("the number must be at least 1")
	}
	return nil
}

// ValidateCommentBody refuses an empty comment and one over 64 KiB.
func ValidateCommentBody(body string) error {
	if strings.TrimSpace(body) == "" || len(body) > maxCommentBytes {
		return errors.InvalidInput("the comment must not be empty and must be at most 65536 bytes")
	}
	return nil
}

// ValidateNewMergeRequest checks a request to open: both branches are valid and different, and the title is set. The
// branches are checked before the title, so the first error names the first thing to fix.
func ValidateNewMergeRequest(request NewMergeRequest) error {
	if !validBranch(request.SourceBranch) || !validBranch(request.TargetBranch) {
		return errors.InvalidInput("the branch names must use letters, digits and ._/-, without '..'")
	}
	if request.SourceBranch == request.TargetBranch {
		return errors.SameSourceAndTarget(request.SourceBranch)
	}
	title := strings.TrimSpace(request.Title)
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		return errors.InvalidInput("the title is required and must be at most 255 characters")
	}
	return nil
}

// validBranch accepts a short branch name made of letters, digits and ._/-, that does not start with '-' or '/', has no '..'
// and does not end with '/'.
func validBranch(name string) bool {
	if name == "" || len(name) > maxBranchBytes || strings.Contains(name, "..") {
		return false
	}
	if strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") {
		return false
	}
	for _, r := range name {
		if !isProjectRune(r) && r != '/' {
			return false
		}
	}
	return true
}

// isProjectRune reports whether r may appear in a project path or a branch name: ASCII letters, digits, '.', '_' and '-'.
func isProjectRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return r == '.' || r == '_' || r == '-'
}

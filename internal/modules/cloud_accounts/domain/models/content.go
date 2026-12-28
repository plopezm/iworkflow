// Package models holds the entities and value objects of the cloud accounts feature.
package models

import (
	"fmt"
	"net/mail"
	"strings"
	"time"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
)

const (
	// MaxTextBytes caps the text of a message or file, read or written.
	MaxTextBytes int = 1 << 20
	// MaxSearchResults caps one search.
	MaxSearchResults int = 50
)

// MailSummary is one message of a search.
type MailSummary struct {
	ID      string
	From    string
	To      []string
	Subject string
	Date    time.Time
	Snippet string
}

// MailSearchResult is the answer of a mail search. Omitted counts the matching messages the provider did not return (a
// message that failed to load, or the rest of the listing after the provider kept failing), so the result is incomplete
// when it is above zero. RecipientsUnread says that the To recipients of some messages could not be read; those messages
// are kept without them.
type MailSearchResult struct {
	Messages         []MailSummary
	Omitted          int
	RecipientsUnread bool
}

// Incomplete says whether matching messages are missing from Messages.
func (r MailSearchResult) Incomplete() bool { return r.Omitted > 0 }

// MailMessage is a whole message. Body is plain text.
type MailMessage struct {
	MailSummary
	Cc   []string
	Body string
}

// OutgoingMail is a plain-text message to draft or send. Build it with NewOutgoingMail.
type OutgoingMail struct {
	to      []string
	cc      []string
	bcc     []string
	subject string
	body    string
}

// NewOutgoingMail validates the recipients and refuses header injection. It needs at least one recipient.
func NewOutgoingMail(to []string, cc []string, bcc []string, subject string, body string) (OutgoingMail, error) {
	if len(to)+len(cc)+len(bcc) == 0 {
		return OutgoingMail{}, fmt.Errorf("%w: it needs a recipient", cerrors.ErrInvalidMail)
	}
	for _, list := range [][]string{to, cc, bcc} {
		for _, address := range list {
			parsed, err := mail.ParseAddress(address)
			if err != nil || parsed.Address != address || strings.ContainsAny(address, "\r\n") {
				return OutgoingMail{}, fmt.Errorf("%w: %q is not a plain email address", cerrors.ErrInvalidMail, address)
			}
		}
	}
	if strings.ContainsAny(subject, "\r\n") {
		return OutgoingMail{}, fmt.Errorf("%w: the subject must be one line", cerrors.ErrInvalidMail)
	}
	if len(body) > MaxTextBytes {
		return OutgoingMail{}, fmt.Errorf("%w: %w", cerrors.ErrInvalidMail, cerrors.ErrTooLarge)
	}
	return OutgoingMail{
		to:      append([]string(nil), to...),
		cc:      append([]string(nil), cc...),
		bcc:     append([]string(nil), bcc...),
		subject: subject,
		body:    body,
	}, nil
}

// To returns the main recipients.
func (m OutgoingMail) To() []string { return append([]string(nil), m.to...) }

// Cc returns the copied recipients.
func (m OutgoingMail) Cc() []string { return append([]string(nil), m.cc...) }

// Bcc returns the hidden recipients.
func (m OutgoingMail) Bcc() []string { return append([]string(nil), m.bcc...) }

// Subject is one line, possibly empty.
func (m OutgoingMail) Subject() string { return m.subject }

// Body is the plain-text body.
func (m OutgoingMail) Body() string { return m.body }

// FileSummary is one file of a search.
type FileSummary struct {
	ID       string
	Name     string
	MIMEType string
	Size     int64
	Modified time.Time
}

// FileContent is a file with its text.
type FileContent struct {
	FileSummary
	Text string
}

// NewFile is a text file to upload to the root of the drive. Build it with NewTextFile.
type NewFile struct {
	name    string
	content string
}

// NewTextFile validates the name (one path segment) and the size of the content.
func NewTextFile(name string, content string) (NewFile, error) {
	if strings.TrimSpace(name) == "" || len(name) > 200 || name == "." || name == ".." || strings.ContainsAny(name, "/\\:*?\"<>|\r\n\x00") {
		return NewFile{}, fmt.Errorf("%w: %q is not a file name", cerrors.ErrInvalidFile, name)
	}
	if len(content) > MaxTextBytes {
		return NewFile{}, fmt.Errorf("%w: %w", cerrors.ErrInvalidFile, cerrors.ErrTooLarge)
	}
	return NewFile{name: name, content: content}, nil
}

// Name is the file name.
func (f NewFile) Name() string { return f.name }

// Content is the text of the file.
func (f NewFile) Content() string { return f.content }

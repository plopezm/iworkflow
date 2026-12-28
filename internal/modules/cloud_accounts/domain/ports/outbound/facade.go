// Package outbound holds the facade over the mail and file providers. Every provider is an adapter of these ports.
//
// An adapter receives an *http.Client that already authenticates its requests; it never handles tokens or passwords.
// It maps a refused credential to errors.ErrUnauthorized, a missing object to errors.ErrNotFound and any other provider
// failure to errors.ErrProvider, without putting response bodies or headers that may carry credentials in the error.
package outbound

import (
	"context"

	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

// Mail is the mailbox of one account.
type Mail interface {
	// Search returns the newest messages matching query, at most limit (1..models.MaxSearchResults). An empty query lists
	// the newest messages of the mailbox. A result that left matches out says so in Omitted; it is never silent.
	Search(ctx context.Context, query string, limit int) (models.MailSearchResult, error)
	Read(ctx context.Context, id string) (models.MailMessage, error)
	// CreateDraft stores the message without sending it and returns the draft id.
	CreateDraft(ctx context.Context, message models.OutgoingMail) (string, error)
	Send(ctx context.Context, message models.OutgoingMail) error
}

// Files is the drive of one account. An account without a drive has no Files.
type Files interface {
	// Search returns the files matching query, at most limit (1..models.MaxSearchResults). An empty query lists the most
	// recently modified files.
	Search(ctx context.Context, query string, limit int) ([]models.FileSummary, error)
	// ReadText returns the text of a file, exporting provider documents to text. It fails with errors.ErrNotText for
	// binary content and errors.ErrTooLarge above models.MaxTextBytes.
	ReadText(ctx context.Context, id string) (models.FileContent, error)
	// Upload creates a new text file; it never overwrites one.
	Upload(ctx context.Context, file models.NewFile) (models.FileSummary, error)
}

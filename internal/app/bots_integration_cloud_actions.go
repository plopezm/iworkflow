package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	botsmodels "iworkflow/internal/modules/bots/domain/models"
	cloudmodels "iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/facade"
)

const (
	// cloudDefaultSearchLimit is the number of results a search returns when the model names no limit.
	cloudDefaultSearchLimit int = 10
	// cloudMaxQueryBytes caps the text of a search.
	cloudMaxQueryBytes int = 256
	// cloudMaxIDBytes caps the id of a message or a file the model names.
	cloudMaxIDBytes int = 512
	// cloudDigestBytes is how many bytes of the SHA-256 a resource keeps: 96 bits, enough to tell two targets apart.
	cloudDigestBytes int = 12
)

// Schemas of the arguments. The integrations tool refuses any key they do not name.
const (
	cloudSearchSchema   = `{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}},"additionalProperties":false}`
	cloudIDSchema       = `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`
	cloudOutgoingSchema = `{"type":"object","properties":{"to":{"type":"array","items":{"type":"string"}},"cc":{"type":"array","items":{"type":"string"}},"bcc":{"type":"array","items":{"type":"string"}},"subject":{"type":"string"},"body":{"type":"string"}},"required":["to","subject","body"],"additionalProperties":false}`
	cloudUploadSchema   = `{"type":"object","properties":{"name":{"type":"string"},"content":{"type":"string"}},"required":["name","content"],"additionalProperties":false}`
)

// cloudActionDef is one typed action of a cloud account. drive marks the actions only an account with a drive has.
type cloudActionDef struct {
	name        string
	description string
	access      botsmodels.IntegrationAccess
	schema      string
	drive       bool
}

// cloudActionDefs lists the actions. There is no delete, move, label, share or attachment on purpose.
var cloudActionDefs = []cloudActionDef{
	{name: "mail_search", description: "Search the mailbox. Returns the newest matching messages as JSON.", access: botsmodels.AccessRead, schema: cloudSearchSchema},
	{name: "mail_read", description: "Read one message by id: its headers and plain-text body.", access: botsmodels.AccessRead, schema: cloudIDSchema},
	{name: "mail_draft", description: "Save a plain-text message as a draft, without sending it. Needs the user's approval.", access: botsmodels.AccessWrite, schema: cloudOutgoingSchema},
	{name: "mail_send", description: "Send a plain-text message. Needs the user's approval.", access: botsmodels.AccessWrite, schema: cloudOutgoingSchema},
	{name: "files_search", description: "Search the drive. Returns the matching files as JSON.", access: botsmodels.AccessRead, schema: cloudSearchSchema, drive: true},
	{name: "files_read", description: "Read the text of one file by id. Provider documents are exported to text.", access: botsmodels.AccessRead, schema: cloudIDSchema, drive: true},
	{name: "files_upload", description: "Create a new text file in the root of the drive. Never overwrites. Needs the user's approval.", access: botsmodels.AccessWrite, schema: cloudUploadSchema, drive: true},
}

// cloudActionsOf returns the actions of an account of the kind: the drive actions only when the kind has a drive.
func cloudActionsOf(kind cloudmodels.Kind) ([]botsmodels.IntegrationAction, error) {
	out := make([]botsmodels.IntegrationAction, 0, len(cloudActionDefs))
	for _, def := range cloudActionDefs {
		if def.drive && kind == cloudmodels.KindExchange {
			continue
		}
		action, err := botsmodels.NewIntegrationAction(def.name, def.description, def.access, json.RawMessage(def.schema))
		if err != nil {
			return nil, fmt.Errorf("action %s: %w", def.name, err)
		}
		out = append(out, action)
	}
	return out, nil
}

// refusalf is a call refused before it runs. The reason reaches the model and the user.
func refusalf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidIntegrationArguments, fmt.Sprintf(format, args...))
}

// outgoingArgs are the arguments of mail_draft and mail_send.
type outgoingArgs struct {
	To      []string `json:"to"`
	Cc      []string `json:"cc"`
	Bcc     []string `json:"bcc"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
}

// uploadArgs are the arguments of files_upload.
type uploadArgs struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// searchArgs are the arguments of mail_search and files_search.
type searchArgs struct {
	Query string `json:"query"`
	Limit *int   `json:"limit"`
}

// idArgs are the arguments of mail_read and files_read.
type idArgs struct {
	ID string `json:"id"`
}

// parseOutgoing checks a message the way the mail port will: at least one recipient, plain addresses, one-line subject.
func parseOutgoing(args json.RawMessage) (cloudmodels.OutgoingMail, error) {
	var in outgoingArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return cloudmodels.OutgoingMail{}, refusalf("the arguments are not a message: %v", err)
	}
	message, err := cloudmodels.NewOutgoingMail(in.To, in.Cc, in.Bcc, in.Subject, in.Body)
	if err != nil {
		return cloudmodels.OutgoingMail{}, refusalf("%v", err)
	}
	return message, nil
}

// parseUpload checks a new file: one path segment for the name and a bounded text.
func parseUpload(args json.RawMessage) (cloudmodels.NewFile, error) {
	var in uploadArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return cloudmodels.NewFile{}, refusalf("the arguments are not a file: %v", err)
	}
	file, err := cloudmodels.NewTextFile(in.Name, in.Content)
	if err != nil {
		return cloudmodels.NewFile{}, refusalf("%v", err)
	}
	return file, nil
}

// parseSearch checks a search: a bounded query and a limit between 1 and the maximum, the default when none is named.
func parseSearch(args json.RawMessage) (string, int, error) {
	var in searchArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return "", 0, refusalf("the arguments are not a search: %v", err)
	}
	if len(in.Query) > cloudMaxQueryBytes {
		return "", 0, refusalf("the query is longer than %d bytes", cloudMaxQueryBytes)
	}
	limit := cloudDefaultSearchLimit
	if in.Limit != nil {
		limit = *in.Limit
	}
	if limit < 1 || limit > cloudmodels.MaxSearchResults {
		return "", 0, refusalf("the limit must be between 1 and %d", cloudmodels.MaxSearchResults)
	}
	return in.Query, limit, nil
}

// parseID checks the id of a message or a file: present and bounded.
func parseID(args json.RawMessage) (string, error) {
	var in idArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return "", refusalf("the arguments are not an id: %v", err)
	}
	if in.ID == "" || len(in.ID) > cloudMaxIDBytes {
		return "", refusalf("the id is required and at most %d bytes", cloudMaxIDBytes)
	}
	return in.ID, nil
}

// cloudResourceOf names the target of an action on one account. A mail names its recipients, as a set, so the same recipients
// are the same target and any other recipient is another one; a file names its name. The account id is part of the digest, so
// a grant for a deleted account does not carry over to a new account that reuses its alias. The digest hashes every part, so
// the resource is always inside the shape a scope allows, and it is the same for the same account and target.
func cloudResourceOf(accountID string, action string, args json.RawMessage) (string, error) {
	account := "account:" + accountID
	switch action {
	case "mail_draft", "mail_send":
		message, err := parseOutgoing(args)
		if err != nil {
			return "", err
		}
		return cloudDigest("recipients", append([]string{account}, recipientTargets(message)...)...), nil
	case "files_upload":
		file, err := parseUpload(args)
		if err != nil {
			return "", err
		}
		return cloudDigest("file", account, file.Name()), nil
	case "mail_search", "mail_read", "files_search", "files_read":
		return cloudDigest("read", account, action, string(args)), nil
	default:
		return "", fmt.Errorf("%w: %s", berrors.ErrUnknownIntegrationAction, action)
	}
}

// recipientTargets is the sorted set of recipients, each tagged with its kind (to, cc or bcc), in lower case.
func recipientTargets(message cloudmodels.OutgoingMail) []string {
	groups := map[string][]string{"to": message.To(), "cc": message.Cc(), "bcc": message.Bcc()}
	var targets []string
	for tag, addresses := range groups {
		for _, address := range addresses {
			targets = append(targets, tag+":"+strings.ToLower(address))
		}
	}
	sort.Strings(targets)
	return targets
}

// cloudDigest is a short, scope-safe name of a target: the kind and the digest of its parts.
func cloudDigest(kind string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return kind + "-" + hex.EncodeToString(sum[:cloudDigestBytes])
}

// cloudSummaryOf is the headline of a write: the recipients and the subject of a mail, the name of a file.
func cloudSummaryOf(alias string, action string, args json.RawMessage) (string, error) {
	switch action {
	case "mail_draft":
		message, err := parseOutgoing(args)
		if err != nil {
			return "", err
		}
		return "Save a draft to " + joinRecipients(message) + ": " + message.Subject(), nil
	case "mail_send":
		message, err := parseOutgoing(args)
		if err != nil {
			return "", err
		}
		return "Send mail to " + joinRecipients(message) + ": " + message.Subject(), nil
	case "files_upload":
		file, err := parseUpload(args)
		if err != nil {
			return "", err
		}
		return "Upload " + file.Name() + " to the drive of " + alias, nil
	default:
		return "", fmt.Errorf("%w: %s", berrors.ErrUnknownIntegrationAction, action)
	}
}

// mailSummaryJSON is one message of a search, as the model reads it.
type mailSummaryJSON struct {
	ID      string   `json:"id"`
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Date    string   `json:"date,omitempty"`
	Snippet string   `json:"snippet,omitempty"`
}

// mailSearchJSON is the answer of a mail search. Incomplete and Omitted say that matching messages are missing from the list,
// and RecipientsUnread that the recipients of some messages could not be read.
type mailSearchJSON struct {
	Messages         []mailSummaryJSON `json:"messages"`
	Incomplete       bool              `json:"incomplete"`
	Omitted          int               `json:"omitted"`
	RecipientsUnread bool              `json:"recipients_unread"`
}

// mailMessageJSON is one whole message, as the model reads it.
type mailMessageJSON struct {
	mailSummaryJSON
	Cc   []string `json:"cc"`
	Body string   `json:"body"`
}

// fileSummaryJSON is one file of a search.
type fileSummaryJSON struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MIMEType string `json:"mime_type"`
	Size     int64  `json:"size"`
	Modified string `json:"modified,omitempty"`
}

// fileContentJSON is one file with its text.
type fileContentJSON struct {
	fileSummaryJSON
	Text string `json:"text"`
}

// cloudExecute runs one action on the connection. A refused input is an invalid-argument error; a provider failure keeps its
// safe message from the cloud module.
func cloudExecute(ctx context.Context, connection facade.Connection, action string, args json.RawMessage) (string, error) {
	switch action {
	case "mail_search":
		query, limit, err := parseSearch(args)
		if err != nil {
			return "", err
		}
		found, err := connection.Mail.Search(ctx, query, limit)
		if err != nil {
			return "", fmt.Errorf("search the mailbox: %w", err)
		}
		return cloudJSON(mailSearchToJSON(found))
	case "mail_read":
		id, err := parseID(args)
		if err != nil {
			return "", err
		}
		message, err := connection.Mail.Read(ctx, id)
		if err != nil {
			return "", fmt.Errorf("read the message: %w", err)
		}
		return cloudJSON(mailMessageToJSON(message))
	case "mail_draft":
		message, err := parseOutgoing(args)
		if err != nil {
			return "", err
		}
		draftID, err := connection.Mail.CreateDraft(ctx, message)
		if err != nil {
			return "", fmt.Errorf("save the draft: %w", err)
		}
		return cloudJSON(map[string]string{"draft_id": draftID})
	case "mail_send":
		message, err := parseOutgoing(args)
		if err != nil {
			return "", err
		}
		if err := connection.Mail.Send(ctx, message); err != nil {
			return "", fmt.Errorf("send the message: %w", err)
		}
		return cloudJSON(map[string]string{"status": "sent"})
	case "files_search", "files_read", "files_upload":
		if connection.Files == nil {
			return "", fmt.Errorf("%w: %s", berrors.ErrUnknownIntegrationAction, action)
		}
		return cloudExecuteFiles(ctx, connection.Files, action, args)
	default:
		return "", fmt.Errorf("%w: %s", berrors.ErrUnknownIntegrationAction, action)
	}
}

// cloudExecuteFiles runs one drive action.
func cloudExecuteFiles(ctx context.Context, files cloudFiles, action string, args json.RawMessage) (string, error) {
	switch action {
	case "files_search":
		query, limit, err := parseSearch(args)
		if err != nil {
			return "", err
		}
		found, err := files.Search(ctx, query, limit)
		if err != nil {
			return "", fmt.Errorf("search the drive: %w", err)
		}
		return cloudJSON(fileSummariesJSON(found))
	case "files_read":
		id, err := parseID(args)
		if err != nil {
			return "", err
		}
		content, err := files.ReadText(ctx, id)
		if err != nil {
			return "", fmt.Errorf("read the file: %w", err)
		}
		return cloudJSON(fileContentToJSON(content))
	default:
		file, err := parseUpload(args)
		if err != nil {
			return "", err
		}
		created, err := files.Upload(ctx, file)
		if err != nil {
			return "", fmt.Errorf("upload the file: %w", err)
		}
		return cloudJSON(fileSummaryToJSON(created))
	}
}

// cloudFiles is the drive port the actions use, named here so the helpers stay readable.
type cloudFiles interface {
	Search(ctx context.Context, query string, limit int) ([]cloudmodels.FileSummary, error)
	ReadText(ctx context.Context, id string) (cloudmodels.FileContent, error)
	Upload(ctx context.Context, file cloudmodels.NewFile) (cloudmodels.FileSummary, error)
}

func mailSearchToJSON(found cloudmodels.MailSearchResult) mailSearchJSON {
	out := make([]mailSummaryJSON, 0, len(found.Messages))
	for _, message := range found.Messages {
		out = append(out, mailSummaryToJSON(message))
	}
	return mailSearchJSON{
		Messages:         out,
		Incomplete:       found.Incomplete(),
		Omitted:          found.Omitted,
		RecipientsUnread: found.RecipientsUnread,
	}
}

func mailSummaryToJSON(message cloudmodels.MailSummary) mailSummaryJSON {
	return mailSummaryJSON{
		ID: message.ID, From: message.From, To: nonNil(message.To), Subject: message.Subject,
		Date: timeText(message.Date), Snippet: message.Snippet,
	}
}

func mailMessageToJSON(message cloudmodels.MailMessage) mailMessageJSON {
	return mailMessageJSON{mailSummaryJSON: mailSummaryToJSON(message.MailSummary), Cc: nonNil(message.Cc), Body: message.Body}
}

func fileSummariesJSON(found []cloudmodels.FileSummary) []fileSummaryJSON {
	out := make([]fileSummaryJSON, 0, len(found))
	for _, file := range found {
		out = append(out, fileSummaryToJSON(file))
	}
	return out
}

func fileSummaryToJSON(file cloudmodels.FileSummary) fileSummaryJSON {
	return fileSummaryJSON{ID: file.ID, Name: file.Name, MIMEType: file.MIMEType, Size: file.Size, Modified: timeText(file.Modified)}
}

func fileContentToJSON(content cloudmodels.FileContent) fileContentJSON {
	return fileContentJSON{fileSummaryJSON: fileSummaryToJSON(content.FileSummary), Text: content.Text}
}

// nonNil keeps an empty list an empty JSON array, not null.
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// timeText is the instant in RFC 3339, or empty when the provider gave none.
func timeText(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

// cloudJSON encodes a result for the model.
func cloudJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode the result: %w", err)
	}
	return string(raw), nil
}

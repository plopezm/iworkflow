package outbound

// StoredMemory is a memory row as the bot's file holds it, without the domain checks. The history keeps it as it is, so a
// row written before a rule existed can still be deleted or replaced, and its content is never lost.
type StoredMemory struct {
	ID        string
	Content   string
	CreatedAt string
	UpdatedAt string
}

// StoredSkill is a skill row as the bot's file holds it, without the domain checks (see StoredMemory). Command is the
// argv the row holds; it is decoded from the stored JSON, so a row whose command is not JSON is reported, not read.
type StoredSkill struct {
	Name           string
	Description    string
	Kind           string
	Instructions   string
	Command        []string
	InputSchema    string
	TimeoutSeconds int64
	UpdatedAt      string
}

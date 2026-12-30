package state

// KnowledgeNoteCode names a warning of a background ingest. The values are the codes the application gives (the inbound adapter
// copies them); the card words each one in the language of the screen.
type KnowledgeNoteCode string

const (
	NoteIgnoredByGit       KnowledgeNoteCode = "ignored_by_git"
	NoteOutsideRepo        KnowledgeNoteCode = "outside_repo"
	NoteProtectedLeft      KnowledgeNoteCode = "protected_left"
	NoteBinaryLeft         KnowledgeNoteCode = "binary_left"
	NoteLargeLeft          KnowledgeNoteCode = "large_left"
	NoteEmptyLeft          KnowledgeNoteCode = "empty_left"
	NoteMissingLeft        KnowledgeNoteCode = "missing_left"
	NoteOtherLeft          KnowledgeNoteCode = "other_left"
	NoteRefusedLeft        KnowledgeNoteCode = "refused_left"
	NoteUnreadableLeft     KnowledgeNoteCode = "unreadable_left"
	NoteUnreadableDirsLeft KnowledgeNoteCode = "unreadable_dirs_left"
	NoteFilesLimit         KnowledgeNoteCode = "files_limit"
	NoteBytesLimit         KnowledgeNoteCode = "bytes_limit"
	NoteEntriesLimit       KnowledgeNoteCode = "entries_limit"
	NoteFileCut            KnowledgeNoteCode = "file_cut"
	NoteTextCut            KnowledgeNoteCode = "text_cut"
	NoteFilesCut           KnowledgeNoteCode = "files_cut"
	NoteEmbeddingsKept     KnowledgeNoteCode = "embeddings_kept"
)

// The roots of a folder source, by code: the bot's directory or the workspace.
const (
	RootBot       = "bot"
	RootWorkspace = "workspace"
)

// KnowledgeNote is one warning of an ingest, by its code. Count, Limit and Root fill the words of the code.
type KnowledgeNote struct {
	Code  KnowledgeNoteCode
	Count int
	Limit int
	Root  string
}

// KnowledgeFailure names why an ingest stopped without storing its source, by its code.
type KnowledgeFailure string

const (
	FailureUnreadable KnowledgeFailure = "unreadable"
	FailureRefused    KnowledgeFailure = "refused"
	FailureProtected  KnowledgeFailure = "protected"
	FailureNotText    KnowledgeFailure = "not_text"
	FailureNotSource  KnowledgeFailure = "not_source"
	FailureEmpty      KnowledgeFailure = "empty"
	FailureLimit      KnowledgeFailure = "limit"
	FailureStopped    KnowledgeFailure = "stopped"
	FailureOther      KnowledgeFailure = "other"
)

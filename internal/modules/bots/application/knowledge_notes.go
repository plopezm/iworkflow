package application

import (
	"errors"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// KnowledgeNoteCode names a warning of a background ingest: what the reading of a file or a folder left out or cut, or what the
// store kept without its embeddings. The notes reach the screens as codes, so the presentation says them in its own language;
// the model's tool text renders the same codes in English (see the tools adapter).
type KnowledgeNoteCode string

const (
	// NoteIgnoredByGit says the files that git ignores were not read.
	NoteIgnoredByGit KnowledgeNoteCode = "ignored_by_git"
	// NoteOutsideRepo says a git repository above the root was not read; Root names the root.
	NoteOutsideRepo KnowledgeNoteCode = "outside_repo"
	// NoteProtectedLeft counts the protected files left out (Count).
	NoteProtectedLeft KnowledgeNoteCode = "protected_left"
	// NoteBinaryLeft counts the binary or non-UTF-8 files left out (Count).
	NoteBinaryLeft KnowledgeNoteCode = "binary_left"
	// NoteLargeLeft counts the files over the size limit left out (Count); Limit is the limit in KiB.
	NoteLargeLeft KnowledgeNoteCode = "large_left"
	// NoteEmptyLeft counts the empty files left out (Count).
	NoteEmptyLeft KnowledgeNoteCode = "empty_left"
	// NoteMissingLeft counts the tracked files missing from the folder left out (Count).
	NoteMissingLeft KnowledgeNoteCode = "missing_left"
	// NoteOtherLeft counts the links and special files left out (Count).
	NoteOtherLeft KnowledgeNoteCode = "other_left"
	// NoteRefusedLeft counts the files the guard refused left out (Count).
	NoteRefusedLeft KnowledgeNoteCode = "refused_left"
	// NoteUnreadableLeft counts the files that could not be read left out (Count).
	NoteUnreadableLeft KnowledgeNoteCode = "unreadable_left"
	// NoteUnreadableDirsLeft counts the folders that could not be read left out (Count).
	NoteUnreadableDirsLeft KnowledgeNoteCode = "unreadable_dirs_left"
	// NoteFilesLimit says only the first Limit files were read.
	NoteFilesLimit KnowledgeNoteCode = "files_limit"
	// NoteBytesLimit says the folder was cut at Limit MiB of text.
	NoteBytesLimit KnowledgeNoteCode = "bytes_limit"
	// NoteEntriesLimit says the walk stopped after Limit entries.
	NoteEntriesLimit KnowledgeNoteCode = "entries_limit"
	// NoteFileCut says the file was cut: only its first Limit KiB were read.
	NoteFileCut KnowledgeNoteCode = "file_cut"
	// NoteTextCut says the text was cut to its first Limit characters.
	NoteTextCut KnowledgeNoteCode = "text_cut"
	// NoteFilesCut says Count files were cut to their first Limit characters.
	NoteFilesCut KnowledgeNoteCode = "files_cut"
	// NoteEmbeddingsKept says the chunks are kept without embeddings, so search uses only words.
	NoteEmbeddingsKept KnowledgeNoteCode = "embeddings_kept"
)

// The roots that confine a folder source, named by code: the bot's own directory, or the workspace the folder lies in.
const (
	RootBot       = "bot"
	RootWorkspace = "workspace"
)

// KnowledgeNote is one warning of an ingest. Its code names it; Count, Limit and Root fill the words of the code (see each
// code). A note carries no English text: the screens and the model's tool text each word it themselves.
type KnowledgeNote struct {
	Code  KnowledgeNoteCode
	Count int
	Limit int
	Root  string
}

// KnowledgeFailure names why a background ingest stopped without storing its source. The card words it in the language of the
// screen; the job's Err keeps the English reason for the logs.
type KnowledgeFailure string

const (
	// FailureUnreadable is a source the reader could not read for a reason no other code names.
	FailureUnreadable KnowledgeFailure = "unreadable"
	// FailureRefused is a path outside the bot's directory and its workspaces, which is never read.
	FailureRefused KnowledgeFailure = "refused"
	// FailureProtected is a protected file, which is never ingested.
	FailureProtected KnowledgeFailure = "protected"
	// FailureNotText is a file that is binary or not UTF-8 text.
	FailureNotText KnowledgeFailure = "not_text"
	// FailureNotSource is a path that is neither a regular file nor a folder.
	FailureNotSource KnowledgeFailure = "not_source"
	// FailureEmpty is a source with no text to keep.
	FailureEmpty KnowledgeFailure = "empty"
	// FailureLimit is a bot that already keeps the most sources it may.
	FailureLimit KnowledgeFailure = "limit"
	// FailureStopped is an ingest that ended by a panic of the reader or of the store.
	FailureStopped KnowledgeFailure = "stopped"
	// FailureOther is any other failure of the store.
	FailureOther KnowledgeFailure = "other"
)

// The kinds a reader names in the errors it returns (with %w), so the job can tell them apart. The text of each error stays
// English; the kind is what the screens translate.
var (
	ErrSourceRefused         = errors.New("the source is outside the bot's directory and its workspaces")
	ErrSourceProtected       = errors.New("the source is a protected file")
	ErrSourceNotText         = errors.New("the source is binary or not UTF-8 text")
	ErrSourceNotFileOrFolder = errors.New("the source is neither a file nor a folder")
	ErrSourceEmpty           = errors.New("the source holds no text to keep")
)

// failureOf names the failure of a job from the kinds in its error. An error that names no kind has the fallback code.
// KnowledgeFailureOf is the code of a refused or failed source: the reason the refusal names, or FailureOther.
func KnowledgeFailureOf(err error) KnowledgeFailure { return failureOf(err, FailureOther) }

func failureOf(err error, fallback KnowledgeFailure) KnowledgeFailure {
	switch {
	case errors.Is(err, ErrSourceRefused):
		return FailureRefused
	case errors.Is(err, ErrSourceProtected):
		return FailureProtected
	case errors.Is(err, ErrSourceNotText):
		return FailureNotText
	case errors.Is(err, ErrSourceNotFileOrFolder):
		return FailureNotSource
	case errors.Is(err, ErrSourceEmpty), errors.Is(err, berrors.ErrInvalidKnowledge):
		return FailureEmpty
	case errors.Is(err, berrors.ErrKnowledgeLimit):
		return FailureLimit
	}
	return fallback
}

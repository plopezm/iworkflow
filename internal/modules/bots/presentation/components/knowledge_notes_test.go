package components

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// knowledgeLanguages are the languages the card is translated into: every language of the app.
var knowledgeLanguages = []string{"en", "es", "zh", "de", "fr"}

// langCtx is the request context of one language, detected from its cookie as the screens detect it.
func langCtx(code string) context.Context {
	return i18n.WithState(context.Background(), i18n.Detect("iw-lang="+code))
}

// Every warning of an ingest is a code the card translates: the words are the language of the screen, never the English ones.
func TestKnowledgeNotesAreTranslatedInEveryLanguage(t *testing.T) {
	cases := []struct {
		note state.KnowledgeNote
		want map[string]string
	}{
		{state.KnowledgeNote{Code: state.NoteIgnoredByGit}, map[string]string{
			"en": "Files ignored by git are not read",
			"es": "Los ficheros que ignora git no se leen",
		}},
		{state.KnowledgeNote{Code: state.NoteOutsideRepo, Root: state.RootWorkspace}, map[string]string{
			"en": "A git repository above the workspace is not read: only the .gitignore files inside the workspace apply",
			"es": "No se lee un repositorio git por encima de «workspace»: solo aplican los .gitignore dentro de «workspace»",
		}},
		{state.KnowledgeNote{Code: state.NoteProtectedLeft, Count: 2}, map[string]string{
			"en": "2 protected files left out",
			"es": "2 ficheros protegidos omitidos",
		}},
		{state.KnowledgeNote{Code: state.NoteBinaryLeft, Count: 2}, map[string]string{
			"en": "2 binary or non-UTF-8 files left out",
			"es": "2 ficheros binarios o no UTF-8 omitidos",
		}},
		{state.KnowledgeNote{Code: state.NoteLargeLeft, Count: 3, Limit: 512}, map[string]string{
			"en": "3 files over 512 KiB left out",
			"es": "3 ficheros de más de 512 KiB omitidos",
		}},
		{state.KnowledgeNote{Code: state.NoteEmptyLeft, Count: 4}, map[string]string{
			"en": "4 empty files left out",
			"es": "4 ficheros vacíos omitidos",
		}},
		{state.KnowledgeNote{Code: state.NoteMissingLeft, Count: 5}, map[string]string{
			"en": "5 tracked files missing from the folder left out",
			"es": "5 ficheros versionados que faltan en la carpeta omitidos",
		}},
		{state.KnowledgeNote{Code: state.NoteOtherLeft, Count: 2}, map[string]string{
			"en": "2 links and special files left out",
			"es": "2 enlaces y ficheros especiales omitidos",
		}},
		{state.KnowledgeNote{Code: state.NoteRefusedLeft, Count: 2}, map[string]string{
			"en": "2 files the guard refused left out",
			"es": "2 ficheros rechazados por las reglas de acceso, omitidos",
		}},
		{state.KnowledgeNote{Code: state.NoteUnreadableLeft, Count: 2}, map[string]string{
			"en": "2 files that could not be read left out",
			"es": "2 ficheros que no se pudieron leer omitidos",
		}},
		{state.KnowledgeNote{Code: state.NoteUnreadableDirsLeft, Count: 2}, map[string]string{
			"en": "2 folders that could not be read left out",
			"es": "2 carpetas que no se pudieron leer omitidas",
		}},
		{state.KnowledgeNote{Code: state.NoteFilesLimit, Limit: 2000}, map[string]string{
			"en": "only the first 2000 files were read",
			"es": "solo se leyeron los primeros 2000 ficheros",
		}},
		{state.KnowledgeNote{Code: state.NoteBytesLimit, Limit: 64}, map[string]string{
			"en": "the folder was cut at 64 MiB of text",
			"es": "la carpeta se cortó en 64 MiB de texto",
		}},
		{state.KnowledgeNote{Code: state.NoteEntriesLimit, Limit: 50000}, map[string]string{
			"en": "the walk stopped after 50000 entries",
			"es": "el recorrido se detuvo tras 50000 entradas",
		}},
		{state.KnowledgeNote{Code: state.NoteFileCut, Limit: 512}, map[string]string{
			"en": "the file was cut: only the first 512 KiB were read",
			"es": "el fichero se cortó: solo se leyeron los primeros 512 KiB",
		}},
		{state.KnowledgeNote{Code: state.NoteTextCut, Limit: 8000}, map[string]string{
			"en": "the text was cut to its first 8000 characters",
			"es": "el texto se cortó a sus primeros 8000 caracteres",
		}},
		{state.KnowledgeNote{Code: state.NoteFilesCut, Count: 2, Limit: 8000}, map[string]string{
			"en": "2 files cut to their first 8000 characters",
			"es": "2 ficheros cortados a sus primeros 8000 caracteres",
		}},
		{state.KnowledgeNote{Code: state.NoteEmbeddingsKept}, map[string]string{
			"en": "the chunks are kept without embeddings: search uses only words",
			"es": "los fragmentos se guardan sin embeddings: la búsqueda será solo por palabras",
		}},
	}
	for _, tc := range cases {
		for _, code := range knowledgeLanguages {
			got := knowledgeNoteText(langCtx(code), tc.note)
			require.NotEmpty(t, got, "%s in %s", tc.note.Code, code)
			assert.NotEqual(t, string(tc.note.Code), got, "%s in %s has no message", tc.note.Code, code)
			if want, ok := tc.want[code]; ok {
				assert.Equal(t, want, got, "%s in %s", tc.note.Code, code)
			}
		}
		assert.NotContains(t, knowledgeNoteText(langCtx("es"), tc.note), "left out", "%s is not English in Spanish", tc.note.Code)
	}
}

// Every failure of an ingest is a code the card translates; the English reason never reaches the Spanish screen.
func TestKnowledgeFailuresAreTranslatedInEveryLanguage(t *testing.T) {
	want := map[state.KnowledgeFailure]map[string]string{
		state.FailureUnreadable: {"en": "the source could not be read", "es": "no se pudo leer la fuente"},
		state.FailureRefused:    {"en": "the path is outside the bot's directory and its workspaces", "es": "la ruta está fuera del directorio del bot y de sus workspaces"},
		state.FailureProtected:  {"en": "a protected file is never ingested", "es": "es un fichero protegido y nunca se ingiere"},
		state.FailureNotText:    {"en": "it is binary or not UTF-8 text", "es": "es binario o no es texto UTF-8"},
		state.FailureNotSource:  {"en": "it is neither a file nor a folder", "es": "no es un fichero ni una carpeta"},
		state.FailureEmpty:      {"en": "there is no content to keep", "es": "no hay contenido que guardar"},
		state.FailureLimit:      {"en": "the bot has the maximum of sources: remove one before adding another", "es": "el bot ya tiene el máximo de fuentes: quita una antes de añadir otra"},
		state.FailureStopped:    {"en": "the ingest stopped unexpectedly", "es": "la ingesta se detuvo de forma inesperada"},
		state.FailureOther:      {"en": "the source could not be added", "es": "no se pudo añadir la fuente"},
	}
	for failure, texts := range want {
		for _, code := range knowledgeLanguages {
			got := knowledgeFailureText(langCtx(code), failure)
			require.NotEmpty(t, got, "%s in %s", failure, code)
			assert.NotEqual(t, string(failure), got, "%s in %s has no message", failure, code)
			if text, ok := texts[code]; ok {
				assert.Equal(t, text, got, "%s in %s", failure, code)
			}
		}
	}
}

// A card shows the translated warnings and the translated failure of its ingests, in Spanish.
func TestTheCardShowsTranslatedNotesAndFailuresInSpanish(t *testing.T) {
	screen := state.KnowledgeSourcesScreen{BotID: "bot-a", Jobs: []state.KnowledgeJobRow{
		{Kind: "folder", Locator: "/work/docs", State: state.KnowledgeJobDone, Notes: []state.KnowledgeNote{
			{Code: state.NoteOtherLeft, Count: 2},
		}},
		{Kind: "file", Locator: "/work/bin.dat", State: state.KnowledgeJobFailed, Failure: state.FailureNotText},
	}}
	card := cardOf(t, renderES(t, KnowledgeSourcesCard(screen, keyedTarget("bot-a"), false)), "data-knowledge-sources")

	assert.Contains(t, card, "2 enlaces y ficheros especiales omitidos")
	assert.Contains(t, card, "es binario o no es texto UTF-8")
	assert.NotContains(t, card, "left out")
	assert.NotContains(t, card, "binary or not UTF-8")
}

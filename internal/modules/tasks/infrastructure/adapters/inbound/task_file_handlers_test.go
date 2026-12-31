package inbound

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/presentation/components"
)

const fileTestContent = "fn main() {}\n"

// taskFileReaderFake answers the file the editor loads and counts the reads.
type taskFileReaderFake struct {
	content models.TaskFileContent
	err     error
	path    string
	calls   int
}

func (f *taskFileReaderFake) Execute(_ context.Context, _ models.TaskID, rel string) (models.TaskFileContent, error) {
	f.calls++
	f.path = rel
	return f.content, f.err
}

// taskFileWriterFake records the save and answers whether a commit was created.
type taskFileWriterFake struct {
	committed bool
	skipped   bool
	err       error
	path      string
	content   string
	version   string
	overwrite string
	calls     int
}

func (f *taskFileWriterFake) Save(_ context.Context, _ models.TaskID, rel string, content string, version string, overwrite string) (models.TaskFileSave, error) {
	f.calls++
	f.path = rel
	f.content = content
	f.version = version
	f.overwrite = overwrite
	return models.TaskFileSave{Committed: f.committed, CommitSkipped: f.skipped}, f.err
}

func newTaskFileIDForTest(t *testing.T) models.TaskID {
	t.Helper()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	return id
}

// serveTaskFile sends one request to the file endpoints, as htmx does from the diff view.
func serveTaskFile(t *testing.T, h *TaskFileHandlers, locale i18n.Locale, method string, target string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	router := chi.NewRouter()
	h.Mount(router)
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	request := httptest.NewRequest(method, target, body)
	request.Header.Set("HX-Request", "true")
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	request = request.WithContext(inLanguage(locale))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// renderTemplForTest renders a component to the markup it produces in the request language of the test.
func renderTemplForTest(t *testing.T, component templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, component.Render(context.Background(), &out))
	return out.String()
}

func digestOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func TestTaskFileEditorLoadsTheContentAndItsDigest(t *testing.T) {
	read := &taskFileReaderFake{content: models.TaskFileContent{Path: "src/a.rs", Content: fileTestContent}}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)

	recorder := serveTaskFile(t, h, i18n.En, http.MethodGet, "/tasks/"+id.String()+"/file?scope="+id.String()+"&path=src%2Fa.rs", nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "src/a.rs", read.path)
	body := recorder.Body.String()
	assert.Contains(t, body, "<textarea")
	assert.Contains(t, body, "fn main() {}")
	assert.Contains(t, body, `name="base" value="`+digestOf(fileTestContent)+`"`)
}

func TestTaskFileEditorRejectsAMissingPathInTheRequestLanguage(t *testing.T) {
	read := &taskFileReaderFake{}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)

	recorder := serveTaskFile(t, h, i18n.Es, http.MethodGet, "/tasks/"+id.String()+"/file?scope="+id.String(), nil)

	assert.Equal(t, 0, read.calls, "a request without a path never reaches the use case")
	assert.Contains(t, recorder.Body.String(), "La ruta del fichero no es válida.")
}

func TestTaskFileEditorShowsTheGoneTaskWithoutAnEditor(t *testing.T) {
	read := &taskFileReaderFake{err: werrors.NotFound("gone")}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)

	recorder := serveTaskFile(t, h, i18n.En, http.MethodGet, "/tasks/"+id.String()+"/file?scope="+id.String()+"&path=a.rs", nil)

	assert.NotContains(t, recorder.Body.String(), "<textarea")
	assert.Contains(t, recorder.Body.String(), renderTemplForTest(t, components.TaskGone()))
}

func TestTaskFileSaveWritesThenAnswersTheCommitWithTheDiffEvent(t *testing.T) {
	write := &taskFileWriterFake{committed: true}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"src/a.rs"}, "content": {"fn b() {}"}, "base": {digestOf(fileTestContent)}}

	recorder := serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "src/a.rs", write.path)
	assert.Equal(t, "fn b() {}", write.content)
	assert.Empty(t, strings.TrimSpace(recorder.Body.String()), "a saved editor closes")
	assert.Equal(t, DiffSavedEvent, recorder.Header().Get("HX-Trigger"))
}

// A save on a node that is an older build keeps the file and says it is not committed: the editor stays open, no diff is
// reloaded, and the notice names the reason.
func TestTaskFileSaveOnAnOlderNodeSaysItIsNotCommitted(t *testing.T) {
	write := &taskFileWriterFake{skipped: true}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.rs"}, "content": {"new"}, "base": {digestOf("old")}, "version": {models.FileVersion("old")}}

	recorder := serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "Saved on the node, but not committed")
	assert.Contains(t, recorder.Body.String(), "<textarea")
	assert.Empty(t, recorder.Header().Get("HX-Trigger"), "nothing was committed, so the diff is not reloaded")
}

func TestTaskFileSaveWithoutChangesKeepsTheEditorOpenAndSaysSo(t *testing.T) {
	write := &taskFileWriterFake{committed: false}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.rs"}, "content": {"same"}, "base": {digestOf("same")}}

	recorder := serveTaskFile(t, h, i18n.Es, http.MethodPost, "/tasks/"+id.String()+"/file", form)

	assert.Contains(t, recorder.Body.String(), "Sin cambios: el fichero ya tenía ese contenido, no se creó ningún commit.")
	assert.Contains(t, recorder.Body.String(), "<textarea")
	assert.Empty(t, recorder.Header().Get("HX-Trigger"), "nothing was committed, so the diff is not reloaded")
}

// A save above the limit is refused before anything is written, and the editor answers with the text that was typed, so
// the user does not lose it.
func TestTaskFileSaveRejectsContentAboveTheLimitBeforeWriting(t *testing.T) {
	write := &taskFileWriterFake{}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	big := "keep me " + strings.Repeat("a", models.MaxTaskFileBytes-7)
	form := url.Values{"scope": {id.String()}, "path": {"big.txt"}, "content": {big}, "base": {""}}

	recorder := serveTaskFile(t, h, i18n.Es, http.MethodPost, "/tasks/"+id.String()+"/file", form)

	assert.Equal(t, 0, write.calls)
	assert.Contains(t, recorder.Body.String(), "1 MiB")
	assert.Contains(t, recorder.Body.String(), "<textarea")
	assert.Contains(t, recorder.Body.String(), "keep me aaa")
}

// A file with CRLF line endings loads with its line ending, so the save can write it back the same way.
func TestTaskFileEditorTellsTheLineEndingOfTheFile(t *testing.T) {
	read := &taskFileReaderFake{content: models.TaskFileContent{Path: "win.txt", Content: "a\r\nb\r\n"}}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)

	recorder := serveTaskFile(t, h, i18n.En, http.MethodGet, "/tasks/"+id.String()+"/file?scope="+id.String()+"&path=win.txt", nil)

	assert.Contains(t, recorder.Body.String(), `name="eol" value="crlf"`)
}

// The browser sends a textarea with LF line endings, so a CRLF file comes back as LF. The save writes the CRLF the file
// had, and a text that already holds CRLF is not doubled.
func TestTaskFileSaveWritesTheLineEndingTheFileHad(t *testing.T) {
	for _, tc := range []struct {
		name    string
		eol     string
		content string
		want    string
	}{
		{name: "crlf file gets crlf", eol: "crlf", content: "a\nb\n", want: "a\r\nb\r\n"},
		{name: "crlf text is not doubled", eol: "crlf", content: "a\r\nb\r\n", want: "a\r\nb\r\n"},
		{name: "lf file stays lf", eol: "lf", content: "a\nb\n", want: "a\nb\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			write := &taskFileWriterFake{committed: true}
			h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
			id := newTaskFileIDForTest(t)
			form := url.Values{"scope": {id.String()}, "path": {"win.txt"}, "content": {tc.content}, "base": {""}, "eol": {tc.eol}}

			serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file", form)

			assert.Equal(t, tc.want, write.content)
		})
	}
}

// The status line compares the text of the editor with the digest of the file it loaded. For a CRLF file both are
// compared without line endings, so an untouched editor is not reported as changed.
func TestTaskFileStateIsCleanForAnUntouchedCRLFFile(t *testing.T) {
	read := &taskFileReaderFake{content: models.TaskFileContent{Path: "win.txt", Content: "a\r\nb\r\n"}}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)
	loaded := serveTaskFile(t, h, i18n.En, http.MethodGet, "/tasks/"+id.String()+"/file?scope="+id.String()+"&path=win.txt", nil)
	base := regexp.MustCompile(`name="base" value="([0-9a-f]+)"`).FindStringSubmatch(loaded.Body.String())
	require.Len(t, base, 2)

	state := serveTaskFile(t, h, i18n.Es, http.MethodPost, "/tasks/"+id.String()+"/file/state", url.Values{
		"scope": {id.String()}, "path": {"win.txt"}, "content": {"a\nb\n"}, "base": {base[1]},
	})

	assert.NotContains(t, state.Body.String(), "Cambios sin guardar")
}

// A save of a task that no longer exists says so and leaves no editor behind.
func TestTaskFileSaveShowsTheGoneTaskWithoutAnEditor(t *testing.T) {
	write := &taskFileWriterFake{err: werrors.NotFound("gone")}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.rs"}, "content": {"x"}, "base": {""}}

	recorder := serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file", form)

	assert.NotContains(t, recorder.Body.String(), "<textarea")
	assert.Equal(t, renderTemplForTest(t, components.TaskGone()), recorder.Body.String())
}

// A read failure is answered in the request language, and the text of the error stays in the log.
func TestTaskFileEditorShowsAReadFailureWithoutItsText(t *testing.T) {
	read := &taskFileReaderFake{err: errors.New("open /secret/root/a.rs: permission denied")}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)

	recorder := serveTaskFile(t, h, i18n.Fr, http.MethodGet, "/tasks/"+id.String()+"/file?scope="+id.String()+"&path=a.rs", nil)

	assert.Contains(t, recorder.Body.String(), msgFileUnavailable.Fr)
	assert.NotContains(t, recorder.Body.String(), "/secret/root")
	assert.NotContains(t, recorder.Body.String(), "<textarea")
}

// A request that names no task never reaches a use case, for every endpoint of the editor.
func TestTaskFileEndpointsAnswerAnInvalidTaskWithoutTouchingTheWorktree(t *testing.T) {
	read := &taskFileReaderFake{}
	write := &taskFileWriterFake{}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: write})
	form := url.Values{"scope": {"x"}, "path": {"a.rs"}, "content": {"x"}, "base": {""}}

	for _, target := range []string{"/tasks/nope/file?path=a.rs", "/tasks/nope/file/state"} {
		method := http.MethodGet
		if strings.HasSuffix(target, "/state") {
			method = http.MethodPost
		}
		recorder := serveTaskFile(t, h, i18n.En, method, target, form)
		assert.Contains(t, recorder.Body.String(), msgInvalidTask.En, target)
	}
	recorder := serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/nope/file", form)
	assert.Contains(t, recorder.Body.String(), msgInvalidTask.En)
	assert.Equal(t, 0, read.calls)
	assert.Equal(t, 0, write.calls)
}

// A save without a path is refused before it reaches the use case.
func TestTaskFileSaveRejectsAMissingPathBeforeWriting(t *testing.T) {
	write := &taskFileWriterFake{}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {""}, "content": {"x"}, "base": {""}}

	recorder := serveTaskFile(t, h, i18n.Zh, http.MethodPost, "/tasks/"+id.String()+"/file", form)

	assert.Equal(t, 0, write.calls)
	assert.Contains(t, recorder.Body.String(), msgInvalidPath.Zh)
}

// Closing the editor answers the slot with nothing, so the file is not touched.
func TestTaskFileCloseEmptiesTheSlot(t *testing.T) {
	write := &taskFileWriterFake{}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)

	recorder := serveTaskFile(t, h, i18n.En, http.MethodGet, "/tasks/"+id.String()+"/file/close", nil)

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Empty(t, strings.TrimSpace(recorder.Body.String()))
	assert.Equal(t, 0, write.calls)
}

func TestTaskFileSaveLocalizesDomainErrorsAndHidesTheRest(t *testing.T) {
	write := &taskFileWriterFake{err: werrors.FileNotEditable("a.bin")}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.bin"}, "content": {"x"}, "base": {""}}

	recorder := serveTaskFile(t, h, i18n.Zh, http.MethodPost, "/tasks/"+id.String()+"/file", form)
	assert.Contains(t, recorder.Body.String(), "该文件不能编辑。")

	write.err = errors.New("boom: /secret/path")
	recorder = serveTaskFile(t, h, i18n.De, http.MethodPost, "/tasks/"+id.String()+"/file", form)
	assert.Contains(t, recorder.Body.String(), "Die Datei konnte nicht gespeichert werden.")
	assert.NotContains(t, recorder.Body.String(), "boom")
	assert.NotContains(t, recorder.Body.String(), "/secret/path")
}

func TestTaskFileStateReportsUnsavedChangesAgainstTheLoadedDigest(t *testing.T) {
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)
	const unsaved = "Cambios sin guardar"

	edited := serveTaskFile(t, h, i18n.Es, http.MethodPost, "/tasks/"+id.String()+"/file/state", url.Values{
		"scope": {id.String()}, "path": {"a.rs"}, "content": {"changed"}, "base": {digestOf("loaded")},
	})
	clean := serveTaskFile(t, h, i18n.Es, http.MethodPost, "/tasks/"+id.String()+"/file/state", url.Values{
		"scope": {id.String()}, "path": {"a.rs"}, "content": {"loaded"}, "base": {digestOf("loaded")},
	})

	assert.Contains(t, edited.Body.String(), unsaved)
	assert.NotContains(t, clean.Body.String(), unsaved)
}

// versionOf is the version the editor keeps of the content it loaded: the digest of the bytes on disk.
func versionOf(content string) string {
	return models.FileVersion(content)
}

// A save hands the version the editor loaded and the overwrite the user chose to the use case.
func TestTaskFileSaveHandsTheLoadedVersionAndTheOverwriteToTheUseCase(t *testing.T) {
	write := &taskFileWriterFake{committed: true}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.rs"}, "content": {"x"}, "base": {digestOf("x")}, "version": {versionOf("loaded")}, "overwrite": {versionOf("disk")}}

	serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file", form)

	assert.Equal(t, versionOf("loaded"), write.version)
	assert.Equal(t, versionOf("disk"), write.overwrite)
}

// A save over a file that changed answers 409 with the draft kept and the two ways out: reload and discard, or overwrite.
func TestTaskFileSaveAfterAnExternalChangeAnswersConflictWithTheDraftAndTheChoices(t *testing.T) {
	write := &taskFileWriterFake{err: werrors.FileConflict(versionOf("agente"))}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: &taskFileReaderFake{}, Write: write})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.rs"}, "content": {"mi borrador"}, "base": {digestOf("original")}, "version": {versionOf("original")}}

	recorder := serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file", form)

	require.Equal(t, http.StatusConflict, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, "mi borrador", "the draft stays in the editor")
	assert.Contains(t, body, "Reload and discard")
	assert.Contains(t, body, "Overwrite")
	assert.Contains(t, body, `hx-vals="{&#34;overwrite&#34;:&#34;`+versionOf("agente")+`&#34;}"`, "overwrite names the version on disk, nothing else")
	assert.Contains(t, body, `name="version" value="`+versionOf("original")+`"`, "the editor still holds the version it loaded")
}

// The poll asks the state of the editor. With no local changes and a changed file, the editor is replaced by the file on
// disk, morphed, so the new text and version arrive without a reload of the page.
func TestTaskFileStatePollReplacesACleanEditorWithTheFileOnDisk(t *testing.T) {
	read := &taskFileReaderFake{content: models.TaskFileContent{Path: "a.rs", Content: "agente"}}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.rs"}, "content": {"original"}, "base": {digestOf("original")}, "version": {versionOf("original")}, "poll": {"1"}}

	recorder := serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file/state", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, `<form`, "the editor is sent back")
	assert.Contains(t, body, `hx-swap-oob="morph"`, "the editor is morphed, not replaced flat")
	assert.Contains(t, body, "agente", "the new text is the one on disk")
	assert.Contains(t, body, `name="version" value="`+versionOf("agente")+`"`, "the new version is carried by the new editor")
	assert.NotContains(t, body, "Overwrite", "no conflict for a clean editor")
}

// With local changes, a poll never replaces the editor: it shows the conflict and keeps the draft.
func TestTaskFileStatePollWithLocalChangesShowsTheConflictAndKeepsTheDraft(t *testing.T) {
	read := &taskFileReaderFake{content: models.TaskFileContent{Path: "a.rs", Content: "agente"}}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.rs"}, "content": {"mi borrador"}, "base": {digestOf("original")}, "version": {versionOf("original")}, "poll": {"1"}}

	recorder := serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file/state", form)

	body := recorder.Body.String()
	assert.NotContains(t, body, `<form`, "the editor is not replaced while the draft has changes")
	assert.Contains(t, body, "Overwrite")
	assert.Contains(t, body, `&#34;overwrite&#34;:&#34;`+versionOf("agente")+`&#34;`)
}

// Typing is not a poll: a clean editor whose file changed is left as it is until the next poll.
func TestTaskFileStateWhileTypingNeverReplacesTheEditor(t *testing.T) {
	read := &taskFileReaderFake{content: models.TaskFileContent{Path: "a.rs", Content: "agente"}}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)
	form := url.Values{"scope": {id.String()}, "path": {"a.rs"}, "content": {"original"}, "base": {digestOf("original")}, "version": {versionOf("original")}}

	recorder := serveTaskFile(t, h, i18n.En, http.MethodPost, "/tasks/"+id.String()+"/file/state", form)

	body := recorder.Body.String()
	assert.NotContains(t, body, `<form`)
	assert.NotContains(t, body, "agente")
}

// The editor polls its state with morph, and the poll never swaps the editor flat (AGENTS.md: periodic refresh).
func TestTaskFileEditorPollsItsStateWithMorph(t *testing.T) {
	read := &taskFileReaderFake{content: models.TaskFileContent{Path: "a.rs", Content: fileTestContent}}
	h := NewTaskFileHandlers(TaskFileUseCases{Read: read, Write: &taskFileWriterFake{}})
	id := newTaskFileIDForTest(t)

	recorder := serveTaskFile(t, h, i18n.En, http.MethodGet, "/tasks/"+id.String()+"/file?scope="+id.String()+"&path=a.rs", nil)

	body := recorder.Body.String()
	assert.Contains(t, body, `hx-trigger="every 2s"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, body, `hx-sync="this:replace"`)
	assert.Contains(t, body, `name="version" value="`+versionOf(fileTestContent)+`"`)
}

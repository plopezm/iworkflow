package projecttree_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/project_tree/infrastructure/di"
)

// httpModule builds the module with one workspace whose root is dir, and mounts its routes.
func httpModule(t *testing.T, id uuid.UUID, dir string) (*di.Module, http.Handler) {
	t.Helper()
	module := di.NewModule(di.Deps{
		Workspaces: mapLookup{id: {Name: "demo", Path: dir}},
		Tasks:      mapLookup{},
	})
	router := chi.NewRouter()
	router.Use(web.Locale)
	module.Routes(router)
	return module, router
}

// send performs one request against the router. Form values are sent as a urlencoded body for POST.
func send(router http.Handler, method string, target string, form url.Values) *httptest.ResponseRecorder {
	var body *bytes.Reader
	if form != nil {
		body = bytes.NewReader([]byte(form.Encode()))
	} else {
		body = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, body)
	// The e2e scripts run in Spanish; the cookie is the one the shell sets.
	req.Header.Set("Cookie", "iw-lang=es")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

// wsParam is the scope query value of a workspace id.
func wsParam(id uuid.UUID) url.Values {
	return url.Values{"scope": {id.String()}}
}

func TestTreeRouteRendersTheRootListing(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("hola\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)

	recorder := send(router, http.MethodGet, "/project-tree/tree?"+wsParam(id).Encode(), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `href="/workspaces/`+id.String()+`/files/README.md"`)
}

func TestDirectoryRouteListsTheChildrenOfAFolder(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "src", "main.rs"), nil, 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	query := wsParam(id)
	query.Set("path", "src")

	recorder := send(router, http.MethodGet, "/project-tree/directory?"+query.Encode(), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `href="/workspaces/`+id.String()+`/files/src/main.rs"`)
}

func TestDirectoryRouteRefusesTraversalAndSymlinkEscapes(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "escape")))
	id := uuid.New()
	_, router := httpModule(t, id, root)

	traversal := wsParam(id)
	traversal.Set("path", "../x")
	recorder := send(router, http.MethodGet, "/project-tree/directory?"+traversal.Encode(), nil)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "ruta inválida: ../x")

	escape := wsParam(id)
	escape.Set("path", "escape")
	recorder = send(router, http.MethodGet, "/project-tree/directory?"+escape.Encode(), nil)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "la ruta queda fuera del proyecto: escape")
}

func TestUnknownWorkspaceIsNotFoundAndBadScopeIsBadRequest(t *testing.T) {
	id := uuid.New()
	_, router := httpModule(t, id, t.TempDir())

	unknown := send(router, http.MethodGet, "/project-tree/tree?scope="+uuid.New().String(), nil)
	assert.Equal(t, http.StatusNotFound, unknown.Code)
	assert.Contains(t, unknown.Body.String(), "el workspace no existe")

	bad := send(router, http.MethodGet, "/project-tree/tree?scope=nope", nil)
	assert.Equal(t, http.StatusBadRequest, bad.Code)
	assert.Contains(t, bad.Body.String(), "id de workspace inválido")
}

func TestFileBodyShowsTheFileOnDisk(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("hola disco\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	query := wsParam(id)
	query.Set("path", "README.md")

	recorder := send(router, http.MethodGet, "/project-tree/file/body?"+query.Encode(), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "hola disco")
}

func TestSaveWritesTheFileAndRendersAClosedEditor(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("viejo\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	form := wsParam(id)
	form.Set("path", "README.md")
	form.Set("content", "módulo nuevo\r\n")
	form.Set("version", versionOf("viejo\n"))

	recorder := send(router, http.MethodPost, "/project-tree/file", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	disk, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "módulo nuevo\n", string(disk), "CRLF from the browser is saved as LF")
	assert.Contains(t, recorder.Body.String(), "módulo nuevo")
	assert.NotContains(t, recorder.Body.String(), "Cambios sin guardar", "a saved draft is not dirty")
}

func TestSaveOutsideTheRootKeepsTheDraftAndTheOutsideFile(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("intacto"), 0o600))
	require.NoError(t, os.Symlink(secret, filepath.Join(root, "link")))
	id := uuid.New()
	_, router := httpModule(t, id, root)
	form := wsParam(id)
	form.Set("path", "link")
	form.Set("content", "mi borrador")

	recorder := send(router, http.MethodPost, "/project-tree/file", form)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "la ruta queda fuera del proyecto: link")
	assert.Contains(t, recorder.Body.String(), "mi borrador", "the draft stays in the editor")
	disk, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, "intacto", string(disk), "the file outside the root must not change")
}

func TestStateAnswersWithMarksAndDirtinessOutOfBand(t *testing.T) {
	root := newRepo(t)
	id := uuid.New()
	_, router := httpModule(t, id, root)
	form := wsParam(id)
	form.Set("path", "kept.txt")
	form.Set("content", "one\nnueva línea\n")

	recorder := send(router, http.MethodPost, "/project-tree/file/state", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, `hx-swap-oob="true"`)
	assert.Contains(t, body, "Cambios sin guardar")
	assert.Contains(t, body, `class="gm-added"`)
	assert.NotContains(t, body, "<form", "the editor itself is not swapped while typing")
}

func TestStateOfAMissingFileHasNothingToUpdate(t *testing.T) {
	id := uuid.New()
	_, router := httpModule(t, id, t.TempDir())
	form := wsParam(id)
	form.Set("path", "missing.txt")
	form.Set("content", "x")

	recorder := send(router, http.MethodPost, "/project-tree/file/state", form)

	assert.Equal(t, http.StatusNoContent, recorder.Code)
	assert.Empty(t, recorder.Body.String())
}

func TestStageUnstageAndCommitFollowTheGitState(t *testing.T) {
	root := newRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "edited.txt"), []byte("a\nB\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, root)

	stage := wsParam(id)
	stage.Add("paths", "edited.txt")
	staged := send(router, http.MethodPost, "/project-tree/git/stage", stage)
	require.Equal(t, http.StatusOK, staged.Code)
	assert.Contains(t, staged.Body.String(), `data-testid="git-section-staged"`)
	assert.Equal(t, "edited.txt", gitOut(t, root, "diff", "--cached", "--name-only"))

	unstage := wsParam(id)
	unstage.Add("paths", "edited.txt")
	unstaged := send(router, http.MethodPost, "/project-tree/git/unstage", unstage)
	require.Equal(t, http.StatusOK, unstaged.Code)
	assert.Empty(t, gitOut(t, root, "diff", "--cached", "--name-only"))

	require.NoError(t, os.WriteFile(filepath.Join(root, "other.txt"), []byte("z\n"), 0o600))
	require.NoError(t, runGitCommand(root, "add", "edited.txt"))

	blank := wsParam(id)
	blank.Set("message", "   ")
	refused := send(router, http.MethodPost, "/project-tree/git/commit", blank)
	assert.Equal(t, http.StatusBadRequest, refused.Code)
	assert.Contains(t, refused.Body.String(), "el mensaje del commit no puede estar vacío")

	commit := wsParam(id)
	commit.Set("message", "feat: edit")
	committed := send(router, http.MethodPost, "/project-tree/git/commit", commit)
	require.Equal(t, http.StatusOK, committed.Code)
	// other.txt was never staged, so it is still listed as untracked; the list is not empty.
	assert.NotContains(t, committed.Body.String(), `data-testid="git-empty"`)
	assert.Contains(t, committed.Body.String(), `data-testid="git-section-untracked"`)
	assert.Contains(t, committed.Body.String(), `id="pt-git-message-`, "a successful commit clears the message")
	assert.Equal(t, "feat: edit", gitOut(t, root, "log", "-1", "--format=%s"))

	nothing := wsParam(id)
	nothing.Set("message", "again")
	empty := send(router, http.MethodPost, "/project-tree/git/commit", nothing)
	assert.Equal(t, http.StatusUnprocessableEntity, empty.Code)
	assert.Contains(t, empty.Body.String(), "no se pudo hacer commit")
	assert.NotContains(t, empty.Body.String(), `<textarea`, "a failed commit keeps the typed message")
}

func TestSearchFindsFilesByFragment(t *testing.T) {
	root := newRepo(t)
	id := uuid.New()
	_, router := httpModule(t, id, root)
	query := wsParam(id)
	query.Set("q", "KEPT")

	recorder := send(router, http.MethodGet, "/project-tree/search?"+query.Encode(), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `data-path="kept.txt"`)
	assert.False(t, strings.Contains(recorder.Body.String(), "edited.txt"))
}

func TestDockTabsOpenTheRootAndEachFile(t *testing.T) {
	id := uuid.New()
	module, _ := httpModule(t, id, t.TempDir())
	registry, err := dock.NewRegistry(module.Tabs()...)
	require.NoError(t, err)

	root, params, ok := registry.Match("/workspaces/" + id.String())
	require.True(t, ok)
	assert.Equal(t, "project-tree", root.Name)
	assert.Equal(t, "Project", root.Title(context.Background(), params))

	file, fileParams, ok := registry.Match("/workspaces/" + id.String() + "/files/src/a%20b.rs")
	require.True(t, ok)
	assert.Equal(t, "project-file", file.Name)
	assert.Equal(t, "src/a b.rs", fileParams["path"], "dock params arrive decoded")
	assert.Equal(t, "a b.rs", file.Title(context.Background(), fileParams))
}

// runGitCommand runs git in dir and reports its error.
func runGitCommand(dir string, args ...string) error {
	full := append([]string{"-C", dir}, args...)
	return execGit(full...)
}

// execGit runs git with the given arguments and returns its error.
func execGit(args ...string) error {
	return exec.CommandContext(context.Background(), "git", args...).Run()
}

func TestTabPagesRenderTheTreeAndTheEditorOfTheWorkspace(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("hola\n"), 0o600))
	id := uuid.New()
	module, _ := httpModule(t, id, dir)
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})

	var tree bytes.Buffer
	require.NoError(t, module.RenderTree(ctx, id.String()).Render(ctx, &tree))
	assert.Contains(t, tree.String(), "demo", "the root tab is titled with the workspace name")
	assert.Contains(t, tree.String(), `href="/workspaces/`+id.String()+`/files/README.md"`)
	assert.Contains(t, tree.String(), `href="/workspaces/`+id.String()+`/terminal"`)

	var file bytes.Buffer
	require.NoError(t, module.RenderFile(ctx, id.String(), "README.md").Render(ctx, &file))
	assert.Contains(t, file.String(), `data-code-editor`)
	assert.Contains(t, file.String(), "hola")
}

func TestDiscardRevertsThePostedPathsAndNeverActsWithoutPaths(t *testing.T) {
	root := newRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "edited.txt"), []byte("a\nB\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "other.txt"), []byte("z\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, root)

	none := send(router, http.MethodPost, "/project-tree/git/discard", wsParam(id))
	assert.Equal(t, http.StatusBadRequest, none.Code)
	assert.Contains(t, gitOut(t, root, "status", "--porcelain"), "edited.txt")

	form := wsParam(id)
	form.Add("paths", "edited.txt")
	form.Add("paths", "other.txt")
	done := send(router, http.MethodPost, "/project-tree/git/discard", form)
	require.Equal(t, http.StatusOK, done.Code)
	assert.Contains(t, done.Body.String(), `data-testid="git-empty"`)
	assert.Empty(t, gitOut(t, root, "status", "--porcelain"))
}

func TestImageTabShowsThePictureAndTheRawRouteServesItsBytes(t *testing.T) {
	dir := t.TempDir()
	// Not valid UTF-8: the text viewer would refuse it.
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0xff, 0xfe, 0x00}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shot.png"), pngBytes, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600))
	id := uuid.New()
	module, router := httpModule(t, id, dir)
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})

	var page bytes.Buffer
	require.NoError(t, module.RenderFile(ctx, id.String(), "shot.png").Render(ctx, &page))
	assert.Contains(t, page.String(), "<img")
	assert.Contains(t, page.String(), "/project-tree/file/raw?")
	assert.NotContains(t, page.String(), "UTF-8")

	query := wsParam(id)
	query.Set("path", "shot.png")
	recorder := send(router, http.MethodGet, "/project-tree/file/raw?"+query.Encode(), nil)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "image/png", recorder.Header().Get("Content-Type"))
	assert.Equal(t, pngBytes, recorder.Body.Bytes())

	query.Set("path", "notes.txt")
	assert.Equal(t, http.StatusBadRequest, send(router, http.MethodGet, "/project-tree/file/raw?"+query.Encode(), nil).Code)
	query.Set("path", "../shot.png")
	assert.Equal(t, http.StatusBadRequest, send(router, http.MethodGet, "/project-tree/file/raw?"+query.Encode(), nil).Code)
}

func TestImageTabShowsTheErrorOfAnImageThatCannotBeShown(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big.png"), make([]byte, 21*1024*1024), 0o600))
	id := uuid.New()
	module, _ := httpModule(t, id, dir)
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})

	for _, name := range []string{"missing.png", "big.png"} {
		var page bytes.Buffer
		require.NoError(t, module.RenderFile(ctx, id.String(), name).Render(ctx, &page))
		assert.NotContains(t, page.String(), "<img", name)
		assert.Contains(t, page.String(), name, "the message names the file")
	}
}

func TestRawRouteContainsSVGsAndCoversItsEdgeCases(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Logo.SVG"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big.png"), make([]byte, 21*1024*1024), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	raw := func(name string) *httptest.ResponseRecorder {
		query := wsParam(id)
		query.Set("path", name)
		return send(router, http.MethodGet, "/project-tree/file/raw?"+query.Encode(), nil)
	}

	svg := raw("Logo.SVG")
	require.Equal(t, http.StatusOK, svg.Code, "the extension is matched case-insensitively")
	assert.Equal(t, "image/svg+xml", svg.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", svg.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "sandbox", svg.Header().Get("Content-Security-Policy"))

	assert.Equal(t, http.StatusNotFound, raw("missing.png").Code)
	assert.Equal(t, http.StatusBadRequest, raw("big.png").Code, "an image over the limit is refused")
}

func TestContentSearchFiltersTheTreeToFilesWithHits(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "src"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, "src", "hit.go"), []byte("a\nNeedle here\nneedle again\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "miss.txt"), []byte("nothing"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, root)
	query := wsParam(id)
	query.Set("q", "needle")

	recorder := send(router, http.MethodGet, "/project-tree/content-search?"+query.Encode(), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, `data-hit-file`)
	assert.Contains(t, body, `data-hit-count>2<`, "the badge counts the matches of the file")
	assert.Contains(t, body, `data-hit-line="2"`)
	assert.Contains(t, body, `data-hit-path="src/hit.go"`, "the viewer's jump names the file of the hit")
	assert.Contains(t, body, `data-hit-line="3"`)
	assert.Contains(t, body, "/files/src/hit.go")
	assert.NotContains(t, body, "miss.txt")

	query.Set("cs", "1")
	sensitive := send(router, http.MethodGet, "/project-tree/content-search?"+query.Encode(), nil)
	assert.Contains(t, sensitive.Body.String(), `data-hit-count>1<`)
	assert.NotContains(t, sensitive.Body.String(), `data-hit-line="2"`)
}

func TestContentSearchWithoutHitsSaysSo(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, root)
	query := wsParam(id)
	query.Set("q", "zzzz")

	recorder := send(router, http.MethodGet, "/project-tree/content-search?"+query.Encode(), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `data-content-empty`)
}

func TestContentSearchWithEmptyTextRestoresTheTree(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, root)
	query := wsParam(id)
	query.Set("q", "")

	recorder := send(router, http.MethodGet, "/project-tree/content-search?"+query.Encode(), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "a.txt")
	assert.NotContains(t, recorder.Body.String(), `data-hit-file`)
}

func TestContentSearchBrokenRegexAnswers200WithTheMessage(t *testing.T) {
	id := uuid.New()
	_, router := httpModule(t, id, t.TempDir())
	query := wsParam(id)
	query.Set("q", "(")
	query.Set("re", "1")

	recorder := send(router, http.MethodGet, "/project-tree/content-search?"+query.Encode(), nil)

	require.Equal(t, http.StatusOK, recorder.Code, "htmx swaps 200 only; the user is still typing")
	assert.Contains(t, recorder.Body.String(), "búsqueda inválida")
}

func TestContentSearchBadScopeIsBadRequest(t *testing.T) {
	_, router := httpModule(t, uuid.New(), t.TempDir())

	recorder := send(router, http.MethodGet, "/project-tree/content-search?scope=nope&q=x", nil)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestTreePageRendersTheContentFilterForm(t *testing.T) {
	id := uuid.New()
	module, _ := httpModule(t, id, t.TempDir())
	registry, err := dock.NewRegistry(module.Tabs()...)
	require.NoError(t, err)
	page := renderPanel(t, registry.Render(context.Background(), "/workspaces/"+id.String()))

	assert.Contains(t, page, `data-content-filter`)
	assert.Contains(t, page, `hx-get="/project-tree/content-search"`)
	assert.Contains(t, page, `name="re"`)
	assert.Contains(t, page, `name="cs"`)
	assert.Contains(t, page, `name="ww"`)
}

func TestFilePageOfATextFileHasTheSearchBarAndOtherPagesDoNot(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("hola\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shot.png"), []byte{0x89, 'P', 'N', 'G', 0xff, 0xfe, 0x00}, 0o600))
	id := uuid.New()
	module, _ := httpModule(t, id, dir)
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})
	render := func(path string) string {
		t.Helper()
		var page bytes.Buffer
		require.NoError(t, module.RenderFile(ctx, id.String(), path).Render(ctx, &page))
		return page.String()
	}

	editor := render("README.md")
	for _, marker := range []string{`data-file-search-root`, `data-fs-input`, `data-fs-prev`, `data-fs-next`, `data-fs-close`, `data-fs-count`, `data-file-search hidden`} {
		assert.Contains(t, editor, marker)
	}
	assert.Contains(t, editor, `data-path="README.md"`)
	assert.Contains(t, editor, `data-scope="`+id.String()+`"`)

	assert.NotContains(t, render("shot.png"), `data-file-search-root`, "an image has no text to search")
	failed := render("missing.txt")
	assert.NotContains(t, failed, `data-file-search-root`, "a file that cannot be read has no text to search")
	assert.NotContains(t, failed, `data-fs-input`)
}

// versionOf is the version the editor keeps of the content it loaded: the digest of the bytes on disk.
func versionOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// A save over a file that changed after the editor loaded it is refused with 409: the draft stays in the editor, the
// file keeps the change it got, and the notice offers reload-and-discard or overwrite.
func TestSaveAfterAnExternalChangeIsRefusedKeepsTheDraftAndTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("viejo\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	loaded := versionOf("viejo\n")
	require.NoError(t, os.WriteFile(path, []byte("agente\n"), 0o600))
	form := wsParam(id)
	form.Set("path", "README.md")
	form.Set("content", "mi borrador")
	form.Set("version", loaded)

	recorder := send(router, http.MethodPost, "/project-tree/file", form)

	require.Equal(t, http.StatusConflict, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, "mi borrador", "the draft stays in the editor")
	assert.Contains(t, body, "Recargar y descartar")
	assert.Contains(t, body, "Sobrescribir")
	assert.Contains(t, body, `hx-vals="{&#34;overwrite&#34;:&#34;`+versionOf("agente\n")+`&#34;}"`, "overwrite names the version on disk, nothing else")
	disk, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "agente\n", string(disk), "a refused save never overwrites the change on disk")
}

// The overwrite the user accepts writes the draft over the version the conflict named.
func TestSaveOverwriteWritesTheDraftOverTheVersionTheConflictNamed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("agente\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	form := wsParam(id)
	form.Set("path", "README.md")
	form.Set("content", "mi borrador\n")
	form.Set("version", versionOf("viejo\n"))
	form.Set("overwrite", versionOf("agente\n"))

	recorder := send(router, http.MethodPost, "/project-tree/file", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	disk, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "mi borrador\n", string(disk))
}

// A save that does not carry the version it loaded cannot prove the file is unchanged, so it is refused.
func TestSaveWithoutTheLoadedVersionIsRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("viejo\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	form := wsParam(id)
	form.Set("path", "README.md")
	form.Set("content", "nuevo\n")

	recorder := send(router, http.MethodPost, "/project-tree/file", form)

	assert.Equal(t, http.StatusConflict, recorder.Code)
	disk, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "viejo\n", string(disk))
}

// The poll replaces a clean editor with the file on disk, morphed.
func TestStatePollReplacesACleanEditorWithTheFileOnDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("viejo\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	require.NoError(t, os.WriteFile(path, []byte("agente\n"), 0o600))
	form := wsParam(id)
	form.Set("path", "README.md")
	form.Set("content", "viejo\n")
	form.Set("version", versionOf("viejo\n"))
	form.Set("base", versionOf("viejo\n"))
	form.Set("poll", "1")

	recorder := send(router, http.MethodPost, "/project-tree/file/state", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, `hx-swap-oob="morph"`, "the editor is morphed, not replaced flat")
	assert.Contains(t, body, "agente", "the new text is the one on disk")
	assert.NotContains(t, body, "Cambios sin guardar")
}

// A browser sends a CRLF file back with CRLF while the editor keeps LF. An untouched CRLF editor is clean: the poll keeps
// it and shows no conflict, although the raw bytes of the draft differ from the file on disk.
func TestStateKeepsAnUntouchedCRLFEditorClean(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("viejo\r\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	form := wsParam(id)
	form.Set("path", "README.md")
	form.Set("content", "viejo\r\n")
	form.Set("version", versionOf("viejo\r\n"))
	form.Set("base", versionOf("viejo\n"))

	recorder := send(router, http.MethodPost, "/project-tree/file/state", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "Cambios sin guardar", "the draft equals the file on disk")
}

// A CRLF editor whose file changed on disk under an untouched draft takes the new text, without a conflict.
func TestStatePollReplacesAnUntouchedCRLFEditorWhenTheFileChanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("viejo\r\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	require.NoError(t, os.WriteFile(path, []byte("agente\r\n"), 0o600))
	form := wsParam(id)
	form.Set("path", "README.md")
	form.Set("content", "viejo\r\n")
	form.Set("version", versionOf("viejo\r\n"))
	form.Set("base", versionOf("viejo\n"))
	form.Set("poll", "1")

	recorder := send(router, http.MethodPost, "/project-tree/file/state", form)

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, `hx-swap-oob="morph"`, "the editor is morphed to the file on disk")
	assert.Contains(t, body, "agente", "the new text is the one on disk")
	assert.NotContains(t, body, "Recargar y descartar", "a clean editor never shows a conflict")
}

// Typing never replaces the editor, even when the file changed under a clean draft.
func TestStateWhileTypingNeverReplacesAChangedEditor(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("viejo\n"), 0o600))
	id := uuid.New()
	_, router := httpModule(t, id, dir)
	require.NoError(t, os.WriteFile(path, []byte("agente\n"), 0o600))
	form := wsParam(id)
	form.Set("path", "README.md")
	form.Set("content", "viejo\n")
	form.Set("version", versionOf("viejo\n"))
	form.Set("base", versionOf("viejo\n"))

	recorder := send(router, http.MethodPost, "/project-tree/file/state", form)

	body := recorder.Body.String()
	assert.NotContains(t, body, "<form")
	assert.NotContains(t, body, "agente")
}

// A save refused for a conflict leaves the file, the history and the status of the repository as they were: the agent's
// change stays in the worktree, and no commit is made.
func TestRefusedSaveLeavesTheFileAndTheGitHistoryUnchanged(t *testing.T) {
	root := newRepo(t)
	id := uuid.New()
	_, router := httpModule(t, id, root)
	loaded := versionOf("one\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "kept.txt"), []byte("agente\n"), 0o600))
	historyBefore := gitOut(t, root, "log", "--format=%H")
	statusBefore := gitOut(t, root, "status", "--porcelain")
	form := wsParam(id)
	form.Set("path", "kept.txt")
	form.Set("content", "mi borrador\n")
	form.Set("version", loaded)

	recorder := send(router, http.MethodPost, "/project-tree/file", form)

	require.Equal(t, http.StatusConflict, recorder.Code)
	disk, err := os.ReadFile(filepath.Join(root, "kept.txt"))
	require.NoError(t, err)
	assert.Equal(t, "agente\n", string(disk))
	assert.Equal(t, historyBefore, gitOut(t, root, "log", "--format=%H"), "no commit was made")
	assert.Equal(t, statusBefore, gitOut(t, root, "status", "--porcelain"), "the agent's change is still the only change")
}

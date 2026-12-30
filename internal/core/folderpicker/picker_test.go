package folderpicker_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/core/i18n"
)

// fakeBrowser lists a fixed tree and records what the picker asked of it.
type fakeBrowser struct {
	listed  []string
	created []string
	checked []string
	refuse  map[string]error
	// chooseHook, when set, is told each path the browser is asked to choose.
	chooseHook func(path string)
}

func (f *fakeBrowser) browser() folderpicker.Browser {
	return folderpicker.Browser{
		List: func(_ context.Context, path string) (folderpicker.Listing, error) {
			f.listed = append(f.listed, path)
			return folderpicker.Listing{
				Path: path, Parent: "/", Entries: []folderpicker.Entry{{Name: "app", Path: path + "/app", IsGitRepo: true}},
			}, nil
		},
		Create: func(_ context.Context, parent string, name string) (string, error) {
			f.created = append(f.created, parent+"/"+name)
			return parent + "/" + name, nil
		},
		Check: func(_ context.Context, path string) error {
			f.checked = append(f.checked, path)
			return f.refuse[path]
		},
		Choose: func(_ context.Context, path string) error {
			if f.chooseHook != nil {
				f.chooseHook(path)
			}
			return nil
		},
	}
}

// testTarget is a picker that fills the field "workdir" of a form and keeps the morph swap of the bot screens.
func testTarget() folderpicker.Target {
	return folderpicker.Target{
		Base:      "/dirs",
		Container: "picker",
		Input:     "workdir",
		Swap:      "morph:outerHTML",
		Field: func(value string, oob bool) templ.Component {
			return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
				_, err := io.WriteString(w, `<input id="field" name="workdir" value="`+value+`" hx-swap-oob="`+map[bool]string{true: "true", false: "false"}[oob]+`"/>`)
				return err //nolint:wrapcheck // test fixture
			})
		},
	}
}

func newRouter(t *testing.T, browser *fakeBrowser) http.Handler {
	t.Helper()
	r := chi.NewRouter()
	folderpicker.New(testTarget(), browser.browser()).Mount(r)
	return r
}

// postForm is a form POST as htmx sends it.
func postForm(path string, form url.Values) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

func get(t *testing.T, router http.Handler, path string) string {
	t.Helper()
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

// TestTargetWithoutSwapMorphsItsRequests: a target that names no swap still morphs the picker, since the interface never
// swaps flat (AGENTS.md, morph rule).
func TestTargetWithoutSwapMorphsItsRequests(t *testing.T) {
	target := testTarget()
	target.Swap = ""
	r := chi.NewRouter()
	folderpicker.New(target, (&fakeBrowser{}).browser()).Mount(r)

	body := get(t, r, "/dirs?workdir="+url.QueryEscape("/work"))

	assert.Contains(t, body, `hx-swap="morph:outerHTML"`)
	assert.NotContains(t, body, `hx-swap="outerHTML"`)
}

// TestOpenListsTheStartPathOfTheTargetInput: the picker opens at the path sent in the target's own parameter, and its
// entries are the sub-folders of that path.
func TestOpenListsTheStartPathOfTheTargetInput(t *testing.T) {
	browser := &fakeBrowser{}
	body := get(t, newRouter(t, browser), "/dirs?workdir="+url.QueryEscape("/work"))

	assert.Equal(t, []string{"/work"}, browser.listed)
	assert.Contains(t, body, `id="picker"`)
	assert.Contains(t, body, `name="workdir"`)
	assert.Contains(t, body, `id="picker-entries"`)
	assert.Contains(t, body, "app")
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`, "the target's swap mode is used by the picker requests")
}

// TestSelectClosesThePickerAndFillsTheField: choosing a folder closes the picker and swaps the field out of band.
func TestSelectClosesThePickerAndFillsTheField(t *testing.T) {
	browser := &fakeBrowser{}
	body := get(t, newRouter(t, browser), "/dirs/select?workdir="+url.QueryEscape("/work/app"))

	assert.Contains(t, body, `<div id="picker"></div>`, "the picker is closed")
	assert.Contains(t, body, `id="field"`)
	assert.Contains(t, body, `value="/work/app"`)
	assert.Contains(t, body, `hx-swap-oob="true"`)
	assert.Equal(t, []string{"/work/app"}, browser.checked, "a chosen folder is judged by the module's check")
}

// TestSelectRefusedByTheCheckKeepsThePickerOpenWithTheReason: a folder the module refuses is never chosen; the picker stays
// open on it and says why.
func TestSelectRefusedByTheCheckKeepsThePickerOpenWithTheReason(t *testing.T) {
	browser := &fakeBrowser{refuse: map[string]error{"/data": errors.New("the folder is the app data folder")}}
	body := get(t, newRouter(t, browser), "/dirs/select?workdir="+url.QueryEscape("/data"))

	assert.NotContains(t, body, `id="field"`, "the field is not filled with a refused folder")
	assert.Contains(t, body, "the folder is the app data folder")
	assert.Contains(t, body, `name="workdir"`, "the picker stays open")
}

// TestCreateIsJudgedBeforeTheFolderExists: a folder the module refuses is not created at all.
func TestCreateIsJudgedBeforeTheFolderExists(t *testing.T) {
	browser := &fakeBrowser{refuse: map[string]error{"/data/new": errors.New("inside the app data folder")}}
	router := newRouter(t, browser)
	response := httptest.NewRecorder()
	form := url.Values{"parent": {"/data"}, "name": {"new"}}
	router.ServeHTTP(response, postForm("/dirs/create", form))

	assert.Empty(t, browser.created, "nothing is created inside a refused folder")
	assert.Equal(t, []string{"/data/new"}, browser.checked)
	assert.Contains(t, response.Body.String(), "inside the app data folder")
}

// TestCreateNavigatesToTheNewFolder: a created folder opens the picker on it.
func TestCreateNavigatesToTheNewFolder(t *testing.T) {
	browser := &fakeBrowser{}
	router := newRouter(t, browser)
	response := httptest.NewRecorder()
	form := url.Values{"parent": {"/work"}, "name": {"nueva"}}
	router.ServeHTTP(response, postForm("/dirs/create", form))

	assert.Equal(t, []string{"/work/nueva"}, browser.created)
	assert.Equal(t, []string{"/work/nueva"}, browser.listed)
	assert.Contains(t, response.Body.String(), `id="picker"`)
}

// TestChooseButtonSendsTheFieldToThePicker: the button that opens the picker includes the field it fills.
func TestChooseButtonSendsTheFieldToThePicker(t *testing.T) {
	var b strings.Builder
	require.NoError(t, folderpicker.ChooseButton(testTarget(), "#field", "Elegir").Render(context.Background(), &b))

	assert.Contains(t, b.String(), `hx-get="/dirs"`)
	assert.Contains(t, b.String(), `hx-include="#field"`)
	assert.Contains(t, b.String(), `hx-target="#picker"`)
	assert.Contains(t, b.String(), `hx-swap="morph:outerHTML"`)
}

// TestFileEntriesSelectTheFileInsteadOfOpeningIt: a file the module lists is chosen with the select route, since a file has no
// sub-folders to open.
func TestFileEntriesSelectTheFileInsteadOfOpeningIt(t *testing.T) {
	browser := folderpicker.Browser{
		List: func(context.Context, string) (folderpicker.Listing, error) {
			return folderpicker.Listing{Path: "/work", Entries: []folderpicker.Entry{{Name: "notes.md", Path: "/work/notes.md", IsFile: true}}}, nil
		},
		Create: func(context.Context, string, string) (string, error) { return "", nil },
	}
	r := chi.NewRouter()
	folderpicker.New(testTarget(), browser).Mount(r)

	body := get(t, r, "/dirs?workdir="+url.QueryEscape("/work"))

	assert.Contains(t, body, `hx-get="/dirs/select"`, "a file is chosen by its select route")
	assert.Contains(t, body, `&#34;workdir&#34;:&#34;/work/notes.md&#34;`, "the file's path is what the choice sends")
	assert.NotContains(t, body, `hx-get="/dirs" hx-vals="{&#34;workdir&#34;:&#34;/work/notes.md&#34;}"`)
	assert.Contains(t, body, `<span class="muted text-xs">file</span>`, "a file row says it is a file, so it is not taken for a folder")
}

// TestChooseTakesThePathThroughTheModule: the module's Choose receives the chosen path, and a choice it accepts closes the
// picker and fills the field.
func TestChooseTakesThePathThroughTheModule(t *testing.T) {
	var chosen []string
	browser := (&fakeBrowser{}).browser()
	browser.Choose = func(_ context.Context, path string) error {
		chosen = append(chosen, path)
		return nil
	}
	r := chi.NewRouter()
	folderpicker.New(testTarget(), browser).Mount(r)

	body := get(t, r, "/dirs/select?workdir="+url.QueryEscape("/work/app"))

	assert.Equal(t, []string{"/work/app"}, chosen)
	assert.NotContains(t, body, `id="modal-panel"`, "the picker closes")
	assert.Contains(t, body, `id="field"`, "the field is refreshed")
}

// TestChooseRefusalKeepsThePickerOpenWithTheReason: a choice the module refuses keeps the picker open with the reason, and
// nothing is chosen.
func TestChooseRefusalKeepsThePickerOpenWithTheReason(t *testing.T) {
	browser := (&fakeBrowser{}).browser()
	browser.Choose = func(context.Context, string) error {
		return errors.New("the path is outside the bot")
	}
	r := chi.NewRouter()
	folderpicker.New(testTarget(), browser).Mount(r)

	body := get(t, r, "/dirs/select?workdir="+url.QueryEscape("/etc"))

	assert.Contains(t, body, `id="modal-panel"`, "the picker stays open")
	assert.Contains(t, body, "outside the bot")
	assert.NotContains(t, body, `id="field"`, "the field is left as it was")
}

// TestTitleNamesWhatThePickerPicks: a picker that also picks files is not titled as a folder picker; its target names it.
func TestTitleNamesWhatThePickerPicks(t *testing.T) {
	target := testTarget()
	target.Title = i18n.Msg{En: "Choose a file or folder", Es: "Elegir fichero o carpeta", Zh: "选择文件或文件夹", De: "Datei oder Ordner wählen", Fr: "Choisir un fichier ou un dossier"}
	r := chi.NewRouter()
	folderpicker.New(target, (&fakeBrowser{}).browser()).Mount(r)

	body := get(t, r, "/dirs?workdir="+url.QueryEscape("/work"))

	assert.Contains(t, body, "Choose a file or folder")
	assert.NotContains(t, body, "Choose folder", "the folder title is not shown for a picker of files and folders")
}

// Two forms of the page each have their own picker: the container and the entries list carry the scope, so an answer never
// lands in another form's picker.
func TestScopedPickersHaveTheirOwnIds(t *testing.T) {
	r := chi.NewRouter()
	folderpicker.NewScoped(func(scope string) folderpicker.Target {
		target := testTarget()
		target.Container = "picker-" + scope
		target.Scope = scope
		return target
	}, (&fakeBrowser{}).browser()).Mount(r)

	body := get(t, r, "/dirs?scope=a&workdir="+url.QueryEscape("/work"))

	assert.Contains(t, body, `id="picker-a"`)
	assert.Contains(t, body, `id="picker-a-entries"`, "the entries list of this picker is its own")
	assert.NotContains(t, body, `id="picker-entries"`, "no static entries id is shared between pickers")
	assert.Contains(t, body, `&#34;scope&#34;:&#34;a&#34;`, "the picker's requests name their scope, so the answer comes back to this picker")
}

// The folder judged is the folder created: a parent with dots is cleaned before both, so the check and the creation agree.
func TestCreateJudgesThePathItCreates(t *testing.T) {
	browser := &fakeBrowser{}
	r := newRouter(t, browser)
	response := httptest.NewRecorder()

	r.ServeHTTP(response, postForm("/dirs/create", url.Values{"parent": {"/work/../etc"}, "name": {"x"}}))

	require.Equal(t, http.StatusOK, response.Code)
	require.Len(t, browser.checked, 1)
	require.Len(t, browser.created, 1)
	assert.Equal(t, browser.checked[0], browser.created[0], "the folder created is the one the check judged")
}

// A name that names a path, not a folder, never reaches the creation.
func TestCreateRefusesANameWithASeparator(t *testing.T) {
	browser := &fakeBrowser{}
	r := newRouter(t, browser)
	response := httptest.NewRecorder()

	r.ServeHTTP(response, postForm("/dirs/create", url.Values{"parent": {"/work"}, "name": {"../escape"}}))

	assert.Empty(t, browser.created, "a name with a separator creates nothing")
}

// A name the module refuses is refused with the module's own message, and nothing is judged or created.
func TestCreateShowsTheModuleMessageForANameItRefuses(t *testing.T) {
	fake := &fakeBrowser{}
	browser := fake.browser()
	browser.CheckCreate = func(_ string, name string) error {
		if name == "a/b" {
			return errors.New("nombre de carpeta inválido: a/b")
		}
		return nil
	}
	r := chi.NewRouter()
	folderpicker.New(testTarget(), browser).Mount(r)
	response := httptest.NewRecorder()

	r.ServeHTTP(response, postForm("/dirs/create", url.Values{"parent": {"/work"}, "name": {"a/b"}}))

	assert.Contains(t, response.Body.String(), "nombre de carpeta inválido: a/b")
	assert.Empty(t, fake.checked, "a refused name is not judged as a folder")
	assert.Empty(t, fake.created, "a refused name creates nothing")
}

// An unscoped picker's choose button names no scope, so it carries no hx-vals (the form's first hx-vals is not the button's).
func TestUnscopedChooseButtonCarriesNoHxVals(t *testing.T) {
	var b strings.Builder
	require.NoError(t, folderpicker.ChooseButton(testTarget(), "#field", "Elegir").Render(context.Background(), &b))

	assert.NotContains(t, b.String(), "hx-vals")
}

// A refusal of the picker is said in the language of the request, in every language.
func TestNameRefusalIsShownInTheLanguageOfTheRequest(t *testing.T) {
	want := map[string]string{
		"en": "the folder name must be one name, without separators",
		"es": "el nombre de la carpeta debe ser un solo nombre, sin barras",
		"zh": "文件夹名称必须是单个名称，不能含分隔符",
		"de": "Der Ordnername muss ein einzelner Name ohne Trennzeichen sein",
		"fr": "le nom du dossier doit être un seul nom, sans séparateur",
	}
	for code, text := range want {
		r := chi.NewRouter()
		folderpicker.New(testTarget(), (&fakeBrowser{}).browser()).Mount(r)
		request := postForm("/dirs/create", url.Values{"parent": {"/work"}, "name": {"a/b"}})
		request = request.WithContext(i18n.WithState(request.Context(), i18n.Detect("iw-lang="+code)))
		response := httptest.NewRecorder()

		r.ServeHTTP(response, request)

		assert.Contains(t, response.Body.String(), text, code)
	}
}

// A module that refuses a folder with a translated refusal shows the refusal in the words of the request.
func TestModuleRefusalIsShownInItsOwnWords(t *testing.T) {
	fake := &fakeBrowser{}
	browser := fake.browser()
	browser.Check = func(context.Context, string) error {
		return folderpicker.Refusal{English: "refused", Words: func(context.Context) string { return "palabras propias" }}
	}
	r := chi.NewRouter()
	folderpicker.New(testTarget(), browser).Mount(r)
	response := httptest.NewRecorder()

	r.ServeHTTP(response, postForm("/dirs/create", url.Values{"parent": {"/work"}, "name": {"nueva"}}))

	assert.Contains(t, response.Body.String(), "palabras propias")
	assert.NotContains(t, response.Body.String(), "refused")
	assert.Empty(t, fake.created)
}

// A choice that starts an action (an ingest, say) is a POST: a GET never starts it.
func TestChooseByPostIsNotAGet(t *testing.T) {
	target := testTarget()
	target.ChooseByPost = true
	browser := &fakeBrowser{}
	var chosen []string
	browser.chooseHook = func(path string) { chosen = append(chosen, path) }
	r := chi.NewRouter()
	folderpicker.New(target, browser.browser()).Mount(r)

	getResponse := httptest.NewRecorder()
	r.ServeHTTP(getResponse, httptest.NewRequest(http.MethodGet, "/dirs/select?workdir="+url.QueryEscape("/work/a"), nil))
	assert.Equal(t, http.StatusMethodNotAllowed, getResponse.Code, "a GET does not choose")
	assert.Empty(t, chosen)

	postResponse := httptest.NewRecorder()
	r.ServeHTTP(postResponse, postForm("/dirs/select", url.Values{"workdir": {"/work/a"}}))
	assert.Equal(t, http.StatusOK, postResponse.Code)
	assert.Equal(t, []string{"/work/a"}, chosen, "a POST chooses the path it names")
}

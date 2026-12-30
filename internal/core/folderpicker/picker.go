// Package folderpicker is the web folder picker of the server's filesystem. The modules that ask for a folder (the workspace
// registration, a bot's assigned directory) reuse it: a module supplies how to list and create folders (Browser), the
// route and the field its chosen path goes to (Target), and the picker holds no module state.
//
//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package folderpicker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/i18n"
)

// defaultSwap is the htmx swap of the picker requests when the target names none. It is a morph: the interface never swaps
// flat (AGENTS.md).
const defaultSwap = "morph:outerHTML"

// ErrNameNotOneFolder refuses a new folder name that is not one name: empty, a dot path, or with a separator.
var ErrNameNotOneFolder = Refusal{English: "the folder name must be one name, without separators", Words: nameNotOneFolderWords}

// nameNotOneFolderWords is ErrNameNotOneFolder in the language of the request.
func nameNotOneFolderWords(ctx context.Context) string { return msgNameNotOneFolder.T(ctx) }

// Refusal is a refusal the picker shows. English is its text for the logs. Words, when set, is the same refusal in the language of
// the request: the picker shows it through Text, so a refusal never reaches a screen in a language it was not written in.
type Refusal struct {
	English string
	Words   func(ctx context.Context) string
}

// Error is the English text of the refusal.
func (r Refusal) Error() string { return r.English }

// Text is the refusal err in the language of ctx: the refusal's own words when it has them, otherwise the text of err.
func Text(ctx context.Context, err error) string {
	var refusal Refusal
	if errors.As(err, &refusal) && refusal.Words != nil {
		return refusal.Words(ctx)
	}
	return err.Error()
}

// Entry is a sub-folder shown by the picker.
type Entry struct {
	Name      string
	Path      string
	IsGitRepo bool
	// IsFile is a file the module lists for a picker that chooses files. A file is chosen, never opened.
	IsFile bool
}

// Listing is the content of one folder: its path, its parent ("" at the root) and its sub-folders.
type Listing struct {
	Path    string
	Parent  string
	Entries []Entry
}

// Browser is what the picker needs from its module. List lists a folder and Create creates one inside another; both are
// required. Check, when set, judges a folder before the picker chooses it or creates it, so the module's own folder policy
// holds for the picker too: a refused folder is shown with its reason and is never chosen or created.
type Browser struct {
	List   func(ctx context.Context, path string) (Listing, error)
	Create func(ctx context.Context, parent string, name string) (string, error)
	Check  func(ctx context.Context, path string) error
	// CheckCreate, when set, judges a new folder's parent and name with the module's own rules, before the folder itself is judged.
	// Its error is shown as it is, so a module keeps its message for a name it refuses. Without it the picker refuses a name that is
	// not one folder name with ErrNameNotOneFolder.
	CheckCreate func(parent string, name string) error
	// Choose, when set, takes a path the picker has chosen after Check passed: a module that starts work with the choice (a bot's
	// knowledge source) does it here. Its error keeps the picker open on the path with the reason, and the field is left as it was.
	Choose func(ctx context.Context, path string) error
}

// Target is one picker: the routes it answers on, the element that holds it, the parameter its paths travel in, and the field
// the chosen path goes to.
type Target struct {
	// Base is the route of the picker. Its entries, select and create routes sit under it.
	Base string
	// Container is the id of the element that holds the picker. Every response replaces it.
	Container string
	// Entries is the id of the list of sub-folders. Empty derives it from the container ("<container>-entries"); a picker that keeps
	// an id its page already relies on names it here.
	Entries string
	// Input is the name of the path parameter: the picker's path field, the Choose button's include and the requests all use
	// it. A module names it after its own form field, so the button can send the field's value.
	Input string
	// Swap is the htmx swap of the picker requests. Empty means morph:outerHTML.
	Swap string
	// Field renders the path field. Chosen is the new value; with oob the field replaces the one in the page out of band.
	Field func(value string, oob bool) templ.Component
	// Title is the title of the picker. Empty means the folder picker's title; a picker that also picks files names both.
	Title i18n.Msg
	// Scope names the form or page that holds this picker when several of them share a page (see NewScoped). It is sent with every
	// request, so the answer is built for the same picker. Empty when the picker is not scoped.
	Scope string
	// ChooseByPost makes a choice a POST. A choice that starts an action (an ingest, say) must never run on a GET.
	ChooseByPost bool
}

// title is the title the picker shows: the target's own, or the folder picker's when it has none.
func (t Target) title(ctx context.Context) string {
	if t.Title == (i18n.Msg{}) {
		return msgChooseFolder.T(ctx)
	}
	return t.Title.T(ctx)
}

// View is the picker as it is shown: open or closed, at a path, with its sub-folders filtered by Filter.
type View struct {
	Open    bool
	Path    string
	Parent  string
	Filter  string
	Entries []Entry
	Error   string
}

// FilterEntries keeps the entries whose name contains needle, ignoring case and surrounding spaces.
// An empty needle keeps everything.
func FilterEntries(entries []Entry, needle string) []Entry {
	needle = strings.ToLower(strings.TrimSpace(needle))
	filtered := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if strings.Contains(strings.ToLower(entry.Name), needle) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

// scopeParam is the request parameter that names the scope of a scoped picker.
const scopeParam = "scope"

// Handler serves one picker: it lists folders, filters them, chooses one into the field and creates folders.
type Handler struct {
	target  Target
	scoped  func(scope string) Target
	browser Browser
}

// New builds the picker of target over browser.
func New(target Target, browser Browser) *Handler {
	return &Handler{target: target, browser: browser}
}

// NewScoped builds the picker of a page that holds several pickers of this kind, one per form: scoped builds the target of the
// scope a request names, with its own ids and field. The routes are those of the target of the empty scope.
func NewScoped(scoped func(scope string) Target, browser Browser) *Handler {
	return &Handler{target: scoped(""), scoped: scoped, browser: browser}
}

// targetOf is the target a request is answered for: the one of its scope, when the picker is scoped.
func (h *Handler) targetOf(r *http.Request) Target {
	if h.scoped == nil {
		return h.target
	}
	return h.scoped(validScope(r.FormValue(scopeParam)))
}

// Mount registers the picker routes under the target's base.
func (h *Handler) Mount(r chi.Router) {
	r.Get(h.target.Base, h.open)
	r.Get(h.target.Base+"/entries", h.entries)
	if h.target.ChooseByPost {
		r.Post(h.target.Base+"/select", h.selectPath)
	} else {
		r.Get(h.target.Base+"/select", h.selectPath)
	}
	r.Post(h.target.Base+"/create", h.create)
}

// open opens the picker at the path in the target's parameter (the home folder when it is empty).
func (h *Handler) open(w http.ResponseWriter, r *http.Request) {
	target := h.targetOf(r)
	view := h.view(r.Context(), trimmed(r.URL.Query().Get(target.Input)))
	writeFragments(w, r, Picker(view, target))
}

// entries answers with the sub-folders of a path, filtered by name. It replaces only the list, so the filter input keeps
// its focus while the user types.
func (h *Handler) entries(w http.ResponseWriter, r *http.Request) {
	target := h.targetOf(r)
	view := h.view(r.Context(), trimmed(r.URL.Query().Get(target.Input)))
	view.Entries = FilterEntries(view.Entries, r.URL.Query().Get("filter"))
	writeFragments(w, r, PickerEntries(view, target))
}

// selectPath closes the picker and fills the field with the chosen path. A folder the module refuses keeps the picker open
// on it, with the reason, and the field is left as it was.
func (h *Handler) selectPath(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	target := h.targetOf(r)
	chosen := trimmed(r.FormValue(target.Input))
	if h.browser.Check != nil {
		if err := h.browser.Check(ctx, chosen); err != nil {
			view := h.view(ctx, chosen)
			view.Error = Text(ctx, err)
			writeFragments(w, r, Picker(view, target))
			return
		}
	}
	if h.browser.Choose != nil {
		if err := h.browser.Choose(ctx, chosen); err != nil {
			// A chosen file cannot be listed, so the picker reopens on the folder that holds it.
			view := h.view(ctx, chosen)
			if view.Error != "" {
				view = h.view(ctx, filepath.Dir(chosen))
			}
			view.Error = Text(ctx, err)
			writeFragments(w, r, Picker(view, target))
			return
		}
	}
	writeFragments(w, r, Picker(View{}, target), h.field(target, chosen, true))
}

// create creates a folder inside the open one and navigates to it. A folder the module refuses is not created; on any
// failure the picker stays on the parent and shows the message.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	target := h.targetOf(r)
	if err := r.ParseForm(); err != nil {
		writeFragments(w, r, Picker(View{Open: true, Error: err.Error()}, target))
		return
	}
	parent := trimmed(r.PostForm.Get("parent"))
	created, err := h.createFolder(ctx, parent, r.PostForm.Get("name"))
	if err != nil {
		view := h.view(ctx, parent)
		view.Error = Text(ctx, err)
		writeFragments(w, r, Picker(view, target))
		return
	}
	writeFragments(w, r, Picker(h.view(ctx, created), target))
}

// createFolder judges the folder before the module creates it, so a refused folder never reaches the filesystem. The parent is
// cleaned first and the name must be one path element, so the folder judged is the folder created: both are the same path.
func (h *Handler) createFolder(ctx context.Context, parent string, name string) (string, error) {
	name = strings.TrimSpace(name)
	if filepath.IsAbs(parent) {
		parent = filepath.Clean(parent)
	}
	if err := h.judgeName(parent, name); err != nil {
		return "", err
	}
	if h.browser.Check != nil {
		if err := h.browser.Check(ctx, filepath.Join(parent, name)); err != nil {
			return "", err
		}
	}
	return h.browser.Create(ctx, parent, name)
}

// judgeName refuses a name the module refuses, with the module's message. Without a module rule the picker's own rule applies:
// one folder name, no separators, no dot paths.
func (h *Handler) judgeName(parent string, name string) error {
	if h.browser.CheckCreate != nil {
		return h.browser.CheckCreate(parent, name)
	}
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return ErrNameNotOneFolder
	}
	return nil
}

// view lists path for the picker. A failure is shown in the picker instead of being returned.
func (h *Handler) view(ctx context.Context, path string) View {
	listing, err := h.browser.List(ctx, path)
	if err != nil {
		return View{Open: true, Path: path, Error: err.Error()}
	}
	return View{Open: true, Path: listing.Path, Parent: listing.Parent, Entries: listing.Entries}
}

// field renders the path field of the target, or nothing when the target has none.
func (h *Handler) field(target Target, value string, oob bool) templ.Component {
	if target.Field == nil {
		return templ.NopComponent
	}
	return target.Field(value, oob)
}

// trimmed is a path as a request sent it, without surrounding spaces.
func trimmed(path string) string {
	return strings.TrimSpace(path)
}

// swapMode is the htmx swap of the picker requests.
func (t Target) swapMode() string {
	if t.Swap == "" {
		return defaultSwap
	}
	return t.Swap
}

// hash is the selector of the picker container.
func (t Target) hash() string {
	return "#" + t.Container
}

// selectAttrs are the attributes of a control that chooses path: a GET, or a POST when the choice starts an action.
func selectAttrs(target Target, path string) templ.Attributes {
	attrs := templ.Attributes{"hx-vals": pathValues(target, path), "hx-target": target.hash(), "hx-swap": target.swapMode()}
	if target.ChooseByPost {
		attrs["hx-post"] = target.Base + "/select"
	} else {
		attrs["hx-get"] = target.Base + "/select"
	}
	return attrs
}

// entryAttrs are the attributes of a listed entry: a folder opens, a file is chosen.
func entryAttrs(target Target, entry Entry) templ.Attributes {
	if entry.IsFile {
		return selectAttrs(target, entry.Path)
	}
	return templ.Attributes{"hx-get": target.Base, "hx-vals": pathValues(target, entry.Path), "hx-target": target.hash(), "hx-swap": target.swapMode()}
}

// entriesID is the id of the list of entries of this picker. It is derived from the container unless the target names it, so two
// scoped pickers never share it.
func (t Target) entriesID() string {
	if t.Entries != "" {
		return t.Entries
	}
	return t.Container + "-entries"
}

// chooseAttrs are the attributes of the button that opens the picker. The scope travels only when the picker is scoped, so an
// unscoped button carries no hx-vals.
func chooseAttrs(target Target, include string) templ.Attributes {
	attrs := templ.Attributes{"hx-get": target.Base, "hx-include": include, "hx-target": target.hash(), "hx-swap": target.swapMode()}
	if target.Scope != "" {
		attrs["hx-vals"] = scopeValues(target)
	}
	return attrs
}

// entriesSelector is the selector of the list of entries of this picker.
func (t Target) entriesSelector() string {
	return "#" + t.entriesID()
}

// writeFragments renders the components one after another as a single htmx response. Every fragment answers 200: htmx does
// not swap error statuses, and the message is the fragment itself.
func writeFragments(w http.ResponseWriter, r *http.Request, fragments ...templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	for _, fragment := range fragments {
		if err := fragment.Render(r.Context(), w); err != nil {
			return
		}
	}
}

// pathValues encodes a folder path as the hx-vals of a request, under the target's parameter, with the scope of the target.
func pathValues(target Target, path string) string {
	values := map[string]string{target.Input: path}
	if target.Scope != "" {
		values[scopeParam] = target.Scope
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// scopeValues encodes the scope of the target as the hx-vals of a request that names no path.
func scopeValues(target Target) string {
	if target.Scope == "" {
		return "{}"
	}
	encoded, err := json.Marshal(map[string]string{scopeParam: target.Scope})
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// validScope keeps a scope made of letters, digits and dashes; anything else is no scope, so a request cannot name an id that
// is not the picker's own.
func validScope(scope string) string {
	for _, r := range scope {
		switch {
		case r == '-', r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		default:
			return ""
		}
	}
	return scope
}

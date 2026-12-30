// Package folderpicker is the web folder picker of the server's filesystem. The modules that ask for a folder (the workspace
// registration, a bot's assigned directory) reuse it: a module supplies how to list and create folders (Browser), the
// route and the field its chosen path goes to (Target), and the picker holds no module state.
//
//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package folderpicker

import (
	"context"
	"encoding/json"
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
	// Input is the name of the path parameter: the picker's path field, the Choose button's include and the requests all use
	// it. A module names it after its own form field, so the button can send the field's value.
	Input string
	// Swap is the htmx swap of the picker requests. Empty means morph:outerHTML.
	Swap string
	// Field renders the path field. Chosen is the new value; with oob the field replaces the one in the page out of band.
	Field func(value string, oob bool) templ.Component
	// Title is the title of the picker. Empty means the folder picker's title; a picker that also picks files names both.
	Title i18n.Msg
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

// Handler serves one picker: it lists folders, filters them, chooses one into the field and creates folders.
type Handler struct {
	target  Target
	browser Browser
}

// New builds the picker of target over browser.
func New(target Target, browser Browser) *Handler {
	return &Handler{target: target, browser: browser}
}

// Mount registers the picker routes under the target's base.
func (h *Handler) Mount(r chi.Router) {
	r.Get(h.target.Base, h.open)
	r.Get(h.target.Base+"/entries", h.entries)
	r.Get(h.target.Base+"/select", h.selectPath)
	r.Post(h.target.Base+"/create", h.create)
}

// open opens the picker at the path in the target's parameter (the home folder when it is empty).
func (h *Handler) open(w http.ResponseWriter, r *http.Request) {
	view := h.view(r.Context(), trimmed(r.URL.Query().Get(h.target.Input)))
	writeFragments(w, r, Picker(view, h.target))
}

// entries answers with the sub-folders of a path, filtered by name. It replaces only the list, so the filter input keeps
// its focus while the user types.
func (h *Handler) entries(w http.ResponseWriter, r *http.Request) {
	view := h.view(r.Context(), trimmed(r.URL.Query().Get(h.target.Input)))
	view.Entries = FilterEntries(view.Entries, r.URL.Query().Get("filter"))
	writeFragments(w, r, PickerEntries(view, h.target))
}

// selectPath closes the picker and fills the field with the chosen path. A folder the module refuses keeps the picker open
// on it, with the reason, and the field is left as it was.
func (h *Handler) selectPath(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	chosen := trimmed(r.URL.Query().Get(h.target.Input))
	if h.browser.Check != nil {
		if err := h.browser.Check(ctx, chosen); err != nil {
			view := h.view(ctx, chosen)
			view.Error = err.Error()
			writeFragments(w, r, Picker(view, h.target))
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
			view.Error = err.Error()
			writeFragments(w, r, Picker(view, h.target))
			return
		}
	}
	writeFragments(w, r, Picker(View{}, h.target), h.field(chosen, true))
}

// create creates a folder inside the open one and navigates to it. A folder the module refuses is not created; on any
// failure the picker stays on the parent and shows the message.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		writeFragments(w, r, Picker(View{Open: true, Error: err.Error()}, h.target))
		return
	}
	parent := trimmed(r.PostForm.Get("parent"))
	created, err := h.createFolder(ctx, parent, r.PostForm.Get("name"))
	if err != nil {
		view := h.view(ctx, parent)
		view.Error = err.Error()
		writeFragments(w, r, Picker(view, h.target))
		return
	}
	writeFragments(w, r, Picker(h.view(ctx, created), h.target))
}

// createFolder judges the folder before the module creates it, so a refused folder never reaches the filesystem.
func (h *Handler) createFolder(ctx context.Context, parent string, name string) (string, error) {
	if h.browser.Check != nil {
		if err := h.browser.Check(ctx, filepath.Join(parent, strings.TrimSpace(name))); err != nil {
			return "", err
		}
	}
	return h.browser.Create(ctx, parent, name)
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
func (h *Handler) field(value string, oob bool) templ.Component {
	if h.target.Field == nil {
		return templ.NopComponent
	}
	return h.target.Field(value, oob)
}

// entryRoute is the route of a listed entry: a folder opens, a file is chosen.
func entryRoute(target Target, entry Entry) string {
	if entry.IsFile {
		return target.Base + "/select"
	}
	return target.Base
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

// pathValues encodes a folder path as the hx-vals of a request, under the target's parameter.
func pathValues(input string, path string) string {
	encoded, err := json.Marshal(map[string]string{input: path})
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

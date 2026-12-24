// Keeps what the user typed in the dock panes while htmx re-renders them: a layout action (split, move, close, resize) re-renders
// the dock, a language change re-renders the pane content, and a slot inside a pane (the workspace select of the create form)
// loads after the morph. The browser forgets the values of a re-rendered control, so they are read before a swap of a whole pane
// or of the dock (panesToHold, on htmx:beforeSwap) and put back once the control exists (apply, on every htmx:afterSettle). A
// restored choice dispatches change, so the controls that depend on it load their own values, which are restored the same way.
//
// Rules that keep this from overriding the user or the server:
//   - a swap inside a pane (a search, a picker, a form answer) captures nothing: only a swap that re-renders the pane does;
//   - a field the user chose is captured whatever its default: a re-render can render the choice as the default itself;
//   - a held value lands once, and is then consumed, unless its control sits in a loading placeholder (not final yet);
//   - a held value only lands on a control that still shows its server default or the held value; anything else means
//     something else changed it, and the held value is dropped;
//   - a user edit (a trusted input or change event) releases that field;
//   - a submit (a non-GET request from a pane that sends a field of it: its form, its hx-include targets, or itself) takes the values
//     it sends out of the held fields: they come back only when its answer fails (a 4xx/5xx, which the shell swaps in) and the server
//     renders the control blank (blankOnly); a successful answer gives nothing back, and no swap before that answer reads them either;
//   - a submit ends with its own request (htmx:afterRequest, which covers an answer, a network error, an abort, a timeout and a redirect
//     header), also when its element was removed or a listener cancelled it: a request ends only its own submit, never another one of the same pane;
//   - the fields the submit does not send keep their values across that answer;
//   - a choice the server has since moved to another default is not written back over that newer value;
//   - a pane that shows another path, or is gone, drops its held values.

export const PANE_SELECTOR = '[data-dock-pane][data-tab-id]';
const CONTROL_SELECTOR = 'input, textarea, select';
const SKIPPED_INPUT_TYPES = ['hidden', 'file', 'submit', 'button', 'image', 'reset'];
// Forms that restore their own state after a re-render (see formControlsOf).
const SELF_RESTORING_FORM = 'form[data-content-filter]';

// The form controls of a root, described the way the functions below read them: each view reads and writes the element it stands for.
// The query of a content filter is not kept here: file_search.js restores it from the session when the dock re-renders the tree
// (restoreTreeFilters), and a second restore would run the filter twice with different results.
export function formControlsOf(root) {
  return [...root.querySelectorAll(CONTROL_SELECTOR)]
    .filter((element) => !SKIPPED_INPUT_TYPES.includes(element.type))
    .filter((element) => !element.closest?.(SELF_RESTORING_FORM))
    .map(controlView);
}

function controlView(element) {
  const select = element.tagName === 'SELECT';
  return {
    element,
    name: element.name,
    checkable: element.type === 'checkbox' || element.type === 'radio',
    get checked() { return element.checked; },
    set checked(value) { element.checked = value; },
    get defaultChecked() { return element.defaultChecked; },
    get value() { return element.value; },
    set value(value) { element.value = value; },
    get defaultValue() {
      if (!select) return element.defaultValue;
      return Array.from(element.options).find((option) => option.defaultSelected)?.value ?? element.options[0]?.value ?? '';
    },
    hasOption: select ? (value) => Array.from(element.options).some((option) => option.value === value) : undefined,
  };
}

// The fields the user changed: a control whose value (or checked state) differs from the one the server rendered. A field is
// matched by its name and its occurrence among the fields of that name.
export function dirtyFields(controls) {
  const occurrences = new Map();
  const fields = [];
  for (const control of controls) {
    if (!control.name) continue;
    const index = occurrences.get(control.name) ?? 0;
    occurrences.set(control.name, index + 1);
    if (control.checkable) {
      if (control.checked !== control.defaultChecked) fields.push({ name: control.name, index, checked: control.checked });
    } else if (control.value !== control.defaultValue) {
      fields.push({ name: control.name, index, value: control.value });
    }
  }
  return fields;
}

// The panes a swap of target re-renders as a whole: the pane itself, or every pane of the dock. A swap inside a pane re-renders
// only part of it, and the values the user typed stay as they are.
export function panesToHold(target) {
  if (!target || typeof target.matches !== 'function') return [];
  if (target.matches(PANE_SELECTOR)) return [target];
  if (target.id === 'dock') return [...target.querySelectorAll(PANE_SELECTOR)];
  return [];
}

// Outcomes of putting a held value on a control.
const DONE = 'done';
const WAITING = 'waiting';
const DROPPED = 'dropped';

function fieldKey(name, index) {
  return `${name}\u0000${index}`;
}

// The key of each control of a list (null for a control without a name), in the same numbering dirtyFields uses.
function keysOf(controls) {
  const occurrences = new Map();
  return controls.map((control) => {
    if (!control.name) return null;
    const index = occurrences.get(control.name) ?? 0;
    occurrences.set(control.name, index + 1);
    return fieldKey(control.name, index);
  });
}

// Puts the captured fields back on the controls of a pane, once: a field the pane does not render is skipped, and a select keeps
// the server choice when the value it had is not one of its options.
export function restoreDirtyFields(controls, fields) {
  const keys = keysOf(controls);
  const byKey = new Map();
  keys.forEach((key, i) => { if (key !== null) byKey.set(key, controls[i]); });
  for (const field of fields) {
    const control = byKey.get(fieldKey(field.name, field.index));
    if (!control) continue;
    if ('checked' in field) {
      if (control.checkable) control.checked = field.checked;
    } else if (!control.checkable && (!control.hasOption || control.hasOption(field.value))) {
      control.value = field.value;
    }
  }
}

// True while the keeper dispatches the change of a restored value, so that its own change is not taken for a user choice.
let restoring = false;

// A restored value is announced the way a user's edit is: a text control gets its input event (a filter or a search that
// listens to typing re-runs), then the change event (a select or a branch list that loads its dependents).
function dispatchChange(element) {
  restoring = true;
  try {
    if (element.tagName === 'INPUT' || element.tagName === 'TEXTAREA') element.dispatchEvent(new Event('input', { bubbles: true }));
    element.dispatchEvent(new Event('change', { bubbles: true }));
  } finally {
    restoring = false;
  }
}

function defaultFocusFree() {
  const active = document.activeElement;
  return !active || active === document.body;
}

// The held values of the panes, keyed by tab id. The default collaborators are the browser ones; the tests inject fakes.
export function createFieldKeeper({ controlsOf = formControlsOf, dispatch = dispatchChange, focusFree = defaultFocusFree } = {}) {
  const held = new Map();
  // The fields the user chose per pane (tab id -> { path, fields: key -> { name, index, base } }), whatever their value is now.
  // base is the server default the choice was made against: a default the server has moved since is newer, and it is kept.
  const chosen = new Map();
  // The submits in flight ({ id, path, request, inForm, fields }): the values they sent, kept for their answer. A submit is matched
  // by its request (htmx's requestConfig, the same object from beforeRequest to afterRequest).
  const submits = [];

  function entryFor(pane) {
    const id = pane.dataset.tabId;
    let entry = held.get(id);
    if (!entry || entry.path !== pane.dataset.path) {
      entry = { path: pane.dataset.path, fields: new Map(), focus: null, announced: false };
      held.set(id, entry);
    }
    return entry;
  }

  // Records that the user chose the value of element in pane (a trusted edit).
  function touch(pane, element) {
    const id = pane.dataset.tabId;
    if (!id || isSubmitting(pane, element)) return;
    const controls = controlsOf(pane);
    const index = controls.findIndex((control) => control.element === element);
    if (index < 0) return;
    const key = keysOf(controls)[index];
    if (key === null) return;
    const occurrence = controls.slice(0, index).filter((control) => control.name === controls[index].name).length;
    let picks = chosen.get(id);
    if (!picks || picks.path !== pane.dataset.path) {
      picks = { path: pane.dataset.path, fields: new Map() };
      chosen.set(id, picks);
    }
    picks.fields.set(key, { name: controls[index].name, index: occurrence, base: defaultOf(controls[index]) });
  }

  // Reads the fields the user changed or chose in pane (and which of them had the focus) before its content is swapped. The
  // fields of a submit in flight, and those skip accepts, are not read: the answer of that submit decides (endSubmit).
  function hold(pane, activeElement = null, skip = () => false) {
    if (!pane.dataset.tabId) return;
    const controls = controlsOf(pane);
    const entry = entryFor(pane);
    const include = (element) => !skip(element) && !isSubmitting(pane, element);
    for (const [key, field] of capture(pane, include)) {
      // A choice the control no longer shows as changed is not written over a held value: what a re-render left there does not
      // replace the choice.
      if (!field.unchanged || !entry.fields.has(key)) entry.fields.set(key, field);
    }
    if (activeElement && include(activeElement)) {
      const index = controls.findIndex((control) => control.element === activeElement);
      if (index >= 0) {
        const key = keysOf(controls)[index];
        if (key !== null) entry.focus = { key, start: activeElement.selectionStart, end: activeElement.selectionEnd };
      }
    }
    // A pane with nothing to hold keeps no entry (entryFor may have replaced an old one of another path).
    if (entry.fields.size === 0 && entry.focus === null) held.delete(pane.dataset.tabId);
  }

  // Puts the held values back on the controls of pane that are there now; a control that is not rendered yet waits for a later settle.
  function apply(pane) {
    const id = pane.dataset.tabId;
    const entry = held.get(id);
    if (!entry) return;
    if (entry.path !== pane.dataset.path) {
      held.delete(id);
      return;
    }
    const controls = controlsOf(pane);
    const keys = keysOf(controls);
    const byKey = new Map();
    keys.forEach((key, i) => { if (key !== null) byKey.set(key, controls[i]); });
    // The controls a choice of the held fields may announce, read before the loop consumes them.
    const announcers = [...entry.fields.keys()].map((key) => byKey.get(key)).filter((control) => control && control.element.getAttribute?.('hx-trigger')?.includes('change'));
    let waiting = false;
    for (const [key, field] of [...entry.fields]) {
      const control = byKey.get(key);
      if (!control) continue;
      const outcome = settle(control, field, dispatch);
      if (outcome === WAITING) {
        waiting = true;
        continue;
      }
      // A value on a control still inside a loading placeholder is not final: the loaded control gets it as well.
      if (outcome === DROPPED || isFinal(control)) entry.fields.delete(key);
    }
    // A choice waits for an option that the dependents of a control load (a branch list of a workspace). When that control
    // already shows its choice, nothing changed for htmx: its change is announced once, so the dependents load.
    if (waiting && !entry.announced && announcers.length > 0) {
      entry.announced = true;
      dispatch(announcers[0].element);
    }
    if (entry.focus && focusFree()) {
      const control = byKey.get(entry.focus.key);
      if (control) {
        control.element.focus?.({ preventScroll: true });
        if (entry.focus.start !== undefined && control.element.setSelectionRange) {
          try { control.element.setSelectionRange(entry.focus.start, entry.focus.end); } catch { /* not a text control */ }
        }
        entry.focus = null;
      }
    }
    if (entry.fields.size === 0 && entry.focus === null) held.delete(id);
  }

  // A user edit releases its field: the value the user chose now is the one to keep.
  function release(pane, element) {
    const entry = held.get(pane.dataset.tabId);
    if (!entry) return;
    const controls = controlsOf(pane);
    const index = controls.findIndex((control) => control.element === element);
    if (index < 0) return;
    const key = keysOf(controls)[index];
    if (key === null) return;
    entry.fields.delete(key);
    if (entry.focus && entry.focus.key === key) entry.focus = null;
    if (entry.fields.size === 0 && entry.focus === null) held.delete(pane.dataset.tabId);
  }

  // The fields of pane that include accepts (by element): the ones the user changed, and the choices made, keyed like held fields.
  function capture(pane, include) {
    const controls = controlsOf(pane);
    const keys = keysOf(controls);
    const fields = new Map();
    const picks = chosen.get(pane.dataset.tabId);
    // The choices a tab made on one path are not held for another path that reuses the tab.
    const picked = picks && picks.path === pane.dataset.path ? picks.fields : null;
    if (picks && !picked) chosen.delete(pane.dataset.tabId);
    for (const field of dirtyFields(controls)) {
      const key = fieldKey(field.name, field.index);
      const i = keys.indexOf(key);
      if (i < 0 || !include(controls[i].element)) continue;
      // A field the user chose carries the default it was chosen against, so a newer server value wins (movedFromBase).
      const place = picked?.get(key);
      fields.set(key, place ? { ...field, base: place.base } : field);
    }
    if (picked) {
      controls.forEach((control, i) => {
        const place = keys[i] === null ? undefined : picked.get(keys[i]);
        if (!place || fields.has(keys[i]) || !include(control.element)) return;
        const current = control.checkable ? { checked: control.checked } : { value: control.value };
        fields.set(keys[i], { name: place.name, index: place.index, ...current, base: place.base, unchanged: true });
      });
    }
    return fields;
  }

  function isSubmitting(pane, element) {
    const id = pane.dataset.tabId;
    return submits.some((sub) => sub.id === id && sub.inForm(element));
  }

  // The keys of the controls of pane that inForm accepts.
  function keysIn(pane, inForm) {
    const controls = controlsOf(pane);
    return new Set(keysOf(controls).filter((key, i) => key !== null && inForm(controls[i].element)));
  }

  // A non-GET request from pane is sent: the values it sends (inForm accepts them) are read now and kept aside for its answer
  // (endSubmit), and they are no longer held or chosen, so no swap before the answer gives them back.
  function beginSubmit(pane, inForm, request = undefined) {
    if (!pane || !pane.dataset || !pane.dataset.tabId) return null;
    const id = pane.dataset.tabId;
    const formKeys = keysIn(pane, inForm);
    if (formKeys.size === 0) return null;
    const fields = capture(pane, inForm);
    const entry = held.get(id);
    if (entry) {
      // A held value of the form that has not landed yet was sent too.
      for (const [key, field] of entry.fields) if (formKeys.has(key) && !fields.has(key)) fields.set(key, field);
      for (const key of formKeys) entry.fields.delete(key);
      if (entry.focus && formKeys.has(entry.focus.key)) entry.focus = null;
      if (entry.fields.size === 0 && entry.focus === null) held.delete(id);
    }
    const picks = chosen.get(id);
    if (picks) for (const key of formKeys) picks.fields.delete(key);
    const sub = { id, path: pane.dataset.path, request, inForm, fields };
    submits.push(sub);
    return sub;
  }

  // The submit that a request (when given) or else the latest submit of pane ends with: the last one, by request identity.
  function findSubmit(pane, request) {
    const id = pane?.dataset?.tabId;
    for (let i = submits.length - 1; i >= 0; i -= 1) {
      const sub = submits[i];
      if (request !== undefined ? sub.request === request : id !== undefined && sub.id === id) return i;
    }
    return -1;
  }

  // The end of a submit: its answer (failed: a 4xx/5xx) or its request ending with no answer (failed false, its values stay). A failed
  // answer gives the values back as blankOnly: they land only where the server renders the control blank. A successful one gives
  // nothing back. Returns the submit settled (its inForm stays the skip of the answer's swap), or null when none is pending.
  function endSubmit(pane, failed, request = undefined) {
    const index = findSubmit(pane, request);
    if (index < 0) return null;
    const [sub] = submits.splice(index, 1);
    if (failed && sub.fields.size > 0) {
      const entry = entryFor({ dataset: { tabId: sub.id, path: sub.path } });
      for (const [key, field] of sub.fields) {
        if (!entry.fields.has(key)) entry.fields.set(key, { ...field, blankOnly: true });
      }
    }
    return sub;
  }

  // Applies what is held to every pane findPane (a tab id → live pane or null) still finds; the others are dropped.
  function applyAll(findPane) {
    for (const id of [...held.keys()]) {
      const pane = findPane(id);
      if (!pane) held.delete(id);
      else apply(pane);
    }
    for (const id of [...chosen.keys()]) if (!findPane(id)) chosen.delete(id);
  }

  return {
    hold,
    apply,
    touch,
    release,
    beginSubmit,
    endSubmit,
    applyAll,
    size: () => held.size,
  };
}

// A control is final unless it sits in a placeholder that loads its own content (hx-trigger="load").
function isFinal(control) {
  return !control.element.closest?.('[hx-trigger="load"]');
}

// Restores a control's value when it still shows the server default or the held value. A select that does not offer the value
// yet waits; anything else set by someone else drops the held value.
// The server default a control shows: its checked state or its value.
function defaultOf(control) {
  return control.checkable ? control.defaultChecked : control.defaultValue;
}

// True when the server has rendered another default since the user chose: that newer value is kept, not the choice. A blank
// default is what a re-created pane renders, not an answer of the server, so it does not count as a newer value.
function movedFromBase(control, field) {
  if (field.base === undefined) return false;
  const current = defaultOf(control);
  if (current === field.base) return false;
  return control.checkable || current !== '';
}

// A value an answer gives back (blankOnly) lands only where the server renders the control blank.
function isBlank(control) {
  return control.checkable ? !control.defaultChecked : control.defaultValue === '';
}

function settle(control, field, dispatch) {
  if ('checked' in field) {
    if (!control.checkable) return DROPPED;
    if (control.checked === field.checked) return DONE;
    if (field.blankOnly && !isBlank(control)) return DROPPED;
    if (movedFromBase(control, field)) return DROPPED;
    if (control.checked !== control.defaultChecked) return DROPPED;
    control.checked = field.checked;
    dispatch(control.element);
    return DONE;
  }
  if (control.checkable) return DROPPED;
  if (control.value === field.value) return DONE;
  if (field.blankOnly && !isBlank(control)) return DROPPED;
  if (control.hasOption && !control.hasOption(field.value)) return WAITING;
  if (movedFromBase(control, field)) return DROPPED;
  if (control.value !== control.defaultValue) return DROPPED;
  control.value = field.value;
  dispatch(control.element);
  return DONE;
}

// Node.compareDocumentPosition results (the DOM constants; the Node global is not there in the unit tests).
const DOM_PRECEDING = 2;
const DOM_FOLLOWING = 4;

// The elements an hx-include value names, resolved the way htmx 2 resolves it (ve and m in htmx.min.js). The value is the one of the
// closest element that declares hx-include (holder): the whole value "this" is that holder, and the other forms resolve from element,
// the request element. "inherit" adds what the nearest ancestor that declares hx-include names, resolved from that ancestor.
export function includeTargets(element, value, holder = element) {
  if (value === null || value === undefined) return [];
  const text = String(value);
  if (text === 'this') return [holder];
  const isGlobal = text.startsWith('global ');
  const parts = (isGlobal ? text.slice('global '.length) : text).split(',').map((part) => part.trim()).filter(Boolean);
  const targets = parts.flatMap((part) => resolveIncludePart(element, part, isGlobal));
  if (/(^|,)\s*inherit\s*($|,)/.test(text)) {
    const ancestor = element.parentElement?.closest?.('[hx-include]') ?? null;
    if (ancestor) targets.push(...includeTargets(ancestor, ancestor.getAttribute('hx-include'), ancestor));
  }
  return targets;
}

// One part of an hx-include value, as htmx's m resolves it. A selector matches in the root of the element (its document or shadow root).
function resolveIncludePart(element, part, isGlobal) {
  const root = element.getRootNode?.({ composed: isGlobal }) ?? globalThis.document ?? null;
  const found = (node) => (node ? [node] : []);
  if (part.startsWith('closest ')) return found(element.closest?.(part.slice('closest '.length).trim()));
  if (part.startsWith('find ')) return found(element.querySelector?.(part.slice('find '.length).trim()));
  if (part === 'next' || part === 'nextElementSibling') return found(element.nextElementSibling);
  if (part === 'previous' || part === 'previousElementSibling') return found(element.previousElementSibling);
  // The nearest match after (next) or before (previous) the element, in document order.
  if (part.startsWith('next ')) {
    return found(matchesOf(root, part.slice('next '.length).trim()).find((node) => node.compareDocumentPosition(element) === DOM_PRECEDING));
  }
  if (part.startsWith('previous ')) {
    return found(matchesOf(root, part.slice('previous '.length).trim()).reverse().find((node) => node.compareDocumentPosition(element) === DOM_FOLLOWING));
  }
  if (part === 'document') return found(globalThis.document);
  if (part === 'window') return found(globalThis.window);
  if (part === 'body') return found(globalThis.document?.body);
  if (part === 'root') return found(root);
  if (part === 'host') return found(root?.host);
  return matchesOf(root, part);
}

function matchesOf(root, selector) {
  return root ? [...root.querySelectorAll(selector)] : [];
}

// The controls a request from element sends, as htmx collects them: the form the element is in (or the element when it is a form),
// the targets of the hx-include the element inherits (from its closest ancestor that sets it), and the element itself. A control
// inside a form or inside an included container is sent; the included element itself is sent when it is a control.
export function sentControlsOf(element, findAll = includeTargets) {
  const form = element.tagName === 'FORM' ? element : element.closest?.('form') ?? null;
  const holder = element.closest?.('[hx-include]') ?? null;
  const included = holder ? findAll(element, holder.getAttribute('hx-include'), holder) ?? [] : [];
  const containers = form ? [form, ...included] : included;
  return (control) => control === element || containers.some((container) => container === control || Boolean(container.contains?.(control)));
}

// The submit a non-GET request from a pane starts, if it sends a field of that pane (sentControlsOf): the sent fields are taken aside
// under the request, and that request's end settles them (endSubmit). A GET request, or one that sends no field of a pane, starts none.
export function beginRequestSubmit(keeper, detail, { paneOf = closestPane, findAll = includeTargets } = {}) {
  const request = detail?.requestConfig;
  const element = detail?.elt;
  const verb = String(request?.verb ?? '').toLowerCase();
  if (!element || !verb || verb === 'get') return null;
  const pane = paneOf(element);
  if (!pane) return null;
  const sub = keeper.beginSubmit(pane, sentControlsOf(element, findAll), request);
  // htmx dispatches the afterRequest of an error, an abort or a timeout on the request element itself: once that element is removed,
  // the event does not reach document. The element hears the end of its own request, so the submit ends there too.
  if (sub && typeof element.addEventListener === 'function') {
    const onAfterRequest = (event) => {
      if (event.detail?.requestConfig !== request) return;
      element.removeEventListener('htmx:afterRequest', onAfterRequest);
      keeper.endSubmit(null, false, request);
    };
    element.addEventListener('htmx:afterRequest', onAfterRequest);
  }
  return sub;
}

// htmx sends no afterRequest for a beforeRequest that a listener cancelled, so its submit would stay pending. The check runs once the
// dispatch has returned: a cancelled request ends its submit, and its values stay where they are, as for a request that fails.
export function endIfCancelled(keeper, event, sub) {
  if (!sub) return;
  queueMicrotask(() => {
    if (event.defaultPrevented) keeper.endSubmit(null, false, sub.request);
  });
}

// htmx dispatches htmx:before-request (what hx-on::before-request hears) after htmx:beforeRequest, with the same detail; a
// cancel made only there leaves the submit pending as well.
export function watchKebabCancel(doc, keeper) {
  doc.addEventListener('htmx:before-request', (event) => endIfCancelled(keeper, event, { request: event.detail?.requestConfig }));
}

// ----- browser wiring -------------------------------------------------------------------------

const keeper = createFieldKeeper();

function closestPane(element) {
  return element?.closest?.(PANE_SELECTOR) ?? null;
}

function recordEdit(element) {
  const pane = closestPane(element);
  if (!pane) return;
  keeper.release(pane, element);
  keeper.touch(pane, element);
}

function livePane(id) {
  const selector = `[data-dock-pane][data-tab-id="${globalThis.CSS?.escape ? CSS.escape(id) : id}"]`;
  return document.querySelector(selector);
}

if (typeof document !== 'undefined' && typeof htmx !== 'undefined') {
  // A swap that re-renders a pane or the dock: the values of the panes it replaces are read before it. The answer to a submit settles
  // that submit first (by its request): a failed one gives its values back where the server renders them blank. The values the submit
  // sent are not read by this swap; the answer settled them.
  document.addEventListener('htmx:beforeSwap', (event) => {
    const active = document.activeElement;
    // htmx does not set isError for a 4xx/5xx the shell swaps in (responseHandling, error: false): the status tells.
    const failed = (event.detail?.xhr?.status ?? 200) >= 400;
    const answered = keeper.endSubmit(null, failed, event.detail?.requestConfig);
    for (const pane of panesToHold(event.target)) {
      const skip = answered && pane.dataset?.tabId === answered.id ? answered.inForm : undefined;
      keeper.hold(pane, active && pane.contains(active) ? active : null, skip);
    }
  });
  watchKebabCancel(document, keeper);
  // A non-GET request from a pane that sends one of its fields is a submit (beginRequestSubmit).
  document.addEventListener('htmx:beforeRequest', (event) => {
    endIfCancelled(keeper, event, beginRequestSubmit(keeper, event.detail, { findAll: includeTargets }));
  });
  // The end of every request, after its answer if it had one: htmx sends afterRequest for an answer, a network error, an abort, a
  // timeout and a redirect header alike. A submit still pending here got no answer that swapped its pane: its values stay where they are.
  document.addEventListener('htmx:afterRequest', (event) => keeper.endSubmit(null, false, event.detail?.requestConfig));
  document.addEventListener('htmx:afterSettle', () => keeper.applyAll(livePane));
  // A user edit: typing (a trusted input event) or a choice (a change, which a combobox or a script also dispatches for a
  // pick). The keeper's own restore dispatches a change too, and that one is not a choice.
  document.addEventListener('input', (event) => {
    if (event.isTrusted) recordEdit(event.target);
  }, true);
  document.addEventListener('change', (event) => {
    if (!restoring) recordEdit(event.target);
  }, true);
}

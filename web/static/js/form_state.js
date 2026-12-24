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
//   - a non-GET request from inside a pane (a submit) drops that pane's held values: the form has been committed;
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
  // The fields the user chose per pane (tab id -> key -> { name, index }), whatever their value is now.
  const chosen = new Map();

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
    if (!id) return;
    const controls = controlsOf(pane);
    const index = controls.findIndex((control) => control.element === element);
    if (index < 0) return;
    const key = keysOf(controls)[index];
    if (key === null) return;
    const occurrence = controls.slice(0, index).filter((control) => control.name === controls[index].name).length;
    if (!chosen.has(id)) chosen.set(id, new Map());
    chosen.get(id).set(key, { name: controls[index].name, index: occurrence });
  }

  // Reads the fields the user changed or chose in pane (and which of them had the focus) before its content is swapped.
  function hold(pane, activeElement = null) {
    if (!pane.dataset.tabId) return;
    const controls = controlsOf(pane);
    const entry = entryFor(pane);
    for (const field of dirtyFields(controls)) entry.fields.set(fieldKey(field.name, field.index), field);
    const picked = chosen.get(pane.dataset.tabId);
    if (picked) {
      const keys = keysOf(controls);
      controls.forEach((control, i) => {
        const place = keys[i] === null ? undefined : picked.get(keys[i]);
        // A choice already held is the one the user made: what a re-render left in the control does not replace it.
        if (!place || entry.fields.has(keys[i])) return;
        entry.fields.set(keys[i], control.checkable
          ? { name: place.name, index: place.index, checked: control.checked }
          : { name: place.name, index: place.index, value: control.value });
      });
    }
    if (activeElement) {
      const index = controls.findIndex((control) => control.element === activeElement);
      if (index >= 0) {
        const key = keysOf(controls)[index];
        if (key !== null) entry.focus = { key, start: activeElement.selectionStart, end: activeElement.selectionEnd };
      }
    }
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

  // Drops what is held for a pane: its form was committed by the user.
  function forget(pane) {
    if (!pane || !pane.dataset) return;
    held.delete(pane.dataset.tabId);
    chosen.delete(pane.dataset.tabId);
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
    forget,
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
function settle(control, field, dispatch) {
  if ('checked' in field) {
    if (!control.checkable) return DROPPED;
    if (control.checked === field.checked) return DONE;
    if (control.checked !== control.defaultChecked) return DROPPED;
    control.checked = field.checked;
    dispatch(control.element);
    return DONE;
  }
  if (control.checkable) return DROPPED;
  if (control.value === field.value) return DONE;
  if (control.hasOption && !control.hasOption(field.value)) return WAITING;
  if (control.value !== control.defaultValue) return DROPPED;
  control.value = field.value;
  dispatch(control.element);
  return DONE;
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
  // A swap that re-renders a pane or the dock: the values of the panes it replaces are read before it.
  document.addEventListener('htmx:beforeSwap', (event) => {
    const active = document.activeElement;
    for (const pane of panesToHold(event.target)) keeper.hold(pane, active && pane.contains(active) ? active : null);
  });
  // A committed form (a non-GET request from inside a pane) forgets what that pane held.
  document.addEventListener('htmx:beforeRequest', (event) => {
    const verb = event.detail?.requestConfig?.verb;
    if (verb && verb.toLowerCase() !== 'get') keeper.forget(closestPane(event.detail.elt));
  });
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

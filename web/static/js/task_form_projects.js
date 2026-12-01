// Behaviour of the additional editable projects of the create page. A workspace is either the task's primary project
// (the workspace select), an editable project or a related one. The lists keep it out of each other: a workspace
// checked in one list is unchecked and hidden in the other, and the primary is never an editable project.
//
// A checked editable project shows its base branch select. The select is loaded from the branches endpoint the server
// renders for that project, the first time the project is checked and whenever the last load failed. A project that is
// not checked has its slot hidden and its controls disabled, so its branch is never submitted. The server validates
// everything (ids, branches); this script only shows the choice and keeps the lists consistent.

const EDITABLE = 'input[name="project_id"]';
const BRANCH_PREFIX = 'project_base_branch_';
const BRANCH_SELECT = `select[name^="${BRANCH_PREFIX}"]`;

// The base branches the user picked, per form: the create dialog's form outlives a refresh of its workspace fields,
// which replaces the selects, so the pick is written back when they load again. A new form starts with no picks.
const picksByForm = new WeakMap();

/** The workspace the form's select names as its primary project, or empty when there is none. */
function primaryOf(form) {
  return form?.querySelector?.('select[name="workspace_id"]')?.value ?? '';
}

/** The checkbox of the editable project with the given workspace id, or undefined. */
function editableBoxOf(form, id) {
  return Array.from(form?.querySelectorAll?.(`[data-editable-projects] ${EDITABLE}`) ?? []).find((box) => box.value === id);
}

/** The checkbox of the related project with the given workspace id, or undefined. */
function relatedBoxOf(form, id) {
  const selector = '[data-related-projects] input[name="related_project_id"]';
  return Array.from(form?.querySelectorAll?.(selector) ?? []).find((box) => box.value === id);
}

/** Whether the editable project list of the form has the workspace checked. Used by the related list to stay exclusive. */
export function isEditableChecked(form, id) {
  return editableBoxOf(form, id)?.checked === true;
}

/** Whether the related projects list of the form has the workspace checked. Used by the editable list to stay exclusive. */
function isRelatedChecked(form, id) {
  return relatedBoxOf(form, id)?.checked === true;
}

/** The checkbox of the editable project whose row holds the slot, or null. */
function boxOfSlot(slot) {
  return slot.closest('[data-project-row]')?.querySelector(EDITABLE) ?? null;
}

/**
 * Hides the editable project row of the workspace the select names, and unchecks it, so the primary never sits in the
 * list. A row of another workspace comes back, unless that workspace is checked as a related project: the lists stay
 * exclusive. Without a select (the edit page has no workspace choice) there is nothing to do.
 */
export function syncPrimaryProject(select) {
  const form = select?.closest('form');
  for (const box of form?.querySelectorAll(`[data-editable-projects] ${EDITABLE}`) ?? []) {
    const primary = box.value === select.value;
    if (primary) box.checked = false;
    const row = box.closest('[data-project-row]');
    if (row) row.hidden = primary || isRelatedChecked(form, box.value);
    syncBranchSlot(box);
  }
}

/** Shows the branch slot of a checked project and disables the slot of an unchecked one, then loads its select if needed. */
function syncBranchSlot(box) {
  const slot = box.closest('[data-project-row]')?.querySelector('[data-project-branch-slot]');
  if (!slot) return;
  slot.hidden = !box.checked;
  setSlotEnabled(slot, box.checked);
  if (box.checked) loadBranchSlot(slot);
}

/** Enables or disables the controls of a branch slot. A disabled control is not submitted with the form. */
function setSlotEnabled(slot, enabled) {
  for (const control of slot.querySelectorAll('select, input, textarea, button')) control.disabled = !enabled;
}

/**
 * Starts the request that loads the select into an empty slot. The slot is marked loaded only once the response has
 * settled with a select in it; a failed request, or a response that shows an error instead, clears the marks, so the
 * next check (or the next htmx:load) asks again. Without htmx on the page yet nothing is marked and nothing is sent.
 */
function loadBranchSlot(slot) {
  if (slot.dataset.loaded === 'true' || slot.dataset.loading === 'true') return;
  if (slot.querySelector(BRANCH_SELECT)) {
    slot.dataset.loaded = 'true';
    return;
  }
  const htmx = globalThis.htmx;
  if (!htmx) return;
  slot.dataset.loading = 'true';
  const pending = htmx.ajax('GET', slot.dataset.projectBranchSrc, { target: slot, swap: 'innerHTML' });
  pending?.catch?.(() => finishLoad(slot, false));
}

/** Clears the loading mark of a slot and records whether it now holds its select. */
function finishLoad(slot, loaded) {
  delete slot.dataset.loading;
  if (loaded) slot.dataset.loaded = 'true';
  else delete slot.dataset.loaded;
}

/** Writes the pick of a branch select into the picks of its form. */
function rememberPick(select) {
  const form = select.closest('form');
  if (!form) return;
  if (!picksByForm.has(form)) picksByForm.set(form, new Map());
  picksByForm.get(form).set(select.name, select.value);
}

/** Selects the branch the user picked before the select was loaded again, when the loaded list still offers it. */
function restorePick(select) {
  const picked = picksByForm.get(select.closest('form'))?.get(select.name);
  if (picked === undefined) return;
  if (Array.from(select.options).some((option) => option.value === picked)) select.value = picked;
}

/**
 * Keeps a workspace in one list at a time. Checking it in one list unchecks and hides it in the other; unchecking it
 * brings it back there, unless it is the primary. The related list is refreshed through its change event, which the
 * page script of the form listens to, so its summary follows. That event re-enters this function once: the box it
 * names is already unchecked, so the second pass does nothing but show its row.
 */
export function syncProjectChoice(input) {
  const form = input.closest('form');
  if (!form) return;
  const isEditable = input.name === 'project_id';
  if (isEditable) syncBranchSlot(input);
  const other = isEditable ? relatedBoxOf(form, input.value) : editableBoxOf(form, input.value);
  if (!other) return;
  if (input.checked && other.checked) {
    other.checked = false;
    if (isEditable) other.dispatchEvent(new Event('change', { bubbles: true }));
    else syncBranchSlot(other);
  }
  const otherRow = isEditable ? other.closest('label') : other.closest('[data-project-row]');
  if (otherRow) otherRow.hidden = input.checked || primaryOf(form) === input.value;
}

/** Syncs the editable projects of a subtree the page has just loaded or refreshed: the primary and the branch slots. */
function syncLoaded(root) {
  for (const select of root.querySelectorAll('select[name="workspace_id"]')) syncPrimaryProject(select);
  for (const box of root.querySelectorAll(`[data-editable-projects] ${EDITABLE}`)) syncBranchSlot(box);
}

/** The branch slot an htmx event belongs to, found from its target or its element, or null. */
function branchSlotOf(event) {
  for (const node of [event.target, event.detail?.target, event.detail?.elt]) {
    const slot = node?.closest?.('[data-project-branch-slot]');
    if (slot) return slot;
  }
  return null;
}

/** Settles a branch slot after its response: marks it loaded when it holds a select, restores the pick, applies its state. */
function settleBranchSlot(slot) {
  const select = slot.querySelector(BRANCH_SELECT);
  finishLoad(slot, select !== null);
  if (select) restorePick(select);
  setSlotEnabled(slot, boxOfSlot(slot)?.checked ?? true);
}

/** Wires the editable projects of the document: the primary follows the workspace select, the lists follow each other. */
export function installTaskFormProjects(doc) {
  doc.addEventListener('change', (event) => {
    const target = event.target;
    if (target instanceof HTMLSelectElement && target.name === 'workspace_id') syncPrimaryProject(target);
    if (target instanceof HTMLSelectElement && target.name.startsWith(BRANCH_PREFIX)) rememberPick(target);
    if (target instanceof HTMLInputElement && (target.name === 'project_id' || target.name === 'related_project_id')) {
      syncProjectChoice(target);
    }
  });
  // The create fields arrive through htmx, and htmx may load after this script: each load syncs what it brings.
  doc.addEventListener('htmx:load', (event) => {
    if (event.target instanceof Element) syncLoaded(event.target);
  });
  doc.addEventListener('htmx:afterSettle', (event) => {
    const root = event.target;
    // A refresh of the workspace fields morphs them in place, which may not fire htmx:load: sync them after the settle.
    if (root instanceof Element && root.querySelector('[data-editable-projects]')) syncLoaded(root);
    const slot = branchSlotOf(event);
    if (slot) settleBranchSlot(slot);
  });
  doc.addEventListener('htmx:afterRequest', (event) => {
    const slot = branchSlotOf(event);
    if (slot && event.detail?.successful === false) finishLoad(slot, false);
  });
}

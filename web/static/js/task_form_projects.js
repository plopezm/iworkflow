// Behaviour of the additional editable projects of the create page. A workspace is either the task's primary project
// (the workspace select), an editable project or a related one: the lists keep it out of each other, and the primary
// is never an editable project. A checked editable project loads its base branch select the first time it is checked,
// from the branches endpoint the server renders for it. The server validates everything (ids, branches); this script
// only shows the choice and keeps the lists consistent.

const EDITABLE = 'input[name="project_id"]';
const RELATED = 'input[name="related_project_id"]';

/** The workspace the form's select names as its primary project, or empty when there is none. */
function primaryOf(form) {
  return form?.querySelector('select[name="workspace_id"]')?.value ?? '';
}

/**
 * Hides the editable project row of the workspace the select names and unchecks it, so the primary never sits in the
 * list. The other rows stay as they are. Without a select (the edit page has no workspace choice) there is nothing to do.
 */
export function syncPrimaryProject(select) {
  const form = select?.closest('form');
  for (const input of form?.querySelectorAll(`[data-editable-projects] ${EDITABLE}`) ?? []) {
    const primary = input.value === select.value;
    if (primary) input.checked = false;
    input.closest('[data-project-row]').hidden = primary;
    showBranchSlot(input);
  }
}

/** Shows the base branch slot of a checked project, and loads its select into the slot the first time. */
function showBranchSlot(input) {
  const slot = input.closest('[data-project-row]')?.querySelector('[data-project-branch-slot]');
  if (!slot) return;
  slot.hidden = !input.checked;
  if (!input.checked || slot.dataset.loaded === 'true') return;
  slot.dataset.loaded = 'true';
  globalThis.htmx?.ajax('GET', slot.dataset.projectBranchSrc, { target: slot, swap: 'innerHTML' });
}

/**
 * Keeps a workspace in one of the two lists at a time: when it is checked in one list it is unchecked and hidden in the
 * other, and it comes back when it is unchecked, unless it is the primary. A related project that is unchecked here is
 * refreshed through its change event, so the summary of the related list follows.
 */
export function syncProjectChoice(input) {
  const form = input.closest('form');
  if (!form) return;
  const editable = input.name === 'project_id';
  if (editable) showBranchSlot(input);
  const otherBox = editable ? '[data-related-projects]' : '[data-editable-projects]';
  const otherName = editable ? 'related_project_id' : 'project_id';
  const other = Array.from(form.querySelectorAll(`${otherBox} input[name="${otherName}"]`)).find((item) => item.value === input.value);
  if (!other) return;
  if (input.checked && other.checked) {
    other.checked = false;
    // A related project is refreshed by its own change event (the summary of the related list reads it).
    if (!editable) showBranchSlot(other);
    else other.dispatchEvent(new Event('change', { bubbles: true }));
  }
  const otherRow = editable ? other.closest('label') : other.closest('[data-project-row]');
  if (otherRow) otherRow.hidden = input.checked || primaryOf(form) === input.value;
}

/** Wires the editable projects of the document: the primary follows the workspace select, the lists follow each other. */
export function installTaskFormProjects(doc) {
  doc.addEventListener('change', (event) => {
    const target = event.target;
    if (target instanceof HTMLSelectElement && target.name === 'workspace_id') syncPrimaryProject(target);
    if (target instanceof HTMLInputElement && (target.name === 'project_id' || target.name === 'related_project_id')) {
      syncProjectChoice(target);
    }
  });
  // The create fields arrive through htmx: their primary and their checked projects are synced when they load.
  doc.addEventListener('htmx:load', (event) => {
    if (!(event.target instanceof Element)) return;
    for (const select of event.target.querySelectorAll('select[name="workspace_id"]')) syncPrimaryProject(select);
    for (const input of event.target.querySelectorAll(`[data-editable-projects] ${EDITABLE}`)) showBranchSlot(input);
  });
}

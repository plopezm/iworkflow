import { requestFrom } from './htmx_source.js';
// Behaviour of the project block of the create page: the primary card (its branch follows the workspace select) and the
// project picker. The picker is one button with a dialog; each workspace in the dialog is one line with its two modes, read
// only (its related_project_id checkbox, so @ completes its files) and edit (its project_id checkbox), as a segmented
// toggle: ticking a mode selects it, and ticking the selected mode again unmarks the workspace. Only the chosen projects
// are listed below the button, one row each, and an editable row loads its own base branch select. The server validates
// everything (ids, branches); this script only shows the choice and keeps the rows in step with the dialog.
//
// The base branch of an editable project is loaded from the branches endpoint the server renders for it (its slot's
// data-project-branch-src), the first time its row is shown. A slot whose last load failed is sent again only by an
// explicit change that concerns it, never by a settle the user did not cause:
//   - a picker change (mode switch or unmark) or a remove of a chosen project sends again the failed load of that project
//     alone; the other chosen projects keep theirs;
//   - a change of the primary WORKSPACE sends again the failed loads of every chosen project, because the workspace
//     decides which branches are listed;
//   - any other settle, including a settle of the primary card (its own base branch load, or a refresh of the create
//     fields), sends no picker load again. A refresh of the create fields does re-send the primary's own failed load.
// Every settle still re-syncs the rows with the dialog. The base branches the user picked are written back when the select is loaded again, because a refresh of the
// workspace fields replaces it. The dialog boxes are the source of truth: the chosen rows and the count are derived from
// them on every change and after every refresh, so what is shown is what the form submits.

const BRANCH_PREFIX = 'project_base_branch_';
const BRANCH_SELECT = `select[name^="${BRANCH_PREFIX}"]`;

// The base branches the user picked, per form: the create dialog's form outlives a refresh of its workspace fields,
// which replaces the selects, so the pick is written back when they load again. A new form starts with no picks.
const picksByForm = new WeakMap();

/** The mode of a picker row: 'edit', 'read', or '' when the workspace is not in the task. */
export function modeOfRow(row) {
  if (row.querySelector('input[data-project-mode="edit"]')?.checked) return 'edit';
  if (row.querySelector('input[data-project-mode="read"]')?.checked) return 'read';
  return '';
}

/** Gives a picker row its mode: the box of that mode is ticked, the other is not. '' clears the row. */
export function setRowMode(row, mode) {
  for (const box of row.querySelectorAll('input[data-project-mode]')) box.checked = box.dataset.projectMode === mode;
  paintRow(row);
}

/** Shows the mode of a picker row on its segments: the segment of a ticked box is the selected one. */
export function paintRow(row) {
  for (const box of row.querySelectorAll?.('input[data-project-mode]') ?? []) {
    box.closest('label')?.classList.toggle('segment-selected', box.checked);
  }
}

/** Unticks every checkbox inside a row, so the workspace is not chosen in any list. */
export function clearRow(row) {
  for (const box of row.querySelectorAll?.('input[type="checkbox"]') ?? []) box.checked = false;
  paintRow(row);
}

/** The picker row of a workspace in the picker root, or undefined. */
function pickerRowOf(root, id) {
  return Array.from(root.querySelectorAll('[data-related-row]')).find((row) => row.dataset.workspaceId === id);
}

/** The loading line of a branch slot, the same markup as the server's shared.Loading. */
function loadingLine(doc, text) {
  const line = doc.createElement('p');
  line.className = 'muted row gap-2';
  line.setAttribute('aria-live', 'polite');
  const spinner = doc.createElement('span');
  spinner.className = 'spinner';
  spinner.setAttribute('aria-hidden', 'true');
  const label = doc.createElement('span');
  label.textContent = text;
  line.append(spinner, label);
  return line;
}

/** The failure notice of a branch slot: what failed (with the explanation as its tooltip) and a button to retry. The texts
 *  come from the picker root the server renders. Null when there is no root to take them from. */
function failureLine(doc, root) {
  if (!root?.dataset?.failedLabel) return null;
  const line = doc.createElement('div');
  line.className = 'row flex-wrap items-center gap-2 text-sm text-error';
  line.dataset.branchError = '';
  line.setAttribute('role', 'alert');
  line.setAttribute('title', root.dataset.failedHint ?? '');
  const label = doc.createElement('span');
  label.textContent = root.dataset.failedLabel;
  const retry = doc.createElement('button');
  retry.type = 'button';
  retry.className = 'btn-secondary';
  retry.dataset.branchRetry = '';
  retry.textContent = root.dataset.retryLabel ?? '';
  line.append(label, retry);
  return line;
}

/** The row of a chosen project below the picker button: its name, its mode badge, a remove button and, for an editable
 *  project, the slot of its own base branch select. The labels come from the picker root (the server renders the same). */
function chosenRow(root, row, mode) {
  const doc = row.ownerDocument;
  const name = row.dataset.relatedName ?? '';
  const item = doc.createElement('li');
  item.className = 'stack gap-1.5 rounded border border-border p-2';
  item.dataset.chosenRow = '';
  item.dataset.workspaceId = row.dataset.workspaceId;
  item.dataset.mode = mode;

  const head = doc.createElement('div');
  head.className = 'row flex-wrap items-center gap-2';
  const title = doc.createElement('span');
  title.className = 'min-w-0 flex-1 break-all text-sm font-medium text-fg';
  title.textContent = name;
  const badge = doc.createElement('span');
  badge.className = 'rounded border border-border px-1.5 py-0.5 text-xs text-fg';
  badge.dataset.modeBadge = '';
  badge.textContent = (mode === 'edit' ? root.dataset.editLabel : root.dataset.readLabel) ?? '';
  const remove = doc.createElement('button');
  remove.type = 'button';
  remove.className = 'btn-secondary';
  remove.dataset.projectRemove = '';
  remove.textContent = root.dataset.removeText ?? '';
  remove.setAttribute('aria-label', (root.dataset.removeLabel ?? '').replace('{name}', () => name));
  head.append(title, badge, remove);
  item.append(head);

  if (mode === 'edit') {
    const slot = doc.createElement('div');
    slot.dataset.projectBranchSlot = '';
    slot.dataset.projectBranchSrc = row.dataset.branchSrc ?? '';
    slot.append(loadingLine(doc, root.dataset.loadingLabel ?? ''));
    item.append(slot);
  }
  return item;
}

/**
 * Keeps the picker of a form root in step with its dialog: the count on its button, and one row below the button for
 * each workspace that is chosen. A row whose mode changed is rebuilt, so its base branch select matches its mode. A
 * branch slot that is shown and not loaded yet is loaded.
 */
export function syncPicker(root) {
  const count = root.querySelector('[data-related-count]');
  const list = root.querySelector('[data-chosen-projects]');
  const chosen = Array.from(root.querySelectorAll('[data-related-row]'))
    .map((row) => ({ row, id: row.dataset.workspaceId, mode: modeOfRow(row) }))
    .filter((item) => item.mode !== '');
  if (count) count.textContent = chosen.length > 0 ? `(${chosen.length})` : '';
  if (!list) return;
  for (const item of Array.from(list.children)) {
    const kept = chosen.some((choice) => choice.id === item.dataset.workspaceId && choice.mode === item.dataset.mode);
    if (!kept) item.remove();
  }
  for (const choice of chosen) {
    const shown = Array.from(list.children).some((item) => item.dataset.workspaceId === choice.id);
    if (!shown) list.append(chosenRow(root, choice.row, choice.mode));
  }
  loadSlotsIn(list);
}

/** Starts the request that loads the select into an empty slot. */
function loadBranchSlot(slot) {
  if (slot.dataset.loaded === 'true') return;
  // A load mark with no request behind it (htmx dropped or aborted it without an event) must not block the slot for good.
  if (slot.dataset.loading === 'true' && !loadMarkIsStale(slot)) return;
  if (slot.querySelector(BRANCH_SELECT)) {
    finishLoad(slot, true);
    return;
  }
  // A slot whose last load failed waits for the next explicit change (see the header).
  if (slot.dataset.branchFailed === 'true') return;
  const htmx = globalThis.htmx;
  if (!htmx) return;
  slot.dataset.loading = 'true';
  slot.dataset.loadingSince = String(Date.now());
  const since = slot.dataset.loadingSince;
  const pending = requestFrom(slot, 'GET', slot.dataset.projectBranchSrc, { target: slot, swap: 'innerHTML' });
  pending?.catch?.(() => finishLoad(slot, false));
  // A request that never answers would keep the spinner for good: give up on it after LOAD_TIMEOUT_MS.
  const timer = setTimeout(() => {
    if (slot.dataset.loading !== 'true' || slot.dataset.loadingSince !== since) return;
    htmx.trigger?.(slot, 'htmx:abort');
    slot.classList.remove('htmx-request');
    finishLoad(slot, false);
  }, LOAD_TIMEOUT_MS);
  timer?.unref?.();
}

/** Milliseconds a branches request may take before the slot gives up on it and shows no spinner. */
const LOAD_TIMEOUT_MS = 30000;

/** Milliseconds after which a load mark with no request in flight is taken as lost. */
const STALE_LOAD_MS = 15000;

/** Whether the loading mark of a slot has outlived its request: no htmx request on it and older than STALE_LOAD_MS. */
function loadMarkIsStale(slot) {
  if (slot.classList?.contains('htmx-request')) return false;
  return Date.now() - Number(slot.dataset.loadingSince ?? 0) > STALE_LOAD_MS;
}

/** Loads the branch slots of a subtree that has them, the subtree's root included. */
function loadSlotsIn(root) {
  const slots = Array.from(root.querySelectorAll('[data-project-branch-slot]'));
  if (root.matches?.('[data-project-branch-slot]')) slots.push(root);
  for (const slot of slots) loadBranchSlot(slot);
}

/** Clears the loading mark of a slot and records whether it now holds its select. A slot that holds none has failed. */
function finishLoad(slot, loaded) {
  delete slot.dataset.loading;
  delete slot.dataset.loadingSince;
  if (loaded) {
    slot.dataset.loaded = 'true';
    delete slot.dataset.branchFailed;
  } else {
    delete slot.dataset.loaded;
    slot.dataset.branchFailed = 'true';
    // A failed slot holds no select, only the loading line: drop it so the spinner does not stay for good. A select
    // that was already loaded (a failed background refresh) stays, so the field is still submitted.
    const kept = slot.querySelector(BRANCH_SELECT);
    if (kept) slot.querySelectorAll('.spinner').forEach((spinner) => spinner.closest('p')?.remove());
    else {
      const root = slot.closest?.('[data-project-picker]');
      const notice = failureLine(slot.ownerDocument, root);
      if (notice) slot.replaceChildren(notice);
      else slot.replaceChildren();
    }
  }
}

/** Forgets the failed load of the branch slot of one chosen project, so the next sync sends it again. Only a change or a
 *  remove of that project calls it. */
function forgetProjectFailure(root, id) {
  for (const slot of root.querySelectorAll('[data-project-branch-slot]')) {
    if (slot.closest('[data-chosen-row]')?.dataset.workspaceId === id) delete slot.dataset.branchFailed;
  }
}

/** Forgets the failed loads of every branch slot of a picker. Only a change of the primary workspace calls it. */
function forgetAllFailures(root) {
  for (const slot of root.querySelectorAll('[data-project-branch-slot]')) delete slot.dataset.branchFailed;
}

/** Whether an htmx event is an explicit change of the primary workspace: its request came from the workspace select of the
 *  primary card. The select is recognised by its own name, which the create page renders only on that select, so a select
 *  that htmx swapped out with its card (detached, no card ancestor) still counts. An attached select must sit in the card. */
function isPrimaryWorkspaceChange(event) {
  const elt = event.detail?.elt;
  if (!elt?.matches?.('select[name="workspace_id"]')) return false;
  if (elt.isConnected === false) return true;
  return Boolean(elt.closest?.('[data-primary-project]'));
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

/** The branch slot an htmx event belongs to, found from its target or its element, or null. */
function branchSlotOf(event) {
  for (const node of [event.target, event.detail?.target, event.detail?.elt]) {
    const slot = node?.closest?.('[data-project-branch-slot]');
    if (slot) return slot;
  }
  return null;
}

/** The lazy base branch slot of the primary card an htmx event belongs to, or null. */
function primarySlotOf(event) {
  for (const node of [event.target, event.detail?.target, event.detail?.elt]) {
    const slot = node?.closest?.('[data-primary-project] [aria-busy]');
    if (slot) return slot;
  }
  return null;
}

/** Whether an htmx event settled the primary card: its target or its requesting element is, or holds, the card. */
function touchesPrimary(event) {
  const selector = '[data-primary-project]';
  return [event.target, event.detail?.target, event.detail?.elt].some((node) =>
    Boolean(node?.closest?.(selector) || node?.querySelector?.(selector)),
  );
}

/** Settles a branch slot after its response: marks it loaded when it holds a select and restores the pick. */
function settleBranchSlot(slot) {
  const select = slot.querySelector(BRANCH_SELECT);
  finishLoad(slot, select !== null);
  if (select) restorePick(select);
}

/**
 * True when a branch list was asked for a workspace other than the one the form shows now, the blank choice included (a change
 * to no workspace makes the list of the old one stale too). Such an answer is stale: the
 * placeholder of the create form asks for the workspace it was rendered with, and its load can answer after the list of the
 * chosen workspace, which would replace the branches of the wrong workspace (and the base branch chosen with them).
 */
export function isStaleBranchAnswer(requested, current) {
  return Boolean(requested) && requested !== current;
}

// True when a branch list was asked with another base branch than the select shows now: its answer would put back the blank
// default over the choice the user made (or the one the keeper restored) after the request went out.
export function isStaleBaseAnswer(requested, current) {
  return requested !== undefined && current !== undefined && requested !== current;
}

// The address of a branch request for the workspace and base branch of the form: the same query with those two values.
export function retargetBranchRequest(path, workspace, base) {
  const url = new URL(path, 'http://localhost/');
  url.searchParams.set('workspace_id', workspace);
  if (base !== undefined) url.searchParams.set('base_branch', base);
  return `${url.pathname}${url.search}`;
}

// The base branch a branch request asked for (the first one of its query), or undefined when the request does not carry it.
function requestedBase(config) {
  if (config.parameters?.base_branch !== undefined) return String(config.parameters.base_branch);
  try {
    const url = new URL(config.path, globalThis.location?.href ?? 'http://localhost/');
    return url.searchParams.has('base_branch') ? url.searchParams.get('base_branch') ?? '' : undefined;
  } catch {
    return undefined;
  }
}

// The workspace a branch request asked for: the value htmx sent, or the one in the address of the request.
function requestedWorkspace(config) {
  if (config.parameters?.workspace_id) return String(config.parameters.workspace_id);
  try {
    return new URL(config.path, globalThis.location?.href ?? 'http://localhost/').searchParams.get('workspace_id') ?? '';
  } catch {
    return '';
  }
}

/**
 * Asks for the base branch of the primary once a refresh of the create fields has morphed its lazy slot in place. htmx
 * runs the load trigger of an element only once, so a morphed slot that is still waiting would show its loading line for
 * good. A slot with a request in flight (htmx marks it) is left alone. A slot whose last request failed is sent again only
 * when the settle touched the primary card, never on an unrelated settle.
 */
function loadPendingPrimaryBranch(form, touched) {
  const pending = form.querySelectorAll?.('[data-primary-project] [aria-busy="true"][hx-get]') ?? [];
  for (const slot of pending) {
    if (slot.classList.contains('htmx-request')) continue;
    if (slot.dataset.branchFailed === 'true' && !touched) continue;
    delete slot.dataset.branchFailed;
    requestFrom(slot, 'GET', slot.getAttribute('hx-get'), { target: slot, swap: 'outerHTML' });
  }
}

/** Wires the project picker and the branch selects of the document. */
export function installTaskFormProjects(doc) {
  // A branch answer for a workspace the form no longer has is dropped (see isStaleBranchAnswer), and the same list is asked
  // again for the workspace the form shows: the slot must not stay a placeholder, because its own load ran only once.
  doc.addEventListener('htmx:beforeSwap', (event) => {
    const config = event.detail?.requestConfig;
    if (!config || !String(config.path ?? '').includes('/board/tasks/branches')) return;
    // Only the primary card follows the workspace select of its form: the base branch of an added project asks for its own
    // workspace (its row), so its answer is never stale on account of the primary one.
    const slot = event.target;
    const primary = slot?.closest?.('[data-primary-project]');
    if (!primary) return;
    const select = primary.querySelector?.('select[name="workspace_id"]');
    if (!select) return;
    const base = primary.querySelector?.('select[name="base_branch"]');
    const stale = isStaleBranchAnswer(requestedWorkspace(config), select.value)
      || (base !== null && base !== undefined && isStaleBaseAnswer(requestedBase(config), base.value));
    if (!stale) return;
    event.detail.shouldSwap = false;
    requestFrom(slot, 'GET', retargetBranchRequest(config.path, select.value, base ? base.value : undefined), { target: slot, swap: 'outerHTML' });
  });
  doc.addEventListener('change', (event) => {
    const target = event.target;
    if (target instanceof HTMLSelectElement && target.name.startsWith(BRANCH_PREFIX)) {
      rememberPick(target);
      return;
    }
    if (!(target instanceof HTMLInputElement)) return;
    const row = target.closest?.('[data-related-row]');
    if (!row) return;
    if (!target.dataset.projectMode) return;
    setRowMode(row, target.checked ? target.dataset.projectMode : '');
    const root = target.closest('[data-project-picker]');
    if (root) {
      forgetProjectFailure(root, row.dataset.workspaceId);
      syncPicker(root);
    }
  });

  // The retry button of a failed branch load sends the request again: the slot of a chosen project loads again, the
  // primary's lazy placeholder asks for its select again.
  doc.addEventListener('click', (event) => {
    const retry = event.target?.closest?.('[data-branch-retry]');
    if (!retry) return;
    const root = retry.closest('[data-project-picker]');
    const slot = retry.closest('[data-project-branch-slot]');
    if (slot) {
      delete slot.dataset.branchFailed;
      slot.replaceChildren(loadingLine(slot.ownerDocument, root?.dataset.loadingLabel ?? ''));
      loadBranchSlot(slot);
      return;
    }
    const primary = retry.closest('[data-primary-project] [aria-busy]');
    if (!primary) return;
    retry.closest('[data-branch-error]')?.remove();
    delete primary.dataset.branchFailed;
    requestFrom(primary, 'GET', primary.getAttribute('hx-get'), { target: primary, swap: 'outerHTML' });
  });

  // A chosen row's remove button un-chooses its workspace in the dialog, and the row goes with it.
  doc.addEventListener('click', (event) => {
    const remove = event.target?.closest?.('[data-project-remove]');
    if (!remove) return;
    const root = remove.closest('[data-project-picker]');
    const item = remove.closest('[data-chosen-row]');
    if (!root || !item) return;
    const row = pickerRowOf(root, item.dataset.workspaceId);
    if (row) setRowMode(row, '');
    forgetProjectFailure(root, item.dataset.workspaceId);
    syncPicker(root);
  });

  // The create fields arrive through htmx, and htmx may load after this script: each load loads the slots it brings.
  doc.addEventListener('htmx:load', (event) => {
    if (event.target instanceof Element) loadSlotsIn(event.target);
  });
  // The select exists as soon as htmx swaps it in: the pick is written back then, before the first paint and before the
  // settle step, so the user never sees the default branch flash in.
  doc.addEventListener('htmx:afterSwap', (event) => {
    const select = branchSlotOf(event)?.querySelector(BRANCH_SELECT);
    if (select) restorePick(select);
  });
  // A settle re-syncs every picker of the form: a refresh can morph the list and the dialog apart, and the boxes decide.
  // Only a change of the primary workspace is an explicit change to the chosen projects, so only it sends their failed
  // loads again (see the header). The form is found from the target or, when the target was swapped out, the element.
  doc.addEventListener('htmx:afterSettle', (event) => {
    const slot = branchSlotOf(event);
    if (slot) settleBranchSlot(slot);
    const form = event.target?.closest?.('form') ?? event.detail?.elt?.closest?.('form');
    if (!form) return;
    const workspaceChanged = isPrimaryWorkspaceChange(event);
    for (const root of form.querySelectorAll('[data-project-picker]')) {
      if (workspaceChanged) forgetAllFailures(root);
      syncPicker(root);
    }
    loadPendingPrimaryBranch(form, touchesPrimary(event));
  });
  doc.addEventListener('htmx:afterRequest', (event) => {
    if (event.detail?.successful !== false) return;
    const slot = branchSlotOf(event);
    if (slot) {
      finishLoad(slot, false);
      return;
    }
    const primary = primarySlotOf(event);
    if (primary) {
      primary.dataset.branchFailed = 'true';
      // The request is over: do not leave its spinner on the screen (the select stays usable with the stored branch).
      primary.querySelectorAll('.spinner').forEach((spinner) => spinner.closest('p')?.remove());
      const form = primary.closest?.('form');
      const notice = failureLine(primary.ownerDocument, form?.querySelector?.('[data-project-picker]'));
      if (notice) primary.append(notice);
    }
  });
}

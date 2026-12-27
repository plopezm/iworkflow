// Behaviour of the task forms: shows and hides the advanced options, keeps the workspace of the task out of its
// related projects, previews the chosen images, takes the images pasted into a prompt and records voice dictation into it. The server validates everything (types, sizes, counts, limits); this script only
// shows it and fills the file input.
//
// The message box of the task detail page is connected from here, because every page already loads this script: its
// menus and keys are delegated from the document, so it works wherever the composer is rendered.
import { installComposer } from './composer.js';
import { installDictation } from './dictation.js';
import { installComposerResize } from './composer_resize.js';
import { installSubmitProgress } from './submit_progress.js';
import { clearRow, installTaskFormProjects, syncPicker } from './task_form_projects.js';

installComposer(document);
installDictation(document);
installComposerResize(document);
installSubmitProgress(document);

/** Shows or hides the block a toggle names in data-toggle-target, following the toggle. */
function toggleBlock(toggle) {
  const block = document.getElementById(toggle.dataset.toggleTarget);
  if (block) block.hidden = !toggle.checked;
}

/**
 * Hides the picker row of the workspace the form's select names, and unchecks it in every mode, so the task cannot relate
 * or edit the project it runs in. The server drops that choice too; this only keeps the list honest. Without a select
 * (the edit page, which has no workspace choice) there is nothing to sync.
 */
export function syncOwnProject(select) {
  if (!select) return;
  const form = select.closest('form');
  const inputs = form?.querySelectorAll('[data-related-projects] input[name="related_project_id"]') ?? [];
  for (const input of inputs) {
    const own = input.dataset.workspaceId === select.value;
    const row = input.closest('[data-related-row]') ?? input.closest('label') ?? input;
    row.hidden = own;
    if (own) {
      input.checked = false;
      clearRow(row);
    }
  }
  for (const root of form?.querySelectorAll('[data-project-picker]') ?? []) syncPicker(root);
}

/**
 * Shows the chosen related projects as chips and their count next to the button that opens the dialog. The project
 * picker of the create page lists its chosen projects as rows instead, which its own script keeps in step.
 */
export function syncRelatedSummary(root) {
  if (root?.dataset?.projectPicker !== undefined) {
    syncPicker(root);
    return;
  }
  const summary = root?.querySelector?.('[data-related-summary]');
  const count = root?.querySelector?.('[data-related-count]');
  if (!summary || !count) return;
  const chosen = Array.from(root.querySelectorAll('input[name="related_project_id"]')).filter((input) => input.checked);
  count.textContent = chosen.length > 0 ? `(${chosen.length})` : '';
  summary.replaceChildren(
    ...chosen.map((input) => {
      const chip = document.createElement('li');
      chip.className = 'rounded border border-border px-2 py-0.5 text-xs text-fg';
      chip.textContent = input.closest?.('[data-related-row]')?.dataset.relatedName ?? input.value;
      return chip;
    }),
  );
}

/** Keeps the rows of the related projects dialog whose name or path contains the filter text (case-insensitive). */
export function filterRelatedProjects(filter) {
  const root = filter.closest?.('[data-related-projects]');
  if (!root) return;
  const needle = filter.value.trim().toLowerCase();
  let visible = 0;
  for (const row of root.querySelectorAll('[data-related-row]')) {
    const match = row.dataset.relatedText.toLowerCase().includes(needle);
    // An inline display rule, so it never fights the hidden attribute that keeps the own project out of the list.
    row.style.display = match ? '' : 'none';
    if (match && !row.hidden) visible += 1;
  }
  const empty = root.querySelector('[data-related-empty]');
  if (empty) empty.hidden = visible > 0;
}

/** Opens the related projects dialog and focuses its filter. */
function openRelatedDialog(button) {
  const root = button.closest('[data-related-projects]');
  const modal = root?.querySelector('[data-modal]');
  if (!modal) return;
  modal.style.display = 'flex';
  root.querySelector('[data-related-filter]')?.focus();
}

/** The identity of a chosen file: the same picture picked twice is kept once. */
function fileKey(file) {
  return `${file.name}:${file.size}:${file.lastModified}`;
}

/** Returns the files already chosen followed by the new ones that are not among them. */
export function mergeFiles(chosen, incoming) {
  const seen = new Set(chosen.map(fileKey));
  const merged = [...chosen];
  for (const file of incoming) {
    if (seen.has(fileKey(file))) continue;
    seen.add(fileKey(file));
    merged.push(file);
  }
  return merged;
}

/** Returns the files without the one at index; an index outside the list leaves it as it is. */
export function withoutFile(files, index) {
  return files.filter((_, i) => i !== index);
}

/** Fills the {name} placeholder of a translated label; the name is inserted as it is, whatever characters it holds. */
export function imageLabel(template, name) {
  return (template ?? '').replace('{name}', () => name);
}

// The browser replaces the files of an input on every pick, so the picker keeps its own list and writes it back.
const chosenImages = new WeakMap();
// The object URLs of the previews on show, released when the previews are redrawn or cleared.
const previewUrls = new WeakMap();

/** Releases the object URLs of the previews of the input. */
function releasePreviews(input) {
  for (const url of previewUrls.get(input) ?? []) URL.revokeObjectURL(url);
  previewUrls.delete(input);
}

/** Sets the files of the input to the list and shows them as previews, each with a button that removes it. */
function showImages(input, files) {
  chosenImages.set(input, files);
  const transfer = new DataTransfer();
  for (const file of files) transfer.items.add(file);
  input.files = transfer.files;
  const previews = input.closest('[data-image-picker]')?.querySelector('[data-image-previews]');
  if (!previews) return;
  releasePreviews(input);
  const urls = [];
  previewUrls.set(input, urls);
  previews.replaceChildren(
    ...files.map((file, index) => {
      const item = document.createElement('div');
      item.className = 'relative';
      const image = document.createElement('img');
      const url = URL.createObjectURL(file);
      urls.push(url);
      image.src = url;
      image.alt = file.name;
      image.className = 'h-16 w-16 rounded object-cover';
      const remove = document.createElement('button');
      remove.type = 'button';
      remove.className = 'composer-ref-remove absolute -right-1 -top-1';
      remove.dataset.imageRemove = String(index);
      remove.setAttribute('aria-label', imageLabel(previews.dataset.removeLabel, file.name));
      remove.textContent = '×';
      item.append(image, remove);
      return item;
    }),
  );
}

/** Forgets the chosen images of the input, as a form reset empties it behind the picker's back. */
function resetImages(input) {
  showImages(input, []);
}

/** Adds files to the ones the picker of the input already holds. */
function addImages(input, files) {
  showImages(input, mergeFiles(chosenImages.get(input) ?? [], files));
}

/** Adds the pasted image files to the input of the picker that belongs to the form of the textarea. */
function takePastedImages(textarea, files) {
  const input = textarea.closest('form')?.querySelector('[data-image-input]');
  if (!input || files.length === 0) return;
  addImages(input, files);
  input.dispatchEvent(new Event('change', { bubbles: true }));
}

/** Marks or unmarks an image the task already has for removal on save. */
function toggleExistingImage(button) {
  const item = button.closest('[data-existing-image]');
  const checkbox = item?.querySelector('input[name="remove_attachment_ids"]');
  if (!checkbox) return;
  checkbox.checked = !checkbox.checked;
  item.classList.toggle('opacity-40', checkbox.checked);
  button.setAttribute('aria-pressed', String(checkbox.checked));
}

// The documents the listeners are connected to: a second install on the same document does nothing.
const installed = new WeakSet();

/** The runtime whose tasks run only in their terminal until its chat exists: the view mode offers no chat for it. */
const TERMINAL_ONLY_RUNTIME = 'codex';

/** The stored default agent: the runtime select of the global agent bar holds it ('' when none is chosen). */
export function storedDefaultRuntime(doc = globalThis.document) {
  return doc?.querySelector?.('#agent-settings-bar select[hx-post="/agent-settings/runtime"]')?.value ?? '';
}

/**
 * Keeps the view mode of a task form in step with its agent: for a terminal-only runtime the chat choice is hidden and
 * disabled and a chat selection moves to terminal; any other runtime gets the choice back. A select with no form or view
 * mode changes nothing.
 */
export function syncCodexViewMode(runtimeSelect, defaultRuntime = storedDefaultRuntime()) {
  const view = runtimeSelect?.form?.querySelector?.('select[name="view_mode"]');
  const chat = view?.querySelector?.('option[value="chat"]');
  if (!chat) return;
  // A blank selection runs the default agent: the one the global agent bar stores.
  const runtime = runtimeSelect.value || defaultRuntime;
  const terminalOnly = runtime === TERMINAL_ONLY_RUNTIME;
  chat.hidden = terminalOnly;
  chat.disabled = terminalOnly;
  if (terminalOnly && view.value === 'chat') view.value = 'terminal';
}

/** Connects the task forms of the document. The page calls it once through the module bottom; a repeat does nothing. */
export function installTaskForm(doc) {
  if (installed.has(doc)) return;
  installed.add(doc);
  installTaskFormProjects(doc);
  // The create dialog and the edit page arrive through htmx, so their related projects list is synced when it loads.
  doc.addEventListener('htmx:load', (event) => {
    if (!(event.target instanceof Element)) return;
    for (const select of event.target.querySelectorAll('select[name="workspace_id"]')) syncOwnProject(select);
    for (const select of event.target.querySelectorAll('select[name="agent_runtime"]')) syncCodexViewMode(select);
    for (const root of event.target.querySelectorAll('[data-related-projects]')) syncRelatedSummary(root);
  });

  doc.addEventListener('click', (event) => {
    const button = event.target?.closest?.('[data-related-open]');
    if (button) openRelatedDialog(button);
    const existing = event.target?.closest?.('[data-existing-image-toggle]');
    if (existing) toggleExistingImage(existing);
    const remove = event.target?.closest?.('[data-image-remove]');
    const input = remove?.closest('[data-image-picker]')?.querySelector('[data-image-input]');
    if (input) showImages(input, withoutFile(chosenImages.get(input) ?? [], Number(remove.dataset.imageRemove)));
  });

  doc.addEventListener('change', (event) => {
    if (event.target?.matches?.('select[name="agent_runtime"]')) syncCodexViewMode(event.target);
  });

  doc.addEventListener('input', (event) => {
    if (event.target?.matches?.('[data-related-filter]')) filterRelatedProjects(event.target);
  });

  // Enter in the filter must not submit the form behind the dialog.
  doc.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && event.target?.matches?.('[data-related-filter]')) event.preventDefault();
  });

  doc.addEventListener('change', (event) => {
    const target = event.target;
    if (target instanceof HTMLSelectElement && target.name === 'workspace_id') {
      syncOwnProject(target);
      for (const root of target.closest('form')?.querySelectorAll?.('[data-related-projects]') ?? []) syncRelatedSummary(root);
    }
    if (!(target instanceof HTMLInputElement)) return;
    if (target.name === 'related_project_id') syncRelatedSummary(target.closest?.('[data-related-projects]'));
    if (target.matches('[data-toggle-target]')) toggleBlock(target);
    if (target.matches('[data-image-input]') && target.closest('[data-image-picker]')) addImages(target, Array.from(target.files));
  });

  // A reset empties the file input without a change event, so the picker's own list is emptied with it.
  doc.addEventListener('reset', (event) => {
    for (const input of event.target?.querySelectorAll?.('[data-image-picker] [data-image-input]') ?? []) resetImages(input);
  });

  doc.addEventListener('paste', (event) => {
    const target = event.target;
    if (!(target instanceof HTMLTextAreaElement) || !target.matches('[data-image-paste]')) return;
    const images = Array.from(event.clipboardData?.files ?? []).filter((file) => file.type.startsWith('image/'));
    if (images.length === 0) return;
    event.preventDefault();
    takePastedImages(target, images);
  });
}

installTaskForm(document);

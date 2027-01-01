// Opens the paths of the disk that the agent writes in the chat. The server renders them as
// <a href="#" class="file-link" data-file-path="...">. A click on a file that the file panel of the task can show opens it in
// that panel, at its line (the server names the file and the panel takes the `iwf:open-file` event). Any other path is asked
// to open with the system (relative paths resolve against the worktree of the task named by the closest [data-task-id]).

import { setZoom } from './image_zoom.js';
import { fileOpenDetail, OPEN_FILE_EVENT } from './task_files_panel.js';

export const OPEN_PATH_ERROR_CLASS = 'file-link-error';

// openPathURL is the endpoint that opens a path of the chat of a task.
export function openPathURL(taskId) {
  return `/tasks/${encodeURIComponent(taskId)}/open-path`;
}

// fileLinkURL is the endpoint that names the file panel target of a path of the chat of a task (404 when the panel cannot
// show it).
export function fileLinkURL(taskId, path) {
  return `/tasks/${encodeURIComponent(taskId)}/file-link?path=${encodeURIComponent(path)}`;
}

// hasFilePanel reports whether the page shows the file panel of the task: the only place a file opens in the app.
export function hasFilePanel(taskId, doc = globalThis.document) {
  const panels = doc?.querySelectorAll?.('[data-task-files]') ?? [];
  return [...panels].some((panel) => panel.dataset?.taskId === taskId);
}

// openInPanel opens the path in the file panel of the task, at its line. It returns false, and opens nothing, when the page has
// no panel of the task or the server says the panel cannot show the path. A reply that is not a file target is refused too.
export async function openInPanel(taskId, path, fetchImpl = globalThis.fetch, doc = globalThis.document) {
  if (!hasFilePanel(taskId, doc)) return false;
  const response = await fetchImpl(fileLinkURL(taskId, path), { headers: { Accept: 'application/json' } });
  if (!response.ok) return false;
  const detail = fileOpenDetail({ taskId, ...(await response.json()) });
  if (!detail) return false;
  doc.dispatchEvent(new CustomEvent(OPEN_FILE_EVENT, { detail }));
  return true;
}

// IMAGE_PATH matches the paths of the images that the server can preview, with their optional :line:col.
const IMAGE_PATH = /\.(?:png|jpe?g|gif|webp)(?::\d+(?::\d+)?)?$/i;

// previewImageURL is the endpoint that serves an image of the chat of a task.
export function previewImageURL(taskId, path) {
  return `/tasks/${encodeURIComponent(taskId)}/preview-image?path=${encodeURIComponent(path)}`;
}

// showImage shows the image of the path in the lightbox of the page. It returns false when the page has no lightbox.
export function showImage(taskId, path, doc = globalThis.document) {
  const modal = doc?.querySelector?.('[data-chat-image-modal]');
  const img = modal?.querySelector?.('[data-chat-image]');
  if (!modal || !img) return false;
  img.src = previewImageURL(taskId, path);
  img.alt = path;
  setZoom(img, false);
  modal.style.display = 'flex';
  modal.querySelector('[data-modal-panel]')?.focus?.();
  return true;
}

// openFileLink opens the path of the link: in the file panel when the panel can show it, else with the system. A failure is the
// tooltip of the link, not an alert.
export async function openFileLink(link, fetchImpl = globalThis.fetch, doc = globalThis.document) {
  const taskId = link.closest?.('[data-task-id]')?.dataset?.taskId;
  const path = link.getAttribute?.('data-file-path');
  if (!taskId || !path) return false;
  link.classList.remove(OPEN_PATH_ERROR_CLASS);
  link.removeAttribute('title');
  if (IMAGE_PATH.test(path.trim()) && showImage(taskId, path)) return true;
  if (await tryPanel(taskId, path, fetchImpl, doc)) return true;
  try {
    const response = await fetchImpl(openPathURL(taskId), {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams({ path }).toString(),
    });
    if (response.ok) return true;
    link.setAttribute('title', (await response.text()).trim());
  } catch {
    link.setAttribute('title', path);
  }
  link.classList.add(OPEN_PATH_ERROR_CLASS);
  return false;
}

// tryPanel opens the path in the file panel. A failed request is not an error here: the path then goes to the system opener.
async function tryPanel(taskId, path, fetchImpl, doc) {
  try {
    return await openInPanel(taskId, path, fetchImpl, doc);
  } catch {
    return false;
  }
}

// onClick opens the path of a clicked file link and keeps the browser on the page.
export function onClick(event) {
  const link = event.target?.closest?.('a[data-file-path]');
  if (!link) return;
  event.preventDefault();
  void openFileLink(link);
}

if (typeof document !== 'undefined') document.addEventListener('click', onClick);

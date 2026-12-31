// Keeps the transcript of a task pinned to its last message: after each refresh the body is swapped in, and the
// scroller that holds it follows the bottom while the user stays there. When entering the window/tab, it jumps
// to the bottom by default.
import { followBottom, resetToBottom } from './follow_bottom.js';
import { registerMorphHook } from './morph_hooks.js';

// Tracks whether each scroller is currently visible so we only reset to bottom when entering the window.
const visibleScrollers = new WeakSet();

export function isElementVisible(el) {
  if (!el) return false;
  if (typeof el.isConnected === 'boolean' && !el.isConnected) return false;
  const pane = el.closest?.('[data-dock-pane]');
  if (pane?.classList?.contains?.('hidden')) return false;
  if (typeof el.offsetWidth === 'number' && typeof el.offsetHeight === 'number') {
    if (el.offsetWidth === 0 && el.offsetHeight === 0) return false;
  }
  return true;
}

export function checkVisibility(scroller) {
  if (!scroller?.id) return;
  const nowVisible = isElementVisible(scroller);
  const wasVisible = visibleScrollers.has(scroller);
  if (nowVisible && !wasVisible) {
    visibleScrollers.add(scroller);
    resetToBottom(scroller.id);
  } else if (!nowVisible && wasVisible) {
    visibleScrollers.delete(scroller);
  }
}

const observedScrollers = new WeakSet();
const visibilityObserver = typeof IntersectionObserver !== 'undefined'
  ? new IntersectionObserver((entries) => {
      for (const entry of entries) {
        checkVisibility(entry.target);
      }
    })
  : null;

function watchVisibility(scroller) {
  if (!scroller || !visibilityObserver || observedScrollers.has(scroller)) return;
  observedScrollers.add(scroller);
  visibilityObserver.observe(scroller);
}

// keepDetailsOpen is the idiomorph hook that stops a refresh from closing (or opening) a <details> of the transcript or of a subagent log (data-keep-details):
// the open state is the reader's, and the refreshed HTML never carries it.
export function keepDetailsOpen(name, node) {
  if (name === 'open' && node?.tagName === 'DETAILS' && node.closest?.('[data-follow-bottom], [data-keep-details]')) return false;
  return undefined;
}

registerMorphHook(keepDetailsOpen);

// keepTypedAnswer is the idiomorph hook that leaves the fields of an agent dialog as the reader has them: the server
// renders them blank (or with the prefill), so a refresh would otherwise erase what is being typed, focused or not.
const typed = new WeakMap();
const dialogOf = (node) => node?.closest?.('[data-dialog] form')?.getAttribute('hx-post');
export const rememberTypedAnswer = ({ target }) => { if (dialogOf(target)) typed.set(target, dialogOf(target)); };

export function keepTypedAnswer(name, node) {
  if (name === 'value' && typed.has(node) && typed.get(node) === dialogOf(node)) return false;
  return undefined;
}

registerMorphHook(keepTypedAnswer);
globalThis.document?.addEventListener?.('input', rememberTypedAnswer, true);

// Ids of the items each transcript body has shown. A body without an entry has just been mounted (opening a task or
// switching tab): its history is recorded without animation. Later refreshes mark only the items not seen before.
const seenItems = new WeakMap();

// Bubbles whose entrance animation is still running. A morph rewrites the class attribute from the server markup,
// which does not carry msg-enter; keepBubbleEnter puts it back so a refresh cannot cut the animation short.
const entering = new WeakSet();

export function keepBubbleEnter(name, node) {
  if (name === 'class' && entering.has(node)) {
    // The morph sets the attribute after this hook: restore the class right after, before the next style recalculation.
    queueMicrotask(() => node.classList?.add('msg-enter'));
  }
  return undefined;
}

registerMorphHook(keepBubbleEnter);

function enter(msg) {
  msg.classList?.add('msg-enter');
  entering.add(msg);
  // The class goes away with the animation: left on, it would replay bubble-in whenever the pane is shown again. A
  // cancelled animation (the pane is hidden mid-entrance) ends the same way as a finished one. A child's event bubbles
  // up here, so only the bubble's own counts.
  const leave = (event) => {
    if (event?.target && event.target !== msg) return;
    entering.delete(msg);
    msg.classList?.remove?.('msg-enter');
  };
  msg.addEventListener?.('animationend', leave);
  msg.addEventListener?.('animationcancel', leave);
}

export function markNewBubbles(body) {
  const items = body?.querySelectorAll?.(':scope > [id]') ?? [];
  const seen = seenItems.get(body);
  const current = new Set();
  for (const item of items) {
    if (!item.id) continue;
    current.add(item.id);
    if (seen && !seen.has(item.id)) {
      for (const msg of item.querySelectorAll?.('.msg') ?? []) enter(msg);
    }
  }
  seenItems.set(body, current);
}

// timeLabel is the text of the date of a message: the day and the hour, plus the year when it is not this one.
export function timeLabel(date, now, lang) {
  const hour = date.toLocaleTimeString(lang, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
  const options = { day: 'numeric', month: 'short' };
  if (date.getFullYear() !== now.getFullYear()) options.year = 'numeric';
  return `${date.toLocaleDateString(lang, options)} · ${hour}`;
}

// localizeTimes writes the dates under root in the reader's time zone; the server renders them in its own.
export function localizeTimes(root) {
  const lang = globalThis.document?.documentElement?.lang || undefined;
  const now = new Date();
  for (const time of root?.querySelectorAll?.('time.posit') ?? []) {
    const date = new Date(time.dateTime);
    if (Number.isNaN(date.getTime())) continue;
    time.textContent = timeLabel(date, now, lang);
    time.title = date.toLocaleString(lang);
  }
}

// pin follows the bottom of every transcript under root.
export function pin(root) {
  if (!root) return;
  const bodies = [];
  if (root.matches?.('[data-follow-bottom]')) bodies.push(root);
  bodies.push(...(root.querySelectorAll?.('[data-follow-bottom]') ?? []));
  for (const body of bodies) {
    const scroller = body.parentElement;
    if (!scroller?.id) continue;
    watchVisibility(scroller);
    if (scroller.dataset.pinned) {
      // Swapping in new content (e.g. SSE message update): follow bottom only if user hasn't scrolled away
      followBottom(scroller.id, true);
    } else {
      // First time scroller is seen: mark pinned and go to bottom
      scroller.dataset.pinned = 'true';
      checkVisibility(scroller);
    }
  }
}

// When dock settles or panes change, check active panes to enter the window at bottom
export function onDockPanes(root = document) {
  if (!root || typeof root.querySelectorAll !== 'function') return;
  const scrollers = root.querySelectorAll?.('[data-dock-pane]:not(.hidden) [data-follow-bottom]') ?? [];
  for (const body of scrollers) {
    const scroller = body.parentElement;
    if (scroller?.id) checkVisibility(scroller);
  }
}

if (typeof document !== 'undefined') {
  // Marked right after the swap, before the browser paints, so a new bubble never shows once without its animation.
  document.body?.addEventListener?.('htmx:afterSwap', (event) => {
    const target = event.target;
    localizeTimes(target);
    if (target?.matches?.('[data-follow-bottom]')) markNewBubbles(target);
    // A container swapped in whole (task or tab switch) mounts its transcripts: record their history silently.
    for (const body of target?.querySelectorAll?.('[data-follow-bottom]') ?? []) markNewBubbles(body);
  });
  document.body?.addEventListener?.('htmx:afterSettle', (event) => {
    const target = event.target;
    if (target?.id === 'dock') {
      onDockPanes(target);
    }
    pin(target);
  });
  const start = () => {
    localizeTimes(document);
    for (const body of document.querySelectorAll('[data-follow-bottom]')) markNewBubbles(body);
    pin(document);
    onDockPanes(document);
  };
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', start);
  } else {
    start();
  }
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') onDockPanes(document);
  });
}

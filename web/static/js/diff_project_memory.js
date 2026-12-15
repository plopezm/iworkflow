// Each project of a multi-project diff remembers where you were. Clicking a project tab swaps the whole diff region,
// which would carry the scroll of the project you leave over to the one you open and reset every folded card. So the
// scroll position and the open or folded cards of the project being left are kept in memory (per task, per project),
// and put back when the diff of that project comes back. A project not visited yet starts at the top.

// ----- pure logic (unit tested) -----------------------------------------------------------------

export function createMemory() {
  const states = new Map();
  return {
    save(key, state) {
      states.set(key, { scroll: state.scroll, cards: { ...state.cards } });
    },
    recall(key) {
      const state = states.get(key);
      return state ? { scroll: state.scroll, cards: { ...state.cards } } : null;
    },
  };
}

// ----- browser wiring -----------------------------------------------------------------------------

function scrollerOf(region) {
  for (let node = region.parentElement; node; node = node.parentElement) {
    const overflow = getComputedStyle(node).overflowY;
    if ((overflow === 'auto' || overflow === 'scroll') && node.scrollHeight > node.clientHeight) return node;
  }
  for (let node = region.parentElement; node; node = node.parentElement) {
    if (/auto|scroll/.test(getComputedStyle(node).overflowY)) return node;
  }
  return null;
}

function activeKey(region) {
  const active = region.querySelector('.diff-projects a[aria-current]');
  return active ? `${region.id}|${active.getAttribute('href')}` : null;
}

function capture(region) {
  const cards = {};
  for (const card of region.querySelectorAll('details.diff-card')) cards[card.id] = card.open;
  return { scroll: scrollerOf(region)?.scrollTop ?? 0, cards };
}

function apply(region, state) {
  for (const card of region.querySelectorAll('details.diff-card')) {
    if (state && card.id in state.cards) card.open = state.cards[card.id];
  }
  const scroller = scrollerOf(region);
  if (scroller) scroller.scrollTop = state ? state.scroll : 0;
}

function init() {
  const memory = createMemory();
  let pending = null;
  document.addEventListener(
    'click',
    (event) => {
      const tab = event.target?.closest?.('.diff-projects a');
      const region = tab?.closest('[id]:not(.diff-projects)');
      if (!tab || !region || tab.hasAttribute('aria-current')) return;
      const leaving = activeKey(region);
      if (leaving) memory.save(leaving, capture(region));
      pending = { regionId: region.id, key: `${region.id}|${tab.getAttribute('href')}` };
    },
    true,
  );
  document.body.addEventListener('htmx:afterSettle', () => {
    if (!pending) return;
    const region = document.getElementById(pending.regionId);
    const { key } = pending;
    if (!region || activeKey(region) !== key) return;
    pending = null;
    apply(region, memory.recall(key));
  });
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
}

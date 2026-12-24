// requestFrom sends an htmx request that starts at source. Without a source, htmx.ajax starts at document.body, and
// every such request shares the body's one request slot: while one is in flight the next waits, and the slot keeps only
// the LAST waiting request, so the others are dropped without a trace (a board pane skipped by a language change was
// the symptom). Each pane or dock request names its own element, so it has a slot of its own.
export function requestFrom(source, verb, path, options = {}) {
  return htmx.ajax(verb, path, { ...options, source });
}

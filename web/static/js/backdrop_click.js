// Tells a real click on a dialog backdrop apart from a drag that merely ended there. A browser fires "click" on the
// common ancestor of the mousedown and mouseup targets, so selecting text inside a dialog and releasing the mouse
// outside it looks like a click on the backdrop. A backdrop click only counts when the press started on it too.

let pressTarget = null;

export function rememberPress(event) {
  pressTarget = event.target;
}

export function isBackdropClick(event, backdrop) {
  return event.target === backdrop && pressTarget === backdrop;
}

export function resetPress() {
  pressTarget = null;
}

if (typeof document !== 'undefined') {
  document.addEventListener('mousedown', rememberPress, true);
}

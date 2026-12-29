// The sign-in slots of the agent card (Configuración > Terminal) keep their state through the morph refreshes of the card
// (AGENTS.md 3.5). A slot is filled by its own requests; the card the server re-renders carries an empty slot, and morphing
// that over a filled slot would blank it until a reload. So the hook keeps the filled body and asks the slot for its state
// again. SubscriptionSessionSlot (subscription_session.templ) names the event in its hx-trigger.
import { registerMorphNodeHook } from './morph_hooks.js';

// SESSION_REFRESH_EVENT asks a slot for its state again. It must match subscriptionRefreshEvent in subscription_session.go.
export const SESSION_REFRESH_EVENT = 'iwf-session-refresh';

// keepsSessionBody is the node hook. It vetoes (false) only the empty re-render of a sign-in slot: the body and the
// attributes stay as they are, and the slot is asked for a fresh state, unless a request of the slot is in flight (a refresh
// would abort it, and its answer fills the slot anyway). Any other node morphs as usual.
export function keepsSessionBody(oldNode, newNode, trigger = sendRefresh) {
  if (!oldNode?.matches?.('[data-agent-session-slot]')) return undefined;
  if (newNode?.hasChildNodes?.()) return undefined;
  const busy = oldNode.classList?.contains('htmx-request') || Boolean(oldNode.querySelector?.('.htmx-request'));
  if (!busy) trigger(oldNode, SESSION_REFRESH_EVENT);
  return false;
}

// sendRefresh dispatches the refresh event on the slot, where htmx listens for it.
function sendRefresh(el, name) {
  globalThis.htmx?.trigger?.(el, name);
}

registerMorphNodeHook(keepsSessionBody);

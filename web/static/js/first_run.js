// The first-run dialogs are asked one after another. The mode prompt is answered with an empty body that removes it, and the
// dialog of the managed search waits for that answer. htmx sends no event for it, so this module sends one on the body when
// the server has stored the answer to the mode prompt. Each waiting slot listens for iw:first-run-answered on the body.

export const FIRST_RUN_ANSWERED_EVENT = 'iw:first-run-answered';

// The path the preferences module answers the mode prompt on (preferences/infrastructure/adapters/inbound).
export const MODE_PROMPT_PATH = '/preferences/agent-mode/prompt';

// modePromptAnswered reports whether an htmx request event is a successful answer to the mode prompt.
export function modePromptAnswered(detail) {
  const config = detail?.requestConfig;
  return Boolean(detail?.successful)
    && String(config?.verb ?? '').toLowerCase() === 'post'
    && config?.path === MODE_PROMPT_PATH;
}

// wire announces the answer to the mode prompt on the body, once per answer.
export function wire(body) {
  body.addEventListener('htmx:afterRequest', (event) => {
    if (modePromptAnswered(event.detail)) {
      body.dispatchEvent(new CustomEvent(FIRST_RUN_ANSWERED_EVENT, { bubbles: true }));
    }
  });
}

if (typeof document !== 'undefined' && document.body) {
  wire(document.body);
}

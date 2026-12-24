// Run with: node --test web/static/js/
// The answer is shown as rendered Markdown, but copying it takes the source the agent wrote.
import test from 'node:test';
import assert from 'node:assert/strict';
import { handleBtwClick } from './btw.js';

test('copy takes the Markdown source of the last answer, not its rendered text', (t) => {
  const copied = [];
  t.mock.getter(globalThis, 'navigator', () => ({ clipboard: { writeText: async (text) => copied.push(text) } }));
  const region = {
    querySelectorAll: () => [
      { textContent: 'first', dataset: { btwSource: 'first' } },
      { textContent: 'bold', dataset: { btwSource: '**bold**' } },
    ],
  };
  const target = { closest: (selector) => ({ '[data-btw-copy]': target, '[data-btw-region]': region })[selector] ?? null };

  handleBtwClick({ target });

  assert.deepEqual(copied, ['**bold**']);
});

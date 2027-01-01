// end2end/go/_code_editor_helpers.cjs
// Helpers of the CodeMirror file editor (web/static/js/code.js) for the Go e2e suite. The <textarea name="content"> of
// an editor is hidden: it holds the text the form sends and follows the editor, so reading it (inputValue, waitForValue)
// still works. People type in the editor's .cm-content, and that is what the tests type into.

// Types text into the editor inside scope (a page or a locator): the whole text is replaced, as fill() did on the
// textarea. The editor must be visible.
async function typeInEditor(scope, text) {
  // A Page has no page(); a Locator does.
  const page = typeof scope.page === 'function' ? scope.page() : scope;
  const content = scope.locator('[data-code-mount] .cm-content').first();
  await content.waitFor({ state: 'visible', timeout: 12000 });
  await content.click();
  await page.keyboard.press('Control+A');
  await page.keyboard.insertText(text);
}

// The textarea that holds the text of the visible editor inside scope (hidden, synced with the editor).
function editorField(scope) {
  return scope.locator('textarea[data-code-editor]').first();
}

module.exports = { typeInEditor, editorField };

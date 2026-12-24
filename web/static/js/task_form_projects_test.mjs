// Run with: node --test web/static/js/
// The project picker of the create page, driven through a small DOM stand-in: elements with attributes (dataset reads and
// writes the data-* attributes), a class list, children, and the selectors the script uses (compound selectors with
// attributes and descendant combinators). The picker listeners are installed on a fake document that records them.
import test from 'node:test';
import assert from 'node:assert/strict';

// task_form.js installs its own listeners when it is imported, so the document stand-in is set first (as task_form_test.mjs does).
globalThis.document = { addEventListener() {}, querySelectorAll: () => [] };

const kebab = (key) => key.replace(/[A-Z]/g, (letter) => `-${letter.toLowerCase()}`);

class FakeElement {
  constructor(tag, ownerDocument) {
    this.localName = tag;
    this.ownerDocument = ownerDocument;
    this.attributes = {};
    this.kids = [];
    this.parent = null;
    this.hidden = false;
    this.style = { display: '' };
    this.checked = false;
    this.value = '';
    this.textContent = '';
  }

  get name() {
    return this.attributes.name ?? '';
  }

  get className() {
    return this.attributes.class ?? '';
  }

  set className(value) {
    this.attributes.class = value;
  }

  get dataset() {
    return new Proxy(
      {},
      {
        get: (_, key) => (typeof key === 'string' ? this.attributes[`data-${kebab(key)}`] : undefined),
        set: (_, key, value) => {
          this.attributes[`data-${kebab(key)}`] = String(value);
          return true;
        },
        deleteProperty: (_, key) => {
          delete this.attributes[`data-${kebab(key)}`];
          return true;
        },
      },
    );
  }

  getAttribute(name) {
    return this.attributes[name] ?? null;
  }

  setAttribute(name, value) {
    this.attributes[name] = String(value);
  }

  get classList() {
    const el = this;
    const classes = () => el.className.split(/\s+/).filter(Boolean);
    const write = (list) => {
      el.className = list.join(' ');
    };
    return {
      contains: (name) => classes().includes(name),
      add: (name) => write([...new Set([...classes(), name])]),
      remove: (name) => write(classes().filter((item) => item !== name)),
      toggle(name, force) {
        const on = force ?? !classes().includes(name);
        if (on) this.add(name);
        else this.remove(name);
        return on;
      },
    };
  }

  get children() {
    return [...this.kids];
  }

  // Attached when its topmost ancestor is a form the test has put in a document (pickerForm does), as htmx keeps a swapped-in
  // element attached and a detached one (swapped out with its ancestors) is a root of its own.
  get isConnected() {
    let el = this;
    while (el.parent) el = el.parent;
    return el.inDocument === true;
  }

  append(...nodes) {
    for (const node of nodes) {
      node.remove();
      node.parent = this;
      this.kids.push(node);
    }
  }

  replaceChildren(...nodes) {
    for (const kid of this.kids) kid.parent = null;
    this.kids = [];
    this.append(...nodes);
  }

  remove() {
    if (!this.parent) return;
    this.parent.kids = this.parent.kids.filter((kid) => kid !== this);
    this.parent = null;
  }

  matches(selector) {
    return matchesSelector(this, selector);
  }

  closest(selector) {
    for (let el = this; el; el = el.parent) {
      if (el.matches(selector)) return el;
    }
    return null;
  }

  querySelectorAll(selector) {
    const found = [];
    const walk = (el) => {
      for (const kid of el.kids) {
        if (kid.matches(selector)) found.push(kid);
        walk(kid);
      }
    };
    walk(this);
    return found;
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] ?? null;
  }
}

class FakeInput extends FakeElement {}
class FakeSelect extends FakeElement {}
Object.assign(globalThis, { Element: FakeElement, HTMLInputElement: FakeInput, HTMLSelectElement: FakeSelect });

// A selector is a list of compounds joined by descendant combinators: tag, then [attr] / [attr="v"] / [attr^="v"] tests.
function parseCompound(text) {
  const tag = /^[a-z]*/i.exec(text)[0].toLowerCase();
  const attrs = [...text.matchAll(/\[([\w-]+)(?:(\^?)="([^"]*)")?\]/g)].map(([, name, op = '', value]) => ({ name, op, value }));
  return { tag, attrs };
}

function matchesCompound(el, { tag, attrs }) {
  if (tag && el.localName !== tag) return false;
  return attrs.every(({ name, op, value }) => {
    const actual = el.attributes[name];
    if (actual === undefined) return false;
    if (op === '^') return actual.startsWith(value);
    return value === undefined || actual === value;
  });
}

function matchesSelector(el, selector) {
  const parts = selector.trim().split(/\s+/).map(parseCompound);
  if (!matchesCompound(el, parts.at(-1))) return false;
  let next = parts.length - 2;
  for (let anc = el.parent; anc && next >= 0; anc = anc.parent) {
    if (matchesCompound(anc, parts[next])) next -= 1;
  }
  return next < 0;
}

// A document that records its listeners, dispatches events to them and creates the stand-in elements.
function fakeDocument() {
  const listeners = {};
  const doc = {
    addEventListener(type, listener) {
      (listeners[type] ??= []).push(listener);
    },
    dispatch(type, event) {
      for (const listener of listeners[type] ?? []) listener(event);
    },
    listenerCount: (type) => (listeners[type] ?? []).length,
    createElement(tag) {
      if (tag === 'input') return new FakeInput(tag, doc);
      if (tag === 'select') return new FakeSelect(tag, doc);
      return new FakeElement(tag, doc);
    },
  };
  return doc;
}

// htmx stand-in: a request marks its target as in flight, as htmx does, and is recorded so the tests can count them.
const requests = [];
globalThis.htmx = {
  ajax(verb, path, context) {
    requests.push({ verb, path, target: context.target });
    context.target.classList.add('htmx-request');
  },
};

const { installTaskFormProjects, syncPicker, setRowMode, modeOfRow, paintRow, clearRow, isStaleBranchAnswer, isStaleBaseAnswer, retargetBranchRequest } = await import('./task_form_projects.js');
const { syncOwnProject } = await import('./task_form.js');

// A fresh document with the picker listeners installed, and no requests recorded.
function setup() {
  const doc = fakeDocument();
  installTaskFormProjects(doc);
  requests.length = 0;
  return doc;
}

const LABELS = { readLabel: 'Read only', editLabel: 'Edit', removeText: 'Remove', removeLabel: 'Remove {name}' };

// One mode box of a row of the dialog: read is the related_project_id box, edit the project_id box.
function makeBox(doc, mode, id, checked) {
  const input = doc.createElement('input');
  input.setAttribute('type', 'checkbox');
  input.setAttribute('name', mode === 'read' ? 'related_project_id' : 'project_id');
  input.setAttribute('value', id);
  input.dataset.workspaceId = id;
  input.dataset.projectMode = mode;
  input.checked = checked;
  return input;
}

// One workspace row of the dialog: its name, its path and its two mode boxes, each inside its segment label.
function makeRow(doc, { id, name, mode = '' }) {
  const row = doc.createElement('div');
  row.dataset.relatedRow = '';
  row.dataset.workspaceId = id;
  row.dataset.relatedName = name;
  row.dataset.relatedText = `${name} /repos/${id}`;
  row.dataset.branchSrc = `/board/tasks/branches/${id}`;
  for (const boxMode of ['read', 'edit']) {
    const label = doc.createElement('label');
    label.append(makeBox(doc, boxMode, id, mode === boxMode));
    row.append(label);
  }
  return row;
}

// The create form: the picker (count, chosen rows, dialog rows) inside a refresh container with the primary card, and
// an agent block that an unrelated request can settle.
function pickerForm(doc, workspaces, labels = LABELS) {
  const form = doc.createElement('form');
  form.inDocument = true;
  const root = doc.createElement('div');
  root.dataset.relatedProjects = '';
  root.dataset.projectPicker = '';
  for (const [key, value] of Object.entries(labels)) root.dataset[key] = value;
  const count = doc.createElement('span');
  count.dataset.relatedCount = '';
  const list = doc.createElement('ul');
  list.dataset.chosenProjects = '';
  const dialog = doc.createElement('div');
  dialog.dataset.relatedList = '';
  dialog.append(...workspaces.map((workspace) => makeRow(doc, workspace)));
  root.append(count, list, dialog);
  const section = doc.createElement('section');
  section.dataset.primaryProject = '';
  const fields = doc.createElement('div');
  fields.dataset.createFields = '';
  fields.append(section, root);
  const agent = doc.createElement('div');
  agent.dataset.agentOptions = '';
  form.append(agent, fields);
  return { form, root, count, list, fields, section, agent };
}

// The lazy base branch slot of the primary card, waiting for its load as a morph leaves it.
function primarySlot(doc, section, src) {
  const slot = doc.createElement('div');
  slot.setAttribute('aria-busy', 'true');
  slot.setAttribute('hx-get', src);
  section.append(slot);
  return slot;
}

const boxOf = (root, id, mode) => root.querySelector(`input[data-workspace-id="${id}"][data-project-mode="${mode}"]`);
const modeBox = (row, mode) => row.querySelector(`input[data-project-mode="${mode}"]`);
const tick = (doc, input, checked) => {
  input.checked = checked;
  doc.dispatch('change', { target: input });
};
const settle = (doc, target) => doc.dispatch('htmx:afterSettle', { target, detail: {} });
// A settle with the requesting element given apart from the target, as htmx reports both on its events.
const settleFrom = (doc, { target, elt = target }) => doc.dispatch('htmx:afterSettle', { target, detail: { elt, target } });
const change = (doc, target) => doc.dispatch('change', { target });
// A request that answered with an error: htmx takes its in-flight mark off and reports the failure.
function fail(doc, slot) {
  slot.classList.remove('htmx-request');
  doc.dispatch('htmx:afterRequest', { target: slot, detail: { elt: slot, target: slot, successful: false } });
}

const chosen = (list) => list.children.map((li) => ({ id: li.dataset.workspaceId, mode: li.dataset.mode }));
const byChoice = (a, b) => `${a.id}:${a.mode}`.localeCompare(`${b.id}:${b.mode}`);
// The choices the form would submit: its checked boxes of the two lists.
const submitted = (form) =>
  form
    .querySelectorAll('input[type="checkbox"]')
    .filter((input) => input.checked)
    .map((input) => ({ id: input.dataset.workspaceId, mode: input.dataset.projectMode }))
    .sort(byChoice);

// The rows, the count and the submitted boxes of a picker agree: every submitted box has its row, with its mode.
function assertAgree(form) {
  const root = form.querySelector('[data-project-picker]');
  const list = root.querySelector('[data-chosen-projects]');
  const choices = submitted(form);
  assert.deepEqual(chosen(list).sort(byChoice), choices, 'the chosen rows match the submitted boxes');
  const expected = choices.length > 0 ? `(${choices.length})` : '';
  assert.equal(root.querySelector('[data-related-count]').textContent, expected, 'the count matches the submitted boxes');
}

test('modeOfRow reads the ticked box of a row, and a row with no box ticked has no mode', () => {
  const doc = fakeDocument();
  const row = makeRow(doc, { id: 'a', name: 'Api' });
  assert.equal(modeOfRow(row), '');

  modeBox(row, 'read').checked = true;
  assert.equal(modeOfRow(row), 'read');
  modeBox(row, 'read').checked = false;
  modeBox(row, 'edit').checked = true;
  assert.equal(modeOfRow(row), 'edit');
});

test('setRowMode gives a row one mode, unticks the other and paints the segment of the selected mode', () => {
  const doc = fakeDocument();
  const row = makeRow(doc, { id: 'a', name: 'Api' });
  const readSegment = () => modeBox(row, 'read').closest('label');
  const editSegment = () => modeBox(row, 'edit').closest('label');

  setRowMode(row, 'edit');
  assert.equal(modeBox(row, 'edit').checked, true);
  assert.equal(modeBox(row, 'read').checked, false, 'read and edit are exclusive');
  assert.equal(editSegment().classList.contains('segment-selected'), true);
  assert.equal(readSegment().classList.contains('segment-selected'), false);

  setRowMode(row, 'read');
  assert.equal(modeOfRow(row), 'read');
  assert.equal(readSegment().classList.contains('segment-selected'), true);
  assert.equal(editSegment().classList.contains('segment-selected'), false);

  setRowMode(row, '');
  assert.equal(modeOfRow(row), '');
  assert.equal(readSegment().classList.contains('segment-selected'), false);
  assert.equal(editSegment().classList.contains('segment-selected'), false);
});

test('paintRow follows the boxes, and a box outside a segment label is left alone', () => {
  const doc = fakeDocument();
  const row = makeRow(doc, { id: 'a', name: 'Api', mode: 'read' });
  const bare = doc.createElement('input');
  bare.dataset.projectMode = 'edit';
  bare.checked = true;
  row.append(bare);

  assert.doesNotThrow(() => paintRow(row));
  assert.equal(modeBox(row, 'read').closest('label').classList.contains('segment-selected'), true);
});

test('clearRow unticks both modes of a row and paints it as unselected', () => {
  const doc = fakeDocument();
  const row = makeRow(doc, { id: 'a', name: 'Api', mode: 'edit' });
  paintRow(row);

  clearRow(row);

  assert.equal(modeBox(row, 'edit').checked, false);
  assert.equal(modeBox(row, 'read').checked, false);
  assert.equal(modeBox(row, 'edit').closest('label').classList.contains('segment-selected'), false);
});

test('clicking the active mode again unmarks the workspace, and the change event does it', () => {
  const doc = setup();
  const { root, list, count } = pickerForm(doc, [{ id: 'a', name: 'Api' }]);
  const read = boxOf(root, 'a', 'read');

  tick(doc, read, true);
  assert.equal(modeOfRow(read.closest('[data-related-row]')), 'read');
  assert.deepEqual(chosen(list), [{ id: 'a', mode: 'read' }]);

  tick(doc, read, false);
  assert.equal(modeOfRow(read.closest('[data-related-row]')), '');
  assert.deepEqual(chosen(list), []);
  assert.equal(count.textContent, '');
});

test('read and edit stay exclusive for a workspace: ticking the other mode moves it, in both directions', () => {
  const doc = setup();
  const { root, list, count } = pickerForm(doc, [{ id: 'a', name: 'Api' }]);

  tick(doc, boxOf(root, 'a', 'read'), true);
  tick(doc, boxOf(root, 'a', 'edit'), true);
  assert.equal(boxOf(root, 'a', 'read').checked, false, 'edit unticks read');
  assert.deepEqual(chosen(list), [{ id: 'a', mode: 'edit' }]);
  assert.equal(count.textContent, '(1)');

  tick(doc, boxOf(root, 'a', 'read'), true);
  assert.equal(boxOf(root, 'a', 'edit').checked, false, 'read unticks edit');
  assert.deepEqual(chosen(list), [{ id: 'a', mode: 'read' }]);
});

test('a change of a box that is not a picker mode is ignored', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [{ id: 'a', name: 'Api' }]);
  const other = doc.createElement('input');
  other.setAttribute('name', 'other');
  other.checked = true;
  root.append(other);

  assert.doesNotThrow(() => change(doc, other));
  assert.deepEqual(chosen(list), []);
  assert.equal(requests.length, 0);
});

test('syncPicker lists each chosen workspace in one row with its mode and counts them', () => {
  const doc = setup();
  const { root, list, count } = pickerForm(doc, [
    { id: 'a', name: 'Api', mode: 'read' },
    { id: 'b', name: 'Web', mode: 'edit' },
    { id: 'c', name: 'Docs' },
  ]);

  syncPicker(root);

  assert.deepEqual(chosen(list), [
    { id: 'a', mode: 'read' },
    { id: 'b', mode: 'edit' },
  ]);
  assert.equal(count.textContent, '(2)');
  const [readRow, editRow] = list.children;
  assert.equal(readRow.querySelector('[data-project-branch-slot]'), null, 'a read row has no branch slot');
  assert.equal(editRow.querySelector('[data-project-branch-slot]').dataset.projectBranchSrc, '/board/tasks/branches/b');
  assert.ok(editRow.querySelector('[data-project-branch-slot] p.muted'), 'the edit row shows a loading line while its branches load');
  assert.equal(readRow.querySelector('[data-mode-badge]').textContent, 'Read only');
  assert.equal(editRow.querySelector('[data-mode-badge]').textContent, 'Edit');
  assert.deepEqual(requests.map((r) => r.path), ['/board/tasks/branches/b'], 'only the edit row loads its branch');
});

test('syncPicker removes the row of a workspace that is no longer chosen, and the count follows', () => {
  const doc = setup();
  const { root, list, count } = pickerForm(doc, [
    { id: 'a', name: 'Api', mode: 'read' },
    { id: 'b', name: 'Web', mode: 'edit' },
  ]);
  syncPicker(root);

  tick(doc, boxOf(root, 'a', 'read'), false);
  assert.deepEqual(chosen(list), [{ id: 'b', mode: 'edit' }]);
  assert.equal(count.textContent, '(1)');

  tick(doc, boxOf(root, 'b', 'edit'), false);
  assert.deepEqual(chosen(list), []);
  assert.equal(count.textContent, '');
});

test('syncPicker rebuilds the row of a workspace whose mode changed, so its branch slot matches the mode', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [{ id: 'a', name: 'Api', mode: 'read' }]);
  syncPicker(root);
  const before = list.children[0];
  assert.equal(before.querySelector('[data-project-branch-slot]'), null);

  tick(doc, boxOf(root, 'a', 'edit'), true);

  const after = list.children[0];
  assert.notEqual(after, before, 'the row is rebuilt');
  assert.equal(after.dataset.mode, 'edit');
  assert.ok(after.querySelector('[data-project-branch-slot]'), 'the edit row has its branch slot');
  assert.equal(list.children.length, 1);
  assert.deepEqual(requests.map((r) => r.path), ['/board/tasks/branches/a']);
});

test('syncPicker keeps the row of an unchanged workspace as the same element', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [
    { id: 'a', name: 'Api', mode: 'read' },
    { id: 'c', name: 'Docs' },
  ]);
  syncPicker(root);
  const before = list.children[0];

  tick(doc, boxOf(root, 'c', 'read'), true);

  assert.equal(list.children[0], before);
  assert.deepEqual(chosen(list), [
    { id: 'a', mode: 'read' },
    { id: 'c', mode: 'read' },
  ]);
});

test('the mode badge of a chosen row shows the label of its mode', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [{ id: 'a', name: 'Api', mode: 'edit' }]);

  syncPicker(root);

  assert.equal(list.children[0].querySelector('[data-mode-badge]').textContent, 'Edit');
});

test('the mode badge shows an empty text, not undefined, when the label of its mode is missing from the picker', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [{ id: 'a', name: 'Api', mode: 'edit' }], { readLabel: 'Read only' });

  syncPicker(root);

  assert.equal(list.children[0].querySelector('[data-mode-badge]').textContent, '');
});

test('the remove button of a chosen row unticks its workspace in the dialog and drops the row', () => {
  const doc = setup();
  const { root, list, count } = pickerForm(doc, [
    { id: 'a', name: 'Api', mode: 'edit' },
    { id: 'b', name: 'Web', mode: 'read' },
  ]);
  syncPicker(root);
  const button = list.children[0].querySelector('[data-project-remove]');
  assert.equal(button.getAttribute('aria-label'), 'Remove Api', 'the label names the workspace');

  doc.dispatch('click', { target: button });

  assert.equal(boxOf(root, 'a', 'edit').checked, false);
  assert.deepEqual(chosen(list), [{ id: 'b', mode: 'read' }]);
  assert.equal(count.textContent, '(1)');
});

test('syncOwnProject hides the own project, unticks both of its modes and drops its chosen row', () => {
  const doc = setup();
  const { form, root, list, count } = pickerForm(doc, [
    { id: 'app', name: 'App', mode: 'edit' },
    { id: 'api', name: 'Api', mode: 'read' },
  ]);
  const select = doc.createElement('select');
  select.setAttribute('name', 'workspace_id');
  select.value = 'app';
  form.append(select);
  syncPicker(root);
  assert.equal(list.children.length, 2);

  syncOwnProject(select);

  assert.equal(boxOf(root, 'app', 'edit').closest('[data-related-row]').hidden, true, 'the own row is hidden');
  assert.equal(boxOf(root, 'app', 'edit').checked, false);
  assert.equal(boxOf(root, 'app', 'read').checked, false);
  assert.deepEqual(chosen(list), [{ id: 'api', mode: 'read' }]);
  assert.equal(count.textContent, '(1)');
  assert.equal(boxOf(root, 'api', 'read').checked, true, 'the other workspace is kept');
});

test('a refresh that leaves a dialog box checked without its chosen row adds the row and the count', () => {
  const doc = setup();
  const { form, root, list, count, fields } = pickerForm(doc, [
    { id: 'a', name: 'Api' },
    { id: 'b', name: 'Web' },
  ]);
  // The user ticks Api in the dialog; the refresh answers with a list that has no row for it, and the box keeps its check.
  boxOf(root, 'a', 'read').checked = true;

  settle(doc, fields);

  assert.deepEqual(chosen(list), [{ id: 'a', mode: 'read' }]);
  assert.equal(count.textContent, '(1)');
  assert.deepEqual(submitted(form), [{ id: 'a', mode: 'read' }]);
});

test('after a refresh with a stale list the chosen rows, the count and the submitted boxes agree', () => {
  const doc = setup();
  const { form, root, list, count, fields } = pickerForm(doc, [
    { id: 'a', name: 'Api' },
    { id: 'b', name: 'Web' },
  ]);
  tick(doc, boxOf(root, 'b', 'edit'), true);
  // The refresh brings the server's list, which still has Web, while the user has unticked Web and ticked Api as read.
  const stale = doc.createElement('li');
  stale.dataset.chosenRow = '';
  stale.dataset.workspaceId = 'b';
  stale.dataset.mode = 'edit';
  list.replaceChildren(stale);
  count.textContent = '(1)';
  boxOf(root, 'b', 'edit').checked = false;
  boxOf(root, 'a', 'read').checked = true;

  settle(doc, fields);

  assert.deepEqual(chosen(list), [{ id: 'a', mode: 'read' }]);
  assertAgree(form);
});

test('an unrelated settle does not send again a base branch load of the primary that failed', () => {
  const doc = setup();
  const { section, agent, fields } = pickerForm(doc, []);
  const slot = primarySlot(doc, section, '/board/tasks/branches/a');

  settle(doc, agent);
  assert.equal(requests.length, 1, 'the first settle sends the load the morph left pending');
  fail(doc, slot);

  settle(doc, agent);
  settle(doc, agent);
  settle(doc, agent);
  assert.equal(requests.length, 1, 'unrelated settles do not re-send the failed load');

  settle(doc, fields);
  assert.equal(requests.length, 2, 'a refresh of the create fields sends it once more');
  fail(doc, slot);
  settle(doc, agent);
  assert.equal(requests.length, 2);
});

test('a failed branch load removes the loading line, so the spinner does not stay for good', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [{ id: 'a', name: 'Api' }]);
  tick(doc, boxOf(root, 'a', 'edit'), true);
  const slot = list.children[0].querySelector('[data-project-branch-slot]');
  assert.ok(slot.querySelector('p.muted'), 'the loading line is shown while the branches load');

  fail(doc, slot);

  assert.equal(slot.querySelector('p.muted'), null, 'the failed slot no longer shows the spinner');
  assert.equal(slot.dataset.branchFailed, 'true');
});

test('a load mark with no request behind it is sent again once it is stale, not before', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [{ id: 'a', name: 'Api' }]);
  tick(doc, boxOf(root, 'a', 'edit'), true);
  assert.equal(requests.length, 1);
  const slot = list.children[0].querySelector('[data-project-branch-slot]');
  assert.equal(slot.dataset.loading, 'true');

  syncPicker(root);
  assert.equal(requests.length, 1, 'a fresh load mark is respected');

  slot.classList.remove('htmx-request');
  const realNow = Date.now;
  Date.now = () => realNow() + 60000;
  try {
    syncPicker(root);
  } finally {
    Date.now = realNow;
  }
  assert.equal(requests.length, 2, 'a lost request is sent again');
});

test('a failed refresh keeps the select that was already loaded and drops only the spinner', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [{ id: 'a', name: 'Api' }]);
  tick(doc, boxOf(root, 'a', 'edit'), true);
  const slot = list.children[0].querySelector('[data-project-branch-slot]');
  const select = doc.createElement('select');
  select.setAttribute('name', 'project_base_branch_a');
  slot.append(select);

  fail(doc, slot);

  assert.ok(slot.querySelector('select[name="project_base_branch_a"]'), 'the loaded select is kept');
  assert.equal(slot.querySelector('p.muted'), null, 'the spinner is gone');
});

test('a failed branch load of a chosen project is sent again only by a change of that project, not by an unrelated settle or another project', () => {
  const doc = setup();
  const { form, root, list, agent } = pickerForm(doc, [
    { id: 'a', name: 'Api' },
    { id: 'b', name: 'Web' },
  ]);
  tick(doc, boxOf(root, 'a', 'edit'), true);
  assert.equal(requests.length, 1);
  fail(doc, list.children[0].querySelector('[data-project-branch-slot]'));

  settle(doc, agent);
  settle(doc, agent);
  assert.equal(requests.length, 1, 'an unrelated settle leaves the failed load alone');

  tick(doc, boxOf(root, 'b', 'read'), true);
  assert.equal(requests.length, 1, 'a change of another project does not send the failed load of a');

  tick(doc, boxOf(root, 'a', 'edit'), false);
  tick(doc, boxOf(root, 'a', 'edit'), true);
  assert.equal(requests.length, 2, 'removing a and choosing it again sends its load once more');
  assert.equal(requests[1].path, '/board/tasks/branches/a');
  assert.deepEqual(chosen(list).sort(byChoice), [
    { id: 'a', mode: 'edit' },
    { id: 'b', mode: 'read' },
  ]);
  assertAgree(form);
});

test('the remove button of a chosen project sends again only its own failed load, once it is chosen again', () => {
  const doc = setup();
  const { root, list } = pickerForm(doc, [
    { id: 'a', name: 'Api', mode: 'edit' },
    { id: 'b', name: 'Web', mode: 'edit' },
  ]);
  syncPicker(root);
  assert.equal(requests.length, 2);
  for (const slot of root.querySelectorAll('[data-project-branch-slot]')) fail(doc, slot);

  doc.dispatch('click', { target: list.children[0].querySelector('[data-project-remove]') });
  assert.equal(requests.length, 2, 'removing a does not send the failed load of b');
  assert.deepEqual(chosen(list), [{ id: 'b', mode: 'edit' }]);

  tick(doc, boxOf(root, 'a', 'edit'), true);
  assert.equal(requests.length, 3, 'choosing a again sends its load');
  assert.equal(requests[2].path, '/board/tasks/branches/a');

  settle(doc, root);
  assert.equal(requests.length, 3, 'b stays failed until its own change');
});

test('the settle of the primary own base branch load does not send again the failed load of a chosen project', () => {
  const doc = setup();
  const { root, list, section } = pickerForm(doc, [{ id: 'a', name: 'Api', mode: 'edit' }]);
  syncPicker(root);
  fail(doc, list.children[0].querySelector('[data-project-branch-slot]'));
  assert.equal(requests.length, 1);
  const primaryBranch = doc.createElement('select');
  primaryBranch.setAttribute('name', 'base_branch');
  section.append(primaryBranch);

  settle(doc, primaryBranch);

  assert.equal(requests.length, 1, 'the primary own load does not retry the failed load of a');
});

test('a refresh of the create fields does not send again a failed load of a chosen project, a change of the primary workspace does', () => {
  const doc = setup();
  const { root, list, fields, section } = pickerForm(doc, [{ id: 'a', name: 'Api', mode: 'edit' }]);
  syncPicker(root);
  fail(doc, list.children[0].querySelector('[data-project-branch-slot]'));
  assert.equal(requests.length, 1);

  settle(doc, fields);
  assert.equal(requests.length, 1, 'the refresh of the fields leaves the failed load of a alone');

  const workspace = doc.createElement('select');
  workspace.setAttribute('name', 'workspace_id');
  section.append(workspace);
  settleFrom(doc, { target: workspace });
  assert.equal(requests.length, 2, 'the change of the primary workspace sends it again');
  assert.equal(requests[1].path, '/board/tasks/branches/a');
});

test('a change of the primary workspace sends the failed loads again when its select was swapped out of the primary card', () => {
  const doc = setup();
  const { root, list, fields } = pickerForm(doc, [{ id: 'a', name: 'Api', mode: 'edit' }]);
  syncPicker(root);
  fail(doc, list.children[0].querySelector('[data-project-branch-slot]'));
  assert.equal(requests.length, 1);

  // htmx swapped the workspace select out together with its primary card: it no longer has the card as an ancestor.
  const workspace = doc.createElement('select');
  workspace.setAttribute('name', 'workspace_id');
  workspace.setAttribute('hx-get', '/board/tasks/branches');
  assert.equal(workspace.closest('[data-primary-project]'), null);
  settleFrom(doc, { target: fields, elt: workspace });

  assert.equal(requests.length, 2, 'the detached workspace select still marks a change of the primary workspace');
  assert.equal(requests[1].path, '/board/tasks/branches/a');
});

test('a detached element that is not the workspace select sends no picker load again', () => {
  const doc = setup();
  const { root, list, fields } = pickerForm(doc, [{ id: 'a', name: 'Api', mode: 'edit' }]);
  syncPicker(root);
  fail(doc, list.children[0].querySelector('[data-project-branch-slot]'));
  assert.equal(requests.length, 1);

  const hint = doc.createElement('span');
  const branch = doc.createElement('select');
  branch.setAttribute('name', 'base_branch');
  for (const elt of [hint, branch]) settleFrom(doc, { target: fields, elt });

  assert.equal(requests.length, 1, 'a detached hint or base branch select is not a change of the primary workspace');
});

test('an attached workspace select outside the primary card is not a change of the primary workspace', () => {
  const doc = setup();
  const { root, list, fields } = pickerForm(doc, [{ id: 'a', name: 'Api', mode: 'edit' }]);
  syncPicker(root);
  fail(doc, list.children[0].querySelector('[data-project-branch-slot]'));
  const workspace = doc.createElement('select');
  workspace.setAttribute('name', 'workspace_id');
  fields.append(workspace);
  settleFrom(doc, { target: fields, elt: workspace });

  assert.equal(requests.length, 1, 'the attached select is checked against its primary card, which it is not in');
});

test('a settle touches the primary card through its requesting element, not only its target', () => {
  const doc = setup();
  const { section, agent } = pickerForm(doc, []);
  const slot = primarySlot(doc, section, '/board/tasks/branches/p');
  settle(doc, agent);
  assert.equal(requests.length, 1);
  fail(doc, slot);
  const hint = doc.createElement('span');
  section.append(hint);

  settleFrom(doc, { target: agent, elt: agent });
  assert.equal(requests.length, 1, 'a settle that touches neither the card nor its element leaves the failed primary load alone');

  settleFrom(doc, { target: agent, elt: hint });
  assert.equal(requests.length, 2, 'a settle whose requesting element is in the card sends the primary load again');
  assert.equal(requests[1].path, '/board/tasks/branches/p');
});

test('a failed primary load is marked when its event has no picker slot, and an unrelated settle does not retry it', () => {
  const doc = setup();
  const { agent, section } = pickerForm(doc, []);
  const slot = primarySlot(doc, section, '/board/tasks/branches/p');
  settle(doc, agent);
  assert.equal(requests.length, 1);

  assert.doesNotThrow(() => fail(doc, slot));
  assert.equal(slot.dataset.branchFailed, 'true', 'the primary slot is marked failed');
  assert.equal(slot.classList.contains('htmx-request'), false, 'its in-flight mark is gone');

  settle(doc, agent);
  assert.equal(requests.length, 1, 'no stray retry on an unrelated settle');

  assert.doesNotThrow(() =>
    doc.dispatch('htmx:afterRequest', { target: agent, detail: { elt: agent, target: agent, successful: false } }),
  );
  assert.equal(agent.dataset.branchFailed, undefined, 'a failure outside any slot marks nothing');
  assert.equal(requests.length, 1);
});

test('a branch slot that already holds its select is not requested again, also when another row changes', () => {
  const doc = setup();
  const { root, list, agent } = pickerForm(doc, [
    { id: 'a', name: 'Api' },
    { id: 'c', name: 'Docs' },
  ]);
  tick(doc, boxOf(root, 'a', 'edit'), true);
  const slot = list.children[0].querySelector('[data-project-branch-slot]');
  const select = doc.createElement('select');
  select.setAttribute('name', 'project_base_branch_a');
  slot.append(select);

  settle(doc, slot);
  settle(doc, agent);
  tick(doc, boxOf(root, 'c', 'read'), true);

  assert.equal(requests.length, 1, 'only the first load was sent');
  assert.equal(list.children[0], slot.parent, 'the row of the loaded select is kept');
});

test('a fragment loaded by htmx loads the branch slots it brings', () => {
  const doc = setup();
  const fragment = doc.createElement('div');
  const slot = doc.createElement('div');
  slot.dataset.projectBranchSlot = '';
  slot.dataset.projectBranchSrc = '/board/tasks/branches/x';
  fragment.append(slot);

  doc.dispatch('htmx:load', { target: fragment });

  assert.deepEqual(requests.map((r) => r.path), ['/board/tasks/branches/x']);
});

test('a branch list answered for a workspace the form no longer has is stale: it is not swapped in', () => {
  // The placeholder of the create form still asks for the workspace it was rendered with (the board's), and its load can answer
  // after the chosen workspace's list: only the answer for the workspace the form shows now may replace the branch select.
  assert.equal(isStaleBranchAnswer('board-ws', 'chosen-ws'), true);
  assert.equal(isStaleBranchAnswer('chosen-ws', 'chosen-ws'), false);
  assert.equal(isStaleBranchAnswer('', 'chosen-ws'), false, 'a request without a workspace (the first list of the edit page) is not stale');
  assert.equal(isStaleBranchAnswer('board-ws', ''), true, 'a workspace changed to the blank choice is a change: the list of the workspace it had is stale');
});

test('a stale branch request is asked again for the workspace the form shows: its path keeps the rest of the query', () => {
  const path = '/board/tasks/branches?base_branch=&scope=s1&workspace_id=board-ws&base_branch=';
  assert.equal(
    retargetBranchRequest(path, 'chosen-ws'),
    '/board/tasks/branches?base_branch=&scope=s1&workspace_id=chosen-ws&base_branch=',
  );
  assert.equal(retargetBranchRequest('/board/tasks/branches?scope=s1', 'chosen-ws'), '/board/tasks/branches?scope=s1&workspace_id=chosen-ws');
});

test('a branch list asked with another base branch than the select shows now is stale too, and a retargeted request carries both the workspace and the base branch', () => {
  // A refresh sent before the user's choice was restored answers with the blank default, and would overwrite the choice.
  assert.equal(isStaleBaseAnswer('', 'develop'), true);
  assert.equal(isStaleBaseAnswer('develop', 'develop'), false);
  assert.equal(isStaleBaseAnswer(undefined, 'develop'), false, 'a request without a base branch is not compared');
  assert.equal(isStaleBaseAnswer('', undefined), false, 'no select to compare with');
  assert.equal(
    retargetBranchRequest('/board/tasks/branches?base_branch=&scope=s1&workspace_id=board-ws&base_branch=', 'chosen-ws', 'develop'),
    '/board/tasks/branches?base_branch=develop&scope=s1&workspace_id=chosen-ws',
  );
});

// Run with: node --test web/static/js/
// The morph hook that keeps the panels the user opened inside a live region (the actions of a terminal task) when a
// refresh answers them without those panels. A stand-in element carries only what the hook reads.
import test from 'node:test';
import assert from 'node:assert/strict';
import { keepsOpenPanels } from './ui.js';

const DIALOG = '[data-modal]';
const CHECKBOX = 'input[type="checkbox"]';

// marks are the selectors the element matches; style.display is the dialog state; checked/defaultChecked/value are the
// fields of a form control.
function element(marks = [], { children = [], display = '', checked = false, defaultChecked = false, value = '' } = {}) {
  const node = {
    marks,
    children,
    parent: null,
    style: { display },
    checked,
    defaultChecked,
    value,
    matches: (selector) => marks.includes(selector),
    closest(selector) {
      for (let current = this; current; current = current.parent) {
        if (current.matches(selector)) return current;
      }
      return null;
    },
    querySelectorAll(selector) {
      const found = [];
      const walk = (current) => {
        for (const child of current.children) {
          if (child.matches(selector)) found.push(child);
          walk(child);
        }
      };
      walk(node);
      return found;
    },
    querySelector(selector) {
      return node.querySelectorAll(selector)[0] ?? null;
    },
    hasChildNodes: () => children.length > 0,
  };
  for (const child of children) child.parent = node;
  return node;
}

// A live region: the actions body of a terminal task, holding a section with the panel slots.
function region(sectionChildren) {
  return element(['[data-live-refresh]'], { children: [element(['section'], { children: sectionChildren })] });
}

const refreshed = element(['div']);

test('a refresh keeps the finish panel the user opened', () => {
  const slot = element(['div'], { children: [element([DIALOG], { display: '' })] });
  region([slot]);
  assert.equal(keepsOpenPanels(slot, refreshed), false);
});

test('a refresh keeps the subagents panel the user opened', () => {
  const wrapper = element(['div'], { children: [element([DIALOG], { display: '' })] });
  region([wrapper]);
  assert.equal(keepsOpenPanels(wrapper, refreshed), false);
});

test('a refresh keeps the related projects form while its chooser is open', () => {
  const form = element(['[data-task-related-projects]'], {
    children: [element(['div'], { children: [element([DIALOG], { display: '' })] })],
  });
  region([form]);
  assert.equal(keepsOpenPanels(form, refreshed), false);
});

test('a refresh keeps the related projects choices the user has not saved yet', () => {
  const box = element([CHECKBOX], { checked: true, defaultChecked: false });
  const form = element(['[data-task-related-projects]'], {
    children: [element(['div'], { children: [element([DIALOG], { display: 'none' }), box] })],
  });
  region([form]);
  assert.equal(keepsOpenPanels(form, refreshed), false);
});

test('a related projects form without open chooser or unsaved choices refreshes normally', () => {
  const box = element([CHECKBOX], { checked: true, defaultChecked: true });
  const form = element(['[data-task-related-projects]'], {
    children: [element(['div'], { children: [element([DIALOG], { display: 'none' }), box] })],
  });
  region([form]);
  assert.equal(keepsOpenPanels(form, refreshed), undefined);
});

test('a closed panel refreshes normally', () => {
  const slot = element(['div'], { children: [element([DIALOG], { display: 'none' })] });
  region([slot]);
  assert.equal(keepsOpenPanels(slot, refreshed), undefined);
});

test('the section that holds an open panel is still refreshed, so the actions stay current', () => {
  const slot = element(['div'], { children: [element([DIALOG], { display: '' })] });
  const section = element(['section'], { children: [slot] });
  region([section]);
  assert.equal(keepsOpenPanels(section, refreshed), undefined);
});

test('outside a live region (a chat task) nothing is kept', () => {
  const slot = element(['div'], { children: [element([DIALOG], { display: '' })] });
  element(['section'], { children: [slot] });
  assert.equal(keepsOpenPanels(slot, refreshed), undefined);
});

// The create form refreshes its workspace fields by itself (a workspace registered elsewhere). The project picker that
// the user has open inside that block must survive the refresh, like the panels of a live region.
test('a refresh keeps the project picker of the create form while its dialog is open', () => {
  const picker = element(['div'], { children: [element([DIALOG], { display: '' })] });
  element(['[data-keep-open-panels]'], { children: [picker] });
  assert.equal(keepsOpenPanels(picker, refreshed), false);
});

test('a refresh replaces the project picker of the create form once its dialog is closed', () => {
  const picker = element(['div'], { children: [element([DIALOG], { display: 'none' })] });
  element(['[data-keep-open-panels]'], { children: [picker] });
  assert.equal(keepsOpenPanels(picker, refreshed), undefined);
});

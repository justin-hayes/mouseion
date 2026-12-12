'use strict';
// Unit tests for static/devices.js, run by `make test` and `make coverage` with
// Node's built-in runner. Minimal hand-rolled fakes stand in for the DOM.
const test = require('node:test');
const assert = require('node:assert/strict');
const { install, toggleRow, copy, copySource, revealCopyButtons, upgradeDialog } = require('../devices.js');

const visible = () => ({ display: 'block' });

function fakeTarget({ row = null, interactive = null } = {}) {
  return {
    closest(selector) {
      if (selector === '.doc-row') return row;
      return interactive;
    },
  };
}

function fakeRow(toggle) {
  return { querySelector: () => toggle };
}

test('toggleRow ignores events without a closest-capable target', () => {
  assert.equal(toggleRow({ target: null }, visible), false);
  assert.equal(toggleRow({ target: {} }, visible), false);
});

test('toggleRow ignores taps outside a document row', () => {
  assert.equal(toggleRow({ target: fakeTarget() }, visible), false);
});

test('toggleRow ignores taps on links and controls', () => {
  const toggle = { open: false };
  const target = fakeTarget({ row: fakeRow(toggle), interactive: {} });
  assert.equal(toggleRow({ target }, visible), false);
  assert.equal(toggle.open, false);
});

test('toggleRow ignores rows without a disclosure', () => {
  assert.equal(toggleRow({ target: fakeTarget({ row: fakeRow(null) }) }, visible), false);
});

test('toggleRow ignores rows whose disclosure is hidden on wide screens', () => {
  const toggle = { open: false };
  const target = fakeTarget({ row: fakeRow(toggle) });
  assert.equal(
    toggleRow({ target }, () => ({ display: 'none' })),
    false,
  );
  assert.equal(toggle.open, false);
});

test('toggleRow opens and closes a compact row on a tap', () => {
  const toggle = { open: false };
  const target = fakeTarget({ row: fakeRow(toggle) });
  assert.equal(toggleRow({ target }, visible), true);
  assert.equal(toggle.open, true);
  assert.equal(toggleRow({ target }, visible), true);
  assert.equal(toggle.open, false);
});

function fakeButton(selector, label = 'Copy', region = null) {
  return {
    dataset: { copy: selector },
    firstChild: { nodeValue: label },
    hidden: true,
    closest: () => ({ querySelector: () => region }),
  };
}

function fakeDoc(fields, buttons = []) {
  return {
    querySelector: (selector) => fields[selector] ?? null,
    querySelectorAll: (selector) => (selector === 'button[data-copy]' ? buttons : []),
  };
}

test('copySource reads an input by its value and other fields by their text', () => {
  const doc = fakeDoc({ '#feed': { tagName: 'INPUT', value: 'http://feed' }, '#pw': { tagName: 'CODE', textContent: 'abcd-efgh' } });
  assert.equal(copySource(doc, fakeButton('#feed')), 'http://feed');
  assert.equal(copySource(doc, fakeButton('#pw')), 'abcd-efgh');
  assert.equal(copySource(doc, fakeButton('#missing')), null);
});

test('copy writes the field to the clipboard and says Copied for a moment', async () => {
  const written = [];
  const nav = {
    clipboard: {
      writeText: (text) => {
        written.push(text);
        return Promise.resolve();
      },
    },
  };
  const doc = fakeDoc({ '#pw': { tagName: 'CODE', textContent: 'abcd-efgh' } });
  const region = { textContent: '' };
  const button = fakeButton('#pw', 'Copy', region);
  const timers = [];
  assert.equal(await copy(doc, nav, button, (fn, ms) => timers.push([fn, ms])), true);
  assert.deepEqual(written, ['abcd-efgh']);
  assert.equal(button.firstChild.nodeValue, 'Copied');
  assert.equal(region.textContent, 'Copied', 'screen readers hear it');
  assert.equal(timers.length, 1);
  assert.equal(timers[0][1], 2000);
  timers[0][0]();
  assert.equal(button.firstChild.nodeValue, 'Copy');
  assert.equal(region.textContent, '');
});

test('copy reports a refused clipboard write and leaves the button alone', async () => {
  const nav = { clipboard: { writeText: () => Promise.reject(new Error('denied')) } };
  const doc = fakeDoc({ '#pw': { tagName: 'CODE', textContent: 'x' } });
  const button = fakeButton('#pw');
  assert.equal(await copy(doc, nav, button, () => assert.fail('no timer')), false);
  assert.equal(button.firstChild.nodeValue, 'Copy');
});

test('copy does nothing for a field that is gone', async () => {
  const nav = { clipboard: { writeText: () => assert.fail('nothing to copy') } };
  assert.equal(await copy(fakeDoc({}), nav, fakeButton('#gone'), () => {}), false);
});

test('revealCopyButtons shows the buttons only when the browser has a clipboard', () => {
  const buttons = [fakeButton('#a'), fakeButton('#b')];
  const doc = fakeDoc({}, buttons);
  assert.equal(revealCopyButtons(doc, null), 0);
  assert.equal(revealCopyButtons(doc, {}), 0);
  assert.equal(buttons[0].hidden, true);
  assert.equal(revealCopyButtons(doc, { clipboard: { writeText() {} } }), 2);
  assert.equal(buttons[0].hidden, false);
  assert.equal(buttons[1].hidden, false);
});

function fakeDialog({ modal = true } = {}) {
  const listeners = {};
  const title = {
    focused: false,
    focus() {
      this.focused = true;
    },
  };
  const closeButton = {
    hidden: true,
    listeners: {},
    addEventListener(type, fn) {
      this.listeners[type] = fn;
    },
  };
  const dialog = {
    calls: [],
    removed: false,
    addEventListener: (type, fn) => {
      listeners[type] = fn;
    },
    querySelector: (selector) => (selector === 'h2' ? title : selector === 'button[data-credential-close]' ? closeButton : null),
    removeAttribute(name) {
      this.calls.push(`remove-${name}`);
    },
    close() {
      this.calls.push('close');
      if (listeners.close) listeners.close();
    },
    showModal() {
      this.calls.push('showModal');
    },
    remove() {
      this.removed = true;
    },
  };
  if (!modal) delete dialog.showModal;
  return { dialog, title, closeButton, listeners };
}

test('upgradeDialog leaves a browser without <dialog> support on the inline card', () => {
  const { dialog, closeButton } = fakeDialog({ modal: false });
  assert.equal(upgradeDialog({}, dialog), false);
  assert.equal(closeButton.hidden, true);
});

test('upgradeDialog opens the dialog as a modal, reveals Close and focuses the title', () => {
  const { dialog, title, closeButton } = fakeDialog();
  const focused = [];
  const doc = { getElementById: (id) => ({ focus: () => focused.push(id) }) };
  assert.equal(upgradeDialog(doc, dialog), true);
  assert.equal(closeButton.hidden, false);
  assert.equal(title.focused, true);
  // The inline dialog gives way without a close event that would remove it.
  assert.deepEqual(dialog.calls, ['remove-open', 'showModal']);
  assert.equal(dialog.removed, false);
});

test('closing the modal removes the dialog, and its password, and focuses the page', () => {
  const { dialog, closeButton } = fakeDialog();
  const focused = [];
  const doc = { getElementById: (id) => ({ focus: () => focused.push(id) }) };
  upgradeDialog(doc, dialog);
  closeButton.listeners.click();
  assert.equal(dialog.removed, true);
  assert.deepEqual(focused, ['main-content']);
});

test('closing the modal copes with a page that has no main region', () => {
  const { dialog, listeners } = fakeDialog();
  upgradeDialog({ getElementById: () => null }, dialog);
  listeners.close();
  assert.equal(dialog.removed, true);
});

test('upgradeDialog works for a dialog without a title or Close button', () => {
  const dialog = { addEventListener() {}, querySelector: () => null, removeAttribute() {}, showModal() {} };
  assert.equal(upgradeDialog({}, dialog), true);
});

test('install wires taps, copy buttons and credential dialogs', async () => {
  const handlers = {};
  const written = [];
  const nav = {
    clipboard: {
      writeText: (text) => {
        written.push(text);
        return Promise.resolve();
      },
    },
  };
  const buttons = [fakeButton('#pw')];
  const { dialog } = fakeDialog();
  const doc = {
    addEventListener: (type, fn) => {
      handlers[type] = fn;
    },
    querySelector: (selector) => (selector === '#pw' ? { tagName: 'CODE', textContent: 'abcd' } : null),
    querySelectorAll: (selector) => (selector === 'button[data-copy]' ? buttons : selector === 'dialog[data-credential-dialog]' ? [dialog] : []),
    getElementById: () => null,
  };
  install(doc, visible, nav, () => {});
  assert.equal(buttons[0].hidden, false);
  assert.equal(dialog.calls.at(-1), 'showModal');

  const toggle = { open: false };
  handlers.click({ target: { closest: (selector) => (selector === '.doc-row' ? fakeRow(toggle) : null) } });
  assert.equal(toggle.open, true);

  handlers.click({ target: { closest: (selector) => (selector === 'button[data-copy]' ? buttons[0] : null) } });
  await Promise.resolve();
  assert.deepEqual(written, ['abcd']);

  handlers.click({ target: null });
});

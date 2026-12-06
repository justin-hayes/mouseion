'use strict';
// Unit tests for static/study.js, run by `make test` and `make coverage` with
// Node's built-in runner. A minimal hand-rolled fake document stands in for the DOM.
const test = require('node:test');
const assert = require('node:assert/strict');
const { install, typing, keyName } = require('../study.js');

function fakeButton(key, extra) {
  const button = {
    dataset: { studyKey: key },
    attrs: {},
    disabled: false,
    clicked: 0,
    form: null,
    setAttribute(name, value) { this.attrs[name] = value; },
    click() { this.clicked += 1; },
    closest: () => null,
  };
  return Object.assign(button, extra);
}

// A button the browser would not paint because it, or an ancestor, carries the
// hidden attribute — the actions region on the question side of a card.
function fakeHiddenButton(key, extra) {
  return fakeButton(key, {
    closest: (selector) => (selector === '[hidden]' ? { hidden: true } : null),
    ...extra,
  });
}

function fakeDocument({ buttons = [], cancels = [], readyState = 'complete' } = {}) {
  const listeners = {};
  const classes = new Set();
  return {
    readyState,
    listeners,
    classes,
    documentElement: { classList: { add: (name) => classes.add(name) } },
    querySelectorAll(selector) {
      if (selector === 'button[data-study-key]') return buttons;
      if (selector === '[data-study-report-cancel]') return cancels;
      return [];
    },
    addEventListener(name, fn) { listeners[name] = fn; },
  };
}

function keydown(overrides) {
  return Object.assign({
    key: '1', defaultPrevented: false, repeat: false, altKey: false, ctrlKey: false,
    metaKey: false, shiftKey: false, isComposing: false, target: null,
    prevented: false, preventDefault() { this.prevented = true; },
  }, overrides);
}

test('keyName maps the space bar to Space', () => {
  assert.equal(keyName({ key: ' ' }), 'Space');
  assert.equal(keyName({ key: '2' }), '2');
});

test('typing is true only inside editable controls', () => {
  assert.equal(typing(null), false);
  assert.equal(typing({}), false);
  assert.equal(typing({ closest: () => null }), false);
  assert.equal(typing({ closest: () => ({}) }), true);
});

test('enhance marks the buttons and reveals the cancel controls', () => {
  const button = fakeButton('1');
  const cancel = { hidden: true };
  const doc = fakeDocument({ buttons: [button], cancels: [cancel] });
  install(doc);
  assert.ok(doc.classes.has('study-shortcuts'));
  assert.equal(button.attrs['aria-keyshortcuts'], '1');
  assert.equal(cancel.hidden, false);
});

test('enhance does nothing without shortcut buttons', () => {
  const doc = fakeDocument();
  install(doc);
  assert.equal(doc.classes.size, 0);
});

test('enhance waits for DOMContentLoaded while the document loads', () => {
  const button = fakeButton('1');
  const doc = fakeDocument({ buttons: [button], readyState: 'loading' });
  install(doc);
  assert.equal(button.attrs['aria-keyshortcuts'], undefined);
  doc.listeners.DOMContentLoaded();
  assert.equal(button.attrs['aria-keyshortcuts'], '1');
});

test('a shortcut key submits the form through the matching button', () => {
  const submitted = [];
  const button = fakeButton('1', { form: { requestSubmit: (b) => submitted.push(b) } });
  const doc = fakeDocument({ buttons: [button] });
  install(doc);
  const evt = keydown({ key: '1' });
  doc.listeners.keydown(evt);
  assert.equal(evt.prevented, true);
  assert.deepEqual(submitted, [button]);
});

test('a button without a form or requestSubmit is clicked', () => {
  const a = fakeButton('1');
  const b = fakeButton('2', { form: {} });
  const doc = fakeDocument({ buttons: [a, b] });
  install(doc);
  doc.listeners.keydown(keydown({ key: '1' }));
  doc.listeners.keydown(keydown({ key: '2' }));
  assert.equal(a.clicked, 1);
  assert.equal(b.clicked, 1);
});

test('Space triggers the Show answer button unless a control has focus', () => {
  const button = fakeButton('Space');
  const doc = fakeDocument({ buttons: [button] });
  install(doc);
  doc.listeners.keydown(keydown({ key: ' ' }));
  assert.equal(button.clicked, 1);
  const onButton = keydown({ key: ' ', target: { closest: () => ({}) } });
  doc.listeners.keydown(onButton);
  assert.equal(onButton.prevented, false);
  assert.equal(button.clicked, 1);
});

test('keys are ignored with modifiers, repeats, typing, or no matching enabled button', () => {
  const button = fakeButton('1');
  const disabled = fakeButton('2', { disabled: true });
  const doc = fakeDocument({ buttons: [button, disabled] });
  install(doc);
  const ignored = [
    keydown({ defaultPrevented: true }), keydown({ repeat: true }), keydown({ altKey: true }),
    keydown({ ctrlKey: true }), keydown({ metaKey: true }), keydown({ shiftKey: true }),
    keydown({ isComposing: true }), keydown({ target: { closest: () => ({}) } }),
    keydown({ key: '2' }), keydown({ key: '9' }),
  ];
  ignored.forEach((evt) => doc.listeners.keydown(evt));
  assert.ok(ignored.every((evt) => !evt.prevented));
  assert.equal(button.clicked, 0);
});

test('only the first matching button is used', () => {
  const first = fakeButton('1');
  const second = fakeButton('1');
  const doc = fakeDocument({ buttons: [first, second] });
  install(doc);
  doc.listeners.keydown(keydown({ key: '1' }));
  assert.equal(first.clicked, 1);
  assert.equal(second.clicked, 0);
});

test('a key whose only button is inside a hidden region does nothing', () => {
  const button = fakeHiddenButton('1');
  const doc = fakeDocument({ buttons: [button] });
  install(doc);
  const evt = keydown({ key: '1' });
  doc.listeners.keydown(evt);
  assert.equal(evt.prevented, false);
  assert.equal(button.clicked, 0);
});

test('a visible button wins over a hidden one carrying the same key', () => {
  const hidden = fakeHiddenButton('1');
  const visible = fakeButton('1');
  const doc = fakeDocument({ buttons: [hidden, visible] });
  install(doc);
  doc.listeners.keydown(keydown({ key: '1' }));
  assert.equal(hidden.clicked, 0);
  assert.equal(visible.clicked, 1);
});

test('Cancel closes the report disclosure and refocuses its summary', () => {
  let focused = 0;
  const summary = { focus: () => { focused += 1; } };
  const disclosure = { open: true, querySelector: () => summary };
  const cancel = { closest: () => disclosure };
  const doc = fakeDocument();
  install(doc);
  doc.listeners.click({ target: { closest: () => cancel } });
  assert.equal(disclosure.open, false);
  assert.equal(focused, 1);
});

test('click handling tolerates other targets, a missing disclosure, and a missing summary', () => {
  const doc = fakeDocument();
  install(doc);
  doc.listeners.click({ target: null });
  doc.listeners.click({ target: { closest: () => null } });
  doc.listeners.click({ target: { closest: () => ({ closest: () => null }) } });
  const disclosure = { open: true, querySelector: () => null };
  doc.listeners.click({ target: { closest: () => ({ closest: () => disclosure }) } });
  assert.equal(disclosure.open, false);
});

'use strict';
// Unit tests for static/study.js, run by `make test` and `make coverage` with
// Node's built-in runner. A minimal hand-rolled fake document stands in for the DOM.
const test = require('node:test');
const assert = require('node:assert/strict');
const { install, typing, keyName, formAddress } = require('../study.js');

function fakeButton(key, extra) {
  const button = {
    dataset: { studyKey: key },
    attrs: {},
    disabled: false,
    clicked: 0,
    form: null,
    setAttribute(name, value) {
      this.attrs[name] = value;
    },
    click() {
      this.clicked += 1;
    },
    closest: () => null,
  };
  return Object.assign(button, extra);
}

function fakeDetails(open = false) {
  return { open, tagName: 'DETAILS' };
}

function fakeSummary(key, details, extra) {
  const summary = fakeButton(key, { tagName: 'SUMMARY', parentElement: details, ...extra });
  summary.focused = 0;
  summary.focus = () => {
    summary.focused += 1;
  };
  return summary;
}

function testSummaryHidden(key, details) {
  return fakeSummary(key, details, {
    closest: (selector) => (selector === '[hidden]' ? { hidden: true } : null),
  });
}

// A button the browser would not paint because it, or an ancestor, carries the
// hidden attribute — the actions region on the question side of a card.
function fakeHiddenButton(key, extra) {
  return fakeButton(key, {
    closest: (selector) => (selector === '[hidden]' ? { hidden: true } : null),
    ...extra,
  });
}

// A reveal form as the server renders it: a GET form marked for the script,
// its action and its named fields, inside the Show answer actions region.
function fakeRevealForm({ action = '/de/study', fields = [], actions = null } = {}) {
  return {
    action,
    matches: (selector) => selector === 'form[data-study-reveal-form]',
    getAttribute: (name) => (name === 'action' ? action : null),
    querySelectorAll: (selector) => (selector === '[name]' ? fields : []),
    closest: (selector) => (selector === '.study-session__actions--reveal' ? actions : null),
    removed: 0,
    remove() {
      this.removed += 1;
    },
  };
}

function fakeBack() {
  return {
    attrs: {},
    focused: 0,
    setAttribute(name, value) {
      this.attrs[name] = value;
    },
    focus() {
      this.focused += 1;
    },
  };
}

function fakeHistory() {
  const replaced = [];
  return {
    replaced,
    replaceState(...args) {
      replaced.push(args);
    },
  };
}

function submit(target) {
  return {
    target,
    prevented: false,
    preventDefault() {
      this.prevented = true;
    },
  };
}

function fakeDocument({
  allButtons = [],
  buttons = [],
  cancels = [],
  answers = [],
  blanks = [],
  undoAnswers = [],
  back = null,
  answerRegion = null,
  readyState = 'complete',
} = {}) {
  const listeners = {};
  const classes = new Set();
  return {
    readyState,
    listeners,
    classes,
    documentElement: { classList: { add: (name) => classes.add(name) } },
    querySelectorAll(selector) {
      if (selector === '[data-study-key]') return buttons;
      if (selector === '[data-study-report-cancel]') return cancels;
      if (selector === '[data-study-answer]') return answers;
      if (selector === '[data-study-replaced]') return blanks;
      if (selector === '[data-study-undo-answer]') return undoAnswers;
      if (selector === 'button') return allButtons;
      return [];
    },
    querySelector(selector) {
      if (selector === '.study-card__back') return back;
      if (selector === '.study-card__answer-region') return answerRegion;
      return null;
    },
    addEventListener(name, fn) {
      listeners[name] = fn;
    },
  };
}

function keydown(overrides) {
  return Object.assign(
    {
      key: '1',
      defaultPrevented: false,
      repeat: false,
      altKey: false,
      ctrlKey: false,
      metaKey: false,
      shiftKey: false,
      isComposing: false,
      target: null,
      prevented: false,
      preventDefault() {
        this.prevented = true;
      },
    },
    overrides,
  );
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

test('enhance marks the shortcut controls and reveals the cancel controls', () => {
  const button = fakeButton('1');
  const summary = fakeSummary('m', { open: false });
  const cancel = { hidden: true };
  const doc = fakeDocument({ buttons: [button, summary], cancels: [cancel] });
  install(doc);
  assert.ok(doc.classes.has('study-shortcuts'));
  assert.equal(button.attrs['aria-keyshortcuts'], '1');
  assert.equal(summary.attrs['aria-keyshortcuts'], 'm');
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
    keydown({ defaultPrevented: true }),
    keydown({ repeat: true }),
    keydown({ altKey: true }),
    keydown({ ctrlKey: true }),
    keydown({ metaKey: true }),
    keydown({ shiftKey: true }),
    keydown({ isComposing: true }),
    keydown({ target: { closest: () => ({}) } }),
    keydown({ key: '2' }),
    keydown({ key: '9' }),
  ];
  ignored.forEach((evt) => {
    doc.listeners.keydown(evt);
  });
  assert.ok(ignored.every((evt) => !evt.prevented));
  assert.equal(button.clicked, 0);
});

test('m toggles the More disclosure and focuses its summary when opening', () => {
  const details = fakeDetails();
  const summary = fakeSummary('m', details);
  const doc = fakeDocument({ buttons: [summary] });
  install(doc);
  const open = keydown({ key: 'm' });
  doc.listeners.keydown(open);
  assert.equal(open.prevented, true);
  assert.equal(details.open, true);
  assert.equal(summary.focused, 1);
  assert.equal(summary.clicked, 0, 'a summary toggles its details rather than clicking');
  const close = keydown({ key: 'm' });
  doc.listeners.keydown(close);
  assert.equal(close.prevented, true);
  assert.equal(details.open, false);
  assert.equal(summary.focused, 1, 'closing leaves focus where it is');
});

test('m toggles the nearest real details when its parent is not one', () => {
  const details = fakeDetails();
  const parent = { tagName: 'DIV' };
  const summary = fakeSummary('m', parent, {
    closest: (selector) => (selector === 'details' ? details : null),
  });
  const doc = fakeDocument({ buttons: [summary] });
  install(doc);
  const evt = keydown({ key: 'm' });
  doc.listeners.keydown(evt);
  assert.equal(evt.prevented, true);
  assert.equal(details.open, true);
  assert.equal(summary.focused, 1);
});

test('a summary whose parent and ancestors are not details does nothing', () => {
  const parent = { tagName: 'DIV', open: false };
  const summary = fakeSummary('m', parent, { closest: () => null });
  const doc = fakeDocument({ buttons: [summary] });
  install(doc);
  const evt = keydown({ key: 'm' });
  doc.listeners.keydown(evt);
  assert.equal(evt.prevented, true);
  assert.equal(parent.open, false);
  assert.equal(summary.focused, 0);
});

test('a More summary inside a hidden region does nothing', () => {
  const details = fakeDetails();
  const summary = testSummaryHidden('m', details);
  const doc = fakeDocument({ buttons: [summary] });
  install(doc);
  const evt = keydown({ key: 'm' });
  doc.listeners.keydown(evt);
  assert.equal(evt.prevented, false);
  assert.equal(details.open, false);
  assert.equal(summary.focused, 0);
});

test('a summary with no parent disclosure does nothing', () => {
  const summary = fakeSummary('m', null);
  const doc = fakeDocument({ buttons: [summary] });
  install(doc);
  const evt = keydown({ key: 'm' });
  doc.listeners.keydown(evt);
  assert.equal(evt.prevented, true);
  assert.equal(summary.focused, 0);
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

test('the reveal form reveals the answer in place and focuses the answer', () => {
  const answers = [{ hidden: true }, { hidden: true }];
  const back = fakeBack();
  const actions = {
    removed: 0,
    remove() {
      this.removed += 1;
    },
  };
  const form = fakeRevealForm({ actions });
  const doc = fakeDocument({ answers, back });
  install(doc);
  const evt = submit(form);
  doc.listeners.submit(evt);
  assert.equal(evt.prevented, true);
  assert.deepEqual(
    answers.map((answer) => answer.hidden),
    [false, false],
  );
  assert.equal(actions.removed, 1);
  assert.equal(back.attrs.tabindex, '-1');
  assert.equal(back.focused, 1);
});

test('the reveal form hides the blanks its answer fills in place', () => {
  const blanks = [{ hidden: false }, { hidden: false }];
  const doc = fakeDocument({ answers: [{ hidden: true }], blanks });
  install(doc);
  const evt = submit(fakeRevealForm());
  doc.listeners.submit(evt);
  assert.equal(evt.prevented, true);
  assert.deepEqual(
    blanks.map((blank) => blank.hidden),
    [true, true],
  );
});

test("the reveal marks a Production choice's Undo answer shown", () => {
  const undoAnswer = { value: '' };
  const doc = fakeDocument({ answers: [{ hidden: true }], undoAnswers: [undoAnswer] });
  install(doc);
  const evt = submit(fakeRevealForm());
  doc.listeners.submit(evt);
  assert.equal(evt.prevented, true);
  assert.equal(undoAnswer.value, '1');
});

test("a Production card's reveal focuses its answer region", () => {
  const answerRegion = fakeBack();
  const doc = fakeDocument({ answers: [{ hidden: true }], answerRegion });
  install(doc);
  const evt = submit(fakeRevealForm());
  doc.listeners.submit(evt);
  assert.equal(evt.prevented, true);
  assert.equal(answerRegion.attrs.tabindex, '-1');
  assert.equal(answerRegion.focused, 1);
});

test("the reveal form's history entry is the address it would have loaded", () => {
  const history = fakeHistory();
  const form = fakeRevealForm({
    fields: [
      { name: 'answer', value: '1' },
      { name: 'size', value: '2' },
      { name: 'tag', value: 'a' },
      { name: 'tag', value: 'b' },
    ],
  });
  const doc = fakeDocument({ answers: [{ hidden: true }] });
  install(doc, history);
  doc.listeners.submit(submit(form));
  assert.deepEqual(history.replaced, [[null, '', '/de/study?answer=1&size=2&tag=a&tag=b']]);
});

test('a Fluency reveal keeps the context that pins its card', () => {
  const history = fakeHistory();
  const form = fakeRevealForm({
    fields: [
      { name: 'answer', value: '1' },
      { name: 'context', value: 'ctx-1' },
    ],
  });
  const doc = fakeDocument({ answers: [{ hidden: true }] });
  install(doc, history);
  doc.listeners.submit(submit(form));
  assert.deepEqual(history.replaced, [[null, '', '/de/study?answer=1&context=ctx-1']]);
});

test('a reveal form with no hidden answer side submits normally', () => {
  const history = fakeHistory();
  const form = fakeRevealForm();
  const doc = fakeDocument({ answers: [{ hidden: false }] });
  install(doc, history);
  const evt = submit(form);
  doc.listeners.submit(evt);
  assert.equal(evt.prevented, false);
  assert.deepEqual(history.replaced, []);
});

test('submitting another form is left alone', () => {
  const doc = fakeDocument();
  install(doc);
  const evt = submit({ matches: () => false });
  doc.listeners.submit(evt);
  assert.equal(evt.prevented, false);
});

test('formAddress keeps a form without fields at its action', () => {
  assert.equal(formAddress(fakeRevealForm()), '/de/study');
});

test('formAddress keeps every repeated field in order', () => {
  const form = fakeRevealForm({
    fields: [
      { name: 'answer', value: '1' },
      { name: 'size', value: '2' },
      { name: 'tag', value: 'a' },
      { name: 'tag', value: 'b' },
    ],
  });
  assert.equal(formAddress(form), '/de/study?answer=1&size=2&tag=a&tag=b');
});

test('a shortcut Space does nothing once the reveal removes the Show answer actions', () => {
  const reveal = fakeButton('Space');
  const buttons = [reveal];
  const actions = {
    removed: 0,
    remove() {
      this.removed += 1;
      buttons.length = 0;
    },
  };
  const form = fakeRevealForm({ actions });
  const doc = fakeDocument({ buttons, answers: [{ hidden: true }] });
  install(doc);
  doc.listeners.submit(submit(form));

  const evt = keydown({ key: ' ' });
  doc.listeners.keydown(evt);
  assert.equal(evt.prevented, false);
  assert.equal(reveal.clicked, 0);
});

test('Cancel closes the report disclosure and refocuses its summary', () => {
  let focused = 0;
  const summary = {
    focus: () => {
      focused += 1;
    },
  };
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

// A Study form with its submitter and sibling buttons, as the card renders them.
function fakeForm(submitter) {
  return {
    matches: () => false,
    scope: null,
    closest(selector) {
      return selector.includes('.study-session') ? this.scope : null;
    },
    querySelectorAll: (selector) => (selector === 'button' ? [submitter] : []),
  };
}

function pendingButton(name) {
  const button = {
    name,
    disabled: false,
    attrs: {},
    type: 'submit',
    form: null,
    setAttribute(n, v) {
      this.attrs[n] = v;
    },
    removeAttribute(n) {
      delete this.attrs[n];
    },
  };
  return button;
}

function pendingPage(count, shortcutControls = []) {
  const buttons = Array.from({ length: count }, (_, i) => pendingButton(`b${i}`));
  const scope = { querySelectorAll: (selector) => (selector === 'button' ? buttons : []) };
  const forms = buttons.map((button) => {
    const form = fakeForm(button);
    button.form = form;
    form.scope = scope;
    return form;
  });
  const doc = fakeDocument({ allButtons: buttons, buttons: shortcutControls });
  const winListeners = {};
  install(doc, fakeHistory(), {
    addEventListener: (n, fn) => {
      winListeners[n] = fn;
    },
  });
  return { buttons, forms, doc, winListeners };
}

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

test('a grade marks its button busy and disables the other answers after the submit', async () => {
  const { buttons, forms, doc } = pendingPage(3);
  const evt = { ...submit(forms[0]), submitter: buttons[0], defaultPrevented: false };
  doc.listeners.submit(evt);
  assert.equal(evt.prevented, false);
  assert.equal(buttons[0].attrs['aria-busy'], 'true');
  assert.equal(buttons[1].disabled, false, 'siblings stay enabled while the form data is built');
  await tick();
  assert.equal(buttons[0].disabled, false, 'the submitter keeps its own value');
  assert.equal(buttons[1].disabled, true);
  assert.equal(buttons[2].disabled, true);
});

test('the submitted request is left as it was: same fields, never cancelled', async () => {
  const { buttons, forms, doc } = pendingPage(2);
  const fields = [
    { name: 'grade', value: '3', disabled: false },
    { name: 'progress', value: 'p1', disabled: false },
  ];
  forms[0].querySelectorAll = (selector) => (selector === '[name]' ? fields : selector === 'button' ? [buttons[0]] : []);
  forms[0].getAttribute = (name) => ({ action: '/study/already-known', method: 'post' })[name] ?? null;
  const evt = { ...submit(forms[0]), submitter: buttons[0] };
  doc.listeners.submit(evt);
  await tick();
  assert.equal(evt.prevented, false);
  assert.deepEqual(
    fields.map((f) => [f.name, f.value, f.disabled]),
    [
      ['grade', '3', false],
      ['progress', 'p1', false],
    ],
  );
  assert.equal(forms[0].getAttribute('action'), '/study/already-known');
  assert.equal(forms[0].getAttribute('method'), 'post');
  assert.equal(buttons[0].disabled, false);
});

test('a form outside the Study card flow is never marked pending', async () => {
  const { buttons, forms, doc } = pendingPage(2);
  forms[0].scope = null;
  doc.listeners.submit({ ...submit(forms[0]), submitter: buttons[0] });
  await tick();
  assert.equal(buttons[0].attrs['aria-busy'], undefined);
  assert.equal(buttons[1].disabled, false);
});

test('a submit cancelled by a later listener is released', async () => {
  const { buttons, forms, doc } = pendingPage(2);
  const evt = { ...submit(forms[0]), submitter: buttons[0], defaultPrevented: false };
  doc.listeners.submit(evt);
  evt.defaultPrevented = true;
  await tick();
  assert.equal(buttons[0].attrs['aria-busy'], undefined);
  assert.equal(buttons[1].disabled, false);
});

test('the Report disclosure stays shut while an answer is pending', () => {
  const { buttons, forms, doc } = pendingPage(2);
  const open = {
    target: { closest: (s) => (s === 'summary' ? {} : null) },
    prevented: false,
    preventDefault() {
      this.prevented = true;
    },
  };
  doc.listeners.click(open);
  assert.equal(open.prevented, false);
  doc.listeners.submit({ ...submit(forms[0]), submitter: buttons[0] });
  const shut = { ...open, prevented: false };
  doc.listeners.click(shut);
  assert.equal(shut.prevented, true);
});

test('a shortcut does nothing while an answer is pending', () => {
  const details = fakeDetails();
  const summary = fakeSummary('m', details);
  const { buttons, forms, doc } = pendingPage(2, [summary]);
  doc.listeners.submit({ ...submit(forms[0]), submitter: buttons[0] });
  const evt = keydown({ key: 'm' });
  doc.listeners.keydown(evt);
  assert.equal(evt.prevented, false);
  assert.equal(details.open, false);
  assert.equal(summary.focused, 0);
});

test('a second submit while pending is cancelled', () => {
  const { buttons, forms, doc } = pendingPage(2);
  doc.listeners.submit({ ...submit(forms[0]), submitter: buttons[0] });
  const second = { ...submit(forms[1]), submitter: buttons[1] };
  doc.listeners.submit(second);
  assert.equal(second.prevented, true);
  assert.equal(buttons[1].attrs['aria-busy'], undefined);
});

test('a cancelled submit is never left pending', async () => {
  const { buttons, forms, doc } = pendingPage(2);
  doc.listeners.submit({ ...submit(forms[0]), submitter: buttons[0], defaultPrevented: true });
  await tick();
  assert.equal(buttons[0].attrs['aria-busy'], undefined);
  assert.equal(buttons[1].disabled, false);
});

test('the reveal form is never shown as pending', async () => {
  const button = pendingButton('show');
  const form = fakeRevealForm();
  button.form = form;
  const doc = fakeDocument({ allButtons: [button], answers: [{ hidden: true }] });
  install(doc, fakeHistory());
  doc.listeners.submit({ ...submit(form), submitter: button });
  await tick();
  assert.equal(button.attrs['aria-busy'], undefined);
});

test('a page restored from the back/forward cache has no pending state', async () => {
  const { buttons, forms, doc, winListeners } = pendingPage(2);
  doc.listeners.submit({ ...submit(forms[0]), submitter: buttons[0] });
  await tick();
  winListeners.pageshow({ persisted: false });
  assert.equal(buttons[1].disabled, true, 'a normal load leaves state alone');
  winListeners.pageshow({ persisted: true });
  assert.equal(buttons[0].attrs['aria-busy'], undefined);
  assert.equal(buttons[1].disabled, false);
  const again = { ...submit(forms[1]), submitter: buttons[1] };
  doc.listeners.submit(again);
  assert.equal(again.prevented, false);
});

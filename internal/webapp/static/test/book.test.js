'use strict';
// Unit tests for static/book.js, run by `make test` and `make coverage` with
// Node's built-in runner. Minimal hand-rolled fakes stand in for the DOM.
const test = require('node:test');
const assert = require('node:assert/strict');
const { install, toggleRow, openSideWhenWide, syncCarriedParams, revealSelectPage, selectPageRows } = require('../book.js');

const visible = () => ({ display: 'block' });

function fakeTarget({ row = null, interactive = null } = {}) {
  return {
    closest(selector) {
      if (selector === 'tr[data-book-word]') return row;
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

test('toggleRow ignores taps outside a word row', () => {
  assert.equal(toggleRow({ target: fakeTarget() }, visible), false);
});

test('toggleRow ignores taps on links and controls', () => {
  const toggle = { open: false, parentElement: {} };
  const target = fakeTarget({ row: fakeRow(toggle), interactive: {} });
  assert.equal(toggleRow({ target }, visible), false);
  assert.equal(toggle.open, false);
});

test('toggleRow ignores rows without a disclosure', () => {
  const target = fakeTarget({ row: fakeRow(null) });
  assert.equal(toggleRow({ target }, visible), false);
});

test('toggleRow ignores rows whose disclosure is hidden on wide screens', () => {
  const toggle = { open: false, parentElement: {} };
  const target = fakeTarget({ row: fakeRow(toggle) });
  assert.equal(
    toggleRow({ target }, () => ({ display: 'none' })),
    false,
  );
  assert.equal(toggle.open, false);
});

test('toggleRow flips the disclosure of a tapped row', () => {
  const toggle = { open: false, parentElement: {} };
  const target = fakeTarget({ row: fakeRow(toggle) });
  assert.equal(toggleRow({ target }, visible), true);
  assert.equal(toggle.open, true);
  toggleRow({ target }, visible);
  assert.equal(toggle.open, false);
});

test('install registers a click listener that toggles rows', () => {
  const listeners = {};
  install(
    {
      addEventListener: (name, fn) => {
        listeners[name] = fn;
      },
    },
    visible,
  );
  const toggle = { open: false, parentElement: {} };
  listeners.click({ target: fakeTarget({ row: fakeRow(toggle) }) });
  assert.equal(toggle.open, true);
});

function sideFixture(compact, open = false) {
  const side = { open };
  const query = {
    matches: compact,
    listener: null,
    addEventListener(_, fn) {
      this.listener = fn;
    },
  };
  return { side, query, doc: { getElementById: (id) => (id === 'book-side-more' ? side : null) }, media: () => query };
}

test('openSideWhenWide opens the side disclosure while the screen is wide and restores it when compact', () => {
  const { side, query, doc, media } = sideFixture(false);
  openSideWhenWide(doc, media);
  assert.equal(side.open, true);
  query.matches = true;
  query.listener();
  assert.equal(side.open, false);
  query.matches = false;
  query.listener();
  assert.equal(side.open, true);
});

test('openSideWhenWide keeps a needs-action disclosure open on compact screens', () => {
  const { side, query, doc, media } = sideFixture(true, true);
  openSideWhenWide(doc, media);
  assert.equal(side.open, true);
  query.matches = false;
  query.listener();
  query.matches = true;
  query.listener();
  assert.equal(side.open, true);
});

test('openSideWhenWide leaves a compact disclosure closed', () => {
  const { side, doc, media } = sideFixture(true);
  openSideWhenWide(doc, media);
  assert.equal(side.open, false);
});

test('openSideWhenWide does nothing without a side disclosure or matchMedia', () => {
  const fixture = sideFixture(false);
  openSideWhenWide({ getElementById: () => null }, () => ({ matches: false }));
  openSideWhenWide(fixture.doc, null);
  assert.equal(fixture.side.open, false);
});

function fakeElement(attributes = {}) {
  const attrs = new Map(Object.entries(attributes));
  return {
    getAttribute: (name) => (attrs.has(name) ? attrs.get(name) : null),
    setAttribute: (name, value) => attrs.set(name, value),
    hasAttribute: (name) => attrs.has(name),
  };
}

const isCarried = (child) => child.dataset && 'carried' in child.dataset;

function fakeForm(action, carried) {
  const form = fakeElement({ method: 'get', action });
  const submit = { submit: true, before: (child) => form.children.splice(form.children.indexOf(submit), 0, child) };
  form.children = [...carried, submit];
  form.querySelectorAll = (selector) => (selector === 'input[data-carried]' ? form.children.filter(isCarried) : []);
  form.querySelector = (selector) => (selector === 'button[type="submit"]' && form.children.includes(submit) ? submit : null);
  form.append = (child) => form.children.push(child);
  form.dropSubmit = () => form.children.splice(form.children.indexOf(submit), 1);
  return form;
}

function fakeCarriedInput(form, name, value) {
  const input = { dataset: { carried: '' }, name, value, remove: () => form.children.splice(form.children.indexOf(input), 1) };
  return input;
}

function fakeRegion(list, links, forms = [], backs = []) {
  return {
    dataset: { bookList: list },
    querySelectorAll: (selector) => {
      if (selector.startsWith('a[href]')) return links;
      if (selector === 'input[data-book-list-back]') return backs;
      return forms;
    },
  };
}

function fakeDoc(regions) {
  return {
    querySelectorAll: () => regions,
    createElement: () => ({ dataset: {} }),
  };
}

const bookLocation = (search) => ({
  href: `http://mouseion.test/books/b1${search}`,
  pathname: '/books/b1',
  search,
});

test("syncCarriedParams takes the other lists' parameters but never the retired word-list ones", () => {
  const lookupsNext = fakeElement({ href: '/books/b1?lookups=3', 'hx-get': '/books/b1?lookups=3' });
  const concordance = fakeElement({ href: '/de/corpus/concordance?q=haus' });
  const highlightsNext = fakeElement({ href: '/books/b1?highlights=3&reading_days=1#book-detail-highlights' });
  const doc = fakeDoc([fakeRegion('lookups', [lookupsNext, concordance]), fakeRegion('highlights', [highlightsNext])]);

  assert.equal(syncCarriedParams(doc, bookLocation('?lookups=2&q=ha&page=2&state=mature&reading_days=4&highlights=1')), 2);

  assert.equal(lookupsNext.getAttribute('href'), '/books/b1?lookups=3&highlights=1&reading_days=4');
  assert.equal(lookupsNext.getAttribute('hx-get'), '/books/b1?lookups=3&highlights=1&reading_days=4');
  assert.equal(concordance.getAttribute('href'), '/de/corpus/concordance?q=haus', 'a link to another page is left alone');
  assert.equal(highlightsNext.getAttribute('href'), '/books/b1?highlights=3&lookups=2&reading_days=4#book-detail-highlights');
  assert.equal(highlightsNext.hasAttribute('hx-get'), false);
});

test("syncCarriedParams replaces the carried inputs of a list's GET forms", () => {
  const form = fakeForm('/books/b1', []);
  form.children.unshift(fakeCarriedInput(form, 'lookups', '1'));
  const elsewhere = fakeForm('/de/corpus/concordance', []);
  const doc = fakeDoc([fakeRegion('highlights', [], [form, elsewhere])]);

  assert.equal(syncCarriedParams(doc, bookLocation('?q=ha&page=2&state=mature&lookups=2&reading_days=4')), 1);

  const carried = form.children.filter(isCarried).map((child) => [child.name, child.value, child.type]);
  assert.deepEqual(carried, [
    ['lookups', '2', 'hidden'],
    ['reading_days', '4', 'hidden'],
  ]);
  assert.ok(form.children.at(-1).submit, 'the carried inputs come before the submit button');
  assert.equal(elsewhere.children.length, 1);
});

test("syncCarriedParams keeps a posting form's return address on the other lists' current pages", () => {
  const lookupsBack = { value: '/books/b1?lookups=2' };
  const readingDaysBack = { value: '/books/b1?reading_days=2' };
  const elsewhere = { value: '/de/corpus#study-known-marks-heading' };
  const doc = fakeDoc([
    fakeRegion('lookups', [], [], [lookupsBack]),
    fakeRegion('reading-days', [], [], [readingDaysBack, elsewhere]),
  ]);

  assert.equal(syncCarriedParams(doc, bookLocation('?q=ha&page=2&rev=r1&lookups=4&highlights=3&reading_days=2')), 2);

  assert.equal(lookupsBack.value, '/books/b1?lookups=2&highlights=3&reading_days=2');
  assert.equal(readingDaysBack.value, '/books/b1?reading_days=2&lookups=4&highlights=3');
  assert.equal(elsewhere.value, '/de/corpus#study-known-marks-heading', 'a return address on another page is left alone');
});

test('syncCarriedParams appends the carried inputs to a form without a submit button', () => {
  const form = fakeForm('/books/b1', []);
  form.dropSubmit();
  syncCarriedParams(fakeDoc([fakeRegion('lookups', [], [form])]), bookLocation('?reading_days=2'));
  assert.deepEqual(
    form.children.map((child) => [child.name, child.value]),
    [['reading_days', '2']],
  );
});

test('install syncs the carried parameters after an htmx swap or history restore', () => {
  const listeners = {};
  const link = fakeElement({ href: '/books/b1?lookups=2' });
  const doc = fakeDoc([fakeRegion('lookups', [link])]);
  doc.addEventListener = (name, fn) => {
    listeners[name] = fn;
  };
  install(doc, visible, bookLocation('?lookups=1&highlights=2&q=retired&page=3'));
  listeners['htmx:after:swap']();
  assert.equal(link.getAttribute('href'), '/books/b1?lookups=2&highlights=2');
  link.setAttribute('href', '/books/b1');
  listeners['htmx:after:history:restore']();
  assert.equal(link.getAttribute('href'), '/books/b1?highlights=2');
});

function fakeSelectPage(boxes, limit) {
  const region = {
    dataset: limit === undefined ? {} : { selectPageLimit: String(limit) },
    querySelectorAll: (selector) => (selector === 'input[data-book-word-select]' ? boxes : []),
  };
  const input = {
    checked: true,
    closest: (selector) => (selector === '[data-select-page-region]' ? region : null),
  };
  return input;
}

test('selectPageRows checks and clears every row checkbox of the word list', () => {
  const boxes = [{ checked: false }, { checked: false }];
  const input = fakeSelectPage(boxes);
  assert.equal(selectPageRows(input, true), 2);
  assert.deepEqual(
    boxes.map((box) => box.checked),
    [true, true],
  );
  input.checked = false;
  assert.equal(selectPageRows(input, false), 2);
  assert.deepEqual(
    boxes.map((box) => box.checked),
    [false, false],
  );
});

test('selectPageRows checks only the first rows when the region sets a limit', () => {
  const boxes = Array.from({ length: 30 }, () => ({ checked: false }));
  const input = fakeSelectPage(boxes, 25);
  assert.equal(selectPageRows(input, true), 25);
  assert.deepEqual(
    boxes.slice(0, 25).map((box) => box.checked),
    Array.from({ length: 25 }, () => true),
  );
  assert.deepEqual(
    boxes.slice(25).map((box) => box.checked),
    [false, false, false, false, false],
  );
  input.checked = false;
  assert.equal(selectPageRows(input, false), 25);
  assert.deepEqual(
    boxes.map((box) => box.checked),
    Array.from({ length: 30 }, () => false),
  );
});

test('selectPageRows ignores targets outside the word list', () => {
  assert.equal(selectPageRows(null, true), 0);
  assert.equal(selectPageRows({ closest: () => null }, true), 0);
  assert.equal(selectPageRows({ closest: () => ({}) }, true), 0);
});

test('revealSelectPage unhides every select-page control', () => {
  const labels = [{ hidden: true }, { hidden: true }];
  const doc = { querySelectorAll: (selector) => (selector === '[data-book-select-page]' ? labels : []) };
  assert.equal(revealSelectPage(doc), 2);
  assert.deepEqual(
    labels.map((label) => label.hidden),
    [false, false],
  );
  assert.equal(revealSelectPage({ getElementById: () => null }), 0);
});

test('install reveals the select-page control and selects the page rows on change', () => {
  const listeners = {};
  const labels = [{ hidden: true }];
  const boxes = [{ checked: false }, { checked: false }];
  const region = { querySelectorAll: (selector) => (selector === 'input[data-book-word-select]' ? boxes : []) };
  const selectPage = {
    checked: true,
    closest: (selector) => (selector === '[data-select-page-region]' ? region : null),
  };
  const classes = new Set();
  const doc = {
    documentElement: { classList: { add: (name) => classes.add(name) } },
    querySelectorAll: (selector) => (selector === '[data-book-select-page]' ? labels : []),
    addEventListener: (name, fn) => {
      listeners[name] = fn;
    },
  };
  install(doc, visible);
  assert.equal(classes.has('has-book-bulk'), true);
  assert.equal(labels[0].hidden, false);
  listeners.change({
    target: {
      matches: (selector) => selector === '[data-book-select-page-checkbox]',
      checked: true,
      closest: selectPage.closest,
    },
  });
  assert.deepEqual(
    boxes.map((box) => box.checked),
    [true, true],
  );
  listeners.change({ target: { matches: () => false, checked: false } });
  assert.deepEqual(
    boxes.map((box) => box.checked),
    [true, true],
  );
});

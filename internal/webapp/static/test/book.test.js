'use strict';
// Unit tests for static/book.js, run by `make test` and `make coverage` with
// Node's built-in runner. Minimal hand-rolled fakes stand in for the DOM.
const test = require('node:test');
const assert = require('node:assert/strict');
const { install, toggleRow, openSideWhenWide, syncCarriedParams, revealSelectPage, selectPageRows, refreshBulkBars } = require('../book.js');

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

function fakeRegion(list, links) {
  return {
    dataset: { bookList: list },
    querySelectorAll: (selector) => (selector.startsWith('a[href]') ? links : []),
  };
}

function fakeDoc(regions) {
  return {
    querySelectorAll: () => regions,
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
  const doc = {
    querySelectorAll: (selector) => (selector === '[data-book-select-page]' ? labels : []),
    addEventListener: (name, fn) => {
      listeners[name] = fn;
    },
  };
  install(doc, visible);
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

function bulkFixture({ rows = 3, checked = [], tracked = true, selectPages = 2 } = {}) {
  const rowBoxes = Array.from({ length: rows }, (_, index) => ({
    checked: checked.includes(index),
    matches: (selector) => selector === 'input[data-book-word-select]',
  }));
  let region;
  const selectBoxes = Array.from({ length: selectPages }, () => ({
    checked: false,
    indeterminate: false,
    matches: (selector) => selector === '[data-book-select-page-checkbox]',
    closest: (selector) => (selector === '[data-select-page-region]' ? region : null),
  }));
  const labels = Array.from({ length: selectPages }, () => ({ hidden: true }));
  const count = { hidden: false, textContent: '' };
  const form = { hidden: false };
  const heading = {
    focused: false,
    focus() {
      this.focused = true;
    },
  };
  const barChild = { name: 'bulk bar button' };
  const bar = {
    hidden: false,
    contains: (node) => node === barChild,
    querySelector: (selector) => {
      if (selector === '[data-book-bulk-count]') return count;
      if (selector === 'form') return form;
      return null;
    },
    closest: (selector) => (selector === '[data-select-page-region]' ? region : null),
  };
  region = {
    dataset: {},
    querySelectorAll: (selector) => {
      if (selector === 'input[data-book-word-select]') return rowBoxes;
      if (selector === '[data-book-select-page-checkbox]') return selectBoxes;
      return [];
    },
  };
  const listeners = {};
  const doc = {
    activeElement: null,
    getElementById: (id) => (id === 'vocabulary-results-heading' ? heading : null),
    getComputedStyle: undefined,
    querySelectorAll: (selector) => {
      if (selector === '[data-book-select-page]') return labels;
      if (selector === '[data-book-bulk-track]') return tracked ? [bar] : [];
      return [];
    },
    addEventListener: (name, fn) => {
      if (!listeners[name]) listeners[name] = [];
      listeners[name].push(fn);
    },
  };
  return {
    doc,
    bar,
    barChild,
    form,
    count,
    selectBoxes,
    rowBoxes,
    labels,
    heading,
    fire: (name, evt) => {
      for (const fn of listeners[name] ?? []) fn(evt);
    },
  };
}

test('install hides a tracked bulk bar at zero and shows the selected count', () => {
  const fixture = bulkFixture({ rows: 3, checked: [] });
  install(fixture.doc, visible);
  assert.equal(fixture.labels[0].hidden, false, 'select-page controls are revealed');
  assert.equal(fixture.labels[1].hidden, false);
  assert.equal(fixture.form.hidden, true);
  assert.equal(fixture.count.hidden, false, 'the polite status stays available while empty');
  assert.equal(fixture.count.textContent, '');

  fixture.rowBoxes[0].checked = true;
  fixture.fire('change', { target: fixture.rowBoxes[0] });
  assert.equal(fixture.form.hidden, false);
  assert.equal(fixture.count.hidden, false);
  assert.equal(fixture.count.textContent, '1 selected');
  for (const box of fixture.selectBoxes) {
    assert.equal(box.checked, false);
    assert.equal(box.indeterminate, true);
  }

  for (const box of fixture.rowBoxes) box.checked = true;
  fixture.fire('change', { target: fixture.rowBoxes[1] });
  assert.equal(fixture.count.textContent, '3 selected');
  for (const box of fixture.selectBoxes) {
    assert.equal(box.checked, true);
    assert.equal(box.indeterminate, false);
  }

  for (const box of fixture.rowBoxes) box.checked = false;
  fixture.fire('change', { target: fixture.rowBoxes[0] });
  assert.equal(fixture.form.hidden, true);
  assert.equal(fixture.count.hidden, false);
  assert.equal(fixture.count.textContent, '');
  for (const box of fixture.selectBoxes) {
    assert.equal(box.checked, false);
    assert.equal(box.indeterminate, false);
  }
});

test('the polite status stays empty before the first selection and announces the first tick', () => {
  const fixture = bulkFixture({ rows: 2, checked: [] });
  install(fixture.doc, visible);
  assert.equal(fixture.form.hidden, true);
  assert.equal(fixture.count.hidden, false);
  assert.equal(fixture.count.textContent, '', 'the live region is present and empty before the first tick');

  fixture.rowBoxes[0].checked = true;
  fixture.fire('change', { target: fixture.rowBoxes[0] });
  assert.equal(fixture.count.textContent, '1 selected', 'the first tick populates the existing live region');
});

test('either select-page checkbox selects the rows and keeps both in step', () => {
  const fixture = bulkFixture({ rows: 3 });
  install(fixture.doc, visible);
  fixture.selectBoxes[0].checked = true;
  fixture.fire('change', { target: fixture.selectBoxes[0] });
  assert.deepEqual(
    fixture.rowBoxes.map((box) => box.checked),
    [true, true, true],
  );
  assert.equal(fixture.selectBoxes[1].checked, true);
  assert.equal(fixture.count.textContent, '3 selected');

  fixture.selectBoxes[1].checked = false;
  fixture.fire('change', { target: fixture.selectBoxes[1] });
  assert.deepEqual(
    fixture.rowBoxes.map((box) => box.checked),
    [false, false, false],
  );
  assert.equal(fixture.selectBoxes[0].checked, false);
  assert.equal(fixture.form.hidden, true);
});

test('focus inside a bulk bar that hides moves to the results heading', () => {
  const fixture = bulkFixture({ rows: 2, checked: [0] });
  install(fixture.doc, visible);
  assert.equal(fixture.form.hidden, false);
  fixture.doc.activeElement = fixture.barChild;
  fixture.rowBoxes[0].checked = false;
  fixture.fire('change', { target: fixture.rowBoxes[0] });
  assert.equal(fixture.form.hidden, true);
  assert.equal(fixture.heading.focused, true);
});

test('focus in a bulk bar that stays visible stays put', () => {
  const fixture = bulkFixture({ rows: 2, checked: [0, 1] });
  install(fixture.doc, visible);
  fixture.doc.activeElement = fixture.barChild;
  fixture.rowBoxes[1].checked = false;
  fixture.fire('change', { target: fixture.rowBoxes[1] });
  assert.equal(fixture.form.hidden, false);
  assert.equal(fixture.heading.focused, false);
});

test('install refreshes the bar after a swap, history restore and pageshow', () => {
  const fixture = bulkFixture({ rows: 2, checked: [0] });
  install(fixture.doc, visible, bookLocation('?q=ha'));
  assert.equal(fixture.count.textContent, '1 selected');

  fixture.rowBoxes[1].checked = true;
  fixture.fire('htmx:after:swap');
  assert.equal(fixture.count.textContent, '2 selected');
  assert.equal(fixture.form.hidden, false);

  fixture.rowBoxes[0].checked = false;
  fixture.rowBoxes[1].checked = false;
  fixture.fire('htmx:after:history:restore');
  assert.equal(fixture.form.hidden, true);
  assert.equal(fixture.count.textContent, '');

  fixture.rowBoxes[0].checked = true;
  fixture.fire('pageshow');
  assert.equal(fixture.form.hidden, false);
  assert.equal(fixture.count.textContent, '1 selected');
});

test('install listens for pageshow on the document window when present', () => {
  const fixture = bulkFixture({ rows: 1, checked: [] });
  const windowListeners = {};
  fixture.doc.defaultView = {
    addEventListener: (name, fn) => {
      windowListeners[name] = fn;
    },
  };
  install(fixture.doc, visible);
  fixture.rowBoxes[0].checked = true;
  windowListeners.pageshow();
  assert.equal(fixture.form.hidden, false);
  assert.equal(fixture.count.textContent, '1 selected');
});

test('a region without the bulk marker keeps its bar and checkboxes untouched', () => {
  const fixture = bulkFixture({ rows: 2, checked: [], tracked: false });
  install(fixture.doc, visible);
  assert.equal(fixture.bar.hidden, false, 'a bar without the marker stays visible');
  assert.equal(fixture.form.hidden, false);
  assert.equal(fixture.count.textContent, '');
  assert.equal(fixture.labels[0].hidden, false, 'its select-page control is still revealed');

  fixture.rowBoxes[0].checked = true;
  fixture.fire('change', { target: fixture.rowBoxes[0] });
  assert.equal(fixture.bar.hidden, false);
  assert.equal(fixture.form.hidden, false);
  assert.equal(fixture.selectBoxes[0].checked, false);
  assert.equal(fixture.selectBoxes[0].indeterminate, false);

  fixture.selectBoxes[0].checked = true;
  fixture.fire('change', { target: fixture.selectBoxes[0] });
  assert.deepEqual(
    fixture.rowBoxes.map((box) => box.checked),
    [true, true],
  );
  assert.equal(fixture.bar.hidden, false);
  assert.equal(refreshBulkBars(fixture.doc), 0);
});

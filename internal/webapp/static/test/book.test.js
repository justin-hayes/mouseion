'use strict';
// Unit tests for static/book.js, run by `make test` and `make coverage` with
// Node's built-in runner. Minimal hand-rolled fakes stand in for the DOM.
const test = require('node:test');
const assert = require('node:assert/strict');
const { install, toggleRow, openSideWhenWide } = require('../book.js');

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

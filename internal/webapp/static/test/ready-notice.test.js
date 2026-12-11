'use strict';
// Unit tests for static/ready-notice.js, run by `make test` and `make
// coverage` with Node's built-in runner. Minimal hand-rolled fakes stand in
// for the DOM.
const test = require('node:test');
const assert = require('node:assert/strict');
const { install, dismiss } = require('../ready-notice.js');

function fakeNotice() {
  return {
    removed: false,
    remove() {
      this.removed = true;
    },
  };
}

function fakeTarget({ button = null } = {}) {
  return {
    closest(selector) {
      assert.equal(selector, '[data-dismiss-ready-notice]');
      return button;
    },
  };
}

function fakeButton(notice) {
  return {
    closest(selector) {
      assert.equal(selector, '[data-ready-notice]');
      return notice;
    },
  };
}

test('dismiss ignores events without a closest-capable target', () => {
  assert.equal(dismiss({ target: null }), false);
  assert.equal(dismiss({ target: {} }), false);
});

test('dismiss ignores clicks outside a Dismiss button', () => {
  assert.equal(dismiss({ target: fakeTarget() }), false);
});

test('dismiss ignores a Dismiss button outside a notice', () => {
  assert.equal(dismiss({ target: fakeTarget({ button: fakeButton(null) }) }), false);
});

test('dismiss removes the notice its button belongs to', () => {
  const notice = fakeNotice();
  assert.equal(dismiss({ target: fakeTarget({ button: fakeButton(notice) }) }), true);
  assert.equal(notice.removed, true);
});

test('install listens for clicks on the document', () => {
  const listeners = [];
  install({ addEventListener: (type, listener) => listeners.push([type, listener]) });
  assert.equal(listeners.length, 1);
  assert.equal(listeners[0][0], 'click');
  const notice = fakeNotice();
  listeners[0][1]({ target: fakeTarget({ button: fakeButton(notice) }) });
  assert.equal(notice.removed, true);
});

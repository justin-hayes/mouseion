// Unit tests for static/my-books.js, run by `make test` and `make coverage`
// with Node's built-in runner. The script is a plain browser script that
// registers its htmx listeners as it loads, so each test loads it again against
// a fresh fake document and location. Minimal hand-rolled fakes stand in for
// the DOM; no npm packages.
const test = require('node:test');
const assert = require('node:assert/strict');

const MODULE_PATH = require.resolve('../my-books.js');

function fakeElement(tag) {
  const element = {
    tag,
    attributes: {},
    calls: [],
    appended: [],
    textContent: '',
    setAttribute(name, value) {
      element.attributes[name] = value;
    },
    replaceChildren() {
      element.calls.push('replaceChildren');
    },
    append(...children) {
      element.appended.push(...children);
    },
  };
  return element;
}

function fakeSource({ enhanced = true, inScope = true } = {}) {
  const source = {
    closest(selector) {
      if (selector === '[data-reading-enhanced]') return enhanced ? source : null;
      return inScope ? source : null;
    },
  };
  return source;
}

function fakeContext({ method = 'GET', action = '/library/search?q=go', inScope = true } = {}) {
  return {
    sourceElement: fakeSource({ inScope }),
    request: { method, action },
    response: { status: 401 },
  };
}

function fakeLocation({ pathname = '/library', search = '', hash = '' } = {}) {
  const assigned = [];
  return {
    pathname,
    search,
    hash,
    assigned,
    assign(url) {
      assigned.push(url);
    },
  };
}

function load({ recovery = null, location = {} } = {}) {
  const listeners = new Map();
  const created = [];
  const doc = {
    addEventListener(type, listener) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(listener);
    },
    getElementById(id) {
      return id === 'library-recovery' ? recovery : null;
    },
    createElement(tag) {
      const element = fakeElement(tag);
      created.push(element);
      return element;
    },
  };
  globalThis.document = doc;
  globalThis.location = fakeLocation(location);
  delete require.cache[MODULE_PATH];
  require(MODULE_PATH);
  delete require.cache[MODULE_PATH];
  return {
    doc,
    created,
    location: globalThis.location,
    show: globalThis.showMyBooksNetworkRecovery,
    listener(type) {
      return listeners.get(type)[0];
    },
    types() {
      return [...listeners.keys()];
    },
    restore() {
      delete globalThis.showMyBooksNetworkRecovery;
      delete globalThis.document;
      delete globalThis.location;
    },
  };
}

test('loads the recovery helper and both htmx error listeners', () => {
  const env = load();
  assert.equal(typeof env.show, 'function');
  assert.deepEqual(env.types(), ['htmx:response:error', 'htmx:error']);
  env.restore();
});

test('showMyBooksNetworkRecovery ignores responses and requests outside Reading', () => {
  const recovery = fakeElement('div');
  const env = load({ recovery });
  env.show();
  env.show({ sourceElement: null });
  env.show({ sourceElement: { closest: () => null } });
  env.show({ sourceElement: fakeSource(), response: { status: 0 } });
  assert.deepEqual(env.created, []);
  assert.deepEqual(recovery.calls, []);
  env.restore();
});

test('showMyBooksNetworkRecovery does nothing without a recovery region', () => {
  const env = load();
  env.show({ sourceElement: fakeSource(), request: { action: '/library/search?q=go' } });
  assert.deepEqual(env.created, []);
  env.restore();
});

test('showMyBooksNetworkRecovery offers to retry the failed Reading request', () => {
  const recovery = fakeElement('div');
  const env = load({ recovery });
  env.show({ sourceElement: fakeSource(), request: { action: '/library/search?q=go' } });
  assert.deepEqual(recovery.calls, ['replaceChildren']);
  const [message, retry] = recovery.appended;
  assert.equal(message.tag, 'p');
  assert.deepEqual(message.attributes, { role: 'alert' });
  assert.match(message.textContent, /connection failed or the request timed out/);
  assert.equal(retry.tag, 'a');
  assert.equal(retry.href, '/library/search?q=go');
  assert.equal(retry.textContent, 'Retry Reading request');
  env.restore();
});

test('the 401 listener ignores events outside a recovery scope and other failures', () => {
  const env = load();
  const handler = env.listener('htmx:response:error');
  handler({});
  handler({ detail: { ctx: {} } });
  handler({ detail: { ctx: { sourceElement: fakeSource(), response: { status: 500 } } } });
  handler({ detail: { ctx: { sourceElement: null, response: { status: 401 } } } });
  handler({ detail: { ctx: fakeContext({ inScope: false }) } });
  assert.deepEqual(env.location.assigned, []);
  env.restore();
});

test('the 401 listener sends a safe GET back to the attempted request', () => {
  const env = load();
  env.listener('htmx:response:error')({ detail: { ctx: fakeContext({ method: 'get', action: '/library/search?q=go' }) } });
  assert.deepEqual(env.location.assigned, [`/login?next=${encodeURIComponent('/library/search?q=go')}`]);
  env.restore();
});

test('the 401 listener sends a safe GET without an action back to the current URL', () => {
  const env = load({ location: { pathname: '/library', search: '?page=2', hash: '#top' } });
  env.listener('htmx:response:error')({ detail: { ctx: fakeContext({ method: 'GET', action: '' }) } });
  assert.deepEqual(env.location.assigned, [`/login?next=${encodeURIComponent('/library?page=2#top')}`]);
  env.restore();
});

test('the 401 listener reports an unfinished action when it was not a safe GET', () => {
  const env = load({ location: { pathname: '/library', search: '?page=2', hash: '' } });
  env.listener('htmx:response:error')({ detail: { ctx: fakeContext({ method: 'POST', action: '/library/books/5/add' }) } });
  const next = encodeURIComponent('/library?page=2');
  const error = encodeURIComponent('Your session expired. The action was not completed. Sign in and retry it.');
  assert.deepEqual(env.location.assigned, [`/login?next=${next}&error=${error}`]);
  env.restore();
});

test('the htmx:error listener hands its context to the recovery helper', () => {
  const env = load();
  const seen = [];
  globalThis.showMyBooksNetworkRecovery = (ctx) => seen.push(ctx);
  env.listener('htmx:error')({ detail: { ctx: { request: { action: '/x' } } } });
  env.listener('htmx:error')({});
  assert.deepEqual(seen, [{ request: { action: '/x' } }, undefined]);
  env.restore();
});

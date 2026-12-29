// Unit tests for static/layout.js, run by `make test` and `make coverage` with
// Node's built-in runner. Minimal hand-rolled fakes stand in for the DOM.
const test = require('node:test');
const assert = require('node:assert/strict');
const {
  install,
  escapeHtml,
  markAcquireSubmitting,
  openMenus,
  closeMenusOnEscape,
  closeMenusOnOutsideClick,
  showConcordanceRecovery,
  showVocabularyRecovery,
  isConcordancePath,
  focusBookListAfterSwap,
  dropBookListAutofocus,
  rememberBookListPager,
  keepBookListPagerInPlace,
  focusVocabularyResultsAfterHistoryRestore,
  focusConcordanceSummaryAfterSwap,
  focusVocabularyListAfterSwap,
  focusConcordanceSummaryAfterHistoryRestore,
  focusConcordanceSummaryForMissingReturnTarget,
  restoreRegionFocus,
} = require('../layout.js');

const ACTIVE = { active: true };
const CLICKED = { clicked: true };
const MENU_SELECTOR = '.site-header__account[open], .activity-popover[open], .row-menu[open], .vocabulary-books[open]';

function fakeButton() {
  return {
    disabled: false,
    attributes: {},
    textContent: '',
    setAttribute(name, value) {
      this.attributes[name] = value;
    },
  };
}

function acquireForm(button) {
  return { querySelector: (selector) => (selector === 'button[type="submit"]' ? button : null) };
}

function acquireTarget(form) {
  return { closest: (selector) => (selector === 'form[data-acquire]' ? form : null) };
}

test('markAcquireSubmitting ignores events outside an acquire form', () => {
  assert.equal(markAcquireSubmitting({ target: null }), false);
  assert.equal(markAcquireSubmitting({ target: {} }), false);
  assert.equal(markAcquireSubmitting({ target: { closest: () => null } }), false);
});

test('markAcquireSubmitting ignores a form without a submit button', () => {
  assert.equal(markAcquireSubmitting({ target: acquireTarget(acquireForm(null)) }), false);
});

test('markAcquireSubmitting disables the button and reports progress', () => {
  const button = fakeButton();
  assert.equal(markAcquireSubmitting({ target: acquireTarget(acquireForm(button)) }), true);
  assert.equal(button.disabled, true);
  assert.equal(button.attributes['aria-busy'], 'true');
  assert.equal(button.textContent, 'Adding to Reading…');
});

function fakeMenu({ containsActive = false, containsClicked = false } = {}) {
  const summary = {
    focused: false,
    focus() {
      this.focused = true;
    },
  };
  return {
    summary,
    openRemoved: false,
    contains(node) {
      return (containsActive && node === ACTIVE) || (containsClicked && node === CLICKED);
    },
    removeAttribute(name) {
      if (name === 'open') this.openRemoved = true;
    },
    querySelector(selector) {
      return selector === 'summary' ? summary : null;
    },
  };
}

function menuDoc(menus) {
  return {
    activeElement: ACTIVE,
    querySelectorAll(selector) {
      assert.equal(selector, MENU_SELECTOR);
      return menus;
    },
  };
}

test('openMenus asks for every open disclosure menu', () => {
  const menus = [fakeMenu()];
  assert.equal(openMenus(menuDoc(menus)), menus);
});

test('closeMenusOnEscape leaves the menus open for other keys', () => {
  const menu = fakeMenu({ containsActive: true });
  assert.equal(closeMenusOnEscape(menuDoc([menu]), { key: 'Enter' }), false);
  assert.equal(menu.openRemoved, false);
  assert.equal(menu.summary.focused, false);
});

test('closeMenusOnEscape closes every menu and returns focus to the one that had it', () => {
  const focusedMenu = fakeMenu({ containsActive: true });
  const otherMenu = fakeMenu();
  assert.equal(closeMenusOnEscape(menuDoc([focusedMenu, otherMenu]), { key: 'Escape' }), true);
  assert.equal(focusedMenu.openRemoved, true);
  assert.equal(otherMenu.openRemoved, true);
  assert.equal(focusedMenu.summary.focused, true);
  assert.equal(otherMenu.summary.focused, false);
});

test('closeMenusOnOutsideClick closes only the menus the click is outside', () => {
  const inside = fakeMenu({ containsClicked: true });
  const outside = fakeMenu();
  closeMenusOnOutsideClick(menuDoc([inside, outside]), { target: CLICKED });
  assert.equal(inside.openRemoved, false);
  assert.equal(outside.openRemoved, true);
});

function fakeBooksPanel({ focusedInPanel = false, clickedInPanel = false } = {}) {
  const summary = {
    focused: false,
    focus() {
      this.focused = true;
    },
  };
  const panel = { panel: true };
  return {
    summary,
    panel,
    openRemoved: false,
    contains(node) {
      return (focusedInPanel && node === panel) || (clickedInPanel && node === CLICKED);
    },
    removeAttribute(name) {
      if (name === 'open') this.openRemoved = true;
    },
    querySelector(selector) {
      return selector === 'summary' ? summary : null;
    },
  };
}

function booksPanelDoc(panel) {
  return {
    activeElement: panel.panel,
    querySelectorAll(selector) {
      assert.equal(selector, MENU_SELECTOR);
      return [panel];
    },
  };
}

test('closeMenusOnEscape closes the open Vocabulary Books panel and returns focus to its summary', () => {
  const panel = fakeBooksPanel({ focusedInPanel: true });
  assert.equal(closeMenusOnEscape(booksPanelDoc(panel), { key: 'Escape' }), true);
  assert.equal(panel.openRemoved, true);
  assert.equal(panel.summary.focused, true);
});

test('closeMenusOnOutsideClick leaves a Books panel open for its form submit button', () => {
  const submitTarget = { closest: (selector) => (selector.includes('type="submit"') ? {} : null) };
  const form = { contains: (node) => node === submitTarget };
  const panel = fakeBooksPanel();
  panel.closest = (selector) => (selector === 'form' ? form : null);
  closeMenusOnOutsideClick(booksPanelDoc(panel), { target: submitTarget });
  assert.equal(panel.openRemoved, false);
  // A link in the same form still closes the panel.
  closeMenusOnOutsideClick(booksPanelDoc(panel), { target: { closest: () => null } });
  assert.equal(panel.openRemoved, true);
});

test('closeMenusOnOutsideClick closes the Vocabulary Books panel only when the click is outside it', () => {
  const inside = fakeBooksPanel({ clickedInPanel: true });
  closeMenusOnOutsideClick(booksPanelDoc(inside), { target: CLICKED });
  assert.equal(inside.openRemoved, false);

  const outside = fakeBooksPanel();
  closeMenusOnOutsideClick(booksPanelDoc(outside), { target: CLICKED });
  assert.equal(outside.openRemoved, true);
});

function fakeRecoveryRegion() {
  return {
    replaced: false,
    children: [],
    replaceChildren() {
      this.replaced = true;
      this.children = [];
    },
    append(...children) {
      this.children.push(...children);
    },
  };
}

function recoveryDoc(regionID, region) {
  return {
    getElementById: (id) => (id === regionID ? region : null),
    createElement(tag) {
      return {
        tag,
        attributes: {},
        textContent: '',
        setAttribute(name, value) {
          this.attributes[name] = value;
        },
      };
    },
  };
}

function workflowContext(selector, requestPath) {
  return {
    sourceElement: { closest: (wanted) => (wanted === selector ? { workflow: true } : null) },
    request: { action: requestPath },
  };
}

test('showConcordanceRecovery ignores other workflows, requests with a response and a missing region', () => {
  const doc = recoveryDoc('concordance-recovery', fakeRecoveryRegion());
  assert.equal(showConcordanceRecovery(doc, null), false);
  assert.equal(showConcordanceRecovery(doc, {}), false);
  assert.equal(showConcordanceRecovery(doc, { sourceElement: { closest: () => null } }), false);
  assert.equal(showConcordanceRecovery(doc, { ...workflowContext('#concordance-workflow', '/x'), response: {} }), false);
  assert.equal(showConcordanceRecovery(recoveryDoc('other', fakeRecoveryRegion()), workflowContext('#concordance-workflow', '/x')), false);
});

test('showConcordanceRecovery explains the failure and offers the attempted lookup', () => {
  const region = fakeRecoveryRegion();
  const doc = recoveryDoc('concordance-recovery', region);
  const ctx = workflowContext('#concordance-workflow', '/de/corpus/concordance?term=Netzwerk');
  assert.equal(showConcordanceRecovery(doc, ctx), true);
  assert.equal(region.replaced, true);
  const [message, retry] = region.children;
  assert.equal(message.tag, 'p');
  assert.equal(message.attributes.role, 'alert');
  assert.match(message.textContent, /connection failed or the browser-side request timed out/);
  assert.equal(retry.tag, 'a');
  assert.equal(retry.href, '/de/corpus/concordance?term=Netzwerk');
  assert.equal(retry.className, 'button button--outline');
  assert.equal(retry.textContent, 'Retry Concordance lookup');
});

test('showVocabularyRecovery ignores other workflows, requests with a response and a missing region', () => {
  const doc = recoveryDoc('vocabulary-recovery', fakeRecoveryRegion());
  assert.equal(showVocabularyRecovery(doc, null), false);
  assert.equal(showVocabularyRecovery(doc, {}), false);
  assert.equal(showVocabularyRecovery(doc, { sourceElement: { closest: () => null } }), false);
  assert.equal(showVocabularyRecovery(doc, { ...workflowContext('#vocabulary-workflow', '/x'), response: {} }), false);
  assert.equal(showVocabularyRecovery(recoveryDoc('other', fakeRecoveryRegion()), workflowContext('#vocabulary-workflow', '/x')), false);
});

test('showVocabularyRecovery explains the failure and offers the attempted browse', () => {
  const region = fakeRecoveryRegion();
  const doc = recoveryDoc('vocabulary-recovery', region);
  const ctx = workflowContext('#vocabulary-workflow', '/books/fixture-book?q=haus&page=2');
  assert.equal(showVocabularyRecovery(doc, ctx), true);
  assert.equal(region.replaced, true);
  const [message, retry] = region.children;
  assert.equal(message.attributes.role, 'alert');
  assert.match(message.textContent, /previous results and URL are unchanged/);
  assert.equal(retry.href, '/books/fixture-book?q=haus&page=2');
  assert.equal(retry.className, undefined);
  assert.equal(retry.textContent, 'Retry Browse');
});

function fakeFocusable() {
  return {
    focused: false,
    scrolled: false,
    scrollOptions: null,
    focusOptions: null,
    focus(options) {
      this.focused = true;
      this.focusOptions = options;
    },
    scrollIntoView(options) {
      this.scrolled = true;
      this.scrollOptions = options;
    },
  };
}

function elementDoc(id, element) {
  return { getElementById: (wanted) => (wanted === id ? element : null) };
}

test('focusBookListAfterSwap ignores other targets', () => {
  const doc = elementDoc('vocabulary-results-heading', fakeFocusable());
  assert.equal(focusBookListAfterSwap(doc, {}), false);
  assert.equal(focusBookListAfterSwap(doc, { detail: { ctx: { target: { id: 'other' } } } }), false);
});

test('focusBookListAfterSwap focuses each list heading without scrolling', () => {
  for (const [target, headingID] of [
    ['vocabulary-browse-results', 'vocabulary-results-heading'],
    ['book-detail-lookups', 'book-detail-lookups-heading'],
    ['book-detail-highlights', 'book-detail-highlights-heading'],
    ['book-detail-reading-time', 'book-detail-reading-time-heading'],
  ]) {
    const heading = fakeFocusable();
    const doc = elementDoc(headingID, heading);
    assert.equal(focusBookListAfterSwap(doc, { detail: { ctx: { target: { id: target } } } }), true);
    assert.equal(heading.focused, true);
    assert.deepEqual(heading.focusOptions, { preventScroll: true });
    assert.equal(heading.scrolled, false);
  }
});

test('focusBookListAfterSwap does nothing without the heading', () => {
  const doc = elementDoc('missing', fakeFocusable());
  assert.equal(focusBookListAfterSwap(doc, { detail: { ctx: { target: { id: 'vocabulary-browse-results' } } } }), false);
});

function fakeNav(label, top) {
  return { getAttribute: (name) => (name === 'aria-label' ? label : null), getBoundingClientRect: () => ({ top }) };
}

function pagerSwap(targetID, nav) {
  return { detail: { ctx: { target: { id: targetID }, sourceElement: { closest: (selector) => (selector === 'nav[aria-label]' ? nav : null) } } } };
}

test('rememberBookListPager records where the used pager sat', () => {
  assert.deepEqual(rememberBookListPager(pagerSwap('book-detail-lookups', fakeNav('Lookup pages', 420))), { label: 'Lookup pages', top: 420 });
});

test('rememberBookListPager ignores other swaps and controls outside a pager', () => {
  assert.equal(rememberBookListPager({}), null);
  assert.equal(rememberBookListPager(pagerSwap('library-results', fakeNav('Pages', 1))), null);
  assert.equal(rememberBookListPager(pagerSwap('vocabulary-browse-results', null)), null);
});

test('keepBookListPagerInPlace scrolls the new pager back to where the old one sat', () => {
  const scrolled = [];
  const win = { scrollBy: (x, y) => scrolled.push([x, y]) };
  const doc = { querySelectorAll: () => [fakeNav('Highlight pages', 10), fakeNav('Word pages', 900)] };
  assert.equal(keepBookListPagerInPlace(doc, win, { label: 'Word pages', top: 300 }), true);
  assert.deepEqual(scrolled, [[0, 600]]);
  assert.equal(keepBookListPagerInPlace(doc, win, { label: 'Word pages', top: 900.4 }), true);
  assert.deepEqual(scrolled, [[0, 600]], 'a subpixel difference is left alone');
});

test('keepBookListPagerInPlace does nothing without a remembered or rendered pager', () => {
  const win = { scrollBy: () => assert.fail('no scroll expected') };
  assert.equal(keepBookListPagerInPlace({ querySelectorAll: () => [] }, win, null), false);
  assert.equal(keepBookListPagerInPlace({ querySelectorAll: () => [] }, win, { label: 'Word pages', top: 0 }), false);
});

test('dropBookListAutofocus removes autofocus from the list headings only', () => {
  const autofocused = () => {
    const attributes = new Set(['autofocus']);
    return { hasAttribute: (name) => attributes.has(name), removeAttribute: (name) => attributes.delete(name) };
  };
  const words = autofocused();
  const lookups = autofocused();
  lookups.removeAttribute('autofocus');
  const other = autofocused();
  const elements = { 'vocabulary-results-heading': words, 'book-detail-lookups-heading': lookups, other };
  const doc = { getElementById: (id) => elements[id] ?? null };
  assert.equal(dropBookListAutofocus(doc), 1);
  assert.equal(words.hasAttribute('autofocus'), false);
  assert.equal(other.hasAttribute('autofocus'), true);
  assert.equal(dropBookListAutofocus(doc), 0);
});

test('focusVocabularyResultsAfterHistoryRestore focuses the heading only on a Book page', () => {
  const heading = fakeFocusable();
  const doc = elementDoc('vocabulary-results-heading', heading);
  assert.equal(focusVocabularyResultsAfterHistoryRestore(doc, '/de/corpus/concordance'), false);
  assert.equal(focusVocabularyResultsAfterHistoryRestore(doc, '/books/fixture-book/deeper'), false);
  assert.equal(focusVocabularyResultsAfterHistoryRestore(doc, '/books/fixture-book'), true);
  assert.equal(heading.focused, true);
});

test('focusVocabularyResultsAfterHistoryRestore does nothing without the heading', () => {
  assert.equal(focusVocabularyResultsAfterHistoryRestore(elementDoc('missing', null), '/books/x'), false);
});

test('focusConcordanceSummaryAfterSwap focuses the summary for its workflow targets', () => {
  for (const id of ['concordance-workflow', 'concordance-results']) {
    const summary = fakeFocusable();
    const evt = { detail: { ctx: { target: { id } } } };
    assert.equal(focusConcordanceSummaryAfterSwap(elementDoc('concordance-summary', summary), evt), true);
    assert.equal(summary.focused, true);
  }
});

test('focusConcordanceSummaryAfterSwap ignores other swaps and a missing summary', () => {
  const doc = elementDoc('concordance-summary', fakeFocusable());
  assert.equal(focusConcordanceSummaryAfterSwap(doc, { detail: { ctx: { target: { id: 'other' } } } }), false);
  assert.equal(
    focusConcordanceSummaryAfterSwap(elementDoc('missing', null), {
      detail: { ctx: { target: { id: 'concordance-results' } } },
    }),
    false,
  );
});

test('focusVocabularyListAfterSwap focuses the results heading on a successful swap', () => {
  const heading = fakeFocusable();
  const doc = { getElementById: (id) => (id === 'vocabulary-results-heading' ? heading : null) };
  const evt = { detail: { ctx: { target: { id: 'vocabulary-workflow' } } } };
  assert.equal(focusVocabularyListAfterSwap(doc, evt), true);
  assert.equal(heading.focused, true);
  assert.deepEqual(heading.focusOptions, { preventScroll: true });
});

test('focusVocabularyListAfterSwap focuses the recovery region on a withheld state or error swap', () => {
  const recovery = fakeFocusable();
  const withheldDoc = { getElementById: (id) => (id === 'vocabulary-recovery' ? recovery : null) };
  assert.equal(focusVocabularyListAfterSwap(withheldDoc, { detail: { ctx: { target: { id: 'vocabulary-workflow' } } } }), true);
  assert.equal(recovery.focused, true);

  const errorRecovery = fakeFocusable();
  const errorDoc = { getElementById: (id) => (id === 'vocabulary-recovery' ? errorRecovery : null) };
  assert.equal(focusVocabularyListAfterSwap(errorDoc, { detail: { ctx: { target: { id: 'vocabulary-recovery' } } } }), true);
  assert.equal(errorRecovery.focused, true);
});

test('focusVocabularyListAfterSwap ignores other swaps and missing targets', () => {
  const heading = fakeFocusable();
  const doc = elementDoc('vocabulary-results-heading', heading);
  assert.equal(focusVocabularyListAfterSwap(doc, {}), false);
  assert.equal(focusVocabularyListAfterSwap(doc, { detail: { ctx: { target: { id: 'other' } } } }), false);
  assert.equal(focusVocabularyListAfterSwap(elementDoc('missing', null), { detail: { ctx: { target: { id: 'vocabulary-workflow' } } } }), false);
  assert.equal(focusVocabularyListAfterSwap(elementDoc('missing', null), { detail: { ctx: { target: { id: 'vocabulary-recovery' } } } }), false);
  assert.equal(heading.focused, false);
});

test('focusConcordanceSummaryAfterHistoryRestore focuses the summary on a Concordance path', () => {
  const summary = fakeFocusable();
  assert.equal(focusConcordanceSummaryAfterHistoryRestore(elementDoc('concordance-summary', summary), '/de/corpus/concordance'), true);
  assert.equal(summary.focused, true);
});

test('focusConcordanceSummaryAfterHistoryRestore ignores other paths and a missing summary', () => {
  const doc = elementDoc('concordance-summary', fakeFocusable());
  assert.equal(focusConcordanceSummaryAfterHistoryRestore(doc, '/de/books'), false);
  assert.equal(focusConcordanceSummaryAfterHistoryRestore(elementDoc('missing', null), '/de/corpus/concordance'), false);
});

test('isConcordancePath matches Concordance and its corpus base only', () => {
  assert.equal(isConcordancePath('/de/corpus/concordance'), true);
  assert.equal(isConcordancePath('/de/corpus/concordance/'), true);
  assert.equal(isConcordancePath('/de/corpus'), true);
  assert.equal(isConcordancePath('/de/corpus/other'), false);
  assert.equal(isConcordancePath('/de/books'), false);
});

function fakeWindow(pathname, search = '') {
  return { location: { pathname, search } };
}

test('focusConcordanceSummaryForMissingReturnTarget focuses the summary for a missing target', () => {
  const summary = fakeFocusable();
  const doc = elementDoc('concordance-summary', summary);
  assert.equal(focusConcordanceSummaryForMissingReturnTarget(doc, fakeWindow('/de/corpus/concordance', '?focus=occurrence-missing')), true);
  assert.equal(summary.focused, true);
});

test('focusConcordanceSummaryForMissingReturnTarget leaves a present target and other pages alone', () => {
  const summary = fakeFocusable();
  const present = fakeFocusable();
  const doc = {
    getElementById: (id) => (id === 'occurrence-present' ? present : summary),
  };
  assert.equal(focusConcordanceSummaryForMissingReturnTarget(doc, fakeWindow('/de/corpus/concordance', '?focus=occurrence-present')), false);
  assert.equal(summary.focused, false);
  assert.equal(focusConcordanceSummaryForMissingReturnTarget(doc, fakeWindow('/de/corpus/concordance')), false);
  assert.equal(focusConcordanceSummaryForMissingReturnTarget(doc, fakeWindow('/de/books', '?focus=missing')), false);
  assert.equal(focusConcordanceSummaryForMissingReturnTarget(elementDoc('missing', null), fakeWindow('/de/corpus/concordance', '?focus=x')), false);
});

function fakeFocusRegion(id, focusID, { contains = () => false } = {}) {
  const region = {
    id,
    focusID,
    focusTarget: fakeFocusable(),
    removedFocusID: false,
    contains(node) {
      return contains(node);
    },
    getAttribute: () => null,
  };
  region.dataset = new Proxy(focusID == null ? {} : { focusId: focusID }, {
    deleteProperty(target, key) {
      if (key === 'focusId') region.removedFocusID = true;
      return delete target[key];
    },
  });
  return region;
}

function regionDoc(regions, targets = {}, queryResults = {}) {
  return {
    getElementById(id) {
      for (const region of regions) {
        if (region.id === id) return region;
        if (region.focusID === id) return region.focusTarget;
      }
      return targets[id] ?? null;
    },
    querySelector(selector) {
      return queryResults[selector] ?? null;
    },
  };
}

function fakeSource({ id = 'elsewhere', hxTarget = null, focusResults = null } = {}) {
  const attributes = { 'hx-target': hxTarget };
  return {
    id,
    dataset: focusResults == null ? {} : { focusResults },
    getAttribute: (name) => attributes[name] ?? null,
  };
}

test('install restores the Book list pager after later swap listeners change the layout', async () => {
  const scrolled = [];
  const doc = listenerDoc();
  const win = listenerWindow();
  win.scrollBy = (x, y) => scrolled.push([x, y]);
  const heading = {
    focused: false,
    focus(options) {
      this.focused = true;
      this.focusOptions = options;
    },
  };
  let navTop = 200;
  const nav = {
    getAttribute: (name) => (name === 'aria-label' ? 'Word pages' : null),
    getBoundingClientRect: () => ({ top: navTop }),
  };
  doc.getElementById = (id) => (id === 'vocabulary-results-heading' ? heading : null);
  doc.querySelectorAll = (selector) => (selector === 'nav[aria-label]' ? [nav] : []);
  install(doc, win);
  const usedPager = fakeNav('Word pages', 300);
  const ctx = {
    target: { id: 'vocabulary-browse-results' },
    sourceElement: { closest: (selector) => (selector === 'nav[aria-label]' ? usedPager : null) },
  };
  doc.listeners.get('htmx:before:swap')[0]({ detail: { ctx } });
  doc.listeners.get('htmx:after:swap')[0]({ detail: { ctx } });
  navTop = 252;
  assert.deepEqual(scrolled, [], 'the pager waits for other swap listeners to settle the layout');
  await Promise.resolve();
  assert.deepEqual(scrolled, [[0, -48]]);
  assert.equal(heading.focused, true);
  assert.deepEqual(heading.focusOptions, { preventScroll: true });
});

test('restoreRegionFocus focuses every region that asked for it after a swap', () => {
  const goal = fakeFocusRegion('primary-goal-section', 'goal-heading');
  const library = fakeFocusRegion('library-results', 'library-books-heading');
  assert.equal(restoreRegionFocus(regionDoc([goal, library]), {}), 2);
  assert.equal(goal.focusTarget.focused, true);
  assert.equal(library.focusTarget.focused, true);
  assert.equal(goal.removedFocusID, true);
  assert.equal(library.removedFocusID, true);
});

test('restoreRegionFocus skips regions that are absent or asked for nothing', () => {
  const quiet = fakeFocusRegion('library-results', null);
  assert.equal(restoreRegionFocus(regionDoc([quiet]), {}), 0);
  assert.equal(quiet.removedFocusID, false);
  assert.equal(restoreRegionFocus(regionDoc([]), {}), 0);
});

test('restoreRegionFocus drops a request from elsewhere without moving focus', () => {
  const region = fakeFocusRegion('library-results', 'library-books-heading');
  const evt = { detail: { ctx: { sourceElement: fakeSource() } } };
  assert.equal(restoreRegionFocus(regionDoc([region]), evt), 0);
  assert.equal(region.focusTarget.focused, false);
  assert.equal(region.removedFocusID, true);
});

test('restoreRegionFocus honours data-focus-results from a control outside the region', () => {
  const region = fakeFocusRegion('library-results', 'library-books-heading');
  const evt = { detail: { ctx: { sourceElement: fakeSource({ focusResults: 'true' }) } } };
  assert.equal(restoreRegionFocus(regionDoc([region]), evt), 1);
  assert.equal(region.focusTarget.focused, true);
});

test('restoreRegionFocus trusts a request whose source is inside the region', () => {
  const source = fakeSource();
  const region = fakeFocusRegion('primary-goal-section', 'goal-heading', { contains: (node) => node === source });
  const evt = { detail: { ctx: { sourceElement: source } } };
  assert.equal(restoreRegionFocus(regionDoc([region]), evt), 1);
  assert.equal(region.focusTarget.focused, true);
});

test('restoreRegionFocus trusts a source that names or is the region', () => {
  const named = fakeFocusRegion('library-results', 'library-books-heading');
  const namedEvt = { detail: { ctx: { sourceElement: fakeSource({ id: 'library-results' }) } } };
  assert.equal(restoreRegionFocus(regionDoc([named]), namedEvt), 1);
  assert.equal(named.focusTarget.focused, true);

  const itself = fakeFocusRegion('library-results', 'library-books-heading');
  const itselfEvt = { detail: { ctx: { sourceElement: itself } } };
  assert.equal(restoreRegionFocus(regionDoc([itself]), itselfEvt), 1);
  assert.equal(itself.focusTarget.focused, true);
});

test('restoreRegionFocus trusts an hx-target that names or lands in the region', () => {
  const named = fakeFocusRegion('library-results', 'library-books-heading');
  const namedEvt = { detail: { ctx: { sourceElement: fakeSource({ hxTarget: '#library-results' }) } } };
  assert.equal(restoreRegionFocus(regionDoc([named]), namedEvt), 1);
  assert.equal(named.focusTarget.focused, true);

  const contained = fakeFocusRegion('library-results', 'library-books-heading');
  const child = {};
  contained.contains = (node) => node === child;
  const containedEvt = { detail: { ctx: { sourceElement: fakeSource({ hxTarget: '#inside' }) } } };
  assert.equal(restoreRegionFocus(regionDoc([contained], {}, { '#inside': child }), containedEvt), 1);
  assert.equal(contained.focusTarget.focused, true);
});

test('restoreRegionFocus trusts a swapped target inside the region', () => {
  const region = fakeFocusRegion('primary-goal-section', 'goal-heading');
  const child = {};
  region.contains = (node) => node === child;
  const evt = { detail: { ctx: { target: child, sourceElement: fakeSource() } } };
  assert.equal(restoreRegionFocus(regionDoc([region]), evt), 1);
  assert.equal(region.focusTarget.focused, true);
});

test('restoreRegionFocus keeps focus in place when the target is gone', () => {
  const region = fakeFocusRegion('primary-goal-section', 'goal-heading');
  const doc = {
    getElementById: (id) => (id === 'primary-goal-section' ? region : null),
    querySelector: () => null,
  };
  assert.equal(restoreRegionFocus(doc, {}), 1);
  assert.equal(region.focusTarget.focused, false);
  assert.equal(region.removedFocusID, true);
});

function listenerDoc() {
  const listeners = new Map();
  return {
    listeners,
    activeElement: null,
    addEventListener(type, listener) {
      const registered = listeners.get(type) ?? [];
      registered.push(listener);
      listeners.set(type, registered);
    },
    getElementById: () => null,
    querySelectorAll: () => [],
    querySelector: () => null,
  };
}

function listenerWindow(pathname = '/') {
  const listeners = new Map();
  return {
    listeners,
    location: { pathname, search: '' },
    addEventListener(type, listener) {
      const registered = listeners.get(type) ?? [];
      registered.push(listener);
      listeners.set(type, registered);
    },
  };
}

test('install wires every listener and the globals the markup calls', () => {
  const doc = listenerDoc();
  const win = listenerWindow();
  install(doc, win);
  for (const type of [
    'submit',
    'keydown',
    'click',
    'htmx:before:swap',
    'htmx:after:settle',
    'htmx:after:swap',
    'htmx:after:history:restore',
    'DOMContentLoaded',
  ]) {
    assert.ok(doc.listeners.has(type), `missing ${type} listener`);
  }
  assert.equal(doc.listeners.get('htmx:after:swap').length, 4);
  assert.equal(doc.listeners.get('htmx:after:history:restore').length, 2);
  assert.ok(win.listeners.has('pageshow'));
  assert.equal(win.escapeHtml('&'), '&amp;');
  assert.equal(typeof win.showConcordanceNetworkRecovery, 'function');
  assert.equal(typeof win.showVocabularyNetworkRecovery, 'function');
  for (const registered of doc.listeners.values()) {
    for (const listener of registered) listener({});
  }
  for (const registered of win.listeners.values()) {
    for (const listener of registered) listener({});
  }
  win.showConcordanceNetworkRecovery(null);
  win.showVocabularyNetworkRecovery(null);
});

test('escapeHtml escapes the characters that can end markup', () => {
  assert.equal(escapeHtml('&<>"\''), '&amp;&lt;&gt;&quot;&#39;');
  assert.equal(escapeHtml(42), '42');
});

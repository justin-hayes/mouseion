// Shell layout enhancements, loaded on every page: HTML escaping for markup
// assembled from strings, the Reading-acquire submit state, the header and
// activity disclosure menus, Concordance and Vocabulary network recovery, and
// focus restoration after htmx swaps and history navigation.
//
// Everything here is progressive enhancement: without JavaScript the native
// disclosures, links and server-rendered results already work.
//
// The layout loads this as a classic script in <head>, like the inline script it
// replaced: it runs while the head is parsed, before the deferred htmx bundle
// executes. When loaded by Node (the unit tests in internal/webapp/static/test),
// it exports its functions so fakes can drive it.
((browserDocument, browserWindow) => {
  const ESCAPES = {
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;',
  };

  // escapeHtml escapes the characters that can end an HTML attribute or tag
  // when a string is interpolated into markup.
  function escapeHtml(value) {
    return String(value).replace(/[&<>"']/g, (character) => ESCAPES[character]);
  }

  // markAcquireSubmitting disables the submit button of an enhanced
  // add-to-Reading form while its request is in flight.
  function markAcquireSubmitting(evt) {
    const form = evt.target?.closest?.('form[data-acquire]');
    if (!form) return false;
    const button = form.querySelector('button[type="submit"]');
    if (!button) return false;
    button.disabled = true;
    button.setAttribute('aria-busy', 'true');
    button.textContent = 'Adding to Reading…';
    return true;
  }

  // The account menu, the background activity popover, each Book's actions
  // menu and the Vocabulary Books panel are native disclosures. Escape and a
  // click elsewhere also close them, and Escape returns focus to the summary.
  function openMenus(doc) {
    return doc.querySelectorAll('.site-header__account[open], .activity-popover[open], .row-menu[open], .vocabulary-books[open]');
  }

  function closeMenusOnEscape(doc, evt) {
    if (evt.key !== 'Escape') return false;
    for (const menu of openMenus(doc)) {
      const focused = menu.contains(doc.activeElement);
      menu.removeAttribute('open');
      if (focused) menu.querySelector('summary').focus();
    }
    return true;
  }

  function closeMenusOnOutsideClick(doc, evt) {
    for (const menu of openMenus(doc)) {
      if (menu.contains(evt.target)) continue;
      // A submit button in the menu's own form submits the menu's fields
      // (the Vocabulary filter's Search applies ticked Books); closing the
      // disclosure first would drop them from the submission.
      const submit = evt.target?.closest?.('button[type="submit"], input[type="submit"]');
      if (submit && menu.closest?.('form')?.contains(evt.target)) continue;
      menu.removeAttribute('open');
    }
  }

  // renderRecovery replaces a workflow's recovery region with an explanation
  // and a link to the attempted request.
  function renderRecovery(doc, regionID, messageText, request, retryText, retryClass) {
    const recovery = doc.getElementById(regionID);
    if (!recovery) return false;
    recovery.replaceChildren();
    const message = doc.createElement('p');
    message.setAttribute('role', 'alert');
    message.textContent = messageText;
    const retry = doc.createElement('a');
    retry.href = request.action;
    if (retryClass) retry.className = retryClass;
    retry.textContent = retryText;
    recovery.append(message, retry);
    return true;
  }

  // isFailedWorkflowResponse reports whether ctx belongs to the given workflow
  // and the request produced no response.
  function isFailedWorkflowResponse(ctx, workflowID) {
    return Boolean(ctx?.sourceElement?.closest(workflowID)) && !ctx.response;
  }

  function showConcordanceRecovery(doc, ctx) {
    if (!isFailedWorkflowResponse(ctx, '#concordance-workflow')) return false;
    return renderRecovery(
      doc,
      'concordance-recovery',
      'Concordance received no response because the connection failed or the browser-side request timed out. Your current results and URL are unchanged. Retry the attempted search.',
      ctx.request,
      'Retry Concordance lookup',
      'button button--outline',
    );
  }

  function showVocabularyRecovery(doc, ctx) {
    if (!isFailedWorkflowResponse(ctx, '#vocabulary-workflow')) return false;
    return renderRecovery(
      doc,
      'vocabulary-recovery',
      'Browse received no response. The previous results and URL are unchanged. Retry the attempted search.',
      ctx.request,
      'Retry Browse',
    );
  }

  function isConcordancePath(pathname) {
    return /^\/[A-Za-z]{2,3}\/corpus(\/concordance(\/|$)|$)/.test(pathname);
  }

  function focusElement(doc, id) {
    const element = doc.getElementById(id);
    if (!element) return false;
    element.focus();
    return true;
  }

  // The Book detail lists htmx pages in place, by the section it swaps, and
  // the heading each one focuses afterwards.
  const BOOK_LIST_HEADINGS = {
    'vocabulary-browse-results': 'vocabulary-results-heading',
    'book-detail-lookups': 'book-detail-lookups-heading',
    'book-detail-highlights': 'book-detail-highlights-heading',
    'book-detail-reading-time': 'book-detail-reading-time-heading',
  };

  // After htmx swaps a Book detail list, focus moves to the list's heading
  // without scrolling; keepBookListPagerInPlace decides what stays on screen.
  function focusBookListAfterSwap(doc, evt) {
    const headingID = BOOK_LIST_HEADINGS[evt.detail?.ctx?.target?.id];
    if (!headingID) return false;
    const heading = doc.getElementById(headingID);
    if (!heading) return false;
    heading.focus({ preventScroll: true });
    return true;
  }

  // Where the pager the learner used sat on screen before htmx swapped its
  // Book detail list, by its label, or null when the swap came from elsewhere.
  function rememberBookListPager(evt) {
    const ctx = evt.detail?.ctx;
    if (!BOOK_LIST_HEADINGS[ctx?.target?.id]) return null;
    const nav = ctx.sourceElement?.closest?.('nav[aria-label]');
    if (!nav) return null;
    return { label: nav.getAttribute('aria-label'), top: nav.getBoundingClientRect().top };
  }

  // After the swap, the new page's pager is scrolled back to where the old one
  // sat, so the learner can keep paging without chasing it. The browser's own
  // scroll anchoring does not do this reliably: the rows it anchors to are
  // replaced. At either end of the page's scroll range the browser clamps it.
  function keepBookListPagerInPlace(doc, win, pager) {
    if (!pager) return false;
    const nav = Array.from(doc.querySelectorAll('nav[aria-label]')).find((element) => element.getAttribute('aria-label') === pager.label);
    if (!nav) return false;
    const shift = nav.getBoundingClientRect().top - pager.top;
    if (Math.abs(shift) >= 1) win.scrollBy(0, shift);
    return true;
  }

  // A Book detail list's heading carries autofocus for a full-page response.
  // htmx focuses a swapped autofocus element itself, scrolling it into view,
  // before htmx:after:swap; dropping the attribute when the swap settles leaves
  // focus to focusBookListAfterSwap.
  function dropBookListAutofocus(doc) {
    let dropped = 0;
    for (const headingID of Object.values(BOOK_LIST_HEADINGS)) {
      const heading = doc.getElementById(headingID);
      if (!heading?.hasAttribute('autofocus')) continue;
      heading.removeAttribute('autofocus');
      dropped += 1;
    }
    return dropped;
  }

  function focusVocabularyResultsAfterHistoryRestore(doc, pathname) {
    if (!/^\/books\/[^/]+$/.test(pathname)) return false;
    return focusElement(doc, 'vocabulary-results-heading');
  }

  function focusConcordanceSummaryAfterSwap(doc, evt) {
    const targetID = evt.detail?.ctx?.target?.id;
    if (targetID !== 'concordance-workflow' && targetID !== 'concordance-results') return false;
    return focusElement(doc, 'concordance-summary');
  }

  // After a successful Vocabulary swap focus the results heading; a withheld
  // or error state has no heading and focuses the recovery region instead.
  function focusVocabularyListAfterSwap(doc, evt) {
    const targetID = evt.detail?.ctx?.target?.id;
    if (targetID !== 'vocabulary-workflow' && targetID !== 'vocabulary-recovery') return false;
    const target = doc.getElementById(targetID === 'vocabulary-workflow' ? 'vocabulary-results-heading' : 'vocabulary-recovery');
    const fallback = targetID === 'vocabulary-workflow' ? doc.getElementById('vocabulary-recovery') : null;
    const element = target ?? fallback;
    if (!element) return false;
    element.focus({ preventScroll: true });
    return true;
  }

  function focusConcordanceSummaryAfterHistoryRestore(doc, pathname) {
    if (!isConcordancePath(pathname)) return false;
    return focusElement(doc, 'concordance-summary');
  }

  function focusConcordanceSummaryForMissingReturnTarget(doc, win) {
    if (!isConcordancePath(win.location.pathname)) return false;
    const target = new URLSearchParams(win.location.search).get('focus');
    if (!target || doc.getElementById(target)) return false;
    return focusElement(doc, 'concordance-summary');
  }

  // requestTargetsRegion reports whether the htmx request came from the region
  // or swapped content inside it.
  function requestTargetsRegion(doc, region, id, source, swappedTarget) {
    const targetSelector = source?.getAttribute('hx-target');
    const target = targetSelector ? doc.querySelector(targetSelector) : null;
    return (
      Boolean(source) &&
      (source === region ||
        source.id === id ||
        source.getAttribute('hx-target') === `#${id}` ||
        (target && region.contains(target)) ||
        (swappedTarget && region.contains(swappedTarget)))
    );
  }

  // After an htmx swap, a region that asked for focus with data-focus-id
  // focuses it, unless the request came from somewhere else on the page.
  function restoreRegionFocus(doc, evt) {
    const ctx = evt.detail?.ctx;
    const swappedTarget = ctx?.target;
    const source = ctx?.sourceElement;
    let restored = 0;
    for (const id of ['primary-goal-section', 'library-results']) {
      const region = doc.getElementById(id);
      if (!region) continue;
      const focusID = region.dataset.focusId;
      if (!focusID) continue;
      if (source && !requestTargetsRegion(doc, region, id, source, swappedTarget) && !region.contains(source) && source.dataset.focusResults !== 'true') {
        delete region.dataset.focusId;
        continue;
      }
      const focusTarget = doc.getElementById(focusID);
      if (focusTarget) focusTarget.focus();
      delete region.dataset.focusId;
      restored += 1;
    }
    return restored;
  }

  function install(doc, win) {
    doc.addEventListener('submit', (evt) => {
      markAcquireSubmitting(evt);
    });
    doc.addEventListener('keydown', (evt) => {
      closeMenusOnEscape(doc, evt);
    });
    doc.addEventListener('click', (evt) => {
      closeMenusOnOutsideClick(doc, evt);
    });
    let bookListPager = null;
    doc.addEventListener('htmx:before:swap', (evt) => {
      bookListPager = rememberBookListPager(evt);
    });
    doc.addEventListener('htmx:after:settle', () => {
      dropBookListAutofocus(doc);
    });
    doc.addEventListener('htmx:after:swap', (evt) => {
      focusBookListAfterSwap(doc, evt);
      const pager = bookListPager;
      bookListPager = null;
      // Measure after every htmx:after:swap listener has run: book.js reveals
      // the select-page control here, which can change the bulk bar's height
      // and move the pager beneath it.
      if (pager) queueMicrotask(() => keepBookListPagerInPlace(doc, win, pager));
    });
    doc.addEventListener('htmx:after:history:restore', () => {
      focusVocabularyResultsAfterHistoryRestore(doc, win.location.pathname);
    });
    doc.addEventListener('htmx:after:swap', (evt) => {
      focusConcordanceSummaryAfterSwap(doc, evt);
    });
    doc.addEventListener('htmx:after:swap', (evt) => {
      focusVocabularyListAfterSwap(doc, evt);
    });
    doc.addEventListener('htmx:after:history:restore', () => {
      focusConcordanceSummaryAfterHistoryRestore(doc, win.location.pathname);
    });
    doc.addEventListener('DOMContentLoaded', () => {
      focusConcordanceSummaryForMissingReturnTarget(doc, win);
    });
    win.addEventListener('pageshow', () => {
      focusConcordanceSummaryForMissingReturnTarget(doc, win);
    });
    doc.addEventListener('htmx:after:swap', (evt) => {
      restoreRegionFocus(doc, evt);
    });
    // Attributes in the server-rendered markup call these by name.
    win.escapeHtml = escapeHtml;
    win.showConcordanceNetworkRecovery = (ctx) => {
      showConcordanceRecovery(doc, ctx);
    };
    win.showVocabularyNetworkRecovery = (ctx) => {
      showVocabularyRecovery(doc, ctx);
    };
  }

  if (browserDocument) install(browserDocument, browserWindow);
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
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
    };
  }
})(typeof document === 'undefined' ? null : document, globalThis.window ?? null);

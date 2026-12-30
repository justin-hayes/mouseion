// Shared list enhancements for Book detail's paged lists, Vocabulary and the
// held-items page. Everything here is optional: without JavaScript each compact
// word row opens with its own disclosure, the bulk form's row checkboxes and
// both action buttons still post, every list's links already carry the other
// lists' parameters, and the select-page checkbox is absent. The Vocabulary
// filter applies only with Search, so moving through its controls never moves
// focus or sends a request.
((browserDocument, computedStyle, browserLocation) => {
  // On compact screens a word row is one line that expands on tap. A tap on
  // the row outside its links and controls toggles the row's disclosure, so
  // the whole row is the target, not only the chevron.
  function toggleRow(evt, style) {
    const target = evt.target;
    if (!target?.closest) return false;
    const row = target.closest('tr[data-book-word]');
    if (!row || target.closest('a, button, input, select, summary, form, details')) return false;
    const toggle = row.querySelector('details[data-book-word-toggle]');
    if (!toggle || style(toggle.parentElement).display === 'none') return false;
    toggle.open = !toggle.open;
    return true;
  }

  // Wide screens show the side column's Linked documents and Analysis in
  // place. ::details-content forces the closed disclosure's body to show in
  // engines that implement it, but some report support without honouring it,
  // so the disclosure is also opened while the screen is wide.
  function openSideWhenWide(doc, media) {
    const side = doc.getElementById?.('book-side-more');
    if (!side || !media) return;
    const rendered = side.open;
    const compact = media('(max-width: 767px)');
    function sync() {
      side.open = compact.matches ? rendered : true;
    }
    sync();
    if (compact.addEventListener) compact.addEventListener('change', sync);
  }

  // The query parameters each paged list owns, as in book_detail_lists.go.
  const LIST_PARAMS = {
    lookups: ['lookups'],
    highlights: ['highlights'],
    'reading-days': ['reading_days'],
  };

  function carriedParams(list) {
    return Object.keys(LIST_PARAMS)
      .filter((name) => name !== list)
      .flatMap((name) => LIST_PARAMS[name]);
  }

  function carryInto(address, keys, current, base) {
    const url = new URL(address, base);
    for (const key of keys) {
      url.searchParams.delete(key);
      for (const value of current.getAll(key)) url.searchParams.append(key, value);
    }
    return url.pathname + url.search + url.hash;
  }

  function onThisPage(address, loc) {
    return new URL(address || '', loc.href).pathname === loc.pathname;
  }

  function syncLink(link, keys, current, loc) {
    link.setAttribute('href', carryInto(link.getAttribute('href'), keys, current, loc.href));
    if (link.hasAttribute('hx-get')) link.setAttribute('hx-get', carryInto(link.getAttribute('hx-get'), keys, current, loc.href));
  }

  // Every link of a paged list carries the other lists' parameters, rendered
  // from the address the page loaded at. After htmx pages one list in place
  // and pushes the new address, the other lists' links would carry the old
  // one, so they take the carried parameters from the current address instead.
  // Links to other pages are left alone.
  function syncCarriedParams(doc, loc) {
    const current = new URLSearchParams(loc.search);
    let synced = 0;
    for (const region of doc.querySelectorAll('[data-book-list]')) {
      const keys = carriedParams(region.dataset.bookList);
      const links = Array.from(region.querySelectorAll('a[href]:not([href^="#"])')).filter((link) => onThisPage(link.getAttribute('href'), loc));
      for (const link of links) syncLink(link, keys, current, loc);
      synced += links.length;
    }
    return synced;
  }

  // The select-page checkbox ships hidden and works only with JavaScript: it
  // checks or clears every row checkbox of the current page's word list, or as
  // many as the region's data-select-page-limit allows (the held page's
  // unpaged Marked known words list selects its first 25 rows).
  function revealSelectPage(doc) {
    const labels = doc.querySelectorAll?.('[data-book-select-page]') ?? [];
    let revealed = 0;
    for (const label of labels) {
      label.hidden = false;
      revealed++;
    }
    return revealed;
  }

  function rowBoxes(region) {
    const boxes = Array.from(region.querySelectorAll?.('input[data-book-word-select]') ?? []);
    const limit = Number.parseInt(region.dataset?.selectPageLimit ?? '', 10);
    return Number.isInteger(limit) && limit > 0 ? boxes.slice(0, limit) : boxes;
  }

  function selectPageRows(input, checked) {
    const region = input?.closest?.('[data-select-page-region]');
    if (!region?.querySelectorAll) return 0;
    const rows = rowBoxes(region);
    for (const box of rows) box.checked = checked;
    return rows.length;
  }

  // A region whose bulk bar carries the data-book-bulk-track marker hides the
  // bar while nothing is ticked, shows "N selected" in its polite status count,
  // and keeps both select-page checkboxes in step with the page's row boxes.
  // The status stays an empty live region before the first selection.
  // Regions without the marker (the held page) keep their bar always visible.
  function syncSelectPage(region, total, selected) {
    for (const box of region.querySelectorAll('[data-book-select-page-checkbox]')) {
      box.checked = total > 0 && selected === total;
      box.indeterminate = selected > 0 && selected < total;
    }
  }

  function updateBulkStatus(bar, selected) {
    const count = bar.querySelector?.('[data-book-bulk-count]');
    if (count) count.textContent = selected === 0 ? '' : `${selected} selected`;
  }

  function setBulkBarHidden(bar, hidden) {
    const actions = bar.querySelector?.('form');
    if (actions) {
      actions.hidden = hidden;
      return;
    }
    bar.hidden = hidden;
  }

  function refreshBulkBar(bar, doc) {
    const region = bar?.closest?.('[data-select-page-region]');
    if (!region?.querySelectorAll) return false;
    const boxes = rowBoxes(region);
    const selected = boxes.filter((box) => box.checked).length;
    syncSelectPage(region, boxes.length, selected);
    updateBulkStatus(bar, selected);
    const barHidden = selected === 0;
    const focusInside = Boolean(doc.activeElement && bar.contains?.(doc.activeElement));
    setBulkBarHidden(bar, barHidden);
    if (barHidden && focusInside) doc.getElementById?.('vocabulary-results-heading')?.focus?.();
    return true;
  }

  function refreshBulkBars(doc) {
    const bars = doc.querySelectorAll?.('[data-book-bulk-track]') ?? [];
    let refreshed = 0;
    for (const bar of bars) {
      if (refreshBulkBar(bar, doc)) refreshed++;
    }
    return refreshed;
  }

  function install(doc, style, loc) {
    doc.addEventListener('click', (evt) => {
      toggleRow(evt, style);
    });
    doc.addEventListener('change', (evt) => {
      const target = evt.target;
      if (target?.matches?.('[data-book-select-page-checkbox]')) {
        selectPageRows(target, target.checked);
        refreshBulkBars(doc);
        return;
      }
      if (target?.matches?.('input[data-book-word-select]')) refreshBulkBars(doc);
    });
    revealSelectPage(doc);
    refreshBulkBars(doc);
    if (loc) {
      for (const type of ['htmx:after:swap', 'htmx:after:history:restore']) {
        doc.addEventListener(type, () => {
          syncCarriedParams(doc, loc);
          revealSelectPage(doc);
          refreshBulkBars(doc);
        });
      }
    }
    const pageTarget = doc.defaultView?.addEventListener ? doc.defaultView : doc;
    pageTarget.addEventListener?.('pageshow', () => {
      revealSelectPage(doc);
      refreshBulkBars(doc);
    });
    openSideWhenWide(doc, typeof matchMedia === 'undefined' ? null : matchMedia);
  }

  if (browserDocument) install(browserDocument, computedStyle, browserLocation);
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
      install: install,
      toggleRow: toggleRow,
      openSideWhenWide: openSideWhenWide,
      syncCarriedParams: syncCarriedParams,
      revealSelectPage: revealSelectPage,
      selectPageRows: selectPageRows,
      refreshBulkBars: refreshBulkBars,
    };
  }
})(
  typeof document === 'undefined' ? null : document,
  typeof getComputedStyle === 'undefined' ? null : getComputedStyle,
  typeof location === 'undefined' ? null : location,
);

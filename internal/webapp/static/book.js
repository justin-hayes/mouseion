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

  function syncForm(doc, form, keys, current) {
    for (const input of form.querySelectorAll('input[data-carried]')) input.remove();
    const submit = form.querySelector('button[type="submit"]');
    for (const key of keys) {
      for (const value of current.getAll(key)) {
        const carried = doc.createElement('input');
        carried.type = 'hidden';
        carried.name = key;
        carried.value = value;
        carried.dataset.carried = '';
        if (submit) submit.before(carried);
        else form.append(carried);
      }
    }
  }

  // Every link, GET form and posting form's return address of a paged list
  // carries the other lists' parameters, rendered from the address the page
  // loaded at. After htmx pages one list in place and pushes the new address,
  // the other lists' links and forms would carry the old one, so they take the
  // carried parameters from the current address instead: a Mark as known or
  // Unmark returns to the other lists' pages the learner sees. Links and forms
  // to other pages are left alone.
  function syncCarriedParams(doc, loc) {
    const current = new URLSearchParams(loc.search);
    let synced = 0;
    for (const region of doc.querySelectorAll('[data-book-list]')) {
      const keys = carriedParams(region.dataset.bookList);
      const links = Array.from(region.querySelectorAll('a[href]:not([href^="#"])')).filter((link) => onThisPage(link.getAttribute('href'), loc));
      const forms = Array.from(region.querySelectorAll('form[method="get"]')).filter((form) => onThisPage(form.getAttribute('action'), loc));
      const backs = Array.from(region.querySelectorAll('input[data-book-list-back]')).filter((input) => onThisPage(input.value, loc));
      for (const link of links) syncLink(link, keys, current, loc);
      for (const form of forms) syncForm(doc, form, keys, current);
      for (const input of backs) input.value = carryInto(input.value, keys, current, loc.href);
      synced += links.length + forms.length + backs.length;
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

  function selectPageRows(input, checked) {
    const region = input?.closest?.('[data-select-page-region]');
    if (!region?.querySelectorAll) return 0;
    const boxes = Array.from(region.querySelectorAll('input[data-book-word-select]'));
    const limit = Number.parseInt(region.dataset?.selectPageLimit ?? '', 10);
    const rows = Number.isInteger(limit) && limit > 0 ? boxes.slice(0, limit) : boxes;
    for (const box of rows) box.checked = checked;
    return rows.length;
  }

  function install(doc, style, loc) {
    doc.documentElement?.classList?.add('has-book-bulk');
    doc.addEventListener('click', (evt) => {
      toggleRow(evt, style);
    });
    doc.addEventListener('change', (evt) => {
      const target = evt.target;
      if (!target?.matches?.('[data-book-select-page-checkbox]')) return;
      selectPageRows(target, target.checked);
    });
    revealSelectPage(doc);
    if (loc) {
      for (const type of ['htmx:after:swap', 'htmx:after:history:restore']) {
        doc.addEventListener(type, () => {
          syncCarriedParams(doc, loc);
          revealSelectPage(doc);
        });
      }
    }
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
    };
  }
})(
  typeof document === 'undefined' ? null : document,
  typeof getComputedStyle === 'undefined' ? null : getComputedStyle,
  typeof location === 'undefined' ? null : location,
);

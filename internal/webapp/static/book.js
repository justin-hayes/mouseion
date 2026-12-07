// Book detail enhancements. Everything here is optional: without JavaScript
// each compact word row opens with its own disclosure. The word filter applies
// only with Search, so moving through the Study state options never moves
// focus or sends a request.
(function (browserDocument, computedStyle) {
  // On compact screens a word row is one line that expands on tap. A tap on
  // the row outside its links and controls toggles the row's disclosure, so
  // the whole row is the target, not only the chevron.
  function toggleRow(evt, style) {
    var target = evt.target;
    if (!target?.closest) return false;
    var row = target.closest('tr[data-book-word]');
    if (!row || target.closest('a, button, input, select, summary, form, details')) return false;
    var toggle = row.querySelector('details[data-book-word-toggle]');
    if (!toggle || style(toggle.parentElement).display === 'none') return false;
    toggle.open = !toggle.open;
    return true;
  }

  // Wide screens show the side column's Linked documents and Analysis in
  // place. ::details-content forces the closed disclosure's body to show in
  // engines that implement it, but some report support without honouring it,
  // so the disclosure is also opened while the screen is wide.
  function openSideWhenWide(doc, media) {
    var side = doc.getElementById && doc.getElementById('book-side-more');
    if (!side || !media) return;
    var rendered = side.open;
    var compact = media('(max-width: 767px)');
    function sync() {
      side.open = compact.matches ? rendered : true;
    }
    sync();
    if (compact.addEventListener) compact.addEventListener('change', sync);
  }

  function install(doc, style) {
    doc.addEventListener('click', function (evt) {
      toggleRow(evt, style);
    });
    openSideWhenWide(doc, typeof matchMedia === 'undefined' ? null : matchMedia);
  }

  if (browserDocument) install(browserDocument, computedStyle);
  if (typeof module !== 'undefined' && module.exports) module.exports = { install: install, toggleRow: toggleRow, openSideWhenWide: openSideWhenWide };
})(typeof document === 'undefined' ? null : document, typeof getComputedStyle === 'undefined' ? null : getComputedStyle);

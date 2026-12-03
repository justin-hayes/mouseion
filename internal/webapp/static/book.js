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

  function install(doc, style) {
    doc.addEventListener('click', function (evt) {
      toggleRow(evt, style);
    });
  }

  if (browserDocument) install(browserDocument, computedStyle);
  if (typeof module !== 'undefined' && module.exports) module.exports = { install: install, toggleRow: toggleRow };
})(typeof document === 'undefined' ? null : document, typeof getComputedStyle === 'undefined' ? null : getComputedStyle);

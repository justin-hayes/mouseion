// Book detail enhancements. Everything here is optional: without JavaScript
// each compact word row opens with its own disclosure. The word filter applies
// only with Search, so moving through the Study state options never moves
// focus or sends a request.
(function () {
  // On compact screens a word row is one line that expands on tap. A tap on
  // the row outside its links and controls toggles the row's disclosure, so
  // the whole row is the target, not only the chevron.
  document.addEventListener('click', function (evt) {
    var target = evt.target;
    if (!target || !target.closest) return;
    var row = target.closest('tr[data-book-word]');
    if (!row || target.closest('a, button, input, select, summary, form, details')) return;
    var toggle = row.querySelector('details[data-book-word-toggle]');
    if (!toggle || getComputedStyle(toggle.parentElement).display === 'none') return;
    toggle.open = !toggle.open;
  });
})();

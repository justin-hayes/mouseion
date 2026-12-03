// Book detail enhancements. Everything here is optional: without JavaScript
// the word filter applies with its Search button and each compact word row
// opens with its own disclosure.
(function () {
  // Choosing a Study state applies the filter at once, through the form's own
  // submit, so htmx swaps the results exactly as Search does.
  document.addEventListener('change', function (evt) {
    var select = evt.target;
    if (!select || select.id !== 'vocabulary-state') return;
    var form = select.closest('form[data-book-words-filter]');
    if (form && form.requestSubmit) form.requestSubmit();
  });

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

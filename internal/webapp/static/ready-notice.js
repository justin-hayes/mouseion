// Ready notices. The header's activity poll appends a notice to the page's
// live region when a Book becomes ready to read; its Dismiss button removes
// it. Without JavaScript nothing polls, so no notice ever appears.
(function (browserDocument) {
  // dismiss removes the notice whose Dismiss button was activated and
  // reports whether it did.
  function dismiss(evt) {
    var target = evt.target;
    if (!target?.closest) return false;
    var button = target.closest('[data-dismiss-ready-notice]');
    if (!button) return false;
    var notice = button.closest('[data-ready-notice]');
    if (!notice) return false;
    notice.remove();
    return true;
  }

  function install(doc) {
    doc.addEventListener('click', dismiss);
  }

  if (browserDocument) install(browserDocument);
  if (typeof module !== 'undefined' && module.exports) module.exports = { install: install, dismiss: dismiss };
})(typeof document === 'undefined' ? null : document);

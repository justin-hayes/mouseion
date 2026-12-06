// Keyboard shortcuts for the Study card flow, as progressive enhancement: Space
// is Show answer and 1–3 are the grades, each the button carrying the key in
// data-study-key. Every control is an ordinary form button that works without
// this script; the key hints on the buttons are shown only once it runs.
//
// The script is a plain browser script. When loaded by Node (the unit tests in
// internal/webapp/static/test), it exports install so a fake document can drive it.
(function (browserDocument) {
  'use strict';

  var TYPING_SELECTOR = 'input, textarea, select, [contenteditable]:not([contenteditable="false"])';

  // A shortcut never fires while the learner types or uses another control's
  // own keys, or with a modifier held, so browser and assistive-technology
  // shortcuts keep working.
  function typing(target) {
    return Boolean(target?.closest?.(TYPING_SELECTOR));
  }

  function keyName(evt) {
    return evt.key === ' ' ? 'Space' : evt.key;
  }

  function install(doc) {
    function shortcutButtons() {
      return doc.querySelectorAll('button[data-study-key]');
    }

    function enhance() {
      var buttons = shortcutButtons();
      if (buttons.length === 0) return;
      doc.documentElement.classList.add('study-shortcuts');
      buttons.forEach(function (button) {
        button.setAttribute('aria-keyshortcuts', button.dataset.studyKey);
      });
      doc.querySelectorAll('[data-study-report-cancel]').forEach(function (cancel) {
        cancel.hidden = false;
      });
    }

    doc.addEventListener('keydown', function (evt) {
      if (evt.defaultPrevented || evt.repeat || evt.altKey || evt.ctrlKey || evt.metaKey || evt.shiftKey || evt.isComposing) return;
      if (typing(evt.target)) return;
      var key = keyName(evt);
      // Space already activates a focused button, link or summary.
      if (key === 'Space' && evt.target?.closest?.('a, button, summary')) return;
      var button = null;
      shortcutButtons().forEach(function (candidate) {
        if (button || candidate.dataset.studyKey !== key || candidate.disabled) return;
        // Skip a control in a hidden region: the learner cannot see it, so its
        // key must do nothing rather than submit an answer they have not read.
        if (candidate.closest?.('[hidden]')) return;
        button = candidate;
      });
      if (!button) return;
      evt.preventDefault();
      var form = button.form;
      if (form?.requestSubmit) {
        form.requestSubmit(button);
      } else {
        button.click();
      }
    });

    doc.addEventListener('click', function (evt) {
      var cancel = evt.target?.closest?.('[data-study-report-cancel]');
      if (!cancel) return;
      var disclosure = cancel.closest('details');
      if (!disclosure) return;
      disclosure.open = false;
      disclosure.querySelector('summary')?.focus();
    });

    if (doc.readyState === 'loading') {
      doc.addEventListener('DOMContentLoaded', enhance);
    } else {
      enhance();
    }
  }

  if (browserDocument) install(browserDocument);
  if (typeof module !== 'undefined' && module.exports) module.exports = { install: install, typing: typing, keyName: keyName };
})(typeof document === 'undefined' ? null : document);

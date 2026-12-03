// Keyboard shortcuts for the Study card flow, as progressive enhancement: Space
// is Show answer and 1–3 are the grades, each the button carrying the key in
// data-study-key. Every control is an ordinary form button that works without
// this script; the key hints on the buttons are shown only once it runs.
(function () {
  'use strict';

  function shortcutButtons() {
    return document.querySelectorAll('button[data-study-key]');
  }

  function enhance() {
    var buttons = shortcutButtons();
    if (buttons.length === 0) return;
    document.documentElement.classList.add('study-shortcuts');
    buttons.forEach(function (button) {
      button.setAttribute('aria-keyshortcuts', button.getAttribute('data-study-key'));
    });
    document.querySelectorAll('[data-study-report-cancel]').forEach(function (cancel) {
      cancel.hidden = false;
    });
  }

  // A shortcut never fires while the learner types or uses another control's
  // own keys, or with a modifier held, so browser and assistive-technology
  // shortcuts keep working.
  function typing(target) {
    return Boolean(target && target.closest && target.closest('input, textarea, select, [contenteditable]:not([contenteditable="false"])'));
  }

  function keyName(evt) {
    return evt.key === ' ' ? 'Space' : evt.key;
  }

  document.addEventListener('keydown', function (evt) {
    if (evt.defaultPrevented || evt.repeat || evt.altKey || evt.ctrlKey || evt.metaKey || evt.shiftKey || evt.isComposing) return;
    if (typing(evt.target)) return;
    var key = keyName(evt);
    // Space already activates a focused button, link or summary.
    if (key === 'Space' && evt.target && evt.target.closest && evt.target.closest('a, button, summary')) return;
    var button = null;
    shortcutButtons().forEach(function (candidate) {
      if (!button && candidate.getAttribute('data-study-key') === key && !candidate.disabled) button = candidate;
    });
    if (!button) return;
    evt.preventDefault();
    var form = button.form;
    if (form && form.requestSubmit) {
      form.requestSubmit(button);
    } else {
      button.click();
    }
  });

  document.addEventListener('click', function (evt) {
    var cancel = evt.target && evt.target.closest && evt.target.closest('[data-study-report-cancel]');
    if (!cancel) return;
    var disclosure = cancel.closest('details');
    if (!disclosure) return;
    disclosure.open = false;
    var summary = disclosure.querySelector('summary');
    if (summary) summary.focus();
  });

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', enhance);
  } else {
    enhance();
  }
})();

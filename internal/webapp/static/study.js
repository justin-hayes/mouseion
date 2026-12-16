// Keyboard shortcuts for the Study card flow, as progressive enhancement: Space
// is Show answer and 1–3 are the grades, each the control carrying the key in
// data-study-key. A summary control toggles its disclosure instead, so m opens
// a card's More menu. Show answer also reveals the card in place: the script
// takes over the reveal form's submit, so a click, Enter or Space shows the
// answer without a request and replaces the history entry with the address the
// form would have loaded. Every control is an ordinary form that works without
// this script; the key hints on the buttons are shown only once it runs.
//
// The script is a plain browser script. When loaded by Node (the unit tests in
// internal/webapp/static/test), it exports install so a fake document can drive it.
((browserDocument, browserHistory) => {
  'use strict';

  var TYPING_SELECTOR = 'input, textarea, select, [contenteditable]:not([contenteditable="false"])';
  var REVEAL_FORM_SELECTOR = 'form[data-study-reveal-form]';
  var ANSWER_SELECTOR = '[data-study-answer]';
  // The question-side parts an answer replaces: a Production card's blanks,
  // and its part-of-speech hint, which the headword row takes over.
  var REPLACED_SELECTOR = '[data-study-replaced]';
  // A shortcut never fires while the learner types or uses another control's
  // own keys, or with a modifier held, so browser and assistive-technology
  // shortcuts keep working.
  function typing(target) {
    return Boolean(target?.closest?.(TYPING_SELECTOR));
  }

  function keyName(evt) {
    return evt.key === ' ' ? 'Space' : evt.key;
  }

  // canShortcut reports whether a keydown is a plain, unclaimed key press
  // outside a typing control, so a shortcut may act on it.
  function canShortcut(evt) {
    if (evt.defaultPrevented || evt.repeat || evt.altKey || evt.ctrlKey || evt.metaKey || evt.shiftKey || evt.isComposing) return false;
    if (typing(evt.target)) return false;
    // Space already activates a focused button, link or summary.
    return !(keyName(evt) === 'Space' && evt.target?.closest?.('a, button, summary'));
  }

  // pressShortcut submits through the button's form where the browser supports
  // it, so the submit event carries the button as its submitter.
  function pressShortcut(button) {
    var form = button.form;
    if (form?.requestSubmit) {
      form.requestSubmit(button);
    } else {
      button.click();
    }
  }

  // formAddress is the address the reveal form would have loaded: its action
  // with its fields appended in order. Repeated fields stay repeated, so a
  // Study form's own parameters survive a reload of the revealed card.
  function formAddress(form) {
    var params = new URLSearchParams();
    form.querySelectorAll('[name]').forEach((field) => {
      if (!field.name || field.disabled) return;
      params.append(field.name, field.value);
    });
    var action = form.getAttribute?.('action') || '';
    var base = action.split('?')[0].split('#')[0];
    var query = params.toString();
    return query ? `${base}?${query}` : base;
  }

  // revealAnswer shows the answer side in place. A Production card's blank gives
  // way to the word beside it, so the answer fills the blank in the sentence. It
  // returns false when the page has no hidden answer regions, so a form that is
  // not a reveal form (or a page without the answer side) still submits
  // normally.
  function revealAnswer(doc, history, form) {
    var answers = doc.querySelectorAll(ANSWER_SELECTOR);
    var hidden = 0;
    answers.forEach((answer) => {
      if (answer.hidden) hidden += 1;
      answer.hidden = false;
    });
    if (hidden === 0) return false;
    doc.querySelectorAll(REPLACED_SELECTOR).forEach((replaced) => {
      replaced.hidden = true;
    });
    var actions = form.closest?.('.study-session__actions--reveal');
    if (actions?.remove) {
      actions.remove();
    } else {
      form.remove?.();
    }
    // A Production choice's Undo status line above the card keeps the revealed
    // answer the learner is looking at.
    doc.querySelectorAll('[data-study-undo-answer]').forEach((field) => {
      field.value = '1';
    });
    history?.replaceState?.(null, '', formAddress(form));
    // Focus the revealed answer: a recognition card's back panel, or the
    // Production card's answer region, since that card has no back panel.
    var answer = doc.querySelector('.study-card__back') || doc.querySelector('.study-card__answer-region');
    if (answer) {
      answer.setAttribute('tabindex', '-1');
      answer.focus?.();
    }
    return true;
  }

  // Pending state. A submitted Study form marks its submitter busy at once and
  // disables the page's other buttons, so a slow response never leaves the
  // learner unsure the click registered and a second click cannot send a second
  // answer. Disabling waits a task: the browser builds the form data after the
  // submit event, and a disabled submitter would drop its own value.
  function submitterOf(evt, form) {
    if (evt.submitter) return evt.submitter;
    var found = null;
    form.querySelectorAll?.('button')?.forEach((button) => {
      if (!found && button.type !== 'button') found = button;
    });
    return found;
  }

  // isDetails reports whether a node is a real <details> element.
  function isDetails(node) {
    return node?.tagName?.toUpperCase?.() === 'DETAILS';
  }

  // toggleDisclosure toggles the real <details> that holds a summary, whether
  // it is the summary's parent or nearest ancestor; opening focuses the summary
  // so Tab moves into the menu.
  function toggleDisclosure(summary) {
    var parent = summary.parentElement;
    var details = isDetails(parent) ? parent : summary.closest?.('details');
    if (!isDetails(details)) return;
    details.open = !details.open;
    if (details.open) summary.focus?.();
  }

  // Only a form inside the Study card flow or the batch offer is a Study
  // action; the shell's other controls are never touched.
  var SCOPE_SELECTOR = '.study-session, .study-batch';

  function install(doc, history, win) {
    var pending = null;

    function setPending(evt, scope, submitter) {
      var current = { submitter: submitter, disabled: [] };
      pending = current;
      submitter?.setAttribute('aria-busy', 'true');
      setTimeout(() => {
        if (pending !== current) return;
        // A later listener cancelled the submit: nothing navigates, so nothing stays pending.
        if (evt.defaultPrevented) {
          clearPending();
          return;
        }
        scope.querySelectorAll('button').forEach((button) => {
          if (button === submitter || button.disabled) return;
          button.disabled = true;
          pending.disabled.push(button);
        });
      }, 0);
    }

    function clearPending() {
      if (!pending) return;
      pending.disabled.forEach((button) => {
        button.disabled = false;
      });
      pending.submitter?.removeAttribute?.('aria-busy');
      pending = null;
    }

    win?.addEventListener?.('pageshow', (evt) => {
      if (evt.persisted) clearPending();
    });

    function shortcutControls() {
      return doc.querySelectorAll('[data-study-key]');
    }

    function enhance() {
      var controls = shortcutControls();
      if (controls.length === 0) return;
      doc.documentElement.classList.add('study-shortcuts');
      controls.forEach((control) => {
        control.setAttribute('aria-keyshortcuts', control.dataset.studyKey);
      });
      doc.querySelectorAll('[data-study-report-cancel]').forEach((cancel) => {
        cancel.hidden = false;
      });
    }

    // shortcutControl finds the enabled, visible control whose key matches.
    function shortcutControl(key) {
      var control = null;
      shortcutControls().forEach((candidate) => {
        if (control || candidate.dataset.studyKey !== key || candidate.disabled) return;
        // Skip a control in a hidden region: the learner cannot see it, so its
        // key must do nothing rather than submit an answer they have not read.
        if (candidate.closest?.('[hidden]')) return;
        control = candidate;
      });
      return control;
    }

    doc.addEventListener('keydown', (evt) => {
      if (!canShortcut(evt)) return;
      if (pending) return;
      var control = shortcutControl(keyName(evt));
      if (!control) return;
      evt.preventDefault();
      if (control.tagName?.toLowerCase() === 'summary') {
        toggleDisclosure(control);
        return;
      }
      pressShortcut(control);
    });

    // revealSubmit claims a reveal form's submit when the page has the answer
    // side, so it never navigates; otherwise the form submits normally.
    function revealSubmit(evt, form) {
      if (!form.matches?.(REVEAL_FORM_SELECTOR)) return false;
      if (revealAnswer(doc, history, form)) evt.preventDefault();
      return true;
    }

    // beginSubmit marks a Study action pending: a second answer is held back
    // while one is in flight, and a submission another listener cancelled
    // never leaves anything pending.
    function beginSubmit(evt, form) {
      if (evt.defaultPrevented) return;
      if (pending) {
        evt.preventDefault();
        return;
      }
      var scope = form.closest?.(SCOPE_SELECTOR);
      if (!scope) return;
      setPending(evt, scope, submitterOf(evt, form));
    }

    doc.addEventListener('submit', (evt) => {
      var form = evt.target;
      if (!form) return;
      if (revealSubmit(evt, form)) return;
      beginSubmit(evt, form);
    });

    doc.addEventListener('click', (evt) => {
      // The Report disclosure is an action too: it stays shut while an answer is pending.
      if (pending && evt.target?.closest?.('summary')) {
        evt.preventDefault();
        return;
      }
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

  if (browserDocument) install(browserDocument, browserHistory, typeof window === 'undefined' ? null : window);
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = { install: install, typing: typing, keyName: keyName, formAddress: formAddress };
  }
})(typeof document === 'undefined' ? null : document, typeof history === 'undefined' ? null : history);

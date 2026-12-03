// Devices & sync enhancements. Everything here is optional: without JavaScript
// the credential dialog is an inline card with a Done link, the password is
// selectable text, the Copy buttons stay hidden, and each compact document row
// opens with its own disclosure.
//
// The script is a plain browser script. When loaded by Node (the unit tests in
// internal/webapp/static/test), it exports its functions so fakes can drive it.
(function (browserDocument, computedStyle, browserNavigator, timer) {
  'use strict';

  var COPIED_FOR_MS = 2000;

  // On compact screens a document row is one line that expands on tap. A tap on
  // the row outside its links and controls toggles its disclosure, so the whole
  // row is the target, not only the chevron.
  function toggleRow(evt, style) {
    var target = evt.target;
    if (!target?.closest) return false;
    var row = target.closest('.doc-row');
    if (!row || target.closest('a, button, input, select, summary, form, details, label')) return false;
    var toggle = row.querySelector('details[data-doc-toggle]');
    if (!toggle || style(toggle).display === 'none') return false;
    toggle.open = !toggle.open;
    return true;
  }

  // The text a Copy button copies: the field it names by selector.
  function copySource(doc, button) {
    var field = doc.querySelector(button.dataset.copy);
    if (!field) return null;
    return field.tagName === 'INPUT' ? field.value : field.textContent;
  }

  // copy writes the field's text to the clipboard and says so on the button for
  // a moment. It resolves to whether the text was copied.
  function copy(doc, nav, button, later) {
    var text = copySource(doc, button);
    if (text === null) return Promise.resolve(false);
    return nav.clipboard.writeText(text).then(
      function () {
        var label = button.firstChild;
        var original = label.nodeValue;
        label.nodeValue = 'Copied';
        var region = button.closest?.('dialog, article')?.querySelector('[data-copy-status]');
        if (region) region.textContent = 'Copied';
        later(function () {
          label.nodeValue = original;
          if (region) region.textContent = '';
        }, COPIED_FOR_MS);
        return true;
      },
      function () {
        return false;
      },
    );
  }

  // Copy buttons ship hidden: they work only with a clipboard.
  function revealCopyButtons(doc, nav) {
    if (!nav?.clipboard?.writeText) return 0;
    var buttons = doc.querySelectorAll('button[data-copy]');
    buttons.forEach(function (button) {
      button.hidden = false;
    });
    return buttons.length;
  }

  // A credential dialog is rendered open and inline. With JavaScript it becomes
  // a modal: the title takes focus, Escape or Close dismisses it, and closing
  // removes it, with the password, from the page and returns focus to it.
  function upgradeDialog(doc, dialog) {
    if (typeof dialog.showModal !== 'function') return false;
    var title = dialog.querySelector('h2');
    var closeButton = dialog.querySelector('button[data-credential-close]');
    if (closeButton) {
      closeButton.hidden = false;
      closeButton.addEventListener('click', function () {
        dialog.close();
      });
    }
    dialog.addEventListener('close', function () {
      dialog.remove();
      var main = doc.getElementById('main-content');
      if (main) main.focus();
    });
    // showModal refuses a dialog that is already open, and close() would queue a
    // close event that removes it, so drop the attribute the server rendered.
    dialog.removeAttribute('open');
    dialog.showModal();
    if (title) title.focus();
    return true;
  }

  function install(doc, style, nav, later) {
    doc.addEventListener('click', function (evt) {
      toggleRow(evt, style);
      var button = evt.target?.closest?.('button[data-copy]');
      if (button) copy(doc, nav, button, later);
    });
    revealCopyButtons(doc, nav);
    doc.querySelectorAll('dialog[data-credential-dialog]').forEach(function (dialog) {
      upgradeDialog(doc, dialog);
    });
  }

  if (browserDocument) install(browserDocument, computedStyle, browserNavigator, timer);
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
      install: install,
      toggleRow: toggleRow,
      copy: copy,
      copySource: copySource,
      revealCopyButtons: revealCopyButtons,
      upgradeDialog: upgradeDialog,
    };
  }
})(
  typeof document === 'undefined' ? null : document,
  typeof getComputedStyle === 'undefined' ? null : getComputedStyle,
  typeof navigator === 'undefined' ? null : navigator,
  typeof setTimeout === 'undefined' ? null : setTimeout,
);

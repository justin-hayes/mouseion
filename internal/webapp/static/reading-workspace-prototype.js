/* THROWAWAY. Three compositions on the existing /reading route. Fixture only. */
(async () => {
  const url = new URL(location.href);
  const variant = ['A', 'B', 'C'].includes(url.searchParams.get('variant')) ? url.searchParams.get('variant') : 'B';
  const state = url.searchParams.get('state') || 'current';
  const names = { A: 'Sparse', B: 'Below the book', C: 'Working desk' };
  const main = document.querySelector('#main-content');
  if (!main || location.pathname === '/login') return;
  const isReading = location.pathname === '/reading';
  const e = (tag, html, cls) => {
    const node = document.createElement(tag);
    node.innerHTML = html;
    if (cls) node.className = cls;
    return node;
  };
  const route = (params = {}, path = '/reading') => {
    const target = new URL(path, location.origin);
    target.searchParams.set('variant', variant);
    for (const [key, value] of Object.entries(params)) if (value) target.searchParams.set(key, value);
    return target.pathname + target.search;
  };
  const currentParams = Object.fromEntries(url.searchParams);
  const notice = e('aside', '<strong>Throwaway comparison</strong> · Illustrative book vocabulary, not real evidence. Changes and uploads are disabled. Concordance uses its existing layout.', 'prototype-notice');
  main.prepend(notice);
  document.body.dataset.prototypeVariant = variant;
  document.body.classList.add('workspace-prototype');

  // Prevent enhancement from applying real lifecycle changes before our stubs.
  document.querySelectorAll('[hx-post]').forEach(node => node.removeAttribute('hx-post'));
  document.addEventListener('submit', event => {
    const form = event.target;
    if (form.method.toLowerCase() !== 'post') return;
    event.preventDefault();
    event.stopImmediatePropagation();
    if (/\/reading\/(finish|stop)$/.test(new URL(form.action).pathname)) {
      location.href = route({ state: 'between', reason: form.action.endsWith('/finish') ? 'finished' : 'ended' });
    } else if (/\/reading\/books\/.+\/(start|switch)$/.test(new URL(form.action).pathname)) {
      location.href = route({ reason: 'start-stub' });
    } else {
      alert('Prototype only: this action is not performed. No learner state or artifacts change.');
    }
  }, true);

  // Navigation proposal in B/C: Vocabulary remains a destination, now landing
  // on corpus investigation, with import as its peer. Not a resolved decision.
  if (variant !== 'A') {
    document.querySelectorAll('nav[aria-label="Vocabulary views"] a[href="/vocabulary"]').forEach(node => node.remove());
    document.querySelectorAll('a[href="/vocabulary"]').forEach(node => node.href = route({}, '/vocabulary/concordance'));
    if (location.pathname === '/vocabulary') {
      location.replace(route(currentParams) + '#book-vocabulary');
      return;
    }
  }

  if (location.pathname.startsWith('/vocabulary/concordance')) {
    const back = url.searchParams.get('workspace_return');
    if (back && back.startsWith('/reading?')) {
      const a = e('a', 'Back to book vocabulary', 'button button--quiet');
      a.href = back;
      notice.after(a);
    }
  }

  if (isReading) {
    const goal = main.querySelector('#primary-goal-section');
    main.querySelector('[aria-labelledby="provisional-journey-heading"]')?.remove();
    main.querySelector('.reading-add-books')?.remove();
    const article = goal?.querySelector('.journey-book--goal');
    if (!article) return;
    const lifecycle = article.querySelector('.journey-book__lifecycle');
    for (const details of lifecycle.querySelectorAll('details')) {
      const summary = details.querySelector('summary');
      if (summary.textContent.includes('Set aside')) details.remove();
      if (summary.textContent.includes('Stop reading')) {
        summary.textContent = 'End current reading';
        details.querySelector('button').textContent = 'Confirm end current reading';
        const p = details.querySelector('p');
        if (p) p.textContent = 'End unfinished. This book remains To Read; no completion is recorded and no vocabulary becomes Known. Reservations are released; snapshots and decks remain. Starting it again creates a fresh snapshot.';
      }
    }
    if (url.searchParams.get('reason') === 'start-stub') {
      notice.after(e('p', 'Start/switch is a visual stub: the original fixture book is shown again. No snapshot was created.', 'prototype-notice'));
    }

    if (state === 'between' || state === 'empty') {
      goal.remove();
      const content = e('section', '<h1>Reading</h1><p>No current reading in Deutsch. Choose a To Read book when you want to begin, or remain between books.</p><p><a class="button button--outline" href="/library">Open My Books</a></p>');
      main.append(content);
      if (url.searchParams.get('reason')) {
        const finished = url.searchParams.get('reason') === 'finished';
        content.prepend(e('p', finished ? 'Prototype: finished-reading receipt. A real completion would report exact vocabulary changes; none were performed here.' : 'Prototype: current reading ended unfinished. No completion or Known-vocabulary acceptance was performed.', 'prototype-notice'));
      }
      if (state === 'empty') {
        content.append(e('section', '<h2>No To Read books</h2><p>Move a book to To Read in My Books when you may want to read it.</p>'));
      } else {
        const response = await fetch('/reading/switch');
        const doc = new DOMParser().parseFromString(await response.text(), 'text/html');
        const source = doc.querySelector('#main-content');
        source.querySelectorAll(':scope > section').forEach(section => content.append(section));
        content.querySelectorAll('details.confirmation').forEach(details => {
          const summary = details.querySelector('summary');
          if (summary.textContent.includes('Switch')) {
            summary.textContent = 'Start reading';
            details.querySelector('button').textContent = 'Confirm start reading';
            details.querySelector('p').textContent = 'Starting freezes a new vocabulary snapshot and makes this your current book. This prototype only restores the original sample book.';
          }
        });
      }
      content.append(e('details', '<summary>Show hidden books</summary><p>Visibility illustration only. Hidden books are omitted from the default chooser; unhide in My Books before choosing. Data representation remains a separate decision.</p>'));
      content.append(e('p', '<a href="/vocabulary/concordance">Investigate vocabulary across analyzed books</a> · <a href="/vocabulary/import">Import Known words</a>'));
    } else {
      const evidence = article.querySelector('.journey-book__evidence');
      const frozen = evidence.querySelector('.reading-note');
      frozen.querySelector('p').textContent = '2 identities reserved for this reading.';
      frozen.append(e('p', 'Frozen when reading began. Browse below uses current analysis, not this snapshot.', 'metadata'));
      // Compare hierarchy without the shipped deck note's repeated ready copy.
      const deck = evidence.querySelector('.goal-card__deck');
      const download = deck.querySelector('a[download]');
      const taskLink = deck.querySelector('p a');
      const reprepare = deck.querySelector('form');
      if (download) {
        deck.replaceChildren(e('h2', 'Book deck'), e('p', 'Ready for the frozen reading snapshot.'), download);
        const detail = e('details', '<summary>Preparation details</summary><p>Preparing a deck never marks vocabulary Known.</p>');
        if (taskLink) detail.append(taskLink);
        if (reprepare) detail.append(reprepare);
        deck.append(detail);
      }
      if (variant === 'A') {
        frozen.lastElementChild.textContent = 'Frozen when reading began. Vocabulary Browse uses current analysis, not this snapshot.';
        const link = e('p', '<a class="button button--outline" href="/vocabulary">Browse this book’s vocabulary</a>');
        lifecycle.after(link);
      } else {
        const browse = e('section', '<header class="prototype-browse-heading"><h2 id="book-vocabulary-heading">Book vocabulary</h2><a href="/vocabulary/concordance">Open Concordance</a></header><div id="prototype-browse-content"><p role="status">Loading book vocabulary…</p></div>', 'prototype-browse');
        browse.id = 'book-vocabulary';
        browse.setAttribute('aria-labelledby', 'book-vocabulary-heading');
        if (variant === 'B') {
          goal.after(browse);
        } else {
          const workspace = e('div', '', 'prototype-desk');
          goal.after(workspace);
          // Notes precede Browse in document order and on compact screens.
          workspace.append(evidence, browse);
          evidence.classList.add('prototype-desk-margin');
        }
        const params = new URLSearchParams();
        for (const key of ['q', 'all', 'page', 'reading', 'rev']) if (url.searchParams.has(key)) params.set(key, url.searchParams.get(key));
        const response = await fetch('/vocabulary?' + params);
        const doc = new DOMParser().parseFromString(await response.text(), 'text/html');
        const target = browse.querySelector('#prototype-browse-content');
        target.replaceChildren();
        const scope = doc.querySelector('.vocabulary-scope');
        if (scope) {
          scope.textContent = 'Vocabulary in this book’s current analysis; across-book counts use analyzed books in Deutsch.';
          target.append(scope);
        }
        const form = doc.querySelector('.vocabulary-filter');
        const results = doc.querySelector('#vocabulary-browse-results');
        if (form) {
          form.action = '/reading';
          form.querySelectorAll('[name="variant"]').forEach(node => node.remove());
          form.append(e('span', `<input type="hidden" name="variant" value="${variant}">`));
          target.append(form);
        }
        if (results) target.append(results);
        // Keep native GET navigation, not the old Vocabulary HTMX target.
        target.querySelectorAll('*').forEach(node => {
          for (const attr of [...node.attributes]) if (attr.name.startsWith('hx-')) node.removeAttribute(attr.name);
        });
        const rheading = target.querySelector('#vocabulary-results-heading');
        if (rheading) rheading.textContent = 'Current analysis vocabulary';
        target.querySelectorAll('a[href^="/vocabulary?"]').forEach(a => {
          const pager = new URL(a.href);
          a.href = route(Object.fromEntries(pager.searchParams)) + '#book-vocabulary';
        });
        target.querySelectorAll('a[href^="/vocabulary/concordance?"]').forEach(a => {
          const lookup = new URL(a.href);
          lookup.searchParams.set('variant', variant);
          lookup.searchParams.set('workspace_return', route(currentParams) + '#book-vocabulary');
          a.href = lookup.pathname + lookup.search;
        });
        if (state === 'unavailable' || state === 'updating' || state === 'accounted') {
          target.querySelector('.vocabulary-scope')?.remove();
          results.replaceChildren(e('p', state === 'unavailable' ? '<strong>Current analysis unavailable.</strong> Live vocabulary cannot be shown. Your current reading, frozen snapshot, and retained decks remain.' : state === 'updating' ? '<strong>Updating Browse counts.</strong> Results are withheld until exact counts are ready. This is not an empty inventory.' : 'All eligible identities are already Known, Reserved, or in a prepared Book deck. Show already accounted-for words to reveal them.'));
          if (state !== 'accounted') form.hidden = true;
          if (state === 'unavailable') {
            evidence.querySelectorAll('.reading-note')[1].querySelector('p').textContent = 'Current analysis unavailable. Your reading commitment is unchanged.';
            results.append(e('p', '<a href="/library">Review analysis in My Books</a>'));
          }
          if (state === 'accounted') {
            form.addEventListener('submit', event => {
              if (form.querySelector('[name="all"]').checked) return;
              event.preventDefault();
              location.href = route({ state: 'accounted' }) + '#book-vocabulary';
            });
          }
        }
      }
    }
  }

  // Carry comparison choice through native navigation. No browser storage.
  document.querySelectorAll('a[href]').forEach(a => {
    const target = new URL(a.href);
    if (target.origin !== location.origin || target.pathname.startsWith('/static/')) return;
    if (a.hasAttribute('download') || target.pathname.includes('deck-preparations') || target.pathname.includes('/deck/')) {
      a.addEventListener('click', event => { event.preventDefault(); alert('Prototype only: no preparation is submitted and no deck is downloaded.'); });
      return;
    }
    target.searchParams.set('variant', variant);
    a.href = target.pathname + target.search + target.hash;
  });

  if (isReading || location.pathname.startsWith('/vocabulary')) {
    const bar = e('aside', `<div class="prototype-switcher-row"><button aria-label="Previous variant" data-step="-1">←</button><strong>${variant} — ${names[variant]}</strong><button aria-label="Next variant" data-step="1">→</button><label>State <select aria-label="Prototype state"><option value="current">Current book</option><option value="between">Between books</option><option value="empty">No candidates</option><option value="unavailable">Analysis unavailable</option><option value="updating">Counts updating</option><option value="accounted">All accounted for</option></select></label></div><details><summary>Comparison assumptions</summary><p>Variant ${variant}; state: ${state}; active language: fixture Deutsch. A keeps Browse in Vocabulary. B/C move it into Reading and propose Vocabulary → Concordance + import. Browse is live analysis, separate from the frozen reading. No alternative-book list while current. Actions are stubs.</p></details>`, 'prototype-switcher');
    document.body.append(bar);
    bar.querySelector('select').value = state;
    const cycle = delta => {
      const keys = ['A', 'B', 'C'];
      url.searchParams.set('variant', keys[(keys.indexOf(variant) + delta + 3) % 3]);
      location.href = url;
    };
    bar.querySelectorAll('[data-step]').forEach(button => button.addEventListener('click', () => cycle(Number(button.dataset.step))));
    bar.querySelector('select').addEventListener('change', event => { location.href = route({ state: event.target.value }); });
    document.addEventListener('keydown', event => {
      if (event.target.closest('input,textarea,select,[contenteditable],summary') || event.altKey || event.ctrlKey || event.metaKey) return;
      if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
        event.preventDefault();
        cycle(event.key === 'ArrowLeft' ? -1 : 1);
      }
    });
  }
})();

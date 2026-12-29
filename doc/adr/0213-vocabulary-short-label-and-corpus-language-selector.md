# ADR 0213: Vocabulary's short label and Corpus's language selector

Status: **Accepted; implementation follows [#4456](https://github.com/justin-hayes/mouseion/issues/4456)** · Date: 2026-12-29 · Author: Justin + OpenCode

Amends, for the label only,
[ADR 0206](0206-learners-can-mark-words-known.md) §§7–8 and
[ADR 0207](0207-marked-known-holds-recognition-only.md) §1. Amends where
[ADR 0131](0131-the-url-carries-the-study-language.md) places the study
language selector, which it calls the shell picker.

## Context

Every row of Corpus's Vocabulary view whose word isn't Marked known repeats a
wide **Mark as known for recognition** button. The repetition crowds the list
the learner is scanning.

The study language selector sits in the top bar on every per-language page.
There it is far from the page it changes, and it crowds the navigation and the
activity pill. In Corpus the language is the scope of the whole destination:
both of its views, and the pages reached from them, show one study language.

## Decision

### §1 Vocabulary's short label

In the Corpus Vocabulary view the action reads **Mark known**, on rows and in
the bulk bar. Its accessible name keeps "for recognition".

The short label applies to the Vocabulary view only. Study cards keep **Mark as
known for recognition**, in the wording they show today. The Marked known
status, its scope and its effect don't change.

### §2 Corpus carries its own language selector

Vocabulary, Concordance, Sentence study, and Discarded and Marked known show
the study language selector beside the page title and not in the top bar, in
every state in which they show it today. A page that shows no selector today,
such as the "Nothing was changed" page after a refused mark, gains none. The
selector appears once per page. Its "Study language" label is visible beside
the page title and stays visually hidden in the top bar.

Other per-language pages keep the selector in the top bar. Choosing a language
still lands where ADR 0131 says, and the address stays the only source of a
page's language.

## Consequences

- Mature rows keep their button, as ADR 0206 §7 provides.
- The selector's place differs between Corpus and Study.

## Alternatives considered

- **The long label on every row.** Rejected: it crowds the table.
- **No row button on Mature words.** Rejected: it removes a direct action.
- **The selector in the filter bar.** Rejected: it changes the whole of Corpus,
  not one list.
- **Removing the selector from the top bar everywhere.** Rejected: Study pages
  have not been redesigned.

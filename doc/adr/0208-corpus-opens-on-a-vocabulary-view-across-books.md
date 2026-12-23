# ADR 0208: Corpus opens on a Vocabulary view across Books

Status: **Accepted; implemented (#4342, #4388)** · Date: 2026-12-22 · Author: Justin + OpenCode

The Vocabulary view (§§1–4, §6) is specified in
[#4342](https://github.com/justin-hayes/mouseion/issues/4342).

Amends [ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
§5 (a Book's word list on Book detail),
[ADR 0146](0146-learners-can-discard-study-items.md) §8 (where Restore is
offered), [ADR 0206](0206-learners-can-mark-words-known.md) §§7–9 and
[ADR 0207](0207-marked-known-holds-recognition-only.md) §1 (where marking is
offered). Relies on [ADR 0084](0084-browse-effective-count-projection.md) for
counts and [ADR 0131](0131-the-url-carries-the-study-language.md) for addresses.

## Context

The full word list exists only on a Book's detail page, one Book at a time. A
learner cannot ask which words are common across their Books, or across a few
of them. Corpus is the destination for the language as a whole, but it holds
only Concordance, which answers where a word occurs once the learner has one in
mind. The Discarded and Marked known lists sit below Concordance's results,
where they have no connection to the search above them.

## Decision

### §1 Corpus has two views

Corpus stays one of the four destinations and keeps its name. It has two peer
views for one study language, **Vocabulary** and **Concordance**, and opens on
Vocabulary. Vocabulary finds words; Concordance shows where one occurs. Each
Vocabulary row opens its word in Concordance.

### §2 Vocabulary lists the words of all or some Books

Vocabulary lists the effective vocabulary identities with current evidence in
the language's Corpus, including single occurrences. The learner can select
Books; a word is listed when **any** selected Book contains it. No selection
means every Book.

The list filters by lemma prefix, Study state and part of speech, and sorts by
occurrences in the selected Books (the default), by how many selected Books
contain the word, or by lemma. The **Coming up** filter is offered only when
exactly one Book is selected and it is Started, because it depends on one
Book's Reading position. The order is for discovery and recommends nothing.

Idioms, proper nouns and function words are not listed.

### §3 Vocabulary marks and restores words

Vocabulary rows offer the edits ADR 0206 §7 and ADR 0207 §1 gave a Book's word
list, and Restore. Bulk marking keeps ADR 0206 §8's limit of the current page.

### §4 Held items have their own page

A page titled **Discarded and Marked known**, reached from Vocabulary and from
Study, holds the language's complete lists. Vocabulary cannot replace it:
Idioms can be Discarded, and a held word may no longer occur in any Book. Every
held item must stay restorable.

### §5 Book detail summarises its words

Book detail replaces its full word list with a summary: the number of words in
each Study state, the Book's most frequent Not yet introduced words, and links
into Vocabulary with the Book selected. It offers no vocabulary edits. Old
addresses that filter the word list redirect to Vocabulary.

### §6 Counts stay exact

ADR 0084's rules hold: Vocabulary withholds its rows while any analyzed Book in
the language awaits recounting, and never shows partial totals. A budget test
holds the query to two seconds on a library of the deployed size. A
language-wide rollup is considered only if that bound is missed.

## Alternatives considered

- **A fifth destination, with Corpus renamed Concordance.** The four
  destinations also form the mobile tab bar, and the rename leaves Sentence
  study and the held items without a home. The two views serve one activity.
- **Full word lists in both places.** It saves a click from a Book but keeps
  two overlapping surfaces, each with its own filters and marking.
- **Replacing the held lists with a Study state filter.** Idioms and words no
  longer in any Book could not be restored.
- **Listing words that every selected Book contains.** Deferred: "any" answers
  the common question and is the simpler default.

## Consequences

- Reaching a Book's full word list takes one more step from Book detail.
- Vocabulary ships before Book detail changes, so both full lists exist for a
  while.
- A bookmark to the held lists' old anchors on the Corpus page opens
  Vocabulary, because a server never receives an address's fragment.
- A page for one word, coverage curves and progress over time stay undecided
  ([#2835](https://github.com/justin-hayes/mouseion/issues/2835),
  [#2834](https://github.com/justin-hayes/mouseion/issues/2834)).

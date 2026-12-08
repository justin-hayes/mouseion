# ADR 0167: A Book is never removed from Reading

Status: **Accepted; all decisions implemented, including the `book_membership` table drop (#3514) and the retirement of the unknown-language state and `books.language_state` (#3549)** · Date: 2026-12-08 · Author: Justin + OpenCode

Amends [ADR 0117](0117-one-catalog-my-books-holds-chosen-books.md) ("Add means
To Read; Remove is its opposite") and
[ADR 0153](0153-book-reading-state-is-a-projection.md) decision 1 (membership
as a stored fact). It retires a stored shape, so it settles that shape before
any SQL is written (ADR 0038, ADR 0070).

## Context

**Remove from Reading** ends a Book's membership: it sets
`book_membership.state` to `removed` and deletes nothing. A removed Book keeps
its analysis, Reading events, Device signals and history, but every surface
hides it: Reading, Book detail, the Reading feed, the reading state projection,
Study's new-word source, the concordance, idiom counts and Review contexts. A
Calibre re-push, a Catalog Add, Catalog "I've read this" or an EPUB ingest
restores it; a KOReader status report is stored but neither records a
completion nor restores it.

Since ADR 0153 a Book's place in Reading is a projection of Device facts:
KOReader's Book status says whether a Book is Started, On hold or Read, and the
learner asserts only Previously read in Mouseion. Remove is the one remaining
hand-kept state, and the only one that hides evidence the learner gathered.
No Book is in the removed state in production.

## Decision

1. **A Book, once it exists, is in Reading for good.** A Book comes into being
   only when the learner adds a Catalog entry or Reading unit, pushes it from a
   Calibre library, or records it as Previously read, and nothing ends it or
   hides it. "In Reading" means "one of the learner's Books"; membership is no
   longer a fact a Book's reading state rests on.
2. **Remove from Reading retires.** Its buttons go from the Reading row menu,
   Needs your attention, Activity's attention cards and both places on Book
   detail, and `POST /library/books/{id}/remove` becomes an ordinary not-found,
   like the other retired Reading actions.
3. **KOReader keeps the Book statuses.** There is no Mouseion-side "not
   interested" or archive state. A Book the learner abandons is On hold, set on
   the Device; one never opened stays To Read. Previously read stays the only
   status the learner sets in Mouseion.
4. **Unfixable dead ends are Unavailable, not Needs action.** A new Book state
   group, **Unavailable**, holds the conditions the learner cannot fix from
   Mouseion or Calibre: a language this server cannot analyse
   (`language-unsupported`), a refused Classical source awaiting a catalog
   update (`awaiting-catalog-update`), and the legacy `catalog-unavailable`
   state. Like Updates it is named in one calm notice, the Book stays in its
   Reading section, and it never counts towards Needs action or the header's
   attention pill. Dead end keeps the conditions the learner can fix: an
   unusable, oversize or missing pushed file (push again from Calibre) and the
   legacy `not-on-server` state (push it from Calibre).
   A push or Catalog Add in a language the NLP service does not report ready
   is already refused, so `language-unsupported` arises only when the service
   stops supporting a language after a Book was admitted, a server
   misconfiguration. The classification reads the service's capabilities: while
   they report the language ready again, such a Book is an ordinary Retry, and
   otherwise it is Unavailable with no action.
5. **The Study corpus and the Reading feed are unchanged in rule.** Study's
   corpus is every Book in Reading, whatever its bucket, and the Reading feed
   lists every Book with a Library file, whatever its bucket. Both now include
   every Book the learner has. Removing a Book from a Device is KOReader's
   concern; the feed already leaves the Device's copy alone.
6. **`book_membership` is retired.** Nothing reads its state, and a later,
   separately reviewed migration drops the table. Its readers and the code only
   a removed Book reaches go with it: the restore paths (Calibre re-push of a
   removed Book, Catalog Add and "I've read this" reopening one, EPUB ingest
   reactivation), Activity's "no longer in Reading" rows, the membership term
   of the Study corpus change time, and the refusals for removed Books in
   analysis admission, document linking and Book status handling. Because no
   Book is removed in production, no data backfill restores any.
7. **Every Book has a chosen Book language.** The Calibre push refuses a push
   without a usable one, every other creation path writes one, and a Book's
   language stays chosen for its life in Reading. A Book's language is corrected
   by re-pushing it from Calibre with the right language; no Mouseion action
   chooses it, so no Book is in a no-language state and Dead end carries no
   such condition. This resolves #2804.

## Alternatives considered

- **Keep the table and hide only the button.** It would leave a hidden state
  nothing can reach and every query still filtering on it.
- **A Mouseion-side "not interested" status.** It would bring back a hand-kept
  state that can drift from the Device, which ADR 0153 removed.
- **A Dismiss action for dead ends.** It would add stored learner state to
  silence a condition the classifier can already tell is unfixable.

## Consequences

- A Book added by mistake, or a duplicate (a Calibre push with a new UUID for
  an edition the learner already has), stays in To Read and in the Study
  corpus, where a duplicate's occurrences count twice. Merging duplicate Books
  is possible future work, decided if it happens.
- A leftover per-book Classical Book on a withdrawn definition (before ADR
  0128's whole-Work Books) can no longer be removed and stays beside its
  Work's Book. None exists in production.
- To Read, On hold and Read only grow. Reading's sections and filters are what
  keep them navigable.

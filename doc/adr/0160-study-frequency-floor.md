# ADR 0160: Study frequency floor

Status: **Accepted; implementation follows [#3375](https://github.com/justin-hayes/mouseion/issues/3375)** · Date: 2026-12-06 ·
Author: Justin + OpenCode

Specified in [#3375](https://github.com/justin-hayes/mouseion/issues/3375).
Amends [ADR 0134](0134-study-in-mouseion-vocabulary-review.md) §4 and
[ADR 0156](0156-reading-driven-new-words.md) decision 4. It changes no stored
shape and needs no migration.

## Context

Nothing stops Study from offering a word because it is rare. A candidate is any
effective vocabulary identity the Books in Reading contain at least once, and
frequency only orders the stream (ADR 0156). Lookups move rare words to the
front: a word upcoming once in the Current reading and looked up once leads
tier 1. Two Italian words with a library total of 2 entered Study that way.

The learner's own Books cannot tell a rare word from a common one in the tail.
Measured on 2026-12-06 with one Book in Reading per language (101,595 German and
19,858 Italian tokens), and wordfreq 3.1.1 Zipf scores:

- About half of the candidates occur once in the library.
- A library floor of 3 would cut 923 German and 789 Italian words that are
  common in the language (Zipf ≥ 4: *Abschied*, *abhängig*, *abitudine*,
  *accesso*), and keep one-Book topic words that are rare in the language
  (*Ablaßhändler* 5×, *angevinisch* 7×).
- The same count means very different things as the library grows: 3 in 20k
  tokens is 150 per million, 3 in 2M tokens is 1.5.
- Most Italian identities that are frequent in the library but absent from
  wordfreq are lemmatizer errors (*alzarmiare*, *dirmare*, *noscere*).

ADR 0134 §4, after ADRs 0018 and 0090, used no external frequency list. That
stays true for ordering ([#3356](https://github.com/justin-hayes/mouseion/issues/3356)); deciding
whether a word is worth studying at all is a question about the language, not
about the learner's library.

## Decision

1. **A word below the Study frequency floor is never offered as a new word.**
   The floor is a language-wide frequency of **Zipf 3.0**, about once per
   million words, from External frequency evidence. It is one named,
   provisional constant in the domain package, the same for every language it
   covers, not a setting.
2. **It applies before every tier, and nothing lifts a word over it.** Upcoming
   counts, Lookups and library frequency still order the words that pass, but
   none of them admits a word below the floor. A word in a taken batch that is
   not yet introduced is dropped at the next plan; its prepared material is left
   unused.
3. **It is worked out from current evidence.** Nothing about it is stored on a
   word, so a word's standing follows the Corpus and any confirmed Lemma
   correction.
4. **A word's language frequency sums its forms.** It is the wordfreq frequency
   of its canonical lemma plus that of every distinct surface form of the
   identity in the Corpus, as a Zipf score. Summing fixes inflected verbs
   (*accorgere* 2.68 → 4.44). Its errors admit words rather than cut them: a
   separated German prefix verb counts its stem's forms, and a bad lemma passes
   on its real surface; the Wrong-word report fixes the second.
5. **Only new words are affected.** A word already in study keeps its progress
   and reviews; Discard stays the way to drop one. The Study evidence page's
   waiting count leaves out words below the floor.
6. **Idioms have no floor**, and neither has a study language without External
   frequency evidence. wordfreq covers `de`, `it`, `fr` and `el`; Latin and
   Ancient Greek have no floor until another frequency source is chosen. Modern
   Greek has only wordfreq's small list, which omits forms below about Zipf 3,
   so a few `el` words near the floor are cut that the large list would admit.
7. **The data ships as a generated table.** A `tools/` script pinned to
   `wordfreq==3.1.1`, outside `nlp/uv.lock`, generates one table per covered
   language, committed and embedded in the Go server. wordfreq's data is frozen,
   so the table does not go stale. Its CC-BY-SA 4.0 terms permit shipping it
   (ADR 0111); it gets a row in `doc/third-party-data.md` and a notice beside
   the file. Only a pass or fail reaches the learner, so no surface shows a
   notice.
8. **Book detail's Lookups mark a word that is too rare.** A resolved Lookup
   whose word is below the floor and not in study shows a neutral
   `StatusBadge` with "Too rare to study", titled "Used less than about once
   per million words of German" (the Book's language). A multiword Lookup
   marks each such word. An unresolved Lookup shows nothing.

## Consequences

- Rare words stop entering Study, including words the learner looked up, and
  the Lookups list says which Lookups will not become cards.
- Common words a small library has seen once or twice stay eligible, so the
  floor does not shrink as Reading shrinks.
- Bad lemmas no longer reach Study through their library count, except where a
  real surface rescues them.
- With the floor at 3.0, about 41% of German and 14% of Italian candidates
  were below it on 2026-12-06.
- A word wrongly cut cannot be studied until the floor or its lemma changes.
  The indicator makes such words visible; raising or lowering the constant is a
  one-line change.
- Latin and Ancient Greek behave as before.

## Alternatives considered

- **A floor on the library count.** Rejected: with few Books it cuts common
  words seen once and keeps one-Book topic words. A version scaled by Corpus
  tokens fixes the growth problem but not the tail's noise.
- **Either the library count or language frequency.** Rejected: the library
  route readmits the topic words the floor is meant to cut.
- **Demote words below the floor instead of excluding them.** Rejected: the
  stream reaches the tail in the end.
- **Let Lookups rescue a word.** Rejected: a Lookup of a rare word served the
  sentence it was made in.
- **The lemma string alone.** Rejected: it cuts common inflected verbs.
- **A lemma and part-of-speech table from lemmatizing wordfreq's list offline.**
  Rejected: context-free lemmatization guesses on ambiguous forms, and it is a
  heavy build step for a small gain.
- **wordfreq in the NLP service, over gRPC.** Rejected: it puts a frozen table
  behind a network call on Study's planning path and adds an NLP dependency.
- **Blend language frequency into tier 5's order.** Rejected in
  [#3356](https://github.com/justin-hayes/mouseion/issues/3356); ordering stays
  on the learner's library.

## Related

- [ADR 0018: Remove global frequency dataset (DWDS) import](0018-remove-dwds-frequency.md)
- [ADR 0090: Select rarer Book vocabulary by library total](0090-library-total-book-vocabulary-selection.md)
- [ADR 0111: Third-party licence posture](0111-third-party-licence-posture.md)
- [ADR 0134: Study is in-Mouseion vocabulary review](0134-study-in-mouseion-vocabulary-review.md) (§4 amended)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md) (decision 4 amended)
- [Study](../features/study.md)

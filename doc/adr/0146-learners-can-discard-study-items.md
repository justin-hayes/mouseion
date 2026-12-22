# ADR 0146: Learners can discard Study items

Status: **Accepted; implemented (#3037); §8 amended by [ADR 0208](0208-corpus-opens-on-a-vocabulary-view-across-books.md)** · Date: 2026-11-30 ·
Author: Justin + OpenCode

Amends [ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
§1 and §3, and [ADR 0141](0141-boosts-order-new-words-the-current-reading-is-a-focus.md)
(Boost completion). Relies on
[ADR 0135](0135-study-reports.md) and
[ADR 0137](0137-idioms-are-study-items.md).

## Context

Study offers every eligible vocabulary identity in the Corpus, most frequent
first. Some are real tokens the analyzer got right but that are not worth
learning: German *31er* ("the number 31 bus", in *Und dass er mich mal im 31er
gesehen habe*) is a noun to Stanza and passes every eligibility rule. The
learner's only answers today are wrong for it. **Already known** claims
knowledge the learner does not have and counts the word as Mature in coverage.
A **Wrong-word** report is for a wrong identity, and an **Occurrence
exclusion** removes one occurrence, not the word.

ADR 0136 removed Known vocabulary and said nothing else marks a word as known.
A per-identity learner state looks like that coming back; this ADR records why
it is a different thing.

## Decision

1. **Discard is a learner answer on a Study item.** The learner can discard a
   word or an Idiom when Study introduces it, or on one of its reviews in
   Today. It takes effect at once, with an undo on the next card, and no
   confirmation. The action names what it discards (headword, and part of
   speech for a word) and says it applies everywhere, so it is not mistaken for
   a Wrong-word report, which stays beside it.
2. **It is keyed like Study progress.** A Discarded item is the owner, study
   language and Study progress identity of the item: the vocabulary identity
   for a word (language, canonical lemma, part of speech, lexical
   discriminator), or the headword for an Idiom. It applies across the whole
   Corpus, including Books added later. Another part of speech of the same
   lemma is a separate item. Confirmed Lemma corrections apply: an occurrence
   corrected to a Discarded identity is Discarded.
3. **It claims no knowledge.** A Discarded item is never Mature by being
   discarded. ADR 0136's rule stands: Mature is the one claim of knowledge.
4. **Study never offers it.** A Discarded item is not a candidate for New-word
   batches, Boosts or Study material preparation. Discarding a new word in a
   taken batch shrinks the batch: nothing replaces it, and it does not count
   against the day's new-word cap.
5. **An item in study is held, not reset.** It keeps its Study progress and
   Learned meaning, gets no reviews or Fluency, is not part of Today's finish
   line and does not fall overdue. Restoring it resumes where it was; its due
   date moves later by the time it was Discarded, as after a dismissed
   Wrong-word report.
6. **Discarded words leave the coverage total.** This amends ADR 0136 §3:
   tokens whose effective vocabulary identity is Discarded leave the
   analyzable-token total of Mature coverage, the in-study figure and the
   Vocabulary coverage band. Occurrence exclusions still stay in the total.
   Idioms still do not change coverage.
7. **Boosts treat it as no longer offerable.** A Discarded item on a Boost is
   done for completion. Restoring it while the Boost is active makes it
   remaining again, in its place in the Boost's list. Completion stays derived.
8. **Restoring.** The Corpus page lists the language's Discarded items, each
   with **Restore**. A Book's detail page shows Discarded as a word state
   beside Mature, in study and not yet introduced, with **Restore**. Restoring
   is the only vocabulary edit either page makes.

## Consequences

- Coverage stops being a function of a Book's analysis and the learner's Study
  progress alone: Discarded identities enter its denominator. Coverage
  subtracts the learner's per-Book counts of Discarded identities when it is
  read, so discarding or restoring needs no rebuild of those counts.
- A new learner-owned table of Discarded items, additive and forward-only
  (ADR 0038, ADR 0070), deleted with its owner.
- Tokens with digits, such as *31er*, still pass eligibility. Whether a lemma
  containing a digit should be ineligible for every learner is a separate
  decision and issue.

## Alternatives considered

- **Use Already known.** Rejected: it inflates coverage with words the learner
  does not know and would make them Mature.
- **Keep Discarded words in the coverage total**, like Occurrence exclusions.
  Rejected: a Book with discarded words could never reach the top band, and the
  learner has said these words are not vocabulary to learn.
- **Key by lemma regardless of part of speech.** Rejected: everything else in
  Study keys by vocabulary identity.
- **Delete Study progress on discard.** Rejected: a mistaken discard would cost
  progress.
- **Only an automatic filter** (digits, proper names). Rejected as the whole
  answer: no rule catches every word a learner judges useless; it may still be
  added separately.

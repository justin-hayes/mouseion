# ADR 0165: Distinct forms

Status: **Accepted; implemented (#3497 and its tickets)** · Date: 2026-12-08 · Author: Justin + OpenCode

Amends [ADR 0157](0157-mature-reviews-rotate-contexts.md) decision 4 (the
tie-break within a step) and extends
[ADR 0164](0164-keep-going-after-done.md) decision 2 (the reading weight).
Evidence:
[Scheduling alternatives for an on-demand Study stream](../research/study-scheduling-alternatives.md),
Part 4. It changes no stored shape and needs no migration.

## Context

A learner who knows *sehen* can still stop at *sah* or *gesehen* on the page,
and the same holds for Greek aspect stems (*βλέπω*, *είδα*) and the Italian
passato remoto (*vedere*, *vide*). Study keeps one memory per word, and a
Mature word comes back only when it is due. Rotation (ADR 0157) shows a Mature
word in a form Study has not shown when it can, but it treats *schönen* after
*schön* the same as *sah* after *sehen*, and nothing decides *when* a known word
should come back because of a form.

The evidence that a form needs its own practice is suggestive, not settled.
Advanced L2 learners show no masked priming from regular inflected forms to
their stems (Silva & Clahsen 2008). In Duolingo's learning traces, practising
other forms of a lemma did not measurably help recall of a form, whether or not
the form looked like the lemma. Both are far from recognition while reading,
and the learner's own evidence page has too few Mature encounters to show a
gap yet. A memory per form would need a migration and multiply cards; this
decision adds only what can be undone without one.

## Decision

1. **B is about recognising a known word in a form Study has not shown, while
   reading.** Producing forms belongs to production cards, and grammatical
   roles and constructions stay with Sentence study (ADR 0110). The separable
   split is already part of a form (ADR 0157 decision 4), so *fängt … an* is
   covered.

2. **A Distinct form is defined by its stem, against the forms Study has
   shown.** A form of a word is distinct when, after normalisation, its longest
   common prefix with every form Study has shown for the word (its Study
   material's target and every used Review context's) covers less than 60%
   of the shorter of the two (`DistinctFormPrefixShare`, provisional).
   Normalisation folds case everywhere, and per language:

   | Language | Strips | Keeps |
   |---|---|---|
   | Modern Greek | tonos, dialytika | |
   | Italian | grave and acute accents | |
   | French | accents, cedilla | |
   | German | | umlauts, ß |

   A language without an entry folds case only. So *sah*, *gesehen*, *vide*,
   *είδα*, *έγραψα* and *fährt* (against *fahren*) are distinct; *schönen*,
   *parlò*, *γράφει* and *achète* are not. A form the lemmatiser assigns to
   another word is not a form of this one; B does not correct lemmas.

3. **Review contexts prefer a Distinct form within each step.** ADR 0157
   decision 4's four steps keep their order. Within a step, a Distinct form
   ranks first, before a different feature set, a different surface and sentence
   quality. This applies wherever a Review context is used: Today's Mature
   reviews and Keep going.

4. **Keep going favours a review that would show a Distinct form.** A Mature
   word whose ready Review context shows a Distinct form has its reading weight
   multiplied by 1.5, or by 2 when that form is in Upcoming text
   (`DistinctFormWeight`, `UpcomingDistinctFormWeight`, provisional). Its
   reason names the form: *Coming up: "sah" 3× in Der Process*. Keep going
   reads the shown surfaces and the per-Book upcoming counts of a form for
   this; it adds no stored state and needs no migration.

5. **Nothing else about scheduling changes.** A Distinct form never makes a
   word due in Today, so ADR 0156 decision 1 stands as ADR 0164 amended it.
   Only Mature words rotate, and Study keeps one memory per word.

6. **The Study evidence page splits unshown forms.** Its "Mature, in a form
   Study has not shown" row becomes two: in a Distinct form, and in another
   form not shown. It is worked out from existing data each time the page is
   read and is stored nowhere.

7. **A memory per form is reconsidered on evidence.** For a language, once
   there are at least 100 Encounters of Mature words in Distinct forms Study
   has not shown, and Lookups per 100 Encounters in them are at least twice the
   rate in forms Study has shown, the question of a memory per form reopens as
   a decision. The trigger opens a decision; it changes nothing by itself.

## Consequences

- A Mature word's next Review context is more often a stem change than a new
  ending, in Today and in Keep going.
- A learner using Keep going sees words coming up in a stem-changed form in
  their reading before they reach them.
- The evidence page shows whether Distinct forms are where the learner still
  looks words up, which is what the reopening trigger reads.
- The prefix rule is a heuristic. It misses a stem change late in a long word
  and can flag a regular change early in a short one; the threshold is a
  one-line change, and the normalisation table is per language.
- B depends on the lemmatiser: a Greek aorist assigned to the wrong lemma is
  invisible to it.

## Alternatives considered

- **A memory per form or per stem class.** Deferred to the trigger in decision
  7: it needs a migration and multiplies cards, on evidence that so far comes
  from priming studies and beginner production data.
- **Any unshown form counts.** Rejected: every adjective ending would qualify,
  diluting the signal.
- **Dictionary key forms only** (the forms line's principal parts and plurals).
  Rejected as the definition: it covers no Greek verbs and depends on
  Wiktionary. It may be added later as a second signal.
- **Strip every diacritic, or none.** Rejected: stripping hides German umlaut
  stem changes (*fährt*), and keeping them makes regular French and Italian
  accent shifts look distinct.
- **An upcoming Distinct form pulls the word into Today.** Rejected: it would
  change Today's schedule from reading data, which ADR 0156 forbids. Keep going
  covers it for a learner who wants it.
- **Rotate words before they are Mature.** Rejected for now: ADR 0157 keeps the
  introducing sentence while a word is being learned, and nothing yet says that
  is wrong.
- **Select for grammatical roles too.** Rejected: roles belong to Sentence
  study (ADR 0110), and there is no evidence on transfer of retention between
  roles.

## Related

- [ADR 0110: Philological reading competence boundary](0110-philological-reading-competence-boundary.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
- [ADR 0157: Mature reviews rotate contexts](0157-mature-reviews-rotate-contexts.md)
  (decision 4 amended)
- [ADR 0164: Keep going after Done](0164-keep-going-after-done.md) (decision 2
  extended)
- [Study](../features/study.md)
- [Scheduling alternatives for an on-demand Study stream](../research/study-scheduling-alternatives.md)

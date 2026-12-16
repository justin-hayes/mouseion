# ADR 0196: Priming is its own surface again

Status: **Proposed** · Date: 2026-12-16 · Author: Justin + OpenCode

Blocked by [ADR 0194](0194-set-aside-replaces-discard-and-study-reports.md),
whose Set aside its cards offer. Supersedes
[ADR 0191](0191-the-checklist-merges-priming-and-screening.md) for what
[ADR 0195](0195-today-sorts-out-known-words.md) leaves of it: the Checklist,
the Checklist page, Not yet and the one Already-known rule. Amends
[ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md)
§5 (no Already known on the Primer card, and no Pre-screened word). Keeps
[ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md)'s
Primer words and ranking. The stored shape is settled here, before any SQL is
written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

## Context

ADR 0191 put Priming and Screening on one surface because both asked "which of
these words do I already know?". The question turned out to be two:

- For a word the learner has **met**, it is a new-word question, and ADR 0195
  answers it in Today.
- For a word in the **reading ahead** that the learner has not met, the point
  is a taste of the vocabulary before reading it. Knowing the word matters only
  so that the learner need not see it again.

Once Most common moves to Today, the Checklist holds only Coming up, and its
Checklist page then serves only to skip known words before the cards begin.
The learner prefers one card per word to the switch from a list to cards, and
Set aside (ADR 0194) already removes a word they know well.

## Decision

### §1 One surface, called Priming

The Checklist is retired as a surface and a term; its one remaining source
becomes **Priming** again, at `/{language}/study/priming`. The Study page, the
Done page and the Study overview row each show one Priming link while the
language offers it, with its figure: "N coming up in *Book*". The Checklist
addresses and form endpoints redirect to Priming and record nothing. The
languages, the source Book and the Primer-word qualification and ranking are
unchanged (ADR 0178 §3 as amended by ADR 0190 and ADR 0191 §2, except that a
Pre-screened word no longer exists to be left out).

### §2 The span is a setting

The span is a per-language Study setting, **Priming span**: about 10, 25 or 60
pages (`PrimerSpanShort`, `PrimerSpanDefault`, `PrimerSpanLong`), default 25.
It is set beside New words a day, and starting a Primer session asks for no
span. Changing it changes the next session.

### §3 A Primer session is cards only

Starting records one Primer session holding every qualifying Primer word in the
span, ready or not, one card each in rank order. There is no Checklist page.
Ready cards are served first and waiting cards after them, with the count being
prepared, as ADR 0191 decision 6 has it. Progress is "N of M" over the
session's cards. Leaving keeps what was answered, and the next session starts
afresh from the Reading position then (ADR 0190 §3).

### §4 The Primer card

- **Front:** the citation headword, with its article where the language has
  one, its part of speech and its New-word reason.
- **Answer side:** the Gloss of its Study material, the part-of-speech line and
  the forms line. No sentence, translation or source Book, as today.
- **Answers:** **Again** brings the card back later in the session; **Got it**
  retires the word from Primer cards, as today. **Set aside** (ADR 0194) is on
  both sides; it is how the learner says the word is known well enough not to
  be shown. Already known is not offered.

### §5 Pre-screened words are retired

A Primer card claims no knowledge and nothing waits to take effect: the
Pre-screened word and its claim on first meeting are retired, and so is ADR
0191 decision 4's rule as it applies to Priming. A set-aside word the learner
later meets in Read text stays set aside; sorting it as Already known (ADR 0194
§3) makes the claim. Every Pre-screened word becomes a set-aside word recorded
from its Primer card's Study material, if any.

### §6 Priming does not change Today

Again and Got it on a Primer card leave Today's new-word order alone. A primed
word the learner then meets is already favoured by the reading-driven order
(ADR 0156, tiers 1 and 2). The Study evidence page still counts a word as
primed when a Primer card of it was answered, and leaves set-aside words out of
both rows.

### §7 Preparation

The Primer preparation lane is unchanged: it prepares every word in the
learner's Priming span ahead, and a session queues any of its words still
unprepared when it starts.

## Stored shape

Forward-only and additive (ADR 0038, ADR 0070):

- `study_language_setting` gains a nullable `primer_span` integer, checked to
  the three span values; null reads as `PrimerSpanDefault`.
- `study_primer_batch` and `study_primer_card` stay. `study_primer_card.checked_at`
  and the `already-known` first answer are no longer written; existing rows keep
  them as history.
- The conversion of Pre-screened words in §5 is a data-only backfill in its own
  migration, idempotent by the word's identity, writing set-aside rows (ADR 0194
  §6).

## Consequences

- Priming is one card per word from start to finish, with no list.
- A learner who knows most of the coming words taps Set aside on each of them,
  where the Checklist page needed only the unknown ones changed.
- A known word from the reading ahead no longer gains coverage when it is first
  met; the learner sorts it as Already known if they want it counted.
- Study keeps two places: Today for words met, Priming for words ahead.
- The migrations need human review.

## Alternatives considered

- **Keep the Checklist page for Coming up.** Rejected: the learner prefers one
  card per word to switching from a list to cards.
- **A Checklist card holding many words.** Rejected for the same reason.
- **Already known on the Primer card, with the Pre-screened claim.** Rejected:
  Set aside already removes a known word, and the claim that waits for a first
  meeting was the most complex rule of the Checklist.
- **Got it puts the word ahead of Today's new words once met.** Rejected: the
  reading-driven order already favours it.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
- [ADR 0178: Primer words prepare the learner for upcoming reading](0178-primer-words-prepare-the-learner-for-upcoming-reading.md)
- [ADR 0190: Priming is its own surface, and Primer cards pre-screen](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md) (§5 amended)
- [ADR 0191: The Checklist merges Priming and Screening](0191-the-checklist-merges-priming-and-screening.md) (superseded)
- [ADR 0194: Set aside replaces Discard and Study reports](0194-set-aside-replaces-discard-and-study-reports.md)
- [ADR 0195: Today sorts out known words](0195-today-sorts-out-known-words.md)
- [Study](../features/study.md)

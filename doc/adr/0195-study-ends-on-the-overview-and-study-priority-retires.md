# ADR 0195: Study ends on the overview, and Study priority retires

Status: **Accepted; implementation follows [#4094](https://github.com/justin-hayes/mouseion/issues/4094); the Checklist session and link in §1–§3 retired by [ADR 0197](0197-the-checklist-is-retired.md) §1 and §6; §1's finished-Today No new words today Undo exception amended by [ADR 0204](0204-no-new-words-today-is-retired.md) §4** · Date: 2026-12-16 · Author: Justin + OpenCode

Specified in [#4094](https://github.com/justin-hayes/mouseion/issues/4094).
Amends [ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md)
§9 (the Done link) and the earlier Today Done state, and
[ADR 0145](0145-each-study-language-has-a-study-status-and-priority.md)'s
priority decisions; Study status stands. Cards left today are the daily plan's
incomplete entries ([ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md)
§5). The stored shape is settled here, before any SQL is written
([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

## Context

When a language's daily session finishes, the learner lands on a Done page
that stacks up to 15–20 lines: "Today is finished", status lines, what is
being prepared, Reported words, the Checklist link, words waiting for a read
sentence, words with no suitable context, words withdrawn by a correction, and
Sources. None of it is a next step.

The Study overview is crowded the same way. Each row carries the due count,
the batch figures, an "N more new words are ready" count that can overstate
what Today would offer, the Study status control, Move up and Move down, the
Study evidence link and the Checklist link, on a page meant for one-handed
phone use.

Study priority (ADR 0145 §5) orders a list of about four languages with Move
up and Move down, and needs about thirty lines of rules for re-numbering and
swaps.

## Decision

### §1 Activities end on the overview

- The daily session, a Checklist session, a Study report's remediation and
  dismissal (when no open report is left) and End session all return to the
  Study overview. A finishing activity adds a message naming the language
  ("German: today's study is complete.").
- A language's Study page with nothing left to serve redirects to the
  overview.
- This amends ADR 0190 §9's Done link and the earlier Today Done state.

### §2 The Study details page

Each language Study serves has one read-mostly **Study details page** holding:

- the Study status control;
- New words a day;
- the Checklist link;
- Reported words;
- Discarded words;
- Study evidence;
- preparation counts and words waiting for a read sentence;
- words withdrawn by a correction or with no suitable context;
- Sources.

It prepares nothing and records nothing when opened.

### §3 The overview row

Each row shows the language, its status when not Acquiring, today's cards left
(the incomplete entries of its daily plan, ADR 0193 §5) or Done, one Start or
Continue action, the Checklist link when offered, and Details.

The batch figures, "N more new words are ready", the status control and the
Study evidence link leave the row.

### §4 Study priority retires

This amends ADR 0145's priority decisions; Study status stands.

- Rows are ordered as follows:
  - languages that are not Paused, those with cards left today first, then the
    rest;
  - within each, the most recently studied first (the latest recognition or
    Production review in the language), then by name;
  - then the Paused group, ordered the same way;
  - then languages Study does not serve, by name.
- The focus card shows the first language with cards left in that order.
- The priority actions redirect to the overview and record nothing.

### §5 Stored shape

The priority position is no longer read or written. Dropping it is left to a
later, human-reviewed migration. Nothing new is stored.

## Consequences

- Every Study activity ends in one place, the overview, which shows what is
  left in the other languages. No page exists only to say a session is done.
- Settings and information that are not a next step have one home per
  language, reachable from the overview row and the session header.
- The overview row is short enough for one-handed phone use, and drops a
  new-word figure that could be wrong.
- The overview orders itself from what the learner is doing; one pure rule
  over status, cards left and last studied time replaces the priority rules and
  their re-numbering.
- The overview stays a list that records nothing when opened, apart from
  making a missing daily plan (ADR 0193 §2). The details page makes no plan.
- Old links to the priority actions keep working as redirects that record
  nothing.
- The unused priority column stays until a later migration drops it.

## Alternatives considered

- **Keep the Done page and trim it.** Rejected: whatever stays on it is still
  not a next step, and the learner then needs another click to reach the
  overview.
- **Keep the settings and information on the overview row.** Rejected: the
  row is the next-step list; settings change rarely and fit one page per
  language.
- **Keep Study priority beside automatic ordering.** Rejected: with about four
  languages, ordering by cards left and recent study puts the current work on
  top without the learner maintaining an order.
- **Drop the priority column in the same change.** Rejected: dropping a column
  is destructive and needs its own human-reviewed migration; nothing reads it
  once this ships.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
- [ADR 0145: Each study language has a Study status and priority](0145-each-study-language-has-a-study-status-and-priority.md) (priority decisions amended)
- [ADR 0190: Priming is its own surface, and Primer cards pre-screen](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md) (§9's Done link amended)
- [ADR 0191: The Checklist merges Priming and Screening](0191-the-checklist-merges-priming-and-screening.md)
- [ADR 0193: One daily session works from a daily plan](0193-one-daily-session-works-from-a-daily-plan.md)
- [Study](../features/study.md)

# ADR 0204: No new words today is retired

Status: **Accepted; implementation follows [#4284](https://github.com/justin-hayes/mouseion/issues/4284); the clause of §4 by which raising New words a day or a Study status re-plan restores `setting` removals amended by the [2026-12-29 amendment to ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md#amendment-2026-12-29-the-days-plan-does-not-grow) (A1, A2)** · Date: 2026-12-19 · Author: Justin + OpenCode

Specified in [#4280](https://github.com/justin-hayes/mouseion/issues/4280).
Supersedes the No new words today clauses of
[ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md) §3 ("none when
No new words today is set"), §6, §9 and §11 ("the No new words today flag"),
and amends [ADR 0195](0195-study-ends-on-the-overview-and-study-priority-retires.md)
§1's finished-Today Undo exception. New words a day stays the learner's daily
intake control. A structural migration drops the plan's flag column (§5).

## Context

The Study session header carries **No new words today** (and its **Undo No
new words today**) beside tomorrow's forecast and the reviews left today. It
is a second intake control beside **New words a day**, competing for attention
on every card.

New words a day already offers 0, and changing it re-plans today's unshown new
words at once ([ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md)
§6, §9). The day-scoped control therefore duplicates it, while keeping a flag,
two routes, a re-plan path and a schema column alive.

The learner accepts one behaviour change: New words a day set to 0 persists
until the learner raises it, whereas No new words today expired at the next
Study day.

## Decision

### §1 No new words today is retired

The control and its Undo leave the session header and the idle Today page.
New words a day (0, 5, 10, 20, 30, default 10) on the Study details page is
the only intake control.

### §2 Tomorrow's forecast stays

"About N reviews tomorrow" stays in the session header beside the reviews left
today, with the same meaning as in ADR 0193 §9.

### §3 Old addresses record nothing

`POST /study/no-new-words-today` and `POST /study/no-new-words-today/undo`
join the retired Study form addresses (ADR 0197 §5, ADR 0202 §3). They are
CSRF-checked, scoped to served languages, and answer 303 to the language's
Study page, recording nothing.

### §4 Existing removals stand

The `setting` tombstones the flag wrote stay as they are and keep their slots:
top-up and saving the same or a lower New words a day leave them removed, and
nothing replaces them. Raising New words a day relative to its previous value,
or a Study status re-plan, restores eligible tombstones under the ordinary
rules. Finished-Today no longer has an exception for the Undo.

Amended by the
[2026-12-29 amendment to ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md#amendment-2026-12-29-the-days-plan-does-not-grow)
(A1, A2): raising New words a day or changing the Study status no longer
restores a tombstone, and topping up is gone (A4).

### §5 The flag and its column go

The daily plan loses the flag. A structural migration drops
`study_day_plan.no_new_words_today` once no code reads or writes it
(ADR 0038). Its down migration re-adds the column as
`boolean DEFAULT false NOT NULL`.

### §6 Supersessions

This ADR supersedes the No new words today clauses of
[ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md):

- in §3, "(none when No new words today is set)";
- in §6, the trigger "No new words today (and its undo)" and the bullet "No
  new words today removes every unshown new word, and its undo restores them";
- in §9, the sentence "No new words today applies until the next Study day."
  and "Beside it" in the forecast sentence;
- in §11, "the No new words today flag" in the `study_day_plan` stored shape.

This ADR also amends ADR 0195 §1's finished-Today Undo exception: a finished
Today keeps only cards, receipts and waiting words open, with no No new words
today Undo.

ADR 0193's and ADR 0195's Status lines note this supersession and amendment
and link here.

## Consequences

- The session header shows tomorrow's forecast and the reviews left today, and
  no intake control; the idle Today page shows no intake control either.
- A learner who wants no new words sets New words a day to 0 on the Study
  details page, and it stays 0 until they raise it.
- Stale No new words today forms and links are harmless: they land on the
  language's Study page and record nothing.
- Today's plans that had the flag set keep their removed new words and their
  slots; no later change of setting or status that day restores them (ADR 0193,
  2026-12-29 amendment, A1 and A2). The next Study day plans from New words a
  day as usual.
- The daily plan has one intake rule, and `study_day_plan` loses its
  `no_new_words_today` column.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0193: One daily session works from a daily plan](0193-one-daily-session-works-from-a-daily-plan.md) (§3, §6, §9 and §11's No new words today clauses superseded; its 2026-12-29 amendment amends §4 here)
- [ADR 0195: Study ends on the overview, and Study priority retires](0195-study-ends-on-the-overview-and-study-priority-retires.md) (§1's finished-Today Undo exception amended)
- [ADR 0197: The Checklist is retired](0197-the-checklist-is-retired.md) (§5's retired Study form addresses)
- [ADR 0202: Already known is retired](0202-already-known-is-retired.md) (§3's retired address)
- [Study feature document](../features/study.md)

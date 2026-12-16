# ADR 0177: Lookups count once per occurrence

Status: **Accepted; implemented by [#3599](https://github.com/justin-hayes/mouseion/issues/3599) and [#3600](https://github.com/justin-hayes/mouseion/issues/3600) (spec [#3598](https://github.com/justin-hayes/mouseion/issues/3598)); superseded by [ADR 0194](0194-lookups-are-evidence-only.md) for ordering only; once-per-occurrence evidence counting stands** · Date: 2026-12-09 · Author: Justin + OpenCode

Amends [ADR 0156](0156-reading-driven-new-words.md) decisions 5 (Lookups
count by resolved identity) and 10 (the Study evidence page). It changes no
stored shape and needs no migration: [ADR 0143](0143-device-credentials-and-the-koreader-integration.md)
still stores one row per lookup event.

## Context

ADR 0156 decision 5 says every Lookup the learner has made counts. Storage
keeps every lookup event, so a dictionary retry of the same occurrence — the
inflected form first, then the lemma with the same text still selected — stored
two rows and counted twice. A learner who retried a word once reached tier 4's
`LookupMinCount` without having looked at two places, and the Study evidence
page showed two Lookups for one moment of reading. Book detail also shows one
card per occurrence; the count and the evidence event should name the same
occurrences the list shows.

## Decision

1. **Lookup counts are per occurrence.** A Lookup counts once it resolves to an
   occurrence whose effective vocabulary identity is the word, and that
   occurrence counts once, however many Lookups name it. Repeats of one
   occurrence are merged the way Book detail merges them: a resolved Lookup's
   occurrence is the token it resolved to in the Book's current analysis, and a
   Lookup with no token is keyed by its Document digest, selection and context
   before and after. The looked-up word is never part of the key, because a
   dictionary retry changes it. Two occurrences of one word still count twice.
   Unresolved Lookups count nothing, and every occurrence the learner has
   looked up counts, with no time window. This replaces ADR 0156 decision 5's
   "Every Lookup the learner has made counts", and applies to "looked up N×" on
   the Book's word list and to the per-identity and language-wide counts that
   order Study.
2. **A Lookup event takes the occurrence's newest Lookup time.** On the Study
   evidence page, a Lookup is classified at the occurrence's newest Lookup
   time, and the Lookups column counts each occurrence once. This replaces
   ADR 0156 decision 10's "a Lookup at its own time".

Storage is unchanged. Every lookup event is still stored (ADR 0143), the merge
happens only when Lookups are read, and no backfill is needed.

## Consequences

- A dictionary retry of a resolved occurrence counts once, matching the one
  card Book detail shows for it; an unresolved Lookup still counts nothing.
- A learner who looked up two different occurrences of a word still reaches
  `LookupMinCount`, and the tier 4 reason names the occurrences.
- The Study evidence page classifies a merged Lookup at the newest time it was
  looked up, so a retry cannot move an older event into a later Study state.
- The counts stay computed on read; a resolution or Lemma correction that
  changes an occurrence's word changes its count as before.
- Hiding a resolved occurrence with no word still leaves no trace in the list
  or the counts, because the count skips no-identity occurrences already.

## Alternatives considered

- **Count Lookups by event.** Rejected: it counts retries and makes one
  occurrence reach a tier that means "looked up repeatedly at several places".
- **Deduplicate in intake.** Rejected: it would drop a stored event and break
  ADR 0143's one-row-per-lookup-event record, and a retry may resolve
  differently from the first event.
- **Store the merge.** Rejected: it goes stale with the Book's current
  analysis, and the stored events already hold everything the read needs.

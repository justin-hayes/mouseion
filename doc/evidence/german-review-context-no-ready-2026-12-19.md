# German Review-context preparation gaps, 2026-12-19

Issue: [#4272](https://github.com/justin-hayes/mouseion/issues/4272), the diagnosis slice split out of [#4267](https://github.com/justin-hayes/mouseion/issues/4267). The follow-up proposal is [#4276](https://github.com/justin-hayes/mouseion/issues/4276). Nothing here changes production code.

## Question

Why do German Mature reviews still fall back to the introducing sentence when no ready Review context exists? For each German Mature word due by the end of the next Study day with no ready context, and each word shown the introducing sentence in a Mature review on a recent Study day, which preparation path explains the missing context: an exhausted Corpus, the page cap, disagreeing assessments, candidates outside Read text, or something else?

## Inputs and pins

- **Learner and Corpus:** Justin's German (`de`) account: 2,956 Mature words out of 3,022 non-withdrawn `de` progress rows.
- **Database:** a `pg_dump` of the live database taken at 2026-12-19 13:21 UTC into the scratch file `~/.cache/scratch/issue-4272/mouseion.dump`, restored into a throwaway PostgreSQL 19 container, `mouseion-4272-postgres`. The copy's schema was at migration 170, the same as this commit. `ANALYZE` rebuilt planner statistics on the copy; no table row changed. The copy held 881 `study_review_context` rows (newest 2026-12-19 04:01:32.423769Z) and 101 `study_review_context_scan` rows (newest 2026-12-19 04:02:49.234737Z), the same counts and newest times as the live database. The run started at 2026-12-19 13:30:43 UTC; the preparation window ended 2026-12-21 04:00 UTC (the start of the Study day after the next one in Europe/Berlin), and the language's newest Corpus change was 2026-12-19 06:39:35 UTC.
- **Words:** two sets, with no overlap.
  - **Due by the end of the next Study day (31 words):** German Mature, non-held, rotating words whose `domain.StudyReviewDue` falls before the window end and that have no ready Review context. Exhausted words are included so their cause can be shown; none had a scan that still stood at the run.
  - **Shown the introducing sentence on a Study day (39 words):** distinct German words whose `study_review_log` row on 2026-12-15, 2026-12-17 or 2026-12-18 had `context_kind = 'introducing'`, `state_before.state = 'review'` and `state_before.scheduled_days >= 21` (the Mature threshold). There were 11 such reviews on 2026-12-15, 20 on 2026-12-17 and 8 on 2026-12-18, one per word; 2026-12-16 had none. Two of the 39 (`treten`, `zug`) are no longer Mature at the run (scheduled 2 days); their ranking was still run so the table covers them.
- **Code path:** the production `study.ReviewContextWorker` ranking: `upcomingForms`, `rankedCandidates` (through `otherScoredOccurrences`, the production Read-text rule, quality gate and ranking), and `prepareRanked` for currently rotating words. The store passed to the worker embedded the restored copy's `persistence.PostgresStore` and wrapped `ListVocabularyConcordance` to count pages read. The wrapper captured `RecordStudyReviewContext` and `RecordStudyReviewContextExhausted` in memory instead of forwarding them. The enricher was a counting stub that returned an error without contacting a provider, and `MaySend` refused every send, so the run made 0 enricher calls and 0 provider calls. Idioms and source evidence were off, as in the deployment (`MOUSEION_IDIOM_CARD_LANGUAGES` empty; German is not a source-evidence language). The tool was a temporary `//go:build diagnosis` test on branch `issue-4272-clever-koala`, removed before the commit and never merged.
- **No writes to the copy:** the tool's database connection set `default_transaction_read_only=on`. The wrapper captured 0 `RecordStudyReviewContext` calls and 3 `RecordStudyReviewContextExhausted` calls (the hypothetical exhaustion writes for `egal`, `fünf` and `gefunden`); none reached the copy. After the run the copy's `study_review_context` count and newest time were still 881 and 2026-12-19 04:01:32.423769Z, and `study_review_context_scan` was still 101 and 2026-12-19 04:02:49.234737Z. The throwaway container and the dump file were deleted immediately after the run.
- **Cause classification:** one cause per word, chosen in this order:
  1. `exhausted`: a scan still exhausts the Corpus, or the current run's complete read ranks nothing and skips nothing outside Read text, so a fresh exhaustion scan would be recorded.
  2. `page-cap`: the read stopped at the page cap with no candidate ranked.
  3. `other`: at least one candidate was ranked, so preparation would ask the provider; the table's Other description says which case applied.
  4. `all-assessed-disagree`: at least one occurrence is stored as assessed (all stored assessments on these words disagree) and nothing is ranked.
  5. `outside-read-text`: nothing is ranked, the read was complete, there is no stored assessment, and at least one passing occurrence was skipped as outside Read text.
  6. `other`: any remaining case (none occurred).
  `all-assessed-disagree` and `outside-read-text` can both have skipped occurrences outside Read text; rule 4 assigns a word with stored assessments to `all-assessed-disagree`, and the table still shows its skipped count. Rules 3 and 6 both produce `other`; only rule 3 occurred, and every such word has a description in the Other description column.

## Counts by cause

| Cause | Due (31) | Review day (39) | Total (70) |
|---|---|---|---|
| `outside-read-text` | 28 | 18 | 46 |
| `page-cap` | 0 | 0 | 0 |
| `all-assessed-disagree` | 2 | 9 | 11 |
| `exhausted` | 0 | 3 | 3 |
| `other` | 1 | 9 | 10 |
| **Total** | **31** | **39** | **70** |

## Observations

- **Outside Read text is the dominant cause.** 46 of the 70 words (28 of the 31 due words) rank nothing because every passing unassessed occurrence lies outside Read text. 67 of the 70 words skipped at least one passing occurrence outside Read text; all 31 due words did (551 skipped in total, 1–65 per word; 1,634 skipped across all 70). This is the expected Read-text rule (spec #3261, #3349, ADR 0159), but the learner sees only the introducing sentence.
- **The page cap did not stop any read.** Every word's concordance read finished (`complete = true`); the longest read was 7 pages of the 10-page cap (`hin`), 154 pages across the 70 words, and 55 pages across the due words. No word has cause `page-cap`.
- **Stored assessments are all disagreements and do not exhaust the ask cap.** 14 words have stored assessments (42 occurrences: 35 `different-meaning`, 6 `idiomatic`, 1 `not-this-lemma`, 0 `undefendable`), with at most 5 occurrences on one word (`reich`, `treten`). 11 words have nothing else ranked and are `all-assessed-disagree`; the other 3 (`daher`, `gefallen`, `zug`) still rank one unassessed in-Read candidate. The 11 `all-assessed-disagree` words also skip passing occurrences outside Read text (7–89 per word); the label records that every stored assessment disagrees, not that every occurrence was assessed, and the table shows both counts.
- **Old scans do not currently stand.** Five words have a `study_review_context_scan` row: `egal`, `fünf`, `gefunden`, `nah`, `stark`, all dated 2026-12-16 or 2026-12-17, before the 2026-12-19 06:39:35 Corpus change. None still satisfies `ReviewContextScan.Exhausts`. Three (`egal`, `fünf`, `gefunden`) still have no passing occurrence at all, so the run would record a fresh exhaustion scan for each; the other two have passing occurrences outside Read text (5 for `nah`, 1 for `stark`) and are `outside-read-text`.
- **Ten words have an unassessed candidate in Read text now.** Nine are review-day words whose next review is due after the preparation window; one is due now: `plötzlich` (1 ranked candidate, 63 skipped outside Read text). All 31 due words had one completed `study_prepare_review_context` job from 2026-12-19 (attempt 1, no errors); `plötzlich`'s job finalized at 04:01:23 UTC, before the 06:39:35 Corpus change, and under `reviewContextUniqueStates` the completed job still blocks a new one until it leaves River's retention. For the other 30 due words the ranking still yields nothing to ask, so the completed-job dedup changes neither their outcome nor whether a scan is recorded.
- **Review-day causes describe the 2026-12-19 copy, not the day of the review.** The copy holds only the Read text and Corpus as of the run, so a review-day word that ranks one unassessed candidate now may have had none in Read text on the day it was shown the introducing sentence; the record cannot distinguish changed Read text or a Corpus change since that day from a later preparation that has not run yet.

## Findings

- **The dominant cause is the Read-text rule, not a defect in ranking or reconciliation.** 46 of 70 words, and 28 of 31 due words, have passing occurrences only outside Read text. The page cap is not a factor (0 words), and the ask cap is not reached (maximum 5 stored assessments on a word, 12-question cap).
- **Expected fallback still lacks a learner-facing reason.** 30 of the 31 due words would end a new preparation job with nothing to ask: 28 because the passing occurrences are outside Read text and 2 because their stored assessments disagree (`nämlich`, `tatsächlich`). Without recording or explaining it, the introducing sentence looks like a preparation failure. Follow-up [#4276](https://github.com/justin-hayes/mouseion/issues/4276) proposes a learner-facing explanation for the dominant `outside-read-text` case.
- **Smaller causes are visible and separate.** 11 words are `all-assessed-disagree`, 3 are `exhausted`, and 10 are `other` with one unassessed in-Read candidate ranked; only `plötzlich` is in the due set and it is also the only due word whose completed job predates a Corpus change.

## Recommendation

Proceed with follow-up [#4276](https://github.com/justin-hayes/mouseion/issues/4276): give the learner a short explanation when a Mature review falls back to its introducing sentence because no passing occurrence is yet in Read text. These counts support no change to the worker, ranking, page cap or River retention: the page cap was never reached, and only one due word (`plötzlich`) has an unassessed in-Read candidate now.

## Words

"Pages read" counts concordance pages read by `rankedCandidates`; "Page cap stopped" is `complete = false`; "Skipped outside Read" is `skippedOutsideRead`; "Ranked" is the number of candidates `rankedCandidates` returned; "Assessed by reason" counts stored `study_review_context` rows by `reason` (all stored assessments in this record are disagreements). `Due` means due by the end of the next Study day with no ready Review context; `Review YYYY-MM-DD` means shown the introducing sentence in a Mature review that Study day.

| # | Lemma (UPOS) | Scope | Pages read | Page cap stopped | Skipped outside Read | Ranked | Assessed by reason | Cause | Other description |
|---|---|---|---|---|---|---|---|---|---|
| 1 | allgemein (ADJ) | Review 2026-12-17 | 3 | no | 44 | 1 | — | other | 1 unassessed in-Read candidate ranked; due after the preparation window |
| 2 | artikel (NOUN) | Due | 1 | no | 3 | 0 | — | outside-read-text | — |
| 3 | bad (NOUN) | Due | 1 | no | 4 | 0 | — | outside-read-text | — |
| 4 | bank (NOUN) | Due | 1 | no | 6 | 0 | — | outside-read-text | — |
| 5 | bisher (ADV) | Review 2026-12-17 | 2 | no | 16 | 0 | — | outside-read-text | — |
| 6 | daher (ADV) | Review 2026-12-15 | 2 | no | 13 | 1 | different-meaning 3, idiomatic 1 | other | 4 earlier assessments disagree; 1 unassessed in-Read candidate ranked; due after the preparation window |
| 7 | dank (NOUN) | Review 2026-12-15 | 2 | no | 12 | 0 | — | outside-read-text | — |
| 8 | daran (ADV) | Review 2026-12-15 | 5 | no | 48 | 0 | different-meaning 2, idiomatic 1 | all-assessed-disagree | — |
| 9 | denken (NOUN) | Review 2026-12-17 | 1 | no | 11 | 0 | — | outside-read-text | — |
| 10 | eben (ADV) | Review 2026-12-15 | 5 | no | 58 | 0 | — | outside-read-text | — |
| 11 | egal (ADJ) | Review 2026-12-17 | 1 | no | 0 | 0 | — | exhausted | — |
| 12 | ehemalig (ADJ) | Due | 1 | no | 6 | 0 | — | outside-read-text | — |
| 13 | einführen (VERB) | Due | 1 | no | 12 | 0 | — | outside-read-text | — |
| 14 | einzig (NOUN) | Review 2026-12-15 | 2 | no | 10 | 0 | — | outside-read-text | — |
| 15 | entwicklung (NOUN) | Review 2026-12-17 | 1 | no | 13 | 0 | — | outside-read-text | — |
| 16 | essen (NOUN) | Review 2026-12-15 | 2 | no | 12 | 1 | — | other | 1 unassessed in-Read candidate ranked; due after the preparation window |
| 17 | februar (NOUN) | Due | 1 | no | 17 | 0 | — | outside-read-text | — |
| 18 | fehler (NOUN) | Due | 1 | no | 4 | 0 | — | outside-read-text | — |
| 19 | fünf (NOUN) | Review 2026-12-17 | 1 | no | 0 | 0 | — | exhausted | — |
| 20 | gedanke (NOUN) | Review 2026-12-18 | 3 | no | 36 | 0 | — | outside-read-text | — |
| 21 | gefallen (VERB) | Review 2026-12-17 | 3 | no | 36 | 1 | different-meaning 3, not-this-lemma 1 | other | 4 earlier assessments disagree; 1 unassessed in-Read candidate ranked; due after the preparation window |
| 22 | gefunden (ADJ) | Review 2026-12-17 | 1 | no | 0 | 0 | — | exhausted | — |
| 23 | gern (ADV) | Review 2026-12-18 | 4 | no | 49 | 1 | — | other | 1 unassessed in-Read candidate ranked; due after the preparation window |
| 24 | gesicht (NOUN) | Due | 6 | no | 65 | 0 | — | outside-read-text | — |
| 25 | gleichen (NOUN) | Due | 1 | no | 6 | 0 | — | outside-read-text | — |
| 26 | grün (ADJ) | Due | 2 | no | 32 | 0 | — | outside-read-text | — |
| 27 | hart (ADJ) | Review 2026-12-18 | 3 | no | 43 | 0 | different-meaning 2 | all-assessed-disagree | — |
| 28 | herausgeben (VERB) | Due | 1 | no | 7 | 0 | — | outside-read-text | — |
| 29 | hin (ADV) | Review 2026-12-15 | 7 | no | 89 | 0 | different-meaning 3, idiomatic 1 | all-assessed-disagree | — |
| 30 | idee (NOUN) | Review 2026-12-15 | 2 | no | 21 | 1 | — | other | 1 unassessed in-Read candidate ranked; due after the preparation window |
| 31 | irgendwie (ADV) | Review 2026-12-18 | 2 | no | 15 | 0 | — | outside-read-text | — |
| 32 | januar (NOUN) | Due | 2 | no | 29 | 0 | — | outside-read-text | — |
| 33 | kultur (NOUN) | Due | 2 | no | 14 | 0 | — | outside-read-text | — |
| 34 | kurz (NOUN) | Due | 1 | no | 1 | 0 | — | outside-read-text | — |
| 35 | lang (NOUN) | Review 2026-12-15 | 1 | no | 6 | 0 | — | outside-read-text | — |
| 36 | laufen (VERB) | Review 2026-12-17 | 2 | no | 18 | 0 | idiomatic 1 | all-assessed-disagree | — |
| 37 | laut (ADJ) | Review 2026-12-15 | 3 | no | 24 | 0 | — | outside-read-text | — |
| 38 | liste (NOUN) | Due | 1 | no | 11 | 0 | — | outside-read-text | — |
| 39 | mitte (ADV) | Review 2026-12-17 | 1 | no | 6 | 0 | — | outside-read-text | — |
| 40 | nachricht (NOUN) | Due | 3 | no | 42 | 0 | — | outside-read-text | — |
| 41 | nah (NOUN) | Review 2026-12-17 | 1 | no | 5 | 0 | — | outside-read-text | — |
| 42 | nähe (NOUN) | Due | 2 | no | 34 | 0 | — | outside-read-text | — |
| 43 | nämlich (ADV) | Due | 2 | no | 22 | 0 | different-meaning 4 | all-assessed-disagree | — |
| 44 | paar (ADJ) | Due | 1 | no | 11 | 0 | — | outside-read-text | — |
| 45 | plötzlich (ADJ) | Due | 6 | no | 63 | 1 | — | other | 1 unassessed in-Read candidate ranked; its 04:01 completed job predates the 06:39 Corpus change and still blocks re-enqueue |
| 46 | recht (ADJ) | Due | 4 | no | 50 | 0 | — | outside-read-text | — |
| 47 | rechts (ADV) | Due | 1 | no | 9 | 0 | — | outside-read-text | — |
| 48 | reden (VERB) | Review 2026-12-18 | 4 | no | 32 | 1 | — | other | 1 unassessed in-Read candidate ranked; due after the preparation window |
| 49 | regierung (NOUN) | Review 2026-12-17 | 3 | no | 52 | 1 | — | other | 1 unassessed in-Read candidate ranked; due after the preparation window |
| 50 | reich (NOUN) | Review 2026-12-17 | 4 | no | 60 | 0 | different-meaning 5 | all-assessed-disagree | — |
| 51 | rein (ADJ) | Review 2026-12-15 | 2 | no | 30 | 0 | — | outside-read-text | — |
| 52 | richtung (NOUN) | Review 2026-12-17 | 1 | no | 10 | 0 | — | outside-read-text | — |
| 53 | schlagen (VERB) | Review 2026-12-17 | 5 | no | 69 | 0 | different-meaning 4 | all-assessed-disagree | — |
| 54 | september (NOUN) | Review 2026-12-18 | 2 | no | 36 | 0 | — | outside-read-text | — |
| 55 | sinn (NOUN) | Review 2026-12-17 | 6 | no | 86 | 0 | different-meaning 3 | all-assessed-disagree | — |
| 56 | stark (NOUN) | Review 2026-12-17 | 1 | no | 1 | 0 | — | outside-read-text | — |
| 57 | tatsächlich (ADJ) | Due | 2 | no | 32 | 0 | different-meaning 1 | all-assessed-disagree | — |
| 58 | technisch (ADJ) | Due | 1 | no | 6 | 0 | — | outside-read-text | — |
| 59 | treten (VERB) | Review 2026-12-17 | 4 | no | 47 | 0 | different-meaning 4, idiomatic 1 | all-assessed-disagree | — |
| 60 | trotz (NOUN) | Review 2026-12-18 | 1 | no | 7 | 0 | idiomatic 1 | all-assessed-disagree | — |
| 61 | unten (ADV) | Due | 2 | no | 10 | 0 | — | outside-read-text | — |
| 62 | verdienen (VERB) | Review 2026-12-17 | 2 | no | 19 | 0 | — | outside-read-text | — |
| 63 | vergleich (NOUN) | Due | 1 | no | 6 | 0 | — | outside-read-text | — |
| 64 | verlieren (ADJ) | Review 2026-12-17 | 1 | no | 6 | 0 | — | outside-read-text | — |
| 65 | veröffentlichen (VERB) | Due | 1 | no | 3 | 0 | — | outside-read-text | — |
| 66 | vorstellen (VERB) | Due | 2 | no | 15 | 0 | — | outside-read-text | — |
| 67 | wirtschaft (NOUN) | Due | 1 | no | 5 | 0 | — | outside-read-text | — |
| 68 | zeitung (NOUN) | Due | 2 | no | 21 | 0 | — | outside-read-text | — |
| 69 | zug (NOUN) | Review 2026-12-18 | 3 | no | 43 | 1 | different-meaning 1 | other | 1 earlier assessment disagrees; 1 unassessed in-Read candidate ranked; no longer Mature at run (scheduled 2 days) |
| 70 | zusammenstellen (VERB) | Due | 1 | no | 5 | 0 | — | outside-read-text | — |

-- Drop the tables and columns retired by the Study cutover (ADR 0136 §8,
-- ticket #2746). The cutover itself (PR #2803) stopped reading and writing
-- them; this migration only removes the stored structure.
--
-- Precondition: the Known-vocabulary-to-Study backfill (000081) must have run
-- and been checked before this drop, because the Known rows cannot be
-- recovered by the down migration. It was checked on the production deployment
-- on 2026-12-02 at migration 121: 4,513 Known rows, 0 without Study progress,
-- 4,504 backfill events, and no identity missing progress. The nine-row
-- difference is the Known identities that already had Study progress; the
-- backfill leaves those rows untouched.
--
-- The drop takes ACCESS EXCLUSIVE locks on each dropped table and brief locks
-- on the tables they reference. At the checked production size (about 4.5k
-- Known rows) this is a short catalog operation.
--
-- Dropped because the Prepared deck, Known vocabulary and the Current-reading
-- vocabulary snapshot are retired:
--   known_vocabulary, generated_vocabulary, decks, cards,
--   deck_preparations, deck_preparation_runs, deck_preparation_manifests,
--   deck_preparation_manifest_items, deck_preparation_translation_outcomes,
--   deck_preparation_batch_chunks, deck_preparation_batch_chunk_items,
--   deck_preparation_vocabulary, primary_goal_snapshots,
--   primary_goal_snapshot_vocabulary, occurrence_lemma_review_flags,
--   primary_goals.snapshot_id and its primary_goals_snapshot_fkey, and the
--   reading_history reference to the retired snapshot table.
--
-- Kept: Reading history (including the historical goal_snapshot_id and count
-- columns, which no longer have a foreign key), Lemma corrections, Occurrence
-- exclusions, every Study table, primary_goals itself and book_dispositions.
-- Those last two are dropped by #3132, which this ticket unblocks.
--
-- No data is rewritten: the drop discards the retired rows with their tables.
-- The only kept-table change is removing the foreign key from reading_history
-- to primary_goal_snapshots, so the historical snapshot ids stay as opaque
-- provenance instead of blocking the drop. Take a pre-migration database
-- backup: recovery from a lost row is restoring that backup. The down
-- migration recreates the empty structure only, never the data, and is not a
-- supported production rollback (ADR 0038, ADR 0070).
--
-- Structural DDL only. Forward-only in production.
--
-- Break the circular references between deck_preparations and its runs before
-- dropping either table.
ALTER TABLE public.deck_preparations
    DROP CONSTRAINT deck_preparations_current_run_fkey;

DROP TABLE public.deck_preparation_batch_chunk_items;
DROP TABLE public.deck_preparation_translation_outcomes;
DROP TABLE public.deck_preparation_batch_chunks;
DROP TABLE public.deck_preparation_manifest_items;
DROP TABLE public.deck_preparation_manifests;
DROP TABLE public.known_vocabulary;
DROP TABLE public.deck_preparation_vocabulary;
DROP TABLE public.deck_preparation_runs;
DROP TABLE public.deck_preparations;
DROP TABLE public.cards;
DROP TABLE public.generated_vocabulary;
DROP TABLE public.decks;
DROP TABLE public.occurrence_lemma_review_flags;

-- The snapshot table also underpins the Current-reading role, whose reference
-- goes with the retired snapshot model.
ALTER TABLE public.reading_history
    DROP CONSTRAINT reading_history_goal_snapshot_fkey;
ALTER TABLE public.primary_goals
    DROP CONSTRAINT primary_goals_snapshot_fkey,
    DROP COLUMN snapshot_id;

DROP TABLE public.primary_goal_snapshot_vocabulary;
DROP TABLE public.primary_goal_snapshots;

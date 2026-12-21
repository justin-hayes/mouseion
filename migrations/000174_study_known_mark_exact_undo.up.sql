-- Marked known Undo reverses exactly one action (ADR 0206 §6, §8; spec #4320).
-- Migration 000173 recorded the held-since time and due shift an Undo needs;
-- this adds what an exact reversal also needs.
--
-- study_known_mark_event gains:
-- - removed_plan_item_ids, the Daily plan entries this event's mark removed,
--   so Undo restores exactly those entries in place and never an entry an
--   earlier action removed (ADR 0206 §4, §8);
-- - prior_disposition_at, the disposition time of the row the event replaced
--   or deleted (the Discard a mark replaced, the Marked known row an unmark
--   deleted), so Undo puts the row back with its own time;
-- - progress_material_id and progress_introduced_at, the never-graded
--   introduction progress an unmarked row had saved, so Undo of the unmark
--   keeps them on the row it puts back.
--
-- study_discard gains replaced_mark_at, the disposition time of the Marked
-- known row a Discard replaced (ADR 0206 §6), so the Discard's Undo turns the
-- row back to Marked known; it is null for every other row and checked to be
-- set only on a Discard.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: adds four nullable or defaulted columns to
-- public.study_known_mark_event and one nullable column and a check
-- constraint to public.study_discard. No row is rewritten: the new event
-- columns default to an empty array or null, and every existing study_discard
-- row satisfies the check with a null replaced_mark_at. It holds ACCESS
-- EXCLUSIVE on both tables for the DDL only.
--
-- Compatibility boundary: the previous application version scans every
-- study_known_mark_event and study_discard column from SELECT *, so it fails
-- once the columns exist; stop it before this migration runs. Existing events
-- read as having removed no plan entries and saved no prior row values, so
-- their Undo restores no plan entry and puts back a row with its held-since
-- time, which is what 000173's application did.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failed run leaves the schema
-- unchanged apart from golang-migrate's dirty version. To tell an unapplied
-- 174 from a dirty 174, read schema_migrations: version 173 with dirty = false
-- means 174 never ran, so restart; version 174 with dirty = true means the run
-- failed. Check information_schema.columns for
-- public.study_known_mark_event.removed_plan_item_ids before forcing: if it is
-- absent, fix the reported cause, `migrate force 173` and restart so 174 runs;
-- if it is present, record 174 clean with `migrate force 174`. See
-- doc/operations.md ("Start the rest of the stack"). The DDL is plain, not IF
-- NOT EXISTS, relying on golang-migrate applying the version once.
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape would surface when a query names the new columns, and
-- the check constraint rejects an out-of-shape row.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration drops the new columns and check as a development
-- convenience; the recorded values are not restored. A production rollback
-- restores the pre-migration database backup instead, never relies on the
-- down migration.
--
-- Structural DDL only.
ALTER TABLE public.study_known_mark_event
    ADD COLUMN removed_plan_item_ids uuid[] DEFAULT '{}'::uuid[] NOT NULL,
    ADD COLUMN prior_disposition_at timestamptz NULL,
    ADD COLUMN progress_material_id uuid NULL,
    ADD COLUMN progress_introduced_at timestamptz NULL,
    ADD CONSTRAINT study_known_mark_event_progress_check CHECK ((progress_material_id IS NULL) = (progress_introduced_at IS NULL));

ALTER TABLE public.study_discard
    ADD COLUMN replaced_mark_at timestamptz NULL,
    ADD CONSTRAINT study_discard_replaced_mark_check CHECK (replaced_mark_at IS NULL OR disposition = 'discarded');

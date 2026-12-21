-- Study discard rows gain a disposition and a Marked known word event table is
-- added (ADR 0206 §11, §6; spec #4320; ticket #4321). study_discard now holds
-- two kinds of held row: a Discard and a Marked known word. disposition says
-- which, disposition_at is when the row took that disposition, and
-- discarded_at keeps its meaning as the start of the hold for both. The
-- existing unique identity index enforces that one identity is at most one of
-- the two. Existing rows are all discards, so the disposition_at backfill from
-- recorded_at is part of this structural change, not a separate data backfill.
--
-- study_day_plan_item.removed_reason gains 'marked_known' beside 'discarded'
-- (ADR 0193 §7, ADR 0206 §4), so marking a planned word known removes its
-- entry with that reason.
--
-- study_known_mark_event records each mark and unmark: owner, language,
-- vocabulary identity, action (mark or unmark), the batch one action shares,
-- whether the mark replaced a Discard, the held-since time and due-date shift
-- Undo needs, and occurred_at and recorded_at. Rows are words only.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: adds disposition and disposition_at and two check constraints to
-- public.study_discard and rewrites its existing rows to set disposition_at =
-- recorded_at; replaces study_day_plan_item_removed_reason_check on
-- public.study_day_plan_item; creates public.study_known_mark_event with its
-- two indexes. It holds ACCESS EXCLUSIVE on study_discard and
-- study_day_plan_item for the DDL and the UPDATE.
--
-- Compatibility boundary: the previous application version scans every
-- study_discard column from SELECT *, so it fails once the two columns exist;
-- stop it before this migration runs. The new columns carry defaults, so a row
-- inserted without them is a discard with disposition_at = now().
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failed run leaves the schema
-- unchanged apart from golang-migrate's dirty version, and a failure after the
-- DDL commits can leave version 173 dirty with the new columns, constraints or
-- table already present. To tell an unapplied 173 from a dirty 173, read
-- schema_migrations: version 172 with dirty = false means 173 never ran, so
-- restart; version 173 with dirty = true means the run failed, either before
-- the DDL applied or after it committed but before the clean mark. Check
-- information_schema.columns for public.study_discard.disposition and
-- information_schema.tables for public.study_known_mark_event before forcing:
-- if they are absent, fix the reported cause, `migrate force 172` (the
-- migration before 173), and restart so 173 runs; if they are already present,
-- record 173 clean with `migrate force 173`. See doc/operations.md ("Start the
-- rest of the stack"). The DDL is plain, not IF NOT EXISTS, relying on
-- golang-migrate applying the version once.
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape would surface when a query names the new columns or
-- table, and the check constraints reject out-of-shape rows.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration drops study_known_mark_event, restores the 000158 removal
-- reason check and drops the new study_discard columns as a development
-- convenience; the recorded dispositions and mark events are not restored. A
-- production rollback restores the pre-migration database backup instead,
-- never relies on the down migration.
--
-- Structural DDL only apart from the disposition_at backfill from recorded_at.
ALTER TABLE public.study_discard
    ADD COLUMN disposition text DEFAULT 'discarded' NOT NULL,
    ADD COLUMN disposition_at timestamptz,
    ADD CONSTRAINT study_discard_disposition_check CHECK (disposition = ANY (ARRAY['discarded'::text, 'marked_known'::text])),
    ADD CONSTRAINT study_discard_marked_known_word_check CHECK (disposition = 'discarded' OR item_kind = 'word');

UPDATE public.study_discard SET disposition_at = recorded_at;

ALTER TABLE public.study_discard
    ALTER COLUMN disposition_at SET NOT NULL,
    ALTER COLUMN disposition_at SET DEFAULT now();

ALTER TABLE public.study_day_plan_item
    DROP CONSTRAINT study_day_plan_item_removed_reason_check,
    ADD CONSTRAINT study_day_plan_item_removed_reason_check CHECK (removed_reason IS NULL OR removed_reason = ANY (ARRAY['discarded'::text, 'marked_known'::text, 'held'::text, 'withdrawn'::text, 'reintroduced'::text, 'ineligible'::text, 'setting'::text, 'status'::text]));

CREATE TABLE public.study_known_mark_event (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    batch_id uuid NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    action text NOT NULL,
    replaced_discard boolean DEFAULT false NOT NULL,
    held_since timestamptz NOT NULL,
    due_shift interval NULL,
    occurred_at timestamptz NOT NULL,
    recorded_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT study_known_mark_event_pkey PRIMARY KEY (owner_id, id),
    CONSTRAINT study_known_mark_event_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_known_mark_event_action_check CHECK (action = ANY (ARRAY['mark'::text, 'unmark'::text])),
    CONSTRAINT study_known_mark_event_identity_check CHECK (btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND btrim(upos) <> ''::text)
);

-- A learner's mark and unmark events in a study language, oldest first.
CREATE INDEX study_known_mark_event_language_idx
    ON public.study_known_mark_event(owner_id, language, recorded_at);

-- One single or bulk action's events, found by its batch for Undo.
CREATE INDEX study_known_mark_event_batch_idx
    ON public.study_known_mark_event(owner_id, batch_id);

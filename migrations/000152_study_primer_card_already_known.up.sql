-- Already known on a Primer card pre-screens the word (ADR 0190 §5, §10; spec
-- #4025, ticket #4032). A Primer card's first answer may now be 'already-known'
-- beside 'again' and 'got-it'. It claims nothing: the word is a Pre-screened
-- word, computed from this answer with no Study progress and no cancelling
-- Lookup, and never a stored flag. Its undo clears the answer.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one check constraint is replaced on study_primer_card; no column,
-- index or row changes.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs in one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 151 from a
-- failed 152, read schema_migrations: version 151 with dirty = false means 152
-- never ran, so restart; version 152 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 151` (the
-- migration before 152), and restart so the migration runs 152 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement leaves the old constraint in place
-- and the migration aborts; a wrong-but-valid shape surfaces as a Primer card
-- answer failing the check.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration restores the two older answers; it fails while any
-- already-known answer exists, so those rows must be cleared by hand first if
-- the answers may be lost.
ALTER TABLE public.study_primer_card
    DROP CONSTRAINT study_primer_card_first_answer_check,
    ADD CONSTRAINT study_primer_card_first_answer_check
        CHECK (first_answer IS NULL OR first_answer = ANY (ARRAY['again'::text, 'got-it'::text, 'already-known'::text]));

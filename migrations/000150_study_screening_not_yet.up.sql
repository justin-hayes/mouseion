-- Screening's Not yet answers (ADR 0179 §9, §11; spec #3682, ticket #3686). On
-- a Screening page the learner may turn a word from Already known into Not yet.
-- A Not yet answer claims nothing: it writes no Study progress, review-log row,
-- discard or Already-known event, and changes no coverage, reading tier or
-- new-word order. It only removes the word from Screening for good, which the
-- eligibility read enforces, so the word is introduced in the ordinary way when
-- a New-word batch reaches it.
--
-- The row is keyed by the word's identity exactly as Study progress keys it:
-- item_kind, language, canonical_lemma, upos and lexical_discriminator. An
-- Idiom keeps its headword in canonical_lemma and leaves upos and
-- lexical_discriminator empty. The identity is the whole primary key: a Not yet
-- answer is set membership and nothing addresses a row on its own, unlike a
-- discard, which Restore deletes by id. There is at most one answer per
-- identity per learner; a repeated answer keeps the first.
--
-- answered_at is when the learner confirmed the page, on the application's
-- clock, as an Already-known event's answered_at is.
--
-- Owner: the release operator, through the normal startup migration pass.
-- Impact: one new table and its index; no existing table, column or row
-- changes, and no backfill: no word has been answered Not yet before this table
-- exists.
--
-- Idempotency and retry: golang-migrate records the version, so the migration
-- runs once. It runs as one transaction; a failure leaves the schema unchanged
-- apart from golang-migrate's dirty version. To tell an unapplied 149 from a
-- failed 150, read schema_migrations: version 149 with dirty = false means 150
-- never ran, so restart; version 149 with dirty = true means the failed run
-- applied nothing, so fix the reported cause, `migrate force 149` (the
-- migration before 150), and restart so the migration runs 150 again. See
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed statement makes the migration abort; a
-- wrong-but-valid shape surfaces at startup as a Screening query error, and an
-- out-of-shape row raises the table's check constraints.
--
-- Rollback and recovery: forward-only in production (ADR 0038, ADR 0070). The
-- down migration drops the table; it is a development convenience, not a
-- supported production rollback, and loses which words the learner answered
-- Not yet.
CREATE TABLE public.study_screening_not_yet (
    owner_id uuid NOT NULL,
    item_kind text DEFAULT 'word'::text NOT NULL,
    language text NOT NULL,
    canonical_lemma text NOT NULL,
    upos text NOT NULL,
    lexical_discriminator text DEFAULT ''::text NOT NULL,
    answered_at timestamptz NOT NULL,
    CONSTRAINT study_screening_not_yet_pkey PRIMARY KEY (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator),
    CONSTRAINT study_screening_not_yet_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_screening_not_yet_item_kind_check CHECK ((item_kind = ANY (ARRAY['word'::text, 'idiom'::text]))),
    CONSTRAINT study_screening_not_yet_identity_check CHECK ((btrim(language) <> ''::text AND btrim(canonical_lemma) <> ''::text AND ((item_kind = 'word'::text AND btrim(upos) <> ''::text) OR (item_kind = 'idiom'::text AND upos = ''::text AND lexical_discriminator = ''::text))))
);

-- A learner's Not yet answers in a study language, the read the Screening
-- eligibility tests.
CREATE INDEX study_screening_not_yet_language_idx
    ON public.study_screening_not_yet(owner_id, language);

-- Development convenience only (ADR 0038, ADR 0070). This recreates
-- public.study_batch_ledger empty at the shape migrations 69 and 70 left it
-- (its columns, primary key, foreign key and checks). The ledger's rows are
-- not restored.
--
-- Forward-only in production. A production rollback restores the pre-migration
-- backup instead.
CREATE TABLE public.study_batch_ledger (
    owner_id uuid NOT NULL,
    language text NOT NULL,
    study_day date NOT NULL,
    batches_taken integer DEFAULT 0 NOT NULL,
    batches_declined integer DEFAULT 0 NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    batches_offered integer DEFAULT 0 NOT NULL,
    CONSTRAINT study_batch_ledger_pkey PRIMARY KEY (owner_id, language, study_day),
    CONSTRAINT study_batch_ledger_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT study_batch_ledger_counts_check CHECK ((batches_taken >= 0 AND batches_declined >= 0)),
    CONSTRAINT study_batch_ledger_offered_check CHECK ((batches_offered >= batches_taken + batches_declined))
);

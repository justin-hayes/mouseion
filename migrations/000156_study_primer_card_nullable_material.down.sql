-- The development convenience rollback of 000156 (ADR 0038, ADR 0070).
-- Re-narrowing study_primer_card.material_id fails while any card has a null
-- value: a session's unready cards hold one until first served, so clear or
-- assign those rows by hand before rolling back if the sessions may be lost.
-- Production rollback is forward-only.
ALTER TABLE public.study_primer_card
    ALTER COLUMN material_id SET NOT NULL;

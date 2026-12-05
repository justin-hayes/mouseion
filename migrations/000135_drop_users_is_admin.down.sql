-- Restore the retired column at the shape the baseline migration left it.
-- Former admin values are not restored; down is not a destructive production
-- rollback path (AGENTS.md, ADR 0038, ADR 0070).
ALTER TABLE public.users ADD COLUMN IF NOT EXISTS is_admin boolean DEFAULT false NOT NULL;

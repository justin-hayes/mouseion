-- Development convenience only (ADR 0070): a recorded Document digest is never
-- cleared (000084's trigger), and a NULL digest is a valid state, so there is
-- nothing to undo. See the up migration for the manual recovery.
SELECT 1;

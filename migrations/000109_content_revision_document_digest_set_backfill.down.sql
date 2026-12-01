-- Development convenience only (ADR 0070): the set rows are insert-only (000108's
-- trigger) and a missing row is a valid state, so there is nothing to undo. See
-- the up migration for the manual recovery.
SELECT 1;

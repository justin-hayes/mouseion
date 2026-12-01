-- Development convenience only (ADR 0070): discarded queue rows are not
-- recreated; the retired Catalog sync and entry cover workers could not run them.
SELECT 1;

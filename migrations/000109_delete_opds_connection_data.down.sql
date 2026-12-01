-- Development convenience only (ADR 0038, ADR 0070). Deleted connections,
-- their credentials, the Catalog index, sync statuses, catalog-entry aliases,
-- unselected entry covers and the original connection-named preparation
-- failures cannot be restored; restore from a backup taken before the release.
SELECT 1;

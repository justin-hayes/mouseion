# ADR 0185: SQL text lives only in persistence

Status: **Accepted; amends [ADR 0091](0091-go-package-layering.md) in its §2 and §3, and adds rules** · Date: 2026-12-12 · Author: Justin + OpenCode

This ADR is the amendment [ADR 0091](0091-go-package-layering.md)'s status line
names. It records that SQL statement text lives only in persistence — with the
SQLite dictionary store as an explicit exemption — and that the job packages
ADR 0091 §3 makes pgx owners for River's transactional enqueue hold
transactions, not SQL. Where this ADR and ADR 0091 disagree, this ADR wins.
ADR 0091 remains the base decision, and its body is unchanged.

Decided in [spec #3719](https://github.com/justin-hayes/mouseion/issues/3719)
and recorded in [issue #3773](https://github.com/justin-hayes/mouseion/issues/3773).
The follow-up issues named per section enforce the rules.

## Context

ADR 0091 §2 confines generated sqlc code to `internal/persistence`, and §3 lets
`internal/analysis` and `internal/study` import pgx so they can enqueue River
jobs in the same transaction as the durable state they write ([ADR 0010](0010-river-job-queue.md)).
ADR 0070 keeps the generated queries checked against the migrated schema: a
schema change that breaks a query fails `make sqlc` and its drift gate.

Neither rule says where the SQL text itself may live. `internal/analysis`
therefore holds a database pool and runs about 89 hand-written statements: 69
in its jobs module, plus browse counts, analysis update, idiom counts,
construction rebuild and the corpus writers. Those statements are invisible to
sqlc. Their arguments are positional `[]any` lists; one corpus token row builds
a 20-placeholder tuple from a 20-element `[]any`. A renamed column, a reordered
argument or a wrong type is caught only when an integration test happens to
execute that exact statement.

The pgx permission in ADR 0091 §3 exists for River's transactional enqueue, not
for authoring SQL. `internal/study` already reaches most of its tables through
transaction-scoped persistence methods (`ReserveStudyMaterialTx` and its
neighbours), and it runs only one advisory lock and one `river_job` existence
check on its own transaction (`lockWaitingJob`). `internal/analysis` reaches
its tables directly throughout. Only convention kept the remaining statements
out of persistence, and depguard checks imports, not the contents of string
literals.

The guardrails review of 2026-12-11 found this gap. This ADR decides it.

## Decision

Each section states one rule, the reason for it, and the issue that enforces
it. "Test files" means `_test.go` files, including integration-tagged ones.
"Generated files" means the outputs of `make sqlc`, `make gen` and `make templ`.
"SQL text" means a string literal whose contents form a SQL statement.
"Test infrastructure" means the packages ADR 0091 §5 names.

### 1. SQL text lives only in persistence

Except for the SQLite dictionary store in §2, in non-test, non-generated Go
files SQL statement text appears only in `internal/persistence`.

Every SQL statement a package outside persistence runs is a named query in
`sqlc/queries/`, generated into `gen/sqlc`, and wrapped by a method on
`*persistence.PostgresStore`. A method that must run on its caller's
transaction takes a `pgx.Tx` and carries the
`...Tx` suffix, wrapping the same body as its pool variant, following
`internal/study`'s store methods. A caller declares the narrow store interface
it uses, and the composition root passes the Postgres store. A helper whose
only purpose is to run raw SQL against either a pool or a transaction is
removed rather than moved.

An advisory lock that must be held for the caller's transaction is a
persistence `...Tx` method too, so the rule has no silent hole. If one cannot
move without breaking the lock's scope, it stays a named exemption in the
architecture test, commented with the reason and this ADR's citation.

Two kinds of statement are explicit exceptions to the named-query requirement.
They still live in `internal/persistence` as methods on `*persistence.PostgresStore`
with a comment citing this section, but their text is hand-written:

- **Statements on a table River owns.** River's own migrator creates
  `river_job`, so the migration files sqlc reads do not contain the table and
  sqlc cannot type a query against it. Wrapping the statement in a persistence
  method still gives the job package a store seam and keeps the SQL in one
  place.
- **Maintenance statements sqlc cannot parse.** A statement such as `ANALYZE`
  that sqlc's parser rejects stays hand-written rather than being dropped;
  where sqlc can parse it, it is an ordinary named query like any other.

**Why.** A query in `internal/persistence` is checked against the migrated
schema by sqlc, and its parameters and rows are generated, typed structs. A
query in a job package is checked by nothing until an integration test executes
it. Moving the text also leaves one place to review the SQL a caller runs, and
it matches the layering ADR 0091 already states: persistence owns the adapter,
the job package owns the transaction and the River insert.

### 2. The SQLite dictionary store is exempt

`internal/dictionary`'s `Index` reads a local, read-only SQLite index through
`modernc.org/sqlite`. That is a separate database: it is not built from
`migrations/`, sqlc does not describe it, and it is never reached through
`*persistence.PostgresStore`. Its SQL is exempt from §1 and stays in
`internal/dictionary`, because no other seam can own it.

A second SQLite store, or SQLite SQL anywhere else, joins this exemption only
by amending this ADR.

**Why.** The rule exists so PostgreSQL statements are type-checked against the
migrated schema. sqlc reads the PostgreSQL schema, so it cannot check a SQLite
index the dictionary build produces. Requiring persistence to own that SQL
would put a second database and its driver in the PostgreSQL adapter for no
type-checking benefit.

### 3. pgx owners outside persistence hold transactions, not SQL

The two job packages that still hold pgx under ADR 0091 §3 for River's
transactional enqueue, `internal/analysis` and `internal/study`, may import
pgx and River only to
begin, commit and roll back a transaction and to hand its `pgx.Tx` to River's
transactional insert and to persistence's `...Tx` methods. They author no SQL
and reach no table directly; every read and write goes through a persistence
method. `gen/sqlc` stays persistence-only, as ADR 0091 §2 says.

The store interface each job package declares is unexported and lists exactly
the methods it uses, as `internal/study`'s does. Adding a pgx owner that writes
SQL requires amending ADR 0091 §3 and this ADR.

**Why.** ADR 0091 §3 grants pgx because a job and the state change that
schedules it must commit together, and River's enqueue takes the transaction.
Holding a `pgx.Tx` is the permission; writing SQL to it is not. Keeping SQL in
persistence gives the job package a store seam a test can replace and keeps the
schema's row shapes out of the state machine.

### 4. A repository architecture test enforces it

A test in `internal/architecture`, the repository-wide source-rules package,
parses every non-test, non-generated Go file outside `internal/persistence`,
`gen/` and the test-infrastructure packages. It fails on a string literal that
looks like a SQL statement: `SELECT … FROM`, `INSERT INTO`, `UPDATE … SET`,
`DELETE FROM` or `WITH … AS (`. The dictionary exemption of §2 is a commented
allowlist entry. The test runs under `go test ./...`.

Its failure message names the file, cites `ADR 0185 §1`, says that SQL belongs
in a persistence sqlc query (`sqlc/queries/*.sql`, regenerated with
`make sqlc`), and points at the exemption process. It tests its matcher with
fixture snippets: a SQL literal outside persistence fails, the same literal in
persistence passes, prose containing the word "select" passes, and the
dictionary exemption holds.

**Why.** depguard checks imports, and no import is involved when a package
writes a query string. A source-level test is the seam that sees the text.
Naming where SQL belongs and how to add a query in the failure message makes
the fix a design change rather than a suppression.

## Alternatives considered

- **Keep the SQL in `internal/analysis` and rely on integration tests.**
  Rejected. An integration test executes only the statements it reaches, so a
  renamed column or a transposed argument can ship until some test happens to
  run that path.
- **Let the job packages import `gen/sqlc` directly.** Rejected. ADR 0091 §2
  keeps generated row and parameter types inside persistence, and a job
  package binding to a column shape would have to change with every migration.
  Persistence is where the schema types are translated.
- **Keep a pool-or-transaction query helper in the job package.** Rejected.
  The helper exists only to run raw SQL against either pgx interface. Once the
  statements are persistence methods, keeping the helper preserves the
  untyped SQL it was built to run.
- **Exempt every statement that must run on the caller's transaction.**
  Rejected. A `...Tx` persistence method holds the same transaction and lock
  scope, so most need no exemption; only a lock that cannot preserve its scope
  from persistence keeps a named one.
- **Move the SQLite dictionary store onto PostgreSQL and sqlc.** Rejected. It
  is a local, read-only index artifact on a separate database, and sqlc reads
  the PostgreSQL schema. Moving it would add a driver and a database to the
  PostgreSQL adapter without gaining a check.
- **Enforce the rule with a linter.** Rejected. The check is about the contents
  of string literals, which no import-level depguard rule reads; the
  source-parsing test is the right seam and needs no linter configuration.

## Consequences

- The move is split across [spec #3719](https://github.com/justin-hayes/mouseion/issues/3719)'s
  implementation tickets. It covers analysis's statements and the study
  planner's advisory lock and `river_job` existence check.
  [#3786](https://github.com/justin-hayes/mouseion/issues/3786) adds the
  architecture test.
- The move is a behavioural no-op. The existing analysis integration tests
  (run lifecycle, corpus writes, cancellation, idiom and construction
  rebuilds) must pass unchanged, and each new persistence method gets an
  integration test at the store seam.
- Corpus bulk writes use sqlc's copy-from support where the statement is a
  plain insert and array parameters (`unnest`) where it needs conflict
  handling; the choice is made per statement and measured so analysis
  throughput and the nightly budgets do not regress.
- A renamed column or a reordered argument in a moved statement now fails
  `make sqlc`, not a production job.
- New SQL text outside persistence fails `go test ./...`. The fix is a
  persistence method, or an amendment to this ADR for a legitimate second
  database or a lock that cannot move.
- Persistence's own hand-written SQL is out of scope, as ADR 0091 already
  allows; this ADR governs the packages outside it.
- No schema change. River job semantics, retry policy and the analysis state
  machine are unchanged.

## Related

- [ADR 0091: Go package layering](0091-go-package-layering.md) — the base
  decision this ADR amends.
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
  — the `make sqlc` drift gate that checks a moved query against the schema.
- [ADR 0010: Adopt River as the background-job queue](0010-river-job-queue.md)
  — why a job and the state change that schedules it commit together.
- [ADR 0134: Study is in-Mouseion vocabulary review](0134-study-in-mouseion-vocabulary-review.md)
  — the Study package's transaction-scoped store methods this ADR follows.
- [ADR 0184: Enforce the remaining ADR 0091 package boundaries](0184-enforce-remaining-adr-0091-boundaries.md)
  — the import rules that complement this source-level rule.

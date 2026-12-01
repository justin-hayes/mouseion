# Assertion conventions

Go tests use `testify`. The `testifylint` gate in `.golangci.yml` enforces the
assertion style, so a suppression is a sign the test should be restructured
rather than silenced. Apply these three rules when a test has several
expectations.

## Rules

1. **Independent checks become subtests that use `require`.** Checks that do
   not depend on each other each get a `t.Run` with a name that says what is
   being asserted. Use `require`, so a failing check stops only its own
   subtest. Cases that differ only in input become a table of named cases
   looped over with `t.Run`. Name each subtest after the behaviour it asserts,
   not after the test's internals.
2. **Steps that depend on each other stay one sequence.** When a later step
   needs an earlier result, keep them in the same flow. Put `require` on the
   gating error so the test stops before dependent assertions run against a
   zero value.
3. **Results from concurrent workers are collected first and asserted once.**
   Gather the outcomes into a slice or map, then assert on the aggregate. Do not
   call `assert` or `require` for each element inside a goroutine or loop.
   `require` must not run on a goroutine other than the test's own, and
   per-element assertions produce noisy output.

## Worked example

`internal/persistence/calibre_book_alias_migration_integration_test.go` shows
the rules: after one migration run, each independent check is its own named
`t.Run` subtest that uses `require` (for example "a holder is not reported and
the Books naming its UUID belong elsewhere" and "the down script deletes the
aliases without provenance only"), while the migration steps they depend on stay
one `require` sequence in the parent test.

## Suppressions

Do not add `nolint:testifylint` for a test that can be restructured with the
rules above. If one case genuinely cannot be expressed as a subtest, keep a
single suppression on that line, and make its comment say why a subtest does
not fit.

# Mutation testing

`make coverage-new` shows that a changed line ran. Mutation testing shows whether
a test would fail if the line were wrong: Gremlins makes one small change to the
code at a time (a mutant), runs the unit tests that reach it, and reports the
mutants no test failed on as `LIVED`.

It is feedback, not a gate. You must run it and account for every survivor. There
is no score threshold, and neither CI nor `make preflight` runs it.

## When

Once per ticket, when the change adds or changes Go code: after the tests pass
and before review, against the branch the ticket merges into.

## Commands

```sh
make mutation-new                                  # changes since origin/main
make mutation-new MUTATION_BASE=<integration branch>
make mutation-new MUTANT=<id>[,<id>...]            # rerun only these mutants
```

The run takes the lines changed since the merge base, uncommitted and untracked
files included. `.gremlins.yaml` leaves out generated code, test support,
`cmd/fixtureserver` and the PostgreSQL store (`internal/persistence`,
`internal/storecontract`). A user's runs take turns, across worktrees: a second
one waits (where `flock` is missing, they do not).

A rerun prints each mutant's status, its `original` and `mutated` line, and the
test that killed it. It exits 0 only when every listed mutant is killed. A mutant
ID changes when the code it names changes, so after editing that code, run the
whole change again.

## Survivors

Every `LIVED` mutant ends in one of these ways:

1. **Killed** by a new or stronger test, proven by rerunning that mutant.
2. **Equivalent** to the original code. Give the reason.
3. **Caught by an integration test.** Name the test.
4. **Only killable by testing internals.** Give the reason.
5. **Unresolved**, after two attempts.

Tests follow [the assertion conventions](assertion-conventions.md) and assert
behaviour through a public interface. A test that reaches inside to kill a mutant
is outcome 4, not a test to write.

`NOT COVERED` mutants are listed and need no action: `make coverage-new` owns
coverage.

## Bugs

If a new test fails against the current code, fix the code when the ticket or
spec settles the right behaviour. Otherwise stop and ask.

## `//nomutant`

Do not add `//nomutant` directives. Only the maintainer adds them.

## PR summary

Put this in the PR body:

```
## Mutation testing
Tested N, killed N, survived N, not covered N, in <time>.
- <mutant ID>: <outcome>, <test name or reason>
Bugs found: <none, or a line each>
```

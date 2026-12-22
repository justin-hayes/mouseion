# Mutation testing with Gremlins

**Research date:** 2026-12-22

**Scope:** Whether [Gremlins](https://github.com/go-gremlins/gremlins) can show
coding agents where the Go tests they write are weak, and on what terms. This
report changes no tool, target or workflow.

## Recommendation

Run Gremlins v0.10.0 on the Go code each change touches, as required feedback
for the agent that wrote it and not as a gate. Use the unit tests only, build
with `--schemata`, and leave out test support, generated code and the
PostgreSQL store. Review the result after 10 pull requests with Go changes.

## What Gremlins offers an agent

Gremlins makes one small change to the code at a time (a mutant), such as
`>` to `>=`, and runs the tests that reach it. A mutant that no test fails on
is reported as `LIVED`: a survivor.

- `--diff <ref>` limits a run to the lines changed since the merge base,
  uncommitted and untracked files included
  ([unleash](https://gremlins.dev/latest/usage/commands/unleash/)).
- The JSON report gives each mutant a stable ID and names the tests that
  reached it. `--mutant <id>[,<id>...]` reruns only those mutants and exits 0
  only when every one is killed, so an agent can prove a new test works
  ([using Gremlins with coding agents](https://gremlins.dev/latest/usage/agents/)).
- `--schemata`, new in v0.10.0 and off by default, builds each package's tests
  once per run instead of once per mutant
  ([release notes](https://github.com/go-gremlins/gremlins/releases/tag/v0.10.0)).
- The [agent plugin](https://github.com/go-gremlins/gremlins-agent-plugin)
  supports Claude Code, Codex, Antigravity CLI and Cursor, not OpenCode. It
  tells the agent to fix every `NOT COVERED` mutant, which does not suit code
  that only the integration tests reach.

Gremlins is still 0.x: flags and configuration may change in a minor release.

## Pilot

Gremlins v0.10.0 ran in a scratch clone on a 16-core machine, against the
merged commits of #4299 (`944912cbc`) and #4332 (`9f4ff3a1d`), each compared
with its parent.

| Change and tests | Mutants tested | Time | Killed | Survived | Timed out |
| --- | --- | --- | --- | --- | --- |
| #4299, unit | 32 | 13 to 59 s | 31 | 1 | 0 |
| #4332, unit, one build per mutant | 345 | 684 s | 289 | 56 | 0 |
| #4332, unit, `--schemata`, test map cached | 345 | 46 s | 289 | 56 | 0 |
| #4332, unit, `--schemata`, recommended exclusions, no test map | 235 | 139 s | 199 | 36 | 0 |
| #4299, `internal/persistence`, integration | 3 | 145 s | 2 | 1 | 0 |
| #4332, `internal/persistence`, integration | 109 | 991 s | 84 | 0 | 25 |

The spread for #4299 is between runs of the same change on the same machine;
its cause was not found.

### Findings

- **`--schemata` gave the same verdict** as one build per mutant on every
  mutant of #4332.
- **`--schemata` reports omit the changed source.** `original` and `mutated`
  were missing for all 56 survivors of #4332. Rerunning one with `--mutant`
  returned both, in 10 s.
- **The survivors point at real gaps.** 35 of the 56 are in `internal/webapp`,
  many in the conditions that validate a Mark as known request
  (`study_known_mark_card.go`).
- **Some survivors are caught by integration tests.** The 35 were retested with
  the `integration` tag in a run stopped after 8 minutes. Of the 28 judged by
  then, 12 still survived, 8 were killed and 8 timed out.
- **Test support is noise.** 20 of the 56 are in `internal/fixtures`.
- **Unit runs say nothing about the store.** 154 mutants in
  `internal/persistence` and `internal/storecontract` were `NOT COVERED`,
  because their tests need the `integration` tag.
- **Integration runs are costly.** A killed or timed-out test process leaves its
  database clones behind: 1,165 clones, 18.5 GB, after these runs. The disk
  filled up.
- **An integration run with no package path failed** in its baseline test run.
  The cause was not found. A later `internal/webapp` baseline also failed;
  repeating it by hand showed the disk was full.
- **Disk use is small in the recommended form.** That run added 0.13 GB to the
  Go build cache. About 27 GB was written to the cache over the whole pilot,
  which included the 345-mutant run with one build each.
- **mise can pin it.** `bin/mise lock` resolved
  `github:go-gremlins/gremlins` 0.10.0 for linux-x64, linux-arm64, macos-x64 and
  macos-arm64, each with verified GitHub attestations (ADR 0189).

## Why not a gate

Test efficacy is killed / (killed + survived). On a small change one survivor
moves it by many points, and some survivors behave exactly like the original
code, so no test can kill them. A threshold would reward tests written for the
score. Accounting for each survivor keeps the judgement visible to a reviewer.

## Open questions for the review

- Whether survivors led to useful tests or found bugs, and at what cost.
- Whether `internal/persistence` is worth covering. It would first need
  database clones that are removed when a test process is killed.
- Whether to turn on the two mutation types that are off by default,
  `invert-loopctrl` and `invert-bitwise`.

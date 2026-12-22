# What our existing agent records can already tell us

Research for [#4363](https://github.com/justin-hayes/mouseion/issues/4363), part of
[#4362](https://github.com/justin-hayes/mouseion/issues/4362). Measured
2026-12-22.

## Answer

A session can be linked to its ticket, spec run and merged PR well enough to
build ticket attempts from existing records, with no new capture. Time, tokens,
model and retry history are available. Quality signals are weaker: review
findings are free text, CI state on integration merges is mostly noise until
read job by job, post-merge defects are not linked to anything, and the role
prompt in force for a past session is not stored.

## Sources and method

- **DB**: OpenCode's local SQLite database, opened read-only. Tables used:
  `session_v2`, `session_message`, `session_part`, `instruction_state`,
  `instruction_blob`.
- **GitHub**: the REST and GraphQL APIs for this repository (issues, sub-issue
  parents, pull requests, PR commits, check runs, reopen events).
- **Source**: OpenCode at tag
  [`v2.6.6`](https://github.com/anomalyco/opencode/tree/v2.6.6). Sessions came
  from several earlier 2.x versions, whose source was not checked.
- **Workflow**: the orchestrator, implementer and reviewer agent definitions,
  which are not in this repository.

Population: 4,684 sessions for this project, 2026-09-07 to 2026-12-22. The
named agent roles appear from November. "Measured" means counted from the
sources above. "Inferred" is marked as such.

## Linking a session to its work

**The number in a session's directory is usually the spec, not the ticket.**
Subagents run from the orchestrator's worktree. Of 804 implementer sessions with
both a directory number and a ticket, the directory number was the ticket in 96
(12%) and the ticket's parent spec in 703 (87%).

The extraction rule that worked: take the ticket from the first delegating
message (`ticket #N`, `implement issue #N`), else from the title when the number
is a ticket or a standalone issue on GitHub. Spec comes from GitHub's parent
relation.

| Role | Sessions | Linked to a ticket or standalone issue |
|---|---|---|
| implementer | 1,095 | 824 (75%) |
| reviewer (Spec) | 1,087 | 902 (83%) |
| merger | 1,214 | 772 (64%) |
| standards-reviewer | 263 | 92 (35%); it mostly reviews a whole branch |
| orchestrator | 59 | none expected; 56 name a spec in the directory |

A few of these (1 to 3 per role) resolved to a spec number, not a ticket.

- **Implementer sessions without a ticket** (about a quarter) are mostly
  run-level work: final-review fixes, CI and coverage fixes, conflict
  resolution. A keyword heuristic puts 216 there and leaves 57 other or unlinked.
- **Hand check**: 60 implementer sessions drawn at random, each compared with the
  GitHub issue's title, parent and close time. 54 had a predicted ticket and all
  54 were right; the other 6 had no ticket to find. So 0 errors in 60, which
  bounds the error rate at roughly 6% (95%, rule of three on 54). The check read
  the same prompt the rule reads, so it is not fully independent. 4 of the 54
  were fix or continuation sessions on a ticket, not its first implementation.
- **Attempts**: 822 ticket-linked implementer sessions cover 761 tickets. 703
  tickets have one session and 58 have several.
- **Spec run**: every subagent's `parent_id` resolves. The root session's number
  matched the ticket's GitHub parent in 803 of 807 cases. The root is often the
  general `build` agent, not `orchestrator` (436 of 822), so select runs by root
  session, not by agent name.
- **PR**: all 761 tickets are closed by a merged PR's closing references (146
  PRs; one ticket has two). Tickets share their spec's PR.
- **Ticket merge commit**: 732 of 761 (96%) have a PR commit that is a merge
  naming the ticket. Taking the last such commit was right in 30 of 30 spot
  checks (earlier ones can be merges of the integration branch into the ticket
  branch). These commits survive the squash merge only through the PR's commit
  list.
- **Branch**: ticket branch names are inconsistent. Do not rely on them.

## Outcome signals

| Signal | Status | Coverage | Source and catch |
|---|---|---|---|
| Ticket merged | Available | 761/761 | GitHub closing references |
| Ticket merge commit | Derivable | 732/761 | PR commits, matched by headline |
| Elapsed time | Available | all linked sessions | Message timestamps. Includes tool runs and heavy-job queue waits |
| Tokens per attempt | Available, with limits | all linked sessions | Assistant messages; see below |
| Cost | Unusable | near zero | See below |
| Model and variant | Available | every assistant message has both | `model.providerID`, `model.id`, `model.variant`. One provider records only an alias |
| Retries and escalation | Derivable | 58 tickets with >1 session; 15 moved to the escalation model | Sibling implementer sessions. The reason is free text |
| Session status | Available, not informative | implementer: 1,092 of 1,095 `succeeded` | `idle_outcome` is how the last turn ended |
| Per-ticket Spec review exists | Available | 749/761 tickets | Reviewer session linked to the ticket |
| Review findings and severity | Derivable with text classification | 89% of 1,350 reviewer final reports use "hard", "judgement" or "no findings" wording | Free text; no structured verdict or count. Counting accuracy not tested |
| Which findings were fixed or waived | Partly missing | not measured | Implementer and orchestrator free text. The run state that records waivers is deleted ([#4368](https://github.com/justin-hayes/mouseion/issues/4368)) |
| Standards findings per ticket | Missing by design | 10 tickets | Standards runs once per spec branch |
| Final-review findings per ticket | Missing | 63 of 146 PRs carry a review comment | Spec-level; attribution by file overlap is possible but untried |
| CI state on the ticket merge commit | Available, misleading | 721/761 have a state | See below |
| First-pass CI per attempt | Missing or weak | not derivable per ticket | CI runs on the cumulative integration branch; ticket branches have no PR of their own |
| Merger result and local checks | Derivable | 1,214/1,214 have a final report | Free text |
| Issue reopened | Available | 1 of 761 tickets | GitHub reopen events |
| Revert | Available | none found | Commit subjects on `main` since 2026-10-01 |
| Later fix caused by an attempt | Missing | 0 | Nothing links a bug or fix to the change that caused it |

Message text moved: newer sessions keep assistant text and tool calls in
`session_part`, older ones inline in `session_message.data.content`. `session_part`
starts 2026-12-09. A reader that uses only one finds less than half of the final
reports.

### CI state

Of 732 ticket merge commits, the combined check state was `SUCCESS` for 353,
`FAILURE` for 368 and absent for 11. The combined state overstates failure.
In a random 100 of the 471 failed merge commits across these PRs, **62 had no
failed job other than the aggregate `Browser smoke` job: the rest were
`cancelled`** (inferred: superseded by a later push). The other 38 had a real
failure. Any CI signal must read individual check runs, treat `cancelled` as
unknown, and remember that a failure may come from an earlier ticket on the same
branch. GitHub keeps Actions logs for a limited period, 90 days by default
([GitHub docs](https://docs.github.com/en/organizations/managing-organization-settings/configuring-the-retention-period-for-github-actions-artifacts-and-logs-in-your-organization)),
so reasons for old failures need capturing early.

## Tokens, cost and status by provider

OpenCode records `input` as **non-cached input only**, `output` as visible output
with reasoning subtracted, then `reasoning`, `cache.read` and `cache.write`
([`usage.ts` L29-L37](https://github.com/anomalyco/opencode/blob/v2.6.6/packages/core/src/session/usage.ts#L29-L37),
[`events.ts` L129](https://github.com/anomalyco/opencode/blob/v2.6.6/packages/ai/src/schema/events.ts#L129)).
Cost is what the provider reports, else tokens times the catalog price, and a
catalog price of zero gives zero
([`usage.ts` L39-L85](https://github.com/anomalyco/opencode/blob/v2.6.6/packages/core/src/session/usage.ts#L39-L85)).
When a provider reports a context size, the stored token counts are rescaled to
it, so they can differ from billed tokens
([`usage.ts` L61-L73](https://github.com/anomalyco/opencode/blob/v2.6.6/packages/core/src/session/usage.ts#L61-L73)).
Which providers do this was not checked.

| Provider | Assistant messages | With cost > 0 | With cache write > 0 | With reasoning > 0 |
|---|---|---|---|---|
| `opencode-go` | 110,513 | 2,079 | 4 | 95,401 |
| `claude-agent` | 52,662 | 0 | 52,639 | 32,785 |
| `openai` | 5,137 | 21 | 0 | 2,574 |
| `claude-code` | 2,854 | 0 | 2,437 | 1,984 |
| `opencode` | 148 | 145 | 48 | 118 |
| `zai-coding-plan` | 115 | 0 | 0 | 0 |

- **Compare prompt volume as `input + cache.read + cache.write`.** `claude-agent`
  averages about 2 non-cached input tokens per message; nearly everything is
  cache write and cache read. This matches the "almost no input" first look.
- A zero in `cache.write` or `reasoning` may mean "not reported", not "none".
  The OpenAI-style adapter fills cache write only when the provider sends it.
- **Cost cannot be used.** `opencode-go` recorded cost in a few weeks and zero in
  others. To compare money, reprice tokens from an external price table.
- `claude-agent` and `claude-code` are bridge providers, not OpenCode's own
  adapters. Whether their counts match the vendor's billing is **not verified**.
- `claude-agent` records the model as `opus`, `sonnet` or `haiku`, mostly with no
  version. No field seen in the message records the served model.
- Session totals (`tokens_*` on `session_v2`) match the message sums in most
  sessions (86% for input) and differ by under 1% in aggregate. Sum messages
  anyway: 9 sessions used more than one model.

## Recovering the configuration in force

| Part | Recoverable? |
|---|---|
| Model, variant, agent name | Yes, per message. Alias only for `claude-agent` |
| Delegating prompt | Yes, the session's first user message |
| Repository and global instruction files | Yes, as hashed blobs referenced by `instruction_state` (present for 4,735 of 4,740 sessions; 200 of 200 sampled contain `AGENTS.md` text) |
| Role prompt (agent definition) | **No.** Its text was not found in any session record or blob, and definitions are not version controlled. Only irregular dated backups exist, the oldest from 2026-12-12 |
| Skill text, tool definitions, provider-side system prompt | Not checked for skills and tools. Provider-side prompts are not stored |
| Harness version | Yes, `session_v2.version` |

## Limits

- One machine's records over under four months, with named roles for about two.
- The database is live; counts move. It is 19 GB, and no automatic expiry was
  looked for here (see [#4374](https://github.com/justin-hayes/mouseion/issues/4374)).
- Model assignment was not random: escalation models get the failed and hard
  tickets. In the linked implementer sessions, one model has 645 of 822, another
  141, and the escalation model 36.
- Text extraction relies on how prompts and titles are phrased. A workflow
  wording change can break it silently.

## Implications for the blocked tickets

- [#4369](https://github.com/justin-hayes/mouseion/issues/4369) (define attempt
  and outcomes): define an attempt as the set of sessions on one ticket, not one
  session, including fix and escalation sessions. Decide where run-level fixes
  belong. "Merged" and "succeeded" are near 100% and cannot discriminate. Usable
  candidates are retries or escalation, Spec findings (after classification),
  real CI job failures, time and tokens.
- [#4370](https://github.com/justin-hayes/mouseion/issues/4370) (identify the
  configuration): the role prompt is the main gap. Version the agent definitions
  or store a hash per session going forward, and record the served model for
  alias providers. Past attempts can be grouped by model and variant, but not
  reliably by role prompt.
- [#4368](https://github.com/justin-hayes/mouseion/issues/4368) (keep run state):
  it is the only structured record of waivers and escalation reasons.
- [#4371](https://github.com/justin-hayes/mouseion/issues/4371) (prototype): a
  role and model comparison for implementers is buildable now. Treat it as
  observational.
- [#4372](https://github.com/justin-hayes/mouseion/issues/4372) (stack): linkage
  needs a join with GitHub that no trace export provides by itself (inferred).

## Open questions

- Should a delegation carry `spec`, `ticket` and `attempt` in a fixed form, so
  linkage stops depending on prose?
- Should reviewers end with a structured findings block (severity, count)?
- What should link a later fix to the attempt that caused the defect?
- Do bridge providers report billed tokens or context size?

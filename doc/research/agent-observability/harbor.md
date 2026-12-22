# Can Harbor run this repo's past tickets as evals?

Research for [#4366](https://github.com/justin-hayes/mouseion/issues/4366), part of
[#4362](https://github.com/justin-hayes/mouseion/issues/4362). Desk research on
2026-12-22: Harbor was not installed or run, no eval was started and no
configuration changed.

Sources read: Harbor at
[`4d8e777`](https://github.com/harbor-framework/harbor/tree/4d8e77730d434efd7bc1d6fb2a8a70b87bc86e25)
(package version 0.31.0), OpenCode at
[`v2.6.6`](https://github.com/anomalyco/opencode/tree/bd15a6c20e7fc1af357e209f5627f184e644c40c),
and the pages linked below.

Labels: **[doc]** is documented behaviour, **[src]** is my reading of source
code (not executed), **[est]** is my own inference or judgement.

## Verdict

**Yes for one role at a time on API-key providers, with work. Not for the
multi-agent workflow as it runs today. Not for subscription sign-in out of the
box.** [est]

| Question | Answer |
| --- | --- |
| Past tickets as tasks | Yes. Each needs an image at its base commit and a hidden verifier. |
| OpenCode 2 with our roles and skills | Yes, but roles must be re-declared in the job's OpenCode config. |
| API-key providers | Yes. |
| Subscription sign-in | No built-in support. A custom agent could add it; terms are unresolved. |
| Go and Python unit checks | Yes, with dependencies baked into the image. |
| Testcontainers checks | Partly. Some integration tests need a Docker daemon inside the sandbox. |
| Multi-agent workflow | Subagents run, but Harbor's trajectory and token totals cover only the root session. |
| Results export | Local job directory, `harbor traces export`, optional hosted upload. |
| Solution leakage | Controllable for the agent phase, but not by network policy alone. |

The smallest sensible scope is the implementer role on one ticket, with a plain
script as the fallback. See [Alternatives](#simpler-alternatives) and
[Smallest trial](#smallest-hands-on-trial).

## The `opencode-v2` agent

From
[`opencode_v2.py`](https://github.com/harbor-framework/harbor/blob/4d8e77730d434efd7bc1d6fb2a8a70b87bc86e25/src/harbor/agents/installed/opencode_v2.py)
[src]:

- It installs `@opencode/cli` in the sandbox. The version can be pinned, and
  disabling web tools needs 2.0.29 or newer.
- It runs `opencode run --standalone --model=… --format=json --thinking --auto`
  with the task instruction on stdin.
- It sets `XDG_CONFIG_HOME`, `XDG_DATA_HOME` and `XDG_STATE_HOME` under the
  trial's agent log directory. OpenCode config and credentials baked into the
  image's usual config directory are therefore not used.
- Its `opencode_config` option is merged into the generated `opencode.json`.
- It copies the job's skills directory into that config directory. Harbor
  documents `--skill` for local or Git skill directories
  ([skills](https://docs.harborframework.com/jobs/skills)) [doc].
- It does not pass `--agent`.

### Role prompts and subagents

- The adapter has no option for agent Markdown files. Declare roles under
  `agents` in `opencode_config`, or commit them to the task snapshot as
  `.opencode/agents/*.md` (OpenCode discovers
  [`{agent,agents}/**/*.md`](https://github.com/anomalyco/opencode/blob/bd15a6c20e7fc1af357e209f5627f184e644c40c/packages/core/src/config/plugin/agent.ts#L23))
  [src].
- Choose the root role with `default_agent`. OpenCode will not select an agent
  whose mode is `subagent` as the default, and silently falls back to `build`
  ([`agent.ts`](https://github.com/anomalyco/opencode/blob/bd15a6c20e7fc1af357e209f5627f184e644c40c/packages/core/src/agent.ts#L53-L68))
  [src]. A role that is normally subagent-only (a reviewer, say) needs an
  eval-only copy with mode `primary` or `all`, and the trial must check which
  agent actually ran.
- `--model` sets the root session's model. Subagents keep the models in their
  role definitions, so each extra provider needs its credential and its
  allowed host passed in separately; Harbor resolves only the selected model's
  connection [est, from
  [`agent_auth_resolution.py`](https://github.com/harbor-framework/harbor/blob/4d8e77730d434efd7bc1d6fb2a8a70b87bc86e25/src/harbor/agents/agent_auth_resolution.py)].
- `--auto` answers permission prompts for the run's own sessions, including
  children, and the run cancels question forms
  ([`noninteractive.ts`](https://github.com/anomalyco/opencode/blob/bd15a6c20e7fc1af357e209f5627f184e644c40c/packages/cli/src/run/noninteractive.ts))
  [src]. Explicit deny rules in a role still apply [est].
- Role prompts that fetch the ticket with `gh`, open pull requests or wait on
  CI will not work without GitHub. The task instruction has to carry the ticket
  and ADR text, and the eval copy of the prompt has to drop those steps [est].

### Providers: API keys

- Harbor documents custom endpoints through `--base-url`, `--model-api-format`
  and `--model-api-key-name`
  ([base URLs](https://docs.harborframework.com/agents/base-url-management))
  [doc]. Native `providers` entries in `opencode_config` are preserved [src].
- Harbor's provider table knows `opencode` (`OPENCODE_API_KEY`) but has no
  `opencode-go` entry [src]. OpenCode's model catalogue names the same variable
  for `opencode-go`, so passing it with `--agent-env`, or referencing it as
  `{env:OPENCODE_API_KEY}` in the provider settings, should work [est,
  untested].
- Harbor templatizes sensitive environment values when it serialises the trial
  config
  ([`trial/config.py`](https://github.com/harbor-framework/harbor/blob/4d8e77730d434efd7bc1d6fb2a8a70b87bc86e25/src/harbor/models/trial/config.py))
  [src]. Scan the outputs anyway.

### Providers: subscription sign-in

- The adapter uploads no auth file, and it points the data directory at a fresh
  per-trial location, so an existing OpenCode sign-in does not reach the
  sandbox [src]. Some other Harbor adapters do support subscription
  credentials (Claude Code through `CLAUDE_CODE_OAUTH_TOKEN`, Gemini CLI
  through an OAuth file), but they are different harnesses [src].
- Possible workarounds, all needing a
  [custom agent](https://docs.harborframework.com/agents/custom-agents):
  upload a legacy `auth.json` into the data directory before first start
  (OpenCode 2
  [imports it](https://github.com/anomalyco/opencode/blob/bd15a6c20e7fc1af357e209f5627f184e644c40c/packages/core/src/database/migration/20260805200742_import_legacy_credentials.ts)
  into a new database), or use `opencode auth export` and `auth import` [src].
  For Claude plans, OpenCode's `claude-agent` provider runs the local `claude`
  binary, so the sandbox would need that binary and its own token [src,
  untested].
- **Hazard:** the data directory is inside the trial's log directory, which is
  kept on the host with the results. Any imported credential would be stored in
  the trial outputs, and would be included in an upload [src + est].
- **Hazard:** OpenAI warns that one copy of a ChatGPT `auth.json` must not be
  shared across concurrent jobs or machines, because tokens refresh
  ([CI/CD auth](https://learn.chatgpt.com/docs/auth/ci-cd-auth.md)) [doc].
  Copies in parallel trials could break the original sign-in [est].

### Whether eval use of subscriptions is allowed

This is a reading of published pages, not legal advice.

- **OpenCode Go** (subscription, API key). The
  [Go docs](https://opencode.ai/docs/go.md) say it is designed for OpenCode and
  coding agents with similar traffic, is monitored for abuse, and expects an
  identifying user agent and a session header [doc]. They do not mention evals
  or benchmarks. I found no clause in the
  [terms](https://opencode.ai/legal/terms-of-service) that addresses them.
  Running OpenCode itself at modest volume looks within the stated purpose
  [est]. It spends the plan's usage allowance.
- **Claude plans.** Anthropic's
  [legal page](https://code.claude.com/docs/en/legal-and-compliance) says
  subscription sign-in is for ordinary use of Claude Code and native Anthropic
  apps, developers building on the Agent SDK should use API keys, and third
  parties may not route requests through plan credentials for their users. It
  also says an end user may sign in to the unmodified Claude Code binary with
  their own plan. The
  [Consumer Terms](https://www.anthropic.com/legal/consumer-terms) restrict
  automated access except with an API key or where explicitly permitted. The
  [help centre](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan)
  says `claude -p`, Agent SDK and third-party app usage draw from subscription
  limits [doc]. **Unresolved** for evals driven by OpenCode through a
  containerised `claude`.
- **ChatGPT plans.** The
  [Terms of Use](https://openai.com/policies/terms-of-use/) prohibit
  programmatically extracting data or output. The Codex
  [CI/CD guide](https://learn.chatgpt.com/docs/auth/ci-cd-auth.md) recommends
  API keys and permits plan sign-in as an advanced path for trusted private
  automation with Codex [doc]. It says nothing about OpenCode. **Unresolved.**

## Running the repo's checks

From `Makefile`, `.github/workflows/ci.yml` and `doc/development.md`:

- **Image.** Harbor tasks take a Dockerfile, a Compose file or a prebuilt image
  ([environment](https://docs.harborframework.com/tasks/environment)) [doc].
  Bake the base commit's Go toolchain and module cache, `bin/mise` tools and
  the uv environment from `make setup` into it, so the agent phase needs no
  package registry. Older tickets need the toolchain of their own base commit
  [est].
- **Unit checks.** `make test` runs `go test ./...`, pytest and the JavaScript
  tests with no Docker prerequisite [est, from the Makefile]. Real Stanza
  models are needed by the golden targets, which require a provisioned model
  directory, not by `make test`. `make lint` also builds a LuaJIT toolchain on
  first use, so run it once at image build. `make vuln` needs the network.
- **PostgreSQL.** The test harness accepts `MOUSEION_TEST_DATABASE_URL`, so a
  Compose sidecar can replace its Testcontainer
  ([multi-container](https://docs.harborframework.com/tasks/multi-container))
  [doc + src]. Give the role `CREATEDB` and preload `pg_stat_statements` as the
  harness does.
- **Object store.** `testutil.Garage` always starts a Testcontainer and has no
  external-endpoint variable, so several integration packages need Docker
  inside the sandbox [src of this repo].
- **Docker inside the sandbox.** The options are a privileged Docker-in-Docker
  sidecar, the host's Docker socket, or a VM-based Harbor provider [est].
  Mounting the host socket hands the agent the host and should be ruled out.
  Harbor's egress control routes Compose services through a shared network
  namespace and drops `NET_RAW`
  ([`docker.py`](https://github.com/harbor-framework/harbor/blob/4d8e77730d434efd7bc1d6fb2a8a70b87bc86e25/src/harbor/environments/docker/docker.py))
  [src]; a privileged daemon the agent can drive could probably undo that
  restriction [est]. So keep Docker out of the agent phase: give the agent unit
  checks and the PostgreSQL sidecar, and run the Docker-dependent tests only in
  a separate verifier.

## Verifier

- `tests/test.sh` runs after the agent and writes `/logs/verifier/reward.txt`
  or a `reward.json` of named metrics
  ([verifier](https://docs.harborframework.com/tasks/verifier)) [doc]. Separate
  metrics (hidden tests, unit tests, lint, deadcode) fit the map's rule against
  one combined score.
- Use a
  [separate verifier](https://docs.harborframework.com/tasks/separate-verifier):
  a fresh environment that receives only declared artifacts, so the agent
  cannot tamper with tests or tools. It also allows
  [regrading](https://docs.harborframework.com/jobs/regrade) without rerunning
  the agent [doc].
- The artifact should be the agent's patch, applied to the clean base in the
  verifier. Harbor's page warns about agent-supplied symlinks and setuid files
  [doc].
- Hidden tests taken from the merged change may depend on names or structure
  the ticket never specified. Each task needs an oracle run (reference patch
  passes) and a no-op run (fails) before its scores mean anything [est].

## Single role or multi-agent workflow

- `opencode run` waits for the run's subagent and background jobs, so a root
  role that delegates to reviewers completes inside one trial
  ([`noninteractive.ts`](https://github.com/anomalyco/opencode/blob/bd15a6c20e7fc1af357e209f5627f184e644c40c/packages/cli/src/run/noninteractive.ts))
  [src].
- **The JSON stream that Harbor parses carries only the root session's
  events** (`if (sessionID !== input.sessionID) continue`) [src]. So
  `trajectory.json`, `n_input_tokens`, `n_output_tokens` and `cost_usd` omit
  everything subagents did. A trial with review subagents understates its
  usage.
- The child sessions should still be in the OpenCode database, which the
  adapter leaves in the trial's agent directory. A post-processing script or a
  custom agent that runs `opencode session export` for each session could
  recover them [est, untested]. Harbor's trajectory format does support
  subagent trajectories
  ([ATIF](https://docs.harborframework.com/agents/atif)), but this adapter
  emits none [src].
- The full spec orchestrator also needs GitHub issues and pull requests, CI,
  worktrees and host-side tooling for heavy jobs. Simulating those is a much
  larger project than replaying tickets [est].
- A natural first unit is the implementer with its review subagents, close to
  the map's "ticket attempt" without merge and CI. Evaluating a reviewer role
  needs a different task type (a diff plus known findings) and probably graded
  answers [est].

## Network restriction and solution leakage

Harbor offers `public`, `no-network` and `allowlist`, per phase; a rule under
`[agent]` applies during the run but not during setup. On local Docker the
allowlist needs nftables support in the runtime
([network policies](https://docs.harborframework.com/tasks/network-policies))
[doc]. Under `allowlist` or `no-network`, Harbor also disables the agent's
native web tools unless overridden [doc].

The repo is public, so close each route:

| Route | Control |
| --- | --- |
| Git history, other refs, reflog | Build the image from a new repository holding a single snapshot commit of the base tree, with no remote. A clone or worktree is not enough. |
| GitHub web, API, raw and archive downloads | `allowlist` with only the model provider hosts. No `gh` credential in the sandbox. |
| Go module proxy | Do not allow `proxy.golang.org`: it [mirrors public modules](https://proxy.golang.org/), which includes later versions of this one. Bake the module cache and set `GOPROXY=off`. |
| Web search and fetch | Keep `disable_web_search` on. Sandbox rules cannot see searches a model provider runs server-side [doc]; confirm no such tool is enabled. |
| Privileged Docker | None during the agent phase (see above). |
| Instruction text | Use the ticket and ADR text as they stood before implementation. Later comments, PR links and resolution notes give the answer away. |
| Hidden tests and reference patch | Keep them in `tests/` and `solution/`, which the agent phase does not receive. If task definitions are committed to this public repo, they become public and future training data. |
| Model memory | A model may have trained on the merged change. No sandbox setting prevents it. Prefer tickets merged after each compared model's training cutoff, and record the cutoff [est]. |

Tickets that add a dependency cannot be solved offline unless the new module is
pre-baked, which itself hints at the answer [est].

## Results and export

A local job directory holds the job and trial config and result files, the
agent's logs and `trajectory.json`, verifier output and collected artifacts
([results](https://docs.harborframework.com/results/view-job-results)) [doc].
`TrialResult` records the task checksum, agent information, token and cost
fields, verifier rewards, exception information and timings for environment
setup, agent setup, execution and verification
([`result.py`](https://github.com/harbor-framework/harbor/blob/4d8e77730d434efd7bc1d6fb2a8a70b87bc86e25/src/harbor/models/trial/result.py))
[src]. Trajectories use ATIF, a JSON format of steps, tool calls, observations
and metrics ([ATIF](https://docs.harborframework.com/agents/atif)) [doc]. In
this adapter, reasoning tokens are stored separately from completion tokens,
and a cost of zero is reported as no cost [src].

Export routes:

- Read `result.json` files directly. This is enough for the map's compact
  outcome records [est].
- `harbor view` for local browsing [doc].
- `harbor traces export` builds a dataset from trials and can push it to
  Hugging Face only with `--push`
  ([`traces.py`](https://github.com/harbor-framework/harbor/blob/4d8e77730d434efd7bc1d6fb2a8a70b87bc86e25/src/harbor/cli/traces.py))
  [src].
- `harbor upload` and `--upload` send trajectories and trial files to the
  hosted Harbor Hub
  ([upload](https://docs.harborframework.com/harbor-hub/upload)) [doc]. The map
  rules out hosted services that receive full transcripts, so do not use them.
- Usage telemetry is on by default and includes agents, models, token usage,
  cost and reward, not prompts. `HARBOR_TELEMETRY=off` disables it
  ([telemetry](https://docs.harborframework.com/telemetry/telemetry)) [doc].

## Simpler alternatives

| Option | Gains | Loses |
| --- | --- | --- |
| Script: a throwaway checkout plus `opencode run`, then tests | Uses the real role config, skills and existing sign-ins with nothing copied. Subagent sessions are in the local database. Little to build. | No isolation: the agent can read the original clone, use the host's GitHub sign-in and reach the network. No separate verifier. |
| Same script inside a container with an egress proxy | Isolation without Harbor. | Rebuilds Harbor's sandbox, verifier and result layout. |
| Harbor with the built-in `opencode-v2` | Isolation, separate verifier, repeats, consistent results. | Image and task authoring; root-only tokens; API keys only. |
| Harbor with a custom agent subclass | Adds subagent export and, if permitted, sign-in import. | Code to maintain against a fast-moving framework. |

For the script, do not use `git worktree`: linked worktrees share the
repository's objects and refs ([docs](https://git-scm.com/docs/git-worktree))
[doc], so the agent can find the merged solution with `git log --all`. Use a
new repository with one snapshot commit. `opencode run` has `--agent`,
`--model` and `--format json`, and `opencode session export <id>` dumps a
session
([source](https://github.com/anomalyco/opencode/tree/bd15a6c20e7fc1af357e209f5627f184e644c40c/packages/cli/src/commands/handlers))
[src].

**Recommendation** [est]: trial Harbor on one ticket. Keep it if the three
checks below pass cheaply. If per-ticket images or subscription models turn out
to dominate the work, use the container-free script for early prompt
comparisons and accept, and record, that those runs are not leak-proof.

## Smallest hands-on trial

One recently merged, small, Go-only ticket; one OpenCode Go or other API-key
model; the implementer role; local Docker.

1. **Task, no model cost.** Build the snapshot image and hidden tests. The
   oracle agent with the reference patch must pass the separate verifier, and
   the no-op agent must fail.
2. **Isolation.** Under the `[agent]` allowlist, a probe must reach the model
   host and fail to reach GitHub, its archive host and the Go module proxy.
   `git log --all` must show only the snapshot.
3. **One model run**, with an instruction that requires at least one review
   subagent. Then check that the intended root role ran; that role, skill and
   unit-check commands worked; whether child sessions and their tokens are
   recoverable from the database, and how far they differ from
   `trajectory.json`; that no credential appears anywhere in the job
   directory; and the image size, build time, run time and tokens used.

That leaves subscription sign-in and Docker-dependent tests untested on
purpose. Try them only if a role under comparison needs them.

## Not verified

- Nothing was executed. Every [src] statement needs the trial to confirm it.
- Whether `opencode-go` models resolve cleanly through Harbor's generated
  provider config.
- Whether subagent sessions survive intact in the database after a standalone
  run.
- Any route for subscription sign-in in a sandbox, and whether providers permit
  it for evals.
- Whether the repo's full unit and lint targets pass offline in a container.

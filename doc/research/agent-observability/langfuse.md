# Self-hosted Langfuse for our development agents

Desk research for [#4364](https://github.com/justin-hayes/mouseion/issues/4364), part of [#4362](https://github.com/justin-hayes/mouseion/issues/4362). Checked on 2026-12-22. Nothing was installed, run or configured.

Each claim is labelled:

- **[Doc]**: stated in vendor documentation.
- **[Code]**: read from source, not executed.
- **[Est]**: our own estimate or inference.

Source revisions: [opencode-observability-plugin v0.7.0](https://github.com/langfuse/opencode-observability-plugin/tree/e7596bd) (and its published npm bundle), [langfuse `6850606`](https://github.com/langfuse/langfuse/tree/6850606) (latest release then: v4.101.0), [opencode `e03be79`](https://github.com/anomalyco/opencode/tree/e03be79) (core package 2.6.6).

## Verdict

**Poor fit on a shared machine with under 10 GB of memory, and not a usable record of attempts without extra work.**

- The documented minimum footprint is well above the memory available.
- The plugin, unchanged, cannot redact or omit content, under-prices inferred cost, and can stop tracing after an outage.
- Automatic retention needs a paid licence.
- Scores can be attached later, but they are deleted with their traces, so compact outcome records must live elsewhere.

A trial is only worth running on a separate host, or after deciding that a much reduced, unsupported sizing is acceptable.

## Services, memory and disk

### Services

**[Doc]** Two application containers (web, worker), PostgreSQL, ClickHouse (25.12 or newer for v4), Redis or Valkey, and S3-compatible object storage ([architecture](https://langfuse.com/self-hosting), [ClickHouse](https://langfuse.com/self-hosting/deployment/infrastructure/clickhouse)). The Docker Compose file adds an optional AI Gateway, seven services in all ([Compose](https://langfuse.com/self-hosting/deployment/docker-compose)).

### Memory and CPU

**[Doc]** Per-service [minimums](https://langfuse.com/self-hosting/configuration/scaling#minimum-infrastructure-requirements):

| Service | CPU | Memory |
| --- | --- | --- |
| Web | 2 | 4 GiB |
| Worker | 2 | 4 GiB |
| PostgreSQL | 2 | 4 GiB |
| Redis / Valkey | 1 | 1.5 GiB |
| ClickHouse | 2 | 8 GiB |
| Self-run blob storage | 2 | 4 GiB |
| **Total** | **11** | **25.5 GiB** |

**[Doc]** The single-VM Compose guide asks for at least 4 cores, 16 GiB of memory and 100 GiB of disk, and describes Compose as for local use and testing, without high availability, scaling or backup ([Compose sizes](https://langfuse.com/self-hosting/deployment/docker-compose#sizes)).

**[Est]** Idle use at this volume would be lower than the minimums, and containers can be capped, but no vendor source says the stack works under 10 GB. ClickHouse would be the first to fail on wide queries. Only a trial can settle this.

### Disk

**[Code]** The plugin attaches a snapshot of the system prompt, full message history and tool definitions to every generation ([`v2.ts`](https://github.com/langfuse/opencode-observability-plugin/blob/e7596bd/src/v2.ts#L178)). Stored input therefore grows with prompt tokens, including cache reads, not with new tokens.

**[Doc]** An [open pull request](https://github.com/langfuse/opencode-observability-plugin/pull/62) reports, from the author's own deployment, generation input making up 97% of payload, 741 KB on average and 3.5 MB at most, with the raw JSON held in three places on the server. This is a third party's measurement, not a vendor statement, and the input cap it proposes is not merged.

**[Est]** At about 4 bytes per token, 2 to 10 billion prompt tokens a month is roughly **8 to 40 GB of generation input a month, uncompressed, per copy**. ClickHouse should compress repetitive history well (perhaps 5 to 10 times); object-storage blobs may not be compressed at all (not verified). With no expiry, the free disk described in the ticket would last from a few weeks to a few months. Images (about 980 MB compressed, **[Doc]**) and databases come on top.

**[Doc]** ClickHouse's own system log tables have no TTL by default and "can dominate disk usage"; they can be disabled or capped ([system log tables](https://langfuse.com/self-hosting/configuration/scaling#clickhouse-system-log-tables)). From v4.2.0, fields over 2 MiB can overflow to the media bucket, which only moves the bytes ([large observation fields](https://langfuse.com/self-hosting/configuration/scaling#large-observation-fields)).

## Licence

**[Doc]** The core is MIT; `ee/` directories have a separate licence ([LICENSE](https://github.com/langfuse/langfuse/blob/6850606/LICENSE)). Free and unlimited: tracing, sessions, token and cost tracking, scores, datasets, experiments, prompt management, public API ([self-hosted pricing](https://langfuse.com/pricing-self-host)).

**[Doc]** A paid key is needed for ([license keys](https://langfuse.com/self-hosting/license-key)):

- data retention policies;
- server-side ingestion masking;
- audit logs, project-level roles, protected prompt labels;
- organisation and instance management APIs, SCIM;
- UI customisation, external media storage, IAM-role storage authentication.

**[Doc]** The pricing page describes self-hosted Enterprise as bundled with ClickHouse Cloud, BYOC or Private. The first is a hosted service, which #4362 rules out for transcripts, so buying a licence is more than a price question.

## The OpenCode plugin on OpenCode 2

**[Doc]** It states OpenCode 2.0.4 or newer and Langfuse 4.59.0 or newer ([README](https://github.com/langfuse/opencode-observability-plugin/blob/e7596bd/README.md)). Its issues are [centralised in the main Langfuse repository](https://github.com/langfuse/opencode-observability-plugin/issues/46). Compatibility with the current 2.6 line was not verified.

**Default destination.** **[Code]** With no base URL set, the plugin sends everything to `https://cloud.langfuse.com` ([`runtime.ts`](https://github.com/langfuse/opencode-observability-plugin/blob/e7596bd/src/runtime.ts#L143)). A self-hosted setup must always set it, or full transcripts leave our machines.

### Subagent linkage

**[Code]**

- When a child session is first prompted, the plugin looks up its parent and nests the child's turn under the parent's active generation or turn span, so child observations join the **parent's trace** ([`getSessionParentSpan`](https://github.com/langfuse/opencode-observability-plugin/blob/e7596bd/src/langfuse.ts#L1307)). Child observations keep the child's own session ID. An integration test covers a child prompted before its creation event.
- The parent spans are held in process memory. The parent's turn is ended and forgotten when its execution succeeds or is interrupted. A later follow-up prompt to a child, such as one to a background subagent after the parent has gone idle, therefore starts a **separate trace**. It carries only `parentSessionID` in turn metadata.
- Stored trace context is restored only for the same session, not from parent to child.

**[Est]** A child's first turn will usually be linked; resumed and late follow-up turns will not. Not verified with parallel or nested background subagents.

### Tokens and cost

**[Code]** Each generation sends `input`, `output`, `reasoning`, `cache_read`, `cache_write` and `total` ([`langfuse.ts`](https://github.com/langfuse/opencode-observability-plugin/blob/e7596bd/src/langfuse.ts#L840)). The counts themselves come straight from OpenCode's step event, where input excludes cache traffic. Problems:

- **Cache and reasoning tokens are not priced.** Langfuse passes these keys through unchanged ([ingestion](https://github.com/langfuse/langfuse/blob/6850606/packages/shared/src/server/otel/OtelIngestionProcessor.ts#L3214), [usage units](https://github.com/langfuse/langfuse/blob/6850606/worker/src/services/IngestionService/index.ts#L1380)), and price definitions use names such as `cache_read_input_tokens`, `input_cache_read` and `reasoning_tokens` ([default prices](https://github.com/langfuse/langfuse/blob/6850606/worker/src/constants/default-model-prices.json)). **[Doc]** [Usage keys must match exactly](https://langfuse.com/docs/observability/features/token-and-cost-tracking). With cache reads in the billions, inferred cost would be badly low. Custom model definitions with the plugin's key names should fix it (**[Est]**).
- **`total` excludes cache tokens**, since OpenCode's step tokens have no total and the plugin adds input, output and reasoning only.
- OpenCode's own cost is sent, as a total, only when above zero; otherwise Langfuse infers it. #4362 notes OpenCode's cost is near zero for most pairs, so inference is the normal path.
- **Missing usage:** OpenCode records title, compaction and other generation usage as [`session.usage.recorded`](https://github.com/anomalyco/opencode/blob/e03be79/packages/schema/src/session-event.ts#L158), which the plugin does not handle. Failed steps send no token counts.

### Role, model and ticket metadata

**[Code]**

- Generations carry the model ID, and `agent`, `providerID` and `variant` as metadata. This is the role to group by.
- On OpenCode 2 the turn observation is created without agent or model, and tool observations carry no agent. A trace cannot be filtered by role at the top level.
- Tags and user ID are fixed per process. Nothing identifies the ticket, spec or attempt, so that mapping must be joined from outside, for example by session ID.
- **[Doc]** A shell command that exits non-zero is traced as success ([open PR](https://github.com/langfuse/opencode-observability-plugin/pull/61)). Skill and subagent names are not promoted to fields ([open request](https://github.com/langfuse/langfuse/issues/21604), [history](https://github.com/langfuse/opencode-observability-plugin/issues/38)).

### Redaction and omission

**[Code]** The plugin offers no switch to omit input, output, reasoning or tool results, and passes no `mask` function to the span processor, although the bundled SDK supports one. **[Doc]** Server-side masking is Enterprise only, and raw events sit in blob storage before the callback masks them ([data masking](https://langfuse.com/self-hosting/security/data-masking#server-side-ingestion-masking-ee)).

Free options, none tried:

- fork or patch the plugin to use `mask` or drop attributes (**[Est]**);
- put an OpenTelemetry collector or proxy in front that rewrites attributes (**[Est]**);
- **[Code]** set `OTEL_ATTRIBUTE_VALUE_LENGTH_LIMIT`, which the bundled OpenTelemetry SDK reads. It truncates blindly, so it would leave invalid JSON, and is a size guard, not redaction.

### Overhead and failure modes

**[Code]**

- **Tracing can stop after an outage.** The event loop awaits `forceFlush` at the end of every execution ([`v2.ts`](https://github.com/langfuse/opencode-observability-plugin/blob/e7596bd/src/v2.ts#L406-L462)). The bundled batch processor rejects that promise when an export fails or times out, and the only `catch` is around the whole loop. One failed flush would log `event subscription failed` and end event handling until the plugin is reloaded. **This is the most serious reading here and should be tested first.**
- Failed batches are dropped, not retried from disk. There is no backfill.
- A batch over 64 MiB is dropped with a warning (`LANGFUSE_OTEL_MAX_BATCH_SIZE_BYTES`). With up to 512 spans a batch and large inputs, bursts could hit this.
- Export timeout is 5 s by default (`LANGFUSE_TIMEOUT`).
- Missing or invalid credentials disable tracing with a warning. Changing configuration needs an OpenCode restart.
- Hooks OpenCode awaits do local work: a parent lookup, key-value reads and writes around each tool call, and reformatting the whole history before each request. Export itself is batched and gzip-compressed.
- The subscription may see events from more than one plugin instance; the plugin deduplicates many by ID. Whether the [event filter](https://github.com/anomalyco/opencode/blob/e03be79/packages/core/src/bus.ts#L735-L790) scopes a plugin to its own directory was not established.

**[Est]** Added CPU and memory per OpenCode process is unmeasured. With many parallel subagents, awaiting each flush in one loop could delay event handling when Langfuse is slow.

## Outcomes that arrive later

**[Doc]** Scores can be posted at any later time with `POST /api/public/scores` against a trace, observation or session, and a caller-chosen `id` makes the write an idempotent update ([data model](https://langfuse.com/docs/evaluation/scores/data-model), [API](https://langfuse.com/docs/evaluation/evaluation-methods/scores-via-sdk)). This is in the free edition. **[Est]** OpenCode session IDs are the Langfuse session IDs, so review, merge and CI results can be attached per session. A ticket attempt spans several sessions, and Langfuse has no attempt object in this data.

**[Doc]** Deleting a trace also [deletes its scores](https://langfuse.com/docs/administration/data-deletion), and retention [deletes scores](https://langfuse.com/docs/administration/data-retention) too. #4362 wants outcome records kept indefinitely and transcripts expired, so Langfuse cannot be the only place outcomes are stored.

## Enforcing retention

**[Doc]**

- Built-in retention (3 days minimum, daily cleanup) is **Enterprise only** when self-hosted; without it data is kept indefinitely ([retention](https://langfuse.com/docs/administration/data-retention)).
- The free edition can delete traces in batches through the [API](https://langfuse.com/docs/administration/data-deletion), across all stores. **[Est]** A scheduled job over that API is the supported-looking free route.
- The vendor also suggests ClickHouse TTLs and object-storage lifecycle rules (30 days as a default) ([disk usage](https://langfuse.com/self-hosting/configuration/scaling#increasing-disk-usage)). Do not expire the media bucket. The TTL guidance names the older `traces`, `observations`, `scores` and `event_log` tables; whether it is safe on v4's event tables was not verified.

## What a hands-on trial would have to prove

In the order most likely to rule Langfuse out:

1. The stack runs within an agreed memory cap, and stays up while ingesting and querying a week of real volume beside agent work.
2. Stopping Langfuse mid-session does not permanently stop tracing, hang OpenCode or grow its memory.
3. Content can be omitted or redacted before it leaves the OpenCode process.
4. Parallel, nested and resumed background subagents, in the same and other worktrees, link to their parents without duplicates.
5. Token counts match OpenCode's database per session, for each provider route (including Claude models through OpenCode), and cost matches list prices with custom model definitions.
6. Real disk growth per day in ClickHouse, object storage and system tables.
7. A scripted expiry job frees that disk, and outcome records survive elsewhere.

## Not verified

- Anything by execution; every **[Code]** item is a reading.
- Memory and CPU below the documented minimums.
- Compression ratios, and whether raw event blobs are compressed.
- Plugin behaviour on OpenCode 2.6.
- The token-volume estimate against measured prompt sizes.

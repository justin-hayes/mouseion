# OpenTelemetry and lighter backends for measuring development agents

Research for [#4365](https://github.com/justin-hayes/mouseion/issues/4365), part of
[#4362](https://github.com/justin-hayes/mouseion/issues/4362). Desk research only, done
2026-12-22: nothing was installed, run or measured.

Each claim is one of:

- **[doc]** stated in official documentation;
- **[src]** read in source code, not executed;
- **[est]** my estimate or judgement.

Source versions read: OpenCode `v2.6.6`; Effect `4.1.0` (the version OpenCode pins);
Phoenix, MLflow, VictoriaTraces, `coding-harness-tracing` and the Langfuse OpenCode
plugin at their default branches on the date above.

## Short answer

- OpenCode 2 exports logs and traces over OTLP/HTTP natively. The traces carry timing,
  model, agent role, tokens, cost and tool names, but not prompts or replies. They do not
  replace OpenCode's own database as the transcript record.
- The GenAI semantic conventions are still in **Development** status and changed
  incompatibly on leaving the core repository. Do not make a stored schema depend on them.
- **Recommendation [est]:** keep transcripts where they already are (OpenCode's database)
  and write compact outcome records to a small SQLite store with simple dashboards. Deploy
  no trace backend yet. If a timing waterfall is later needed, add VictoriaTraces.

## What OpenCode 2 exports natively

- Setting `OTEL_EXPORTER_OTLP_ENDPOINT` turns export on: logs go to `/v1/logs`, traces to
  `/v1/traces`. `OTEL_EXPORTER_OTLP_HEADERS` and `OTEL_RESOURCE_ATTRIBUTES` are also read.
  The background service is a separate process and needs the variables set on it too
  **[doc]** ([troubleshooting, "Export telemetry"][oc-docs]).
- `experimental.openTelemetry` is a V1 field that V2 ignores **[doc]**
  ([V1 migration guide][oc-migrate]). The reported V1 recipe does not apply to 2.x.
- Bodies are OTLP **JSON**, not protobuf **[src]** ([`otlp.ts`][oc-otlp],
  [Effect `OtlpSerialization.layerJson`][effect-json]). Only HTTP is used.
- Span attributes **[src]** ([`step.ts`][oc-step], [`tool.ts`][oc-tool],
  [`shell.ts`][oc-shell], [`llm.ts`][oc-llm]):
  - model step: `gen_ai.provider.name`, `gen_ai.request.model`, `gen_ai.agent.name`
    (the agent role), `gen_ai.usage.*` token counts, finish reason, `error.type`,
    `opencode.usage.cost_usd`, time to first output;
  - tool call: `gen_ai.tool.name`, `gen_ai.tool.call.id`, `session.id`;
  - shell: `opencode.shell.command` (truncated command text) and exit code.
- I found no `gen_ai.input.messages` or `gen_ai.output.messages`, no
  `gen_ai.operation.name` and no parent-session attribute **[src]**. Command text is still
  content, and I did not audit what the exported logs contain.
- **Delivery is best effort [src]** ([Effect `OtlpExporter`][effect]): spans are buffered in
  memory, retried three times, and on failure the batch is dropped and that exporter is
  disabled for 60 seconds. A backend restart loses data.
- Not verified: how one session splits into traces, and whether a subagent's spans join its
  parent's trace.

### Compared with the Langfuse plugin

The [Langfuse plugin][lf-plugin] supports OpenCode 2.0.4 and newer and sends prompts,
replies, reasoning and tool input and output **[doc]** ([integration page][lf-doc]). It uses
plugin hooks and events, and links subagent sessions to their parent **[src]**. Native export
has neither content nor that link. Langfuse's Docker Compose guide asks for at least 4
cores, 16 GiB of memory and 100 GiB of disk, across seven services **[doc]**
([guide][lf-compose]); this is more than the target machine can spare. Details belong to
#4364.

## Stability of the GenAI semantic conventions

- They moved out of the core repository into
  [`semantic-conventions-genai`][genai]; the old pages are no longer maintained **[doc]**
  ([moved notice][genai-moved]).
- The first standalone release is `v0.1.0` (November 2026) and lists breaking changes,
  including merging the workflow span into the agent span **[doc]** ([release][genai-rel]).
- Agent spans and metrics are marked **Development** **[doc]**
  ([`invoke-agent.md`][genai-agent]).
- **[est]** Use the names when reading spans, but map them into our own columns at ingest.

## Backends

### Comparison

Memory figures are my estimates unless marked otherwise. None of these projects' pages that
I read states a small-deployment memory requirement, and nothing was measured.

| Option | Services and idle memory **[est]** | Native OpenCode 2 ingest | Trace viewing | Late outcomes | Retention | Licence | Other agents |
|---|---|---|---|---|---|---|---|
| SQLite outcome store + Datasette | 1–2 processes, under 0.3 GB | Not OTLP; reads OpenCode's API or database | OpenCode's own UI; no waterfall | Plain `UPDATE` | Whatever we write | SQLite public domain, Datasette Apache-2.0 | One importer per agent |
| VictoriaTraces | 1 binary, 0.1–0.5 GB | Yes, JSON accepted **[src]** | Jaeger API, Grafana | No: data files immutable **[doc]** | Time-based, default 7 days **[doc]** | Apache-2.0 | Any OTLP trace source |
| Phoenix | 1 container (SQLite or Postgres), 0.5–1.5 GB | **No:** protobuf only **[src]**; needs a collector | LLM-aware, sessions | Annotations on stored spans **[doc]** | Infinite by default; per-project time or count **[doc]** | Elastic License 2.0 | Own plugins for Claude Code, Codex and others **[doc]** |
| MLflow | 1 server (SQLite default), 0.5–1.5 GB | Traces yes, JSON accepted **[src]**; needs an experiment header | LLM-aware | Feedback on existing traces **[doc]** | Manual `delete_traces`; no automatic policy found | Apache-2.0 | Claude Code, Codex and others **[doc]** |
| Grafana + Tempo + Loki + Prometheus | 4–5 services, 1–2 GB | Yes (through OTLP receivers) | Good waterfall, not LLM-aware | No: traces cannot be edited **[est]** | Tempo blocks default 14 days **[doc]** | AGPL-3.0 (Prometheus Apache-2.0) | Any OTLP source, all three signals |
| Langfuse (reference only) | 7 services, 16 GiB VM **[doc]** | Through its plugin | LLM-aware | Scores | See #4364 | See #4364 | See #4364 |

### Notes per option

**Phoenix.** `/v1/traces` returns 415 for any content type other than
`application/x-protobuf` **[src]** ([`traces.py`][px-traces]), so native export needs an
OpenTelemetry Collector to re-encode, and Phoenix takes no logs. It converts `gen_ai.*`
into its OpenInference attributes, inferring span kind when the operation name is missing
**[src]** ([`conversion.py`][px-conv]). Sessions group on `session.id` **[doc]**
([sessions][px-sessions]), which OpenCode emits. Its OpenCode tracing plugin **[doc]**
([page][px-oc]) is written against the V1 plugin shape **[src]** ([shim][cht]), and V1
plugins do not run in V2 **[doc]** ([migration guide][oc-migrate]). Also
[self-hosting][px-docker], [retention][px-ret], [annotations][px-ann], [licence][px-lic].
ELv2 allows self-hosting; it is not an OSI open-source licence.

**MLflow.** The strongest candidate I added. OTLP ingest needs version 3.6 or newer and a
SQL backend, over HTTP only **[doc]** ([ingest][ml-otlp]); it parses OTLP JSON **[src]**
([`otel_api.py`][ml-otel]). Feedback attaches to a trace by ID after the fact **[doc]**
([feedback][ml-fb]). Its OpenCode plugin declares the V1 plugin API
(`@opencode-ai/plugin ^1`) **[src]** ([package][ml-oc]), so it is unlikely to run on 2.x
**[est]**. See also [tracking server][ml-srv] and [trace deletion][ml-del].

**VictoriaTraces.** A single executable with OTLP ingest, a Jaeger query API and Grafana
integration **[doc]** ([overview][vt]). Its page claims up to 3.7× less RAM than Tempo
(vendor claim). Setting OpenCode's base URL to its `/insert/opentelemetry` prefix gives the
expected path **[doc]** ([ingestion][vt-otlp]). It stores no logs, so the log export would
fail harmlessly **[est]**.

**Grafana stack.** The one-container `otel-lgtm` image is intended for development, demo and
testing **[doc]** ([repository][lgtm]). For content-bearing spans, note Tempo's documented
defaults: attributes truncated at 2,048 bytes and traces limited to 5 MB **[doc]**
([configuration][tempo]). Loki and Prometheus add nothing to the model and prompt decision.

**Plain store.** OpenCode's session table already holds parent session, agent, model, token
counts, cost and busy and idle times **[src]** ([`sql.ts`][oc-sql]). Its server API lists,
exports and removes sessions **[src]** ([`session.ts`][oc-api]; export is under
`experimental`). An importer would copy one compact row per ticket attempt, and later review,
merge and CI results would update that row. [Datasette][datasette] serves SQLite with SQL
and JSON views. The database schema is internal and migrates, so prefer the API **[est]**.

## Retention and disk

- Traces that expire take their attached annotations with them **[est]**. In every option,
  the indefinitely kept outcome records should live in our own store.
- I found no automatic session expiry in OpenCode **[src, search only]**. "Full transcripts
  expire" therefore needs a scheduled removal job, run after the outcome row is written.
- A second copy of transcripts in a backend roughly doubles transcript disk use **[est]**.
  I did not measure volume, so no option has a verified disk budget.

## Claude Code and Codex later

- Claude Code exports metrics and log events over OTLP, plus traces in beta; prompt and tool
  content are redacted unless enabled **[doc]** ([monitoring][cc]).
- Codex exports OTLP log events, traces and metrics through `[otel]` configuration, with
  prompts redacted by default **[doc]** ([advanced config][codex], [reference][codex-ref]).
- **[est]** Neither shares an attribute schema with OpenCode beyond partial `gen_ai.*`. An
  outcome store keyed by ticket attempt stays agent-neutral with one importer each, and an
  OTLP backend can be added beside it without rework.

## Recommendation

**[est]**

1. Start with the plain store: SQLite, an importer over OpenCode's API, and Datasette or an
   equivalent. It directly serves the first decision (model and prompt per role), handles
   late outcomes, costs almost nothing, and copies no transcripts.
2. Do not deploy a trace backend for that decision. To explain a bad run, open the session
   in OpenCode while its transcript is retained.
3. If cross-session timing views are later wanted, add VictoriaTraces behind native export.
4. If an LLM-aware trace and scoring UI is wanted, trial MLflow and Phoenix against a small
   plugin of our own on the V2 API, or native export (Phoenix via a collector). Native
   export alone shows no prompts or replies in either.

Main risks: we write and maintain the importer and views ourselves, and get no built-in eval
or comparison UI.

## Not verified

- Actual memory or disk use of any option.
- Trace boundaries, subagent linkage and log contents of OpenCode's native export.
- That any backend accepts OpenCode's export end to end.
- That the V1 MLflow and Phoenix plugins fail on 2.x (inferred, not run).
- Whether OpenCode's API exposes everything the outcome row needs.

[oc-docs]: https://github.com/anomalyco/opencode/blob/v2.6.6/services/site/src/docs/content/troubleshooting.mdx
[oc-migrate]: https://github.com/anomalyco/opencode/blob/v2.6.6/services/site/src/docs/content/migrate-v1.mdx
[oc-otlp]: https://github.com/anomalyco/opencode/blob/v2.6.6/packages/util/src/observability/otlp.ts
[oc-step]: https://github.com/anomalyco/opencode/blob/v2.6.6/packages/core/src/session/runner/step.ts
[oc-tool]: https://github.com/anomalyco/opencode/blob/v2.6.6/packages/core/src/tool.ts
[oc-shell]: https://github.com/anomalyco/opencode/blob/v2.6.6/packages/core/src/shell.ts
[oc-llm]: https://github.com/anomalyco/opencode/blob/v2.6.6/packages/core/src/session/runner/llm.ts
[oc-sql]: https://github.com/anomalyco/opencode/blob/v2.6.6/packages/core/src/session/sql.ts
[oc-api]: https://github.com/anomalyco/opencode/blob/v2.6.6/packages/protocol/src/groups/session.ts
[effect]: https://unpkg.com/effect@4.1.0/src/observability/OtlpExporter.ts
[effect-json]: https://unpkg.com/effect@4.1.0/src/observability/OtlpSerialization.ts
[lf-plugin]: https://github.com/langfuse/opencode-observability-plugin
[lf-doc]: https://langfuse.com/integrations/developer-tools/opencode
[lf-compose]: https://langfuse.com/self-hosting/deployment/docker-compose
[genai]: https://github.com/open-telemetry/semantic-conventions-genai
[genai-moved]: https://opentelemetry.io/docs/specs/semconv/gen-ai/
[genai-rel]: https://github.com/open-telemetry/semantic-conventions-genai/releases/tag/v0.1.0
[genai-agent]: https://github.com/open-telemetry/semantic-conventions-genai/blob/main/docs/gen-ai/invoke-agent.md
[px-traces]: https://github.com/Arize-ai/phoenix/blob/main/src/phoenix/server/api/routers/v1/traces.py
[px-conv]: https://github.com/Arize-ai/phoenix/blob/main/src/phoenix/trace/gen_ai/conversion.py
[px-sessions]: https://arize.com/docs/phoenix/tracing/llm-traces/sessions
[px-oc]: https://arize.com/docs/phoenix/integrations/coding-agents/opencode
[cht]: https://github.com/Arize-ai/coding-harness-tracing/blob/main/tracing/opencode/plugin/arize-tracing.ts
[px-docker]: https://arize.com/docs/phoenix/self-hosting/deployment-options/docker
[px-ret]: https://arize.com/docs/phoenix/settings/data-retention
[px-ann]: https://arize.com/docs/phoenix/tracing/llm-traces/how-to-annotate-traces
[px-lic]: https://arize.com/docs/phoenix/self-hosting/license
[ml-otlp]: https://mlflow.org/docs/latest/genai/tracing/opentelemetry/ingest/
[ml-otel]: https://github.com/mlflow/mlflow/blob/master/mlflow/server/otel_api.py
[ml-fb]: https://mlflow.org/docs/latest/genai/assessments/feedback/
[ml-oc]: https://github.com/mlflow/mlflow/blob/master/libs/typescript/integrations/opencode/package.json
[ml-srv]: https://mlflow.org/docs/latest/self-hosting/architecture/tracking-server/
[ml-del]: https://mlflow.org/docs/latest/genai/tracing/observe-with-traces/delete-traces/
[vt]: https://docs.victoriametrics.com/victoriatraces/
[vt-otlp]: https://docs.victoriametrics.com/victoriatraces/data-ingestion/opentelemetry/
[lgtm]: https://github.com/grafana/docker-otel-lgtm
[tempo]: https://grafana.com/docs/tempo/latest/configuration/
[datasette]: https://docs.datasette.io/en/stable/
[cc]: https://code.claude.com/docs/en/monitoring-usage
[codex]: https://learn.chatgpt.com/docs/config-file/config-advanced
[codex-ref]: https://learn.chatgpt.com/docs/config-file/config-reference

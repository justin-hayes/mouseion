# ADR 0212: NLP readiness and the standard gRPC health service

Status: **Accepted** · Date: 2026-12-25 · Author: Justin + OpenCode

Specified in [#4422](https://github.com/justin-hayes/mouseion/issues/4422) and
[#1130](https://github.com/justin-hayes/mouseion/issues/1130). Amends
[ADR 0209](0209-nlp-service-runs-models-in-a-stopped-process.md) §4.

## Context

ADR 0209 §4 ran the startup language check before the parent listened. That
made the `AnalyzerService` endpoint unreachable until every configured language
had been checked, and left no standard way for probes and clients to tell a
listening-but-checking parent from a ready one or a shutting-down one.

## Decision

The parent binds and listens before it checks the configured languages, so a
client can connect while the check runs. It exposes the standard gRPC health
service (`grpc.health.v1.Health`) alongside `mouseion.v1.AnalyzerService`.

- The empty health service name reports liveness and is `SERVING` as soon as
  the process listens.
- `mouseion.v1.AnalyzerService` reports readiness: it starts `NOT_SERVING`,
  becomes `SERVING` when the startup check finishes, and becomes `NOT_SERVING`
  during shutdown before the server stops. A shutdown request that races
  startup-check completion cannot publish `SERVING` after the request;
  shutdown wins and readiness is withdrawn.
- Until readiness is set, `Analyze` and `GetCapabilities` return `UNAVAILABLE`
  with a plain message. Calls after readiness continue with the existing
  contract.
- A configured language that fails its startup check only reports not ready in
  `GetCapabilities`; the service still becomes `SERVING`. A model process
  stopped for being idle does not change health status.
- The parent still runs the startup check for each configured language in
  turn, reading that language's capability from a short-lived model process and
  stopping it. "Ready" still means the check finished and its results are what
  `GetCapabilities` reports.

## Consequences

- Probes and clients see liveness as soon as the parent listens and readiness
  only after the startup check completes.
- Callers must wait for readiness or tolerate `UNAVAILABLE` while the check
  runs; the Go client already tolerates this.
- The parent still loads no models itself, and its model-process lifecycle,
  idle stop and failed-language reporting are otherwise unchanged.
- The earlier ordering in ADR 0209 §4 is superseded by this ADR; the rest of
  ADR 0209 remains in force.

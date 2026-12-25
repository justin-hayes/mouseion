# ADR 0209: The NLP service runs models in a process it stops when idle

Status: **Accepted; implementation follows [#4409](https://github.com/justin-hayes/mouseion/issues/4409)** · Date: 2026-12-24 · Author: Justin + OpenCode · §4 amended 2026-12-25 by [#1130](https://github.com/justin-hayes/mouseion/issues/1130)

Specified in [#4409](https://github.com/justin-hayes/mouseion/issues/4409).

Amends [ADR 0011](0011-grpc-go-python-transport.md) §1's sentence "It loads the
Stanza pipeline once and stays warm, serving analysis requests over gRPC — no
per-job process spawn". The service is still long-lived and still starts no
process per job, but its models now load on demand in one model process that is
stopped when idle (§1, §3). Relies on the rest of ADR 0011 for the gRPC
transport and the `AnalyzerService` contract, on
[ADR 0023](0023-nlp-capabilities.md) for the service's ownership of language
capabilities, and on [ADR 0073](0073-modern-greek-language-support.md)'s
"Offline provisioning of the accurate parser" for serving without network
access. Supersedes no other ADR.

## Context

The NLP service loads every configured language at startup and never releases
one. With the default four languages it holds about 3.6 GB for as long as it
runs, although it works only while a Book is being analysed. On a home server
that memory is taken from everything else, or swapped out: on the reference
deployment, 3.4 GB of it was in swap after 17 hours.

These measurements were taken in throwaway containers from the deployed NLP
image, with 8 CPUs and the production model volumes mounted read-only:

| Measurement | Result |
|---|---|
| Held while idle, four languages loaded | about 3.6 GB |
| Peak while analysing, one language loaded | 2.5–3.1 GB |
| Left after unloading models inside the server, after real work | 650–770 MB |
| A prototype parent process that loads no models | 42 MB |
| Delay before a first analysis after idle | about 7–8 seconds |

The delay assumes the model files are in the disk cache; a cold disk is slower.
For scale, one 100,000-character chunk takes 30–50 seconds to analyse.

## Decision

The NLP service becomes a small parent process that loads no models. When an
analysis arrives, it starts a **model process** for that language and forwards
the request. The model process stays up while work continues and is stopped
after five idle minutes, which returns all its memory to the system. The
service's address, contract, entry point and advertised languages stay the same.

### §1 A parent without models, and one model process

The service's existing entry point becomes the parent. It serves the existing
`AnalyzerService` on the existing address and imports neither Stanza, PyTorch
nor transformers. Models are loaded only in a model process: a freshly started
Python interpreter, not a fork, serving one language. The parent runs at most
one at a time.

### §2 The model process speaks the same contract

The model process is the analyzer server as it was before this ADR, configured
for one language and listening on a Unix socket in a private temporary directory
that the parent creates. It loads its language before it listens, and exits with
a non-zero status if loading fails. It turns Hugging Face offline mode on before
importing Stanza, as serving did before.

The parent forwards the `Analyze` request and response unchanged, and passes on
the model process's gRPC status and message. The parent's channel to the model
process has no message-size limit; the limits seen by the Go client do not
change.

### §3 Start, reuse, switch and idle stop

- `Analyze` calls run one at a time; others wait their turn. The analysis queue
  already has a single worker.
- A call reuses a live model process for its language. If another language is
  loaded, the parent stops that process first, then starts the new one.
- If the model process died between calls, the parent starts a new one.
- The idle limit counts from the end of the last `Analyze`. It never stops a
  process during a call. `GetCapabilities` does not reset it.
- `MOUSEION_NLP_IDLE_SECONDS` sets the limit: a positive integer, default
  `300`. Any other value stops startup with an error naming the variable.
  Compose passes it through.
- A process that has not become ready 300 seconds after starting is stopped, and
  the call fails. This limit is a constant.

### §4 Readiness is checked at startup

Amended 2026-12-25 by [#1130](https://github.com/justin-hayes/mouseion/issues/1130).

The parent binds and listens before it checks the configured languages, so a
client can connect while the check runs. It exposes the standard gRPC health
service (`grpc.health.v1.Health`). The empty service name reports liveness and
is `SERVING` as soon as the process listens. `mouseion.v1.AnalyzerService`
reports readiness: it starts `NOT_SERVING`, becomes `SERVING` when the startup
check finishes, and becomes `NOT_SERVING` during shutdown. Until readiness is
set, `Analyze` and `GetCapabilities` return `UNAVAILABLE`. A language that
failed its check, or a model process stopped for being idle, does not make the
service unready.

The parent starts a model process for each configured language in turn, reads
that language's capability from it with `GetCapabilities`, and stops it. A
language is ready only if this succeeds, so "ready" still means the models
loaded.

If the check fails, the language is reported not ready, with empty model
version, normalization identity and Native tag scheme, as before, and the other
languages are still checked. No model process is left running afterwards. The
parent then answers `GetCapabilities` from these results, including during an
analysis, until it restarts.

Checking four languages took about 35 seconds with model files in the disk
cache, against about 18 seconds of loading before. The Go application already
tolerates the service being unavailable while it starts.

The parent needs display names and supported features without Stanza. Names for
`de`, `el`, `fr` and `it` come from a table in the NLP package, with the same
values as before; any other configured code is shown as the code itself.

### §5 Failure, cancellation and shutdown

- If the model process dies during a call, that call fails with `INTERNAL` and a
  message giving the exit status. The parent does not retry it. The next call
  starts a new process.
- If the process cannot start or load, the call fails with `INTERNAL` and the
  readiness reported by `GetCapabilities` does not change.
- `Analyze` for a language that is not configured fails with
  `FAILED_PRECONDITION` and starts nothing.
- If the caller cancels or its deadline passes, the parent stops the model
  process, because Stanza cannot be interrupted mid-analysis. A call cancelled
  while waiting its turn starts nothing.
- Stopping means terminate, then kill after 5 seconds.
- On `SIGTERM` or `SIGINT` the parent stops accepting calls, stops the model
  process and exits.
- The model process holds a pipe from the parent and exits when it closes, so it
  does not outlive a killed parent.
- Model process output goes to the service's log. The parent logs each start and
  stop with the language and reason: idle, language switch, cancelled, startup
  check, shutdown or exit status.

### §6 Rejected alternatives

- **Unloading inside the server.** After real work it still held 650–770 MB,
  because PyTorch stays loaded and freed memory is only partly returned, even
  with `malloc_trim`.
- **Containers created from Go.** It would save only the parent's ~50 MB more.
  It needs the Docker socket in the web container, which gives a user-facing
  service root-equivalent access to the host. It also needs something else to
  answer `GetCapabilities`, and a second path for installs without Docker.
- **One idle process per language.** Peak memory would again grow with the
  number of languages.

## Consequences

- An idle service holds under 100 MiB instead of about 3.6 GB, and peak memory
  no longer grows with the number of configured languages.
- The first analysis after a quiet period, or after a change of language, waits
  for the models to load. The chunks of a long Book reuse one process, so it
  loads them once.
- Startup takes longer, because each language is loaded and stopped in turn.
- "Ready" describes the startup check. A language whose models break later stays
  advertised as ready, and its analyses fail, until the service restarts.
- The Go application, the protobuf contract and analysis output do not change.

## Related

- [ADR 0011: gRPC as the Go↔Python transport for the NLP service](0011-grpc-go-python-transport.md)
- [ADR 0023: NLP service owns language capabilities](0023-nlp-capabilities.md)
- [ADR 0073: Modern Greek language support](0073-modern-greek-language-support.md)

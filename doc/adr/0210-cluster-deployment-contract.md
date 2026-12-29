# ADR 0210: Mouseion's cluster deployment contract

Status: **Accepted; implementation follows [#4422](https://github.com/justin-hayes/mouseion/issues/4422); §1 amended by [ADR 0214](0214-every-merge-to-main-is-published.md)** · Date: 2026-12-25 · Author: Justin + OpenCode

Specified in [#4422](https://github.com/justin-hayes/mouseion/issues/4422) and
[#1131](https://github.com/justin-hayes/mouseion/issues/1131).

Amends [ADR 0201](0201-mouseion-is-served-over-https.md) §3: a cluster gateway
is another valid TLS proxy, and the Tailscale sidecar stays the Compose
deployment (§6). The rest of ADR 0201 is unchanged.

*Amended 2026-12-29 by [ADR 0214](0214-every-merge-to-main-is-published.md) §1:*
a main build shares one version for the chart and the images it builds, and may
point to an earlier web or NLP image by digest. This amends §1 below.

## Context

Mouseion could only be run by building it from a checkout with Compose. A
Kubernetes cluster needs published images, a chart, and a clear statement of
what Mouseion brings and what it expects to find. An operator who blocks
outgoing traffic by default also needs to know every connection Mouseion makes.

This ADR is that contract. It names no particular installation: addresses, host
names and Secret names belong to the platform that installs the chart. Compose
remains supported and does not change.

## Decision

### §1 Packages and versions

Mouseion is published as four packages in the GitHub container registry. All
are public, so downloading them needs no account.

| Package | Contents | Version |
|---|---|---|
| `ghcr.io/justin-hayes/mouseion/web` | Web server image | Release version |
| `ghcr.io/justin-hayes/mouseion/nlp` | NLP service image | Release version |
| `ghcr.io/justin-hayes/mouseion/chart` | Helm chart | Release version |
| `ghcr.io/justin-hayes/mouseion/dictionary` | Dictionary index, with its attribution and licence texts | `<index format>-<dump date>` |

- The release version is one SemVer version shared by `web`, `nlp` and `chart`.
  The Git tag is `v<SemVer>`; the image tags and the chart's `version` and
  `appVersion` are the same version without the `v`. Release SemVer excludes
  build metadata (`+...`), because that exact version is also the Docker image
  tag and the chart's `version` and `appVersion`, and neither Docker tags nor
  Helm versions accept `+`; numeric components have no leading zeros.
- The dictionary changes separately, so it has its own version and is published
  separately. It is optional.
- A published version never changes. The chart refers to every image by digest.

### §2 What the chart supplies and what the platform supplies

**The chart supplies** only Deployments and Services:

- One Deployment of one replica and one Service each for the web server and the
  NLP service.
- An init container in the NLP Pod that downloads the language models as
  user 10001, without root.
- Fixed security settings that meet Kubernetes' `restricted` level: a non-root
  user, a read-only root filesystem, no privilege escalation, all capabilities
  dropped, and the `RuntimeDefault` seccomp profile. These are not values, so an
  installation cannot weaken them.
- Startup, liveness and readiness probes.
- An optional read-only image volume holding the dictionary index. Without a
  dictionary digest, the volume and `MOUSEION_DICTIONARY_INDEX` are left out.

**The platform supplies**, and gives the chart as values where needed:

- the ServiceAccount;
- two existing storage claims, for the Stanza and Hugging Face model caches;
- the names and keys of existing Secrets holding the database password, the
  object store's secret key and, when the LLM provider is used, its API key;
- a ConfigMap holding the certificate authority that signed the database's and
  the object store's certificates;
- host aliases, where those servers' names are not in DNS;
- the public URL (`MOUSEION_PUBLIC_URL`) and the route and TLS proxy behind it
  (§6);
- PostgreSQL and an S3-compatible object store, both outside the chart;
- network policy, for which §3 is the source.

The chart creates no Secret, ConfigMap, storage claim, ServiceAccount, Role,
RoleBinding, Namespace, route or network policy. The chart's schema is the exact
list of values and rejects any other. The NLP part is
[#1132](https://github.com/justin-hayes/mouseion/issues/1132) and the web part
is [#4426](https://github.com/justin-hayes/mouseion/issues/4426).

### §3 Outbound connections

These are all the network connections that processes in the web and NLP images
open. "Turned on by" names the setting that enables the connection or chooses
its target.

**Web server**

| Purpose | Made by | Host and port | Turned on by |
|---|---|---|---|
| Learner data, corpus and River jobs, and migrations at startup | `internal/persistence`: `github.com/jackc/pgx/v5` with River's `riverpgxv5`; migrations also use `github.com/golang-migrate/migrate/v4` over `github.com/lib/pq` | From the URL; the chart always uses port 5432 | `MOUSEION_DATABASE_URL`, required |
| Stored files, and a bucket check at startup | `internal/objectstore`: `github.com/aws/aws-sdk-go-v2/service/s3`, path-style requests | From the endpoint URL; port 443 for `https` unless the URL names another | `MOUSEION_S3_ENDPOINT`, required, with `MOUSEION_S3_BUCKET`, `MOUSEION_S3_REGION`, `MOUSEION_S3_ACCESS_KEY_ID` and `MOUSEION_S3_SECRET_ACCESS_KEY` |
| Text analysis and language capabilities | `internal/analyzer`: `google.golang.org/grpc`, without TLS | The chart's NLP Service, port 50051 | Always on; `MOUSEION_NLP_ADDR` sets the target (code default `localhost:50051`) |
| Glosses, translations and Study material (optional) | `internal/enrichment`: Go `net/http` | From the base URL; by default `api.openai.com`, port 443 | `MOUSEION_LLM_ENABLED=true` with `MOUSEION_LLM_API_KEY` and `MOUSEION_LLM_MODEL`; `MOUSEION_LLM_BASE_URL` sets the target. A request is sent only if its pass has a recorded assessment |
| Pinned source and translation files for a Classical Book | `internal/analysis` through `internal/download`: Go `net/http`; addresses pinned in `internal/classical/layers.json` | `raw.githubusercontent.com`, port 443; `zenodo.org`, port 443 | No setting. Jobs started when a learner prepares a Classical Book make it |

- `AWS_CA_BUNDLE` makes the object store client trust the platform's certificate
  authority. It affects only the AWS SDK. `SSL_CERT_FILE` is not used, because it
  would change trust for every connection.
- Blocking the two Classical hosts for the web server makes preparing a new
  Classical Book fail and affects nothing else in it. The NLP init container
  needs `raw.githubusercontent.com` separately.
  `MOUSEION_ACQUISITION_TEMP_DIR` changes only where the download is staged.
- The image's `healthcheck` subcommand (`cmd/server`, Go `net/http`) requests
  `/healthz` on the loopback address and port of `MOUSEION_HTTP_ADDR`. It never
  leaves the container, and only Compose uses it.

**NLP image**

| Purpose | Made by | Host and port | Turned on by |
|---|---|---|---|
| Model download, only in the one-shot init container | `mouseion_nlp.provision`: `stanza.download` | `raw.githubusercontent.com`, port 443, for the model list; the Hugging Face hosts below for the files | `MOUSEION_NLP_WARM_LANGUAGES` chooses the languages; `STANZA_RESOURCES_DIR` is where models are kept |
| GreekBERT download, only in the one-shot init container | `mouseion_nlp.provision`: `huggingface_hub.snapshot_download` | The Hugging Face hosts below | `el` in `MOUSEION_NLP_WARM_LANGUAGES`; `HF_HOME` is where it is kept |
| Serving analysis | `mouseion_nlp.server` and `mouseion_nlp.model_process`: `grpc` over a Unix socket in a private temporary directory | None | Always on; no network connection |

- Both downloads go through `huggingface_hub` and its `hf_xet` transfer library.
  They start at `huggingface.co`, port 443, which sends the client on to Hugging
  Face's storage hosts, also on port 443. On 2026-12-25 these were
  `cas-server.xethub.hf.co` and `us.aws.cdn.hf.co`. Hugging Face chooses them and
  can change them, so a rule that allows only `huggingface.co` is not enough.
- The init container downloads only what the caches lack. If they are complete,
  it needs no network.
- The serving container makes no outbound network connection. The model process
  turns Hugging Face offline mode on and starts Stanza with downloads off
  ([ADR 0073](0073-modern-greek-language-support.md)).

Host names are looked up in DNS unless a host alias covers them, so a policy
that blocks outgoing traffic must also allow the cluster's DNS. Image pulls are
made by the node, not by these processes, and are not listed.

### §4 Production database and migrations

- Production connects with `sslmode=verify-full`, checking the server's
  certificate and host name against the platform's certificate authority
  (`sslrootcert`). The chart offers no weaker mode.
- Production sets `MOUSEION_DATABASE_MAX_CONNS=10`, which caps the web server's
  connection pool. River's job listener (`riverpgxv5`) takes one connection out
  of the pool and keeps it, so a connection limit on the database login must allow for more
  than ten.
- Migrations run inside the web server at startup, before it serves:
  `migrateAndOpenStore` in `cmd/server/main.go` calls `persistence.Migrate`,
  which applies the application's migrations and then River's. There is no
  separate migration job, so the web server's login must own the database.
- Kubernetes builds the database URL when the container starts, expanding the
  password from the existing Secret. The password never appears in the rendered
  chart or its values, and must be safe to use in a URL.

### §5 One web replica

One web replica runs at a time, and its Deployment uses the `Recreate` strategy:
on a Deployment update or upgrade, the old Pod stops before the new Pod starts.
Deleting one Pod by hand can briefly overlap a same-version replacement while
the old Pod terminates; that is safe because the replacement runs the same
schema version and migrations are idempotent no-ops. No chart mechanism is added
to lock across Pods.

The reason is that migrations run inside the web server (§4). With overlapping
Pods, a new version would change the schema while the old version was still
serving and running jobs against it. The lock that golang-migrate takes only
keeps two migration runs apart; it does not stop the old server from using a
schema it does not know.

The cost is a short interruption at each upgrade or restart, which is acceptable
for a private installation.

The NLP service also runs as one replica with `Recreate`. It holds its model
process and idle timer in its own process, and runs one analysis at a time
([ADR 0209](0209-nlp-service-runs-models-in-a-stopped-process.md) §1, §3).

### §6 A cluster gateway is another valid TLS proxy

ADR 0201 §2 already allows anything that ends TLS and forwards to the web server
over a private network. In a cluster, that is the platform's gateway, forwarding
to the web Service on port 8080. The Tailscale sidecar of ADR 0201 §3 stays the
Compose deployment; the chart does not include it.

The rest of ADR 0201 applies to both. `MOUSEION_PUBLIC_URL` names the `https://`
address, only the proxy should be able to reach the web server's port, and
Mouseion stays reachable only from the private network
([ADR 0009](0009-home-lab-auth-corpus-isolation.md) §4).

## Consequences

- An operator can write network policy from §3. A change that adds, removes or
  redirects an outbound connection must update §3.
- The platform keeps control of permissions, storage, secrets and routes, and
  must create them before installing the chart.
- Running more than one web replica would first need migrations to move out of
  the web server, and a new ADR.
- PostgreSQL and the object store are never bundled in the chart; their backups
  belong to whoever runs them.

## Related

- [ADR 0009](0009-home-lab-auth-corpus-isolation.md): private-network exposure.
- [ADR 0063](0063-stanza-models-on-volume.md): models live on a volume, not in
  the NLP image.
- [ADR 0199](0199-files-live-in-s3-compatible-object-storage.md): the object
  store and its private certificate authority.
- [ADR 0201](0201-mouseion-is-served-over-https.md): HTTPS and the TLS proxy;
  its §3 is amended here.
- [ADR 0209](0209-nlp-service-runs-models-in-a-stopped-process.md): the NLP
  parent and model processes.

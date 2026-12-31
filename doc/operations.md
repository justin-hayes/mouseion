# Operations Guide

How to run, configure, and maintain a Mouseion installation. For building and
testing the code, see the [development guide](development.md).

Mouseion is **four processes**: PostgreSQL, a single-node Garage S3-compatible
object store, the Python NLP gRPC service (Stanza), and the Go web server, which
also runs the River background workers. The reference Compose deployment adds a
Tailscale sidecar that serves it over HTTPS. The application is intended to be
reachable only over a private network such as a Tailscale tailnet
([ADR 0009](adr/0009-home-lab-auth-corpus-isolation.md),
[ADR 0201](adr/0201-mouseion-is-served-over-https.md)); do not expose it to the
public internet. [ADR 0210](adr/0210-cluster-deployment-contract.md) records how
Mouseion runs on a Kubernetes cluster: its packages, what the platform must
supply, and every outbound connection.

## Option A — Docker Compose

```sh
cp .env.example .env   # set MOUSEION_DB_PASSWORD, the S3 key pair, the Garage
                       # secrets, TS_AUTHKEY and MOUSEION_PUBLIC_URL
docker compose up -d --build
```

`MOUSEION_DB_PASSWORD`, `MOUSEION_S3_ACCESS_KEY_ID`,
`MOUSEION_S3_SECRET_ACCESS_KEY`, `GARAGE_RPC_SECRET` and `GARAGE_ADMIN_TOKEN`
have no defaults: Compose stops with a message naming the variable if one is
unset or empty, and nothing in the repository supplies them. Use letters and
digits only for the bundled database password: `db` passes it verbatim to
PostgreSQL. With the external PostgreSQL override, use a URL-safe password or
URL-encode it in `MOUSEION_DB_PASSWORD` and create the role with the decoded
password.

`TS_AUTHKEY` also has no default: Compose stops with a message naming the
variable if it is unset or empty. Create a non-ephemeral auth key in the tailnet
admin console after enabling MagicDNS and HTTPS certificates in the tailnet, and
put it in `.env`. Disable key expiry on the sidecar machine or tag it, so the
sidecar does not expire while offline. If the tailnet already has a machine
named `mouseion`, the sidecar joins as `mouseion-1`; set
`MOUSEION_PUBLIC_URL=https://mouseion.<tailnet>.ts.net` to the hostname it
actually received, so Mouseion knows the address it is reached at.

Compose starts:

- `db` — PostgreSQL 19 with a named volume
- `garage` — a single-node Garage S3-compatible object store with
  `replication_factor = 1`, no published ports, and named `garage-meta` and
  `garage-data` volumes. Its access key from `.env` and the `mouseion` bucket
  come from Garage's idempotent single-node default setup, so restarts and
  re-creates need no manual step.
- `garage-init` — a one-shot service that waits for Garage's S3 API and the
  `mouseion` bucket to accept the configured key, following the `nlp-init`
  pattern
- `nlp-init` — a one-shot provisioner that downloads the configured Stanza
  models into the named `stanza-data` volume
- `nlp` — the Stanza gRPC service on `:50051`, started only after provisioning
  succeeds. It listens first, exposes the standard gRPC health service (the
  empty name for liveness, `mouseion.v1.AnalyzerService` for readiness), and
  checks each configured language's capability in a model process; readiness
  reports when that check completes and `Analyze`/`GetCapabilities` return
  `UNAVAILABLE` until then
- `web` — the Go server on plain HTTP `:8080` inside the compose network; it
  publishes no host port and starts only after `garage-init` completes
  successfully.
- `tailscale` — the official Tailscale image, joining the tailnet as `mouseion`
  with state on the named `tailscale-state` volume, serving HTTPS on 443 with
  `tailscale serve` and proxying to `web:8080` over the compose network (no
  Funnel; the tailnet stays the only way in). `tailscale/serve.json` has no
  `AllowFunnel` key: Tailscale treats any entry there, even one set to `false`,
  as intent to use Funnel and publishes public DNS records for the name that
  point at its Funnel relays. A device off the tailnet then reaches a relay the
  sidecar rejects, which browsers report as a reset connection
  (`PR_END_OF_FILE_ERROR`), instead of failing to resolve the name.

Open `https://mouseion.<tailnet>.ts.net`. A fresh installation presents
first-account onboarding; afterwards, learners sign in with existing accounts.
There is no administrator role and no public-registration setting
([ADR 0024](adr/0024-learner-owned-catalogs-no-admin.md)).

### External PostgreSQL

The default stack includes PostgreSQL in the `db` service. To use a PostgreSQL
server outside the stack, keep `compose.yaml` and select the override:

```sh
# in .env, or pass -f compose.yaml -f compose.external-db.yaml to every command
COMPOSE_FILE=compose.yaml:compose.external-db.yaml
```

`compose.external-db.yaml` resets the `db` service and `db-data` volume and
connects `web` to the external server over verified TLS. It requires four
settings; `docker compose config` fails naming any that is missing or empty:

- `MOUSEION_DB_HOST` — the server's DNS name, used in the database URL and in
  `extra_hosts`. It must match the server certificate's DNS name because the
  URL uses `sslmode=verify-full`.
- `MOUSEION_DB_ADDRESS` — the server's IP address, mapped to
  `MOUSEION_DB_HOST` in `web`'s `/etc/hosts`.
- `MOUSEION_DB_PASSWORD` — the password for user `mouseion`. It is embedded
  unescaped in the database URL: use a URL-safe password (letters and digits
  only), or URL-encode the password used to create the external role.
- `MOUSEION_DB_CA_FILE` — host path to the PEM CA certificate that signed the
  server certificate, bind-mounted read-only at `/etc/mouseion/db-ca.crt`. The
  `web` container runs as a non-root user, so the file must be readable by that
  user (for example `chmod 644`).

The URL connects to port 5432 and database `mouseion` as login `mouseion` on
the server. Create the login as a non-superuser that owns the database:

```sql
CREATE ROLE mouseion LOGIN NOSUPERUSER PASSWORD 'use-a-url-safe-password';
CREATE DATABASE mouseion OWNER mouseion;
```

The login needs no superuser rights: it owns `mouseion` and runs the embedded
migrations. On a shared server, set `MOUSEION_DATABASE_MAX_CONNS` to cap the
`web` connection pool (see Configuration). The external server's operator owns
its backups; the bundled `db-data` volume backup applies only to the default
`db`.

#### Moving an existing database to an external server

1. Stop the web server so no writes occur:

   ```sh
   docker compose stop web
   ```

2. Dump the bundled database in custom format:

   ```sh
   docker compose exec -T db \
     pg_dump -U mouseion -d mouseion -Fc > mouseion.dump
   ```

3. Create the non-superuser `mouseion` role and `mouseion` database on the
   external server (above), then restore the dump as that owner over verified
   TLS:

   ```sh
   PGSSLMODE=verify-full PGSSLROOTCERT=<ca-file> \
     pg_restore --no-owner --no-privileges --exit-on-error \
     -h <external-host> -U mouseion -d mouseion < mouseion.dump
   ```

4. Compare exact row counts in the bundled and external databases, including
   River's tables, and confirm they agree. Run this query in both `psql`
   sessions:

   ```sql
   SELECT schemaname, relname,
          (xpath('/row/c/text()',
            query_to_xml(format('SELECT count(*) AS c FROM %I.%I', schemaname, relname),
                         false, true, '')))[1]::text::bigint AS rows
   FROM pg_stat_user_tables
   ORDER BY schemaname, relname;
   ```

5. Add the four external settings and `COMPOSE_FILE` to `.env`, then start
   `web` and the stack against the external server, removing the now-orphaned
   bundled `db` container:

   ```sh
   docker compose up -d --remove-orphans
   ```

   `--remove-orphans` removes only the old `db` container, not the `db-data`
   volume (never use `docker compose down -v`). Keep the bundled `db-data`
   volume until the external server has been in use and backed up.

### External S3 store

The default stack includes a single-node Garage in the `garage` service. To
keep Mouseion's files in an S3-compatible store outside the stack, over
verified TLS, keep `compose.yaml` and select the override:

```sh
# in .env, or pass -f compose.yaml -f compose.external-s3.yaml to every command
COMPOSE_FILE=compose.yaml:compose.external-s3.yaml
```

`compose.external-s3.yaml` resets the `garage` and `garage-init` services and
the `garage-data` and `garage-meta` volumes, and connects `web` to the external
store over verified TLS. It requires three settings; `docker compose config`
fails naming any that is missing or empty:

- `MOUSEION_S3_HOST` — the store's DNS name, used in the endpoint URL and in
  `extra_hosts`. It must match the store certificate's DNS name.
- `MOUSEION_S3_ADDRESS` — the store's IP address, mapped to `MOUSEION_S3_HOST`
  in `web`'s `/etc/hosts`.
- `MOUSEION_S3_CA_FILE` — host path to the PEM CA certificate that signed the
  store certificate, bind-mounted read-only at `/etc/mouseion/s3-ca.crt`. The
  `web` container runs as a non-root user, so the file must be readable by that
  user (for example `chmod 644`).

The overlay sets `MOUSEION_S3_ENDPOINT` to `https://$MOUSEION_S3_HOST`, so an
`MOUSEION_S3_ENDPOINT` value in `.env` is ignored. `MOUSEION_S3_BUCKET`,
`MOUSEION_S3_REGION`, `MOUSEION_S3_ACCESS_KEY_ID` and
`MOUSEION_S3_SECRET_ACCESS_KEY` still apply. The bucket must already exist, and
the key needs read, write, list and delete permission on it (the orphan sweep
lists and deletes objects). `web` passes the CA to the AWS SDK through
`AWS_CA_BUNDLE`; do not replace it with `SSL_CERT_FILE`, which would change
trust for every connection the container makes.

With both overrides, list this one **last**:

```sh
COMPOSE_FILE=compose.yaml:compose.external-db.yaml:compose.external-s3.yaml
```

The other order fails, because the database overlay replaces `web`'s whole
`depends_on` list. `GARAGE_RPC_SECRET` and `GARAGE_ADMIN_TOKEN` must still be
set to any non-empty value, because Compose reads the base file first even when
the overlay removes the Garage services. The external store's operator owns its
backups; the bundled `garage-data` and `garage-meta` backups apply only to the
default Garage.

#### Moving existing files to an external store

1. Stop `web` so no writes reach the bundled Garage:

   ```sh
   docker compose stop web
   ```

2. Copy the bucket to the external store, preserving the keys, and verify each
   object's content hash against its key.

3. Add the three external settings, the bucket, region and key settings, and
   `COMPOSE_FILE` to `.env`.

4. Start the stack against the external store:

   ```sh
   docker compose up -d
   ```

   The old `garage` and `garage-init` containers become orphans and their
   volumes remain. Avoid `--remove-orphans` and never use `docker compose down
   -v` until the old copy is no longer needed, so the bundled files can be
   recovered if the copy is incomplete.

## Option B — run the processes manually

```sh
# 1. PostgreSQL (any running instance; create a database)
createdb mouseion
export MOUSEION_DATABASE_URL="postgres://postgres@localhost:5432/mouseion?sslmode=disable"

# 2. S3-compatible object store (for example Garage). Create the mouseion
# bucket and grant the configured key read and write, then export:
export MOUSEION_S3_ENDPOINT=http://localhost:3900
export MOUSEION_S3_BUCKET=mouseion
export MOUSEION_S3_REGION=garage
export MOUSEION_S3_ACCESS_KEY_ID=GK0123456789abcdef01234567
export MOUSEION_S3_SECRET_ACCESS_KEY=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef

# 3. Python NLP gRPC service (separate terminal)
export PYTHONPATH=nlp/src:gen/python
# Provision the configured languages and full processor set into a persistent
# local directory. The marker makes reruns idempotent and refreshes on upgrades.
export STANZA_RESOURCES_DIR="$PWD/.stanza_resources"
export HF_HOME="$PWD/.huggingface"
export MOUSEION_NLP_WARM_LANGUAGES=de,it,el,fr
.venv/bin/python -m mouseion_nlp.provision
# Start only after provisioning succeeds. The server listens first, then checks
# each configured language in a short-lived model process; readiness reports
# when that check completes and calls return UNAVAILABLE until then.
.venv/bin/python -m mouseion_nlp.server

# 4. Go web server (separate terminal) — runs migrations, checks the bucket, starts River
GO_BIN_DIR="$(go env GOBIN 2>/dev/null)"
[ -n "$GO_BIN_DIR" ] || GO_BIN_DIR="$(go env GOPATH)/bin"
export PATH="$PATH:$GO_BIN_DIR:/usr/local/go/bin"
make dev
```

Then open `http://localhost:8080`. This manual setup is for local development
on `localhost`; a tailnet deployment requires a TLS proxy in front and an
`https://` `MOUSEION_PUBLIC_URL` (ADR 0201 §1–2). Mouseion itself terminates
no TLS, and there is no plain-HTTP listener on the tailnet. The Python
environment is created by `make setup`; see the
[development guide](development.md).

## Published releases

Each release is published to the GitHub Container Registry under
`ghcr.io/justin-hayes/mouseion`
([ADR 0210](adr/0210-cluster-deployment-contract.md) §1):

| Package | Contents | Version |
| --- | --- | --- |
| `ghcr.io/justin-hayes/mouseion/web` | Web server image | Release version |
| `ghcr.io/justin-hayes/mouseion/nlp` | NLP service image | Release version |
| `ghcr.io/justin-hayes/mouseion/chart` | Helm chart | Release version |
| `ghcr.io/justin-hayes/mouseion/dictionary` | Dictionary index with its attribution and licence texts | `<index format>-<dump date>` |

The `web`, `nlp` and `chart` packages share one SemVer release version. The
dictionary changes separately and has its own version.

Pushing a version tag `v<SemVer>` runs the release workflow. Releasable tags
are registry-safe SemVer without build metadata: `v<major>.<minor>.<patch>`
with optional prerelease identifiers, no leading zeros on numeric components,
and no `+` build metadata, because Docker tags and the chart
`version`/`appVersion` share the exact version without the leading `v`. The
`0.0.0-main.` namespace is reserved for main builds (ADR 0214 §1), so the
workflow rejects any release tag whose version begins `0.0.0-main.`. The
workflow validates the tag, logs Docker in to `ghcr.io`, installs the locked
tools, and calls [`tools/publish-packages.sh`](../tools/publish-packages.sh)
with the version without the leading `v`. That shared script refuses a version
that already exists in any of the three packages (`web`, `nlp` or `chart`)
through the authenticated GHCR tag check (which fails closed on malformed or
unexpected registry responses), builds both images for `linux/amd64`, runs
`make container-smoke` against those built images, and pushes both images. Only
the workflow's `publish` job may write packages or release contents.

The script writes the release version (without the leading `v`) into the
chart's `version` and `appVersion`, writes both pushed image digests into the
chart's default values, runs `make chart-check`, renders the chart with
[`tools/chart-fixtures/inherit-values.yaml`](../tools/chart-fixtures/inherit-values.yaml)
to assert it carries exactly those two digests, packages it as
`chart-<version>.tgz` and pushes it to `oci://ghcr.io/justin-hayes/mouseion`.
The chart is pulled as `oci://ghcr.io/justin-hayes/mouseion/chart --version
<version>`. The script returns `web_digest`, `nlp_digest` and `chart_digest` to
the workflow, which then discovers the current dictionary digest and creates or
updates the GitHub Release titled `Mouseion <tag>`. The release records the
chart digest and, when a tagged dictionary package version exists, the most
recently updated dictionary version's digest under `## Dictionary` (versions
without a `<index format>-<dump date>` tag are ignored), alongside `## Images`
and `## Chart`. The workspace chart edits are never committed. The images and
chart are tagged with the release version without the leading `v`.

A final `verify` job has no GitHub token permissions: it anonymously clones the
tagged public repository for the locked tools, then calls
[`tools/verify-published-chart.sh`](../tools/verify-published-chart.sh) with the
version and both digests. That shared script pulls the published chart
anonymously with an empty Docker configuration and renders it with the same
inherit-values fixture to assert its version, `appVersion` and exactly the two
image digests recorded in the release. Anonymous download therefore requires
the packages to be public.

No `latest` tag is published. A published version is never overwritten: fix a
bad release by publishing a new version.

The first publication creates each package as private. GitHub Container
Registry cannot change package visibility from the workflow; the operator makes
each package public once in its package settings, including the `chart`
package before the `verify` job's anonymous pull can succeed. Public packages
are required for anonymous pulls by digest or chart version.

### Main builds

Every push to `main` that changes what runs also runs the main-build workflow
([ADR 0214](adr/0214-every-merge-to-main-is-published.md) §1–§3), and it can be
dispatched by hand for `main` only. Runs are serial and never cancelled in
progress. It publishes a **main build** with version
`0.0.0-main.<run number>.<run attempt>`, shared by the chart and the images
that run builds; an image whose inputs did not change keeps its earlier digest
in the chart. The plan compares the merged commit with the newest main build's
commit annotation, or with the last release until a main build exists. Every
qualifying run tests the merged commit (unit, NLP and integration tests, chart
checks and the chart cluster test, and the container smoke test before any
push), refuses an existing version, and only its `publish` job may write
packages. A rerun of failed jobs computes its version from the current attempt
and recomputes the plan against the newest published chart in the `publish`
job, so it never reuses an earlier attempt's version or plan; if the merged
commit is already published, that job pushes nothing and verification is
skipped. A final job with no permissions clones the merged commit anonymously
and verifies the published chart. Main builds create no GitHub Release and
publish no `latest` tag.

After a published build is verified, a last job starts the platform's updater.
It sends a start signal to a Healthchecks.io check, then dispatches
`update-mouseion.yml` in `alexandria-platform`, trying 3 times. A failed signal
does not stop the dispatch, but the job fails. The job uses the environment
`platform-start`, limited to `main`, which holds the secrets
`PLATFORM_STARTER_APP_PRIVATE_KEY` and `PLATFORM_UPDATE_HEALTHCHECKS_URL` and
the variable `PLATFORM_STARTER_APP_ID`. No other job may use it. The App and
the alert are covered by the
[`alexandria-infra` runbook](https://github.com/justin-hayes/alexandria-infra/blob/main/docs/platform/mouseion-starter-app.md).

`0.0.0-main` versions are not releases. They exist for the cluster's automatic
deployment and a main build may point to an earlier web or NLP image by
digest; self-hosters can ignore them and keep installing tagged releases.

To find the commit a running main build was made from, read the chart's
`io.github.justin-hayes.mouseion/commit` annotation (with no credentials):

```sh
helm show chart oci://ghcr.io/justin-hayes/mouseion/chart --version <version>
```

The chart also carries `io.github.justin-hayes.mouseion/app-migrations` (the
number of `migrations/*.up.sql` files) and
`io.github.justin-hayes.mouseion/river-version` (the River module version in
`go.mod`), which show whether moving between two versions adds migrations.
Release charts have none of these annotations. Each image a main-build run
builds also carries the label `org.opencontainers.image.revision` with its own
commit, so an image reused from an earlier main build can be traced through
its digest.

### Cluster chart values

The chart in [`deploy/chart`](../deploy/chart) and the published
`oci://ghcr.io/justin-hayes/mouseion/chart` package run the web server and the
NLP service as one-replica Deployments with their Services, and create nothing
else; the platform supplies the ServiceAccount, cache claims, Secrets, CA
ConfigMap, host aliases, PostgreSQL, object store and route
([ADR 0210](adr/0210-cluster-deployment-contract.md) §2). Its strict schema
rejects every value it does not define, including any password placed in
values.

- `serviceAccountName` names the platform ServiceAccount; both Pods disable
  ServiceAccount token automounting.
- `nlp.image.digest` and `web.image.digest` select the images by `sha256`
  digest. `nlp.languages`, `nlp.idleSeconds`, `nlp.resources` and the
  `nlp.stanzaClaimName`/`nlp.huggingfaceClaimName` existing claims configure
  the NLP Deployment and its model-download init container.
- `web.publicUrl` is the absolute `https://` address Mouseion is reached at
  (with a host and no path, query or fragment; a trailing `/` is allowed) and
  becomes `MOUSEION_PUBLIC_URL`. The schema rejects `http://` and malformed
  values. `web.hostAliases` maps database and object-store host names to
  addresses when they are not in DNS.
- `web.caConfigMapName` names an existing ConfigMap with a `ca.crt` key,
  mounted read-only at `/etc/mouseion/ca/ca.crt`. The database URL uses
  `sslmode=verify-full` with that `sslrootcert` and port 5432, and sets
  `MOUSEION_DATABASE_MAX_CONNS=10`. The object store client trusts the same
  certificate authority through `AWS_CA_BUNDLE` (never `SSL_CERT_FILE`).
- `web.database.host`, `name` and `user`, with the name and key of an existing
  Secret holding the password, build the database URL at container start by
  expanding the Secret-backed password; the password appears in no value or
  rendered manifest. The schema restricts `host` to letters, digits, dots and
  hyphens, and `user`/`name` to a leading letter, digit or underscore followed
  by letters, digits, underscores, dots and hyphens, so they cannot inject URI
  delimiters; the URL always carries `sslmode=verify-full`.
- `web.objectStore.endpoint`, `bucket`, `region` and `accessKeyId`, with the
  name and key of an existing Secret holding the secret access key, configure
  `MOUSEION_S3_*`.
- `web.llm` is off by default. When enabled it requires `model` and the name
  and key of an existing Secret holding the API key, and maps the optional
  base URL, timeout, reasoning settings and Idiom-card languages.
- `dictionary.image.digest` is optional. When set, the dictionary image is
  mounted read-only at `/opt/mouseion/dictionary` and
  `MOUSEION_DICTIONARY_INDEX` points at
  `/opt/mouseion/dictionary/dictionary-index.sqlite`; when empty both are
  omitted. The chart cluster test (`make chart-cluster-test`) builds a scratch
  dictionary image from a tiny synthetic index and verifies the web Pod loads
  it.

The web server runs migrations at startup, so its Deployment replaces the old
Pod rather than overlapping replicas; `/healthz` is the startup and liveness
probe and `/readyz` is the readiness probe (ADR 0210 §4–5).

## Configuration

Compose reads these from `.env`; see [`.env.example`](../.env.example).

| Variable | Purpose |
| --- | --- |
| `MOUSEION_DATABASE_URL` | PostgreSQL connection string (required). |
| `MOUSEION_DATABASE_MAX_CONNS` | Optional cap on the web server's PostgreSQL connection pool: a whole number from 2 to 1000. Unset or blank keeps pgx's default (the greater of 4 and the CPU count). Compose forwards it to `web`. It is a setting rather than a `pool_max_conns` URL parameter because startup migrations hand the same URL to lib/pq, which would send that parameter to the server. |
| `MOUSEION_DB_PASSWORD` | Compose only, required: the PostgreSQL password for user `mouseion`, shared by `db` and `web` (and embedded in the external database URL when `compose.external-db.yaml` is used). Compose refuses to start when it is unset or empty. Use letters and digits only for the bundled `db`; with the external server, URL-encode the value in the URL if needed and create the role with the decoded password. |
| `MOUSEION_DB_HOST` | Compose only with `compose.external-db.yaml`, required: the external PostgreSQL server's DNS name, used in the database URL and mapped from `MOUSEION_DB_ADDRESS` via `extra_hosts`. It must match the server certificate's DNS name. |
| `MOUSEION_DB_ADDRESS` | Compose only with `compose.external-db.yaml`, required: the external PostgreSQL server's IP address, mapped to `MOUSEION_DB_HOST` inside `web`. |
| `MOUSEION_DB_CA_FILE` | Compose only with `compose.external-db.yaml`, required: host path to the PEM CA certificate for the external server, bind-mounted read-only at `/etc/mouseion/db-ca.crt`. Must be readable by the container's non-root user. |
| `MOUSEION_DB_SHARED_BUFFERS` | Compose only: PostgreSQL's `shared_buffers` setting (`-c shared_buffers=…`) for the `db` service; defaults to `2GB`. |
| `MOUSEION_DB_EFFECTIVE_CACHE_SIZE` | Compose only: PostgreSQL's `effective_cache_size` setting (`-c effective_cache_size=…`) for the `db` service; defaults to `8GB`. |
| `MOUSEION_DB_SHM_SIZE` | Compose only: the `db` service's `shm_size` (the container's `/dev/shm`, PostgreSQL's dynamic shared memory); defaults to `1g` (1 GiB). |
| `TS_AUTHKEY` | Compose only, required for the Tailscale sidecar: a tailnet auth key. Compose refuses to start when it is unset or empty. The tailnet must have MagicDNS and HTTPS certificates enabled. |
| `MOUSEION_HTTP_ADDR` | Web listen address; defaults to `:8080`. |
| `MOUSEION_PUBLIC_URL` | Absolute `http` or `https` URL naming the address Mouseion is reached at, e.g. `https://mouseion.<tailnet>.ts.net`; optional. Must have a host and no credential, path, query or fragment (a trailing `/` is allowed). With `https://`, session, CSRF and theme cookies are `Secure` and `__Host-` prefixed, every response carries HSTS (`Strict-Transport-Security: max-age=31536000`), and the Devices page shows addresses on this origin. When unset or `http://`, addresses come from the request and no HTTPS hardening is applied (ADR 0201 §4–5). A set value that does not parse stops startup. |
| `MOUSEION_REQUEST_TIMING` | Opt-in request timing log; unset or `off` installs nothing. `summary` logs one `mouseion: request METHOD PATH status=… total=… db=… queries=… slowest=… repeats=…` line per HTTP request (static files and the exact health paths `/healthz` and `/readyz` are skipped; only the `answer` and `run` query parameters are logged). `queries` adds one line per database query (name, duration, rows). Query arguments are never logged. The value is matched ignoring case and surrounding whitespace, and a blank value means off. Any other value stops startup. While timing is on, the wrapper that captures the response status hides net/http's unexported hook that `http.MaxBytesReader` uses to close an HTTP/1 connection after an oversized body; the size limit still applies, so use timing as a diagnostic and turn it off afterwards. Compose does not forward it: add it to the `web` service environment to use it there. |
| `MOUSEION_ACQUISITION_TEMP_DIR` | Directory where a Classical catalog download streams its source EPUB before ingest; must already exist. Calibre pushes hold the uploaded EPUB in memory within their 100 MiB cap and need no temporary file. Empty uses the system temporary directory (`/tmp` in the images). Allow up to 512 MiB free per concurrent acquisition (see below). |
| `MOUSEION_S3_ENDPOINT` | S3-compatible store base URL, including scheme (required). Compose defaults to `http://garage:3900`. |
| `MOUSEION_S3_BUCKET` | Bucket holding every stored file (required). Compose defaults to `mouseion`. |
| `MOUSEION_S3_REGION` | S3 signing region (required); must match the store's configured region (`garage` for the Compose Garage). Compose defaults to `garage`. |
| `MOUSEION_S3_ACCESS_KEY_ID` | S3 access key ID (required). For Garage, use `GK` followed by 24 lowercase hex characters (`openssl rand -hex 12`). Compose passes it to Garage as `GARAGE_DEFAULT_ACCESS_KEY`. |
| `MOUSEION_S3_SECRET_ACCESS_KEY` | S3 secret access key (required); for Garage, 64 lowercase hex characters (`openssl rand -hex 32`). Compose passes it to Garage as `GARAGE_DEFAULT_SECRET_KEY`. |
| `MOUSEION_S3_HOST` | Compose only with `compose.external-s3.yaml`, required: the external S3-compatible store's DNS name, used in the endpoint URL and mapped from `MOUSEION_S3_ADDRESS` via `extra_hosts`. It must match the store certificate's DNS name. |
| `MOUSEION_S3_ADDRESS` | Compose only with `compose.external-s3.yaml`, required: the external store's IP address, mapped to `MOUSEION_S3_HOST` inside `web`. |
| `MOUSEION_S3_CA_FILE` | Compose only with `compose.external-s3.yaml`, required: host path to the PEM CA certificate for the external store, bind-mounted read-only at `/etc/mouseion/s3-ca.crt` and passed to the AWS SDK as `AWS_CA_BUNDLE`. Must be readable by the container's non-root user. |
| `GARAGE_RPC_SECRET` | Compose only, required: Garage's 32-byte hex RPC secret (`openssl rand -hex 32`). Keep it stable in `.env` across re-creates. Must stay non-empty with `compose.external-s3.yaml`, because Compose reads the base file first. |
| `GARAGE_ADMIN_TOKEN` | Compose only, required: Garage's 32-byte hex admin API token (`openssl rand -hex 32`), used by Garage's health check. Keep it stable in `.env` across re-creates. Must stay non-empty with `compose.external-s3.yaml`, because Compose reads the base file first. |
| `MOUSEION_NLP_ADDR` | Address of the NLP gRPC service; defaults to `localhost:50051`. |
| `MOUSEION_NLP_IDLE_SECONDS` | How long the NLP service keeps a model process loaded after the last analysis, in seconds: a positive whole number, default `300` (five minutes). Any other value, including empty, stops startup with an error naming the variable. Compose forwards it to `nlp`. |
| `MOUSEION_NLP_WARM_LANGUAGES` | Comma-separated languages to provision, check at startup, and advertise (see below). The singular `MOUSEION_NLP_WARM_LANGUAGE` remains supported. |
| `MOUSEION_ANALYSIS_JOB_TIMEOUT` | Maximum duration of one analysis job. |
| `MOUSEION_DICTIONARY_INDEX` | Path to the optional read-only dictionary index (see below). |
| `MOUSEION_DICTIONARY_HOST_DIR` | Compose only: host directory bind-mounted read-only at `/opt/mouseion/dictionary`. |
| `MOUSEION_LLM_ENABLED` | `true` enables the OpenAI-compatible provider; also requires `MOUSEION_LLM_API_KEY` and `MOUSEION_LLM_MODEL`. |
| `MOUSEION_LLM_BASE_URL` | OpenAI-compatible API root; defaults to `https://api.openai.com/v1`. |
| `MOUSEION_LLM_TIMEOUT` | Positive Go duration; defaults to `30s`. |
| `MOUSEION_LLM_REASONING_EFFORT` | `low`, `medium`, or `high`; defaults to `low`. |
| `MOUSEION_LLM_IDIOM_REASONING_EFFORT` | Optional `low`, `medium`, or `high` for idiom-card requests only; unset uses `MOUSEION_LLM_REASONING_EFFORT`. |
| `MOUSEION_LLM_SUPPORTS_REASONING_EFFORT` | `true` only when a custom endpoint and model accept `reasoning_effort`. |
| `MOUSEION_IDIOM_CARD_LANGUAGES` | Comma-separated per-language Idiom switch for Study; empty by default. A language may appear only after its review report is committed and its provider payload assessment is recorded (ADR 0114, ADR 0137). |

Reading and analysis work without an LLM. Preparing Study material requires
the configured provider: each word receives a contextual English gloss grounded
in dictionary evidence and the source sentence
([ADR 0079](adr/0079-contextual-glosses-require-llm.md)). Without a provider,
Study material is unavailable rather than silently degraded.

### Health endpoints

`GET /healthz` is the liveness endpoint. It answers 200 with `ok` as soon as the
HTTP server is listening and probes no dependency. The image's `healthcheck`
subcommand and Compose's health check continue to probe it.

`GET /readyz` is the readiness endpoint. It answers 200 with `ok` only after
startup has finished and while the PostgreSQL database answers a ping within one
second. Otherwise it answers 503 with a plain reason: `starting` before startup
finishes, `shutting down` once shutdown begins (before the HTTP server drains),
or `database unavailable` when the ping fails or times out. It does not check
the NLP service or the object store.

### Collecting request timing

Request timing is opt-in (`MOUSEION_REQUEST_TIMING`; see the table above) and
Compose does not forward it. To turn it on under Compose, add it to the `web`
service environment, for example in a local override file:

```yaml
services:
  web:
    environment:
      MOUSEION_REQUEST_TIMING: summary
```

Apply it with `docker compose up -d`, use Mouseion, then save the container's
log to a dated file **before any `docker compose up` that recreates `web`**,
because Docker removes a container's log when it recreates the container:

```sh
docker compose logs --no-color web > "mouseion-timing-$(date +%F).log"
grep 'mouseion: ' "mouseion-timing-$(date +%F).log"
```

The `web` service keeps its json-file log at up to 50 MB per file and five
files, so timing can stay on without filling the disk; the exact health paths
`/healthz` and `/readyz` and static files are skipped. Remove the setting and
recreate `web` after saving the log to turn timing off, and note the diagnostic
caveats in the
`MOUSEION_REQUEST_TIMING` row above.

### Object storage

Every file Mouseion keeps lives in one S3-compatible bucket, one prefix per
kind (`library-files/`, `sources/`, `covers/`), with each object's key below
its prefix the SHA-256 of its bytes
([ADR 0199](adr/0199-files-live-in-s3-compatible-object-storage.md)). Compose
runs a single-node Garage (`dxflrs/garage:v2.6.0`, `replication_factor = 1`)
with no published ports, so only Mouseion can reach it. Its configuration is
the repository's `garage.toml`; its metadata and data live in the
`garage-meta` and `garage-data` named volumes.

Garage's single-node mode creates the layout, imports the access key from
`.env`, creates the `mouseion` bucket and grants the key read and write
permission from `GARAGE_DEFAULT_ACCESS_KEY`, `GARAGE_DEFAULT_SECRET_KEY` and
`GARAGE_DEFAULT_BUCKET`. That setup is safe to repeat, so `docker compose up`,
a second `up` and a re-create (`docker compose up --force-recreate`) all
succeed without a manual step. `garage-init` runs `wait-s3`, which waits for
the bucket to accept the configured key; `web` starts only after it exits 0.

Keep the key pair and Garage's internal secrets in `.env` stable across
restarts and re-creates. Garage stores the default key in `garage-meta` and
refuses to start if `GARAGE_DEFAULT_SECRET_KEY` changes for a key ID that
already exists there; to rotate the access key, create a new key instead, or
start with fresh `garage-meta` and `garage-data` volumes.

The five `MOUSEION_S3_*` settings are plain configuration: point them at your
own S3-compatible store (for example, RustFS or an infrastructure store). To
move existing files, stop `web`, copy the bucket and verify it, then switch the
settings and start `web`; Compose deployments can select
`compose.external-s3.yaml` (see "External S3 store"). The store uses only the
portable S3 API
(PutObject, GetObject, HeadObject, HeadBucket, DeleteObject and ListObjectsV2)
with path-style addressing; it configures no versioning, object lock,
lifecycle rules or presigned URLs. When pointing at Compose's Garage,
`MOUSEION_S3_REGION` must match `s3_region` in `garage.toml`, which hard-codes
`garage`: to change the region for Compose, edit `garage.toml` as well as
`.env`.

At startup, after opening the database, `web` checks the bucket with
HeadBucket and exits with a clear error naming the setting if it is unreachable
or the key is wrong. Neither health endpoint (`/healthz` liveness, `/readyz`
readiness) probes the store, so a store outage after startup does not
restart-loop the app.

**Back up the bucket with the database.** The database records only references
to the objects, so their backups stand or fall together. With the bundled
Garage, back up `garage-meta`, `garage-data` and the `db-data` volume (or a
`pg_dump`) together; leave the volumes alone otherwise and never edit files in
them. With an external S3 store, the store's operator owns its backups (see
"External S3 store").

**Book covers** live in the bucket under `covers/<sha256>` (the SHA-256 of the
image bytes), referenced by the required `book_covers.bytes_object_key`
column. A Calibre push that carries a cover writes the object before its
transaction commits, so a failed push leaves no cover reference. The cover
routes serve the object bytes; a missing object or a store outage answers 503
rather than an empty or broken image, while a Book without a cover or another
learner's Book stays 404.

The object-store contract suite in
`internal/objectstore/contract_test.go` is the check to run against a new
S3-compatible store. Point it at the store with its test settings (the key
needs read, write, list and delete on the bucket; each test confines itself to
its own `test-*` prefix and removes its objects). Add `AWS_CA_BUNDLE` when the
store's certificate is signed by a private CA:

```sh
MOUSEION_TEST_S3_ENDPOINT="https://store.example:3900" \
MOUSEION_TEST_S3_BUCKET="mouseion" \
MOUSEION_TEST_S3_REGION="garage" \
MOUSEION_TEST_S3_ACCESS_KEY_ID="<key-id>" \
MOUSEION_TEST_S3_SECRET_ACCESS_KEY="<secret>" \
AWS_CA_BUNDLE="<ca-file>" \
go test -tags integration -count=1 -run TestS3ContractExternalStore ./internal/objectstore
```

With none of those settings set, the test is skipped; if only some are set, it
fails naming the missing ones. `TestS3Contract` runs the same suite against the
reusable Garage test container.

### Acquisition temporary directory

A Classical catalog download streams its source to a temporary file before the
Retained EPUB is derived
([ADR 0109](adr/0109-retained-epub-from-catalog-acquisition.md)); such a file
may reach 512 MiB, so allow that much free space in
`MOUSEION_ACQUISITION_TEMP_DIR` for each one that can run at once. A Calibre
push instead holds the uploaded EPUB in memory within its 100 MiB cap and
writes no temporary file.

Point it at a disk-backed directory. The file exists to keep large downloads
out of memory, and a RAM-backed filesystem such as a `tmpfs` `/tmp` puts them
back there. The images use `/tmp` as their system temporary directory, and the
web image sets `TMPDIR=/tmp`, so leaving the setting empty uses `/tmp` there;
under Compose that is the container's own `/tmp`, which is on the container's
writable layer unless you mount a `tmpfs` there. On a manual install, check
`findmnt /tmp`; if it reports `tmpfs`, create a directory on disk and set the
variable to it. A configured directory that is missing or not a directory
stops startup.

### Object cleanup sweep

A periodic River job deletes objects that no database row references, after a
24-hour grace period measured from the object's `LastModified` time
([ADR 0199 §5](adr/0199-files-live-in-s3-compatible-object-storage.md)). It
runs every six hours and once when the server becomes leader, and lists
`library-files/`, `sources/` and `covers/` in the bucket. A superseded Library
file (after a Push replaces a pending file, or after a regeneration) and a
replaced cover are left in the bucket by their writers and removed by this
sweep once they are older than the grace period.

The grace period is longer than any transaction that writes a reference, and
every PUT refreshes the object's `LastModified`, so an object written for an
in-flight transaction is never old enough to delete before that transaction
commits. The 24-hour period exceeds the shipped request and job timeouts; keep
`MOUSEION_ANALYSIS_JOB_TIMEOUT` below 24 hours to keep that guarantee. The sweep is safe to run alongside Pushes, generation and acquisition:
it deletes an object only when it is both past the grace period and unreferenced
at the time it checks. A listing, reference-check or delete error fails the job
run (River retries it) without deleting any referenced object, and it never
deletes a key outside `library-files/<sha256>`, `sources/<sha256>` or
`covers/<sha256>`.

### Check objects

`check-objects` proves every file the database references is present in the
bucket and intact. Run it after restoring a backup or moving to another store:

```sh
docker compose run --rm --no-deps web check-objects
```

Of Mouseion's settings it reads only `MOUSEION_DATABASE_URL` and the five
`MOUSEION_S3_*` settings, and never changes anything: it runs no migrations,
starts no River jobs and
writes no objects. It lists every distinct key referenced by
`library_files.sha256`, `source_materials.content_object_key`,
`source_content_revisions.content_object_key` and
`book_covers.bytes_object_key`, reads each object and compares the SHA-256 of
its bytes with its key
([ADR 0199 §4](adr/0199-files-live-in-s3-compatible-object-storage.md)). An
unreferenced object in the bucket is ignored. Each problem prints as
`missing <key>` or `damaged <key>`, followed by the summary
`checked N objects: M missing, D damaged`. It continues after a missing or
damaged object, but a database or store failure stops the command with that
error rather than reporting objects as missing. It exits 0 only when every
referenced object is present and intact.

### Old Library file volume

Library files — the EPUBs Calibre pushes and the classical device files
Mouseion generates — live in the object store under `library-files/<sha256>`
([ADR 0199 §1, §4](adr/0199-files-live-in-s3-compatible-object-storage.md)).
The database records each file's SHA-256, and the Reading feed and jobs read
the bytes from the bucket.

After this release the old `library-files` volume is no longer used by
Mouseion. Delete it only once the previous object-storage release's backfill
has been verified (every Library file row has an object under
`library-files/`, see "Upgrading from v2.0.0") and the database and bucket
backup taken before this upgrade has been confirmed restorable. Then remove it
with:

```sh
docker volume rm mouseion_library-files
```

Check the exact name with `docker volume ls` first. Mouseion never removes the
volume automatically.

### Classical catalog preparation

The release already carries each Work's Opening, a short excerpt of the Greek
text shown on the catalog index. Adding an Ancient Greek Book from the Classical
catalog fetches its full pinned work file, and its pinned reference translation,
over HTTPS from the upstreams named in the embedded manifest
([`internal/classical/layers.json`](../internal/classical/layers.json)):
`raw.githubusercontent.com` for the `mgbilby/oga_src` text and
`PerseusDL/canonical-greekLit` translations. Each file is verified against its
reviewed size and SHA-256 and stored once per installation, so a later Book of
the same Work reuses it. The rest of the installation stays tailnet-only, but
the web server needs outbound HTTPS to those hosts for classical preparation; a
failed fetch is recorded as that Book's preparation failure and can be retried
from Reading or Activity ([ADR 0116](adr/0116-classical-catalog.md)).

### Idioms in Study

Idioms are off by default. Adding a language to `MOUSEION_IDIOM_CARD_LANGUAGES`
lets Study match the language's dictionary and reviewed idiom entries against
sentences of the learner's Corpus and introduce confirmed Idioms as Study items
([ADR 0137](adr/0137-idioms-are-study-items.md)). The switch fails closed for a
covered language until the provider payload assessment and the language review
report are recorded (ADR 0114). Italian (`it`) is recorded by the
[passing review](reviews/idiom-review-v3-gate2-2026-11-08.md); run it with
`MOUSEION_LLM_IDIOM_REASONING_EFFORT=medium`, the setting that review used.
German (`de`) stays off until a German `idiom-review-v4` run passes and its
idiom-card provider assessment is recorded (ADR 0158). The German run uses the
same command with `-language de`, and its report pins the German matcher
version.

The review command draws its 30-card sample from one analyzed Book's stored
Idiom candidate counts:

```sh
MOUSEION_DATABASE_URL=postgres://... \
MOUSEION_DICTIONARY_INDEX=dictionary/dictionary-index.sqlite \
MOUSEION_LLM_IDIOM_REASONING_EFFORT=medium \
go run ./cmd/glossreview -review idiom -language it -book <Book-ID>
```

The Book must be active in Reading and its Idiom candidate counts must be ready
at the current idiom index version (the builder version, the dictionary index
version and a digest of its idiom entries). If they are not, the command stops
and says so; wait for the rebuild rather than counting on the fly. The sample
orders the Book's candidate headwords by a SHA-256 of the Book ID, seed (default:
the report date) and headword, and confirms each through Study's own sentence
choice and provider request until 30 are confirmed. Every read runs in one
read-only transaction that is always rolled back. The review records no provider
assessment and changes no Study state; record the assessment only after the
report passes the gate (ADR 0114/0115).

## KOReader

KOReader reaches Mouseion over three interfaces, all under the Mouseion address
and all using a **Device** from **Devices & sync** (`/devices`, in the account
menu; [ADR 0143](adr/0143-device-credentials-and-the-koreader-integration.md)).
Choose **Add e-reader**, name the Device, and copy the server address, username
and password the dialog shows once; the password is never shown again, and a
lost one means adding another Device. The Devices page shows every address on
the `https://` origin from `MOUSEION_PUBLIC_URL` — in the Compose deployment,
`https://mouseion.<tailnet>.ts.net`; when `MOUSEION_PUBLIC_URL` is unset or
`http://`, the addresses come from the request (ADR 0201 §4). A Device's card
shows when it was last seen, what it sends, and **Revoke**, which stops its
credential at once. The page's **Set up** section carries the steps below.

- **KOReader plugin** (`/koreader/v1`): download it from the page's **KOReader
  plugin** card, unzip it, copy `mouseion.koplugin` into `koreader/plugins/`,
  restart KOReader, open Tools, Mouseion, enter the address and the Device
  login, and choose Test connection. It sends reading positions, reading time,
  Lookups, Highlights, Read spans and Book status, which is how a Book becomes
  the Current reading or Read. A Device card says when its plugin is too old to
  record this.
- **Progress sync** (`/kosync`): KOReader's built-in sync. In KOReader choose
  Settings, Progress sync, Custom sync server, enter the server address shown
  when the Device was added (`https://mouseion.<tailnet>.ts.net/kosync`), then
  Login with the Device's username and password.
- **Reading feed** (`/opds`): in KOReader open the search menu, OPDS catalog,
  and add a catalog with the feed address from the Devices page's **Reading
  feed (OPDS)** card and the same Device username and password (HTTP Basic). The
  catalog is one list, newest join first: every To Read, Currently reading and
  Read Book across languages, with its Atom `updated` set to when it joined and a
  summary that says Currently reading, To Read or Read (the label never
  changes the order).
  The catalog lists the Books in Reading that have a Library file in Mouseion;
  Books download when you choose Sync (or a gesture you set for it), never on
  their own. Tick Sync catalog and choose a sync folder; before the first sync,
  raise "max files" in KOReader's OPDS sync settings above the number of Books
  in Reading, or run Force sync once.
  A catalog added at the retired `/opds/to-read` or `/opds/read` address is
  answered with a permanent `301` to `/opds`, after the Device credential is
  checked; whether KOReader follows that redirect with its Basic credentials is
  not yet verified on a device. If it does not, edit the catalog's address to
  `/opds` (the address from the Devices page). The feed lists
  only such Books with a current Library file pushed from Calibre;
  a Classical Book or a Book with no file is never listed, and a wrong, revoked or Calibre library credential is refused
  with `401`.

A download streams the stored Library file unchanged and records nothing. If a
file is listed but its object cannot be read (missing or the store is
unavailable), the download answers `503` and the server logs the failed read;
a Book with no current Library file row still answers `404`.

## Calibre

Books reach Mouseion from Calibre by push, with a **Calibre library**
credential, which is separate from a Device credential and never accepted in its
place ([ADR 0144](adr/0144-push-from-calibre-and-serve-a-reading-feed.md)). On
**Devices & sync** choose **Add Calibre library**, name the library, and copy the
address, username and password shown once. When `MOUSEION_PUBLIC_URL` is
`https://`, the address is on that origin (`https://mouseion.<tailnet>.ts.net` in
the Compose deployment); unset or `http://`, it comes from the request (ADR 0201
§4). The credentials are unchanged. The page's
**Calibre plugin** card gives the steps: download the zip, in Calibre choose
Preferences, Plugins, Load plugin from file, restart Calibre, open the plugin
settings, enter the address and the library login, and choose Test connection.
**Send to Mouseion** on
Calibre's toolbar then pushes the selected books. Each EPUB is kept as a Library
file object in the bucket under `library-files/` (see above), so a Book pushed
from Calibre is prepared without any download from the internet.

Revoking a Calibre library on the same page stops its pushes. Documents that a
Device reports for no known Book appear under **Documents from your e-reader**
on that page, where the learner links each to a Book or dismisses it.

## Activity

**Activity** (`/activity`) is where an operator sees what Mouseion is doing in
the background, grouped by Book: **Needs your attention**, **In progress** and
**Done**. A Book whose preparation failed or stopped offers its recovery action
there (Retry, Restart or Start again), and a running analysis can be cancelled. A header pill links to the page and counts the
Books that need attention. The former `/jobs` addresses redirect to it. When the
Classical catalog on the server is unavailable, Activity says that preparing and
adding Classical works is blocked until it is updated. Jobs that exhaust their
attempts are also visible in River (see "Idiom candidate count rebuild").

## NLP language models

The running NLP service is authoritative for analysis-language availability
([ADR 0023](adr/0023-nlp-capabilities.md)). German (`de`), Italian (`it`),
French (`fr`), and Modern Greek (`el`) are the supported languages; Compose
configures `MOUSEION_NLP_WARM_LANGUAGES=de,it,el,fr` by default, while a
manually launched service defaults to `de`.

The init container provisions each language's configured Stanza package and
processor set into the `stanza-data` volume, mounted at
`STANZA_RESOURCES_DIR=/opt/stanza_resources`
([ADR 0063](adr/0063-stanza-models-on-volume.md)). GreekBERT, used by the Modern
Greek dependency parser, is provisioned into the `huggingface-data` volume at
`HF_HOME=/opt/huggingface` ([ADR 0073](adr/0073-modern-greek-language-support.md)).
The Stanza marker makes unchanged restarts a no-op, downloads only a newly
added language, and re-provisions everything when the Stanza version or an
effective language model configuration changes. The provisioner also verifies
each language's declared Stanza pretrain (the `conll17` word vectors behind the
Greek lemma classifier) is present, and the serving pipeline points each
processor at the provisioned copy so Greek loads offline. The Hugging Face cache
is checked on each run and repaired if a model is missing. Serving loads only
local artifacts and never downloads models.

The serving entry point (`python -m mouseion_nlp.server`) is a small parent
process that loads no models. It binds and listens first, exposing the standard
gRPC health service: the empty service name reports liveness and is serving as
soon as it listens, and `mouseion.v1.AnalyzerService` reports readiness. It
then checks each configured language in turn: it starts a model process
(`python -m mouseion_nlp.model_process`) for that language, reads that
language's capability with `GetCapabilities`, and stops it. Readiness becomes
serving when the check completes, even if a language failed its check or a
model process was stopped for idleness; until then, `Analyze` and
`GetCapabilities` return `UNAVAILABLE`. A language whose models cannot load is
reported not ready with an empty model version, normalization identity and
Native tag scheme (`native_tag_scheme`), while the other configured languages
stay available; no model process remains after the check. During shutdown both
health services report not serving. Each `Analyze` then starts or reuses the
model process for its language, one at a time. `GetCapabilities` answers from
the startup check's snapshot and does not keep a model process alive.
`MOUSEION_NLP_IDLE_SECONDS` (default 300 seconds, five minutes) counts from the
end of the last `Analyze`, whether it succeeded or failed; once it passes, the
parent stops the model process and returns its memory to the system, and the
next `Analyze` starts it again. An idle service holds under 100 MiB, analysing
one language peaks at 2.5–3.1 GB, and the first analysis after a quiet period
starts about 7–8 seconds later with model files in the disk cache. After the
idle period, check the memory of a Compose deployment with:

```sh
docker compose exec nlp grep '^anon ' /sys/fs/cgroup/memory.stat
```

It must report under 100 MiB (104857600 bytes).

The model process turns Hugging Face offline mode on (`HF_HUB_OFFLINE=1`, with
`TRANSFORMERS_OFFLINE=1` as the fallback name) before Stanza imports
`transformers`, so a Greek warm-up reads GreekBERT only from the provisioned
cache and makes no Hub request. The `nlp-init` provisioner reads the configured
language set without importing either serving module, so it keeps network
access to download and repair models.

The provisioned models carry their own third-party terms, and the default warm
set includes non-commercial ones. The
[third-party data register](third-party-data.md) lists each model, treebank,
dictionary and text with its terms. Provisioning logs a pointer to it. A
commercial deployment is the deployer's responsibility
([ADR 0111](adr/0111-third-party-licence-posture.md)).

To add a language, set `MOUSEION_NLP_WARM_LANGUAGES` in `.env` and run
`docker compose up -d`; no image rebuild is needed. The init container must be
able to reach Stanza's model source. If provisioning fails, Compose does not
start the NLP service, and a language whose resources are unavailable is not
offered to learners. If capability discovery is temporarily unavailable,
previously discovered language names remain visible while operations that need
a newly available language are blocked.

### French release gate

French support is guarded by an opt-in pinned-model golden check, outside
default CI. It replays the committed corpus
(`nlp/tests/testdata/french_golden_corpus.json`) through the exact pinned
Stanza 1.15.1 runtime and `stanza-1.15.0-fr-combined` package. The corpus has
two sections: the 47-string anchoring corpus, whose reviewed sentence
boundaries, tokens, lemmas and target anchors the check asserts, and the #3898
learner-outcome corpus (90 strings, 552 targets), whose reviewed canonical
lemmas, parts of speech, dependency relations and heads, Multiword tokens,
Named entities and Idiom matches it asserts. The gate passes only when it
anchors 116/116 anchoring-section targets with byte-identical persisted
sentences; 19 of those targets have no word-bounded match and are reached by
the persisted-token anchor. The optional allowlist holds only accepted model
limits, each with a reason; a record whose invariant starts passing fails the
check. No target is marked `pending_policy`: the #3899 identity decisions are
recorded as their reviewed expectations. Run it
before releasing French support and after any Stanza, package, processor, or
analysis change.

```sh
export STANZA_RESOURCES_DIR="$PWD/.stanza_resources"
export HF_HOME="$PWD/.huggingface"
export MOUSEION_NLP_WARM_LANGUAGES=fr
PYTHONPATH=nlp/src:gen/python .venv/bin/python -m mouseion_nlp.provision
MOUSEION_TEST_STANZA_RESOURCES_DIR="$STANZA_RESOURCES_DIR" make french-golden
```

`make french-golden` fails fast when `MOUSEION_TEST_STANZA_RESOURCES_DIR` is
unset; `make test` collects the check but skips it, so default CI never needs
the models. `HF_HOME` must be exported before the test process starts. The
deterministic Go companion (`internal/sentencequality`) checks eligibility,
canonical parity, anchoring and the pinned Sentence-quality outcome over the
same committed corpus in default CI, so only the pinned-model replay is opt-in.

### Italian release gate

Italian support is guarded by an opt-in pinned-model golden check, outside
default CI. It replays the committed 90-string review corpus
(`nlp/tests/testdata/italian_golden_corpus.json`) through the exact pinned
Stanza 1.15.1 combined package and asserts the reviewed sentence boundaries,
tokens, canonical lemmas, parts of speech, Multiword-token spans, person
Named-entity spans and target spans. The corpus fixes the probe's reviewed
errors (nominalised infinitives and *Fui* take the UD UPOS, *poveri* is ADJ,
*po'* and *Monte* are eligible under ADR 0148, *usati* maps to *usare*). It
also carries the analyzer morphology, dependency and head the Italian GDEX
overlay (#3887) reads, and the Multiword and person Named-entity spans the
clitic and entity repairs change.

The check's optional `allowlist` has one record per currently failing
invariant, naming the corpus object (`scope`, `id`, `span`), the check
(`python` or `go`) and invariant (`boundaries`, `tokens`, `lemma`, `upos`,
`multiword`, `entity`, `eligibility`, `parity` or `anchor`), the defect class
and the ticket that repairs it. A check fails when its allowlisted invariant
starts passing, so each later ticket deletes only its own records; an
`accepted-model-limit` record carries a reason instead of a ticket and is the
only kind #3888 keeps. The whole key may be absent once the list is empty.
Run it before releasing Italian support and after any Stanza, package,
processor, or analysis change.

```sh
export STANZA_RESOURCES_DIR="$PWD/.stanza_resources"
export HF_HOME="$PWD/.huggingface"
export MOUSEION_NLP_WARM_LANGUAGES=it
PYTHONPATH=nlp/src:gen/python .venv/bin/python -m mouseion_nlp.provision
MOUSEION_TEST_STANZA_RESOURCES_DIR="$STANZA_RESOURCES_DIR" make italian-golden
```

`make italian-golden` fails fast when `MOUSEION_TEST_STANZA_RESOURCES_DIR` is
unset; `make test` collects the check but skips it, so default CI never needs
the models. `HF_HOME` must be exported before the test process starts. A
deterministic Go companion (`internal/sentencequality`) asserts each target's
vocabulary decision, Go/Python canonical parity and card anchoring over the same
committed corpus in default CI, so only the pinned-model replay is opt-in.

### Greek release gate

Modern Greek support is guarded by an opt-in pinned-model golden check, outside
default CI. It replays the committed 90-string review corpus
(`nlp/tests/testdata/greek_golden_corpus.json`) through the exact pinned
Stanza 1.15.1 Greek package and the Greek-BERT dependency parser and compares
the live output with the reviewed expectation only: sentence boundaries, token
segmentation, Multiword tokens, each target's canonical lemma and part of
speech, and the lemma and part of speech of tokens marked `reviewed`. The corpus
applies the #3926 probe's corpus fixes (*πού*, *πώς*, *πότε*, *πριν* and *ως*
are vocabulary; *γονείς* is *γονέας*, *αργότερα* is *αργά*, *μορφωμένο* stays
with *μορφώνω* and *νέα* is ADJ *νέος*; months and feasts are PROPN). Modern
Greek has no pinned Named-entity recogniser, so the corpus carries no entities.
Fields named `baseline_*` record the pinned output when the corpus was made and
are never compared with live output. The dependency, head and morphology GDEX
reads are compared only for sentences whose pinned parse no repair changes; a
sentence that a repair re-tokenises or merges names that ticket in
`parse_ticket`, and the ticket records the new pinned parse when it lands.
No target is marked `pending_policy`: the #3927 identity decisions are recorded
as their reviewed expectations, and a pinned-model miss is an
`accepted-model-limit` allowlist record with a reason.

The check's optional `allowlist` has one record per currently failing
invariant, naming the corpus object (`scope`, `id`, `span`), the check
(`python` or `go`) and invariant (`boundaries`, `tokens`, `lemma`, `upos`,
`multiword`, `parse`, `boundary`, `eligibility`, `parity`, `display` or
`match`), the defect class and the ticket that repairs it. A check fails when
its allowlisted invariant starts passing, so each later ticket deletes only its
own records; an `accepted-model-limit` record carries a reason instead of a
ticket and is the only kind #3948 keeps. The whole `allowlist` key may be absent
once the list is empty. Run it before releasing Greek support and after any
Stanza, package, processor, or analysis change.

```sh
export STANZA_RESOURCES_DIR="$PWD/.stanza_resources"
export HF_HOME="$PWD/.huggingface"
export MOUSEION_NLP_WARM_LANGUAGES=el
PYTHONPATH=nlp/src:gen/python .venv/bin/python -m mouseion_nlp.provision
MOUSEION_TEST_STANZA_RESOURCES_DIR="$STANZA_RESOURCES_DIR" make greek-golden
```

`make greek-golden` fails fast when `MOUSEION_TEST_STANZA_RESOURCES_DIR` is
unset; `make test` collects the check but skips it, so default CI never needs
the models. `HF_HOME` must be exported before the test process starts, because
the Hugging Face cache holding Greek-BERT is resolved at import time. A
deterministic Go companion (`internal/sentencequality`) asserts, in default CI,
each target's vocabulary decision and learner-visible headword display over its
reviewed lemma and part of speech, the Sentence quality boundary rule over the
reviewed sentences, and Go/Python canonical parity and the reviewed idiom
candidates over `nlp/tests/testdata/greek_golden_go_inputs.json`. That file is
generated from the producer's canonicalization and the dictionary derivation by
`nlp/scripts/derive_greek_golden_go_inputs.py`, and a default-CI test fails when
it is stale, so only the pinned-model replay is opt-in.

### Golden gates in CI

Default CI checks, without models, that each golden corpus's recorded `model`
(processors, package, model version and Stanza version) matches the pinned
pipeline (`nlp/tests/test_golden_corpus_metadata.py`); a new corpus is
registered there by its file-name prefix. The `golden-gates.yml` workflow runs
all three pinned-model replays nightly against `main` and on demand
(`gh workflow run golden-gates.yml --ref <branch>`), with the provisioned models
cached and keyed on the pinned model configuration and the NLP lock.

## Dictionary index

The optional dictionary index supplies dictionary evidence and morphology (article, gender, plural, IPA,
and verb principal parts) for German, Italian, Modern Greek, French,
and Ancient Greek
([ADR 0064](adr/0064-dictionary-enrichment-provider.md)). It is a build
artifact, not PostgreSQL state and not a service. After `make setup`, derive it
from the current Kaikki raw Wiktextract dump:

```sh
make dictionary-index \
  DICTIONARY_DUMP_DATE=YYYY-MM-DD \
  DICTIONARY_WIKTEXTRACT_COMMIT=<wiktextract-commit> \
  DICTIONARY_REFRESH=1
```

`DICTIONARY_REFRESH=1` forces the downloader to fetch the weekly dump again;
omit it when rebuilding from the cached dump. `KAIKKI_INPUT` can instead point
at an already downloaded raw JSONL or JSONL.GZ dump for an offline rebuild; do
not combine it with `DICTIONARY_REFRESH=1`. The script filters the raw dump to
the German, Italian, Modern Greek, French, and Ancient Greek entries Mouseion
needs.
Ancient Greek entries are stored one row per source entry with no normalization
key; the server derives their keys when it opens the index, and an index older
than the Ancient Greek format reports `grc` as unavailable.

Idiom detection reads a word-to-multi-word-entry lookup from the index. Which
dictionary entries become Idioms, including the German function-word and
placeholder rules and the reviewed denylist, is described in
[Linguistics §5](linguistics.md#5-choosing-vocabulary). The index records the
reviewed function-word list's version and content fingerprint and the reviewed
denylist's content fingerprint in its metadata, and the idiom index digest folds
them in, so a reviewed-data change rebuilds the Idiom candidate counts even when
it changes no entry row. The rule is German-only. It also loads Mouseion's
reviewed idiom list from `nlp/reviewed_idioms.json`; the reviewed list records
its own source and version, and its per-language `exclude` list drops matching
Wiktionary entries by headword. Re-derive the index after upgrading; an older
index reports no idiom candidates rather than failing. Study uses the lookup
only for languages whose Idiom switch is on (`MOUSEION_IDIOM_CARD_LANGUAGES`).

Rebuild the index whenever a deployed change touches
`nlp/scripts/derive_dictionary_index.py`, `nlp/reviewed_idioms.json` or
`nlp/german_function_words.json`, even when the index format is unchanged. The
server and review tools only refuse an index that lacks a table they need; an
index from an older derivation loads without warning and keeps the old
filtering. Check with
`git log <deployed-before>..<deployed-after> -- nlp/scripts/derive_dictionary_index.py nlp/reviewed_idioms.json nlp/german_function_words.json`.
To change only the derivation, rebuild from the same dump (`KAIKKI_INPUT`, the
same `DICTIONARY_DUMP_DATE`, and the same `DICTIONARY_LSJ_DIR`); the index
metadata records the previous dump date, source sha256 and LSJ pin.

Greek cards use the Perseus LSJ dictionary entry, not Wiktionary. To derive it,
point `DICTIONARY_LSJ_DIR` at the pinned `PerseusDL/lexica`
`CTS_XML_TEI/perseus/pdllex/grc/lsj` directory:

```sh
make dictionary-index \
  KAIKKI_INPUT=/path/to/raw-wiktextract-data.jsonl.gz \
  DICTIONARY_DUMP_DATE=YYYY-MM-DD \
  DICTIONARY_LSJ_DIR=/path/to/perseus/lexica/grc/lsj
```

The derivation preserves each LSJ entry's native id and sense hierarchy, keeps
only Xenophon citations, and records the revision pin (`DICTIONARY_LSJ_PIN`,
default commit `56061ca…`) in the index metadata. It also records whether a
numbered entry is a phrase sub-entry or a cross-reference stub filed under a
bare word's key, so such a sub-entry never counts as a homograph when the bare
lemma is looked up. Lewis & Short is derived from the same pinned revision
with `DICTIONARY_LS_DIR` pointing at its `lat/ls` directory and
`DICTIONARY_LS_PIN` defaulting to that commit. An index built before this
format must be rebuilt. The real LSJ and Lewis & Short files never enter the
repository or CI, which use synthetic fixtures, except the manual dictionary
publication workflow described below; it checks the pinned revision out into
the runner's temporary directory.

The command writes `dictionary/dictionary-index.sqlite` atomically with mode
`0644`. The web container runs as an unprivileged user, so the artifact must be
world-readable; an index built before this was fixed needs a one-time
`chmod 644 dictionary/dictionary-index.sqlite`. The `dictionary/` directory is
tracked (via `dictionary/.gitkeep`) so a fresh clone has it operator-owned; if
Compose ever created it as root, run `sudo chown "$(id -u):$(id -g)" dictionary`
once before rebuilding. Set `DICTIONARY_OUTPUT` (or `DICTIONARY_HOST_DIR`) to
choose another output path.

For Compose, `MOUSEION_DICTIONARY_HOST_DIR` is the host directory mounted
read-only at `/opt/mouseion/dictionary`. It is a directory rather than a
single-file mount so a missing index remains missing. Set
`MOUSEION_DICTIONARY_INDEX` to the corresponding path inside that mount, then
restart the web process after replacing the artifact. With no index, the server
falls back to the morphology heuristic with a warning; a configured index that
exists but is unreadable is a fatal startup error. Refreshing the index needs no
database migration. Its SQLite metadata records the dump date, UTC extraction
date, Wiktextract commit, source-file sha256, source, license, and attribution.

The published dictionary image is
`ghcr.io/justin-hayes/mouseion/dictionary`, tagged
`<index format>-<dump date>` (for example `14-2026-12-25`). Publication is
manual through `.github/workflows/dictionary.yml` (`workflow_dispatch` inputs:
required `dump_date` as a real UTC calendar date `YYYY-MM-DD`, required
`dump_sha256` as 64 lowercase hex characters, optional `extraction_date` as a
real UTC calendar date and `wiktextract_commit` as 7-64 hex characters when
set). The workflow downloads `raw-wiktextract-data.jsonl.gz` from the fixed
Kaikki URL into the runner's temporary directory, verifies that the HTTP
`Last-Modified` UTC calendar date equals `dump_date` and the file SHA-256
equals `dump_sha256`, and passes that verified file as `KAIKKI_INPUT` to
`make dictionary-index`; a metadata or checksum mismatch fails before the
index or image is built. It also checks out the pinned
`PerseusDL/lexica@56061ca127f4a2844980baffc5f2b6d1332897b3` revision, runs
`make dictionary-index` with both the LSJ and Lewis & Short directories,
generates `ATTRIBUTION` from the index metadata, computes the tag from the
built metadata, refuses to overwrite an existing GHCR tag via the shared
registry check before building or pushing, tests the image with
`internal/dictionary/image_test.go`, and pushes only that tag (never
`latest`). The verified dump's date and source SHA-256 become the recorded
index metadata and dump date in the tag.
The image is `FROM scratch` with
world-readable `/dictionary-index.sqlite`, `/ATTRIBUTION`,
`/licenses/CC-BY-SA-4.0.txt` and `/licenses/GFDL-1.3.txt`. The first
publication creates a private GitHub package; make the dictionary package
public once in its package settings so anonymous pulls work.
[ADR 0211](adr/0211-dictionary-publication-rights.md) records the maintainer
licence review clearing all three sources for publication.

The index contains Wiktionary-derived data from [Kaikki.org](https://kaikki.org/)
under the source's dual CC BY-SA 4.0 / GFDL terms, and LSJ and Lewis & Short
from `PerseusDL/lexica` under CC BY-SA 4.0. ADR 0211 clears all three sources
for publication in this image and records the Perseus README terms for LSJ and
Lewis & Short. `ATTRIBUTION` is generated from the index metadata plus the
fixed source notices and carries a `Source:` line for every source present in
the index (`Source: wiktionary`, `Source: lsj`, `Source: lewis-short`);
generation and checks fail if a source line is missing. For LSJ and Lewis &
Short it reproduces the exact Perseus credit with National Endowment for the
Humanities funding, the access URL and access date from the index metadata,
the intact availability statement, the offer of modifications to Perseus, and
the source file-header attribution. Preserve the generated metadata,
attribution, and licence texts when shipping or sharing it; derived dictionary
data remains subject to the share-alike requirements.

## HTTPS cutover

The reference deployment moves from plain HTTP on `:8080` to HTTPS through the
Tailscale sidecar ([ADR 0201](adr/0201-mouseion-is-served-over-https.md)). Do
the cutover in one go; there is no transition period.

1. In the tailnet admin console, enable MagicDNS and HTTPS certificates.
2. Create a non-ephemeral auth key for the sidecar, and disable key expiry on
   the sidecar machine or tag it so it does not expire while offline.
3. In `.env`, set `TS_AUTHKEY` and
   `MOUSEION_PUBLIC_URL=https://mouseion.<tailnet>.ts.net` (use the hostname the
   sidecar actually receives, e.g. `mouseion-1` if `mouseion` is taken).
4. Run `docker compose up -d`.
5. Re-point each KOReader Device's server, kosync and OPDS addresses and each
   Calibre library's address to the `https://` address, keeping their
   credentials.
6. Sign in again.
7. Check the cutover:
   - `docker compose ps` shows the stack running, `docker compose logs
     tailscale` shows the sidecar connected, and `docker compose exec tailscale
     tailscale serve status` shows HTTPS 443 proxying to `web`.
   - Loading `https://mouseion.<tailnet>.ts.net` in a browser presents the
     certificate with no warning.
   - Responses carry `Strict-Transport-Security` (for example
     `curl -sI https://mouseion.<tailnet>.ts.net/login`).
   - Nothing answers on host `:8080`.
   - Public DNS does not resolve the name (for example
     `dig +short mouseion.<tailnet>.ts.net @1.1.1.1` prints nothing), and
     `docker compose logs tailscale` shows no `Hostinfo.WireIngress changed to
     true`.
   - The Devices page shows `https://` addresses.
   - KOReader and Calibre **Test connection** succeed over `https://`.

Tailscale Serve may reject the proxy target `http://web:8080`: official
Tailscale documentation states only loopback targets are supported. Verify this
at cutover with `tailscale serve status` and the sidecar logs; if it is
rejected, follow Tailscale's documented workaround for the cutover and record
the result, without changing the required design here (TLS terminates in the
sidecar and the web container publishes no host port).

Run the cutover on a build that also includes the `__Host-` cookie names and
HSTS, so everyone is signed out only once and HSTS is on from the start. Once a
browser has seen HSTS for the host, it refuses plain HTTP to that host on any
port until the browser clears it; there is no going back to a plain HTTP
address. Queued Device reports keep retrying and are sent once each Device's
server address is fixed.

## Upgrading from v2.0.0

v2.1.0, the release after v2.0.0, retires `MOUSEION_SECRET`: it is read by nothing, so
an existing `.env` line is harmless and can be deleted at leisure. It also
retires `MOUSEION_COOKIE_SECURE`, replaced by `MOUSEION_PUBLIC_URL`, and serves
HTTPS through the Tailscale sidecar (see “HTTPS cutover”).

v2.1.0 no longer copies files into the object store at startup, so it
requires that the previous object-storage release already did. That release
was never tagged: it is commit `32d2f32a9` (#4235) on `main`. A v2.0.0
deployment cannot go straight to v2.1.0. Before deploying v2.1.0:

1. Take a database backup, then deploy the previous object-storage release.
   Its startup backfill copies the inline source and cover `bytea` and the old
   `library-files` volume into the bucket:

   ```sh
   git fetch origin
   git checkout 32d2f32a9
   ```

   Set the `MOUSEION_S3_*` key pair and the Garage secrets in `.env` as that
   commit's `.env.example` describes, then run `docker compose up -d --build`
   and wait for the web log to report `object store backfill complete`.
2. Verify the backfill: every `source_materials` and
   `source_content_revisions` row has a `content_object_key`, every
   `book_covers` row has a `bytes_object_key`, every Library file row has an
   object under `library-files/` in the bucket, and spot checks in the app
   (open a Book, read its cover, download a Library file) succeed.
3. Stop the previous release and **take a database backup** (and back up the
   bucket with it). Restoring that backup is the only rollback.

Migration `000168_retire_source_content_bytea` drops the inline
`source_materials.content` and `source_content_revisions.content` columns, and
migration `000169_retire_book_cover_bytes` drops `book_covers.bytes`. Migration
168 refuses to run, before it changes anything, while any source material,
content revision or book cover row has no object reference; its error names
each table and its count. That failure leaves the schema as the previous
release expects, so start the previous release again to finish its backfill,
then retry. Once 168 has committed, the previous release can no longer run
against the schema; recover from a later failure by setting the missing
references by hand or by restoring the backup. Their down migrations restore
nullable columns but not the dropped data, so this release cannot be rolled
back by a down migration. See “Source content moved to object storage” under
“Schema migrations”, and “Old Library file volume” for removing the volume the
previous release read.

## Upgrading from v1

A v1.0.0 Docker Compose deployment upgrades to v2 in one pass, but not by
pulling and restarting. Two things need the operator: PostgreSQL moves from
major version 17 to 19, which needs a dump and restore, and the release's
migrations delete and drop data that v1 kept, so there is no way back except
the backup taken first. Read the whole section before starting.

### What changes

- **PostgreSQL 19 and a new volume layout.** `db` runs `postgres:19` and mounts
  the `db-data` volume at `/var/lib/postgresql`, where PostgreSQL 18 and later
  keep each cluster in a major-version subdirectory. The v1 cluster lies at the
  root of that volume, so `postgres:19` refuses to start on it ("there appears
  to be PostgreSQL data in: /var/lib/postgresql"). Nothing is lost, but the
  database must be dumped from v1 and restored into a fresh volume.
- **`MOUSEION_DB_PASSWORD` is required.** v1 fell back to the password
  `mouseion` when it was unset; v2 Compose refuses to start without it. The
  restored cluster is new, so the value in `.env` becomes its password.
- **Retired settings.** The seven `MOUSEION_PREPARED_DECK_*` variables and
  `MOUSEION_ANKI_PYTHON` are read by nothing; delete them from `.env`.
- **New settings.** `MOUSEION_ACQUISITION_TEMP_DIR`,
  `MOUSEION_IDIOM_CARD_LANGUAGES` and `MOUSEION_LLM_IDIOM_REASONING_EFFORT` are
  optional; see "Configuration".
- **`MOUSEION_SECRET` is retired after v2.0.0.** v2.0.0 still validates it at
  startup although nothing is encrypted with it any more, so keep it for that
  release; see "Upgrading from v2.0.0" for the next one.
- **French.** The default warm set is `de,it,el,fr`, so `nlp-init` downloads
  the French models on its first run. A `.env` that sets
  `MOUSEION_NLP_WARM_LANGUAGES` keeps its own list; add `fr` to it to offer
  French.
- **Model volumes.** The NLP image now runs as user 10001. `nlp-init` hands the
  existing `stanza-data` and `huggingface-data` volumes to that user before it
  provisions, so they need nothing from the operator.

### What the migrations do to v1 data

The web server applies migrations `000034` to `000130` at startup, in one
pass, before it serves anything. The following change learner data and are
forward-only: their down migrations restore nothing.

- **Known vocabulary becomes Study progress, and Known vocabulary is gone.**
  `000034` deletes imported Known vocabulary, the rows no Reading completion
  accepted, and discards pending imports. `000081` then turns every remaining
  Known word into Already-known Study progress: it counts as Mature at once and
  its first reviews are spread over 42 days. A word that no analysed Book in
  Reading evidences is withdrawn until the Corpus gains a sentence for it.
  `000122` drops Known vocabulary, the Prepared deck tables and the
  Current-reading vocabulary snapshots
  ([ADR 0136](adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)).
  There is no Anki export any more; decks already in Anki are untouched.
- **OPDS catalog connections are deleted.** `000110` and `000111` discard the
  sync jobs and delete every connection with its stored credential, Catalog
  index and catalog-entry aliases; `000128` drops the tables
  ([ADR 0147](adr/0147-retire-opds-catalog-connections.md)). Books, their text,
  analyses and Study progress stay. A Book added from a Calibre-Web entry whose
  identifier is `urn:uuid:<uuid>` keeps a Calibre book identity (`000105`), so a
  later push from Calibre reaches the same Book; any other catalog Book loses
  its catalog identity, and a push of it creates a new Book. A preparation
  failure that named a connection now asks the learner to push the Book from
  Calibre.
- **Stored reading state is dropped.** `000123` drops Book dispositions and the
  Current reading role: a Book's reading state is now worked out from its
  Reading completions and the Book status its Devices report
  ([ADR 0153](adr/0153-book-reading-state-is-a-projection.md)). Books stay in
  Reading and keep their completions, so a Read Book stays Read, but a v1
  Current reading shows as To Read until KOReader reports reading it.
  `000118` deletes typed (manual) reading positions
  ([ADR 0151](adr/0151-a-reading-position-comes-only-from-devices.md)).

After the migrations, the server queues its own background work: rebuilds of
the per-Book derived counts, source structure checks, and one preparation
catch-up that prepares every Book in Reading without an analysis in effect. A
Book whose text v1 never acquired cannot be prepared and asks for a push from
Calibre. Existing Books keep their analysis; a Book page may offer a **Source
structure update** or an **Analysis update**, which the learner confirms.

### Procedure

The commands assume the repository checkout that holds `compose.yaml` and
`.env`, and the Compose project name `mouseion`, so the database volume is
`mouseion_db-data`; check it with `docker volume ls`.

1. **Stop the web server and dump the database**, still on v1:

   ```sh
   docker compose stop web
   docker compose exec -T db \
     pg_dump -U mouseion -d mouseion --format=custom > mouseion-v1.dump
   cp .env env-v1.backup
   ```

   Keep the dump outside the repository and check it is not empty
   (`ls -l mouseion-v1.dump`). It is the only copy of the data the migrations
   delete.

2. **Stop the stack and keep the v1 cluster.** Copy the volume aside, then
   remove the original so PostgreSQL 19 starts on an empty one:

   ```sh
   docker compose down
   docker volume create mouseion_db-data-pg17
   docker run --rm -v mouseion_db-data:/from:ro \
     -v mouseion_db-data-pg17:/to postgres:17 cp -a /from/. /to/
   docker volume rm mouseion_db-data
   ```

   `docker compose down` keeps volumes; never add `-v`, which would also delete
   the model volumes.

3. **Check out v2 and update `.env`.**

   ```sh
   git fetch --tags
   git checkout v2.0.0
   ```

   Set `MOUSEION_DB_PASSWORD` (letters and digits, or URL-encoded), delete the
   retired variables listed above, and compare with
   [`.env.example`](../.env.example).

4. **Start PostgreSQL 19 alone and restore the dump.**

   ```sh
   docker compose up -d --wait db
   docker compose exec -T db \
     pg_restore -U mouseion -d mouseion --exit-on-error < mouseion-v1.dump
   ```

   Restore before the web server ever starts: a web server started on the
   empty database creates a fresh schema, and the restore then fails.

5. **Start the rest of the stack.**

   ```sh
   docker compose up -d --build
   docker compose logs -f nlp-init web
   ```

   `nlp-init` downloads any newly configured models first, and the web server
   starts once the NLP service is up. A failing migration rolls back its own
   changes and stops startup, and golang-migrate marks the version dirty, so
   the server refuses to start until it is cleared. The release ships no
   `migrate` command; clear the mark by hand:

   1. Read the error in `docker compose logs web` and the header comment of
      the failing migration, which names its failure modes and, for data
      migrations, the version to return to (the migration headers call this
      `migrate force <version>`).
   2. Stop the web server (`docker compose stop web`) and fix the cause.
   3. Check the recorded state; the failing migration's number shows as dirty:

      ```sh
      docker compose exec db psql -U mouseion -d mouseion \
        -c 'SELECT version, dirty FROM schema_migrations'
      ```

   4. Set the version back to the migration before the failing one and clear
      the mark. For a failure in `000111`, that is `110`:

      ```sh
      docker compose exec db psql -U mouseion -d mouseion \
        -c 'UPDATE schema_migrations SET version = 110, dirty = false'
      ```

   5. Start the web server again (`docker compose up -d web`); it reruns the
      failed migration and continues.

   This is what `migrate force` does. Only do it when the failed migration
   left no partial changes: each migration file runs in one transaction, so a
   failure rolls it back, unless its header says otherwise.

6. **Verify.** The web container reports healthy, sign-in works, and the
   migration version is 130 and clean:

   ```sh
   docker compose exec db psql -U mouseion -d mouseion \
     -c 'SELECT version, dirty FROM schema_migrations'
   ```

   Each learner's Books are in Reading.

7. **Rebuild the dictionary index** with the current `make dictionary-index`
   (see "Dictionary index"). A v1 index still loads, but it has none of the
   French, Ancient Greek, Latin, LSJ or idiom data v2 reads.

Keep `mouseion-v1.dump` and the `mouseion_db-data-pg17` volume until the
upgrade has been in use for a while; then remove the volume with
`docker volume rm mouseion_db-data-pg17`.

### After the upgrade: set up Calibre and KOReader

v2 no longer pulls Books from OPDS catalogs; Books arrive from Calibre by push,
and KOReader reports reading through a Device. Each learner, on **Devices &
sync**:

1. Adds a Calibre library, installs the Calibre plugin and pushes the Books
   they read (see "Calibre"). A pushed Book gets a Library file and appears in
   the Reading feed; a Book added from a catalog in v1 has no Library file and
   stays out of the feed until it is pushed once.
2. Adds an e-reader Device and installs the KOReader plugin, and optionally sets
   up Progress sync and the Reading feed (see "KOReader"). Reading positions,
   reading time, the Current reading and finishing a Book all come from the
   plugin.

### Downgrade

Downgrade is not supported. The migrations delete Known vocabulary, OPDS
connections, Book dispositions and manual positions, and their down migrations
restore none of it, and the v1 server does not know the v2 schema. To go
back, stop the stack, check out `v1.0.0` and run it on the v1 cluster: remove
`mouseion_db-data`, recreate it, and copy `mouseion_db-data-pg17` into it with
the `cp -a` command of step 2 (source and target swapped), or restore
`mouseion-v1.dump` into a fresh `postgres:17` volume. Anything learners did
after the upgrade is lost either way.

## Schema migrations

The web server applies the embedded golang-migrate migrations at startup.
`migrations/000001_initialize.up.sql` is the current-state baseline
([ADR 0070](adr/0070-migration-and-documentation-reboot.md)); the pre-baseline
history is preserved at the `migrations/pre-baseline` Git tag. Schema changes
follow [ADR 0038](adr/0038-schema-change-governance.md).

### Source content moved to object storage

Source bytes live only in the bucket under `sources/<lowercase sha256 of the
bytes>`, referenced by `content_object_key`
([ADR 0199](adr/0199-files-live-in-s3-compatible-object-storage.md)). Migration
`000165_source_content_object_keys` added `content_object_key` to
`source_materials` and `source_content_revisions`, made their `content` columns
nullable, and relaxed the revision digest check while the previous release
copied existing rows into the bucket and set the references.

Migration `000168_retire_source_content_bytea` requires every source material,
content revision and book cover to reference its object before it runs: it
raises with each table's count of rows whose `content_object_key` or
`bytes_object_key` is NULL, then makes both source references `NOT NULL`,
drops both `content` `bytea` columns, rewrites the revision digest check to
compare against the object key, and replaces the source trigger functions so
they keep guarding immutability without the dropped column (they now also
reject any change to `content_object_key`). A referenced object that is
missing is an error, never empty bytes; objects already in the bucket stay
there.

This release cannot be rolled back by a down migration because the dropped
source bytes are not recovered; take a database backup before upgrading. The
down migration is a development convenience only: it restores the nullable
columns, checks and triggers, leaving `content` NULL and preserving the object
references.

### Idiom candidate count rebuild

Migration `000077_idiom_candidate_counts` adds the per-Book Idiom candidate
count tables empty. Filling them is a data backfill in the sense of
[ADR 0038](adr/0038-schema-change-governance.md), and it is the server's own
River job, not a command. Its operational contract:

- **Owner.** The operator who deploys the release. The server schedules it at
  every start (`EnqueueMissingIdiomCountRebuilds`) and River runs it on the
  `idiom_counts` queue, so no one starts it by hand.
- **When it runs.** Once after the release for every Book with a current
  analysis, and again for a Book whenever its analysis publishes, a Lemma
  correction or Occurrence exclusion changes it, or the idiom index (a
  dictionary refresh, or a change to the reviewed idiom list) or the builder
  version changes. A Book is rebuilt when its readiness row is missing or names
  another analysis run, builder version or index version.
- **Idempotent and safe to retry.** A job replaces one Book's count rows and
  readiness row in one transaction, so a repeat gives the same rows and a
  failed attempt leaves the previous rows. A rebuild already waiting or running
  for the same Book, run and decision revision absorbs a repeated insert, so
  restarting the server does not duplicate work. A job retries up to 10 times.
- **Locking and impact.** Each job works in one transaction that touches only
  that Book's count and readiness rows. It runs on its own queue, so analysis
  and enrichment never wait for it. A rebuild of every Book takes minutes, not
  seconds.
- **While it runs.** A Book whose counts are not ready is not counted as having
  no Idioms: an Idiom already in study is not withdrawn for want of a
  candidate, and Idioms are offered as each Book's counts become ready.
- **Detecting failure.** A job that exhausts its attempts is `discarded` in
  River: look for jobs of kind `rebuild_idiom_candidate_counts` in state
  `discarded` (or `retryable` for long), and for Books with no row in
  `idiom_candidate_count_readiness` for the current analysis run.
- **Recovery.** Fix the cause in the job's error (a dictionary index that cannot
  be opened is the usual one), then restart the server: startup queues a
  rebuild for every Book still missing ready counts, discarded jobs included,
  because readiness rather than job history decides what is missing.
- **Rollback.** None is needed. The tables are derived data: dropping the
  feature leaves them unread, and the forward fix for wrong counts is a
  builder version bump, which rebuilds every Book on the next start.

### Single-version schema and evidence cutover

Some releases add a new source-extraction or analysis contract that must not
coexist with older writers. The source-structure release
(`000045_source_structure_v2`, [ADR 0103](adr/0103-source-structure-and-poetry-evidence.md))
is the current case. Deploy one version at a time; this procedure is not
deployment permission.

1. **Quiesce the old version.** Stop the web process, which owns the River
   workers: `docker compose stop web`. Confirm no old web process, worker,
   analysis run or one-off maintenance command still writes.
   Mixed old/new writers are unsupported.
2. **Optionally back up.** A manual `pg_dump --format=custom` outside the
   repository is insurance, not an automated rollback step. ADR 0103 does not
   require it.
3. **Apply the additive DDL and start the new version.** Start the new image
   with `docker compose up -d --build web`. On startup the binary applies the
   embedded migrations before it opens the store, serves HTTP or starts River,
   so DDL completes before any v2 write. Verify the migration reached version
   45 with no dirty state, then run the container healthcheck.
4. **Keep one version running.** Do not start the old image again after the
   migration. There is no mixed-writer mode and no supported downgrade after a
   Book adopts v2.
5. **Verify the new state.** The health endpoint returns `ok`; River workers are
   registered; existing v1 snapshots, unit text and analyses are unchanged; a
   newly acquired Book records `schema_version = 2` with the versioned
   convention set; no existing Book changed snapshot without learner
   confirmation.
6. **Adopt deliberately.** Existing Books remain on v1 until a learner confirms
   **Source structure update** at Book level. Do not run a library-wide
   adoption, pre-create candidate snapshots or enqueue automatic reanalysis.

Failure during the migration prevents the server from starting. The migration
runs in a transaction, so the previous schema stays in place; resolve the cause
and retry the same version rather than editing migration history. Failure after
the switch uses the existing stale/failed analysis states and **Re-analyze**;
retries converge on the same extraction and run identity.
`000045_source_structure_v2.down.sql` drops the structure tables and is not a
supported production rollback after v2 adoption. Recovery is retry and
forward-fix only: there is no revert-to-v1 action and no correction or Reading
remapping. Restoring a pre-cutover backup is a break-glass operator
decision, not a downgrade procedure.

## Maintenance commands

These commands run against `MOUSEION_DATABASE_URL`.

- The retired `cmd/greekregister` command has no replacement to run. At startup
  the binary reconciles the embedded Classical catalog manifest and converts
  every pre-upgrade Ancient Greek Book its legacy-rows check counts. The same
  check and conversion share one definition, so a counted Book is never left
  outside the conversion:
  - A Book with a published analysis is reproduced under the current
    interpretation. Matching evidence also records the prepared definition;
    differing evidence leaves the published analysis and corpus untouched so
    the ordinary Analysis update stays outstanding.
  - A Book whose operator import was interrupted after the whole-file source row
    was written has no published analysis. The conversion rewrites the source to
    unit-only content under the Reading-unit key, and the ordinary classical
    preparation path publishes its analysis later.
  - A Book whose Reading unit the manifest later withdrew converts to unit-only
    content under its key and records no prepared definition, so it behaves
    like any other Book with a withdrawn definition instead of blocking the
    installation. A unit withdrawn before its first reconciliation has no
    recorded source format from the retired registration; the conversion reads
    that empty value as the OGA CoNLL-U dialect the old path required.

  In every case the Book, its Reading-unit association, reading evidence, learner
  decisions, vocabulary, completions and current-reading snapshots are kept. A source that cannot be reproduced (for example malformed
  bytes or a pin mismatch) stays whole-file, is reported as skipped in the
  startup log and keeps the catalog fail-closed for a later start; the learner
  copy names a restart as the retry and never a conversion command that does not
  exist.
  The server owns the conversion; it is idempotent and retry-safe, and a failed
  start leaves the previous schema and learner state in place to retry.
  Historical whole-file revisions remain immutable evidence for frozen Readings;
  the Book's current source is the Reading unit.
- `go run ./cmd/greekhitrate` — reports how many of the installation's Ancient
  Greek vocabulary identities resolve an unambiguous LSJ dictionary entry (the
  entry a Greek card shows) alongside the Wiktionary hit rate, so the operator
  can judge how much meaning evidence cards will carry. It needs both
  `MOUSEION_DATABASE_URL` and `MOUSEION_DICTIONARY_INDEX`, prints counts only
  (overall and per part of speech) and never any Greek text, and fails with a
  clear message when the index is older than the Ancient Greek or LSJ format and
  must be rebuilt with `make dictionary-index`.
- The one-time `cmd/backfill` Reading command was removed with the retired
  Inbox state and stored dispositions (ADR 0117, ADR 0153). No current
  maintenance command replaces it. See
  [Reading Collection Browsing](features/collection-browsing.md#upgrading-existing-accounts).

### One-off cleanup: orphan sources from Calibre re-pushes

Before [#4291](https://github.com/justin-hayes/mouseion/issues/4291), a Calibre
re-push that changed the first EPUB `dc:identifier` could leave an extra
Source material, its Content revision and its extracted snapshot on the Book.
The current Library file could still point to the old revision even though it
contained the new EPUB. For [#4296](https://github.com/justin-hayes/mouseion/issues/4296),
the instance operator owns the cleanup and reviews each Book and source with
the learner as needed. Run this only after deploying the fix for #4291.

**Inventory.** In `psql` against the instance database, list all sources for
Books with more than one, with their current revision, snapshot and Analysis
evidence:

```sql
WITH multiple_sources AS (
    SELECT owner_id, book_id
    FROM public.source_materials
    WHERE book_id IS NOT NULL
    GROUP BY owner_id, book_id
    HAVING count(*) > 1
)
SELECT s.owner_id, s.book_id, b.book_title, s.id AS source_id,
       s.source_identifier, s.media_type, s.created_at,
       s.current_content_revision_id, s.current_snapshot_id,
       s.id::text = b.source_id AS book_current_source,
       EXISTS (
           SELECT FROM public.analysis_runs r
           WHERE r.owner_id = s.owner_id AND r.source_material_id = s.id
       ) AS has_analysis_run
FROM multiple_sources m
JOIN public.source_materials s USING (owner_id, book_id)
JOIN public.my_books_evidence b
  ON b.book_owner_id = s.owner_id::text AND b.book_id = s.book_id::text
ORDER BY s.owner_id, s.book_id, s.created_at, s.id;
```

Separately, find Library files whose Document digest is absent from the
revision they point to. Pending files have no revision and are excluded:

```sql
SELECT f.owner_id, f.book_id, f.id AS file_id, f.provenance, f.received_at,
       f.sha256, f.document_digest, f.content_revision_id, r.source_material_id
FROM public.library_files f
JOIN public.source_content_revisions r
  ON r.owner_id = f.owner_id AND r.revision_id = f.content_revision_id
WHERE NOT EXISTS (
    SELECT FROM public.source_content_revision_document_digests d
    WHERE d.owner_id = f.owner_id AND d.revision_id = f.content_revision_id
      AND d.document_digest = f.document_digest
)
ORDER BY f.owner_id, f.book_id, f.id;
```

A second source or a digest mismatch alone does not establish that #4291
caused it. Compare the retained and suspect sources' identifiers and timestamps
with the Calibre re-push. To find all Library files referencing a suspect source,
replace the mismatch query's `WHERE NOT EXISTS (...)` with a filter on the
reviewed `r.owner_id` and `r.source_material_id`. To corroborate a suspect
source, inspect the owner's `processing_history` rows with
`operation = 'epub.import'` and `details->>'source_material_id'` equal to its ID.
Where available, compare
`details->>'catalog_digest'` (`sha256:` plus the uploaded file's SHA-256) and
`details->>'document_digest'` with the affected file or the learner's EPUB.
Keep legitimate sources and leave ambiguous cases for further investigation.

**Repair the Library file first.** For a confirmed affected Book with a
mismatched file or a Library file that still references the orphan, have the
learner re-push the intended EPUB from the same Calibre Book, then let
Preparation finish. Check the push targets the same Mouseion Book and uses
different EPUB bytes from its current Library file: a byte-identical push
skips acquisition. For the same intended edition, re-export the EPUB with
unchanged Main text. Verify the replacement is current, points to a revision
of the source being kept, and no longer appears in the digest mismatch query.
This lets normal acquisition verify and record the file's digest and prepare
its content. Do not copy the digest into the old revision's accepted set or
point the file at the orphan. If the repair cannot be verified, stop on that
Book and leave its sources in place.

**Delete one confirmed orphan at a time.** Stop all Mouseion servers and
workers using the database, and take a restorable PostgreSQL and object-store
backup before deleting. Re-check the inventory on the stopped instance. In
`psql`, replace the four UUID placeholders with the reviewed IDs. Leave
`ROLLBACK` in place for the first run. If it returns the expected source and
`DELETE 1` with no error, rerun with the same IDs and `COMMIT` in place of
`ROLLBACK`. The Book's current source must still be the one selected for
retention. The statement protects sources with Analysis evidence or a Library
file reference and skips Books with an unresolved digest mismatch.

```sql
\set ON_ERROR_STOP on
\set owner_id 'OWNER_UUID'
\set book_id 'BOOK_UUID'
\set keep_id 'CURRENT_SOURCE_UUID'
\set orphan_id 'ORPHAN_SOURCE_UUID'

BEGIN;
DELETE FROM public.source_materials s
WHERE s.owner_id = :'owner_id'::uuid AND s.book_id = :'book_id'::uuid
  AND s.id = :'orphan_id'::uuid AND s.id <> :'keep_id'::uuid
  AND s.media_type = 'application/epub+zip'
  AND EXISTS (
      SELECT FROM public.my_books_evidence b
      WHERE b.book_owner_id = s.owner_id::text AND b.book_id = s.book_id::text
        AND b.source_id = :'keep_id'
  )
  AND NOT EXISTS (
      SELECT FROM public.analysis_jobs j
      WHERE j.owner_id = s.owner_id AND j.source_material_id = s.id
  )
  AND NOT EXISTS (
      SELECT FROM public.analysis_runs r
      WHERE r.owner_id = s.owner_id AND r.source_material_id = s.id
  )
  AND NOT EXISTS (
      SELECT FROM public.corpora c
      WHERE c.owner_id = s.owner_id AND c.source_material_id = s.id
  )
  AND NOT EXISTS (
      SELECT FROM public.library_files f
      JOIN public.source_content_revisions r
        ON r.owner_id = f.owner_id AND r.revision_id = f.content_revision_id
      WHERE r.owner_id = s.owner_id AND r.source_material_id = s.id
  )
  AND NOT EXISTS (
      SELECT FROM public.library_files f
      WHERE f.owner_id = s.owner_id AND f.book_id = s.book_id
        AND f.content_revision_id IS NOT NULL
        AND NOT EXISTS (
            SELECT FROM public.source_content_revision_document_digests d
            WHERE d.owner_id = f.owner_id AND d.revision_id = f.content_revision_id
              AND d.document_digest = f.document_digest
        )
  )
RETURNING s.owner_id, s.book_id, s.id, s.source_identifier;
SET CONSTRAINTS ALL IMMEDIATE;
ROLLBACK;
```

The foreign keys cascade from the source to its revisions and digest sets,
and to its snapshots and extracted units. The [object cleanup
sweep](#object-cleanup-sweep) handles unreferenced objects after restart; do
not delete objects by hand.

Record the reviewed IDs and committed results. A failed transaction leaves the
rows intact; roll it back if the session remains open and re-check before
retrying. A committed deletion is idempotent: the same IDs return `DELETE 0`
because the orphan is gone. If `DELETE 0` is unexpected, investigate before
retrying. Re-run both inventories before restarting Mouseion. If a committed
deletion was wrong, stop all writers and recover from the pre-deletion database
and object-store backup together; there is no undo SQL.

Dated one-time cutover records are kept in
[`archive/operations/`](archive/operations/).

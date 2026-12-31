# ADR 0214: Every merge to main is published

Status: **Accepted; implementation follows [#4454](https://github.com/justin-hayes/mouseion/issues/4454)** · Date: 2026-12-29 · Author: Justin + OpenCode

Specified in [#4454](https://github.com/justin-hayes/mouseion/issues/4454).

Amends [ADR 0210](0210-cluster-deployment-contract.md) §1: a main build shares
one version for the chart and the images it builds, and its chart may point to
an earlier web or NLP image by digest (§1 and §2 below). Tagged releases and
the rest of ADR 0210 are unchanged.

## Context

ADR 0210 publishes Mouseion only when a version is tagged. Merges to `main` are
frequent, about eight a day, so a cluster that runs tagged releases falls
behind unless someone tags, and copies digests, by hand.

Publishing each merge as a release would not fit. Self-hosters would see several
releases a day that are not meant for them. Rebuilding both images every time
would also restart the NLP service, and interrupt its analysis, when only the
web server changed.

## Decision

Every merge to `main` that changes what runs is tested and then published as a
**main build**. A main build is separate from a tagged release, which continues
as ADR 0210 §1 describes. Merges made in quick succession may be combined into
one main build of the newest commit.

### §1 Main builds and their version

A main build's version is `0.0.0-main.<run number>.<run attempt>`, from the
GitHub Actions run that publishes it.

- It is valid SemVer without `+`, so it can be an image tag and a chart version
  (ADR 0210 §1).
- It is a prerelease of `0.0.0`, so it sorts below every release. Between main
  builds, the higher run number is newer, then the higher attempt.
- A rerun has a new attempt number, so it never meets a version that an earlier
  attempt already published. A published version still never changes.

Release tags never use the `0.0.0-main.` namespace, so every `0.0.0-main.*`
version is a main build.

The chart and the images built in that run share this version. An image that is
not rebuilt keeps its earlier version, and the chart refers to it by digest
(§2).

The version does not name the commit, so the packages record it:

| Where | Key | Value |
|---|---|---|
| Each image the run builds | Label `org.opencontainers.image.revision` | The commit the image was built from |
| Chart | Annotation `io.github.justin-hayes.mouseion/commit` | The commit the main build was made from |
| Chart | Annotation `io.github.justin-hayes.mouseion/app-migrations` | The number of up migrations (`migrations/*.up.sql`) |
| Chart | Annotation `io.github.justin-hayes.mouseion/river-version` | The version of the `github.com/riverqueue/river` module in `go.mod` |

The last two exist because the web server applies the application's migrations
and then River's at startup (ADR 0210 §4), and an older server does not know a
newer schema. Comparing them between two charts shows whether going back is
safe. Release charts have none of these annotations, so for a release the
answer is unknown.

A main build creates no GitHub Release, and no `latest` tag exists.

### §2 What is rebuilt

The publishing run compares its commit with the commit in the newest main
chart's annotation, or with the last release when there is no main chart yet.

- The web and NLP images are decided separately. An image is rebuilt only if one
  of its inputs changed: a file its Dockerfile copies from the repository, the
  Dockerfile itself, or `.dockerignore`. `.dockerignore` is an input of both
  images, because it decides which files each build can see.
- An image whose inputs did not change is not rebuilt. The new chart keeps the
  digest from the chart it was compared with, so that image's Pod has no new
  image to restart for.
- If only the chart changed, a new chart is published with both earlier digests.
- If neither image nor the chart changed, nothing is published. A
  documentation-only merge therefore restarts nothing.

### §3 Checks before publication

These pass on the merged commit before anything is published:

- the unit, NLP and integration tests;
- the container smoke test;
- the chart checks and the chart cluster test.

A pull request's CI is not enough. It does not run on `main`, and the required
checks do not require a branch to be up to date with `main`. Two pull requests
can each pass alone and fail together, and the merged commit is the first place
where they meet. After this decision, a merge is also the last human decision
before learners get the change.

## Consequences

- A merge can reach the cluster without a tag. Deploying it is the platform's
  decision. After a main build is published and verified, the main-build
  workflow starts the platform's updater, which pulls the public chart and
  chooses the build itself
  ([alexandria-infra ADR 0017](https://github.com/justin-hayes/alexandria-infra/blob/main/docs/adr/0017-mouseion-deploys-itself.md) §2).
- For that, this repository holds one credential for the platform: the key of
  the GitHub App `alexandria-mouseion-starter`, in the environment
  `platform-start`, which only the branch `main` may use. The App is installed
  only on `alexandria-platform`, with Actions write and metadata read. It
  cannot push code or change pins. A holder of its key can start, re-run,
  cancel and delete workflow runs there, disable or enable workflows, and
  delete logs, caches and artifacts. That risk is accepted.
- The two images behind one chart can come from different commits. To trace a
  running image, read its revision label; to trace the deployed build, read the
  chart's commit annotation.
- The checks run again after the merge, which costs CI time and delays each
  main build until they finish.
- A new file copied into an image must also be recognised as an input, or a
  change to it would not be published. A test must compare the inputs with the
  Dockerfiles.
- Main builds accumulate in the registry. They are kept, because going back
  needs them.
- Self-hosters can ignore main builds and keep installing tagged releases.

## Related

- [ADR 0209](0209-nlp-service-runs-models-in-a-stopped-process.md): the NLP
  service, which an unnecessary restart would interrupt.
- [ADR 0210](0210-cluster-deployment-contract.md): the packages, the chart and
  migrations at startup; its §1 is amended here.

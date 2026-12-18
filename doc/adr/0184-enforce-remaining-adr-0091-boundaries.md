# ADR 0184: Enforce the remaining ADR 0091 package boundaries

Status: **Accepted; amends [ADR 0091](0091-go-package-layering.md) in its §3, §4, §5 and §6, and adds rules; §1 and §4 amended 2026-12-17 by [#3833](https://github.com/justin-hayes/mouseion/issues/3833)** · Date: 2026-12-12 · Author: Justin + OpenCode

Amended 2026-12-17 by [issue #4184](https://github.com/justin-hayes/mouseion/issues/4184) (part of [spec #3833](https://github.com/justin-hayes/mouseion/issues/3833)): §4's closure now covers `cmd/fixtureserver` as well as the fixtures store, and records the leaf packages `internal/studyrules` and `internal/jobqueue`; §1's web app allow list drops `analysis` and `study` and adds `studyrules`.

This ADR is the amendment [ADR 0091](0091-go-package-layering.md)'s status line
names. It refreshes ADR 0091 §6's web app allow list, restates ADR 0091 §3's
persistence importers, extends ADR 0091 §4 to a dependency closure over the
fixtures store and the fixture server, pins
ADR 0091 §5's test-infrastructure guarantee for `cmd/server`, and adds the
NLP-transport and web-app-consumer rules. Where this ADR and ADR 0091
disagree, this ADR wins. ADR 0091 remains the base decision, and its body is
unchanged.

Decided in [spec #3720](https://github.com/justin-hayes/mouseion/issues/3720)
and recorded in [issue #3787](https://github.com/justin-hayes/mouseion/issues/3787).
The follow-up issues named per section enforce the rules. The direct-import
rules start with zero violations. The fixture-server half of §4's closure was
added by the 2026-12-17 amendment and lands as a ratchet (§4).

## Context

ADR 0091 decides Mouseion's Go package layering, and depguard enforces most of
it. The guardrails review of 2026-12-11 found boundaries that are documented
but unchecked, and boundaries that hold today only by accident:

- The web app's allow list is prose only, and it is out of date. Non-test
  `internal/webapp` files import 21 internal packages, nine of which ADR 0091
  §6 does not list; the list also names four retired packages and two that only
  test files import.
- Persistence is denied in the web app, the fixtures store and the fixture
  server, but allowed everywhere else. The reading feed and the lemma decision
  workflow import it only to name sentinel errors that are aliases of domain
  values.
- Only `internal/analyzer` imports the generated NLP gRPC stubs, but nothing
  keeps it that way.
- Only the two `cmd/` binaries import the web app, but nothing keeps it a leaf.
- depguard checks direct imports only, so nothing keeps test infrastructure out
  of `cmd/server` or database code out of `cmd/fixtureserver`.

The observed graph is evidence, not the decision. The rules below pin the
boundaries the other packages rely on and decide the cases the graph leaves
open.

## Decision

Each section names one rule, the reason for it, and the citation its depguard
message or closure test uses: `ADR 0184 §N`. "Test files" means `_test.go`
files, including integration-tagged ones. A rule that names a package covers
its non-test files unless it says otherwise. "Dependency closure" means the
transitive import graph reported by `go list -deps`. Every deny message closes
with the sentence in §7.

### 1. Web app allow list, refreshed

The web app stays a presentation leaf. Its non-test files may import:

- the standard library;
- `github.com/a-h/templ` (including its `/runtime` package),
  `golang.org/x/text`;
- the module-root packages `github.com/justin-hayes/mouseion/calibre-plugin`
  and `github.com/justin-hayes/mouseion/koreader`, which embed the plugin
  bundles the Devices page serves and carry no database or transport code;
- these internal packages: `analyzer`, `auth`, `canonicalization`,
  `cardpolicy`, `classical`, `conllu`, `constructions`, `dictionary`, `domain`,
  `enrichment`, `lemmadisplay`, `lemmareview`, `readingintent`,
  `sentencequality`, `sourceevidence`, `studycard`, `studyrules` (database-free
  Study functions: scheduling, reports, availability, dictionary pin), `syntax`,
  `syntax/agdt` and `webauth`.

The 2026-12-17 amendment drops `analysis` and `study` from the list. Both
import pgx and persistence by design, because they own transactions with River
inserts (§2), so while the web app names anything in them the fixture server
links database code (§4). It adds `internal/studyrules`, which holds the
database-free Study behavior the web app and the fixture server use:
reviewing a word, reconciling Study reports, the scheduler, the availability
check and the dictionary pin. `studyrules` may import `domain`, `cardpolicy`,
`enrichment`, `sourceevidence`, go-fsrs and River core, but not
`internal/persistence`, `gen/sqlc`, pgx or River's pgx driver (`riverpgxv5`).
`study` imports `studyrules` rather than keeping copies. Web app test files
may still import `analysis` and `study` under ADR 0091 §6.

The refreshed list drops `cataloguesync`, `opds` and `prepareddeck` (retired
by ADR 0136 and ADR 0147) and `deploysecret` (retired by #3237). It also drops
`analysisinsights` and `epub`: no non-test web app file imports them, and
ADR 0091 §6's test-file allowance already covers their test use. ADR 0091
§6's persistence denial in non-test files stands, and the existing test-file
denials and allowances are unchanged.

Every package the web app imports but ADR 0091 §6 did not list gets an
explicit decision. All nine are approved:

| Package | Why the web app may import it |
| --- | --- |
| `internal/cardpolicy` | Study card-selection policy values; imports only canonicalization. |
| `internal/conllu` | CoNLL-U serialisation of a published analysis for download; a pure formatter. |
| `internal/constructions` | Construction detectors and view values over a frozen parse (ADR 0123). |
| `internal/dictionary` | The attribution notices the Study card prints for the dictionary entry it shows. |
| `internal/sentencequality` | The evidence gate that decides whether a sentence may carry a Study card. |
| `internal/sourceevidence` | Evidence-classification values and source labels (ADR 0052). |
| `internal/studycard` | Study card text and highlight helpers over domain values. |
| `internal/syntax` | The source-neutral syntax tree the sentence views render. |
| `internal/syntax/agdt` | The AGDT reader for that tree; a distinct path from `internal/syntax`, and the rule names both. |

None of the nine depends on persistence, pgx or River, directly or
transitively, and each is a pure helper over presentation or domain values.
No use moves behind a service: a wrapper would only forward calls the web app
already composes. A new internal dependency still requires amending this ADR.

**Enforcement.** A strict depguard rule for the web app's non-test files allows
exactly the list above and cites this section. Its deny entries keep the
persistence citation. [#3792](https://github.com/justin-hayes/mouseion/issues/3792)
adds it. [#4188](https://github.com/justin-hayes/mouseion/issues/4188) adds
`studyrules` to it, and [#4189](https://github.com/justin-hayes/mouseion/issues/4189)
drops `analysis` and `study`.

**Why.** Handlers render state and route intent. A handler that reaches around
the list can fork a rule the domain or a service owns, and a dependency added
without a decision is how ADR 0091 §6's list drifted from reality. The nine
approved packages carry no data access; the list is the boundary, not a
suggestion.

### 2. Persistence importers

In non-test code, `internal/persistence` may be imported only by:

- `cmd/`, including the operator commands (`cmd/server`, `cmd/greekhitrate`,
  `cmd/glossreview`);
- `internal/analysis` and `internal/study`, the transaction owners; and
- `internal/persistence` itself.

Test files in any package may import it.

At the time of this decision, the reading feed and the lemma decision workflow
are the only violators. Each names only sentinel errors: `persistence.ErrNotFound`,
`persistence.ErrVocabularyBrowseCountsPending` and
`persistence.ErrVocabularyBrowseCountsUnavailable`, all aliases of domain
values. [#3788](https://github.com/justin-hayes/mouseion/issues/3788) replaces
them with the domain names and drops the import;
[#3789](https://github.com/justin-hayes/mouseion/issues/3789) then enables the
lax rule, citing this section.

**Why.** Services reach storage through the interfaces they declare, and only
the packages that hold a `pgx.Tx` for River's transactional enqueue need the
adapter by name (ADR 0010). A service holding persistence can query around its
own store interface and restate a rule the domain owns. The `cmd/` composition
roots wire the concrete store, as ADR 0120 records.

### 3. NLP transport

In non-test code, the generated NLP gRPC stubs
(`github.com/justin-hayes/mouseion/gen/go/mouseion/v1`) may be imported only by
`internal/analyzer`. Test files may import them.
[#3790](https://github.com/justin-hayes/mouseion/issues/3790) adds the lax rule,
citing this section.

**Why.** The generated types change with `proto/` and expose one transport.
Keeping them behind the analyzer means a new caller uses the analyzer's
interface instead of binding itself to the protobuf surface and the NLP
service's wire contract.

### 4. Fixtures store and fixture server closure

ADR 0033 says the browser-acceptance fixture server binds no PostgreSQL.
ADR 0091 §4 already forbids `internal/fixtures` and `cmd/fixtureserver` from
importing `internal/persistence`, `gen/sqlc` or pgx directly, and depguard
enforces that.

This section covers the dependency-closure half: in non-test code, neither
`internal/fixtures`'s nor `cmd/fixtureserver`'s `go list -deps` closure
contains `internal/persistence`, `gen/sqlc` or `github.com/jackc/pgx/...`, so
ADR 0033's "no database" is checked at build time.
[#3796](https://github.com/justin-hayes/mouseion/issues/3796) adds the
repository-architecture test for the fixtures store, and
[#4185](https://github.com/justin-hayes/mouseion/issues/4185) adds the one for
`cmd/fixtureserver`. Both cite `ADR 0184 §4`, name the import chain on
failure, and run under `go test ./...`.

The fixture-server test lands as a ratchet. When the 2026-12-17 amendment was
made, four import edges still pulled database code into the fixture server:
`internal/webapp` → `internal/analysis`, `internal/readingintent` →
`internal/analysis`, `internal/webapp` → `internal/study` and
`cmd/fixtureserver` → `internal/study`. #4185's test allowlists exactly those
edges; it fails on any path that crosses none of them and on any allowlisted
edge that no longer exists. Each move deletes its own entry, and
[#4189](https://github.com/justin-hayes/mouseion/issues/4189) deletes the
allowlist, from which point the assertion holds unconditionally.

Two leaf packages carry what those edges carried without database code:

- `internal/studyrules` holds the database-free Study behavior (§1). Its
  limits are those §1 states.
- `internal/jobqueue` holds the River queue and kind names that `analysis` and
  `readingintent` share. It imports only the standard library, and its string
  values match the names it replaces, so jobs enqueued before a deploy are
  still worked after it.

Neither may import `internal/persistence`, `gen/sqlc` or pgx. The
fixture-server closure test enforces this, because the fixture server links
both.

The queue and kind names are not in `internal/domain`. They would import
nothing, but a River queue or kind name is a transport detail, and ADR 0091 §1
keeps the domain to the decisions every adapter shares, free of any one
transport's vocabulary.

**Why.** A direct-import ban cannot keep a second adapter from pulling in the
adapter it replaces. The dependency closure is the seam that can.

### 5. Server closure

`cmd/server`'s dependency closure contains none of the test infrastructure:

- `internal/fixtures`;
- `internal/storecontract`;
- `internal/testutil`;
- `internal/testwrite`;
- `internal/analyzer/analyzertest`.

The property holds today: `go list -deps ./cmd/server` names none of them.
[#3793](https://github.com/justin-hayes/mouseion/issues/3793) adds the
repository-architecture test that keeps it true, cites this section and names
the import chain on failure. It runs under `go test ./...`.

**Why.** Test infrastructure starts containers, clones databases, encodes
cross-adapter contracts and supplies test doubles. None of that belongs in the
production binary. Test files are not linked, so the closure is the right
seam: a source-level import assertion would miss a transitive path.

### 6. Web app consumers

No package outside `cmd/` may import `internal/webapp`. Files inside
`internal/webapp` are exempt, because a package does not import itself. Test
files are included unless a test somewhere else proves it needs the web app;
that file then gets a narrow exemption in the rule, commented with its reason.
Today `cmd/server/main.go`, `cmd/fixtureserver/main.go` and
`cmd/fixtureserver/main_test.go` are the only importers, and all sit under
`cmd/`. [#3791](https://github.com/justin-hayes/mouseion/issues/3791) adds the
lax rule, citing this section.

**Why.** The web app is a presentation leaf: it composes services and renders
them. A non-`cmd/` importer would invert the layering and let a service depend
on its own HTTP surface.

### 7. Deny messages and suppressions

Every depguard deny message for a rule in this ADR cites the section as
`ADR 0184 §N`, names the allowed importers, and closes with exactly:

> To add a package, amend ADR 0184.

The sentence tells an agent and a reviewer what to do instead of suppressing
the rule, which is the point of citing a section. A closure test's failure
message names the forbidden package and the import chain, and cites the same
section.

A `//nolint:depguard` directive must give a reason that names ADR 0184 and the
follow-up issue that removes it, following ADR 0091 §7. A configuration
exception scoped to named files is preferred over an inline directive. The
rules in this ADR ship with no suppressions.

## Alternatives considered

- **Keep the web app allow list in prose and review.** Rejected. Review is how
  ADR 0091 §6 drifted from the imports. The strict rule makes a new dependency
  a deliberate amendment.
- **Move each of the nine packages behind a service.** Rejected. None reaches
  persistence, pgx or River; each is a pure helper over presentation or domain
  values, and a service would be a pass-through.
- **Keep `analysisinsights` and `epub` on the non-test allow list.** Rejected.
  Only test files import them. Keeping them would make the list a superset of
  the real surface rather than a statement of it.
- **Allow persistence only in `cmd/`.** Rejected. Analysis and study enqueue
  River jobs in the same transaction as the durable state they write (ADR 0010,
  ADR 0134), so they own the adapter for that transaction.
- **Fix the fixture-server closure here.** Deferred at first: the web app,
  `readingintent` and `study` reached the database by design, so §4 then pinned
  only the fixtures store's closure;
  [#3833](https://github.com/justin-hayes/mouseion/issues/3833) owned the full
  `cmd/fixtureserver` closure. The 2026-12-17 amendment adopted it once the
  plan moved the four edges into `domain`, `classical`, `studyrules` and
  `jobqueue`.

## Consequences

- [#3788](https://github.com/justin-hayes/mouseion/issues/3788) removes the two
  stray persistence imports and
  [#3789](https://github.com/justin-hayes/mouseion/issues/3789)–[#3792](https://github.com/justin-hayes/mouseion/issues/3792)
  add the depguard rules. Every rule starts at zero violations.
- [#3793](https://github.com/justin-hayes/mouseion/issues/3793) and
  [#3796](https://github.com/justin-hayes/mouseion/issues/3796) add the closure
  tests. [#3794](https://github.com/justin-hayes/mouseion/issues/3794),
  [#3795](https://github.com/justin-hayes/mouseion/issues/3795) and
  [#3797](https://github.com/justin-hayes/mouseion/issues/3797) move the
  fixture store onto domain types so its closure can be pinned.
- [#4185](https://github.com/justin-hayes/mouseion/issues/4185) adds the
  fixture-server closure ratchet;
  [#4186](https://github.com/justin-hayes/mouseion/issues/4186)–[#4188](https://github.com/justin-hayes/mouseion/issues/4188)
  move the four edges into `domain`, `classical`, `jobqueue` and `studyrules`;
  and [#4189](https://github.com/justin-hayes/mouseion/issues/4189) deletes
  the ratchet's allowlist and narrows the web app's depguard allow list.
- A forbidden direct import fails `make lint-go`; a forbidden transitive import
  fails `go test ./...`. Both messages cite `ADR 0184` and say how to propose
  an addition, so the fix is a design change or an amendment, not a
  suppression.
- Adding an internal package to §1, a persistence importer to §2, an NLP-stub
  importer to §3 or a web app consumer to §6 requires amending this ADR.
- [#3798](https://github.com/justin-hayes/mouseion/issues/3798) corrects the
  architecture document's code map to match the graph.
- Rules for Python code and restructuring persistence's projection logic are
  out of scope.

## Related

- [ADR 0091: Go package layering](0091-go-package-layering.md) — the base
  decision this ADR amends.
- [ADR 0033: Deterministic in-memory fixture server](0033-browser-acceptance-harness.md)
  — the fixture server binds no PostgreSQL.
- [ADR 0088: Fixture adapter transitions are held to store contracts](0088-fixture-adapter-transition-store-contracts.md)
  — the two adapters behind the web app's interfaces.
- [ADR 0052: The domain owns evidence classification](0052-domain-owns-evidence-classification.md)
  — why the web app may name evidence values but not decide them.
- [ADR 0123: Constructions are a derived, versioned reading of a frozen parse](0123-constructions-are-a-derived-reading.md)
  — the construction detectors the web app renders.
- [ADR 0147: Retire OPDS catalog connections](0147-retire-opds-catalog-connections.md)
  and [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
  — the retired packages dropped from ADR 0091 §6.

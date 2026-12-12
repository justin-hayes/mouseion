# Latin reader packaging: `ola-conllu` unchanged, or a thin adapter

**Research date:** 2026-12-12

**Ticket:** [#3861](https://github.com/justin-hayes/mouseion/issues/3861), under
the wayfinder map [#3857](https://github.com/justin-hayes/mouseion/issues/3857)
(Latin graded readers as a Mouseion analysis in the Classical catalog).

**Scope:** What a Mouseion analysis needs to enter the Classical catalog through
the existing `ola-conllu` path unchanged, and what the cheapest alternative
costs. Built on [#2302](https://github.com/justin-hayes/mouseion/issues/2302)
(`doc/research/graded-reader-import-path.md` on
`research/graded-reader-import-path`), ADR 0116, ADR 0132 and ADR 0133.

**Method:** Code read at `a9decb6ea` (`origin/main`; line numbers are against
it). The two hosting facts were checked on 2026-12-12 with small HTTP Range
requests and a generic user agent. Nothing about the project was sent.

## Short answer

- **Reuse unchanged is feasible for the parse and fetch path.** A purpose-built
  zip with two top-level members satisfies it, and both GitHub release assets
  and Zenodo honour Range after redirects. Nothing in the fetch path needs the
  real OLA archive's nesting.
- **It is not feasible for the gates.** Every `ola-conllu` Work is a "Latin
  Work" to the generator, and a Latin Work with no translation is refused by a
  gate no reviewer note can clear (section 5). So "unchanged" holds only if the
  reader ships a pinned English translation, or the gate is amended.
- **The thin adapter is cheap** (one parser function and about five
  switch/guard edits, no migration, no Greek code path touched) but it is not
  cheaper than the zip for fetching. Its real benefit is that the pin is one
  ordinary file, stored durably in the installation. It still has to
  generalise the gates, because they are keyed on the format.
- **Recommendation:** package as `ola-conllu` in a small stored zip for the
  pilot, with the gate change as an ADR decision either way. Revisit a thin
  format only if the reader needs a Citation scheme or a layout the PAULA shape
  cannot express. Details in section 8.
- **#2302's translation-key finding is stale.** `reference_translations` has been
  keyed by `(translation_pin_sha256, citation)` since migration 000050, so there
  is no collision with other Latin Works (section 7).

## 1. What an `ola-conllu` pin requires

### 1.1 Pin shape

`SourcePin` (`internal/classical/types.go:92-103`) carries `Layer`, `FileName`,
`Size`, `SHA256`, `Format` and, for `ola-conllu`, exactly two `Members`
(`validateMembers`, `types.go:140-163`): the CoNLL-U first, then the PAULA
Citation member. The single-file columns repeat the CoNLL-U member. Each
`ArchiveMember` (`types.go:111-136`) names `Name`, `HeaderOffset`,
`CompressedSize`, `Size`, an 8-hex `CRC32` and a 64-hex `SHA256`.

### 1.2 Archive and member requirements

- **Layer.** `fetchKind: "archive-range"` with `archiveURL` (absolute http(s)),
  `archiveSize > 0` and a non-empty `record` (`types.go:486-497`). `release` or
  `commit` is also required (`types.go:471-473`) as is the
  `deployerRegisterRow`. The layer's `files` list carries the reviewed `size`
  and `sha256` of both members (`validateFiles`, `types.go:532-548`).
- **Stored containers are only required for nesting.** `olaarchive.Extract`
  accepts a member that is stored (method 0) or deflated (method 8)
  (`internal/olaarchive/olaarchive.go:93-110`). Only a nested member, one inside
  an inner zip, needs a stored container, because the pin must name an absolute
  offset in the outer archive (`directory.go:146-181`, ADR 0132 "Nested
  members"). **A top-level member needs no nesting and may be deflated.** The
  `container` fields on `SourceSpec` (`types.go:606-615`) are optional.
- **The window.** The fetch asks for `header(30) + len(name) + 1024 + compressedSize`
  bytes from `HeaderOffset`, clamped to the archive (`olaarchive.go:34-43`). The
  local header must carry the pinned name, and, unless a data descriptor is
  used, the pinned compressed size (`olaarchive.go:56-91`). The CRC-32, size and
  SHA-256 of the inflated bytes must match.
- **Per-member cap.** `member.Size > maxClassicalSourceBytes` is refused as
  oversize before any request (`classical_preparation.go:675`).
- **Generator input.** The generator opens the archive from the maintainer's
  upstream directory by `path.Base(archiveURL)`, reads its central directory and
  pins each member's offset, CRC and SHA-256 itself
  (`internal/classicalmanifest/latin.go:19-93`). It also compares the member's
  size and SHA-256 with `layers.json`.

**A small purpose-built zip satisfies all of this.** The repo already tests with
one: `internal/classicalmanifest/testdata/latin/layers.json:1` is a synthetic
`archive-range` layer over a 1,366-byte archive, with two members.

### 1.3 CoNLL-U the parser accepts (`internal/ancientgreek/olasrc.go`)

`parseOlaConllu` (`olasrc.go:119-132`) and `parseOlaTokenLine` (`olasrc.go:169-214`):

- **Sentence headers.** Only `# absolute_id = <value>` starts a sentence and
  names it `ola-<value>`. `# clause_id` and `# file` are ignored (`olasrc.go:154-158`,
  `acceptLine`). A sentence with no header gets `ola-<ordinal>`
  (`olasrc.go:160-164`). So the headers are optional; a blank line ends a
  sentence. A reader needs no OLA-specific comments.
- **Columns.** Exactly ten tab-separated columns (`olasrc.go:171-174`):
  1. ID: an integer (a multiword range `1-2` is refused, `olasrc.go:175-178`);
  2. FORM and 3. LEMMA: non-empty;
  3. column 4 is the native AGDT part of speech, one letter (`olaPostag`,
     `olasrc.go:222-230`); known values are `n v a d l g c r p m i u` plus `e`
     for Latin (`ogasrc.go:694`, `validateNativePOS`), and an ellipsis token;
  4. column 6 is FEATS as `Key=v` pairs, `|`-separated. Keys are
     `Person Number Tense Mood Voice Gender Case Degree`; **each value is one
     AGDT letter**, not a UD value (`olaFeatureSlots`, `olasrc.go:27-29`, and
     `olasrc.go:233-247`);
  5. column 7 is the head, a non-negative integer, and 8. DEPREL is the AGDT
     relation stored verbatim;
  6. column 10 is a token reference `t_<n>` or `e_<n>` (underscore-separated
     digit groups only, `numberedReference`, `ogasrc.go:236-253`).
- **Column 5 (XPOS) and column 9 (DEPS)** are not read.
- **The `_CO`, `_AP`, `_ExD` suffixes** are not parsed here. The relation is
  stored verbatim and the suffix is split at read time
  (`internal/syntax/agdt/agdt.go:52`, `:259`, `ReadLatinRelation`). A reader
  analysis may use them or may omit them; both are read.
- **The lemma artefact digit.** `latinDialect.decodeLemma` strips **one**
  trailing ASCII digit (`et1` becomes `et`) and records no discriminator
  (`olasrc.go:306-318`). A lemma with no trailing digit is untouched. A lemma
  that still has a digit after that (`rex12` becomes `rex1`) keeps its token
  but fails Latin vocabulary admission. A reader analysis therefore
  **must not carry trailing digits** it means as homograph numbers; they would
  be dropped, not honoured.

### 1.4 PAULA Citation member (`olasrc.go:55-115`)

An XML `featList` of `feat` elements with an `xlink:href="#t_<n>"` and a
`value`. Every token reference in the CoNLL-U must have exactly one entry
(`olasrc.go:200-203`, duplicates refused, `olasrc.go:107-109`). The value is the
Citation: underscore-joined components are read as dots (`1_1_1` becomes
`1.1.1`), a value mixing both separators is refused, and the result must pass
the shared Citation grammar (`paulaCitation`, `olasrc.go:130-142`). That
grammar is ADR 0132's widened one (number with optional letter suffix, or a
named section from a closed list). It is what lets a reader's lesson/section
numbering through, and `ParseOlaSource` refuses the whole Work when any token
lacks a Citation.

### 1.5 What else is language-keyed

- `doc.latin` is set by the OLA parser (`olasrc.go:121`). `Interpret` refuses a
  document whose `latin` flag disagrees with the definition's language
  (`ogasrc.go:295`), so Latin dialect, spacing and enclitic rules follow the
  parser, and the definition's `Language` must be `la`. A reader's language is
  `la` in any case.
- The generator rejects `ola-conllu` for any non-Latin override
  (`generate.go:244-246`).

## 2. Hosting facts

Checked 2026-12-12. Every request sent only a generic user agent, an
`Accept-Encoding: identity` header (the same one the code sends,
`classical_preparation.go:688`) and `Range`.

| Host | Request | Result |
| --- | --- | --- |
| GitHub release asset (`github.com/<owner>/<repo>/releases/download/<tag>/<asset>`, a well-known public repo) | `Range: bytes=0-99`, `-L` | 302 to a signed `release-assets.githubusercontent.com` URL, then **206**, `content-range: bytes 0-99/10702247`, `accept-ranges: bytes` |
| GitHub release asset | `Range: bytes=5000000-5000199`, identity | **206**, `content-range: bytes 5000000-5000199/10702247` |
| Zenodo file (`zenodo.org/records/15183688/files/opera_latina_adnotata_v0.2.0.zip`) | `Range: bytes=0-99`, `-L` | **206**, `content-range: bytes 0-99/3857914226`, no redirect |
| Zenodo file | `Range: bytes=1500000000-1500000199`, identity | **206**, `content-range: bytes 1500000000-1500000199/3857914226` |
| Zenodo file, `?download=1` | `GET` with `Range: bytes=0-99` | **206**, `content-range: bytes 0-99/3857914226` |
| GitHub source archive (`/archive/refs/tags/<tag>.zip`, served by codeload) | `Range: bytes=0-99`, `-L` | 302, then **200** with the whole body: **Range is not honoured** |

(A `HEAD` with a Range header against Zenodo `?download=1` returned a bare 200
with no `Content-Range`; that is HEAD behaviour, not the GET the fetch uses.)

What the code requires of the response (`classical_preparation.go:699-701`):
status exactly 206 and `Content-Range` exactly `bytes <start>-<end>/<archiveSize>`
(`archiveSize` from `layers.json`). Both hosts meet it, **after the redirect**,
for the release asset. The Go client follows the redirect and keeps the
`Range` header on a same-scheme redirect, the same mechanism the existing
Zenodo fetch relies on. Two cautions:

- **The redirect URL is short-lived and signed** (an expiry of about an hour
  appears in its query). That is harmless here because each request resolves it
  afresh, but a pin must never record the redirected URL, only the stable
  `releases/download/<tag>/<asset>` one.
- **GitHub's generated source archives ignore Range.** They must not be used as
  `archiveURL`. A release asset the maintainer uploads, or a Zenodo file,
  must be.

### What `layers.json` validation accepts

`Layer.Validate` (`types.go:439-504`) checks the **shape, not the host**: an
absolute http(s) `archiveURL`, a positive `archiveSize`, a non-empty `record`,
a `release` or `commit`, a deployer-register row, and a known licence class and
restriction (`validateLicence`, `types.go:510-527`).

- **GitHub release asset:** accepted as `archiveURL`. `record` has no DOI to
  hold; the field is only checked for non-emptiness, so it would carry a
  release identifier (for example the tag or the release's own URL). That is a
  loose fit for a field the type comments call "the Zenodo record it comes
  from" (`types.go:376-378`). An ADR should either rename the field's meaning
  or require a DOI.
- **Zenodo:** accepted unchanged and is the better fit: `record` is a real DOI,
  the file is immutable once published, and a versioned DOI gives a stable
  citation. It is also the host ADR 0132 already trusts.
- **Licence class.** The OLA layer is `analysis-resource` / `unclear`
  (`layers.json`, ola layer) because the annotations are third-party and
  fetched lazily. A Mouseion analysis is Source content under the map's hard
  constraint (no NC; at worst share-alike). `checkSourceContentLayers`
  (`generate.go:265-283`) lets an `ola-conllu` source sit on either class, so
  the existing path does accept a `source-content` / `share-alike` archive
  layer. A non-OLA format is **refused** unless the layer is Source content
  (`generate.go:278-280`). `validateLicence` refuses an NC or unclear
  restriction on Source content (`types.go:512-517`). Both are consistent with
  the map's constraint: a reader layer cannot be NC.

## 3. Thin adapter: plain CoNLL-U, Citation in MISC, one ordinary pinned file

Concept: a new format, working name `mouseion-conllu`: ten columns shaped as
OLA's (AGDT POS in column 4, one-letter FEATS in column 6, AGDT relation in
column 8) and the Citation in column 10 (for example `cit=1.2.3`) in place of
the `t_<n>` reference and the PAULA member. It is fetched as a whole file under
a `baseURL`, as OGA is.

### What is touched

| Where | Change |
| --- | --- |
| `internal/classical/types.go:53-65` | New `SourceFormat…` constant and an interpretation-version constant. |
| `internal/classical/types.go:140-163` (`validateMembers`), `:620-626` (`SourceSpec`) | Nothing for a single-file format: `Members` stays empty, `CitationFileName` stays empty (the guards already key on `ola-conllu`). |
| `internal/ancientgreek/` | One new parse function, about 40 lines: the line loop of `parseOlaConllu` and the token reader `parseOlaTokenLine` reused with the Citation read from column 10 instead of a PAULA map, producing `sourceDocument{latin: true}`. A matching `ParseLatinManifestSource` variant for the generator (`manifest_source.go:28-41`). |
| `internal/analysis/classical_preparation.go:769-776` | One `case` in `parseClassicalSource` (the function is documented as the seam, "a later reader adapter adds an adapter rather than reshaping the job"). `parsedWork` (`:505-513`) needs no edit: any format that is not `ola-conllu` takes the single-file path. |
| `internal/classicalmanifest/generate.go` | `resolveWorkLayers` format check (`:241`); `loadSource` branch (`:347-351`) reusing `readGreekSource`'s file read with the new parser; `defaultInterpretationVersion` (`:1046-1054`); `isLatinWork` (`:799`) generalised from "format is `ola-conllu`" to "language is `la`" so the Latin gates run (section 5); `checkSourceContentLayers` (`:265-283`) already admits a Source content layer for a non-OLA format. |
| Migrations | None. `source_format` is a free `text NOT NULL DEFAULT ''` column (`migrations/000048…up.sql:17`). |

### Cost against the zip

- **Fetch.** The single-file path stores the verified bytes in the installation
  (`sourceBytes`, `classical_preparation.go:551`), so a later preparation
  does not depend on the host. The archive path stores nothing and re-fetches
  every preparation (`classical_preparation.go:516`: "the members are not
  stored"). That durability is the one operational advantage of the thin format.
- **Fetch hosting.** The single-file path needs only a `200` and the pinned size
  and digest (`classical_preparation.go:612`); it needs no Range support.
  Any release asset, Zenodo file or raw-file URL works.
- **Net.** The thin adapter swaps a two-member zip (and its generator-side
  directory scan) for a new parser, a new generator branch and a generalised
  `isLatinWork`. It does not remove the gate work in section 5.

### How Greek stays unchanged

Greek is selected by `definition.Language`, `doc.latin` and the format string,
never by anything the new code overwrites:

- The new parser is a separate function. `parseOgaSource` and the Greek token
  reader are not edited.
- `dialectFor(doc.latin)` (`olasrc.go:373-378`) already picks the dialect from
  the document, and `Interpret` refuses a mismatch (`ogasrc.go:295`).
- The `case` added in `parseClassicalSource` sits beside the OGA one.
- The `isLatinWork` change must keep Greek's answer `false`; an OGA override has
  `language: grc`. The existing Greek guards are the golden tests the repo
  already has (`olasrc_test.go`, `import_test.go`, `span_baseline_test.go`,
  `pinned_digest_test.go`, `latin_admission_test.go`); Greek's pinned digests
  (`pinned_files_test.go`) fail loudly on any Greek drift.

## 4. Interpretation version

`classical.InterpretationVersionOLA = "ola-agdt-syntax/3"` (`types.go:61-65`) is
the **definition's** recipe name. The recorded run identity is composite:
`definition.InterpretationVersion` plus the FEATS mapping, the Latin
canonicalisation profile, the proper-name rule, the search-key rule and the
sentence-Citation rule (`latinInterpretationVersion`, `olasrc.go:376-392`).
`generate.go:1050-1051` assigns `ola-agdt-syntax/3` to every `ola-conllu` Work.

- **It can be reused** when the reader goes through `ola-conllu` unchanged,
  because the recipe (parser plus mapping) is exactly OLA's. A new Book's run is
  identified by its own pin and unit key, so sharing the version string does
  not collide with OLA Works.
- **Reuse has three costs.** (a) `ChangeNote` is keyed by version string
  (`change_note.go:8-14`), so a reader inherits "Corrects the spacing of the
  text." The note is about OLA's spacing fix and would appear on an Analysis
  update for a Book it never applied to. (b) The version string is the only
  per-recipe identity the learner sees (ADR 0126); a reader prepared by a
  different process under OLA's name hides that. (c) A future change to OLA's
  recipe (`/4`) would either force a reader update through an unrelated bump,
  or need a per-format fork anyway.
- **A thin format needs its own.** The recipe differs (Citation source, lemma
  provenance), so the version should too, for example
  `mouseion-agdt-syntax/1`. The same applies if the reader keeps `ola-conllu`
  but its preparation recipe is not LatinPipe: the interpretation version
  describes how Mouseion reads the file, not how the file was produced, so it
  stays `ola-agdt-syntax/3`; the *producing* method belongs in the source
  notice and the layer's `deployerRegisterRow`, not the version.

## 5. Gates and card policy for a Work with no reference translation

### 5.1 Which Works the gates apply to

`isLatinWork` is `override.Source.Format == ola-conllu` (`generate.go:799-801`).
Every `ola-conllu` Work therefore runs ADR 0132's gates; nothing else does.

### 5.2 Per gate

| Gate | Code | On a reader |
| --- | --- | --- |
| (i) Citations: every token cited, none backwards | `gates.go:citationGate` | Applies as is. Uncited tokens are not clearable; a backwards run is, by reviewer note. |
| (ii) Split words under 2% | `gates.go:MaxSplitWordRate`, `splitWordGate` | Applies as is; clearable. It is a measure of the producing tokeniser, so the pilot sample will measure it. |
| (iii) Translation join, and tier | `gates.go:translationJoinGate`, `translationTierGate`; `latin.go:120-150` | **Refuses a Work with no translation.** |
| (iv) Dictionary match, 90% of eligible occurrences | `gates.go:dictionaryMatchGate`; `generate.go` (`errNeedsLSIndex`) | Applies as is. It folds NFC, case and `v`/`j`; a reader lemmatised with an editor's own headwords may miss L&S keys, and the pilot sample measures that. |
| Spot check | `gates.go:spotCheckGate`; `generate.go:200-203` | Only required when a translation is declared. |

### 5.3 The no-translation case

`admitLatinJoins` (`latin.go:130-134`) appends a `translation-join` gate with
`Passed: false` and the detail "the Work declares no translation; a Latin Work
needs a tier A or B translation" when `override.Translation == nil`. That
`GateResult` has no `Clearable: true`, and `Cleared` requires every failed gate
to be clearable (`gates.go:Cleared`), so **no reviewer note admits it**. ADR 0133
agrees ("A Work enters only if its translation is at tier A or B"). The reader
cannot enter through `ola-conllu` as the code stands. Options for the ADR:

1. Supply a pinned translation (a reader with English, or the reader's source
   Latin plus a translation). Then tier A/B, the join and the spot check apply
   as for any Latin Work.
2. Amend the gate so a Work whose layer is a Mouseion analysis may declare no
   translation. This is a change to `admitLatinJoins`, plus any follow-on
   `isLatinWork`-style discriminator for "a reader" (the language is not enough).

### 5.4 What a Work without a translation does downstream

The downstream code is already safe for a Book with no translation pin:

- The definition's `Translation` is optional (`generate.go:251`,
  `:656-668`, `:897`, `internal/persistence/classical_manifest.go:309`). The
  Catalog's `translationAvailable` returns false for that Work (`catalog.go:303-312`).
- `BookReferenceTranslations` returns an empty map and pin for a Book with no
  translation pin (`internal/persistence/reference_translations.go:~105-140`).
- `ResolvePassage` returns an empty `Passage` for an empty pin or map
  (`internal/sourceevidence/sourceevidence.go:434-440`). Study freezes the
  material with no passage and no placeholder, as ADR 0101 requires.
- The Latin card policy (`internal/cardpolicy/policy.go:167-178`) sets
  `Translations: TranslationPerseus`, which is a per-language choice, not a
  per-Book one; with no pin the policy simply yields nothing.

### 5.5 Policy fields that are per language, not per Work

These are the reader-relevant gaps in ADR 0133's "one policy per language":

- **Source notice.** `policy.SourceNotice` for `la` is `LatinSourceNotice`,
  which names OLA, LatinPipe and Zenodo 15183688 (`policy.go:84-88`, `:175`).
  Study shows it for every Latin Book (`study_source_card.go:177-182`) and the
  CoNLL-U export writes it for any imported run (`conllu/writer.go:55-62`, gated
  on the importer name, not on OLA). A reader Book would be credited to OLA and
  LatinPipe. This is #2302's "attribution is per language" finding, and it
  stands. The notice must become per-source before a reader ships.
- **Full-entry citations.** `Citations: CitationsWorkAuthor` keeps only
  citations of the Work's author (`policy.go:72-74`, `:177`). `rg` finds no
  consumer outside the policy file in `internal/`; if a consumer exists
  elsewhere, a reader's "author" is the reader's editor, not the classical
  author, and the filter would drop everything. Needs a check before the
  grilling.
- **Vocabulary admission.** `IsAdmissibleLemma` refuses a lemma that still has a
  digit (`olasrc.go:303-305`); the reader's lemmatiser output must not have
  trailing digits for homograph disambiguation.

## 6. Dictionary and Lewis & Short

Nothing in the pin path touches the dictionary. The Latin lookup returns every
L&S entry under the folded key (`policy.go:DictionaryLookup: LookupEveryEntry`),
so a reader's lemma needs only to match an L&S key; no homograph number is
needed or used.

## 7. Translation-key collisions (#2302's finding is stale)

#2302 reported `reference_translations` keyed `(owner_id, language, citation)`
(migration 000041, `migrations/000041_greek_passage_context.up.sql:38`).
**That is no longer true.** Migrations 000050 and 000051 replaced it
(`migrations/000050_reference_translation_installation_key.up.sql:1-30`):

- Primary key is `(translation_pin_sha256, citation)`, **with no owner and no
  language in the key**; `language` is a plain column.
- Queries read by pin (`sqlc/queries/reference_translations.sql`:
  `ListReferenceTranslationsByPin`, `HasReferenceTranslations`).
- A Book finds its pin through its reading unit's `translation_file_sha256`
  (`GetBookTranslationPin`).

So a reader's Citations cannot collide with another Latin Work's: each is keyed
by its own file's SHA-256. The only way two Works share rows is two Works
pinning the **same** file, which is by design (the installation-wide cache).
A reader with no translation has an empty pin and reads nothing. There is no
cross-Book hazard to fix; the Greek-only concern in #2302 is retired.

## 8. Recommendation

1. **Pilot through `ola-conllu` in a small purpose-built zip** hosted as a
   Zenodo file (immutable, versioned DOI, a real value for `record`, Range
   verified). A GitHub release asset also works for fetching but fits `record`
   poorly; GitHub source archives must not be used (no Range).
2. **Treat the gate as the real decision.** Either the pilot ships a pinned
   translation (then nothing in the gates changes) or the new ADR amends
   `admitLatinJoins` so a Mouseion-analysis Work may declare none. ADR 0132's
   gate language is the hand-off to the closing grilling; do not assume it.
3. **Make the source notice per-source before any reader ships.** It is the only
   downstream behaviour that would mis-credit a reader (OLA and LatinPipe on a
   Mouseion analysis).
4. **Reuse `ola-agdt-syntax/3` only if the reader goes through `ola-conllu`
   unchanged**, and accept the inherited change note. If a thin format is built,
   give it its own version.
5. **Build the thin adapter only if the zip is rejected for a reason this note
   does not see.** Its cost is small (about one parser function, five guarded
   edits, no migration, Greek paths untouched), but it must still generalise the
   gates, so it does not remove the main work.

## Newly surfaced

- **Per-source notice.** `cardpolicy` carries one notice per language; a reader
  needs one per Book or per layer (section 5.5).
- **`CitationsWorkAuthor` for a reader.** Its consumer, and what "the Work's
  author" means when the Work is a reader, need checking (section 5.5).
- **`record` field semantics.** Currently a Zenodo record in the comments but
  only checked for non-emptiness; a GitHub-hosted layer would stretch it
  (section 2).
- **ADR 0132's "ola-agdt-syntax/1" is stale.** The code is at `/3`; the ADR text
  still says `/1`. Not a reader issue, but the new ADR should cite the code.

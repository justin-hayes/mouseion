# ADR 0211: Dictionary index publication rights and image

Status: **Accepted** · Date: 2026-12-25 · Author: Justin + OpenCode

Specified in [#4422](https://github.com/justin-hayes/mouseion/issues/4422) and
[#4425](https://github.com/justin-hayes/mouseion/issues/4425). Amends
[ADR 0101](0101-ancient-greek-cards-from-source-evidence.md) and
[ADR 0102](0102-french-language-support.md), and complements
[ADR 0111](0111-third-party-licence-posture.md),
[ADR 0189](0189-developer-tools-pinned-by-mise-updated-by-renovate.md),
[ADR 0199](0199-files-live-in-s3-compatible-object-storage.md) and
[ADR 0210](0210-cluster-deployment-contract.md) §1.

## Context

Mouseion can build its dictionary index from three Source content sources:
Wiktionary through Kaikki/Wiktextract, LSJ from `PerseusDL/lexica`, and Lewis
& Short from the same `PerseusDL/lexica` revision. ADR 0101 required a review
of LSJ's territorial rights and extra licence wording before any
redistribution. ADR 0102 declared no licence question resolved and said
Redistribution was unsupported, noting that Wiktionary text is reused under
CC BY-SA 4.0 or GFDL.

The dictionary index is now published separately as its own image
(`ghcr.io/justin-hayes/mouseion/dictionary`, ADR 0210 §1). The maintainer
reviewed each source on 2026-12-25 and decided all three are cleared to
publish. This ADR records that decision source by source. It does not change
how the index is derived, does not offer Greek decks publicly (ADR 0101 stays
in force), and does not change the licence posture for models or treebanks
(ADR 0111).

## Decision

All three sources are cleared for publication in the dictionary index image.
The index derivation is unchanged, so an index built from the cleared sources
contains all three. Each source is recorded below with the licence found in
the repository's documented facts, the pinned source, its required
attribution, any extra terms, and the publish decision.

### Wiktionary through Kaikki/Wiktextract — publish

- **Licence:** Wiktionary text is dual-licensed CC BY-SA 4.0 or GFDL under the
  Wikimedia Terms of Use §7. Wiktextract code is MIT (`05f0d933`); Kaikki.org
  publishes no resource-specific statement for the raw dump.
- **Source at pinned revision:** the Kaikki.org Wiktextract enwiktionary JSONL
  dump. The index metadata records the dump date (`dump_date`), extraction
  date (`extraction_date`), Wiktextract commit (`wiktextract_commit`) and
  source-file SHA-256 (`source_sha256`); the attribution file records them
  beside the source.
- **Required attribution:** Wiktionary contributors, CC BY-SA 4.0 / GFDL;
  extracted by Wiktextract and published by Kaikki.org; derived data remains
  share-alike. The attribution file carries `Source: wiktionary`.
- **Extra terms:** share-alike; derivative dictionary data remains under the
  same terms. No other restriction is recorded.
- **Decision:** publish.

### LSJ — publish

- **Licence:** CC BY-SA 4.0, as recorded in the `PerseusDL/lexica` README for
  `CTS_XML_TEI/perseus/pdllex/grc/lsj` at the pinned revision. The ADR 0101
  review of territorial rights and extra licence wording is completed by the
  restrictions recorded below; publication is cleared subject to them.
- **Source at pinned revision:**
  `PerseusDL/lexica@56061ca127f4a2844980baffc5f2b6d1332897b3`, directory
  `CTS_XML_TEI/perseus/pdllex/grc/lsj` (`grc.lsj.perseus-eng*.xml`); the pin
  is recorded in the index metadata as `lsj_pin`.
- **Required attribution:** `Ancient Greek dictionary entry: LSJ
  (Liddell-Scott-Jones, A Greek-English Lexicon) in the PerseusDL/lexica
  digitisation (CC BY-SA 4.0)`, with the pin. The attribution file carries
  `Source: lsj` and `Pinned revision: PerseusDL/lexica@<lsj_pin>`. It also
  credits Perseus with the README's exact wording:
  `Text provided under a CC BY-SA license by Perseus Digital Library, http://www.perseus.tufts.edu, with funding from The National Endowment for the Humanities.`
  and `Data accessed from https://github.com/PerseusDL/lexica/ <date of access>.`
  The access date is the index metadata's `extraction_date`, falling back to
  `generated_at` and then `dump_date`.
- **Extra terms:** beyond CC BY-SA 4.0 (share-alike), the README requires
  leaving the Perseus availability statement intact and offering Perseus any
  modifications made, and asks that the source file-header information be
  included where available. The generated `ATTRIBUTION` reproduces the exact
  credit and access statement above without altering it, carries an
  `Availability statement: left intact` line, records that any modifications
  are offered to Perseus at `https://github.com/PerseusDL/lexica/issues` (the
  repository's issue channel), and includes the `<fileDesc>`/`<sourceDesc>`
  header attribution for the pinned LSJ XML: `A Greek-English Lexicon`
  (Machine readable text), Henry George Liddell and Robert Scott, revised and
  augmented by Sir Henry Stuart Jones with Roderick McKenzie, Clarendon Press,
  Oxford, 1940, ISBN `0198642261`. The derived index and `ATTRIBUTION` are
  produced by that generator, satisfying these terms.
- **Decision:** publish, in the dictionary index image only. Greek decks
  remain personal-use only and public release of Greek decks remains out of
  scope under ADR 0101.

### Lewis & Short — publish

- **Licence:** CC BY-SA 4.0, as recorded in the `PerseusDL/lexica` README for
  `CTS_XML_TEI/perseus/pdllex/lat/ls` at the pinned revision.
- **Source at pinned revision:**
  `PerseusDL/lexica@56061ca127f4a2844980baffc5f2b6d1332897b3`, directory
  `CTS_XML_TEI/perseus/pdllex/lat/ls` (`lat.ls.perseus-eng1.xml`, SHA-256
  `ccbd2f79…41ee`); the pin is recorded in the index metadata as `ls_pin`.
- **Required attribution:** `Latin dictionary entry: Lewis & Short, A Latin
  Dictionary, in the PerseusDL/lexica digitisation (CC BY-SA 4.0)`, with the
  pin. The attribution file carries `Source: lewis-short` and `Pinned revision:
  PerseusDL/lexica@<ls_pin>`. It also credits Perseus with the README's exact
  wording:
  `Text provided under a CC BY-SA license by Perseus Digital Library, http://www.perseus.tufts.edu, with funding from The National Endowment for the Humanities.`
  and `Data accessed from https://github.com/PerseusDL/lexica/ <date of access>.`
  The access date is the index metadata's `extraction_date`, falling back to
  `generated_at` and then `dump_date`.
- **Extra terms:** beyond CC BY-SA 4.0 (share-alike), the README requires
  leaving the Perseus availability statement intact and offering Perseus any
  modifications made, and asks that the source file-header information be
  included where available. The generated `ATTRIBUTION` reproduces the exact
  credit and access statement above without altering it, carries an
  `Availability statement: left intact` line, records that any modifications
  are offered to Perseus at `https://github.com/PerseusDL/lexica/issues` (the
  repository's issue channel), and includes the `<fileDesc>`/`<sourceDesc>`
  header attribution for the pinned Lewis & Short XML: `A Latin Dictionary`
  (founded on Andrews' edition of Freund's Latin dictionary), Charlton T.
  Lewis and Charles Short, Clarendon Press, Oxford, 1879, ISBN `0198642016`.
  The derived index and `ATTRIBUTION` are produced by that generator,
  satisfying these terms.
- **Decision:** publish.

### Packaging, attribution and licence texts

- **Image:** `ghcr.io/justin-hayes/mouseion/dictionary`, tagged
  `<index format>-<dump date>`, built `FROM scratch` with world-readable files
  at `/dictionary-index.sqlite`, `/ATTRIBUTION` and `/licenses/`. Production
  publishes no `latest` tag and never overwrites an existing tag.
- **Attribution policy:** `ATTRIBUTION` is generated from the index metadata
  plus the fixed notices above. Every source present in the index must have a
  `Source:` line (`Source: wiktionary`, `Source: lsj`, `Source: lewis-short`);
  generation and verification fail when a present source has no notice or
  line. For LSJ and Lewis & Short, each notice also ships the exact Perseus
  credit with NEH funding, the access URL and date (`extraction_date`,
  falling back to `generated_at` then `dump_date`), the intact availability
  statement, the modification offer and the file-header attribution described
  above. The Go image test opens the index from the built image with
  `dictionary.OpenIndex` and checks the cleared sources, languages and
  attribution lines; the Python tests cover generation, missing-line failure
  and exact Perseus terms.
- **Licence texts:** official CC BY-SA 4.0 and GFDL 1.3 texts are committed
  under `deploy/dictionary/licenses/` and copied to `/licenses/` in the image.
  The texts were fetched on 2026-12-25 from
  `https://creativecommons.org/licenses/by-sa/4.0/legalcode.txt`
  (SHA-256 `28a9529c7d0bb4dc51f4bf5c116a3d16ef247a052f7591466768ddf563fd1cf5`)
  and `https://www.gnu.org/licenses/fdl-1.3.txt`
  (SHA-256 `110535522396708cea37c72a802c5e7e81391139f5f7985631c93ef242b206a4`).
- **Manual workflow:** `.github/workflows/dictionary.yml` runs only on
  `workflow_dispatch` with a required `dump_date` (`YYYY-MM-DD`) and optional
  `extraction_date` and `wiktextract_commit`. It checks out the pinned
  `PerseusDL/lexica` revision into the runner's temporary directory, builds
  the index with `make dictionary-index` from all cleared sources, computes
  the tag from the built metadata, refuses an existing GHCR tag before
  building or pushing the image, runs the image test, and prints the pushed
  digest. Only its `publish` job has `packages: write`. The first publication
  creates a private package; the maintainer makes it public once in its
  package settings so anonymous pulls work.
- **CI exception:** the rule that real LSJ/Lewis & Short files never enter CI
  is lifted only for this manual workflow, which checks them out into the
  runner's temporary directory. The repository and every other CI job still
  use synthetic fixtures.

## Amendments

- **ADR 0101.** The maintainer review required by ADR 0101's "Export notices
  and scope" is recorded above and clears LSJ for the published dictionary
  index. The real LSJ files may enter the manual dictionary publication
  workflow described above; they still never enter the repository or default
  CI. Greek decks remain personal-use only and public release remains out of
  scope.
- **ADR 0102.** Its Rights section's statement that "No third-party licence
  question is declared resolved" and that "Redistribution, and public or
  commercial use, remain unsupported" no longer applies to the
  Wiktionary-derived dictionary index: the index is cleared and published
  under CC BY-SA 4.0 / GFDL with attribution and the licence texts. The
  Stanza, `newswiki` character-model, CoNLL17 and other model/treebank
  decisions in that section are unchanged: those resources stay
  deployed/provisioned rather than redistributed, and public or commercial
  use of the deployment remains unsupported. No unrelated model or treebank
  decision is changed.

## Consequences

- The published dictionary image can be pulled without an account once the
  package is made public, and it carries the attribution and licence texts a
  reader needs.
- Redistributed derived dictionary data remains subject to share-alike.
- No derivation code, Compose default, model, treebank or Greek deck changes.
- Changing a source, its pin or its notice requires updating the metadata
  mapping, attribution generator and this ADR together.

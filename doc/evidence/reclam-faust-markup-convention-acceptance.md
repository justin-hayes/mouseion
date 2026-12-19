# Reclam *Faust* under its Markup convention: human acceptance

Run: 2026-12-19 · Ticket: [#4209](https://github.com/justin-hayes/mouseion/issues/4209)
· Spec: [#4195](https://github.com/justin-hayes/mouseion/issues/4195) ·
Contract: [ADR 0200](../adr/0200-markup-conventions-declare-source-structure-per-producer.md)
(§7 acceptance), with [ADR 0203](../adr/0203-markup-conventions-declare-ancillary-text.md)
deployed alongside it.

**Status: accepted, with one failure recorded under [Failures](#failures).**

This run used the local instance with the real NLP service. No fake analyzer
or provider was involved. The EPUB and Reclam's editorial matter (title,
copyright, contents, edition notes) are not committed and are not quoted here.
The verse and stage directions quoted below are Goethe's text.

## Evidence identities

| Item | Identity |
| --- | --- |
| Application revision | `892276a187fdb88456cb4c1227eeb3f83f1a7b9b` (deployed image built 2026-12-19 06:32 UTC from that commit) |
| Acceptance input | Retained original of the Reclam Book, object `sources/943e3f04…`: 311,474 bytes, SHA-256 `943e3f04cfe82a17c1de840d22a40dfa078c281081e391eb68919ef3c1d369e8`; content revision digest `sha256:943e3f04…` matches |
| Convention set | `epub-structure/3` (the code constant in `internal/domain/source_structure.go`) |
| Matched convention | `reclam`, version 2, recorded on the current snapshot |
| Snapshots | Before: `epub-structure/1`, base (no matched convention). After: `epub-structure/3`, `reclam` v2, created 2026-12-19 06:36 UTC |
| Analysis pipeline | `mouseion-snapshot-analyzer` v3, config `selection-convention-v1`, native tags `stts`; NLP service Stanza 1.15.1 on Python 3.13.18; run completed and promoted 2026-12-19 06:39 UTC |
| Provider | Configured as `gpt-5.6-luna` through the OpenAI API. No provider call was made for this Book in this run: it has no Study material or Review context yet |

## Before and after

Whole-Book measures from the stored analysis. The "before" column is the
spec's measurement under `epub-structure/1`.

| Measure | Before (base) | After (`reclam` v2) |
| --- | ---: | ---: |
| Readable units | 46 | 46 (8 marked Ancillary by ADR 0203) |
| Role spans | 0 | 2,759 (2,050 speaker, 709 stage direction) |
| Sentences | 17,958 | 9,238 |
| Sentences with a line break | 6 | 3,687 |
| Sentences that are only a verse number | 2,421 | 0 |
| Lines in the extracted text that are only digits | (not measured) | 0 |
| Sentences crossing a line group | (not measured) | 0 |

Every stored sentence equals its unit text sliced at its code-point offsets
(9,238 of 9,238).

## Acceptance matrix

| # | Row | Result | Evidence |
| --- | --- | --- | --- |
| 1 | Offer scope | **Pass** with one substitution | Only the Reclam Book checked `update_available`, under both `epub-structure/2` and `/3`. The prose Books (*Der ferne Spiegel*, *Seta*, *Nel mare ci sono i coccodrilli*, *Παραμύθι Χωρίς Όνομα*, and *Max Frisch Tagebuch*, which was acquired under `/2`) all checked `unchanged`, once per set. The Gutenberg *Faust* is not in this library, so it could not be checked here. Substitute: the current build extracts the acceptance Gutenberg EPUB (SHA-256 `93d5a2bd…1430b01`, 179,103 bytes) with no producer convention matched (base), and #4208's integration test covers its `unchanged` check |
| 2 | Director's opening (`b1_chapter02`) | **Pass** | The first sentence is *Ihr beiden, die ihr mir so oft, / In Not und Trübsal, beigestanden, / Sagt was ihr wohl in deutschen Landen / Von unsrer Unternehmung hofft?*: four source lines, 23 words, no `35`, no role overlap, so it is eligible as Study context. `DIREKTOR.` is a speaker span. The speech is one line group of 26 lines, and the next group starts at `DICHTER.` |
| 3 | Thule (`b1_chapter12`) | **Pass** | Six consecutive groups of four lines, from *Es war ein König in Thule* to *Er sah ihn stürzen, trinken*. The singing direction before it and the direction after it are separate groups. No sentence crosses a group |
| 4 | Valentin (`b1_chapter23`) | **Pass** | `VALENTIN (tritt vor).` is a speaker span with the nested stage direction `(tritt vor)`. It is its own sentence (3 words), which overlaps a speaker label, so it is not eligible as Study context. Vocabulary excludes it: *vortreten* counts 4, the 7 tokens minus the 3 inside speaker labels (Valentin, Raufebold, Haltefest). The tokens are stored, so they are searchable. The Concordance search lists it as speaker-label evidence |
| 5 | Standalone direction (`b1_chapter04`) | **Pass** | *(Er schlägt das Buch auf und erblickt das Zeichen des Makrokosmus.)* is a line group of its own, fully covered by one stage-direction span, and is its own sentence. Its expanded context shows **Stage direction** |
| 6 | Mid-line direction (`b1_chapter04`) | **Pass** | In *Zwar weiß ich viel, doch möcht ich alles wissen. (Ab.)* only `(Ab.)` is a stage direction. The verse before it has no role |
| 7 | Emphasis (`b1_chapter07`) | **Pass** | *Geschrieben steht: »im Anfang war das Wort!«* carries no role |
| 8 | Entrance list (`b1_chapter10`) | **Pass** | `FAUST. MEPHISTOPHELES.` is one stage-direction span with no speaker span. Small-caps names in directions are ordinary words: for example, *mephistopheles* ADJ counts 2 in vocabulary, both from directions |
| 9 | Part II | **Pass** | Chorus: `CHOR (einzeln, zu zweien und vielen, abwechselnd und gesammelt).` (`b2_chapter01`) is a speaker label with a nested direction, followed by one group of eight lines. The `b2_poemv`/`b2_poemvt` labels `GEMURMEL.` and `ARIEL.` (written with column spacing in the source) are speaker spans, and their speeches are single groups. Act V: Faust's *Ein Sumpf zieht am Gebirge hin …* (`b2_chapter05`) is one group of 28 lines with `FAUST.` as the speaker, and *Zum Augenblicke dürft ich sagen: / Verweile doch, du bist so schön!* is one two-line sentence. All 29 `b2_*` paragraph classes in the edition are in the convention's vocabulary, and the fingerprint matched |
| 10 | Fingerprint fallback | **Pass** | A copy with one `b1_poem` paragraph in `b1_chapter02` renamed to `b1_poemQ` extracts with no producer convention matched (base). The 2,421 verse numbers come back as digit-only lines. The unmodified original matches `reclam` v2 |
| 11 | KOReader character precision | **Pass** | One Device synced 20 Read spans for the Reclam Book (Document digest `1562e97b…2fd6`), placed against the current run. 15 place `exact` at both ends, across `title`, `copyright`, `contents`, `b1_title`, `b1_chapter01` and `b1_chapter02`. These include spans whose ends cross dropped verse numbers, such as `b1_chapter02` `p[22]` to `p[44]`: their ends fall on the last character of the named verse line. 3 place the end `exact` and the start at `element`: each start is `div[11]/p[1]/span/text().0`, the text of verse number `85`, which is apparatus and contributes no text. They start at the first character of the next verse line, *Drum seid nur brav und zeigt euch musterhaft,* (offset 2216). That is the right place, and a Device position inside a verse number can be placed no more precisely. 2 are `outside_analysed_text`: the cover-image spine documents (`DocFragment[1]` and `[5]`, an `img` only). The progress sync (07:08 UTC) reported the same verse-number xpointer and resolved the same way, at `element` precision at offset 2216 |

## Failures

**A stage direction that runs across two paragraphs gets no role.** The
convention recognises a parenthesised italic passage only within one
paragraph. The edition has two passages whose parenthesis opens in one verse
paragraph and closes in the next:

- `b1_chapter10`, `DIE TIERE (welche bisher allerlei wunderliche Bewegungen
  durcheinander gemacht haben, bringen dem Mephistopheles / eine Krone mit
  großem Geschrei).` The speaker label is not recognised either. So no new
  group starts, the label joins Mephistopheles's preceding speech group, *DIE
  TIERE* counts as vocabulary, and the sentence carries no role.
- `b2_chapter02`, *(Er zieht die Glocke die einen gellenden, durchdringenden /
  Ton erschallen lässt; wovon die Hallen erbeben und die Türen aufspringen.)*
  Neither line is a stage direction, and the passage stays in the preceding
  speech's group.

These four paragraphs are the only ones in the edition with unbalanced
parentheses. Follow-up: [#4258](https://github.com/justin-hayes/mouseion/issues/4258).

## Browser checks

The learner confirmed these in the signed-in web app on 2026-12-19:

- Book detail for the Reclam Book shows no further Source structure update offer.
- Row 5: the expanded context for the Makrokosmus direction shows **Stage direction**.
- Row 4: a Concordance search for *Valentin* lists the `b1_chapter23` label as
  speaker-label evidence.
- Row 2: the Director's opening shows as four source lines in expanded context.

## Method

The rows were read from the local database (snapshots, structure checks, units,
role spans, sentences, tokens and vocabulary counts for the current run). The
fingerprint fallback, the class survey and the Gutenberg base match ran the
deployed revision's `epub.ExtractV2` on the retained original, on a renamed
copy, and on the Gutenberg file, from a throwaway program that was not
committed.

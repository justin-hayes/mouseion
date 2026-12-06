# PROTOTYPE: classical EPUBs on KOReader (throwaway, never merge)

Wayfinder ticket: "Prototype three classical EPUBs and read them on KOReader" (#3035), map #3030.

## What is here

- `cmd/classicalepub-prototype/main.go`: rough generator. Cuts the Reading unit through `CutUnit`, then re-walks the
  same sentences for token citations (`internal/ancientgreek/epub_prototype.go`, checked equal to the cut).
- `epub/`: `xenophon-anabasis` (Greek narrative prose, 7 books), `plato-crito` (Greek dialogue, standing in for
  verse: the catalog has no verse Work), `caesar-gallic-war` (Latin, 8 books). `-plain` variants have no visible
  citation numbers.
- `shots/`: KOReader v2026.07.1 desktop build under Xvfb, 1072x1448, default settings.
- `tools/`: Dockerfile, screenshot and crengine probe scripts.

## Regenerate

```sh
go run ./cmd/classicalepub-prototype -out OUT -cache CACHE xenophon-anabasis plato-crito caesar-gallic-war
go run ./cmd/classicalepub-prototype -numbers=false -suffix=-plain -out OUT -cache CACHE xenophon-anabasis plato-crito caesar-gallic-war
```

## Layout rules used

- One XHTML file per Constituent book (single file for one-book Works). Book `h2`, chapter `h3`, both in the nav ToC.
- Paragraph per finest citation (section) when it starts at a sentence start; a section starting mid-sentence gets
  an inline anchor. Dialogues: paragraph per speaker turn, Stephanus pages only as anchors and ToC entries.
- Citation numbers: empty `span` with `data-n`, shown with `::before { content: attr(data-n) }`.
- Text is the published sentence text, NFC only.

## Greek hyphenation probe

KOReader's `Greek.pattern` is `hyph-grc` (Ancient Greek), but `grc` maps to no pattern, so justified Greek gets wide
gaps. Shots `anabasis-*-01.png`:

- `anabasis-el`: text tagged `el` everywhere. Hyphenated, even spacing (metadata wrong, not an option).
- `anabasis-grcpatch`: userpatch `tools/2-grc-hyphenation.lua` (`grc` alias to `el`), EPUB unchanged. Not hyphenated:
  the embedded `xml:lang="grc"` on `<html>` wins.
- `anabasis-nolang-patch`: same patch, body XHTML without `xml:lang` (OPF `dc:language` stays `grc`). Hyphenated;
  epubcheck clean.

## Livy scale task (#3384)

- `cmd/classicalepub-prototype/livypin`: pins Livy's two OLA members by Range and prints a scratch Definition
  (`livy/livy-definition.json`); `-def` adds it to the generator. Livy is not in the catalog.
- Books now split mid-sentence when OLA segmentation runs across a Constituent book boundary (6 times in Livy,
  once in Caesar IV→V; before this fix those books were silently merged into the previous file).
- `livy/`: Livy, the Republic and the fixed Caesar. `tools/timing.{lua,sh}`: crengine timing probe (cold, warm).

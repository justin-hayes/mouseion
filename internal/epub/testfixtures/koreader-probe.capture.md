# KOReader xpointer capture procedure

Fixture: `koreader-probe/` (EPUB source tree), provenance in `koreader-probe.provenance.json`.
The captures feed ticket B2 (#2927, the human capture of real KOReader xpointers) of spec #2921.
The Android paths below come from KOReader source (`docsettings.lua`, `readerannotation.lua`), not from a device measurement. Confirm them on the device and correct this file.

Record at the start of every run: KOReader version (Menu → Info → About), device and model, Android version, date.

## 1. Build the EPUB

`mimetype` must be the first entry and stored uncompressed. From the repository root:

```sh
cd internal/epub/testfixtures/koreader-probe
rm -f ~/koreader-probe.epub
find . -exec touch -d 2000-01-01T00:00:00Z {} +   # fixed mtimes so the hash is reproducible
zip -X -0 ~/koreader-probe.epub mimetype
zip -X -r9 ~/koreader-probe.epub META-INF OPS
sha256sum ~/koreader-probe.epub
```

The `.epub` is built on demand and not committed. Write its SHA-256 in the B2 capture notes so a rerun can show it used the same content.

## 2. Sideload

Copy `koreader-probe.epub` to the device (USB, `adb push`, or file sync) into a folder the KOReader file browser shows, for example `/sdcard/Books/`. Open it in KOReader. If the chapters fit on one screen, switch to continuous (scroll) mode or a larger font so a stop can fall mid-paragraph, and record the choice. Record the render mode and, if present in the sidecar, `cre_dom_version`. Otherwise leave the document settings alone (font, margins, "Embedded Style", hyphenation), and write down any you change; they alter crengine's DOM and the screen positions.

## 3. Highlights

Each capture place starts with a visible marker `[P0]`, `[P1]` … `[P11]` (`[P9]` is in a non-linear item: open it from the table of contents entry "Anmerkungen"; it may also appear between the chapters when paging, depending on KOReader's non-linear setting, so record that setting).

For each marker:

1. Long-press the first word after the marker, drag to the end of that sentence or line, release, and choose **Highlight**.
2. Note the marker number and the highlighted words in the capture notes.

Make Highlights at `[P1]` to `[P8]`, `[P12]`, `[P10]`, `[P11]`. For `[P1]` and `[P4]` extend the Highlight past the `<br/>` so it ends on a later line; for `[P2]` extend it into the nested `div`s; for `[P12]` highlight the text that follows a block child. Optionally make one at `[P0]` and `[P9]`. `[P2]`, `[P3]`, `[P5]` and `[P6]` sit in nested `div`s, a list and a table, where crengine inserts `autoBoxing` and `tbody` nodes, so do not skip them.

## 4. Stop mid-chapter

`last_xpointer` is written when the book is closed or the position is saved. Run each stop separately:

1. Page to a position in the middle of "Erster Teil", between `[P5]` and `[P7]`, so that a paragraph starts above the screen top.
2. Write down the **first words at the top of the screen** exactly as shown, and the marker nearest above them.
3. Close the book (or return to the file browser) so the sidecar is saved, then copy it off the device as `metadata.stop-N.epub.lua` (N = stop number). The sidecar keeps only one `last_xpointer`, so each stop needs its own copy.
4. Reopen and repeat from "Zweiter Teil" after `[P10]`, mid-paragraph, with the same notes.

If more stops are wanted, add a row per stop with the first words at the top of the screen.

## 5. Find `metadata.epub.lua`

KOReader writes the book's sidecar as a Lua table literal. Parse it as data; do not execute it.

| Setting (Menu → Document → "Book metadata location") | Sidecar |
|---|---|
| book folder (default) | `<book folder>/koreader-probe.sdr/metadata.epub.lua` |
| `dir` | `/sdcard/koreader/docsettings/<book folder path>/koreader-probe.sdr/metadata.epub.lua` |
| `hash` | `/sdcard/koreader/hashdocsettings/<md5[0:2]>/<partial md5>.sdr/metadata.epub.lua` |

If the book folder is `/sdcard/Books/`, the default is `/sdcard/Books/koreader-probe.sdr/metadata.epub.lua`. Copy it off the device (USB or `adb pull`). The fields to check are `last_xpointer`, `percent_finished`, and each `annotations[n]` entry's `pos0`, `pos1`, `text`, and `pageno`.

## 6. Attach to B2

Attach to the B2 ticket (#2927), with the capture notes:

- every `metadata.epub.lua` copy (final, and one per stop), unedited;
- the KOReader version, device, settings and `koreader-probe.epub` SHA-256;
- one line per Highlight: marker, highlighted words, `pos0`, `pos1`;
- one line per stop: marker nearest above, first words at the top of the screen, `last_xpointer`.

If a run is for a new KOReader version, open a new comment or file rather than overwrite older captures, so versions can be compared.

## 7. Rerun for a new KOReader version

- [ ] Rebuild the EPUB and compare the SHA-256 with the previous run. Run `go test ./internal/epub -run Koreader` to confirm the fixture still extracts as pinned.
- [ ] Update KOReader and note the new version.
- [ ] Reset the sidecar (delete the `.sdr` folder) so no old Highlights remain.
- [ ] Repeat sections 2 to 6 with the same markers and stops.
- [ ] Diff the new `pos0`, `pos1` and `last_xpointer` against the previous capture and report differences.
- [ ] Update the "come from KOReader source" caveat at the top if a path or field changed.

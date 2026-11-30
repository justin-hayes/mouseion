# KOReader xpointer capture

Fixture: `koreader-probe/` (EPUB source tree), provenance in `koreader-probe.provenance.json`.
The capture feeds spec #2921: the locator that maps a KOReader xpointer to a position in the analysed text (#2928, #2929). `koreader-probe-capture.py` drives KOReader over its HTTP Inspector plugin and records what crengine reports; nothing is typed in by hand.

Committed captures are raw device output under `koreader-probe.capture/<KOReader version>/`:

- `capture.json`: the script's record.
- `metadata.epub.lua`: the book's real sidecar after the stop. Parse it as data; do not execute it. Its `annotations` is empty because no real Highlights were made.
- `stop-screen.png`: screenshot of the stop.

Current capture: KOReader `v2026.07.2`, Palma 2 (`palma2`), 2026-11-30, EPUB SHA-256 `0fa957aee6f849c00706c6441c197d2f0464b5b1e0ce7020df521216375a6d78`. `TestKoreaderProbeCaptureMatchesFixture` (`internal/epub`) checks that the capture is consistent with the fixture. It does not check the SHA-256: the EPUB is built with `zip`, and Go's zip output differs byte for byte.

## Prerequisites

- KOReader with the **HTTP Inspector** plugin enabled and **autostart** on (opening a book restarts the server, so without autostart the script loses the connection).
- The device and the computer on the same network. Note the device's address and the Inspector port.
- The probe EPUB sideloaded onto the device, built as below.

Build the EPUB (`mimetype` first and stored uncompressed). From the repository root:

```sh
cd internal/epub/testfixtures/koreader-probe
rm -f ~/koreader-probe.epub
find . -exec touch -d 2000-01-01T00:00:00Z {} +   # fixed mtimes so the hash is reproducible
zip -X -0 ~/koreader-probe.epub mimetype
zip -X -r9 ~/koreader-probe.epub META-INF OPS
sha256sum ~/koreader-probe.epub
```

Copy it to a folder the KOReader file browser shows (USB, `adb push`, file sync), for example `/sdcard/Books/`. The `.epub` is built on demand and not committed; record its SHA-256 so a rerun shows it used the same content.

## Run

Leave the device untouched during a run: no taps, no dialogs. The script aborts if a dialog opens over the reader. Python 3.10 or later, standard library only; `-I` keeps the working directory off the import path.

```sh
cd internal/epub/testfixtures
mkdir -p koreader-probe.capture/<KOReader version>
python3 -I koreader-probe-capture.py HOST:PORT /storage/emulated/0/Books/koreader-probe.epub koreader-probe.capture/<KOReader version>
```

The book path must match, character for character, the path KOReader reports for the open book (the capture used `/storage/emulated/0/Books/koreader-probe.epub`; the script otherwise waits 60 seconds and fails). Without `--open` the script only runs a read-only preflight (KOReader version, device model, that the book exists, that autostart is on). Check that, then add `--open` to capture. The output directory must exist.

## What it records

`capture.json` has:

- `preflight`, `document`: KOReader version, device, font size (28), view mode (page), `embedded_css` (1), `cre_dom_version` (20240114), `hide_nonlinear_flows` (false), page count. The sidecar adds block rendering mode 2 (`copt_block_rendering_mode`). Leave these settings alone: they shape the xpointers.
- `characters`: every position crengine's `getNextVisibleChar` visits, in document order, with the character there (`null` at end-of-node positions). 1537 entries over 43 text nodes. This is the strongest oracle: every text point's xpointer.
- `markers` (`[P0]` to `[P12]`) and `phrases` (28 named markup cases): crengine `findAllText` hits. `pos0` and `pos1` are the start and end xpointers, the form a Highlight stores, plus the context text.
- `page_tops`: at font size 60, the xpointer at the top of each of 10 pages, and the first words from it. This is what `last_xpointer` holds when stopped there.
- `stop`: page 6, with `last_xpointer` as `ReaderUI:saveSettings` wrote it (the same value is in the sidecar).

It then restores the font size and writes the sidecar with `ui/saveSettings`, leaving the book open.

## Inspector gotchas

- Autostart must be on: opening a book restarts the server.
- `CreDocument`'s cache-wrapped methods (`getXPointer`, `getPageXPointer`, `getTextFromXPointers`, `getPageCount`) cannot be called through the Inspector, which calls them without `self`. The script uses unwrapped ones (`getNextVisibleChar`, `getPrevVisibleChar`, `getTextFromXPointer`, `findAllText`) and `ui/rolling` (`onGotoPage`, the `xpointer` property). `getTextFromXPointer` returns the whole node text, so the script slices it at the xpointer's offset.
- Never call `ui/onClose`: on Android it leaves KOReader with no window and drops to the launcher. `ui/saveSettings` writes the sidecar.
- Do not touch the screen during a run.

## Rerun for a new KOReader version

- [ ] Rebuild the EPUB and compare its SHA-256 with the one above. Run `go test ./internal/epub -run Koreader` to confirm the fixture still extracts as pinned.
- [ ] Update KOReader. Delete the book's `.sdr` folder so no old sidecar state remains.
- [ ] Run the script into a new directory, `koreader-probe.capture/<new version>/`. Never overwrite an older one.
- [ ] Diff `capture.json` against the previous version (compare `characters`, `markers`, `phrases` and `stop`; ignore `captured_at`) and report differences.
- [ ] Point `koreaderProbeCaptureDirectory` in `internal/epub/koreader_probe_capture_test.go` at the new directory if it is meant to be the current capture, and update the version and SHA-256 above. The script is not linted by `make lint`; run `ruff check` and `ruff format --check` with `--config nlp/pyproject.toml` after editing it.

## Findings for the locator (#2928, #2929)

- With `cre_dom_version` 20240114, xpointers are normalized: no `autoBoxing` and no `tbody` appear (for example `div/text()[2]` for the text after a block child, `table/tr[2]/td[1]`).
- `text()[n]` is used only when an element has more than one text child; a single text child is plain `text()`.
- The soft hyphen U+00AD and the `&nbsp;` U+00A0 are counted as characters in offsets. `[P12]`'s text node starts with one (collapsed) leading space, so the marker is at `div/text()[2].1`.
- DocFragment numbering follows the spine, including the non-linear item (titel=1, kapitel-eins=2, anmerkungen=3, kapitel-zwei=4). The navigation document is not a DocFragment.
- At the stop (page 6 at font size 60), `last_xpointer` is `/body/DocFragment[2]/body/p[3]/text()[1].15`; the screen top reads "ter sollen dich war-", crengine's hyphenation of "Töch-ter" across the page break.

## Optional fallback: manual Highlights

If the Inspector is unavailable, a person can capture Highlights by hand. Long-press the first word after a marker, drag to the end of the sentence, release, choose **Highlight**, then copy the sidecar off the device (`<book folder>/koreader-probe.sdr/metadata.epub.lua` by default; see Menu → Document → "Book metadata location" for the `dir` and `hash` locations). Read `annotations[n].pos0`, `pos1`, `text`, `pageno`. Close the book to save `last_xpointer`. Record KOReader version, device, settings and the EPUB SHA-256 with the files, and file them under a versioned directory as above.

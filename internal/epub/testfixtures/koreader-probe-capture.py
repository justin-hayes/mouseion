"""Capture crengine xpointers for the KOReader probe EPUB over KOReader's HTTP Inspector.

Usage: python3 -I koreader-probe-capture.py HOST:PORT DEVICE_BOOK_PATH OUT_DIR [--open]

Without --open it only runs the read-only preflight checks. With --open it opens the
book on the device, walks every visible character, searches the markers and phrases,
records the page-top xpointers at a large font, makes one real stop, saves the sidecar
and leaves the book open. It writes OUT_DIR/capture.json, OUT_DIR/metadata.epub.lua and
OUT_DIR/stop-screen.png. See koreader-probe.capture.md for the procedure.

Standard library only. Do not touch the device screen during a run.
"""

import contextlib
import json
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

# Phrases whose start and end xpointers are captured like a Highlight's pos0/pos1.
# Each one targets a markup case in the probe EPUB.
PHRASES = [
    ("P0", "Prüfstück für die Positionen"),
    ("P1-span", "spät"),
    ("P1-nested-span", "Nacht"),
    ("P1-after-span", "und Wind?"),
    ("P1-after-br", "Es ist der Vater"),
    ("P1-entity", "faßt ihn sicher"),
    ("P2-mixed-text", "Mein Sohn, was birgst"),
    ("P2-nested-div", "Siehst, Vater"),
    ("P2-nested-div-2", "Den Erlenkönig"),
    ("P3", "Mein Sohn, es ist ein Nebelstreif"),
    ("P12-text-after-block", "Danach spricht"),
    ("P4-double-br", "Gar schöne Spiele"),
    ("P5-list", "Mein Vater, mein Vater, und hörest"),
    ("P5-list-2", "Was Erlenkönig"),
    ("P6-table-th", "Sprecher"),
    ("P6-table-td", "Sei ruhig"),
    ("P6-table-row-3", "In dürren Blättern"),
    ("P7-soft-hyphen", "warten"),
    ("P7-after-shy", "schön"),
    ("P7-amp", "& Meine"),
    ("P7-nbsp", "Reihn"),
    ("P7-after-nbsp", "und wiegen"),
    ("P8-long", "Es scheinen die alten Weiden"),
    ("P9-nonlinear", "Zuerst erschienen"),
    ("P10", "Ich liebe dich"),
    ("P10-after-br", "Und bist du nicht willig"),
    ("P11", "Dem Vater grauset"),
    ("P11-last", "das Kind war tot"),
]
MARKERS = [f"[P{n}]" for n in range(13)]
LARGE_FONT_SIZE = 60
INSPECTOR_PREFIX = "/koreader/UIManager/_window_stack/"


class Inspector:
    """Client for KOReader's HTTP Inspector plugin."""

    def __init__(self, hostport):
        self.base = f"http://{hostport}/koreader/"

    def _open(self, path, timeout):
        url = self.base + urllib.parse.quote(path, safe="/")
        with urllib.request.urlopen(url, timeout=timeout) as response:  # noqa: S310
            return response.read()

    def call(self, path, *args, timeout=20):
        """Call the function at path with args; return its decoded JSON result list."""
        parts = [path.strip("/"), *(arg_to_uri(arg) for arg in args)]
        return json.loads(self._open("/".join(parts) + "/", timeout))

    def get(self, path, timeout=20):
        """Read a value (no call) as JSON."""
        return json.loads(self._open(path.strip("/"), timeout))

    def raw(self, path, timeout=20):
        """Read a value as bytes; the Inspector returns scalars unquoted."""
        return self._open(path.lstrip("/"), timeout)

    def text(self, path):
        return self.raw(path).decode("utf-8")


def arg_to_uri(value):
    """Encode a Python value as a Lua literal for the Inspector's URL syntax."""
    if value is None:
        return "nil"
    if isinstance(value, bool):
        return "true" if value else "false"
    if isinstance(value, int | float):
        return repr(value)
    text = str(value)
    for quote in ('"', "'"):
        if quote not in text:
            return quote + text + quote
    raise ValueError(f"cannot quote {text!r}")


def first(result):
    return result[0] if result else None


def preflight(ins, book):
    return {
        "koreader_version": first(ins.call("globals/package/loaded/version/getCurrentRevision")),
        "device_model": ins.raw("device/model").decode(),
        "book_exists": first(ins.call("globals/package/loaded/util/fileExists", book)),
        "book_size": first(ins.call("globals/lfs/attributes", book, "size")),
        "autostart": ins.get("g_settings/data/httpinspector").get("autostart"),
    }


def reader_is_open(ins, book):
    try:
        return ins.text("ui/document/file") == book and bool(ins.text("ui/rolling/xpointer"))
    except (urllib.error.URLError, OSError):
        return False


def wait_for_reader(ins, book, timeout=60):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if reader_is_open(ins, book):
            return
        time.sleep(1)
    raise TimeoutError("reader did not open")


def open_book(ins, book):
    """Open the book unless it is already open, then wait for the reader."""
    if "ReaderUI" not in ins.text("ui/") or ins.text("ui/document/file") != book:
        # Opening the reader restarts the Inspector, which drops this request.
        with contextlib.suppress(urllib.error.URLError, OSError):
            ins.call("ui/openFile", book)
        time.sleep(3)
    wait_for_reader(ins, book)


def text_from(ins, xpointer):
    """Text of the xpointer's node from its offset.

    getTextFromXPointer returns the whole node text, so slice at the offset.
    """
    node_text = first(ins.call("ui/document/getTextFromXPointer", xpointer)) or ""
    offset = xpointer.rpartition(".")[2]
    return node_text[int(offset) :] if offset.isdigit() else node_text


def walk_characters(ins, start):
    """Every visible character's xpointer, in document order, with its character."""
    xpointer = start
    while True:  # rewind to the document's first visible character
        previous = first(ins.call("ui/document/getPrevVisibleChar", xpointer))
        if not previous or previous == xpointer:
            break
        xpointer = previous
    characters, seen = [], set()
    while xpointer and xpointer not in seen:
        seen.add(xpointer)
        characters.append({"xpointer": xpointer, "char": text_from(ins, xpointer)[:1] or None})
        xpointer = first(ins.call("ui/document/getNextVisibleChar", xpointer))
    return characters


def assert_undisturbed(ins):
    """Stop if a dialog or menu (for example from a stray touch) sits over the reader."""
    listing = ins.text("UIManager/_window_stack/")
    windows = [
        line
        for line in listing.splitlines()
        if INSPECTOR_PREFIX in line and "title='get as JSON'" in line
    ]
    if len(windows) != 1:
        raise RuntimeError(f"{len(windows)} windows open on the device; close any dialog and rerun")


def search(ins, pattern):
    hits = first(ins.call("ui/document/findAllText", pattern, False, 3, 50, False)) or []
    return [
        {
            "pos0": hit.get("start"),
            "pos1": hit.get("end"),
            "matched_text": hit.get("matched_text"),
            "prev_text": hit.get("prev_text"),
            "next_text": hit.get("next_text"),
        }
        for hit in hits
    ]


def goto_page(ins, page):
    ins.call("ui/rolling/onGotoPage", page)
    time.sleep(1)
    return ins.text("ui/rolling/xpointer")


def page_tops(ins):
    count = int(ins.text("ui/document/info/number_of_pages"))
    tops = []
    for page in range(1, count + 1):
        xpointer = goto_page(ins, page)
        tops.append(
            {"page": page, "xpointer": xpointer, "first_words": text_from(ins, xpointer)[:80]}
        )
    return tops


def document_settings(ins, font_size):
    return {
        "font_size": font_size,
        "view_mode": ins.text("ui/view/view_mode"),
        "embedded_css": ins.text("ui/document/configurable/embedded_css"),
        "cre_dom_version": ins.text("ui/doc_settings/data/cre_dom_version"),
        "hide_nonlinear_flows": ins.text("ui/rolling/hide_nonlinear_flows"),
        "pages": int(ins.text("ui/document/info/number_of_pages")),
    }


def record_stop(ins, pages):
    """One real stop on a middle page, saved the way closing the book saves it."""
    page = pages[len(pages) // 2]["page"]
    rolling_xpointer = goto_page(ins, page)
    ins.call("ui/saveSettings")
    return {
        "page": page,
        "rolling_xpointer": rolling_xpointer,
        "last_xpointer": ins.text("ui/doc_settings/data/last_xpointer"),
    }


def save_sidecar(ins, book, capture, out_dir):
    """Write the sidecar as closing the book does, but leave the book open.

    Never call ui/onClose: on Android it leaves KOReader without a window.
    """
    ins.call("ui/saveSettings")
    sidecar_path = first(ins.call("globals/package/loaded/docsettings/findSidecarFile", book))
    capture["sidecar_path"] = sidecar_path
    capture["final_last_xpointer"] = ins.text("ui/doc_settings/data/last_xpointer")
    if sidecar_path:
        sidecar = first(ins.call("globals/package/loaded/util/readFromFile", sidecar_path, "rb"))
        (out_dir / "metadata.epub.lua").write_text(sidecar or "", encoding="utf-8")


def write_capture(capture, out_dir):
    with (out_dir / "capture.json").open("w", encoding="utf-8") as handle:
        json.dump(capture, handle, ensure_ascii=False, indent=1)


def run_capture(ins, book, out_dir, capture):
    open_book(ins, book)
    default_font = int(ins.text("ui/document/configurable/font_size"))
    capture["document"] = document_settings(ins, default_font)
    assert_undisturbed(ins)
    capture["characters"] = walk_characters(ins, goto_page(ins, 1))
    capture["markers"] = {marker: search(ins, marker) for marker in MARKERS}
    capture["phrases"] = {
        name: {"pattern": pattern, "hits": search(ins, pattern)} for name, pattern in PHRASES
    }

    ins.call("ui/font/onSetFontSize", LARGE_FONT_SIZE)
    time.sleep(3)
    write_capture(capture, out_dir)
    assert_undisturbed(ins)
    pages = page_tops(ins)
    capture["page_tops"] = {"font_size": LARGE_FONT_SIZE, "pages": pages}
    capture["stop"] = record_stop(ins, pages)
    write_capture(capture, out_dir)
    assert_undisturbed(ins)
    (out_dir / "stop-screen.png").write_bytes(ins.raw("device/screen/bb"))

    ins.call("ui/font/onSetFontSize", default_font)
    time.sleep(2)
    save_sidecar(ins, book, capture, out_dir)
    write_capture(capture, out_dir)


def main(argv):
    hostport, book, out_dir = argv[1], argv[2], Path(argv[3])
    ins = Inspector(hostport)
    capture = {
        "preflight": preflight(ins, book),
        "captured_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
    }
    print(json.dumps(capture["preflight"], ensure_ascii=False))
    if "--open" not in argv[4:]:
        return 0
    run_capture(ins, book, out_dir, capture)
    print(
        f"characters={len(capture['characters'])} "
        f"pages={len(capture['page_tops']['pages'])} stop={capture['stop']}"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

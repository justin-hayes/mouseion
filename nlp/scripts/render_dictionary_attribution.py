#!/usr/bin/env python3
"""Render the dictionary image's ATTRIBUTION file from index metadata.

The output holds a ``Source:`` line and the fixed attribution notice for every
source present in the index, plus the pins and metadata that source was derived
from. Generation and verification fail when the index has a source without a
notice or the attribution file lacks a source's line.
"""

from __future__ import annotations

import argparse
import sqlite3
import sys
from collections.abc import Iterable
from contextlib import closing
from pathlib import Path
from typing import Final

WIKTIONARY: Final = "wiktionary"
LSJ: Final = "lsj"
LEWIS_SHORT: Final = "lewis-short"
SOURCE_ORDER: Final = (WIKTIONARY, LSJ, LEWIS_SHORT)
KNOWN_PIN_KEYS: Final = {"lsj_pin": LSJ, "ls_pin": LEWIS_SHORT}
LSJ_ATTRIBUTION: Final = (
    "Ancient Greek dictionary entry: LSJ (Liddell-Scott-Jones, A Greek-English Lexicon) "
    "in the PerseusDL/lexica digitisation (CC BY-SA 4.0)"
)
LEWIS_SHORT_ATTRIBUTION: Final = (
    "Latin dictionary entry: Lewis & Short, A Latin Dictionary, "
    "in the PerseusDL/lexica digitisation (CC BY-SA 4.0)"
)
HEADER: Final = """\
Mouseion dictionary index attribution
=====================================

This file is generated from the index metadata. It records every source
present in the index, the required attribution, the licence and the pinned
source or revision it was derived from. The full licence texts ship in
/licenses beside this file.
"""


class AttributionError(Exception):
    """Raised when attribution cannot be generated or verified."""


def _has_rows(connection: sqlite3.Connection, query: str) -> bool:
    try:
        return connection.execute(query).fetchone() is not None
    except sqlite3.Error:
        return False


def _read_metadata(connection: sqlite3.Connection) -> dict[str, str]:
    try:
        rows = connection.execute("SELECT key, value FROM metadata").fetchall()
    except sqlite3.Error as error:
        raise AttributionError(f"cannot read index metadata: {error}") from error
    return {str(key): str(value) for key, value in rows}


def present_sources(connection: sqlite3.Connection, metadata: dict[str, str]) -> list[str]:
    """Return the source ids represented in the index, in notice order."""
    sources: list[str] = []
    if (
        metadata.get("source", "").strip()
        or metadata.get("attribution", "").strip()
        or metadata.get("license", "").strip()
        or _has_rows(connection, "SELECT 1 FROM entries LIMIT 1")
        or _has_rows(connection, "SELECT 1 FROM greek_entries LIMIT 1")
    ):
        sources.append(WIKTIONARY)
    if metadata.get("lsj_pin", "").strip() or _has_rows(
        connection, "SELECT 1 FROM lsj_entries LIMIT 1"
    ):
        sources.append(LSJ)
    if metadata.get("ls_pin", "").strip() or _has_rows(
        connection, "SELECT 1 FROM ls_entries LIMIT 1"
    ):
        sources.append(LEWIS_SHORT)
    for key in sorted(metadata):
        if key.endswith("_pin") and key not in KNOWN_PIN_KEYS and metadata[key].strip():
            sources.append(key.removesuffix("_pin"))
    return sources


def read_index(path: Path) -> tuple[dict[str, str], list[str]]:
    """Read an index's metadata and the sources it contains."""
    if not path.is_file():
        raise AttributionError(f"index file not found: {path}")
    uri = f"file:{path.resolve().as_posix()}?mode=ro"
    try:
        connection = sqlite3.connect(uri, uri=True)
    except sqlite3.Error as error:
        raise AttributionError(f"cannot open index {path}: {error}") from error
    with closing(connection):
        metadata = _read_metadata(connection)
        return metadata, present_sources(connection, metadata)


def _metadata_value(metadata: dict[str, str], key: str) -> str:
    return metadata.get(key, "").strip() or "unknown"


def _wiktionary_notice(metadata: dict[str, str]) -> str:
    return "\n".join(
        (
            f"Source: {WIKTIONARY}",
            "Attribution: Wiktionary contributors; CC BY-SA 4.0 / GFDL; "
            "extracted by Wiktextract and published by Kaikki.org; "
            "derived data remains share-alike",
            "Licence: CC BY-SA 4.0 or GFDL 1.3 (Wikimedia Terms of Use §7)",
            "Pinned source: Kaikki.org Wiktextract enwiktionary JSONL",
            f"Dump date: {_metadata_value(metadata, 'dump_date')}",
            f"Extraction date: {_metadata_value(metadata, 'extraction_date')}",
            f"Wiktextract commit: {_metadata_value(metadata, 'wiktextract_commit')}",
            f"Source SHA-256: {_metadata_value(metadata, 'source_sha256')}",
            "Licence texts: licenses/CC-BY-SA-4.0.txt, licenses/GFDL-1.3.txt",
        )
    )


def _pinned_notice(metadata: dict[str, str], source: str, attribution: str, pin_key: str) -> str:
    pin = metadata.get(pin_key, "").strip()
    if not pin:
        raise AttributionError(
            f"source '{source}' is present in the index but metadata has no {pin_key}"
        )
    return "\n".join(
        (
            f"Source: {source}",
            f"Attribution: {attribution}",
            "Licence: CC BY-SA 4.0",
            f"Pinned revision: PerseusDL/lexica@{pin}",
            "Licence text: licenses/CC-BY-SA-4.0.txt",
        )
    )


def _notice(metadata: dict[str, str], source: str) -> str:
    if source == WIKTIONARY:
        return _wiktionary_notice(metadata)
    if source == LSJ:
        return _pinned_notice(metadata, LSJ, LSJ_ATTRIBUTION, "lsj_pin")
    if source == LEWIS_SHORT:
        return _pinned_notice(metadata, LEWIS_SHORT, LEWIS_SHORT_ATTRIBUTION, "ls_pin")
    raise AttributionError(f"index source '{source}' has no attribution notice")


def render_attribution(metadata: dict[str, str], sources: Iterable[str]) -> str:
    """Render the attribution file for the index's present sources."""
    notices = [_notice(metadata, source) for source in sources]
    return "\n\n".join((HEADER.rstrip(), *notices)) + "\n"


def verify_attribution(
    metadata: dict[str, str], sources: Iterable[str], attribution_text: str
) -> None:
    """Fail when an attribution file lacks a source's line or notice."""
    source_list = list(sources)
    for source in source_list:
        _notice(metadata, source)
    lines = {line.strip() for line in attribution_text.splitlines()}
    missing = [f"Source: {source}" for source in source_list if f"Source: {source}" not in lines]
    if missing:
        raise AttributionError("attribution file is missing required lines: " + ", ".join(missing))


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--index", type=Path, required=True, help="dictionary index SQLite file")
    actions = parser.add_mutually_exclusive_group(required=True)
    actions.add_argument("--output", type=Path, help="write the generated ATTRIBUTION file")
    actions.add_argument(
        "--check", type=Path, help="verify an existing ATTRIBUTION file against the index"
    )
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        metadata, sources = read_index(args.index)
        if args.output is not None:
            args.output.parent.mkdir(parents=True, exist_ok=True)
            args.output.write_text(render_attribution(metadata, sources), encoding="utf-8")
            args.output.chmod(0o644)
        else:
            verify_attribution(metadata, sources, args.check.read_text(encoding="utf-8"))
    except (AttributionError, OSError) as error:
        print(f"render_dictionary_attribution: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

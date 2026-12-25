#!/usr/bin/env python3
"""Render the dictionary image's ATTRIBUTION file from index metadata.

The output holds a ``Source:`` line and the fixed attribution notice for every
source present in the index, plus the pins and metadata that source was derived
from. Generation and verification fail when the index has a source without a
notice or the attribution file lacks a source's line.
"""

from __future__ import annotations

import argparse
import os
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
PERSEUS_CREDIT: Final = (
    "Text provided under a CC BY-SA license by Perseus Digital Library, "
    # Perseus requires this exact credit wording, including its URL scheme.
    "http://www.perseus.tufts.edu, with funding from "  # NOSONAR
    "The National Endowment for the Humanities."
)
PERSEUS_ACCESS_URL: Final = "https://github.com/PerseusDL/lexica/"
PERSEUS_MODIFICATIONS_URL: Final = "https://github.com/PerseusDL/lexica/issues"
LSJ_FILE_HEADER: Final = (
    "File header: A Greek-English Lexicon (Machine readable text); "
    "Henry George Liddell and Robert Scott; revised and augmented by "
    "Sir Henry Stuart Jones with Roderick McKenzie; Clarendon Press, Oxford, 1940; "
    "ISBN 0198642261"
)
LEWIS_SHORT_FILE_HEADER: Final = (
    "File header: A Latin Dictionary (founded on Andrews' edition of Freund's "
    "Latin dictionary); Charlton T. Lewis and Charles Short; Clarendon Press, Oxford, 1879; "
    "ISBN 0198642016"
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


def _check_path_components(path: Path, label: str) -> None:
    if ".." in path.parts:
        raise AttributionError(f"{label} path must not contain '..': {path}")
    if path.is_symlink():
        raise AttributionError(f"{label} path must not be a symlink: {path}")
    if path.parent.exists() and (path.parent.is_symlink() or not path.parent.is_dir()):
        raise AttributionError(f"{label} parent must be a directory: {path.parent}")


def _require_regular_file(path: Path, label: str) -> None:
    _check_path_components(path, label)
    if not path.exists():
        raise AttributionError(f"{label} file not found: {path}")
    if not path.is_file():
        raise AttributionError(f"{label} path must be a regular file: {path}")


def _require_output_path(path: Path, label: str) -> None:
    _check_path_components(path, label)
    if path.exists() and not path.is_file():
        raise AttributionError(f"{label} path must be a regular file: {path}")


def _open_trusted_path(path: Path, flags: int, mode: int = 0o600) -> int:
    # Operator-supplied maintainer build CLI paths, not LLM or network input;
    # callers validate them above and O_NOFOLLOW refuses symlink swaps.
    return os.open(path, flags | os.O_NOFOLLOW, mode)  # NOSONAR


def _read_trusted_text(path: Path, label: str) -> str:
    _require_regular_file(path, label)
    descriptor = _open_trusted_path(path, os.O_RDONLY)
    with os.fdopen(descriptor, "r", encoding="utf-8") as handle:
        return handle.read()


def _write_attribution(path: Path, text: str) -> None:
    _require_output_path(path, "--output")
    path.parent.mkdir(parents=True, exist_ok=True)
    descriptor = _open_trusted_path(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o644)
    # The unprivileged web container reads this public file from the image, so
    # it must be world-readable.
    os.fchmod(descriptor, 0o644)  # NOSONAR
    with os.fdopen(descriptor, "w", encoding="utf-8") as handle:
        handle.write(text)


def read_index(path: Path) -> tuple[dict[str, str], list[str]]:
    """Read an index's metadata and the sources it contains."""
    _require_regular_file(path, "index")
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


def _access_date(metadata: dict[str, str]) -> str:
    for key in ("extraction_date", "generated_at", "dump_date"):
        value = metadata.get(key, "").strip()
        if value:
            return value
    return "unknown"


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


def _pinned_notice(
    metadata: dict[str, str],
    source: str,
    attribution: str,
    pin_key: str,
    file_header: str,
) -> str:
    pin = metadata.get(pin_key, "").strip()
    if not pin:
        raise AttributionError(
            f"source '{source}' is present in the index but metadata has no {pin_key}"
        )
    access_date = _access_date(metadata)
    return "\n".join(
        (
            f"Source: {source}",
            f"Attribution: {attribution}",
            PERSEUS_CREDIT,
            f"Data accessed from {PERSEUS_ACCESS_URL} {access_date}.",
            "Availability statement: left intact (reproduced unchanged above)",
            "Modifications: any modifications are offered to Perseus Digital Library at "
            f"{PERSEUS_MODIFICATIONS_URL}",
            file_header,
            "Licence: CC BY-SA 4.0",
            f"Pinned revision: PerseusDL/lexica@{pin}",
            "Licence text: licenses/CC-BY-SA-4.0.txt",
        )
    )


def _notice(metadata: dict[str, str], source: str) -> str:
    if source == WIKTIONARY:
        return _wiktionary_notice(metadata)
    if source == LSJ:
        return _pinned_notice(metadata, LSJ, LSJ_ATTRIBUTION, "lsj_pin", LSJ_FILE_HEADER)
    if source == LEWIS_SHORT:
        return _pinned_notice(
            metadata,
            LEWIS_SHORT,
            LEWIS_SHORT_ATTRIBUTION,
            "ls_pin",
            LEWIS_SHORT_FILE_HEADER,
        )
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
        if args.output is not None:
            _require_output_path(args.output, "--output")
            metadata, sources = read_index(args.index)
            _write_attribution(args.output, render_attribution(metadata, sources))
        else:
            metadata, sources = read_index(args.index)
            attribution_text = _read_trusted_text(args.check, "--check")
            verify_attribution(metadata, sources, attribution_text)
    except (AttributionError, OSError) as error:
        print(f"render_dictionary_attribution: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

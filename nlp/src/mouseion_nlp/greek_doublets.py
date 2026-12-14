"""The reviewed Modern Greek doublet table, shared by every reader.

ADR 0188 §3 makes the table one closed artifact: the Go profile applies it to
the canonical lemma, and the producer applies the same fold to the canonical
lemma it stamps. The Go side embeds the file and the producer reads the same
path, so the version string and the schema checks cannot drift between them.
"""

from __future__ import annotations

import json
import unicodedata
from functools import cache
from pathlib import Path

GREEK_DOUBLETS_ARTIFACT_VERSION = "greek-doublets/1"


def greek_doublets_path() -> Path:
    """Return the reviewed Greek doublet table the Go profile embeds."""
    repository_table = (
        Path(__file__).resolve().parents[3]
        / "internal"
        / "canonicalization"
        / "greek_doublets.json"
    )
    container_table = Path("/src/internal/canonicalization/greek_doublets.json")
    return repository_table if repository_table.exists() else container_table


def _is_folded_spelling(value: str) -> bool:
    """Report whether a table spelling is NFC-composed and case-folded."""
    return value == unicodedata.normalize("NFC", value).casefold()


def _is_headword(value: str) -> bool:
    """Report whether a table spelling is one alphabetic word."""
    return bool(value) and all(character.isalpha() for character in value)


@cache
def load_greek_doublets(path: Path | None = None) -> dict[str, str]:
    """Load and validate the reviewed Greek doublet table.

    Each key is a formal or variant headword and each value the dictionary's
    main headword. The artifact is closed: spellings are NFC-composed and
    case-folded, so the profile consults the table after its own folding.
    """
    with (path or greek_doublets_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    if not isinstance(document, dict) or document.get("version") != GREEK_DOUBLETS_ARTIFACT_VERSION:
        raise ValueError("the Greek doublet artifact has an unknown version")
    records = document.get("doublets")
    if not isinstance(records, dict) or not records:
        raise ValueError("the Greek doublet artifact has no doublets")
    doublets: dict[str, str] = {}
    for variant, main in records.items():
        if (
            not isinstance(variant, str)
            or not isinstance(main, str)
            or variant != variant.strip()
            or main != main.strip()
            or not _is_folded_spelling(variant)
            or not _is_folded_spelling(main)
            or not _is_headword(variant)
            or not _is_headword(main)
            or variant == main
        ):
            raise ValueError(f"malformed Greek doublet: {variant!r} -> {main!r}")
        doublets[variant] = main
    return doublets


def greek_doublets() -> dict[str, str]:
    """Return the reviewed Greek doublet table, loaded once."""
    return load_greek_doublets()

"""The reviewed French spelling-variant table, shared by every reader.

ADR 0187 §5 makes the table one closed artifact: the producer applies it to
the canonical lemma, the dictionary derivation applies it to lookup keys, and
the generator writes it. Every reader loads and validates it here, so the
version string and the schema checks cannot drift between them.
"""

from __future__ import annotations

import json
import unicodedata
from functools import cache
from pathlib import Path

FRENCH_SPELLING_VARIANTS_ARTIFACT_VERSION = "french-spelling-variants/1"


def french_spelling_variants_path() -> Path:
    """Return the reviewed French spelling-variant table the Go profile embeds."""
    repository_table = (
        Path(__file__).resolve().parents[3]
        / "internal"
        / "canonicalization"
        / "french_spelling_variants.json"
    )
    container_table = Path("/src/internal/canonicalization/french_spelling_variants.json")
    return repository_table if repository_table.exists() else container_table


def _is_folded_spelling(value: str) -> bool:
    """Report whether a table spelling is NFC-composed and case-folded."""
    return value == unicodedata.normalize("NFC", value).casefold()


@cache
def load_french_spelling_variants(path: Path | None = None) -> dict[str, str]:
    """Load and validate the reviewed French spelling-variant table.

    Each key is a variant spelling and each value the dictionary's main
    headword. The artifact is closed: spellings are NFC-composed and
    case-folded, so the profile consults the table after its own folding.
    """
    with (path or french_spelling_variants_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    if (
        not isinstance(document, dict)
        or document.get("version") != FRENCH_SPELLING_VARIANTS_ARTIFACT_VERSION
    ):
        raise ValueError("the French spelling-variant artifact has an unknown version")
    records = document.get("equivalences")
    if not isinstance(records, dict) or not records:
        raise ValueError("the French spelling-variant artifact has no equivalences")
    variants: dict[str, str] = {}
    for variant, main in records.items():
        if (
            not isinstance(variant, str)
            or not isinstance(main, str)
            or variant != variant.strip()
            or main != main.strip()
            or not _is_folded_spelling(variant)
            or not _is_folded_spelling(main)
            or variant == main
            or not any(character.isalpha() for character in variant)
            or any(character.isdigit() for character in variant)
        ):
            raise ValueError(f"malformed French spelling variant: {variant!r} -> {main!r}")
        variants[variant] = main
    return variants


def french_spelling_variants() -> dict[str, str]:
    """Return the reviewed French spelling-variant table, loaded once."""
    return load_french_spelling_variants()

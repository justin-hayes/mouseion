#!/usr/bin/env python3
"""Derive the reviewed French spelling-variant table from the Kaikki dump.

The French canonicalization profile applies a closed table of 1990 rectified
spellings and œ/oe variants in the canonical lemma only (ADR 0187 §5). The
producer and the Go server share the committed artifact this script writes, so
one word keeps one identity however a book spells it.

A surface is included only when every one of its own senses is a spelling
variant ("post-1990 spelling of", "pre-1990 spelling of", "nonstandard spelling
of") and the dictionary has a main entry for the target. A homograph with a real
sense of its own is not a variant and stays out (*soir* the noun is not *seoir*),
and a target that the dictionary does not hold as a word is not a headword. The
fold direction follows the dictionary's main headword, so *nénuphar* folds to the
reformed *nénufar*. Targets are the first word of the gloss; the analysis
applies the table to a single lemma, never to a phrase's explanation.

The artifact is closed and schema-checked on load by the producer and the Go
profile. Regenerate it from the pinned dump with:

    PYTHONPATH=nlp/src:gen/python .venv/bin/python \\
        nlp/scripts/derive_french_spelling_variants.py
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import json
import re
import sys
import unicodedata
from collections import defaultdict
from collections.abc import Iterator
from dataclasses import dataclass, field
from pathlib import Path

# The script runs directly from the Makefile/CLI without PYTHONPATH for its own
# directory, so resolve the sibling derivation module explicitly.
sys.path.insert(0, str(Path(__file__).resolve().parent))
from derive_dictionary_index import FRENCH_LANGUAGE, download_cache_path

ARTIFACT_VERSION = "french-spelling-variants/1"
DEFAULT_OUTPUT = (
    Path(__file__).resolve().parents[2]
    / "internal"
    / "canonicalization"
    / "french_spelling_variants.json"
)
SPELLING_PATTERN = re.compile(
    r"\b(?P<kind>post-1990|pre-1990|nonstandard) spelling of (?P<target>.+)$",
    re.IGNORECASE,
)
# A gloss can explain its target (*punch (“punch (drink)”) *) or list a second
# word after a comma; only the first written word is the headword.
TARGET_END = re.compile(r"\s*\(|\s*[“\",;:]")


def french_items(input_path: Path) -> Iterator[dict]:
    """Yield each French Kaikki item from the gzipped dump."""
    with gzip.open(input_path, mode="rt", encoding="utf-8") as source:
        for line in source:
            if not line.strip() or '"lang_code": "fr"' not in line:
                continue
            item = json.loads(line)
            if item.get("lang_code") == FRENCH_LANGUAGE:
                yield item


def folded_form(surface: str) -> str:
    """Return the canonical-lemma form the table keys and values use."""
    return unicodedata.normalize("NFC", surface.strip()).casefold()


def spelling_target(gloss: str) -> str | None:
    """Return the main headword a spelling-variant gloss points at, or None."""
    match = SPELLING_PATTERN.search(gloss.strip())
    if match is None:
        return None
    target = TARGET_END.split(match.group("target"), maxsplit=1)[0].strip()
    target = target.rstrip(".").strip()
    return folded_form(target) if target else None


def sense_target(sense: dict) -> str | None:
    """Return the spelling-variant target recorded on one sense, or None."""
    for gloss in sense.get("glosses") or []:
        if isinstance(gloss, str):
            target = spelling_target(gloss)
            if target is not None:
                return target
    return None


class SpellingEvidence:
    """The dictionary evidence one scan of the dump collects."""

    def __init__(self) -> None:
        # Exact written form -> whether it has a real sense and its variant
        # targets. Case matters here: the river Ognon is not the onion spelling
        # ognon, and only the latter has a spelling-variant sense.
        self.words: dict[str, WordEvidence] = {}

    def add(self, item: dict) -> None:
        raw_word = item.get("word")
        if not isinstance(raw_word, str) or not raw_word.strip():
            return
        raw = unicodedata.normalize("NFC", raw_word.strip())
        entry = self.words.setdefault(raw, WordEvidence())
        for raw_sense in item.get("senses", []):
            if not isinstance(raw_sense, dict):
                continue
            target = sense_target(raw_sense)
            if target is not None:
                entry.targets.append(target)
            elif not raw_sense.get("form_of") and not raw_sense.get("alt_of"):
                entry.real = True

    def closed_table(self) -> tuple[dict[str, str], int]:
        """Return the reviewed variant -> main-headword table and skip count."""
        real_words = {folded_form(raw) for raw, entry in self.words.items() if entry.real}
        by_key: dict[str, list[str]] = defaultdict(list)
        for raw, entry in self.words.items():
            if entry.real:
                continue
            if entry.targets:
                by_key[folded_form(raw)].extend(entry.targets)
        table: dict[str, str] = {}
        skipped = 0
        for key, targets in sorted(by_key.items()):
            distinct = set(targets)
            if len(distinct) != 1:
                skipped += 1
                continue
            target = next(iter(distinct))
            if target not in real_words or not is_canonical_variant(key, target):
                skipped += 1
                continue
            table[key] = target
        return table, skipped


@dataclass
class WordEvidence:
    """One written form's real-sense flag and spelling-variant targets."""

    real: bool = False
    targets: list[str] = field(default_factory=list)


def is_canonical_variant(key: str, target: str) -> bool:
    """Say whether a variant and its headword may enter the table."""
    return (
        key != target
        and key == key.strip()
        and target == target.strip()
        and any(character.isalpha() for character in key)
        and not any(character.isdigit() for character in key)
    )


def derive(input_path: Path, output_path: Path, source_sha256: str, dump_date: str) -> None:
    evidence = SpellingEvidence()
    for item in french_items(input_path):
        evidence.add(item)
    table, skipped = evidence.closed_table()
    document = {
        "version": ARTIFACT_VERSION,
        "description": (
            "Closed French spelling-variant table for the canonical lemma. Each key is a "
            "reviewed spelling variant (post-1990, pre-1990 or nonstandard); each value is "
            "the dictionary's main headword. Derived from Kaikki spelling-variant senses, "
            "then reviewed; never hand-edited."
        ),
        "source": (
            f"Kaikki.org Wiktextract enwiktionary JSONL; dump {dump_date}; sha256 {source_sha256}"
        ),
        "equivalences": dict(sorted(table.items())),
    }
    output_path.write_text(
        json.dumps(document, ensure_ascii=False, indent=1) + "\n", encoding="utf-8"
    )
    print(
        f"wrote {len(table)} French spelling variants; skipped {skipped} ambiguous or "
        "targetless words",
        file=sys.stderr,
    )


def file_sha256(path: Path) -> str:
    """Hash the decompressed dump content the index metadata records."""
    digest = hashlib.sha256()
    with gzip.open(path, "rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", type=Path, help="raw Kaikki/Wiktextract JSONL.gz")
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument("--source-sha256", help="skip hashing with this known source hash")
    parser.add_argument("--dump-date", default="2026-12-10")
    args = parser.parse_args()
    input_path = args.input or download_cache_path()
    if not input_path.is_file():
        parser.error(f"Kaikki dump not found: {input_path}")
    source_sha256 = args.source_sha256 or file_sha256(input_path)
    derive(input_path, args.output, source_sha256, args.dump_date)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

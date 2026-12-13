#!/usr/bin/env python3
"""Derive the reviewed French compound-headword artifact from the Kaikki dump.

The producer cannot read the SQLite dictionary index at serve time, so it needs
a committed, closed lexicon to decide whether adjacent tokens the analyzer split
at a hyphen or apostrophe are one dictionary word (*rendez-vous*, *presqu'île*,
*entr'ouvrit*). This script derives that lexicon from the same Kaikki dump the
index uses.

A surface is included only when it is a French Wiktionary word with a hyphen or
an internal apostrophe and no whitespace. Its canonical lemma is the word itself
when it has a real (not form-of/alternative-of) sense, otherwise the current
headword its alternative-of/dated sense points at (*entr'ouvrir* -> *entrouvrir*).
The headword's own inflected and alternative forms that keep a separator are
included too, so *entr'ouvrit* resolves to *entrouvrir*. The chosen UPOS is the
first real reading in ``UPOS_PRIORITY`` order.

The artifact is closed and schema-checked on load by the producer. Regenerate it
from the pinned dump with:

    PYTHONPATH=nlp/src:gen/python .venv/bin/python \\
        nlp/scripts/derive_french_compound_headwords.py
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import json
import sys
import unicodedata
from collections import Counter
from collections.abc import Iterator
from pathlib import Path

# The script runs directly from the Makefile/CLI without PYTHONPATH for its own
# directory, so resolve the sibling derivation module explicitly.
sys.path.insert(0, str(Path(__file__).resolve().parent))
from derive_dictionary_index import (
    FRENCH_LANGUAGE,
    download_cache_path,
    normalize,
    sense_is_form_or_alt_of,
    upos_for,
)

ARTIFACT_VERSION = "french-compound-headwords/1"
DEFAULT_OUTPUT = Path(__file__).resolve().parents[1] / "french_compound_headwords.json"
SEPARATORS = frozenset({"-", "\u2019", "'"})
# The preferred reading when a headword has more than one real part of speech
# (*arc-en-ciel* is ADJ and NOUN; the noun is the compound's lexical identity).
UPOS_PRIORITY = (
    "NOUN",
    "VERB",
    "ADJ",
    "ADV",
    "PRON",
    "PROPN",
    "NUM",
    "DET",
    "ADP",
    "CCONJ",
    "SCONJ",
    "INTJ",
    "PART",
    "X",
)


def french_items(input_path: Path) -> Iterator[dict]:
    """Yield each French Kaikki item, skipping other languages cheaply."""
    open_input = gzip.open if input_path.suffix == ".gz" else Path.open
    with open_input(input_path, mode="rt", encoding="utf-8") as source:
        for line in source:
            if not line.strip() or '"lang_code": "fr"' not in line:
                continue
            item = json.loads(line)
            if item.get("lang_code") == FRENCH_LANGUAGE:
                yield item


def is_compound(surface: str) -> bool:
    """Say whether a surface is a single word joined by a hyphen or apostrophe."""
    if not surface or any(character.isspace() for character in surface):
        return False
    return (
        len(surface) > 2
        and surface[0] not in SEPARATORS
        and surface[-1] not in SEPARATORS
        and any(separator in surface[1:-1] for separator in SEPARATORS)
    )


def folded_form(surface: str) -> str:
    return unicodedata.normalize("NFC", surface.strip()).casefold().replace("\u2019", "'")


def linked_words(sense: dict, field: str) -> list[str]:
    """Return the normalized words one form-of/alternative-of sense points at."""
    words = []
    for link in sense.get(field) or []:
        if isinstance(link, dict) and isinstance(link.get("word"), str):
            words.append(folded_form(normalize(FRENCH_LANGUAGE, link["word"])))
    return words


def item_evidence(item: dict) -> tuple[set[str], list[str]]:
    """Return an item's real parts of speech and its alternative-of targets."""
    real: set[str] = set()
    alternatives: list[str] = []
    for raw_sense in item.get("senses", []):
        if not isinstance(raw_sense, dict):
            continue
        if sense_is_form_or_alt_of(item, raw_sense):
            alternatives.extend(linked_words(raw_sense, "form_of"))
            alternatives.extend(linked_words(raw_sense, "alt_of"))
            continue
        real.update(upos for upos in upos_for(item, raw_sense) if upos)
    return real, alternatives


def pick_upos(candidates: set[str]) -> str | None:
    """Return the first real reading in priority order, or None."""
    for upos in UPOS_PRIORITY:
        if upos in candidates:
            return upos
    return None


class CompoundEvidence:
    """The dictionary evidence one scan of the dump collects."""

    def __init__(self) -> None:
        # Real (non form-of) parts of speech for every French word, so an
        # alternative-of target can be resolved without a second scan.
        self.real_upos: dict[str, set[str]] = {}
        # Alternative-of/form-of targets of compound surfaces.
        self.alternatives: dict[str, list[str]] = {}
        # Inflected and alternative spellings that keep a separator.
        self.forms: dict[str, list[str]] = {}
        self.compounds: set[str] = set()
        self.skipped_ambiguous: Counter[str] = Counter()

    def add(self, item: dict) -> None:
        raw_word = item.get("word")
        if not isinstance(raw_word, str) or not raw_word.strip():
            return
        word = folded_form(normalize(FRENCH_LANGUAGE, raw_word))
        compound = is_compound(word)
        real, alternatives = item_evidence(item)
        if real:
            self.real_upos.setdefault(word, set()).update(real)
        if not compound:
            return
        self.compounds.add(word)
        if alternatives:
            self.alternatives.setdefault(word, []).extend(alternatives)
        for raw_form in item.get("forms", []):
            if not isinstance(raw_form, dict) or not isinstance(raw_form.get("form"), str):
                continue
            form = folded_form(normalize(FRENCH_LANGUAGE, raw_form["form"]))
            if is_compound(form):
                self.forms.setdefault(word, []).append(form)

    def resolve(self, word: str, seen: frozenset[str] = frozenset()) -> tuple[str, str] | None:
        """Resolve one compound surface to its canonical lemma and UPOS."""
        real = self.real_upos.get(word)
        if real and (upos := pick_upos(real)):
            return word, upos
        if word in seen:
            return None
        candidates = self._alternative_candidates(word, seen | {word})
        if not candidates:
            return None
        return min(candidates, key=lambda candidate: UPOS_PRIORITY.index(candidate[1]))

    def _alternative_candidates(self, word: str, seen: frozenset[str]) -> list[tuple[str, str]]:
        candidates: list[tuple[str, str]] = []
        for target in dict.fromkeys(self.alternatives.get(word, ())):
            if any(character.isspace() for character in target):
                continue
            if is_compound(target):
                resolved = self.resolve(target, seen)
                if resolved is not None:
                    candidates.append(resolved)
                continue
            target_upos = self.real_upos.get(target)
            if target_upos and (upos := pick_upos(target_upos)):
                candidates.append((target, upos))
        return candidates


def derive(input_path: Path, output_path: Path, source_sha256: str, dump_date: str) -> None:
    evidence = CompoundEvidence()
    for item in french_items(input_path):
        evidence.add(item)
    headwords: dict[str, tuple[str, str]] = {}
    # A real headword always wins over an inflected or alternative spelling, so
    # add every compound's own mapping first.
    ordered = sorted(evidence.compounds)
    for word in ordered:
        resolved = evidence.resolve(word)
        if resolved is None:
            evidence.skipped_ambiguous[word] += 1
            continue
        headwords[word] = resolved
    for word in ordered:
        mapping = headwords.get(word)
        if mapping is None:
            continue
        for form in dict.fromkeys(evidence.forms.get(word, ())):
            headwords.setdefault(form, mapping)
    document = {
        "version": ARTIFACT_VERSION,
        "description": (
            "Closed French compound-headword evidence for the producer. Each key is a "
            "word the analyzer may split at a hyphen or internal apostrophe; each value "
            "is the dictionary's current headword and its Universal POS. Derived from "
            "Kaikki, never hand-edited."
        ),
        "source": (
            f"Kaikki.org Wiktextract enwiktionary JSONL; dump {dump_date}; sha256 {source_sha256}"
        ),
        "headwords": {
            surface: [lemma, upos] for surface, (lemma, upos) in sorted(headwords.items())
        },
    }
    output_path.write_text(
        json.dumps(document, ensure_ascii=False, indent=1) + "\n", encoding="utf-8"
    )
    print(
        f"wrote {len(headwords)} French compound surfaces; "
        f"skipped {len(evidence.skipped_ambiguous)} without a resolvable headword",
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
    parser.add_argument("--input", type=Path, help="raw Kaikki/Wiktextract JSONL(.gz)")
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument("--source-sha256", help="skip hashing with this known source hash")
    parser.add_argument("--dump-date", default="2026-10-03")
    args = parser.parse_args()
    input_path = args.input or download_cache_path()
    if not input_path.is_file():
        parser.error(f"Kaikki dump not found: {input_path}")
    source_sha256 = args.source_sha256 or file_sha256(input_path)
    derive(input_path, args.output, source_sha256, args.dump_date)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

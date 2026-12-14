#!/usr/bin/env python3
"""Derive the committed Modern Greek lexicalised-participle headword list.

ADR 0188 §4 gives a *-μένος* participle with its own dictionary senses its own
headword as the canonical lemma, while a participle the dictionary lists only as
a verb form (*μορφωμένος*) stays with its verb. The list ships beside the
producer because the NLP service has no dictionary at analysis time, and it is
generated from the operator-built Dictionary index (never committed):

    PYTHONPATH=nlp/src:gen/python .venv/bin/python \\
        nlp/scripts/derive_greek_participle_headwords.py

`--check` reproduces the committed bytes and fails when they differ, like the
Study frequency tables. A headword is kept only when:

- its folded lemma ends in the passive-participle suffix *-μενος*;
- at least one of its senses is tagged ``participle``;
- it has an own sense: at least one sense is neither ``form-of`` nor ``alt-of``,
  so *μορφωμένος* (only "passive perfect participle of μορφώνω") is left out;
- a form-of row's unique gloss target is that headword, so every inflected form
  (``κουρασμένη``) reaches the same identity. A form that names two headwords is
  ambiguous and is not mapped.

Each record carries its dictionary evidence: the own senses' glosses and tags.
"""

from __future__ import annotations

import argparse
import importlib.util
import json
import sqlite3
import sys
import unicodedata
from collections import defaultdict
from collections.abc import Iterator
from pathlib import Path
from types import ModuleType

VERSION = "greek-participle-headwords/1"
GREEK_LANGUAGE = "el"
DEFAULT_INDEX = Path("dictionary/dictionary-index.sqlite")
DEFAULT_OUTPUT = Path("nlp/src/mouseion_nlp/greek_participle_headwords.json")
DESCRIPTION = (
    "Dictionary-derived Modern Greek lexicalised participle headwords (ADR 0188 "
    "§4). Each record is a *-μένος* headword with an own dictionary sense, its "
    "own-sense glosses and tags, and every inflected form the index maps to it. "
    "A form-of-only participle stays with its verb; the producer gives a listed "
    "token this headword as its canonical lemma and keeps the UPOS."
)
METADATA_KEYS = ("source", "dump_date", "extraction_date", "wiktextract_commit")
PARTICIPLE_SUFFIX = "μενοσ"


def _lemma_repair_module() -> ModuleType:
    """Load the sibling lemma-repair generator for its shared index helpers."""
    path = Path(__file__).with_name("derive_greek_lemma_repair.py")
    spec = importlib.util.spec_from_file_location("derive_greek_lemma_repair_shared", path)
    if spec is None or spec.loader is None:
        raise ImportError(path)
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


_SHARED = _lemma_repair_module()
# The index reader and path guard are the lemma-repair generator's own, so the
# two artifacts can never disagree about the Dictionary index or the checkout.
read_entries = _SHARED.read_entries
repository_roots = _SHARED.repository_roots
confined = _SHARED.confined


def _unaccented(value: str) -> str:
    """Return ``value`` without combining marks, for the suffix test."""
    decomposed = unicodedata.normalize("NFD", value)
    return "".join(character for character in decomposed if unicodedata.category(character) != "Mn")


def is_participle_headword(
    module: ModuleType, lemma: str, rows: list[tuple[str, list[dict]]]
) -> bool:
    """Report whether a lemma is a lexicalised *-μενος* participle headword."""
    if " " in lemma or not _unaccented(lemma).endswith(PARTICIPLE_SUFFIX):
        return False
    return any(
        any(module.is_participle(sense) for sense in senses)
        and any(not module.is_form_or_alt_of(sense) for sense in senses)
        for _upos, senses in rows
    )


def own_senses(module: ModuleType, senses: list[dict]) -> list[dict[str, object]]:
    """Return one row's own (not form-of/alt-of) senses with their evidence."""
    return [
        {"gloss": str(sense.get("Gloss", "")), "tags": [str(tag) for tag in sense.get("Tags", [])]}
        for sense in senses
        if not module.is_form_or_alt_of(sense)
    ]


def participle_rows(
    module: ModuleType, rows: list[tuple[str, list[dict]]]
) -> Iterator[tuple[str, list[dict[str, object]]]]:
    """Yield the (UPOS, own senses) rows of one participle headword."""
    for upos, senses in rows:
        if not any(module.is_participle(sense) for sense in senses):
            continue
        own = own_senses(module, senses)
        if own:
            yield upos, own


def form_targets(
    module: ModuleType, entries: dict[str, list[tuple[str, list[dict]]]]
) -> dict[str, set[str]]:
    """Map every form-of row to the headwords its glosses name."""
    targets: dict[str, set[str]] = defaultdict(set)
    for lemma, rows in entries.items():
        if " " in lemma:
            continue
        for _upos, senses in rows:
            if not senses or not all(module.is_form_or_alt_of(sense) for sense in senses):
                continue
            named = {target for sense in senses if (target := module.gloss_target(sense))}
            if len(named) == 1:
                targets[lemma].update(named)
    return targets


def derive(
    entries: dict[str, list[tuple[str, list[dict]]]],
) -> list[dict[str, object]]:
    """Return the sorted participle-headword records of the list."""
    module = _SHARED
    headwords: dict[str, dict[str, object]] = {}
    for lemma, rows in entries.items():
        if not is_participle_headword(module, lemma, rows):
            continue
        # The dictionary describes one headword once; if two POS rows qualify,
        # the first in the index's order is the entry, which keeps the artifact
        # deterministic for a given index.
        upos, own = next(participle_rows(module, rows))
        headwords[lemma] = {"headword": lemma, "upos": upos, "senses": own}
    forms = form_targets(module, entries)
    for lemma, record in headwords.items():
        mapped: set[str] = {lemma}
        for form, named in forms.items():
            if named == {lemma}:
                mapped.add(form)
        record["forms"] = sorted(mapped)
    return [headwords[lemma] for lemma in sorted(headwords)]


def read_metadata(index: Path) -> dict[str, str]:
    """Return the index's provenance metadata, or empty values when absent."""
    if not index.is_file():
        raise SystemExit(f"{index} is not a file; build the dictionary index first")
    connection = sqlite3.connect(f"{index.resolve().as_uri()}?mode=ro", uri=True)
    try:
        try:
            rows = connection.execute("select key, value from metadata").fetchall()
        except sqlite3.OperationalError:
            rows = []
    finally:
        connection.close()
    values = {str(key): str(value) for key, value in rows}
    return {key: values.get(key, "") for key in METADATA_KEYS}


def render(records: list[dict[str, object]], metadata: dict[str, str]) -> str:
    """Render the deterministic committed artifact."""
    document = {
        "version": VERSION,
        "description": DESCRIPTION,
        **{key: metadata.get(key, "") for key in METADATA_KEYS},
        "headwords": records,
    }
    return json.dumps(document, ensure_ascii=False, indent=2) + "\n"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--index", type=Path, default=DEFAULT_INDEX)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument(
        "--check",
        action="store_true",
        help="fail when the committed list differs from the regenerated bytes",
    )
    args = parser.parse_args()
    roots = repository_roots()
    index = confined(args.index, "--index", roots)
    output = confined(args.output, "--output", roots)
    metadata = read_metadata(index)
    records = derive(read_entries(index))
    rendered = render(records, metadata)
    if args.check:
        if not output.is_file():
            print(f"{args.output} is missing", file=sys.stderr)
            return 1
        if output.read_text(encoding="utf-8") != rendered:
            print(f"{args.output} is stale; regenerate it", file=sys.stderr)
            return 1
        print(f"{args.output} is current")
        return 0
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(rendered, encoding="utf-8")
    print(f"Wrote {args.output}: {len(records)} participle headwords")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

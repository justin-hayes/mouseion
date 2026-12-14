#!/usr/bin/env python3
"""Derive the committed Modern Greek doublet table (ADR 0188 §3).

The table maps a formal or variant headword to the Dictionary's main headword in
the canonical lemma only, so *μιλώ* is studied as *μιλάω* and *λέγω* as *λέω*.
The producer and the Go profile share the committed artifact this script writes
(``internal/canonicalization/greek_doublets.json``), so the two cannot drift.
Each record maps one headword the analyzer can emit as a lemma to the unique
Dictionary headword of the same UPOS, as the index's ``alt-of`` senses describe
it. Run this generator against the operator-built index and commit the artifact:

    PYTHONPATH=nlp/src:gen/python .venv/bin/python \\
        nlp/scripts/derive_greek_doublets.py

`--check` reproduces the committed bytes and fails when they differ, like the
Study frequency tables. A headword is kept only when:

- it is a single alphabetic word with a Universal POS the producer understands;
- every one of its own senses is an ``alt-of`` alternative (a word that also has
  an ordinary sense of its own is never folded onto another);
- no sense describes a diminutive or augmentative (*σπιτάκι*, *κορτιτσάκι*
  keep their own headwords);
- the ``alt-of`` senses name exactly one target of the same Universal POS, and
  that target is a Dictionary headword of that POS;
- a target the dictionary lists only as "passive of X" is followed one hop to X,
  exactly as the lemma-repair form table follows it, so the two artifacts agree
  on every shared headword.

A headword whose rows name different targets in different parts of speech is
skipped: the table is keyed by lemma alone, so it cannot fold one reading
without folding the other. A chain of alternatives is resolved to its final
main headword, so applying the table twice changes nothing.

The index does not tag every alternative with ``alt-of``. Two reviewed pairs the
ticket decides are therefore recorded explicitly: *μιλώ* glosses itself only as
"a more formal variant of μιλάω", and *πάω* carries an ``alt-of`` sense beside
its own senses. Both fold to the dictionary's main headword like every derived
record. True diglossic pairs with their own senses (*ύδωρ*/*νερό*) are not
alternatives at all, so they cannot enter the table.
"""

from __future__ import annotations

import argparse
import json
import sys
from collections import defaultdict
from pathlib import Path

# The script runs directly from the Makefile/CLI without PYTHONPATH for its own
# directory, so resolve the sibling derivation module explicitly.
sys.path.insert(0, str(Path(__file__).resolve().parent))
from derive_greek_lemma_repair import (
    DEFAULT_INDEX,
    confined,
    follow_passive,
    gloss_target,
    is_diminutive_or_augmentative,
    is_form_of,
    passive_map,
    read_entries,
    repository_roots,
    tags_of,
)

from mouseion_nlp.greek_doublets import GREEK_DOUBLETS_ARTIFACT_VERSION
from mouseion_nlp.greek_tables import GREEK_LEMMA_REPAIR_UPOS

DEFAULT_OUTPUT = Path("internal/canonicalization/greek_doublets.json")
# The two reviewed pairs the index does not tag as a single alt-of row: μιλώ is
# only glossed "a more formal variant of μιλάω", and πάω carries its alt-of
# sense beside its own senses. The form table already repairs πάμε to πάω, so
# the doublet table completes that identity; both are ADR 0188 §3's examples.
REVIEWED_ADDITIONS = {
    "μιλώ": "μιλάω",
    "πάω": "πηγαίνω",
}


def is_single_word(value: str) -> bool:
    """Report whether a headword is one alphabetic word the analyzer can emit."""
    return bool(value) and all(character.isalpha() for character in value)


def candidate_targets(
    lemma: str,
    rows: list[tuple[str, list[dict]]],
    headwords: set[tuple[str, str]],
    passives: dict[str, str],
) -> set[str]:
    """Return the main headword a variant names, or nothing when it is unusable.

    The whole lemma must be an alternative: if any part of speech the dictionary
    gives it also carries an ordinary sense (*γεια* is "hi" as an interjection
    and only the noun reading is a spelling of *υγεία*), the word keeps its
    identity. Every alternative then must name the same single target of the
    same Universal POS, so the table can fold the lemma without its tag.
    """
    senses = [sense for _upos, row in rows for sense in row]
    if not senses or not all("alt-of" in tags_of(sense) for sense in senses):
        return set()
    if any(is_diminutive_or_augmentative(sense) for sense in senses):
        return set()
    targets: set[str] = set()
    for upos, row in rows:
        if upos not in GREEK_LEMMA_REPAIR_UPOS:
            return set()
        for sense in row:
            target = gloss_target(sense)
            if target is None:
                return set()
            followed = follow_passive(target, passives)
            if (
                followed == lemma
                or not is_single_word(followed)
                or (followed, upos) not in headwords
            ):
                return set()
            targets.add(followed)
    return targets


def headword_rows(entries: dict[str, list[tuple[str, list[dict]]]]) -> set[tuple[str, str]]:
    """Return the (lemma, UPOS) rows that have a sense of their own."""
    return {
        (lemma, upos)
        for lemma, rows in entries.items()
        for upos, senses in rows
        if any(not is_form_of(sense) for sense in senses)
    }


def resolve(target: str, doublets: dict[str, str]) -> str:
    """Follow a chain of alternatives to its final main headword (cycle safe)."""
    seen: set[str] = set()
    while target in doublets and target not in seen:
        seen.add(target)
        target = doublets[target]
    return target


def derive(
    entries: dict[str, list[tuple[str, list[dict]]]],
) -> dict[str, str]:
    """Return the variant -> main-headword table the artifact carries."""
    headwords = headword_rows(entries)
    passives = passive_map(entries)
    candidates: dict[str, set[str]] = defaultdict(set)
    for lemma, rows in entries.items():
        if " " in lemma or not is_single_word(lemma):
            continue
        candidates[lemma] = candidate_targets(lemma, rows, headwords, passives)
    doublets = {
        lemma: next(iter(targets)) for lemma, targets in candidates.items() if len(targets) == 1
    }
    doublets.update(REVIEWED_ADDITIONS)
    return {lemma: resolve(target, doublets) for lemma, target in doublets.items()}


def render(doublets: dict[str, str]) -> str:
    """Render the deterministic committed artifact."""
    document = {
        "version": GREEK_DOUBLETS_ARTIFACT_VERSION,
        "doublets": dict(sorted(doublets.items())),
    }
    return json.dumps(document, ensure_ascii=False, indent=1) + "\n"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--index", type=Path, default=DEFAULT_INDEX)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument(
        "--check",
        action="store_true",
        help="fail when the committed table differs from the regenerated bytes",
    )
    args = parser.parse_args()
    roots = repository_roots()
    index = confined(args.index, "--index", roots)
    output = confined(args.output, "--output", roots)
    rendered = render(derive(read_entries(index)))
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
    print(f"Wrote {len(json.loads(rendered)['doublets'])} Greek doublets to {args.output}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

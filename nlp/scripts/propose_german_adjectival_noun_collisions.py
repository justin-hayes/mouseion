#!/usr/bin/env python3
"""Propose German Adjectival-noun collisions from a Kaikki dump.

The output is input to a person's review, not to analysis: it writes one JSON
row per German noun entry that may be an Adjectival noun filed under a real
noun's lemma, and changes no producer table. Every row that later enters the
producer's reviewed table is a code change (ADR 0172).

Run it on the pinned Kaikki dump, for example:

    PYTHONPATH=nlp/src:gen/python .venv/bin/python \
      nlp/scripts/propose_german_adjectival_noun_collisions.py \
      --input ~/.cache/mouseion/raw-wiktextract-data.jsonl.gz \
      --output /tmp/german-adjectival-noun-proposal.json
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

# The sibling script is not a package, so its directory is on the path above.
import derive_dictionary_index

CASE_TAGS = ("nominative", "genitive", "dative", "accusative")
NUMBER_TAGS = ("singular", "plural")
PROPOSAL_VERSION = 1


def noun_gender(item: dict) -> str:
    """Return the noun's gender when its senses agree on one."""
    genders = {
        derive_dictionary_index.gender_for(item, sense)
        for sense in item.get("senses") or []
        if isinstance(sense, dict)
    }
    genders.discard("")
    return next(iter(genders)) if len(genders) == 1 else ""


def declension_forms(item: dict) -> list[dict]:
    """Every form in the entry's declension table that names a case and number."""
    forms: list[dict] = []
    seen: set[tuple[str, str, str]] = set()
    for form in item.get("forms") or []:
        if not isinstance(form, dict) or form.get("source") != "declension":
            continue
        text = form.get("form")
        if not isinstance(text, str) or not text.strip() or text.strip() == "-":
            continue
        tags = {tag.casefold() for tag in derive_dictionary_index.values(form.get("tags"))}
        cases = [tag for tag in CASE_TAGS if tag in tags]
        numbers = [tag for tag in NUMBER_TAGS if tag in tags]
        if len(cases) != 1 or len(numbers) != 1:
            continue
        key = (text.strip(), cases[0], numbers[0])
        if key not in seen:
            seen.add(key)
            forms.append({"form": key[0], "case": key[1], "number": key[2]})
    return forms


def unique_forms(forms: list[dict]) -> list[dict]:
    """Drop forms repeated when one lemma has more than one noun entry."""
    unique: list[dict] = []
    seen: set[tuple[str, str, str]] = set()
    for form in forms:
        key = (form["form"], form["case"], form["number"])
        if key not in seen:
            seen.add(key)
            unique.append(form)
    return unique


def is_german(item: dict) -> bool:
    return item.get("lang_code") == derive_dictionary_index.GERMAN_LANGUAGE


def normalized_word(item: dict) -> str:
    word = item.get("word")
    if not isinstance(word, str) or not word.strip():
        return ""
    return derive_dictionary_index.normalize(derive_dictionary_index.GERMAN_LANGUAGE, word)


def collect_lexicon(input_path: Path) -> tuple[set[str], dict[str, str]]:
    """Return the German adjective lemmas and each adjective's masculine Adjectival noun.

    A masculine -er Adjectival noun names the adjective with or without a
    final -e: *Reicher* names *reich*, *Weiser* names *weise*.
    """
    adjectives: set[str] = set()
    masculines: dict[str, str] = {}
    for item in derive_dictionary_index.parsed_items(input_path):
        if not is_german(item):
            continue
        lemma = normalized_word(item)
        if not lemma:
            continue
        if item.get("pos") == "adj":
            adjectives.add(lemma)
        elif item.get("pos") == "noun" and lemma.endswith("er"):
            if not derive_dictionary_index.german_adjectival_senses(item):
                continue
            stem = lemma[:-2]
            for adjective in (stem, stem + "e"):
                masculines.setdefault(adjective, lemma)
    return adjectives, masculines


def proposed_row(lemma: str, adjectival_lemma: str, group: dict) -> dict:
    genders = group["genders"] - {""}
    return {
        "lemma": lemma,
        "gender": next(iter(genders)) if len(genders) == 1 else "",
        "adjectival_lemma": adjectival_lemma,
        "forms": unique_forms(group["forms"]),
    }


def collect_candidates(
    input_path: Path, adjectives: set[str], masculines: dict[str, str]
) -> list[dict]:
    """One proposed row per colliding noun, grouped by lemma and Adjectival noun."""
    groups: dict[tuple[str, str], dict] = {}
    for item in derive_dictionary_index.parsed_items(input_path):
        if not is_german(item) or item.get("pos") != "noun":
            continue
        # An Adjectival noun is not a colliding ordinary noun.
        if derive_dictionary_index.german_adjectival_senses(item):
            continue
        lemma = normalized_word(item)
        # The noun's lemma must also be an adjective...
        if lemma not in adjectives:
            continue
        # ...that has a masculine -er Adjectival noun.
        masculine = masculines.get(lemma)
        if masculine is None:
            continue
        adjectival_lemma = masculine[:-1]
        # The weak form is the noun's own lemma (die Weise): the table cannot
        # tell the two apart by lemma.
        if adjectival_lemma == lemma:
            continue
        group = groups.setdefault((lemma, adjectival_lemma), {"genders": set(), "forms": []})
        group["genders"].add(noun_gender(item))
        group["forms"].extend(declension_forms(item))
    return [
        proposed_row(lemma, adjectival_lemma, group)
        for (lemma, adjectival_lemma), group in sorted(groups.items())
    ]


def propose(input_path: Path) -> dict:
    """Build the proposal document for one Kaikki dump."""
    adjectives, masculines = collect_lexicon(input_path)
    return {
        "version": PROPOSAL_VERSION,
        "source_sha256": derive_dictionary_index.file_sha256(input_path),
        "candidates": collect_candidates(input_path, adjectives, masculines),
    }


def write_proposal(output_path: Path, proposal: dict) -> None:
    output_path.write_text(
        json.dumps(proposal, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Propose German Adjectival-noun collisions from a Kaikki dump for review."
    )
    parser.add_argument(
        "--input", type=Path, required=True, help="raw Kaikki/Wiktextract JSONL(.gz)"
    )
    parser.add_argument("--output", type=Path, required=True, help="proposal JSON to write")
    args = parser.parse_args(argv)
    proposal = propose(args.input)
    write_proposal(args.output, proposal)
    print(f"{len(proposal['candidates'])} candidate(s) written to {args.output}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

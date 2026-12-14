#!/usr/bin/env python3
"""Derive the closed, reviewed list of opaque Greek mediopassive Full lemmas.

The producer ships the list beside the module because the NLP service has no
dictionary at analysis time. ADR 0188 §1 gives an opaque mediopassive its own
single-word Full lemma: the ``-ομαι`` headword has senses of its own, and its
active verb's senses differ. The list is keyed by the active lemma the analyzer
(or the dictionary-backed form table) leaves on the token; recovery rewrites the
canonical lemma only when the surface has mediopassive morphology.

The derived index is operator-built and never committed
(``make dictionary-index``); run this generator against it and commit the
artifact:

    PYTHONPATH=nlp/src:gen/python .venv/bin/python \\
        nlp/scripts/derive_greek_mediopassive_headwords.py

``--check`` reproduces the committed bytes and fails when they differ, like the
Study frequency tables and the lemma-repair artifact. The reviewed headwords are
the five seeds ADR 0188 §1 names; the generator derives each active from the
index and refuses to write a record whose headword has no own senses or whose
active has no differing senses. The compositional passives *μεταφράζομαι* and
*ντύνομαι* are never candidates (the form table follows them to their actives).
"""

from __future__ import annotations

import argparse
import importlib.util
import json
import sys
from pathlib import Path
from types import ModuleType

DESCRIPTION = (
    "Closing list of opaque Modern Greek mediopassive Full lemmas (ADR 0188 §1). "
    "Each record maps the active lemma the producer leaves on the token to the "
    "-ομαι headword that is the learner's vocabulary identity, with the "
    "dictionary evidence: the headword's own senses and the active's differing "
    "senses."
)
ARTIFACT_VERSION = "greek-mediopassive-headwords/1"
DEFAULT_INDEX = Path("dictionary/dictionary-index.sqlite")
DEFAULT_OUTPUT = Path("nlp/src/mouseion_nlp/greek_mediopassive_headwords.json")
# The reviewed subset of the index's 517 candidates: the five seeds ADR 0188
# §1 names. The sourcing pass adds nothing else: the rest are compositional
# passives, and λυπάμαι/φοβάμαι are owned by the doublet table (§3). χαίρω is
# the formal active the analyzer wrongly prefers over χαίρομαι's own identity.
REVIEWED_HEADWORDS = (
    "βρίσκομαι",
    "χάνομαι",
    "παντρεύομαι",
    "δυσκολεύομαι",
    "χαίρομαι",
)
# ADR 0188 §1 excludes these as compositional; the form table already follows
# them to their active verbs.
COMPOSITIONAL_HEADWORDS = frozenset({"μεταφράζομαι", "ντύνομαι"})
# A mediopassive headword's ending and the active endings an opaque pair can
# take. The candidate must be a VERB headword with its own senses.
MEDIOPASSIVE_ENDINGS = ("ομαι", "άμαι", "ιέμαι", "ούμαι")
ACTIVE_ENDINGS = ("ω", "εύω", "ώ", "άω", "αίνω", "ίζω")


def lemma_repair_generator() -> ModuleType:
    """Load the sibling lemma-repair generator for its index helpers."""
    path = Path(__file__).with_name("derive_greek_lemma_repair.py")
    spec = importlib.util.spec_from_file_location("derive_greek_lemma_repair", path)
    if spec is None or spec.loader is None:
        raise ImportError(f"cannot load {path}")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def is_form_or_alt_of(sense: dict) -> bool:
    """Report whether a sense only points at an inflected or alternative form."""
    tags = {str(tag).casefold() for tag in sense.get("Tags", [])}
    return "form-of" in tags or "alt-of" in tags


def own_glosses(entries: dict[str, list[tuple[str, list[dict]]]], lemma: str) -> list[str] | None:
    """Return a VERB headword's own-sense glosses, or None when it has none."""
    glosses: list[str] = []
    for upos, senses in entries.get(lemma, []):
        if upos != "VERB":
            continue
        glosses.extend(
            str(sense.get("Gloss", "")).strip()
            for sense in senses
            if not is_form_or_alt_of(sense) and str(sense.get("Gloss", "")).strip()
        )
    return glosses or None


def active_candidates(headword: str) -> list[str]:
    """Return the active lemmas a mediopassive headword's ending can derive."""
    for ending in MEDIOPASSIVE_ENDINGS:
        if headword.endswith(ending):
            stem = headword[: -len(ending)]
            return [stem + active for active in ACTIVE_ENDINGS]
    return []


def record(entries: dict[str, list[tuple[str, list[dict]]]], headword: str) -> dict[str, object]:
    """Return one reviewed headword's active and committed evidence."""
    if headword in COMPOSITIONAL_HEADWORDS:
        raise SystemExit(f"{headword} is compositional and cannot be a Full lemma")
    headword_glosses = own_glosses(entries, headword)
    if headword_glosses is None:
        raise SystemExit(f"{headword} has no VERB headword with senses of its own")
    actives = [
        active for active in active_candidates(headword) if own_glosses(entries, active) is not None
    ]
    if len(actives) != 1:
        raise SystemExit(
            f"{headword} derives {actives or 'no'} active headword(s); exactly one is required"
        )
    active = actives[0]
    active_glosses = own_glosses(entries, active)
    if active_glosses is None or set(active_glosses) == set(headword_glosses):
        raise SystemExit(f"{headword} and {active} do not carry differing senses")
    return {
        "active": active,
        "headword": headword,
        "headword_glosses": headword_glosses,
        "active_glosses": active_glosses,
    }


def derive(
    entries: dict[str, list[tuple[str, list[dict]]]],
) -> list[dict[str, object]]:
    """Return the reviewed records, sorted by active lemma."""
    records = [record(entries, headword) for headword in REVIEWED_HEADWORDS]
    return sorted(records, key=lambda row: str(row["active"]))


def render(records: list[dict[str, object]]) -> str:
    """Render the deterministic committed artifact."""
    document = {
        "version": ARTIFACT_VERSION,
        "description": DESCRIPTION,
        "source": "dictionary/dictionary-index.sqlite (Modern Greek entries)",
        "headwords": records,
    }
    return json.dumps(document, ensure_ascii=False, indent=2) + "\n"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--index", type=Path, default=DEFAULT_INDEX)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument(
        "--check",
        action="store_true",
        help="fail when the committed list differs from the regenerated bytes",
    )
    args = parser.parse_args(argv)
    helper = lemma_repair_generator()
    roots = helper.repository_roots()
    index = helper.confined(args.index, "--index", roots)
    output = helper.confined(args.output, "--output", roots)
    rendered = render(derive(helper.read_entries(index)))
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
    print(f"Wrote {args.output}: {len(json.loads(rendered)['headwords'])} headwords")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

#!/usr/bin/env python3
"""Derive the committed Modern Greek form-to-headword lemma repair table.

The table ships beside the producer because the NLP service has no dictionary at
analysis time. Each record maps one inflected form and its Universal POS to the
unique Dictionary headword of the same POS, as the index's ``form-of`` and
``alt-of`` senses describe it. The derived index is operator-built and never
committed (``make dictionary-index``); run this generator against it and commit
the artifact:

    PYTHONPATH=nlp/src:gen/python .venv/bin/python \\
        nlp/scripts/derive_greek_lemma_repair.py

`--check` reproduces the committed bytes and fails when they differ, like the
Study frequency tables. A form is kept only when:

- the analyzer can study it: it is a key of the committed Greek Study frequency
  table (``internal/domain/studyfrequency/el.txt``);
- its row has no ordinary sense (only ``form-of``/``alt-of`` senses), so a word
  with its own lexical meaning is never folded into another;
- the row's senses name exactly one target, and that target is a headword of
  the same Universal POS;
- the relation is not a diminutive or augmentative (*σπιτάκι*, *κοριτσάκι* keep
  their own headwords);
- the target is not a nominalised masculine plural (*φτωχοί*, "the poor"),
  whose identity ADR 0188 §7 gives to the adjective (*φτωχός*).

A target the dictionary lists only as "passive of X" is followed one hop to X,
so a compositional passive (*πλύθηκα*) counts as its active verb (*πλένω*).
`ADR 0188 §1` names *ντύνομαι* and *μεταφράζομαι* as compositional too, though
the dictionary gives them their own senses; the reviewed map below follows them
to their active headwords. Deponents (*κοιμάμαι*, *φοβάμαι*) keep their
*-ομαι* headword.

The artifact also carries the headword evidence the producer needs without a
dictionary: the (lemma, UPOS) rows that have an ordinary sense (the repair only
fires when the analyzer's lemma has none), and the lemmas that are lexical
headwords in exactly one POS (an invented lemma is replaced by the surface when
the surface is itself a headword).
"""

from __future__ import annotations

import argparse
import json
import re
import shutil
import sqlite3
import subprocess
import sys
from collections import defaultdict
from pathlib import Path

from mouseion_nlp.greek_tables import GREEK_LEMMA_REPAIR_UPOS, greek_lemma_repair_key

GREEK_LANGUAGE = "el"
DEFAULT_INDEX = Path("dictionary/dictionary-index.sqlite")
DEFAULT_FREQUENCY = Path("internal/domain/studyfrequency/el.txt")
DEFAULT_OUTPUT = Path("nlp/greek_lemma_repair.json")
DESCRIPTION = (
    "Dictionary-backed Modern Greek lemma repair. Each record maps one inflected "
    "form and its Universal POS to the unique Dictionary headword of the same POS, "
    "derived from the index's form-of and alt-of senses. Diminutive and augmentative "
    'relations are excluded and a "passive of X" headword is followed to X. The '
    "headwords and surface headwords let the producer apply the repair without a "
    "dictionary: a lemma with an ordinary sense is never rewritten."
)
# The first Greek word after "of"/"for" in a form-of or alt-of gloss. The
# analyzer's target is followed by its Latin transliteration in parentheses and
# sometimes a second, unrelated gloss.
HEADWORD = re.compile(r"\b(?:of|for)\s+([^\s(),:;]+)")
# Some index senses describe the relation in the gloss without the form-of tag
# (*active nonfinite form of μαθαίνω*). The derivation reads the same relation.
FORM_GLOSS = re.compile(
    r"\b(?:nonfinite\s+form|participle|infinitive|gerund)\s+of\b", re.IGNORECASE
)
DIMINUTIVE_TAGS = frozenset({"diminutive", "augmentative"})
# ADR 0188 §1 names these as compositional even though the index gives them
# their own senses. Following them to the active headword keeps *ντύθηκα* as
# *ντύνω* and *μεταφράστηκε* as *μεταφράζω*, as the policy requires.
REVIEWED_COMPOSITIONAL_PASSIVES = {
    "ντύνομαι": "ντύνω",
    "μεταφράζομαι": "μεταφράζω",
}


def tags_of(sense: dict) -> set[str]:
    """Return one sense's tags case-folded."""
    return {str(tag).casefold() for tag in sense.get("Tags", [])}


def is_form_of(sense: dict) -> bool:
    """Report whether a sense only points at an inflected form."""
    return "form-of" in tags_of(sense) or bool(FORM_GLOSS.search(str(sense.get("Gloss", ""))))


def is_form_or_alt_of(sense: dict) -> bool:
    """Report whether a sense only points at an inflected or alternative form."""
    return is_form_of(sense) or "alt-of" in tags_of(sense)


def is_participle(sense: dict) -> bool:
    """Report whether a sense is a lexicalised participle (ADR 0188 §4)."""
    return "participle" in tags_of(sense)


def is_diminutive_or_augmentative(sense: dict) -> bool:
    """Report whether a relation is a diminutive or augmentative."""
    gloss = str(sense.get("Gloss", "")).casefold()
    return (
        bool(tags_of(sense) & DIMINUTIVE_TAGS)
        or "diminutive of" in gloss
        or ("augmentative of" in gloss)
    )


def gloss_target(sense: dict) -> str | None:
    """Return the Greek headword a form-of or alt-of gloss names, if any."""
    match = HEADWORD.search(str(sense.get("Gloss", "")))
    return greek_lemma_repair_key(match.group(1)) if match else None


def repository_roots() -> tuple[Path, ...]:
    """Return the current checkout's root and the main checkout's root.

    The operator-built index lives in the main checkout, while the generator is
    often run from a worktree of the same repository. Git names both: the
    current root is ``--show-toplevel`` and the main checkout is the parent of
    the shared ``--git-common-dir``. Run from the main checkout, both are the
    same directory. Without git metadata the generator stops rather than fall
    back to a looser base.
    """
    git = shutil.which("git")
    if git is None:
        raise SystemExit("git is not on PATH; run the generator from a checkout of this repository")
    result = subprocess.run(  # noqa: S603 -- fixed argv, git resolved from PATH
        [git, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir"],
        capture_output=True,
        text=True,
        check=False,
    )
    lines = result.stdout.splitlines()
    if result.returncode != 0 or len(lines) != 2:
        raise SystemExit(
            "cannot find this repository's checkouts; run the generator from a checkout "
            f"of this repository: {result.stderr.strip()}"
        )
    current = Path(lines[0]).resolve()
    main = Path(lines[1]).resolve().parent
    return (current,) if main == current else (current, main)


def confined(path: Path, flag: str, roots: tuple[Path, ...]) -> Path:
    """Resolve a command-line path and require it inside a checkout of this repository.

    Every path (the index, the frequency table and the artifact) may resolve
    inside any of ``roots``: the current checkout or the main checkout that
    holds the operator-built index. A relative value resolves against the
    working directory. A value that resolves elsewhere, through ``..`` or a
    symlink, is rejected before any file is opened.
    """
    resolved = (Path.cwd() / path).resolve()
    if not any(resolved.is_relative_to(root) for root in roots):
        checkouts = ", ".join(str(root) for root in roots)
        raise SystemExit(
            f"{flag} {path} resolves outside this repository's checkouts ({checkouts})"
        )
    return resolved


def read_entries(index: Path) -> dict[str, list[tuple[str, list[dict]]]]:
    """Read the Modern Greek rows of the Dictionary index, grouped by lemma."""
    if not index.is_file():
        raise SystemExit(f"{index} is not a file; build the dictionary index first")
    # A percent-encoded file URI of the absolute path: a "?" or "#" in the path
    # cannot add SQLite URI parameters or drop the read-only mode.
    connection = sqlite3.connect(f"{index.resolve().as_uri()}?mode=ro", uri=True)
    try:
        try:
            rows = connection.execute(
                "select lemma, upos, senses_json from entries where language = ?",
                (GREEK_LANGUAGE,),
            ).fetchall()
        except sqlite3.OperationalError as error:
            raise SystemExit(f"{index} has no Modern Greek entries: {error}") from error
    finally:
        connection.close()
    entries: dict[str, list[tuple[str, list[dict]]]] = defaultdict(list)
    for lemma, upos, senses_json in rows:
        senses = json.loads(senses_json)
        if isinstance(senses, list):
            entries[lemma].append((upos, [sense for sense in senses if isinstance(sense, dict)]))
    return entries


def read_frequency(path: Path) -> set[str]:
    """Read the committed Greek Study frequency table's folded forms."""
    if not path.is_file():
        raise SystemExit(f"{path} is not a file")
    forms = set()
    with path.open(encoding="utf-8") as source:
        for line in source:
            form, separator, _zipf = line.partition("\t")
            if separator and form.strip():
                forms.add(greek_lemma_repair_key(form))
    if not forms:
        raise SystemExit(f"{path} is empty")
    return forms


def passive_map(entries: dict[str, list[tuple[str, list[dict]]]]) -> dict[str, str]:
    """Map a "passive of X" headword to X, including the reviewed exclusions."""
    mapping = dict(REVIEWED_COMPOSITIONAL_PASSIVES)
    for lemma, rows in entries.items():
        for _upos, senses in rows:
            if not senses or not all(
                is_form_of(sense) and "passive" in tags_of(sense) for sense in senses
            ):
                continue
            targets = {target for sense in senses if (target := gloss_target(sense))}
            if len(targets) == 1:
                mapping[lemma] = next(iter(targets))
    return mapping


def follow_passive(target: str, passives: dict[str, str]) -> str:
    """Follow one "passive of X" hop to its headword (cycle safe)."""
    seen = set()
    while target in passives and target not in seen:
        seen.add(target)
        target = passives[target]
    return target


def headword_evidence(
    entries: dict[str, list[tuple[str, list[dict]]]],
) -> tuple[set[tuple[str, str]], dict[str, str], set[str]]:
    """Return the ordinary-sense rows, surface headwords and participles.

    A row has an ordinary sense when at least one sense is neither ``form-of``
    nor ``alt-of``. An *alt-of* row is not a form-of entry, so it keeps the
    analyzer's lemma (the doublet table owns those). A surface headword is a
    lemma with an ordinary-sense row in exactly one non-empty POS. A multiword
    entry or a row with no Universal POS can never match an analyzer token, so
    it is left out of both sets.
    """
    headwords: set[tuple[str, str]] = set()
    lexical_pos: dict[str, set[str]] = defaultdict(set)
    for lemma, rows in entries.items():
        if " " in lemma:
            continue
        for upos, senses in rows:
            if upos not in GREEK_LEMMA_REPAIR_UPOS:
                continue
            if any(not is_form_of(sense) for sense in senses):
                headwords.add((lemma, upos))
            if any(not is_form_or_alt_of(sense) for sense in senses):
                lexical_pos[lemma].add(upos)
    participles = {
        lemma
        for lemma, rows in entries.items()
        for _upos, senses in rows
        if any(is_participle(sense) for sense in senses)
    }
    surface = {
        lemma: next(iter(pos))
        for lemma, pos in lexical_pos.items()
        if len(pos) == 1 and lemma not in participles
    }
    return headwords, surface, participles


def nominalised_plurals(entries: dict[str, list[tuple[str, list[dict]]]]) -> set[tuple[str, str]]:
    """Return the nominalised masculine-plural headwords (*φτωχοί*, "the poor").

    ADR 0188 §7 gives a nominalised adjective the adjective's identity. The
    index lists "the poor" as a NOUN headword *φτωχοί* whose own lemma is only
    the masculine plural of the adjective *φτωχός*, so its inflected NOUN rows
    (*φτωχούς*) would rewrite the adjective's reviewed identity whenever the
    analyzer tags the token NOUN. A NOUN headword whose lemma's adjective row
    is only masculine-plural form-of senses is therefore never a repair target;
    another POS of the same lemma (the pronoun *μερικοί*) is unaffected.
    """
    return {
        (lemma, "NOUN")
        for lemma, rows in entries.items()
        for upos, senses in rows
        if upos == "ADJ"
        and senses
        and all(is_form_of(sense) and {"masculine", "plural"} <= tags_of(sense) for sense in senses)
    }


def form_target(senses: list[dict], passives: dict[str, str]) -> tuple[str, bool] | None:
    """Return a row's unique headword and whether a passive hop reached it.

    A row qualifies only when every sense is a form-of/alt-of relation and no
    relation is a diminutive or augmentative.
    """
    if not senses or not all(is_form_or_alt_of(sense) for sense in senses):
        return None
    if any(is_diminutive_or_augmentative(sense) for sense in senses):
        return None
    targets = set()
    passive = False
    for sense in senses:
        target = gloss_target(sense)
        if target is None:
            continue
        followed = follow_passive(target, passives)
        passive = passive or followed != target
        targets.add(followed)
    if len(targets) != 1:
        return None
    return next(iter(targets)), passive


def form_mapping(  # noqa: PLR0913 - the row and the table filters are one decision
    lemma: str,
    upos: str,
    senses: list[dict],
    frequency: set[str],
    headwords: set[tuple[str, str]],
    passives: dict[str, str],
    participles: set[str],
) -> tuple[tuple[str, str], str] | None:
    """Return one row's (form, UPOS) key and headword, or None when it fails."""
    if upos not in GREEK_LEMMA_REPAIR_UPOS:
        return None
    result = form_target(senses, passives)
    if result is None:
        return None
    target, passive = result
    if (target, upos) not in headwords or target in participles:
        return None
    # A form the learner's text may contain: the probe sized the table by the
    # committed Study frequency table. A passive form is kept whatever its own
    # frequency, because ADR 0188 §1 gives every compositional passive its
    # active verb.
    if not passive and lemma not in frequency:
        return None
    return (lemma, upos), target


def derive_forms(
    entries: dict[str, list[tuple[str, list[dict]]]],
    frequency: set[str],
    headwords: set[tuple[str, str]],
    passives: dict[str, str],
    participles: set[str],
) -> dict[tuple[str, str], str]:
    """Return each qualifying (form, UPOS) row's dictionary headword.

    ``headwords`` are the rows a form may target; the caller leaves out the
    nominalised plurals (ADR 0188 §7) here while still publishing them as
    ordinary-sense rows.
    """
    forms: dict[tuple[str, str], str] = {}
    for lemma, rows in entries.items():
        for upos, senses in rows:
            mapping = form_mapping(lemma, upos, senses, frequency, headwords, passives, participles)
            if mapping is not None:
                forms[mapping[0]] = mapping[1]
    return forms


def derive(
    entries: dict[str, list[tuple[str, list[dict]]]],
    frequency: set[str],
) -> tuple[list[dict[str, str]], dict[str, list[str]], dict[str, list[str]]]:
    """Return the sorted forms, headwords and surface headwords of the table."""
    headwords, surface, participles = headword_evidence(entries)
    targets = headwords - nominalised_plurals(entries)
    forms = derive_forms(entries, frequency, targets, passive_map(entries), participles)
    form_records = [
        {"form": form, "upos": upos, "lemma": forms[(form, upos)]} for form, upos in sorted(forms)
    ]
    return form_records, group_by_upos(headwords), group_by_upos(surface)


def group_by_upos(rows: set[tuple[str, str]] | dict[str, str]) -> dict[str, list[str]]:
    """Group (lemma, upos) rows, or a lemma-to-upos map, by POS."""
    grouped: dict[str, list[str]] = defaultdict(list)
    if isinstance(rows, dict):
        for lemma, upos in rows.items():
            grouped[upos].append(lemma)
    else:
        for lemma, upos in rows:
            grouped[upos].append(lemma)
    return {upos: sorted(lemmas) for upos, lemmas in sorted(grouped.items())}


def render(
    forms: list[dict[str, str]],
    headwords: dict[str, list[str]],
    surface: dict[str, list[str]],
) -> str:
    """Render the deterministic committed artifact."""

    def records(name: str, rows: list[dict[str, str]]) -> list[str]:
        lines = [f'  "{name}": [']
        for ordinal, row in enumerate(rows):
            comma = "," if ordinal + 1 < len(rows) else ""
            lines.append(f"    {json.dumps(row, ensure_ascii=False)}{comma}")
        lines.append("  ]")
        return lines

    def grouped(name: str, rows: dict[str, list[str]], last: bool) -> list[str]:
        lines = [f'  "{name}": {{']
        entries = list(rows.items())
        for ordinal, (upos, lemmas) in enumerate(entries):
            comma = "," if ordinal + 1 < len(entries) else ""
            lines.append(f"    {json.dumps(upos)}: {json.dumps(lemmas, ensure_ascii=False)}{comma}")
        lines.append("  }" + ("" if last else ","))
        return lines

    lines = [
        "{",
        f'  "description": {json.dumps(DESCRIPTION, ensure_ascii=False)},',
        '  "version": 1,',
        *records("forms", forms),
        ",",
        *grouped("headwords", headwords, False),
        *grouped("surface_headwords", surface, True),
        "}",
    ]
    return "\n".join(lines) + "\n"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--index", type=Path, default=DEFAULT_INDEX)
    parser.add_argument("--frequency", type=Path, default=DEFAULT_FREQUENCY)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument(
        "--check",
        action="store_true",
        help="fail when the committed table differs from the regenerated bytes",
    )
    args = parser.parse_args()
    roots = repository_roots()
    index = confined(args.index, "--index", roots)
    frequency = confined(args.frequency, "--frequency", roots)
    output = confined(args.output, "--output", roots)
    forms, headwords, surface = derive(
        read_entries(index),
        read_frequency(frequency),
    )
    rendered = render(forms, headwords, surface)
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
    print(
        f"Wrote {args.output}: {len(forms)} forms, {len(headwords)} headword rows, "
        f"{len(surface)} surface headwords"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

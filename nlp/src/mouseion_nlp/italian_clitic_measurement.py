"""Run the Italian clitic-host precision measurement and write its report.

The measurement replays real Italian prose through the product ``Producer`` and
counts every token the clitic-host rule rewrites. Real books stay local: the
report records the source, its hash and aggregate counts, and commits only a
reviewed sample of spot-check rows.
"""

from __future__ import annotations

import hashlib
import sys
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .precision_evidence import assess_precision, precision_policy_lines
from .producer import (
    ITALIAN_IMPERATIVE_CLITICS,
    Producer,
    SourceDocument,
    italian_clitic_host_lemma,
)

SOURCE_TITLE = "Le avventure di Pinocchio: Storia di un burattino"
SOURCE_URL = "https://www.gutenberg.org/ebooks/52484"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_italian_clitic_recovery.py --input <local Italian prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# Rows a reviewer judged false positives, keyed by (sentence number, surface,
# raw lemma). Empty means the reviewed sample contained none; the count is part
# of the committed evidence, never recomputed at run time.
REVIEWED_FALSE_POSITIVES: frozenset[tuple[int, str, str]] = frozenset()


@dataclass(frozen=True)
class Recovery:
    """One token the clitic-host rule rewrites, with its sentence context."""

    sentence_number: int
    sentence: str
    surface: str
    raw_lemma: str
    canonical_lemma: str
    rule: str
    lemma_changed: bool


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from one normalized corpus."""

    sentence_count: int
    token_count: int
    recovery_count: int
    lemma_change_count: int
    closed_imperative_count: int
    clitic_suffix_count: int
    form_counts: tuple[tuple[str, int], ...]
    lemma_pairs: tuple[tuple[str, str, int], ...]
    spot_checks: tuple[Recovery, ...]
    reviewed_rows: int
    reviewed_false_positives: int
    listed_lemmas: tuple[str, ...] = ()
    reviewed_lemmas: tuple[str, ...] = ()


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    form_counts: Counter[str] = field(default_factory=Counter)
    lemma_pairs: Counter[tuple[str, str]] = field(default_factory=Counter)
    recoveries: list[Recovery] = field(default_factory=list)
    token_count: int = 0


def _rule(surface: str) -> str:
    folded = surface.strip().casefold().replace("\u2019", "'")
    return "closed-imperative" if folded in ITALIAN_IMPERATIVE_CLITICS else "clitic-suffix"


def measure(corpus: Any) -> Measurement:
    """Measure clitic-host recoveries in a normalized corpus artifact."""
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tokens = list(sentence.tokens)
        tally.token_count += len(tokens)
        for ordinal, token in enumerate(tokens):
            previous_upos = tokens[ordinal - 1].pos if ordinal else None
            recovered = italian_clitic_host_lemma(
                token.surface, token.raw_lemma, token.pos, previous_upos
            )
            if recovered is None:
                continue
            canonical = Producer._canonical_lemma("it", recovered)
            if canonical != token.canonical_lemma:
                continue
            raw_canonical = Producer._canonical_lemma("it", token.raw_lemma)
            row = Recovery(
                sentence_number=sentence_number,
                sentence=" ".join(sentence.text.split()),
                surface=token.surface,
                raw_lemma=token.raw_lemma,
                canonical_lemma=canonical,
                rule=_rule(token.surface),
                lemma_changed=canonical != raw_canonical,
            )
            tally.recoveries.append(row)
            tally.form_counts[token.surface.casefold()] += 1
            if row.lemma_changed:
                tally.lemma_pairs[(token.raw_lemma, canonical)] += 1

    spot_checks = _spot_checks(tally.recoveries)
    reviewed = sum(
        (row.sentence_number, row.surface, row.raw_lemma) in REVIEWED_FALSE_POSITIVES
        for row in spot_checks
    )
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        recovery_count=len(tally.recoveries),
        lemma_change_count=sum(row.lemma_changed for row in tally.recoveries),
        closed_imperative_count=sum(row.rule == "closed-imperative" for row in tally.recoveries),
        clitic_suffix_count=sum(row.rule == "clitic-suffix" for row in tally.recoveries),
        form_counts=tuple(sorted(tally.form_counts.items())),
        lemma_pairs=tuple(
            (raw_lemma, canonical, count)
            for (raw_lemma, canonical), count in sorted(tally.lemma_pairs.items())
        ),
        spot_checks=spot_checks,
        reviewed_rows=len(spot_checks),
        reviewed_false_positives=reviewed,
        listed_lemmas=tuple(sorted(set(ITALIAN_IMPERATIVE_CLITICS.values()))),
        reviewed_lemmas=tuple(sorted({row.canonical_lemma for row in spot_checks})),
    )


def _spot_checks(recoveries: list[Recovery]) -> tuple[Recovery, ...]:
    """Return a deterministic reviewed sample: one per form, then first rows.

    Every distinct surface gets its first occurrence, so a form used once is
    never hidden by a frequent form; the remaining rows fill the sample in
    document order. The sample is small enough to review by hand.
    """
    candidates = [row for row in recoveries if row.lemma_changed]
    selected: list[Recovery] = []
    seen: set[str] = set()
    for row in candidates:
        key = row.surface.casefold()
        if key in seen:
            continue
        selected.append(row)
        seen.add(key)
        if len(selected) >= SPOT_CHECK_LIMIT:
            return tuple(selected)
    chosen = {id(row) for row in selected}
    for row in candidates:
        if id(row) in chosen:
            continue
        selected.append(row)
        if len(selected) >= SPOT_CHECK_LIMIT:
            break
    return tuple(sorted(selected, key=lambda row: row.sentence_number))


@dataclass(frozen=True)
class ReportProvenance:
    """The source and tooling details rendered into a measurement report."""

    source_title: str
    source_url: str
    source_sha256: str
    stanza_version: str
    generator_command: str


def render_report(measurement: Measurement, provenance: ReportProvenance) -> str:
    """Render the committed Markdown evidence report."""
    sample = assess_precision(
        measurement.reviewed_rows,
        measurement.reviewed_false_positives,
        listed_lemmas=measurement.listed_lemmas,
        reviewed_lemmas=measurement.reviewed_lemmas,
    )
    lines = [
        "# Italian Clitic-Host Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain Italian novel. The producer's clitic-host rule rewrites a",
        "token only when the recovered host verb is in the committed Italian Study",
        "frequency table; the raw lemma and the source text stay untouched.",
        "",
        "## Provenance",
        "",
        f"- Source: [{provenance.source_title}]({provenance.source_url})",
        f"- Sample SHA-256: `{provenance.source_sha256}`",
        f"- Stanza version: `{provenance.stanza_version}`",
        f"- Regenerate: `{provenance.generator_command}`",
        "- The measured book is not committed; the file's SHA-256 above identifies",
        "  the local copy. An unavailable Stanza Italian model makes the generator",
        "  print `SKIP`, exit with status 3 and write no report; this committed",
        "  report is then left unchanged.",
        "",
        "## Counts",
        "",
        "| Measure | Count |",
        "| --- | ---: |",
        f"| Sentences | {measurement.sentence_count} |",
        f"| Tokens | {measurement.token_count} |",
        f"| Recovery events (rule fired and canonical lemma matches) | {measurement.recovery_count} |",
        f"| … of which the canonical lemma changed | {measurement.lemma_change_count} |",
        f"| Closed-imperative recoveries | {measurement.closed_imperative_count} |",
        f"| Clitic-suffix recoveries | {measurement.clitic_suffix_count} |",
        f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
        f"| Identity false positives in the reviewed rows | {measurement.reviewed_false_positives} |",
        f"| Precision on the reviewed rows | {sample.cell()} |",
        "",
        "A recovery event is a token the rule rewrites; a lemma change is a",
        "recovery that moves the canonical lemma away from the analyzer's raw",
        "lemma. The latter is the class reviewed here, because a same-lemma",
        "recovery only corrects UPOS. The sample is deterministic: one occurrence",
        "of every recovered surface, then rows in document order up to the cap,",
        "so every changed row is reviewed when fewer than the cap change.",
        *precision_policy_lines(listed_lemmas=True),
        "Precision counts a wrong identity (a word that is not the token's host",
        "verb), not a morphological misfire: an ending that is really an",
        "inflection but whose recovered infinitive is still the token's correct",
        "identity is not a false positive.",
        "",
        "## Recovered Forms",
        "",
        "| Surface | Recoveries |",
        "| --- | ---: |",
    ]
    lines.extend(f"| `{surface}` | {count} |" for surface, count in measurement.form_counts)
    lines.extend(
        [
            "",
            "## Changed Lemma Pairs",
            "",
            "| Raw lemma | Recovered lemma | Occurrences |",
            "| --- | --- | ---: |",
        ]
    )
    lines.extend(
        f"| `{raw_lemma}` | `{canonical}` | {count} |"
        for raw_lemma, canonical, count in measurement.lemma_pairs
    )
    lines.extend(
        [
            "",
            "## Reviewed Spot Checks",
            "",
            "Each row is one token with its complete sentence context. `rule` says",
            "whether the closed imperative table or the clitic suffix produced it.",
            "A reviewer checked these rows against the sentence; the false-positive",
            "count above is their aggregate.",
            "",
            "| Sentence | Surface | Raw -> recovered lemma | Rule | Full sentence context |",
            "| ---: | --- | --- | --- | --- |",
        ]
    )
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        lines.append(
            f"| {row.sentence_number} | `{row.surface}` | `{row.raw_lemma}` -> "
            f"`{row.canonical_lemma}` | {row.rule} | {context} |"
        )
    lines.append("")
    return "\n".join(lines)


def run(input_path: Path, output_path: Path) -> int:
    text = input_path.read_text(encoding="utf-8")
    producer = Producer()
    try:
        producer.warmup("it")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: Italian Stanza model unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    corpus = producer.analyze(
        text,
        "it",
        SourceDocument(
            id="italian-clitic-measurement",
            source_identifier=SOURCE_URL,
            title=SOURCE_TITLE,
        ),
    )
    report = render_report(
        measure(corpus),
        ReportProvenance(
            source_title=SOURCE_TITLE,
            source_url=SOURCE_URL,
            source_sha256=hashlib.sha256(text.encode("utf-8")).hexdigest(),
            stanza_version=producer.model_version("it"),
            generator_command=GENERATOR_COMMAND,
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

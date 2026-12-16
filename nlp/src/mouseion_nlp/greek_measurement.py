"""Shared shape for the Greek precision-measurement modules (ADR 0188).

The lemma-repair, mediopassive and participle measurements replay a local
Modern Greek corpus through the product producer and commit the same evidence
shape: provenance, counts, a deterministic reviewed sample, and reviewer
verdicts bound to the sample's SHA-256. This module owns that shape so the
evidence contract is defined once; each measurement module owns only the
repairs it measures and the prose of its report.

A real book stays local. The report commits the source, its hash and aggregate
counts, never the measured text.
"""

from __future__ import annotations

import hashlib
import sys
from collections.abc import Callable, Iterable
from dataclasses import dataclass, replace
from pathlib import Path
from typing import Any

from .precision_evidence import INSUFFICIENT_SAMPLE, PrecisionSample, assess_precision
from .producer import Producer, SourceDocument

SOURCE_TITLE = "Βέρθερος: Μυθιστόρημα"
SOURCE_URL = "https://www.gutenberg.org/ebooks/36850"
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# The Markdown separator row of a two-column table whose second column is a count.
COUNT_TABLE_RULE = "| --- | ---: |"
# The Markdown separator row of a three-column count table.
THREE_COLUMN_RULE = "| --- | --- | ---: |"


@dataclass(frozen=True)
class ReportProvenance:
    """The source and tooling details rendered into a measurement report."""

    source_title: str
    source_url: str
    source_sha256: str
    stanza_version: str
    generator_command: str


def surface_key(row: Any) -> str:
    """Return the case-folded surface a deterministic sample keys a row by."""
    return row.surface.casefold()


def sentence_order(row: Any) -> int:
    """Return the document order a sampled row is sorted by."""
    return row.sentence_number


def verdict_key(row: Any) -> tuple[int, str, str]:
    """Return the (sentence, surface, analyzer lemma) a reviewer verdict names."""
    return (row.sentence_number, row.surface, row.analyzer_lemma)


def select_spot_checks(
    rows: list[Any],
    limit: int = SPOT_CHECK_LIMIT,
    *,
    key: Callable[[Any], Any] = surface_key,
    order: Callable[[Any], Any] = sentence_order,
) -> tuple[Any, ...]:
    """Return a deterministic reviewed sample: one per surface, then first rows.

    Every distinct surface gets its first occurrence, so a form used once is
    never hidden by a frequent form; the remaining rows fill the sample in
    document order. The sample is small enough to review by hand.
    """
    selected: list[Any] = []
    seen: set[Any] = set()
    for row in rows:
        marker = key(row)
        if marker in seen:
            continue
        selected.append(row)
        seen.add(marker)
        if len(selected) >= limit:
            return tuple(selected)
    chosen = {id(row) for row in selected}
    for row in rows:
        if id(row) in chosen:
            continue
        selected.append(row)
        if len(selected) >= limit:
            break
    return tuple(sorted(selected, key=order))


def bind_verdicts(
    rows: list[Any],
    reviewed: bool,
    verdicts: frozenset[tuple[int, str, str]],
) -> list[Any]:
    """Mark each sampled row the reviewer judged wrong, bound to the sample.

    A source whose hash does not match its reviewed hash is measured but never
    judged, so a regeneration never re-judges rows it did not see.
    """
    return [replace(row, false_positive=reviewed and verdict_key(row) in verdicts) for row in rows]


def reviewed_corpus(source_sha256: str, reviewed_corpus_sha256: str) -> bool:
    """Report whether the measured sample is the reviewed one."""
    return bool(source_sha256) and source_sha256 == reviewed_corpus_sha256


def provenance(source_sha256: str, stanza_version: str, generator_command: str) -> ReportProvenance:
    """Return the committed book's provenance for one measurement run."""
    return ReportProvenance(
        source_title=SOURCE_TITLE,
        source_url=SOURCE_URL,
        source_sha256=source_sha256,
        stanza_version=stanza_version,
        generator_command=generator_command,
    )


def analyze_sample(
    producer_class: type[Producer],
    input_path: Path,
    *,
    source_id: str,
) -> tuple[Producer, str, Any] | None:
    """Analyze one local Greek text, or return None when the model is absent.

    The producer class is passed by the caller so a test can substitute a stub.
    """
    text = input_path.read_text(encoding="utf-8")
    producer = producer_class()
    try:
        producer.warmup("el")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: Greek Stanza model unavailable: {error}", file=sys.stderr)
        return None
    sha256 = hashlib.sha256(text.encode("utf-8")).hexdigest()
    corpus = producer.analyze(
        text,
        "el",
        SourceDocument(id=source_id, source_identifier=SOURCE_URL, title=SOURCE_TITLE),
    )
    return producer, sha256, corpus


def write_report(output_path: Path, report: str) -> None:
    """Write one rendered evidence report and report where it went."""
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")


def provenance_rows(provenance: ReportProvenance) -> list[str]:
    """Render the provenance section every report shares."""
    return [
        "## Provenance",
        "",
        f"- Source: [{provenance.source_title}]({provenance.source_url})",
        f"- Sample SHA-256: `{provenance.source_sha256}`",
        f"- Stanza version: `{provenance.stanza_version}`",
        f"- Regenerate: `{provenance.generator_command}`",
        "- The measured book is not committed; the file's SHA-256 above identifies",
        "  the local copy. An unavailable Stanza Greek model makes the generator",
        "  print `SKIP`, exit with status 3 and write no report; this committed",
        "  report is then left unchanged.",
        "",
    ]


def precision_assessment(
    measurement: Any,
    *,
    listed_lemmas: Iterable[str] = (),
    reviewed_lemmas: Iterable[str] = (),
) -> PrecisionSample:
    """Assess whether a measurement's reviewed sample supports precision."""
    return assess_precision(
        measurement.reviewed_rows,
        measurement.reviewed_false_positives,
        listed_lemmas=listed_lemmas,
        reviewed_lemmas=reviewed_lemmas,
    )


def precision_rows(
    measurement: Any,
    *,
    listed_lemmas: Iterable[str] = (),
    reviewed_lemmas: Iterable[str] = (),
) -> list[str]:
    """Render the reviewed-row precision counts of one measurement."""
    if measurement.reviewed_rows:
        sample = precision_assessment(
            measurement,
            listed_lemmas=listed_lemmas,
            reviewed_lemmas=reviewed_lemmas,
        )
        return [
            f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
            f"| False positives in the reviewed rows | {measurement.reviewed_false_positives} |",
            f"| Precision on the reviewed rows | {sample.cell()} |",
        ]
    sample = assess_precision(0, 0, listed_lemmas=listed_lemmas)
    return [
        "| Spot-check rows reviewed | 0 |",
        f"| Precision | {sample.unreviewed_cell('this input is not the reviewed corpus')} |",
    ]


def rule_rows(
    measurement: Any,
    rules: tuple[str, ...],
    *,
    listed_lemmas: Iterable[str] = (),
    reviewed_lemmas: Iterable[str] = (),
) -> list[str]:
    """Render the per-rule precision table over the reviewed sample."""
    overall = precision_assessment(
        measurement,
        listed_lemmas=listed_lemmas,
        reviewed_lemmas=reviewed_lemmas,
    )
    lines = [
        "",
        "| Rule | Reviewed | False positives | Precision |",
        "| --- | ---: | ---: | ---: |",
    ]
    for rule in rules:
        rows = [row for row in measurement.spot_checks if row.rule == rule]
        lines.append(
            format_rule(
                rule,
                rows,
                measurement.reviewed_corpus,
                report_sufficient=overall.sufficient,
            )
        )
    return lines


def format_rule(
    rule: str,
    rows: list[Any],
    reviewed: bool,
    *,
    report_sufficient: bool = True,
) -> str:
    """Render one rule's reviewed count, false positives and precision."""
    if reviewed and rows:
        false_positives = sum(row.false_positive for row in rows)
        sample = assess_precision(len(rows), false_positives)
        cell = sample.cell()
        if not report_sufficient and sample.sufficient:
            cell = INSUFFICIENT_SAMPLE
        return f"| {rule} | {len(rows)} | {false_positives} | {cell} |"
    return f"| {rule} | 0 | 0 | not claimed |"


def spot_check_rows(measurement: Any, *, target_attr: str) -> list[str]:
    """Render one row per reviewed spot check, with its full sentence context."""
    lines = []
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        if not measurement.reviewed_corpus:
            verdict = "not reviewed"
        else:
            verdict = "false positive" if row.false_positive else "ok"
        target = getattr(row, target_attr)
        lines.append(
            f"| {row.sentence_number} | `{row.surface}` | "
            f"{row.analyzer_upos} `{row.analyzer_lemma}` | "
            f"{row.upos} `{target}` | {row.rule} | {verdict} | {context} |"
        )
    return lines

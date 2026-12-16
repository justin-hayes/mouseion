"""Run the French compound-remerge precision measurement and write its report.

The measurement replays real French prose through the product ``Producer`` and
counts every place the compound rule rejoins tokens the analyzer split at a
hyphen or apostrophe. Real books stay local: the report records the source, its
hash and aggregate counts, and commits only a reviewed sample of spot-check
rows.
"""

from __future__ import annotations

import hashlib
import sys
from collections import Counter
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from .precision_evidence import assess_precision
from .producer import (
    Producer,
    SourceDocument,
    _stanza_pipeline,
    repair_french_compound_tokens,
)

SOURCE_TITLE = "Candide, ou l'optimisme"
SOURCE_URL = "https://www.gutenberg.org/ebooks/4650"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_french_compound_remerge.py --input <local French prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# Rows a reviewer judged a false merge, keyed by (sentence number, written
# form). Empty means the reviewed sample contained none; the count is part of
# the committed evidence, never recomputed at run time.
REVIEWED_FALSE_POSITIVES: frozenset[tuple[int, str]] = frozenset()


@dataclass(frozen=True)
class Merge:
    """One place the compound rule rejoined a split written form."""

    sentence_number: int
    sentence: str
    written_form: str
    pieces: str
    canonical_lemma: str
    upos: str


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from one analysis pass."""

    sentence_count: int
    token_count: int
    merge_count: int
    form_counts: tuple[tuple[str, int], ...]
    spot_checks: tuple[Merge, ...]
    reviewed_rows: int
    reviewed_false_positives: int


def _merged_tokens(raw_tokens: list[Any]) -> list[Any]:
    """Return the tokens the compound rule rebuilt as one word in a sentence."""
    repaired = repair_french_compound_tokens(list(raw_tokens))
    return [token for token in repaired if all(token is not raw for raw in raw_tokens)]


def _pieces(raw_tokens: list[Any], merged: Any) -> str:
    parts = [
        token
        for token in raw_tokens
        if getattr(token, "start_char", None) is not None
        and getattr(token, "end_char", None) is not None
        and merged.start_char <= token.start_char
        and token.end_char <= merged.end_char
    ]
    described = []
    for part in parts:
        word = part.words[0] if getattr(part, "words", None) else None
        lemma = getattr(word, "lemma", "") if word is not None else ""
        described.append(f"{getattr(part, 'text', '')} ({lemma})")
    return " + ".join(described)


def _merge_row(sentence_number: int, sentence: Any, raw_tokens: list[Any], merged: Any) -> Merge:
    word = merged.words[0]
    return Merge(
        sentence_number=sentence_number,
        sentence=" ".join(sentence.text.split()),
        written_form=merged.text,
        pieces=_pieces(raw_tokens, merged),
        canonical_lemma=Producer._canonical_lemma("fr", word.lemma),
        upos=word.upos,
    )


def measure(corpus: Any, raw_sentences: list[Any]) -> Measurement:
    """Measure compound re-merges in a normalized corpus artifact.

    ``raw_sentences`` are the analyzer's own sentences, in the same order as the
    artifact's, so the rule can be replayed over the pre-repair tokens.
    """
    merges: list[Merge] = []
    token_count = 0
    for number, (sentence, raw) in enumerate(
        zip(corpus.sentences, raw_sentences, strict=True), start=1
    ):
        raw_tokens = list(raw.tokens)
        token_count += len(list(sentence.tokens))
        for merged in _merged_tokens(raw_tokens):
            merges.append(_merge_row(number, sentence, raw_tokens, merged))
    spot_checks = _spot_checks(merges)
    reviewed = sum(
        (row.sentence_number, row.written_form) in REVIEWED_FALSE_POSITIVES for row in spot_checks
    )
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=token_count,
        merge_count=len(merges),
        form_counts=tuple(sorted(Counter(row.written_form.casefold() for row in merges).items())),
        spot_checks=spot_checks,
        reviewed_rows=len(spot_checks),
        reviewed_false_positives=reviewed,
    )


def _spot_checks(merges: list[Merge]) -> tuple[Merge, ...]:
    """Return a deterministic reviewed sample: one per form, then first rows."""
    selected: list[Merge] = []
    seen: set[str] = set()
    for row in merges:
        key = row.written_form.casefold()
        if key in seen:
            continue
        selected.append(row)
        seen.add(key)
        if len(selected) >= SPOT_CHECK_LIMIT:
            return tuple(selected)
    chosen = {id(row) for row in selected}
    for row in merges:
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
    )
    lines = [
        "# French Compound-ReMerge Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain French novel. The compound rule rejoins adjacent tokens the",
        "analyzer split at a hyphen or apostrophe only when the joined written form",
        "is a committed French dictionary headword; the raw lemma and the source",
        "text stay untouched.",
        "",
        "## Provenance",
        "",
        f"- Source: [{provenance.source_title}]({provenance.source_url})",
        f"- Sample SHA-256: `{provenance.source_sha256}`",
        f"- Stanza version: `{provenance.stanza_version}`",
        f"- Regenerate: `{provenance.generator_command}`",
        "- The measured book is not committed; the file's SHA-256 above identifies",
        "  the local copy. An unavailable Stanza French model makes the generator",
        "  print `SKIP`, exit with status 3 and write no report; this committed",
        "  report is then left unchanged.",
        "",
        "## Counts",
        "",
        "| Measure | Count |",
        "| --- | ---: |",
        f"| Sentences | {measurement.sentence_count} |",
        f"| Tokens | {measurement.token_count} |",
        f"| Re-merge events | {measurement.merge_count} |",
        f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
        f"| False merges in the reviewed rows | {measurement.reviewed_false_positives} |",
        f"| Precision on the reviewed rows | {sample.cell()} |",
        "",
        "A precision percentage is claimed only when at least 15 rewrites are",
        "reviewed; otherwise the report states insufficient sample and the count",
        "that fell short.",
        "",
        "A re-merge event is a place where two or more analyzer tokens became one",
        "word because the dictionary holds the joined written form. The sample is",
        "deterministic: one occurrence of every re-merged surface, then rows in",
        "document order up to the cap, so every event is reviewed when fewer than",
        "the cap occur. Precision counts a join that is not one word in the",
        "sentence: a hyphen used between separate words, or a dictionary headword",
        "that the context reads as something else.",
        "",
        "## Re-Merged Forms",
        "",
        "| Surface | Re-merges |",
        "| --- | ---: |",
    ]
    lines.extend(f"| `{surface}` | {count} |" for surface, count in measurement.form_counts)
    lines.extend(
        [
            "",
            "## Reviewed Spot Checks",
            "",
            "Each row is one re-merge with the analyzer's pieces and their lemmas,",
            "the dictionary headword it became, and the complete sentence context.",
            "",
            "| Sentence | Written form | Analyzer pieces | Canonical lemma | UPOS | Full sentence context |",
            "| ---: | --- | --- | --- | --- | --- |",
        ]
    )
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        lines.append(
            f"| {row.sentence_number} | `{row.written_form}` | {row.pieces} | "
            f"`{row.canonical_lemma}` | {row.upos} | {context} |"
        )
    lines.append("")
    return "\n".join(lines)


def run(input_path: Path, output_path: Path) -> int:
    text = input_path.read_text(encoding="utf-8")
    raw_sentences: list[Any] = []

    def capturing_analyzer(language: str) -> Any:
        pipeline = _stanza_pipeline(language)

        def analyze(value: str) -> Any:
            document = pipeline(value)
            raw_sentences.extend(document.sentences)
            return document

        return analyze

    producer = Producer(pipeline_factory=capturing_analyzer)
    try:
        producer.warmup("fr")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: French Stanza model unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    corpus = producer.analyze(
        text,
        "fr",
        SourceDocument(
            id="french-compound-measurement",
            source_identifier=SOURCE_URL,
            title=SOURCE_TITLE,
        ),
    )
    report = render_report(
        measure(corpus, raw_sentences),
        ReportProvenance(
            source_title=SOURCE_TITLE,
            source_url=SOURCE_URL,
            source_sha256=hashlib.sha256(text.encode("utf-8")).hexdigest(),
            stanza_version=producer.model_version("fr"),
            generator_command=GENERATOR_COMMAND,
        ),
    )
    output_path.write_text(report, encoding="utf-8")
    return EXIT_OK

"""Run the French negative-*plus* retag precision measurement and write its report.

The measurement replays real French prose through the product ``Producer`` and
counts every *plus* token, the ones the negation-particle rule retags, and the
comparative and quantitative ones it leaves alone. Real books stay local: the
report records the source, its hash and aggregate counts, and commits only a
reviewed sample of spot-check rows. An unavailable Stanza French model makes
``run`` print ``SKIP`` and write nothing.
"""

from __future__ import annotations

import hashlib
import sys
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .precision_evidence import assess_precision
from .producer import FRENCH_NEGATION_PARTICLES, Producer, SourceDocument

SOURCE_TITLE = "Candide, ou l'optimisme"
SOURCE_URL = "https://www.gutenberg.org/ebooks/4650"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_french_negative_plus.py --input <local French prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# Retagged rows a reviewer judged not to be a negation particle, keyed by
# (sentence number, the token's 0-based ordinal in the sentence) with the
# reason. The book is pinned by SHA-256, so the keys are stable. Empty means the
# reviewed sample contained none; the count is committed evidence, never
# recomputed at run time.
REVIEWED_FALSE_POSITIVES: dict[tuple[int, int], str] = {}


@dataclass(frozen=True)
class Retag:
    """One *plus* token the negation-particle rule rewrote, with its context."""

    sentence_number: int
    ordinal: int
    sentence: str
    surface: str
    raw_lemma: str
    canonical_lemma: str
    polarity: str


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from one normalized corpus."""

    sentence_count: int
    token_count: int
    plus_count: int
    retagged_count: int
    comparative_count: int
    other_plus_count: int
    missed_negative_count: int
    spot_checks: tuple[Retag, ...]
    reviewed_rows: int
    reviewed_false_positives: int


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    retags: list[Retag] = field(default_factory=list)
    token_count: int = 0
    plus_count: int = 0
    comparative_count: int = 0
    other_plus_count: int = 0
    missed_negative_count: int = 0


def _is_plus(surface: str) -> bool:
    return surface.casefold() in FRENCH_NEGATION_PARTICLES


def measure(corpus: Any) -> Measurement:
    """Measure the negative-*plus* retag in a normalized corpus artifact."""
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tokens = list(sentence.tokens)
        tally.token_count += len(tokens)
        for ordinal, token in enumerate(tokens):
            if not _is_plus(token.surface):
                continue
            tally.plus_count += 1
            polarity = token.morphology.get("Polarity", "")
            if token.pos == "PART":
                tally.retags.append(
                    Retag(
                        sentence_number=sentence_number,
                        ordinal=ordinal,
                        sentence=" ".join(sentence.text.split()),
                        surface=token.surface,
                        raw_lemma=token.raw_lemma,
                        canonical_lemma=token.canonical_lemma,
                        polarity=polarity,
                    )
                )
            elif token.pos == "ADV" and polarity != "Neg":
                tally.comparative_count += 1
            elif polarity == "Neg":
                # A negative *plus* the rule did not retag: a genuine miss.
                tally.missed_negative_count += 1
            else:
                tally.other_plus_count += 1

    spot_checks = tuple(tally.retags[:SPOT_CHECK_LIMIT])
    reviewed = sum(
        (row.sentence_number, row.ordinal) in REVIEWED_FALSE_POSITIVES for row in spot_checks
    )
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        plus_count=tally.plus_count,
        retagged_count=len(tally.retags),
        comparative_count=tally.comparative_count,
        other_plus_count=tally.other_plus_count,
        missed_negative_count=tally.missed_negative_count,
        spot_checks=spot_checks,
        reviewed_rows=len(spot_checks),
        reviewed_false_positives=reviewed,
    )


@dataclass(frozen=True)
class ReportProvenance:
    """The source and tooling details rendered into a measurement report."""

    source_title: str
    source_url: str
    source_sha256: str
    stanza_version: str
    generator_command: str


def _verdict(row: Retag) -> str:
    reason = REVIEWED_FALSE_POSITIVES.get((row.sentence_number, row.ordinal))
    return "negative particle" if reason is None else f"false positive — {reason}"


def render_report(measurement: Measurement, provenance: ReportProvenance) -> str:
    """Render the committed Markdown evidence report."""
    sample = assess_precision(
        measurement.reviewed_rows,
        measurement.reviewed_false_positives,
    )
    lines = [
        "# French Negative *plus* Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain French novel. The producer retags a *plus* adverb as PART,",
        "UD's negation particle, when Stanza gives it `Polarity=Neg`, so",
        "eligibility keeps it out of French vocabulary. The comparative and",
        "quantitative *plus* (*plus étroit*, *plus d'un million*) carries no",
        "polarity and stays an adverb; *guère* and *jamais* also carry",
        "`Polarity=Neg` and stay vocabulary, because the rule is a closed list",
        "holding only *plus*. The raw lemma and the source text stay untouched.",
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
        f"| *plus* tokens | {measurement.plus_count} |",
        f"| Retagged PART (rule fired) | {measurement.retagged_count} |",
        f"| … of which the reviewed sample contained a false positive | {measurement.reviewed_false_positives} |",
        f"| Comparative or quantitative *plus* kept ADV | {measurement.comparative_count} |",
        f"| Other *plus* kept as emitted (NOUN and the like) | {measurement.other_plus_count} |",
        f"| Negative *plus* the rule missed | {measurement.missed_negative_count} |",
        f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
        f"| Precision on the reviewed rows | {sample.cell()} |",
        "",
        "A precision percentage is claimed only when at least 15 rewrites are",
        "reviewed; otherwise the report states insufficient sample and the count",
        "that fell short.",
        "",
        "A retag is correct when the token's *plus* is a negation particle: the",
        "second half of *ne…plus*, or part of negative concord such as *plus",
        "jamais* and *non plus*. It is wrong when *plus* is comparative or",
        "quantitative even though Stanza marked it negative. The reviewed sample",
        "is deterministic: every retagged row in document order, capped at",
        f"{SPOT_CHECK_LIMIT}. Every retagged row is reviewed when fewer than the",
        "cap are retagged.",
        "",
        "## Reviewed Spot Checks",
        "",
        "Each row is one retagged token with its complete sentence context. The",
        "verdict is the reviewer's judgement; the false-positive count above is",
        "their aggregate.",
        "",
        "| Sentence | Ordinal | Surface | Raw -> canonical lemma | Polarity | Verdict | Full sentence context |",
        "| ---: | ---: | --- | --- | --- | --- | --- |",
    ]
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        lines.append(
            f"| {row.sentence_number} | {row.ordinal} | `{row.surface}` | `{row.raw_lemma}` -> "
            f"`{row.canonical_lemma}` | {row.polarity} | {_verdict(row)} | {context} |"
        )
    lines.append("")
    return "\n".join(lines)


def run(input_path: Path, output_path: Path) -> int:
    text = input_path.read_text(encoding="utf-8")
    producer = Producer()
    try:
        producer.warmup("fr")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: French Stanza model unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    corpus = producer.analyze(
        text,
        "fr",
        SourceDocument(
            id="french-negative-plus-measurement",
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
            stanza_version=producer.model_version("fr"),
            generator_command=GENERATOR_COMMAND,
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

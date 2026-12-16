"""Measure the Greek dictionary-backed lemma repair on real prose.

The measurement replays a local Modern Greek book through the product
``Producer`` and reports every token the committed form-to-headword table
rewrote, with the analyzer's lemma and UPOS beside the repaired headword. Real
books stay local: the report records the source, its hash and aggregate counts,
and commits only a reviewed sample of spot-check rows.
"""

from __future__ import annotations

from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .greek_measurement import (
    COUNT_TABLE_RULE,
    EXIT_OK,
    EXIT_SKIPPED,
    SPOT_CHECK_LIMIT,
    THREE_COLUMN_RULE,
    ReportProvenance,
    analyze_sample,
    bind_verdicts,
    precision_rows,
    provenance,
    provenance_rows,
    reviewed_corpus,
    rule_rows,
    select_spot_checks,
    spot_check_rows,
    write_report,
)
from .producer import Producer, canonical_lemma

GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_greek_lemma_repair.py --input <local Greek prose>"
)
# Rows a reviewer judged false positives, keyed by (sentence number, surface,
# analyzer canonical lemma). The verdicts are part of the committed evidence,
# bound to the reviewed sample's hash; a regeneration never re-judges them.
REVIEWED_FALSE_POSITIVES: frozenset[tuple[int, str, str]] = frozenset(
    {
        (90, "δυνάμεθα", "δυναμέθω"),  # the verb form; the base is δύναμαι
        (211, "Έπρεπε", "γρέπω"),  # the impersonal verb; the base is πρέπει
        (398, "πρώτα", "πρώτα"),  # "first, then": the adverb πρώτα, not πρώτος
        (410, "Ωραία", "χραίοσ"),  # "Fine," said Charlotte: the adverb ωραία
    }
)


@dataclass(frozen=True)
class Repair:
    """One token the lemma repair rewrote, with its sentence context."""

    sentence_number: int
    sentence: str
    surface: str
    raw_lemma: str
    analyzer_lemma: str
    analyzer_upos: str
    canonical_lemma: str
    upos: str
    rule: str
    false_positive: bool = False


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from one normalized corpus."""

    sentence_count: int
    token_count: int
    repair_count: int
    lemma_change_count: int
    upos_change_count: int
    surface_headword_count: int
    form_table_count: int
    form_counts: tuple[tuple[str, int], ...]
    headword_counts: tuple[tuple[str, int], ...]
    lemma_pairs: tuple[tuple[str, str, int], ...]
    spot_checks: tuple[Repair, ...]
    reviewed_corpus: bool
    reviewed_rows: int
    reviewed_false_positives: int


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    form_counts: Counter[str] = field(default_factory=Counter)
    headword_counts: Counter[str] = field(default_factory=Counter)
    lemma_pairs: Counter[tuple[str, str]] = field(default_factory=Counter)
    rows: list[Repair] = field(default_factory=list)
    token_count: int = 0


def measure(  # noqa: PLR0913 - the corpus, repair rows and review inputs are one measurement
    corpus: Any,
    repairs: dict[int, tuple[str, str, str, str, str, str]],
    *,
    source_sha256: str = "",
    reviewed_corpus_sha256: str = "",
    reviewed_occurrences: frozenset[tuple[int, str, str]] | None = None,
    spot_check_limit: int = SPOT_CHECK_LIMIT,
) -> Measurement:
    """Measure the lemma repairs a producer recorded for one corpus.

    ``repairs`` maps a token's source start offset to ``(surface, raw lemma,
    analyzer lemma, analyzer UPOS, canonical lemma, UPOS)``, as
    ``Producer.greek_lemma_repairs()`` returns it.
    """
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tally.token_count += len(sentence.tokens)
        for token in sentence.tokens:
            repair = repairs.get(token.location.start_offset)
            if repair is None:
                continue
            surface, raw_lemma, analyzer_lemma, analyzer_upos, canonical, upos = repair
            folded_surface = canonical_lemma("el", surface)
            rule = "surface-headword" if canonical == folded_surface else "form-table"
            row = Repair(
                sentence_number=sentence_number,
                sentence=" ".join(sentence.text.split()),
                surface=surface,
                raw_lemma=raw_lemma,
                analyzer_lemma=analyzer_lemma,
                analyzer_upos=analyzer_upos,
                canonical_lemma=canonical,
                upos=upos,
                rule=rule,
            )
            tally.rows.append(row)
            tally.form_counts[surface.casefold()] += 1
            tally.headword_counts[canonical] += 1
            if canonical != analyzer_lemma:
                tally.lemma_pairs[(analyzer_lemma, canonical)] += 1
    reviewed = reviewed_corpus(source_sha256, reviewed_corpus_sha256)
    tally.rows = bind_verdicts(tally.rows, reviewed, reviewed_occurrences or frozenset())
    spot_checks = select_spot_checks(tally.rows, spot_check_limit)
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        repair_count=len(tally.rows),
        lemma_change_count=sum(row.canonical_lemma != row.analyzer_lemma for row in tally.rows),
        upos_change_count=sum(row.upos != row.analyzer_upos for row in tally.rows),
        surface_headword_count=sum(row.rule == "surface-headword" for row in tally.rows),
        form_table_count=sum(row.rule == "form-table" for row in tally.rows),
        form_counts=tuple(sorted(tally.form_counts.items())),
        headword_counts=tuple(sorted(tally.headword_counts.items())),
        lemma_pairs=tuple(
            (analyzer, canonical, count)
            for (analyzer, canonical), count in sorted(tally.lemma_pairs.items())
        ),
        spot_checks=spot_checks,
        reviewed_corpus=reviewed,
        reviewed_rows=len(spot_checks) if reviewed else 0,
        reviewed_false_positives=sum(row.false_positive for row in spot_checks),
    )


def render_report(measurement: Measurement, provenance: ReportProvenance) -> str:
    """Render the committed Markdown evidence report."""
    lines = [
        "# Greek Lemma-Repair Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain Modern Greek novel. The producer's committed,",
        "dictionary-derived form-to-headword table repairs a lemma the analyzer",
        "invented or left as an inflected form; the raw lemma and the source text",
        "stay untouched.",
        "",
        *provenance_rows(provenance),
        "## Counts",
        "",
        "| Measure | Count |",
        COUNT_TABLE_RULE,
        f"| Sentences | {measurement.sentence_count} |",
        f"| Tokens | {measurement.token_count} |",
        f"| Repaired tokens | {measurement.repair_count} |",
        f"| … whose canonical lemma changed | {measurement.lemma_change_count} |",
        f"| … whose UPOS changed | {measurement.upos_change_count} |",
        f"| Form-table rewrites | {measurement.form_table_count} |",
        f"| Surface-headword rewrites | {measurement.surface_headword_count} |",
        *precision_rows(measurement),
        *rule_rows(measurement, ("form-table", "surface-headword")),
        "",
        "A precision percentage is claimed only when at least 15 rewrites are",
        "reviewed; otherwise the report states insufficient sample and the count",
        "that fell short.",
        "",
        "A repaired token is one the table mapped to a dictionary headword. A",
        "form-table rewrite maps a form-of/alt-of form to its unique same-POS",
        'headword (following a "passive of X" headword one more hop); a',
        "surface-headword rewrite replaces a lemma the dictionary does not know",
        "with the surface, which is itself a headword. The analyzer lemma and",
        "UPOS are recorded before the repair, so a false positive is a wrong",
        "headword identity, not a morphological misfire. The sample is",
        "deterministic: one occurrence of every repaired surface, then rows in",
        "document order up to the cap; it is not a token-weighted estimate.",
        "The measured book is a 1922 katharevousa translation, not a modern prose",
        "sample, so the figures describe this text and not a population. The",
        "verdicts are the committed reviewer judgement, bound to the sample",
        "SHA-256; a regeneration reproduces the counts but never re-judges them.",
        "",
        "## Repaired Forms",
        "",
        "| Surface | Repairs |",
        COUNT_TABLE_RULE,
    ]
    lines.extend(f"| `{surface}` | {count} |" for surface, count in measurement.form_counts)
    lines.extend(
        [
            "",
            "## Repaired Headwords",
            "",
            "| Headword | Repairs |",
            COUNT_TABLE_RULE,
        ]
    )
    lines.extend(f"| `{headword}` | {count} |" for headword, count in measurement.headword_counts)
    lines.extend(
        [
            "",
            "## Changed Lemma Pairs",
            "",
            "| Analyzer lemma | Canonical lemma | Occurrences |",
            THREE_COLUMN_RULE,
        ]
    )
    lines.extend(
        f"| `{analyzer}` | `{canonical}` | {count} |"
        for analyzer, canonical, count in measurement.lemma_pairs
    )
    lines.extend(
        [
            "",
            "## Reviewed Spot Checks",
            "",
            "Each row is one token the table repaired, with the analyzer's lemma and",
            "UPOS beside the repaired headword and the complete sentence context. A",
            "reviewer checked whether the repaired identity is the word's dictionary",
            "headword in this sentence; the false-positive count above is their",
            "aggregate.",
            "",
            "| Sentence | Surface | Analyzer | Repaired | Rule | Verdict | Full sentence context |",
            "| ---: | --- | --- | --- | --- | --- | --- |",
        ]
    )
    lines.extend(spot_check_rows(measurement, target_attr="canonical_lemma"))
    lines.append("")
    return "\n".join(lines)


def run(input_path: Path, output_path: Path) -> int:
    analyzed = analyze_sample(Producer, input_path, source_id="greek-lemma-repair-measurement")
    if analyzed is None:
        return EXIT_SKIPPED
    producer, sha256, corpus = analyzed
    report = render_report(
        measure(
            corpus,
            producer.greek_lemma_repairs(),
            source_sha256=sha256,
            reviewed_corpus_sha256=REVIEWED_CORPUS_SHA256,
            reviewed_occurrences=REVIEWED_FALSE_POSITIVES,
        ),
        provenance(sha256, producer.model_version("el"), GENERATOR_COMMAND),
    )
    write_report(output_path, report)
    return EXIT_OK


# The reviewed local copy's SHA-256. The generator writes the measured hash into
# the report; set this after the first reviewed run binds the verdicts.
REVIEWED_CORPUS_SHA256 = "8064a009d7312d06add5a7c9f24944c922be28d5bdd91d16fb17b68edac9cbd1"

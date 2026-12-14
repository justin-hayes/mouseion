"""Measure the Greek opaque-mediopassive Full-lemma recovery on real prose.

The measurement replays a local Modern Greek book through the product
``Producer`` and reports every token the closed, reviewed list rewrote to its
``-ομαι`` Full lemma, with the analyzer's lemma and UPOS beside it. Real books
stay local: the report records the source, its hash and aggregate counts, and
commits only a reviewed sample of spot-check rows (ADR 0188 §1).
"""

from __future__ import annotations

import hashlib
import sys
from collections import Counter
from dataclasses import dataclass, field, replace
from pathlib import Path
from typing import Any

from .producer import Producer, SourceDocument

SOURCE_TITLE = "Βέρθερος: Μυθιστόρημα"
SOURCE_URL = "https://www.gutenberg.org/ebooks/36850"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_greek_mediopassive_recovery.py --input <local Greek prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# The reviewed local copy's SHA-256. The generator writes the measured hash into
# the report; the verdicts below are bound to this value.
REVIEWED_CORPUS_SHA256 = "8b6f28d9345d2ee6fe53eeceb6dc0fa3195b2086644051c87abcec3f6997a24e"
VOICE_PASSIVE = "voice-passive"
MEDIOPASSIVE_ENDING = "mediopassive-ending"
RULES = (VOICE_PASSIVE, MEDIOPASSIVE_ENDING)
# The Markdown separator row of a two-column table whose second column is a count.
COUNT_TABLE_RULE = "| --- | ---: |"
# Rows a reviewer judged false positives, keyed by (sentence number, surface,
# analyzer canonical lemma). The verdicts are part of the committed evidence,
# bound to the reviewed sample's hash; a regeneration never re-judges them.
REVIEWED_FALSE_POSITIVES: frozenset[tuple[int, str, str]] = frozenset(
    {
        # The participle of βρέχω ("wet"); the analyzer's lemma βρίσκω is wrong,
        # so the listed active's surface morphology is not a mediopassive at all.
        (1478, "βρεγμένος", "βρίσκω"),
    }
)


@dataclass(frozen=True)
class Recovery:
    """One token the mediopassive recovery rewrote, with its sentence context."""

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
    recovery_count: int
    lemma_change_count: int
    voice_passive_count: int
    mediopassive_ending_count: int
    headword_counts: tuple[tuple[str, int], ...]
    lemma_pairs: tuple[tuple[str, str, int], ...]
    spot_checks: tuple[Recovery, ...]
    reviewed_corpus: bool
    reviewed_rows: int
    reviewed_false_positives: int


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    headword_counts: Counter[str] = field(default_factory=Counter)
    lemma_pairs: Counter[tuple[str, str]] = field(default_factory=Counter)
    rows: list[Recovery] = field(default_factory=list)
    token_count: int = 0


def measure(  # noqa: PLR0913 - the corpus, recovery rows and review inputs are one measurement
    corpus: Any,
    recoveries: dict[int, tuple[str, str, str, str, str, str, str]],
    *,
    source_sha256: str = "",
    reviewed_corpus_sha256: str = "",
    reviewed_occurrences: frozenset[tuple[int, str, str]] | None = None,
    spot_check_limit: int = SPOT_CHECK_LIMIT,
) -> Measurement:
    """Measure the mediopassive recoveries a producer recorded for one corpus.

    ``recoveries`` maps a token's source start offset to ``(surface, raw lemma,
    analyzer lemma, analyzer UPOS, Full lemma, UPOS, rule)``, as
    ``Producer.greek_mediopassive_repairs()`` returns it.
    """
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tally.token_count += len(sentence.tokens)
        for token in sentence.tokens:
            recovery = recoveries.get(token.location.start_offset)
            if recovery is None:
                continue
            surface, raw_lemma, analyzer_lemma, analyzer_upos, canonical, upos, rule = recovery
            row = Recovery(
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
            tally.headword_counts[canonical] += 1
            if canonical != analyzer_lemma:
                tally.lemma_pairs[(analyzer_lemma, canonical)] += 1
    reviewed = bool(source_sha256) and source_sha256 == reviewed_corpus_sha256
    verdicts = reviewed_occurrences or frozenset()
    tally.rows = [
        replace(row, false_positive=_false_positive(row, reviewed, verdicts)) for row in tally.rows
    ]
    spot_checks = _spot_checks(tally.rows, spot_check_limit)
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        recovery_count=len(tally.rows),
        lemma_change_count=sum(row.canonical_lemma != row.analyzer_lemma for row in tally.rows),
        voice_passive_count=sum(row.rule == VOICE_PASSIVE for row in tally.rows),
        mediopassive_ending_count=sum(row.rule == MEDIOPASSIVE_ENDING for row in tally.rows),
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


def _false_positive(
    row: Recovery, reviewed: bool, verdicts: frozenset[tuple[int, str, str]]
) -> bool:
    """Report whether the reviewer judged one sampled row wrong."""
    return reviewed and (row.sentence_number, row.surface, row.analyzer_lemma) in verdicts


def _spot_checks(rows: list[Recovery], limit: int) -> tuple[Recovery, ...]:
    """Return a deterministic reviewed sample: one per surface, then first rows.

    Every distinct surface gets its first occurrence, so a form used once is
    never hidden by a frequent form; the remaining rows fill the sample in
    document order. The sample is small enough to review by hand.
    """
    selected: list[Recovery] = []
    seen: set[str] = set()
    for row in rows:
        key = row.surface.casefold()
        if key in seen:
            continue
        selected.append(row)
        seen.add(key)
        if len(selected) >= limit:
            return tuple(selected)
    chosen = {id(row) for row in selected}
    for row in rows:
        if id(row) in chosen:
            continue
        selected.append(row)
        if len(selected) >= limit:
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
    lines = [
        "# Greek Mediopassive Full-Lemma Recovery Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain Modern Greek novel. The producer's closed, reviewed list",
        "recovers an opaque mediopassive as its own *-ομαι* Full lemma when the",
        "surface has mediopassive morphology; the raw lemma and the source text",
        "stay untouched (ADR 0188 §1).",
        "",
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
        "## Counts",
        "",
        "| Measure | Count |",
        COUNT_TABLE_RULE,
        f"| Sentences | {measurement.sentence_count} |",
        f"| Tokens | {measurement.token_count} |",
        f"| Recovered mediopassives | {measurement.recovery_count} |",
        f"| … whose Full lemma differs from the analyzer lemma | {measurement.lemma_change_count} |",
    ]
    if measurement.reviewed_rows:
        precision = (
            100
            * (measurement.reviewed_rows - measurement.reviewed_false_positives)
            / measurement.reviewed_rows
        )
        lines.extend(
            [
                f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
                f"| False positives in the reviewed rows | {measurement.reviewed_false_positives} |",
                f"| Precision on the reviewed rows | {precision:.1f}% |",
            ]
        )
    else:
        lines.extend(
            [
                "| Spot-check rows reviewed | 0 |",
                "| Precision | not claimed (this input is not the reviewed corpus) |",
            ]
        )
    lines.extend(
        [
            "",
            "| Rule | Reviewed | False positives | Precision |",
            "| --- | ---: | ---: | ---: |",
        ]
    )
    for rule in RULES:
        rows = [row for row in measurement.spot_checks if row.rule == rule]
        if measurement.reviewed_corpus and rows:
            false_positives = sum(row.false_positive for row in rows)
            rule_precision = 100 * (len(rows) - false_positives) / len(rows)
            lines.append(f"| {rule} | {len(rows)} | {false_positives} | {rule_precision:.1f}% |")
        else:
            lines.append(f"| {rule} | 0 | 0 | not claimed |")
    lines.extend(
        [
            "",
            "A recovered token is one whose listed active lemma and mediopassive",
            "surface morphology met the closed list: `Voice=Pass` or a written",
            "mediopassive ending (a second-person singular *-εσαι* form is tagged",
            "active). A compositional passive keeps its active verb and is never on",
            "the list. The analyzer lemma is recorded before the recovery, so a false",
            "positive is a wrong Full-lemma identity, not a morphological misfire. The",
            "sample is deterministic: one occurrence of every recovered surface, then",
            "rows in document order up to the cap; it is not a token-weighted",
            "estimate. The measured book is a 1922 katharevousa translation, not a",
            "modern prose sample, so the figures describe this text and not a",
            "population. The reviewed list is deliberately the five seeds ADR 0188 §1",
            "names; *χαίρω* is the formal active the analyzer wrongly prefers over",
            "*χαίρομαι*, and the remaining dictionary candidates are compositional",
            "passives or belong to the doublet table (§3). Every recovery in this",
            "sample fired on `Voice=Pass`; the sample holds no active-tagged",
            "mediopassive, so the written-ending rule's precision is unclaimed here.",
            "A `Voice=Pass` participle of a listed active takes the Full lemma's",
            "identity here; the lexicalised-participle headword is ADR 0188 §4's",
            "separate list (#3952). A false positive is a token whose analyzer lemma",
            "is itself wrong (a participle of another verb, say), so the Full lemma",
            "follows the listed active although the token's identity cannot be",
            "recovered from its lemma alone. The verdicts are the committed reviewer",
            "judgement, bound to the sample SHA-256; a regeneration reproduces the",
            "counts but never re-judges them.",
            "",
            "## Recovered Full Lemmas",
            "",
            "| Full lemma | Recoveries |",
            COUNT_TABLE_RULE,
        ]
    )
    lines.extend(f"| `{headword}` | {count} |" for headword, count in measurement.headword_counts)
    lines.extend(
        [
            "",
            "## Changed Lemma Pairs",
            "",
            "| Analyzer lemma | Full lemma | Occurrences |",
            "| --- | --- | ---: |",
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
            "Each row is one token the list recovered, with the analyzer's lemma and",
            "UPOS beside the Full lemma and the complete sentence context. A reviewer",
            "checked whether the Full lemma is the word's dictionary headword in this",
            "sentence; the false-positive count above is their aggregate.",
            "",
            "| Sentence | Surface | Analyzer | Full lemma | Rule | Verdict | Full sentence context |",
            "| ---: | --- | --- | --- | --- | --- | --- |",
        ]
    )
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        if not measurement.reviewed_corpus:
            verdict = "not reviewed"
        else:
            verdict = "false positive" if row.false_positive else "ok"
        lines.append(
            f"| {row.sentence_number} | `{row.surface}` | "
            f"{row.analyzer_upos} `{row.analyzer_lemma}` | "
            f"{row.upos} `{row.canonical_lemma}` | {row.rule} | {verdict} | {context} |"
        )
    lines.append("")
    return "\n".join(lines)


def run(input_path: Path, output_path: Path) -> int:
    text = input_path.read_text(encoding="utf-8")
    producer = Producer()
    try:
        producer.warmup("el")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: Greek Stanza model unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    sha256 = hashlib.sha256(text.encode("utf-8")).hexdigest()
    corpus = producer.analyze(
        text,
        "el",
        SourceDocument(
            id="greek-mediopassive-measurement",
            source_identifier=SOURCE_URL,
            title=SOURCE_TITLE,
        ),
    )
    report = render_report(
        measure(
            corpus,
            producer.greek_mediopassive_repairs(),
            source_sha256=sha256,
            reviewed_corpus_sha256=REVIEWED_CORPUS_SHA256,
            reviewed_occurrences=REVIEWED_FALSE_POSITIVES,
        ),
        ReportProvenance(
            source_title=SOURCE_TITLE,
            source_url=SOURCE_URL,
            source_sha256=sha256,
            stanza_version=producer.model_version("el"),
            generator_command=GENERATOR_COMMAND,
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

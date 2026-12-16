"""Measure the Greek opaque-mediopassive Full-lemma recovery on real prose.

The measurement replays a local Modern Greek book through the product
``Producer`` and reports every token the closed, reviewed list rewrote to its
``-ομαι`` Full lemma, with the analyzer's lemma and UPOS beside it. Real books
stay local: the report records the source, its hash and aggregate counts, and
commits only a reviewed sample of spot-check rows (ADR 0188 §1).
"""

from __future__ import annotations

import hashlib
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .greek_measurement import (
    COUNT_TABLE_RULE,
    EXIT_OK,
    EXIT_SKIPPED,
    SOURCE_TITLE,
    SOURCE_URL,
    SPOT_CHECK_LIMIT,
    THREE_COLUMN_RULE,
    ReportProvenance,
    analyze_sample,
    bind_verdicts,
    format_rule,
    precision_assessment,
    precision_rows,
    provenance,
    provenance_rows,
    reviewed_corpus,
    select_spot_checks,
    spot_check_rows,
    write_report,
)
from .precision_evidence import precision_policy_lines
from .producer import GREEK_MEDIOPASSIVE_HEADWORDS, Producer, SourceDocument

GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_greek_mediopassive_recovery.py --input <local Greek prose>"
)
# The reviewed local copy's SHA-256. The generator writes the measured hash into
# the report; the verdicts below are bound to this value.
REVIEWED_CORPUS_SHA256 = "8b6f28d9345d2ee6fe53eeceb6dc0fa3195b2086644051c87abcec3f6997a24e"
VOICE_PASSIVE = "voice-passive"
MEDIOPASSIVE_ENDING = "mediopassive-ending"
RULES = (VOICE_PASSIVE, MEDIOPASSIVE_ENDING)
# The reviewed probe sentences that exercise the ending read: the book and the
# golden corpus carry no active-tagged second-person form of a listed active.
# Each is a short second-person sentence the pinned tagger reads Voice=Act; the
# ending rule recovers it, so the rule's precision is measured, not assumed.
PROBE_TEXTS = (
    "Βρίσκεσαι στο σπίτι;",
    "Δυσκολεύεσαι να διαβάσεις;",
    "Χαίρεσαι που ήρθες;",
)
PROBE_TEXT = "\n".join(PROBE_TEXTS)
# The probes' SHA-256 binds their verdicts exactly as the book's SHA binds its.
PROBE_SHA256 = hashlib.sha256(PROBE_TEXT.encode("utf-8")).hexdigest()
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
    reviewed = reviewed_corpus(source_sha256, reviewed_corpus_sha256)
    tally.rows = bind_verdicts(tally.rows, reviewed, reviewed_occurrences or frozenset())
    spot_checks = select_spot_checks(tally.rows, spot_check_limit)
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


def render_report(
    measurement: Measurement,
    provenance: ReportProvenance,
    probes: Measurement | None = None,
) -> str:
    """Render the committed Markdown evidence report.

    ``probes`` carries the reviewed ending-rule probe measurement; without it
    the ending rule's precision is not claimed, as the book alone offered no
    active-tagged second-person form of a listed active.
    """
    voice_rows = (
        [row for row in measurement.spot_checks if row.rule == VOICE_PASSIVE]
        if measurement.reviewed_corpus
        else []
    )
    ending_rows = (
        [row for row in measurement.spot_checks if row.rule == MEDIOPASSIVE_ENDING]
        if measurement.reviewed_corpus
        else []
    )
    if probes is not None and probes.reviewed_corpus:
        ending_rows.extend(row for row in probes.spot_checks if row.rule == MEDIOPASSIVE_ENDING)
    ending_reviewed = measurement.reviewed_corpus or (probes is not None and probes.reviewed_corpus)
    listed_lemmas = tuple(sorted(set(GREEK_MEDIOPASSIVE_HEADWORDS.values())))
    reviewed_lemmas: list[str] = []
    if measurement.reviewed_corpus:
        reviewed_lemmas.extend(row.canonical_lemma for row in measurement.spot_checks)
    if probes is not None and probes.reviewed_corpus:
        reviewed_lemmas.extend(row.canonical_lemma for row in probes.spot_checks)
    overall_sample = precision_assessment(
        measurement,
        listed_lemmas=listed_lemmas,
        reviewed_lemmas=reviewed_lemmas,
    )
    report_sufficient = overall_sample.sufficient
    lines = [
        "# Greek Mediopassive Full-Lemma Recovery Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain Modern Greek novel. The producer's closed, reviewed list",
        "recovers an opaque mediopassive as its own *-ομαι* Full lemma when the",
        "surface has mediopassive morphology; the raw lemma and the source text",
        "stay untouched (ADR 0188 §1).",
        "",
        *provenance_rows(provenance),
        "## Counts",
        "",
        "| Measure | Count |",
        COUNT_TABLE_RULE,
        f"| Sentences | {measurement.sentence_count} |",
        f"| Tokens | {measurement.token_count} |",
        f"| Recovered mediopassives | {measurement.recovery_count} |",
        f"| … whose Full lemma differs from the analyzer lemma | {measurement.lemma_change_count} |",
        *precision_rows(
            measurement,
            listed_lemmas=listed_lemmas,
            reviewed_lemmas=reviewed_lemmas,
        ),
        "",
        "| Rule | Reviewed | False positives | Precision |",
        "| --- | ---: | ---: | ---: |",
        format_rule(
            VOICE_PASSIVE,
            voice_rows,
            measurement.reviewed_corpus,
            report_sufficient=report_sufficient,
        ),
        format_rule(
            MEDIOPASSIVE_ENDING,
            ending_rows,
            ending_reviewed,
            report_sufficient=report_sufficient,
        ),
        "",
        *precision_policy_lines(listed_lemmas=True),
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
        "passives or belong to the doublet table (§3). The measured book's",
        "recoveries fire on `Voice=Pass` except *ευρίσκεσαι*, whose active-tagged",
        "*-εσαι* surface exercises the ending read; the golden corpus's",
        "active-tagged second-person token (*σκέφτεσαι*) is not a listed active,",
        "so it must not recover. Three further reviewed second-person probe",
        "sentences (`Βρίσκεσαι`, `Δυσκολεύεσαι`, `Χαίρεσαι`) are each tagged",
        "active and recovered by the ending read; their SHA-256 binds the",
        "verdicts, and their rows are",
        "separate from the book's sample. A `Voice=Pass` participle of a listed",
        "active takes the Full lemma's identity here; the lexicalised-participle",
        "headword is ADR 0188 §4's separate list (#3952). A false positive is a",
        "token whose analyzer lemma is itself wrong (a participle of another verb,",
        "say), so the Full lemma follows the listed active although the token's",
        "identity cannot be recovered from its lemma alone. The verdicts are the",
        "committed reviewer judgement, bound to the sample SHA-256; a regeneration",
        "reproduces the counts but never re-judges them.",
        "",
        "## Recovered Full Lemmas",
        "",
        "| Full lemma | Recoveries |",
        COUNT_TABLE_RULE,
    ]
    lines.extend(f"| `{headword}` | {count} |" for headword, count in measurement.headword_counts)
    lines.extend(
        [
            "",
            "## Changed Lemma Pairs",
            "",
            "| Analyzer lemma | Full lemma | Occurrences |",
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
            "Each row is one token the list recovered, with the analyzer's lemma and",
            "UPOS beside the Full lemma and the complete sentence context. A reviewer",
            "checked whether the Full lemma is the word's dictionary headword in this",
            "sentence; the false-positive count above is their aggregate.",
            "",
            "| Sentence | Surface | Analyzer | Full lemma | Rule | Verdict | Full sentence context |",
            "| ---: | --- | --- | --- | --- | --- | --- |",
        ]
    )
    lines.extend(spot_check_rows(measurement, target_attr="canonical_lemma"))
    if probes is not None:
        lines.extend(
            [
                "",
                "## Ending-Rule Probes",
                "",
                "Each row is a reviewed second-person probe sentence the pinned",
                "tagger reads as active, with the analyzer's lemma and UPOS beside",
                "the recovered Full lemma. The probes are committed here rather than",
                "in the measured book, because the book and the golden corpus hold",
                "no active-tagged second-person form of a listed active; their",
                "SHA-256 binds the verdicts exactly as the book's does.",
                "",
                f"- Probes SHA-256: `{PROBE_SHA256}`",
                "",
                "| Sentence | Surface | Analyzer | Full lemma | Rule | Verdict | Probe sentence |",
                "| ---: | --- | --- | --- | --- | --- | --- |",
            ]
        )
        lines.extend(spot_check_rows(probes, target_attr="canonical_lemma"))
    lines.append("")
    return "\n".join(lines)


def run(input_path: Path, output_path: Path) -> int:
    analyzed = analyze_sample(Producer, input_path, source_id="greek-mediopassive-measurement")
    if analyzed is None:
        return EXIT_SKIPPED
    producer, sha256, corpus = analyzed
    measurement = measure(
        corpus,
        producer.greek_mediopassive_repairs(),
        source_sha256=sha256,
        reviewed_corpus_sha256=REVIEWED_CORPUS_SHA256,
        reviewed_occurrences=REVIEWED_FALSE_POSITIVES,
    )
    probe_corpus = producer.analyze(
        PROBE_TEXT,
        "el",
        SourceDocument(
            id="greek-mediopassive-second-person-probes",
            source_identifier=SOURCE_URL,
            title=SOURCE_TITLE,
        ),
    )
    probes = measure(
        probe_corpus,
        producer.greek_mediopassive_repairs(),
        source_sha256=PROBE_SHA256,
        reviewed_corpus_sha256=PROBE_SHA256,
    )
    report = render_report(
        measurement,
        provenance(sha256, producer.model_version("el"), GENERATOR_COMMAND),
        probes,
    )
    write_report(output_path, report)
    return EXIT_OK

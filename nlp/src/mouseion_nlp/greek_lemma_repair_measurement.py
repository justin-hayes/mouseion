"""Measure the Greek dictionary-backed lemma repair on real prose.

The measurement replays a local Modern Greek book through the product
``Producer`` and reports every token the committed form-to-headword table
rewrote, with the analyzer's lemma and UPOS beside the repaired headword. Real
books stay local: the report records the source, its hash and aggregate counts,
and commits only a reviewed sample of spot-check rows.
"""

from __future__ import annotations

import hashlib
import sys
from collections import Counter
from dataclasses import dataclass, field, replace
from pathlib import Path
from typing import Any

from .producer import Producer, SourceDocument, canonical_lemma

SOURCE_TITLE = "Βέρθερος: Μυθιστόρημα"
SOURCE_URL = "https://www.gutenberg.org/ebooks/36850"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_greek_lemma_repair.py --input <local Greek prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# The Markdown separator row of a two-column table whose second column is a count.
COUNT_TABLE_RULE = "| --- | ---: |"
# Rows a reviewer judged false positives, keyed by (sentence number, surface,
# analyzer canonical lemma). The verdicts are part of the committed evidence,
# bound to the reviewed sample's hash; a regeneration never re-judges them.
REVIEWED_FALSE_POSITIVES: frozenset[tuple[int, str, str]] = frozenset(
    {
        (45, "όσον", "όσο"),  # the adverb "as much as", not the pronoun όσος
        (47, "Αγαπητέ", "αγαπητώ"),  # the vocative adjective; the base is αγαπητός
        (49, "χάριν", "χάρι"),  # the noun "favour", not the preposition χάριν
        (67, "απείρου", "απείρω"),  # the adjective "infinite", not the noun άπειρο
        (90, "δυνάμεθα", "δυναμέθω"),  # the verb form; the base is δύναμαι
        (211, "Έπρεπε", "γρέπω"),  # the impersonal verb; the base is πρέπει
        (242, "τριανταφυλλί", "τριανταφυλλόσ"),  # attributive adjective, not the noun
        (248, "πλάγια", "πλάγι"),  # "from the sides": the noun, not the adverb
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
    reviewed = bool(source_sha256) and source_sha256 == reviewed_corpus_sha256
    verdicts = reviewed_occurrences or frozenset()
    tally.rows = [
        replace(row, false_positive=_false_positive(row, reviewed, verdicts)) for row in tally.rows
    ]
    spot_checks = _spot_checks(tally.rows, spot_check_limit)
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


def _false_positive(row: Repair, reviewed: bool, verdicts: frozenset[tuple[int, str, str]]) -> bool:
    """Report whether the reviewer judged one sampled row wrong."""
    return reviewed and (row.sentence_number, row.surface, row.analyzer_lemma) in verdicts


def _spot_checks(rows: list[Repair], limit: int) -> tuple[Repair, ...]:
    """Return a deterministic reviewed sample: one per surface, then first rows.

    Every distinct surface gets its first occurrence, so a form used once is
    never hidden by a frequent form; the remaining rows fill the sample in
    document order. The sample is small enough to review by hand.
    """
    selected: list[Repair] = []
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
        "# Greek Lemma-Repair Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain Modern Greek novel. The producer's committed,",
        "dictionary-derived form-to-headword table repairs a lemma the analyzer",
        "invented or left as an inflected form; the raw lemma and the source text",
        "stay untouched.",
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
        f"| Repaired tokens | {measurement.repair_count} |",
        f"| … whose canonical lemma changed | {measurement.lemma_change_count} |",
        f"| … whose UPOS changed | {measurement.upos_change_count} |",
        f"| Form-table rewrites | {measurement.form_table_count} |",
        f"| Surface-headword rewrites | {measurement.surface_headword_count} |",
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
    for rule in ("form-table", "surface-headword"):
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
    )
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
            id="greek-lemma-repair-measurement",
            source_identifier=SOURCE_URL,
            title=SOURCE_TITLE,
        ),
    )
    report = render_report(
        measure(
            corpus,
            producer.greek_lemma_repairs(),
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


# The reviewed local copy's SHA-256. The generator writes the measured hash into
# the report; set this after the first reviewed run binds the verdicts.
REVIEWED_CORPUS_SHA256 = "8064a009d7312d06add5a7c9f24944c922be28d5bdd91d16fb17b68edac9cbd1"

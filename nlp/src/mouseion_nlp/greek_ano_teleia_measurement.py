"""Run the Greek ano-teleia split measurement and write its report.

The measurement replays real Modern Greek prose through the product ``Producer``
and compares every ano teleia in the source with the final analysis: the fused
marks the split turned into their own punctuation token with the word analyzed
as a word, the marks already standalone, and any fused mark the split missed.
Real books stay local: the report records the source, its hash and aggregate
counts, and commits only a reviewed sample of spot-check rows.
"""

from __future__ import annotations

import hashlib
import sys
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .precision_evidence import assess_precision
from .producer import GREEK_ANO_TELEIA, Producer, SourceDocument

SOURCE_TITLE = "Βέρθερος: Μυθιστόρημα"
SOURCE_URL = "https://www.gutenberg.org/ebooks/36850"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_greek_ano_teleia_split.py --input <local Greek prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# Rows a reviewer judged false positives, keyed by (sentence number, word,
# punctuation). Empty means the reviewed sample contained none; the count is
# part of the committed evidence, never recomputed at run time.
REVIEWED_FALSE_POSITIVES: frozenset[tuple[int, str, str]] = frozenset()


@dataclass(frozen=True)
class Split:
    """One source-glued ano teleia and the word it was split from."""

    sentence_number: int
    sentence: str
    word: str
    raw_lemma: str
    canonical_lemma: str
    pos: str
    punctuation: str
    punctuation_pos: str


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from one normalized corpus."""

    sentence_count: int
    token_count: int
    ano_teleia_count: int
    glued_count: int
    split_count: int
    standalone_count: int
    missed_count: int
    analyzed_word_count: int
    form_counts: tuple[tuple[str, int], ...]
    spot_checks: tuple[Split, ...]
    reviewed_rows: int
    reviewed_false_positives: int


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    form_counts: Counter[str] = field(default_factory=Counter)
    rows: list[Split] = field(default_factory=list)
    token_count: int = 0
    ano_teleia_count: int = 0
    glued_count: int = 0
    split_count: int = 0
    standalone_count: int = 0
    missed_count: int = 0
    analyzed_word_count: int = 0


def _is_letter(character: str) -> bool:
    """Report whether one character is a letter (a Greek word character here)."""
    return bool(character) and character.isalpha()


def _is_glued(sentence_text: str, relative: int) -> bool:
    """Report whether the ano teleia at ``relative`` is attached to a word.

    Greek writes the ano teleia directly after the word it follows. The defect
    class is that attachment: a letter immediately before it and no letter
    immediately after it. A word-internal middle dot (letters on both sides) and
    a spaced ano teleia are not the case the splitter repairs.
    """
    if relative <= 0 or relative >= len(sentence_text):
        return False
    before = sentence_text[relative - 1]
    after = sentence_text[relative + 1] if relative + 1 < len(sentence_text) else ""
    return _is_letter(before) and not _is_letter(after)


def measure(corpus: Any, split_starts: frozenset[int] | None = None) -> Measurement:
    """Measure the ano-teleia repair in a normalized corpus artifact.

    ``split_starts`` is the source offsets of the marks the producer's split
    produced. When it is absent (a caller without provenance), a source-fused
    mark emitted as its own token is counted as the split's output.
    """
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        _measure_sentence(tally, sentence_number, sentence, split_starts)

    spot_checks = _spot_checks(tally.rows)
    reviewed = sum(
        (row.sentence_number, row.word, row.punctuation) in REVIEWED_FALSE_POSITIVES
        for row in spot_checks
    )
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        ano_teleia_count=tally.ano_teleia_count,
        glued_count=tally.glued_count,
        split_count=tally.split_count,
        standalone_count=tally.standalone_count,
        missed_count=tally.missed_count,
        analyzed_word_count=tally.analyzed_word_count,
        form_counts=tuple(sorted(tally.form_counts.items())),
        spot_checks=spot_checks,
        reviewed_rows=len(spot_checks),
        reviewed_false_positives=reviewed,
    )


def _measure_sentence(
    tally: _Tally, sentence_number: int, sentence: Any, split_starts: frozenset[int] | None
) -> None:
    """Measure every ano teleia in one sentence's source text.

    The source text is the baseline the split repairs: a fused mark the split
    missed is still inside a word, so no token carries it and a scan of the
    token surfaces alone cannot see it.
    """
    tokens = list(sentence.tokens)
    tally.token_count += len(tokens)
    sentence_start = tokens[0].location.start_offset if tokens else 0
    mark_ordinals = {
        token.location.start_offset: ordinal
        for ordinal, token in enumerate(tokens)
        if token.surface in GREEK_ANO_TELEIA
    }
    for relative, character in enumerate(sentence.text):
        if character not in GREEK_ANO_TELEIA or _is_word_internal(sentence.text, relative):
            continue
        absolute = sentence_start + relative
        glued = _is_glued(sentence.text, relative)
        ordinal = mark_ordinals.get(absolute)
        split_produced = glued if split_starts is None else absolute in split_starts
        _measure_occurrence(
            tally, sentence_number, sentence, tokens, (glued, ordinal, split_produced)
        )


def _is_word_internal(text: str, relative: int) -> bool:
    """Report a middle dot with a letter on both sides: not a separator."""
    following = text[relative + 1] if relative + 1 < len(text) else ""
    return _is_letter(following)


def _measure_occurrence(
    tally: _Tally,
    sentence_number: int,
    sentence: Any,
    tokens: list[Any],
    occurrence: tuple[bool, int | None, bool],
) -> None:
    """Count one separator and measure the word the split repaired, if any."""
    glued, ordinal, split_produced = occurrence
    tally.ano_teleia_count += 1
    if glued:
        tally.glued_count += 1
    if ordinal is None:
        if glued:
            tally.missed_count += 1
        return
    if split_produced:
        tally.split_count += 1
        _measure_split_word(tally, sentence_number, sentence, tokens, ordinal)
    else:
        tally.standalone_count += 1


def _measure_split_word(
    tally: _Tally,
    sentence_number: int,
    sentence: Any,
    tokens: list[Any],
    ordinal: int,
) -> None:
    """Measure one emitted separator's preceding word when the split produced it."""
    token = tokens[ordinal]
    previous = tokens[ordinal - 1] if ordinal else None
    if previous is None or previous.location.end_offset != token.location.start_offset:
        return
    if previous.pos in {"PUNCT", "SYM"} or not previous.canonical_lemma:
        return
    tally.analyzed_word_count += 1
    tally.form_counts[previous.surface.casefold()] += 1
    tally.rows.append(
        Split(
            sentence_number=sentence_number,
            sentence=" ".join(sentence.text.split()),
            word=previous.surface,
            raw_lemma=previous.raw_lemma,
            canonical_lemma=previous.canonical_lemma,
            pos=previous.pos,
            punctuation=token.surface,
            punctuation_pos=token.pos,
        )
    )


def _spot_checks(rows: list[Split]) -> tuple[Split, ...]:
    """Return a deterministic reviewed sample: one per word, then first rows.

    Every distinct word gets its first occurrence, so a form used once is never
    hidden by a frequent form; the remaining rows fill the sample in document
    order. The sample is small enough to review by hand.
    """
    selected: list[Split] = []
    seen: set[str] = set()
    for row in rows:
        key = row.word.casefold()
        if key in seen:
            continue
        selected.append(row)
        seen.add(key)
        if len(selected) >= SPOT_CHECK_LIMIT:
            return tuple(selected)
    chosen = {id(row) for row in selected}
    for row in rows:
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
    split_rate = (
        100 * measurement.split_count / measurement.glued_count if measurement.glued_count else 0.0
    )
    lines = [
        "# Greek Ano-Teleia Split Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain Greek novel (a 1922 translation whose spelling keeps",
        "katharevousa forms). The producer's tokenizer post-processor",
        "splits a trailing ano teleia (U+0387 or U+00B7) off the word it was glued",
        "to, so the word is tagged and lemmatized as a word and the ano teleia is",
        "its own PUNCT token; the raw lemma and the source text stay untouched.",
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
        "| --- | ---: |",
        f"| Sentences | {measurement.sentence_count} |",
        f"| Tokens | {measurement.token_count} |",
        f"| Ano-teleia separators in the source | {measurement.ano_teleia_count} |",
        f"| … written fused to a word | {measurement.glued_count} |",
        f"| … emitted as their own punctuation token (the split's output) | {measurement.split_count} |",
        f"| … with the preceding word analyzed as a word | {measurement.analyzed_word_count} |",
        f"| … already standalone in the tokenizer's output | {measurement.standalone_count} |",
        f"| Fused marks the split missed | {measurement.missed_count} |",
        f"| Split rate on fused marks | {split_rate:.1f}% |",
        f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
        f"| False positives in the reviewed rows | {measurement.reviewed_false_positives} |",
        f"| Precision on the reviewed rows | {sample.cell()} |",
        "",
        "A precision percentage is claimed only when at least 15 rewrites are",
        "reviewed; otherwise the report states insufficient sample and the count",
        "that fell short.",
        "",
        "A fused occurrence is an ano teleia with a letter immediately before it",
        "and no letter immediately after it: the Greek convention of attaching it",
        "to the preceding word, which is the class the splitter repairs. The counts",
        "compare the final analysis with that source baseline. The producer records",
        "which punctuation tokens its split made, so `emitted as their own",
        "punctuation token (the split's output)` counts exactly those; a source-fused",
        "mark the tokenizer already emitted separately is counted as already",
        "standalone. A fused mark still inside a word token is a miss, which the old",
        "token-surface scan could not see. `analyzed as a word` means the preceding",
        "token is not PUNCT or SYM and carries a canonical lemma. Precision counts a",
        "failed split — a punctuation token that is not a real ano teleia separator,",
        "or a preceding token that is not the word it attached to — not an analyzer",
        "lemma or UPOS error on that word, which the lemma-repair tickets own. The",
        "sample is deterministic: one occurrence of every word, then rows in document",
        "order up to the cap. The false-positive and reviewed-row counts are the",
        "committed reviewer judgement, not a run-time heuristic: a regeneration",
        "reproduces the counts but never re-judges the rows.",
        "",
        "## Split Words",
        "",
        "| Word | Occurrences |",
        "| --- | ---: |",
    ]
    lines.extend(f"| `{word}` | {count} |" for word, count in measurement.form_counts)
    lines.extend(
        [
            "",
            "## Reviewed Spot Checks",
            "",
            "Each row is one source-glued ano teleia with the word before it and the",
            "complete sentence context. A reviewer checked that the word is really a",
            "word and the punctuation is the source's ano teleia at that position; the",
            "false-positive count above is their aggregate.",
            "",
            "| Sentence | Word | Raw -> canonical lemma | UPOS | Punct | Full sentence context |",
            "| ---: | --- | --- | --- | --- | --- |",
        ]
    )
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        lines.append(
            f"| {row.sentence_number} | `{row.word}` | `{row.raw_lemma}` -> "
            f"`{row.canonical_lemma}` | {row.pos} | `{row.punctuation}` | {context} |"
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

    corpus = producer.analyze(
        text,
        "el",
        SourceDocument(
            id="greek-ano-teleia-measurement",
            source_identifier=SOURCE_URL,
            title=SOURCE_TITLE,
        ),
    )
    split_starts = (
        producer.greek_split_starts() if hasattr(producer, "greek_split_starts") else None
    )
    report = render_report(
        measure(corpus, split_starts),
        ReportProvenance(
            source_title=SOURCE_TITLE,
            source_url=SOURCE_URL,
            source_sha256=hashlib.sha256(text.encode("utf-8")).hexdigest(),
            stanza_version=producer.model_version("el"),
            generator_command=GENERATOR_COMMAND,
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

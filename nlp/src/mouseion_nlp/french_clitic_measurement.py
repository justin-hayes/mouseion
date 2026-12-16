"""Run the French hyphenated-imperative split precision measurement.

The measurement replays real French prose through the product ``Producer`` and
counts every Multiword token the split produced: a written form joined by a
hyphen whose words are a VERB followed by PRON clitics. Real books stay local:
the report records the source, its hash and aggregate counts, and commits only
a reviewed sample of spot-check rows.
"""

from __future__ import annotations

import hashlib
import sys
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .precision_evidence import assess_precision
from .producer import Producer, SourceDocument

SOURCE_TITLE = "Candide, ou l'optimisme"
SOURCE_URL = "https://www.gutenberg.org/ebooks/4650"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_french_clitic_split.py --input <local French prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# Rows a reviewer judged false positives, keyed by (sentence number, written
# form, host surface). Empty means the reviewed sample contained none; the
# count is part of the committed evidence, never recomputed at run time.
REVIEWED_FALSE_POSITIVES: frozenset[tuple[int, str, str]] = frozenset()


@dataclass(frozen=True)
class Split:
    """One hyphenated imperative cluster the rule split, with its context."""

    sentence_number: int
    sentence: str
    written_form: str
    host: str
    host_lemma: str
    clitics: tuple[str, ...]


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from one normalized corpus."""

    sentence_count: int
    token_count: int
    split_count: int
    form_counts: tuple[tuple[str, int], ...]
    lemma_pairs: tuple[tuple[str, str, int], ...]
    spot_checks: tuple[Split, ...]
    reviewed_rows: int
    reviewed_false_positives: int


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    form_counts: Counter[str] = field(default_factory=Counter)
    lemma_pairs: Counter[tuple[str, str]] = field(default_factory=Counter)
    splits: list[Split] = field(default_factory=list)
    token_count: int = 0


def _split_words(sentence: Any, multiword: Any) -> list[Any] | None:
    """Return the words a produced split covers, or None for another Multiword.

    The split signature is exact: a hyphen inside the written form, a VERB first
    word, and only PRON words after it. The words must also carry their own
    spans inside the written token: a Stanza Multiword expansion gives every
    word the whole written span, while this rule cuts the verb and each clitic
    onto its own sub-span. Analyzer contractions and elisions (*du*, *l'*) never
    carry that shape.
    """
    written = multiword.written_form
    first = multiword.first_word_ordinal
    last = multiword.last_word_ordinal
    if "-" in written and 0 <= first < last < len(sentence.tokens):
        words = list(sentence.tokens[first : last + 1])
        spans = [(word.location.start_offset, word.location.end_offset) for word in words]
        if (
            words[0].pos == "VERB"
            and all(word.pos == "PRON" for word in words[1:])
            and spans[0][0] == multiword.location.start_offset
            and spans[0][1] < multiword.location.end_offset
            and all(start < end for start, end in spans)
            and not any(spans[index][0] < spans[index - 1][1] for index in range(1, len(spans)))
        ):
            return words
    return None


def measure(corpus: Any) -> Measurement:
    """Measure hyphenated-imperative splits in a normalized corpus artifact."""
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tally.token_count += len(sentence.tokens)
        for multiword in sentence.multiword_tokens:
            words = _split_words(sentence, multiword)
            if words is None:
                continue
            host = words[0]
            row = Split(
                sentence_number=sentence_number,
                sentence=" ".join(sentence.text.split()),
                written_form=multiword.written_form,
                host=host.surface,
                host_lemma=host.canonical_lemma,
                clitics=tuple(word.surface for word in words[1:]),
            )
            tally.splits.append(row)
            tally.form_counts[multiword.written_form.casefold()] += 1
            tally.lemma_pairs[(host.surface, host.canonical_lemma)] += 1

    spot_checks = _spot_checks(tally.splits)
    reviewed = sum(
        (row.sentence_number, row.written_form, row.host) in REVIEWED_FALSE_POSITIVES
        for row in spot_checks
    )
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        split_count=len(tally.splits),
        form_counts=tuple(sorted(tally.form_counts.items())),
        lemma_pairs=tuple(
            (host, lemma, count) for (host, lemma), count in sorted(tally.lemma_pairs.items())
        ),
        spot_checks=spot_checks,
        reviewed_rows=len(spot_checks),
        reviewed_false_positives=reviewed,
    )


def _spot_checks(splits: list[Split]) -> tuple[Split, ...]:
    """Return a deterministic reviewed sample: one per form, then first rows.

    Every distinct written form gets its first occurrence, so a form used once is
    never hidden by a frequent form; the remaining rows fill the sample in
    document order. The sample is small enough to review by hand.
    """
    selected: list[Split] = []
    seen: set[str] = set()
    for row in splits:
        key = row.written_form.casefold()
        if key in seen:
            continue
        selected.append(row)
        seen.add(key)
        if len(selected) >= SPOT_CHECK_LIMIT:
            return tuple(selected)
    chosen = {id(row) for row in selected}
    for row in splits:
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
        "# French Hyphenated-Imperative Split Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain French novel. The producer splits a hyphenated imperative",
        "cluster only when a closed clitic suffix chain ends it, the joined form",
        "is not a dictionary noun compound (*rendez-vous*, *chez-soi*), and the",
        "host restores to a verb in the French Study frequency table; the raw",
        "source text is untouched.",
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
        f"| Split events (a Multiword token the rule produced) | {measurement.split_count} |",
        f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
        f"| Identity false positives in the reviewed rows | {measurement.reviewed_false_positives} |",
        f"| Precision on the reviewed rows | {sample.cell()} |",
        "",
        "A precision percentage is claimed only when at least 15 rewrites are",
        "reviewed; otherwise the report states insufficient sample and the count",
        "that fell short.",
        "",
        "A split event is one written form the rule divided into its verb and",
        "clitic words. The same closed chain also ends interrogative inversions",
        "(*êtes-vous*, *allons-nous*), which the written form cannot be told apart",
        "from an imperative without the analyzer's mood; the sample counts both,",
        "because the rule produces both. The sample is deterministic: one",
        "occurrence of every split form, then rows in document order up to the",
        "cap, so every split is reviewed when fewer than the cap split. Precision",
        "counts a wrong split (a lexical compound or a non-verb the rule divided,",
        "or a wrong host identity), not a missed cluster: a form the rule leaves",
        "whole is not a false positive.",
        "",
        "## Split Forms",
        "",
        "| Written form | Splits |",
        "| --- | ---: |",
    ]
    lines.extend(f"| `{form}` | {count} |" for form, count in measurement.form_counts)
    lines.extend(
        [
            "",
            "## Recovered Host Lemmas",
            "",
            "| Host surface | Recovered lemma | Occurrences |",
            "| --- | --- | ---: |",
        ]
    )
    lines.extend(
        f"| `{host}` | `{lemma}` | {count} |" for host, lemma, count in measurement.lemma_pairs
    )
    lines.extend(
        [
            "",
            "## Reviewed Spot Checks",
            "",
            "Each row is one split with its complete sentence context. A reviewer",
            "checked that the host is the sentence's verb, that every clitic is a",
            "pronoun, and that the written form is not a lexical compound; the",
            "false-positive count above is their aggregate.",
            "",
            "| Sentence | Written form | Host -> lemma | Clitics | Full sentence context |",
            "| ---: | --- | --- | --- | --- |",
        ]
    )
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        clitics = " ".join(row.clitics)
        lines.append(
            f"| {row.sentence_number} | `{row.written_form}` | `{row.host}` -> "
            f"`{row.host_lemma}` | {clitics} | {context} |"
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
            id="french-clitic-measurement",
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

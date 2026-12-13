"""Run the Italian opaque procomplementare precision measurement and write its report.

The measurement replays real Italian prose through the product ``Producer`` and
counts every token whose canonical lemma is one of the closed list's Full
lemmas (ADR 0186 section 2). Real books stay local: the report records the
source, its hash and aggregate counts, and commits only a reviewed sample of
spot-check rows.
"""

from __future__ import annotations

import hashlib
import sys
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .producer import (
    ITALIAN_PROCOMPLEMENTARI,
    Producer,
    SourceDocument,
    italian_procomplementare_match,
)

SOURCE_TITLE = "Le avventure di Pinocchio: Storia di un burattino"
SOURCE_URL = "https://www.gutenberg.org/ebooks/52484"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_italian_procomplementare_recovery.py --input <local Italian prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# The report's sample SHA-256 bound to the reviewed spot-check verdicts below.
# A run over any other input reviews nothing and makes no precision claim.
REVIEWED_CORPUS_SHA256 = "cda8e5d15cda99183c40aab9c6bee111d4efef98e8821eb81358df9f46be4a94"
# One explicit reviewer verdict per reviewed occurrence, keyed by (sentence
# number, surface, raw lemma): True is the Full lemma identity, False a false
# positive. An absent key leaves the run unreviewed, never assumed correct.
REVIEWED_OCCURRENCES: dict[tuple[int, str, str], bool] = {
    (85, "vuol", "volere"): True,
    (137, "vuole", "volere"): True,
}
# The Full lemmas the rule writes, keyed to the analyzer base for re-reading an
# already-rewritten token.
HEADWORD_BASES = {entry.headword: base for base, entry in ITALIAN_PROCOMPLEMENTARI.items()}
HEADWORDS = frozenset(HEADWORD_BASES)


@dataclass(frozen=True)
class Recovery:
    """One token the procomplementare rule rewrites, with its sentence context."""

    sentence_number: int
    sentence: str
    surface: str
    raw_lemma: str
    analyzer_lemma: str
    canonical_lemma: str
    rule: str
    placement: str
    signature: str
    lemma_changed: bool


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from one normalized corpus."""

    sentence_count: int
    token_count: int
    recovery_count: int
    lemma_change_count: int
    proclitic_count: int
    enclitic_count: int
    mixed_count: int
    unmatched_count: int
    form_counts: tuple[tuple[str, int], ...]
    headword_counts: tuple[tuple[str, int], ...]
    lemma_pairs: tuple[tuple[str, str, int], ...]
    spot_checks: tuple[Recovery, ...]
    reviewed_corpus: bool
    reviewed_rows: int
    reviewed_false_positives: int


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    form_counts: Counter[str] = field(default_factory=Counter)
    headword_counts: Counter[str] = field(default_factory=Counter)
    lemma_pairs: Counter[tuple[str, str]] = field(default_factory=Counter)
    recoveries: list[Recovery] = field(default_factory=list)
    token_count: int = 0


def _match(
    tokens: list[Any], verb_ordinal: int, canonical_lemma: str, multiword_tokens: Any
) -> tuple[str, str, str]:
    """Return the rule, placement and signature of a matched Full lemma.

    The artifact's canonical lemma is already the headword, so the analyzer's
    base is recovered from the closed list before the shared reader runs. A
    headword token with no matching signature is ``unmatched``; it is never
    assumed to be a recovery.
    """
    base = HEADWORD_BASES.get(canonical_lemma)
    if base is None:
        return "unmatched", "", ""
    matched = italian_procomplementare_match(base, tokens, verb_ordinal, multiword_tokens)
    if matched is None:
        return "unmatched", "", ""
    placements = {clitic.placement for clitic in matched}
    if placements == {"attached"}:
        rule = "enclitic"
    elif placements == {"separate"}:
        rule = "proclitic"
    else:
        rule = "mixed"
    signature = ", ".join(
        clitic.surface if not clitic.relation else f"{clitic.surface}/{clitic.relation}"
        for clitic in matched
    )
    return rule, "+".join(sorted(placements)), signature


def measure(corpus: Any, *, source_sha256: str = "") -> Measurement:
    """Measure procomplementare rewrites in a normalized corpus artifact."""
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tokens = list(sentence.tokens)
        multiword_tokens = list(getattr(sentence, "multiword_tokens", ()))
        tally.token_count += len(tokens)
        for ordinal, token in enumerate(tokens):
            if token.pos != "VERB" or token.canonical_lemma not in HEADWORDS:
                continue
            rule, placement, signature = _match(
                tokens, ordinal, token.canonical_lemma, multiword_tokens
            )
            analyzer_lemma = Producer._canonical_lemma("it", token.raw_lemma)
            row = Recovery(
                sentence_number=sentence_number,
                sentence=" ".join(sentence.text.split()),
                surface=token.surface,
                raw_lemma=token.raw_lemma,
                analyzer_lemma=analyzer_lemma,
                canonical_lemma=token.canonical_lemma,
                rule=rule,
                placement=placement,
                signature=signature,
                lemma_changed=token.canonical_lemma != analyzer_lemma,
            )
            tally.recoveries.append(row)
            tally.form_counts[token.surface.casefold()] += 1
            tally.headword_counts[token.canonical_lemma] += 1
            if row.lemma_changed:
                tally.lemma_pairs[(token.raw_lemma, token.canonical_lemma)] += 1

    spot_checks = _spot_checks(tally.recoveries)
    reviewed_corpus, reviewed_rows, reviewed_false_positives = _review(spot_checks, source_sha256)
    rewrites = [row for row in tally.recoveries if row.lemma_changed]
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        recovery_count=len(tally.recoveries),
        lemma_change_count=len(rewrites),
        proclitic_count=sum(row.rule == "proclitic" for row in rewrites),
        enclitic_count=sum(row.rule == "enclitic" for row in rewrites),
        mixed_count=sum(row.rule == "mixed" for row in rewrites),
        unmatched_count=sum(row.rule == "unmatched" for row in rewrites),
        form_counts=tuple(sorted(tally.form_counts.items())),
        headword_counts=tuple(sorted(tally.headword_counts.items())),
        lemma_pairs=tuple(
            (raw_lemma, canonical, count)
            for (raw_lemma, canonical), count in sorted(tally.lemma_pairs.items())
        ),
        spot_checks=spot_checks,
        reviewed_corpus=reviewed_corpus,
        reviewed_rows=reviewed_rows,
        reviewed_false_positives=reviewed_false_positives,
    )


def _review(spot_checks: tuple[Recovery, ...], source_sha256: str) -> tuple[bool, int, int]:
    """Count only explicit verdicts bound to the reviewed corpus and occurrence.

    A row is reviewed when the run's input hashes to the committed corpus and
    every sampled occurrence has a verdict under its unique (sentence, surface,
    raw lemma) key. Any other run is unreviewed, so nothing is assumed correct.
    """
    if source_sha256 != REVIEWED_CORPUS_SHA256:
        return False, 0, 0
    keys = [(row.sentence_number, row.surface, row.raw_lemma) for row in spot_checks]
    if len(keys) != len(set(keys)):
        return False, 0, 0
    verdicts = [REVIEWED_OCCURRENCES.get(key) for key in keys]
    if any(verdict is None for verdict in verdicts):
        return False, 0, 0
    return True, len(verdicts), sum(verdict is False for verdict in verdicts)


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
    lines = [
        "# Italian Procomplementare Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain Italian novel. The producer's procomplementare rule gives a",
        "verb on the closed list (ADR 0186 section 2) its Full lemma on a full",
        "clitic signature; an ambiguous signature and every section 6 exclusion",
        "keep the base verb, and the raw lemma and the source text stay untouched.",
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
        f"| Recovery events (Full-lemma tokens) | {measurement.recovery_count} |",
        f"| … of which the canonical lemma changed (actual rewrites) "
        f"| {measurement.lemma_change_count} |",
        f"| Rewrites matched to a proclitic signature | {measurement.proclitic_count} |",
        f"| Rewrites matched to an enclitic signature | {measurement.enclitic_count} |",
        f"| Rewrites matched to a mixed placement | {measurement.mixed_count} |",
        f"| Rewrites with no matched signature | {measurement.unmatched_count} |",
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
                f"| Identity false positives in the reviewed rows "
                f"| {measurement.reviewed_false_positives} |",
                f"| Precision on the reviewed rows | {precision:.1f}% |",
            ]
        )
    else:
        reason = (
            "the reviewed corpus has no changed rows"
            if measurement.reviewed_corpus
            else "this input is not the reviewed corpus"
        )
        lines.extend(
            [
                "| Spot-check rows reviewed | 0 |",
                f"| Precision | not claimed ({reason}) |",
            ]
        )
    lines.extend(
        [
            "",
            "A recovery event is a token whose canonical lemma is one of the closed",
            "list's Full lemmas; an actual rewrite moves the canonical lemma away",
            "from the analyzer's raw lemma, before any producer repair. Only actual",
            "rewrites are counted by rule and reviewed here. The sample is",
            "deterministic: one occurrence of every recovered surface, then rows in",
            "document order up to the cap. Precision counts a wrong identity (a word",
            "that is not the verb's dictionary headword), not a morphological",
            "misfire. Verdicts are bound to the",
            "sample SHA-256 and one occurrence, so a different input has no reviewed",
            "rows and this report makes no precision claim.",
            "",
            "The measured sample is a reviewed excerpt of the novel, not the whole",
            "book; the SHA-256 above identifies it. Only the Full lemmas in the",
            "table below were exercised by this sample, so the precision figure",
            "covers those lemmas only. The committed corpus and the producer tests",
            "exercise every signature. Eight of the nine Full lemmas are in the",
            "committed Study frequency table; *sentirsela* is absent (the table has",
            "only *sentirselo*), so it never clears the floor.",
            "",
            "## Recovered Forms",
            "",
            "| Surface | Recoveries |",
            "| --- | ---: |",
        ]
    )
    lines.extend(f"| `{surface}` | {count} |" for surface, count in measurement.form_counts)
    lines.extend(
        [
            "",
            "## Full Lemmas",
            "",
            "| Full lemma | Recoveries |",
            "| --- | ---: |",
        ]
    )
    lines.extend(f"| `{headword}` | {count} |" for headword, count in measurement.headword_counts)
    lines.extend(
        [
            "",
            "## Changed Lemma Pairs",
            "",
            "| Raw lemma | Full lemma | Occurrences |",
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
            "whether the shared clitic reading matched a proclitic or an enclitic",
            "signature, and `placement` and `signature` are that reading.",
            "A reviewer checked these rows against the sentence; the false-positive",
            "count above is their aggregate.",
            "",
            "| Sentence | Surface | Raw -> recovered lemma | Rule | Placement "
            "| Signature | Full sentence context |",
            "| ---: | --- | --- | --- | --- | --- | --- |",
        ]
    )
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        signature = f"`{row.signature}`" if row.signature else ""
        lines.append(
            f"| {row.sentence_number} | `{row.surface}` | `{row.raw_lemma}` -> "
            f"`{row.canonical_lemma}` | {row.rule} | {row.placement} "
            f"| {signature} | {context} |"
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
            id="italian-procomplementare-measurement",
            source_identifier=SOURCE_URL,
            title=SOURCE_TITLE,
        ),
    )
    source_sha256 = hashlib.sha256(text.encode("utf-8")).hexdigest()
    report = render_report(
        measure(corpus, source_sha256=source_sha256),
        ReportProvenance(
            source_title=SOURCE_TITLE,
            source_url=SOURCE_URL,
            source_sha256=source_sha256,
            stanza_version=producer.model_version("it"),
            generator_command=GENERATOR_COMMAND,
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

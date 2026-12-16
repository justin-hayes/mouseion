"""Shared precision-measurement core for the Italian recovery evidence.

The procomplementare and inherently pronominal *-si* measurements read the same
normalized corpus the same way: they replay real Italian prose through the
product ``Producer``, count every token whose canonical lemma is a closed-list
headword, and commit only a reviewed deterministic sample of spot-check rows.
Each measurement module supplies its match rule, closed list and report text,
so the two reports stay separate evidence while the machinery has one home.
"""

from __future__ import annotations

import hashlib
import sys
from collections import Counter
from collections.abc import Callable, Sequence
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .precision_evidence import assess_precision
from .producer import SourceDocument, canonical_lemma

EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# Markdown header separator for a two-column table whose count column is
# right-aligned.
RIGHT_ALIGNED_SEPARATOR = "| --- | ---: |"

# A match rule returns the row's rule, placement and signature from the
# artifact's tokens. ``canonical_lemma`` is the artifact token's canonical
# lemma, already the headword, so a rule recovers the analyzer base itself.
MatchRule = Callable[[list[Any], int, str, Any], tuple[str, str, str]]


@dataclass(frozen=True)
class Recovery:
    """One token a recovery rule rewrites, with its sentence context."""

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
    rule_counts: tuple[tuple[str, int], ...]
    form_counts: tuple[tuple[str, int], ...]
    headword_counts: tuple[tuple[str, int], ...]
    lemma_pairs: tuple[tuple[str, str, int], ...]
    spot_checks: tuple[Recovery, ...]
    reviewed_corpus: bool
    reviewed_rows: int
    reviewed_false_positives: int
    listed_lemmas: tuple[str, ...] = ()
    reviewed_lemmas: tuple[str, ...] = ()

    def rule_count(self, rule: str) -> int:
        """Return the rewrite count for one rule key (zero when absent)."""
        return dict(self.rule_counts).get(rule, 0)


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    form_counts: Counter[str] = field(default_factory=Counter)
    headword_counts: Counter[str] = field(default_factory=Counter)
    lemma_pairs: Counter[tuple[str, str]] = field(default_factory=Counter)
    rule_counts: Counter[str] = field(default_factory=Counter)
    recoveries: list[Recovery] = field(default_factory=list)
    token_count: int = 0


def measure(  # noqa: PLR0913 - the closed-list, match rule and report inputs are one measurement
    corpus: Any,
    *,
    headwords: frozenset[str],
    match: MatchRule,
    rules: Sequence[str],
    source_sha256: str = "",
    reviewed_corpus_sha256: str = "",
    reviewed_occurrences: dict[tuple[int, str, str], bool] | None = None,
    spot_check_limit: int = SPOT_CHECK_LIMIT,
) -> Measurement:
    """Measure recovery rewrites in a normalized corpus artifact."""
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tokens = list(sentence.tokens)
        multiword_tokens = list(getattr(sentence, "multiword_tokens", ()))
        tally.token_count += len(tokens)
        for ordinal, token in enumerate(tokens):
            if token.pos != "VERB" or token.canonical_lemma not in headwords:
                continue
            rule, placement, signature = match(
                tokens, ordinal, token.canonical_lemma, multiword_tokens
            )
            analyzer_lemma = canonical_lemma("it", token.raw_lemma)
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
                tally.rule_counts[rule] += 1

    spot_checks = _spot_checks(tally.recoveries, spot_check_limit)
    reviewed_corpus, reviewed_rows, reviewed_false_positives = _review(
        spot_checks,
        source_sha256,
        reviewed_corpus_sha256,
        reviewed_occurrences or {},
    )
    rewrites = [row for row in tally.recoveries if row.lemma_changed]
    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        recovery_count=len(tally.recoveries),
        lemma_change_count=len(rewrites),
        rule_counts=tuple((rule, tally.rule_counts[rule]) for rule in rules),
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
        listed_lemmas=tuple(sorted(headwords)),
        reviewed_lemmas=(
            tuple(sorted({row.canonical_lemma for row in spot_checks})) if reviewed_rows else ()
        ),
    )


def _review(
    spot_checks: tuple[Recovery, ...],
    source_sha256: str,
    reviewed_corpus_sha256: str,
    reviewed_occurrences: dict[tuple[int, str, str], bool],
) -> tuple[bool, int, int]:
    """Count only explicit verdicts bound to the reviewed corpus and occurrence.

    A row is reviewed when the run's input hashes to the committed corpus and
    every sampled occurrence has a verdict under its unique (sentence, surface,
    raw lemma) key. Any other run is unreviewed, so nothing is assumed correct.
    """
    if source_sha256 != reviewed_corpus_sha256:
        return False, 0, 0
    keys = [(row.sentence_number, row.surface, row.raw_lemma) for row in spot_checks]
    if len(keys) != len(set(keys)):
        return False, 0, 0
    verdicts = [reviewed_occurrences.get(key) for key in keys]
    if any(verdict is None for verdict in verdicts):
        return False, 0, 0
    return True, len(verdicts), sum(verdict is False for verdict in verdicts)


def _spot_checks(recoveries: list[Recovery], limit: int) -> tuple[Recovery, ...]:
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
        if len(selected) >= limit:
            return tuple(selected)
    chosen = {id(row) for row in selected}
    for row in candidates:
        if id(row) in chosen:
            continue
        selected.append(row)
        if len(selected) >= limit:
            break
    return tuple(sorted(selected, key=lambda row: row.sentence_number))


@dataclass(frozen=True)
class RuleLabel:
    """One rewrite-rule count row in a report's Counts table."""

    key: str
    label: str


@dataclass(frozen=True)
class Source:
    """One local public-domain text a measurement run read."""

    title: str
    url: str
    sha256: str


@dataclass(frozen=True)
class ReportProvenance:
    """The source and tooling details rendered into a measurement report."""

    sources: tuple[Source, ...]
    combined_sha256: str
    stanza_version: str
    generator_command: str


@dataclass(frozen=True)
class ReportSpec:
    """The wording that distinguishes one measurement's report from another."""

    title: str
    intro: tuple[str, ...]
    recovery_label: str
    rules: tuple[RuleLabel, ...]
    headword_heading: str
    headword_column: str
    pair_column: str
    recovery_description: tuple[str, ...]
    spot_check_explanation: tuple[str, ...]
    closing_note: tuple[str, ...] = ()


def provenance_note(provenance: ReportProvenance) -> tuple[str, ...]:
    """Return the committed-copy note for a single or multi-source run."""
    if len(provenance.sources) == 1:
        return (
            "- The measured book is not committed; the file's SHA-256 above identifies",
            "  the local copy. An unavailable Stanza Italian model makes the generator",
            "  print `SKIP`, exit with status 3 and write no report; this committed",
            "  report is then left unchanged.",
        )
    return (
        "- The measured text is not committed; the file hashes above identify the",
        "  local copies. An unavailable Stanza Italian model makes the generator",
        "  print `SKIP`, exit with status 3 and write no report; this committed",
        "  report is then left unchanged.",
    )


def render_report(measurement: Measurement, provenance: ReportProvenance, spec: ReportSpec) -> str:
    """Render the committed Markdown evidence report."""
    lines = [
        f"# {spec.title}",
        "",
        *spec.intro,
        "",
        "## Provenance",
        "",
    ]
    if len(provenance.sources) == 1:
        source = provenance.sources[0]
        lines.extend(
            [
                f"- Source: [{source.title}]({source.url})",
                f"- Sample SHA-256: `{provenance.combined_sha256}`",
            ]
        )
    else:
        lines.extend(
            [
                "- Sources:",
                *(
                    f"  - [{source.title}]({source.url}) — SHA-256 `{source.sha256}`"
                    for source in provenance.sources
                ),
                f"- Combined sample SHA-256: `{provenance.combined_sha256}`",
            ]
        )
    lines.extend(
        [
            f"- Stanza version: `{provenance.stanza_version}`",
            f"- Regenerate: `{provenance.generator_command}`",
            *provenance_note(provenance),
            "",
            "## Counts",
            "",
            "| Measure | Count |",
            RIGHT_ALIGNED_SEPARATOR,
            f"| Sentences | {measurement.sentence_count} |",
            f"| Tokens | {measurement.token_count} |",
            f"| {spec.recovery_label} | {measurement.recovery_count} |",
            "| … of which the canonical lemma changed (actual rewrites) "
            f"| {measurement.lemma_change_count} |",
            *(f"| {rule.label} | {measurement.rule_count(rule.key)} |" for rule in spec.rules),
        ]
    )
    if measurement.reviewed_rows:
        sample = assess_precision(
            measurement.reviewed_rows,
            measurement.reviewed_false_positives,
            listed_lemmas=measurement.listed_lemmas,
            reviewed_lemmas=measurement.reviewed_lemmas,
        )
        lines.extend(
            [
                f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
                "| Identity false positives in the reviewed rows "
                f"| {measurement.reviewed_false_positives} |",
                f"| Precision on the reviewed rows | {sample.cell()} |",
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
            *spec.recovery_description,
            "rewrites are counted by rule and reviewed here. The sample is",
            "deterministic: one occurrence of every recovered surface, then rows in",
            "document order up to the cap. A precision percentage is claimed only",
            "when at least 15 rewrites are reviewed and every lemma on the closed",
            "list has a reviewed rewrite; otherwise the report states insufficient",
            "sample and the count or lemmas that fell short. Precision counts a wrong",
            "identity (a word that is not the verb's dictionary headword), not a",
            "morphological misfire. Verdicts are bound to the sample SHA-256 and one",
            "occurrence, so a different input has no reviewed rows and this report",
            "makes no precision claim.",
        ]
    )
    if spec.closing_note:
        lines.extend(["", *spec.closing_note])
    lines.extend(
        [
            "",
            "## Recovered Forms",
            "",
            "| Surface | Recoveries |",
            RIGHT_ALIGNED_SEPARATOR,
        ]
    )
    lines.extend(f"| `{surface}` | {count} |" for surface, count in measurement.form_counts)
    lines.extend(
        [
            "",
            f"## {spec.headword_heading}",
            "",
            f"| {spec.headword_column} | Recoveries |",
            RIGHT_ALIGNED_SEPARATOR,
        ]
    )
    lines.extend(f"| `{headword}` | {count} |" for headword, count in measurement.headword_counts)
    lines.extend(
        [
            "",
            "## Changed Lemma Pairs",
            "",
            f"| Raw lemma | {spec.pair_column} | Occurrences |",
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
            *spec.spot_check_explanation,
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


def run(  # noqa: PLR0913 - the spec, sources and reporter are one measurement run
    input_paths: Path | Sequence[Path],
    output_path: Path,
    *,
    spec: ReportSpec,
    sources: Sequence[tuple[str, str]],
    measure_corpus: Callable[..., Measurement],
    document_id: str,
    producer_factory: Callable[[], Any],
    generator_command: str,
) -> int:
    """Analyze the local inputs and write the measurement report."""
    paths = (input_paths,) if isinstance(input_paths, Path) else tuple(input_paths)
    source_texts = [path.read_text(encoding="utf-8") for path in paths]
    text = "\n\n".join(source_texts)
    producer = producer_factory()
    try:
        producer.warmup("it")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: Italian Stanza model unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    corpus = producer.analyze(
        text,
        "it",
        SourceDocument(
            id=document_id,
            source_identifier=spec.title,
            title=spec.title,
        ),
    )
    combined_sha256 = hashlib.sha256(text.encode("utf-8")).hexdigest()
    provenance = ReportProvenance(
        sources=tuple(
            Source(
                title=title,
                url=url,
                sha256=hashlib.sha256(source_text.encode("utf-8")).hexdigest(),
            )
            for (title, url), source_text in zip(sources, source_texts, strict=True)
        ),
        combined_sha256=combined_sha256,
        stanza_version=producer.model_version("it"),
        generator_command=generator_command,
    )
    report = render_report(
        measure_corpus(corpus, source_sha256=combined_sha256),
        provenance,
        spec,
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

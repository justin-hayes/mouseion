"""Run the Italian inherently pronominal *-si* precision measurement.

The measurement replays real Italian prose through the product ``Producer`` and
counts every token whose canonical lemma is one of the closed list's *-si*
headwords (ADR 0186 section 3). Real books stay local: the report records the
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
    ITALIAN_PRONOMINAL_HEADWORDS,
    Producer,
    SourceDocument,
    italian_reflexive_clitic,
    italian_verb_clitics,
)

SOURCE_TITLE = "Le avventure di Pinocchio: Storia di un burattino"
SOURCE_URL = "https://www.gutenberg.org/ebooks/52484"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_italian_pronominal_recovery.py --input <local Italian prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
# The report's sample SHA-256 bound to the reviewed spot-check verdicts below.
# A run over any other input reviews nothing and makes no precision claim.
REVIEWED_CORPUS_SHA256 = "ba4ab608c700f608068ab9964ef2cef246236d191149c734735ae1bed0975ef4"
# One explicit reviewer verdict per reviewed occurrence, keyed by (sentence
# number, surface, raw lemma): True is the headword identity, False a false
# positive. An absent key leaves the run unreviewed, never assumed correct.
REVIEWED_OCCURRENCES: dict[tuple[int, str, str], bool] = {
    (54, "lamentar", "lamentare"): True,
    (62, "lamentasse", "lamentare"): True,
    (464, "vergognarsi", "vergognare"): True,
    (640, "pentirai", "pentire"): True,
    (758, "pentono", "pentire"): True,
    (964, "pentirai", "pentire"): True,
    (1072, "accorse", "accorrere"): True,
    (1105, "vergognavano", "vergognare"): True,
    (1329, "accorto", "accorgere"): True,
    (1490, "vergognava", "vergognare"): True,
    (1509, "vergogni", "vergognare"): True,
    (1551, "accorto", "accorgere"): True,
    (1856, "fidarsi", "fidare"): True,
    (1984, "accorse", "accorrere"): True,
    (2122, "pentirai", "pentire"): True,
    (2231, "lamentava", "lamentare"): True,
    (2279, "pentirai", "pentire"): True,
    (2462, "lamentar", "lamentare"): True,
}
# The *-si* headwords the rule writes, the closed list's values, and each
# headword's analyzer base for re-reading an already-rewritten token.
HEADWORDS = frozenset(ITALIAN_PRONOMINAL_HEADWORDS.values())
HEADWORD_BASES = {headword: base for base, headword in ITALIAN_PRONOMINAL_HEADWORDS.items()}


@dataclass(frozen=True)
class Recovery:
    """One token the *-si* rule rewrites, with its sentence context."""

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
    dependent_count: int
    enclitic_count: int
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


def _match_clitics(
    tokens: list[Any], verb_ordinal: int, base: str, multiword_tokens: Any
) -> tuple[str, str, str]:
    """Return the rule, placement and signature of a matched reflexive clitic.

    The artifact's canonical lemma is already the headword, so the analyzer's
    base is recovered from the closed list before the reader runs. A headword
    token with no matching clitic is ``unmatched``; it is never assumed to be an
    enclitic.
    """
    clitics = italian_verb_clitics(
        tokens,
        verb_ordinal,
        base_lemma=base,
        multiword_tokens=multiword_tokens,
        include_spelling=True,
    )
    matched = italian_reflexive_clitic(clitics)
    if matched is None:
        return "unmatched", "", ""
    rule = "enclitic" if matched.origin == "enclitic" else "reflexive-dependent"
    signature = matched.surface if not matched.relation else f"{matched.surface}/{matched.relation}"
    return rule, matched.placement, signature


def measure(corpus: Any, *, source_sha256: str = "") -> Measurement:
    """Measure *-si* headword rewrites in a normalized corpus artifact."""
    tally = _Tally()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tokens = list(sentence.tokens)
        multiword_tokens = list(getattr(sentence, "multiword_tokens", ()))
        tally.token_count += len(tokens)
        for ordinal, token in enumerate(tokens):
            if token.pos != "VERB" or token.canonical_lemma not in HEADWORDS:
                continue
            base = HEADWORD_BASES.get(token.canonical_lemma, token.canonical_lemma)
            rule, placement, signature = _match_clitics(tokens, ordinal, base, multiword_tokens)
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
        dependent_count=sum(row.rule == "reflexive-dependent" for row in rewrites),
        enclitic_count=sum(row.rule == "enclitic" for row in rewrites),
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
        "# Italian Inherently Pronominal Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a local",
        "public-domain Italian novel. The producer's *-si* rule rewrites an",
        "inherently pronominal verb on the closed list (ADR 0186 section 3) when it",
        "carries a reflexive clitic dependent or enclitic; the raw lemma and the",
        "source text stay untouched.",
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
        f"| Recovery events (*-si* headword tokens) | {measurement.recovery_count} |",
        f"| … of which the canonical lemma changed (actual rewrites) "
        f"| {measurement.lemma_change_count} |",
        f"| Rewrites matched to a reflexive dependent | {measurement.dependent_count} |",
        f"| Rewrites matched to an enclitic | {measurement.enclitic_count} |",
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
            "list's *-si* headwords; an actual rewrite moves the canonical lemma away",
            "from the analyzer's raw lemma, before any producer repair. Only actual",
            "rewrites are counted by rule and reviewed here. The sample is",
            "deterministic: one occurrence of every recovered surface, then rows in",
            "document order up to the cap. Precision counts a wrong identity (a word",
            "that is not the verb's dictionary headword), not a morphological",
            "misfire. Verdicts are bound to the",
            "sample SHA-256 and one occurrence, so a different input has no reviewed",
            "rows and this report makes no precision claim.",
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
            "## Headwords",
            "",
            "| *-si* headword | Recoveries |",
            "| --- | ---: |",
        ]
    )
    lines.extend(f"| `{headword}` | {count} |" for headword, count in measurement.headword_counts)
    lines.extend(
        [
            "",
            "## Changed Lemma Pairs",
            "",
            "| Raw lemma | Recovered lemma | Occurrences |",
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
            "whether a reflexive clitic dependent or an enclitic produced it, and",
            "`placement` and `signature` are the shared clitic reading that matched.",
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
            id="italian-pronominal-measurement",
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

"""Run the German Adjectival-noun recovery precision measurement and write its report."""

from __future__ import annotations

import hashlib
import json
import sys
from collections import Counter
from dataclasses import dataclass
from pathlib import Path
from types import SimpleNamespace
from typing import Any

from mouseion_nlp import Producer, SourceDocument
from mouseion_nlp.precision_evidence import assess_precision
from mouseion_nlp.producer import (
    GERMAN_ADJECTIVAL_NOUN_COLLISIONS,
    recovered_adjectival_noun_lemma,
)

GUTENBERG_KEY = "gutenberg"
SENTENCES_KEY = "sentences"
GUTENBERG_LABEL = "Die Judenbuche"
GUTENBERG_TITLE = "Die Judenbuche — Annette von Droste-Hülshoff"
GUTENBERG_URL = "https://www.gutenberg.org/ebooks/45798"
SENTENCES_LABEL = "Hand-written"
SENTENCES_TITLE = "Hand-written sentences from #3578"
SENTENCES_URL = "https://github.com/justin-hayes/mouseion/issues/3578"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_german_adjectival_noun_recovery.py"
)
EXIT_OK = 0
EXIT_SKIPPED = 3


@dataclass(frozen=True)
class Sample:
    """One committed measurement input and how the report names it."""

    key: str
    label: str
    title: str
    url: str
    path: Path
    text: str

    @property
    def sha256(self) -> str:
        """Return the SHA-256 of the sample text as committed."""
        return hashlib.sha256(self.text.encode("utf-8")).hexdigest()


@dataclass(frozen=True)
class MovedToken:
    """One token the reviewed table moved, with its complete sentence context."""

    source: str
    sentence_number: int
    token_ordinal: int
    sentence: str
    surface: str
    raw_lemma: str
    noun_lemma: str
    adjectival_lemma: str
    expected_lemma: str | None
    determiner: str

    @property
    def key(self) -> tuple[str, int, int]:
        return (self.source, self.sentence_number, self.token_ordinal)

    @property
    def unexpected(self) -> bool:
        """Return whether the learner-visible lemma is not the one the rule expects."""
        return self.adjectival_lemma != self.expected_lemma


@dataclass(frozen=True)
class SourceMeasurement:
    """Deterministic counts and rows extracted from one normalized corpus."""

    key: str
    label: str
    title: str
    url: str
    sha256: str
    sentence_count: int
    token_count: int
    moves: tuple[MovedToken, ...]
    left_counts: tuple[tuple[str, int], ...]


@dataclass(frozen=True)
class Measurement:
    """The measurements of every committed sample."""

    sources: tuple[SourceMeasurement, ...]


@dataclass(frozen=True)
class Judgement:
    """The hand-checked verdict for one moved token."""

    source: str
    sentence_number: int
    token_ordinal: int
    surface: str
    raw_lemma: str
    noun_lemma: str
    adjectival_lemma: str
    correct: bool

    @property
    def key(self) -> tuple[str, int, int]:
        return (self.source, self.sentence_number, self.token_ordinal)

    def matches(self, move: MovedToken) -> bool:
        """Return whether the label describes this complete observed move."""
        return (
            self.key == move.key
            and self.surface == move.surface
            and self.raw_lemma == move.raw_lemma
            and self.noun_lemma == move.noun_lemma
            and self.adjectival_lemma == move.adjectival_lemma
        )


@dataclass(frozen=True)
class CrossCheck:
    """Counts only from the maintainer's read of the live Book analysis."""

    analysis_run: str
    measured_at: str
    sentence_count: int
    token_count: int
    moved: tuple[tuple[str, int], ...]
    left: tuple[tuple[str, int], ...]
    evidence_adjectival: tuple[tuple[str, int], ...]
    evidence_real_noun: tuple[tuple[str, int], ...]


@dataclass(frozen=True)
class PinnedEvidence:
    """The committed hand labels and the maintainer's cross-check counts."""

    judgements: tuple[Judgement, ...]
    cross_check: CrossCheck


@dataclass(frozen=True)
class ReportProvenance:
    """The tooling details rendered into a measurement report."""

    stanza_version: str
    generator_command: str


@dataclass(frozen=True)
class _Statistics:
    """Counts derived from the measurement and its hand labels."""

    sentence_count: int
    token_count: int
    moved_count: int
    correct_count: int
    wrong_count: int
    unjudged_count: int
    unexpected_count: int
    left: tuple[tuple[str, int], ...]
    labelled_moves: tuple[tuple[SourceMeasurement, MovedToken, Judgement | None], ...]


def measure(corpus: Any, sample: Sample) -> SourceMeasurement:
    """Measure one normalized corpus artifact against the reviewed table."""
    moves: list[MovedToken] = []
    left: Counter[str] = Counter()
    token_count = 0

    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tokens = list(sentence.tokens)
        token_count += len(tokens)
        analyzed = [
            SimpleNamespace(
                surface=token.surface,
                pos=token.pos,
                canonical_lemma=Producer._canonical_lemma("de", token.raw_lemma),
            )
            for token in tokens
        ]
        for token_ordinal, token in enumerate(tokens):
            analyzed_token = analyzed[token_ordinal]
            noun_lemma = analyzed_token.canonical_lemma
            if analyzed_token.pos != "NOUN" or noun_lemma not in GERMAN_ADJECTIVAL_NOUN_COLLISIONS:
                continue
            expected = recovered_adjectival_noun_lemma(analyzed, token_ordinal)
            # Count a rewrite of the noun's own lemma as a move even when the
            # destination is not the Adjectival noun: the rule is not allowed
            # to hide an unexpected rewrite by calling it "left".
            if token.canonical_lemma == noun_lemma:
                left[noun_lemma] += 1
                continue
            moves.append(
                MovedToken(
                    source=sample.key,
                    sentence_number=sentence_number,
                    token_ordinal=token_ordinal,
                    sentence=" ".join(sentence.text.split()),
                    surface=token.surface,
                    raw_lemma=token.raw_lemma,
                    noun_lemma=noun_lemma,
                    adjectival_lemma=token.canonical_lemma,
                    expected_lemma=expected,
                    determiner=(
                        tokens[token_ordinal - 1].surface
                        if token_ordinal and tokens[token_ordinal - 1].pos == "DET"
                        else ""
                    ),
                )
            )

    return SourceMeasurement(
        key=sample.key,
        label=sample.label,
        title=sample.title,
        url=sample.url,
        sha256=sample.sha256,
        sentence_count=len(corpus.sentences),
        token_count=token_count,
        moves=tuple(moves),
        left_counts=tuple(sorted(left.items())),
    )


def load_evidence(path: Path, samples: tuple[Sample, ...]) -> PinnedEvidence:
    """Load the committed labels, refusing samples that changed since they were made."""
    data = json.loads(path.read_text(encoding="utf-8"))
    recorded = data["sample_sha256"]
    for sample in samples:
        actual = sample.sha256
        if recorded.get(sample.key) != actual:
            raise ValueError(
                f"{sample.path}: sample changed since the labels were made "
                f"(expected {recorded.get(sample.key)}, found {actual})"
            )
    cross = data["cross_check"]
    return PinnedEvidence(
        judgements=tuple(
            Judgement(
                source=row["source"],
                sentence_number=row["sentence"],
                token_ordinal=row["token"],
                surface=row["surface"],
                raw_lemma=row["raw_lemma"],
                noun_lemma=row["noun"],
                adjectival_lemma=row["adjectival"],
                correct=row["correct"],
            )
            for row in data["judgements"]
        ),
        cross_check=CrossCheck(
            analysis_run=cross["analysis_run"],
            measured_at=cross["measured_at"],
            sentence_count=cross["sentences"],
            token_count=cross["tokens"],
            moved=tuple(sorted(cross["moved"].items())),
            left=tuple(sorted(cross["left"].items())),
            evidence_adjectival=tuple(sorted(cross["evidence_adjectival"].items())),
            evidence_real_noun=tuple(sorted(cross["evidence_real_noun"].items())),
        ),
    )


def _statistics(measurement: Measurement, evidence: PinnedEvidence) -> _Statistics:
    """Join the measurement to its labels, refusing stale or mismatched labels."""
    by_key = {judgement.key: judgement for judgement in evidence.judgements}
    move_keys = {move.key for source in measurement.sources for move in source.moves}
    for pinned in evidence.judgements:
        if pinned.key not in move_keys:
            raise ValueError(f"label for {pinned.key} ({pinned.surface}) matches no observed move")
    labelled_moves: list[tuple[SourceMeasurement, MovedToken, Judgement | None]] = []
    for source in measurement.sources:
        for move in source.moves:
            judgement = by_key.get(move.key)
            if judgement is not None and not judgement.matches(move):
                raise ValueError(
                    f"label for {judgement.key} does not match the observed move: "
                    f"label has {judgement.surface!r} {judgement.raw_lemma!r} "
                    f"{judgement.noun_lemma!r} -> {judgement.adjectival_lemma!r}, "
                    f"measured {move.surface!r} {move.raw_lemma!r} "
                    f"{move.noun_lemma!r} -> {move.adjectival_lemma!r}"
                )
            labelled_moves.append((source, move, judgement))
    left: Counter[str] = Counter()
    for source in measurement.sources:
        left.update(dict(source.left_counts))
    return _Statistics(
        sentence_count=sum(source.sentence_count for source in measurement.sources),
        token_count=sum(source.token_count for source in measurement.sources),
        moved_count=len(labelled_moves),
        correct_count=sum(
            1
            for _, move, judgement in labelled_moves
            if not move.unexpected and judgement is not None and judgement.correct
        ),
        wrong_count=sum(
            1
            for _, move, judgement in labelled_moves
            if move.unexpected or (judgement is not None and not judgement.correct)
        ),
        unjudged_count=sum(
            1 for _, move, judgement in labelled_moves if judgement is None and not move.unexpected
        ),
        unexpected_count=sum(1 for _, move, _ in labelled_moves if move.unexpected),
        left=tuple(sorted(left.items())),
        labelled_moves=tuple(labelled_moves),
    )


def render_report(
    measurement: Measurement,
    provenance: ReportProvenance,
    evidence: PinnedEvidence,
) -> str:
    """Render the committed Markdown evidence report."""
    statistics = _statistics(measurement, evidence)
    lines = [
        "# German Adjectival-Noun Recovery Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a",
        "committed public-domain German prose sample and the hand-written",
        "sentences from #3578. It measures the collision recovery of",
        "[ADR 0172](../adr/0172-german-adjectival-nouns.md) decision 5: a token",
        "moves from a colliding noun's lemma to the Adjectival noun's lemma only",
        "when its surface and the determiner before it rule out every reading as",
        "that noun. The bar is zero wrong moves; missed recoveries are acceptable.",
        "",
    ]
    lines.extend(_provenance_lines(measurement, provenance))
    lines.extend(_method_lines())
    lines.extend(_counts_lines(measurement, statistics))
    lines.extend(_moves_lines(statistics))
    lines.extend(_left_lines(statistics))
    lines.extend(_cross_check_lines(evidence.cross_check))
    lines.extend(_notes_lines())
    return "\n".join(lines)


def _provenance_lines(
    measurement: Measurement,
    provenance: ReportProvenance,
) -> list[str]:
    lines = [
        "## Provenance",
        "",
    ]
    for source in measurement.sources:
        lines.append(f"- Source: [{source.title}]({source.url})")
        lines.append(f"- Sample SHA-256 (`{source.key}`): `{source.sha256}`")
    lines.extend(
        [
            f"- Stanza version: `{provenance.stanza_version}`",
            f"- Regenerate: `{provenance.generator_command}`",
            "- An unavailable Stanza German model causes the generator to print `SKIP`, exit with status 3, and write no report; this committed report is left unchanged.",
            "",
        ]
    )
    return lines


def _method_lines() -> list[str]:
    return [
        "## Method",
        "",
        "The producer runs German analysis, then the reviewed collision table",
        "and determiner readings decide each `NOUN` token whose canonical lemma",
        "is a reviewed noun. A token moves only when no reading of its surface as",
        "that noun survives the determiner before it. The surface must also be a",
        "weak or strong form of the Adjectival noun, and a German noun is",
        "capitalized, so a lowercase word the analyzer tagged `NOUN` (an",
        "attributive adjective with its noun elided) stays on its lemma.",
        "",
        "Every move below was read in its complete sentence and labelled by hand.",
        "A precision percentage is claimed only when at least 15 moves are reviewed",
        "and every listed noun has a reviewed move; otherwise the report states",
        "insufficient sample and the count or lemmas that fell short.",
        "",
    ]


def _counts_lines(measurement: Measurement, statistics: _Statistics) -> list[str]:
    reviewed_moves = [
        move
        for _, move, judgement in statistics.labelled_moves
        if judgement is not None or move.unexpected
    ]
    sample = assess_precision(
        len(reviewed_moves),
        statistics.wrong_count,
        listed_lemmas=tuple(sorted(GERMAN_ADJECTIVAL_NOUN_COLLISIONS)),
        reviewed_lemmas=(move.noun_lemma for move in reviewed_moves),
    )
    lines = [
        "## Counts",
        "",
        "| Measure | Count |",
        "| --- | ---: |",
        f"| Sentences | {statistics.sentence_count} |",
        f"| Tokens | {statistics.token_count} |",
        f"| Moved tokens | {statistics.moved_count} |",
        f"| Moved tokens correct | {statistics.correct_count} |",
        f"| Moved tokens wrong | {statistics.wrong_count} |",
        f"| Moved tokens without a label | {statistics.unjudged_count} |",
        f"| Moved tokens to an unexpected lemma | {statistics.unexpected_count} |",
        f"| Reviewed rewrites | {len(reviewed_moves)} |",
        f"| Precision on the reviewed rows | {sample.cell()} |",
    ]
    lines.extend(f"| Tokens left on `{lemma}` | {count} |" for lemma, count in statistics.left)
    lines.extend(
        [
            "",
            "| Sample | Sentences | Tokens | Moved | Left on `arm` | Left on `reich` |",
            "| --- | ---: | ---: | ---: | ---: | ---: |",
        ]
    )
    for source in measurement.sources:
        left = dict(source.left_counts)
        lines.append(
            f"| {source.label} | {source.sentence_count} | {source.token_count} | "
            f"{len(source.moves)} | {left.get('arm', 0)} | {left.get('reich', 0)} |"
        )
    lines.append("")
    return lines


def _moves_lines(statistics: _Statistics) -> list[str]:
    lines = [
        "## Moved Tokens",
        "",
        "Each row contains the complete Stanza sentence context and the hand",
        "label. A label is not an assertion by the measurement; it awaits human",
        "confirmation.",
        "",
        "| Sample | Sentence | Surface | Noun -> Adjectival | Determiner | Label | Full sentence context |",
        "| --- | ---: | --- | --- | --- | --- | --- |",
    ]
    if not statistics.labelled_moves:
        lines.append("| — | — | — | — | — | — | No moved tokens. |")
    for source, move, judgement in statistics.labelled_moves:
        if move.unexpected:
            label = "wrong (unexpected rewrite)"
        elif judgement is None:
            label = "unjudged"
        else:
            label = "correct" if judgement.correct else "wrong"
        context = move.sentence.replace("|", "\\|")
        lines.append(
            f"| {source.label} | {move.sentence_number} | `{move.surface}` | "
            f"`{move.noun_lemma}` -> `{move.adjectival_lemma}` | "
            f"`{move.determiner}` | {label} | {context} |"
        )
    lines.append("")
    return lines


def _left_lines(statistics: _Statistics) -> list[str]:
    lines = [
        "## Tokens Left on the Noun",
        "",
        "| Noun lemma | Tokens left |",
        "| --- | ---: |",
    ]
    lines.extend(f"| `{lemma}` | {count} |" for lemma, count in statistics.left)
    lines.append("")
    return lines


def _cross_check_lines(cross: CrossCheck) -> list[str]:
    moved = dict(cross.moved)
    left = dict(cross.left)
    adjectival = dict(cross.evidence_adjectival)
    real_noun = dict(cross.evidence_real_noun)
    lines = [
        "## Local *Der ferne Spiegel* Cross-check",
        "",
        "A maintainer ran the reviewed table and determiner rule over the stored",
        f"`corpus_tokens` of analysis run `{cross.analysis_run}`",
        f"({cross.token_count:,} tokens, {cross.sentence_count:,} sentences) with a",
        f"read-only connection on {cross.measured_at}. Only counts are recorded here;",
        "no Book text is copied into this report or the repository.",
        "",
        "| Noun | Moved to Adjectival | Left on the noun | Evidence: Adjectival noun | Evidence: real noun |",
        "| --- | ---: | ---: | ---: | ---: |",
    ]
    for noun in sorted(set(moved) | set(left)):
        lines.append(
            f"| `{noun}` | {moved.get(noun, 0)} | {left.get(noun, 0)} | "
            f"{adjectival.get(noun, 0)} | {real_noun.get(noun, 0)} |"
        )
    lines.extend(
        [
            "",
            "- The 38 `arm` and 15 `reich` moves were judged token by token, not",
            "  from the totals: the collision evidence read every token of those",
            "  lemmas in its sentence and labelled it Adjectival noun, real noun,",
            "  or *Other*, and the maintainer checked each moved token against",
            "  that label. The zero-wrong claim on real prose rests on those",
            "  per-token labels.",
            "- The cross-check totals count every token of the lemma, including",
            "  the tokens the collision evidence puts in its *Other* column.",
            "  `arm` has four (three lowercase attributive adjectives and one",
            "  *Arme* for *Armee*) and `reich` has two (adjectives tagged",
            "  `NOUN`). Those explain the totals: `arm` 38 + 53 = 91 against",
            "  60 + 27 = 87, and `reich` 15 + 57 = 72 against 20 + 50 = 70. The",
            "  rule leaves all six on the noun.",
            f"- `arm`: {moved.get('arm', 0)} of {adjectival.get('arm', 0)} hand-labelled",
            "  *the poor* tokens moved. Those left are missed recoveries: the",
            "  dative plural `den Armen` stays with the analyzer, superlatives",
            "  such as *Ärmsten* are not in the table, and a token with no",
            "  determiner before it stays undecided.",
            f"- `reich`: {moved.get('reich', 0)} of {adjectival.get('reich', 0)}",
            "  hand-labelled *the rich* tokens moved. Those left are the dative",
            "  plural `den Reichen` and tokens with no determiner before them.",
            "- On the maintainer's read, no moved token is one the evidence labels",
            "  a real noun: the determiner ruling out every noun reading excludes",
            "  *das Reich* and *der Arm*.",
            "- The ticket expected about 20 *the rich* and 45 *the poor* tokens to",
            f"  move. The rule moves {moved.get('reich', 0)} and {moved.get('arm', 0)};",
            "  the difference is missed recoveries, not wrong moves.",
            "- The first cross-check found one wrong move: a lowercase attributive",
            "  adjective the analyzer tagged `NOUN` was moved. German capitalizes a",
            "  noun, so the rule now requires a capitalized surface and the token",
            "  stays on its lemma. No table row was removed; the measurement was",
            "  rerun.",
            "- The first cross-check, before that guard, moved 39 `arm` tokens,",
            "  including the wrong one. The committed run moves 38, and that token",
            "  stays on `arm`.",
            "",
        ]
    )
    return lines


def _notes_lines() -> list[str]:
    return [
        "## Limits",
        "",
        "- The Gutenberg excerpt yields no recovered tokens on its own; its role",
        "  is to show that the rule leaves its colliding noun tokens alone. The",
        "  positive cases come from the hand-written sentences and the local",
        "  cross-check.",
        "- The worked example *Ein Armer bittet.* does not appear as a move:",
        "  real Stanza tags *Armer* as `NOUN` with raw lemma *Armer* and",
        "  canonical lemma `armer`, the Adjectival noun itself, so the token",
        "  never reaches the rule as the colliding noun `arm`.",
        "- The cross-check counts are a hand-recorded maintainer claim over the",
        "  live Book; no committed query or script regenerates them. They are",
        "  evidence, not a CI gate. A re-analysis under normalization version 14",
        "  would be expected to move the same tokens, but the stored run predates",
        "  it, so the rule is applied to its tokens rather than run through",
        "  `analyze` over the copyrighted Book.",
        "- The hand labels are one reader's judgement and await human",
        "  confirmation.",
        "",
    ]


def run(
    gutenberg_path: Path,
    sentences_path: Path,
    evidence_path: Path,
    output_path: Path,
) -> int:
    """Measure the two samples and write the report, or skip when the model is absent."""
    samples = (
        Sample(
            key=GUTENBERG_KEY,
            label=GUTENBERG_LABEL,
            title=GUTENBERG_TITLE,
            url=GUTENBERG_URL,
            path=gutenberg_path,
            text=gutenberg_path.read_text(encoding="utf-8"),
        ),
        Sample(
            key=SENTENCES_KEY,
            label=SENTENCES_LABEL,
            title=SENTENCES_TITLE,
            url=SENTENCES_URL,
            path=sentences_path,
            text=sentences_path.read_text(encoding="utf-8"),
        ),
    )
    producer = Producer()
    try:
        producer.warmup("de")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: German Stanza model unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    evidence = load_evidence(evidence_path, samples)
    measurement = Measurement(
        sources=tuple(
            measure(
                producer.analyze(
                    sample.text,
                    "de",
                    SourceDocument(
                        id=sample.key,
                        source_identifier=sample.url,
                        title=sample.title,
                    ),
                ),
                sample,
            )
            for sample in samples
        )
    )
    report = render_report(
        measurement,
        ReportProvenance(
            stanza_version=producer.model_version("de"),
            generator_command=GENERATOR_COMMAND,
        ),
        evidence,
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

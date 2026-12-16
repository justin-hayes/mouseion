"""Measurement helpers for German separable-verb reattachment evidence."""

from __future__ import annotations

from collections import Counter
from dataclasses import dataclass, field
from typing import Any

from .precision_evidence import assess_precision
from .producer import Producer, is_reattachable_particle, recovered_advmod_particles

# These prefixes have common non-particle uses in ordinary prose. They are not
# rejected by the producer, but are called out for a human review of the sample.
DEBATABLE_PREFIXES = frozenset(
    {
        "durch",
        "gegen",
        "hinter",
        "über",
        "um",
        "unter",
        "vor",
        "wieder",
    }
)


@dataclass(frozen=True)
class Reattachment:
    """One changed verb token and its complete sentence context."""

    sentence_number: int
    sentence: str
    particles: tuple[str, ...]
    raw_lemma: str
    full_lemma: str
    review_flag: str


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from one normalized corpus."""

    sentence_count: int
    token_count: int
    reattachment_count: int
    accepted_particle_count: int
    skipped_particle_count: int
    advmod_recovery_count: int
    prefix_counts: tuple[tuple[str, int], ...]
    lemma_pairs: tuple[tuple[str, str, int], ...]
    spot_checks: tuple[Reattachment, ...]
    reviewed_rows: int = 0
    reviewed_false_positives: int = 0


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring one corpus."""

    prefix_counts: Counter[str] = field(default_factory=Counter)
    lemma_pairs: Counter[tuple[str, str]] = field(default_factory=Counter)
    spot_checks: list[Reattachment] = field(default_factory=list)
    reattachment_count: int = 0
    accepted_particle_count: int = 0
    skipped_particle_count: int = 0
    advmod_recovery_count: int = 0
    token_count: int = 0


def measure(corpus: Any) -> Measurement:
    """Measure producer reattachments in a normalized corpus artifact."""
    tally = _Tally()

    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        tokens = list(sentence.tokens)
        tally.token_count += len(tokens)
        for verb_index, verb in enumerate(tokens):
            if verb.pos == "VERB":
                _measure_verb(tally, sentence_number, sentence, tokens, verb_index)

    return Measurement(
        sentence_count=len(corpus.sentences),
        token_count=tally.token_count,
        reattachment_count=tally.reattachment_count,
        accepted_particle_count=tally.accepted_particle_count,
        skipped_particle_count=tally.skipped_particle_count,
        advmod_recovery_count=tally.advmod_recovery_count,
        prefix_counts=tuple(sorted(tally.prefix_counts.items())),
        lemma_pairs=tuple(
            (raw_lemma, full_lemma, count)
            for (raw_lemma, full_lemma), count in sorted(tally.lemma_pairs.items())
        ),
        spot_checks=tuple(tally.spot_checks),
        reviewed_rows=len(tally.spot_checks),
    )


def _measure_verb(
    tally: _Tally,
    sentence_number: int,
    sentence: Any,
    tokens: list[Any],
    verb_index: int,
) -> None:
    """Add one verb's particle observations and reattachment to the tally."""
    verb = tokens[verb_index]
    particles = [
        token
        for token_index, token in enumerate(tokens)
        if token.head == verb_index
        and token.dependency == "compound:prt"
        and token_index != verb_index
    ]
    accepted = [
        token
        for token_index, token in enumerate(tokens)
        if token in particles and is_reattachable_particle(tokens, verb_index, token_index)
    ]
    tally.skipped_particle_count += len(particles) - len(accepted)
    recoveries = _advmod_recoveries(tokens, verb_index, verb)
    tally.advmod_recovery_count += len(recoveries)
    if not accepted and not recoveries:
        return

    tally.accepted_particle_count += len(accepted)
    for particle in accepted:
        tally.prefix_counts[particle.surface.casefold()] += 1

    normalized_raw = Producer._canonical_lemma("de", verb.raw_lemma)
    if verb.canonical_lemma == normalized_raw:
        return

    tally.reattachment_count += 1
    tally.lemma_pairs[(verb.raw_lemma, verb.canonical_lemma)] += 1
    sentence_text = " ".join(sentence.text.split())
    if accepted:
        tally.spot_checks.append(
            Reattachment(
                sentence_number=sentence_number,
                sentence=sentence_text,
                particles=tuple(token.surface for token in accepted),
                raw_lemma=verb.raw_lemma,
                full_lemma=verb.canonical_lemma,
                review_flag=_accepted_review_flag(tokens, verb_index, accepted),
            )
        )
    for particle in recoveries:
        tally.spot_checks.append(
            Reattachment(
                sentence_number=sentence_number,
                sentence=sentence_text,
                particles=(particle.surface,),
                raw_lemma=verb.raw_lemma,
                full_lemma=verb.canonical_lemma,
                review_flag="advmod-recovered",
            )
        )


def _accepted_review_flag(tokens: list[Any], verb_index: int, accepted: list[Any]) -> str:
    """Flag a spot check as debatable for a debatable prefix or a distant particle."""
    accepted_ids = {id(token) for token in accepted}
    particle_distance = {
        id(token): abs(token_index - verb_index)
        for token_index, token in enumerate(tokens)
        if id(token) in accepted_ids
    }
    if any(
        token.surface.casefold() in DEBATABLE_PREFIXES or particle_distance[id(token)] > 8
        for token in accepted
    ):
        return "debatable"
    return ""


def _advmod_recoveries(tokens: list[Any], verb_index: int, verb: Any) -> list[Any]:
    """Return the ADV/advmod particles the producer actually recovered.

    The producer's own predicate decides whether a particle is eligible; the
    second check keeps a true adverb, or a particle the producer declined to
    reattach, out of the measurement.
    """
    base_lemma = Producer._canonical_lemma("de", verb.raw_lemma)
    return [
        token
        for token, full_lemma in recovered_advmod_particles(tokens, verb_index, base_lemma)
        if verb.canonical_lemma == Producer._canonical_lemma("de", full_lemma)
    ]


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
    accepted = measurement.accepted_particle_count
    skipped = measurement.skipped_particle_count
    observed = accepted + skipped + measurement.advmod_recovery_count
    review_rows = sum(row.review_flag == "debatable" for row in measurement.spot_checks)
    sample = assess_precision(
        measurement.reviewed_rows,
        measurement.reviewed_false_positives,
    )

    lines = [
        "# German Separable-Verb Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer over a",
        "committed public-domain German prose sample. The producer's closed",
        "prefix guard accepts a particle only when its surface is in the curated",
        "German separable-prefix set.",
        "",
        "## Provenance",
        "",
        f"- Source: [{provenance.source_title}]({provenance.source_url})",
        f"- Sample SHA-256: `{provenance.source_sha256}`",
        f"- Stanza version: `{provenance.stanza_version}`",
        f"- Regenerate: `{provenance.generator_command}`",
        "- An unavailable Stanza German model causes the generator to print `SKIP`, exit with status 3, and write no report; this committed report is left unchanged.",
        "",
        "## Counts",
        "",
        "| Measure | Count |",
        "| --- | ---: |",
        f"| Sentences | {measurement.sentence_count} |",
        f"| Tokens | {measurement.token_count} |",
        f"| Reattachment events (changed verb tokens) | {measurement.reattachment_count} |",
        f"| Accepted particle observations | {accepted} |",
        f"| Skipped particle observations | {skipped} |",
        f"| ADVMod particle recoveries | {measurement.advmod_recovery_count} |",
        f"| Particle observations reviewed by the guard | {observed} |",
        f"| Spot-check rows flagged debatable | {review_rows} |",
        f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
        f"| Identity false positives in the reviewed rows | {measurement.reviewed_false_positives} |",
        f"| Precision on the reviewed rows | {sample.cell()} |",
        "",
        "`Skipped particle observations` are `compound:prt` dependents whose",
        "surface was not in the curated prefix set. `ADVMod particle recoveries`",
        "are ADV/advmod particles reattached through the explicit, reviewed",
        "particle-and-verb evidence table; each is also a reattachment event and",
        "appears in the spot checks. The reattachment count is the number of verb",
        "tokens whose canonical lemma changed; a verb with multiple accepted",
        "particles still counts as one event.",
        "",
        "## Prefix Breakdown",
        "",
        "| Prefix | Accepted observations |",
        "| --- | ---: |",
    ]
    lines.extend(f"| `{prefix}` | {count} |" for prefix, count in measurement.prefix_counts)
    lines.extend(
        [
            "",
            "## Reattached Lemma Pairs",
            "",
            "| Base lemma | Full lemma | Occurrences |",
            "| --- | --- | ---: |",
        ]
    )
    lines.extend(
        f"| `{raw_lemma}` | `{full_lemma}` | {count} |"
        for raw_lemma, full_lemma, count in measurement.lemma_pairs
    )
    lines.extend(
        [
            "",
            "## Spot Checks",
            "",
            "Each row contains the complete Stanza sentence context. `debatable`",
            "flags prefixes with frequent non-particle uses or long-distance",
            "attachments; `advmod-recovered` marks an ADV/advmod particle",
            "reattached through the explicit evidence table. Blank flags are not an",
            "assertion that the row is correct.",
            "Reviewers can determine the false-positive rate by judging these rows",
            "and counting any false positives against the reattachment-event count.",
            "A precision percentage is claimed only when at least 15 rewrites are",
            "reviewed; otherwise the report states insufficient sample and the count",
            "that fell short.",
            "",
            "| Sentence | Particles | Base -> full lemma | Review flag | Full sentence context |",
            "| ---: | --- | --- | --- | --- |",
        ]
    )
    for row in measurement.spot_checks:
        context = row.sentence.replace("|", "\\|")
        particles = ", ".join(row.particles)
        lines.append(
            f"| {row.sentence_number} | `{particles}` | `{row.raw_lemma}` -> `{row.full_lemma}` | "
            f"{row.review_flag} | {context} |"
        )
    lines.append("")
    return "\n".join(lines)

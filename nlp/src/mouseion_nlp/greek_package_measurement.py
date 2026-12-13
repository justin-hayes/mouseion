"""Measure Modern Greek part-of-speech and lemma packages on the golden corpus.

The measurement replays the committed Greek golden corpus through the real
``Producer`` four times. The first run is the product configuration
(``pos: gdt_nocharlm``, ``lemma: gdt_nocharlm``); each other run changes one
Stanza package, or both, to the manifest's alternative:

- ``pos: gdt_greek-bert`` with the product lemma package;
- ``lemma: gud_nocharlm`` with the product POS package;
- both alternatives together.

Every other processor, model, pretrain path and post-processing step is
identical, so a difference is attributable to the named package. The reference
is the corpus's reviewed label on each target (``pos`` and ``lemma``); the
``baseline_*`` fields document the pinned model's output and are never measured.

This is evidence only. Nothing here changes ``_LANGUAGE_MODEL_CONFIGS``; the
report is generated before a deliberate package switch, never as part of it.
"""

from __future__ import annotations

import hashlib
import json
import os
import sys
from collections import Counter
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from functools import cache, partial
from pathlib import Path
from typing import Any

import stanza
from stanza import DownloadMethod
from stanza.resources.common import DEFAULT_MODEL_DIR

from mouseion_nlp import Producer
from mouseion_nlp.model_config import (
    GREEK_BERT_MODEL,
    model_config_for_language,
    stanza_pretrain_path,
)

DEFAULT_CORPUS = Path("nlp/tests/testdata/greek_golden_corpus.json")
DEFAULT_OUTPUT = Path("doc/evidence/greek-package-measurement.md")
GENERATOR_COMMAND = (
    "OMP_NUM_THREADS=4 STANZA_RESOURCES_DIR=.stanza_resources "
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_greek_packages.py"
)

CURRENT_POS_PACKAGE = "gdt_nocharlm"
VARIANT_POS_PACKAGE = "gdt_greek-bert"
CURRENT_LEMMA_PACKAGE = "gdt_nocharlm"
VARIANT_LEMMA_PACKAGE = "gud_nocharlm"

# The report labels for the two POS checkpoints, shared by the provisioning
# table and the size comparisons so they cannot drift apart.
CURRENT_POS_MODEL = f"pos {CURRENT_POS_PACKAGE}"
VARIANT_POS_MODEL = f"pos {VARIANT_POS_PACKAGE}"

# The model files that make up the provisioning cost. The pretrain and
# depparse checkpoints are shared by every combination; the depparse one is the
# Greek-BERT model the product already loads.
MODEL_FILES = {
    CURRENT_POS_MODEL: ("el", "pos", "gdt_nocharlm.pt"),
    VARIANT_POS_MODEL: ("el", "pos", "gdt_greek-bert.pt"),
    "lemma gdt_nocharlm": ("el", "lemma", "gdt_nocharlm.pt"),
    "lemma gud_nocharlm": ("el", "lemma", "gud_nocharlm.pt"),
    "pretrain conll17": ("el", "pretrain", "conll17.pt"),
    "depparse gdt_greek-bert": ("el", "depparse", "gdt_greek-bert.pt"),
}

EXIT_OK = 0
EXIT_SKIPPED = 3

# A package switch must earn its place: at least one percentage point on the
# axis it changes, with no regression on the other. This is the "a marginal
# score change does not justify a checkpoint, a fresh Book-evidence run and an
# identity bump" standard the Italian lemma-package report applied to +1.
SWITCH_THRESHOLD_PERCENT = 1.0


@dataclass(frozen=True)
class Combination:
    """One measured pairing of a POS package and a lemma package."""

    pos_package: str
    lemma_package: str

    @property
    def label(self) -> str:
        """Render the pairing for a report table."""
        return f"pos `{self.pos_package}`, lemma `{self.lemma_package}`"


CURRENT = Combination(CURRENT_POS_PACKAGE, CURRENT_LEMMA_PACKAGE)
POS_VARIANT = Combination(VARIANT_POS_PACKAGE, CURRENT_LEMMA_PACKAGE)
LEMMA_VARIANT = Combination(CURRENT_POS_PACKAGE, VARIANT_LEMMA_PACKAGE)
BOTH_VARIANT = Combination(VARIANT_POS_PACKAGE, VARIANT_LEMMA_PACKAGE)

COMBINATIONS = (CURRENT, POS_VARIANT, LEMMA_VARIANT, BOTH_VARIANT)


@dataclass(frozen=True)
class Word:
    """One emitted word, with the offsets the corpus spans are aligned against."""

    surface: str
    raw_lemma: str
    canonical_lemma: str
    pos: str
    start: int
    end: int


@dataclass(frozen=True)
class AnalyzedEntry:
    """One corpus string and the words one combination produced for it."""

    id: str
    category: str
    words: tuple[Word, ...]


@dataclass(frozen=True)
class Observation:
    """What one combination emitted for a corpus target."""

    pos: str | None
    raw_lemma: str | None
    canonical_lemma: str | None


@dataclass(frozen=True)
class TargetResult:
    """One corpus target measured under every combination."""

    id: str
    category: str
    form: str
    expected_lemma: str
    expected_pos: str
    pending_policy: bool
    observations: Mapping[Combination, Observation]

    def upos_match(self, combination: Combination) -> bool:
        """Return whether the combination's UPOS equals the reviewed UPOS."""
        return self.observations[combination].pos == self.expected_pos

    def lemma_match(self, combination: Combination) -> bool:
        """Return whether the combination's canonical lemma is the reviewed lemma."""
        return self.observations[combination].canonical_lemma == self.expected_lemma

    def changed(self, base: Combination, variant: Combination) -> bool:
        """Return whether the raw or canonical lemma differs between combinations."""
        base_observation = self.observations[base]
        variant_observation = self.observations[variant]
        return (
            _fold(base_observation.raw_lemma),
            _fold(base_observation.canonical_lemma),
        ) != (
            _fold(variant_observation.raw_lemma),
            _fold(variant_observation.canonical_lemma),
        )

    def canonical_changed(self, base: Combination, variant: Combination) -> bool:
        """Return whether the canonical lemma, the reviewed identity, differs."""
        return _fold(self.observations[base].canonical_lemma) != _fold(
            self.observations[variant].canonical_lemma
        )


@dataclass(frozen=True)
class Provisioning:
    """Stable inputs to the provisioning-cost section."""

    sizes: dict[str, int | None]
    checksums: tuple[tuple[str, str], ...] = ()
    pos_dependencies: tuple[str, ...] = ()
    lemma_dependencies: tuple[str, ...] = ()


@dataclass(frozen=True)
class ReportProvenance:
    """Inputs that identify the measured corpus, models and run."""

    corpus_path: Path
    corpus_description: str
    stanza_version: str
    provisioning: Provisioning
    boundaries_identical: bool
    cpu_threads: str = "unset"


def _fold(value: str | None) -> str | None:
    return value.casefold() if value is not None else None


def _first_word_at(words: Sequence[Word], start: int) -> Word | None:
    """Return the token whose span starts at ``start``, the one the gate asserts."""
    return next((word for word in words if word.start == start), None)


def _upos_matches(results: Sequence[TargetResult], combination: Combination) -> int:
    return sum(result.upos_match(combination) for result in results)


def _lemma_matches(results: Sequence[TargetResult], combination: Combination) -> int:
    return sum(result.lemma_match(combination) for result in results)


def _observations(
    by_combination: Mapping[Combination, Mapping[str, AnalyzedEntry]],
    entry_id: str,
    start: int,
) -> dict[Combination, Observation]:
    """Collect what every combination emitted for the token at ``start``."""
    observations = {}
    for combination in COMBINATIONS:
        word = _first_word_at(by_combination[combination][entry_id].words, start)
        observations[combination] = Observation(
            pos=word.pos if word is not None else None,
            raw_lemma=word.raw_lemma if word is not None else None,
            canonical_lemma=word.canonical_lemma if word is not None else None,
        )
    return observations


def _target_result(
    entry: dict[str, Any],
    target: dict[str, Any],
    by_combination: Mapping[Combination, Mapping[str, AnalyzedEntry]],
) -> TargetResult:
    """Build one target's result from every combination's observation."""
    return TargetResult(
        id=entry["id"],
        category=entry["category"],
        form=target["form"],
        expected_lemma=target["lemma"],
        expected_pos=target["pos"],
        pending_policy=bool(target.get("pending_policy")),
        observations=_observations(by_combination, entry["id"], target["span"][0]),
    )


def measure(
    corpus: Sequence[dict[str, Any]],
    analyzed: Mapping[Combination, Sequence[AnalyzedEntry]],
) -> list[TargetResult]:
    """Align every corpus target to every combination's words and compare labels."""
    by_combination = {
        combination: {entry.id: entry for entry in entries}
        for combination, entries in analyzed.items()
    }
    return [
        _target_result(entry, target, by_combination)
        for entry in corpus
        for sentence in entry["sentences"]
        for target in sentence.get("targets", [])
    ]


def analyze(producer: Producer, corpus: Sequence[dict[str, Any]]) -> list[AnalyzedEntry]:
    """Run one producer over every corpus string and flatten its words."""
    analyzed: list[AnalyzedEntry] = []
    for entry in corpus:
        artifact = producer.analyze(entry["text"], "el")
        words = tuple(
            Word(
                surface=token.surface,
                raw_lemma=token.raw_lemma,
                canonical_lemma=token.canonical_lemma,
                pos=token.pos,
                start=token.location.start_offset,
                end=token.location.end_offset,
            )
            for sentence in artifact.sentences
            for token in sentence.tokens
        )
        analyzed.append(AnalyzedEntry(id=entry["id"], category=entry["category"], words=words))
    return analyzed


def _same_boundaries(current: AnalyzedEntry, other: AnalyzedEntry) -> bool:
    return [(word.surface, word.start, word.end) for word in current.words] == [
        (word.surface, word.start, word.end) for word in other.words
    ]


def token_boundaries_match(analyzed: Mapping[Combination, Sequence[AnalyzedEntry]]) -> bool:
    """Return whether every combination segmented the corpus into identical tokens."""
    current = list(analyzed[CURRENT])
    if any(len(entries) != len(current) for entries in analyzed.values()):
        return False
    return all(
        _same_boundaries(current_entry, other_entry)
        for combination in COMBINATIONS
        for current_entry, other_entry in zip(current, analyzed[combination], strict=True)
    )


def _pipeline_for(language: str, *, combination: Combination) -> Any:
    """Build the product pipeline with only the named packages swapped.

    Mirrors ``producer._stanza_pipeline`` for Greek, including its pretrain-path
    override, so every processor and model path is identical and only the
    packages differ.
    """
    if language != "el":
        raise ValueError(f"the Greek package measurement only measures 'el', not {language!r}")
    config = model_config_for_language(language)
    if config.package is not None and not isinstance(config.package, Mapping):
        raise ValueError(
            f"language {language!r} names its package as a string; "
            "the package measurement needs a processor-to-package mapping"
        )
    package = dict(config.package or {})
    package["pos"] = combination.pos_package
    package["lemma"] = combination.lemma_package
    model_dir = os.getenv("STANZA_RESOURCES_DIR", DEFAULT_MODEL_DIR)
    kwargs: dict[str, Any] = {
        "lang": config.language,
        "model_dir": model_dir,
        "processors": config.processors,
        "download_method": DownloadMethod.NONE,
        "verbose": False,
        "package": package,
    }
    for processor, pretrain in (config.pretrain_dependencies or {}).items():
        kwargs[f"{processor}_pretrain_path"] = str(
            stanza_pretrain_path(model_dir, config.language, pretrain)
        )
    return stanza.Pipeline(**kwargs)


@cache
def _cached_pipeline(language: str, combination: Combination) -> Any:
    return _pipeline_for(language, combination=combination)


def model_sizes(model_dir: Path) -> dict[str, int | None]:
    sizes: dict[str, int | None] = {}
    for label, parts in MODEL_FILES.items():
        path = model_dir.joinpath(*parts)
        sizes[label] = path.stat().st_size if path.is_file() else None
    return sizes


def model_checksums(model_dir: Path) -> tuple[tuple[str, str], ...]:
    """Return the sha256 of every model file the report names, where present."""
    checksums = []
    for label, parts in MODEL_FILES.items():
        path = model_dir.joinpath(*parts)
        if path.is_file():
            with path.open("rb") as handle:
                checksums.append((label, hashlib.file_digest(handle, "sha256").hexdigest()))
    return tuple(checksums)


def declared_dependencies(model_dir: Path, processor: str, package: str) -> tuple[str, ...]:
    """Read one package's declared dependencies from the Stanza manifest."""
    manifest = model_dir / "resources.json"
    if not manifest.is_file():
        return ()
    resources = json.loads(manifest.read_text(encoding="utf-8"))
    entry = resources.get("el", {}).get(processor, {}).get(package, {})
    return tuple(
        f"{dependency.get('model')}/{dependency.get('package')}"
        for dependency in entry.get("dependencies", [])
    )


def _percent(count: int, total: int) -> str:
    return f"{count} ({100 * count / total:.1f}%)" if total else f"{count}"


def _format(value: str | None) -> str:
    return f"`{value}`" if value is not None else "—"


def _outcome(current: bool, variant: bool) -> str:
    if variant and not current:
        return "**fixed**"
    if current and not variant:
        return "**broken**"
    if current:
        return "same (match)"
    return "same (miss)"


def _label_outcome(current: bool, variant: bool) -> str:
    if current and variant:
        return "same (match)"
    if variant:
        return "**fixed**"
    if current:
        return "**broken**"
    return "changed (both miss)"


def _summary_table(results: Sequence[TargetResult]) -> str:
    total = len(results)
    lines = [
        "| Combination | UPOS matches | Lemma matches |",
        "| --- | ---: | ---: |",
    ]
    for combination in COMBINATIONS:
        label = combination.label + (" (current)" if combination == CURRENT else "")
        lines.append(
            f"| {label} | {_percent(_upos_matches(results, combination), total)} | "
            f"{_percent(_lemma_matches(results, combination), total)} |"
        )
    return "\n".join(lines)


def _upos_changes(results: Sequence[TargetResult], base: Combination, variant: Combination) -> str:
    changed = [
        result
        for result in results
        if result.observations[base].pos != result.observations[variant].pos
    ]
    lines = [
        "| Target id | Form | Reviewed UPOS | "
        f"`{base.pos_package}` UPOS | `{variant.pos_package}` UPOS | Outcome |",
        "| --- | --- | --- | --- | --- | --- |",
    ]
    if not changed:
        lines.append("| — | — | — | — | — | no target's UPOS changes |")
        return "\n".join(lines)
    for result in changed:
        lines.append(
            f"| {result.id} | `{result.form}` | `{result.expected_pos}` | "
            f"{_format(result.observations[base].pos)} | "
            f"{_format(result.observations[variant].pos)} | "
            f"{_label_outcome(result.upos_match(base), result.upos_match(variant))} |"
        )
    return "\n".join(lines)


def _lemma_changes(
    results: Sequence[TargetResult],
    base: Combination,
    variant: Combination,
    base_label: str,
    variant_label: str,
) -> str:
    changed = [result for result in results if result.canonical_changed(base, variant)]
    lines = [
        "| Target id | Form | Reviewed lemma | "
        f"`{base_label}` lemma | `{variant_label}` lemma | Outcome |",
        "| --- | --- | --- | --- | --- | --- |",
    ]
    if not changed:
        lines.append("| — | — | — | — | — | no target's lemma changes |")
        return "\n".join(lines)
    for result in changed:
        lines.append(
            f"| {result.id} | `{result.form}` | `{result.expected_lemma}` | "
            f"{_format(result.observations[base].canonical_lemma)} | "
            f"{_format(result.observations[variant].canonical_lemma)} | "
            f"{_label_outcome(result.lemma_match(base), result.lemma_match(variant))} |"
        )
    return "\n".join(lines)


def _category_table(results: Sequence[TargetResult]) -> str:
    categories = list(dict.fromkeys(result.category for result in results))
    lines = [
        "| Category | Targets | UPOS `gdt_nocharlm` | UPOS `gdt_greek-bert` | "
        "Lemma `gdt_nocharlm` | Lemma `gud_nocharlm` |",
        "| --- | ---: | ---: | ---: | ---: | ---: |",
    ]
    for category in categories:
        rows = [result for result in results if result.category == category]
        lines.append(
            f"| {category} | {len(rows)} | "
            f"{_upos_matches(rows, CURRENT)} | {_upos_matches(rows, POS_VARIANT)} | "
            f"{_lemma_matches(rows, CURRENT)} | {_lemma_matches(rows, LEMMA_VARIANT)} |"
        )
    return "\n".join(lines)


def _all_targets_table(results: Sequence[TargetResult]) -> str:
    lines = [
        "| Target id | Form | Reviewed | Current | POS variant | Lemma variant | Both variant | Policy |",
        "| --- | --- | --- | --- | --- | --- | --- | --- |",
    ]
    for result in results:
        cells = " | ".join(
            f"{_format(result.observations[combination].pos)} "
            f"{_format(result.observations[combination].canonical_lemma)}"
            for combination in COMBINATIONS
        )
        policy = "pending" if result.pending_policy else ""
        lines.append(
            f"| {result.id} | `{result.form}` | `{result.expected_pos}` "
            f"`{result.expected_lemma}` | {cells} | {policy} |"
        )
    return "\n".join(lines)


def _provisioning_section(provisioning: Provisioning) -> str:
    checksums = dict(provisioning.checksums)
    lines = [
        "| Model file | Bytes | SHA-256 |",
        "| --- | ---: | --- |",
    ]
    for label, size in provisioning.sizes.items():
        rendered = f"{size:,}" if size is not None else "absent"
        checksum = checksums.get(label, "—")
        lines.append(f"| {label} | {rendered} | `{checksum}` |")
    pos_current = provisioning.sizes.get(CURRENT_POS_MODEL)
    pos_variant = provisioning.sizes.get(VARIANT_POS_MODEL)
    lemma_current = provisioning.sizes.get("lemma gdt_nocharlm")
    lemma_variant = provisioning.sizes.get("lemma gud_nocharlm")
    if pos_current is not None and pos_variant is not None:
        delta = pos_variant - pos_current
        lines.append(
            f"\nThe `gdt_greek-bert` POS checkpoint is {delta:+,} bytes "
            f"({delta / 2**20:+.2f} MiB) against `gdt_nocharlm`."
        )
    if lemma_current is not None and lemma_variant is not None:
        delta = lemma_variant - lemma_current
        lines.append(
            f"\nThe `gud_nocharlm` lemma checkpoint is {delta:+,} bytes "
            f"({delta / 2**20:+.2f} MiB) against `gdt_nocharlm`."
        )
    dependencies = []
    if provisioning.pos_dependencies:
        declared = ", ".join(f"`{dependency}`" for dependency in provisioning.pos_dependencies)
        dependencies.append(f"The variant POS package declares these dependencies: {declared}.")
    if provisioning.lemma_dependencies:
        declared = ", ".join(f"`{dependency}`" for dependency in provisioning.lemma_dependencies)
        dependencies.append(f"The variant lemma package declares these dependencies: {declared}.")
    dependencies.append(
        "The Greek-BERT foundation model "
        f"(`{GREEK_BERT_MODEL}`) is already required by `depparse: gdt_greek-bert`, "
        "so neither switch adds a Hugging Face download."
    )
    dependencies.append(
        "`gdt_greek-bert` also replaces the small `gdt_nocharlm` POS model with a "
        "Greek-BERT forward pass, so a POS switch adds per-token inference time; this "
        "report measures accuracy, not runtime."
    )
    lines.append("\n" + " ".join(dependencies))
    return "\n".join(lines)


def _gain_percent(variant_count: int, current_count: int, total: int) -> float:
    return 100 * (variant_count - current_count) / total if total else 0.0


def _most_common_reference(targets: Sequence[TargetResult]) -> str:
    """Name the form that dominates a fixed or broken list, when one does."""
    counts = Counter(result.form for result in targets)
    if not counts:
        return ""
    form, count = counts.most_common(1)[0]
    return f" ({count} of the {len(targets)} are `{form}`)" if count > 1 else ""


def _categories_losing_upos(results: Sequence[TargetResult]) -> tuple[str, ...]:
    categories = list(dict.fromkeys(result.category for result in results))
    losing = []
    for category in categories:
        rows = [result for result in results if result.category == category]
        if _upos_matches(rows, POS_VARIANT) < _upos_matches(rows, CURRENT):
            losing.append(category)
    return tuple(losing)


def _recommendation(results: Sequence[TargetResult], provisioning: Provisioning) -> str:
    total = len(results)
    current_upos = _upos_matches(results, CURRENT)
    variant_upos = _upos_matches(results, POS_VARIANT)
    current_lemma = _lemma_matches(results, CURRENT)
    variant_lemma = _lemma_matches(results, POS_VARIANT)
    upos_gain = _gain_percent(variant_upos, current_upos, total)
    lemma_gain = _gain_percent(variant_lemma, current_lemma, total)
    pos_fixed = [
        result
        for result in results
        if result.upos_match(POS_VARIANT) and not result.upos_match(CURRENT)
    ]
    pos_broken = [
        result
        for result in results
        if result.upos_match(CURRENT) and not result.upos_match(POS_VARIANT)
    ]
    pos_switch = upos_gain >= SWITCH_THRESHOLD_PERCENT and lemma_gain >= 0.0
    pos_package = VARIANT_POS_PACKAGE if pos_switch else CURRENT_POS_PACKAGE

    chosen = Combination(pos_package, CURRENT_LEMMA_PACKAGE)
    lemma_chosen = Combination(pos_package, VARIANT_LEMMA_PACKAGE)
    chosen_lemma = _lemma_matches(results, chosen)
    variant_chosen_lemma = _lemma_matches(results, lemma_chosen)
    chosen_lemma_gain = _gain_percent(variant_chosen_lemma, chosen_lemma, total)
    lemma_fixed = [
        result
        for result in results
        if result.lemma_match(lemma_chosen) and not result.lemma_match(chosen)
    ]
    lemma_broken = [
        result
        for result in results
        if result.lemma_match(chosen) and not result.lemma_match(lemma_chosen)
    ]
    lemma_switch = chosen_lemma_gain >= SWITCH_THRESHOLD_PERCENT
    lemma_package = VARIANT_LEMMA_PACKAGE if lemma_switch else CURRENT_LEMMA_PACKAGE

    pos_current_size = provisioning.sizes.get(CURRENT_POS_MODEL)
    pos_variant_size = provisioning.sizes.get(VARIANT_POS_MODEL)
    if pos_current_size is not None and pos_variant_size is not None:
        size_cost = (
            f" It would also add {pos_variant_size - pos_current_size:+,} bytes and a "
            "Greek-BERT POS forward pass."
        )
    else:
        size_cost = ""
    losing = _categories_losing_upos(results)
    category_cost = f" It loses UPOS in {', '.join(losing)}." if losing else ""
    if pos_switch:
        pos_text = (
            f"Switch `pos` to `{VARIANT_POS_PACKAGE}`. With `lemma: {CURRENT_LEMMA_PACKAGE}` "
            f"fixed it fixes {len(pos_fixed)} targets' UPOS and breaks {len(pos_broken)}, "
            f"moving UPOS matches from {current_upos} to {variant_upos} of {total} "
            f"({upos_gain:+.1f} pp); lemma matches move from {current_lemma} to "
            f"{variant_lemma} ({lemma_gain:+.1f} pp). The gain clears the "
            f"{SWITCH_THRESHOLD_PERCENT:.0f}-percentage-point bar this report requires "
            f"before a larger checkpoint, a fresh Book-evidence run and an identity bump "
            f"are justified.{size_cost}"
        )
    else:
        pos_text = (
            f"Keep `pos: {CURRENT_POS_PACKAGE}`. `{VARIANT_POS_PACKAGE}` fixes "
            f"{len(pos_fixed)} targets' UPOS and breaks {len(pos_broken)}"
            f"{_most_common_reference(pos_broken)}, moving UPOS matches from "
            f"{current_upos} to {variant_upos} of {total} ({upos_gain:+.1f} pp) and lemma "
            f"matches from {current_lemma} to {variant_lemma} ({lemma_gain:+.1f} pp). That "
            f"is below the {SWITCH_THRESHOLD_PERCENT:.0f}-percentage-point improvement this "
            "report requires before a switch, and the corpus is a hand-selected probe set "
            f"of defect classes, not a general accuracy sample.{category_cost}{size_cost}"
        )
    if lemma_switch:
        lemma_text = (
            f"Switch `lemma` to `{VARIANT_LEMMA_PACKAGE}`. With `pos: {pos_package}` it "
            f"fixes {len(lemma_fixed)} targets' lemmas and breaks {len(lemma_broken)}, "
            f"moving lemma matches from {chosen_lemma} to {variant_chosen_lemma} of {total} "
            f"({chosen_lemma_gain:+.1f} pp), clearing the bar."
        )
    else:
        lemma_text = (
            f"Keep `lemma: {CURRENT_LEMMA_PACKAGE}`. With `pos: {pos_package}`, "
            f"`{VARIANT_LEMMA_PACKAGE}` fixes {len(lemma_fixed)} targets' lemmas and breaks "
            f"{len(lemma_broken)}{_most_common_reference(lemma_broken)}, moving lemma matches "
            f"from {chosen_lemma} to {variant_chosen_lemma} of {total} "
            f"({chosen_lemma_gain:+.1f} pp), below the bar."
        )
    return (
        f"{pos_text} {lemma_text} The recommended configuration is "
        f"`pos: {pos_package}`, `lemma: {lemma_package}`."
    )


def render_report(results: Sequence[TargetResult], provenance: ReportProvenance) -> str:
    corpus_bytes = provenance.corpus_path.read_bytes()
    pos_fixed = [
        result
        for result in results
        if result.upos_match(POS_VARIANT) and not result.upos_match(CURRENT)
    ]
    pos_broken = [
        result
        for result in results
        if result.upos_match(CURRENT) and not result.upos_match(POS_VARIANT)
    ]
    lemma_fixed = [
        result
        for result in results
        if result.lemma_match(LEMMA_VARIANT) and not result.lemma_match(CURRENT)
    ]
    lemma_broken = [
        result
        for result in results
        if result.lemma_match(CURRENT) and not result.lemma_match(LEMMA_VARIANT)
    ]
    pos_changed = [
        result
        for result in results
        if result.observations[CURRENT].pos != result.observations[POS_VARIANT].pos
    ]
    lemma_changed = [
        result for result in results if result.canonical_changed(CURRENT, LEMMA_VARIANT)
    ]
    raw_only_changed = [
        result
        for result in results
        if result.changed(CURRENT, LEMMA_VARIANT)
        and not result.canonical_changed(CURRENT, LEMMA_VARIANT)
    ]
    pos_lemma_fixed = [
        result
        for result in results
        if result.lemma_match(POS_VARIANT) and not result.lemma_match(CURRENT)
    ]
    pos_lemma_broken = [
        result
        for result in results
        if result.lemma_match(CURRENT) and not result.lemma_match(POS_VARIANT)
    ]
    pos_lemma_changed = [
        result for result in results if result.canonical_changed(CURRENT, POS_VARIANT)
    ]
    pending = [result for result in results if result.pending_policy]
    return "\n".join(
        [
            "# Modern Greek POS and lemma package measurement",
            "",
            "Compares the Stanza packages Mouseion runs for Modern Greek "
            f"(`pos: {CURRENT_POS_PACKAGE}`, `lemma: {CURRENT_LEMMA_PACKAGE}`) with "
            f"`pos: {VARIANT_POS_PACKAGE}` and `lemma: {VARIANT_LEMMA_PACKAGE}` on the "
            "committed Greek golden corpus. The reference is the corpus's reviewed "
            "label on every target; `baseline_*` fields document the pinned model's "
            "output and are never measured. This is evidence only: no production "
            "model configuration changes in this report's commit.",
            "",
            "## Provenance",
            "",
            f"- Corpus: `{provenance.corpus_path}` — {provenance.corpus_description}",
            f"- Corpus SHA-256: `{hashlib.sha256(corpus_bytes).hexdigest()}`",
            f"- Stanza version: `{provenance.stanza_version}`",
            "- CPU threads: "
            f"`{provenance.cpu_threads}` (`OMP_NUM_THREADS={provenance.cpu_threads}`); torch "
            "oversubscribes a multi-core host, and the thread count is a runtime cost, not "
            "a model input",
            "- Resources: `$STANZA_RESOURCES_DIR` (the pinned models plus the two "
            "variant checkpoints)",
            f"- Regenerate: `{GENERATOR_COMMAND}`",
            "- Provision the pinned models first with `python -m mouseion_nlp.provision`, "
            "then fetch the two variant checkpoints from the pinned manifest and model "
            "revision into the same directory:",
            "",
            "  ```sh",
            "  PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'",
            "  import stanza",
            "  from mouseion_nlp.model_config import STANZA_RESOURCES_URL, stanza_model_url",
            "  common = {",
            '      "model_dir": ".stanza_resources",',
            '      "resources_url": STANZA_RESOURCES_URL,',
            '      "model_url": stanza_model_url("el"),',
            '      "verbose": False,',
            "  }",
            '  stanza.download("el", processors="pos", package={"pos": "gdt_greek-bert"}, **common)',
            '  stanza.download("el", processors="lemma", package={"lemma": "gud_nocharlm"}, **common)',
            "  PY",
            "  ```",
            "",
            "- A missing variant checkpoint makes the generator print `SKIP`, exit with "
            "status 3 and write no report; this committed report is then left unchanged.",
            "",
            "## Method",
            "",
            "All four runs use the real `Producer` over the whole corpus. The product "
            "pipeline supplies every processor, package and pretrain path exactly as the "
            'server does; each variant changes only `package["pos"]`, '
            '`package["lemma"]`, or both. A target is measured on the emitted token whose '
            "span starts where the target starts — the token the golden gate asserts. Its "
            "UPOS matches when it equals the target's reviewed `pos`, and its lemma "
            "matches when its canonical lemma equals the reviewed `lemma`. "
            "`pending_policy` targets are measured too: the marker is metadata, not a "
            "waiver. A written ordinal's reviewed lemma is a measurement label, not a "
            "gate condition, and is measured like every other target's. The corpus is a "
            "hand-selected probe set of defect classes, so a percentage is a measure of "
            "these reviewed labels, not a general accuracy estimate.",
            "",
            "Token surfaces and document-absolute spans were identical in all four "
            f"runs: **{'yes' if provenance.boundaries_identical else 'no'}**. "
            + (
                "The package choice is therefore the only difference."
                if provenance.boundaries_identical
                else "The comparison is not a clean package measurement."
            ),
            "",
            "## Headline",
            "",
            _summary_table(results),
            "",
            "## POS package",
            "",
            "Switching `pos` from "
            f"`{CURRENT_POS_PACKAGE}` to `{VARIANT_POS_PACKAGE}` with "
            f"`lemma: {CURRENT_LEMMA_PACKAGE}` fixed moves UPOS matches from "
            f"{_upos_matches(results, CURRENT)} to {_upos_matches(results, POS_VARIANT)} "
            f"and lemma matches from {_lemma_matches(results, CURRENT)} to "
            f"{_lemma_matches(results, POS_VARIANT)}.",
            "",
            f"- Targets whose UPOS changes: {len(pos_changed)}",
            f"- Fixed by the variant: {len(pos_fixed)} ("
            + (", ".join(f"`{result.form}`" for result in pos_fixed) or "none")
            + ")",
            f"- Broken by the variant: {len(pos_broken)} ("
            + (", ".join(f"`{result.form}`" for result in pos_broken) or "none")
            + ")",
            "",
            "### Targets whose UPOS changes",
            "",
            _upos_changes(results, CURRENT, POS_VARIANT),
            "",
            f"- Targets whose lemma changes with the POS package: {len(pos_lemma_changed)}",
            f"- Fixed by the variant: {len(pos_lemma_fixed)} ("
            + (", ".join(f"`{result.form}`" for result in pos_lemma_fixed) or "none")
            + ")",
            f"- Broken by the variant: {len(pos_lemma_broken)} ("
            + (", ".join(f"`{result.form}`" for result in pos_lemma_broken) or "none")
            + ")",
            "",
            "### Targets whose lemma changes with the POS package",
            "",
            "The lemmatiser conditions on UPOS, so a POS switch also moves lemmas.",
            "",
            _lemma_changes(
                results,
                CURRENT,
                POS_VARIANT,
                f"{CURRENT_POS_PACKAGE} POS",
                f"{VARIANT_POS_PACKAGE} POS",
            ),
            "",
            "## Lemma package",
            "",
            "Switching `lemma` from "
            f"`{CURRENT_LEMMA_PACKAGE}` to `{VARIANT_LEMMA_PACKAGE}` with "
            f"`pos: {CURRENT_POS_PACKAGE}` fixed moves lemma matches from "
            f"{_lemma_matches(results, CURRENT)} to {_lemma_matches(results, LEMMA_VARIANT)}. "
            "The lemma package does not change UPOS, so only lemmas are compared.",
            "",
            f"- Targets whose lemma changes: {len(lemma_changed)}",
            f"- Targets whose raw lemma changes but canonical lemma does not: {len(raw_only_changed)}",
            f"- Fixed by the variant: {len(lemma_fixed)} ("
            + (", ".join(f"`{result.form}`" for result in lemma_fixed) or "none")
            + ")",
            f"- Broken by the variant: {len(lemma_broken)} ("
            + (", ".join(f"`{result.form}`" for result in lemma_broken) or "none")
            + ")",
            f"- Targets pending the identity policy: {len(pending)}",
            "",
            "### Targets whose lemma changes",
            "",
            _lemma_changes(
                results, CURRENT, LEMMA_VARIANT, CURRENT_LEMMA_PACKAGE, VARIANT_LEMMA_PACKAGE
            ),
            "",
            "## Per category",
            "",
            _category_table(results),
            "",
            "## Provisioning cost",
            "",
            _provisioning_section(provenance.provisioning),
            "",
            "## Recommendation",
            "",
            _recommendation(results, provenance.provisioning),
            "",
            "## Every corpus target",
            "",
            "Each observation cell is `UPOS canonical-lemma` under that combination.",
            "",
            _all_targets_table(results),
            "",
        ]
    )


def run(corpus_path: Path, output_path: Path) -> int:
    corpus = json.loads(corpus_path.read_text(encoding="utf-8"))
    entries = corpus["strings"]
    model_dir = Path(os.getenv("STANZA_RESOURCES_DIR", DEFAULT_MODEL_DIR))

    analyzed: dict[Combination, list[AnalyzedEntry]] = {}
    try:
        for combination in COMBINATIONS:
            producer = Producer(pipeline_factory=partial(_cached_pipeline, combination=combination))
            producer.warmup("el")
            analyzed[combination] = analyze(producer, entries)
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: Greek package models unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    report = render_report(
        measure(entries, analyzed),
        ReportProvenance(
            corpus_path=corpus_path,
            corpus_description=corpus["description"],
            stanza_version=stanza.__version__,
            provisioning=Provisioning(
                sizes=model_sizes(model_dir),
                checksums=model_checksums(model_dir),
                pos_dependencies=declared_dependencies(model_dir, "pos", VARIANT_POS_PACKAGE),
                lemma_dependencies=declared_dependencies(model_dir, "lemma", VARIANT_LEMMA_PACKAGE),
            ),
            boundaries_identical=token_boundaries_match(analyzed),
            cpu_threads=os.getenv("OMP_NUM_THREADS", "unset"),
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

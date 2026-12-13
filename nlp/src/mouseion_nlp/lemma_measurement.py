"""Measure Italian lemma accuracy under two Stanza lemma packages.

The measurement replays the committed Italian golden corpus through the real
``Producer`` twice: once with the product configuration (Stanza's Italian
default, ``lemma: combined_nocharlm``) and once with ``lemma: combined_charlm``.
Every other processor, model directory and post-processing step is identical,
so the raw-lemma differences are attributable to the lemma checkpoint.

This is evidence only. Nothing here changes ``_LANGUAGE_MODEL_CONFIGS``; the
report is generated after a deliberate package switch, never as part of it.
"""

from __future__ import annotations

import hashlib
import json
import os
import sys
from collections.abc import Iterable, Mapping, Sequence
from dataclasses import dataclass
from functools import cache
from pathlib import Path
from typing import Any

import stanza
from stanza import DownloadMethod
from stanza.resources.common import DEFAULT_MODEL_DIR

from mouseion_nlp import Producer
from mouseion_nlp.model_config import model_config_for_language
from mouseion_nlp.producer import merge_italian_sentences

DEFAULT_CORPUS = Path("nlp/tests/testdata/italian_golden_corpus.json")
DEFAULT_OUTPUT = Path("doc/evidence/italian-lemma-package-charlm.md")
GENERATOR_COMMAND = (
    "STANZA_RESOURCES_DIR=.stanza_resources "
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_italian_lemma_package.py"
)

CURRENT_LEMMA_PACKAGE = "combined_nocharlm"
VARIANT_LEMMA_PACKAGE = "combined_charlm"
CURRENT_LEMMA_MODEL = f"lemma {CURRENT_LEMMA_PACKAGE}"
VARIANT_LEMMA_MODEL = f"lemma {VARIANT_LEMMA_PACKAGE}"

# The D5 Stanza-lemma-error targets from the #3872 probe's findings.md.
STANZA_LEMMA_ERROR_FORMS = ("arrossì", "spensero", "accorse", "pentito", "addormentati")

# Model files whose size makes up the provisioning cost. The character models
# are shared: the pinned default already loads them for pos and depparse.
MODEL_FILES = {
    CURRENT_LEMMA_MODEL: ("it", "lemma", "combined_nocharlm.pt"),
    VARIANT_LEMMA_MODEL: ("it", "lemma", "combined_charlm.pt"),
    "forward charlm conll17": ("it", "forward_charlm", "conll17.pt"),
    "backward charlm conll17": ("it", "backward_charlm", "conll17.pt"),
}

EXIT_OK = 0
EXIT_SKIPPED = 3


def _recommendation(results: Sequence[TargetResult], provisioning: Provisioning) -> str:
    total = len(results)
    raw_current = sum(result.current_match for result in results)
    raw_variant = sum(result.variant_match for result in results)
    canonical_current = sum(result.current_canonical_match for result in results)
    canonical_variant = sum(result.variant_canonical_match for result in results)
    changed = sum(result.changed for result in results)
    points = 100 * (raw_variant - raw_current) / total if total else 0.0
    current_size = provisioning.sizes.get(CURRENT_LEMMA_MODEL) or 0
    variant_size = provisioning.sizes.get(VARIANT_LEMMA_MODEL) or 0
    growth = f"{(variant_size - current_size) / 2**20:.2f} MiB"
    return (
        "Keep `lemma: combined_nocharlm`. The variant moves the corpus raw-lemma "
        f"score from {raw_current} to {raw_variant} ({points:+.1f} percentage "
        f"points) and the canonical score from {canonical_current} to "
        f"{canonical_variant}. It fixes the `arrossì` hallucination and the "
        "invented `dirglire` clitic lemma, but it changes "
        f"{changed} targets and introduces its own bad lemmas on targets that "
        "miss under either package: the preposition `col` becomes the noun "
        "`mosto` and `coi` becomes `co`. Four of the five D5 targets stay wrong: "
        "`spensero` changes to a different wrong lemma, and `accorse`, `pentito` "
        "and `addormentati` are unchanged. The one corpus-listed regression, `Senz'` "
        "-> `senza`, is a pending-policy target: the corpus records today's UD "
        "base form `senz`, and the #3873 identity spec's apocope table may adopt "
        "the full `senza`, so it is not by itself a reason to reject the "
        "checkpoint. "
        f"A marginal score change does not justify a {growth} checkpoint, a fresh "
        "Book-evidence change and the Italian identity bump that follows. The "
        "reviewed lemma-exception table and invented-lemma fallback remain "
        "necessary under either package."
    )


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
    """One corpus string and the words both pipelines produced for it."""

    id: str
    category: str
    words: tuple[Word, ...]


@dataclass(frozen=True)
class TargetResult:
    """One corpus target measured under both lemma packages."""

    id: str
    category: str
    form: str
    expected_lemma: str
    expected_pos: str
    pending_policy: bool
    current_raw: tuple[str, ...]
    variant_raw: tuple[str, ...]
    current_canonical: tuple[str, ...]
    variant_canonical: tuple[str, ...]
    current_match: bool
    variant_match: bool
    current_canonical_match: bool
    variant_canonical_match: bool

    @property
    def changed(self) -> bool:
        return (
            tuple(lemma.casefold() for lemma in self.current_raw),
            tuple(lemma.casefold() for lemma in self.current_canonical),
        ) != (
            tuple(lemma.casefold() for lemma in self.variant_raw),
            tuple(lemma.casefold() for lemma in self.variant_canonical),
        )


@dataclass(frozen=True)
class Provisioning:
    """Stable inputs to the provisioning-cost section."""

    sizes: dict[str, int | None]
    dependencies: tuple[str, ...] = ()


@dataclass(frozen=True)
class ReportProvenance:
    """Inputs that identify the measured corpus, models and run."""

    corpus_path: Path
    corpus_description: str
    stanza_version: str
    provisioning: Provisioning
    boundaries_identical: bool


def _overlapping_words(words: Sequence[Word], span: Sequence[int]) -> tuple[Word, ...]:
    start, end = span
    return tuple(word for word in words if word.start < end and word.end > start)


def _matches(lemmas: Iterable[str], expected: str) -> bool:
    folded = expected.casefold()
    return any(lemma.casefold() == folded for lemma in lemmas)


def measure(
    corpus: Sequence[dict[str, Any]],
    current: Sequence[AnalyzedEntry],
    variant: Sequence[AnalyzedEntry],
) -> list[TargetResult]:
    """Align every corpus target to both packages' words and compare lemmas."""
    current_by_id = {entry.id: entry for entry in current}
    variant_by_id = {entry.id: entry for entry in variant}
    results: list[TargetResult] = []
    for entry in corpus:
        current_entry = current_by_id[entry["id"]]
        variant_entry = variant_by_id[entry["id"]]
        for sentence in entry["sentences"]:
            for target in sentence.get("targets", []):
                current_words = _overlapping_words(current_entry.words, target["span"])
                variant_words = _overlapping_words(variant_entry.words, target["span"])
                expected = target["lemma"]
                current_raw = tuple(word.raw_lemma for word in current_words)
                variant_raw = tuple(word.raw_lemma for word in variant_words)
                current_canonical = tuple(word.canonical_lemma for word in current_words)
                variant_canonical = tuple(word.canonical_lemma for word in variant_words)
                results.append(
                    TargetResult(
                        id=entry["id"],
                        category=entry["category"],
                        form=target["form"],
                        expected_lemma=expected,
                        expected_pos=target["pos"],
                        pending_policy=bool(target.get("pending_policy")),
                        current_raw=current_raw,
                        variant_raw=variant_raw,
                        current_canonical=current_canonical,
                        variant_canonical=variant_canonical,
                        current_match=_matches(current_raw, expected),
                        variant_match=_matches(variant_raw, expected),
                        current_canonical_match=_matches(current_canonical, expected),
                        variant_canonical_match=_matches(variant_canonical, expected),
                    )
                )
    return results


def analyze(producer: Producer, corpus: Sequence[dict[str, Any]]) -> list[AnalyzedEntry]:
    """Run one producer over every corpus string and flatten its words."""
    analyzed: list[AnalyzedEntry] = []
    for entry in corpus:
        artifact = producer.analyze(entry["text"], "it")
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


def token_boundaries_match(
    current: Sequence[AnalyzedEntry], variant: Sequence[AnalyzedEntry]
) -> bool:
    """Return whether both runs segmented the corpus into identical tokens."""
    if len(current) != len(variant):
        return False
    return all(
        [(word.surface, word.start, word.end) for word in current_entry.words]
        == [(word.surface, word.start, word.end) for word in variant_entry.words]
        for current_entry, variant_entry in zip(current, variant, strict=True)
    )


@cache
def _variant_pipeline(language: str) -> Any:
    """Build the product pipeline with only the lemma package swapped.

    Mirrors ``producer._stanza_pipeline`` for Italian, including the Italian
    tokenize postprocessor, so sentence segmentation is identical and only the
    lemma checkpoint differs.
    """
    config = model_config_for_language(language)
    if config.package is not None and not isinstance(config.package, Mapping):
        raise ValueError(
            f"language {language!r} names its package as a string; "
            "the lemma measurement needs a processor-to-package mapping"
        )
    package = dict(config.package or {})
    package["lemma"] = VARIANT_LEMMA_PACKAGE
    kwargs: dict[str, Any] = {
        "lang": config.language,
        "model_dir": os.getenv("STANZA_RESOURCES_DIR", DEFAULT_MODEL_DIR),
        "processors": config.processors,
        "download_method": DownloadMethod.NONE,
        "verbose": False,
        "package": package,
    }
    if config.language == "it":
        kwargs["tokenize_postprocessor"] = merge_italian_sentences
    return stanza.Pipeline(**kwargs)


def model_sizes(model_dir: Path) -> dict[str, int | None]:
    sizes: dict[str, int | None] = {}
    for label, parts in MODEL_FILES.items():
        path = model_dir.joinpath(*parts)
        sizes[label] = path.stat().st_size if path.is_file() else None
    return sizes


def declared_variant_dependencies(model_dir: Path) -> tuple[str, ...]:
    """Read the variant's declared dependencies from the Stanza manifest."""
    manifest = model_dir / "resources.json"
    if not manifest.is_file():
        return ()
    resources = json.loads(manifest.read_text(encoding="utf-8"))
    entry = resources.get("it", {}).get("lemma", {}).get(VARIANT_LEMMA_PACKAGE, {})
    return tuple(
        f"{dependency.get('model')}/{dependency.get('package')}"
        for dependency in entry.get("dependencies", [])
    )


def _join(lemmas: Sequence[str]) -> str:
    unique = list(dict.fromkeys(lemmas))
    return ", ".join(f"`{lemma}`" for lemma in unique) if unique else "—"


def _percent(count: int, total: int) -> str:
    return f"{count} ({100 * count / total:.1f}%)" if total else f"{count}"


def _outcome(result: TargetResult) -> str:
    if result.variant_match and not result.current_match:
        return "**fixed**"
    if result.current_match and not result.variant_match:
        return "**broken**"
    if result.current_match:
        return "same (match)"
    if result.changed:
        return "changed (both miss)"
    return "same (miss)"


def _summary_table(results: Sequence[TargetResult]) -> str:
    total = len(results)
    lines = [
        "| Measure | `combined_nocharlm` (current) | `combined_charlm` (variant) | Delta |",
        "| --- | ---: | ---: | ---: |",
    ]
    rows = (
        (
            "Raw lemma matches",
            sum(result.current_match for result in results),
            sum(result.variant_match for result in results),
        ),
        (
            "Canonical lemma matches",
            sum(result.current_canonical_match for result in results),
            sum(result.variant_canonical_match for result in results),
        ),
    )
    for label, current_count, variant_count in rows:
        delta = variant_count - current_count
        lines.append(
            f"| {label} | {_percent(current_count, total)} | "
            f"{_percent(variant_count, total)} | {delta:+d} |"
        )
    return "\n".join(lines)


def _category_table(results: Sequence[TargetResult]) -> str:
    categories = list(dict.fromkeys(result.category for result in results))
    lines = [
        "| Category | Targets | Raw matches current | Raw matches variant | Delta | Changed |",
        "| --- | ---: | ---: | ---: | ---: | ---: |",
    ]
    for category in categories:
        rows = [result for result in results if result.category == category]
        current_count = sum(result.current_match for result in rows)
        variant_count = sum(result.variant_match for result in rows)
        changed = sum(result.changed for result in rows)
        lines.append(
            f"| {category} | {len(rows)} | {current_count} | {variant_count} | "
            f"{variant_count - current_count:+d} | {changed} |"
        )
    return "\n".join(lines)


def _stanza_lemma_error_table(results: Sequence[TargetResult]) -> str:
    by_form = {result.form: result for result in results}
    lines = [
        "| Target | Expected | `combined_nocharlm` raw lemma | "
        "`combined_charlm` raw lemma | Outcome |",
        "| --- | --- | --- | --- | --- |",
    ]
    for form in STANZA_LEMMA_ERROR_FORMS:
        result = by_form.get(form)
        if result is None:
            lines.append(f"| `{form}` | — | — | — | not in corpus |")
            continue
        lines.append(
            f"| `{form}` | `{result.expected_lemma}` | {_join(result.current_raw)} | "
            f"{_join(result.variant_raw)} | {_outcome(result)} |"
        )
    return "\n".join(lines)


def _changed_table(results: Sequence[TargetResult]) -> str:
    changed = [result for result in results if result.changed]
    lines = [
        "| Target id | Form | Expected | `combined_nocharlm` raw lemma | "
        "`combined_charlm` raw lemma | Outcome |",
        "| --- | --- | --- | --- | --- | --- |",
    ]
    for result in changed:
        lines.append(
            f"| {result.id} | `{result.form}` | `{result.expected_lemma}` | "
            f"{_join(result.current_raw)} | {_join(result.variant_raw)} | {_outcome(result)} |"
        )
    return "\n".join(lines)


def _all_targets_table(results: Sequence[TargetResult]) -> str:
    lines = [
        "| Target id | Form | Expected | Current raw lemma | Variant raw lemma | Raw outcome | Policy |",
        "| --- | --- | --- | --- | --- | --- | --- |",
    ]
    for result in results:
        policy = "pending" if result.pending_policy else ""
        lines.append(
            f"| {result.id} | `{result.form}` | `{result.expected_lemma}` | "
            f"{_join(result.current_raw)} | {_join(result.variant_raw)} | "
            f"{_outcome(result)} | {policy} |"
        )
    return "\n".join(lines)


def _provisioning_section(provisioning: Provisioning) -> str:
    lines = [
        "| Model file | Bytes |",
        "| --- | ---: |",
    ]
    for label, size in provisioning.sizes.items():
        rendered = f"{size:,}" if size is not None else "absent"
        lines.append(f"| {label} | {rendered} |")
    current_size = provisioning.sizes.get(CURRENT_LEMMA_MODEL)
    variant_size = provisioning.sizes.get(VARIANT_LEMMA_MODEL)
    if current_size is not None and variant_size is not None:
        delta = variant_size - current_size
        lines.append(f"\nThe lemma checkpoint grows by {delta:,} bytes ({delta / 2**20:.2f} MiB).")
    if provisioning.dependencies:
        declared = ", ".join(f"`{dependency}`" for dependency in provisioning.dependencies)
        lines.append(f"\nThe variant declares these dependencies: {declared}.")
        lines.append(
            "The pinned Italian default already provisions the same `conll17` "
            "character models for `pos` and `depparse`, so switching the lemma "
            "package adds no character-model download to a deployment that runs "
            "the default package."
        )
    else:
        lines.append(
            "\nThe resource manifest was not available, so the variant's "
            "declared dependencies are not recorded here."
        )
    return "\n".join(lines)


def render_report(results: Sequence[TargetResult], provenance: ReportProvenance) -> str:
    corpus_path = provenance.corpus_path
    provisioning = provenance.provisioning
    corpus_bytes = corpus_path.read_bytes()
    fixed = [result for result in results if result.variant_match and not result.current_match]
    broken = [result for result in results if result.current_match and not result.variant_match]
    changed = [result for result in results if result.changed]
    pending = [result for result in results if result.pending_policy]
    return "\n".join(
        [
            "# Italian lemma package: character-model measurement",
            "",
            "Compares Stanza's Italian default lemma package "
            f"(`lemma: {CURRENT_LEMMA_PACKAGE}`, used by Mouseion today) with "
            f"`lemma: {VARIANT_LEMMA_PACKAGE}` on the committed Italian golden "
            "corpus. This is evidence only: no production model configuration "
            "changes in this report's commit.",
            "",
            "## Provenance",
            "",
            f"- Corpus: `{corpus_path}` — {provenance.corpus_description}",
            f"- Corpus SHA-256: `{hashlib.sha256(corpus_bytes).hexdigest()}`",
            f"- Stanza version: `{provenance.stanza_version}`",
            "- Resources: `$STANZA_RESOURCES_DIR` (the pinned models plus the "
            "variant lemma checkpoint)",
            f"- Regenerate: `{GENERATOR_COMMAND}`",
            "- Provision the pinned models first with `python -m mouseion_nlp.provision`, "
            "then fetch the variant checkpoint into the same directory:",
            "",
            "  ```sh",
            "  PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'",
            "  import stanza",
            "  stanza.download(",
            '      "it", model_dir=".stanza_resources", processors="lemma",',
            '      package={"lemma": "combined_charlm"},',
            "  )",
            "  PY",
            "  ```",
            "",
            "- A missing Italian lemma model makes the generator print `SKIP`, exit "
            "with status 3 and write no report; this committed report is then left "
            "unchanged.",
            "",
            "## Method",
            "",
            "Both runs use the real `Producer` over the whole corpus. The product "
            "pipeline supplies every processor and model exactly as the server does; "
            'the variant changes only `package["lemma"]`. A corpus target counts as '
            "a raw-lemma match when the expected lemma is the raw lemma of at least "
            "one emitted word overlapping the target's document-absolute span. "
            "Multiword tokens contribute every word they expand to. Canonical matches "
            "apply the same test to the producer's canonical lemma. Targets marked "
            "`pending` in the appendix depend on the #3873 identity policy and are "
            "still measured, because the marker is metadata, not a waiver.",
            "",
            "Token surfaces and document-absolute spans were identical in both "
            f"runs: **{'yes' if provenance.boundaries_identical else 'no'}**. "
            + (
                "The lemma checkpoint is therefore the only difference."
                if provenance.boundaries_identical
                else "The comparison is not a clean lemma-package measurement."
            ),
            "",
            "## Headline",
            "",
            _summary_table(results),
            "",
            f"- Targets whose raw or canonical lemma changed: {len(changed)}",
            f"- Fixed by the variant: {len(fixed)} ("
            + (", ".join(f"`{result.form}`" for result in fixed) or "none")
            + ")",
            f"- Broken by the variant: {len(broken)} ("
            + (", ".join(f"`{result.form}`" for result in broken) or "none")
            + ")",
            f"- Targets pending the #3873 identity policy: {len(pending)}",
            "",
            "## Stanza lemma-error targets (D5)",
            "",
            "The five targets the #3872 probe recorded as Stanza lemma errors on "
            "correctly tokenized words:",
            "",
            _stanza_lemma_error_table(results),
            "",
            "## Targets whose lemma changed",
            "",
            _changed_table(results),
            "",
            "## Per category",
            "",
            _category_table(results),
            "",
            "## Provisioning cost",
            "",
            _provisioning_section(provisioning),
            "",
            "## Recommendation",
            "",
            _recommendation(results, provisioning),
            "",
            "## Every corpus target",
            "",
            _all_targets_table(results),
            "",
        ]
    )


def run(corpus_path: Path, output_path: Path) -> int:
    corpus = json.loads(corpus_path.read_text(encoding="utf-8"))
    entries = corpus["strings"]
    model_dir = Path(os.getenv("STANZA_RESOURCES_DIR", DEFAULT_MODEL_DIR))

    current_producer = Producer()
    variant_producer = Producer(pipeline_factory=_variant_pipeline)
    try:
        current_producer.warmup("it")
        variant_producer.warmup("it")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: Italian lemma models unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    current = analyze(current_producer, entries)
    variant = analyze(variant_producer, entries)
    report = render_report(
        measure(entries, current, variant),
        ReportProvenance(
            corpus_path=corpus_path,
            corpus_description=corpus["description"],
            stanza_version=stanza.__version__,
            provisioning=Provisioning(
                sizes=model_sizes(model_dir),
                dependencies=declared_variant_dependencies(model_dir),
            ),
            boundaries_identical=token_boundaries_match(current, variant),
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK

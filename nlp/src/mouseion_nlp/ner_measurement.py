"""Measure the pinned Stanza Named-entity packages and render their evidence report."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import resource
import statistics
import subprocess
import sys
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from datetime import UTC, datetime
from pathlib import Path
from time import perf_counter
from typing import Any

from .model_config import (
    STANZA_MODEL_REVISIONS,
    STANZA_RESOURCES_COMMIT,
    STANZA_RESOURCES_URL,
    stanza_model_url,
)

EXIT_OK = 0
EXIT_SKIPPED = 3
LANGUAGES = ("de", "it", "fr")
MIN_JUDGED_ENTITIES = 20
MIN_PRECISION = 0.85
MIN_HOMOGRAPH_PRECISION = 0.80
TRY_TRANSFORMER_VARIANT = "Try the transformer variant"
SAMPLE_DIR = Path(__file__).resolve().parents[2] / "testdata" / "ner"
REPO_ROOT = Path(__file__).resolve().parents[3]
DEFAULT_MODEL_DIR = Path.home() / ".cache" / "mouseion-ner-probe"
DEFAULT_OUTPUT = Path("doc/evidence/ner-probe.md")
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python nlp/scripts/measure_ner.py "
    "--download --model-dir ~/.cache/mouseion-ner-probe --output doc/evidence/ner-probe.md"
)
LABELS = ("PER", "LOC", "ORG", "MISC", "OTH")


@dataclass(frozen=True)
class LanguageSample:
    """A committed literary sample and its hand-checked entity judgements."""

    language: str
    title: str
    source_url: str
    sample_path: Path
    sample_sha256: str
    judgement_path: Path
    package: str
    model_revision: str
    transformer_variant: str


SAMPLES: Mapping[str, LanguageSample] = {
    "de": LanguageSample(
        language="de",
        title="Die Judenbuche — Annette von Droste-Hülshoff",
        source_url="https://www.gutenberg.org/ebooks/45798",
        sample_path=SAMPLE_DIR / "de_die_judenbuche_excerpt.txt",
        sample_sha256="4df686b0ebd4cd4cd0091fad6b1dd5cc67cd00c733ec3dc86f161e8aa4b90659",
        judgement_path=SAMPLE_DIR / "de_die_judenbuche_judgements.json",
        package="germeval2014",
        model_revision=STANZA_MODEL_REVISIONS["de"],
        transformer_variant="germeval2014_german-nlp-electra",
    ),
    "it": LanguageSample(
        language="it",
        title="I promessi sposi — Alessandro Manzoni",
        source_url="https://www.gutenberg.org/ebooks/45334",
        sample_path=SAMPLE_DIR / "it_i_promessi_sposi_excerpt.txt",
        sample_sha256="706fdf6a507ac24c5f444ebb5724ac236056414810fa2b19d9b48fdcb9eeff9a",
        judgement_path=SAMPLE_DIR / "it_i_promessi_sposi_judgements.json",
        package="fbk",
        model_revision=STANZA_MODEL_REVISIONS["it"],
        transformer_variant="fbk_bert",
    ),
    "fr": LanguageSample(
        language="fr",
        title="Candide, ou l'optimisme — Voltaire",
        source_url="https://www.gutenberg.org/ebooks/4650",
        sample_path=SAMPLE_DIR / "fr_candide_excerpt.txt",
        sample_sha256="b49edff20c55610233643352cd82076a31d23cccff8d207480d0747dece2f44a",
        judgement_path=SAMPLE_DIR / "fr_candide_judgements.json",
        package="wikinergold_charlm",
        model_revision=STANZA_MODEL_REVISIONS["fr"],
        transformer_variant="wikinergold_camembert-large",
    ),
}


@dataclass(frozen=True)
class EntityPrediction:
    """One entity span the model predicted in one sentence."""

    sentence_number: int
    text: str
    label: str

    @property
    def key(self) -> tuple[int, str, str]:
        return (self.sentence_number, self.text, self.label)


@dataclass(frozen=True)
class EntityJudgement:
    """The hand-checked verdict for one predicted entity span."""

    sentence_number: int
    text: str
    label: str
    correct: bool
    homograph: bool

    @property
    def key(self) -> tuple[int, str, str]:
        return (self.sentence_number, self.text, self.label)


@dataclass(frozen=True)
class EntityComparison:
    """Predicted entities compared with the committed judgements."""

    judged_count: int
    correct_count: int
    homograph_count: int
    homograph_correct_count: int
    unjudged: tuple[EntityPrediction, ...]
    stale: tuple[EntityJudgement, ...]

    @property
    def precision(self) -> float | None:
        if self.judged_count == 0:
            return None
        return self.correct_count / self.judged_count


@dataclass(frozen=True)
class PipelineMeasurement:
    """Deterministic predictions and timings from one loaded pipeline."""

    sentence_count: int
    token_count: int
    median_latency_ms: float
    predictions: tuple[EntityPrediction, ...]


@dataclass(frozen=True)
class WorkerMeasurement:
    """One language's measurement as produced in its own process."""

    sentence_count: int
    token_count: int
    load_seconds: float
    peak_rss_bytes: int
    median_latency_ms: float
    predictions: tuple[EntityPrediction, ...]


@dataclass(frozen=True)
class LanguageResult:
    """One language's measurement joined to its shown provenance and judgement."""

    sample: LanguageSample
    measurement: WorkerMeasurement
    judgements: tuple[EntityJudgement, ...]
    comparison: EntityComparison


@dataclass(frozen=True)
class HostInfo:
    """The probe host recorded in the report."""

    hostname: str
    platform: str
    cpu_count: int
    total_memory_bytes: int
    measured_at: str


@dataclass(frozen=True)
class ReportProvenance:
    """Tooling and host details rendered into the report."""

    stanza_version: str
    resources_commit: str
    host: HostInfo
    generator_command: str


def load_judgements(sample: LanguageSample) -> tuple[EntityJudgement, ...]:
    """Load a sample's committed judgements, refusing a changed sample."""
    actual_sha256 = hashlib.sha256(sample.sample_path.read_bytes()).hexdigest()
    if actual_sha256 != sample.sample_sha256:
        raise ValueError(
            f"{sample.sample_path}: sample changed since the judgements were made "
            f"(expected {sample.sample_sha256}, found {actual_sha256})"
        )
    data = json.loads(sample.judgement_path.read_text(encoding="utf-8"))
    recorded_sha256 = data.get("sample_sha256")
    if recorded_sha256 != sample.sample_sha256:
        raise ValueError(
            f"{sample.judgement_path}: sample changed since the judgements were made "
            f"(expected {sample.sample_sha256}, found {recorded_sha256})"
        )
    return tuple(
        EntityJudgement(
            sentence_number=row["sentence"],
            text=row["text"],
            label=row["label"],
            correct=row["correct"],
            homograph=row["homograph"],
        )
        for row in data["judgements"]
    )


def compare_entities(
    predictions: Sequence[EntityPrediction],
    judgements: Sequence[EntityJudgement],
) -> EntityComparison:
    """Match predictions against judgements and count correctness and homographs."""
    by_key = {judgement.key: judgement for judgement in judgements}
    predicted_keys: set[tuple[int, str, str]] = set()
    judged_count = 0
    correct_count = 0
    homograph_count = 0
    homograph_correct_count = 0
    unjudged: list[EntityPrediction] = []

    for prediction in predictions:
        predicted_keys.add(prediction.key)
        judgement = by_key.get(prediction.key)
        if judgement is None:
            unjudged.append(prediction)
            continue
        judged_count += 1
        if judgement.correct:
            correct_count += 1
        if judgement.homograph:
            homograph_count += 1
            if judgement.correct:
                homograph_correct_count += 1

    stale = tuple(judgement for judgement in judgements if judgement.key not in predicted_keys)
    return EntityComparison(
        judged_count=judged_count,
        correct_count=correct_count,
        homograph_count=homograph_count,
        homograph_correct_count=homograph_correct_count,
        unjudged=tuple(unjudged),
        stale=stale,
    )


def measure_pipeline(text: str, pipeline: Any) -> PipelineMeasurement:
    """Measure the tokenize+ner pipeline over one sample, one sentence at a time."""
    whole_document = pipeline(text)
    sentences = list(whole_document.sentences)
    token_count = sum(len(sentence.tokens) for sentence in sentences)
    durations: list[float] = []
    predictions: list[EntityPrediction] = []
    for sentence_number, sentence in enumerate(sentences, start=1):
        start = perf_counter()
        result = pipeline(sentence.text)
        durations.append(perf_counter() - start)
        for output in result.sentences:
            predictions.extend(
                EntityPrediction(
                    sentence_number=sentence_number,
                    text=entity.text,
                    label=entity.type,
                )
                for entity in output.entities
            )
    return PipelineMeasurement(
        sentence_count=len(sentences),
        token_count=token_count,
        median_latency_ms=statistics.median(durations) * 1000 if durations else 0.0,
        predictions=tuple(predictions),
    )


def recommendation(comparison: EntityComparison) -> tuple[str, str]:
    """Apply the probe's stated adopt/try-transformer rule to one language."""
    if comparison.unjudged:
        return (
            TRY_TRANSFORMER_VARIANT,
            f"{len(comparison.unjudged)} predictions have no hand judgement.",
        )
    if comparison.judged_count < MIN_JUDGED_ENTITIES:
        return (
            TRY_TRANSFORMER_VARIANT,
            f"only {comparison.judged_count} predictions were judged; "
            f"the probe needs {MIN_JUDGED_ENTITIES}.",
        )
    precision = comparison.precision or 0.0
    if precision < MIN_PRECISION:
        return (
            TRY_TRANSFORMER_VARIANT,
            f"precision {precision:.0%} is below the probe's {MIN_PRECISION:.0%} floor.",
        )
    if comparison.homograph_count:
        homograph_precision = comparison.homograph_correct_count / comparison.homograph_count
        if homograph_precision < MIN_HOMOGRAPH_PRECISION:
            return (
                TRY_TRANSFORMER_VARIANT,
                f"person-homograph precision {homograph_precision:.0%} is below "
                f"the probe's {MIN_HOMOGRAPH_PRECISION:.0%} floor.",
            )
    return (
        "Adopt",
        f"precision {precision:.0%} on {comparison.judged_count} judged entities "
        "clears the probe's floors.",
    )


def render_report(results: Sequence[LanguageResult], provenance: ReportProvenance) -> str:
    """Render the committed Markdown evidence report."""
    host = provenance.host
    lines = [
        "# Named-Entity Recognition Probe",
        "",
        "This report measures the three CPU Named-entity packages ADR 0148",
        "decision 4 proposes: German `germeval2014`, Italian `fbk` and French",
        "`wikinergold_charlm`. It records cold load time, process peak RSS,",
        "median per-sentence latency and a hand-checked precision sample on",
        "committed public-domain literary excerpts. No production NLP behaviour",
        "changes with this report.",
        "",
        "## Provenance",
        "",
        f"- Measured: {host.measured_at}",
        f"- Host: `{host.hostname}`",
        f"- Platform: `{host.platform}`",
        f"- CPUs: {host.cpu_count}",
        f"- Total memory: {_gib(host.total_memory_bytes)} GiB",
        f"- Stanza version: `{provenance.stanza_version}`",
        f"- Resource manifest: `stanfordnlp/stanza-resources` at `{provenance.resources_commit}`",
        f"- Regenerate: `{provenance.generator_command}`",
        "- An unavailable model causes the generator to print `SKIP`, exit with",
        "  status 3, and write no report; a committed report is left untouched.",
        "",
        "## Method",
        "",
        "- Each language is measured in its own process, so `ru_maxrss`",
        "  (Linux, KiB converted to MiB) is that language's peak RSS for the",
        "  whole process lifetime, including model load and tokenization.",
        "- `--download` provisions the three pinned packages into `--model-dir`;",
        "  without it, a missing model makes the run print `SKIP` and write",
        "  nothing.",
        "- Load time is `stanza.Pipeline(...)` construction on a cold process,",
        "  before any text is processed.",
        "- Latency is the median of `perf_counter` timings around one pipeline",
        "  call per sentence. Each timing re-runs tokenization and NER for that",
        "  sentence; a whole-document call before the timings warms the model.",
        "- The sample measures precision only. Recall is not measured: an entity",
        "  the model misses does not appear. Repeated mentions of one name count",
        "  separately, so one frequent character can dominate the sample.",
        "- The sample is hand-judged entity by entity. `Correct` records whether",
        "  the predicted span and label are right; `Homograph` records whether a",
        "  predicted person span is also an ordinary word in the language.",
        "  These judgements were made by the implementing agent and await human",
        "  confirmation.",
        "",
        "## Recommendation rule",
        "",
        "This is the probe's own rule, not an ADR decision. A package is "
        "recommended to adopt when every prediction has a judgement, at least "
        f"{MIN_JUDGED_ENTITIES} entities are judged, precision is at least "
        f"{MIN_PRECISION:.0%}, and at least {MIN_HOMOGRAPH_PRECISION:.0%} of the "
        "person homographs are correct (when the sample contains any). Otherwise "
        "the report recommends trying that language's transformer variant.",
        "",
    ]
    for result in results:
        lines.extend(_render_language(result))
    return "\n".join(lines)


def _render_language(result: LanguageResult) -> list[str]:
    sample = result.sample
    measurement = result.measurement
    comparison = result.comparison
    verdict, reason = recommendation(comparison)
    precision = comparison.precision
    lines = [
        f"## {_language_name(sample.language)} (`{sample.language}`)",
        "",
        f"- Sample: [{sample.title}]({sample.source_url})",
        f"- Sample SHA-256: `{sample.sample_sha256}`",
        f"- Sample file: `{_repo_relative(sample.sample_path)}`",
        f"- Judgements: `{_repo_relative(sample.judgement_path)}`",
        f"- Model package: `{sample.package}`",
        f"- Hugging Face revision: `{sample.model_revision}`",
        f"- Transformer variant if needed: `{sample.transformer_variant}`",
        "",
        "| Measure | Value |",
        "| --- | ---: |",
        f"| Sentences | {measurement.sentence_count} |",
        f"| Tokens | {measurement.token_count} |",
        f"| Load time | {measurement.load_seconds:.2f} s |",
        f"| Peak RSS | {_mib(measurement.peak_rss_bytes):.1f} MiB |",
        f"| Median per-sentence latency | {measurement.median_latency_ms:.1f} ms |",
        f"| Entities found | {len(measurement.predictions)} |",
        f"| Entities judged | {comparison.judged_count} |",
        f"| Entities correct | {comparison.correct_count} |",
        f"| Precision | {_percent(precision)} |",
        f"| Person homographs found | {comparison.homograph_count} |",
        f"| Person homographs correct | {comparison.homograph_correct_count} |",
        f"| Predictions without a judgement | {len(comparison.unjudged)} |",
        f"| Judgements not predicted | {len(comparison.stale)} |",
        "",
        "### Labels",
        "",
        "| Label | Predicted | Correct |",
        "| --- | ---: | ---: |",
    ]
    lines.extend(_label_rows(result))
    lines.extend(["", "### Entities", ""])
    if comparison.unjudged:
        lines.extend(
            [
                "**Warning:** the model predicted entities with no committed",
                "judgement. Add rows for them to the judgement file before",
                "treating this section as complete:",
                "",
            ]
        )
        lines.extend(
            f"- Sentence {prediction.sentence_number}: `{_escape(prediction.text)}` "
            f"(`{prediction.label}`)"
            for prediction in comparison.unjudged
        )
        lines.append("")
    lines.extend(_entity_table(result))
    lines.extend(
        [
            "",
            "### Recommendation",
            "",
            f"**{verdict}.** {reason}",
            "",
        ]
    )
    return lines


def _entity_table(result: LanguageResult) -> list[str]:
    judgement_by_key = {judgement.key: judgement for judgement in result.judgements}
    lines = [
        "| # | Sentence | Entity | Label | Correct | Homograph |",
        "| ---: | ---: | --- | --- | :---: | :---: |",
    ]
    for index, prediction in enumerate(result.measurement.predictions, start=1):
        judgement = judgement_by_key.get(prediction.key)
        correct = "yes" if judgement and judgement.correct else "no"
        homograph = "yes" if judgement and judgement.homograph else "no"
        if judgement is None:
            correct = "unjudged"
            homograph = "unjudged"
        lines.append(
            f"| {index} | {prediction.sentence_number} | `{_escape(prediction.text)}` | "
            f"`{prediction.label}` | {correct} | {homograph} |"
        )
    return lines


def _label_rows(result: LanguageResult) -> list[str]:
    judgement_by_key = {judgement.key: judgement for judgement in result.judgements}
    counts: dict[str, list[int]] = {}
    for prediction in result.measurement.predictions:
        entry = counts.setdefault(prediction.label, [0, 0])
        entry[0] += 1
        judgement = judgement_by_key.get(prediction.key)
        if judgement and judgement.correct:
            entry[1] += 1
    rows = sorted(
        counts.items(),
        key=lambda item: LABELS.index(item[0]) if item[0] in LABELS else len(LABELS),
    )
    return [f"| `{label}` | {found} | {correct} |" for label, (found, correct) in rows]


def _language_name(language: str) -> str:
    return {"de": "German", "it": "Italian", "fr": "French"}[language]


def _percent(value: float | None) -> str:
    return "n/a" if value is None else f"{value:.1%}"


def _escape(text: str) -> str:
    return text.replace("|", "\\|").replace("\n", " ")


def _repo_relative(path: Path) -> str:
    try:
        return str(path.resolve().relative_to(Path(__file__).resolve().parents[3]))
    except ValueError:
        return str(path)


def _mib(value: int) -> float:
    return value / (1024 * 1024)


def _gib(value: int) -> str:
    return f"{value / (1024**3):.1f}"


def build_pipeline(language: str, model_dir: Path, package: str) -> Any:
    """Construct the tokenize+ner pipeline with the named NER package."""
    import stanza

    return stanza.Pipeline(
        lang=language,
        model_dir=str(model_dir),
        processors="tokenize,ner",
        package={"ner": package},
        download_method=stanza.DownloadMethod.NONE,
        verbose=False,
    )


def download_models(model_dir: Path) -> None:
    """Download each language's named NER package into ``model_dir``."""
    import stanza

    for language in LANGUAGES:
        stanza.download(
            language,
            model_dir=str(model_dir),
            processors="tokenize,ner",
            package={"ner": SAMPLES[language].package},
            resources_url=STANZA_RESOURCES_URL,
            model_url=stanza_model_url(language),
            verbose=False,
        )


def _validated_output_path(value: Path) -> Path:
    """Resolve --output and keep it inside the repository.

    The report is a tracked artifact, so a path outside the repository (or one
    that climbs out with ``..``) is rejected rather than written.
    """
    if ".." in value.parts:
        raise SystemExit(f"--output must not traverse parent directories: {value}")
    resolved = (REPO_ROOT / value if not value.is_absolute() else value).resolve()
    if not resolved.is_relative_to(REPO_ROOT):
        raise SystemExit(f"--output must stay inside the repository: {value}")
    return resolved


def _validated_model_dir(value: Path) -> Path:
    """Resolve --model-dir, rejecting a parent-directory escape."""
    expanded = value.expanduser()
    if ".." in expanded.parts:
        raise SystemExit(f"--model-dir must not traverse parent directories: {value}")
    return expanded.resolve()


def _host_info() -> HostInfo:
    return HostInfo(
        hostname=platform.node(),
        platform=platform.platform(),
        cpu_count=os.cpu_count() or 0,
        total_memory_bytes=_total_memory_bytes(),
        measured_at=datetime.now(UTC).replace(microsecond=0).isoformat(),
    )


def _total_memory_bytes() -> int:
    try:
        return os.sysconf("SC_PAGE_SIZE") * os.sysconf("SC_PHYS_PAGES")
    except (AttributeError, OSError, ValueError):
        return 0


def _worker(language: str, model_dir: Path) -> WorkerMeasurement:
    if language not in LANGUAGES:
        raise SystemExit(f"unsupported language: {language}")
    sample = SAMPLES[language]
    start = perf_counter()
    try:
        pipeline = build_pipeline(language, model_dir, sample.package)
    except Exception as error:
        raise SystemExit(_skip(f"{language} Stanza model unavailable: {error}")) from error
    load_seconds = perf_counter() - start
    text = sample.sample_path.read_text(encoding="utf-8")
    measurement = measure_pipeline(text, pipeline)
    peak_rss_bytes = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss * 1024
    return WorkerMeasurement(
        sentence_count=measurement.sentence_count,
        token_count=measurement.token_count,
        load_seconds=load_seconds,
        peak_rss_bytes=peak_rss_bytes,
        median_latency_ms=measurement.median_latency_ms,
        predictions=measurement.predictions,
    )


def _skip(message: str) -> int:
    print(f"SKIP: {message}", file=sys.stderr)
    return EXIT_SKIPPED


def _measure_one(language: str, model_dir: Path) -> WorkerMeasurement | None:
    # The child process takes only values from the fixed language set and a
    # validated local path, so no caller-controlled text reaches its argv.
    if language not in LANGUAGES:
        raise ValueError(f"unsupported language: {language!r}")
    model_dir = _validated_model_dir(model_dir)
    completed = subprocess.run(  # noqa: S603 - fixed interpreter and validated arguments
        [
            sys.executable,
            "-m",
            "mouseion_nlp.ner_measurement",
            "--measure-one",
            language,
            "--model-dir",
            str(model_dir),
        ],
        capture_output=True,
        text=True,
        check=False,
        shell=False,
    )
    if completed.returncode == EXIT_SKIPPED:
        print(completed.stderr, file=sys.stderr, end="")
        return None
    if completed.returncode != EXIT_OK:
        raise RuntimeError(
            f"{language} measurement failed with status {completed.returncode}: "
            f"{completed.stderr.strip()}"
        )
    payload = json.loads(completed.stdout)
    return WorkerMeasurement(
        sentence_count=payload["sentence_count"],
        token_count=payload["token_count"],
        load_seconds=payload["load_seconds"],
        peak_rss_bytes=payload["peak_rss_bytes"],
        median_latency_ms=payload["median_latency_ms"],
        predictions=tuple(EntityPrediction(**prediction) for prediction in payload["predictions"]),
    )


def run(
    model_dir: Path,
    output_path: Path,
    *,
    samples: Mapping[str, LanguageSample] = SAMPLES,
    download: bool = False,
) -> int:
    """Measure every language and write the report only when all succeed."""
    if download:
        try:
            download_models(model_dir)
        except Exception as error:  # noqa: BLE001 - a failed download is unavailable
            return _skip(f"model download failed: {error}")
    results: list[LanguageResult] = []
    for language, sample in samples.items():
        measurement = _measure_one(language, model_dir)
        if measurement is None:
            return _skip(f"{language} Stanza model unavailable")
        judgements = load_judgements(sample)
        results.append(
            LanguageResult(
                sample=sample,
                measurement=measurement,
                judgements=judgements,
                comparison=compare_entities(measurement.predictions, judgements),
            )
        )
    import stanza

    report = render_report(
        results,
        ReportProvenance(
            stanza_version=stanza.__version__,
            resources_commit=STANZA_RESOURCES_COMMIT,
            host=_host_info(),
            generator_command=GENERATOR_COMMAND,
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK


def main(argv: Sequence[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model-dir", type=Path, default=DEFAULT_MODEL_DIR)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument("--download", action="store_true")
    parser.add_argument("--measure-one", choices=LANGUAGES)
    args = parser.parse_args(argv)
    if args.measure_one is not None:
        measurement = _worker(args.measure_one, _validated_model_dir(args.model_dir))
        print(
            json.dumps(
                {
                    "sentence_count": measurement.sentence_count,
                    "token_count": measurement.token_count,
                    "load_seconds": measurement.load_seconds,
                    "peak_rss_bytes": measurement.peak_rss_bytes,
                    "median_latency_ms": measurement.median_latency_ms,
                    "predictions": [
                        {
                            "sentence_number": prediction.sentence_number,
                            "text": prediction.text,
                            "label": prediction.label,
                        }
                        for prediction in measurement.predictions
                    ],
                }
            )
        )
        return EXIT_OK
    return run(
        _validated_model_dir(args.model_dir),
        _validated_output_path(args.output),
        download=args.download,
    )


if __name__ == "__main__":
    raise SystemExit(main())

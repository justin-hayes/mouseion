from __future__ import annotations

import json
from pathlib import Path

import pytest

from mouseion_nlp import ner_measurement
from mouseion_nlp.ner_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    EntityJudgement,
    EntityPrediction,
    HostInfo,
    LanguageSample,
    ReportProvenance,
    WorkerMeasurement,
    compare_entities,
    load_judgements,
    measure_pipeline,
    recommendation,
    render_report,
    run,
)


def entity(text: str, label: str) -> object:
    return type("Entity", (), {"text": text, "type": label})()


def sentence(text: str, entities: list[object] | None = None, tokens: int = 1) -> object:
    return type(
        "Sentence",
        (),
        {"text": text, "entities": entities or [], "tokens": [object() for _ in range(tokens)]},
    )()


def doc(*sentences: object) -> object:
    return type("Doc", (), {"sentences": list(sentences)})()


def sample(tmp_path: Path, language: str = "fr") -> LanguageSample:
    text = "Candide aimait Cunégonde.\n"
    sample_path = tmp_path / f"{language}.txt"
    sample_path.write_text(text, encoding="utf-8")
    import hashlib

    judgement_path = tmp_path / f"{language}.judgements.json"
    judgement_path.write_text(
        json.dumps(
            {
                "sample_sha256": hashlib.sha256(text.encode("utf-8")).hexdigest(),
                "judgements": [],
            }
        ),
        encoding="utf-8",
    )
    return LanguageSample(
        language=language,
        title="Candide",
        source_url="https://www.gutenberg.org/ebooks/4650",
        sample_path=sample_path,
        sample_sha256=hashlib.sha256(text.encode("utf-8")).hexdigest(),
        judgement_path=judgement_path,
        package="wikinergold_charlm",
        model_revision="caeb7742148cb0368e4a0f2c68a0f7b09bc22880",
        transformer_variant="wikinergold_camembert-large",
    )


def test_measure_pipeline_collects_entities_and_median_latency(monkeypatch) -> None:
    whole = doc(
        sentence("Candide aimait Cunégonde.", tokens=4),
        sentence("Il partit pour Paris.", tokens=4),
        sentence("Rien ne changea.", tokens=3),
    )
    first = doc(sentence("Candide aimait Cunégonde.", [entity("Candide", "PER")], tokens=4))
    second = doc(sentence("Il partit pour Paris.", [entity("Paris", "LOC")], tokens=4))
    third = doc(sentence("Rien ne changea.", [], tokens=3))
    results = iter((whole, first, second, third))
    times = iter((0.0, 1.0, 10.0, 12.0, 20.0, 21.0))
    monkeypatch.setattr(ner_measurement, "perf_counter", lambda: next(times))

    measurement = measure_pipeline(
        "Candide aimait Cunégonde. Il partit pour Paris. Rien ne changea.",
        lambda _text: next(results),
    )

    assert measurement.sentence_count == 3
    assert measurement.token_count == 11
    assert measurement.median_latency_ms == pytest.approx(1000.0)
    assert measurement.predictions == (
        EntityPrediction(sentence_number=1, text="Candide", label="PER"),
        EntityPrediction(sentence_number=2, text="Paris", label="LOC"),
    )


def test_compare_entities_counts_correct_homographs_and_flags_unjudged() -> None:
    predictions = (
        EntityPrediction(1, "Candide", "PER"),
        EntityPrediction(1, "Paris", "LOC"),
        EntityPrediction(2, "Wolf", "PER"),
        EntityPrediction(3, "Mystery", "MISC"),
    )
    judgements = (
        EntityJudgement(1, "Candide", "PER", correct=True, homograph=True),
        EntityJudgement(1, "Paris", "LOC", correct=False, homograph=False),
        EntityJudgement(2, "Wolf", "PER", correct=True, homograph=True),
        EntityJudgement(9, "Stale", "PER", correct=True, homograph=False),
    )

    comparison = compare_entities(predictions, judgements)

    assert comparison.judged_count == 3
    assert comparison.correct_count == 2
    assert comparison.homograph_count == 2
    assert comparison.homograph_correct_count == 2
    assert comparison.unjudged == (EntityPrediction(3, "Mystery", "MISC"),)
    assert comparison.stale == (EntityJudgement(9, "Stale", "PER", correct=True, homograph=False),)
    assert comparison.precision == pytest.approx(2 / 3)


def test_load_judgements_rejects_a_changed_sample(tmp_path: Path) -> None:
    language_sample = sample(tmp_path)
    language_sample.sample_path.write_text("changed\n", encoding="utf-8")

    with pytest.raises(ValueError, match="sample changed"):
        load_judgements(language_sample)


def test_render_report_shows_provenance_measurements_and_recommendations(tmp_path: Path) -> None:
    language_sample = sample(tmp_path)
    measurement = WorkerMeasurement(
        sentence_count=3,
        token_count=11,
        load_seconds=2.5,
        peak_rss_bytes=300 * 1024 * 1024,
        median_latency_ms=12.5,
        predictions=(
            EntityPrediction(1, "Candide", "PER"),
            EntityPrediction(1, "Paris", "LOC"),
            EntityPrediction(2, "Wolf", "PER"),
        ),
    )
    judgements = (
        EntityJudgement(1, "Candide", "PER", correct=True, homograph=True),
        EntityJudgement(1, "Paris", "LOC", correct=True, homograph=False),
        EntityJudgement(2, "Wolf", "PER", correct=False, homograph=True),
    )
    result = ner_measurement.LanguageResult(
        sample=language_sample,
        measurement=measurement,
        judgements=judgements,
        comparison=compare_entities(measurement.predictions, judgements),
    )
    provenance = ReportProvenance(
        stanza_version="1.15.1",
        resources_commit="569db9d983a47931673d7d265361ca93af85d176",
        host=HostInfo(
            hostname="probe",
            platform="Linux-test",
            cpu_count=8,
            total_memory_bytes=16 * 1024**3,
            measured_at="2026-12-01T00:00:00+00:00",
        ),
        generator_command="measure-ner",
    )

    report = render_report((result,), provenance)

    assert "# Named-Entity Recognition Probe" in report
    assert "`1.15.1`" in report
    assert "`569db9d983a47931673d7d265361ca93af85d176`" in report
    assert "probe" in report
    assert "Candide" in report
    assert "wikinergold_charlm" in report
    assert "Load time" in report
    assert "Peak RSS" in report
    assert "Median per-sentence latency" in report
    assert "Entities found" in report
    assert "Entities correct" in report
    assert "Person homographs" in report
    assert "Recommendation" in report
    assert "wikinergold_camembert-large" in report
    assert render_report((result,), provenance) == report


def test_recommendation_adopts_only_a_judged_sample_over_the_precision_floor() -> None:
    strong = _comparison(judged=20, correct=18, homograph_count=2, homograph_correct=2)
    weak = _comparison(judged=20, correct=10, homograph_count=2, homograph_correct=2)
    unjudged = _comparison(
        judged=19, correct=19, homograph_count=0, homograph_correct=0, unjudged=1
    )
    small = _comparison(judged=5, correct=5, homograph_count=0, homograph_correct=0)
    homograph_weak = _comparison(judged=20, correct=20, homograph_count=2, homograph_correct=1)

    assert recommendation(strong)[0] == "Adopt"
    assert recommendation(weak)[0] == "Try the transformer variant"
    assert recommendation(unjudged)[0] == "Try the transformer variant"
    assert recommendation(small)[0] == "Try the transformer variant"
    assert recommendation(homograph_weak)[0] == "Try the transformer variant"


def _comparison(
    *, judged: int, correct: int, homograph_count: int, homograph_correct: int, unjudged: int = 0
):
    predictions = tuple(
        EntityPrediction(index, f"entity-{index}", "PER") for index in range(judged + unjudged)
    )
    judgements = tuple(
        EntityJudgement(index, f"entity-{index}", "PER", correct=index < correct, homograph=False)
        for index in range(judged)
    )
    homographs = tuple(
        EntityJudgement(
            index,
            f"entity-{index}",
            "PER",
            correct=index < homograph_correct,
            homograph=True,
        )
        for index in range(homograph_count)
    )
    judgement_map = {judgement.key: judgement for judgement in judgements}
    judgement_map.update({judgement.key: judgement for judgement in homographs})
    return compare_entities(predictions, tuple(judgement_map.values()))


def test_run_skips_and_writes_nothing_when_a_model_is_unavailable(
    tmp_path: Path, monkeypatch, capsys
) -> None:
    samples = {"fr": sample(tmp_path)}

    def unavailable(language: str, model_dir: Path) -> WorkerMeasurement | None:
        return None

    monkeypatch.setattr(ner_measurement, "_measure_one", unavailable)
    output = tmp_path / "report.md"

    status = run(tmp_path / "models", output, samples=samples)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_run_writes_the_report_only_when_every_model_measured(tmp_path: Path, monkeypatch) -> None:
    language_sample = sample(tmp_path)
    monkeypatch.setattr(
        ner_measurement,
        "_measure_one",
        lambda language, model_dir: WorkerMeasurement(
            sentence_count=1,
            token_count=1,
            load_seconds=0.1,
            peak_rss_bytes=1024,
            median_latency_ms=1.0,
            predictions=(),
        ),
    )
    output = tmp_path / "report.md"

    status = run(tmp_path / "models", output, samples={"fr": language_sample})

    assert status == EXIT_OK
    assert output.exists()
    assert "wikinergold_charlm" in output.read_text(encoding="utf-8")


def test_output_must_stay_inside_the_repository() -> None:
    assert ner_measurement._validated_output_path(Path("doc/evidence/ner-probe.md")) == (
        ner_measurement.REPO_ROOT / "doc" / "evidence" / "ner-probe.md"
    )

    with pytest.raises(SystemExit):
        ner_measurement._validated_output_path(Path("../escape.md"))
    with pytest.raises(SystemExit):
        ner_measurement._validated_output_path(Path("/var/elsewhere.md"))


def test_model_dir_rejects_a_parent_directory_escape() -> None:
    assert ner_measurement._validated_model_dir(Path("/models")) == Path("/models")

    with pytest.raises(SystemExit):
        ner_measurement._validated_model_dir(Path("../models"))


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def test_measure_one_parses_the_worker_payload(monkeypatch) -> None:
    payload = {
        "sentence_count": 2,
        "token_count": 8,
        "load_seconds": 1.5,
        "peak_rss_bytes": 2048,
        "median_latency_ms": 4.0,
        "predictions": [{"sentence_number": 1, "text": "Candide", "label": "PER"}],
    }
    monkeypatch.setattr(
        ner_measurement.subprocess,
        "run",
        lambda *args, **kwargs: type(
            "Completed", (), {"returncode": 0, "stdout": json.dumps(payload), "stderr": ""}
        )(),
    )

    measurement = ner_measurement._measure_one("fr", Path("/models"))

    assert measurement is not None
    assert measurement.sentence_count == 2
    assert measurement.peak_rss_bytes == 2048
    assert measurement.predictions == (EntityPrediction(1, "Candide", "PER"),)


def test_measure_one_returns_none_on_skip_and_raises_on_failure(monkeypatch, capsys) -> None:
    monkeypatch.setattr(
        ner_measurement.subprocess,
        "run",
        lambda *args, **kwargs: type(
            "Completed", (), {"returncode": EXIT_SKIPPED, "stdout": "", "stderr": "SKIP: missing"}
        )(),
    )
    assert ner_measurement._measure_one("fr", Path("/models")) is None
    assert "SKIP" in capsys.readouterr().err

    monkeypatch.setattr(
        ner_measurement.subprocess,
        "run",
        lambda *args, **kwargs: type(
            "Completed", (), {"returncode": 1, "stdout": "", "stderr": "boom"}
        )(),
    )
    with pytest.raises(RuntimeError, match="status 1"):
        ner_measurement._measure_one("fr", Path("/models"))


def test_worker_measures_the_sample_in_this_process(tmp_path: Path, monkeypatch) -> None:
    language_sample = sample(tmp_path)
    monkeypatch.setattr(ner_measurement, "SAMPLES", {"fr": language_sample})
    monkeypatch.setattr(
        ner_measurement, "build_pipeline", lambda language, model_dir, package: object()
    )
    monkeypatch.setattr(
        ner_measurement,
        "measure_pipeline",
        lambda text, pipeline: ner_measurement.PipelineMeasurement(
            sentence_count=1,
            token_count=1,
            median_latency_ms=2.0,
            predictions=(EntityPrediction(1, "Candide", "PER"),),
        ),
    )
    monkeypatch.setattr(
        ner_measurement.resource,
        "getrusage",
        lambda who: type("Usage", (), {"ru_maxrss": 1024})(),
    )

    measurement = ner_measurement._worker("fr", tmp_path)

    assert measurement.sentence_count == 1
    assert measurement.peak_rss_bytes == 1024 * 1024
    assert measurement.predictions == (EntityPrediction(1, "Candide", "PER"),)


def test_worker_prints_skip_when_the_model_cannot_load(monkeypatch, capsys) -> None:
    def unavailable(language: str, model_dir: Path, package: str) -> object:
        raise RuntimeError("model not downloaded")

    monkeypatch.setattr(ner_measurement, "build_pipeline", unavailable)

    with pytest.raises(SystemExit) as exit_info:
        ner_measurement._worker("fr", Path("/models"))

    assert exit_info.value.code == EXIT_SKIPPED
    assert "SKIP" in capsys.readouterr().err


def test_main_measure_one_prints_json(monkeypatch, capsys) -> None:
    monkeypatch.setattr(
        ner_measurement,
        "_worker",
        lambda language, model_dir: WorkerMeasurement(
            sentence_count=1,
            token_count=2,
            load_seconds=0.5,
            peak_rss_bytes=1024,
            median_latency_ms=3.0,
            predictions=(EntityPrediction(1, "Candide", "PER"),),
        ),
    )

    status = ner_measurement.main(["--measure-one", "fr", "--model-dir", "/models"])

    assert status == EXIT_OK
    payload = json.loads(capsys.readouterr().out)
    assert payload["predictions"] == [{"sentence_number": 1, "text": "Candide", "label": "PER"}]


@pytest.mark.parametrize("language", ner_measurement.LANGUAGES)
def test_committed_judgements_match_their_sample(language: str) -> None:
    language_sample = ner_measurement.SAMPLES[language]

    judgements = load_judgements(language_sample)

    assert judgements
    assert len({judgement.key for judgement in judgements}) == len(judgements)


def test_run_skips_and_writes_nothing_when_a_download_fails(
    tmp_path: Path, monkeypatch, capsys
) -> None:
    def failed(model_dir: Path) -> None:
        raise RuntimeError("network unavailable")

    monkeypatch.setattr(ner_measurement, "download_models", failed)
    output = tmp_path / "report.md"

    status = run(tmp_path / "models", output, samples={"fr": sample(tmp_path)}, download=True)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err

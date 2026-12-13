from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import italian_clitic_measurement
from mouseion_nlp.italian_clitic_measurement import EXIT_OK, EXIT_SKIPPED, measure, run


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Dandoglielo, fallo.\n", encoding="utf-8")
    return path


class UnavailableProducer:
    def __init__(self) -> None:
        pass

    def warmup(self, language: str) -> None:
        raise RuntimeError("model not downloaded")


class AvailableProducer:
    def __init__(self) -> None:
        pass

    def warmup(self, language: str) -> None:
        return None

    def analyze(self, text: str, language: str, document: object) -> SimpleNamespace:
        return SimpleNamespace(sentences=[])

    def model_version(self, language: str) -> str:
        return "test-model"


def test_skipped_run_exits_with_distinct_status_and_writes_nothing(
    tmp_path: Path, monkeypatch, capsys
) -> None:
    monkeypatch.setattr(italian_clitic_measurement, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(italian_clitic_measurement, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "Italian Clitic-Host Precision Evidence" in report
    assert "SKIP" in report


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def token(
    surface: str,
    raw_lemma: str,
    canonical_lemma: str,
    pos: str,
):
    return SimpleNamespace(
        surface=surface,
        raw_lemma=raw_lemma,
        canonical_lemma=canonical_lemma,
        pos=pos,
    )


def corpus():
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Dandoglielo, fallo.",
                tokens=[
                    token("Dandoglielo", "dandogliere", "dare", "VERB"),
                    token(",", ",", ",", "PUNCT"),
                    token("fallo", "fallo", "fare", "VERB"),
                    token(".", ".", ".", "PUNCT"),
                ],
            ),
            SimpleNamespace(
                text="Il fallo, mettilo.",
                tokens=[
                    token("Il", "il", "il", "DET"),
                    token("fallo", "fallo", "fallo", "NOUN"),
                    token(",", ",", ",", "PUNCT"),
                    token("mettilo", "mettere", "mettere", "VERB"),
                    token(".", ".", ".", "PUNCT"),
                ],
            ),
        ]
    )


def test_measure_counts_recoveries_and_reviewed_rows() -> None:
    measurement = measure(corpus())

    assert measurement.sentence_count == 2
    assert measurement.token_count == 9
    assert measurement.recovery_count == 3, "the determiner noun is not a recovery"
    assert measurement.lemma_change_count == 2
    assert measurement.closed_imperative_count == 2
    assert measurement.clitic_suffix_count == 1
    assert measurement.form_counts == (("dandoglielo", 1), ("fallo", 1), ("mettilo", 1))
    assert measurement.lemma_pairs == (
        ("dandogliere", "dare", 1),
        ("fallo", "fare", 1),
    )
    assert measurement.reviewed_rows == 2
    assert measurement.reviewed_false_positives == 0
    assert [row.surface for row in measurement.spot_checks] == ["Dandoglielo", "fallo"]

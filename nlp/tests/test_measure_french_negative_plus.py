from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import french_negative_plus_measurement
from mouseion_nlp.french_negative_plus_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Il ne boit plus.\n", encoding="utf-8")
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
    monkeypatch.setattr(french_negative_plus_measurement, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(french_negative_plus_measurement, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    assert "French Negative *plus* Precision Evidence" in output.read_text(encoding="utf-8")


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def token(surface: str, pos: str, polarity: str | None):
    return SimpleNamespace(
        surface=surface,
        pos=pos,
        raw_lemma=surface,
        canonical_lemma=surface,
        morphology={} if polarity is None else {"Polarity": polarity},
    )


def corpus():
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Il ne boit plus.",
                tokens=[
                    token("Il", "PRON", None),
                    token("ne", "ADV", None),
                    token("boit", "VERB", None),
                    token("plus", "PART", "Neg"),
                    token(".", "PUNCT", None),
                ],
            ),
            SimpleNamespace(
                text="Il est plus étroit, plus d'un million restent.",
                tokens=[
                    token("Il", "PRON", None),
                    token("est", "VERB", None),
                    token("plus", "ADV", None),
                    token("étroit", "ADJ", None),
                    token("plus", "ADV", None),
                    token("d'un", "ADP", None),
                    token("million", "NOUN", None),
                    token("restent", "VERB", None),
                ],
            ),
            SimpleNamespace(
                text="Un plus grand, un plus.",
                tokens=[
                    token("Un", "DET", None),
                    token("plus", "NOUN", "Neg"),
                    token(".", "PUNCT", None),
                ],
            ),
        ]
    )


def test_measure_counts_retags_and_kept_plus() -> None:
    measurement = measure(corpus())

    assert measurement.sentence_count == 3
    assert measurement.token_count == 16
    assert measurement.plus_count == 4
    assert measurement.retagged_count == 1
    assert measurement.comparative_count == 2
    assert measurement.other_plus_count == 0
    assert measurement.missed_negative_count == 1, "a negative noun is a real miss"
    assert measurement.reviewed_rows == 1
    assert measurement.reviewed_false_positives == 0
    assert measurement.spot_checks[0].ordinal == 3
    assert measurement.spot_checks[0].sentence == "Il ne boit plus."


def test_measure_counts_an_unrelated_plus_as_other() -> None:
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(text="Un plus.", tokens=[token("plus", "NOUN", None)]),
        ]
    )

    measurement = measure(corpus)

    assert measurement.other_plus_count == 1
    assert measurement.comparative_count == 0
    assert measurement.missed_negative_count == 0


def retag_corpus(count: int) -> SimpleNamespace:
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text=f"Il ne boit plus {number}.",
                tokens=[token("plus", "PART", "Neg")],
            )
            for number in range(count)
        ]
    )


def test_spot_checks_stop_at_the_limit() -> None:
    measurement = measure(retag_corpus(french_negative_plus_measurement.SPOT_CHECK_LIMIT + 5))

    assert measurement.retagged_count == french_negative_plus_measurement.SPOT_CHECK_LIMIT + 5
    assert measurement.reviewed_rows == french_negative_plus_measurement.SPOT_CHECK_LIMIT


def test_reviewed_false_positives_lower_precision(monkeypatch) -> None:
    monkeypatch.setattr(
        french_negative_plus_measurement,
        "REVIEWED_FALSE_POSITIVES",
        {(15, 0): "comparative marked negative"},
    )

    measurement = measure(retag_corpus(15))

    assert measurement.reviewed_rows == 15
    assert measurement.reviewed_false_positives == 1
    report = render_report(
        measurement,
        ReportProvenance(
            source_title="title",
            source_url="url",
            source_sha256="hash",
            stanza_version="stanza",
            generator_command="command",
        ),
    )
    assert "| Precision on the reviewed rows | 93.3% |" in report
    assert "false positive — comparative marked negative" in report


def test_a_thin_reviewed_sample_claims_no_precision(monkeypatch) -> None:
    monkeypatch.setattr(
        french_negative_plus_measurement,
        "REVIEWED_FALSE_POSITIVES",
        {(1, 3): "comparative marked negative"},
    )

    measurement = measure(corpus())
    report = render_report(
        measurement,
        ReportProvenance(
            source_title="title",
            source_url="url",
            source_sha256="hash",
            stanza_version="stanza",
            generator_command="command",
        ),
    )

    assert "| Precision on the reviewed rows | insufficient sample (" in report
    assert "1 of 15 reviewed rewrites" in report
    assert "0.0%" not in report
    assert "false positive — comparative marked negative" in report


def test_render_report_escapes_pipes_in_the_spot_check_context() -> None:
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Il ne boit plus | jamais.",
                tokens=[token("plus", "PART", "Neg")],
            )
        ]
    )

    report = render_report(
        measure(corpus),
        ReportProvenance(
            source_title="title",
            source_url="url",
            source_sha256="hash",
            stanza_version="stanza",
            generator_command="command",
        ),
    )

    assert "Il ne boit plus \\| jamais." in report

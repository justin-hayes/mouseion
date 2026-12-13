from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import italian_pronominal_measurement
from mouseion_nlp.italian_pronominal_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Mi pento.\n", encoding="utf-8")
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
    monkeypatch.setattr(italian_pronominal_measurement, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(italian_pronominal_measurement, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "Italian Inherently Pronominal Precision Evidence" in report
    assert "SKIP" in report


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def token(  # noqa: PLR0913 - mirrors the emitted token fields the measurement reads
    surface: str,
    raw_lemma: str,
    canonical_lemma: str,
    pos: str,
    *,
    head: int = 0,
    dependency: str = "root",
):
    return SimpleNamespace(
        surface=surface,
        raw_lemma=raw_lemma,
        canonical_lemma=canonical_lemma,
        pos=pos,
        head=head,
        dependency=dependency,
    )


def corpus():
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Mi pento.",
                tokens=[
                    token("Mi", "mi", "mi", "PRON", head=1, dependency="iobj"),
                    token("pento", "pentire", "pentirsi", "VERB"),
                ],
            ),
            SimpleNamespace(
                text="Devi fidarti.",
                tokens=[
                    token("Devi", "dovere", "dovere", "AUX", head=1, dependency="aux"),
                    token("fidarti", "fidare", "fidarsi", "VERB"),
                ],
            ),
            SimpleNamespace(
                text="Il pentimento.",
                tokens=[
                    token("pentimento", "pentimento", "pentimento", "NOUN"),
                ],
            ),
        ]
    )


def test_measure_counts_recoveries_and_reviewed_rows() -> None:
    measurement = measure(corpus())

    assert measurement.sentence_count == 3
    assert measurement.token_count == 5
    assert measurement.recovery_count == 2
    assert measurement.lemma_change_count == 2
    assert measurement.dependent_count == 1
    assert measurement.enclitic_count == 1
    assert measurement.headword_counts == (("fidarsi", 1), ("pentirsi", 1))
    assert measurement.lemma_pairs == (
        ("fidare", "fidarsi", 1),
        ("pentire", "pentirsi", 1),
    )
    assert measurement.reviewed_rows == 2
    assert measurement.reviewed_false_positives == 0
    assert [row.surface for row in measurement.spot_checks] == ["pento", "fidarti"]


def test_measure_counts_a_recovery_whose_canonical_lemma_the_analyzer_already_had() -> None:
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Mi pento.",
                tokens=[
                    token("Mi", "mi", "mi", "PRON", head=1, dependency="expl"),
                    token("pento", "pentirsi", "pentirsi", "VERB"),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.recovery_count == 1
    assert measurement.lemma_change_count == 0
    assert measurement.reviewed_rows == 0


def recovery_corpus(surfaces: list[tuple[str, str, str]]) -> SimpleNamespace:
    tokens = []
    for ordinal, (surface, raw_lemma, headword) in enumerate(surfaces):
        tokens.append(token(surface, raw_lemma, headword, "VERB"))
        tokens.append(token("mi", "mi", "mi", "PRON", head=ordinal * 2, dependency="expl"))
    return SimpleNamespace(
        sentences=[SimpleNamespace(text=" ".join(s for s, _, _ in surfaces), tokens=tokens)]
    )


def test_spot_checks_stop_at_the_limit_while_forms_are_distinct(monkeypatch) -> None:
    monkeypatch.setattr(italian_pronominal_measurement, "SPOT_CHECK_LIMIT", 2)

    measurement = measure(
        recovery_corpus(
            [
                ("pento", "pentire", "pentirsi"),
                ("fido", "fidare", "fidarsi"),
                ("lamento", "lamentare", "lamentarsi"),
            ]
        )
    )

    assert [row.surface for row in measurement.spot_checks] == ["pento", "fido"]


def test_spot_checks_fill_the_sample_with_repeated_forms(monkeypatch) -> None:
    monkeypatch.setattr(italian_pronominal_measurement, "SPOT_CHECK_LIMIT", 3)

    measurement = measure(
        recovery_corpus([("pento", "pentire", "pentirsi"), ("pento", "pentire", "pentirsi")])
    )

    assert [row.surface for row in measurement.spot_checks] == ["pento", "pento"]


def test_render_report_escapes_pipes_in_the_spot_check_context() -> None:
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Mi pento | davvero.",
                tokens=[
                    token("pento", "pentire", "pentirsi", "VERB"),
                ],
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

    assert "Mi pento \\| davvero." in report

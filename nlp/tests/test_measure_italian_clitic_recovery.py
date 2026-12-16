from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import italian_clitic_measurement
from mouseion_nlp.italian_clitic_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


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


RECOVERY_FORMS = {
    "dillo": ("dillare", "dire"),
    "fallo": ("fallo", "fare"),
    "mettilo": ("mettilare", "mettere"),
}


def recovery_corpus(surfaces: list[str]) -> SimpleNamespace:
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text=" ".join(surfaces),
                tokens=[token(surface, *RECOVERY_FORMS[surface], "VERB") for surface in surfaces],
            )
        ]
    )


def test_measure_skips_a_recovery_whose_canonical_lemma_is_not_the_emitted_one() -> None:
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="dillo.",
                tokens=[
                    token("dillo", "dillare", "dillare", "VERB"),
                    token(".", ".", ".", "PUNCT"),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.recovery_count == 0


def test_spot_checks_stop_at_the_limit_while_forms_are_distinct(monkeypatch) -> None:
    monkeypatch.setattr(italian_clitic_measurement, "SPOT_CHECK_LIMIT", 2)

    measurement = measure(recovery_corpus(["dillo", "fallo", "mettilo"]))

    assert [row.surface for row in measurement.spot_checks] == ["dillo", "fallo"]


def test_spot_checks_fill_the_sample_with_repeated_forms(monkeypatch) -> None:
    monkeypatch.setattr(italian_clitic_measurement, "SPOT_CHECK_LIMIT", 3)

    measurement = measure(recovery_corpus(["dillo", "dillo", "fallo"]))

    assert [row.surface for row in measurement.spot_checks] == ["dillo", "fallo", "dillo"]


def test_render_report_states_insufficient_sample_for_a_thin_closed_list() -> None:
    report = render_report(
        measure(corpus()),
        ReportProvenance(
            source_title="title",
            source_url="url",
            source_sha256="hash",
            stanza_version="stanza",
            generator_command="command",
        ),
    )

    assert "| Precision on the reviewed rows | insufficient sample (" in report
    assert "2 of 15 reviewed rewrites" in report
    assert "5 of 7 listed lemmas have no reviewed rewrite" in report
    assert "`stare`" in report
    assert "| Precision on the reviewed rows | 100.0% |" not in report


def test_render_report_escapes_pipes_in_the_spot_check_context() -> None:
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Dillo | fallo.",
                tokens=[token("dillo", "dillare", "dire", "VERB")],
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

    assert "Dillo \\| fallo." in report

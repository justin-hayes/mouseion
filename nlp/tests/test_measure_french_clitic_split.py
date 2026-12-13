from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import french_clitic_measurement
from mouseion_nlp.french_clitic_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Donne-le-moi.\n", encoding="utf-8")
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
    monkeypatch.setattr(french_clitic_measurement, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(french_clitic_measurement, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "French Hyphenated-Imperative Split Precision Evidence" in report
    assert "SKIP" in report


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def word(surface: str, lemma: str, pos: str) -> SimpleNamespace:
    return SimpleNamespace(surface=surface, canonical_lemma=lemma, pos=pos)


def multiword(written_form: str, first: int, last: int) -> SimpleNamespace:
    return SimpleNamespace(
        written_form=written_form, first_word_ordinal=first, last_word_ordinal=last
    )


def corpus() -> SimpleNamespace:
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Donne-le-moi du pain.",
                tokens=[
                    word("Donne", "donner", "VERB"),
                    word("le", "le", "PRON"),
                    word("moi", "moi", "PRON"),
                    word("de", "de", "ADP"),
                    word("le", "le", "DET"),
                    word("pain", "pain", "NOUN"),
                    word(".", ".", "PUNCT"),
                ],
                multiword_tokens=[
                    multiword("Donne-le-moi", 0, 2),
                    # An analyzer contraction is not this rule's split.
                    multiword("du", 3, 4),
                ],
            ),
            SimpleNamespace(
                text="Vas-y.",
                tokens=[
                    word("Vas", "aller", "VERB"),
                    word("y", "y", "PRON"),
                    word(".", ".", "PUNCT"),
                ],
                multiword_tokens=[multiword("Vas-y", 0, 1)],
            ),
        ]
    )


def test_measure_counts_rule_splits_and_reviewed_rows() -> None:
    measurement = measure(corpus())

    assert measurement.sentence_count == 2
    assert measurement.token_count == 10
    assert measurement.split_count == 2
    assert measurement.form_counts == (("donne-le-moi", 1), ("vas-y", 1))
    assert measurement.lemma_pairs == (
        ("Donne", "donner", 1),
        ("Vas", "aller", 1),
    )
    assert measurement.reviewed_rows == 2
    assert measurement.reviewed_false_positives == 0
    assert [(row.written_form, row.clitics) for row in measurement.spot_checks] == [
        ("Donne-le-moi", ("le", "moi")),
        ("Vas-y", ("y",)),
    ]


def test_measure_ignores_a_hyphenated_multiword_that_is_not_a_verb_cluster() -> None:
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="a-t-il.",
                tokens=[
                    word("a", "avoir", "AUX"),
                    word("-t-il", "lui", "PRON"),
                    word(".", ".", "PUNCT"),
                ],
                multiword_tokens=[multiword("a-t-il", 0, 1)],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.split_count == 0


def split_corpus(surfaces: list[str]) -> SimpleNamespace:
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text=" ".join(surfaces),
                tokens=[
                    token
                    for surface in surfaces
                    for token in (word(surface, "donner", "VERB"), word("moi", "moi", "PRON"))
                ],
                multiword_tokens=[
                    multiword(f"{surface}-moi", ordinal * 2, ordinal * 2 + 1)
                    for ordinal, surface in enumerate(surfaces)
                ],
            )
        ]
    )


def test_spot_checks_stop_at_the_limit_while_forms_are_distinct(monkeypatch) -> None:
    monkeypatch.setattr(french_clitic_measurement, "SPOT_CHECK_LIMIT", 2)

    measurement = measure(split_corpus(["Donne", "Attends", "Prends"]))

    assert [row.host for row in measurement.spot_checks] == ["Donne", "Attends"]


def test_spot_checks_fill_the_sample_with_repeated_forms(monkeypatch) -> None:
    monkeypatch.setattr(french_clitic_measurement, "SPOT_CHECK_LIMIT", 3)

    measurement = measure(split_corpus(["Donne", "Donne", "Attends"]))

    assert [row.host for row in measurement.spot_checks] == ["Donne", "Attends", "Donne"]


def test_render_report_escapes_pipes_in_the_spot_check_context() -> None:
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Donne-le-moi | vite.",
                tokens=[
                    word("Donne", "donner", "VERB"),
                    word("le", "le", "PRON"),
                    word("moi", "moi", "PRON"),
                ],
                multiword_tokens=[multiword("Donne-le-moi", 0, 2)],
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

    assert "Donne-le-moi \\| vite." in report

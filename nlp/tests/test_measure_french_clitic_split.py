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


def word(surface: str, lemma: str, pos: str, start: int = 0, end: int = 0) -> SimpleNamespace:
    return SimpleNamespace(
        surface=surface,
        canonical_lemma=lemma,
        pos=pos,
        location=SimpleNamespace(start_offset=start, end_offset=end),
    )


def multiword(written_form: str, first: int, last: int, start: int, end: int) -> SimpleNamespace:
    return SimpleNamespace(
        written_form=written_form,
        first_word_ordinal=first,
        last_word_ordinal=last,
        location=SimpleNamespace(start_offset=start, end_offset=end),
    )


def corpus() -> SimpleNamespace:
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Donne-le-moi du pain.",
                tokens=[
                    word("Donne", "donner", "VERB", 0, 5),
                    word("le", "le", "PRON", 6, 8),
                    word("moi", "moi", "PRON", 9, 12),
                    word("de", "de", "ADP", 13, 15),
                    word("le", "le", "DET", 13, 15),
                    word("pain", "pain", "NOUN", 16, 20),
                    word(".", ".", "PUNCT", 20, 21),
                ],
                multiword_tokens=[
                    multiword("Donne-le-moi", 0, 2, 0, 12),
                    # An analyzer contraction is not this rule's split.
                    multiword("du", 3, 4, 13, 15),
                ],
            ),
            SimpleNamespace(
                text="Vas-y.",
                tokens=[
                    word("Vas", "aller", "VERB", 0, 3),
                    word("y", "y", "PRON", 4, 5),
                    word(".", ".", "PUNCT", 5, 6),
                ],
                multiword_tokens=[multiword("Vas-y", 0, 1, 0, 5)],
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
                    word("a", "avoir", "AUX", 0, 1),
                    word("-t-il", "lui", "PRON", 1, 6),
                    word(".", ".", "PUNCT", 6, 7),
                ],
                multiword_tokens=[multiword("a-t-il", 0, 1, 0, 6)],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.split_count == 0


def test_measure_ignores_a_shared_span_analyzer_multiword() -> None:
    """A Stanza expansion gives every word the written span; only the rule's
    per-word spans count as a split."""
    corpus = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Mario vuole mangiarlo.",
                tokens=[
                    word("mangiar", "mangiare", "VERB", 12, 21),
                    word("lo", "lo", "PRON", 12, 21),
                ],
                multiword_tokens=[multiword("mangiarlo", 0, 1, 12, 21)],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.split_count == 0


def split_corpus(surfaces: list[str]) -> SimpleNamespace:
    tokens: list[SimpleNamespace] = []
    multiwords: list[SimpleNamespace] = []
    offset = 0
    for surface in surfaces:
        host_start = offset
        host_end = offset + len(surface)
        clitic_start = host_end + 1
        clitic_end = clitic_start + len("moi")
        tokens += [
            word(surface, "donner", "VERB", host_start, host_end),
            word("moi", "moi", "PRON", clitic_start, clitic_end),
        ]
        multiwords.append(
            multiword(f"{surface}-moi", len(tokens) - 2, len(tokens) - 1, host_start, clitic_end)
        )
        offset = clitic_end + 1
    return SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text=" ".join(f"{surface}-moi" for surface in surfaces),
                tokens=tokens,
                multiword_tokens=multiwords,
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
                    word("Donne", "donner", "VERB", 0, 5),
                    word("le", "le", "PRON", 6, 8),
                    word("moi", "moi", "PRON", 9, 12),
                ],
                multiword_tokens=[multiword("Donne-le-moi", 0, 2, 0, 12)],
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

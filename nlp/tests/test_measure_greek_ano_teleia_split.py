from __future__ import annotations

import runpy
import sys
from pathlib import Path
from types import SimpleNamespace

import pytest

from mouseion_nlp import greek_ano_teleia_measurement
from mouseion_nlp.greek_ano_teleia_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("δίνει· και.\n", encoding="utf-8")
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
    module = greek_ano_teleia_measurement
    monkeypatch.setattr(module, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    module = greek_ano_teleia_measurement
    monkeypatch.setattr(module, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "Greek Ano-Teleia Split Precision Evidence" in report
    assert "test-model" in report


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def token(  # noqa: PLR0913 - mirrors the token fields a measurement row reads
    surface: str,
    raw_lemma: str,
    canonical_lemma: str,
    pos: str,
    start: int,
    end: int,
):
    return SimpleNamespace(
        surface=surface,
        raw_lemma=raw_lemma,
        canonical_lemma=canonical_lemma,
        pos=pos,
        location=SimpleNamespace(start_offset=start, end_offset=end),
    )


def sentence(text: str, tokens: list[SimpleNamespace]) -> SimpleNamespace:
    return SimpleNamespace(text=text, tokens=tokens)


def test_measure_counts_a_glued_ano_teleia_split_and_analyzed_word() -> None:
    text = "δίνει· και."
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("δίνει", "δίνω", "δίνω", "VERB", 0, 5),
                    token("·", "·", "·", "PUNCT", 5, 6),
                    token("και", "και", "και", "CCONJ", 7, 10),
                    token(".", ".", ".", "PUNCT", 10, 11),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.sentence_count == 1
    assert measurement.token_count == 4
    assert measurement.ano_teleia_count == 1
    assert measurement.glued_count == 1
    assert measurement.split_count == 1
    assert measurement.standalone_count == 0
    assert measurement.missed_count == 0
    assert measurement.analyzed_word_count == 1
    assert measurement.form_counts == (("δίνει", 1),)
    assert measurement.reviewed_rows == 1
    assert measurement.reviewed_false_positives == 0
    row = measurement.spot_checks[0]
    assert (row.word, row.raw_lemma, row.canonical_lemma, row.pos) == (
        "δίνει",
        "δίνω",
        "δίνω",
        "VERB",
    )
    assert (row.punctuation, row.punctuation_pos) == ("·", "PUNCT")


def test_measure_ignores_a_spaced_ano_teleia() -> None:
    text = "λόγος · και."
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("λόγος", "λόγος", "λόγος", "NOUN", 0, 5),
                    token("·", "·", "·", "PUNCT", 6, 7),
                    token("και", "και", "και", "CCONJ", 8, 11),
                    token(".", ".", ".", "PUNCT", 11, 12),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.ano_teleia_count == 1
    assert measurement.glued_count == 0
    assert measurement.split_count == 0
    assert measurement.standalone_count == 1
    assert measurement.missed_count == 0


def test_measure_ignores_a_word_internal_middle_dot() -> None:
    text = "α·β και."
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("α·β", "α·β", "α·β", "NOUN", 0, 3),
                    token("και", "και", "και", "CCONJ", 4, 7),
                    token(".", ".", ".", "PUNCT", 7, 8),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.ano_teleia_count == 0
    assert measurement.glued_count == 0
    assert measurement.missed_count == 0


def test_measure_does_not_count_a_punctuation_only_word() -> None:
    text = "· και."
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("·", "·", "·", "PUNCT", 0, 1),
                    token("και", "και", "και", "CCONJ", 2, 5),
                    token(".", ".", ".", "PUNCT", 5, 6),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.ano_teleia_count == 1
    assert measurement.glued_count == 0
    assert measurement.standalone_count == 1


def test_measure_separates_the_split_from_a_mark_the_tokenizer_already_emitted() -> None:
    text = "δίνει· και."
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("δίνει", "δίνω", "δίνω", "VERB", 0, 5),
                    token("·", "·", "·", "PUNCT", 5, 6),
                ],
            )
        ]
    )

    split = measure(corpus, frozenset({5}))
    already_standalone = measure(corpus, frozenset())

    assert (split.split_count, split.standalone_count) == (1, 0)
    assert (already_standalone.split_count, already_standalone.standalone_count) == (0, 1)


def test_measure_counts_a_fused_mark_the_split_missed() -> None:
    text = "δίνει· και."
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    # The split did not run: the mark is still inside the word.
                    token("δίνει·", "δίνω", "δίνω", "VERB", 0, 6),
                    token("και", "και", "και", "CCONJ", 7, 10),
                    token(".", ".", ".", "PUNCT", 10, 11),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.ano_teleia_count == 1
    assert measurement.glued_count == 1
    assert measurement.split_count == 0
    assert measurement.missed_count == 1
    assert measurement.analyzed_word_count == 0


def test_measure_counts_an_empty_sentence() -> None:
    corpus = SimpleNamespace(sentences=[sentence("και.", [])])

    measurement = measure(corpus)

    assert (measurement.token_count, measurement.ano_teleia_count) == (0, 0)
    assert (measurement.glued_count, measurement.split_count) == (0, 0)
    assert (measurement.standalone_count, measurement.missed_count) == (0, 0)


def test_measure_skips_a_split_mark_that_does_not_follow_its_word() -> None:
    text = "δίνει·"
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    # The word token stops short of the mark, so they are not
                    # adjacent even though the source glued them.
                    token("δίνει", "δίνω", "δίνω", "VERB", 0, 4),
                    token("·", "·", "·", "PUNCT", 5, 6),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.glued_count == 1
    assert measurement.split_count == 1
    assert measurement.analyzed_word_count == 0


def test_measure_skips_a_preceding_token_that_is_punctuation() -> None:
    text = "δίνει·"
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("δίνει", "δίνω", "δίνω", "PUNCT", 0, 5),
                    token("·", "·", "·", "PUNCT", 5, 6),
                ],
            )
        ]
    )

    measurement = measure(corpus)

    assert measurement.split_count == 1
    assert measurement.analyzed_word_count == 0


def test_spot_checks_stop_at_the_limit_while_words_are_distinct(monkeypatch) -> None:
    module = greek_ano_teleia_measurement
    monkeypatch.setattr(module, "SPOT_CHECK_LIMIT", 2)
    text = "δίνει· τρέχει· γράφει·"
    tokens = [
        token("δίνει", "δίνω", "δίνω", "VERB", 0, 5),
        token("·", "·", "·", "PUNCT", 5, 6),
        token("τρέχει", "τρέχω", "τρέχω", "VERB", 7, 13),
        token("·", "·", "·", "PUNCT", 13, 14),
        token("γράφει", "γράφω", "γράφω", "VERB", 15, 21),
        token("·", "·", "·", "PUNCT", 21, 22),
    ]
    corpus = SimpleNamespace(sentences=[sentence(text, tokens)])

    measurement = measure(corpus)

    assert [row.word for row in measurement.spot_checks] == ["δίνει", "τρέχει"]


def test_spot_checks_fill_the_cap_with_repeated_words(monkeypatch) -> None:
    module = greek_ano_teleia_measurement
    monkeypatch.setattr(module, "SPOT_CHECK_LIMIT", 4)
    text = "δίνει· τρέχει· δίνει· τρέχει·"
    tokens = [
        token("δίνει", "δίνω", "δίνω", "VERB", 0, 5),
        token("·", "·", "·", "PUNCT", 5, 6),
        token("τρέχει", "τρέχω", "τρέχω", "VERB", 7, 13),
        token("·", "·", "·", "PUNCT", 13, 14),
        token("δίνει", "δίνω", "δίνω", "VERB", 15, 20),
        token("·", "·", "·", "PUNCT", 20, 21),
        token("τρέχει", "τρέχω", "τρέχω", "VERB", 22, 28),
        token("·", "·", "·", "PUNCT", 28, 29),
    ]
    corpus = SimpleNamespace(sentences=[sentence(text, tokens)])

    measurement = measure(corpus)

    # One row per distinct word is short of the cap, so duplicates fill it in
    # document order.
    assert [row.word for row in measurement.spot_checks] == [
        "δίνει",
        "τρέχει",
        "δίνει",
        "τρέχει",
    ]


def test_render_report_escapes_pipes_in_the_spot_check_context() -> None:
    text = "δίνει· | και."
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("δίνει", "δίνω", "δίνω", "VERB", 0, 5),
                    token("·", "·", "·", "PUNCT", 5, 6),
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

    assert "δίνει· \\| και." in report


def test_script_entry_point_parses_paths_and_exits_with_run_status(
    monkeypatch, tmp_path: Path
) -> None:
    module = greek_ano_teleia_measurement
    script = Path(__file__).resolve().parents[1] / "scripts" / "measure_greek_ano_teleia_split.py"
    source = write_input(tmp_path)
    output = tmp_path / "report.md"
    calls: list[tuple[Path, Path]] = []

    def fake_run(input_path: Path, output_path: Path) -> int:
        calls.append((input_path, output_path))
        return EXIT_SKIPPED

    monkeypatch.setattr(module, "run", fake_run)
    monkeypatch.setattr(sys, "argv", [str(script), "--input", str(source), "--output", str(output)])

    with pytest.raises(SystemExit) as exit_info:
        runpy.run_path(str(script), run_name="__main__")

    assert exit_info.value.code == EXIT_SKIPPED
    assert calls == [(source, output)]

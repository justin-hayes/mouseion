from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import french_compound_measurement
from mouseion_nlp.french_compound_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def word(  # noqa: PLR0913 - mirrors the Stanza word fields the fake token exposes
    text: str, lemma: str, upos: str, start: int, end: int, *, id: int = 1, head: int = 0
):
    return SimpleNamespace(
        text=text,
        lemma=lemma,
        upos=upos,
        feats=None,
        start_char=start,
        end_char=end,
        id=id,
        head=head,
        deprel="dep",
        xpos=None,
    )


def token(text: str, *words: SimpleNamespace):
    start = words[0].start_char if words else 0
    end = words[-1].end_char if words else start + len(text)
    return SimpleNamespace(text=text, start_char=start, end_char=end, words=list(words))


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Notre rendez-vous approche.\n", encoding="utf-8")
    return path


class UnavailableProducer:
    def __init__(self, **_: object) -> None:
        pass

    def warmup(self, language: str) -> None:
        raise RuntimeError("model not downloaded")


class AvailableProducer:
    def __init__(self, **_: object) -> None:
        pass

    def warmup(self, language: str) -> None:
        return None

    def analyze(self, text: str, language: str, document: object) -> SimpleNamespace:
        return SimpleNamespace(sentences=[])

    def model_version(self, language: str) -> str:
        return "test-model"


def test_measure_reports_a_rejoined_compound_with_its_pieces() -> None:
    text = "Notre rendez-vous approche ."
    raw_tokens = [
        token("Notre", word("Notre", "son", "DET", 0, 5)),
        token("rendez", word("rendez", "rendre", "NOUN", 6, 12, id=2)),
        token("-vous", word("vous", "vous", "PRON", 12, 17, id=3)),
        token("approche", word("approche", "approcher", "VERB", 18, 26, id=4)),
        token(".", word(".", ".", "PUNCT", 27, 28, id=5)),
    ]
    raw_sentences = [SimpleNamespace(text=text, tokens=raw_tokens)]
    corpus = SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=[None] * 4)])

    measurement = measure(corpus, raw_sentences)

    assert measurement.merge_count == 1
    assert measurement.token_count == 4
    row = measurement.spot_checks[0]
    assert (row.written_form, row.canonical_lemma, row.upos) == (
        "rendez-vous",
        "rendez-vous",
        "NOUN",
    )
    assert row.pieces == "rendez (rendre) + -vous (vous)"


def test_render_reports_precision_and_reviewed_rows() -> None:
    measurement = french_compound_measurement.Measurement(
        sentence_count=1,
        token_count=4,
        merge_count=1,
        form_counts=(("rendez-vous", 1),),
        spot_checks=(
            french_compound_measurement.Merge(
                sentence_number=1,
                sentence="Notre rendez-vous approche .",
                written_form="rendez-vous",
                pieces="rendez (rendre) + -vous (vous)",
                canonical_lemma="rendez-vous",
                upos="NOUN",
            ),
        ),
        reviewed_rows=1,
        reviewed_false_positives=0,
    )

    report = render_report(
        measurement,
        ReportProvenance(
            source_title="Book",
            source_url="https://example.invalid/book",
            source_sha256="abc",
            stanza_version="1.15.1",
            generator_command="measure",
        ),
    )

    assert "French Compound-ReMerge Precision Evidence" in report
    assert "| Precision on the reviewed rows | insufficient sample (" in report
    assert "1 of 15 reviewed rewrites" in report
    assert "| Precision on the reviewed rows | 100.0% |" not in report
    assert "| 1 | `rendez-vous` |" in report


def test_skipped_run_exits_with_distinct_status_and_writes_nothing(
    tmp_path: Path, monkeypatch, capsys
) -> None:
    monkeypatch.setattr(french_compound_measurement, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(french_compound_measurement, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "French Compound-ReMerge Precision Evidence" in report
    assert "SKIP" in report


def test_completed_run_replays_the_pipeline_through_the_capturing_analyzer(
    tmp_path: Path, monkeypatch
) -> None:
    analyzed: list[str] = []

    def fake_pipeline(language: str):
        def analyze(value: str) -> SimpleNamespace:
            analyzed.append(value)
            return SimpleNamespace(sentences=[])

        return analyze

    class CapturingProducer:
        def __init__(self, *, pipeline_factory) -> None:
            self.factory = pipeline_factory

        def warmup(self, language: str) -> None:
            # The run's capturing analyzer wraps the real pipeline factory.
            self.factory(language)("Notre rendez-vous approche.")

        def analyze(self, text: str, language: str, document: object) -> SimpleNamespace:
            return SimpleNamespace(sentences=[])

        def model_version(self, language: str) -> str:
            return "test-model"

    monkeypatch.setattr(
        french_compound_measurement,
        "_stanza_pipeline",
        fake_pipeline,
    )
    monkeypatch.setattr(french_compound_measurement, "Producer", CapturingProducer)
    output = tmp_path / "report.md"

    assert run(write_input(tmp_path), output) == EXIT_OK
    assert analyzed == ["Notre rendez-vous approche."]


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def test_spot_checks_cap_the_sample_one_per_form_then_document_order(monkeypatch) -> None:
    monkeypatch.setattr(french_compound_measurement, "SPOT_CHECK_LIMIT", 2)

    def merge(sentence_number: int, written_form: str):
        return french_compound_measurement.Merge(
            sentence_number=sentence_number,
            sentence="context",
            written_form=written_form,
            pieces="a + b",
            canonical_lemma=written_form,
            upos="NOUN",
        )

    duplicate_forms = [merge(3, "a-b"), merge(1, "a-b")]
    sample = french_compound_measurement._spot_checks(duplicate_forms)
    assert [row.sentence_number for row in sample] == [1, 3]

    distinct_forms = [merge(3, "a-b"), merge(1, "a-c"), merge(2, "a-d")]
    sample = french_compound_measurement._spot_checks(distinct_forms)
    assert [row.written_form for row in sample] == ["a-b", "a-c"]

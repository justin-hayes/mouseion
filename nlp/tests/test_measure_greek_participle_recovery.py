from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import greek_participle_measurement
from mouseion_nlp.greek_participle_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Ήμουν κουρασμένος.\n", encoding="utf-8")
    return path


class UnavailableProducer:
    def warmup(self, language: str) -> None:
        raise RuntimeError("model not downloaded")


class AvailableProducer:
    def warmup(self, language: str) -> None:
        return None

    def analyze(self, text: str, language: str, document: object) -> SimpleNamespace:
        tokens = [
            SimpleNamespace(
                surface="κουρασμένος",
                raw_lemma="κουράζω",
                canonical_lemma="κουρασμένοσ",
                pos="VERB",
                location=SimpleNamespace(start_offset=8, end_offset=19),
            )
        ]
        return SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=tokens)])

    def greek_participle_repairs(self) -> dict[int, tuple[str, str, str, str, str, str]]:
        return {8: ("κουρασμένος", "κουράζω", "κουράζω", "VERB", "κουρασμένοσ", "VERB")}

    def model_version(self, language: str) -> str:
        return "test-model"


def test_skipped_run_exits_with_distinct_status_and_writes_nothing(
    tmp_path: Path, monkeypatch, capsys
) -> None:
    module = greek_participle_measurement
    monkeypatch.setattr(module, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    module = greek_participle_measurement
    monkeypatch.setattr(module, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "Greek Participle-Recovery Precision Evidence" in report
    assert "test-model" in report
    assert "| Recovered tokens | 1 |" in report


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def token(  # noqa: PLR0913 - mirrors the token fields a measurement row reads
    surface: str, raw_lemma: str, canonical_lemma: str, pos: str, start: int, end: int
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


def test_measure_classifies_a_citation_and_an_inflected_form() -> None:
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                "κουρασμένος αγαπημένη",
                [
                    token("κουρασμένος", "κουράζω", "κουρασμένοσ", "VERB", 0, 11),
                    token("αγαπημένη", "αγαπημένομαι", "αγαπημένοσ", "VERB", 12, 21),
                ],
            )
        ]
    )
    repairs = {
        0: ("κουρασμένος", "κουράζω", "κουράζω", "VERB", "κουρασμένοσ", "VERB"),
        12: ("αγαπημένη", "αγαπημένομαι", "αγαπημένομαι", "VERB", "αγαπημένοσ", "VERB"),
    }

    measurement = measure(corpus, repairs)

    assert measurement.recovery_count == 2
    assert measurement.citation_count == 1
    assert measurement.inflected_form_count == 1
    assert measurement.lemma_pairs == (
        ("αγαπημένομαι", "αγαπημένοσ", 1),
        ("κουράζω", "κουρασμένοσ", 1),
    )


def test_reviewed_rows_bind_to_the_reviewed_corpus_hash() -> None:
    corpus = SimpleNamespace(
        sentences=[
            sentence("κουρασμένος", [token("κουρασμένος", "κουράζω", "κουρασμένοσ", "VERB", 0, 11)])
        ]
    )
    repairs = {0: ("κουρασμένος", "κουράζω", "κουράζω", "VERB", "κουρασμένοσ", "VERB")}
    verdict = frozenset({(1, "κουρασμένος", "κουράζω")})

    reviewed = measure(
        corpus,
        repairs,
        source_sha256="abc",
        reviewed_corpus_sha256="abc",
        reviewed_occurrences=verdict,
    )
    other = measure(
        corpus,
        repairs,
        source_sha256="def",
        reviewed_corpus_sha256="abc",
        reviewed_occurrences=verdict,
    )

    assert reviewed.reviewed_rows == 1
    assert reviewed.reviewed_false_positives == 1
    assert reviewed.reviewed_corpus
    assert other.reviewed_rows == 0
    assert not other.reviewed_corpus


def test_render_reports_precision_and_every_spot_check() -> None:
    corpus = SimpleNamespace(
        sentences=[
            sentence("κουρασμένος", [token("κουρασμένος", "κουράζω", "κουρασμένοσ", "VERB", 0, 11)])
        ]
    )
    repairs = {0: ("κουρασμένος", "κουράζω", "κουράζω", "VERB", "κουρασμένοσ", "VERB")}
    measurement = measure(corpus, repairs)
    provenance = ReportProvenance(
        source_title="Book",
        source_url="https://example.test/book",
        source_sha256="a" * 64,
        stanza_version="stanza-test",
        generator_command="generate",
    )

    report = render_report(measurement, provenance)

    assert "| Recovered tokens | 1 |" in report
    assert "| Spot-check rows reviewed | 0 |" in report
    assert (
        "| 1 | `κουρασμένος` | VERB `κουράζω` | VERB `κουρασμένοσ` | citation | not reviewed |"
        " κουρασμένος |"
    ) in report
    assert "| Precision | insufficient sample (" in report
    assert "0 of 15 reviewed rewrites" in report
    assert "this input is not the reviewed corpus" in report
    assert "not claimed" not in report
    assert "a" * 64 in report


def test_render_reports_a_per_row_verdict() -> None:
    corpus = SimpleNamespace(
        sentences=[
            sentence("κουρασμένος", [token("κουρασμένος", "κουράζω", "κουρασμένοσ", "VERB", 0, 11)])
        ]
    )
    repairs = {0: ("κουρασμένος", "κουράζω", "κουράζω", "VERB", "κουρασμένοσ", "VERB")}
    measurement = measure(
        corpus,
        repairs,
        source_sha256="abc",
        reviewed_corpus_sha256="abc",
        reviewed_occurrences=frozenset({(1, "κουρασμένος", "κουράζω")}),
    )
    provenance = ReportProvenance(
        source_title="Book",
        source_url="https://example.test/book",
        source_sha256="abc",
        stanza_version="stanza-test",
        generator_command="generate",
    )

    report = render_report(measurement, provenance)

    assert "| Precision on the reviewed rows | insufficient sample (" in report
    assert "1 of 15 reviewed rewrites" in report
    assert "329 of 330 listed lemmas have no reviewed rewrite" in report
    assert "0.0%" not in report
    assert (
        "| 1 | `κουρασμένος` | VERB `κουράζω` | VERB `κουρασμένοσ` | citation | false positive |"
        " κουρασμένος |"
    ) in report


def test_committed_report_exists_with_provenance() -> None:
    """The script's default output is the committed evidence report."""
    report = Path("doc/evidence/greek-participle-recovery-precision.md")
    if not report.is_file():
        raise AssertionError("the committed evidence report is missing")
    text = report.read_text(encoding="utf-8")
    assert "Greek Participle-Recovery Precision Evidence" in text
    assert "Stanza version" in text

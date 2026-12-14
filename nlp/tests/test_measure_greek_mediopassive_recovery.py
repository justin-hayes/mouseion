from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

import pytest

from mouseion_nlp import greek_mediopassive_measurement
from mouseion_nlp.greek_mediopassive_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Χάθηκα στα στενά.\n", encoding="utf-8")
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
                surface="Χάθηκα",
                raw_lemma="χάνω",
                canonical_lemma="χάνομαι",
                pos="VERB",
                location=SimpleNamespace(start_offset=0, end_offset=6),
            )
        ]
        return SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=tokens)])

    def greek_mediopassive_repairs(self) -> dict[int, tuple[str, str, str, str, str, str, str]]:
        return {0: ("Χάθηκα", "χάνω", "χάνω", "VERB", "χάνομαι", "VERB", "voice-passive")}

    def model_version(self, language: str) -> str:
        return "test-model"


def test_skipped_run_exits_with_distinct_status_and_writes_nothing(
    tmp_path: Path, monkeypatch, capsys
) -> None:
    module = greek_mediopassive_measurement
    monkeypatch.setattr(module, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    module = greek_mediopassive_measurement
    monkeypatch.setattr(module, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "Greek Mediopassive Full-Lemma Recovery Precision Evidence" in report
    assert "test-model" in report
    assert "| Recovered mediopassives | 1 |" in report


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


def test_measure_counts_voice_passive_and_ending_recoveries() -> None:
    text = "Χάθηκα και χάνεσαι"
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("Χάθηκα", "χάνω", "χάνομαι", "VERB", 0, 6),
                    token("και", "και", "και", "CCONJ", 7, 10),
                    token("χάνεσαι", "χάνω", "χάνομαι", "VERB", 11, 18),
                ],
            )
        ]
    )
    recoveries = {
        0: ("Χάθηκα", "χάνω", "χάνω", "VERB", "χάνομαι", "VERB", "voice-passive"),
        11: ("χάνεσαι", "χάνω", "χάνω", "VERB", "χάνομαι", "VERB", "mediopassive-ending"),
    }

    measurement = measure(corpus, recoveries)

    assert measurement.recovery_count == 2
    assert measurement.lemma_change_count == 2
    assert measurement.voice_passive_count == 1
    assert measurement.mediopassive_ending_count == 1
    assert measurement.headword_counts == (("χάνομαι", 2),)
    assert measurement.lemma_pairs == (("χάνω", "χάνομαι", 2),)


def test_reviewed_rows_bind_to_the_reviewed_corpus_hash() -> None:
    corpus = SimpleNamespace(
        sentences=[sentence("Χάθηκα", [token("Χάθηκα", "χάνω", "χάνομαι", "VERB", 0, 6)])]
    )
    recoveries = {
        0: ("Χάθηκα", "χάνω", "χάνω", "VERB", "χάνομαι", "VERB", "voice-passive"),
    }
    verdict = frozenset({(1, "Χάθηκα", "χάνω")})

    reviewed = measure(
        corpus,
        recoveries,
        source_sha256="abc",
        reviewed_corpus_sha256="abc",
        reviewed_occurrences=verdict,
    )
    other = measure(
        corpus,
        recoveries,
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
        sentences=[sentence("Χάθηκα", [token("Χάθηκα", "χάνω", "χάνομαι", "VERB", 0, 6)])]
    )
    recoveries = {
        0: ("Χάθηκα", "χάνω", "χάνω", "VERB", "χάνομαι", "VERB", "voice-passive"),
    }
    measurement = measure(corpus, recoveries)
    provenance = ReportProvenance(
        source_title="Book",
        source_url="https://example.test/book",
        source_sha256="a" * 64,
        stanza_version="stanza-test",
        generator_command="generate",
    )

    report = render_report(measurement, provenance)

    assert "| Recovered mediopassives | 1 |" in report
    assert "| Spot-check rows reviewed | 0 |" in report
    assert (
        "| 1 | `Χάθηκα` | VERB `χάνω` | VERB `χάνομαι` | voice-passive | not reviewed | Χάθηκα |"
        in report
    )
    assert "| voice-passive | 0 | 0 | not claimed |" in report
    assert "a" * 64 in report


def test_render_reports_precision_by_rule_and_a_per_row_verdict() -> None:
    corpus = SimpleNamespace(
        sentences=[sentence("Χάθηκα", [token("Χάθηκα", "χάνω", "χάνομαι", "VERB", 0, 6)])]
    )
    recoveries = {
        0: ("Χάθηκα", "χάνω", "χάνω", "VERB", "χάνομαι", "VERB", "voice-passive"),
    }
    measurement = measure(
        corpus,
        recoveries,
        source_sha256="abc",
        reviewed_corpus_sha256="abc",
        reviewed_occurrences=frozenset({(1, "Χάθηκα", "χάνω")}),
    )
    provenance = ReportProvenance(
        source_title="Book",
        source_url="https://example.test/book",
        source_sha256="abc",
        stanza_version="stanza-test",
        generator_command="generate",
    )

    report = render_report(measurement, provenance)

    assert "| voice-passive | 1 | 1 | 0.0% |" in report
    assert (
        "| 1 | `Χάθηκα` | VERB `χάνω` | VERB `χάνομαι` | voice-passive | false positive | Χάθηκα |"
        in report
    )


def test_committed_report_measures_the_real_book() -> None:
    """The script's default output is the committed evidence report."""
    report = Path("doc/evidence/greek-mediopassive-recovery-precision.md")
    if not report.is_file():
        pytest.skip("the evidence report is generated in the heavy release run")
    text = report.read_text(encoding="utf-8")
    assert "Greek Mediopassive Full-Lemma Recovery Precision Evidence" in text
    assert "Stanza version" in text

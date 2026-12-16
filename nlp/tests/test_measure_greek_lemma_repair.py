from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

import pytest

from mouseion_nlp import greek_lemma_repair_measurement
from mouseion_nlp.greek_lemma_repair_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("είδα τον πατέρα.\n", encoding="utf-8")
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
                surface="είδα",
                raw_lemma="έδω",
                canonical_lemma="βλέπω",
                pos="VERB",
                location=SimpleNamespace(start_offset=0, end_offset=4),
            ),
            SimpleNamespace(
                surface="πατέρα",
                raw_lemma="πατέρα",
                canonical_lemma="πατέρασ",
                pos="NOUN",
                location=SimpleNamespace(start_offset=5, end_offset=11),
            ),
        ]
        return SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=tokens)])

    def greek_lemma_repairs(self) -> dict[int, tuple[str, str, str, str, str, str]]:
        return {
            0: ("είδα", "έδω", "έδω", "VERB", "βλέπω", "VERB"),
            5: ("πατέρα", "πατέρα", "πατέρα", "NOUN", "πατέρασ", "NOUN"),
        }

    def model_version(self, language: str) -> str:
        return "test-model"


def test_skipped_run_exits_with_distinct_status_and_writes_nothing(
    tmp_path: Path, monkeypatch, capsys
) -> None:
    module = greek_lemma_repair_measurement
    monkeypatch.setattr(module, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    module = greek_lemma_repair_measurement
    monkeypatch.setattr(module, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "Greek Lemma-Repair Precision Evidence" in report
    assert "test-model" in report
    assert "| Repaired tokens | 2 |" in report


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


def test_measure_counts_a_form_and_a_surface_headword_repair() -> None:
    text = "είδα τον πατέρα"
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                text,
                [
                    token("είδα", "έδω", "βλέπω", "VERB", 0, 4),
                    token("πατέρα", "πατέρα", "πατέρασ", "NOUN", 9, 15),
                ],
            )
        ]
    )
    repairs = {
        0: ("είδα", "έδω", "έδω", "VERB", "βλέπω", "VERB"),
        9: ("πατέρα", "πατέρα", "πατέρα", "NOUN", "πατέρασ", "NOUN"),
    }

    measurement = measure(corpus, repairs)

    assert measurement.repair_count == 2
    assert measurement.form_table_count == 2
    assert measurement.surface_headword_count == 0
    assert measurement.lemma_pairs == (("έδω", "βλέπω", 1), ("πατέρα", "πατέρασ", 1))


def test_measure_classifies_a_surface_headword_rewrite_and_a_upos_change() -> None:
    corpus = SimpleNamespace(
        sentences=[sentence("ίντερνετ", [token("ίντερνετ", "ίντερνοσ", "ίντερνετ", "NOUN", 0, 8)])]
    )
    repairs = {0: ("ίντερνετ", "ίντερνοσ", "ίντερνοσ", "ADJ", "ίντερνετ", "NOUN")}

    measurement = measure(corpus, repairs)

    assert measurement.surface_headword_count == 1
    assert measurement.upos_change_count == 1
    assert measurement.spot_checks[0].rule == "surface-headword"
    assert measurement.spot_checks[0].analyzer_upos == "ADJ"


def test_reviewed_rows_bind_to_the_reviewed_corpus_hash() -> None:
    corpus = SimpleNamespace(
        sentences=[sentence("είδα", [token("είδα", "έδω", "βλέπω", "VERB", 0, 4)])]
    )
    repairs = {0: ("είδα", "έδω", "έδω", "VERB", "βλέπω", "VERB")}
    verdict = frozenset({(1, "είδα", "έδω")})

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
        sentences=[sentence("είδα", [token("είδα", "έδω", "βλέπω", "VERB", 0, 4)])]
    )
    repairs = {0: ("είδα", "έδω", "έδω", "VERB", "βλέπω", "VERB")}
    measurement = measure(corpus, repairs)
    provenance = ReportProvenance(
        source_title="Book",
        source_url="https://example.test/book",
        source_sha256="a" * 64,
        stanza_version="stanza-test",
        generator_command="generate",
    )

    report = render_report(measurement, provenance)

    assert "| Repaired tokens | 1 |" in report
    assert "| Spot-check rows reviewed | 0 |" in report
    assert "| 1 | `είδα` | VERB `έδω` | VERB `βλέπω` | form-table | not reviewed | είδα |" in report
    assert "| form-table | 0 | 0 | not claimed |" in report
    assert "a" * 64 in report


def test_render_reports_precision_by_rule_and_a_per_row_verdict() -> None:
    corpus = SimpleNamespace(
        sentences=[sentence("είδα", [token("είδα", "έδω", "βλέπω", "VERB", 0, 4)])]
    )
    repairs = {0: ("είδα", "έδω", "έδω", "VERB", "βλέπω", "VERB")}
    measurement = measure(
        corpus,
        repairs,
        source_sha256="abc",
        reviewed_corpus_sha256="abc",
        reviewed_occurrences=frozenset({(1, "είδα", "έδω")}),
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
    assert "| form-table | 1 | 1 | insufficient sample (1 of 15 reviewed rewrites) |" in report
    assert "0.0%" not in report
    assert (
        "| 1 | `είδα` | VERB `έδω` | VERB `βλέπω` | form-table | false positive | είδα |" in report
    )


def test_committed_report_measures_the_real_book(tmp_path: Path) -> None:
    """The script's default output is the committed evidence report."""
    report = Path("doc/evidence/greek-lemma-repair-precision.md")
    if not report.is_file():
        pytest.skip("the evidence report is generated in the heavy release run")
    text = report.read_text(encoding="utf-8")
    assert "Greek Lemma-Repair Precision Evidence" in text
    assert "Stanza version" in text

"""The Greek tagging-input normalisation measurement (D7)."""

from __future__ import annotations

import hashlib
import json
from pathlib import Path
from types import SimpleNamespace

import pytest

from mouseion_nlp.greek_tagging_input_measurement import (
    EXIT_SKIPPED,
    Measurement,
    NormalisationRow,
    ReportProvenance,
    collect,
    measure,
    render_report,
    run,
)


def token(surface: str, start: int, end: int, lemma: str, upos: str) -> SimpleNamespace:
    return SimpleNamespace(
        surface=surface,
        raw_lemma=lemma,
        canonical_lemma=lemma.casefold(),
        pos=upos,
        location=SimpleNamespace(start_offset=start, end_offset=end),
    )


def corpus(*sentences: list[SimpleNamespace]) -> SimpleNamespace:
    return SimpleNamespace(sentences=[SimpleNamespace(tokens=list(tokens)) for tokens in sentences])


def test_collect_finds_all_caps_and_polytonic_tokens_only() -> None:
    text = "Η ΕΛΛΑΔΑ ΕΙΝΑΙ ψωμὶ."
    artifact = corpus(
        [
            token("Η", 0, 1, "ο", "DET"),
            token("ΕΛΛΑΔΑ", 2, 8, "ΕΛΛΑΔΑ", "NOUN"),
            token("ΕΙΝΑΙ", 9, 14, "ΕΙΝΑΙ", "NOUN"),
            token("ψωμὶ", 15, 19, "ψωμὶ", "PRON"),
            token(".", 19, 20, ".", "PUNCT"),
        ]
    )

    rows = collect("sample", text, artifact)

    assert [(row.surface, row.kind, row.normalized) for row in rows] == [
        ("ΕΛΛΑΔΑ", "all-caps", "ελλάδα"),
        ("ΕΙΝΑΙ", "all-caps", "είναι"),
        ("ψωμὶ", "polytonic", "ψωμί"),
    ]
    assert all(row.offset_preserved for row in rows)


def test_collect_records_an_offset_that_does_not_slice_back() -> None:
    text = "ΕΛΛΑΔΑ"
    artifact = corpus([token("ΑΛΛΗ", 0, 5, "άλλο", "NOUN")])

    row = collect("sample", text, artifact)[0]

    assert row.offset_preserved is False


def test_measure_counts_restored_unaccented_and_polytonic_rows() -> None:
    rows = [
        [
            NormalisationRow(
                "sample", 1, 0, 5, "ΕΙΝΑΙ", "είναι", "είμαι", "είμαι", "VERB", "all-caps", True
            ),
            NormalisationRow(
                "sample", 1, 6, 9, "ΠΟΤΕ", "ποτε", "ποτε", "ποτε", "ADV", "all-caps", True
            ),
            NormalisationRow(
                "sample", 1, 10, 14, "ψωμὶ", "ψωμί", "ψωμί", "ψωμί", "NOUN", "polytonic", True
            ),
        ]
    ]

    measurement = measure(rows, sentence_count=1, token_count=3)

    assert measurement.all_caps_count == 2
    assert measurement.polytonic_count == 1
    assert measurement.restored_count == 1
    assert measurement.unaccented_count == 1
    assert measurement.offset_preserved_count == 3
    assert measurement.reviewed_sources is False


def test_measure_applies_reviewed_verdicts_only_for_matching_hashes() -> None:
    rows = [
        [
            NormalisationRow(
                "sample", 1, 0, 5, "ΕΙΝΑΙ", "είναι", "ειμαι", "ειμαι", "NOUN", "all-caps", True
            ),
        ]
    ]
    verdicts = frozenset({("sample", 1, "ΕΙΝΑΙ")})

    reviewed = measure(
        rows,
        sentence_count=1,
        token_count=1,
        reviewed_source_hashes={"sample": "abc"},
        source_hashes={"sample": "abc"},
        reviewed_false_positives=verdicts,
    )
    stale = measure(
        rows,
        sentence_count=1,
        token_count=1,
        reviewed_source_hashes={"sample": "abc"},
        source_hashes={"sample": "def"},
        reviewed_false_positives=verdicts,
    )

    assert reviewed.reviewed_sources is True
    assert reviewed.reviewed_false_positives == 1
    assert stale.reviewed_sources is False
    assert stale.reviewed_false_positives == 0


def test_report_binds_sources_counts_and_verdicts() -> None:
    measurement = Measurement(
        sentence_count=1,
        token_count=3,
        all_caps_count=2,
        polytonic_count=1,
        restored_count=1,
        unaccented_count=1,
        offset_preserved_count=3,
        spot_checks=(
            NormalisationRow(
                "sample", 1, 0, 5, "ΕΙΝΑΙ", "είναι", "είμαι", "είμαι", "VERB", "all-caps", True
            ),
        ),
        reviewed_sources=True,
        reviewed_rows=1,
        reviewed_false_positives=0,
    )

    report = render_report(
        measurement,
        ReportProvenance(
            sources=(("Sample", "https://example.test/book", "abc"),),
            stanza_version="stanza-test",
            generator_command="measure",
        ),
    )

    assert "Sample" in report
    assert "`abc`" in report
    assert "| Precision on the reviewed rows | insufficient sample (" in report
    assert "1 of 15 reviewed rewrites" in report
    assert "| Precision on the reviewed rows | 100.0% |" not in report
    assert "`ΕΙΝΑΙ` | `είναι` | VERB `είμαι`" in report
    assert "| ok |" in report


def test_run_skips_without_models_and_writes_nothing(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    module = __import__(
        "mouseion_nlp.greek_tagging_input_measurement",
        fromlist=["Producer"],
    )
    source = tmp_path / "sample.txt"
    source.write_text("ΕΙΝΑΙ", encoding="utf-8")
    corpus_path = tmp_path / "corpus.json"
    corpus_path.write_text('{"strings": []}', encoding="utf-8")
    output = tmp_path / "report.md"

    class Unavailable:
        def warmup(self, _language: str) -> None:
            raise RuntimeError("no model")

    monkeypatch.setattr(module, "Producer", Unavailable)

    assert run(source, corpus_path, output) == EXIT_SKIPPED
    assert not output.exists()


def test_run_measures_the_sample_and_corpus_entries(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    module = __import__(
        "mouseion_nlp.greek_tagging_input_measurement",
        fromlist=["Producer"],
    )
    source = tmp_path / "sample.txt"
    source.write_text("ΕΙΝΑΙ", encoding="utf-8")
    corpus_path = tmp_path / "corpus.json"
    corpus_path.write_text(
        json.dumps(
            {
                "strings": [
                    {"id": "or-02", "text": "ΧΩΡΑ"},
                    {"id": "or-04", "text": "νόμος"},
                ]
            },
            ensure_ascii=False,
        ),
        encoding="utf-8",
    )
    output = tmp_path / "report.md"
    calls = []

    class FakeProducer:
        def warmup(self, _language: str) -> None:
            pass

        def model_version(self, _language: str) -> str:
            return "stanza-test"

        def analyze(self, text: str, _language: str, _document) -> SimpleNamespace:
            calls.append(text)
            surface = text[: len("ΕΙΝΑΙ")]
            return corpus([token(surface, 0, len(surface), surface, "NOUN")])

    monkeypatch.setattr(module, "Producer", FakeProducer)
    monkeypatch.setattr(
        module, "REVIEWED_CORPUS_SHA256", hashlib.sha256(corpus_path.read_bytes()).hexdigest()
    )

    assert run(source, corpus_path, output) == 0

    assert calls == ["ΕΙΝΑΙ", "ΧΩΡΑ"]
    report = output.read_text(encoding="utf-8")
    assert "| or-02 |" not in report
    assert "golden corpus" in report
    assert "Tokens | 2" in report

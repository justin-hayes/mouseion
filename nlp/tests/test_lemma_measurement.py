from __future__ import annotations

import json
from pathlib import Path
from types import SimpleNamespace

import pytest

from mouseion_nlp import lemma_measurement
from mouseion_nlp.lemma_measurement import (
    FRENCH_PROFILE,
    AnalyzedEntry,
    Provisioning,
    ReportProvenance,
    Word,
    _matches,
    _outcome,
    _overlapping_words,
    _stanza_lemma_error_table,
    analyze,
    declared_variant_dependencies,
    measure,
    model_sizes,
    render_report,
    run,
    token_boundaries_match,
)
from mouseion_nlp.producer import merge_french_dialogue_sentences, merge_italian_sentences

EXIT_OK = 0
EXIT_SKIPPED = 3


def word(surface: str, raw: str, canonical: str, start: int, end: int) -> Word:
    return Word(
        surface=surface,
        raw_lemma=raw,
        canonical_lemma=canonical,
        pos="VERB",
        start=start,
        end=end,
    )


def sample_corpus() -> list[dict]:
    return [
        {
            "id": "a",
            "category": "category",
            "text": "x y z",
            "sentences": [
                {
                    "targets": [
                        {"form": "x", "lemma": "good", "pos": "VERB", "span": [0, 1]},
                        {"form": "y", "lemma": "want", "pos": "NOUN", "span": [2, 3]},
                        {"form": "z", "lemma": "same", "pos": "ADV", "span": [4, 5]},
                    ]
                }
            ],
        }
    ]


def sample_results():
    current = [
        AnalyzedEntry(
            id="a",
            category="category",
            words=(
                word("x", "bad", "bad", 0, 1),
                word("y", "want", "want", 2, 3),
                word("z", "same", "same", 4, 5),
            ),
        )
    ]
    variant = [
        AnalyzedEntry(
            id="a",
            category="category",
            words=(
                word("x", "good", "good", 0, 1),
                word("y", "other", "other", 2, 3),
                word("z", "same", "same", 4, 5),
            ),
        )
    ]
    return measure(sample_corpus(), current, variant)


def test_overlapping_words_uses_half_open_spans() -> None:
    words = (word("a", "a", "a", 0, 3), word("b", "b", "b", 3, 6))

    assert _overlapping_words(words, [2, 4]) == words
    assert _overlapping_words(words, [6, 8]) == ()


def test_matches_is_case_insensitive() -> None:
    assert _matches(("Arrossire",), "arrossire")
    assert not _matches((), "arrossire")


def test_measure_classifies_fixed_broken_and_unchanged() -> None:
    results = sample_results()

    assert [result.current_match for result in results] == [False, True, True]
    assert [result.variant_match for result in results] == [True, False, True]
    assert [result.changed for result in results] == [True, True, False]


def test_render_report_includes_counts_tables_and_recommendation(tmp_path: Path) -> None:
    corpus_path = tmp_path / "corpus.json"
    corpus_path.write_text(json.dumps({"description": "synthetic"}), encoding="utf-8")

    report = render_report(
        sample_results(),
        ReportProvenance(
            corpus_path=corpus_path,
            corpus_description="synthetic",
            stanza_version="test",
            provisioning=Provisioning(
                sizes={
                    "lemma combined_nocharlm": 100,
                    "lemma combined_charlm": 300,
                    "forward charlm conll17": None,
                    "backward charlm conll17": None,
                },
                dependencies=("forward_charlm/conll17", "backward_charlm/conll17"),
            ),
            boundaries_identical=True,
        ),
    )

    assert "2 (66.7%)" in report
    assert "**fixed**" in report
    assert "**broken**" in report
    assert "The lemma checkpoint grows by 200 bytes" in report
    assert "`forward_charlm/conll17`, `backward_charlm/conll17`" in report
    assert "runs: **yes**" in report
    assert "## Recommendation" in report
    assert "| a | `x` |" in report


def test_render_report_has_no_pending_policy_marker(tmp_path: Path) -> None:
    """The retired #3873 marker never reaches the report format (issue #3895)."""
    corpus_path = tmp_path / "corpus.json"
    corpus_path.write_text(json.dumps({"description": "synthetic"}), encoding="utf-8")

    report = render_report(
        sample_results(),
        ReportProvenance(
            corpus_path=corpus_path,
            corpus_description="synthetic",
            stanza_version="test",
            provisioning=Provisioning(sizes={}),
            boundaries_identical=True,
        ),
    )

    assert "Policy" not in report
    assert "pending" not in report


class FakeProducer:
    def __init__(self, *, pipeline_factory=None) -> None:
        self.pipeline_factory = pipeline_factory

    def warmup(self, language: str) -> None:
        return None

    def analyze(self, text: str, language: str) -> SimpleNamespace:
        token = SimpleNamespace(
            surface="x",
            raw_lemma="ok",
            canonical_lemma="ok",
            pos="VERB",
            location=SimpleNamespace(start_offset=0, end_offset=1),
        )
        return SimpleNamespace(sentences=[SimpleNamespace(tokens=[token])])


class UnavailableProducer(FakeProducer):
    def warmup(self, language: str) -> None:
        raise RuntimeError("model not downloaded")


def write_corpus(path: Path) -> None:
    path.write_text(
        json.dumps(
            {
                "description": "synthetic",
                "strings": [
                    {
                        "id": "a",
                        "category": "category",
                        "text": "x",
                        "sentences": [
                            {
                                "targets": [
                                    {"form": "x", "lemma": "ok", "pos": "VERB", "span": [0, 1]}
                                ]
                            }
                        ],
                    }
                ],
            }
        ),
        encoding="utf-8",
    )


def test_analyze_flattens_producer_tokens() -> None:
    entries = [{"id": "a", "category": "category", "text": "x"}]

    analyzed = analyze(FakeProducer(), entries)

    assert analyzed == [
        AnalyzedEntry(id="a", category="category", words=(word("x", "ok", "ok", 0, 1),))
    ]


def test_run_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(lemma_measurement, "Producer", FakeProducer)
    monkeypatch.setenv("STANZA_RESOURCES_DIR", str(tmp_path / "models"))
    corpus = tmp_path / "corpus.json"
    write_corpus(corpus)
    output = tmp_path / "report.md"

    status = run(corpus, output)

    assert status == EXIT_OK
    assert "1 (100.0%)" in output.read_text(encoding="utf-8")


def test_run_skips_when_a_model_is_unavailable(tmp_path: Path, monkeypatch, capsys) -> None:
    monkeypatch.setattr(lemma_measurement, "Producer", UnavailableProducer)
    corpus = tmp_path / "corpus.json"
    write_corpus(corpus)
    output = tmp_path / "report.md"

    status = run(corpus, output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_variant_pipeline_keeps_the_product_tokenize_postprocessor(monkeypatch) -> None:
    captured = {}

    class FakePipeline:
        def __init__(self, **kwargs) -> None:
            captured.update(kwargs)

    monkeypatch.setattr(lemma_measurement.stanza, "Pipeline", FakePipeline)
    lemma_measurement._variant_pipeline.cache_clear()
    try:
        lemma_measurement._variant_pipeline("it")
    finally:
        lemma_measurement._variant_pipeline.cache_clear()

    assert captured["tokenize_postprocessor"] is merge_italian_sentences
    assert captured["package"]["lemma"] == "combined_charlm"


def test_declared_variant_dependencies_reads_the_manifest(tmp_path: Path) -> None:
    (tmp_path / "resources.json").write_text(
        json.dumps(
            {
                "it": {
                    "lemma": {
                        "combined_charlm": {
                            "dependencies": [
                                {"model": "forward_charlm", "package": "conll17"},
                                {"model": "backward_charlm", "package": "conll17"},
                            ]
                        }
                    }
                }
            }
        ),
        encoding="utf-8",
    )

    assert declared_variant_dependencies(tmp_path) == (
        "forward_charlm/conll17",
        "backward_charlm/conll17",
    )
    assert declared_variant_dependencies(tmp_path / "missing") == ()


def test_token_boundaries_match() -> None:
    entry = AnalyzedEntry(
        id="a",
        category="category",
        words=(word("x", "one", "one", 0, 1),),
    )
    other = AnalyzedEntry(
        id="a",
        category="category",
        words=(word("x", "two", "two", 0, 1),),
    )

    assert token_boundaries_match([entry], [other])
    assert not token_boundaries_match([entry], [])


def test_outcome_reports_changed_and_unchanged_when_both_packages_miss() -> None:
    corpus = [
        {
            "id": "a",
            "category": "category",
            "text": "x y",
            "sentences": [
                {
                    "targets": [
                        {"form": "x", "lemma": "good", "pos": "VERB", "span": [0, 1]},
                        {"form": "y", "lemma": "good", "pos": "VERB", "span": [2, 3]},
                    ]
                }
            ],
        }
    ]
    current = [
        AnalyzedEntry(
            id="a",
            category="category",
            words=(word("x", "bad", "bad", 0, 1), word("y", "same", "same", 2, 3)),
        )
    ]
    variant = [
        AnalyzedEntry(
            id="a",
            category="category",
            words=(word("x", "worse", "worse", 0, 1), word("y", "same", "same", 2, 3)),
        )
    ]

    results = measure(corpus, current, variant)

    assert _outcome(results[0]) == "changed (both miss)"
    assert _outcome(results[1]) == "same (miss)"


def test_stanza_lemma_error_table_marks_a_form_that_is_in_the_corpus() -> None:
    corpus = [
        {
            "id": "a",
            "category": "lemma",
            "text": "arrossì",
            "sentences": [
                {
                    "targets": [
                        {"form": "arrossì", "lemma": "arrossire", "pos": "VERB", "span": [0, 7]}
                    ]
                }
            ],
        }
    ]
    current = [
        AnalyzedEntry(
            id="a",
            category="lemma",
            words=(word("arrossì", "arrossiressiessiassiassiare", "arrossire", 0, 7),),
        )
    ]

    table = _stanza_lemma_error_table(measure(corpus, current, current))

    assert "| `arrossì` | `arrossire` |" in table


def test_variant_pipeline_rejects_a_string_package(monkeypatch) -> None:
    monkeypatch.setattr(
        lemma_measurement,
        "model_config_for_language",
        lambda language: SimpleNamespace(language=language, package="combined", processors=()),
    )
    lemma_measurement._variant_pipeline.cache_clear()
    try:
        with pytest.raises(ValueError, match="processor-to-package mapping"):
            lemma_measurement._variant_pipeline("it")
    finally:
        lemma_measurement._variant_pipeline.cache_clear()


def french_results():
    corpus = [
        {
            "id": "rg-07",
            "category": "register",
            "text": "tue",
            "sentences": [
                {"targets": [{"form": "tue", "lemma": "taire", "pos": "VERB", "span": [0, 3]}]}
            ],
        }
    ]
    current = [
        AnalyzedEntry(
            id="rg-07",
            category="register",
            words=(word("tue", "tuer", "tuer", 0, 3),),
        )
    ]
    variant = [
        AnalyzedEntry(
            id="rg-07",
            category="register",
            words=(word("tue", "taire", "taire", 0, 3),),
        )
    ]
    return measure(corpus, current, variant)


def test_french_variant_pipeline_keeps_the_french_tokenize_postprocessor(monkeypatch) -> None:
    captured = {}

    class FakePipeline:
        def __init__(self, **kwargs) -> None:
            captured.update(kwargs)

    monkeypatch.setattr(lemma_measurement.stanza, "Pipeline", FakePipeline)
    lemma_measurement._variant_pipeline.cache_clear()
    try:
        lemma_measurement._variant_pipeline("fr")
    finally:
        lemma_measurement._variant_pipeline.cache_clear()

    assert captured["tokenize_postprocessor"] is merge_french_dialogue_sentences
    assert captured["package"]["lemma"] == "combined_charlm"


def test_french_report_renders_french_framing_and_the_3908_verdict(tmp_path: Path) -> None:
    corpus_path = tmp_path / "corpus.json"
    corpus_path.write_text(json.dumps({"description": "synthetic"}), encoding="utf-8")

    report = render_report(
        french_results(),
        ReportProvenance(
            corpus_path=corpus_path,
            corpus_description="synthetic",
            stanza_version="test",
            provisioning=Provisioning(
                sizes={"lemma combined_nocharlm": 100, "lemma combined_charlm": 300}
            ),
            boundaries_identical=True,
        ),
        FRENCH_PROFILE,
    )

    assert "# French lemma package: character-model measurement" in report
    assert "## Lemma-error targets (#3908)" in report
    assert "| `tue` | `taire` |" in report
    assert "#3899 spelling and referent policy" not in report, (
        "#3899 resolved the pending-policy targets"
    )
    assert "Switch `lemma: combined_charlm`" in report


def test_french_verdict_keeps_the_package_on_an_equal_or_lower_score() -> None:
    assert lemma_measurement._french_verdict(5, 5) == (
        "Keep `lemma: combined_nocharlm`",
        "no net raw change",
    )
    assert lemma_measurement._french_verdict(5, 4) == (
        "Keep `lemma: combined_nocharlm`",
        "a net regression of 1 raw targets",
    )


def test_french_recommendation_keeps_the_package_when_the_variant_does_not_improve(
    tmp_path: Path,
) -> None:
    corpus_path = tmp_path / "corpus.json"
    corpus_path.write_text(json.dumps({"description": "synthetic"}), encoding="utf-8")
    report = render_report(
        sample_results(),
        ReportProvenance(
            corpus_path=corpus_path,
            corpus_description="synthetic",
            stanza_version="test",
            provisioning=Provisioning(sizes={}),
            boundaries_identical=True,
        ),
        FRENCH_PROFILE,
    )

    assert "Keep `lemma: combined_nocharlm`" in report


def test_french_model_sizes_and_dependencies_read_the_french_manifest(tmp_path: Path) -> None:
    (tmp_path / "fr" / "lemma").mkdir(parents=True)
    (tmp_path / "fr" / "lemma" / "combined_charlm.pt").write_bytes(b"variant")
    (tmp_path / "resources.json").write_text(
        json.dumps(
            {
                "fr": {
                    "lemma": {
                        "combined_charlm": {
                            "dependencies": [{"model": "forward_charlm", "package": "newswiki"}]
                        }
                    }
                }
            }
        ),
        encoding="utf-8",
    )

    sizes = model_sizes(tmp_path, FRENCH_PROFILE)

    assert sizes["lemma combined_charlm"] == len(b"variant")
    assert sizes["lemma combined_nocharlm"] is None
    assert declared_variant_dependencies(tmp_path, FRENCH_PROFILE) == ("forward_charlm/newswiki",)


def test_analyze_uses_the_requested_language(monkeypatch) -> None:
    seen: list[str] = []

    class RecordingProducer(FakeProducer):
        def analyze(self, text: str, language: str) -> SimpleNamespace:
            seen.append(language)
            return super().analyze(text, language)

    analyze(RecordingProducer(), [{"id": "a", "category": "", "text": "x"}], "fr")

    assert seen == ["fr"]


def test_category_defaults_to_anchoring_when_the_corpus_entry_has_none() -> None:
    entries = [{"id": "S01", "text": "x"}]

    analyzed = analyze(FakeProducer(), entries)

    assert analyzed[0].category == "anchoring"

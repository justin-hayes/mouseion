from __future__ import annotations

import hashlib
import json
import runpy
import sys
from pathlib import Path
from types import SimpleNamespace

import pytest

from mouseion_nlp import greek_package_measurement as measurement
from mouseion_nlp.greek_package_measurement import (
    BOTH_VARIANT,
    COMBINATIONS,
    CURRENT,
    LEMMA_VARIANT,
    POS_VARIANT,
    AnalyzedEntry,
    Observation,
    Provisioning,
    ReportProvenance,
    TargetResult,
    Word,
    _cached_pipeline,
    _categories_losing_upos,
    _category_table,
    _first_word_at,
    _format,
    _label_outcome,
    _lemma_changes,
    _most_common_reference,
    _outcome,
    _percent,
    _provisioning_section,
    _recommendation,
    _summary_table,
    _upos_changes,
    analyze,
    declared_dependencies,
    measure,
    model_checksums,
    model_sizes,
    render_report,
    run,
    token_boundaries_match,
)

EXIT_OK = 0
EXIT_SKIPPED = 3


def word(surface: str, pos: str, lemma: str, start: int, end: int | None = None) -> Word:
    return Word(
        surface=surface,
        raw_lemma=lemma,
        canonical_lemma=lemma,
        pos=pos,
        start=start,
        end=start + 1 if end is None else end,
    )


def entry(id: str, words: tuple[Word, ...], category: str = "category") -> AnalyzedEntry:
    return AnalyzedEntry(id=id, category=category, words=words)


def corpus() -> list[dict]:
    return [
        {
            "id": "a",
            "category": "category",
            "text": "x y z",
            "sentences": [
                {
                    "targets": [
                        {"form": "x", "lemma": "good", "pos": "VERB", "span": [0, 1]},
                        {
                            "form": "y",
                            "lemma": "want",
                            "pos": "NOUN",
                            "span": [2, 3],
                            "pending_policy": True,
                        },
                        {"form": "z", "lemma": "same", "pos": "ADV", "span": [4, 5]},
                    ]
                }
            ],
        }
    ]


def analyzed_words() -> dict:
    good = (word("x", "VERB", "good", 0), word("y", "NOUN", "want", 2), word("z", "ADV", "same", 4))
    bad = (word("x", "NOUN", "bad", 0), word("y", "NOUN", "other", 2), word("z", "ADV", "same", 4))
    return {
        CURRENT: [entry("a", bad)],
        POS_VARIANT: [entry("a", good)],
        LEMMA_VARIANT: [entry("a", bad)],
        BOTH_VARIANT: [entry("a", good)],
    }


def target(id: str, observations: dict) -> TargetResult:
    """Build one target whose match pattern is given per combination."""
    return TargetResult(
        id=id,
        category="category",
        form=id,
        expected_lemma="good",
        expected_pos="VERB",
        pending_policy=False,
        observations={
            combination: Observation(
                pos="VERB" if upos else "NOUN",
                raw_lemma="good" if lemma else "bad",
                canonical_lemma="good" if lemma else "bad",
            )
            for combination, (upos, lemma) in observations.items()
        },
    )


def all_combinations(upos: bool, lemma: bool) -> dict:
    return dict.fromkeys(COMBINATIONS, (upos, lemma))


def test_first_word_at_matches_only_the_token_starting_there() -> None:
    words = (word("a", "NOUN", "a", 3), word("b", "NOUN", "b", 0))

    assert _first_word_at(words, 0) == words[1]
    assert _first_word_at(words, 3) == words[0]
    assert _first_word_at(words, 4) is None


def test_percent_format_and_outcome_render_every_branch() -> None:
    assert _percent(1, 4) == "1 (25.0%)"
    assert _percent(0, 0) == "0"
    assert _format("x") == "`x`"
    assert _format(None) == "—"
    assert _outcome(False, True) == "**fixed**"
    assert _outcome(True, False) == "**broken**"
    assert _outcome(True, True) == "same (match)"
    assert _outcome(False, False) == "same (miss)"
    assert _label_outcome(True, True) == "same (match)"
    assert _label_outcome(False, True) == "**fixed**"
    assert _label_outcome(True, False) == "**broken**"
    assert _label_outcome(False, False) == "changed (both miss)"


def test_measure_compares_every_combination_label() -> None:
    results = measure(corpus(), analyzed_words())

    assert len(results) == 3
    first, pending, third = results
    assert first.observations[CURRENT].pos == "NOUN"
    assert first.upos_match(POS_VARIANT)
    assert not first.upos_match(CURRENT)
    assert first.lemma_match(POS_VARIANT)
    assert pending.pending_policy
    assert third.upos_match(CURRENT)
    assert third.lemma_match(CURRENT)
    assert len(third.observations) == len(COMBINATIONS)


def test_measure_treats_a_missing_token_as_a_miss() -> None:
    analyzed = {combination: [entry("a", ())] for combination in COMBINATIONS}

    results = measure(corpus(), analyzed)

    assert all(result.observations[CURRENT].pos is None for result in results)
    assert not any(result.upos_match(CURRENT) for result in results)
    assert not any(result.lemma_match(CURRENT) for result in results)


def test_changed_detects_a_raw_or_canonical_lemma_difference() -> None:
    changed_raw = TargetResult(
        id="a",
        category="category",
        form="a",
        expected_lemma="good",
        expected_pos="VERB",
        pending_policy=False,
        observations={
            CURRENT: Observation("VERB", "bad", "good"),
            LEMMA_VARIANT: Observation("VERB", "good", "good"),
        },
    )
    changed_canonical = TargetResult(
        id="a",
        category="category",
        form="a",
        expected_lemma="good",
        expected_pos="VERB",
        pending_policy=False,
        observations={
            CURRENT: Observation("VERB", "bad", "bad"),
            LEMMA_VARIANT: Observation("VERB", "bad", "good"),
        },
    )

    assert changed_raw.changed(CURRENT, LEMMA_VARIANT)
    assert not changed_raw.canonical_changed(CURRENT, LEMMA_VARIANT)
    assert changed_canonical.changed(CURRENT, LEMMA_VARIANT)
    assert changed_canonical.canonical_changed(CURRENT, LEMMA_VARIANT)


def test_analyze_flattens_producer_tokens() -> None:
    entries = [{"id": "a", "category": "category", "text": "x"}]

    analyzed = analyze(FakeProducer(), entries)

    assert analyzed == [
        AnalyzedEntry(id="a", category="category", words=(word("x", "VERB", "ok", 0),))
    ]


def test_token_boundaries_match_requires_identical_segmentation() -> None:
    matching = {
        combination: [entry("a", (word("x", "VERB", "ok", 0),))] for combination in COMBINATIONS
    }
    assert token_boundaries_match(matching)

    different = dict(matching)
    different[LEMMA_VARIANT] = [entry("a", (word("x", "VERB", "ok", 1),))]
    assert not token_boundaries_match(different)

    shorter = dict(matching)
    shorter[LEMMA_VARIANT] = []
    assert not token_boundaries_match(shorter)


def test_summary_table_marks_the_current_combination() -> None:
    results = [
        target("a", {CURRENT: (True, False), **dict.fromkeys(COMBINATIONS[1:], (False, True))})
    ]

    table = _summary_table(results)

    assert "| pos `gdt_nocharlm`, lemma `gdt_nocharlm` (current) | 1 (100.0%) | 0 (0.0%) |" in table
    assert "| pos `gdt_greek-bert`, lemma `gud_nocharlm` | 0 (0.0%) | 1 (100.0%) |" in table


def test_upos_changes_lists_fixed_broken_and_empty_outcomes() -> None:
    results = [
        target("a", {CURRENT: (False, False), POS_VARIANT: (True, False)}),
        target("b", {CURRENT: (True, False), POS_VARIANT: (False, False)}),
        target(
            "c",
            {CURRENT: (True, False), POS_VARIANT: (True, False)},
        ),
    ]

    table = _upos_changes(results, CURRENT, POS_VARIANT)

    assert "| a | `a` | `VERB` | `NOUN` | `VERB` | **fixed** |" in table
    assert "| b | `b` | `VERB` | `VERB` | `NOUN` | **broken** |" in table
    assert "| c |" not in table
    assert "no target's UPOS changes" in _upos_changes(
        [target("c", {CURRENT: (True, False), POS_VARIANT: (True, False)})],
        CURRENT,
        POS_VARIANT,
    )


def test_lemma_changes_lists_changed_and_empty_outcomes() -> None:
    results = [
        target("a", {CURRENT: (False, False), LEMMA_VARIANT: (False, True)}),
        target("b", {CURRENT: (False, True), LEMMA_VARIANT: (False, True)}),
    ]

    table = _lemma_changes(results, CURRENT, LEMMA_VARIANT, "gdt_nocharlm", "gud_nocharlm")

    assert "| a | `a` | `good` | `bad` | `good` | **fixed** |" in table
    assert "| b |" not in table
    assert "no target's lemma changes" in _lemma_changes(
        [target("b", {CURRENT: (False, True), LEMMA_VARIANT: (False, True)})],
        CURRENT,
        LEMMA_VARIANT,
        "gdt_nocharlm",
        "gud_nocharlm",
    )


def test_category_table_groups_targets() -> None:
    results = [
        target("a", all_combinations(True, True)),
        target("b", all_combinations(False, False)),
    ]

    table = _category_table(results)

    assert "| category | 2 | 1 | 1 | 1 | 1 |" in table


def test_provisioning_section_reports_sizes_dependencies_and_deltas() -> None:
    provisioning = Provisioning(
        sizes={
            "pos gdt_nocharlm": 100,
            "pos gdt_greek-bert": 300,
            "lemma gdt_nocharlm": 400,
            "lemma gud_nocharlm": 250,
            "pretrain conll17": None,
        },
        pos_dependencies=("pretrain/conll17",),
        lemma_dependencies=(),
    )

    section = _provisioning_section(provisioning)

    assert "| pos gdt_greek-bert | 300 | `—` |" in section
    assert "| pretrain conll17 | absent |" in section
    assert "The `gdt_greek-bert` POS checkpoint is +200 bytes (+0.00 MiB)" in section
    assert "The `gud_nocharlm` lemma checkpoint is -150 bytes (-0.00 MiB)" in section
    assert "variant POS package declares these dependencies: `pretrain/conll17`" in section
    assert "variant lemma package declares" not in section
    assert "adds a Hugging Face download" in section


def test_provisioning_section_without_sizes_still_names_the_external_model() -> None:
    section = _provisioning_section(Provisioning(sizes={}))

    assert "adds a Hugging Face download" in section
    assert "checkpoint is" not in section


def test_provisioning_section_reports_variant_lemma_dependencies() -> None:
    section = _provisioning_section(
        Provisioning(sizes={}, lemma_dependencies=("pretrain/conll17",))
    )

    assert "variant lemma package declares these dependencies: `pretrain/conll17`" in section


def test_cached_pipeline_builds_the_requested_combination(monkeypatch) -> None:
    monkeypatch.setattr(
        measurement, "_pipeline_for", lambda language, *, combination: (language, combination)
    )
    measurement._cached_pipeline.cache_clear()

    try:
        assert _cached_pipeline("el", CURRENT) == ("el", CURRENT)
    finally:
        measurement._cached_pipeline.cache_clear()


def test_most_common_reference_names_a_dominant_form() -> None:
    repeated = [target("a", all_combinations(True, True)) for _ in range(2)]

    assert _most_common_reference(repeated) == " (2 of the 2 are `a`)"
    assert _most_common_reference([]) == ""


def test_categories_losing_upos_lists_a_category_that_drops_a_match() -> None:
    results = [target("a", {CURRENT: (True, False), POS_VARIANT: (False, False)})]

    assert _categories_losing_upos(results) == ("category",)


def test_recommendation_switches_both_packages_when_both_axes_improve() -> None:
    results = [
        target(
            "a",
            {
                CURRENT: (False, False),
                POS_VARIANT: (True, False),
                LEMMA_VARIANT: (False, True),
                BOTH_VARIANT: (True, True),
            },
        )
    ]

    recommendation = _recommendation(
        results,
        Provisioning(sizes={"pos gdt_greek-bert": 300, "pos gdt_nocharlm": 100}),
    )

    assert "Switch `pos` to `gdt_greek-bert`" in recommendation
    assert "Switch `lemma` to `gud_nocharlm`" in recommendation
    assert "It would also add +200 bytes and a Greek-BERT POS forward pass." in recommendation
    assert "`pos: gdt_greek-bert`, `lemma: gud_nocharlm`" in recommendation


def test_recommendation_keeps_both_packages_when_neither_axis_improves() -> None:
    recommendation = _recommendation(
        [target("a", all_combinations(False, False))], Provisioning(sizes={})
    )

    assert "Keep `pos: gdt_nocharlm`" in recommendation
    assert "Keep `lemma: gdt_nocharlm`" in recommendation
    assert "`pos: gdt_nocharlm`, `lemma: gdt_nocharlm`" in recommendation


def test_recommendation_keeps_pos_when_it_would_lower_the_lemma_score() -> None:
    results = [
        target(
            "a",
            {
                CURRENT: (False, True),
                POS_VARIANT: (True, False),
                LEMMA_VARIANT: (False, True),
                BOTH_VARIANT: (True, False),
            },
        ),
        target(
            "b",
            {
                CURRENT: (False, False),
                POS_VARIANT: (False, False),
                LEMMA_VARIANT: (False, True),
                BOTH_VARIANT: (False, True),
            },
        ),
    ]

    recommendation = _recommendation(results, Provisioning(sizes={}))

    assert "Keep `pos: gdt_nocharlm`" in recommendation
    assert "Switch `lemma` to `gud_nocharlm`" in recommendation


def test_render_report_includes_tables_and_recommendation(tmp_path: Path) -> None:
    corpus_path = tmp_path / "corpus.json"
    corpus_path.write_text(json.dumps({"description": "synthetic corpus"}), encoding="utf-8")
    results = [
        target(
            "a",
            {
                CURRENT: (False, False),
                POS_VARIANT: (True, False),
                LEMMA_VARIANT: (False, True),
                BOTH_VARIANT: (True, True),
            },
        )
    ]

    report = render_report(
        results,
        ReportProvenance(
            corpus_path=corpus_path,
            corpus_description="synthetic corpus",
            stanza_version="test",
            provisioning=Provisioning(sizes={}),
            boundaries_identical=True,
        ),
    )

    assert "synthetic corpus" in report
    assert "Corpus SHA-256:" in report
    assert "## Headline" in report
    assert "## POS package" in report
    assert "## Lemma package" in report
    assert "## Recommendation" in report
    assert "runs: **yes**" in report
    assert "| a | `a` | `VERB` `good` |" in report


def test_render_report_names_a_dirty_comparison(tmp_path: Path) -> None:
    corpus_path = tmp_path / "corpus.json"
    corpus_path.write_text(json.dumps({"description": "synthetic corpus"}), encoding="utf-8")

    report = render_report(
        [],
        ReportProvenance(
            corpus_path=corpus_path,
            corpus_description="synthetic corpus",
            stanza_version="test",
            provisioning=Provisioning(sizes={}),
            boundaries_identical=False,
        ),
    )

    assert "runs: **no**" in report
    assert "not a clean package measurement" in report


def test_pipeline_for_swaps_packages_and_drops_depparse(monkeypatch, tmp_path: Path) -> None:
    captured = {}

    class FakePipeline:
        def __init__(self, **kwargs) -> None:
            captured.update(kwargs)

    monkeypatch.setattr(measurement.stanza, "Pipeline", FakePipeline)
    monkeypatch.setenv("STANZA_RESOURCES_DIR", str(tmp_path))

    measurement._pipeline_for("el", combination=BOTH_VARIANT)

    assert captured["package"]["pos"] == "gdt_greek-bert"
    assert captured["package"]["lemma"] == "gud_nocharlm"
    assert captured["processors"] == "tokenize,mwt,pos,lemma,depparse"
    assert captured["lemma_pretrain_path"].endswith("el/pretrain/conll17.pt")
    assert captured["lang"] == "el"


def test_pipeline_for_rejects_another_language() -> None:
    with pytest.raises(ValueError, match="only measures 'el'"):
        measurement._pipeline_for("it", combination=CURRENT)


def test_pipeline_for_rejects_a_string_package(monkeypatch) -> None:
    monkeypatch.setattr(
        measurement,
        "model_config_for_language",
        lambda language: SimpleNamespace(language=language, package="default", processors=""),
    )

    with pytest.raises(ValueError, match="processor-to-package mapping"):
        measurement._pipeline_for("el", combination=CURRENT)


def test_model_sizes_and_declared_dependencies_read_the_resource_directory(
    tmp_path: Path,
) -> None:
    (tmp_path / "el" / "pos").mkdir(parents=True)
    (tmp_path / "el" / "pos" / "gdt_nocharlm.pt").write_bytes(b"1234")
    (tmp_path / "resources.json").write_text(
        json.dumps(
            {
                "el": {
                    "pos": {
                        "gdt_greek-bert": {
                            "dependencies": [{"model": "pretrain", "package": "conll17"}]
                        }
                    }
                }
            }
        ),
        encoding="utf-8",
    )

    sizes = model_sizes(tmp_path)

    assert sizes["pos gdt_nocharlm"] == 4
    assert sizes["pos gdt_greek-bert"] is None
    checksums = dict(model_checksums(tmp_path))
    assert checksums["pos gdt_nocharlm"] == hashlib.sha256(b"1234").hexdigest()
    assert "pos gdt_greek-bert" not in checksums
    assert declared_dependencies(tmp_path, "pos", "gdt_greek-bert") == ("pretrain/conll17",)
    assert declared_dependencies(tmp_path, "lemma", "gud_nocharlm") == ()
    assert declared_dependencies(tmp_path / "missing", "pos", "gdt_greek-bert") == ()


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


def test_run_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(measurement, "Producer", FakeProducer)
    monkeypatch.setenv("STANZA_RESOURCES_DIR", str(tmp_path / "models"))
    corpus = tmp_path / "corpus.json"
    write_corpus(corpus)
    output = tmp_path / "report.md"

    status = run(corpus, output)

    assert status == EXIT_OK
    assert "1 (100.0%)" in output.read_text(encoding="utf-8")


def test_run_skips_when_a_model_is_unavailable(tmp_path: Path, monkeypatch, capsys) -> None:
    monkeypatch.setattr(measurement, "Producer", UnavailableProducer)
    corpus = tmp_path / "corpus.json"
    write_corpus(corpus)
    output = tmp_path / "report.md"

    status = run(corpus, output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_script_entry_point_parses_paths_and_exits_with_run_status(
    monkeypatch, tmp_path: Path
) -> None:
    script = Path(__file__).resolve().parents[1] / "scripts" / "measure_greek_packages.py"
    corpus = tmp_path / "corpus.json"
    output = tmp_path / "report.md"
    calls: list[tuple[Path, Path]] = []

    def fake_run(corpus_path: Path, output_path: Path) -> int:
        calls.append((corpus_path, output_path))
        return EXIT_SKIPPED

    monkeypatch.setattr(measurement, "run", fake_run)
    monkeypatch.setattr(
        sys, "argv", [str(script), "--corpus", str(corpus), "--output", str(output)]
    )

    with pytest.raises(SystemExit) as exit_info:
        runpy.run_path(str(script), run_name="__main__")

    assert exit_info.value.code == EXIT_SKIPPED
    assert calls == [(corpus, output)]

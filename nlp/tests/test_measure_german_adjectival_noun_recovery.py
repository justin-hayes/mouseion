from __future__ import annotations

import hashlib
import importlib.util
import json
from pathlib import Path
from types import SimpleNamespace

import pytest

from mouseion_nlp import adjectival_noun_measurement
from mouseion_nlp.adjectival_noun_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    CrossCheck,
    Judgement,
    Measurement,
    MovedToken,
    PinnedEvidence,
    ReportProvenance,
    Sample,
    SourceMeasurement,
    load_evidence,
    measure,
    render_report,
    run,
)

SCRIPT = (
    Path(__file__).resolve().parents[1] / "scripts" / "measure_german_adjectival_noun_recovery.py"
)


def token(surface: str, pos: str, raw_lemma: str, canonical_lemma: str) -> SimpleNamespace:
    return SimpleNamespace(
        surface=surface,
        pos=pos,
        raw_lemma=raw_lemma,
        canonical_lemma=canonical_lemma,
    )


def sentence(text: str, *tokens: SimpleNamespace) -> SimpleNamespace:
    return SimpleNamespace(text=text, tokens=list(tokens))


def sample(key: str = "sentences", text: str = "text") -> Sample:
    return Sample(
        key=key,
        label="Hand-written",
        title="Hand-written sentences from #3578",
        url="https://github.com/justin-hayes/mouseion/issues/3578",
        path=Path(f"{key}.txt"),
        text=text,
    )


def cross_check() -> CrossCheck:
    return CrossCheck(
        analysis_run="e3bd83c7",
        measured_at="2026-12-09",
        sentence_count=13298,
        token_count=293066,
        moved=(("arm", 38), ("reich", 15)),
        left=(("arm", 53), ("reich", 57)),
        evidence_adjectival=(("arm", 60), ("reich", 20)),
        evidence_real_noun=(("arm", 27), ("reich", 50)),
    )


def write_evidence(
    path: Path, hashes: dict[str, str], judgements: list[dict] | None = None
) -> None:
    path.write_text(
        json.dumps(
            {
                "sample_sha256": hashes,
                "judgements": judgements or [],
                "cross_check": {
                    "analysis_run": "e3bd83c7",
                    "measured_at": "2026-12-09",
                    "sentences": 13298,
                    "tokens": 293066,
                    "moved": {"arm": 38, "reich": 15},
                    "left": {"arm": 53, "reich": 57},
                    "evidence_adjectival": {"arm": 60, "reich": 20},
                    "evidence_real_noun": {"arm": 27, "reich": 50},
                },
            }
        ),
        encoding="utf-8",
    )


def sha256(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def test_measure_extracts_moves_and_tokens_left_on_the_noun() -> None:
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                "Die Reichen sind müde.",
                token("Die", "DET", "der", "der"),
                token("Reichen", "NOUN", "Reich", "reiche"),
                token("sind", "AUX", "sein", "sein"),
            ),
            sentence(
                "Die Armen leiden.",
                token("Die", "DET", "der", "der"),
                token("Armen", "NOUN", "Arm", "arme"),
                token("leiden", "VERB", "leiden", "leiden"),
            ),
            sentence(
                "Den Armen hilft sie.",
                token("Den", "DET", "der", "der"),
                token("Armen", "NOUN", "Arm", "arm"),
                token("hilft", "VERB", "helfen", "helfen"),
            ),
            sentence(
                "Der Tisch steht.",
                token("Der", "DET", "der", "der"),
                token("Tisch", "NOUN", "Tisch", "tisch"),
            ),
        ]
    )

    measurement = measure(corpus, sample())

    assert measurement.sentence_count == 4
    assert measurement.token_count == 11
    assert [
        (move.surface, move.noun_lemma, move.adjectival_lemma) for move in measurement.moves
    ] == [
        ("Reichen", "reich", "reiche"),
        ("Armen", "arm", "arme"),
    ]
    assert measurement.moves[0].determiner == "Die"
    assert measurement.moves[0].sentence == "Die Reichen sind müde."
    assert measurement.moves[0].raw_lemma == "Reich"
    assert measurement.moves[0].expected_lemma == "reiche"
    assert not measurement.moves[0].unexpected
    assert measurement.moves[0].key == ("sentences", 1, 1)
    assert dict(measurement.left_counts) == {"arm": 1}


def test_measure_counts_a_rewrite_to_an_unexpected_lemma_as_a_move() -> None:
    corpus = SimpleNamespace(
        sentences=[
            sentence(
                "Die Armen leiden.",
                token("Die", "DET", "der", "der"),
                token("Armen", "NOUN", "Arm", "armee"),
                token("leiden", "VERB", "leiden", "leiden"),
            )
        ]
    )

    measurement = measure(corpus, sample())

    assert len(measurement.moves) == 1
    move = measurement.moves[0]
    assert move.noun_lemma == "arm"
    assert move.adjectival_lemma == "armee"
    assert move.expected_lemma == "arme"
    assert move.unexpected
    assert measurement.left_counts == ()


def test_measure_of_an_empty_corpus_has_no_rows() -> None:
    measurement = measure(SimpleNamespace(sentences=[]), sample())

    assert measurement.sentence_count == 0
    assert measurement.token_count == 0
    assert measurement.moves == ()
    assert measurement.left_counts == ()


def test_load_evidence_accepts_pinned_samples(tmp_path: Path) -> None:
    gutenberg = sample("gutenberg", "book")
    sentences = sample("sentences", "hand")
    path = tmp_path / "evidence.json"
    write_evidence(
        path,
        {"gutenberg": sha256("book"), "sentences": sha256("hand")},
        [
            {
                "source": "sentences",
                "sentence": 1,
                "token": 1,
                "surface": "Reichen",
                "raw_lemma": "Reich",
                "noun": "reich",
                "adjectival": "reiche",
                "correct": True,
            }
        ],
    )

    evidence = load_evidence(path, (gutenberg, sentences))

    assert evidence.judgements[0].key == ("sentences", 1, 1)
    assert evidence.judgements[0].surface == "Reichen"
    assert evidence.judgements[0].raw_lemma == "Reich"
    assert evidence.cross_check.moved == (("arm", 38), ("reich", 15))


def test_load_evidence_refuses_a_changed_sample(tmp_path: Path) -> None:
    gutenberg = sample("gutenberg", "book")
    sentences = sample("sentences", "changed")
    path = tmp_path / "evidence.json"
    write_evidence(path, {"gutenberg": sha256("book"), "sentences": sha256("hand")})

    with pytest.raises(ValueError, match="sample changed"):
        load_evidence(path, (gutenberg, sentences))


def test_render_report_labels_every_move_and_counts_unjudged() -> None:
    measurement = Measurement(
        sources=(
            SourceMeasurement(
                key="sentences",
                label="Hand-written",
                title="Hand-written sentences from #3578",
                url="https://github.com/justin-hayes/mouseion/issues/3578",
                sha256=sha256("text"),
                sentence_count=3,
                token_count=9,
                moves=(
                    MovedToken(
                        source="sentences",
                        sentence_number=1,
                        token_ordinal=1,
                        sentence="Die Reichen sind müde.",
                        surface="Reichen",
                        raw_lemma="Reich",
                        noun_lemma="reich",
                        adjectival_lemma="reiche",
                        expected_lemma="reiche",
                        determiner="Die",
                    ),
                    MovedToken(
                        source="sentences",
                        sentence_number=2,
                        token_ordinal=1,
                        sentence="Der Armen erbarmt sich niemand.",
                        surface="Armen",
                        raw_lemma="Arm",
                        noun_lemma="arm",
                        adjectival_lemma="arme",
                        expected_lemma="arme",
                        determiner="Der",
                    ),
                    MovedToken(
                        source="sentences",
                        sentence_number=3,
                        token_ordinal=1,
                        sentence="Die Armen leiden.",
                        surface="Armen",
                        raw_lemma="Arm",
                        noun_lemma="arm",
                        adjectival_lemma="arme",
                        expected_lemma="arme",
                        determiner="Die",
                    ),
                ),
                left_counts=(("arm", 1), ("reich", 2)),
            ),
        )
    )
    evidence = PinnedEvidence(
        judgements=(
            Judgement("sentences", 1, 1, "Reichen", "Reich", "reich", "reiche", True),
            Judgement("sentences", 2, 1, "Armen", "Arm", "arm", "arme", False),
        ),
        cross_check=cross_check(),
    )

    report = render_report(
        measurement,
        ReportProvenance(stanza_version="1.15.1", generator_command="generate"),
        evidence,
    )

    assert "| Moved tokens correct | 1 |" in report
    assert "| Moved tokens wrong | 1 |" in report
    assert "| Moved tokens without a label | 1 |" in report
    assert "| Moved tokens to an unexpected lemma | 0 |" in report
    assert "| `arm` | 1 |" in report
    assert "| `arm` | 38 | 53 | 60 | 27 |" in report
    assert "correct | Die Reichen sind müde." in report
    assert "wrong | Der Armen erbarmt sich niemand." in report
    assert "unjudged | Die Armen leiden." in report
    assert "first cross-check found one wrong move" in report


def test_render_report_counts_an_unexpected_rewrite_as_wrong() -> None:
    measurement = Measurement(
        sources=(
            SourceMeasurement(
                key="sentences",
                label="Hand-written",
                title="Hand-written sentences from #3578",
                url="https://github.com/justin-hayes/mouseion/issues/3578",
                sha256=sha256("text"),
                sentence_count=1,
                token_count=3,
                moves=(
                    MovedToken(
                        source="sentences",
                        sentence_number=1,
                        token_ordinal=1,
                        sentence="Die Armen leiden.",
                        surface="Armen",
                        raw_lemma="Arm",
                        noun_lemma="arm",
                        adjectival_lemma="armee",
                        expected_lemma="arme",
                        determiner="Die",
                    ),
                ),
                left_counts=(),
            ),
        )
    )
    evidence = PinnedEvidence(judgements=(), cross_check=cross_check())

    report = render_report(
        measurement,
        ReportProvenance(stanza_version="1.15.1", generator_command="generate"),
        evidence,
    )

    assert "| Moved tokens correct | 0 |" in report
    assert "| Moved tokens wrong | 1 |" in report
    assert "| Moved tokens without a label | 0 |" in report
    assert "| Moved tokens to an unexpected lemma | 1 |" in report
    assert "wrong (unexpected rewrite) | Die Armen leiden." in report


def test_render_report_fails_on_a_label_with_no_move() -> None:
    measurement = Measurement(
        sources=(
            SourceMeasurement(
                key="sentences",
                label="Hand-written",
                title="Hand-written sentences from #3578",
                url="https://github.com/justin-hayes/mouseion/issues/3578",
                sha256=sha256("text"),
                sentence_count=1,
                token_count=3,
                moves=(),
                left_counts=(),
            ),
        )
    )
    evidence = PinnedEvidence(
        judgements=(Judgement("sentences", 9, 1, "Reichen", "Reich", "reich", "reiche", True),),
        cross_check=cross_check(),
    )

    with pytest.raises(ValueError, match="matches no observed move"):
        render_report(
            measurement,
            ReportProvenance(stanza_version="1.15.1", generator_command="generate"),
            evidence,
        )


def test_render_report_fails_on_a_label_that_does_not_match_the_move() -> None:
    measurement = Measurement(
        sources=(
            SourceMeasurement(
                key="sentences",
                label="Hand-written",
                title="Hand-written sentences from #3578",
                url="https://github.com/justin-hayes/mouseion/issues/3578",
                sha256=sha256("text"),
                sentence_count=1,
                token_count=3,
                moves=(
                    MovedToken(
                        source="sentences",
                        sentence_number=1,
                        token_ordinal=1,
                        sentence="Die Reichen sind müde.",
                        surface="Reichen",
                        raw_lemma="Reich",
                        noun_lemma="reich",
                        adjectival_lemma="reiche",
                        expected_lemma="reiche",
                        determiner="Die",
                    ),
                ),
                left_counts=(),
            ),
        )
    )
    evidence = PinnedEvidence(
        judgements=(Judgement("sentences", 1, 1, "Reiche", "Reich", "reich", "reiche", True),),
        cross_check=cross_check(),
    )

    with pytest.raises(ValueError, match="does not match the observed move"):
        render_report(
            measurement,
            ReportProvenance(stanza_version="1.15.1", generator_command="generate"),
            evidence,
        )


def test_render_report_of_an_empty_measurement_names_no_moves() -> None:
    measurement = Measurement(sources=())
    evidence = PinnedEvidence(judgements=(), cross_check=cross_check())

    report = render_report(
        measurement,
        ReportProvenance(stanza_version="1.15.1", generator_command="generate"),
        evidence,
    )

    assert "| Moved tokens | 0 |" in report
    assert "No moved tokens." in report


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


def write_inputs(tmp_path: Path) -> tuple[Path, Path, Path]:
    gutenberg = tmp_path / "gutenberg.txt"
    gutenberg.write_text("Ein Buch.\n", encoding="utf-8")
    sentences = tmp_path / "sentences.txt"
    sentences.write_text("Die Reichen sind müde.\n", encoding="utf-8")
    evidence = tmp_path / "evidence.json"
    write_evidence(
        evidence,
        {"gutenberg": sha256("Ein Buch.\n"), "sentences": sha256("Die Reichen sind müde.\n")},
    )
    return gutenberg, sentences, evidence


def test_skipped_run_exits_with_distinct_status_and_writes_nothing(
    tmp_path: Path, monkeypatch, capsys
) -> None:
    monkeypatch.setattr(adjectival_noun_measurement, "Producer", UnavailableProducer)
    gutenberg, sentences, evidence = write_inputs(tmp_path)
    output = tmp_path / "report.md"

    status = run(gutenberg, sentences, evidence, output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(adjectival_noun_measurement, "Producer", AvailableProducer)
    gutenberg, sentences, evidence = write_inputs(tmp_path)
    output = tmp_path / "report.md"

    status = run(gutenberg, sentences, evidence, output)

    assert status == EXIT_OK
    assert output.exists()
    assert "German Adjectival-Noun Recovery Precision Evidence" in output.read_text(
        encoding="utf-8"
    )


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def load_script() -> SimpleNamespace:
    spec = importlib.util.spec_from_file_location("measure_german_adjectival_noun_recovery", SCRIPT)
    assert spec is not None
    assert spec.loader is not None
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def test_committed_evidence_labels_every_move_correct() -> None:
    path = Path(__file__).resolve().parents[1] / "testdata" / "german_adjectival_noun_recovery.json"

    data = json.loads(path.read_text(encoding="utf-8"))

    keys = {(row["source"], row["sentence"], row["token"]) for row in data["judgements"]}
    assert data["judgements"]
    assert len(keys) == len(data["judgements"])
    assert all(row["correct"] for row in data["judgements"])


def test_script_main_passes_the_parsed_paths_to_run(tmp_path: Path, monkeypatch) -> None:
    module = load_script()
    captured: dict[str, Path] = {}

    def fake_run(gutenberg: Path, sentences: Path, evidence: Path, output: Path) -> int:
        captured.update(gutenberg=gutenberg, sentences=sentences, evidence=evidence, output=output)
        return EXIT_OK

    monkeypatch.setattr(module, "run", fake_run)
    monkeypatch.setattr(
        "sys.argv",
        [
            "measure_german_adjectival_noun_recovery.py",
            "--gutenberg",
            str(tmp_path / "book.txt"),
            "--sentences",
            str(tmp_path / "sentences.txt"),
            "--evidence",
            str(tmp_path / "evidence.json"),
            "--output",
            str(tmp_path / "report.md"),
        ],
    )

    assert module.main() == EXIT_OK
    assert captured["gutenberg"] == tmp_path / "book.txt"
    assert captured["sentences"] == tmp_path / "sentences.txt"
    assert captured["evidence"] == tmp_path / "evidence.json"
    assert captured["output"] == tmp_path / "report.md"

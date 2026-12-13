from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import italian_procomplementare_measurement
from mouseion_nlp.italian_procomplementare_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Ce l'ho fatta.\n", encoding="utf-8")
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
    monkeypatch.setattr(italian_procomplementare_measurement, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(italian_procomplementare_measurement, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "Italian Procomplementare Precision Evidence" in report
    assert "SKIP" in report
    assert "no precision claim" in report


def test_skip_status_is_distinct_from_success_and_usage_error() -> None:
    assert EXIT_OK == 0
    assert EXIT_SKIPPED not in (EXIT_OK, 1, 2)


def token(  # noqa: PLR0913 - mirrors the emitted token fields the measurement reads
    surface: str,
    raw_lemma: str,
    canonical_lemma: str,
    pos: str,
    *,
    head: int = 0,
    dependency: str = "root",
):
    return SimpleNamespace(
        surface=surface,
        raw_lemma=raw_lemma,
        canonical_lemma=canonical_lemma,
        pos=pos,
        head=head,
        dependency=dependency,
    )


def sentence(
    text: str,
    tokens: list[SimpleNamespace],
    *,
    multiword_tokens: list[SimpleNamespace] | None = None,
) -> SimpleNamespace:
    return SimpleNamespace(text=text, tokens=tokens, multiword_tokens=multiword_tokens or [])


def multiword(first: int, last: int, written_form: str) -> SimpleNamespace:
    return SimpleNamespace(
        first_word_ordinal=first, last_word_ordinal=last, written_form=written_form
    )


def corpus() -> SimpleNamespace:
    return SimpleNamespace(
        sentences=[
            sentence(
                "Ce l'ho fatta.",
                [
                    token("Ce", "ce", "ce", "PRON", head=3, dependency="expl"),
                    token("l'", "lo", "lo", "PRON", head=3, dependency="obj"),
                    token("ho", "avere", "avere", "AUX", head=3, dependency="aux"),
                    token("fatta", "fare", "farcela", "VERB"),
                ],
            ),
            sentence(
                "Non prendertela.",
                [
                    token("Non", "non", "non", "ADV", head=1, dependency="advmod"),
                    token("prender", "prendere", "prendersela", "VERB", head=1),
                    token("te", "te", "te", "PRON", head=1, dependency="expl"),
                    token("la", "la", "la", "PRON", head=1, dependency="obj"),
                ],
                multiword_tokens=[multiword(1, 3, "prendertela")],
            ),
            sentence(
                "La fatta.",
                [
                    token("La", "la", "la", "DET", head=1, dependency="det"),
                    token("fatta", "fatto", "fatto", "NOUN"),
                ],
            ),
        ]
    )


def test_measure_counts_recoveries_and_leaves_an_unreviewed_run_unclaimed() -> None:
    measurement = measure(corpus())

    assert measurement.sentence_count == 3
    assert measurement.token_count == 10
    assert measurement.recovery_count == 2
    assert measurement.lemma_change_count == 2
    assert measurement.proclitic_count == 1
    assert measurement.enclitic_count == 1
    assert measurement.mixed_count == 0
    assert measurement.unmatched_count == 0
    assert measurement.headword_counts == (("farcela", 1), ("prendersela", 1))
    assert measurement.lemma_pairs == (
        ("fare", "farcela", 1),
        ("prendere", "prendersela", 1),
    )
    assert measurement.reviewed_corpus is False
    assert measurement.reviewed_rows == 0
    assert measurement.reviewed_false_positives == 0
    assert [row.surface for row in measurement.spot_checks] == ["fatta", "prender"]


def test_measure_binds_reviewed_verdicts_to_the_source_hash(monkeypatch) -> None:
    monkeypatch.setattr(italian_procomplementare_measurement, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(
        italian_procomplementare_measurement,
        "REVIEWED_OCCURRENCES",
        {(1, "fatta", "fare"): True, (2, "prender", "prendere"): False},
    )

    reviewed = measure(corpus(), source_sha256="hash")
    other_input = measure(corpus(), source_sha256="another hash")

    assert reviewed.reviewed_corpus is True
    assert reviewed.reviewed_rows == 2
    assert reviewed.reviewed_false_positives == 1
    assert other_input.reviewed_corpus is False
    assert other_input.reviewed_rows == 0
    assert other_input.reviewed_false_positives == 0


def test_measure_treats_a_repeated_occurrence_as_unreviewed(monkeypatch) -> None:
    monkeypatch.setattr(italian_procomplementare_measurement, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(
        italian_procomplementare_measurement,
        "REVIEWED_OCCURRENCES",
        {(1, "fatta", "fare"): True},
    )
    repeated = SimpleNamespace(
        sentences=[
            sentence(
                "Ce l'ho fatta e ce l'ho fatta.",
                [
                    token("Ce", "ce", "ce", "PRON", head=3, dependency="expl"),
                    token("l'", "lo", "lo", "PRON", head=3, dependency="obj"),
                    token("ho", "avere", "avere", "AUX", head=3, dependency="aux"),
                    token("fatta", "fare", "farcela", "VERB"),
                    token("e", "e", "e", "CCONJ", head=3, dependency="cc"),
                    token("ce", "ce", "ce", "PRON", head=7, dependency="expl"),
                    token("l'", "lo", "lo", "PRON", head=7, dependency="obj"),
                    token("ho", "avere", "avere", "AUX", head=7, dependency="aux"),
                    token("fatta", "fare", "farcela", "VERB"),
                ],
            )
        ]
    )

    measurement = measure(repeated, source_sha256="hash")

    assert [row.surface for row in measurement.spot_checks] == ["fatta", "fatta"]
    assert measurement.reviewed_rows == 0


def test_measure_counts_a_recovery_whose_canonical_lemma_the_analyzer_already_had() -> None:
    analyzed = SimpleNamespace(
        sentences=[
            sentence(
                "Ce l'ho fatta.",
                [
                    token("Ce", "ce", "ce", "PRON", head=3, dependency="expl"),
                    token("l'", "lo", "lo", "PRON", head=3, dependency="obj"),
                    token("ho", "avere", "avere", "AUX", head=3, dependency="aux"),
                    token("fatta", "farcela", "farcela", "VERB"),
                ],
            )
        ]
    )

    measurement = measure(analyzed)

    assert measurement.recovery_count == 1
    assert measurement.lemma_change_count == 0
    assert measurement.proclitic_count == 0
    assert measurement.spot_checks == ()


def test_measure_reports_the_matched_signature_and_placement() -> None:
    attached = SimpleNamespace(
        sentences=[
            sentence(
                "Non prendertela.",
                [
                    token("Non", "non", "non", "ADV", head=1, dependency="advmod"),
                    token("prender", "prendere", "prendersela", "VERB", head=1),
                    token("te", "te", "te", "PRON", head=1, dependency="expl"),
                    token("la", "la", "la", "PRON", head=1, dependency="obj"),
                ],
                multiword_tokens=[multiword(1, 3, "prendertela")],
            )
        ]
    )
    separate = SimpleNamespace(
        sentences=[
            sentence(
                "Ce l'ha con me.",
                [
                    token("Ce", "ce", "ce", "PRON", head=2, dependency="iobj"),
                    token("l'", "lo", "lo", "PRON", head=2, dependency="obj"),
                    token("ha", "avere", "avercela", "VERB", head=2),
                    token("con", "con", "con", "ADP", head=4, dependency="case"),
                    token("me", "me", "me", "PRON", head=2, dependency="obl"),
                ],
            )
        ]
    )

    attached_row = measure(attached).spot_checks[0]
    separate_row = measure(separate).spot_checks[0]

    assert (attached_row.rule, attached_row.placement, attached_row.signature) == (
        "enclitic",
        "attached",
        "te/expl, la/obj",
    )
    assert (separate_row.rule, separate_row.placement, separate_row.signature) == (
        "proclitic",
        "separate",
        "ce/iobj, l'/obj",
    )


def test_measure_reports_an_unmatched_headword_token() -> None:
    bare = SimpleNamespace(
        sentences=[
            sentence(
                "Farcela.",
                [
                    token("Farcela", "fare", "farcela", "VERB"),
                ],
            )
        ]
    )

    measurement = measure(bare)

    assert measurement.proclitic_count == 0
    assert measurement.enclitic_count == 0
    assert measurement.unmatched_count == 1
    assert (measurement.spot_checks[0].rule, measurement.spot_checks[0].signature) == (
        "unmatched",
        "",
    )


def recovery_corpus(surfaces: list[tuple[str, str, str]]) -> SimpleNamespace:
    tokens = []
    for ordinal, (surface, raw_lemma, headword) in enumerate(surfaces):
        tokens.append(token(surface, raw_lemma, headword, "VERB"))
        tokens.append(token("ci", "ci", "ci", "PRON", head=ordinal * 2, dependency="expl"))
    return SimpleNamespace(sentences=[sentence(" ".join(s for s, _, _ in surfaces), tokens)])


def test_spot_checks_stop_at_the_limit_while_forms_are_distinct(monkeypatch) -> None:
    monkeypatch.setattr(italian_procomplementare_measurement, "SPOT_CHECK_LIMIT", 2)

    measurement = measure(
        recovery_corpus(
            [
                ("metto", "mettere", "metterci"),
                ("voglio", "volere", "volerci"),
                ("sto", "stare", "starci"),
            ]
        )
    )

    assert [row.surface for row in measurement.spot_checks] == ["metto", "voglio"]


def test_spot_checks_fill_the_sample_with_repeated_forms(monkeypatch) -> None:
    monkeypatch.setattr(italian_procomplementare_measurement, "SPOT_CHECK_LIMIT", 3)

    measurement = measure(recovery_corpus([("sto", "stare", "starci"), ("sto", "stare", "starci")]))

    assert [row.surface for row in measurement.spot_checks] == ["sto", "sto"]


def provenance() -> ReportProvenance:
    return ReportProvenance(
        source_title="title",
        source_url="url",
        source_sha256="hash",
        stanza_version="stanza",
        generator_command="command",
    )


def test_render_report_escapes_pipes_in_the_spot_check_context() -> None:
    piped = SimpleNamespace(
        sentences=[
            sentence(
                "Ce l'ho fatta | davvero.",
                [
                    token("Ce", "ce", "ce", "PRON", head=3, dependency="expl"),
                    token("l'", "lo", "lo", "PRON", head=3, dependency="obj"),
                    token("ho", "avere", "avere", "AUX", head=3, dependency="aux"),
                    token("fatta", "fare", "farcela", "VERB"),
                ],
            )
        ]
    )

    report = render_report(measure(piped), provenance())

    assert "Ce l'ho fatta \\| davvero." in report


def test_render_report_reports_signature_and_placement() -> None:
    report = render_report(measure(corpus()), provenance())

    assert "| Placement | Signature |" in report
    assert "| `ce/expl, l'/obj` |" in report


def test_render_report_makes_no_precision_claim_for_an_unreviewed_corpus() -> None:
    report = render_report(measure(corpus()), provenance())

    assert "no precision claim" in report
    assert "| Precision on the reviewed rows |" not in report


def test_render_report_states_precision_for_the_reviewed_corpus(monkeypatch) -> None:
    monkeypatch.setattr(italian_procomplementare_measurement, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(
        italian_procomplementare_measurement,
        "REVIEWED_OCCURRENCES",
        {(1, "fatta", "fare"): True, (2, "prender", "prendere"): False},
    )

    report = render_report(measure(corpus(), source_sha256="hash"), provenance())

    assert "| Spot-check rows reviewed | 2 |" in report
    assert "| Identity false positives in the reviewed rows | 1 |" in report
    assert "| Precision on the reviewed rows | 50.0% |" in report

from __future__ import annotations

from pathlib import Path
from types import SimpleNamespace

from mouseion_nlp import italian_pronominal_measurement
from mouseion_nlp.italian_pronominal_measurement import (
    EXIT_OK,
    EXIT_SKIPPED,
    ReportProvenance,
    measure,
    render_report,
    run,
)


def write_input(tmp_path: Path) -> Path:
    path = tmp_path / "input.txt"
    path.write_text("Mi pento.\n", encoding="utf-8")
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
    monkeypatch.setattr(italian_pronominal_measurement, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


def test_completed_run_exits_zero_and_writes_report(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setattr(italian_pronominal_measurement, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = run(write_input(tmp_path), output)

    assert status == EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert "Italian Inherently Pronominal Precision Evidence" in report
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
                "Mi pento.",
                [
                    token("Mi", "mi", "mi", "PRON", head=1, dependency="iobj"),
                    token("pento", "pentire", "pentirsi", "VERB"),
                ],
            ),
            sentence(
                "Devi fidarti.",
                [
                    token("Devi", "dovere", "dovere", "AUX", head=1, dependency="aux"),
                    token("fidarti", "fidare", "fidarsi", "VERB"),
                ],
            ),
            sentence(
                "Il pentimento.",
                [
                    token("pentimento", "pentimento", "pentimento", "NOUN"),
                ],
            ),
        ]
    )


def test_measure_counts_recoveries_and_leaves_an_unreviewed_run_unclaimed() -> None:
    measurement = measure(corpus())

    assert measurement.sentence_count == 3
    assert measurement.token_count == 5
    assert measurement.recovery_count == 2
    assert measurement.lemma_change_count == 2
    assert measurement.dependent_count == 1
    assert measurement.enclitic_count == 1
    assert measurement.unmatched_count == 0
    assert measurement.headword_counts == (("fidarsi", 1), ("pentirsi", 1))
    assert measurement.lemma_pairs == (
        ("fidare", "fidarsi", 1),
        ("pentire", "pentirsi", 1),
    )
    assert measurement.reviewed_corpus is False
    assert measurement.reviewed_rows == 0
    assert measurement.reviewed_false_positives == 0
    assert [row.surface for row in measurement.spot_checks] == ["pento", "fidarti"]


def test_measure_binds_reviewed_verdicts_to_the_source_hash(monkeypatch) -> None:
    monkeypatch.setattr(italian_pronominal_measurement, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(
        italian_pronominal_measurement,
        "REVIEWED_OCCURRENCES",
        {(1, "pento", "pentire"): True, (2, "fidarti", "fidare"): False},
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
    monkeypatch.setattr(italian_pronominal_measurement, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(
        italian_pronominal_measurement,
        "REVIEWED_OCCURRENCES",
        {(1, "pento", "pentire"): True},
    )
    repeated = SimpleNamespace(
        sentences=[
            sentence(
                "Mi pento e mi pento.",
                [
                    token("Mi", "mi", "mi", "PRON", head=1, dependency="iobj"),
                    token("pento", "pentire", "pentirsi", "VERB"),
                    token("e", "e", "e", "CCONJ", head=3, dependency="cc"),
                    token("mi", "mi", "mi", "PRON", head=4, dependency="iobj"),
                    token("pento", "pentire", "pentirsi", "VERB"),
                ],
            )
        ]
    )

    measurement = measure(repeated, source_sha256="hash")

    assert [row.surface for row in measurement.spot_checks] == ["pento", "pento"]
    assert measurement.reviewed_rows == 0


def test_measure_counts_a_recovery_whose_canonical_lemma_the_analyzer_already_had() -> None:
    analyzed = SimpleNamespace(
        sentences=[
            sentence(
                "Mi pento.",
                [
                    token("Mi", "mi", "mi", "PRON", head=1, dependency="expl"),
                    token("pento", "pentirsi", "pentirsi", "VERB"),
                ],
            )
        ]
    )

    measurement = measure(analyzed)

    assert measurement.recovery_count == 1
    assert measurement.lemma_change_count == 0
    assert measurement.dependent_count == 0
    assert measurement.spot_checks == ()


def test_measure_reports_the_matched_signature_and_placement() -> None:
    attached = SimpleNamespace(
        sentences=[
            sentence(
                "Devi pentirti.",
                [
                    token("Devi", "dovere", "dovere", "AUX", head=1, dependency="aux"),
                    token("pentir", "pentire", "pentirsi", "VERB"),
                    token("ti", "ti", "ti", "PRON", head=1, dependency="expl"),
                ],
                multiword_tokens=[multiword(1, 2, "pentirti")],
            )
        ]
    )
    separate = SimpleNamespace(
        sentences=[
            sentence(
                "Me ne pento.",
                [
                    token("Me", "me", "me", "PRON", head=2, dependency="iobj"),
                    token("ne", "ne", "ne", "PRON", head=2, dependency="expl"),
                    token("pento", "pentire", "pentirsi", "VERB"),
                ],
            )
        ]
    )

    attached_row = measure(attached).spot_checks[0]
    separate_row = measure(separate).spot_checks[0]

    assert (attached_row.rule, attached_row.placement, attached_row.signature) == (
        "reflexive-dependent",
        "attached",
        "ti/expl",
    )
    assert (separate_row.rule, separate_row.placement, separate_row.signature) == (
        "reflexive-dependent",
        "separate",
        "me/iobj",
    )


def test_measure_reports_an_unmatched_headword_token() -> None:
    impersonal = SimpleNamespace(
        sentences=[
            sentence(
                "Si pento.",
                [
                    token("Si", "si", "si", "PRON", head=1, dependency="expl:impers"),
                    token("pento", "pentire", "pentirsi", "VERB"),
                ],
            )
        ]
    )

    measurement = measure(impersonal)

    assert measurement.dependent_count == 0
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
        tokens.append(token("mi", "mi", "mi", "PRON", head=ordinal * 2, dependency="expl"))
    return SimpleNamespace(
        sentences=[
            sentence(
                " ".join(s for s, _, _ in surfaces),
                tokens,
                multiword_tokens=[],
            )
        ]
    )


def test_spot_checks_stop_at_the_limit_while_forms_are_distinct(monkeypatch) -> None:
    monkeypatch.setattr(italian_pronominal_measurement, "SPOT_CHECK_LIMIT", 2)

    measurement = measure(
        recovery_corpus(
            [
                ("pento", "pentire", "pentirsi"),
                ("fido", "fidare", "fidarsi"),
                ("lamento", "lamentare", "lamentarsi"),
            ]
        )
    )

    assert [row.surface for row in measurement.spot_checks] == ["pento", "fido"]


def test_spot_checks_fill_the_sample_with_repeated_forms(monkeypatch) -> None:
    monkeypatch.setattr(italian_pronominal_measurement, "SPOT_CHECK_LIMIT", 3)

    measurement = measure(
        recovery_corpus([("pento", "pentire", "pentirsi"), ("pento", "pentire", "pentirsi")])
    )

    assert [row.surface for row in measurement.spot_checks] == ["pento", "pento"]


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
                "Mi pento | davvero.",
                [
                    token("Mi", "mi", "mi", "PRON", head=1, dependency="iobj"),
                    token("pento", "pentire", "pentirsi", "VERB"),
                ],
            )
        ]
    )

    report = render_report(measure(piped), provenance())

    assert "Mi pento \\| davvero." in report


def test_render_report_reports_signature_and_placement() -> None:
    report = render_report(measure(corpus()), provenance())

    assert "| Placement | Signature |" in report
    assert "| `mi/iobj` |" in report


def test_render_report_makes_no_precision_claim_for_an_unreviewed_corpus() -> None:
    report = render_report(measure(corpus()), provenance())

    assert "no precision claim" in report
    assert "| Precision on the reviewed rows |" not in report


def test_render_report_states_precision_for_the_reviewed_corpus(monkeypatch) -> None:
    monkeypatch.setattr(italian_pronominal_measurement, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(
        italian_pronominal_measurement,
        "REVIEWED_OCCURRENCES",
        {(1, "pento", "pentire"): True, (2, "fidarti", "fidare"): False},
    )

    report = render_report(measure(corpus(), source_sha256="hash"), provenance())

    assert "| Spot-check rows reviewed | 2 |" in report
    assert "| Identity false positives in the reviewed rows | 1 |" in report
    assert "| Precision on the reviewed rows | 50.0% |" in report

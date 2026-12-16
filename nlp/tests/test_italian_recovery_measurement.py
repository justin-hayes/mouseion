"""Shared tests for the Italian recovery precision measurements.

The procomplementare and *-si* reports have one measurement core, so the
generic behaviour is tested once against both modules; each module's match
rule keeps its own signature test.
"""

from __future__ import annotations

from dataclasses import dataclass
from pathlib import Path
from types import SimpleNamespace

import pytest

from mouseion_nlp import italian_procomplementare_measurement, italian_pronominal_measurement
from mouseion_nlp.italian_recovery_measurement import ReportProvenance, Source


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


@dataclass(frozen=True)
class Case:
    module: SimpleNamespace
    title: str
    input_text: str
    input_count: int
    corpus: SimpleNamespace
    rule_counts: dict[str, int]
    headword_counts: tuple[tuple[str, int], ...]
    lemma_pairs: tuple[tuple[str, str, int], ...]
    reviewed_occurrences: dict[tuple[int, str, str], bool]
    already_canonical: SimpleNamespace
    unmatched: SimpleNamespace
    recovery_surfaces: list[tuple[str, str, str]]
    signature_expected: tuple[str, str, str]
    signature_snippet: str
    piped: SimpleNamespace


def pro_corpus() -> SimpleNamespace:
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


def pronominal_corpus() -> SimpleNamespace:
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


def pro_case() -> Case:
    return Case(
        module=italian_procomplementare_measurement,
        title="Italian Procomplementare Precision Evidence",
        input_text="Ce l'ho fatta | davvero.\n",
        input_count=2,
        corpus=pro_corpus(),
        rule_counts={"proclitic": 1, "enclitic": 1, "mixed": 0, "unmatched": 0},
        headword_counts=(("farcela", 1), ("prendersela", 1)),
        lemma_pairs=(("fare", "farcela", 1), ("prendere", "prendersela", 1)),
        reviewed_occurrences={
            (1, "fatta", "fare"): True,
            (2, "prender", "prendere"): False,
        },
        already_canonical=SimpleNamespace(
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
        ),
        unmatched=SimpleNamespace(
            sentences=[
                sentence(
                    "Farcela.",
                    [token("Farcela", "fare", "farcela", "VERB")],
                )
            ]
        ),
        recovery_surfaces=[
            ("metto", "mettere", "metterci"),
            ("voglio", "volere", "volerci"),
            ("sto", "stare", "starci"),
        ],
        signature_expected=("enclitic", "attached", "te/expl, la/obj"),
        signature_snippet="| `ce/expl, l'/obj` |",
        piped=SimpleNamespace(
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
        ),
    )


def pronominal_case() -> Case:
    return Case(
        module=italian_pronominal_measurement,
        title="Italian Inherently Pronominal Precision Evidence",
        input_text="Mi pento | davvero.\n",
        input_count=2,
        corpus=pronominal_corpus(),
        rule_counts={"reflexive-dependent": 1, "enclitic": 1, "unmatched": 0},
        headword_counts=(("fidarsi", 1), ("pentirsi", 1)),
        lemma_pairs=(("fidare", "fidarsi", 1), ("pentire", "pentirsi", 1)),
        reviewed_occurrences={
            (1, "pento", "pentire"): True,
            (2, "fidarti", "fidare"): False,
        },
        already_canonical=SimpleNamespace(
            sentences=[
                sentence(
                    "Mi pento.",
                    [
                        token("Mi", "mi", "mi", "PRON", head=1, dependency="expl"),
                        token("pento", "pentirsi", "pentirsi", "VERB"),
                    ],
                )
            ]
        ),
        unmatched=SimpleNamespace(
            sentences=[
                sentence(
                    "Si pento.",
                    [
                        token("Si", "si", "si", "PRON", head=1, dependency="expl:impers"),
                        token("pento", "pentire", "pentirsi", "VERB"),
                    ],
                )
            ]
        ),
        recovery_surfaces=[
            ("pento", "pentire", "pentirsi"),
            ("fido", "fidare", "fidarsi"),
            ("lamento", "lamentare", "lamentarsi"),
        ],
        signature_expected=("reflexive-dependent", "attached", "ti/expl"),
        signature_snippet="| `mi/iobj` |",
        piped=SimpleNamespace(
            sentences=[
                sentence(
                    "Mi pento | davvero.",
                    [
                        token("Mi", "mi", "mi", "PRON", head=1, dependency="iobj"),
                        token("pento", "pentire", "pentirsi", "VERB"),
                    ],
                )
            ]
        ),
    )


CASES = [
    pytest.param(pro_case, id="procomplementare"),
    pytest.param(pronominal_case, id="pronominal"),
]


def write_inputs(tmp_path: Path, case: Case) -> list[Path]:
    paths = []
    for index in range(case.input_count):
        path = tmp_path / f"input-{index}.txt"
        path.write_text(case.input_text, encoding="utf-8")
        paths.append(path)
    return paths


def provenance() -> ReportProvenance:
    return ReportProvenance(
        sources=(Source("title", "url", "hash"),),
        combined_sha256="hash",
        stanza_version="stanza",
        generator_command="command",
    )


@pytest.mark.parametrize("case_factory", CASES)
def test_skipped_run_exits_with_distinct_status_and_writes_nothing(
    case_factory, tmp_path: Path, monkeypatch, capsys
) -> None:
    case = case_factory()
    monkeypatch.setattr(case.module, "Producer", UnavailableProducer)
    output = tmp_path / "report.md"

    status = case.module.run(write_inputs(tmp_path, case), output)

    assert status == case.module.EXIT_SKIPPED
    assert not output.exists()
    assert "SKIP" in capsys.readouterr().err


@pytest.mark.parametrize("case_factory", CASES)
def test_completed_run_exits_zero_and_writes_report(
    case_factory, tmp_path: Path, monkeypatch
) -> None:
    case = case_factory()
    monkeypatch.setattr(case.module, "Producer", AvailableProducer)
    output = tmp_path / "report.md"

    status = case.module.run(write_inputs(tmp_path, case), output)

    assert status == case.module.EXIT_OK
    assert output.exists()
    report = output.read_text(encoding="utf-8")
    assert case.title in report
    assert "no precision claim" in report


@pytest.mark.parametrize("case_factory", CASES)
def test_skip_status_is_distinct_from_success_and_usage_error(case_factory) -> None:
    case = case_factory()
    assert case.module.EXIT_OK == 0
    assert case.module.EXIT_SKIPPED not in (case.module.EXIT_OK, 1, 2)


@pytest.mark.parametrize("case_factory", CASES)
def test_measure_counts_recoveries_and_leaves_an_unreviewed_run_unclaimed(
    case_factory,
) -> None:
    case = case_factory()
    measurement = case.module.measure(case.corpus)

    assert measurement.recovery_count == 2
    assert measurement.lemma_change_count == 2
    assert dict(measurement.rule_counts) == case.rule_counts
    assert measurement.headword_counts == case.headword_counts
    assert measurement.lemma_pairs == case.lemma_pairs
    assert measurement.reviewed_corpus is False
    assert measurement.reviewed_rows == 0
    assert measurement.reviewed_false_positives == 0
    assert [row.surface for row in measurement.spot_checks] == (
        ["fatta", "prender"]
        if case.module is italian_procomplementare_measurement
        else ["pento", "fidarti"]
    )


@pytest.mark.parametrize("case_factory", CASES)
def test_measure_binds_reviewed_verdicts_to_the_source_hash(case_factory, monkeypatch) -> None:
    case = case_factory()
    monkeypatch.setattr(case.module, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(case.module, "REVIEWED_OCCURRENCES", case.reviewed_occurrences)

    reviewed = case.module.measure(case.corpus, source_sha256="hash")
    other_input = case.module.measure(case.corpus, source_sha256="another hash")

    assert reviewed.reviewed_corpus is True
    assert reviewed.reviewed_rows == 2
    assert reviewed.reviewed_false_positives == 1
    assert other_input.reviewed_corpus is False
    assert other_input.reviewed_rows == 0
    assert other_input.reviewed_false_positives == 0


@pytest.mark.parametrize("case_factory", CASES)
def test_measure_leaves_a_sample_without_a_verdict_unreviewed(case_factory, monkeypatch) -> None:
    case = case_factory()
    monkeypatch.setattr(case.module, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(case.module, "REVIEWED_OCCURRENCES", {})

    measurement = case.module.measure(case.corpus, source_sha256="hash")

    assert measurement.reviewed_corpus is False
    assert measurement.reviewed_rows == 0


@pytest.mark.parametrize("case_factory", CASES)
def test_measure_treats_a_repeated_occurrence_as_unreviewed(case_factory, monkeypatch) -> None:
    case = case_factory()
    if case.module is italian_procomplementare_measurement:
        first_surface, first_raw, first_headword = "fatta", "fare", "farcela"
        repeated = SimpleNamespace(
            sentences=[
                sentence(
                    "Ce l'ho fatta e ce l'ho fatta.",
                    [
                        token("Ce", "ce", "ce", "PRON", head=3, dependency="expl"),
                        token("l'", "lo", "lo", "PRON", head=3, dependency="obj"),
                        token("ho", "avere", "avere", "AUX", head=3, dependency="aux"),
                        token(first_surface, first_raw, first_headword, "VERB"),
                        token("e", "e", "e", "CCONJ", head=7, dependency="cc"),
                        token("ce", "ce", "ce", "PRON", head=7, dependency="expl"),
                        token("l'", "lo", "lo", "PRON", head=7, dependency="obj"),
                        token("ho", "avere", "avere", "AUX", head=7, dependency="aux"),
                        token(first_surface, first_raw, first_headword, "VERB"),
                    ],
                )
            ]
        )
    else:
        first_surface, first_raw, first_headword = "pento", "pentire", "pentirsi"
        repeated = SimpleNamespace(
            sentences=[
                sentence(
                    "Mi pento e mi pento.",
                    [
                        token("Mi", "mi", "mi", "PRON", head=1, dependency="iobj"),
                        token(first_surface, first_raw, first_headword, "VERB"),
                        token("e", "e", "e", "CCONJ", head=4, dependency="cc"),
                        token("mi", "mi", "mi", "PRON", head=4, dependency="iobj"),
                        token(first_surface, first_raw, first_headword, "VERB"),
                    ],
                )
            ]
        )
    monkeypatch.setattr(case.module, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(
        case.module,
        "REVIEWED_OCCURRENCES",
        {(1, first_surface, first_raw): True},
    )

    measurement = case.module.measure(repeated, source_sha256="hash")

    assert [row.surface for row in measurement.spot_checks] == [first_surface, first_surface]
    assert measurement.reviewed_rows == 0


@pytest.mark.parametrize("case_factory", CASES)
def test_measure_counts_a_recovery_whose_canonical_lemma_the_analyzer_already_had(
    case_factory,
) -> None:
    case = case_factory()
    measurement = case.module.measure(case.already_canonical)

    assert measurement.recovery_count == 1
    assert measurement.lemma_change_count == 0
    expected_headword = (
        "farcela" if case.module is italian_procomplementare_measurement else "pentirsi"
    )
    assert measurement.headword_counts == ((expected_headword, 1),)
    assert measurement.spot_checks == ()


@pytest.mark.parametrize("case_factory", CASES)
def test_measure_reports_an_unmatched_headword_token(case_factory) -> None:
    case = case_factory()
    measurement = case.module.measure(case.unmatched)

    assert sum(dict(measurement.rule_counts).values()) == 1
    assert measurement.spot_checks[0].rule == "unmatched"
    assert measurement.spot_checks[0].signature == ""


@pytest.mark.parametrize("case_factory", CASES)
def test_measure_reports_the_matched_signature_and_placement(case_factory) -> None:
    case = case_factory()
    attached, separate = _signature_corpora(case)

    attached_row = case.module.measure(attached).spot_checks[0]
    separate_row = case.module.measure(separate).spot_checks[0]

    assert (attached_row.rule, attached_row.placement, attached_row.signature) == (
        case.signature_expected
    )
    assert separate_row.placement == "separate"


def _signature_corpora(case: Case) -> tuple[SimpleNamespace, SimpleNamespace]:
    if case.module is italian_procomplementare_measurement:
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
        return attached, separate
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
    return attached, separate


def recovery_corpus(case: Case) -> SimpleNamespace:
    tokens = []
    for ordinal, (surface, raw_lemma, headword) in enumerate(case.recovery_surfaces):
        tokens.append(token(surface, raw_lemma, headword, "VERB"))
        clitic = "ci" if case.module is italian_procomplementare_measurement else "mi"
        tokens.append(token(clitic, clitic, clitic, "PRON", head=ordinal * 2, dependency="expl"))
    return SimpleNamespace(
        sentences=[sentence(" ".join(s for s, _, _ in case.recovery_surfaces), tokens)]
    )


@pytest.mark.parametrize("case_factory", CASES)
def test_spot_checks_stop_at_the_limit_while_forms_are_distinct(case_factory, monkeypatch) -> None:
    case = case_factory()
    monkeypatch.setattr(case.module, "SPOT_CHECK_LIMIT", 2)

    measurement = case.module.measure(recovery_corpus(case))

    assert [row.surface for row in measurement.spot_checks] == [
        case.recovery_surfaces[0][0],
        case.recovery_surfaces[1][0],
    ]


@pytest.mark.parametrize("case_factory", CASES)
def test_spot_checks_fill_the_sample_with_repeated_forms(case_factory, monkeypatch) -> None:
    case = case_factory()
    monkeypatch.setattr(case.module, "SPOT_CHECK_LIMIT", 2)
    first = case.recovery_surfaces[0]

    clitic = "ci" if case.module is italian_procomplementare_measurement else "mi"
    measurement = case.module.measure(
        SimpleNamespace(
            sentences=[
                sentence(
                    f"{first[0]} {first[0]}",
                    [
                        token(first[0], first[1], first[2], "VERB"),
                        token(clitic, clitic, clitic, "PRON", head=0, dependency="expl"),
                        token(first[0], first[1], first[2], "VERB"),
                        token(clitic, clitic, clitic, "PRON", head=2, dependency="expl"),
                    ],
                )
            ]
        )
    )

    assert [row.surface for row in measurement.spot_checks] == [first[0], first[0]]


@pytest.mark.parametrize("case_factory", CASES)
def test_render_report_escapes_pipes_in_the_spot_check_context(case_factory) -> None:
    case = case_factory()
    report = case.module.render_report(case.module.measure(case.piped), provenance())

    assert case.input_text.strip().replace("|", "\\|") in report


@pytest.mark.parametrize("case_factory", CASES)
def test_render_report_reports_signature_and_placement(case_factory) -> None:
    case = case_factory()
    report = case.module.render_report(case.module.measure(case.corpus), provenance())

    assert "| Placement | Signature |" in report
    assert case.signature_snippet in report


@pytest.mark.parametrize("case_factory", CASES)
def test_render_report_makes_no_precision_claim_for_an_unreviewed_corpus(
    case_factory,
) -> None:
    case = case_factory()
    report = case.module.render_report(case.module.measure(case.corpus), provenance())

    assert "no precision claim" in report
    assert "| Precision on the reviewed rows |" not in report
    assert "| Precision | insufficient sample (0 of 15 reviewed rewrites" in report
    assert "this input is not the reviewed corpus" in report


@pytest.mark.parametrize("case_factory", CASES)
def test_render_report_claims_no_precision_on_a_thin_reviewed_corpus(
    case_factory, monkeypatch
) -> None:
    case = case_factory()
    monkeypatch.setattr(case.module, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(case.module, "REVIEWED_OCCURRENCES", case.reviewed_occurrences)

    report = case.module.render_report(
        case.module.measure(case.corpus, source_sha256="hash"), provenance()
    )

    assert "| Spot-check rows reviewed | 2 |" in report
    assert "| Identity false positives in the reviewed rows | 1 |" in report
    assert "| Precision on the reviewed rows | insufficient sample (" in report
    assert "2 of 15 reviewed rewrites" in report
    assert "| Precision on the reviewed rows | 50.0% |" not in report


@pytest.mark.parametrize("case_factory", CASES)
def test_render_report_states_precision_for_a_covering_reviewed_sample(
    case_factory, monkeypatch
) -> None:
    from dataclasses import replace

    case = case_factory()
    monkeypatch.setattr(case.module, "REVIEWED_CORPUS_SHA256", "hash")
    monkeypatch.setattr(case.module, "REVIEWED_OCCURRENCES", case.reviewed_occurrences)
    measurement = case.module.measure(case.corpus, source_sha256="hash")
    headword = "farcela" if case.module is italian_procomplementare_measurement else "pentirsi"
    covering = replace(
        measurement,
        reviewed_rows=15,
        reviewed_false_positives=1,
        listed_lemmas=(headword,),
        reviewed_lemmas=(headword,),
    )

    report = case.module.render_report(covering, provenance())

    assert "| Precision on the reviewed rows | 93.3% |" in report


def test_procomplementare_measurement_reports_a_mixed_placement(
    monkeypatch,
) -> None:
    """One clitic on the verb and one written apart is a mixed placement."""
    mixed = SimpleNamespace(
        sentences=[
            sentence(
                "Non prendertela.",
                [
                    token("Non", "non", "non", "ADV", head=1, dependency="advmod"),
                    token("prender", "prendere", "prendersela", "VERB", head=1),
                    token("te", "te", "te", "PRON", head=1, dependency="expl"),
                    token("la", "la", "la", "PRON", head=1, dependency="obj"),
                ],
                multiword_tokens=[multiword(1, 2, "prenderte")],
            )
        ]
    )
    monkeypatch.setattr(italian_procomplementare_measurement, "SPOT_CHECK_LIMIT", 80)

    measurement = italian_procomplementare_measurement.measure(mixed)

    assert dict(measurement.rule_counts)["mixed"] == 1
    assert measurement.spot_checks[0].placement == "attached+separate"

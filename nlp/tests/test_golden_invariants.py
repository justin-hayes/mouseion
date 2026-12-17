"""Unit tests for the whole-corpus golden invariants without provisioned models."""

from __future__ import annotations

from types import SimpleNamespace
from typing import Any

from golden_invariants import (
    contraction_component_checks,
    raw_lemma_checks,
    source_text_checks,
)

from mouseion_nlp import Producer
from mouseion_nlp.greek_tables import GREEK_CONTRACTIONS
from mouseion_nlp.italian_tables import ITALIAN_CONTRACTIONS


def _word(  # noqa: PLR0913 - mirrors the Stanza word fields the stub exposes
    text: str,
    lemma: str,
    upos: str,
    start: int,
    end: int,
    *,
    word_id: int,
    head: int = 0,
) -> Any:
    return SimpleNamespace(
        text=text,
        lemma=lemma,
        upos=upos,
        feats=None,
        start_char=start,
        end_char=end,
        id=word_id,
        head=head,
        deprel="root",
        xpos=None,
    )


def _token(text: str, start: int, end: int, words: list[Any]) -> Any:
    return SimpleNamespace(text=text, start_char=start, end_char=end, words=words)


def _document(text: str, tokens: list[Any]) -> Any:
    sentence = SimpleNamespace(text=text, tokens=tokens)
    sentence.ents = []
    return SimpleNamespace(sentences=[sentence])


def _analyze(text: str, language: str, document: Any) -> Any:
    producer = Producer(pipeline_factory=lambda _language: lambda _text: document)
    return producer.analyze(text, language)


def _italian_contraction_artifact() -> tuple[Any, Any]:
    """Return the stub Document that leaves *col* whole and the producer output."""
    document = _document(
        "col",
        [_token("col", 0, 3, [_word("col", "col", "ADP", 0, 3, word_id=1)])],
    )
    return document, _analyze("col", "it", document)


def test_raw_lemma_check_accepts_producer_synthesized_contraction_components() -> None:
    """A split *col* produces two ADP/DET components with assigned lemmas."""
    document, artifact = _italian_contraction_artifact()
    sentences = list(artifact.sentences)
    assert len(sentences[0].tokens) == 2
    assert [token.raw_lemma for token in sentences[0].tokens] == ["con", "il"]

    checks = raw_lemma_checks(document, sentences, "it")

    assert len(checks) == 2
    assert all(check.passed for check in checks)
    assert {check.exemption for check in checks} == {"italian-unsplit-contraction-component"}


def test_raw_lemma_check_fails_when_a_repair_overwrites_the_analyzer_lemma() -> None:
    document = _document(
        "pane",
        [_token("pane", 0, 4, [_word("pane", "pane", "NOUN", 0, 4, word_id=1)])],
    )
    artifact = _analyze("pane", "it", document)
    assert raw_lemma_checks(document, list(artifact.sentences), "it")[0].passed

    artifact.sentences[0].tokens[0].raw_lemma = "panino"

    checks = raw_lemma_checks(document, list(artifact.sentences), "it")
    assert len(checks) == 1
    assert not checks[0].passed
    assert "panino" in checks[0].detail
    assert "pane" in checks[0].detail


def test_contraction_component_check_fails_when_a_component_is_retagged_verb() -> None:
    """A contraction's article component must never become eligible vocabulary."""
    _document_obj, artifact = _italian_contraction_artifact()
    sentences = list(artifact.sentences)
    assert contraction_component_checks(sentences, ITALIAN_CONTRACTIONS)[0].passed

    sentences[0].tokens[1].pos = "VERB"

    checks = contraction_component_checks(sentences, ITALIAN_CONTRACTIONS)
    assert len(checks) == 1
    assert not checks[0].passed
    assert "VERB" in checks[0].detail


def test_source_text_check_fails_when_sentence_text_or_token_surface_diverges() -> None:
    text = "Il cane dorme."
    document = _document(
        text,
        [
            _token("Il", 0, 2, [_word("Il", "il", "DET", 0, 2, word_id=1)]),
            _token("cane", 3, 7, [_word("cane", "cane", "NOUN", 3, 7, word_id=2)]),
            _token("dorme", 8, 13, [_word("dorme", "dormire", "VERB", 8, 13, word_id=3)]),
            _token(".", 13, 14, [_word(".", ".", "PUNCT", 13, 14, word_id=4)]),
        ],
    )
    artifact = _analyze(text, "it", document)
    sentences = list(artifact.sentences)
    assert all(check.passed for check in source_text_checks(text, sentences))

    sentences[0].text = "Il cane corse."
    failures = [check for check in source_text_checks(text, sentences) if not check.passed]
    assert [check.scope for check in failures] == ["boundary"]

    sentences[0].text = text
    sentences[0].tokens[1].surface = "cani"
    failures = [check for check in source_text_checks(text, sentences) if not check.passed]
    assert [check.scope for check in failures] == ["token"]
    assert "cani" in failures[0].detail

    sentences[0].tokens[1].surface = "cane"
    sentences[0].tokens[1].location.start_offset = 4
    failures = [check for check in source_text_checks(text, sentences) if not check.passed]
    assert [check.scope for check in failures] == ["token"]


def test_source_text_check_fails_when_a_multiword_span_does_not_slice_its_form() -> None:
    text = "col"
    _document_obj, artifact = _italian_contraction_artifact()
    sentences = list(artifact.sentences)
    assert all(check.passed for check in source_text_checks(text, sentences))

    sentences[0].multiword_tokens[0].written_form = "con"

    failures = [check for check in source_text_checks(text, sentences) if not check.passed]
    assert [check.scope for check in failures] == ["multiword"]
    assert "con" in failures[0].detail

    # Components inside a Multiword token are exempt from the surface check.
    assert all(
        check.passed for check in source_text_checks(text, sentences) if check.scope == "token"
    )


def test_raw_lemma_check_accepts_producer_synthesized_french_clitic_components() -> None:
    """A split imperative clitic cluster is an explicit synthetic exemption."""
    document = _document(
        "Attends-moi",
        [
            _token(
                "Attends-moi",
                0,
                11,
                [_word("Attends-moi", "Attends-moi", "INTJ", 0, 11, word_id=1)],
            )
        ],
    )
    artifact = _analyze("Attends-moi", "fr", document)
    sentences = list(artifact.sentences)
    assert len(sentences[0].tokens) == 2

    checks = raw_lemma_checks(document, sentences, "fr")

    assert len(checks) == 2
    assert all(check.passed for check in checks)
    assert {check.exemption for check in checks} == {"french-imperative-clitic-split-component"}


def test_contraction_check_matches_greek_forms_ending_in_final_sigma() -> None:
    """Case folding turns final sigma into sigma, so both sides must fold alike."""
    for written in ("στης", "στους", "στις"):
        tokens = [
            SimpleNamespace(surface="σ", pos="ADP", raw_lemma="σε"),
            SimpleNamespace(surface="τους", pos="VERB", raw_lemma="ο"),
        ]
        sentence = SimpleNamespace(
            tokens=tokens,
            multiword_tokens=[
                SimpleNamespace(
                    written_form=written,
                    first_word_ordinal=0,
                    last_word_ordinal=1,
                    location=SimpleNamespace(start_offset=0, end_offset=len(written)),
                )
            ],
        )

        checks = contraction_component_checks([sentence], GREEK_CONTRACTIONS)
        assert len(checks) == 1
        assert not checks[0].passed
        assert "VERB" in checks[0].detail

        tokens[1].pos = "DET"
        checks = contraction_component_checks([sentence], GREEK_CONTRACTIONS)
        assert len(checks) == 1
        assert checks[0].passed

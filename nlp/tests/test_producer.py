import json
import logging
import unicodedata
from collections.abc import Callable
from datetime import UTC, datetime
from pathlib import Path
from types import SimpleNamespace
from typing import Any
from unittest.mock import patch

import pytest
import stanza
import torch
from google.protobuf.json_format import MessageToDict
from mouseion.v1 import normalized_corpus_pb2
from stanza.pipeline.core import DownloadMethod

from mouseion_nlp import Producer, SourceDocument
from mouseion_nlp import producer as producer_module
from mouseion_nlp.greek_doublets import load_greek_doublets
from mouseion_nlp.model_config import LanguageModelConfig, model_config_for_language
from mouseion_nlp.producer import (
    FRENCH_IMPERATIVE_HOST_LEMMAS,
    GREEK_ANO_TELEIA,
    GREEK_MEDIOPASSIVE_HEADWORDS,
    FrenchLemmaException,
    ItalianClitic,
    TokenizerToken,
    french_clitic_split,
    french_compound_headword,
    french_is_elided_function_word,
    french_study_frequency,
    italian_reflexive_clitic,
    italian_verb_clitics,
    load_french_lemma_exceptions,
    load_greek_lemma_exceptions,
    load_greek_lemma_repair,
    load_greek_mediopassive_headwords,
    load_greek_participle_headwords,
    load_italian_lemma_exceptions,
    merge_french_dialogue_sentences,
    merge_german_ordinal_sentences,
    merge_greek_abbreviation_sentences,
    merge_greek_ano_teleia_sentences,
    merge_greek_dialogue_sentences,
    merge_greek_quoted_speech_sentences,
    merge_greek_sentences,
    merge_italian_abbreviation_sentences,
    merge_italian_dialogue_sentences,
    merge_italian_sentences,
    repair_french_clitic_tokens,
    split_greek_ano_teleia_sentences,
    split_italian_ellipsis_sentences,
)


def word(  # noqa: PLR0913 - mirrors the Stanza Word fields the fake token exposes
    text: str,
    lemma: str,
    upos: str,
    feats: str | None,
    start: int,
    end: int,
    *,
    id: int | None = None,
    head: int = 0,
    deprel: str = "root",
    xpos: str | None = None,
):
    return SimpleNamespace(
        text=text,
        lemma=lemma,
        upos=upos,
        feats=feats,
        start_char=start,
        end_char=end,
        id=id,
        head=head,
        deprel=deprel,
        xpos=xpos,
    )


def token(text: str, *words: Any):
    """Build the Stanza token shape the producer reads: written form plus words."""
    start = words[0].start_char if words else 0
    end = words[-1].end_char if words else start + len(text)
    return SimpleNamespace(text=text, start_char=start, end_char=end, words=list(words))


def test_maps_one_batch_stanza_result_to_versioned_artifact() -> None:
    calls = []
    stanza_result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Goethe schrieb.",
                tokens=[
                    SimpleNamespace(words=[word("Goethe", "Goethe", "PROPN", "Case=Nom", 0, 6)]),
                    SimpleNamespace(
                        words=[word("schrieb", "schreiben", "VERB", "Tense=Past", 7, 14)]
                    ),
                    SimpleNamespace(words=[word(".", ".", "PUNCT", None, 14, 15)]),
                ],
            )
        ]
    )

    def factory(language: str):
        assert language == "de"

        def pipeline(text: str):
            calls.append(text)
            return stanza_result

        return pipeline

    artifact = Producer(pipeline_factory=factory).analyze(
        "Goethe schrieb.",
        "de",
        SourceDocument("book-1", "opds:42", "Das Buch", "1", "opening"),
        run_id="run-7",
        analyzed_at=datetime(2026, 8, 21, 12, tzinfo=UTC),
    )

    assert calls == ["Goethe schrieb."]
    assert artifact.schema_version == "1.2.0"
    assert artifact.source_documents[0].id == "book-1"
    assert artifact.analysis.analyzer_name == "stanza"
    assert artifact.analysis.analyzed_at == "2026-08-21T12:00:00Z"
    assert [token.surface for token in artifact.sentences[0].tokens] == ["Goethe", "schrieb", "."]
    assert artifact.sentences[0].tokens[1].raw_lemma == "schreiben"
    assert artifact.sentences[0].tokens[1].pos == "VERB"
    assert artifact.sentences[0].tokens[1].morphology == {"Tense": "Past"}
    assert artifact.sentences[0].tokens[0].dependency == "root"
    assert artifact.sentences[0].tokens[0].head == 0
    assert artifact.sentences[0].tokens[1].location.start_offset == 7
    assert artifact.sentences[0].location.end_offset == 15
    assert artifact.sentences[0].location.chapter == "1"


def test_maps_dependency_heads_through_multiword_tokens() -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="L'uomo mangia dell'acqua.",
                tokens=[
                    SimpleNamespace(
                        words=[word("L'", "il", "DET", None, 0, 2, id=1, head=2, deprel="det")]
                    ),
                    SimpleNamespace(
                        words=[
                            word("uomo", "uomo", "NOUN", None, 2, 6, id=2, head=3, deprel="nsubj")
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "mangia",
                                "mangiare",
                                "VERB",
                                None,
                                7,
                                13,
                                id=3,
                                head=0,
                                deprel="root",
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word("dell'", "di", "ADP", None, 14, 19, id=4, head=6, deprel="case"),
                            word("dell'", "il", "DET", None, 14, 19, id=5, head=6, deprel="det"),
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word("acqua", "acqua", "NOUN", None, 19, 24, id=6, head=3, deprel="obj")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 24, 25, id=7, head=3, deprel="punct")]
                    ),
                ],
            )
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    tokens = producer.analyze("L'uomo mangia dell'acqua.", "it").sentences[0].tokens

    assert [token.dependency for token in tokens] == [
        "det",
        "nsubj",
        "root",
        "case",
        "det",
        "obj",
        "punct",
    ]
    assert [token.head for token in tokens] == [1, 2, 2, 5, 5, 2, 2]


def test_cleans_edge_punctuation_without_changing_offsets_or_internal_punctuation() -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="‹die Besten› O'Neill-like",
                tokens=[
                    SimpleNamespace(words=[word("‹die", "die", "DET", None, 0, 4)]),
                    SimpleNamespace(words=[word("Besten›", "gut", "ADJ", None, 5, 12)]),
                    SimpleNamespace(
                        words=[word("O'Neill-like", "O'Neill-like", "PROPN", None, 13, 25)]
                    ),
                ],
            )
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    artifact = producer.analyze("‹die Besten› O'Neill-like", "de")
    tokens = artifact.sentences[0].tokens

    assert [token.surface for token in tokens] == ["die", "Besten", "O'Neill-like"]
    assert [token.location.start_offset for token in tokens] == [0, 5, 13]
    assert [token.location.end_offset for token in tokens] == [4, 12, 25]


def test_cleans_all_unicode_punctuation_and_symbol_edges() -> None:
    surfaces = ["—Wort—", "$Haus€", "【Baum】", "„O'Neill-like“", "L'", "."]
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text=" ".join(surfaces),
                tokens=[
                    SimpleNamespace(
                        words=[word(surface, surface, "NOUN", None, i, i + len(surface))]
                    )
                    for i, surface in enumerate(surfaces)
                ],
            )
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    tokens = producer.analyze(" ".join(surfaces), "de").sentences[0].tokens

    assert [token.surface for token in tokens] == [
        "Wort",
        "Haus",
        "Baum",
        "O'Neill-like",
        "L'",
        ".",
    ]
    assert [token.canonical_lemma for token in tokens] == [
        "wort",
        "haus",
        "baum",
        "o'neill-like",
        "l'",
        ".",
    ]


def test_cleans_reported_lemma_boundaries_and_preserves_internal_punctuation() -> None:
    first_text = (
        "Die Versammlung der Phaiaken verfügt damit über eine gewissermaßen ‹passive Souveränität›."
    )
    second_text = "Beide Voraussetzungen wären beispielsweise in Al Mina gegeben, wo in dem entscheidenden Zeitraum griechische Händler und/oder Söldner angesiedelt waren."
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text=first_text,
                tokens=[
                    SimpleNamespace(
                        words=[word("Souveränität›", "Souveränität›", "NOUN", None, 76, 89)]
                    )
                ],
            ),
            SimpleNamespace(
                text=second_text,
                tokens=[
                    SimpleNamespace(words=[word("und/oder", "/oder", "CCONJ", None, 117, 125)]),
                ],
            ),
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    artifact = producer.analyze(first_text + " " + second_text, "de")
    first_token = artifact.sentences[0].tokens[0]
    second_tokens = artifact.sentences[1].tokens

    assert first_token.raw_lemma == "Souveränität›"
    assert first_token.surface == "Souveränität"
    assert first_token.canonical_lemma == "souveränität"
    assert (first_token.location.start_offset, first_token.location.end_offset) == (76, 89)
    assert second_tokens[0].raw_lemma == "/oder"
    assert second_tokens[0].surface == "und/oder"
    assert second_tokens[0].canonical_lemma == "oder"
    assert (second_tokens[0].location.start_offset, second_tokens[0].location.end_offset) == (
        117,
        125,
    )


def test_pipe_separated_lemma_uses_first_alternative_and_preserves_raw_lemma(caplog) -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Nausikaa geleitet ihn.",
                tokens=[
                    SimpleNamespace(
                        words=[word("geleitet", "geleiten|leiten", "VERB", None, 9, 17)]
                    )
                ],
            )
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    with caplog.at_level(logging.WARNING, logger="mouseion_nlp.producer"):
        token = producer.analyze("Nausikaa geleitet ihn.", "de").sentences[0].tokens[0]

    assert token.raw_lemma == "geleiten|leiten"
    assert token.canonical_lemma == "geleiten"
    assert "differing lemma alternatives" in caplog.text


def test_rejects_token_with_no_usable_pipe_lemma(caplog) -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Wort",
                tokens=[SimpleNamespace(words=[word("Wort", " | ", "NOUN", None, 0, 4)])],
            )
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    with caplog.at_level(logging.WARNING, logger="mouseion_nlp.producer"):
        sentence = producer.analyze("Wort", "de").sentences[0]

    assert list(sentence.tokens) == []
    assert "no usable lemma alternative" in caplog.text


def test_german_normalization_preserves_modern_sharp_s_and_maps_historical_forms() -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Straße, Maße, Masse, daß, Haß, Eßzimmer",
                tokens=[
                    SimpleNamespace(words=[word("Straße", "Straße", "NOUN", None, 0, 6)]),
                    SimpleNamespace(words=[word("Maße", "Maße", "NOUN", None, 8, 12)]),
                    SimpleNamespace(words=[word("Masse", "Masse", "NOUN", None, 14, 19)]),
                    SimpleNamespace(words=[word("daß", "daß", "SCONJ", None, 21, 24)]),
                    SimpleNamespace(words=[word("Haß", "Haß", "NOUN", None, 26, 29)]),
                    SimpleNamespace(words=[word("Eßzimmer", "Eßzimmer", "NOUN", None, 31, 39)]),
                ],
            )
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    artifact = producer.analyze("Straße, Maße, Masse, daß, Haß, Eßzimmer", "de-DE")

    assert [token.canonical_lemma for token in artifact.sentences[0].tokens] == [
        "straße",
        "maße",
        "masse",
        "dass",
        "hass",
        "esszimmer",
    ]
    assert artifact.normalization_profile.name == "german-standard-post-1996"
    assert artifact.normalization_profile.version == "17"


def test_german_separable_verbs_reattach_and_ignore_homographs() -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Er ist aufgestanden.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Er", "er", "PRON", None, 0, 2, id=1, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(words=[word("ist", "sein", "AUX", None, 3, 6, id=2, head=0)]),
                    SimpleNamespace(
                        words=[
                            word(
                                "aufgestanden",
                                "aufstehen",
                                "VERB",
                                None,
                                7,
                                19,
                                id=3,
                                head=2,
                                deprel="xcomp",
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 19, 20, id=4, head=2, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Ich stehe auf.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Ich", "ich", "PRON", None, 0, 3, id=1, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(
                        words=[word("stehe", "stehen", "VERB", None, 4, 9, id=2, head=0)]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "auf",
                                "auf",
                                "ADV",
                                None,
                                10,
                                13,
                                id=3,
                                head=2,
                                deprel="compound:prt",
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 13, 14, id=4, head=2, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Er stellt das wieder her.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Er", "er", "PRON", None, 0, 2, id=1, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(
                        words=[word("stellt", "stellen", "VERB", None, 3, 9, id=2, head=0)]
                    ),
                    SimpleNamespace(
                        words=[word("das", "das", "DET", None, 10, 13, id=3, head=2, deprel="det")]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "wieder",
                                "wieder",
                                "ADV",
                                None,
                                14,
                                20,
                                id=4,
                                head=2,
                                deprel="compound:prt",
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "her",
                                "her",
                                "ADV",
                                None,
                                21,
                                24,
                                id=5,
                                head=2,
                                deprel="compound:prt",
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 24, 25, id=6, head=2, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Die Tür ist auf.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Die", "die", "DET", None, 0, 3, id=1, head=2, deprel="det")]
                    ),
                    SimpleNamespace(
                        words=[word("Tür", "Tür", "NOUN", None, 4, 7, id=2, head=3, deprel="nsubj")]
                    ),
                    SimpleNamespace(words=[word("ist", "sein", "AUX", None, 8, 11, id=3, head=0)]),
                    SimpleNamespace(
                        words=[
                            word("auf", "auf", "ADV", None, 12, 15, id=4, head=3, deprel="xcomp")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 15, 16, id=5, head=3, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Er steht auf dem Berg.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Er", "er", "PRON", None, 0, 2, id=1, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(
                        words=[word("steht", "stehen", "VERB", None, 3, 8, id=2, head=0)]
                    ),
                    SimpleNamespace(
                        words=[word("auf", "auf", "ADP", None, 9, 12, id=3, head=5, deprel="case")]
                    ),
                    SimpleNamespace(
                        words=[word("dem", "der", "DET", None, 13, 16, id=4, head=5, deprel="det")]
                    ),
                    SimpleNamespace(
                        words=[
                            word("Berg", "Berg", "NOUN", None, 17, 21, id=5, head=2, deprel="obl")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 21, 22, id=6, head=2, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Es bleibt nach wie vor.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Es", "es", "PRON", None, 0, 2, id=1, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(
                        words=[word("bleibt", "bleiben", "VERB", None, 3, 9, id=2, head=0)]
                    ),
                    SimpleNamespace(
                        words=[
                            word("nach", "nach", "ADV", None, 10, 14, id=3, head=2, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word("wie", "wie", "ADV", None, 15, 18, id=4, head=2, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word("vor", "vor", "ADV", None, 19, 22, id=5, head=2, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 22, 23, id=6, head=2, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Er geht zack.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Er", "er", "PRON", None, 0, 2, id=1, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(
                        words=[word("geht", "gehen", "VERB", None, 3, 7, id=2, head=0)]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "zack",
                                "zack",
                                "ADV",
                                None,
                                8,
                                12,
                                id=3,
                                head=2,
                                deprel="compound:prt",
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 12, 13, id=4, head=2, deprel="punct")]
                    ),
                ],
            ),
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    artifact = producer.analyze("fixture", "de")

    attached, separated, multiple, predicative, prepositional, fixed, unknown = [
        sentence.tokens for sentence in artifact.sentences
    ]
    assert attached[2].raw_lemma == "aufstehen"
    assert attached[2].canonical_lemma == "aufstehen"
    assert separated[1].raw_lemma == "stehen"
    assert separated[1].canonical_lemma == "aufstehen"
    assert separated[2].canonical_lemma == "auf"
    assert multiple[1].canonical_lemma == "wiederherstellen"
    assert predicative[2].canonical_lemma == "sein"
    assert prepositional[1].canonical_lemma == "stehen"
    assert fixed[1].canonical_lemma == "bleiben"
    assert unknown[1].canonical_lemma == "gehen"
    assert artifact.normalization_profile.version == "17"


def test_german_particle_before_verb_across_conjunction_is_not_reattached() -> None:
    def tok(text: str, lemma: str, upos: str, start: int, id: int, head: int, deprel: str):  # noqa: PLR0913
        return SimpleNamespace(
            words=[
                word(
                    text,
                    lemma,
                    upos,
                    None,
                    start,
                    start + len(text),
                    id=id,
                    head=head,
                    deprel=deprel,
                )
            ]
        )

    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Er brach durch und rief.",
                tokens=[
                    tok("Er", "er", "PRON", 0, 1, 2, "nsubj"),
                    tok("brach", "brechen", "VERB", 3, 2, 0, "root"),
                    tok("durch", "durch", "ADV", 9, 3, 5, "compound:prt"),
                    tok("und", "und", "CCONJ", 15, 4, 5, "cc"),
                    tok("rief", "rufen", "VERB", 19, 5, 2, "conj"),
                    tok(".", ".", "PUNCT", 23, 6, 2, "punct"),
                ],
            )
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    tokens = producer.analyze("fixture", "de").sentences[0].tokens

    assert tokens[4].canonical_lemma == "rufen"


def test_german_recovers_separable_verb_when_particle_is_advmod() -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Großmutter sieht im Wohnzimmer fern ohne Bild und Ton.",
                tokens=[
                    SimpleNamespace(
                        words=[
                            word(
                                "Großmutter",
                                "Großmutter",
                                "NOUN",
                                None,
                                0,
                                10,
                                id=1,
                                head=2,
                                deprel="nsubj",
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "sieht",
                                "sehen",
                                "VERB",
                                "VerbForm=Fin",
                                11,
                                16,
                                id=2,
                                head=0,
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[word("im", "in", "ADP", None, 17, 19, id=3, head=4, deprel="case")]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "Wohnzimmer",
                                "Wohnzimmer",
                                "NOUN",
                                None,
                                20,
                                30,
                                id=4,
                                head=2,
                                deprel="obl",
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word("fern", "fern", "ADV", None, 31, 35, id=5, head=2, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word("ohne", "ohne", "ADP", None, 36, 40, id=6, head=7, deprel="case")
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word("Bild", "Bild", "NOUN", None, 41, 45, id=7, head=2, deprel="obl")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word("und", "und", "CCONJ", None, 46, 49, id=8, head=7, deprel="cc")]
                    ),
                    SimpleNamespace(
                        words=[
                            word("Ton", "Ton", "NOUN", None, 50, 53, id=9, head=7, deprel="conj")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 53, 54, id=10, head=2, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Das Dorf liegt fern der Stadt.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Das", "der", "DET", None, 0, 3, id=1, head=2, deprel="det")]
                    ),
                    SimpleNamespace(
                        words=[
                            word("Dorf", "Dorf", "NOUN", None, 4, 8, id=2, head=3, deprel="nsubj")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word("liegt", "liegen", "VERB", None, 9, 14, id=3, head=0)]
                    ),
                    SimpleNamespace(
                        words=[
                            word("fern", "fern", "ADV", None, 15, 19, id=4, head=3, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word("der", "der", "DET", None, 20, 23, id=5, head=6, deprel="det")]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "Stadt", "Stadt", "NOUN", None, 24, 29, id=6, head=4, deprel="nmod"
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 29, 30, id=7, head=3, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Fern sieht er gut.",
                tokens=[
                    SimpleNamespace(
                        words=[
                            word("Fern", "fern", "ADV", None, 0, 4, id=1, head=2, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word("sieht", "sehen", "VERB", None, 5, 10, id=2, head=0)]
                    ),
                    SimpleNamespace(
                        words=[word("er", "er", "PRON", None, 11, 13, id=3, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(
                        words=[
                            word("gut", "gut", "ADV", None, 14, 17, id=4, head=2, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 17, 18, id=5, head=2, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Er steht fest.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Er", "er", "PRON", None, 0, 2, id=1, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(
                        words=[word("steht", "stehen", "VERB", None, 3, 8, id=2, head=0)]
                    ),
                    SimpleNamespace(
                        words=[
                            word("fest", "fest", "ADV", None, 9, 13, id=3, head=2, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 13, 14, id=4, head=2, deprel="punct")]
                    ),
                ],
            ),
            SimpleNamespace(
                text="Sie geht weg.",
                tokens=[
                    SimpleNamespace(
                        words=[word("Sie", "sie", "PRON", None, 0, 3, id=1, head=2, deprel="nsubj")]
                    ),
                    SimpleNamespace(
                        words=[word("geht", "gehen", "VERB", None, 4, 8, id=2, head=0)]
                    ),
                    SimpleNamespace(
                        words=[
                            word("weg", "weg", "ADV", None, 9, 12, id=3, head=2, deprel="advmod")
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 12, 13, id=4, head=2, deprel="punct")]
                    ),
                ],
            ),
        ]
    )
    producer = Producer(pipeline_factory=lambda language: lambda text: result)

    artifact = producer.analyze("fixture", "de")

    recovered, adverbial, pre_verbal, homograph, other_homograph = [
        sentence.tokens for sentence in artifact.sentences
    ]
    assert recovered[1].raw_lemma == "sehen"
    assert recovered[1].canonical_lemma == "fernsehen"
    assert recovered[4].surface == "fern"
    assert recovered[4].canonical_lemma == "fern"
    assert recovered[4].dependency == "advmod"
    assert adverbial[2].canonical_lemma == "liegen"
    assert adverbial[3].canonical_lemma == "fern"
    assert pre_verbal[1].canonical_lemma == "sehen"
    assert homograph[1].canonical_lemma == "stehen"
    assert other_homograph[1].canonical_lemma == "gehen"
    assert artifact.normalization_profile.version == "17"


def _german_sentence(text: str, rows: list[tuple[str, str, str, int, str]]) -> Any:
    """Build a fake Stanza sentence from (surface, lemma, upos, head, deprel) rows."""
    tokens = []
    cursor = 0
    for ordinal, (surface, lemma, upos, head, deprel) in enumerate(rows, start=1):
        start = text.index(surface, cursor)
        cursor = start + len(surface)
        tokens.append(
            SimpleNamespace(
                words=[
                    word(
                        surface,
                        lemma,
                        upos,
                        None,
                        start,
                        cursor,
                        id=ordinal,
                        head=head,
                        deprel=deprel,
                    )
                ]
            )
        )
    return SimpleNamespace(text=text, tokens=tokens)


def test_german_umhin_reattaches_as_a_separable_particle() -> None:
    # Shaped after parses of the pinned Stanza German models (#2721): umhin is
    # tagged ADV with compound:prt, or ADV with advmod in a few variants.
    result = SimpleNamespace(
        sentences=[
            _german_sentence(
                "Die Kirche kam nicht umhin, zu verdammen.",
                [
                    ("Die", "der", "DET", 2, "det"),
                    ("Kirche", "Kirche", "NOUN", 3, "nsubj"),
                    ("kam", "kommen", "VERB", 0, "root"),
                    ("nicht", "nicht", "PART", 3, "advmod"),
                    ("umhin", "umhin", "ADV", 3, "compound:prt"),
                    (",", ",", "PUNCT", 8, "punct"),
                    ("zu", "zu", "PART", 8, "mark"),
                    ("verdammen", "verdammen", "VERB", 3, "xcomp"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Ich kann nicht umhin, ihm zu danken.",
                [
                    ("Ich", "ich", "PRON", 2, "nsubj"),
                    ("kann", "können", "VERB", 0, "root"),
                    ("nicht", "nicht", "PART", 2, "advmod"),
                    ("umhin", "umhin", "ADV", 2, "compound:prt"),
                    (",", ",", "PUNCT", 8, "punct"),
                    ("ihm", "er", "PRON", 8, "obl:arg"),
                    ("zu", "zu", "PART", 8, "mark"),
                    ("danken", "danken", "VERB", 2, "xcomp"),
                    (".", ".", "PUNCT", 2, "punct"),
                ],
            ),
            _german_sentence(
                "Er kommt umhin.",
                [
                    ("Er", "er", "PRON", 2, "nsubj"),
                    ("kommt", "kommen", "VERB", 0, "root"),
                    ("umhin", "umhin", "ADV", 2, "advmod"),
                    (".", ".", "PUNCT", 2, "punct"),
                ],
            ),
            _german_sentence(
                "Er kann umhin.",
                [
                    ("Er", "er", "PRON", 2, "nsubj"),
                    ("kann", "können", "VERB", 0, "root"),
                    ("umhin", "umhin", "ADV", 2, "advmod"),
                    (".", ".", "PUNCT", 2, "punct"),
                ],
            ),
            _german_sentence(
                "Er geht umhin.",
                [
                    ("Er", "er", "PRON", 2, "nsubj"),
                    ("geht", "gehen", "VERB", 0, "root"),
                    ("umhin", "umhin", "ADV", 2, "advmod"),
                    (".", ".", "PUNCT", 2, "punct"),
                ],
            ),
            _german_sentence(
                "Umhin kommt er.",
                [
                    ("Umhin", "umhin", "ADV", 2, "advmod"),
                    ("kommt", "kommen", "VERB", 0, "root"),
                    ("er", "er", "PRON", 2, "nsubj"),
                    (".", ".", "PUNCT", 2, "punct"),
                ],
            ),
        ]
    )
    producer = Producer(pipeline_factory=lambda _language: lambda _text: result)

    sentences = producer.analyze("fixture", "de").sentences

    assert sentences[0].tokens[2].raw_lemma == "kommen"
    assert sentences[0].tokens[2].canonical_lemma == "umhinkommen"
    assert sentences[1].tokens[1].raw_lemma == "können"
    assert sentences[1].tokens[1].canonical_lemma == "umhinkönnen"
    assert sentences[2].tokens[1].canonical_lemma == "umhinkommen"
    assert sentences[3].tokens[1].canonical_lemma == "umhinkönnen"
    # The particle keeps its own lemma and relation; the Go boundary reads them.
    assert sentences[0].tokens[4].canonical_lemma == "umhin"
    assert sentences[0].tokens[4].dependency == "compound:prt"
    # A verb outside the reviewed evidence table, and a pre-verbal umhin, keep the base lemma.
    assert sentences[4].tokens[1].canonical_lemma == "gehen"
    assert sentences[5].tokens[1].canonical_lemma == "kommen"


def test_german_moves_adjectival_nouns_the_determiner_rules_out() -> None:
    # A colliding noun keeps a token only while a reading of its surface as that
    # noun survives the determiner before it. These surfaces leave none, and
    # each is a weak or strong form of the Adjectival noun.
    result = SimpleNamespace(
        sentences=[
            _german_sentence(
                "Die Reichen sind müde.",
                [
                    ("Die", "der", "DET", 2, "det"),
                    ("Reichen", "Reich", "NOUN", 0, "root"),
                    ("sind", "sein", "AUX", 2, "cop"),
                    ("müde", "müde", "ADJ", 2, "xcomp"),
                    (".", ".", "PUNCT", 2, "punct"),
                ],
            ),
            _german_sentence(
                "Der Reichen gedenken wir.",
                [
                    ("Der", "der", "DET", 2, "det"),
                    ("Reichen", "Reich", "NOUN", 3, "obj"),
                    ("gedenken", "gedenken", "VERB", 0, "root"),
                    ("wir", "wir", "PRON", 3, "nsubj"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Die Armen leiden.",
                [
                    ("Die", "der", "DET", 2, "det"),
                    ("Armen", "Arm", "NOUN", 3, "nsubj"),
                    ("leiden", "leiden", "VERB", 0, "root"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Der Armen erbarmt sich niemand.",
                [
                    ("Der", "der", "DET", 2, "det"),
                    ("Armen", "Arm", "NOUN", 3, "obj"),
                    ("erbarmt", "erbarmen", "VERB", 0, "root"),
                    ("sich", "sich", "PRON", 3, "obj"),
                    ("niemand", "niemand", "PRON", 3, "nsubj"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Ein Armer bittet.",
                [
                    ("Ein", "ein", "DET", 2, "det"),
                    ("Armer", "Arm", "NOUN", 3, "nsubj"),
                    ("bittet", "bitten", "VERB", 0, "root"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
        ]
    )
    producer = Producer(pipeline_factory=lambda _language: lambda _text: result)

    sentences = producer.analyze("fixture", "de").sentences

    # Each move keeps the analyzer's raw lemma and only rewrites the canonical one.
    assert sentences[0].tokens[1].raw_lemma == "Reich"
    assert sentences[0].tokens[1].canonical_lemma == "reiche"
    assert sentences[1].tokens[1].raw_lemma == "Reich"
    assert sentences[1].tokens[1].canonical_lemma == "reiche"
    assert sentences[2].tokens[1].raw_lemma == "Arm"
    assert sentences[2].tokens[1].canonical_lemma == "arme"
    assert sentences[3].tokens[1].raw_lemma == "Arm"
    assert sentences[3].tokens[1].canonical_lemma == "arme"
    assert sentences[4].tokens[1].raw_lemma == "Arm"
    assert sentences[4].tokens[1].canonical_lemma == "arme"


def test_german_keeps_adjectival_nouns_a_noun_reading_can_still_explain() -> None:
    # The determiner leaves a reading as the colliding noun, or there is no
    # determiner to rule one out, so the analyzer's lemma stays.
    result = SimpleNamespace(
        sentences=[
            _german_sentence(
                "Den Armen hilft sie.",
                [
                    ("Den", "der", "DET", 2, "det"),
                    ("Armen", "Arm", "NOUN", 3, "iobj"),
                    ("hilft", "helfen", "VERB", 0, "root"),
                    ("sie", "sie", "PRON", 3, "nsubj"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Armen wird geholfen.",
                [
                    ("Armen", "Arm", "NOUN", 3, "iobj"),
                    ("wird", "werden", "AUX", 3, "aux:pass"),
                    ("geholfen", "helfen", "VERB", 0, "root"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Des Reiches gedenken wir.",
                [
                    ("Des", "der", "DET", 2, "det"),
                    ("Reiches", "Reich", "NOUN", 3, "obj"),
                    ("gedenken", "gedenken", "VERB", 0, "root"),
                    ("wir", "wir", "PRON", 3, "nsubj"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Dem Arm fehlt Kraft.",
                [
                    ("Dem", "der", "DET", 2, "det"),
                    ("Arm", "Arm", "NOUN", 3, "iobj"),
                    ("fehlt", "fehlen", "VERB", 0, "root"),
                    ("Kraft", "Kraft", "NOUN", 3, "nsubj"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Dieser Reichen gedenken wir.",
                [
                    ("Dieser", "dieser", "DET", 2, "det"),
                    ("Reichen", "Reich", "NOUN", 3, "obj"),
                    ("gedenken", "gedenken", "VERB", 0, "root"),
                    ("wir", "wir", "PRON", 3, "nsubj"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
        ]
    )
    producer = Producer(pipeline_factory=lambda _language: lambda _text: result)

    sentences = producer.analyze("fixture", "de").sentences

    assert sentences[0].tokens[1].canonical_lemma == "arm"
    assert sentences[1].tokens[0].canonical_lemma == "arm"
    assert sentences[2].tokens[1].canonical_lemma == "reich"
    assert sentences[3].tokens[1].canonical_lemma == "arm"
    # A determiner outside the reviewed table keeps every reading.
    assert sentences[4].tokens[1].canonical_lemma == "reich"


def test_german_leaves_adjectives_and_nouns_outside_the_table_untouched() -> None:
    result = SimpleNamespace(
        sentences=[
            _german_sentence(
                "Ein reicher Kaufmann kam.",
                [
                    ("Ein", "ein", "DET", 3, "det"),
                    ("reicher", "reich", "ADJ", 3, "amod"),
                    ("Kaufmann", "Kaufmann", "NOUN", 4, "nsubj"),
                    ("kam", "kommen", "VERB", 0, "root"),
                    (".", ".", "PUNCT", 4, "punct"),
                ],
            ),
            _german_sentence(
                "Der Tisch steht.",
                [
                    ("Der", "der", "DET", 2, "det"),
                    ("Tisch", "Tisch", "NOUN", 3, "nsubj"),
                    ("steht", "stehen", "VERB", 0, "root"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
            _german_sentence(
                "Die Armut wächst.",
                [
                    ("Die", "der", "DET", 2, "det"),
                    ("Armut", "Arm", "NOUN", 3, "nsubj"),
                    ("wächst", "wachsen", "VERB", 0, "root"),
                    (".", ".", "PUNCT", 3, "punct"),
                ],
            ),
        ]
    )
    producer = Producer(pipeline_factory=lambda _language: lambda _text: result)

    sentences = producer.analyze("fixture", "de").sentences

    adjective = sentences[0].tokens[1]
    assert adjective.pos == "ADJ"
    assert adjective.raw_lemma == "reich"
    assert adjective.canonical_lemma == "reich"
    assert sentences[1].tokens[1].canonical_lemma == "tisch"
    # A surface that is no Adjectival form never moves, even with a table lemma.
    assert sentences[2].tokens[1].canonical_lemma == "arm"


def test_german_keeps_a_lowercase_elliptical_adjective_off_the_recovery() -> None:
    # ``die armen [Dörfer]`` is an attributive adjective whose noun is elided,
    # not the capitalised Adjectival noun ``die Armen``. Stanza tags it NOUN, but
    # German capitalises a noun, so the lowercase surface stays on the lemma.
    result = SimpleNamespace(
        sentences=[
            _german_sentence(
                "Die armen brannten nieder.",
                [
                    ("Die", "der", "DET", 2, "det"),
                    ("armen", "Arm", "NOUN", 0, "root"),
                    ("brannten", "brennen", "VERB", 2, "conj"),
                    ("nieder", "nieder", "ADV", 2, "advmod"),
                    (".", ".", "PUNCT", 2, "punct"),
                ],
            )
        ]
    )
    producer = Producer(pipeline_factory=lambda _language: lambda _text: result)

    tokens = producer.analyze("fixture", "de").sentences[0].tokens

    assert tokens[1].surface == "armen"
    assert tokens[1].raw_lemma == "Arm"
    assert tokens[1].canonical_lemma == "arm"


def test_modern_greek_canonicalization_matches_identity_contract() -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="ΟΔΟΣ οδός οδοσ πού που κ. δίνει·.",
                tokens=[
                    SimpleNamespace(words=[word("ΟΔΟΣ", "ΟΔΟΣ", "NOUN", None, 0, 4)]),
                    SimpleNamespace(words=[word("οδός", "οδός", "NOUN", None, 5, 9)]),
                    SimpleNamespace(words=[word("οδοσ", "οδοσ", "NOUN", None, 10, 14)]),
                    SimpleNamespace(words=[word("πού", "που\u0301", "ADV", None, 15, 18)]),
                    SimpleNamespace(words=[word("που", "που", "SCONJ", None, 19, 22)]),
                    SimpleNamespace(words=[word("κ.", "κ.", "NOUN", None, 23, 25)]),
                    SimpleNamespace(words=[word("δίνει·", "δίνει·", "VERB", None, 26, 32)]),
                    SimpleNamespace(words=[word(".", ".", "PUNCT", None, 32, 33)]),
                ],
            )
        ]
    )

    artifact = Producer(pipeline_factory=lambda _language: lambda _text: result).analyze(
        result.sentences[0].text, "el"
    )

    tokens = artifact.sentences[0].tokens
    assert [token.raw_lemma for token in tokens] == [
        "ΟΔΟΣ",
        "οδός",
        "οδοσ",
        "που\u0301",
        "που",
        "κ.",
        "δίνει·",
        ".",
    ]
    # An abbreviation's trailing full stop and a glued ano teleia are edge
    # decoration, so the canonical lemma drops them while the raw lemma keeps
    # them. The glued verb's inflected lemma is then repaired to *δίνω*.
    assert [token.canonical_lemma for token in tokens] == [
        "οδοσ",
        "οδόσ",
        "οδοσ",
        "πού",
        "που",
        "κ",
        "δίνω",
        ".",
    ]
    assert artifact.normalization_profile.name == "modern-greek"
    assert artifact.normalization_profile.version == "16"


def _greek_parity_rows() -> list[dict]:
    """The shared fixture the Go Modern Greek profile reads in greek_parity_test.go."""
    text = (
        Path(__file__).parent.parent / "testdata" / "greek_normalization_parity.jsonl"
    ).read_text(encoding="utf-8")
    return [json.loads(line) for line in text.splitlines() if line.strip()]


def test_modern_greek_canonical_lemma_matches_the_shared_parity_fixture() -> None:
    """Accents and diaeresis stay significant; the canonical lemma cleans edges."""
    rows = _greek_parity_rows()
    assert rows, "the parity fixture must not be empty"
    for row in rows:
        assert (
            Producer._canonical_lemma("el", row["raw"], version=row.get("version"))
            == row["canonical"]
        ), row
    canonical = {row["raw"]: row["canonical"] for row in rows if "version" not in row}
    assert canonical["ΟΔΟΣ"] == canonical["οδοσ"], "final and medial sigma share one identity"
    assert canonical["πού"] != canonical["που"], "tonos is significant"
    assert canonical["προϊόν"] != canonical["προιον"], "diaeresis is significant"
    assert canonical["κ."] == "κ", "the abbreviation full stop is edge decoration"
    assert canonical["δίνει·"] == "δίνει", "a glued ano teleia is edge decoration"
    assert canonical["« S. »"] == "s", "decoration separated by whitespace is cleaned"
    assert canonical["ύδωρ"] == "ύδωρ", "a true diglossic pair with its own senses stays separate"


def test_modern_greek_parity_fixture_covers_the_doublet_table() -> None:
    """Every reviewed doublet row is pinned in the shared fixture (ADR 0188 §3)."""
    doublets = load_greek_doublets()
    assert doublets, "the Greek doublet table must not be empty"
    canonical = {
        row["raw"]: row["canonical"] for row in _greek_parity_rows() if "version" not in row
    }
    missing = {
        variant: main for variant, main in doublets.items() if canonical.get(variant) != main
    }
    assert not missing, f"doublets absent from the parity fixture: {missing}"


def test_greek_retags_analyzer_marked_abbreviations_as_x() -> None:
    """*Abbr=Yes* markers make a listed abbreviation X, whatever its case."""
    text = "π.χ. Ο.Η.Ε. κ.ά. νέα"
    tokens = [
        token("π.χ", word("π.χ", "π.χ.", "ADV", "Abbr=Yes", 0, 4, id=1)),
        token("Ο.Η.Ε", word("Ο.Η.Ε", "Ο.Η.Ε.", "PROPN", "Abbr=Yes", 5, 11, id=2)),
        token("κ.ά", word("κ.ά", "κ.άς", "NOUN", "Abbr=Yes", 12, 16, id=3)),
        token("νέα", word("νέα", "νέος", "ADJ", None, 17, 20, id=4)),
    ]

    sentence = _greek_stub_sentence(text, tokens)

    assert [token.pos for token in sentence.tokens] == ["X", "X", "X", "ADJ"]
    assert [token.raw_lemma for token in sentence.tokens] == [
        "π.χ.",
        "Ο.Η.Ε.",
        "κ.άς",
        "νέος",
    ], "the raw lemma and the source text stay untouched"


def test_greek_retags_an_abbreviation_whose_span_absorbs_its_full_stop() -> None:
    """The GDT tokenizer leaves the stop on the span or the raw lemma, not Abbr."""
    text = "π.χ. αι. νέα"
    tokens = [
        token("π.χ", word("π.χ", "π.χ", "ADV", None, 0, 4, id=1)),
        token("αι", word("αι", "αι.", "NOUN", None, 5, 8, id=2)),
        token("νέα", word("νέα", "νέος", "ADJ", None, 9, 12, id=3)),
    ]

    sentence = _greek_stub_sentence(text, tokens)

    assert [token.pos for token in sentence.tokens] == ["X", "X", "ADJ"]
    assert sentence.tokens[1].raw_lemma == "αι."


def test_greek_retags_a_listed_abbreviation_with_a_separate_full_stop() -> None:
    """*κτλ.* arrives with neither Abbr=Yes nor the stop on its span."""
    text = "φρούτα κτλ. νέα"
    tokens = [
        token("φρούτα", word("φρούτα", "φρούτο", "NOUN", None, 0, 6, id=1)),
        token("κτλ", word("κτλ", "κτλ", "ADV", None, 7, 10, id=2)),
        token(".", word(".", ".", "PUNCT", None, 10, 11, id=3)),
        token("νέα", word("νέα", "νέος", "ADJ", None, 12, 15, id=4)),
    ]

    sentence = _greek_stub_sentence(text, tokens)

    assert [token.pos for token in sentence.tokens] == ["NOUN", "X", "PUNCT", "ADJ"]


def test_greek_leaves_words_without_their_full_stop_unchanged() -> None:
    """A sentence-final word, an all-capital word and a stopless entry stay as-is."""
    text = "θα πω. δηλ νέα ΕΛΛΑΔΑ"
    tokens = [
        token("θα", word("θα", "θα", "AUX", None, 0, 2, id=1)),
        token("πω", word("πω", "λέγω", "VERB", None, 3, 6, id=2)),
        token("δηλ", word("δηλ", "δηλ", "NOUN", None, 7, 10, id=3)),
        token("νέα", word("νέα", "νέος", "ADJ", None, 11, 14, id=4)),
        token("ΕΛΛΑΔΑ", word("ΕΛΛΑΔΑ", "ΕΛΛΑΔΑ", "NOUN", "Abbr=Yes", 15, 21, id=5)),
    ]

    sentence = _greek_stub_sentence(text, tokens)

    assert [token.pos for token in sentence.tokens] == ["AUX", "VERB", "NOUN", "ADJ", "NOUN"]
    assert sentence.tokens[1].canonical_lemma == "λέω"
    assert sentence.tokens[4].pos == "NOUN", (
        "the all-capital Abbr=Yes marker is not an abbreviation"
    )


def test_modern_greek_maps_mwt_words_and_dependency_data() -> None:
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="στο σπίτι.",
                tokens=[
                    SimpleNamespace(
                        words=[
                            word("σε", "σε", "ADP", None, 0, 2, id=1, head=3, deprel="case"),
                            word(
                                "το",
                                "ο",
                                "DET",
                                "Case=Acc|Gender=Neut|Number=Sing",
                                0,
                                2,
                                id=2,
                                head=3,
                                deprel="det",
                            ),
                        ]
                    ),
                    SimpleNamespace(
                        words=[
                            word(
                                "σπίτι",
                                "σπίτι",
                                "NOUN",
                                "Case=Acc|Gender=Neut|Number=Sing",
                                3,
                                8,
                                id=3,
                                head=0,
                            )
                        ]
                    ),
                    SimpleNamespace(
                        words=[word(".", ".", "PUNCT", None, 8, 9, id=4, head=3, deprel="punct")]
                    ),
                ],
            )
        ]
    )

    artifact = Producer(pipeline_factory=lambda _language: lambda _text: result).analyze(
        "στο σπίτι.", "el"
    )
    tokens = artifact.sentences[0].tokens

    assert [token.surface for token in tokens] == ["σε", "το", "σπίτι", "."]
    assert [token.pos for token in tokens] == ["ADP", "DET", "NOUN", "PUNCT"]
    assert tokens[1].morphology == {"Case": "Acc", "Gender": "Neut", "Number": "Sing"}
    assert [token.dependency for token in tokens] == ["case", "det", "root", "punct"]
    assert [token.head for token in tokens] == [2, 2, 2, 2]


@pytest.mark.parametrize("ano_teleia", ["\u0387", "\u00b7"])
def test_greek_ano_teleia_splitter_splits_a_trailing_ano_teleia(ano_teleia: str) -> None:
    sentences = [["Η", "Μαρία", "δίνει" + ano_teleia], ["Το", "σπίτι", "."]]

    assert split_greek_ano_teleia_sentences(sentences) == [
        ["Η", "Μαρία", "δίνει", ano_teleia],
        ["Το", "σπίτι", "."],
    ]


def test_greek_ano_teleia_splitter_leaves_a_word_internal_middle_dot_alone() -> None:
    sentences = [["α·β", "και", "γ"]]

    assert split_greek_ano_teleia_sentences(sentences) == sentences


def test_greek_ano_teleia_splitter_leaves_a_separate_ano_teleia_alone() -> None:
    sentences = [["κουρασμένος", "\u0387", "έγινε"]]

    assert split_greek_ano_teleia_sentences(sentences) == sentences


def test_greek_ano_teleia_splitter_leaves_abbreviations_alone() -> None:
    # #3938 owns π.χ., κ. and their like: a full stop is not an ano teleia.
    sentences = [["π.χ.", "κ.", "λόγος"]]

    assert split_greek_ano_teleia_sentences(sentences) == sentences


def test_greek_ano_teleia_splitter_preserves_multiword_tokens() -> None:
    sentences = [[("στο", True), "σπίτι·"]]

    split = split_greek_ano_teleia_sentences(sentences)

    assert split == [[("στο", True), "σπίτι", "·"]]
    assert split[0][0] == ("στο", True)


@pytest.mark.parametrize("ano_teleia", ["\u0387", "\u00b7"])
def test_greek_ano_teleia_merge_joins_a_lowercase_continuation(ano_teleia: str) -> None:
    sentences = [
        ["Η", "θάλασσα", "ήταν", "άγρια", ano_teleia],
        ["κανείς", "δεν", "κολύμπησε", "."],
    ]

    assert merge_greek_ano_teleia_sentences(sentences) == [
        ["Η", "θάλασσα", "ήταν", "άγρια", ano_teleia, "κανείς", "δεν", "κολύμπησε", "."]
    ]


def test_greek_ano_teleia_merge_leaves_a_capital_after_it() -> None:
    sentences = [["Η", "θάλασσα", "ήταν", "άγρια", "·"], ["Κανείς", "δεν", "κολύμπησε", "."]]

    assert merge_greek_ano_teleia_sentences(sentences) == sentences


def test_greek_merge_guards_an_empty_sentence() -> None:
    # Every merge predicate refuses a missing sentence before reading its token.
    assert not producer_module._greek_quoted_speech_continues([], [])
    assert not producer_module._greek_ano_teleia_continues([], [])


def test_greek_trailing_abbreviation_needs_a_token_and_a_period_with_a_body() -> None:
    assert producer_module._greek_trailing_abbreviation([]) is None
    assert producer_module._greek_trailing_abbreviation(["."]) is None
    assert producer_module._greek_trailing_abbreviation(["κ.ά", "."]) == "κ.ά", (
        "a listed abbreviation's full stop may arrive as the next token"
    )


@pytest.mark.parametrize("mark", [";", "\u037e", "!", "?"])
def test_greek_dialogue_merge_joins_a_lowercase_attribution(mark: str) -> None:
    sentences = [
        ["—", "Θα", "έρθεις", "μαζί", "μας", mark],
        ["ρώτησε", "η", "Ελένη", "."],
    ]

    assert merge_greek_dialogue_sentences(sentences) == [
        ["—", "Θα", "έρθεις", "μαζί", "μας", mark, "ρώτησε", "η", "Ελένη", "."]
    ]


def test_greek_dialogue_merge_leaves_a_capital_after_a_question() -> None:
    sentences = [["—", "Θα", "έρθεις", "μαζί", "μας", ";"], ["Ναι", ",", "είπε", "."]]

    assert merge_greek_dialogue_sentences(sentences) == sentences


def test_greek_dialogue_merge_attaches_an_orphan_closing_guillemet() -> None:
    sentences = [
        [
            "Μετά",
            "μου",
            "είπε",
            ":",
            "«",
            "Μην",
            "ανησυχείς",
            ",",
            "θα",
            "τα",
            "πούμε",
            "αύριο",
            ".",
        ],
        ["»"],
    ]

    assert merge_greek_dialogue_sentences(sentences) == [
        [
            "Μετά",
            "μου",
            "είπε",
            ":",
            "«",
            "Μην",
            "ανησυχείς",
            ",",
            "θα",
            "τα",
            "πούμε",
            "αύριο",
            ".",
            "»",
        ]
    ]


def test_greek_quoted_speech_merge_joins_a_colon_introduction() -> None:
    sentences = [
        ["Μετά", "μου", "είπε", ":"],
        ["«", "Μην", "ανησυχείς", ",", "θα", "τα", "πούμε", "αύριο", ".", "»"],
    ]

    assert merge_greek_quoted_speech_sentences(sentences) == [
        [
            "Μετά",
            "μου",
            "είπε",
            ":",
            "«",
            "Μην",
            "ανησυχείς",
            ",",
            "θα",
            "τα",
            "πούμε",
            "αύριο",
            ".",
            "»",
        ]
    ]


@pytest.mark.parametrize("abbreviation", ["κ.ά.", ("κ.ά", ".")])
def test_greek_abbreviation_merge_joins_a_lowercase_continuation(
    abbreviation: str | tuple[str, ...],
) -> None:
    trailing = list(abbreviation) if isinstance(abbreviation, tuple) else [abbreviation]
    sentences = [
        ["Ο", "Ο.Η.Ε", ",", "η", "Ε.Ε", *trailing],
        ["ανακοίνωσαν", "νέα", "μέτρα", "…"],
    ]

    assert merge_greek_abbreviation_sentences(sentences) == [
        ["Ο", "Ο.Η.Ε", ",", "η", "Ε.Ε", *trailing, "ανακοίνωσαν", "νέα", "μέτρα", "…"]
    ]


def test_greek_abbreviation_merge_leaves_a_capital_after_it() -> None:
    sentences = [["Ο", "Ο.Η.Ε", ",", "η", "Ε.Ε", "κ.ά", "."], ["Κανείς", "δεν", "ξέρει", "."]]

    assert merge_greek_abbreviation_sentences(sentences) == sentences


def test_greek_sentence_merge_leaves_plain_prose_alone() -> None:
    sentences = [["Το", "βιβλίο", "είναι", "εδώ", "."], ["Το", "διαβάζω", "."]]

    assert merge_greek_sentences(sentences) == sentences


def test_greek_postprocessor_runs_every_sentence_repair() -> None:
    sentences = [
        ["Η", "θάλασσα", "ήταν", "άγρια", "·"],
        ["κανείς", "δεν", "κολύμπησε", "."],
        ["—", "Θα", "έρθεις", "μαζί", "μας", ";"],
        ["ρώτησε", "η", "Ελένη", "."],
        [
            "Μετά",
            "μου",
            "είπε",
            ":",
            "«",
            "Μην",
            "ανησυχείς",
            ",",
            "θα",
            "τα",
            "πούμε",
            "αύριο",
            ".",
        ],
        ["»"],
        ["Ο", "Ο.Η.Ε", ",", "η", "Ε.Ε", "κ.ά", "."],
        ["ανακοίνωσαν", "νέα", "μέτρα", "…"],
    ]

    assert merge_greek_sentences(sentences) == [
        ["Η", "θάλασσα", "ήταν", "άγρια", "·", "κανείς", "δεν", "κολύμπησε", "."],
        ["—", "Θα", "έρθεις", "μαζί", "μας", ";", "ρώτησε", "η", "Ελένη", "."],
        [
            "Μετά",
            "μου",
            "είπε",
            ":",
            "«",
            "Μην",
            "ανησυχείς",
            ",",
            "θα",
            "τα",
            "πούμε",
            "αύριο",
            ".",
            "»",
        ],
        ["Ο", "Ο.Η.Ε", ",", "η", "Ε.Ε", "κ.ά", ".", "ανακοίνωσαν", "νέα", "μέτρα", "…"],
    ]


def _greek_postprocessed_result(text: str, tokenizer_sentences: list[list[str]]):
    """Build a tagged Stanza result from the Greek post-processor's output."""
    processed = merge_greek_sentences([list(tokens) for tokens in tokenizer_sentences])
    search = 0
    sentences = []
    for sentence_tokens in processed:
        tokens = []
        for ordinal, surface in enumerate(sentence_tokens, start=1):
            start = text.index(surface, search)
            end = start + len(surface)
            search = end
            if surface in GREEK_ANO_TELEIA:
                upos, dependency = "SCONJ", "mark"
            elif surface.isalpha():
                upos, dependency = "VERB", "root"
            else:
                upos, dependency = "PUNCT", "punct"
            tokens.append(
                token(
                    surface,
                    word(surface, surface, upos, None, start, end, id=ordinal, deprel=dependency),
                )
            )
        sentences.append(SimpleNamespace(text=text, tokens=tokens, ents=[]))
    return SimpleNamespace(sentences=sentences)


@pytest.mark.parametrize("ano_teleia", ["\u0387", "\u00b7"])
def test_modern_greek_retags_the_ano_teleia_the_split_produced(ano_teleia: str) -> None:
    text = f"Η Μαρία δίνει{ano_teleia}."
    tokenizer_sentences = [["Η", "Μαρία", f"δίνει{ano_teleia}", "."]]

    producer = Producer(
        pipeline_factory=lambda _language: (
            lambda _text: _greek_postprocessed_result(text, tokenizer_sentences)
        )
    )
    artifact = producer.analyze(text, "el")

    assert producer.greek_split_starts() == frozenset({text.index(ano_teleia)})
    tokens = artifact.sentences[0].tokens
    assert [token.surface for token in tokens] == ["Η", "Μαρία", "δίνει", ano_teleia, "."]
    assert tokens[3].pos == "PUNCT"
    assert tokens[3].raw_lemma == ano_teleia
    assert tokens[3].canonical_lemma == "·"


@pytest.mark.parametrize("ano_teleia", ["\u0387", "\u00b7"])
def test_modern_greek_leaves_a_separately_tokenised_ano_teleia_alone(
    ano_teleia: str,
) -> None:
    text = f"Η Μαρία δίνει {ano_teleia}."
    tokenizer_sentences = [["Η", "Μαρία", "δίνει", ano_teleia, "."]]

    producer = Producer(
        pipeline_factory=lambda _language: (
            lambda _text: _greek_postprocessed_result(text, tokenizer_sentences)
        )
    )
    artifact = producer.analyze(text, "el")

    assert producer.greek_split_starts() == frozenset(), "the tokenizer already emitted it"
    tokens = artifact.sentences[0].tokens
    assert tokens[3].surface == ano_teleia
    assert tokens[3].pos == "SCONJ", "the tagger's analysis of an already-separate mark stays"


def test_normalized_corpus_round_trip() -> None:
    artifact = normalized_corpus_pb2.NormalizedCorpus(
        schema_version="1.1.0",
        language="de",
        sentences=[normalized_corpus_pb2.Sentence(text="Das Haus steht.")],
    )
    assert (
        normalized_corpus_pb2.NormalizedCorpus.FromString(
            artifact.SerializeToString(deterministic=True)
        )
        == artifact
    )


def test_warmup_loads_the_pipeline_for_a_language() -> None:
    loaded: list[str] = []

    def factory(language: str):
        loaded.append(language)

        def pipeline(text: str):
            return text

        return pipeline

    producer = Producer(pipeline_factory=factory)
    assert loaded == []
    producer.warmup("de")
    assert loaded == ["de"]
    # the default factory is lru-cached; an injected one is not, but warmup
    # still loads the pipeline for the given language
    producer.warmup("de")
    assert loaded == ["de", "de"]


def test_italian_warmup_and_analyze_use_the_injected_pipeline() -> None:
    loaded: list[str] = []
    analyzed: list[str] = []
    result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="La casa.",
                tokens=[
                    SimpleNamespace(words=[word("La", "il", "DET", None, 0, 2)]),
                    SimpleNamespace(words=[word("casa", "casa", "NOUN", None, 3, 7)]),
                    SimpleNamespace(words=[word(".", ".", "PUNCT", None, 7, 8)]),
                ],
            )
        ]
    )

    def factory(language: str):
        assert language == "it"
        loaded.append(language)

        def pipeline(text: str):
            analyzed.append(text)
            return result

        return pipeline

    producer = Producer(pipeline_factory=factory)
    producer.warmup("it")
    artifact = producer.analyze("La casa.", "it")

    assert loaded == ["it", "it"]
    assert analyzed == ["La casa."]
    assert artifact.language == "it"
    assert [token.raw_lemma for token in artifact.sentences[0].tokens] == ["il", "casa", "."]


def test_pipeline_and_capability_model_version_use_language_configuration() -> None:
    config = LanguageModelConfig(
        language="el",
        processors="tokenize,mwt,pos,lemma,depparse",
        package={
            "tokenize": "gdt",
            "mwt": "gdt",
            "pos": "gdt_nocharlm",
            "lemma": "gdt_nocharlm",
            "depparse": "gdt_greek-bert",
        },
        pretrain_dependencies={"lemma": "conll17"},
        model_version="stanza-1.15.0-gdt-accurate",
    )

    with (
        patch("mouseion_nlp.producer.model_config_for_language", return_value=config),
        patch("mouseion_nlp.producer.stanza.Pipeline") as pipeline,
    ):
        pipeline.return_value.processors = {}
        from mouseion_nlp import producer as producer_module

        producer_module._stanza_pipeline.cache_clear()
        try:
            Producer().warmup("el")
            assert Producer().model_version("el") == config.model_version
        finally:
            producer_module._stanza_pipeline.cache_clear()

    pipeline.assert_called_once_with(
        lang="el",
        model_dir=stanza.resources.common.DEFAULT_MODEL_DIR,
        processors=config.processors,
        package=config.package,
        tokenize_postprocessor=merge_greek_sentences,
        lemma_pretrain_path=str(
            Path(stanza.resources.common.DEFAULT_MODEL_DIR) / "el" / "pretrain" / "conll17.pt"
        ),
        download_method=DownloadMethod.NONE,
        verbose=False,
    )


def test_default_languages_build_the_pipeline_without_pretrain_paths() -> None:
    with patch("mouseion_nlp.producer.stanza.Pipeline") as pipeline:
        pipeline.return_value.processors = {}
        from mouseion_nlp import producer as producer_module

        producer_module._stanza_pipeline.cache_clear()
        try:
            Producer().warmup("de")
            Producer().warmup("it")
        finally:
            producer_module._stanza_pipeline.cache_clear()

    (german, italian) = pipeline.call_args_list
    assert german.kwargs == {
        "lang": "de",
        "model_dir": stanza.resources.common.DEFAULT_MODEL_DIR,
        "processors": "tokenize,mwt,pos,lemma,depparse,ner",
        "package": {"ner": "germeval2014"},
        "tokenize_postprocessor": merge_german_ordinal_sentences,
        "download_method": DownloadMethod.NONE,
        "verbose": False,
    }
    assert italian.kwargs == {
        "lang": "it",
        "model_dir": stanza.resources.common.DEFAULT_MODEL_DIR,
        "processors": "tokenize,mwt,pos,lemma,depparse,ner",
        "package": {"ner": "fbk"},
        "tokenize_postprocessor": merge_italian_sentences,
        "download_method": DownloadMethod.NONE,
        "verbose": False,
    }


def test_default_languages_keep_stanza_library_model_version() -> None:
    producer = Producer(pipeline_factory=lambda _language: lambda _text: None)

    assert producer.model_version("de") == stanza.__version__
    assert producer.model_version("it") == stanza.__version__


def test_greek_model_version_identifies_the_accurate_package() -> None:
    producer = Producer(pipeline_factory=lambda _language: lambda _text: None)

    assert producer.model_version("el") == "stanza-1.15.0-gdt-accurate"


def _load_regression_fixture(name: str) -> dict:
    """Load a committed regression corpus, stamped with the installed Stanza version.

    The fixtures omit ``analyzer_version`` so that a Stanza patch release does
    not invalidate them; the producer always reports ``stanza.__version__``.
    """
    expected = json.loads((Path(__file__).parent / "testdata" / name).read_text())
    expected["analysis"]["analyzer_version"] = stanza.__version__
    return expected


def test_italian_linguistic_regression_fixture() -> None:
    """Lock the normalized contract to representative Italian Stanza output."""
    text = "L'uomo e le ragazze bevono dell'acqua. Maria portera`? No, porterà pane e dammelo!"
    sentences = [
        SimpleNamespace(
            text="L'uomo e le ragazze bevono dell'acqua.",
            tokens=[
                SimpleNamespace(
                    words=[
                        word(
                            "L'",
                            "il",
                            "DET",
                            "Definite=Def|Gender=Masc|Number=Sing|PronType=Art",
                            0,
                            2,
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word("uomo", "uomo", "NOUN", "Gender=Masc|Number=Sing", 2, 6)]
                ),
                SimpleNamespace(words=[word("e", "e", "CCONJ", None, 7, 8)]),
                SimpleNamespace(
                    words=[
                        word(
                            "le",
                            "il",
                            "DET",
                            "Definite=Def|Gender=Fem|Number=Plur|PronType=Art",
                            9,
                            11,
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word("ragazze", "ragazza", "NOUN", "Gender=Fem|Number=Plur", 12, 19)]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "bevono",
                            "bere",
                            "VERB",
                            "Mood=Ind|Number=Plur|Person=3|Tense=Pres|VerbForm=Fin",
                            20,
                            26,
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("dell'", "di", "ADP", None, 27, 32),
                        word(
                            "dell'",
                            "il",
                            "DET",
                            "Definite=Def|Gender=Fem|Number=Sing|PronType=Art",
                            27,
                            32,
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[word("acqua", "acqua", "NOUN", "Gender=Fem|Number=Sing", 32, 37)]
                ),
                SimpleNamespace(words=[word(".", ".", "PUNCT", None, 37, 38)]),
            ],
        ),
        SimpleNamespace(
            text="Maria portera`? No, porterà pane e dammelo!",
            tokens=[
                SimpleNamespace(
                    words=[word("Maria", "Maria", "PROPN", "Gender=Fem|Number=Sing", 39, 44)]
                ),
                SimpleNamespace(words=[word("portera`", "portera`", "X", None, 45, 53)]),
                SimpleNamespace(words=[word("?", "?", "PUNCT", None, 53, 54)]),
                SimpleNamespace(words=[word("No", "no", "ADV", None, 55, 57)]),
                SimpleNamespace(words=[word(",", ",", "PUNCT", None, 57, 58)]),
                SimpleNamespace(
                    words=[
                        word(
                            "porterà",
                            "portare",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Fut|VerbForm=Fin",
                            59,
                            66,
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word("pane", "pane", "NOUN", "Gender=Masc|Number=Sing", 67, 71)]
                ),
                SimpleNamespace(words=[word("e", "e", "CCONJ", None, 72, 73)]),
                SimpleNamespace(
                    words=[
                        word(
                            "damme",
                            "dare",
                            "VERB",
                            "Mood=Imp|Number=Sing|Person=2|VerbForm=Fin",
                            74,
                            79,
                        ),
                        word(
                            "lo",
                            "lo",
                            "PRON",
                            "Clitic=Yes|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            79,
                            81,
                        ),
                    ]
                ),
                SimpleNamespace(words=[word("!", "!", "PUNCT", None, 81, 82)]),
            ],
        ),
    ]
    result = SimpleNamespace(sentences=sentences)
    producer = Producer(pipeline_factory=lambda language: lambda value: result)

    artifact = producer.analyze(
        text,
        "it",
        SourceDocument("italian-book", "fixture:italian", "Italian fixture"),
        run_id="italian-regression",
        analyzed_at=datetime(2026, 8, 25, tzinfo=UTC),
    )

    expected = _load_regression_fixture("italian_stanza_expected.json")
    assert MessageToDict(artifact, preserving_proto_field_name=True) == expected


def test_italian_forces_the_split_of_a_whole_articulated_preposition() -> None:
    """A table contraction the analyzer leaves whole becomes ADP + DET."""
    text = "Tagliava il pane col coltello, coi gesti."
    tokens = [
        token("Tagliava", word("Tagliava", "tagliare", "VERB", None, 0, 8, id=1, head=0)),
        token("il", word("il", "il", "DET", None, 9, 11, id=2, head=4, deprel="det")),
        token("pane", word("pane", "pane", "NOUN", None, 12, 16, id=3, head=1, deprel="obj")),
        token(
            "col",
            word(
                "col",
                "col",
                "ADJ",
                "Gender=Masc|Number=Sing",
                17,
                20,
                id=4,
                head=5,
                deprel="amod",
            ),
        ),
        token(
            "coltello",
            word("coltello", "coltello", "NOUN", None, 21, 29, id=5, head=3, deprel="nmod"),
        ),
        token(",", word(",", ",", "PUNCT", None, 29, 30, id=6, head=1, deprel="punct")),
        token("coi", word("coi", "coi", "DET", None, 31, 34, id=7, head=8, deprel="det")),
        token("gesti", word("gesti", "gesto", "NOUN", None, 35, 40, id=8, head=3, deprel="conj")),
        token(".", word(".", ".", "PUNCT", None, 40, 41, id=9, head=1, deprel="punct")),
    ]
    producer = Producer(
        pipeline_factory=lambda _language: (
            lambda _value: SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=tokens)])
        )
    )

    sentence = producer.analyze(text, "it").sentences[0]

    assert [token.surface for token in sentence.tokens] == [
        "Tagliava",
        "il",
        "pane",
        "col",
        "il",
        "coltello",
        ",",
        "coi",
        "i",
        "gesti",
        ".",
    ]
    for preposition, article in ((3, 4), (7, 8)):
        assert sentence.tokens[preposition].pos == "ADP"
        assert sentence.tokens[preposition].canonical_lemma == "con"
        assert sentence.tokens[article].pos == "DET"
        assert sentence.tokens[article].canonical_lemma == "il"
        assert (
            sentence.tokens[preposition].location.start_offset,
            sentence.tokens[preposition].location.end_offset,
        ) == (
            sentence.tokens[article].location.start_offset,
            sentence.tokens[article].location.end_offset,
        )
    assert [
        (mwt.written_form, mwt.first_word_ordinal, mwt.last_word_ordinal)
        for mwt in sentence.multiword_tokens
    ] == [("col", 3, 4), ("coi", 7, 8)]


def test_italian_forces_capitalised_and_quote_adjacent_contraction_splits() -> None:
    """Case folding and edge decoration do not hide a contraction."""
    text = "“Alle porte, Agli amici."
    tokens = [
        token("“Alle", word("“Alle", "allo", "DET", None, 0, 5, id=1, head=2, deprel="det")),
        token("porte", word("porte", "porta", "NOUN", None, 6, 11, id=2, head=0)),
        token(",", word(",", ",", "PUNCT", None, 11, 12, id=3, head=2, deprel="punct")),
        token("Agli", word("Agli", "Agli", "PROPN", None, 13, 17, id=4, head=5, deprel="nsubj")),
        token(
            "amici", word("amici", "amico", "NOUN", None, 18, 23, id=5, head=4, deprel="flat:name")
        ),
        token(".", word(".", ".", "PUNCT", None, 23, 24, id=6, head=2, deprel="punct")),
    ]
    producer = Producer(
        pipeline_factory=lambda _language: (
            lambda _value: SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=tokens)])
        )
    )

    sentence = producer.analyze(text, "it").sentences[0]

    assert [token.surface for token in sentence.tokens[:2]] == ["Alle", "le"]
    assert [token.surface for token in sentence.tokens[4:6]] == ["Agli", "gli"]
    assert [token.pos for token in sentence.tokens[:2]] == ["ADP", "DET"]
    assert [token.pos for token in sentence.tokens[4:6]] == ["ADP", "DET"]
    assert [
        (mwt.written_form, mwt.first_word_ordinal, mwt.last_word_ordinal)
        for mwt in sentence.multiword_tokens
    ] == [("“Alle", 0, 1), ("Agli", 4, 5)]


def test_italian_rejects_the_spurious_bel_and_nulla_splits() -> None:
    """*bel* stays the adjective *bello* and *nulla* stays one pronoun."""
    text = "Un bel giorno non disse nulla."
    tokens = [
        token("Un", word("Un", "uno", "DET", None, 0, 2, id=1, head=2, deprel="det")),
        token(
            "bel",
            word("ben", "bene", "ADV", None, 3, 6, id=2, head=4, deprel="advmod"),
            word(
                "il",
                "il",
                "DET",
                "Definite=Def|Gender=Masc|Number=Sing|PronType=Art",
                3,
                6,
                id=3,
                head=4,
                deprel="det",
            ),
        ),
        token("giorno", word("giorno", "giorno", "NOUN", None, 7, 13, id=4, head=0)),
        token("non", word("non", "non", "ADV", None, 14, 17, id=5, head=6, deprel="advmod")),
        token("disse", word("disse", "dire", "VERB", None, 18, 23, id=6, head=4, deprel="ccomp")),
        token(
            "nulla",
            word("nu", "nu", "ADV", None, 24, 29, id=7, head=6, deprel="advmod"),
            word("la", "la", "PRON", None, 24, 29, id=8, head=6, deprel="obj"),
        ),
        token(".", word(".", ".", "PUNCT", None, 29, 30, id=9, head=4, deprel="punct")),
    ]
    producer = Producer(
        pipeline_factory=lambda _language: (
            lambda _value: SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=tokens)])
        )
    )

    sentence = producer.analyze(text, "it").sentences[0]

    assert [token.surface for token in sentence.tokens] == [
        "Un",
        "bel",
        "giorno",
        "non",
        "disse",
        "nulla",
        ".",
    ]
    bel = sentence.tokens[1]
    assert (bel.raw_lemma, bel.canonical_lemma, bel.pos) == ("bene", "bello", "ADJ")
    assert bel.morphology == {"Gender": "Masc", "Number": "Sing"}
    assert bel.dependency == "amod"
    nulla = sentence.tokens[5]
    assert (nulla.raw_lemma, nulla.canonical_lemma, nulla.pos) == ("nu", "nulla", "PRON")
    assert nulla.morphology == {"Gender": "Masc", "Number": "Sing", "PronType": "Ind"}
    assert nulla.dependency == "obj", "the merged pronoun keeps the analyzer's relation"
    assert sentence.multiword_tokens == []


def test_italian_keeps_an_analyzer_contraction_and_clitic_split() -> None:
    """A split the analyzer already makes stays split until #3883 narrows it."""
    text = "Parlo dell'acqua e voglio mangiarlo."
    tokens = [
        token("Parlo", word("Parlo", "parlare", "VERB", None, 0, 5, id=1, head=0)),
        token(
            "dell'",
            word("di", "di", "ADP", None, 6, 11, id=2, head=4, deprel="case"),
            word("l'", "il", "DET", None, 6, 11, id=3, head=4, deprel="det"),
        ),
        token("acqua", word("acqua", "acqua", "NOUN", None, 11, 16, id=4, head=1, deprel="obj")),
        token("e", word("e", "e", "CCONJ", None, 17, 18, id=5, head=6, deprel="cc")),
        token(
            "voglio", word("voglio", "volere", "VERB", None, 19, 25, id=6, head=1, deprel="conj")
        ),
        token(
            "mangiarlo",
            word("mangiar", "mangiare", "VERB", None, 26, 35, id=7, head=6, deprel="xcomp"),
            word("lo", "lo", "PRON", None, 26, 35, id=8, head=6, deprel="obj"),
        ),
        token(".", word(".", ".", "PUNCT", None, 35, 36, id=9, head=1, deprel="punct")),
    ]
    producer = Producer(
        pipeline_factory=lambda _language: (
            lambda _value: SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=tokens)])
        )
    )

    sentence = producer.analyze(text, "it").sentences[0]

    assert [token.surface for token in sentence.tokens] == [
        "Parlo",
        "di",
        "l'",
        "acqua",
        "e",
        "voglio",
        "mangiar",
        "lo",
        ".",
    ]
    assert [mwt.written_form for mwt in sentence.multiword_tokens] == ["dell'", "mangiarlo"]


def test_italian_does_not_split_a_contraction_that_is_a_content_word() -> None:
    """*collo* (neck) is a noun, not the archaic *con* + *lo*."""
    text = "Il collo."
    tokens = [
        token("Il", word("Il", "il", "DET", None, 0, 2, id=1, head=2, deprel="det")),
        token("collo", word("collo", "collo", "NOUN", None, 3, 8, id=2, head=0)),
        token(".", word(".", ".", "PUNCT", None, 8, 9, id=3, head=2, deprel="punct")),
    ]
    producer = Producer(
        pipeline_factory=lambda _language: (
            lambda _value: SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=tokens)])
        )
    )

    sentence = producer.analyze(text, "it").sentences[0]

    assert [token.surface for token in sentence.tokens] == ["Il", "collo", "."]
    assert sentence.tokens[1].pos == "NOUN"
    assert sentence.multiword_tokens == []


def test_italian_forced_contraction_split_never_becomes_a_verb() -> None:
    """*dalla*, *dalle* and *dallo* stay preposition + article, never *dare*."""
    text = "Dalla finestra, dalle scale, dallo zio."
    tokens = [
        token("Dalla", word("Dalla", "dalla", "ADP", None, 0, 5, id=1, head=2, deprel="case")),
        token("finestra", word("finestra", "finestra", "NOUN", None, 6, 14, id=2, head=0)),
        token(",", word(",", ",", "PUNCT", None, 14, 15, id=3, head=2, deprel="punct")),
        token("dalle", word("dalle", "dalle", "ADP", None, 16, 21, id=4, head=5, deprel="case")),
        token("scale", word("scale", "scala", "NOUN", None, 22, 27, id=5, head=2, deprel="conj")),
        token(",", word(",", ",", "PUNCT", None, 27, 28, id=6, head=5, deprel="punct")),
        token("dallo", word("dallo", "dallo", "ADP", None, 29, 34, id=7, head=8, deprel="case")),
        token("zio", word("zio", "zio", "NOUN", None, 35, 38, id=8, head=5, deprel="conj")),
        token(".", word(".", ".", "PUNCT", None, 38, 39, id=9, head=2, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == [
        "Dalla",
        "la",
        "finestra",
        ",",
        "dalle",
        "le",
        "scale",
        ",",
        "dallo",
        "lo",
        "zio",
        ".",
    ]
    for ordinal in (0, 4, 8):
        candidate = sentence.tokens[ordinal]
        assert (candidate.canonical_lemma, candidate.pos) == ("da", "ADP")
    assert all(token.canonical_lemma != "dare" for token in sentence.tokens)


def _italian_stub_sentence(text: str, tokens: list[Any], *, ents: list[Any] | None = None):
    sentence = SimpleNamespace(text=text, tokens=tokens)
    sentence.ents = ents or []
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )
    return producer.analyze(text, "it").sentences[0]


def _french_stub_sentence(text: str, tokens: list[Any], *, ents: list[Any] | None = None):
    sentence = SimpleNamespace(text=text, tokens=tokens)
    sentence.ents = ents or []
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )
    return producer.analyze(text, "fr").sentences[0]


def _greek_stub_sentence(text: str, tokens: list[Any]):
    sentence = SimpleNamespace(text=text, tokens=tokens)
    sentence.ents = []
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )
    return producer.analyze(text, "el").sentences[0]


def test_italian_recovers_the_host_verb_from_a_clitic_cluster() -> None:
    """*dandoglielo*, *fallo*, *Dimmi* and their doubles count as their verb."""
    text = "Dandoglielo, fallo, Alzati, Dimmi, dillo, dirtelo, dirgli, smettila, Dimostramelo."
    tokens = [
        token("Dandoglielo", word("Dandoglielo", "dandogliere", "VERB", None, 0, 11, id=1)),
        token(",", word(",", ",", "PUNCT", None, 11, 12, id=2, head=1, deprel="punct")),
        token("fallo", word("fallo", "fallo", "NOUN", None, 13, 18, id=3, head=1, deprel="conj")),
        token(",", word(",", ",", "PUNCT", None, 18, 19, id=4, head=3, deprel="punct")),
        token("Alzati", word("Alzati", "alzato", "NOUN", None, 20, 26, id=5)),
        token(",", word(",", ",", "PUNCT", None, 26, 27, id=6, head=5, deprel="punct")),
        token("Dimmi", word("Dimmi", "Dimmi", "VERB", None, 28, 33, id=7)),
        token(",", word(",", ",", "PUNCT", None, 33, 34, id=8, head=7, deprel="punct")),
        token("dillo", word("dillo", "dillare", "VERB", None, 35, 40, id=9)),
        token(",", word(",", ",", "PUNCT", None, 40, 41, id=10, head=9, deprel="punct")),
        token("dirtelo", word("dirtelo", "dirtelare", "VERB", None, 42, 49, id=11)),
        token(",", word(",", ",", "PUNCT", None, 49, 50, id=12, head=11, deprel="punct")),
        token("dirgli", word("dirgli", "dirglire", "VERB", None, 51, 57, id=13)),
        token(",", word(",", ",", "PUNCT", None, 57, 58, id=14, head=13, deprel="punct")),
        token("smettila", word("smettila", "smettilare", "VERB", None, 59, 67, id=15)),
        token(",", word(",", ",", "PUNCT", None, 67, 68, id=16, head=15, deprel="punct")),
        token("Dimostramelo", word("Dimostramelo", "dimostramelale", "VERB", None, 69, 81, id=17)),
        token(".", word(".", ".", "PUNCT", None, 81, 82, id=18, head=17, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    recovered = {
        token.surface: (token.raw_lemma, token.canonical_lemma, token.pos)
        for token in sentence.tokens
        if token.pos == "VERB"
    }
    assert recovered == {
        "Dandoglielo": ("dandogliere", "dare", "VERB"),
        "fallo": ("fallo", "fare", "VERB"),
        "Alzati": ("alzato", "alzare", "VERB"),
        "Dimmi": ("Dimmi", "dire", "VERB"),
        "dillo": ("dillare", "dire", "VERB"),
        "dirtelo": ("dirtelare", "dire", "VERB"),
        "dirgli": ("dirglire", "dire", "VERB"),
        "smettila": ("smettilare", "smettere", "VERB"),
        "Dimostramelo": ("dimostramelale", "dimostrare", "VERB"),
    }


def test_italian_imperative_truncations_count_as_their_verbs() -> None:
    """*Di'*, *Fa'*, *Da'*, *Sta'* and *Va'* are verbs, not an ADP or a typo."""
    tokens = [
        token("Di'", word("Di'", "dire", "ADP", None, 0, 3, id=1, head=4, deprel="case")),
        token("Fa'", word("Fa'", "fare", "VERB", None, 4, 7, id=2)),
        token("Da'", word("Da'", "da", "ADP", None, 8, 11, id=3, head=4, deprel="case")),
        token("Sta'", word("Sta'", "stare", "VERB", None, 12, 16, id=4)),
        token("Va'", word("Va'", "andare", "VERB", None, 17, 20, id=5)),
        token("Dallo", word("Dallo", "dallo", "VERB", None, 21, 26, id=6)),
    ]

    sentence = _italian_stub_sentence("Di' Fa' Da' Sta' Va' Dallo", tokens)

    assert [(token.surface, token.canonical_lemma, token.pos) for token in sentence.tokens] == [
        ("Di'", "dire", "VERB"),
        ("Fa'", "fare", "VERB"),
        ("Da'", "dare", "VERB"),
        ("Sta'", "stare", "VERB"),
        ("Va'", "andare", "VERB"),
        ("Dallo", "dare", "VERB"),
    ]


def test_italian_clitic_recovery_leaves_homographs_and_inflections_alone() -> None:
    """A determiner noun, a non-verb ending and an invented stem are untouched."""
    tokens = [
        token("Il", word("Il", "il", "DET", None, 0, 2, id=1, head=2, deprel="det")),
        token("fallo", word("fallo", "fallo", "NOUN", None, 3, 8, id=2)),
        token("bello", word("bello", "bello", "NOUN", None, 9, 14, id=3)),
        token("collo", word("collo", "collo", "NOUN", None, 15, 20, id=4)),
        token("stati", word("stati", "essere", "AUX", None, 21, 26, id=5)),
        token("dimenticati", word("dimenticati", "dimenticato", "VERB", None, 27, 38, id=6)),
        token("senza", word("senza", "senza", "ADP", None, 39, 44, id=7)),
        token("falle", word("falle", "falla", "NOUN", None, 45, 50, id=8)),
        token("qwxzalo", word("qwxzalo", "qwxzare", "VERB", None, 51, 58, id=9)),
    ]

    sentence = _italian_stub_sentence(
        "Il fallo bello collo stati dimenticati senza falle qwxzalo", tokens
    )

    assert [(token.canonical_lemma, token.pos) for token in sentence.tokens] == [
        ("il", "DET"),
        ("fallo", "NOUN"),
        ("bello", "NOUN"),
        ("collo", "NOUN"),
        ("essere", "AUX"),
        ("dimenticato", "VERB"),
        ("senza", "ADP"),
        ("falla", "NOUN"),
        ("qwxzare", "VERB"),
    ]


def test_italian_clitic_recovery_restores_a_gerund_host_and_rejects_an_open_ending() -> None:
    """A gerund host recovers aspect; an -o host is not an imperative or infinitive."""
    text = "vedendolo vedolo"
    tokens = [
        token("vedendolo", word("vedendolo", "vedendolare", "VERB", None, 0, 9, id=1, head=0)),
        token("vedolo", word("vedolo", "vedolare", "VERB", None, 10, 16, id=2, head=0)),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert [(token.canonical_lemma, token.pos) for token in sentence.tokens] == [
        ("vedere", "VERB"),
        ("vedolare", "VERB"),
    ]


def _italian_sequence(text: str, specs: list[tuple[str, str, str, str, int]]) -> list[Any]:
    """Build staged Stanza tokens with contiguous spans in ``text``.

    Each spec is ``(surface, lemma, upos, dependency, head_id)`` and its id is
    its position, so a clitic's ``head`` names the verb it depends on.
    """
    cursor = 0
    tokens = []
    for ordinal, (surface, lemma, upos, dependency, head) in enumerate(specs, start=1):
        start = text.index(surface, cursor)
        end = start + len(surface)
        cursor = end
        tokens.append(
            token(
                surface,
                word(
                    surface, lemma, upos, None, start, end, id=ordinal, head=head, deprel=dependency
                ),
            )
        )
    return tokens


@pytest.mark.parametrize("apostrophe", ["'", "’"])
def test_italian_inherently_pronominal_verbs_take_their_si_headword(apostrophe: str) -> None:
    """A reflexive clitic on a closed-list verb rewrites only the canonical lemma."""
    text = f"Mi pento, si accorse, s{apostrophe}arrabbia, ci vergogniamo, ti lamenti, vi fidate."
    specs = [
        ("Mi", "mi", "PRON", "iobj", 2),
        ("pento", "pentire", "VERB", "root", 2),
        (",", ",", "PUNCT", "punct", 2),
        ("si", "si", "PRON", "expl", 5),
        ("accorse", "accorgere", "VERB", "conj", 2),
        (",", ",", "PUNCT", "punct", 2),
        (f"s{apostrophe}", "si", "PRON", "expl", 8),
        ("arrabbia", "arrabbiare", "VERB", "conj", 2),
        (",", ",", "PUNCT", "punct", 2),
        ("ci", "ci", "PRON", "expl", 11),
        ("vergogniamo", "vergognare", "VERB", "conj", 2),
        (",", ",", "PUNCT", "punct", 2),
        ("ti", "ti", "PRON", "iobj", 14),
        ("lamenti", "lamentare", "VERB", "conj", 2),
        (",", ",", "PUNCT", "punct", 2),
        ("vi", "vi", "PRON", "expl", 17),
        ("fidate", "fidare", "VERB", "conj", 2),
        (".", ".", "PUNCT", "punct", 2),
    ]

    sentence = _italian_stub_sentence(text, _italian_sequence(text, specs))

    assert {
        token.surface: (token.raw_lemma, token.canonical_lemma)
        for token in sentence.tokens
        if token.pos == "VERB"
    } == {
        "pento": ("pentire", "pentirsi"),
        "accorse": ("accorgere", "accorgersi"),
        "arrabbia": ("arrabbiare", "arrabbiarsi"),
        "vergogniamo": ("vergognare", "vergognarsi"),
        "lamenti": ("lamentare", "lamentarsi"),
        "fidate": ("fidare", "fidarsi"),
    }


def test_italian_cluster_reflexive_forms_need_a_following_clitic() -> None:
    """*me/te/se/ce/ve* mark a reflexive only before another clitic (ADR 0186 §3)."""
    cluster_text = "Me ne pento."
    cluster = _italian_stub_sentence(
        cluster_text,
        _italian_sequence(
            cluster_text,
            [
                ("Me", "me", "PRON", "iobj", 3),
                ("ne", "ne", "PRON", "expl", 3),
                ("pento", "pentire", "VERB", "root", 3),
                (".", ".", "PUNCT", "punct", 3),
            ],
        ),
    )

    lone_text = "Me pento."
    lone = _italian_stub_sentence(
        lone_text,
        _italian_sequence(
            lone_text,
            [
                ("Me", "me", "PRON", "iobj", 2),
                ("pento", "pentire", "VERB", "root", 2),
                (".", ".", "PUNCT", "punct", 2),
            ],
        ),
    )

    assert [token.canonical_lemma for token in cluster.tokens if token.pos == "VERB"] == [
        "pentirsi"
    ]
    assert [token.canonical_lemma for token in lone.tokens if token.pos == "VERB"] == ["pentire"]


def test_italian_pronominal_headword_evidence_covers_the_closed_list() -> None:
    """Every closed-list entry carries its committed dictionary evidence."""
    evidence_document = json.loads(
        Path(producer_module.__file__)
        .with_name("italian_pronominal_headwords.json")
        .read_text(encoding="utf-8")
    )
    entries = {row["base"]: row for row in evidence_document["entries"]}

    assert {
        base: row["headword"] for base, row in entries.items()
    } == producer_module.ITALIAN_PRONOMINAL_HEADWORDS
    assert evidence_document["source"]
    assert evidence_document["dump_date"]
    assert evidence_document["wiktextract_commit"]
    for row in entries.values():
        assert row["headword_glosses"], row["headword"]
        assert row["note"], row["headword"]
        if row["base_status"] == "absent":
            assert row["base_glosses"] == [], row["headword"]
        else:
            assert row["base_status"] == "contrasting", row["headword"]
            assert row["base_glosses"], row["headword"]


def test_italian_reflexive_helper_rejects_a_lone_written_cluster_form() -> None:
    """*se* written on a verb marks a reflexive only with another clitic."""
    lone = (ItalianClitic("se", "", None, 1, "attached", "enclitic"),)
    cluster = (
        ItalianClitic("se", "", None, 1, "attached", "enclitic"),
        ItalianClitic("la", "obj", 1, 2, "attached", "dependency"),
    )

    assert italian_reflexive_clitic(lone) is None
    assert italian_reflexive_clitic(cluster) == cluster[0]


def test_italian_alternating_reflexives_keep_the_base_verb() -> None:
    """*alzarsi* and *lavarsi* share the base verb, so no identity changes."""
    text = "Mi alzo e mi lavo."
    specs = [
        ("Mi", "mi", "PRON", "expl", 2),
        ("alzo", "alzare", "VERB", "root", 2),
        ("e", "e", "CCONJ", "cc", 5),
        ("mi", "mi", "PRON", "obj", 5),
        ("lavo", "lavare", "VERB", "conj", 2),
        (".", ".", "PUNCT", "punct", 2),
    ]

    sentence = _italian_stub_sentence(text, _italian_sequence(text, specs))

    assert [token.canonical_lemma for token in sentence.tokens if token.pos == "VERB"] == [
        "alzare",
        "lavare",
    ]


def test_italian_impersonal_and_passive_si_keep_the_base_verb() -> None:
    """An impersonal or passive *si* is not a reflexive clitic (ADR 0186 §6)."""
    impersonal_text = "si pento"
    impersonal = _italian_stub_sentence(
        impersonal_text,
        _italian_sequence(
            impersonal_text,
            [
                ("si", "si", "PRON", "expl:impers", 2),
                ("pento", "pentire", "VERB", "root", 2),
            ],
        ),
    )

    passive_text = "si è pentito"
    passive = _italian_stub_sentence(
        passive_text,
        _italian_sequence(
            passive_text,
            [
                ("si", "si", "PRON", "expl", 3),
                ("è", "essere", "AUX", "aux:pass", 3),
                ("pentito", "pentire", "VERB", "root", 3),
            ],
        ),
    )

    assert [token.canonical_lemma for token in impersonal.tokens if token.pos == "VERB"] == [
        "pentire"
    ]
    assert [token.canonical_lemma for token in passive.tokens if token.pos == "VERB"] == ["pentire"]


def test_italian_enclitic_infinitives_take_the_si_headword() -> None:
    """*fidarti* and a split *lamentarsi* recover from the written surfaces."""
    text = "Devi fidarti, e il continuo lamentarsi stanca."
    tokens = [
        token("Devi", word("Devi", "dovere", "AUX", None, 0, 4, id=1, head=2, deprel="aux")),
        token("fidarti", word("fidarti", "fidare", "VERB", None, 5, 12, id=2, head=2)),
        token(",", word(",", ",", "PUNCT", None, 12, 13, id=3, head=2, deprel="punct")),
        token("e", word("e", "e", "CCONJ", None, 14, 15, id=4, head=9, deprel="cc")),
        token("il", word("il", "il", "DET", None, 16, 18, id=5, head=7, deprel="det")),
        token(
            "continuo",
            word("continuo", "continuo", "ADJ", None, 19, 27, id=6, head=7, deprel="amod"),
        ),
        token(
            "lamentarsi",
            word("lamentar", "lamentare", "VERB", None, 28, 36, id=7, head=9, deprel="nsubj"),
            word("si", "si", "PRON", None, 36, 38, id=8, head=9, deprel="expl"),
        ),
        token(
            "stanca",
            word("stanca", "stancare", "VERB", None, 39, 45, id=9, head=2, deprel="conj"),
        ),
        token(".", word(".", ".", "PUNCT", None, 45, 46, id=10, head=2, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert {
        token.surface: token.canonical_lemma for token in sentence.tokens if token.pos == "VERB"
    } == {
        "fidarti": "fidarsi",
        "lamentar": "lamentarsi",
        "stanca": "stancare",
    }


def test_italian_clitic_reader_reads_surfaces_not_the_lemma_flip() -> None:
    """The elided clitic's lemma flips lo/il; its folded surface is stable."""
    for apostrophe in ("'", "’"):
        text = f"ce l{apostrophe}ho fatta"
        sentence = _italian_stub_sentence(
            text,
            _italian_sequence(
                text,
                [
                    ("ce", "ce", "PRON", "expl", 4),
                    (f"l{apostrophe}", "il", "PRON", "obj", 4),
                    ("ho", "avere", "AUX", "aux", 4),
                    ("fatta", "fare", "VERB", "root", 4),
                ],
            ),
        )

        assert [
            (clitic.surface, clitic.relation, clitic.head, clitic.ordinal, clitic.placement)
            for clitic in italian_verb_clitics(
                list(sentence.tokens), 3, multiword_tokens=sentence.multiword_tokens
            )
        ] == [
            ("ce", "expl", 3, 0, "separate"),
            ("l'", "obj", 3, 1, "separate"),
        ]


def test_italian_clitic_reader_reports_attached_placement_and_actual_relation() -> None:
    """A Multiword clitic keeps its analyzer relation and reads as attached."""
    text = "Non prendertela."
    tokens = [
        token("Non", word("Non", "non", "ADV", None, 0, 3, id=1, head=0)),
        token(
            "prendertela",
            word("prender", "prendere", "VERB", None, 4, 15, id=2, head=0),
            word("te", "te", "PRON", None, 4, 15, id=3, head=2, deprel="expl"),
            word("la", "la", "PRON", None, 4, 15, id=4, head=2, deprel="obj"),
        ),
        token(".", word(".", ".", "PUNCT", None, 15, 16, id=5, head=2, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert [
        (clitic.surface, clitic.relation, clitic.head, clitic.ordinal, clitic.placement)
        for clitic in italian_verb_clitics(
            list(sentence.tokens), 1, multiword_tokens=sentence.multiword_tokens
        )
    ] == [
        ("te", "expl", 1, 2, "attached"),
        ("la", "obj", 1, 3, "attached"),
    ]


def test_italian_clitic_reader_scopes_the_split_fallback_to_section_three() -> None:
    """A misattached split *lamentarsi* is spelling evidence, not dependency."""
    text = "Il continuo lamentarsi stanca."
    tokens = [
        token("Il", word("Il", "il", "DET", None, 0, 2, id=1, head=2, deprel="det")),
        token("continuo", word("continuo", "continuo", "ADJ", None, 3, 11, id=2, head=3)),
        token(
            "lamentarsi",
            word("lamentar", "lamentare", "VERB", None, 12, 20, id=3, head=0),
            word("si", "si", "PRON", None, 20, 22, id=4, head=5, deprel="expl"),
        ),
        token("stanca", word("stanca", "stancare", "VERB", None, 23, 29, id=5, head=0)),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert (
        italian_verb_clitics(list(sentence.tokens), 2, multiword_tokens=sentence.multiword_tokens)
        == ()
    )
    assert (
        italian_verb_clitics(
            list(sentence.tokens), 2, base_lemma="lamentare", include_spelling=True
        )
        == ()
    )
    assert [
        (clitic.surface, clitic.relation, clitic.head, clitic.ordinal, clitic.placement)
        for clitic in italian_verb_clitics(
            list(sentence.tokens),
            2,
            base_lemma="lamentare",
            multiword_tokens=sentence.multiword_tokens,
            include_spelling=True,
        )
    ] == [("si", "expl", 4, 3, "attached")]


def test_italian_reflexive_helper_skips_a_non_reflexive_clitic() -> None:
    """A clitic outside the reflexive surfaces never marks a -si headword."""
    clitics = (
        ItalianClitic("la", "obj", 1, 2, "attached", "dependency"),
        ItalianClitic("ne", "expl", 1, 3, "separate", "dependency"),
    )

    assert italian_reflexive_clitic(clitics) is None


def test_italian_clitic_reader_needs_a_following_token_for_a_spelling_fallback() -> None:
    """A final verb-shaped token with no clitic and no neighbour reads nothing."""
    text = "pentir"
    sentence = _italian_stub_sentence(
        text,
        [token("pentir", word("pentir", "pentire", "VERB", None, 0, 6, id=1))],
    )

    assert (
        italian_verb_clitics(
            list(sentence.tokens),
            0,
            base_lemma="pentire",
            include_spelling=True,
        )
        == ()
    )


def test_italian_clitic_reader_ignores_a_strong_pronoun() -> None:
    """*di me* is a strong pronoun, not a clitic, so the enclitic still reads."""
    text = "Devi darti di me."
    sentence = _italian_stub_sentence(
        text,
        _italian_sequence(
            text,
            [
                ("Devi", "dovere", "AUX", "aux", 2),
                ("darti", "dare", "VERB", "root", 2),
                ("di", "di", "ADP", "case", 4),
                ("me", "me", "PRON", "obl", 2),
                (".", ".", "PUNCT", "punct", 2),
            ],
        ),
    )

    assert [
        (clitic.surface, clitic.relation, clitic.head, clitic.ordinal, clitic.placement)
        for clitic in italian_verb_clitics(
            list(sentence.tokens),
            1,
            multiword_tokens=sentence.multiword_tokens,
            include_spelling=True,
        )
    ] == [("ti", "", None, 1, "attached")]


@pytest.mark.parametrize(
    ("text", "specs", "surface", "expected"),
    [
        (
            "ce l'ho fatta a superare l'esame",
            [
                ("ce", "ce", "PRON", "expl", 4),
                ("l'", "il", "PRON", "obj", 4),
                ("ho", "avere", "AUX", "aux", 4),
                ("fatta", "fare", "VERB", "root", 4),
                ("a", "a", "ADP", "mark", 6),
                ("superare", "superare", "VERB", "xcomp", 4),
                ("l'", "il", "DET", "det", 8),
                ("esame", "esame", "NOUN", "obj", 6),
            ],
            "fatta",
            "farcela",
        ),
        (
            "Lucia se la prende con il fratello",
            [
                ("Lucia", "Lucia", "PROPN", "nsubj", 4),
                ("se", "se", "PRON", "expl", 4),
                ("la", "la", "PRON", "obj", 4),
                ("prende", "prendere", "VERB", "root", 4),
                ("con", "con", "ADP", "case", 7),
                ("il", "il", "DET", "det", 7),
                ("fratello", "fratello", "NOUN", "obl", 4),
            ],
            "prende",
            "prendersela",
        ),
        (
            "se la cava in ogni situazione",
            [
                ("se", "se", "PRON", "expl", 3),
                ("la", "la", "PRON", "obj", 3),
                ("cava", "cavare", "VERB", "root", 3),
                ("in", "in", "ADP", "case", 6),
                ("ogni", "ogni", "DET", "det", 6),
                ("situazione", "situazione", "NOUN", "obl", 3),
            ],
            "cava",
            "cavarsela",
        ),
        (
            "non me la sento di uscire",
            [
                ("non", "non", "ADV", "advmod", 4),
                ("me", "me", "PRON", "expl", 4),
                ("la", "la", "PRON", "obj", 4),
                ("sento", "sentire", "VERB", "root", 4),
                ("di", "di", "ADP", "mark", 6),
                ("uscire", "uscire", "VERB", "xcomp", 4),
            ],
            "sento",
            "sentirsela",
        ),
        (
            "ce l'ha con me",
            [
                ("ce", "ce", "PRON", "iobj", 3),
                ("l'", "il", "PRON", "obj", 3),
                ("ha", "avere", "VERB", "root", 3),
                ("con", "con", "ADP", "case", 5),
                ("me", "me", "PRON", "obl", 3),
            ],
            "ha",
            "avercela",
        ),
        (
            "ci metti a prepararti",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("metti", "mettere", "VERB", "root", 2),
                ("a", "a", "ADP", "mark", 4),
                ("prepararti", "preparare", "VERB", "ccomp", 2),
            ],
            "metti",
            "metterci",
        ),
        (
            "ci vogliono due ore",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("vogliono", "volere", "VERB", "root", 2),
                ("due", "due", "NUM", "nummod", 4),
                ("ore", "ora", "NOUN", "nsubj", 2),
            ],
            "vogliono",
            "volerci",
        ),
        (
            "non c'entra niente",
            [
                ("non", "non", "ADV", "advmod", 3),
                ("c'", "ci", "PRON", "expl", 3),
                ("entra", "entrare", "VERB", "root", 3),
                ("niente", "niente", "PRON", "nsubj", 3),
            ],
            "entra",
            "entrarci",
        ),
        (
            "non c'entra con te",
            [
                ("non", "non", "ADV", "advmod", 3),
                ("c'", "ci", "PRON", "expl", 3),
                ("entra", "entrare", "VERB", "root", 3),
                ("con", "con", "ADP", "case", 5),
                ("te", "te", "PRON", "obl", 3),
            ],
            "entra",
            "entrarci",
        ),
        (
            "ci sto",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("sto", "stare", "VERB", "root", 2),
            ],
            "sto",
            "starci",
        ),
        (
            "C'entrano le vecchie commedie",
            [
                ("C'", "ci", "PRON", "expl", 2),
                ("entrano", "entrare", "VERB", "root", 2),
                ("le", "il", "DET", "det", 4),
                ("vecchie", "vecchio", "ADJ", "amod", 4),
                ("commedie", "commedia", "NOUN", "nsubj", 2),
            ],
            "entrano",
            "entrarci",
        ),
        (
            "Me la sento.",
            [
                ("Me", "me", "PRON", "expl", 3),
                ("la", "la", "PRON", "obj", 3),
                ("sento", "sentire", "VERB", "root", 3),
            ],
            "sento",
            "sentirsela",
        ),
    ],
)
def test_italian_procomplementari_take_their_full_lemma(
    text: str, specs: list[tuple[str, str, str, str, int]], surface: str, expected: str
) -> None:
    """A full clitic signature rewrites only the canonical lemma (ADR 0186 §2)."""
    sentence = _italian_stub_sentence(text, _italian_sequence(text, specs))
    token = next(candidate for candidate in sentence.tokens if candidate.surface == surface)

    assert token.canonical_lemma == expected
    assert token.raw_lemma == next(lemma for name, lemma, *_ in specs if name == surface)


def test_italian_procomplementari_recover_an_attached_enclitic() -> None:
    """*prendertela* and *farcela* carry the same signature as proclitics."""
    text = "Non prendertela. Devi farcela."
    tokens = [
        token("Non", word("Non", "non", "ADV", None, 0, 3, id=1, head=2, deprel="advmod")),
        token(
            "prendertela",
            word("prender", "prendere", "VERB", None, 4, 15, id=2, head=2),
            word("te", "te", "PRON", None, 4, 15, id=3, head=2, deprel="expl"),
            word("la", "la", "PRON", None, 4, 15, id=4, head=2, deprel="obj"),
        ),
        token(".", word(".", ".", "PUNCT", None, 15, 16, id=5, head=2, deprel="punct")),
        token("Devi", word("Devi", "dovere", "AUX", None, 17, 21, id=6, head=7, deprel="aux")),
        token(
            "farcela",
            word("far", "fare", "VERB", None, 22, 29, id=7, head=7),
            word("ce", "ce", "PRON", None, 22, 29, id=8, head=7, deprel="expl"),
            word("la", "la", "PRON", None, 22, 29, id=9, head=7, deprel="obj"),
        ),
        token(".", word(".", ".", "PUNCT", None, 29, 30, id=10, head=7, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert {
        candidate.surface: (candidate.raw_lemma, candidate.canonical_lemma)
        for candidate in sentence.tokens
        if candidate.pos == "VERB"
    } == {
        "prender": ("prendere", "prendersela"),
        "far": ("fare", "farcela"),
    }


def test_italian_ci_procomplementari_recover_an_attached_clitic() -> None:
    """*metterci*, *volerci*, *entrarci* and *starci* read an attached *ci*."""
    text = "metterci a preparare volerci entrarci starci"
    tokens = [
        token(
            "metterci",
            word("metter", "mettere", "VERB", None, 0, 8, id=1, head=1),
            word("ci", "ci", "PRON", None, 0, 8, id=2, head=1, deprel="expl"),
        ),
        token("a", word("a", "a", "ADP", None, 9, 10, id=3, head=4, deprel="mark")),
        token(
            "preparare",
            word("preparare", "preparare", "VERB", None, 11, 20, id=4, head=1, deprel="ccomp"),
        ),
        token(
            "volerci",
            word("voler", "volere", "VERB", None, 21, 28, id=5, head=5),
            word("ci", "ci", "PRON", None, 21, 28, id=6, head=5, deprel="expl"),
        ),
        token(
            "entrarci",
            word("entrar", "entrare", "VERB", None, 29, 37, id=7, head=7),
            word("ci", "ci", "PRON", None, 29, 37, id=8, head=7, deprel="expl"),
        ),
        token(
            "starci",
            word("star", "stare", "VERB", None, 38, 44, id=9, head=9),
            word("ci", "ci", "PRON", None, 38, 44, id=10, head=9, deprel="expl"),
        ),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert {
        candidate.surface: candidate.canonical_lemma
        for candidate in sentence.tokens
        if candidate.pos == "VERB"
    } == {
        "metter": "metterci",
        "preparare": "preparare",
        "voler": "volerci",
        "entrar": "entrarci",
        "star": "starci",
    }


@pytest.mark.parametrize(
    ("text", "specs", "surface", "expected"),
    [
        (
            "ci mette il sale",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("mette", "mettere", "VERB", "root", 2),
                ("il", "il", "DET", "det", 4),
                ("sale", "sale", "NOUN", "obj", 2),
            ],
            "mette",
            "mettere",
        ),
        (
            "la prende",
            [
                ("la", "la", "PRON", "obj", 2),
                ("prende", "prendere", "VERB", "root", 2),
            ],
            "prende",
            "prendere",
        ),
        (
            "la cava",
            [
                ("la", "la", "PRON", "obj", 2),
                ("cava", "cavare", "VERB", "root", 2),
            ],
            "cava",
            "cavare",
        ),
        (
            "la sento",
            [
                ("la", "la", "PRON", "obj", 2),
                ("sento", "sentire", "VERB", "root", 2),
            ],
            "sento",
            "sentire",
        ),
        (
            "la faccio",
            [
                ("la", "la", "PRON", "obj", 2),
                ("faccio", "fare", "VERB", "root", 2),
            ],
            "faccio",
            "fare",
        ),
        (
            "ce lo faccio",
            [
                ("ce", "ce", "PRON", "expl", 3),
                ("lo", "lo", "PRON", "obj", 3),
                ("faccio", "fare", "VERB", "root", 3),
            ],
            "faccio",
            "fare",
        ),
        (
            "ce l'ho",
            [
                ("ce", "ce", "PRON", "iobj", 3),
                ("l'", "lo", "PRON", "obj", 3),
                ("ho", "avere", "VERB", "root", 3),
            ],
            "ho",
            "avere",
        ),
        (
            "ci voglio andare",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("voglio", "volere", "VERB", "root", 2),
                ("andare", "andare", "VERB", "xcomp", 2),
            ],
            "voglio",
            "volere",
        ),
        (
            "lui ci sta",
            [
                ("lui", "lui", "PRON", "nsubj", 3),
                ("ci", "ci", "PRON", "iobj", 3),
                ("sta", "stare", "VERB", "root", 3),
            ],
            "sta",
            "stare",
        ),
        (
            "ci sta in casa",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("sta", "stare", "VERB", "root", 2),
                ("in", "in", "ADP", "case", 4),
                ("casa", "casa", "NOUN", "obl", 2),
            ],
            "sta",
            "stare",
        ),
        (
            "ci sta lui",
            [
                ("ci", "ci", "PRON", "expl", 3),
                ("sta", "stare", "VERB", "root", 3),
                ("lui", "lui", "PRON", "nsubj", 3),
            ],
            "sta",
            "stare",
        ),
        (
            "ci sta tutto",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("sta", "stare", "VERB", "root", 2),
                ("tutto", "tutto", "PRON", "obj", 2),
            ],
            "sta",
            "stare",
        ),
        (
            "ci sta che piove",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("sta", "stare", "VERB", "root", 2),
                ("che", "che", "SCONJ", "mark", 4),
                ("piove", "piovere", "VERB", "ccomp", 2),
            ],
            "sta",
            "stare",
        ),
        (
            "ci si mette",
            [
                ("ci", "ci", "PRON", "expl", 3),
                ("si", "si", "PRON", "expl:impers", 3),
                ("mette", "mettere", "VERB", "root", 3),
            ],
            "mette",
            "mettere",
        ),
        (
            "ci si sta",
            [
                ("ci", "ci", "PRON", "expl", 3),
                ("si", "si", "PRON", "expl:impers", 3),
                ("sta", "stare", "VERB", "root", 3),
            ],
            "sta",
            "stare",
        ),
        (
            "ci si entra",
            [
                ("ci", "ci", "PRON", "expl", 3),
                ("si", "si", "PRON", "expl:impers", 3),
                ("entra", "entrare", "VERB", "root", 3),
            ],
            "entra",
            "entrare",
        ),
        (
            "ci entra in casa",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("entra", "entrare", "VERB", "root", 2),
                ("in", "in", "ADP", "case", 4),
                ("casa", "casa", "NOUN", "obl", 2),
            ],
            "entra",
            "entrare",
        ),
        (
            "quando c'entrai la prima volta",
            [
                ("quando", "quando", "SCONJ", "mark", 3),
                ("c'", "ci", "PRON", "expl", 3),
                ("entrai", "entrare", "VERB", "root", 3),
                ("la", "il", "DET", "det", 6),
                ("prima", "primo", "ADJ", "amod", 6),
                ("volta", "volta", "NOUN", "obl", 3),
            ],
            "entrai",
            "entrare",
        ),
        (
            "che ci sarebbe entrato per ritto un pagliaio",
            [
                ("che", "che", "PRON", "nsubj", 4),
                ("ci", "ci", "PRON", "expl", 4),
                ("sarebbe", "essere", "AUX", "aux", 4),
                ("entrato", "entrare", "VERB", "root", 4),
                ("per", "per", "ADP", "case", 6),
                ("ritto", "ritto", "NOUN", "obl", 4),
                ("un", "uno", "DET", "det", 8),
                ("pagliaio", "pagliaio", "NOUN", "nsubj", 4),
            ],
            "entrato",
            "entrare",
        ),
        (
            "Io me la sentivo rombare",
            [
                ("Io", "io", "PRON", "nsubj", 4),
                ("me", "me", "PRON", "expl", 4),
                ("la", "la", "PRON", "obj", 4),
                ("sentivo", "sentire", "VERB", "root", 4),
                ("rombare", "rombare", "VERB", "xcomp", 4),
            ],
            "sentivo",
            "sentire",
        ),
        (
            "ci sta a fare",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("sta", "stare", "VERB", "root", 2),
                ("a", "a", "ADP", "mark", 4),
                ("fare", "fare", "VERB", "xcomp", 2),
            ],
            "sta",
            "stare",
        ),
        (
            "ci sta che sia tardi",
            [
                ("ci", "ci", "PRON", "expl", 2),
                ("sta", "stare", "VERB", "root", 2),
                ("che", "che", "SCONJ", "mark", 4),
                ("sia", "essere", "VERB", "csubj", 2),
                ("tardi", "tardi", "ADV", "advmod", 4),
            ],
            "sta",
            "stare",
        ),
        (
            "me ne vado",
            [
                ("me", "me", "PRON", "expl", 3),
                ("ne", "ne", "PRON", "iobj", 3),
                ("vado", "andare", "VERB", "root", 3),
            ],
            "vado",
            "andare",
        ),
        (
            "andarsene",
            [("andarsene", "andare", "VERB", "root", 1)],
            "andarsene",
            "andare",
        ),
        (
            "smettila",
            [("smettila", "smettilare", "VERB", "root", 1)],
            "smettila",
            "smettere",
        ),
        (
            "c'è",
            [
                ("c'", "ci", "PRON", "expl", 2),
                ("è", "essere", "VERB", "root", 2),
            ],
            "è",
            "essere",
        ),
    ],
)
def test_italian_procomplementari_keep_the_base_verb_on_an_ambiguous_signature(
    text: str, specs: list[tuple[str, str, str, str, int]], surface: str, expected: str
) -> None:
    """An ambiguous signature, an exclusion or a non-list verb keeps the base (§2, §6)."""
    sentence = _italian_stub_sentence(text, _italian_sequence(text, specs))
    token = next(candidate for candidate in sentence.tokens if candidate.surface == surface)

    assert token.canonical_lemma == expected


def test_italian_volerci_keeps_the_base_verb_for_a_first_person_verb() -> None:
    """A first- or second-person *ci* is reciprocal or locative, not *volerci*."""
    text = "ci volevamo bene"
    tokens = [
        token("ci", word("ci", "ci", "PRON", None, 0, 2, id=1, head=2, deprel="expl")),
        token(
            "volevamo",
            word(
                "volevamo",
                "volere",
                "VERB",
                "Mood=Ind|Number=Plur|Person=1|Tense=Imp|VerbForm=Fin",
                3,
                12,
                id=2,
                head=2,
            ),
        ),
        token("bene", word("bene", "bene", "ADV", None, 13, 17, id=3, head=2, deprel="advmod")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert (
        next(
            candidate.canonical_lemma
            for candidate in sentence.tokens
            if candidate.surface == "volevamo"
        )
        == "volere"
    )


def test_italian_volerci_reads_third_person_from_the_auxiliary() -> None:
    """A compound *ci è voluto* carries its third person on the auxiliary."""
    text = "ci è voluto"
    tokens = [
        token("ci", word("ci", "ci", "PRON", None, 0, 2, id=1, head=3, deprel="expl")),
        token(
            "è",
            word(
                "è",
                "essere",
                "AUX",
                "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                3,
                4,
                id=2,
                head=3,
                deprel="aux",
            ),
        ),
        token(
            "voluto",
            word("voluto", "volere", "VERB", "Tense=Past|VerbForm=Part", 5, 11, id=3, head=3),
        ),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert (
        next(
            candidate.canonical_lemma
            for candidate in sentence.tokens
            if candidate.surface == "voluto"
        )
        == "volerci"
    )


def test_italian_rejoins_a_spurious_split_and_remaps_heads_to_the_kept_word() -> None:
    """A head naming a dropped fragment follows the fragment that survived."""
    text = "nulla col ."
    tokens = [
        token(
            "nulla",
            word("nu", "nu", "ADV", None, 0, 5, id=1, head=0),
            word("la", "la", "PRON", None, 0, 5, id=2, head=1, deprel="obj"),
        ),
        token("col", word("col", "col", "ADP", None, 6, 9, id=3, head=2, deprel="case")),
        token(".", word(".", ".", "PUNCT", None, 10, 11, id=4, head=2, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == ["nulla", "col", "il", "."]
    assert sentence.tokens[1].head == 0, "the preposition follows the kept word"
    assert sentence.tokens[3].head == 0, "the punctuation follows the kept word"


def test_italian_forces_a_contraction_split_without_an_analyzer_id() -> None:
    """A whole contraction token with no analyzer id still gets fresh ids."""
    sentence = _italian_stub_sentence(
        "Col", [token("Col", word("Col", "col", "ADP", None, 0, 3, id=None, head=0))]
    )

    assert [(token.surface, token.pos) for token in sentence.tokens] == [
        ("Col", "ADP"),
        ("il", "DET"),
    ]


def test_italian_lemma_exceptions_repair_the_reviewed_analyzer_errors() -> None:
    """A reviewed surface and UPOS pair takes its UD lemma, raw lemma intact."""
    text = "arrossì pentito accorse addormentati spensero"
    tokens = [
        token(
            "arrossì",
            word("arrossì", "arrossiressiessiassiassiare", "VERB", None, 0, 7, id=1),
        ),
        token("pentito", word("pentito", "pentito", "VERB", None, 8, 15, id=2)),
        token("accorse", word("accorse", "accorrere", "VERB", None, 16, 23, id=3)),
        token(
            "addormentati",
            word("addormentati", "addormentato", "VERB", None, 24, 36, id=4),
        ),
        token("spensero", word("spensero", "spendere", "VERB", None, 37, 45, id=5)),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert [(token.raw_lemma, token.canonical_lemma, token.pos) for token in sentence.tokens] == [
        ("arrossiressiessiassiassiare", "arrossire", "VERB"),
        ("pentito", "pentire", "VERB"),
        ("accorrere", "accorgere", "VERB"),
        ("addormentato", "addormentare", "VERB"),
        ("spendere", "spegnere", "VERB"),
    ]


@pytest.mark.parametrize(
    ("surface", "raw_lemma", "upos"),
    [("pentito", "pentito", "NOUN"), ("addormentati", "addormentato", "ADJ")],
)
def test_italian_lemma_exception_requires_the_reviewed_upos(
    surface: str, raw_lemma: str, upos: str
) -> None:
    """The same surface with a different UPOS keeps the analyzer's lemma."""
    tokens = [token(surface, word(surface, raw_lemma, upos, None, 0, len(surface), id=1))]

    sentence = _italian_stub_sentence(surface, tokens)

    assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == (raw_lemma, upos)


def test_italian_lemma_exception_does_not_re_override_a_recovered_clitic(monkeypatch) -> None:
    """Clitic recovery runs first, so an exception cannot take its host verb."""
    from mouseion_nlp import producer as producer_module

    monkeypatch.setitem(producer_module.ITALIAN_LEMMA_EXCEPTIONS, ("dimmi", "VERB"), "arrossire")
    text = "Dimmi."
    tokens = [
        token("Dimmi", word("Dimmi", "Dimmi", "VERB", None, 0, 5, id=1)),
        token(".", word(".", ".", "PUNCT", None, 5, 6, id=2, head=1, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == ("dire", "VERB")


def test_italian_study_frequency_rejects_an_empty_table(tmp_path: Path, monkeypatch) -> None:
    empty = tmp_path / "it.txt"
    empty.write_text("", encoding="utf-8")
    monkeypatch.setattr(producer_module, "_italian_study_frequency_path", lambda: empty)
    producer_module.italian_study_frequency.cache_clear()
    try:
        with pytest.raises(ValueError, match="Study frequency table is empty"):
            producer_module.italian_study_frequency()
    finally:
        producer_module.italian_study_frequency.cache_clear()


def test_italian_lemma_exception_loader_rejects_an_empty_table(tmp_path: Path) -> None:
    path = tmp_path / "italian_lemma_exceptions.json"
    path.write_text(json.dumps({"exceptions": []}), encoding="utf-8")

    with pytest.raises(ValueError, match="no exceptions"):
        load_italian_lemma_exceptions(path)


def test_italian_lemma_exception_loader_rejects_a_non_object_record(tmp_path: Path) -> None:
    path = tmp_path / "italian_lemma_exceptions.json"
    path.write_text(json.dumps({"exceptions": ["pentito"]}), encoding="utf-8")

    with pytest.raises(ValueError, match="malformed Italian lemma exception"):
        load_italian_lemma_exceptions(path)


def test_italian_lemma_exception_loader_rejects_a_duplicate_key(tmp_path: Path) -> None:
    path = tmp_path / "italian_lemma_exceptions.json"
    path.write_text(
        json.dumps(
            {
                "exceptions": [
                    {"surface": "pentito", "upos": "VERB", "lemma": "pentire"},
                    {"surface": "Pentito", "upos": "VERB", "lemma": "pentire"},
                ]
            }
        ),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="duplicate Italian lemma exception"):
        load_italian_lemma_exceptions(path)


def test_italian_lemma_exception_loader_rejects_a_malformed_key(tmp_path: Path) -> None:
    path = tmp_path / "italian_lemma_exceptions.json"
    path.write_text(
        json.dumps({"exceptions": [{"surface": "pentito", "upos": "verb", "lemma": "pentire"}]}),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="malformed Italian lemma exception"):
        load_italian_lemma_exceptions(path)


def test_italian_lemma_exception_loader_rejects_a_target_outside_the_frequency_table(
    tmp_path: Path,
) -> None:
    path = tmp_path / "italian_lemma_exceptions.json"
    path.write_text(
        json.dumps({"exceptions": [{"surface": "qwxzalo", "upos": "VERB", "lemma": "qwxzare"}]}),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="not in the Study frequency table"):
        load_italian_lemma_exceptions(path)


def _greek_lemma_repair_document() -> dict:
    return {
        "version": 1,
        "forms": [{"form": "είδα", "upos": "VERB", "lemma": "βλέπω"}],
        "headwords": {"VERB": ["βλέπω"]},
        "surface_headwords": {"VERB": ["βλέπω"]},
    }


def _write_greek_lemma_repair(path: Path, document: dict) -> Path:
    path.write_text(json.dumps(document, ensure_ascii=False), encoding="utf-8")
    return path


def test_greek_lemma_repair_loader_accepts_the_committed_shape(tmp_path: Path) -> None:
    path = _write_greek_lemma_repair(
        tmp_path / "greek_lemma_repair.json", _greek_lemma_repair_document()
    )

    repair = load_greek_lemma_repair(path)

    assert repair.forms[("είδα", "VERB")] == ("βλέπω", "VERB")
    assert repair.headword_lemmas == frozenset({"βλέπω"})


def test_greek_lemma_repair_loader_rejects_an_empty_form_table(tmp_path: Path) -> None:
    document = _greek_lemma_repair_document()
    document["forms"] = []
    path = _write_greek_lemma_repair(tmp_path / "greek_lemma_repair.json", document)

    with pytest.raises(ValueError, match="no forms"):
        load_greek_lemma_repair(path)


def test_greek_lemma_repair_loader_rejects_a_non_object_record(tmp_path: Path) -> None:
    document = _greek_lemma_repair_document()
    document["forms"] = ["είδα"]
    path = _write_greek_lemma_repair(tmp_path / "greek_lemma_repair.json", document)

    with pytest.raises(ValueError, match="malformed Greek lemma-repair form"):
        load_greek_lemma_repair(path)


def test_greek_lemma_repair_loader_rejects_a_duplicate_form(tmp_path: Path) -> None:
    document = _greek_lemma_repair_document()
    document["forms"].append({"form": "Είδα", "upos": "VERB", "lemma": "βλέπω"})
    document["forms"][1]["form"] = "είδα"
    path = _write_greek_lemma_repair(tmp_path / "greek_lemma_repair.json", document)

    with pytest.raises(ValueError, match="duplicate Greek lemma-repair form"):
        load_greek_lemma_repair(path)


def test_greek_lemma_repair_loader_rejects_a_malformed_upos(tmp_path: Path) -> None:
    document = _greek_lemma_repair_document()
    document["forms"][0]["upos"] = "verb"
    path = _write_greek_lemma_repair(tmp_path / "greek_lemma_repair.json", document)

    with pytest.raises(ValueError, match="malformed Greek lemma-repair record"):
        load_greek_lemma_repair(path)


def test_greek_lemma_repair_loader_rejects_an_uncanonical_key(tmp_path: Path) -> None:
    document = _greek_lemma_repair_document()
    document["forms"][0]["form"] = "Είδα"
    path = _write_greek_lemma_repair(tmp_path / "greek_lemma_repair.json", document)

    with pytest.raises(ValueError, match="malformed Greek lemma-repair form"):
        load_greek_lemma_repair(path)


def test_greek_lemma_repair_loader_rejects_a_non_headword_target(tmp_path: Path) -> None:
    document = _greek_lemma_repair_document()
    document["forms"][0]["lemma"] = "βλέπωσ"
    path = _write_greek_lemma_repair(tmp_path / "greek_lemma_repair.json", document)

    with pytest.raises(ValueError, match="targets non-headword"):
        load_greek_lemma_repair(path)


def _greek_doublet_document() -> dict:
    return {"version": "greek-doublets/1", "doublets": {"μιλώ": "μιλάω"}}


def _write_greek_doublets(path: Path, document: dict) -> Path:
    path.write_text(json.dumps(document, ensure_ascii=False), encoding="utf-8")
    return path


def test_greek_doublet_loader_accepts_the_committed_shape(tmp_path: Path) -> None:
    path = _write_greek_doublets(tmp_path / "greek_doublets.json", _greek_doublet_document())

    assert load_greek_doublets(path) == {"μιλώ": "μιλάω"}


def test_greek_doublet_loader_accepts_the_committed_table() -> None:
    doublets = load_greek_doublets()

    assert doublets["μιλώ"] == "μιλάω"
    assert doublets["λέγω"] == "λέω"
    assert "ύδωρ" not in doublets, "a true diglossic pair with its own senses stays separate"


def test_greek_doublet_loader_rejects_an_unknown_version(tmp_path: Path) -> None:
    document = _greek_doublet_document()
    document["version"] = "greek-doublets/2"
    path = _write_greek_doublets(tmp_path / "greek_doublets.json", document)

    with pytest.raises(ValueError, match="unknown version"):
        load_greek_doublets(path)


def test_greek_doublet_loader_rejects_an_empty_table(tmp_path: Path) -> None:
    document = _greek_doublet_document()
    document["doublets"] = {}
    path = _write_greek_doublets(tmp_path / "greek_doublets.json", document)

    with pytest.raises(ValueError, match="no doublets"):
        load_greek_doublets(path)


def test_greek_doublet_loader_rejects_a_self_mapping(tmp_path: Path) -> None:
    document = _greek_doublet_document()
    document["doublets"] = {"μιλώ": "μιλώ"}
    path = _write_greek_doublets(tmp_path / "greek_doublets.json", document)

    with pytest.raises(ValueError, match="malformed Greek doublet"):
        load_greek_doublets(path)


def test_greek_doublet_loader_rejects_an_unfolded_key(tmp_path: Path) -> None:
    document = _greek_doublet_document()
    document["doublets"] = {"Μιλώ": "μιλάω"}
    path = _write_greek_doublets(tmp_path / "greek_doublets.json", document)

    with pytest.raises(ValueError, match="malformed Greek doublet"):
        load_greek_doublets(path)


def test_greek_doublet_loader_rejects_a_non_word(tmp_path: Path) -> None:
    document = _greek_doublet_document()
    document["doublets"] = {"μιλώ.": "μιλάω"}
    path = _write_greek_doublets(tmp_path / "greek_doublets.json", document)

    with pytest.raises(ValueError, match="malformed Greek doublet"):
        load_greek_doublets(path)


def test_greek_lemma_repair_target_reads_a_doublet_variant_row() -> None:
    """The form table is keyed by the surface before the doublet fold (§3)."""
    assert Producer.greek_lemma_repair_target("λέγω", "λάθος", "VERB") == ("λέω", "VERB")


def test_greek_doublet_folds_the_canonical_lemma_and_keeps_the_raw_lemma() -> None:
    """*μιλώ* and *μιλάω* are one word, shown as the dictionary's main headword."""
    text = "μιλώ"
    sentence = _greek_stub_sentence(text, [token("μιλώ", word("μιλώ", "μιλώ", "VERB", None, 0, 4))])

    folded = sentence.tokens[0]
    assert folded.canonical_lemma == "μιλάω"
    assert folded.raw_lemma == "μιλώ", "the raw lemma is preserved"
    assert sentence.text == text, "the source text is never rewritten"


def test_greek_doublet_leaves_a_diglossic_pair_distinct() -> None:
    """*ύδωρ* and *νερό* are two words with their own glosses (ADR 0188 §3)."""
    text = "ύδωρ"
    sentence = _greek_stub_sentence(text, [token("ύδωρ", word("ύδωρ", "ύδωρ", "NOUN", None, 0, 4))])

    assert sentence.tokens[0].canonical_lemma == "ύδωρ"


def test_greek_lemma_repair_gives_an_invented_lemma_its_surface_headword() -> None:
    """*είδα* is lemmatised *έδω*; the table gives it *βλέπω*."""
    text = "είδα"
    sentence = _greek_stub_sentence(text, [token("είδα", word("είδα", "έδω", "VERB", None, 0, 4))])

    repaired = sentence.tokens[0]
    assert repaired.canonical_lemma == "βλέπω"
    assert repaired.raw_lemma == "έδω", "the raw lemma is preserved"
    assert sentence.text == text, "the source text is never rewritten"


def test_greek_lemma_repair_joins_an_inflected_form_to_its_headword() -> None:
    """*βιβλία* is left as its own lemma; the table gives *βιβλίο*."""
    sentence = _greek_stub_sentence(
        "βιβλία", [token("βιβλία", word("βιβλία", "βιβλία", "NOUN", None, 0, 6))]
    )

    assert sentence.tokens[0].canonical_lemma == "βιβλίο"


def test_greek_lemma_repair_follows_a_compositional_passive_to_the_active() -> None:
    sentence = _greek_stub_sentence(
        "πλύθηκα", [token("πλύθηκα", word("πλύθηκα", "πλύω", "VERB", None, 0, 7))]
    )

    assert sentence.tokens[0].canonical_lemma == "πλένω"


def test_greek_lemma_repair_keeps_a_deponents_headword() -> None:
    sentence = _greek_stub_sentence(
        "φοβάσαι", [token("φοβάσαι", word("φοβάσαι", "φοβάζω", "VERB", None, 0, 7))]
    )

    assert sentence.tokens[0].canonical_lemma == "φοβάμαι"


def test_greek_lemma_repair_keeps_a_diminutive_word() -> None:
    """*σπιτάκι* is a diminutive of *σπίτι* and must stay its own word."""
    sentence = _greek_stub_sentence(
        "σπιτάκι", [token("σπιτάκι", word("σπιτάκι", "σπιτάκι", "NOUN", None, 0, 7))]
    )

    assert sentence.tokens[0].canonical_lemma == "σπιτάκι"


def test_greek_lemma_repair_keeps_a_word_with_its_own_sense() -> None:
    sentence = _greek_stub_sentence(
        "γράφω", [token("γράφω", word("γράφω", "γράφω", "VERB", None, 0, 5))]
    )

    assert sentence.tokens[0].canonical_lemma == "γράφω"


def test_greek_lemma_repair_gives_an_invented_lemma_the_surface_headword() -> None:
    """*γιαγί* is invented; the surface *γιαγιά* is itself the dictionary word."""
    sentence = _greek_stub_sentence(
        "γιαγιά", [token("γιαγιά", word("γιαγιά", "γιαγί", "NOUN", None, 0, 6))]
    )

    assert sentence.tokens[0].canonical_lemma == "γιαγιά"
    assert sentence.tokens[0].pos == "NOUN"


def test_greek_lemma_repair_never_takes_a_surface_headword_of_another_upos() -> None:
    """*ίντερνετ* is a NOUN headword, so its ADJ tag gets no surface repair (#3940).

    The corpus token's exact analysis is a reviewed lemma exception instead.
    """
    sentence = _greek_stub_sentence(
        "ίντερνετ", [token("ίντερνετ", word("ίντερνετ", "ίντερνοσ", "ADJ", None, 0, 8))]
    )

    assert sentence.tokens[0].canonical_lemma == "ίντερνοσ"
    assert sentence.tokens[0].pos == "ADJ"


def test_greek_lemma_repair_keeps_an_accent_distinct_word() -> None:
    """*πού* ("where") is a dictionary headword; *που* is a different word."""
    sentence = _greek_stub_sentence("πού", [token("πού", word("πού", "πού", "ADV", None, 0, 3))])

    assert sentence.tokens[0].canonical_lemma == "πού"


def test_greek_lemma_repair_never_takes_a_form_of_another_upos() -> None:
    """The table knows *ήσυχο* only as an ADJ form, so a NOUN tag keeps its lemma.

    The repair maps a form to a headword of the same UPOS (#3940); a mistagged
    corpus token is a reviewed lemma exception instead.
    """
    sentence = _greek_stub_sentence(
        "ήσυχο", [token("ήσυχο", word("ήσυχο", "ήσυχο", "NOUN", None, 0, 5))]
    )

    assert sentence.tokens[0].canonical_lemma == "ήσυχο"
    assert sentence.tokens[0].pos == "NOUN"


def test_greek_lemma_repair_keeps_the_upos_of_a_verb_form_tagged_aux() -> None:
    """*φαίνεσαι* is a VERB row of *φαίνομαι*; an AUX tag is not repaired."""
    sentence = _greek_stub_sentence(
        "φαίνεσαι", [token("φαίνεσαι", word("φαίνεσαι", "φαίνεσαι", "AUX", None, 0, 8))]
    )

    assert sentence.tokens[0].canonical_lemma == "φαίνεσαι"
    assert sentence.tokens[0].pos == "AUX"


def test_greek_lemma_exceptions_repair_the_corpus_tokens_of_another_upos() -> None:
    """The reviewed exceptions give the corpus's mistagged tokens their headword."""
    cases = [
        (
            "Φαίνεσαι",
            "AUX",
            {
                "Aspect": "Imp",
                "Mood": "Ind",
                "Person": "1",
                "VerbForm": "Fin",
                "Voice": "Pass",
                "Tense": "Pres",
                "Number": "Sing",
            },
            ("φαίνομαι", "VERB"),
        ),
        ("ήσυχο", "NOUN", {"Case": "Acc", "Gender": "Neut", "Number": "Sing"}, ("ήσυχοσ", "ADJ")),
        (
            "ίντερνετ",
            "ADJ",
            {"Case": "Nom", "Gender": "Neut", "Degree": "Cmp", "Number": "Sing"},
            ("ίντερνετ", "NOUN"),
        ),
    ]
    for surface, upos, morphology, expected in cases:
        feats = "|".join(f"{key}={value}" for key, value in sorted(morphology.items()))
        sentence = _greek_stub_sentence(
            surface,
            [token(surface, word(surface, surface.lower(), upos, feats, 0, len(surface)))],
        )

        assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == expected


def test_greek_lemma_repair_keeps_a_participle_with_its_verb() -> None:
    """*γραμμένο* is a lexicalised participle (#3952), not the form table's ADJ.

    ADR 0188 §4: a -μένος participle is a Full lemma only from the closed list,
    never from the form table, and no same-UPOS path reaches the ADJ rows.
    """
    sentence = _greek_stub_sentence(
        "γραμμένο", [token("γραμμένο", word("γραμμένο", "γραμμένω", "VERB", None, 0, 8))]
    )

    assert sentence.tokens[0].canonical_lemma == "γραμμένω"
    assert sentence.tokens[0].pos == "VERB"


def test_greek_lemma_repair_never_rewrites_a_proper_name() -> None:
    """There is no Greek NER, so an invented name lemma keeps its identity."""
    sentence = _greek_stub_sentence(
        "Νίκη", [token("Νίκη", word("Νίκη", "νίκησ", "PROPN", None, 0, 4))]
    )

    assert sentence.tokens[0].canonical_lemma == "νίκησ"
    assert sentence.tokens[0].pos == "PROPN"


def _greek_verb(surface: str, lemma: str, voice: str | None, start: int = 0):
    feats = f"Voice={voice}" if voice else None
    return token(surface, word(surface, lemma, "VERB", feats, start, start + len(surface)))


def test_greek_mediopassive_recovers_the_full_lemma_from_a_passive_form() -> None:
    """ADR 0188 §1: *Χάθηκα* is studied as *χάνομαι*, not its active *χάνω*."""
    text = "Χάθηκα"
    sentence = _greek_stub_sentence(text, [_greek_verb("Χάθηκα", "χάνω", "Pass")])

    recovered = sentence.tokens[0]
    assert recovered.canonical_lemma == "χάνομαι"
    assert recovered.pos == "VERB", "the UPOS is not changed"
    assert recovered.raw_lemma == "χάνω", "the raw lemma is preserved"
    assert sentence.text == text, "the source text is never rewritten"


def test_greek_mediopassive_recovers_an_active_tagged_second_person_form() -> None:
    """A second-person *-εσαι* form is tagged active but has mediopassive morphology."""
    cases = [
        ("βρίσκεσαι", "βρίσκω", "βρίσκομαι"),
        ("χάνεσαι", "χάνω", "χάνομαι"),
        ("παντρεύεσαι", "παντρεύω", "παντρεύομαι"),
        ("δυσκολεύεσαι", "δυσκολεύω", "δυσκολεύομαι"),
        ("χαίρεσαι", "χαίρω", "χαίρομαι"),
    ]
    for surface, active, headword in cases:
        sentence = _greek_stub_sentence(surface, [_greek_verb(surface, active, "Act")])
        assert sentence.tokens[0].canonical_lemma == headword, surface


def test_greek_mediopassive_recovers_active_tagged_later_persons_and_imperfects() -> None:
    """The ending read is not restricted to the second person (D6)."""
    cases = [
        ("χάνεται", "χάνω", "χάνομαι"),
        ("βρίσκονται", "βρίσκω", "βρίσκομαι"),
        ("χαιρόμουν", "χαίρω", "χαίρομαι"),
        ("παντρεύονταν", "παντρεύω", "παντρεύομαι"),
    ]
    for surface, active, headword in cases:
        sentence = _greek_stub_sentence(surface, [_greek_verb(surface, active, "Act")])
        assert sentence.tokens[0].canonical_lemma == headword, surface
        assert sentence.tokens[0].pos == "VERB", surface


def test_greek_mediopassive_records_the_recovery_for_measurement() -> None:
    sentence = SimpleNamespace(
        text="Χάθηκα", tokens=[_greek_verb("Χάθηκα", "χάνω", "Pass")], ents=[]
    )
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )
    producer.analyze("Χάθηκα", "el")

    assert producer.greek_mediopassive_repairs() == {
        0: ("Χάθηκα", "χάνω", "χάνω", "VERB", "χάνομαι", "VERB", "voice-passive")
    }


def test_greek_mediopassive_keeps_an_active_use() -> None:
    """*έχασε* is the active verb, so it keeps the active lemma."""
    for surface in ("έχασε", "έχασες"):
        sentence = _greek_stub_sentence(surface, [_greek_verb(surface, "χάνω", "Act")])
        assert sentence.tokens[0].canonical_lemma == "χάνω", surface


def test_greek_mediopassive_keeps_a_compositional_passive() -> None:
    """ADR 0188 §1 excludes *μεταφράζομαι* and *ντύνομαι* as compositional."""
    translated = _greek_stub_sentence(
        "μεταφράστηκε", [_greek_verb("μεταφράστηκε", "μεταφράζω", "Pass")]
    )
    dressed = _greek_stub_sentence("ντύθηκα", [_greek_verb("ντύθηκα", "ντύω", "Pass")])

    assert translated.tokens[0].canonical_lemma == "μεταφράζω"
    assert dressed.tokens[0].canonical_lemma == "ντύνω"


def test_greek_mediopassive_keeps_a_deponents_headword() -> None:
    """*βρίσκεται* is already *βρίσκομαι*; the list is keyed by the active."""
    sentence = _greek_stub_sentence("βρίσκεται", [_greek_verb("βρίσκεται", "βρίσκομαι", "Pass")])

    assert sentence.tokens[0].canonical_lemma == "βρίσκομαι"


def test_greek_mediopassive_is_a_no_op_when_the_form_table_already_recovered_it() -> None:
    """*παντρεύτηκε* reaches *παντρεύομαι* from the form table first."""
    sentence = SimpleNamespace(
        text="παντρεύτηκε",
        tokens=[_greek_verb("παντρεύτηκε", "παντρέπω", "Pass")],
        ents=[],
    )
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )
    produced = producer.analyze("παντρεύτηκε", "el")

    assert produced.sentences[0].tokens[0].canonical_lemma == "παντρεύομαι"
    assert producer.greek_mediopassive_repairs() == {}


def test_greek_mediopassive_never_rewrites_a_proper_name_or_unknown_token() -> None:
    proper = _greek_stub_sentence(
        "Χάνω", [token("Χάνω", word("Χάνω", "χάνω", "PROPN", "Voice=Pass", 0, 4))]
    )
    unknown = _greek_stub_sentence(
        "χάνεσαι", [token("χάνεσαι", word("χάνεσαι", "χάνω", "X", "Voice=Pass", 0, 7))]
    )

    assert proper.tokens[0].canonical_lemma == "χάνω"
    assert unknown.tokens[0].canonical_lemma == "χάνω"


def _greek_mediopassive_document() -> dict:
    return {
        "version": "greek-mediopassive-headwords/1",
        "description": "closing list",
        "source": "dictionary index",
        "headwords": [
            {
                "active": "χάνω",
                "headword": "χάνομαι",
                "headword_glosses": ["to vanish"],
                "active_glosses": ["to lose"],
            }
        ],
    }


def _write_greek_mediopassive_headwords(path: Path, document: dict) -> Path:
    path.write_text(json.dumps(document, ensure_ascii=False), encoding="utf-8")
    return path


def test_greek_mediopassive_loader_accepts_the_committed_shape(tmp_path: Path) -> None:
    path = _write_greek_mediopassive_headwords(
        tmp_path / "greek_mediopassive_headwords.json", _greek_mediopassive_document()
    )

    assert load_greek_mediopassive_headwords(path) == {"χάνω": "χάνομαι"}


def test_greek_mediopassive_loader_accepts_the_committed_list() -> None:
    assert load_greek_mediopassive_headwords() == GREEK_MEDIOPASSIVE_HEADWORDS


def test_greek_mediopassive_headword_evidence_covers_the_closed_list() -> None:
    """Every closed-list entry carries its committed dictionary evidence."""
    evidence_document = json.loads(
        Path(producer_module.__file__)
        .with_name("greek_mediopassive_headwords.json")
        .read_text(encoding="utf-8")
    )
    rows = evidence_document["headwords"]

    assert producer_module.GREEK_MEDIOPASSIVE_HEADWORDS == {
        "βρίσκω": "βρίσκομαι",
        "χάνω": "χάνομαι",
        "παντρεύω": "παντρεύομαι",
        "δυσκολεύω": "δυσκολεύομαι",
        "χαίρω": "χαίρομαι",
    }, "the closed list is exactly the five ADR 0188 §1 seeds"
    assert "μεταφράζομαι" not in producer_module.GREEK_MEDIOPASSIVE_HEADWORDS.values()
    assert "ντύνομαι" not in producer_module.GREEK_MEDIOPASSIVE_HEADWORDS.values()
    assert {row["active"]: row["headword"] for row in rows} == (
        producer_module.GREEK_MEDIOPASSIVE_HEADWORDS
    )
    assert evidence_document["source"]
    assert evidence_document["description"]
    for row in rows:
        assert row["headword_glosses"], row["headword"]
        assert row["active_glosses"], row["headword"]
        assert row["headword_glosses"] != row["active_glosses"], row["headword"]


def test_greek_mediopassive_loader_rejects_a_malformed_document(tmp_path: Path) -> None:
    document = _greek_mediopassive_document()
    cases = [
        ({**document, "version": "greek-mediopassive-headwords/2"}, "version"),
        ({**document, "headwords": []}, "no headwords"),
        (
            {
                **document,
                "headwords": [
                    document["headwords"][0],
                    document["headwords"][0],
                ],
            },
            "duplicate",
        ),
        (
            {
                **document,
                "headwords": [
                    {**document["headwords"][0], "headword": "χάνω"},
                ],
            },
            "headword",
        ),
        (
            {
                **document,
                "headwords": [
                    {**document["headwords"][0], "headword_glosses": []},
                ],
            },
            "glosses",
        ),
        (
            {
                **document,
                "headwords": [
                    {
                        **document["headwords"][0],
                        "active_glosses": ["to vanish"],
                    },
                ],
            },
            "differing",
        ),
        (
            {
                **document,
                "headwords": [
                    {**document["headwords"][0], "active": "Χάνω"},
                ],
            },
            "malformed",
        ),
    ]
    for index, (malformed, message) in enumerate(cases):
        path = _write_greek_mediopassive_headwords(tmp_path / f"{index}.json", malformed)
        with pytest.raises(ValueError, match=message):
            load_greek_mediopassive_headwords(path)


def _greek_participle_document() -> dict:
    return {
        "version": "greek-participle-headwords/1",
        "headwords": [
            {
                "headword": "κουρασμένοσ",
                "upos": "VERB",
                "senses": [{"gloss": "tired, worn out", "tags": ["masculine", "participle"]}],
                "forms": ["κουρασμένη", "κουρασμένοσ"],
            },
            {
                "headword": "αγαπημένοσ",
                "upos": "VERB",
                "senses": [{"gloss": "dear, loved, beloved", "tags": ["masculine", "participle"]}],
                "forms": ["αγαπημένη", "αγαπημένοσ"],
            },
        ],
    }


def _write_greek_participle_headwords(path: Path, document: dict) -> Path:
    path.write_text(json.dumps(document, ensure_ascii=False), encoding="utf-8")
    return path


def test_greek_participle_loader_accepts_the_committed_shape(tmp_path: Path) -> None:
    path = _write_greek_participle_headwords(
        tmp_path / "greek_participle_headwords.json", _greek_participle_document()
    )

    participles = load_greek_participle_headwords(path)

    assert participles.headwords == frozenset({"κουρασμένοσ", "αγαπημένοσ"})
    assert participles.forms["κουρασμένη"] == "κουρασμένοσ"
    assert participles.forms["κουρασμένοσ"] == "κουρασμένοσ"


@pytest.mark.parametrize(
    ("mutation", "message"),
    [
        (lambda document: document.update(version="wrong"), "version"),
        (lambda document: document.update(headwords=[]), "no headwords"),
        (lambda document: document["headwords"].append("κουρασμένοσ"), "malformed"),
        (
            lambda document: document["headwords"][0].update(headword="Κουρασμένοσ"),
            "malformed",
        ),
        (lambda document: document["headwords"][0].update(upos="verb"), "malformed"),
        (lambda document: document["headwords"][0].update(senses=[]), "no senses"),
        (
            lambda document: document["headwords"][0]["senses"][0].update(gloss=""),
            "malformed",
        ),
        (lambda document: document["headwords"][0].update(forms=[]), "no forms"),
        (
            lambda document: document["headwords"][0].update(forms=["κουρασμένη"]),
            "headword",
        ),
        (
            lambda document: document["headwords"][0].update(forms=["κουρασμένη", "Κουρασμένη"]),
            "malformed",
        ),
        (
            lambda document: document["headwords"][1].update(forms=["κουρασμένη", "αγαπημένοσ"]),
            "duplicate",
        ),
    ],
)
def test_greek_participle_loader_rejects_a_malformed_list(
    tmp_path: Path, mutation, message: str
) -> None:
    document = _greek_participle_document()
    mutation(document)
    path = _write_greek_participle_headwords(tmp_path / "greek_participle_headwords.json", document)

    with pytest.raises(ValueError, match=message):
        load_greek_participle_headwords(path)


def _unaccented(value: str) -> str:
    """Return a value without combining marks, for the suffix check."""
    decomposed = unicodedata.normalize("NFD", value)
    return "".join(character for character in decomposed if unicodedata.category(character) != "Mn")


def test_greek_participle_headword_evidence_covers_the_closed_list() -> None:
    """Every committed participle headword carries its dictionary evidence."""
    document = json.loads(
        Path(producer_module.__file__)
        .with_name("greek_participle_headwords.json")
        .read_text(encoding="utf-8")
    )
    records = {row["headword"]: row for row in document["headwords"]}

    assert document["version"] == "greek-participle-headwords/1"
    assert document["source"]
    assert document["dump_date"]
    assert document["wiktextract_commit"]
    assert set(records) == set(producer_module.GREEK_PARTICIPLE_HEADWORDS.headwords)
    assert {form for row in records.values() for form in row["forms"]} == set(
        producer_module.GREEK_PARTICIPLE_HEADWORDS.forms
    )
    for row in records.values():
        assert row["upos"] in producer_module.GREEK_LEMMA_REPAIR_UPOS
        assert row["senses"], row["headword"]
        assert _unaccented(row["headword"]).endswith("μενοσ"), row["headword"]
        assert row["headword"] in row["forms"], row["headword"]
        assert any(
            "participle" in {tag.casefold() for tag in sense["tags"]} for sense in row["senses"]
        ), row["headword"]
        for sense in row["senses"]:
            assert sense["gloss"], row["headword"]
            assert not ({"form-of", "alt-of"} & {tag.casefold() for tag in sense["tags"]})


def test_greek_participle_recovery_gives_a_lexicalised_participle_its_headword() -> None:
    """*κουρασμένος* is lemmatised *κουράζω*; ADR 0188 §4 gives it its headword."""
    text = "κουρασμένος"
    sentence = SimpleNamespace(
        text=text,
        tokens=[
            token(
                "κουρασμένος",
                word(
                    "κουρασμένος",
                    "κουράζω",
                    "VERB",
                    _greek_feats(
                        {
                            "Aspect": "Perf",
                            "Case": "Nom",
                            "Gender": "Masc",
                            "Number": "Sing",
                            "VerbForm": "Part",
                            "Voice": "Pass",
                        }
                    ),
                    0,
                    11,
                ),
            )
        ],
        ents=[],
    )
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )

    artifact = producer.analyze(text, "el")

    repaired = artifact.sentences[0].tokens[0]
    assert repaired.canonical_lemma == "κουρασμένοσ"
    assert repaired.pos == "VERB", "the analyzer's UPOS is kept"
    assert repaired.raw_lemma == "κουράζω", "the raw lemma is preserved"
    assert artifact.sentences[0].text == text, "the source text is never rewritten"
    assert producer.greek_participle_repairs() == {
        0: ("κουρασμένος", "κουράζω", "κουράζω", "VERB", "κουρασμένοσ", "VERB")
    }


def test_greek_participle_recovery_joins_an_inflected_form_to_its_headword() -> None:
    """*αγαπημένη* and *παντρεμένη* reach the masculine headword as the dictionary does."""
    for surface, lemma, expected in (
        ("αγαπημένη", "αγαπημένομαι", "αγαπημένοσ"),
        ("παντρεμένη", "παντρέω", "παντρεμένοσ"),
    ):
        sentence = _greek_stub_sentence(
            surface, [token(surface, word(surface, lemma, "VERB", None, 0, len(surface)))]
        )

        assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == (expected, "VERB")


def test_greek_participle_recovery_keeps_the_upos_of_an_adjective_tag() -> None:
    """The analyzer's ADJ survives; the list only rewrites the canonical lemma."""
    sentence = _greek_stub_sentence(
        "κουρασμένος",
        [token("κουρασμένος", word("κουρασμένος", "κουράζω", "ADJ", None, 0, 11))],
    )

    assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == (
        "κουρασμένοσ",
        "ADJ",
    )


def test_greek_participle_recovery_keeps_a_form_of_participle_with_its_verb() -> None:
    """*μορφωμένο* is only a verb form in the dictionary, so it stays *μορφώνω*."""
    sentence = _greek_stub_sentence(
        "μορφωμένο", [token("μορφωμένο", word("μορφωμένο", "μορφώνω", "VERB", None, 0, 8))]
    )

    assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == ("μορφώνω", "VERB")


def test_greek_participle_recovery_keeps_a_noun_homograph() -> None:
    """A noun with its own dictionary headword keeps that noun identity."""
    sentence = _greek_stub_sentence(
        "αγαπημένη", [token("αγαπημένη", word("αγαπημένη", "αγαπημένη", "NOUN", None, 0, 9))]
    )

    assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == (
        "αγαπημένη",
        "NOUN",
    )


def test_greek_participle_recovery_never_rewrites_a_proper_name() -> None:
    sentence = _greek_stub_sentence(
        "Κουρασμένος",
        [token("Κουρασμένος", word("Κουρασμένος", "κουράζω", "PROPN", None, 0, 11))],
    )

    assert sentence.tokens[0].canonical_lemma == "κουράζω"


def test_greek_lemma_exception_supersedes_a_participle_recovery(monkeypatch) -> None:
    """A reviewed lemma exception still wins, and the superseded row is dropped."""
    text = "κουρασμένος"
    sentence = SimpleNamespace(
        text=text,
        tokens=[
            token("κουρασμένος", word("κουρασμένος", "κουράζω", "VERB", None, 0, 11)),
        ],
        ents=[],
    )
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )
    monkeypatch.setitem(
        producer_module.GREEK_LEMMA_EXCEPTIONS,
        ("κουρασμένοσ", "VERB", ()),
        ("κουράζω", "VERB"),
    )

    artifact = producer.analyze(text, "el")

    assert artifact.sentences[0].tokens[0].canonical_lemma == "κουράζω"
    assert producer.greek_participle_repairs() == {}


def _greek_feats(morphology: dict[str, str]) -> str | None:
    return "|".join(f"{key}={value}" for key, value in morphology.items()) or None


def _greek_lemma_exception_document() -> dict:
    return {
        "version": 1,
        "exceptions": [
            {
                "surface": "ήπιε",
                "upos": "VERB",
                "morphology": {"Aspect": "Perf"},
                "lemma": "πίνω",
            }
        ],
    }


def _write_greek_lemma_exceptions(path: Path, document: dict) -> Path:
    path.write_text(json.dumps(document, ensure_ascii=False), encoding="utf-8")
    return path


def test_greek_lemma_exception_loader_accepts_the_committed_shape(tmp_path: Path) -> None:
    path = _write_greek_lemma_exceptions(
        tmp_path / "greek_lemma_exceptions.json", _greek_lemma_exception_document()
    )

    exceptions = load_greek_lemma_exceptions(path)

    assert exceptions[("ήπιε", "VERB", (("Aspect", "Perf"),))] == ("πίνω", "VERB")


def test_greek_lemma_exception_loader_accepts_the_committed_table() -> None:
    exceptions = load_greek_lemma_exceptions()
    morphology = tuple(
        sorted(
            {
                "Aspect": "Perf",
                "Mood": "Ind",
                "Person": "3",
                "VerbForm": "Fin",
                "Voice": "Act",
                "Tense": "Past",
                "Number": "Sing",
            }.items()
        )
    )

    assert exceptions[("ήπιε", "VERB", morphology)][0] == "πίνω"


def test_greek_lemma_exception_loader_rejects_an_empty_table(tmp_path: Path) -> None:
    document = _greek_lemma_exception_document()
    document["exceptions"] = []
    path = _write_greek_lemma_exceptions(tmp_path / "greek_lemma_exceptions.json", document)

    with pytest.raises(ValueError, match="no exceptions"):
        load_greek_lemma_exceptions(path)


def test_greek_lemma_exception_loader_rejects_an_unknown_version(tmp_path: Path) -> None:
    document = _greek_lemma_exception_document()
    document["version"] = 2
    path = _write_greek_lemma_exceptions(tmp_path / "greek_lemma_exceptions.json", document)

    with pytest.raises(ValueError, match="no version 1"):
        load_greek_lemma_exceptions(path)


def test_greek_lemma_exception_loader_rejects_a_non_object_record(tmp_path: Path) -> None:
    document = _greek_lemma_exception_document()
    document["exceptions"] = ["ήπιε"]
    path = _write_greek_lemma_exceptions(tmp_path / "greek_lemma_exceptions.json", document)

    with pytest.raises(ValueError, match="malformed Greek lemma exception"):
        load_greek_lemma_exceptions(path)


def test_greek_lemma_exception_loader_rejects_a_duplicate_key(tmp_path: Path) -> None:
    document = _greek_lemma_exception_document()
    document["exceptions"].append(dict(document["exceptions"][0]))
    path = _write_greek_lemma_exceptions(tmp_path / "greek_lemma_exceptions.json", document)

    with pytest.raises(ValueError, match="duplicate Greek lemma exception"):
        load_greek_lemma_exceptions(path)


def test_greek_lemma_exception_loader_rejects_a_malformed_morphology(tmp_path: Path) -> None:
    document = _greek_lemma_exception_document()
    document["exceptions"][0]["morphology"] = ["Aspect=Perf"]
    path = _write_greek_lemma_exceptions(tmp_path / "greek_lemma_exceptions.json", document)

    with pytest.raises(ValueError, match="malformed Greek lemma exception"):
        load_greek_lemma_exceptions(path)


def test_greek_lemma_exception_loader_rejects_an_out_of_set_upos(tmp_path: Path) -> None:
    document = _greek_lemma_exception_document()
    document["exceptions"][0]["upos"] = "VERBAL"
    path = _write_greek_lemma_exceptions(tmp_path / "greek_lemma_exceptions.json", document)

    with pytest.raises(ValueError, match="malformed Greek lemma exception"):
        load_greek_lemma_exceptions(path)


def test_greek_lemma_exception_loader_rejects_an_out_of_set_target_upos(
    tmp_path: Path,
) -> None:
    document = _greek_lemma_exception_document()
    document["exceptions"][0]["target_upos"] = "VERBAL"
    path = _write_greek_lemma_exceptions(tmp_path / "greek_lemma_exceptions.json", document)

    with pytest.raises(ValueError, match="malformed Greek lemma exception"):
        load_greek_lemma_exceptions(path)


def test_greek_lemma_exception_repairs_a_wrong_real_headword() -> None:
    """*ήπιε* is lemmatised *θέτω*; the reviewed exception gives it *πίνω*."""
    text = "ήπιε"
    sentence = _greek_stub_sentence(
        text,
        [
            token(
                "ήπιε",
                word(
                    "ήπιε",
                    "θέτω",
                    "VERB",
                    "Aspect=Perf|Mood=Ind|Person=3|VerbForm=Fin|Voice=Act|Tense=Past|Number=Sing",
                    0,
                    4,
                ),
            )
        ],
    )

    repaired = sentence.tokens[0]
    assert repaired.canonical_lemma == "πίνω"
    assert repaired.pos == "VERB"
    assert repaired.raw_lemma == "θέτω", "the raw lemma is preserved"
    assert sentence.text == text, "the source text is never rewritten"


def test_greek_lemma_exception_requires_the_reviewed_morphology() -> None:
    """The same surface and UPOS with another FEATS keeps the analyzer lemma."""
    sentence = _greek_stub_sentence(
        "ήπιε",
        [
            token(
                "ήπιε",
                word(
                    "ήπιε",
                    "θέτω",
                    "VERB",
                    "Aspect=Imp|Mood=Ind|Person=3|VerbForm=Fin|Voice=Act|Tense=Pres|Number=Sing",
                    0,
                    4,
                ),
            )
        ],
    )

    assert sentence.tokens[0].canonical_lemma == "θέτω"


def test_greek_lemma_exception_requires_the_reviewed_upos() -> None:
    sentence = _greek_stub_sentence(
        "ήπιε",
        [
            token(
                "ήπιε",
                word(
                    "ήπιε",
                    "θέτω",
                    "NOUN",
                    "Aspect=Perf|Mood=Ind|Person=3|VerbForm=Fin|Voice=Act|Tense=Past|Number=Sing",
                    0,
                    4,
                ),
            )
        ],
    )

    assert sentence.tokens[0].canonical_lemma == "θέτω"
    assert sentence.tokens[0].pos == "NOUN"


def test_greek_lemma_exception_moves_a_wrong_upos() -> None:
    """*απόψε* is tagged NOUN; the reviewed exception makes it the adverb."""
    sentence = _greek_stub_sentence(
        "απόψε",
        [
            token(
                "απόψε",
                word("απόψε", "άποψη", "NOUN", "Case=Nom|Gender=Fem|Number=Sing", 0, 5),
            )
        ],
    )

    repaired = sentence.tokens[0]
    assert repaired.canonical_lemma == "απόψε"
    assert repaired.pos == "ADV"


def test_greek_lemma_exception_repairs_an_elided_form() -> None:
    """*'ρθω* keeps an invented lemma; the exception gives it *έρχομαι*."""
    sentence = _greek_stub_sentence(
        "'ρθω",
        [
            token(
                "'ρθω",
                word(
                    "'ρθω",
                    "'ρθω",
                    "VERB",
                    "Aspect=Perf|Mood=Ind|Person=1|Number=Sing|VerbForm=Fin|Voice=Act",
                    0,
                    4,
                ),
            )
        ],
    )

    assert sentence.tokens[0].canonical_lemma == "έρχομαι"


def test_greek_lemma_exception_repairs_the_verb_behind_an_aphaeretic_form() -> None:
    """*φέρ'* is tagged ADP; the reviewed exception restores the verb *φέρνω*."""
    sentence = _greek_stub_sentence(
        "φέρ'", [token("φέρ'", word("φέρ'", "φέρ'", "ADP", None, 0, 4))]
    )

    repaired = sentence.tokens[0]
    assert repaired.canonical_lemma == "φέρνω"
    assert repaired.pos == "VERB"


@pytest.mark.parametrize("analyzer_lemma", ["λέγοντάς", "λέγοντας"])
def test_greek_lemma_exception_repairs_a_reviewed_gerund(analyzer_lemma: str) -> None:
    """*Λέγοντάς* is the gerund of *λέγω*, whose dictionary headword is *λέω*.

    The pinned pipeline tags the token ADV with the raw lemma *λέγοντάς*. The
    exception keys on the written surface, so it still fires after #3939 drops
    the enclitic accent from the lemma (*λέγοντας*).
    """
    sentence = _greek_stub_sentence(
        "Λέγοντάς",
        [token("Λέγοντάς", word("Λέγοντάς", analyzer_lemma, "ADV", None, 0, 8))],
    )

    repaired = sentence.tokens[0]
    assert repaired.canonical_lemma == "λέω"
    assert repaired.pos == "VERB"


def test_greek_lemma_exception_runs_after_the_form_table_and_wins(monkeypatch) -> None:
    """A reviewed exception supersedes a form-table repair of the same token.

    The exception keys on the analyzer's UPOS captured before the form table,
    so a repair that also moved the UPOS cannot hide the reviewed exception.
    """
    repair = producer_module.GreekLemmaRepair(
        forms={("σfoo", "VERB"): ("πηγαίνω", "NOUN")},
        headwords=frozenset({("πηγαίνω", "NOUN"), ("φέρνω", "VERB")}),
        headword_lemmas=frozenset({"πηγαίνω", "φέρνω"}),
        surface_headwords={},
    )
    monkeypatch.setattr(producer_module, "GREEK_LEMMA_REPAIR", repair)
    monkeypatch.setitem(
        producer_module.GREEK_LEMMA_EXCEPTIONS, ("σfoo", "VERB", ()), ("φέρνω", "VERB")
    )

    sentence = _greek_stub_sentence(
        "σfoo", [token("σfoo", word("σfoo", "invented", "VERB", None, 0, 4))]
    )

    assert sentence.tokens[0].canonical_lemma == "φέρνω"
    assert sentence.tokens[0].pos == "VERB"


def test_greek_lemma_exception_drops_the_superseded_form_table_measurement(
    monkeypatch,
) -> None:
    """A repair an exception overrides is not credited to the form table."""
    repair = producer_module.GreekLemmaRepair(
        forms={("σfoo", "VERB"): ("πηγαίνω", "VERB")},
        headwords=frozenset({("πηγαίνω", "VERB"), ("φέρνω", "VERB")}),
        headword_lemmas=frozenset({"πηγαίνω", "φέρνω"}),
        surface_headwords={},
    )
    monkeypatch.setattr(producer_module, "GREEK_LEMMA_REPAIR", repair)
    monkeypatch.setitem(
        producer_module.GREEK_LEMMA_EXCEPTIONS, ("σfoo", "VERB", ()), ("φέρνω", "VERB")
    )
    text = "σfoo"
    sentence = SimpleNamespace(
        text=text, tokens=[token(text, word(text, "invented", "VERB", None, 0, len(text)))]
    )
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )

    corpus = producer.analyze(text, "el")

    assert corpus.sentences[0].tokens[0].canonical_lemma == "φέρνω"
    assert producer.greek_lemma_repairs() == {}


def test_greek_lemma_exceptions_apply_every_reviewed_record() -> None:
    """Every committed record repairs the analyzed key it was reviewed for."""
    for (surface, upos, morphology), (
        lemma,
        target_upos,
    ) in producer_module.GREEK_LEMMA_EXCEPTIONS.items():
        sentence = _greek_stub_sentence(
            surface,
            [
                token(
                    surface,
                    word(
                        surface, "invented", upos, _greek_feats(dict(morphology)), 0, len(surface)
                    ),
                )
            ],
        )
        repaired = sentence.tokens[0]
        assert repaired.canonical_lemma == lemma, (surface, upos, morphology)
        assert repaired.pos == target_upos, (surface, upos, morphology)


def test_greek_lemma_exception_keeps_accent_and_diaeresis_distinctions() -> None:
    """An accentless homograph and a diaeresis word are never folded or matched."""
    accentless = _greek_stub_sentence(
        "φιλε",
        [
            token(
                "φιλε",
                word(
                    "φιλε",
                    "φιλε",
                    "VERB",
                    "Aspect=Imp|Mood=Ind|Person=1|VerbForm=Fin|Voice=Act|Tense=Pres|Number=Sing",
                    0,
                    4,
                ),
            )
        ],
    )
    diaeresis = _greek_stub_sentence(
        "προϊόν",
        [
            token(
                "προϊόν", word("προϊόν", "προϊόν", "NOUN", "Case=Acc|Gender=Neut|Number=Sing", 0, 6)
            )
        ],
    )

    assert accentless.tokens[0].canonical_lemma == "φιλε"
    assert diaeresis.tokens[0].canonical_lemma == "προϊόν"


@pytest.mark.parametrize(
    ("surface", "lemma", "upos", "expected_lemma"),
    [
        ("αυτοκίνητό", "αυτοκίνητό", "NOUN", "αυτοκίνητο"),
        ("δάσκαλός", "δάσκαλόσ", "NOUN", "δάσκαλοσ"),
        ("όμορφό", "όμορφόσ", "ADJ", "όμορφοσ"),
    ],
)
def test_greek_enclitic_accent_is_dropped_from_nouns_and_adjectives(
    surface: str, lemma: str, upos: str, expected_lemma: str
) -> None:
    """*αυτοκίνητό*, *δάσκαλός* and *όμορφό* keep one identity, not two."""
    sentence = _greek_stub_sentence(
        surface, [token(surface, word(surface, lemma, upos, None, 0, len(surface)))]
    )

    repaired = sentence.tokens[0]
    assert repaired.canonical_lemma == expected_lemma
    assert repaired.raw_lemma == lemma, "the raw lemma is preserved"
    assert sentence.text == surface, "the source text is never rewritten"


def test_greek_enclitic_accent_drop_feeds_the_reviewed_gerund_exception() -> None:
    """*Λέγοντάς* loses its enclitic accent; the reviewed exception gives *λέω*.

    The form table has no *λέγοντας* row, so the de-accented gerund is repaired
    by the committed lemma-exception table (#3941).
    """
    sentence = _greek_stub_sentence(
        "Λέγοντάς", [token("Λέγοντάς", word("Λέγοντάς", "λέγοντάς", "ADV", None, 0, 8))]
    )

    repaired = sentence.tokens[0]
    assert repaired.canonical_lemma == "λέω"
    assert repaired.pos == "VERB"
    assert repaired.raw_lemma == "λέγοντάς"


def test_greek_enclitic_accent_recovers_a_gerunds_verb_from_the_form_table() -> None:
    """*Ακούγοντάς* is the gerund of *ακούω*, which the form table knows as a VERB."""
    sentence = _greek_stub_sentence(
        "Ακούγοντάς", [token("Ακούγοντάς", word("Ακούγοντάς", "ακούγοντάς", "VERB", None, 0, 10))]
    )

    repaired = sentence.tokens[0]
    assert repaired.canonical_lemma == "ακούω"
    assert repaired.pos == "VERB"
    assert repaired.raw_lemma == "ακούγοντάς", "the raw lemma is preserved"


def test_greek_enclitic_accent_records_the_form_table_repair_for_measurement() -> None:
    """The precision tooling sees a gerund recovered through the form table."""
    text = "Ακούγοντάς"
    sentence = SimpleNamespace(
        text=text,
        tokens=[token(text, word(text, "ακούγοντάς", "VERB", None, 0, len(text)))],
    )
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )

    producer.analyze(text, "el")

    assert producer.greek_lemma_repairs() == {
        0: ("Ακούγοντάς", "ακούγοντάς", "ακούγοντάσ", "VERB", "ακούω", "VERB")
    }


@pytest.mark.parametrize(
    ("surface", "upos"),
    [
        ("αυτοκίνητο", "NOUN"),
        ("λέγοντας", "ADV"),
        ("πού", "ADV"),
        ("πώς", "ADV"),
        ("προϊόν", "NOUN"),
        ("γαϊδούρί", "NOUN"),
    ],
)
def test_greek_enclitic_accent_leaves_one_accent_diaeresis_and_pairs_unchanged(
    surface: str, upos: str
) -> None:
    """A one-accent, diaeresis or accent-distinct word keeps its identity."""
    sentence = _greek_stub_sentence(
        surface, [token(surface, word(surface, surface, upos, None, 0, len(surface)))]
    )

    assert sentence.tokens[0].canonical_lemma == producer_module.canonical_lemma("el", surface)
    assert sentence.tokens[0].raw_lemma == surface


@pytest.mark.parametrize(
    ("surface", "raw_lemma", "upos", "feats", "lemma", "pos"),
    [
        ("fiche", "fiche", "VERB", "Mood=Ind|VerbForm=Fin", "ficher", "VERB"),
        ("fous", "fou", "VERB", "Mood=Ind|VerbForm=Fin", "foutre", "VERB"),
        ("tue", "tuer", "VERB", "Number=Sing|VerbForm=Part", "taire", "VERB"),
        ("crû", "croire", "VERB", "Gender=Masc|VerbForm=Part", "croître", "VERB"),
        ("paissaient", "paisser", "VERB", "Mood=Ind|VerbForm=Fin", "paître", "VERB"),
        ("prud'hommes", "prud'home", "NOUN", "Number=Plur", "prud'homme", "NOUN"),
        ("clous", "clous", "NOUN", "Number=Plur", "clou", "NOUN"),
    ],
)
def test_french_lemma_exceptions_repair_the_reviewed_analyzer_errors(  # noqa: PLR0913
    surface: str, raw_lemma: str, upos: str, feats: str, lemma: str, pos: str
) -> None:
    """A reviewed surface, UPOS and morphology takes its reviewed lemma and UPOS."""
    tokens = [token(surface, word(surface, raw_lemma, upos, feats, 0, len(surface), id=1))]

    sentence = _french_stub_sentence(surface, tokens)

    observed = sentence.tokens[0]
    assert (observed.raw_lemma, observed.canonical_lemma, observed.pos) == (raw_lemma, lemma, pos)


def test_french_semblant_under_faire_is_the_reviewed_noun() -> None:
    """*faire semblant* retags the noun when its head is the reviewed *faire*."""
    text = "fait semblant"
    tokens = [
        token("fait", word("fait", "faire", "VERB", "VerbForm=Part", 0, 4, id=1)),
        token(
            "semblant",
            word(
                "semblant",
                "sembler",
                "VERB",
                "VerbForm=Inf",
                5,
                13,
                id=2,
                head=1,
                deprel="obj",
            ),
        ),
    ]

    sentence = _french_stub_sentence(text, tokens)

    observed = sentence.tokens[1]
    assert (observed.raw_lemma, observed.canonical_lemma, observed.pos) == (
        "sembler",
        "semblant",
        "NOUN",
    )


def test_french_semblant_outside_faire_keeps_its_analysis() -> None:
    """A participle of *sembler* not headed by *faire* keeps the analyzer's lemma and UPOS."""
    text = "semblant dire"
    tokens = [
        token(
            "semblant",
            word(
                "semblant",
                "sembler",
                "VERB",
                "VerbForm=Inf",
                0,
                8,
                id=1,
                head=2,
                deprel="advcl",
            ),
        ),
        token("dire", word("dire", "dire", "VERB", "VerbForm=Inf", 9, 13, id=2)),
    ]

    sentence = _french_stub_sentence(text, tokens)

    observed = sentence.tokens[0]
    assert (observed.canonical_lemma, observed.pos) == ("sembler", "VERB")


def test_french_semblant_under_faire_needs_the_reviewed_relation() -> None:
    """A *faire* head through another relation keeps the participle's analysis."""
    text = "fait semblant"
    tokens = [
        token("fait", word("fait", "faire", "VERB", "VerbForm=Part", 0, 4, id=1)),
        token(
            "semblant",
            word(
                "semblant",
                "sembler",
                "VERB",
                "VerbForm=Inf",
                5,
                13,
                id=2,
                head=1,
                deprel="advcl",
            ),
        ),
    ]

    sentence = _french_stub_sentence(text, tokens)

    observed = sentence.tokens[1]
    assert (observed.canonical_lemma, observed.pos) == ("sembler", "VERB")


@pytest.mark.parametrize(
    ("surface", "raw_lemma", "upos", "feats"),
    [
        ("tue", "tuer", "VERB", "Mood=Sub|VerbForm=Fin"),
        ("tue", "tuer", "NOUN", "Number=Sing"),
        ("crû", "croire", "VERB", "Mood=Ind|VerbForm=Fin"),
        ("clous", "clous", "ADJ", "Number=Plur"),
        ("fiche", "fiche", "NOUN", "Number=Sing"),
    ],
)
def test_french_lemma_exception_requires_the_reviewed_upos_and_morphology(
    surface: str, raw_lemma: str, upos: str, feats: str
) -> None:
    """The same surface with a different UPOS or feature keeps the analyzer's lemma."""
    tokens = [token(surface, word(surface, raw_lemma, upos, feats, 0, len(surface), id=1))]

    sentence = _french_stub_sentence(surface, tokens)

    assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == (raw_lemma, upos)


def test_french_lemma_exceptions_leave_the_negative_controls_alone() -> None:
    """*tué* (from *tuer*) and *cru* (from *croire*) are not reviewed errors."""
    text = "tué cru"
    tokens = [
        token("tué", word("tué", "tuer", "VERB", "Gender=Masc|VerbForm=Part", 0, 3, id=1)),
        token(
            "cru",
            word("cru", "croire", "VERB", "Gender=Masc|VerbForm=Part", 4, 7, id=2, head=1),
        ),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [(token.canonical_lemma, token.pos) for token in sentence.tokens] == [
        ("tuer", "VERB"),
        ("croire", "VERB"),
    ]


def test_french_lemma_exceptions_run_after_the_token_lemma_is_built(monkeypatch) -> None:
    """The exception step sees the analyzer's canonical lemma, so it runs last."""
    seen: list[tuple[str, str]] = []
    original = producer_module.Producer._apply_french_lemma_exceptions

    def spy(cls, tokens):
        seen.extend((token.surface, token.canonical_lemma) for token in tokens)
        original(tokens)

    monkeypatch.setattr(
        producer_module.Producer, "_apply_french_lemma_exceptions", classmethod(spy)
    )
    tokens = [token("fiche", word("fiche", "fiche", "VERB", "VerbForm=Fin", 0, 5, id=1))]

    sentence = _french_stub_sentence("fiche", tokens)

    assert seen == [("fiche", "fiche")]
    assert sentence.tokens[0].canonical_lemma == "ficher"


def test_french_lemma_exceptions_apply_before_canonicalization(monkeypatch) -> None:
    """The reviewed lemma is canonicalized after the lookup (*Ficher* -> *ficher*)."""
    monkeypatch.setitem(
        producer_module.FRENCH_LEMMA_EXCEPTIONS,
        ("fiche", "ADJ", ()),
        FrenchLemmaException("Ficher"),
    )
    tokens = [token("fiche", word("fiche", "fiche", "ADJ", None, 0, 5, id=1))]

    sentence = _french_stub_sentence("fiche", tokens)

    assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == ("ficher", "ADJ")


def test_french_study_frequency_rejects_an_empty_table(tmp_path: Path, monkeypatch) -> None:
    empty = tmp_path / "fr.txt"
    empty.write_text("", encoding="utf-8")
    monkeypatch.setattr(producer_module, "_french_study_frequency_path", lambda: empty)
    producer_module.french_study_frequency.cache_clear()
    try:
        with pytest.raises(ValueError, match="Study frequency table is empty"):
            producer_module.french_study_frequency()
    finally:
        producer_module.french_study_frequency.cache_clear()


def test_french_lemma_exception_loader_rejects_an_empty_table(tmp_path: Path) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(json.dumps({"exceptions": []}), encoding="utf-8")

    with pytest.raises(ValueError, match="no exceptions"):
        load_french_lemma_exceptions(path)


def test_french_lemma_exception_loader_rejects_a_non_object_record(tmp_path: Path) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(json.dumps({"exceptions": ["fiche"]}), encoding="utf-8")

    with pytest.raises(ValueError, match="malformed French lemma exception"):
        load_french_lemma_exceptions(path)


def test_french_lemma_exception_loader_rejects_a_duplicate_key(tmp_path: Path) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(
        json.dumps(
            {
                "exceptions": [
                    {"surface": "fiche", "upos": "VERB", "lemma": "ficher"},
                    {"surface": "Fiche", "upos": "VERB", "lemma": "ficher"},
                ]
            }
        ),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="duplicate French lemma exception"):
        load_french_lemma_exceptions(path)


def test_french_lemma_exception_loader_rejects_a_malformed_key(tmp_path: Path) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(
        json.dumps({"exceptions": [{"surface": "fiche", "upos": "verb", "lemma": "ficher"}]}),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="malformed French lemma exception"):
        load_french_lemma_exceptions(path)


def test_french_lemma_exception_loader_rejects_a_malformed_morphology(tmp_path: Path) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(
        json.dumps(
            {
                "exceptions": [
                    {
                        "surface": "fiche",
                        "upos": "VERB",
                        "morphology": "VerbForm=Fin",
                        "lemma": "ficher",
                    }
                ]
            }
        ),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="malformed French lemma exception"):
        load_french_lemma_exceptions(path)


def test_french_lemma_exception_loader_rejects_a_malformed_target_upos(tmp_path: Path) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(
        json.dumps(
            {
                "exceptions": [
                    {"surface": "semblant", "upos": "VERB", "lemma": "semblant", "pos": "noun"}
                ]
            }
        ),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="malformed French lemma exception"):
        load_french_lemma_exceptions(path)


def test_french_lemma_exception_loader_rejects_a_target_outside_the_frequency_table(
    tmp_path: Path,
) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(
        json.dumps({"exceptions": [{"surface": "qwxzalo", "upos": "VERB", "lemma": "qwxzare"}]}),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="not in the Study frequency table"):
        load_french_lemma_exceptions(path)


def test_french_lemma_exception_loader_reads_morphology_target_upos_and_head(
    tmp_path: Path,
) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(
        json.dumps(
            {
                "exceptions": [
                    {
                        "surface": "Semblant",
                        "upos": "VERB",
                        "morphology": {"VerbForm": "Inf"},
                        "lemma": "semblant",
                        "pos": "NOUN",
                        "head": {"lemma": "faire", "dependencies": ["obj", "xcomp"]},
                    }
                ]
            }
        ),
        encoding="utf-8",
    )

    assert load_french_lemma_exceptions(path) == {
        ("semblant", "VERB", (("VerbForm", "Inf"),)): FrenchLemmaException(
            lemma="semblant",
            target_upos="NOUN",
            head_lemma="faire",
            head_dependencies=frozenset({"obj", "xcomp"}),
        )
    }


@pytest.mark.parametrize(
    "head",
    [
        "faire",
        {"lemma": "faire"},
        {"lemma": "faire", "dependencies": []},
        {"lemma": "", "dependencies": ["obj"]},
        {"dependencies": ["obj"]},
        {"lemma": "faire", "dependencies": ["obj", ""]},
    ],
)
def test_french_lemma_exception_loader_rejects_a_malformed_head(
    tmp_path: Path, head: object
) -> None:
    path = tmp_path / "french_lemma_exceptions.json"
    path.write_text(
        json.dumps(
            {
                "exceptions": [
                    {
                        "surface": "semblant",
                        "upos": "VERB",
                        "morphology": {"VerbForm": "Inf"},
                        "lemma": "semblant",
                        "pos": "NOUN",
                        "head": head,
                    }
                ]
            }
        ),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="malformed French lemma exception"):
        load_french_lemma_exceptions(path)


def test_italian_person_entity_does_not_cover_a_recovered_verb() -> None:
    """*Dimostramelo* is a verb, so the model's person tag on it is dropped."""
    text = "Dimostramelo."
    tokens = [
        token("Dimostramelo", word("Dimostramelo", "dimostramelale", "VERB", None, 0, 12, id=1)),
        token(".", word(".", ".", "PUNCT", None, 12, 13, id=2, head=1, deprel="punct")),
    ]
    entity = SimpleNamespace(type="PER", start_char=0, end_char=12)
    sentence = _italian_stub_sentence(text, tokens, ents=[entity])

    assert sentence.tokens[0].canonical_lemma == "dimostrare"
    assert sentence.tokens[0].pos == "VERB"
    assert list(sentence.named_entities) == []

    # A place name is not a clitic verb and survives the mapping.
    place = SimpleNamespace(type="LOC", start_char=0, end_char=12)
    sentinel = [
        token("Dimostramelo", word("Dimostramelo", "dimostramelale", "VERB", None, 0, 12, id=1)),
        token(".", word(".", ".", "PUNCT", None, 12, 13, id=2, head=1, deprel="punct")),
    ]
    kept = _italian_stub_sentence(text, sentinel, ents=[place])
    assert [(entity.type, entity.first_word_ordinal) for entity in kept.named_entities] == [
        ("place", 0)
    ]


def test_italian_rejoins_an_unreviewed_multiword_split() -> None:
    """An analyzer split that is neither a contraction nor a clitic is one word."""
    text = "Il pane."
    tokens = [
        token("Il", word("Il", "il", "DET", None, 0, 2, id=1, head=2, deprel="det")),
        token(
            "pane",
            word("pa", "pa", "NOUN", None, 3, 7, id=2, head=0),
            word("ne", "ne", "PRON", None, 3, 7, id=3, head=2, deprel="obj"),
        ),
        token(".", word(".", ".", "PUNCT", None, 7, 8, id=4, head=2, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == ["Il", "pane", "."]
    assert sentence.tokens[1].canonical_lemma == "pane"
    assert sentence.multiword_tokens == []


def test_greek_linguistic_regression_fixture() -> None:
    """Lock the normalized contract to representative Greek Stanza output."""
    first = "ΣΤΟ σπίτι ο Νίκος διαβάζει ιστορίες."
    second = "Οι φίλοι επιστρέφουν στην πλατεία, ενώ ο ΚΟΣΜΟΣ γελά."
    text = first + " " + second
    sentences = [
        SimpleNamespace(
            text=first,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("σε", "σε", "ADP", None, 0, 3, id=1, head=3, deprel="case"),
                        word(
                            "το",
                            "ο",
                            "DET",
                            "Case=Acc|Gender=Neut|Number=Sing|PronType=Art",
                            0,
                            3,
                            id=2,
                            head=3,
                            deprel="det",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "σπίτι",
                            "σπίτι",
                            "NOUN",
                            "Case=Acc|Gender=Neut|Number=Sing",
                            4,
                            9,
                            id=3,
                            head=6,
                            deprel="nsubj",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "ο",
                            "ο",
                            "DET",
                            "Case=Nom|Gender=Masc|Number=Sing|PronType=Art",
                            10,
                            11,
                            id=4,
                            head=5,
                            deprel="det",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Νίκος",
                            "Νίκος",
                            "PROPN",
                            "Case=Nom|Gender=Masc|Number=Sing",
                            12,
                            17,
                            id=5,
                            head=6,
                            deprel="nsubj",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "διαβάζει",
                            "διαβάζω",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                            18,
                            26,
                            id=6,
                            head=0,
                            deprel="root",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "ιστορίες",
                            "ιστορία",
                            "NOUN",
                            "Case=Acc|Gender=Fem|Number=Plur",
                            27,
                            35,
                            id=7,
                            head=6,
                            deprel="obj",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 35, 36, id=8, head=6, deprel="punct")]
                ),
            ],
        ),
        SimpleNamespace(
            text=second,
            tokens=[
                SimpleNamespace(
                    words=[
                        word(
                            "Οι",
                            "ο",
                            "DET",
                            "Case=Nom|Gender=Masc|Number=Plur|PronType=Art",
                            37,
                            39,
                            id=1,
                            head=2,
                            deprel="det",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "φίλοι",
                            "φίλος",
                            "NOUN",
                            "Case=Nom|Gender=Masc|Number=Plur",
                            40,
                            45,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "επιστρέφουν",
                            "επιστρέφω",
                            "VERB",
                            "Mood=Ind|Number=Plur|Person=3|Tense=Pres|VerbForm=Fin",
                            46,
                            57,
                            id=3,
                            head=0,
                            deprel="root",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("σε", "σε", "ADP", None, 58, 62, id=4, head=6, deprel="case"),
                        word(
                            "την",
                            "ο",
                            "DET",
                            "Case=Acc|Gender=Fem|Number=Sing|PronType=Art",
                            58,
                            62,
                            id=5,
                            head=6,
                            deprel="det",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "πλατεία",
                            "πλατεία",
                            "NOUN",
                            "Case=Acc|Gender=Fem|Number=Sing",
                            63,
                            70,
                            id=6,
                            head=3,
                            deprel="obl",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word(",", ",", "PUNCT", None, 70, 71, id=7, head=3, deprel="punct")]
                ),
                SimpleNamespace(
                    words=[word("ενώ", "ενώ", "SCONJ", None, 72, 75, id=8, head=3, deprel="mark")]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "ο",
                            "ο",
                            "DET",
                            "Case=Nom|Gender=Masc|Number=Sing|PronType=Art",
                            76,
                            77,
                            id=9,
                            head=10,
                            deprel="det",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "ΚΟΣΜΟΣ",
                            "κόσμος",
                            "NOUN",
                            "Case=Nom|Gender=Masc|Number=Sing",
                            78,
                            84,
                            id=10,
                            head=11,
                            deprel="nsubj",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "γελά",
                            "γελάω",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                            85,
                            89,
                            id=11,
                            head=0,
                            deprel="root",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 89, 90, id=12, head=11, deprel="punct")]
                ),
            ],
        ),
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(
        text,
        "el",
        SourceDocument("greek-book", "fixture:greek", "Greek fixture"),
        run_id="greek-regression",
        analyzed_at=datetime(2026, 8, 25, tzinfo=UTC),
    )

    config = model_config_for_language("el")
    assert config.processors == "tokenize,mwt,pos,lemma,depparse"
    assert config.package == {
        "tokenize": "gdt",
        "mwt": "gdt",
        "pos": "gdt_nocharlm",
        "lemma": "gdt_nocharlm",
        "depparse": "gdt_greek-bert",
    }
    assert config.model_version == "stanza-1.15.0-gdt-accurate"
    expected = _load_regression_fixture("greek_stanza_expected.json")
    assert MessageToDict(artifact, preserving_proto_field_name=True) == expected


def test_greek_tagging_input_is_normalised_before_the_pipeline() -> None:
    """The tagger reads lowercased, accented input; the emission keeps the source."""
    original = "Η ΕΛΛΑΔΑ ΕΙΝΑΙ ΜΙΑ ΧΩΡΑ."
    normalized = "Η ελλάδα είναι μια χώρα."
    calls = []

    def factory(_language):
        def pipeline(text):
            calls.append(text)
            return SimpleNamespace(
                sentences=[
                    SimpleNamespace(
                        text=normalized,
                        tokens=[
                            SimpleNamespace(
                                words=[
                                    word(
                                        "Η",
                                        "ο",
                                        "DET",
                                        "Case=Nom",
                                        0,
                                        1,
                                        id=1,
                                        head=5,
                                        deprel="det",
                                    )
                                ]
                            ),
                            SimpleNamespace(
                                words=[
                                    word(
                                        "ελλάδα",
                                        "ελλάδα",
                                        "PROPN",
                                        "Case=Nom",
                                        2,
                                        8,
                                        id=2,
                                        head=5,
                                        deprel="nsubj",
                                    )
                                ]
                            ),
                            SimpleNamespace(
                                words=[
                                    word(
                                        "είναι",
                                        "είμαι",
                                        "AUX",
                                        None,
                                        9,
                                        14,
                                        id=3,
                                        head=5,
                                        deprel="cop",
                                    )
                                ]
                            ),
                            SimpleNamespace(
                                words=[
                                    word(
                                        "μια",
                                        "ένας",
                                        "DET",
                                        "Case=Acc",
                                        15,
                                        18,
                                        id=4,
                                        head=5,
                                        deprel="det",
                                    )
                                ]
                            ),
                            SimpleNamespace(
                                words=[
                                    word("χώρα", "χώρα", "NOUN", "Case=Acc", 19, 23, id=5, head=5)
                                ]
                            ),
                            SimpleNamespace(
                                words=[
                                    word(
                                        ".",
                                        ".",
                                        "PUNCT",
                                        None,
                                        23,
                                        24,
                                        id=6,
                                        head=5,
                                        deprel="punct",
                                    )
                                ]
                            ),
                        ],
                    )
                ]
            )

        return pipeline

    artifact = Producer(pipeline_factory=factory).analyze(original, "el")
    sentence = artifact.sentences[0]

    assert calls == [normalized]
    assert sentence.text == original
    assert [token.surface for token in sentence.tokens] == [
        "Η",
        "ΕΛΛΑΔΑ",
        "ΕΙΝΑΙ",
        "ΜΙΑ",
        "ΧΩΡΑ",
        ".",
    ]
    assert sentence.tokens[1].canonical_lemma == "ελλάδα"
    assert sentence.tokens[1].location.start_offset == 2


def test_greek_all_caps_third_person_mediopassive_recovers_the_full_lemma() -> None:
    """A normalised all-caps *ΒΡΙΣΚΕΤΑΙ* still reaches the mediopassive list."""
    original = "ΒΡΙΣΚΕΤΑΙ."
    normalized = "Βρίσκεται."

    def factory(_language):
        return lambda _text: SimpleNamespace(
            sentences=[
                SimpleNamespace(
                    text=normalized,
                    tokens=[
                        SimpleNamespace(
                            words=[
                                word(
                                    "Βρίσκεται",
                                    "βρίσκω",
                                    "VERB",
                                    "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin|Voice=Act",
                                    0,
                                    9,
                                    id=1,
                                    head=0,
                                )
                            ]
                        ),
                        SimpleNamespace(
                            words=[
                                word(".", ".", "PUNCT", None, 9, 10, id=2, head=1, deprel="punct")
                            ]
                        ),
                    ],
                )
            ]
        )

    token = Producer(pipeline_factory=factory).analyze(original, "el").sentences[0].tokens[0]

    assert token.surface == "ΒΡΙΣΚΕΤΑΙ"
    assert token.raw_lemma == "βρίσκω"
    assert token.canonical_lemma == "βρίσκομαι"


def test_greek_surface_and_multiword_written_form_come_from_the_original() -> None:
    """Polytonic surfaces and a multiword token show the source, not the tagger's input."""
    original = "ΣΤΟ ψωμὶ."
    normalized = "στο ψωμί."

    def factory(_language):
        return lambda _text: SimpleNamespace(
            sentences=[
                SimpleNamespace(
                    text=normalized,
                    tokens=[
                        token(
                            "ΣΤΟ",
                            word("σε", "σε", "ADP", None, 0, 3, id=1, head=3, deprel="case"),
                            word("το", "ο", "DET", "Case=Acc", 0, 3, id=2, head=3, deprel="det"),
                        ),
                        SimpleNamespace(
                            words=[word("ψωμί", "ψωμί", "NOUN", "Case=Acc", 4, 8, id=3, head=3)]
                        ),
                        SimpleNamespace(
                            words=[
                                word(".", ".", "PUNCT", None, 8, 9, id=4, head=3, deprel="punct")
                            ]
                        ),
                    ],
                )
            ]
        )

    artifact = Producer(pipeline_factory=factory).analyze(original, "el")
    sentence = artifact.sentences[0]

    assert sentence.text == original
    assert [token.surface for token in sentence.tokens] == ["σε", "το", "ψωμὶ", "."]
    assert sentence.multiword_tokens[0].written_form == "ΣΤΟ"
    assert sentence.multiword_tokens[0].location.start_offset == 0
    assert sentence.multiword_tokens[0].location.end_offset == 3


def test_french_model_configuration_uses_the_combined_package() -> None:
    config = model_config_for_language("fr")

    assert config.processors == "tokenize,mwt,pos,lemma,depparse,ner"
    assert config.package == {
        "tokenize": "combined_nocharlm",
        "mwt": "combined",
        "pos": "combined_charlm",
        "lemma": "combined_nocharlm",
        "depparse": "combined_charlm",
        "ner": "wikinergold_charlm",
    }
    assert config.model_version == "stanza-1.15.0-fr-combined"
    assert config.pretrain_dependencies is None
    assert config.external_model_dependencies == ()


def test_french_model_version_identifies_the_combined_package() -> None:
    producer = Producer(pipeline_factory=lambda _language: lambda _text: None)

    assert producer.model_version("fr") == "stanza-1.15.0-fr-combined"


def test_french_pipeline_builds_offline_with_the_combined_package() -> None:
    config = model_config_for_language("fr")

    with (
        patch("mouseion_nlp.producer.model_config_for_language", return_value=config),
        patch("mouseion_nlp.producer.stanza.Pipeline") as pipeline,
    ):
        pipeline.return_value.processors = {}
        from mouseion_nlp import producer as producer_module

        producer_module._stanza_pipeline.cache_clear()
        try:
            Producer().warmup("fr")
            assert Producer().model_version("fr") == config.model_version
        finally:
            producer_module._stanza_pipeline.cache_clear()

    pipeline.assert_called_once_with(
        lang="fr",
        model_dir=stanza.resources.common.DEFAULT_MODEL_DIR,
        processors=config.processors,
        package=config.package,
        tokenize_postprocessor=merge_french_dialogue_sentences,
        download_method=DownloadMethod.NONE,
        verbose=False,
    )


def test_french_multiword_tokens_expand_into_content_words() -> None:
    """The `du` contraction expands to `de` + `le` on the shared token span."""
    sentences = [
        SimpleNamespace(
            text="Du pain.",
            tokens=[
                SimpleNamespace(
                    words=[
                        word("de", "de", "ADP", None, 0, 2, id=1, head=3, deprel="det"),
                        word(
                            "le",
                            "le",
                            "DET",
                            "Definite=Def|Gender=Masc|Number=Sing|PronType=Art",
                            0,
                            2,
                            id=2,
                            head=3,
                            deprel="det",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "pain",
                            "pain",
                            "NOUN",
                            "Gender=Masc|Number=Sing",
                            3,
                            7,
                            id=3,
                            head=0,
                            deprel="root",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 7, 8, id=4, head=3, deprel="punct")]
                ),
            ],
        )
    ]
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    )

    artifact = producer.analyze("Du pain.", "fr")

    tokens = artifact.sentences[0].tokens
    assert [token.surface for token in tokens] == ["de", "le", "pain", "."]
    assert tokens[0].pos == "ADP"
    assert tokens[1].pos == "DET"
    assert (tokens[0].location.start_offset, tokens[0].location.end_offset) == (0, 2)
    assert (tokens[1].location.start_offset, tokens[1].location.end_offset) == (0, 2)
    assert tokens[0].head == tokens[1].head == 2


def test_french_dialogue_tokenizer_merger_rejoins_a_standalone_closing_guillemet() -> None:
    sentences = [
        ["«", "Je", "suis", "sûr", "qu’", "il", "viendra", "ce", "soir", "."],
        ["»"],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["«", "Je", "suis", "sûr", "qu’", "il", "viendra", "ce", "soir", ".", "»"]
    ]


def test_french_dialogue_tokenizer_merger_splits_a_guillemet_before_new_text() -> None:
    sentences = [
        ["«", "Je", "suis", "sûr", "qu’", "il", "viendra", "ce", "soir", "."],
        ["»", "Il", "faut", "partir", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["«", "Je", "suis", "sûr", "qu’", "il", "viendra", "ce", "soir", ".", "»"],
        ["Il", "faut", "partir", "."],
    ]


def test_french_dialogue_tokenizer_merger_rejoins_a_lone_opening_guillemet() -> None:
    sentences = [
        ["«"],
        ["Il", "faut", "partir", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [["«", "Il", "faut", "partir", "."]]


def test_french_dialogue_tokenizer_merger_rejoins_an_opening_guillemet_with_spacing() -> None:
    # An ordinary space, a no-break space (U+00A0) or a narrow no-break space
    # (U+202F) may stay attached to the lone opening guillemet token.
    for space in (" ", "\u00a0", "\u202f"):
        sentences = [
            [f"«{space}"],
            ["Il", "faut", "partir", "."],
        ]

        assert merge_french_dialogue_sentences(sentences) == [
            [f"«{space}", "Il", "faut", "partir", "."]
        ]


def test_french_dialogue_tokenizer_merger_keeps_an_opening_guillemet_on_the_first_sentence() -> (
    None
):
    sentences = [
        ["«"],
        ["Il", "partit", "."],
        ["Elle", "resta", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["«", "Il", "partit", "."],
        ["Elle", "resta", "."],
    ]


def test_french_dialogue_tokenizer_merger_keeps_a_multi_sentence_quotation_whole() -> None:
    sentences = [
        ["«"],
        ["Il", "partit", "."],
        ["Elle", "resta", "."],
        ["»"],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["«", "Il", "partit", "."],
        ["Elle", "resta", ".", "»"],
    ]


def test_french_dialogue_tokenizer_merger_rejoins_a_guillemet_incise() -> None:
    sentences = [
        ["«", "Tu", "viens", "?"],
        ["»", "demanda", "-t-il", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["«", "Tu", "viens", "?", "»", "demanda", "-t-il", "."]
    ]


def test_french_dialogue_tokenizer_merger_rejoins_an_em_dash_incise() -> None:
    sentences = [
        ["—", "Tu", "viens", "?"],
        ["demanda", "-t-il", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["—", "Tu", "viens", "?", "demanda", "-t-il", "."]
    ]


def test_french_dialogue_tokenizer_merger_rejoins_an_incise_without_a_dash() -> None:
    sentences = [
        ["Quoi", "?"],
        ["dit", "-il", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [["Quoi", "?", "dit", "-il", "."]]


def test_french_dialogue_tokenizer_merger_rejoins_a_leading_em_dash() -> None:
    sentences = [
        ["—"],
        ["Il", "est", "là", ",", "dit", "-elle", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["—", "Il", "est", "là", ",", "dit", "-elle", "."]
    ]


def test_french_dialogue_tokenizer_merger_rejoins_a_leading_en_dash() -> None:
    # U+2013 EN DASH is a French dialogue marker alongside the em dash.
    sentences = [
        ["–"],
        ["Il", "est", "là", ",", "dit", "-elle", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["–", "Il", "est", "là", ",", "dit", "-elle", "."]
    ]


def test_french_dialogue_tokenizer_merger_rejoins_a_leading_horizontal_bar() -> None:
    # U+2015 HORIZONTAL BAR is the third French dialogue marker.
    sentences = [
        ["―"],
        ["Il", "est", "là", ",", "dit", "-elle", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["―", "Il", "est", "là", ",", "dit", "-elle", "."]
    ]


def test_french_dialogue_tokenizer_merger_rejoins_an_en_dash_incise() -> None:
    sentences = [
        ["–", "Tu", "viens", "?"],
        ["demanda", "-t-il", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == [
        ["–", "Tu", "viens", "?", "demanda", "-t-il", "."]
    ]


def test_french_dialogue_tokenizer_merger_rejoins_a_dash_with_a_no_break_space() -> None:
    # A no-break space (U+00A0) sometimes stays attached to the leading dash.
    sentences = [
        ["–\u00a0"],
        ["Tu", "viens", "?"],
    ]

    assert merge_french_dialogue_sentences(sentences) == [["–\u00a0", "Tu", "viens", "?"]]


def test_french_dialogue_tokenizer_merger_leaves_plain_prose_and_capitalised_text_alone() -> None:
    sentences = [
        ["Il", "partit", "."],
        ["Elle", "resta", "."],
        ["Quoi", "?"],
        ["Il", "partit", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == sentences


def test_french_dialogue_tokenizer_merger_preserves_multiword_tokens() -> None:
    sentences = [
        ["Il", "dit", "."],
        [("du", True), "pain", "."],
    ]

    merged = merge_french_dialogue_sentences(sentences)

    assert merged == sentences
    assert merged[1][0] == ("du", True)


def test_french_dialogue_tokenizer_merger_keeps_an_empty_sentence() -> None:
    sentences = [["Il", "partit", "."], []]

    assert merge_french_dialogue_sentences(sentences) == [["Il", "partit", "."], []]


def test_french_dialogue_tokenizer_merger_rejoins_a_sentence_cut_after_a_semicolon() -> None:
    # The tokenizer cuts "Il a dû ... vite ; / je l'ai cru aussi." into two
    # sentences; the lower-case continuation belongs to the same sentence.
    source_text = "Il a dû croire que les blés avaient crû trop vite ; je l'ai cru aussi."
    sentences = [
        ["Il", "a", "dû", "croire", "que", "les", "blés", "avaient", "crû", "trop", "vite", ";"],
        ["je", "l'ai", "cru", "aussi", "."],
    ]

    assert merge_french_dialogue_sentences(sentences, source_text=source_text) == [
        [
            "Il",
            "a",
            "dû",
            "croire",
            "que",
            "les",
            "blés",
            "avaient",
            "crû",
            "trop",
            "vite",
            ";",
            "je",
            "l'ai",
            "cru",
            "aussi",
            ".",
        ]
    ]


def test_french_dialogue_tokenizer_merger_keeps_a_capitalised_start_after_a_semicolon() -> None:
    sentences = [
        ["Il", "partit", ";"],
        ["Le", "capitaine", "resta", "."],
    ]

    assert merge_french_dialogue_sentences(sentences) == sentences


def test_french_dialogue_tokenizer_merger_keeps_a_paragraph_final_semicolon() -> None:
    # A blank line after the semicolon ends the paragraph; the lower-case
    # start of the next paragraph does not rejoin it.
    source_text = "Il partit ;\n\nsuite du récit."
    sentences = [["Il", "partit", ";"], ["suite", "du", "récit", "."]]

    assert merge_french_dialogue_sentences(sentences, source_text=source_text) == sentences


def test_french_dialogue_tokenizer_merger_rejoins_across_a_line_break() -> None:
    # A single newline is an authorial line break inside a paragraph, not a
    # paragraph boundary.
    source_text = "Il partit ;\nsuite du récit."
    sentences = [["Il", "partit", ";"], ["suite", "du", "récit", "."]]

    assert merge_french_dialogue_sentences(sentences, source_text=source_text) == [
        ["Il", "partit", ";", "suite", "du", "récit", "."]
    ]


def test_french_analysis_carries_the_source_text_to_the_tokenizer_post_processor() -> None:
    """The stubbed pipeline sees the document text through the post-processor.

    Stanza hands its post-processor token texts only; Producer.analyze keeps
    the source text available so a paragraph break stays a boundary.
    """
    merged: list[list[TokenizerToken]] = []

    def pipeline(_value: str):
        merged.append(
            merge_french_dialogue_sentences([["Il", "partit", ";"], ["suite", "du", "récit", "."]])
        )
        return SimpleNamespace(sentences=[])

    producer = Producer(pipeline_factory=lambda _language: pipeline)
    producer.analyze("Il partit ;\n\nsuite du récit.", "fr")
    assert merged == [[["Il", "partit", ";"], ["suite", "du", "récit", "."]]]

    merged.clear()
    producer.analyze("Il partit ; suite du récit.", "fr")
    assert merged == [[["Il", "partit", ";", "suite", "du", "récit", "."]]]


def test_french_dialogue_tokenizer_merger_preserves_multiword_tokens_across_a_semicolon() -> None:
    sentences = [
        ["Il", "partit", ";"],
        [("du", True), "pain", "resta", "."],
    ]

    merged = merge_french_dialogue_sentences(sentences)

    assert merged == [["Il", "partit", ";", ("du", True), "pain", "resta", "."]]
    assert merged[0][3] == ("du", True)


def test_italian_dialogue_tokenizer_merger_rejoins_a_standalone_closing_double_quote() -> None:
    # sent-02: the tokenizer emits the closing ``”`` as its own sentence.
    sentences = [
        ["“", "A", "che", "ora", "parte", "il", "treno", "?", "”", "domandò", "il", "vecchio", "."],
        ["“", "Alle", "ore", "8.30", ",", "signore", "."],
        ["”"],
    ]

    assert merge_italian_dialogue_sentences(sentences) == [
        ["“", "A", "che", "ora", "parte", "il", "treno", "?", "”", "domandò", "il", "vecchio", "."],
        ["“", "Alle", "ore", "8.30", ",", "signore", ".", "”"],
    ]


def test_italian_dialogue_tokenizer_merger_rejoins_a_dash_led_incise() -> None:
    # sent-03: ``— Vieni?`` and ``— chiese lui.`` are one sentence; the next
    # dialogue turn, although it also starts with a dash, begins with a capital.
    sentences = [
        ["—", "Vieni", "?"],
        ["—", "chiese", "lui", "."],
        [
            "—",
            "Forse",
            "più",
            "tardi",
            "—",
            "rispose",
            "Giulia",
            ",",
            "senza",
            "alzare",
            "gli",
            "occhi",
            "da",
            "il",
            "libro",
            ".",
        ],
    ]

    assert merge_italian_dialogue_sentences(sentences) == [
        ["—", "Vieni", "?", "—", "chiese", "lui", "."],
        [
            "—",
            "Forse",
            "più",
            "tardi",
            "—",
            "rispose",
            "Giulia",
            ",",
            "senza",
            "alzare",
            "gli",
            "occhi",
            "da",
            "il",
            "libro",
            ".",
        ],
    ]


def test_italian_dialogue_tokenizer_merger_rejoins_a_lone_leading_en_dash() -> None:
    # sent-04: a lone leading dash joins the line it opens.
    sentences = [
        ["–"],
        ["Non", "ci", "credo", "–", "disse", "Paolo", "."],
        ["–", "Dimostramelo", "."],
    ]

    assert merge_italian_dialogue_sentences(sentences) == [
        ["–", "Non", "ci", "credo", "–", "disse", "Paolo", "."],
        ["–", "Dimostramelo", "."],
    ]


def test_italian_dialogue_tokenizer_merger_keeps_a_capitalised_dash_line_separate() -> None:
    sentences = [
        ["Vieni", "?"],
        ["—", "Forse", "più", "tardi", "."],
    ]

    assert merge_italian_dialogue_sentences(sentences) == sentences


def test_italian_dialogue_tokenizer_merger_leaves_plain_prose_alone() -> None:
    sentences = [
        ["Il", "vecchio", "domandò", "l'", "ora", "."],
        ["La", "giovane", "rispose", "subito", "."],
    ]

    assert merge_italian_dialogue_sentences(sentences) == sentences


def test_italian_dialogue_tokenizer_merger_preserves_multiword_tokens() -> None:
    sentences = [
        ["Il", "vecchio", "disse", "."],
        [("dell'", True), "acqua", "."],
    ]

    merged = merge_italian_dialogue_sentences(sentences)

    assert merged == sentences
    assert merged[1][0] == ("dell'", True)


def test_italian_postprocessor_runs_the_dialogue_merge() -> None:
    sentences = [["–"], ["Dimostramelo", "."]]

    assert merge_italian_sentences(sentences) == [["–", "Dimostramelo", "."]]


@pytest.mark.parametrize("ellipsis", ["…", "..."])
def test_italian_ellipsis_splitter_splits_a_fused_sentence_final_ellipsis(ellipsis: str) -> None:
    sentences = [["Non", "sapeva", "se", "ridere" + ellipsis], ["Poi", "rise", "."]]

    assert split_italian_ellipsis_sentences(sentences) == [
        ["Non", "sapeva", "se", "ridere", ellipsis],
        ["Poi", "rise", "."],
    ]


@pytest.mark.parametrize("ellipsis", ["…", "..."])
def test_italian_ellipsis_splitter_splits_a_fused_ellipsis_inside_a_sentence(
    ellipsis: str,
) -> None:
    sentences = [["Era" + ellipsis, "una", "persona", "strana", "."]]

    assert split_italian_ellipsis_sentences(sentences) == [
        ["Era", ellipsis, "una", "persona", "strana", "."]
    ]


@pytest.mark.parametrize("token", ["……", "....", "…...", "!...", ".…"])
def test_italian_ellipsis_splitter_leaves_punctuation_only_tokens_whole(token: str) -> None:
    sentences = [["Aspettava", token], [token], ["Ma", token, "."]]

    assert split_italian_ellipsis_sentences(sentences) == sentences


def test_italian_ellipsis_splitter_splits_a_number_before_the_ellipsis() -> None:
    sentences = [["Nel", "1990…", "Ma"]]

    assert split_italian_ellipsis_sentences(sentences) == [["Nel", "1990", "…", "Ma"]]


def test_italian_ellipsis_splitter_splits_a_fused_mid_sentence_ellipsis() -> None:
    # sent-05: the ellipsis ends a mid-sentence clause, and the sentence
    # continues with a capital; splitting the token changes no boundary.
    sentences = [["aspettava…", "Ma", "la", "lettera", "non", "arrivò", "mai", "."]]

    assert split_italian_ellipsis_sentences(sentences) == [
        ["aspettava", "…", "Ma", "la", "lettera", "non", "arrivò", "mai", "."]
    ]


def test_italian_ellipsis_splitter_splits_an_ascii_ellipsis() -> None:
    sentences = [["Era...", "come", "dire..."], ["Ma", "."]]

    assert split_italian_ellipsis_sentences(sentences) == [
        ["Era", "...", "come", "dire", "..."],
        ["Ma", "."],
    ]


def test_italian_ellipsis_splitter_leaves_standalone_punctuation_alone() -> None:
    sentences = [["Aspettava", "…", "Ma"], ["…"], ["Era", "."]]

    assert split_italian_ellipsis_sentences(sentences) == sentences


def test_italian_ellipsis_splitter_preserves_multiword_tokens() -> None:
    sentences = [[("dell'", True), "acqua", "."]]

    split = split_italian_ellipsis_sentences(sentences)

    assert split == sentences
    assert split[0][0] == ("dell'", True)


def test_italian_postprocessor_splits_a_fused_ellipsis() -> None:
    sentences = [["Era…", "come", "dire", "…"]]

    assert merge_italian_sentences(sentences) == [["Era", "…", "come", "dire", "…"]]


def test_italian_ellipsis_split_reaches_the_protobuf() -> None:
    """The word on the split span keeps its lemma and UPOS (sent-05)."""
    text = "Era… una persona strana."
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(words=[word("Era", "essere", "AUX", None, 0, 3, id=1)]),
                SimpleNamespace(
                    words=[word("…", "…", "PUNCT", None, 3, 4, id=2, head=1, deprel="punct")]
                ),
                SimpleNamespace(
                    words=[
                        word("una", "uno", "DET", "PronType=Art", 5, 8, id=3, head=4, deprel="det")
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "persona",
                            "persona",
                            "NOUN",
                            "Number=Sing",
                            9,
                            16,
                            id=4,
                            head=5,
                            deprel="nsubj",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word("strana", "strano", "ADJ", "Number=Sing", 17, 23, id=5)]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 23, 24, id=6, head=5, deprel="punct")]
                ),
            ],
        )
    ]
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    )

    artifact = producer.analyze(text, "it")

    tokens = artifact.sentences[0].tokens
    assert [token.surface for token in tokens] == ["Era", "…", "una", "persona", "strana", "."]
    era, ellipsis_token = tokens[0], tokens[1]
    assert (era.raw_lemma, era.canonical_lemma, era.pos) == ("essere", "essere", "AUX")
    assert (era.location.start_offset, era.location.end_offset) == (0, 3)
    assert ellipsis_token.pos == "PUNCT"
    assert (ellipsis_token.location.start_offset, ellipsis_token.location.end_offset) == (3, 4)


@pytest.mark.parametrize(
    ("abbreviation", "follower"),
    [
        ("Sig", "Ferri"),
        ("Sigg", "Rossi"),
        ("Dott", "Galli"),
        ("Prof", "Verdi"),
        ("Avv", "Neri"),
        ("S", "Pietro"),
    ],
)
def test_italian_abbreviation_merger_keeps_a_title_in_its_sentence(
    abbreviation: str, follower: str
) -> None:
    sentences = [["Il", abbreviation, "."], [follower, "arrivò", "con", "noi", "."]]

    assert merge_italian_abbreviation_sentences(sentences) == [
        ["Il", abbreviation, ".", follower, "arrivò", "con", "noi", "."]
    ]


def test_italian_abbreviation_merger_keeps_p_es_in_its_sentence() -> None:
    sentences = [
        ["Alcuni", "verbi", ",", "p.", "es."],
        ["andare", "e", "venire", "sono", "irregolari", "."],
    ]

    assert merge_italian_abbreviation_sentences(sentences) == [
        ["Alcuni", "verbi", ",", "p.", "es.", "andare", "e", "venire", "sono", "irregolari", "."]
    ]


def test_italian_abbreviation_merger_leaves_a_lone_p_or_es_alone() -> None:
    sentences = [["Vedi", "p."], ["Poi", "es."], ["Fine", "."]]

    assert merge_italian_abbreviation_sentences(sentences) == sentences


@pytest.mark.parametrize(
    ("first", "second"),
    [
        (["Alcuni", "verbi", ",", "p."], ["es.", "andare", "e", "venire", "."]),
        (["Alcuni", "verbi", ",", "p", "."], ["es", ".", "andare", "e", "venire", "."]),
    ],
)
def test_italian_abbreviation_merger_rejoins_a_cut_between_p_and_es(
    first: list[TokenizerToken], second: list[TokenizerToken]
) -> None:
    assert merge_italian_abbreviation_sentences([first, second]) == [[*first, *second]]


def test_italian_abbreviation_merger_keeps_s_pietro_whole() -> None:
    sentences = [["La", "basilica", "di", "S.", "Pietro", "fu", "completata", "."]]

    assert merge_italian_abbreviation_sentences(sentences) == sentences


@pytest.mark.parametrize(
    "sentences",
    [
        [["Ci", "sono", "mele", ",", "pere", ",", "ecc", "."], ["e", "anche", "uva", "."]],
        [["Ci", "sono", "mele", ",", "pere", ",", "ecc."], ["e", "anche", "uva", "."]],
    ],
)
def test_italian_abbreviation_merger_rejoins_ecc_before_a_lower_case_word(
    sentences: list[list[TokenizerToken]],
) -> None:
    assert merge_italian_abbreviation_sentences(sentences) == [[*sentences[0], *sentences[1]]]


def test_italian_abbreviation_merger_keeps_a_sentence_final_ecc_before_a_capital() -> None:
    sentences = [["Ci", "sono", "mele", ",", "pere", ",", "ecc", "."], ["Oggi", "piove", "."]]

    assert merge_italian_abbreviation_sentences(sentences) == sentences


def test_italian_abbreviation_merger_rejoins_es_with_a_split_period_in_its_sentence() -> None:
    sentences = [
        ["Alcuni", "verbi", ",", "p", ".", "es", "."],
        ["andare", "e", "venire", "."],
    ]

    assert merge_italian_abbreviation_sentences(sentences) == [[*sentences[0], *sentences[1]]]


def test_italian_abbreviation_merger_leaves_plain_prose_and_other_abbreviations_alone() -> None:
    sentences = [["Il", "gatto", "dorme", "."], ["L'", "Ing", "."], ["Rossi", "parla", "."]]

    assert merge_italian_abbreviation_sentences(sentences) == sentences
    assert merge_italian_abbreviation_sentences([]) == []
    assert merge_italian_abbreviation_sentences([["Sig", "."], []]) == [["Sig", "."], []]


def test_italian_postprocessor_runs_the_abbreviation_merge() -> None:
    sentences = [["Il", "Sig", "."], ["Ferri", "arriva", "."]]

    assert merge_italian_sentences(sentences) == [["Il", "Sig", ".", "Ferri", "arriva", "."]]


def test_italian_abbreviation_repair_sets_title_lemmas_and_marks_p_es() -> None:
    sentences = [
        SimpleNamespace(
            text="Il Sig. Ferri arriva.",
            tokens=[
                SimpleNamespace(
                    words=[word("Il", "il", "DET", None, 0, 2, id=1, head=4, deprel="det")]
                ),
                SimpleNamespace(
                    words=[word("Sig", "Sig", "PROPN", None, 3, 6, id=2, head=4, deprel="nsubj")]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 6, 7, id=3, head=5, deprel="punct")]
                ),
                SimpleNamespace(
                    words=[
                        word("Ferri", "Ferri", "PROPN", None, 8, 13, id=4, head=5, deprel="nsubj")
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "arriva", "arrivare", "VERB", None, 14, 20, id=5, head=0, deprel="root"
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 20, 21, id=6, head=5, deprel="punct")]
                ),
            ],
        ),
        SimpleNamespace(
            text="Alcuni verbi, p. es. andare.",
            tokens=[
                SimpleNamespace(
                    words=[word("Alcuni", "alcuno", "DET", None, 0, 6, id=1, head=2, deprel="det")]
                ),
                SimpleNamespace(
                    words=[
                        word("verbi", "verbo", "NOUN", None, 7, 12, id=2, head=6, deprel="nsubj")
                    ]
                ),
                SimpleNamespace(
                    words=[word(",", ",", "PUNCT", None, 12, 13, id=3, head=6, deprel="punct")]
                ),
                SimpleNamespace(
                    words=[word("p", "p.", "NOUN", None, 14, 16, id=4, head=2, deprel="nmod")]
                ),
                SimpleNamespace(
                    words=[
                        word("es", "esempio", "NOUN", None, 17, 20, id=5, head=4, deprel="compound")
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("andare", "andare", "VERB", None, 21, 27, id=6, head=0, deprel="root")
                    ]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 27, 28, id=7, head=6, deprel="punct")]
                ),
            ],
        ),
    ]
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    )

    artifact = producer.analyze("Il Sig. Ferri arriva. Alcuni verbi, p. es. andare.", "it")

    tokens = [token for sentence in artifact.sentences for token in sentence.tokens]
    assert [
        (token.surface, token.raw_lemma, token.canonical_lemma, token.pos) for token in tokens
    ] == [
        ("Il", "il", "il", "DET"),
        ("Sig", "Sig", "signore", "PROPN"),
        (".", ".", ".", "PUNCT"),
        ("Ferri", "Ferri", "ferri", "PROPN"),
        ("arriva", "arrivare", "arrivare", "VERB"),
        (".", ".", ".", "PUNCT"),
        ("Alcuni", "alcuno", "alcuno", "DET"),
        ("verbi", "verbo", "verbo", "NOUN"),
        (",", ",", ",", "PUNCT"),
        ("p", "p.", "p", "X"),
        ("es", "esempio", "esempio", "X"),
        ("andare", "andare", "andare", "VERB"),
        (".", ".", ".", "PUNCT"),
    ]


def test_italian_abbreviation_repair_marks_p_es_when_periods_are_tokens() -> None:
    text = "p. es. andare."
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(
                    words=[word("p", "p", "NOUN", None, 0, 1, id=1, head=0, deprel="nmod")]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 1, 2, id=2, head=1, deprel="punct")]
                ),
                SimpleNamespace(
                    words=[
                        word("es", "esempio", "NOUN", None, 3, 5, id=3, head=1, deprel="compound")
                    ]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 5, 6, id=4, head=1, deprel="punct")]
                ),
                SimpleNamespace(
                    words=[
                        word("andare", "andare", "VERB", None, 7, 13, id=5, head=0, deprel="root")
                    ]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 13, 14, id=6, head=5, deprel="punct")]
                ),
            ],
        )
    ]
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    )

    artifact = producer.analyze(text, "it")

    assert [token.pos for token in artifact.sentences[0].tokens] == [
        "X",
        "PUNCT",
        "X",
        "PUNCT",
        "VERB",
        "PUNCT",
    ]


def test_italian_abbreviation_repair_leaves_an_unfinished_or_unrelated_p_alone() -> None:
    text = "p. x p."
    tokens = [
        token("p", word("p", "p", "NOUN", None, 0, 1, id=1, head=0, deprel="root")),
        token(".", word(".", ".", "PUNCT", None, 1, 2, id=2, head=1, deprel="punct")),
        token("x", word("x", "x", "NOUN", None, 3, 4, id=3, head=1, deprel="conj")),
        token("p", word("p", "p", "NOUN", None, 5, 6, id=4, head=1, deprel="conj")),
        token(".", word(".", ".", "PUNCT", None, 6, 7, id=5, head=4, deprel="punct")),
    ]

    sentence = _italian_stub_sentence(text, tokens)

    assert [token.pos for token in sentence.tokens] == ["NOUN", "PUNCT", "NOUN", "NOUN", "PUNCT"]


def test_italian_s_abbreviation_keeps_pron_and_takes_the_santo_lemma() -> None:
    text = "La basilica di S. Pietro fu completata."
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(
                    words=[word("La", "il", "DET", None, 0, 2, id=1, head=2, deprel="det")]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "basilica",
                            "basilica",
                            "NOUN",
                            None,
                            3,
                            11,
                            id=2,
                            head=7,
                            deprel="nsubj:pass",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word("di", "di", "ADP", None, 12, 14, id=3, head=2, deprel="case")]
                ),
                SimpleNamespace(
                    words=[word("S", "S.", "PROPN", None, 15, 17, id=4, head=2, deprel="nmod")]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Pietro",
                            "Pietro",
                            "PROPN",
                            None,
                            18,
                            24,
                            id=5,
                            head=4,
                            deprel="flat:name",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("fu", "essere", "AUX", None, 25, 27, id=6, head=7, deprel="aux:pass")
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "completata",
                            "completare",
                            "VERB",
                            None,
                            28,
                            38,
                            id=7,
                            head=0,
                            deprel="root",
                        )
                    ]
                ),
                SimpleNamespace(
                    words=[word(".", ".", "PUNCT", None, 38, 39, id=8, head=7, deprel="punct")]
                ),
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "it")

    token = artifact.sentences[0].tokens[3]
    assert (token.surface, token.raw_lemma, token.canonical_lemma, token.pos) == (
        "S",
        "S.",
        "santo",
        "PROPN",
    )
    assert artifact.sentences[0].text == text, "the source text is never rewritten"


def test_french_linguistic_regression_fixture() -> None:
    """Lock the normalized contract to representative French Stanza output.

    The configured French tokenizer postprocessor rejoins each dialogue
    sentence before the parser runs, so the pipeline emits these complete,
    source-exact sentences (ADR 0102); the merger is asserted directly in its
    own tests.
    """
    first = "Je vois l'homme près du marché."
    second = "Il va au marché avec sa sœur."
    guillemet = "« Je suis sûr qu’il viendra ce soir.\u202f»"
    after = "Il faut partir."
    incise = "« Tu viens ? » demanda-t-il."
    em_dash = "— Tu viens ? demanda-t-il."
    en_dash_leading = "– Il est là, dit-elle."
    bar_leading = "― Il faut partir."
    en_dash_incise = "– Tu viens ? demanda-t-il."
    no_break_dash = "–\u00a0Tu viens ?"
    lone_opening = "« Il faut partir."
    opening_nbsp = "«\u00a0Tu viens ?"
    opening_nnbsp = "«\u202fTu viens ?"
    multi_first = "« Il partit."
    multi_second = "Elle resta."
    text = (
        f"{first} {second} {guillemet}\n\n{after} {incise} {em_dash}"
        f" {en_dash_leading} {bar_leading} {en_dash_incise} {no_break_dash}"
        f" {lone_opening} {opening_nbsp} {opening_nnbsp} {multi_first} {multi_second}"
    )
    sentences = [
        SimpleNamespace(
            text=first,
            tokens=[
                SimpleNamespace(
                    words=[
                        word(
                            "Je",
                            "moi",
                            "PRON",
                            "Case=Nom|Emph=No|Number=Sing|Person=1|PronType=Prs",
                            0,
                            2,
                            id=1,
                            head=2,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "vois",
                            "voir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=1|Tense=Pres|VerbForm=Fin",
                            3,
                            7,
                            id=2,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "l'",
                            "le",
                            "DET",
                            "Definite=Def|Gender=Masc|Number=Sing|PronType=Art",
                            8,
                            10,
                            id=3,
                            head=4,
                            deprel="det",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "homme",
                            "homme",
                            "NOUN",
                            "Gender=Masc|Number=Sing",
                            10,
                            15,
                            id=4,
                            head=2,
                            deprel="obj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("près", "près", "ADV", None, 16, 20, id=5, head=2, deprel="advmod"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("de", "de", "ADP", None, 21, 23, id=6, head=8, deprel="case"),
                        word(
                            "le",
                            "le",
                            "DET",
                            "Definite=Def|Gender=Masc|Number=Sing|PronType=Art",
                            21,
                            23,
                            id=7,
                            head=8,
                            deprel="det",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "marché",
                            "marché",
                            "NOUN",
                            "Gender=Masc|Number=Sing",
                            24,
                            30,
                            id=8,
                            head=5,
                            deprel="obl:arg",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 30, 31, id=9, head=2, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=second,
            tokens=[
                SimpleNamespace(
                    words=[
                        word(
                            "Il",
                            "lui",
                            "PRON",
                            "Case=Nom|Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            32,
                            34,
                            id=1,
                            head=2,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "va",
                            "aller",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                            35,
                            37,
                            id=2,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("à", "à", "ADP", None, 38, 40, id=3, head=5, deprel="case"),
                        word(
                            "le",
                            "le",
                            "DET",
                            "Definite=Def|Gender=Masc|Number=Sing|PronType=Art",
                            38,
                            40,
                            id=4,
                            head=5,
                            deprel="det",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "marché",
                            "marché",
                            "NOUN",
                            "Gender=Masc|Number=Sing",
                            41,
                            47,
                            id=5,
                            head=2,
                            deprel="obl:arg",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("avec", "avec", "ADP", None, 48, 52, id=6, head=8, deprel="case"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "sa",
                            "son",
                            "DET",
                            "Gender=Fem|Number=Sing|Number[psor]=Sing|Person[psor]=3|Poss=Yes|PronType=Prs",
                            53,
                            55,
                            id=7,
                            head=8,
                            deprel="det",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "sœur",
                            "sœur",
                            "NOUN",
                            "Gender=Fem|Number=Sing",
                            56,
                            60,
                            id=8,
                            head=2,
                            deprel="obl:mod",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 60, 61, id=9, head=2, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=guillemet,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("«", "«", "PUNCT", None, 62, 63, id=1, head=4, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Je",
                            "moi",
                            "PRON",
                            "Case=Nom|Emph=No|Number=Sing|Person=1|PronType=Prs",
                            64,
                            66,
                            id=2,
                            head=4,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "suis",
                            "être",
                            "AUX",
                            "Mood=Ind|Number=Sing|Person=1|Tense=Pres|VerbForm=Fin",
                            67,
                            71,
                            id=3,
                            head=4,
                            deprel="cop",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "sûr",
                            "sûr",
                            "ADJ",
                            "Gender=Masc|Number=Sing",
                            72,
                            75,
                            id=4,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("qu’", "que", "SCONJ", None, 76, 79, id=5, head=7, deprel="mark"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "il",
                            "lui",
                            "PRON",
                            "Case=Nom|Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            79,
                            81,
                            id=6,
                            head=7,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "viendra",
                            "venir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Fut|VerbForm=Fin",
                            82,
                            89,
                            id=7,
                            head=4,
                            deprel="csubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "ce",
                            "ce",
                            "DET",
                            "Gender=Masc|Number=Sing|PronType=Dem",
                            90,
                            92,
                            id=8,
                            head=9,
                            deprel="det",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "soir",
                            "soir",
                            "NOUN",
                            "Gender=Masc|Number=Sing",
                            93,
                            97,
                            id=9,
                            head=7,
                            deprel="obl:mod",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 97, 98, id=10, head=4, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("»", "»", "PUNCT", None, 99, 100, id=11, head=4, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=after,
            tokens=[
                SimpleNamespace(
                    words=[
                        word(
                            "Il",
                            "lui",
                            "PRON",
                            "Case=Nom|Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            102,
                            104,
                            id=1,
                            head=2,
                            deprel="expl:subj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "faut",
                            "falloir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                            105,
                            109,
                            id=2,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "partir",
                            "partir",
                            "VERB",
                            "VerbForm=Inf",
                            110,
                            116,
                            id=3,
                            head=2,
                            deprel="ccomp",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 116, 117, id=4, head=2, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=incise,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("«", "«", "PUNCT", None, 118, 119, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Tu",
                            "toi",
                            "PRON",
                            "Case=Nom|Emph=No|Number=Sing|Person=2|PronType=Prs",
                            120,
                            122,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "viens",
                            "venir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=2|Tense=Pres|VerbForm=Fin",
                            123,
                            128,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("?", "?", "PUNCT", None, 129, 130, id=4, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("»", "»", "PUNCT", None, 131, 132, id=5, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "demanda",
                            "demander",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Past|VerbForm=Fin",
                            133,
                            140,
                            id=6,
                            head=3,
                            deprel="parataxis:insert",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "-t-il",
                            "lui",
                            "PRON",
                            "Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            140,
                            145,
                            id=7,
                            head=6,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 145, 146, id=8, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=em_dash,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("—", "—", "PUNCT", None, 147, 148, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Tu",
                            "toi",
                            "PRON",
                            "Case=Nom|Emph=No|Number=Sing|Person=2|PronType=Prs",
                            149,
                            151,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "viens",
                            "venir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=2|Tense=Pres|VerbForm=Fin",
                            152,
                            157,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("?", "?", "PUNCT", None, 158, 159, id=4, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "demanda",
                            "demander",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Past|VerbForm=Fin",
                            160,
                            167,
                            id=5,
                            head=3,
                            deprel="parataxis:insert",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "-t-il",
                            "lui",
                            "PRON",
                            "Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            167,
                            172,
                            id=6,
                            head=5,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 172, 173, id=7, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=en_dash_leading,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("–", "–", "PUNCT", None, 174, 175, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Il",
                            "lui",
                            "PRON",
                            "Case=Nom|Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            176,
                            178,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "est",
                            "être",
                            "AUX",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                            179,
                            182,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[word("là", "là", "ADV", None, 183, 185, id=4, head=3, deprel="advmod")],
                ),
                SimpleNamespace(
                    words=[word(",", ",", "PUNCT", None, 185, 186, id=5, head=3, deprel="punct")],
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "dit",
                            "dire",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                            187,
                            190,
                            id=6,
                            head=3,
                            deprel="parataxis:insert",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "-elle",
                            "lui",
                            "PRON",
                            "Emph=No|Gender=Fem|Number=Sing|Person=3|PronType=Prs",
                            190,
                            195,
                            id=7,
                            head=6,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 195, 196, id=8, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=bar_leading,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("―", "―", "PUNCT", None, 197, 198, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Il",
                            "lui",
                            "PRON",
                            "Case=Nom|Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            199,
                            201,
                            id=2,
                            head=3,
                            deprel="expl:subj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "faut",
                            "falloir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                            202,
                            206,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "partir",
                            "partir",
                            "VERB",
                            "VerbForm=Inf",
                            207,
                            213,
                            id=4,
                            head=3,
                            deprel="ccomp",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 213, 214, id=5, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=en_dash_incise,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("–", "–", "PUNCT", None, 215, 216, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Tu",
                            "toi",
                            "PRON",
                            "Case=Nom|Emph=No|Number=Sing|Person=2|PronType=Prs",
                            217,
                            219,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "viens",
                            "venir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=2|Tense=Pres|VerbForm=Fin",
                            220,
                            225,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("?", "?", "PUNCT", None, 226, 227, id=4, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "demanda",
                            "demander",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Past|VerbForm=Fin",
                            228,
                            235,
                            id=5,
                            head=3,
                            deprel="parataxis:insert",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "t-il",
                            "lui",
                            "PRON",
                            "Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            235,
                            240,
                            id=6,
                            head=5,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 240, 241, id=7, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=no_break_dash,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("–", "–", "PUNCT", None, 242, 243, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Tu",
                            "toi",
                            "PRON",
                            "Case=Nom|Emph=No|Number=Sing|Person=2|PronType=Prs",
                            244,
                            246,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "viens",
                            "venir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=2|Tense=Pres|VerbForm=Fin",
                            247,
                            252,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("?", "?", "PUNCT", None, 253, 254, id=4, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=lone_opening,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("«", "«", "PUNCT", None, 255, 256, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Il",
                            "lui",
                            "PRON",
                            "Case=Nom|Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            257,
                            259,
                            id=2,
                            head=3,
                            deprel="expl:subj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "faut",
                            "falloir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Pres|VerbForm=Fin",
                            260,
                            264,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "partir",
                            "partir",
                            "VERB",
                            "VerbForm=Inf",
                            265,
                            271,
                            id=4,
                            head=3,
                            deprel="ccomp",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 271, 272, id=5, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=opening_nbsp,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("«", "«", "PUNCT", None, 273, 274, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Tu",
                            "toi",
                            "PRON",
                            "Case=Nom|Emph=No|Number=Sing|Person=2|PronType=Prs",
                            275,
                            277,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "viens",
                            "venir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=2|Tense=Pres|VerbForm=Fin",
                            278,
                            283,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("?", "?", "PUNCT", None, 284, 285, id=4, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=opening_nnbsp,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("«", "«", "PUNCT", None, 286, 287, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Tu",
                            "toi",
                            "PRON",
                            "Case=Nom|Emph=No|Number=Sing|Person=2|PronType=Prs",
                            288,
                            290,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "viens",
                            "venir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=2|Tense=Pres|VerbForm=Fin",
                            291,
                            296,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word("?", "?", "PUNCT", None, 297, 298, id=4, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=multi_first,
            tokens=[
                SimpleNamespace(
                    words=[
                        word("«", "«", "PUNCT", None, 299, 300, id=1, head=3, deprel="punct"),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "Il",
                            "lui",
                            "PRON",
                            "Case=Nom|Emph=No|Gender=Masc|Number=Sing|Person=3|PronType=Prs",
                            301,
                            303,
                            id=2,
                            head=3,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "partit",
                            "partir",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Past|VerbForm=Fin",
                            304,
                            310,
                            id=3,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 310, 311, id=4, head=3, deprel="punct"),
                    ]
                ),
            ],
        ),
        SimpleNamespace(
            text=multi_second,
            tokens=[
                SimpleNamespace(
                    words=[
                        word(
                            "Elle",
                            "lui",
                            "PRON",
                            "Case=Nom|Emph=No|Gender=Fem|Number=Sing|Person=3|PronType=Prs",
                            312,
                            316,
                            id=1,
                            head=2,
                            deprel="nsubj",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(
                            "resta",
                            "rester",
                            "VERB",
                            "Mood=Ind|Number=Sing|Person=3|Tense=Past|VerbForm=Fin",
                            317,
                            322,
                            id=2,
                            head=0,
                            deprel="root",
                        ),
                    ]
                ),
                SimpleNamespace(
                    words=[
                        word(".", ".", "PUNCT", None, 322, 323, id=3, head=2, deprel="punct"),
                    ]
                ),
            ],
        ),
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(
        text,
        "fr",
        SourceDocument("french-book", "fixture:french", "French fixture"),
        run_id="french-regression",
        analyzed_at=datetime(2026, 8, 25, tzinfo=UTC),
    )

    expected = _load_regression_fixture("french_stanza_expected.json")
    assert MessageToDict(artifact, preserving_proto_field_name=True) == expected


def _french_parity_rows() -> list[dict]:
    """The shared fixture the Go French profile reads in french_parity_test.go."""
    text = (
        Path(__file__).parent.parent / "testdata" / "french_normalization_parity.jsonl"
    ).read_text(encoding="utf-8")
    return [json.loads(line) for line in text.splitlines() if line.strip()]


def test_french_canonical_lemma_matches_the_shared_parity_fixture() -> None:
    """Accents stay significant; only the canonical lemma folds U+2019."""
    rows = _french_parity_rows()
    assert rows, "the parity fixture must not be empty"
    for row in rows:
        assert Producer._canonical_lemma("fr", row["raw"]) == row["canonical"], row
    canonical = {row["raw"]: row["canonical"] for row in rows}
    assert canonical["où"] != canonical["ou"], "où and ou stay distinct"
    assert canonical["sûr"] != canonical["sur"], "sûr and sur stay distinct"
    assert canonical["aujourd\u2019hui"] == canonical["aujourd'hui"], (
        "both apostrophes share one identity"
    )


def test_french_spelling_variants_apply_from_version_11_only() -> None:
    """An analysis stamped with version 10 keeps the canonical lemma it recorded."""
    assert Producer._canonical_lemma("fr", "évènement") == "événement"
    assert Producer._canonical_lemma("fr", "coeur") == "cœur"
    assert Producer._canonical_lemma("fr", "évènement", version="10") == "évènement"
    assert Producer._canonical_lemma("fr", "coeur", version="10") == "coeur"
    assert producer_module.canonical_lemma("fr", "ognon", version="11") == "oignon"


def test_french_canonical_lemma_folds_apostrophe_but_keeps_the_raw_lemma() -> None:
    text = "aujourd\u2019hui"
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(words=[word(text, text, "ADV", None, 0, len(text))]),
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "fr")

    token = artifact.sentences[0].tokens[0]
    assert token.raw_lemma == "aujourd\u2019hui", "the raw lemma keeps the typographic apostrophe"
    assert token.canonical_lemma == "aujourd'hui", "only the canonical lemma folds U+2019"
    assert artifact.sentences[0].text == text, "the source text is never rewritten"


def test_french_normalization_profile_is_recorded() -> None:
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[])
    ).analyze("où", "fr")
    assert artifact.normalization_profile.name == "french"
    assert artifact.normalization_profile.version == producer_module.FRENCH_NORMALIZATION_VERSION


def _italian_parity_rows() -> list[dict]:
    """The shared fixture the Go Italian profile reads in italian_parity_test.go."""
    text = (
        Path(__file__).parent.parent / "testdata" / "italian_normalization_parity.jsonl"
    ).read_text(encoding="utf-8")
    return [json.loads(line) for line in text.splitlines() if line.strip()]


def test_italian_canonical_lemma_matches_the_shared_parity_fixture() -> None:
    """Accents stay significant; only the canonical lemma folds U+2019 and cleans edges."""
    rows = _italian_parity_rows()
    assert rows, "the parity fixture must not be empty"
    for row in rows:
        assert (
            Producer._canonical_lemma("it", row["raw"], version=row.get("version"))
            == row["canonical"]
        ), row
    canonical = {row["raw"]: row["canonical"] for row in rows if not row.get("version")}
    for accented, plain in (
        ("là", "la"),
        ("lì", "li"),
        ("dà", "da"),
        ("sé", "se"),
        ("né", "ne"),
        ("è", "e"),
        ("tè", "te"),
    ):
        assert canonical[accented] != canonical[plain], (accented, plain)
    assert canonical["po\u2019"] == canonical["po'"], "both apostrophes share one identity"
    assert canonical["S."] == "s", "trailing punctuation is edge decoration"
    assert canonical["1°"] == "1", "the degree sign is edge decoration"


def test_canonical_lemma_helper_selects_the_italian_version_tables() -> None:
    """The public helper applies each closed table from its introducing version."""
    assert Producer._canonical_lemma("it", "perchè", version="10") == "perchè"
    assert Producer._canonical_lemma("it", "perchè", version="11") == "perché"
    assert Producer._canonical_lemma("it", "po'", version="12") == "po'"
    assert Producer._canonical_lemma("it", "po'", version="13") == "poco"
    assert producer_module.canonical_lemma("it", "po'") == "poco"
    assert producer_module.canonical_lemma("it", "po'", version="custom") == "poco"


def test_version_predicate_treats_an_absent_version_as_active() -> None:
    """A missing version applies the active rules, like an unparseable one."""
    assert producer_module._version_at_least(None, 11) is True


def test_italian_full_lemmas_match_the_shared_fixture() -> None:
    """The Go presentation list and the producer's closed lists share one fixture."""
    path = Path(__file__).parent.parent / "testdata" / "italian_full_lemmas.txt"
    fixture = {line.strip() for line in path.read_text(encoding="utf-8").splitlines() if line}
    producer_list = {
        *(entry.headword for entry in producer_module.ITALIAN_PROCOMPLEMENTARI.values()),
        *producer_module.ITALIAN_PRONOMINAL_HEADWORDS.values(),
    }

    assert producer_list == fixture


def test_italian_canonical_lemma_cleans_edges_but_keeps_the_raw_lemma() -> None:
    text = "«Pietro»"
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(words=[word(text, text, "PROPN", None, 0, len(text))]),
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "it")

    token = artifact.sentences[0].tokens[0]
    assert token.raw_lemma == "«Pietro»", "the raw lemma keeps its edge punctuation"
    assert token.canonical_lemma == "pietro", "only the canonical lemma is cleaned"
    assert artifact.sentences[0].text == text, "the source text is never rewritten"
    assert artifact.normalization_profile.name == "italian"
    assert artifact.normalization_profile.version == "14"


def test_italian_accent_misspellings_share_one_canonical_identity() -> None:
    """A book that prints an accent misspelling studies the corrected word."""
    corrections = {
        "perchè": "perché",
        "poichè": "poiché",
        "finchè": "finché",
        "affinchè": "affinché",
        "benchè": "benché",
        "giacchè": "giacché",
        "dacchè": "dacché",
        "nonchè": "nonché",
        "allorchè": "allorché",
        "sicchè": "sicché",
        "caffé": "caffè",
        "E'": "è",
        "e'": "è",
    }
    for misspelled, corrected in corrections.items():
        assert Producer._canonical_lemma("it", misspelled) == corrected, misspelled


def test_italian_accent_misspellings_are_italian_only() -> None:
    """The closed accent table never changes another language's identity."""
    assert Producer._canonical_lemma("fr", "perchè") == "perchè"
    assert Producer._canonical_lemma("de", "perchè") == "perchè"


def test_italian_accent_correction_keeps_the_raw_lemma_and_source_text() -> None:
    text = "Perchè"
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(words=[word(text, "perchè", "PRON", None, 0, len(text))]),
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "it")

    token = artifact.sentences[0].tokens[0]
    assert token.raw_lemma == "perchè", "the raw lemma keeps the printed spelling"
    assert token.canonical_lemma == "perché", "only the canonical lemma is corrected"
    assert artifact.sentences[0].text == text, "the source text is never rewritten"


def test_italian_written_ordinals_are_emitted_num_and_keep_the_raw_lemma() -> None:
    """A Roman numeral or a digit ordinal is NUM, so it is never vocabulary."""
    text = "XVII 1° XIV"
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(
                    words=[
                        word(
                            "XVII",
                            "diciassettesimo",
                            "ADJ",
                            "Number=Sing|NumType=Ord",
                            0,
                            4,
                        )
                    ]
                ),
                SimpleNamespace(words=[word("1°", "1°", "ADJ", "Number=Sing|NumType=Ord", 5, 7)]),
                SimpleNamespace(
                    words=[word("XIV", "XIV", "ADJ", "Number=Sing|NumType=Ord", 8, 11)]
                ),
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "it")

    tokens = artifact.sentences[0].tokens
    assert [token.pos for token in tokens] == ["NUM", "NUM", "NUM"]
    assert [token.raw_lemma for token in tokens] == ["diciassettesimo", "1°", "XIV"]
    assert [token.canonical_lemma for token in tokens] == ["diciassettesimo", "1", "xiv"]
    assert artifact.sentences[0].text == text, "the source text is never rewritten"


def test_italian_spelled_out_ordinal_stays_an_adjective() -> None:
    """Only the written form is retagged; a spelled-out ordinal stays eligible."""
    text = "il diciassettesimo secolo"
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(words=[word("il", "il", "DET", "PronType=Art", 0, 2)]),
                SimpleNamespace(
                    words=[
                        word(
                            "diciassettesimo",
                            "diciassettesimo",
                            "ADJ",
                            "Number=Sing|NumType=Ord",
                            3,
                            18,
                        )
                    ]
                ),
                SimpleNamespace(words=[word("secolo", "secolo", "NOUN", "Number=Sing", 19, 25)]),
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "it")

    token = artifact.sentences[0].tokens[1]
    assert token.pos == "ADJ", "a spelled-out ordinal keeps its adjective"
    assert token.canonical_lemma == "diciassettesimo"


def test_italian_ordinal_retagging_ignores_lookalikes() -> None:
    """Lower-case words and a Roman-numeral noun are not ordinals."""
    text = "Mi di mille CD"
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                # Lower-case Roman-numeral letters are words, not numbers.
                SimpleNamespace(words=[word("Mi", "mi", "ADJ", "Number=Sing|NumType=Ord", 0, 2)]),
                SimpleNamespace(words=[word("di", "di", "ADP", None, 3, 5)]),
                SimpleNamespace(words=[word("mille", "mille", "NUM", None, 6, 11)]),
                # CD is a noun here; a Roman numeral ordinal must be an adjective.
                SimpleNamespace(words=[word("CD", "CD", "NOUN", "Number=Sing", 12, 14)]),
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "it")

    assert [token.pos for token in artifact.sentences[0].tokens] == ["ADJ", "ADP", "NUM", "NOUN"]


def test_french_written_ordinals_are_emitted_num_and_lookalikes_stay() -> None:
    """The ordinal rule serves French too: written ordinals are NUM, words stay.

    *XIXe*, *2e*, *IIIe* and *1er* keep their raw lemma but become NUM, so
    eligibility never counts them. The sentence-initial *Le*, *Ce*, *De* and
    *Me* are pronouns or determiners; a single Roman letter plus *e* is only an
    ordinal when the analyzer tags it NumType=Ord or a second letter makes it
    unambiguous, and a spelled-out ordinal stays an adjective.
    """
    text = "XIXe 2e IIIe 1er Le Ce De Me deuxième"
    words = [
        ("XIXe", "xixe", "ADJ", "Gender=Masc|Number=Sing|NumType=Ord", 0, 4),
        # Real Stanza gives 2e no NumType: the digit suffix alone marks it.
        ("2e", "2e", "ADJ", "Number=Sing", 5, 7),
        ("IIIe", "iiie", "ADJ", None, 8, 12),
        ("1er", "1er", "ADJ", "Number=Sing|NumType=Ord", 13, 16),
        ("Le", "le", "DET", "Definite=Def|PronType=Art", 17, 19),
        ("Ce", "ce", "PRON", "PronType=Dem", 20, 22),
        ("De", "de", "ADP", None, 23, 25),
        ("Me", "me", "PRON", None, 26, 28),
        ("deuxième", "deuxième", "ADJ", "Number=Sing|NumType=Ord", 29, 37),
    ]
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(words=[word(w[0], w[1], w[2], w[3], w[4], w[5])]) for w in words
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "fr")

    tokens = artifact.sentences[0].tokens
    assert [token.pos for token in tokens] == [
        "NUM",
        "NUM",
        "NUM",
        "NUM",
        "DET",
        "PRON",
        "ADP",
        "PRON",
        "ADJ",
    ]
    assert [token.raw_lemma for token in tokens] == [w[1] for w in words]
    assert [token.canonical_lemma for token in tokens] == [
        "xixe",
        "2e",
        "iiie",
        "1er",
        "le",
        "ce",
        "de",
        "me",
        "deuxième",
    ]
    assert artifact.normalization_profile.version == producer_module.FRENCH_NORMALIZATION_VERSION
    assert artifact.sentences[0].text == text, "the source text is never rewritten"


def test_french_written_ordinal_retags_without_an_adjective_reading() -> None:
    """A French written ordinal is NUM whatever the analyzer's UPOS."""
    sentence = _french_producer_sentence(
        ("2e", "2e", "NOUN", "Number=Sing"),
        ("XIXe", "xixe", "ADV", "NumType=Ord"),
        ("Le", "le", "ADJ", None),
        ("Ce", "ce", "ADJ", None),
    )

    artifact = _analyze_french_sentence(sentence)

    assert [token.pos for token in artifact.sentences[0].tokens] == ["NUM", "NUM", "ADJ", "ADJ"]
    assert [token.raw_lemma for token in artifact.sentences[0].tokens][:2] == ["2e", "xixe"]


def test_italian_ordinal_retag_still_requires_an_adjective() -> None:
    """Italian keeps its rule: only an ADJ with NumType=Ord becomes NUM."""
    sentence = SimpleNamespace(
        text="Il XIX secolo",
        tokens=[
            SimpleNamespace(words=[word("Il", "il", "DET", None, 0, 2)]),
            SimpleNamespace(words=[word("XIX", "XIX", "NOUN", "NumType=Ord", 3, 6)]),
            SimpleNamespace(words=[word("secolo", "secolo", "NOUN", None, 7, 13)]),
        ],
    )

    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    ).analyze(sentence.text, "it")

    assert [token.pos for token in artifact.sentences[0].tokens] == ["DET", "NOUN", "NOUN"]


def test_ordinal_rule_ignores_a_lone_roman_letter_tagged_as_an_adjective() -> None:
    """A single Roman letter plus *e* is a word, not an ordinal, without NumType."""
    text = "Le"
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                # Le is normally a determiner; retagging must not rely on that.
                SimpleNamespace(words=[word("Le", "le", "ADJ", None, 0, 2)]),
            ],
        )
    ]
    artifact = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    ).analyze(text, "fr")

    assert artifact.sentences[0].tokens[0].pos == "ADJ"


def _greek_stub_sentence(text: str, tokens: list[Any]):
    sentence = SimpleNamespace(text=text, tokens=tokens)
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )
    return producer.analyze(text, "el").sentences[0]


def test_greek_written_ordinals_are_emitted_num_and_keep_the_raw_lemma() -> None:
    """Digit and keraia ordinals are NUM, so eligibility never counts them.

    *5ο*, *1η* and *20ό* are digit ordinals; *Αʹ* (U+0374), *Βʹ* (the NFC U+02B9
    form) and *Γ΄* (U+0384, with the keraia only on the raw lemma) are keraia
    numerals. *Δ´* uses U+00B4 as its keraia.
    """
    text = "5ο 1η 20ό Α\u0374 Β\u02b9 Γ\u0384 Δ\u00b4"
    tokens = [
        token("5ο", word("5ο", "5ος", "ADJ", "Case=Acc|Gender=Masc|Number=Sing|NumType=Ord", 0, 2)),
        token("1η", word("1η", "1ος", "ADJ", "Case=Nom|Gender=Fem|Number=Sing|NumType=Ord", 3, 5)),
        token(
            "20ό",
            word("20ό", "20ος", "ADJ", "Case=Acc|Gender=Masc|Number=Sing|NumType=Ord", 6, 9),
        ),
        token("Α\u0374", word("Α\u0374", "Α\u0374", "ADJ", "Case=Acc|Gender=Neut", 10, 12)),
        token("Β\u02b9", word("Β\u02b9", "Β\u02b9", "ADJ", "Case=Acc|Gender=Masc", 13, 15)),
        # The analyzer drops the keraia from this token's surface but keeps it
        # on the raw lemma.
        token("Γ", word("Γ", "Γ\u0384", "NOUN", "Case=Nom|Gender=Neut", 16, 18)),
        token("Δ\u00b4", word("Δ\u00b4", "Δ\u00b4", "NOUN", "Case=Nom|Gender=Neut", 19, 21)),
    ]

    sentence = _greek_stub_sentence(text, tokens)

    assert [candidate.pos for candidate in sentence.tokens] == ["NUM"] * 7
    assert [candidate.raw_lemma for candidate in sentence.tokens] == [
        "5ος",
        "1ος",
        "20ος",
        "Α\u0374",
        "Β\u02b9",
        "Γ\u0384",
        "Δ\u00b4",
    ]
    assert sentence.text == text, "the source text is never rewritten"


@pytest.mark.parametrize(
    "surface",
    [
        "5ο",
        "5ό",
        "5ος",
        "5ός",
        "5ου",
        "5ού",
        "5ους",
        "5ούς",
        "5ον",
        "5όν",
        "5οι",
        "5οί",
        "5ων",
        "5ών",
        "5η",
        "5ή",
        "5ης",
        "5ής",
        "5ην",
        "5ήν",
        "5ες",
        "5ές",
        "5α",
        "5ά",
        "5ε",
        "5έ",
    ],
)
def test_greek_digit_ordinal_surface_matches_every_reviewed_inflection(surface: str) -> None:
    assert producer_module._is_greek_digit_ordinal_surface(surface)


@pytest.mark.parametrize("surface", ["5", "5ω", "5όυ", "5όυς", "5ηςς", "5αα", "5εσ", "ό5ο"])
def test_greek_digit_ordinal_surface_rejects_lookalikes(surface: str) -> None:
    assert not producer_module._is_greek_digit_ordinal_surface(surface)


def test_greek_spelled_out_ordinals_and_accented_words_stay_adjectives() -> None:
    """Only written ordinals are retagged; a spelled-out one or an acute stays."""
    text = "πρώτος γιατί στου' ΑΒΓΔ\u02b9 μία\u0301"
    tokens = [
        token("πρώτος", word("πρώτος", "πρώτος", "ADJ", "Case=Nom|Gender=Masc|NumType=Ord", 0, 6)),
        token("γιατί", word("γιατί", "γιατί", "ADV", None, 7, 12)),
        # A noun ending in an apostrophe is not a keraia numeral.
        token("στου'", word("στου'", "στου'", "NOUN", None, 13, 18)),
        # Four letters plus a keraia is not a numeral.
        token("ΑΒΓΔ\u02b9", word("ΑΒΓΔ\u02b9", "ΑΒΓΔ\u02b9", "ADJ", None, 19, 24)),
        # A short adjective ending in a combining acute is a word, not a numeral.
        token("μία\u0301", word("μία\u0301", "μία\u0301", "ADJ", None, 25, 29)),
    ]

    sentence = _greek_stub_sentence(text, tokens)

    assert [candidate.pos for candidate in sentence.tokens] == ["ADJ", "ADV", "NOUN", "ADJ", "ADJ"]


def test_normalization_identity_matches_the_recorded_profile() -> None:
    """Capabilities report the same identity the artifact records (ADR 0107)."""
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[])
    )
    for language in producer_module.NORMALIZATION_PROFILES:
        artifact = producer.analyze("x", language)
        assert producer.normalization_identity(language) == (
            artifact.normalization_profile.name,
            artifact.normalization_profile.version,
        )
    assert Producer(
        normalization_profile="custom", normalization_version="9"
    ).normalization_identity("de") == ("custom", "9")


def test_french_elision_contraction_and_clitic_expansion() -> None:
    """MWT expansion keeps each component and its dependency head."""
    text = "L'homme s'habille, d'accord, va-t-il."
    words = [
        ("L'", "le", "DET", 0, 2, 1, 2, "det"),
        ("homme", "homme", "NOUN", 2, 7, 2, 0, "root"),
        ("s'", "se", "PRON", 8, 10, 3, 4, "expl:pv"),
        ("habille", "habiller", "VERB", 10, 17, 4, 2, "acl"),
        ("d'", "de", "ADP", 19, 21, 5, 6, "case"),
        ("accord", "accord", "NOUN", 21, 27, 6, 2, "conj"),
        ("va", "aller", "VERB", 29, 31, 7, 0, "root"),
        # Edge punctuation is stripped from the surface, so -t- becomes t; the
        # raw lemma and its span are preserved.
        ("t", "il", "PRON", 31, 34, 8, 7, "expl"),
        ("il", "lui", "PRON", 34, 36, 9, 7, "nsubj"),
        (".", ".", "PUNCT", 36, 37, 10, 7, "punct"),
    ]
    sentences = [
        SimpleNamespace(
            text=text,
            tokens=[
                SimpleNamespace(
                    words=[
                        word(w[0], w[1], w[2], None, w[3], w[4], id=w[5], head=w[6], deprel=w[7])
                    ]
                )
                for w in words
            ],
        )
    ]
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    )

    artifact = producer.analyze(text, "fr")

    tokens = artifact.sentences[0].tokens
    assert [token.surface for token in tokens] == [w[0] for w in words]
    by_surface = {token.surface: token for token in tokens}
    # Elision: the elided article and pronoun expand on the content word.
    assert by_surface["L'"].pos == "DET"
    assert by_surface["L'"].raw_lemma == "le"
    assert (by_surface["L'"].location.start_offset, by_surface["L'"].location.end_offset) == (0, 2)
    assert by_surface["s'"].raw_lemma == "se"
    assert by_surface["habille"].canonical_lemma == "habiller"
    # Contraction: d' + accord keep the preposition and the noun.
    assert by_surface["d'"].pos == "ADP"
    assert by_surface["accord"].canonical_lemma == "accord"
    # Inversion clitic: the verb keeps aller and the clitic stays a PRON.
    assert by_surface["va"].canonical_lemma == "aller"
    assert by_surface["t"].pos == "PRON"
    assert by_surface["il"].raw_lemma == "lui"
    # Morphology and dependency heads survive the mapping.
    assert tokens[1].head == 1, "homme is the root"
    assert tokens[4].dependency == "case"
    assert tokens[5].head == 1, "accord attaches to homme's ordinal"
    assert artifact.normalization_profile.name == "french"


def _french_stub_sentence(text: str, tokens: list[Any]):
    sentence = SimpleNamespace(text=text, tokens=tokens)
    sentence.ents = []
    producer = Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    )
    return producer.analyze(text, "fr").sentences[0]


def test_french_rejoins_a_split_compound_as_the_dictionary_headword() -> None:
    """*rendez-vous* is one NOUN, and a head naming the dropped half follows it."""
    text = "Notre rendez-vous approche ."
    tokens = [
        token("Notre", word("Notre", "son", "DET", None, 0, 5, id=1, head=2, deprel="det")),
        token(
            "rendez",
            word(
                "rendez",
                "rendre",
                "NOUN",
                "Gender=Masc|Number=Sing",
                6,
                12,
                id=2,
                head=4,
                deprel="obj",
            ),
        ),
        token("-vous", word("vous", "vous", "PRON", None, 12, 17, id=3, head=2, deprel="appos")),
        token("approche", word("approche", "approcher", "VERB", None, 18, 26, id=4, head=0)),
        token(".", word(".", ".", "PUNCT", None, 27, 28, id=5, head=3, deprel="punct")),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == [
        "Notre",
        "rendez-vous",
        "approche",
        ".",
    ]
    merged = sentence.tokens[1]
    assert (merged.canonical_lemma, merged.pos) == ("rendez-vous", "NOUN")
    assert (merged.location.start_offset, merged.location.end_offset) == (6, 17)
    assert merged.morphology == {"Gender": "Masc", "Number": "Sing"}
    assert sentence.tokens[3].head == 1, "the dropped half's dependents follow the merged word"


def test_french_imperative_clitic_split_is_not_remerged_into_the_noun() -> None:
    """*Rendez-vous à la gare* keeps its imperative reading, not the noun."""
    text = "Rendez-vous à la gare ."
    tokens = [
        token(
            "Rendez",
            word(
                "Rendez",
                "rendre",
                "VERB",
                "Mood=Imp|Number=Plur|Person=2|Tense=Pres|VerbForm=Fin",
                0,
                6,
                id=1,
                head=0,
            ),
        ),
        token("-vous", word("vous", "vous", "PRON", None, 6, 11, id=2, head=1, deprel="obj")),
        token("à", word("à", "à", "ADP", None, 12, 13, id=3, head=6, deprel="case")),
        token("la", word("la", "le", "DET", None, 14, 16, id=4, head=6, deprel="det")),
        token("gare", word("gare", "gare", "NOUN", None, 17, 21, id=5, head=1, deprel="obl")),
        token(".", word(".", ".", "PUNCT", None, 22, 23, id=6, head=1, deprel="punct")),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == [
        "Rendez",
        "vous",
        "à",
        "la",
        "gare",
        ".",
    ]
    assert (sentence.tokens[0].canonical_lemma, sentence.tokens[0].pos) == ("rendre", "VERB")


def test_french_inversion_keeps_an_auxiliary_host_as_aux() -> None:
    """*Qui êtes-vous ?* splits *être* as AUX, so it stays vocabulary-ineligible."""
    sentence = _french_producer_sentence(
        ("Qui", "qui", "PRON", None),
        (
            "êtes-vous",
            "être",
            "AUX",
            "Mood=Ind|Number=Plur|Person=2|Tense=Pres|VerbForm=Fin",
        ),
    )
    sentence.text = "Qui êtes-vous ?"

    artifact = _analyze_french_sentence(sentence)

    assert [
        (token.surface, token.canonical_lemma, token.pos) for token in artifact.sentences[0].tokens
    ] == [
        ("Qui", "qui", "PRON"),
        ("êtes", "être", "AUX"),
        ("vous", "vous", "PRON"),
    ]


def test_french_rejoins_presqu_ile_as_one_noun() -> None:
    text = "La presqu'île est belle."
    tokens = [
        token("La", word("La", "le", "DET", None, 0, 2, id=1, head=2, deprel="det")),
        token(
            "presqu'",
            word("presqu'", "presque", "ADJ", None, 3, 10, id=2, head=3, deprel="amod"),
        ),
        token("île", word("île", "île", "NOUN", None, 10, 13, id=3, head=4, deprel="nsubj")),
        token("est", word("est", "être", "AUX", None, 14, 17, id=4, head=0)),
        token("belle", word("belle", "beau", "ADJ", None, 18, 23, id=5, head=4, deprel="xcomp")),
        token(".", word(".", ".", "PUNCT", None, 23, 24, id=6, head=4, deprel="punct")),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == [
        "La",
        "presqu'île",
        "est",
        "belle",
        ".",
    ]
    merged = sentence.tokens[1]
    assert (merged.canonical_lemma, merged.pos) == ("presqu'île", "NOUN")
    assert (merged.dependency, merged.head) == ("nsubj", 2)


def test_french_rejoins_a_dated_compound_form_to_its_current_headword() -> None:
    """*entr'ouvrit* is a form of the dated *entr'ouvrir*, so it is *entrouvrir*."""
    text = "Elle entr'ouvrit la porte."
    tokens = [
        token("Elle", word("Elle", "lui", "PRON", None, 0, 4, id=1, head=2, deprel="nsubj")),
        token("entr'", word("entr'", "entrer", "VERB", None, 5, 10, id=2, head=0)),
        token(
            "ouvrit",
            word("ouvrit", "ouvrir", "VERB", None, 10, 16, id=3, head=2, deprel="xcomp"),
        ),
        token("la", word("la", "le", "DET", None, 17, 19, id=4, head=5, deprel="det")),
        token("porte", word("porte", "porte", "NOUN", None, 20, 25, id=5, head=2, deprel="obj")),
        token(".", word(".", ".", "PUNCT", None, 25, 26, id=6, head=2, deprel="punct")),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == [
        "Elle",
        "entr'ouvrit",
        "la",
        "porte",
        ".",
    ]
    merged = sentence.tokens[1]
    assert (merged.canonical_lemma, merged.pos) == ("entrouvrir", "VERB")
    assert merged.raw_lemma == "ouvrir", "the raw lemma is the analyzer's source word"
    assert (merged.dependency, merged.head) == ("root", 1), "the compound is the sentence root"


def test_french_keeps_whole_compounds_and_unlisted_hyphen_pairs_split() -> None:
    """A whole compound is untouched; a pair the dictionary does not hold stays split."""
    text = "aujourd'hui dit-il."
    tokens = [
        token("aujourd'hui", word("aujourd'hui", "aujourd'hui", "ADV", None, 0, 11, id=1)),
        token("dit", word("dit", "dire", "VERB", None, 12, 15, id=2, head=0)),
        token("-il", word("il", "lui", "PRON", None, 15, 18, id=3, head=2, deprel="nsubj")),
        token(".", word(".", ".", "PUNCT", None, 18, 19, id=4, head=2, deprel="punct")),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == ["aujourd'hui", "dit", "il", "."]


def test_french_verb_plus_clitic_cluster_stays_split() -> None:
    """A dictionary-listed inversion is still a verb phrase, not one compound."""
    text = "Y a-t-il un danger ?"
    tokens = [
        token("Y", word("Y", "y", "PRON", None, 0, 1, id=1, head=3, deprel="obl")),
        token("a", word("a", "avoir", "AUX", None, 2, 3, id=2, head=0)),
        token("-t-il", word("il", "lui", "PRON", None, 3, 8, id=3, head=2, deprel="nsubj")),
        token("un", word("un", "un", "DET", None, 9, 11, id=4, head=5, deprel="det")),
        token("danger", word("danger", "danger", "NOUN", None, 12, 18, id=5, head=2, deprel="obj")),
        token("?", word("?", "?", "PUNCT", None, 19, 20, id=6, head=2, deprel="punct")),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == ["Y", "a", "il", "un", "danger", "?"]


@pytest.mark.parametrize(
    ("elided", "word_text"),
    [("l'", "île"), ("d'", "accord"), ("qu'", "il"), ("jusqu'", "à")],
)
def test_french_never_merges_an_elided_function_word(elided: str, word_text: str) -> None:
    text = f"{elided}{word_text} fin"
    tokens = [
        token(elided, word(elided, word_text, "DET", None, 0, len(elided))),
        token(
            word_text,
            word(word_text, word_text, "NOUN", None, len(elided), len(text) - 4, id=2, head=0),
        ),
        token("fin", word("fin", "fin", "NOUN", None, len(text) - 3, len(text), id=3, head=2)),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == [elided, word_text, "fin"]


def test_french_compound_headword_guard_shares_the_closed_lexicon() -> None:
    """The guard #3907 reuses answers for lexical compounds only."""
    assert french_compound_headword("rendez-vous") == ("rendez-vous", "NOUN")
    assert french_compound_headword("presqu’île") == ("presqu'île", "NOUN")
    assert french_compound_headword("chez-soi") == ("chez-soi", "NOUN")
    assert french_compound_headword("celui-là") == ("celui-là", "PRON")
    # A dictionary-listed verb plus clitic is a verb phrase, not a compound.
    for cluster in ("a-t-il", "appelez-vous", "savez-vous", "Excusez-moi", "puis-je", "Vas-y"):
        assert french_compound_headword(cluster) is None, cluster
    assert french_is_elided_function_word("Qu'")
    assert not french_is_elided_function_word("presqu'")


def test_french_clitic_split_recovers_the_verb_and_the_chained_clitics() -> None:
    """A closed suffix chain splits *donne-le-moi* into its three words."""
    assert french_clitic_split("Donne-le-moi", "INTJ") == (5, ("le", "moi"), "donner")
    assert french_clitic_split("Attends-moi", "INTJ") == (7, ("moi",), "attendre")
    assert french_clitic_split("Prends-en", "INTJ") == (6, ("en",), "prendre")
    assert french_clitic_split("Donne-m'en", "INTJ") == (5, ("m'en",), "donner")
    assert french_clitic_split("Va-t'en", "INTJ") == (2, ("t'en",), "aller")


def test_french_clitic_split_handles_vas_y_by_the_suffix_rule_not_the_lexicon() -> None:
    """*Vas-y* is absent from the compound lexicon, so only the suffix rule can split it."""
    assert french_compound_headword("Vas-y") is None
    assert french_clitic_split("Vas-y", "INTJ") == (3, ("y",), "aller")


def test_french_clitic_split_handles_a_reviewed_future_inversion() -> None:
    """*ferons* is a form of faire, never the unrelated verb *ferrer*."""
    assert french_clitic_split("ferons-nous", "VERB") == (6, ("nous",), "faire")
    assert french_clitic_split("zapperons-nous", "VERB") is None


@pytest.mark.parametrize(
    ("surface", "upos"),
    [
        ("rendez-vous", "NOUN"),
        ("chez-soi", "NOUN"),
        ("malgré-nous", "NOUN"),
        # The inversion subject pronouns are not in this ticket's table, so a
        # whole form that carries one is left as the analyzer produced it.
        ("a-t-il", "AUX"),
        ("puis-je", "VERB"),
        ("t-elle", "PRON"),
        # A non-verb reading is a lexical form, never an imperative cluster.
        ("bonjour-moi", "NOUN"),
        # No Study-frequency verb restores from the host.
        ("zorglub-moi", "INTJ"),
        ("assieds-toi", "VERB"),
    ],
)
def test_french_clitic_split_leaves_guarded_and_unrecoverable_forms_alone(
    surface: str, upos: str
) -> None:
    assert french_clitic_split(surface, upos) is None


def test_french_imperative_host_lemmas_are_in_the_study_frequency_table() -> None:
    """Every reviewed host form names a verb the learner could study."""
    table = french_study_frequency()
    for host, lemma in FRENCH_IMPERATIVE_HOST_LEMMAS.items():
        assert lemma in table, (host, lemma)


def test_french_clitic_split_treats_a_verb_phrase_headword_as_a_split() -> None:
    """A dictionary entry that is a verb plus clitic is a phrase, not a compound."""
    assert french_compound_headword("excusez-moi") is None
    assert french_compound_headword("casse-toi") is None
    assert french_clitic_split("excusez-moi", "INTJ") == (7, ("moi",), "excuser")
    assert french_clitic_split("casse-toi", "VERB") == (5, ("toi",), "casser")


def test_french_clitic_split_rejects_a_non_verb_host() -> None:
    """*chez*- plus a clitic is not an imperative, whatever the ending rule says."""
    assert french_clitic_split("chez-nous", "INTJ") is None
    assert french_clitic_split("chez-moi", "INTJ") is None


def test_french_clitic_split_keeps_the_host_morphology_and_marks_an_inversion() -> None:
    """A finite inversion's *vous* is a subject; an imperative's is an object."""
    inversion = _analyze_french_sentence(
        _french_producer_sentence(
            ("Êtes-vous", "être", "VERB", "Mood=Ind|Number=Plur|Person=2|Tense=Pres|VerbForm=Fin")
        )
    ).sentences[0]
    assert [(token.surface, token.pos, token.dependency) for token in inversion.tokens] == [
        ("Êtes", "VERB", "root"),
        ("vous", "PRON", "nsubj"),
    ]
    assert inversion.tokens[0].morphology == {
        "Mood": "Ind",
        "Number": "Plur",
        "Person": "2",
        "Tense": "Pres",
        "VerbForm": "Fin",
    }

    imperative = _analyze_french_sentence(
        _french_producer_sentence(
            ("tenez-vous", "tenir", "VERB", "Mood=Imp|Number=Plur|Person=2|Tense=Pres|VerbForm=Fin")
        )
    ).sentences[0]
    assert [(token.surface, token.pos, token.dependency) for token in imperative.tokens] == [
        ("tenez", "VERB", "root"),
        ("vous", "PRON", "obj"),
    ]
    assert imperative.tokens[0].morphology["Mood"] == "Imp"


def test_french_splits_a_hyphenated_clitic_cluster_and_keeps_the_parse() -> None:
    """*Donne-le-moi* becomes donner VERB plus le/moi PRON on their own spans."""
    text = "Donne-le-moi avant ce soir."
    tokens = [
        token(
            "Donne-le-moi",
            word("Donne-le-moi", "donne-le-moi", "INTJ", None, 0, 12, id=1, head=0, deprel="root"),
        ),
        token("avant", word("avant", "avant", "ADP", None, 13, 18, id=2, head=1, deprel="case")),
        token("ce", word("ce", "ce", "DET", None, 19, 21, id=3, head=4, deprel="det")),
        token("soir", word("soir", "soir", "NOUN", None, 22, 26, id=4, head=1, deprel="obl")),
        token(".", word(".", ".", "PUNCT", None, 26, 27, id=5, head=1, deprel="punct")),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == [
        "Donne",
        "le",
        "moi",
        "avant",
        "ce",
        "soir",
        ".",
    ]
    assert [(token.location.start_offset, token.location.end_offset) for token in sentence.tokens][
        :3
    ] == [(0, 5), (6, 8), (9, 12)]
    assert [(token.raw_lemma, token.pos) for token in sentence.tokens][:3] == [
        ("donner", "VERB"),
        ("le", "PRON"),
        ("moi", "PRON"),
    ]
    assert sentence.tokens[1].head == sentence.tokens[2].head == 0, "the clitics head to the verb"
    assert sentence.tokens[3].head == 0, "the dropped-lookalike governor still resolves"
    assert len(sentence.multiword_tokens) == 1
    multiword = sentence.multiword_tokens[0]
    assert multiword.written_form == "Donne-le-moi"
    assert (multiword.first_word_ordinal, multiword.last_word_ordinal) == (0, 2)
    assert (multiword.location.start_offset, multiword.location.end_offset) == (0, 12)


def test_french_splits_vas_y_and_an_elided_clitic_into_words() -> None:
    """*Vas-y* gives aller + y, and *Donne-m'en* gives donner + m' + en."""
    vas = _analyze_french_sentence(
        _french_producer_sentence(("Vas-y", "vas-y", "INTJ", None))
    ).sentences[0]
    assert [(token.surface, token.canonical_lemma, token.pos) for token in vas.tokens] == [
        ("Vas", "aller", "VERB"),
        ("y", "y", "PRON"),
    ]

    elided = _analyze_french_sentence(
        _french_producer_sentence(("Donne-m'en", "donne-m'en", "INTJ", None))
    ).sentences[0]
    assert [(token.surface, token.canonical_lemma, token.pos) for token in elided.tokens] == [
        ("Donne", "donner", "VERB"),
        ("m'", "me", "PRON"),
        ("en", "en", "PRON"),
    ]
    assert [
        (token.location.start_offset, token.location.end_offset) for token in elided.tokens
    ] == [
        (0, 5),
        (6, 8),
        (8, 10),
    ]


def test_french_clitic_repair_leaves_an_already_split_cluster_alone() -> None:
    """A cluster the analyzer already splits is separate tokens and never rejoined."""
    tokens = [
        token("Va", word("Va", "aller", "VERB", None, 0, 2, id=1, head=0)),
        token("t'", word("t'", "te", "PRON", None, 3, 5, id=2, head=1, deprel="obj")),
        token("en", word("en", "en", "PRON", None, 5, 7, id=3, head=1, deprel="obl")),
    ]

    repaired = repair_french_clitic_tokens(tokens)

    assert repaired == tokens


def test_french_clitic_repair_leaves_a_cluster_without_offsets_alone() -> None:
    """A word without analyzer offsets keeps its cluster rather than dangle."""
    broken = SimpleNamespace(
        text="Donne-moi",
        start_char=0,
        end_char=9,
        words=[
            SimpleNamespace(
                text="Donne-moi",
                lemma="donner",
                upos="VERB",
                feats=None,
                start_char=None,
                end_char=9,
                id=1,
                head=0,
                deprel="root",
                xpos=None,
            )
        ],
    )

    assert repair_french_clitic_tokens([broken]) == [broken]


def test_french_clitic_host_rejects_decoration_and_too_short_a_host() -> None:
    """Edge punctuation and a one-letter host keep the written form whole."""
    assert french_clitic_split("Donne-moi!", "VERB") is None
    assert french_clitic_split("a-y", "VERB") is None


def test_french_host_lemma_candidates_follow_the_ending_rule() -> None:
    """Unreviewed endings generate candidates before the frequency table rejects them."""
    for cluster in ("zzzons-nous", "zzzes-moi", "zzzis-moi", "zzzit-moi"):
        assert french_clitic_split(cluster, "VERB") is None, cluster


def test_french_compound_run_skips_a_multiword_token_and_a_space() -> None:
    """A run that meets a Multiword token or an internal space stops merging."""
    multiword = [
        token("rendez", word("rendez", "rendre", "NOUN", None, 0, 6, id=1)),
        token(
            "vous",
            word("vous", "vous", "PRON", None, 6, 10, id=2),
            word("vous", "vous", "PRON", None, 10, 14, id=3),
        ),
    ]
    assert producer_module._french_compound_run(multiword, 0) is None

    spaced = [
        token("rendez", word("rendez", "rendre", "NOUN", None, 0, 6, id=1)),
        token("vous x", word("vous", "vous", "PRON", None, 6, 12, id=2)),
    ]
    assert producer_module._french_compound_run(spaced, 0) is None


def test_french_joined_surface_rejects_whitespace() -> None:
    assert producer_module._french_joined_surface([token("a b")], 0, 0) is None


def _french_imperative_host() -> Any:
    return token(
        "Rendez",
        word(
            "Rendez",
            "rendre",
            "VERB",
            "Mood=Imp|Number=Plur|Person=2|Tense=Pres|VerbForm=Fin",
            0,
            6,
            id=1,
        ),
    )


def test_french_imperative_guard_stops_at_a_tight_multiword_token() -> None:
    """A Multiword token is no single reading, so the guard cannot confirm a clitic."""
    tokens = [
        _french_imperative_host(),
        token(
            "-vous",
            word("vous", "vous", "PRON", None, 6, 10, id=2),
            word("vous", "vous", "PRON", None, 10, 14, id=3),
        ),
    ]

    assert producer_module._french_split_reads_as_imperative_clitic(tokens, 0) is False


@pytest.mark.parametrize("upos", ["", "PUNCT"])
def test_french_imperative_guard_skips_a_word_with_no_lexical_reading(upos: str) -> None:
    """A PUNCT or UPOS-less word is skipped for the clitic that follows it."""
    tokens = [
        _french_imperative_host(),
        token("-", word("-", "-", upos, None, 6, 7, id=2)),
        token("vous", word("vous", "vous", "PRON", None, 7, 11, id=3)),
        token("!", word("!", "!", "PUNCT", None, 11, 12, id=4)),
    ]

    assert producer_module._french_split_reads_as_imperative_clitic(tokens, 0) is True


def test_dialogue_offsets_return_none_when_a_token_is_missing() -> None:
    assert producer_module._source_token_spans([["absent"]], "") is None


def test_french_head_guard_rejects_a_self_or_out_of_range_head() -> None:
    exception = FrenchLemmaException(
        lemma="semblant",
        head_lemma="faire",
        head_dependencies=frozenset({"obj"}),
    )
    self_head = [SimpleNamespace(head=0, dependency="obj", canonical_lemma="faire")]
    assert producer_module.Producer._french_head_matches(self_head, 0, exception) is False

    out_of_range = [SimpleNamespace(head=5, dependency="obj", canonical_lemma="faire")]
    assert producer_module.Producer._french_head_matches(out_of_range, 0, exception) is False


def _french_producer_sentence(*parts: tuple[str, str, str, str | None]) -> SimpleNamespace:
    """Build one French sentence from (surface, lemma, upos, feats) words."""
    tokens = []
    offset = 0
    for surface, lemma, upos, feats in parts:
        end = offset + len(surface)
        tokens.append(SimpleNamespace(words=[word(surface, lemma, upos, feats, offset, end)]))
        offset = end + 1
    text = " ".join(part[0] for part in parts) + "."
    return SimpleNamespace(text=text, tokens=tokens)


def _analyze_french_sentence(sentence: SimpleNamespace) -> Any:
    return Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=[sentence])
    ).analyze(sentence.text, "fr")


def test_french_negative_plus_is_retagged_part_and_keeps_its_lemma() -> None:
    """A negative *plus* becomes UD's negation particle, never vocabulary."""
    sentence = _french_producer_sentence(
        ("Il", "lui", "PRON", None),
        ("ne", "ne", "ADV", None),
        ("boit", "boire", "VERB", None),
        ("plus", "plus", "ADV", "Polarity=Neg"),
        ("jamais", "jamais", "ADV", "Polarity=Neg"),
    )

    artifact = _analyze_french_sentence(sentence)

    tokens = artifact.sentences[0].tokens
    assert [token.pos for token in tokens] == ["PRON", "ADV", "VERB", "PART", "ADV"]
    assert tokens[3].raw_lemma == "plus"
    assert tokens[3].canonical_lemma == "plus", "only the UPOS changes"
    assert artifact.sentences[0].text == sentence.text, "the source text is never rewritten"


def test_french_comparative_and_quantity_plus_keep_their_adverb() -> None:
    """Stanza marks only the negative *plus*, so these stay eligible."""
    sentence = _french_producer_sentence(
        ("Il", "lui", "PRON", None),
        ("est", "être", "VERB", None),
        ("plus", "plus", "ADV", None),
        ("étroit", "étroit", "ADJ", None),
        ("mais", "mais", "CCONJ", None),
        ("plus", "plus", "ADV", None),
        ("d'un", "de", "ADP", None),
        ("million", "million", "NOUN", None),
        ("restent", "rester", "VERB", None),
    )

    tokens = _analyze_french_sentence(sentence).sentences[0].tokens

    assert [tokens[2].pos, tokens[5].pos] == ["ADV", "ADV"]


def test_french_guere_and_jamais_stay_vocabulary_despite_polarity() -> None:
    """The rule is a closed list: other Polarity=Neg adverbs are untouched."""
    sentence = _french_producer_sentence(
        ("Il", "lui", "PRON", None),
        ("ne", "ne", "ADV", None),
        ("boit", "boire", "VERB", None),
        ("guère", "guère", "ADV", "Polarity=Neg"),
        ("et", "et", "CCONJ", None),
        ("ne", "ne", "ADV", None),
        ("vient", "venir", "VERB", None),
        ("jamais", "jamais", "ADV", "Polarity=Neg"),
    )

    tokens = _analyze_french_sentence(sentence).sentences[0].tokens

    assert [tokens[3].pos, tokens[7].pos] == ["ADV", "ADV"]


def test_french_negative_plus_retagging_ignores_other_parts_of_speech() -> None:
    """Only an adverb *plus* is retagged; a noun keeps its UPOS."""
    sentence = _french_producer_sentence(
        ("le", "le", "DET", None),
        ("plus", "plus", "NOUN", "Polarity=Neg"),
    )

    tokens = _analyze_french_sentence(sentence).sentences[0].tokens

    assert [token.pos for token in tokens] == ["DET", "NOUN"]


def _multiword_producer(sentence_tokens: list[Any]) -> Producer:
    sentences = [SimpleNamespace(text="Er geht zum Haus", tokens=sentence_tokens)]
    return Producer(
        pipeline_factory=lambda _language: lambda _value: SimpleNamespace(sentences=sentences)
    )


def _zum_tokens(zu_lemma: str = "zu", dem_lemma: str = "der") -> list[Any]:
    return [
        SimpleNamespace(
            text="Er", words=[word("Er", "er", "PRON", None, 0, 2, id=1, head=2, deprel="nsubj")]
        ),
        SimpleNamespace(
            text="geht",
            words=[word("geht", "gehen", "VERB", None, 3, 7, id=2, head=0, deprel="root")],
        ),
        SimpleNamespace(
            text="zum",
            start_char=8,
            end_char=11,
            words=[
                word("zu", zu_lemma, "ADP", None, 8, 11, id=3, head=5, deprel="case"),
                word("dem", dem_lemma, "DET", None, 8, 11, id=4, head=5, deprel="det"),
            ],
        ),
        SimpleNamespace(
            text="Haus",
            words=[word("Haus", "Haus", "NOUN", None, 12, 16, id=5, head=2, deprel="obl")],
        ),
    ]


def test_multiword_token_records_its_word_range_written_form_and_span() -> None:
    sentence = _multiword_producer(_zum_tokens()).analyze("Er geht zum Haus", "de").sentences[0]

    assert [token.surface for token in sentence.tokens] == ["Er", "geht", "zu", "dem", "Haus"]
    assert len(sentence.multiword_tokens) == 1
    multiword = sentence.multiword_tokens[0]
    assert (multiword.first_word_ordinal, multiword.last_word_ordinal) == (2, 3)
    assert multiword.written_form == "zum"
    assert (multiword.location.start_offset, multiword.location.end_offset) == (8, 11)
    assert [(t.location.start_offset, t.location.end_offset) for t in sentence.tokens[2:4]] == [
        (8, 11),
        (8, 11),
    ]


def test_single_word_tokens_make_no_multiword_token() -> None:
    sentence = _multiword_producer(_zum_tokens()[:2]).analyze("Er geht", "de").sentences[0]

    assert not sentence.multiword_tokens


def test_multiword_token_ranges_over_the_words_that_were_emitted() -> None:
    sentence = (
        _multiword_producer(_zum_tokens(zu_lemma="|"))
        .analyze("Er geht zum Haus", "de")
        .sentences[0]
    )

    assert [token.surface for token in sentence.tokens] == ["Er", "geht", "dem", "Haus"]
    multiword = sentence.multiword_tokens[0]
    assert (multiword.first_word_ordinal, multiword.last_word_ordinal) == (2, 2)


def test_multiword_token_with_every_word_rejected_is_not_emitted() -> None:
    sentence = (
        _multiword_producer(_zum_tokens(zu_lemma="|", dem_lemma="|"))
        .analyze("Er geht zum Haus", "de")
        .sentences[0]
    )

    assert [token.surface for token in sentence.tokens] == ["Er", "geht", "Haus"]
    assert not sentence.multiword_tokens


def test_normalization_versions_are_raised_for_native_tag_languages() -> None:
    producer = Producer(pipeline_factory=lambda _language: lambda _value: None)

    assert producer.normalization_identity("de")[1] == "17"
    assert producer.normalization_identity("el")[1] == "16"
    assert producer.normalization_identity("fr")[1] == producer_module.FRENCH_NORMALIZATION_VERSION
    assert producer.normalization_identity("it") == ("italian", "14")
    assert producer.normalization_identity("es") == ("unicode-casefold", "1.2.0")


def test_native_tag_scheme_is_declared_only_for_languages_that_emit_tags() -> None:
    producer = Producer(pipeline_factory=lambda _language: lambda _value: None)

    assert producer.native_tag_scheme("de") == "stts"
    assert producer.native_tag_scheme("el") == "gdt"
    assert producer.native_tag_scheme("it") == "isdt"
    assert producer.native_tag_scheme("fr") == ""
    assert producer.native_tag_scheme("es") == ""


def test_native_tag_is_emitted_per_word_including_multiword_words() -> None:
    tokens = _zum_tokens()
    tokens[0].words[0].xpos = "PIS"
    tokens[1].words[0].xpos = "VVFIN"
    tokens[2].words[0].xpos = "APPR"
    tokens[2].words[1].xpos = "ART"
    tokens[3].words[0].xpos = "NN"
    artifact = _multiword_producer(tokens).analyze("Er geht zum Haus", "de")
    sentence = artifact.sentences[0]

    assert artifact.native_tag_scheme == "stts"
    assert [token.native_tag for token in sentence.tokens] == ["PIS", "VVFIN", "APPR", "ART", "NN"]
    assert sentence.multiword_tokens[0].written_form == "zum"


def test_french_emits_no_native_tag_even_when_the_pipeline_supplies_xpos() -> None:
    stanza_result = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text="Le chien dort.",
                tokens=[
                    SimpleNamespace(words=[word("Le", "le", "DET", None, 0, 2, xpos="DET")]),
                    SimpleNamespace(words=[word("chien", "chien", "NOUN", None, 3, 8, xpos="NC")]),
                    SimpleNamespace(words=[word("dort", "dormir", "VERB", None, 9, 13, xpos="V")]),
                ],
            )
        ]
    )
    artifact = Producer(pipeline_factory=lambda _language: lambda _value: stanza_result).analyze(
        "Le chien dort.", "fr"
    )

    assert artifact.native_tag_scheme == ""
    assert [token.native_tag for token in artifact.sentences[0].tokens] == ["", "", ""]


def _entity(label: str, start: int | None, end: int | None) -> SimpleNamespace:
    return SimpleNamespace(type=label, start_char=start, end_char=end)


def _entity_sentence(text: str, tokens: list[Any], entities: list[Any]) -> SimpleNamespace:
    return SimpleNamespace(text=text, tokens=tokens, ents=entities)


class _EntityPipeline:
    """A callable fake pipeline carrying the NER model's own label set."""

    def __init__(
        self, sentences: tuple[SimpleNamespace, ...], labels: tuple[str, ...] | None
    ) -> None:
        self._sentences = sentences
        self.processors = (
            {} if labels is None else {"ner": SimpleNamespace(get_known_tags=lambda: list(labels))}
        )

    def __call__(self, _value: str) -> SimpleNamespace:
        return SimpleNamespace(sentences=self._sentences)


def _entity_producer(
    *sentences: SimpleNamespace,
    labels: tuple[str, ...] | None = ("PER", "LOC", "ORG", "MISC", "OTH"),
) -> Producer:
    pipeline = _EntityPipeline(sentences, labels)
    return Producer(pipeline_factory=lambda _language: pipeline)


def _rosa_sentence(entities: list[Any]) -> SimpleNamespace:
    text = "Rosa besucht den Palazzo Madama."
    words = [
        ("Rosa", "Rosa", "NOUN", 0, 4),
        ("besucht", "besuchen", "VERB", 5, 12),
        ("den", "der", "DET", 13, 16),
        ("Palazzo", "Palazzo", "NOUN", 17, 24),
        ("Madama", "Madama", "NOUN", 25, 31),
    ]
    return _entity_sentence(
        text,
        [
            SimpleNamespace(words=[word(surface, lemma, upos, None, start, end, head=1, id=index)])
            for index, (surface, lemma, upos, start, end) in enumerate(words, start=1)
        ],
        entities,
    )


def test_maps_entity_character_spans_to_word_ordinals() -> None:
    artifact = _entity_producer(
        _rosa_sentence([_entity("PER", 0, 4), _entity("LOC", 17, 31)])
    ).analyze("Rosa besucht den Palazzo Madama.", "de")
    entities = artifact.sentences[0].named_entities

    assert [
        (entity.first_word_ordinal, entity.last_word_ordinal, entity.type) for entity in entities
    ] == [(0, 0, "person"), (3, 4, "place")]


def test_maps_every_model_label_to_one_of_four_types() -> None:
    labels = ["PER", "LOC", "ORG", "OTH", "MISC"]
    surfaces = ["a", "b", "c", "d", "e"]
    sentence = _entity_sentence(
        "a b c d e",
        [
            SimpleNamespace(
                words=[word(text, text, "NOUN", None, index, index + 1, head=1, id=index + 1)]
            )
            for index, text in enumerate(surfaces)
        ],
        [_entity(label, index, index + 1) for index, label in enumerate(labels)],
    )

    artifact = _entity_producer(sentence).analyze("a b c d e", "de")

    assert [entity.type for entity in artifact.sentences[0].named_entities] == [
        "person",
        "place",
        "organisation",
        "other",
        "other",
    ]


def test_entity_over_a_multiword_token_covers_all_its_words() -> None:
    sentence = SimpleNamespace(
        text="Er geht zum Haus", tokens=_zum_tokens(), ents=[_entity("LOC", 8, 11)]
    )
    artifact = _entity_producer(sentence).analyze("Er geht zum Haus", "de")
    entity = artifact.sentences[0].named_entities[0]

    assert (entity.first_word_ordinal, entity.last_word_ordinal) == (2, 3)


def test_drops_an_entity_span_that_does_not_align_with_emitted_words(caplog) -> None:
    sentence = _rosa_sentence(
        [
            _entity("PER", None, None),  # no character offsets
            _entity("PER", 2, 6),  # partially overlaps Rosa and besucht
            _entity("LOC", 40, 44),  # past the last word
        ]
    )

    with caplog.at_level(logging.WARNING, logger="mouseion_nlp.producer"):
        artifact = _entity_producer(sentence).analyze("Rosa besucht den Palazzo Madama.", "de")

    assert list(artifact.sentences[0].named_entities) == []
    assert caplog.text.count("named-entity span does not align") == 3


def test_records_the_models_full_label_set_in_provenance() -> None:
    first = _rosa_sentence([_entity("PER", 0, 4)])
    second = _rosa_sentence([_entity("MISC", 17, 31), _entity("LOC", 17, 24)])

    artifact = _entity_producer(first, second, labels=("PER", "LOC", "ORG", "MISC", "OTH")).analyze(
        "Rosa besucht den Palazzo Madama.", "de"
    )

    assert list(artifact.analysis.named_entity_labels) == ["LOC", "MISC", "ORG", "OTH", "PER"]


def test_provenance_keeps_labels_the_model_did_not_emit() -> None:
    artifact = _entity_producer(
        _rosa_sentence([_entity("PER", 0, 4)]), labels=("LOC", "ORG", "PER")
    ).analyze("Rosa besucht den Palazzo Madama.", "de")

    assert list(artifact.analysis.named_entity_labels) == ["LOC", "ORG", "PER"]


def test_an_analysis_without_a_named_entity_model_records_no_labels() -> None:
    artifact = _entity_producer(_rosa_sentence([]), labels=None).analyze(
        "Rosa besucht den Palazzo Madama.", "el"
    )

    assert list(artifact.analysis.named_entity_labels) == []
    assert list(artifact.sentences[0].named_entities) == []


def test_unknown_entity_label_maps_to_other_and_warns(caplog) -> None:
    sentence = _rosa_sentence([_entity("NORP", 0, 4)])

    with caplog.at_level(logging.WARNING, logger="mouseion_nlp.producer"):
        artifact = _entity_producer(sentence, labels=("NORP",)).analyze(
            "Rosa besucht den Palazzo Madama.", "de"
        )

    assert artifact.sentences[0].named_entities[0].type == "other"
    assert list(artifact.analysis.named_entity_labels) == ["NORP"]
    assert "unknown named-entity label" in caplog.text


def test_german_ordinal_merger_keeps_a_century_ordinal_in_its_sentence() -> None:
    sentences = [
        ["einer", "der", "Zeitgenossen", "des", "14."],
        ["Jahrhunderts", ",", "der", "den", "Spiegel", "sah", "."],
    ]

    assert merge_german_ordinal_sentences(sentences) == [
        [
            "einer",
            "der",
            "Zeitgenossen",
            "des",
            "14.",
            "Jahrhunderts",
            ",",
            "der",
            "den",
            "Spiegel",
            "sah",
            ".",
        ]
    ]


@pytest.mark.parametrize(
    ("ordinal", "follower"),
    [
        ("3.", "Mai"),
        ("24.", "Dezember"),
        ("2.", "Weltkrieg"),
        ("IV.", "starb"),
        ("14.", "Jahrhunderts"),
    ],
)
def test_german_ordinal_merger_rejoins_dates_and_regnal_numbers(
    ordinal: str, follower: str
) -> None:
    sentences = [["Am", ordinal], [follower, "kam", "es", "."]]

    assert merge_german_ordinal_sentences(sentences) == [
        ["Am", ordinal, follower, "kam", "es", "."]
    ]


def test_german_ordinal_merger_leaves_a_sentence_that_ends_on_a_number() -> None:
    sentences = [["Es", "waren", "14", "."], ["Dann", "kam", "der", "Winter", "."]]

    assert merge_german_ordinal_sentences(sentences) == sentences


def test_german_ordinal_merger_leaves_an_unlisted_capital_after_an_ordinal() -> None:
    sentences = [["Er", "war", "der", "14."], ["Dann", "kam", "der", "Winter", "."]]

    assert merge_german_ordinal_sentences(sentences) == sentences


def test_german_ordinal_merger_ignores_empty_and_non_word_followers() -> None:
    sentences = [["Er", "ist", "der", "14."], ["»", "Ja", "«"], ["Ende", "."]]

    assert merge_german_ordinal_sentences(sentences) == sentences
    assert merge_german_ordinal_sentences([]) == []
    assert merge_german_ordinal_sentences([["14."], []]) == [["14."], []]


def test_german_ordinal_merger_rejoins_an_ordinal_whose_period_was_split_off() -> None:
    # The pinned tokenizer cuts this book sentence as "des 14" "." | "Jahrhunderts".
    sentences = [
        ["sondern", "auch", "die", "Zeitgenossen", "des", "14", "."],
        ["Jahrhunderts", "selbst", ",", "die", "selten", "übereinstimmen", "."],
    ]

    assert merge_german_ordinal_sentences(sentences) == [
        [
            "sondern",
            "auch",
            "die",
            "Zeitgenossen",
            "des",
            "14",
            ".",
            "Jahrhunderts",
            "selbst",
            ",",
            "die",
            "selten",
            "übereinstimmen",
            ".",
        ]
    ]


@pytest.mark.parametrize(
    ("before", "follower"),
    [
        (["Im", "20"], "Jahrhundert"),
        (["Am", "3"], "Mai"),
        ([("zum", ("zu", "dem")), "2"], "Mal"),
        (["des", "XIV"], "Jahrhunderts"),
        (["der", "5"], "auflage"),
    ],
)
def test_german_ordinal_merger_rejoins_a_split_ordinal_after_an_article(
    before: list[TokenizerToken], follower: str
) -> None:
    sentences = [[*before, "."], [follower, "kam", "es", "."]]

    assert merge_german_ordinal_sentences(sentences) == [[*before, ".", follower, "kam", "es", "."]]


@pytest.mark.parametrize(
    "sentences",
    [
        # A year that ends a sentence before a month or a listed noun.
        [["Der", "Krieg", "dauerte", "bis", "1918", "."], ["Mai", "war", "schlimm", "."]],
        [["im", "Jahr", "1348", "."], ["Jahrhunderte", "später", "."]],
        # An article before the number but an unlisted capital after it.
        [["Er", "war", "der", "14", "."], ["Dann", "kam", "der", "Winter", "."]],
        # No lone period after the number.
        [["Er", "war", "der", "14"], ["Jahrhundert", "."]],
        [["14", "."], ["Jahrhundert", "."]],
    ],
)
def test_german_ordinal_merger_leaves_other_split_numbers(
    sentences: list[list[TokenizerToken]],
) -> None:
    assert merge_german_ordinal_sentences(sentences) == sentences


def test_german_ordinal_merger_unwraps_multiword_tokens() -> None:
    sentences = [["am", "3."], [("zum", ("zu", "dem")), "Mai"]]

    assert merge_german_ordinal_sentences(sentences) == [
        ["am", "3.", ("zum", ("zu", "dem")), "Mai"]
    ]


def _separable_case(text: str, spec: list[tuple[str, str, str, int, str]]) -> list:
    """Analyze one German sentence; spec rows are (text, lemma, upos, head, deprel)."""
    words = []
    offset = 0
    for index, (surface, lemma, upos, head, deprel) in enumerate(spec, start=1):
        start = text.index(surface, offset)
        offset = start + len(surface)
        words.append(
            SimpleNamespace(
                words=[
                    word(
                        surface,
                        lemma,
                        upos,
                        None,
                        start,
                        offset,
                        id=index,
                        head=head,
                        deprel=deprel,
                    )
                ]
            )
        )
    result = SimpleNamespace(sentences=[SimpleNamespace(text=text, tokens=words)])
    producer = Producer(pipeline_factory=lambda language: lambda t: result)
    return producer.analyze("fixture", "de").sentences[0].tokens


def test_german_circumposition_closer_is_not_reattached() -> None:
    cases = [
        (
            "Ein Hieb traf ihn von der Seite her.",
            [
                ("Ein", "ein", "DET", 2, "det"),
                ("Hieb", "Hieb", "NOUN", 3, "nsubj"),
                ("traf", "treffen", "VERB", 0, "root"),
                ("ihn", "er", "PRON", 3, "obj"),
                ("von", "von", "ADP", 6, "case"),
                ("der", "der", "DET", 6, "det"),
                ("Seite", "Seite", "NOUN", 3, "obl"),
                ("her", "her", "ADV", 3, "compound:prt"),
            ],
            2,
            "treffen",
        ),
        (
            "Er wußte aus Erfahrung heraus.",
            [
                ("Er", "er", "PRON", 2, "nsubj"),
                ("wußte", "wissen", "VERB", 0, "root"),
                ("aus", "aus", "ADP", 4, "case"),
                ("Erfahrung", "Erfahrung", "NOUN", 2, "obl"),
                ("heraus", "heraus", "ADV", 2, "compound:prt"),
            ],
            1,
            "wissen",
        ),
        (
            "Er verband den Adel über die Grenzen hinweg.",
            [
                ("Er", "er", "PRON", 2, "nsubj"),
                ("verband", "verbinden", "VERB", 0, "root"),
                ("den", "der", "DET", 4, "det"),
                ("Adel", "Adel", "NOUN", 2, "obj"),
                ("über", "über", "ADP", 7, "case"),
                ("die", "der", "DET", 7, "det"),
                ("Grenzen", "Grenze", "NOUN", 2, "obl"),
                ("hinweg", "hinweg", "ADV", 2, "compound:prt"),
            ],
            1,
            "verbinden",
        ),
    ]
    for text, spec, verb_index, expected in cases:
        assert _separable_case(text, spec)[verb_index].canonical_lemma == expected


def test_german_predicative_adjective_is_not_reattached() -> None:
    tokens = _separable_case(
        "Amadeus hatte die Hände frei.",
        [
            ("Amadeus", "Amadeus", "PROPN", 2, "nsubj"),
            ("hatte", "haben", "VERB", 0, "root"),
            ("die", "der", "DET", 4, "det"),
            ("Hände", "Hand", "NOUN", 2, "obj"),
            ("frei", "frei", "ADJ", 2, "compound:prt"),
        ],
    )
    assert tokens[1].canonical_lemma == "haben"


def test_german_genuine_separable_verbs_still_reattach() -> None:
    tokens = _separable_case(
        "Die Engländer waren den Franzosen voraus.",
        [
            ("Die", "der", "DET", 2, "det"),
            ("Engländer", "Engländer", "NOUN", 3, "nsubj"),
            ("waren", "sein", "VERB", 0, "root"),
            ("den", "der", "DET", 5, "det"),
            ("Franzosen", "Franzose", "NOUN", 3, "iobj"),
            ("voraus", "voraus", "ADV", 3, "compound:prt"),
        ],
    )
    assert tokens[2].canonical_lemma == "voraussein"
    tokens = _separable_case(
        "Er saß Ratsversammlungen vor.",
        [
            ("Er", "er", "PRON", 2, "nsubj"),
            ("saß", "sitzen", "VERB", 0, "root"),
            ("Ratsversammlungen", "Ratsversammlung", "NOUN", 2, "obj"),
            ("vor", "vor", "ADV", 2, "compound:prt"),
        ],
    )
    assert tokens[1].canonical_lemma == "vorsitzen"
    tokens = _separable_case(
        "Er sprach auf sie ein.",
        [
            ("Er", "er", "PRON", 2, "nsubj"),
            ("sprach", "sprechen", "VERB", 0, "root"),
            ("auf", "auf", "ADP", 4, "case"),
            ("sie", "sie", "PRON", 2, "obl"),
            ("ein", "ein", "ADV", 2, "compound:prt"),
        ],
    )
    assert tokens[1].canonical_lemma == "einsprechen"


def test_german_recoveries_and_hin_verbs_still_reattach() -> None:
    cases = [
        ("Er sah auf sie herab.", "sehen", "sah", "herab", "herabsehen", "auf"),
        ("Er wies auf sie hin.", "weisen", "wies", "hin", "hinweisen", "auf"),
        (
            "Er lief von sie auseinander.",
            "laufen",
            "lief",
            "auseinander",
            "auseinanderlaufen",
            "von",
        ),
        ("Er tat nach.", "tun", "tat", "nach", "nachtun", ""),
        ("Er machte sie nieder.", "machen", "machte", "nieder", "niedermachen", ""),
    ]
    for text, lemma, form, particle, expected, opener in cases:
        spec = [("Er", "er", "PRON", 2, "nsubj"), (form, lemma, "VERB", 0, "root")]
        if opener:
            spec.append((opener, opener, "ADP", 4, "case"))
            spec.append(("sie", "sie", "PRON", 2, "obl"))
        spec.append((particle, particle, "ADV", 2, "compound:prt"))
        assert _separable_case(text, spec)[1].canonical_lemma == expected


def test_german_added_prefixes_reattach() -> None:
    cases = [
        (
            "Er trat an das Pult heran.",
            [
                ("Er", "er", "PRON", 2, "nsubj"),
                ("trat", "treten", "VERB", 0, "root"),
                ("an", "an", "ADP", 5, "case"),
                ("das", "der", "DET", 5, "det"),
                ("Pult", "Pult", "NOUN", 2, "obl"),
                ("heran", "heran", "ADV", 2, "compound:prt"),
            ],
            1,
            "herantreten",
        ),
        (
            "Die Sonne trat hinter den Wolken hervor.",
            [
                ("Die", "der", "DET", 2, "det"),
                ("Sonne", "Sonne", "NOUN", 3, "nsubj"),
                ("trat", "treten", "VERB", 0, "root"),
                ("hinter", "hinter", "ADP", 6, "case"),
                ("den", "der", "DET", 6, "det"),
                ("Wolken", "Wolke", "NOUN", 3, "obl"),
                ("hervor", "hervor", "ADV", 3, "compound:prt"),
            ],
            2,
            "hervortreten",
        ),
        (
            "Die Kinder eilten herbei.",
            [
                ("Die", "der", "DET", 2, "det"),
                ("Kinder", "Kind", "NOUN", 3, "nsubj"),
                ("eilten", "eilen", "VERB", 0, "root"),
                ("herbei", "herbei", "ADV", 3, "compound:prt"),
            ],
            2,
            "herbeieilen",
        ),
        (
            "Er kam herüber.",
            [
                ("Er", "er", "PRON", 2, "nsubj"),
                ("kam", "kommen", "VERB", 0, "root"),
                ("herüber", "herüber", "ADV", 2, "compound:prt"),
            ],
            1,
            "herüberkommen",
        ),
        (
            "Sie blickte hinüber.",
            [
                ("Sie", "sie", "PRON", 2, "nsubj"),
                ("blickte", "blicken", "VERB", 0, "root"),
                ("hinüber", "hinüber", "ADV", 2, "compound:prt"),
            ],
            1,
            "hinüberblicken",
        ),
        (
            "Er reiste umher.",
            [
                ("Er", "er", "PRON", 2, "nsubj"),
                ("reiste", "reisen", "VERB", 0, "root"),
                ("umher", "umher", "ADV", 2, "compound:prt"),
            ],
            1,
            "umherreisen",
        ),
        (
            "Er stellte es dar.",
            [
                ("Er", "er", "PRON", 2, "nsubj"),
                ("stellte", "stellen", "VERB", 0, "root"),
                ("es", "es", "PRON", 2, "obj"),
                ("dar", "dar", "ADV", 2, "compound:prt"),
            ],
            1,
            "darstellen",
        ),
        (
            "Die Feier fand am Abend statt.",
            [
                ("Die", "der", "DET", 2, "det"),
                ("Feier", "Feier", "NOUN", 3, "nsubj"),
                ("fand", "finden", "VERB", 0, "root"),
                ("am", "an", "ADP", 5, "case"),
                ("Abend", "Abend", "NOUN", 3, "obl"),
                ("statt", "statt", "ADP", 3, "compound:prt"),
            ],
            2,
            "stattfinden",
        ),
        (
            "Er nahm an der Sitzung teil.",
            [
                ("Er", "er", "PRON", 2, "nsubj"),
                ("nahm", "nehmen", "VERB", 0, "root"),
                ("an", "an", "ADP", 5, "case"),
                ("der", "der", "DET", 5, "det"),
                ("Sitzung", "Sitzung", "NOUN", 2, "obl"),
                ("teil", "teil", "ADV", 2, "compound:prt"),
            ],
            1,
            "teilnehmen",
        ),
        (
            "Das Bild spiegelt die Zeit wider.",
            [
                ("Das", "der", "DET", 2, "det"),
                ("Bild", "Bild", "NOUN", 3, "nsubj"),
                ("spiegelt", "spiegeln", "VERB", 0, "root"),
                ("die", "der", "DET", 5, "det"),
                ("Zeit", "Zeit", "NOUN", 3, "obj"),
                ("wider", "wider", "ADV", 3, "compound:prt"),
            ],
            2,
            "widerspiegeln",
        ),
    ]
    for text, spec, verb_index, expected in cases:
        tokens = _separable_case(text, spec)
        assert tokens[verb_index].canonical_lemma == expected


def test_german_added_prefix_homographs_keep_the_base_verb() -> None:
    tokens = _separable_case(
        "Er kaufte statt eines Autos ein Rad.",
        [
            ("Er", "er", "PRON", 2, "nsubj"),
            ("kaufte", "kaufen", "VERB", 0, "root"),
            ("statt", "statt", "ADP", 5, "case"),
            ("eines", "ein", "DET", 5, "det"),
            ("Autos", "Auto", "NOUN", 2, "obl"),
            ("ein", "ein", "DET", 7, "det"),
            ("Rad", "Rad", "NOUN", 2, "obj"),
        ],
    )
    assert tokens[1].canonical_lemma == "kaufen"
    assert tokens[2].canonical_lemma == "statt"

    tokens = _separable_case(
        "Er blieb zu Hause, statt zu arbeiten.",
        [
            ("Er", "er", "PRON", 2, "nsubj"),
            ("blieb", "bleiben", "VERB", 0, "root"),
            ("zu", "zu", "ADP", 4, "case"),
            ("Hause", "Haus", "NOUN", 2, "obl"),
            (",", ",", "PUNCT", 2, "punct"),
            ("statt", "statt", "ADP", 8, "mark"),
            ("zu", "zu", "PART", 8, "mark"),
            ("arbeiten", "arbeiten", "VERB", 2, "advcl"),
        ],
    )
    assert tokens[1].canonical_lemma == "bleiben"
    assert tokens[5].canonical_lemma == "statt"
    assert tokens[7].canonical_lemma == "arbeiten"

    tokens = _separable_case(
        "Er handelte wider besseres Wissen.",
        [
            ("Er", "er", "PRON", 2, "nsubj"),
            ("handelte", "handeln", "VERB", 0, "root"),
            ("wider", "wider", "ADP", 2, "advmod"),
            ("besseres", "gut", "ADJ", 5, "amod"),
            ("Wissen", "Wissen", "NOUN", 2, "obl"),
        ],
    )
    assert tokens[1].canonical_lemma == "handeln"
    assert tokens[2].canonical_lemma == "wider"


def test_french_compound_merge_takes_an_outside_governor_or_becomes_root() -> None:
    """When every fragment's governor is inside the compound, it is the root."""
    text = "rendez-vous"
    tokens = [
        token("rendez", word("rendez", "rendre", "NOUN", None, 0, 6, id=1, head=2)),
        token("-vous", word("vous", "vous", "PRON", None, 6, 11, id=2, head=1)),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == ["rendez-vous"]
    assert (sentence.tokens[0].dependency, sentence.tokens[0].head) == ("root", 0)


def test_french_compound_pair_separated_by_a_space_stays_split() -> None:
    text = "rendez vous"
    tokens = [
        token("rendez", word("rendez", "rendre", "NOUN", None, 0, 6, id=1, head=0)),
        token("vous", word("vous", "vous", "PRON", None, 7, 11, id=2, head=0)),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == ["rendez", "vous"]


def test_french_compound_merge_reads_token_text_not_document_offsets() -> None:
    """The written form comes from the tokens; offsets are document-global."""
    text = "rendez-vous"
    tokens = [
        token("rendez", word("rendez", "rendre", "NOUN", None, 100, 106, id=1, head=0)),
        token("-vous", word("vous", "vous", "PRON", None, 106, 111, id=2, head=1)),
    ]

    sentence = _french_stub_sentence(text, tokens)

    assert [token.surface for token in sentence.tokens] == ["rendez-vous"]
    assert sentence.tokens[0].canonical_lemma == "rendez-vous"


class _CharacterModelStandIn(torch.nn.Module):
    def __init__(self, value: float) -> None:
        super().__init__()
        self.embedding = torch.nn.Embedding(2, 3)
        with torch.no_grad():
            self.embedding.weight.fill_(value)


class _NonTensorCharacterModelStandIn(torch.nn.Module):
    def state_dict(self, *args: Any, **kwargs: Any) -> dict[str, Any]:
        return {"embedding.weight": "not a tensor"}


class _NamedEntityModelStandIn(torch.nn.Module):
    def __init__(self, word_vectors: torch.Tensor, forward: float, backward: float) -> None:
        super().__init__()
        self.word_emb = torch.nn.Embedding(*word_vectors.shape)
        with torch.no_grad():
            self.word_emb.weight.copy_(word_vectors)
        self.charmodel_forward = _CharacterModelStandIn(forward)
        self.charmodel_backward = _CharacterModelStandIn(backward)


class _PartOfSpeechModelStandIn(torch.nn.Module):
    def __init__(self, forward: float, backward: float) -> None:
        super().__init__()
        self.charmodel_forward = _CharacterModelStandIn(forward)
        self.charmodel_backward = _CharacterModelStandIn(backward)


def _standin_pipeline(
    *,
    ner_model: Any = None,
    pos_model: Any = None,
    pretrain_vectors: list[torch.Tensor | None] | None = None,
) -> SimpleNamespace:
    processors: dict[str, Any] = {}
    if ner_model is not None:
        processors["ner"] = SimpleNamespace(trainer=SimpleNamespace(model=ner_model))
    if pos_model is not None:
        processors["pos"] = SimpleNamespace(trainer=SimpleNamespace(model=pos_model))
    pretrains = {
        str(index): SimpleNamespace() if vectors is None else SimpleNamespace(emb=vectors)
        for index, vectors in enumerate(pretrain_vectors or [])
    }
    return SimpleNamespace(
        processors=processors,
        foundation_cache=SimpleNamespace(pretrains=pretrains),
    )


def _build_pipeline_from_standin(pipeline: Any) -> Any:
    producer_module._stanza_pipeline.cache_clear()
    try:
        with patch("mouseion_nlp.producer.stanza.Pipeline", return_value=pipeline):
            return producer_module._stanza_pipeline("de")
    finally:
        producer_module._stanza_pipeline.cache_clear()


def test_named_entity_model_shares_equal_weights() -> None:
    vectors = torch.arange(12, dtype=torch.float32).reshape(3, 4)
    ner_model = _NamedEntityModelStandIn(vectors, forward=1.0, backward=2.0)
    pos_model = _PartOfSpeechModelStandIn(forward=1.0, backward=2.0)
    pretrain_vectors = vectors.clone()
    pipeline = _standin_pipeline(
        ner_model=ner_model, pos_model=pos_model, pretrain_vectors=[pretrain_vectors]
    )

    assert _build_pipeline_from_standin(pipeline) is pipeline
    assert ner_model.word_emb.weight.data_ptr() == pretrain_vectors.data_ptr()
    assert ner_model.charmodel_forward is pos_model.charmodel_forward
    assert ner_model.charmodel_backward is pos_model.charmodel_backward


@pytest.mark.parametrize(
    ("pretrain_vectors_from", "pos_forward", "word_shared", "forward_shared"),
    [
        pytest.param(
            lambda vectors: vectors + 1,
            1.0,
            False,
            True,
            id="word_value",
        ),
        pytest.param(
            lambda vectors: vectors.reshape(4, 3),
            1.0,
            False,
            True,
            id="word_shape",
        ),
        pytest.param(
            lambda vectors: vectors.clone(),
            9.0,
            True,
            False,
            id="character_value",
        ),
    ],
)
def test_named_entity_model_keeps_unequal_weights(
    pretrain_vectors_from: Callable[[torch.Tensor], torch.Tensor],
    pos_forward: float,
    word_shared: bool,
    forward_shared: bool,
) -> None:
    vectors = torch.arange(12, dtype=torch.float32).reshape(3, 4)
    pretrain_vectors = pretrain_vectors_from(vectors)
    ner_model = _NamedEntityModelStandIn(vectors, forward=1.0, backward=2.0)
    pos_model = _PartOfSpeechModelStandIn(forward=pos_forward, backward=2.0)
    original_word_pointer = ner_model.word_emb.weight.data_ptr()
    original_forward = ner_model.charmodel_forward
    pipeline = _standin_pipeline(
        ner_model=ner_model, pos_model=pos_model, pretrain_vectors=[pretrain_vectors]
    )

    _build_pipeline_from_standin(pipeline)

    word_pointer = ner_model.word_emb.weight.data_ptr()
    if word_shared:
        assert word_pointer == pretrain_vectors.data_ptr()
    else:
        assert word_pointer == original_word_pointer
        assert word_pointer != pretrain_vectors.data_ptr()
    if forward_shared:
        assert ner_model.charmodel_forward is pos_model.charmodel_forward
    else:
        assert ner_model.charmodel_forward is original_forward
        assert ner_model.charmodel_forward is not pos_model.charmodel_forward
    assert ner_model.charmodel_backward is pos_model.charmodel_backward


def test_named_entity_model_keeps_character_model_with_non_tensor_state() -> None:
    vectors = torch.arange(12, dtype=torch.float32).reshape(3, 4)
    ner_model = _NamedEntityModelStandIn(vectors, forward=1.0, backward=2.0)
    pos_model = _PartOfSpeechModelStandIn(forward=1.0, backward=2.0)
    non_tensor = _NonTensorCharacterModelStandIn()
    pos_model.charmodel_forward = non_tensor
    original_forward = ner_model.charmodel_forward
    pipeline = _standin_pipeline(
        ner_model=ner_model,
        pos_model=pos_model,
        pretrain_vectors=[vectors.clone()],
    )

    assert _build_pipeline_from_standin(pipeline) is pipeline
    assert ner_model.charmodel_forward is original_forward
    assert ner_model.charmodel_forward is not non_tensor
    assert ner_model.charmodel_backward is pos_model.charmodel_backward


def _without_foundation_cache(pipeline: Any) -> None:
    del pipeline.foundation_cache


def _without_pretrains(pipeline: Any) -> None:
    pipeline.foundation_cache.pretrains = None


def _with_pretrain_without_emb(pipeline: Any) -> None:
    pipeline.foundation_cache.pretrains["missing_emb"] = SimpleNamespace()


@pytest.mark.parametrize(
    "hide_word_vectors",
    [
        pytest.param(_without_foundation_cache, id="no-foundation-cache"),
        pytest.param(_without_pretrains, id="no-pretrains"),
        pytest.param(_with_pretrain_without_emb, id="pretrain-without-emb"),
    ],
)
def test_named_entity_model_shares_character_models_without_word_vectors(
    hide_word_vectors: Callable[[Any], None],
) -> None:
    vectors = torch.arange(12, dtype=torch.float32).reshape(3, 4)
    ner_model = _NamedEntityModelStandIn(vectors, forward=1.0, backward=2.0)
    pos_model = _PartOfSpeechModelStandIn(forward=1.0, backward=2.0)
    pipeline = _standin_pipeline(ner_model=ner_model, pos_model=pos_model)
    hide_word_vectors(pipeline)
    original_pointer = ner_model.word_emb.weight.data_ptr()

    _build_pipeline_from_standin(pipeline)

    assert ner_model.word_emb.weight.data_ptr() == original_pointer
    assert ner_model.charmodel_forward is pos_model.charmodel_forward
    assert ner_model.charmodel_backward is pos_model.charmodel_backward


def test_named_entity_model_skips_pretrain_without_emb_and_finds_later_match() -> None:
    vectors = torch.arange(12, dtype=torch.float32).reshape(3, 4)
    matching_vectors = vectors.clone()
    ner_model = _NamedEntityModelStandIn(vectors, forward=1.0, backward=2.0)
    pos_model = _PartOfSpeechModelStandIn(forward=1.0, backward=2.0)
    pipeline = _standin_pipeline(
        ner_model=ner_model,
        pos_model=pos_model,
        pretrain_vectors=[None, matching_vectors],
    )

    _build_pipeline_from_standin(pipeline)

    assert ner_model.word_emb.weight.data_ptr() == matching_vectors.data_ptr()
    assert ner_model.charmodel_forward is pos_model.charmodel_forward
    assert ner_model.charmodel_backward is pos_model.charmodel_backward


def test_named_entity_model_shares_character_models_without_word_embedding() -> None:
    vectors = torch.arange(12, dtype=torch.float32).reshape(3, 4)
    ner_model = _NamedEntityModelStandIn(vectors, forward=1.0, backward=2.0)
    del ner_model.word_emb
    pos_model = _PartOfSpeechModelStandIn(forward=1.0, backward=2.0)
    pipeline = _standin_pipeline(
        ner_model=ner_model,
        pos_model=pos_model,
        pretrain_vectors=[vectors.clone()],
    )

    assert _build_pipeline_from_standin(pipeline) is pipeline
    assert not hasattr(ner_model, "word_emb")
    assert ner_model.charmodel_forward is pos_model.charmodel_forward
    assert ner_model.charmodel_backward is pos_model.charmodel_backward


@pytest.mark.parametrize(
    "pos_model",
    [None, SimpleNamespace()],
    ids=["no-pos-processor", "pos-model-without-character-models"],
)
def test_named_entity_model_keeps_character_models_without_pos_character_models(
    pos_model: Any,
) -> None:
    vectors = torch.arange(12, dtype=torch.float32).reshape(3, 4)
    matching_vectors = vectors.clone()
    ner_model = _NamedEntityModelStandIn(vectors, forward=1.0, backward=2.0)
    original_forward = ner_model.charmodel_forward
    original_backward = ner_model.charmodel_backward
    pipeline = _standin_pipeline(
        ner_model=ner_model,
        pos_model=pos_model,
        pretrain_vectors=[matching_vectors],
    )

    _build_pipeline_from_standin(pipeline)

    assert ner_model.word_emb.weight.data_ptr() == matching_vectors.data_ptr()
    assert ner_model.charmodel_forward is original_forward
    assert ner_model.charmodel_backward is original_backward


@pytest.mark.parametrize("pipeline_kind", ["empty", "none_processors", "pos_only", "no_processors"])
def test_pipeline_without_named_entities_is_left_alone(pipeline_kind: str) -> None:
    pos_model = _PartOfSpeechModelStandIn(forward=1.0, backward=2.0)
    pipeline: Any = SimpleNamespace(processors={})
    if pipeline_kind == "none_processors":
        pipeline.processors = None
    elif pipeline_kind == "pos_only":
        pipeline.processors = {"pos": SimpleNamespace(trainer=SimpleNamespace(model=pos_model))}
    elif pipeline_kind == "no_processors":
        pipeline = SimpleNamespace()

    assert _build_pipeline_from_standin(pipeline) is pipeline
    if pipeline_kind == "pos_only":
        assert pipeline.processors["pos"].trainer.model is pos_model

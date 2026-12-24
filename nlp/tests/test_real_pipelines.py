"""Opt-in tests that build the real configured pipelines fully offline.

A default ``make test`` run skips these because no models are provisioned. To
run them, point ``MOUSEION_TEST_STANZA_RESOURCES_DIR`` at a directory already
provisioned by ``python -m mouseion_nlp.provision``, and export ``HF_HOME`` to
the Hugging Face cache holding ``nlpaueb/bert-base-greek-uncased-v1`` (required
for Modern Greek's accurate parser). ``HF_HOME`` must be set in the environment
before the test process starts: the Hugging Face cache location is resolved at
import time, so it cannot be patched from inside a test.
"""

from __future__ import annotations

import os
from collections.abc import Iterator
from contextlib import contextmanager
from unittest.mock import patch

import pytest

from mouseion_nlp import Producer

STANZA_RESOURCES_ENV = "MOUSEION_TEST_STANZA_RESOURCES_DIR"

requires_provisioned_models = pytest.mark.skipif(
    not os.environ.get(STANZA_RESOURCES_ENV),
    reason=(
        f"set {STANZA_RESOURCES_ENV} to an already-provisioned Stanza resource directory "
        "and export HF_HOME to the Hugging Face cache for Greek-BERT to run"
    ),
)


@contextmanager
def offline_pipeline(language: str) -> Iterator[Producer]:
    """Build one real pipeline from the opt-in Stanza resources.

    STANZA_RESOURCES_DIR is read when the pipeline is constructed, so the
    opt-in path is injected around construction; the process-wide pipeline
    cache is cleared before and after so a later test never reuses it.
    """
    from mouseion_nlp import producer as producer_module

    environment = {"STANZA_RESOURCES_DIR": os.environ[STANZA_RESOURCES_ENV]}
    producer_module._stanza_pipeline.cache_clear()
    try:
        with patch.dict(os.environ, environment, clear=False):
            producer = Producer()
            producer.warmup(language)
            yield producer
    finally:
        producer_module._stanza_pipeline.cache_clear()


@pytest.mark.parametrize(
    ("language", "sentence"),
    [
        ("de", "Der Hund schläft."),
        ("it", "Il cane dorme."),
        ("el", "Τα παιδιά διαβάζουν."),
    ],
)
@requires_provisioned_models
def test_configured_pipeline_builds_and_analyzes_offline(language: str, sentence: str) -> None:
    from mouseion_nlp import producer as producer_module

    # STANZA_RESOURCES_DIR is read when the pipeline is constructed, so the
    # opt-in path can be injected here.
    environment = {"STANZA_RESOURCES_DIR": os.environ[STANZA_RESOURCES_ENV]}
    producer_module._stanza_pipeline.cache_clear()
    try:
        with patch.dict(os.environ, environment, clear=False):
            producer = Producer()
            producer.warmup(language)
            artifact = producer.analyze(sentence, language)
    finally:
        producer_module._stanza_pipeline.cache_clear()

    assert artifact.language == language
    tokens = [token for analyzed in artifact.sentences for token in analyzed.tokens]
    assert tokens
    assert all(token.canonical_lemma for token in tokens)


# A dialogue dash the Greek tagger labels SYM, followed by the pronoun `του`,
# which Stanza's contextual lemma classifier disambiguates. Stanza 1.15.0 raised
# ``KeyError: 'SYM'`` for this sentence because the classifier's UPOS table has
# no SYM entry; 1.15.1 maps an unseen tag to the padding index.
GREEK_SYM_WITH_CLASSIFIER_PRONOUN = (
    "— Εσύ όλο μεγιστάνες και βασιλιάδες ονειρεύεσαι, είπε με παραξενιά ο Βασιλιάς, "
    "που συλλογίζουνταν τα καράβια του και τον θείο του τον Βασιλιά και το γράμμα "
    "του Λαγόκαρδου, και ήταν στις κακές του."
)


@requires_provisioned_models
def test_greek_lemma_classifier_pronoun_with_sym_tagged_dash_does_not_fail() -> None:
    from mouseion_nlp import producer as producer_module

    environment = {"STANZA_RESOURCES_DIR": os.environ[STANZA_RESOURCES_ENV]}
    producer_module._stanza_pipeline.cache_clear()
    try:
        with patch.dict(os.environ, environment, clear=False):
            producer = Producer()
            artifact = producer.analyze(GREEK_SYM_WITH_CLASSIFIER_PRONOUN, "el")
            pipeline = producer_module._stanza_pipeline("el")
            words = [
                word
                for sentence in pipeline(GREEK_SYM_WITH_CLASSIFIER_PRONOUN).sentences
                for word in sentence.words
            ]
    finally:
        producer_module._stanza_pipeline.cache_clear()

    # Guard the premise: the dash is tagged SYM and a classifier pronoun is present.
    assert any(word.upos == "SYM" for word in words)
    assert any(word.text == "του" for word in words)
    tokens = [token for analyzed in artifact.sentences for token in analyzed.tokens]
    assert tokens
    assert all(token.canonical_lemma for token in tokens)


@requires_provisioned_models
def test_german_ordinal_stays_inside_its_sentence() -> None:
    # The pinned tokenizer cuts after "14." only when the sentence opens a
    # paragraph, so the first sentence stands alone; the rest are already whole.
    first = "Er war einer der Zeitgenossen des 14. Jahrhunderts, der den Spiegel sah."
    text = (
        f"{first}\n\n"
        "Am 3. Mai 1348 starb er. Karl IV. starb im Jahr 1378. Es waren 14. Dann kam der Winter."
    )
    with offline_pipeline("de") as producer:
        artifact = producer.analyze(text, "de")

    assert [sentence.text for sentence in artifact.sentences] == [
        first,
        "Am 3. Mai 1348 starb er.",
        "Karl IV. starb im Jahr 1378.",
        "Es waren 14.",
        "Dann kam der Winter.",
    ]
    for sentence in artifact.sentences:
        location = sentence.location
        assert text[location.start_offset : location.end_offset] == sentence.text
        for token in sentence.tokens:
            assert token.location.start_offset >= location.start_offset
            assert token.location.end_offset <= location.end_offset

    def spans(index: int) -> list[str]:
        return [
            text[token.location.start_offset : token.location.end_offset]
            for token in artifact.sentences[index].tokens
        ]

    assert spans(0)[6:8] == ["14.", "Jahrhunderts"]
    # A lexical surface drops its edge punctuation; the span keeps the source.
    assert artifact.sentences[0].tokens[6].surface == "14"
    assert "3." in spans(1)
    assert spans(2)[:2] == ["Karl", "IV."]
    assert spans(3)[-2:] == ["14", "."]


@requires_provisioned_models
def test_german_ordinal_split_from_its_period_stays_inside_its_sentence() -> None:
    # In running text the pinned tokenizer cuts this sentence as "des 14" "." |
    # "Jahrhunderts"; a year that ends a sentence before a month stays cut.
    whole = (
        "Dadurch wurden aber nicht nur die Historiker verwirrt, sondern auch die "
        "Zeitgenossen des 14. Jahrhunderts selbst, die selten oder nie in einem Datum "
        "für ein bestimmtes Ereignis übereinstimmen."
    )
    text = f"Sie sprachen von der Fastenzeit. {whole} Der Krieg dauerte bis 1918. Mai war schlimm."
    with offline_pipeline("de") as producer:
        artifact = producer.analyze(text, "de")

    assert [sentence.text for sentence in artifact.sentences] == [
        "Sie sprachen von der Fastenzeit.",
        whole,
        "Der Krieg dauerte bis 1918.",
        "Mai war schlimm.",
    ]
    for sentence in artifact.sentences:
        location = sentence.location
        assert text[location.start_offset : location.end_offset] == sentence.text


@pytest.mark.parametrize(
    ("language", "sentence", "person", "place"),
    [
        ("de", "Friedrich besucht Berlin.", "Friedrich", "Berlin"),
        ("it", "Renzo vive a Milano.", "Renzo", "Milano"),
        ("fr", "Candide visite Paris.", "Candide", "Paris"),
    ],
)
@requires_provisioned_models
def test_real_pipeline_records_a_person_and_a_place(
    language: str, sentence: str, person: str, place: str
) -> None:
    with offline_pipeline(language) as producer:
        artifact = producer.analyze(sentence, language)

    entities = {
        (
            " ".join(
                token.surface
                for token in analyzed.tokens[
                    entity.first_word_ordinal : entity.last_word_ordinal + 1
                ]
            ),
            entity.type,
        )
        for analyzed in artifact.sentences
        for entity in analyzed.named_entities
    }
    assert (person, "person") in entities
    assert (place, "place") in entities
    assert {"PER", "LOC"} <= set(artifact.analysis.named_entity_labels)


@pytest.mark.parametrize("language", ["de", "fr", "it"])
@requires_provisioned_models
def test_named_entity_weights_are_held_once(language: str) -> None:
    from mouseion_nlp import producer as producer_module

    with offline_pipeline(language):
        pipeline = producer_module._stanza_pipeline(language)
        ner_model = producer_module._processor_model(pipeline.processors, "ner")
        pos_model = producer_module._processor_model(pipeline.processors, "pos")
        pretrain_pointers = {
            pretrain.emb.data_ptr() for pretrain in pipeline.foundation_cache.pretrains.values()
        }
        assert ner_model.word_emb.weight.data_ptr() in pretrain_pointers
        assert ner_model.charmodel_forward is pos_model.charmodel_forward
        assert ner_model.charmodel_backward is pos_model.charmodel_backward


# Each sentence holds one contraction that Stanza's mwt expands into several words.


@pytest.mark.parametrize(
    ("language", "sentence", "written_form", "words"),
    [
        ("de", "Er geht zum Haus.", "zum", ["zu", "dem"]),
        ("it", "Voglio dirglielo.", "dirglielo", ["dir", "glie", "lo"]),
        ("fr", "Il mange du pain.", "du", ["de", "le"]),
        ("el", "Πάω στο σπίτι.", "στο", ["σε", "το"]),
    ],
)
@requires_provisioned_models
def test_real_pipeline_records_a_multiword_token(
    language: str, sentence: str, written_form: str, words: list[str]
) -> None:
    from mouseion_nlp import producer as producer_module

    environment = {"STANZA_RESOURCES_DIR": os.environ[STANZA_RESOURCES_ENV]}
    producer_module._stanza_pipeline.cache_clear()
    try:
        with patch.dict(os.environ, environment, clear=False):
            producer = Producer()
            producer.warmup(language)
            artifact = producer.analyze(sentence, language)
    finally:
        producer_module._stanza_pipeline.cache_clear()

    analyzed = artifact.sentences[0]
    multiword = next(m for m in analyzed.multiword_tokens if m.written_form == written_form)
    covered = [
        token.surface.lower()
        for token in analyzed.tokens[multiword.first_word_ordinal : multiword.last_word_ordinal + 1]
    ]
    assert covered == words


@requires_provisioned_models
def test_real_german_pipeline_emits_an_stts_native_tag() -> None:
    with offline_pipeline("de") as producer:
        artifact = producer.analyze("Der Hund schläft.", "de")

    assert producer.native_tag_scheme("de") == "stts"
    assert artifact.native_tag_scheme == "stts"
    tags = [token.native_tag for analyzed in artifact.sentences for token in analyzed.tokens]
    assert "ART" in tags, f"the article keeps its STTS tag: {tags}"


@requires_provisioned_models
def test_real_french_pipeline_emits_no_native_tag() -> None:
    with offline_pipeline("fr") as producer:
        artifact = producer.analyze("Le chien dort.", "fr")

    assert producer.native_tag_scheme("fr") == ""
    assert artifact.native_tag_scheme == ""
    tags = [token.native_tag for analyzed in artifact.sentences for token in analyzed.tokens]
    assert tags
    assert all(tag == "" for tag in tags)

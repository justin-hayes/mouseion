"""Opt-in pinned-model golden check for Italian, the release gate for `it`.

This is not part of default CI. It replays the committed 90-string Italian
regression corpus (``testdata/italian_golden_corpus.json``) through the real,
pinned Stanza 1.15.1 combined pipeline and asserts the reviewed sentence
boundaries, tokens, canonical lemmas, parts of speech, Multiword-token spans,
person Named-entity spans and every target's document-absolute span. The corpus
holds the #3872 probe's reviewed observations with its corpus fixes applied; the
#3873 identity rules are recorded as each target's expected canonical lemma.

The corpus carries the analyzer morphology, dependency and head #3887 reads and
the reviewed Multiword and Named-entity spans #3883 changes. Those inputs are
recorded but only the span metadata is replayed here.

The optional allowlist has one record per currently failing invariant:

    {"scope": "target", "id": "sent-08", "span": [59, 61],
     "check": "python", "invariant": "lemma",
     "defect": "canonical-parity", "ticket": "#3875"}

``scope`` is one of boundary, token, target, multiword or entity; ``check`` is
python or go; ``invariant`` names the exact assertion (boundaries, tokens,
lemma, upos, raw_lemma, multiword, contraction, source_text, entity,
eligibility, parity or anchor). Each record is owned by the ticket that repairs
it, so later tickets delete only their own
records. A record whose invariant starts passing fails the check, which keeps
the allowlist shrinking. An ``accepted-model-limit`` record carries a
``reason`` instead of a ticket and is the only kind that survives #3888. The
whole ``allowlist`` key may be absent once it is empty.

Run it after provisioning the pinned models into a persistent directory:

```sh
STANZA_RESOURCES_DIR="$PWD/.stanza_resources" HF_HOME="$PWD/.huggingface" \\
  MOUSEION_NLP_WARM_LANGUAGES=it .venv/bin/python -m mouseion_nlp.provision
MOUSEION_TEST_STANZA_RESOURCES_DIR="$PWD/.stanza_resources" \\
  PYTHONPATH=nlp/src:gen/python .venv/bin/pytest -q nlp/tests/test_italian_golden.py
```

``make italian-golden`` wraps the test run. ``HF_HOME`` must be exported before
the test process starts, because the Hugging Face cache location is resolved at
import time.
"""

from __future__ import annotations

import json
import os
import unicodedata
from pathlib import Path
from unittest.mock import patch

import pytest
import pytest
from golden_invariants import (
    CapturedProducer,
    contraction_component_checks,
    raw_lemma_checks,
    source_text_checks,
)

from mouseion_nlp.italian_tables import ITALIAN_CONTRACTIONS

STANZA_RESOURCES_ENV = "MOUSEION_TEST_STANZA_RESOURCES_DIR"
CORPUS = json.loads(
    (Path(__file__).parent / "testdata" / "italian_golden_corpus.json").read_text(encoding="utf-8")
)
EXPECTED_STRINGS = 90
EXPECTED_CATEGORIES = 13
EXPECTED_SENTENCES = 111
EXPECTED_TOKENS = 1330
EXPECTED_MULTIWORD_TOKENS = 59
EXPECTED_NAMED_ENTITIES = 28
EXPECTED_TARGETS = 386

# Every allowlist record must name one of these check/invariant pairs, so an
# exception can never waive a whole object or the wrong assertion.
INVARIANTS = {
    ("python", "boundary"): {"boundaries", "source_text"},
    ("python", "token"): {"tokens", "lemma", "upos", "raw_lemma", "source_text"},
    ("python", "target"): {"lemma", "upos"},
    ("python", "multiword"): {"multiword", "contraction", "source_text"},
    ("python", "entity"): {"entity"},
    ("go", "target"): {"eligibility", "parity", "anchor", "entity"},
    ("go", "multiword"): {"multiword"},
    ("go", "entity"): {"entity"},
}
SCOPES = {"boundary", "token", "target", "multiword", "entity"}
CHECKS = {"python", "go"}
NAMED_ENTITY_TYPES = {"person", "place", "organisation", "other"}

requires_provisioned_models = pytest.mark.skipif(
    not os.environ.get(STANZA_RESOURCES_ENV),
    reason=(
        f"set {STANZA_RESOURCES_ENV} to a directory provisioned with the pinned Italian "
        "models (see the module docstring) to run the release gate"
    ),
)


def _clean_lexical_surface(surface: str) -> str:
    """Mirror ``textmatch.CleanLexicalSurface`` for span checks."""
    surface = surface.strip()
    if not surface:
        return ""
    runes = list(surface)
    start, end = 0, len(runes)

    def is_edge_decoration(character: str) -> bool:
        return character not in {"'", "\u2019"} and unicodedata.category(character)[0] in {
            "P",
            "S",
        }

    while start < end and is_edge_decoration(runes[start]):
        start += 1
    while end > start and is_edge_decoration(runes[end - 1]):
        end -= 1
    if start == end:
        return surface
    return "".join(runes[start:end])


def _allowlist() -> list[dict]:
    """Return the optional allowlist, accepting an absent key."""
    return CORPUS.get("allowlist") or []


def _exception_key(item: dict, span: list[int] | None) -> tuple:
    return (
        item["scope"],
        item["id"],
        None if span is None else span[0],
        item["check"],
        item["invariant"],
    )


def _derived_span(tokens: list[dict], first: int, last: int) -> list[int]:
    return [tokens[first]["span"][0], tokens[last]["span"][1]]


def _entry_objects(entry: dict) -> dict[tuple[str, int], dict]:
    """Map every allowlist-addressable corpus object to its sentence."""
    objects: dict[tuple[str, int], dict] = {}
    for sentence in entry["sentences"]:
        for token in sentence["tokens"]:
            objects[("token", token["span"][0])] = token
        for multiword in sentence["multiword_tokens"]:
            objects[("multiword", multiword["span"][0])] = multiword
        for entity in sentence["named_entities"]:
            objects[
                (
                    "entity",
                    _derived_span(
                        sentence["tokens"],
                        entity["first_word_ordinal"],
                        entity["last_word_ordinal"],
                    )[0],
                )
            ] = entity
        for target in sentence["targets"]:
            objects[("target", target["span"][0])] = target
    return objects


def _check_sentence_shape(
    entry: dict, sentence: dict, cursor: int, target_keys: set[str]
) -> tuple[int, int, int, int, int]:
    """Check one reviewed sentence and return (end, tokens, targets, mwt, ne)."""
    start = entry["text"].index(sentence["text"], cursor)
    end = start + len(sentence["text"])
    assert sentence["tokens"], (entry["id"], sentence["text"])
    tokens = sentence["tokens"]
    for token in tokens:
        token_start, token_end = token["span"]
        assert start <= token_start < token_end <= end, (entry["id"], token)
    for multiword in sentence["multiword_tokens"]:
        first, last = multiword["first_word_ordinal"], multiword["last_word_ordinal"]
        assert 0 <= first <= last < len(tokens), (entry["id"], multiword)
        mwt_start, mwt_end = multiword["span"]
        assert start <= mwt_start < mwt_end <= end, (entry["id"], multiword)
        assert mwt_start == tokens[first]["span"][0], (entry["id"], multiword)
        assert mwt_end == tokens[last]["span"][1], (entry["id"], multiword)
        written = _clean_lexical_surface(entry["text"][mwt_start:mwt_end])
        assert written.casefold() == _clean_lexical_surface(multiword["written_form"]).casefold(), (
            entry["id"],
            multiword,
        )
    for entity in sentence["named_entities"]:
        first, last = entity["first_word_ordinal"], entity["last_word_ordinal"]
        assert entity["type"] in NAMED_ENTITY_TYPES, (entry["id"], entity)
        assert 0 <= first <= last < len(tokens), (entry["id"], entity)
    for target in sentence["targets"]:
        key = _target_key(entry["id"], target)
        assert key not in target_keys, (entry["id"], target["form"])
        target_keys.add(key)
        target_start, target_end = target["span"]
        assert start <= target_start < target_end <= end, (entry["id"], target)
        observed = _clean_lexical_surface(entry["text"][target_start:target_end])
        expected = _clean_lexical_surface(target["form"])
        assert observed.casefold() == expected.casefold(), (entry["id"], target)
        covered = any(token["span"][0] == target_start for token in tokens)
        covered = covered or any(
            multiword["span"][0] == target_start and multiword["span"][1] >= target_end
            for multiword in sentence["multiword_tokens"]
        )
        assert covered, (entry["id"], target)
    return (
        end,
        len(tokens),
        len(sentence["targets"]),
        len(sentence["multiword_tokens"]),
        len(sentence["named_entities"]),
    )


def _target_key(entry_id: str, target: dict) -> str:
    return f"{entry_id}\u0000{target['form']}\u0000{target['span'][0]}"


def test_italian_golden_corpus_is_self_consistent() -> None:
    """The committed corpus stays complete and its spans slice to their forms.

    This runs in default CI, without models: it guards the corpus itself rather
    than the pinned-model analysis, which the opt-in tests below assert.
    """
    assert len(CORPUS["strings"]) == EXPECTED_STRINGS
    categories = {entry["category"] for entry in CORPUS["strings"]}
    assert len(categories) == EXPECTED_CATEGORIES, categories

    sentences = tokens = targets = multiwords = entities = 0
    target_keys: set[str] = set()
    entries: dict[str, dict] = {}
    for entry in CORPUS["strings"]:
        assert entry["id"] not in entries, entry["id"]
        entries[entry["id"]] = entry
        cursor = 0
        assert entry["sentences"], entry["id"]
        for sentence in entry["sentences"]:
            cursor, sentence_tokens, sentence_targets, sentence_multiwords, sentence_entities = (
                _check_sentence_shape(entry, sentence, cursor, target_keys)
            )
            sentences += 1
            tokens += sentence_tokens
            targets += sentence_targets
            multiwords += sentence_multiwords
            entities += sentence_entities

    assert sentences == EXPECTED_SENTENCES
    assert tokens == EXPECTED_TOKENS
    assert targets == EXPECTED_TARGETS
    assert multiwords == EXPECTED_MULTIWORD_TOKENS
    assert entities == EXPECTED_NAMED_ENTITIES

    seen: set[tuple] = set()
    for item in _allowlist():
        assert item["scope"] in SCOPES, item
        assert item["check"] in CHECKS, item
        assert item["invariant"] in INVARIANTS[(item["check"], item["scope"])], item
        assert item["defect"], item
        if item["scope"] == "boundary":
            assert "span" not in item, item
        else:
            assert len(item["span"]) == 2, item
        key = _exception_key(item, item.get("span"))
        assert key not in seen, item
        seen.add(key)
        entry = entries[item["id"]]
        if item["scope"] == "boundary":
            assert item["id"] in entries, item
        elif (item["scope"], item["span"][0]) in _entry_objects(entry):
            pass
        else:
            # An observed-only Multiword or Named-entity span is waived by a
            # record the corpus does not carry; only its bounds are checkable.
            assert item["scope"] in {"multiword", "entity"}, item
            start, end = item["span"]
            assert 0 <= start < end <= len(entry["text"]), item
        if item["defect"] == "accepted-model-limit":
            assert item.get("reason"), item
        else:
            assert item.get("ticket"), item
            assert item["ticket"].startswith("#"), item
            assert item["ticket"][1:].isdigit(), item


@pytest.fixture(scope="module")
def italian_producer() -> CapturedProducer:
    """Build the real Italian pipeline and capture each Document before mapping."""
    from mouseion_nlp import producer as producer_module

    producer_module._stanza_pipeline.cache_clear()
    environment = {"STANZA_RESOURCES_DIR": os.environ[STANZA_RESOURCES_ENV]}
    documents: list = []

    def factory(language: str):
        pipeline = producer_module._stanza_pipeline(language)

        def run(text: str):
            document = pipeline(text)
            documents.append(document)
            return document

        return run

    try:
        with patch.dict(os.environ, environment, clear=False):
            producer = CapturedProducer(factory, documents)
            producer.warmup("it")
            yield producer
    finally:
        producer_module._stanza_pipeline.cache_clear()


class _Replay:
    """Record one replay's failures and which allowlist keys it evaluated."""

    def __init__(self, allowlisted: dict[tuple, dict]) -> None:
        self.allowlisted = allowlisted
        self.evaluated: set[tuple] = set()
        self.failed: set[tuple] = set()
        self.messages: list[str] = []

    def check(self, key: tuple, detail: str, passed: bool) -> None:
        self.evaluated.add(key)
        if passed:
            return
        self.failed.add(key)
        if key not in self.allowlisted:
            scope, entry_id, start, _check, invariant = key
            self.messages.append(f"{entry_id}: {scope} {start} {invariant}: {detail}")

    def finish(self) -> list[str]:
        messages = list(self.messages)
        for key, item in self.allowlisted.items():
            if key not in self.evaluated:
                messages.append(f"allowlisted {key!r} does not exist")
            elif key not in self.failed:
                messages.append(
                    f"allowlisted {key!r} now passes ({item.get('defect', '')}): "
                    "delete its allowlist entry"
                )
        return messages


def _key(scope: str, entry_id: str, start: int | None, invariant: str) -> tuple:
    return (scope, entry_id, start, "python", invariant)


def _check_boundaries(entry: dict, sentences: list, replay: _Replay) -> None:
    expected = [sentence["text"] for sentence in entry["sentences"]]
    observed = [sentence.text for sentence in sentences]
    replay.check(
        _key("boundary", entry["id"], None, "boundaries"),
        f"boundaries {observed!r} != {expected!r}",
        observed == expected,
    )


def _check_tokens(entry: dict, sentences: list, replay: _Replay) -> dict[int, object]:
    """Check the flattened tokens and return the first observed token per start."""
    expected_tokens = [token for sentence in entry["sentences"] for token in sentence["tokens"]]
    observed_queues: dict[int, list] = {}
    observed_first: dict[int, object] = {}
    for sentence in sentences:
        for token in sentence.tokens:
            observed_queues.setdefault(token.location.start_offset, []).append(token)
            observed_first.setdefault(token.location.start_offset, token)
    for expected in expected_tokens:
        start = expected["span"][0]
        queue = observed_queues.get(start)
        observed = queue.pop(0) if queue else None
        if observed is None:
            replay.check(
                _key("token", entry["id"], start, "tokens"),
                f"missing token {expected['surface']}",
                False,
            )
            continue
        observed_span = [observed.location.start_offset, observed.location.end_offset]
        replay.check(
            _key("token", entry["id"], start, "tokens"),
            f"token {expected['surface']}: {observed_span!r} {observed.surface!r} "
            f"{observed.raw_lemma!r} != {expected['span']!r} {expected['surface']!r} "
            f"{expected['raw_lemma']!r}",
            observed.surface == expected["surface"]
            and observed_span == expected["span"]
            and observed.raw_lemma == expected["raw_lemma"],
        )
        replay.check(
            _key("token", entry["id"], start, "lemma"),
            f"token {expected['surface']}: {observed.canonical_lemma!r} != "
            f"{expected['canonical_lemma']!r}",
            observed.canonical_lemma == expected["canonical_lemma"],
        )
        replay.check(
            _key("token", entry["id"], start, "upos"),
            f"token {expected['surface']}: {observed.pos!r} != {expected['pos']!r}",
            observed.pos == expected["pos"],
        )
    for start, queue in observed_queues.items():
        for _token in queue:
            replay.check(
                _key("token", entry["id"], start, "tokens"),
                f"unexpected token at {start}",
                False,
            )
    return observed_first


def _check_multiwords(entry: dict, sentences: list, replay: _Replay) -> None:
    expected = {
        (multiword["span"][0], multiword["span"][1], multiword["written_form"])
        for sentence in entry["sentences"]
        for multiword in sentence["multiword_tokens"]
    }
    observed = {
        (
            multiword.location.start_offset,
            multiword.location.end_offset,
            multiword.written_form,
        )
        for sentence in sentences
        for multiword in sentence.multiword_tokens
    }
    for start, end, written in expected | observed:
        replay.check(
            _key("multiword", entry["id"], start, "multiword"),
            f"multiword {written!r} {start}:{end}: expected {(start, end, written) in expected}, "
            f"observed {(start, end, written) in observed}",
            (start, end, written) in expected and (start, end, written) in observed,
        )


def _check_entities(entry: dict, sentences: list, replay: _Replay) -> None:
    expected = set()
    for sentence in entry["sentences"]:
        for entity in sentence["named_entities"]:
            span = _derived_span(
                sentence["tokens"], entity["first_word_ordinal"], entity["last_word_ordinal"]
            )
            expected.add((span[0], span[1], entity["type"]))
    observed = set()
    for sentence in sentences:
        tokens = list(sentence.tokens)
        for entity in sentence.named_entities:
            observed.add(
                (
                    tokens[entity.first_word_ordinal].location.start_offset,
                    tokens[entity.last_word_ordinal].location.end_offset,
                    entity.type,
                )
            )
    for start, end, entity_type in expected | observed:
        replay.check(
            _key("entity", entry["id"], start, "entity"),
            f"entity {entity_type!r} {start}:{end}: expected {(start, end, entity_type) in expected}, "
            f"observed {(start, end, entity_type) in observed}",
            (start, end, entity_type) in expected and (start, end, entity_type) in observed,
        )


def _check_targets(entry: dict, observed_first: dict[int, object], replay: _Replay) -> None:
    for sentence in entry["sentences"]:
        for target in sentence["targets"]:
            start = target["span"][0]
            observed = observed_first.get(start)
            if observed is None:
                replay.check(
                    _key("target", entry["id"], start, "lemma"),
                    f"{target['form']}: missing token",
                    False,
                )
                continue
            replay.check(
                _key("target", entry["id"], start, "lemma"),
                f"{target['form']}: lemma {observed.canonical_lemma!r} != {target['lemma']!r}",
                observed.canonical_lemma == target["lemma"],
            )
            replay.check(
                _key("target", entry["id"], start, "upos"),
                f"{target['form']}: upos {observed.pos!r} != {target['pos']!r}",
                observed.pos == target["pos"],
            )


def _check_source_and_component_invariants(
    entry: dict, artifact, document, replay: _Replay
) -> None:
    sentences = list(artifact.sentences)
    for check in raw_lemma_checks(document, sentences, "it"):
        replay.check(
            _key("token", entry["id"], check.start, "raw_lemma"),
            f"token {check.start}:{check.end} member {check.member}: {check.detail}",
            check.passed,
        )
    for check in contraction_component_checks(sentences, ITALIAN_CONTRACTIONS):
        replay.check(
            _key("multiword", entry["id"], check.start, "contraction"),
            f"multiword {check.start}:{check.end} member {check.member}: {check.detail}",
            check.passed,
        )
    for check in source_text_checks(entry["text"], sentences):
        if check.scope == "boundary":
            key = _key("boundary", entry["id"], None, "source_text")
        elif check.scope == "multiword":
            key = _key("multiword", entry["id"], check.start, "source_text")
        else:
            key = _key("token", entry["id"], check.start, "source_text")
        replay.check(key, check.detail, check.passed)


def _replay_entry(entry: dict, artifact, document, replay: _Replay) -> None:
    sentences = list(artifact.sentences)
    _check_boundaries(entry, sentences, replay)
    observed_first = _check_tokens(entry, sentences, replay)
    _check_multiwords(entry, sentences, replay)
    _check_entities(entry, sentences, replay)
    _check_targets(entry, observed_first, replay)
    _check_source_and_component_invariants(entry, artifact, document, replay)


@requires_provisioned_models
def test_italian_golden_corpus_matches_the_pinned_models(
    italian_producer: CapturedProducer,
) -> None:
    allowlisted = {
        _exception_key(item, item.get("span")): item
        for item in _allowlist()
        if item["check"] == "python"
    }
    replay = _Replay(allowlisted)
    for entry in CORPUS["strings"]:
        artifact = italian_producer.analyze(entry["text"], "it")
        assert artifact.normalization_profile.name == "italian", entry["id"]
        _replay_entry(entry, artifact, italian_producer.document, replay)
    messages = replay.finish()
    assert not messages, "\n".join(messages)

"""Opt-in pinned-model golden check for French, the release gate for `fr`.

This is not part of default CI. It runs two sections of the committed French
corpus (``testdata/french_golden_corpus.json``) through the real, pinned
Stanza 1.15.1 French pipeline.

Section one is the 47-string anchoring corpus: the #2152 probe plus the ADR 0102
dialogue repairs. Its expected sentence boundaries, tokens, lemmas and target
anchors are reviewed observations, including the 19 targets only the
persisted-token anchor reaches.

Section two is the #3898 probe's 90-string learner-outcome corpus (552
targets): each target records the reviewed canonical lemma, UPOS and vocabulary
decision with the probe's corpus fixes applied. The corpus carries the analyzer
morphology, dependency and head the later repair tickets read, plus the
Multiword-token and Named-entity spans the vocabulary decision consumes. Only
the spans, boundaries, lemmas and UPOS are replayed here; the deterministic Go
companion (``internal/sentencequality/french_golden_test.go``) checks
eligibility, canonical parity and anchoring over the same file.

The optional allowlist has one record per currently failing invariant:

    {"scope": "target", "id": "ng-01", "span": [33, 37],
     "check": "go", "invariant": "eligibility",
     "defect": "negation-particle-eligibility", "ticket": "#3904"}

``scope`` is one of boundary, token, target, multiword or entity; ``check`` is
python or go; ``invariant`` names the exact assertion (boundaries, tokens,
lemma, upos, multiword, entity, eligibility, parity or anchor). Each record
names its defect class and is owned by the ticket that repairs it, so later
tickets delete only their own records. An ``accepted-model-limit`` record
carries a ``reason`` instead of a ticket and is the only kind that survives
#3915. A record whose invariant starts passing fails the check, which keeps the
allowlist shrinking. The whole ``allowlist`` key may be absent once it is empty.
``pending_policy`` marks a target that waits on #3899; it is metadata, never a
waiver.

Run it after provisioning the pinned models into a persistent directory:

```sh
STANZA_RESOURCES_DIR="$PWD/.stanza_resources" HF_HOME="$PWD/.huggingface" \\
  MOUSEION_NLP_WARM_LANGUAGES=fr .venv/bin/python -m mouseion_nlp.provision
MOUSEION_TEST_STANZA_RESOURCES_DIR="$PWD/.stanza_resources" \\
  PYTHONPATH=nlp/src:gen/python .venv/bin/pytest -q nlp/tests/test_french_golden.py
```

``make french-golden`` wraps the test run. ``HF_HOME`` must be exported before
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
import stanza

from mouseion_nlp import Producer
from mouseion_nlp.model_config import model_config_for_language

STANZA_RESOURCES_ENV = "MOUSEION_TEST_STANZA_RESOURCES_DIR"
CORPUS = json.loads(
    (Path(__file__).parent / "testdata" / "french_golden_corpus.json").read_text(encoding="utf-8")
)
ANCHORING_SECTION = [entry for entry in CORPUS["strings"] if "category" not in entry]
LEARNER_SECTION = [entry for entry in CORPUS["strings"] if "category" in entry]
EXPECTED_STRINGS = 47
EXPECTED_TOKENS = 345
EXPECTED_TARGETS = 116
EXPECTED_OFFSET_ANCHORED = 19
EXPECTED_LEARNER_STRINGS = 90
EXPECTED_LEARNER_CATEGORIES = 12
EXPECTED_LEARNER_SENTENCES = 105
EXPECTED_LEARNER_TOKENS = 1520
EXPECTED_LEARNER_TARGETS = 552

# Every allowlist record must name one of these check/invariant pairs, so an
# exception can never waive a whole object or the wrong assertion.
INVARIANTS = {
    ("python", "boundary"): {"boundaries"},
    ("python", "token"): {"tokens", "lemma", "upos"},
    ("python", "target"): {"lemma", "upos"},
    ("python", "multiword"): {"multiword"},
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
        f"set {STANZA_RESOURCES_ENV} to a directory provisioned with the pinned French "
        "models (see the module docstring) to run the release gate"
    ),
)


def _clean_lexical_surface(surface: str) -> str:
    """Mirror ``textmatch.CleanLexicalSurface`` for the persisted-token anchor.

    The Go anchor compares a target against each persisted token's cleaned
    surface; the same cleaning must decide the anchor here, so the check
    verifies the offsets the product actually consumes.
    """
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


def _first_token_anchor(sentence: str, target: str, tokens: list) -> list | None:
    """Return the span of the first persisted token the product anchors ``target`` on.

    Mirrors ``cardexport.tokenAnchorSpan``: the first token whose cleaned
    surface case-folds to the target, accepted only when the sentence text at
    the token's own span cleans the same way.
    """
    cleaned = _clean_lexical_surface(target)
    for token in tokens:
        if _clean_lexical_surface(token.surface).casefold() != cleaned.casefold():
            continue
        start, end = token.location.start_offset, token.location.end_offset
        if _clean_lexical_surface(sentence[start:end]).casefold() != cleaned.casefold():
            return None
        return [start, end]
    return None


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
        for multiword in sentence.get("multiword_tokens", []):
            objects[("multiword", multiword["span"][0])] = multiword
        for entity in sentence.get("named_entities", []):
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


def test_french_golden_corpus_is_self_consistent() -> None:
    """The committed corpus stays complete and its anchors slice to their forms.

    This runs in default CI, without models: it guards the corpus itself rather
    than the pinned-model analysis, which the opt-in tests below assert.
    """
    _check_anchoring_section()
    entries = _check_learner_section()
    _check_allowlist(entries)


def _check_anchoring_section() -> None:
    """Check the 47-string anchoring section's shape and expected totals."""
    assert len(ANCHORING_SECTION) == EXPECTED_STRINGS
    total_tokens = 0
    total_targets = 0
    offset_anchored = 0
    for entry in ANCHORING_SECTION:
        assert entry["sentences"], entry["id"]
        for sentence in entry["sentences"]:
            assert sentence["text"] == entry["text"], entry["id"]
            for token in sentence["tokens"]:
                total_tokens += 1
                start, end = token["span"]
                assert 0 <= start < end <= len(sentence["text"]), (entry["id"], token)
            for target in sentence["targets"]:
                total_targets += 1
                if not target["word_bounded"]:
                    offset_anchored += 1
                start, end = target["span"]
                observed = _clean_lexical_surface(sentence["text"][start:end]).casefold()
                expected = _clean_lexical_surface(target["form"]).casefold()
                assert observed == expected, (entry["id"], target)
    assert total_tokens == EXPECTED_TOKENS
    assert total_targets == EXPECTED_TARGETS
    assert offset_anchored == EXPECTED_OFFSET_ANCHORED


def _check_learner_section() -> dict[str, dict]:
    """Check the learner-outcome section's shape; return it keyed by id."""
    entries: dict[str, dict] = {}
    sentences = tokens = targets = 0
    categories = set()
    target_keys: set[str] = set()
    for entry in LEARNER_SECTION:
        assert entry["id"] not in entries, entry["id"]
        entries[entry["id"]] = entry
        categories.add(entry["category"])
        assert entry["sentence_count"] == len(entry["sentences"]), entry["id"]
        cursor = 0
        for sentence in entry["sentences"]:
            cursor, sentence_tokens, sentence_targets = _check_learner_sentence(
                entry, sentence, cursor, target_keys
            )
            sentences += 1
            tokens += sentence_tokens
            targets += sentence_targets
    assert len(entries) == EXPECTED_LEARNER_STRINGS
    assert len(categories) == EXPECTED_LEARNER_CATEGORIES
    assert sentences == EXPECTED_LEARNER_SENTENCES
    assert tokens == EXPECTED_LEARNER_TOKENS
    assert targets == EXPECTED_LEARNER_TARGETS
    return entries


def _check_allowlist(entries: dict[str, dict]) -> None:
    """Validate every allowlist record against the section it names."""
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
        assert item["id"] in entries, item
        _check_allowlist_address(entries[item["id"]], item)
        if item["defect"] == "accepted-model-limit":
            assert item.get("reason"), item
        else:
            assert item.get("ticket"), item
            assert item["ticket"].startswith("#"), item
            assert item["ticket"][1:].isdigit(), item


def _check_allowlist_address(entry: dict, item: dict) -> None:
    """Check one record addresses an object in the entry it names."""
    if item["scope"] == "boundary" or (item["scope"], item["span"][0]) in _entry_objects(entry):
        return
    # An observed-only Multiword or Named-entity span is waived by a record the
    # corpus does not carry; only its bounds are checkable.
    assert item["scope"] in {"multiword", "entity"}, item
    start, end = item["span"]
    assert 0 <= start < end <= len(entry["text"]), item


def _check_learner_sentence(
    entry: dict, sentence: dict, cursor: int, target_keys: set[str]
) -> tuple[int, int, int]:
    """Check one reviewed learner-outcome sentence; return (end, tokens, targets)."""
    start = entry["text"].index(sentence["text"], cursor)
    end = start + len(sentence["text"])
    assert sentence["tokens"], (entry["id"], sentence["text"])
    tokens = sentence["tokens"]
    for token in tokens:
        token_start, token_end = token["span"]
        assert start <= token_start < token_end <= end, (entry["id"], token)
        assert token["surface"], (entry["id"], token)
        assert token["canonical_lemma"], (entry["id"], token)
        assert token["pos"], (entry["id"], token)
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
        assert isinstance(target["vocabulary"], bool), (entry["id"], target)
        if "pending_policy" in target:
            assert isinstance(target["pending_policy"], bool), (entry["id"], target)
        if "idiom" in target:
            assert isinstance(target["idiom"], str), (entry["id"], target)
            assert target["idiom"], (entry["id"], target)
        observed = _clean_lexical_surface(entry["text"][target_start:target_end])
        expected = _clean_lexical_surface(target["form"])
        assert observed.casefold() == expected.casefold(), (entry["id"], target)
        covered = any(
            token["span"][0] <= target_start and target_end <= token["span"][1] for token in tokens
        )
        covered = covered or _covered_by_adjacent_tokens(target_start, target_end, tokens)
        covered = covered or any(
            multiword["span"][0] <= target_start and target_end <= multiword["span"][1]
            for multiword in sentence["multiword_tokens"]
        )
        assert covered, (entry["id"], target)
    return end, len(tokens), len(sentence["targets"])


def _covered_by_adjacent_tokens(start: int, end: int, tokens: list[dict]) -> bool:
    """Whether consecutive, gap-free tokens span the target.

    A compound the tokenizer splits (``rendez-vous``) has no single covering
    token; its two halves are adjacent and together cover the word.
    """
    for index, token in enumerate(tokens):
        if token["span"][0] != start:
            continue
        covered = token["span"][1]
        following = index + 1
        while covered < end and following < len(tokens) and tokens[following]["span"][0] == covered:
            covered = tokens[following]["span"][1]
            following += 1
        if covered >= end:
            return True
    return False


def _target_key(entry_id: str, target: dict) -> str:
    return f"{entry_id}\u0000{target['form']}\u0000{target['span'][0]}"


@pytest.fixture(scope="module")
def french_producer() -> Producer:
    """Build the real French pipeline from the provisioned pinned models."""
    from mouseion_nlp import producer as producer_module

    producer_module._stanza_pipeline.cache_clear()
    environment = {"STANZA_RESOURCES_DIR": os.environ[STANZA_RESOURCES_ENV]}
    try:
        with patch.dict(os.environ, environment, clear=False):
            producer = Producer()
            producer.warmup("fr")
            yield producer
    finally:
        producer_module._stanza_pipeline.cache_clear()


@requires_provisioned_models
def test_french_golden_models_are_the_pinned_ones(french_producer: Producer) -> None:
    config = model_config_for_language("fr")
    assert stanza.__version__ == CORPUS["model"]["stanza_version"]
    assert french_producer.model_version("fr") == CORPUS["model"]["model_version"]
    assert config.processors == CORPUS["model"]["processors"]
    assert config.package == CORPUS["model"]["package"]


@requires_provisioned_models
def test_french_golden_anchoring_section_matches_the_pinned_models(
    french_producer: Producer,
) -> None:
    anchored = 0
    offset_anchored = 0
    for entry in ANCHORING_SECTION:
        artifact = french_producer.analyze(entry["text"], "fr")
        assert artifact.normalization_profile.name == "french", entry["id"]
        sentences = list(artifact.sentences)
        assert [sentence.text for sentence in sentences] == [
            expected["text"] for expected in entry["sentences"]
        ], entry["id"]
        for expected, sentence in zip(entry["sentences"], sentences, strict=True):
            assert sentence.text == expected["text"], (entry["id"], expected["text"], sentence.text)
            tokens = list(sentence.tokens)
            assert len(tokens) == len(expected["tokens"]), (entry["id"], expected["tokens"])
            for expected_token, token in zip(expected["tokens"], tokens, strict=True):
                observed = {
                    "surface": token.surface,
                    "raw_lemma": token.raw_lemma,
                    "canonical_lemma": token.canonical_lemma,
                    "pos": token.pos,
                    "span": [token.location.start_offset, token.location.end_offset],
                }
                assert observed == expected_token, (entry["id"], expected_token, observed)
            for target in expected["targets"]:
                anchor = _first_token_anchor(sentence.text, target["form"], list(sentence.tokens))
                assert anchor == target["span"], (entry["id"], target, anchor)
                anchored += 1
                if not target["word_bounded"]:
                    offset_anchored += 1
    assert anchored == EXPECTED_TARGETS
    assert offset_anchored == EXPECTED_OFFSET_ANCHORED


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


def _check_tokens(entry: dict, sentences: list, replay: _Replay) -> list:
    """Check the flattened tokens and return the observed tokens."""
    expected_tokens = [token for sentence in entry["sentences"] for token in sentence["tokens"]]
    observed_queues: dict[int, list] = {}
    observed_tokens: list = []
    for sentence in sentences:
        for token in sentence.tokens:
            observed_queues.setdefault(token.location.start_offset, []).append(token)
            observed_tokens.append(token)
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
    return observed_tokens


def _target_token(target: dict, observed_tokens: list):
    """Return the persisted token a target names.

    A Multiword token's words share its written span, and a contraction target
    names the second word (``auquel`` is *à* + *lequel*), so an exact-start
    candidate whose canonical lemma matches wins. An inversion-hyphen token
    (``dit-il``) carries the preceding hyphen in its span, so a target inside
    the token falls back to it.
    """
    candidates = [
        token for token in observed_tokens if token.location.start_offset == target["span"][0]
    ]
    if candidates:
        for token in candidates:
            if token.canonical_lemma == target["lemma"]:
                return token
        return candidates[0]
    for token in observed_tokens:
        if token.location.start_offset <= target["span"][0] < token.location.end_offset:
            return token
    return None


def _check_targets(entry: dict, observed_tokens: list, replay: _Replay) -> None:
    for sentence in entry["sentences"]:
        for target in sentence["targets"]:
            start = target["span"][0]
            observed = _target_token(target, observed_tokens)
            if observed is None:
                replay.check(
                    _key("target", entry["id"], start, "lemma"),
                    f"{target['form']}: missing token",
                    False,
                )
                replay.check(
                    _key("target", entry["id"], start, "upos"),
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


@requires_provisioned_models
def test_french_golden_learner_section_matches_the_pinned_models(
    french_producer: Producer,
) -> None:
    allowlisted = {
        _exception_key(item, item.get("span")): item
        for item in _allowlist()
        if item["check"] == "python"
    }
    replay = _Replay(allowlisted)
    for entry in LEARNER_SECTION:
        artifact = french_producer.analyze(entry["text"], "fr")
        assert artifact.normalization_profile.name == "french", entry["id"]
        sentences = list(artifact.sentences)
        _check_boundaries(entry, sentences, replay)
        observed_tokens = _check_tokens(entry, sentences, replay)
        _check_targets(entry, observed_tokens, replay)
    messages = replay.finish()
    assert not messages, "\n".join(messages)

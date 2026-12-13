"""Opt-in pinned-model golden check for Modern Greek, the release gate for `el`.

This is not part of default CI. It replays the committed 90-string Greek
regression corpus (``testdata/greek_golden_corpus.json``) through the real,
pinned Stanza 1.15.1 Greek pipeline and the Greek-BERT dependency parser, and
asserts the reviewed sentence boundaries, tokens, canonical lemmas and parts of
speech, plus every target's document-absolute span. The corpus holds the #3926
probe's reviewed observations with its corpus fixes applied; targets that depend
on the #3927 identity policy are marked ``pending_policy`` and record today's
output: the marker is metadata, never a waiver.

Modern Greek has no pinned Named-entity recogniser, so this corpus carries no
entities and the entity invariants are absent. Every target keeps the reviewed
lemma and UPOS (the labels an accuracy measurement such as #3942 reads)
separate from ``baseline_lemma`` and ``baseline_pos``, which record the pinned
model's output on the same token. Where a ticket owns a token-level repair (the
glued ano teleia, an abbreviation, a written ordinal), the token holds that
ticket's reviewed outcome and is marked ``repaired``: its raw spelling is
documentation, not a gate assertion, and ``baseline_raw_lemma`` /
``baseline_canonical_lemma`` keep the producer's parity input. The replay
verifies the parse fields GDEX reads -- dependency, head and morphology --
against the pinned output for every token the model produced, so no parse field
is hand-edited. The deterministic default-CI Go companion
(``internal/sentencequality/greek_golden_test.go``) reads the same file and
asserts eligibility, Go/Python canonical parity, the Sentence quality boundary
rule, headword display and the reviewed idiom candidates.

The optional allowlist has one record per currently failing invariant:

    {"scope": "target", "id": "vi-01", "span": [57, 61],
     "check": "python", "invariant": "lemma",
     "defect": "lemma-invented", "ticket": "#3940"}

``scope`` is one of boundary, token, target, multiword, sentence or idiom;
``check`` is python or go; ``invariant`` names the exact assertion
(boundaries, tokens, baseline, parse, lemma, upos, multiword, boundary,
eligibility, parity, display or match). Each record is owned by the ticket that
repairs it, so later tickets delete only their own records. A record whose
invariant starts passing fails the check, which keeps the allowlist shrinking.
An ``accepted-model-limit`` record carries a ``reason`` instead of a ticket and
is the only kind that survives #3948. The whole ``allowlist`` key may be absent
once it is empty.

A written ordinal that is never vocabulary records its reviewed lemma as a
measurement label, not a gate assertion: no ticket in this spec repairs an
ineligible numeral's canonical rewrite, so the replay does not check that
lemma. Every eligible target's lemma is still asserted.

An idiom candidate records the derivation's matching words, not a hand-written
guess: the self-consistency test below recomputes them with
``derive_dictionary_index.idiom_matching_words``, so the #3944 normalisation
change reaches the Go matcher and retires its allowlist record.

Run it after provisioning the pinned models into a persistent directory:

```sh
STANZA_RESOURCES_DIR="$PWD/.stanza_resources" HF_HOME="$PWD/.huggingface" \\
  MOUSEION_NLP_WARM_LANGUAGES=el .venv/bin/python -m mouseion_nlp.provision
MOUSEION_TEST_STANZA_RESOURCES_DIR="$PWD/.stanza_resources" \\
  PYTHONPATH=nlp/src:gen/python .venv/bin/pytest -q nlp/tests/test_greek_golden.py
```

``make greek-golden`` wraps the test run. ``HF_HOME`` must be exported before
the test process starts, because the Hugging Face cache location is resolved at
import time.
"""

from __future__ import annotations

import importlib.util
import json
import os
import sys
import unicodedata
from pathlib import Path
from unittest.mock import patch

import pytest
import stanza

from mouseion_nlp import Producer
from mouseion_nlp.model_config import model_config_for_language

STANZA_RESOURCES_ENV = "MOUSEION_TEST_STANZA_RESOURCES_DIR"
CORPUS = json.loads(
    (Path(__file__).parent / "testdata" / "greek_golden_corpus.json").read_text(encoding="utf-8")
)
EXPECTED_STRINGS = 90
EXPECTED_CATEGORIES = 12
EXPECTED_SENTENCES = 114
EXPECTED_TOKENS = 1448
EXPECTED_MULTIWORD_TOKENS = 44
EXPECTED_TARGETS = 711

# Every allowlist record must name one of these check/invariant pairs, so an
# exception can never waive a whole object or the wrong assertion.
INVARIANTS = {
    ("python", "boundary"): {"boundaries"},
    ("python", "token"): {"tokens", "baseline", "parse", "lemma", "upos"},
    ("python", "target"): {"baseline", "lemma", "upos"},
    ("python", "multiword"): {"multiword"},
    ("go", "sentence"): {"boundary"},
    ("go", "target"): {"eligibility", "parity", "display"},
    ("go", "idiom"): {"match"},
}
SCOPES = {"boundary", "token", "target", "multiword", "sentence", "idiom"}
CHECKS = {"python", "go"}

requires_provisioned_models = pytest.mark.skipif(
    not os.environ.get(STANZA_RESOURCES_ENV),
    reason=(
        f"set {STANZA_RESOURCES_ENV} to a directory provisioned with the pinned Greek "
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


def _entry_objects(entry: dict) -> dict[tuple[str, int], dict]:
    """Map every allowlist-addressable corpus object to its sentence."""
    objects: dict[tuple[str, int], dict] = {}
    for sentence in entry["sentences"]:
        for token in sentence["tokens"]:
            objects[("token", token["span"][0])] = token
        for multiword in sentence["multiword_tokens"]:
            objects[("multiword", multiword["span"][0])] = multiword
        for target in sentence["targets"]:
            objects[("target", target["span"][0])] = target
    return objects


def _entry_sentence_spans(entry: dict) -> set[tuple[int, int]]:
    """Return each sentence's first-token start and last-token end."""
    return {
        (sentence["tokens"][0]["span"][0], sentence["tokens"][-1]["span"][1])
        for sentence in entry["sentences"]
        if sentence["tokens"]
    }


def _check_sentence_shape(
    entry: dict, sentence: dict, cursor: int, target_keys: set[str]
) -> tuple[int, int, int, int]:
    """Check one reviewed sentence and return (end, tokens, targets, mwt)."""
    start = entry["text"].index(sentence["text"], cursor)
    end = start + len(sentence["text"])
    assert sentence["tokens"], (entry["id"], sentence["text"])
    tokens = sentence["tokens"]
    for token in tokens:
        token_start, token_end = token["span"]
        assert start <= token_start < token_end <= end, (entry["id"], token)
        if "repaired" in token:
            assert isinstance(token["repaired"], bool), (entry["id"], token)
        for field in ("baseline_raw_lemma", "baseline_canonical_lemma"):
            if field in token:
                assert token["repaired"] is True, (entry["id"], token)
                assert isinstance(token[field], str), (entry["id"], token)
                assert token[field], (entry["id"], token)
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
        assert isinstance(target["lemma"], str), (entry["id"], target)
        assert target["lemma"], (entry["id"], target)
        assert isinstance(target["pos"], str), (entry["id"], target)
        assert target["pos"], (entry["id"], target)
        assert isinstance(target["baseline_lemma"], str), (entry["id"], target)
        assert isinstance(target["baseline_pos"], str), (entry["id"], target)
        assert target["baseline_pos"], (entry["id"], target)
        if "pending_policy" in target:
            assert isinstance(target["pending_policy"], bool), (entry["id"], target)
    return (
        end,
        len(tokens),
        len(sentence["targets"]),
        len(sentence["multiword_tokens"]),
    )


def _target_key(entry_id: str, target: dict) -> str:
    return f"{entry_id}\u0000{target['form']}\u0000{target['span'][0]}"


def _derivation_module():
    """Load the dictionary derivation script the same way its own tests do."""
    path = Path(__file__).parents[1] / "scripts" / "derive_dictionary_index.py"
    spec = importlib.util.spec_from_file_location("derive_dictionary_index", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def _check_idioms(entry: dict, derivation) -> None:
    """The recorded words are the derivation's normalisation of the headword.

    This is what lets a derivation change (#3944) reach the Go companion: the
    corpus cannot keep a hand-written word list that the normalisation no
    longer produces.
    """
    for idiom in entry.get("idioms", []):
        assert idiom["words"], (entry["id"], idiom)
        headword_words = derivation.idiom_headword_words(idiom["headword"])
        assert idiom["words"] == derivation.idiom_matching_words("el", headword_words), (
            entry["id"],
            idiom,
        )
        start, end = idiom["span"]
        assert entry["text"][start:end] == idiom["headword"], (entry["id"], idiom)
        assert 2 <= len(headword_words) <= 4, (entry["id"], idiom)


def test_greek_golden_corpus_is_self_consistent() -> None:
    """The committed corpus stays complete and its spans slice to their forms.

    This runs in default CI, without models: it guards the corpus itself rather
    than the pinned-model analysis, which the opt-in tests below assert.
    """
    assert len(CORPUS["strings"]) == EXPECTED_STRINGS
    categories = {entry["category"] for entry in CORPUS["strings"]}
    assert len(categories) == EXPECTED_CATEGORIES, categories

    sentences = tokens = targets = multiwords = 0
    target_keys: set[str] = set()
    entries: dict[str, dict] = {}
    derivation = _derivation_module()
    for entry in CORPUS["strings"]:
        assert entry["id"] not in entries, entry["id"]
        entries[entry["id"]] = entry
        _check_idioms(entry, derivation)
        cursor = 0
        assert entry["sentences"], entry["id"]
        for sentence in entry["sentences"]:
            cursor, sentence_tokens, sentence_targets, sentence_multiwords = _check_sentence_shape(
                entry, sentence, cursor, target_keys
            )
            sentences += 1
            tokens += sentence_tokens
            targets += sentence_targets
            multiwords += sentence_multiwords

    assert sentences == EXPECTED_SENTENCES
    assert tokens == EXPECTED_TOKENS
    assert targets == EXPECTED_TARGETS
    assert multiwords == EXPECTED_MULTIWORD_TOKENS
    _check_allowlist(entries)


def _check_allowlist(entries: dict[str, dict]) -> None:
    """Each record names a real object, invariant and owner."""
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
        entry = entries[item["id"]]
        if item["scope"] == "boundary":
            assert "span" not in item, item
        elif item["scope"] == "sentence":
            assert tuple(item["span"]) in _entry_sentence_spans(entry), item
        elif (item["scope"], item["span"][0]) in _entry_objects(entry):
            pass
        else:
            # An observed-only Multiword span or an idiom candidate is waived
            # by a record the corpus does not carry; only its bounds are
            # checkable.
            assert item["scope"] in {"multiword", "idiom"}, item
            start, end = item["span"]
            assert 0 <= start < end <= len(entry["text"]), item
        if item["defect"] == "accepted-model-limit":
            assert item.get("reason"), item
        else:
            assert item.get("ticket"), item
            assert item["ticket"].startswith("#"), item
            assert item["ticket"][1:].isdigit(), item


@pytest.fixture(scope="module")
def greek_producer() -> Producer:
    """Build the real Greek pipeline from the provisioned pinned models."""
    from mouseion_nlp import producer as producer_module

    producer_module._stanza_pipeline.cache_clear()
    environment = {"STANZA_RESOURCES_DIR": os.environ[STANZA_RESOURCES_ENV]}
    try:
        with patch.dict(os.environ, environment, clear=False):
            producer = Producer()
            producer.warmup("el")
            yield producer
    finally:
        producer_module._stanza_pipeline.cache_clear()


@requires_provisioned_models
def test_greek_golden_models_are_the_pinned_ones(greek_producer: Producer) -> None:
    config = model_config_for_language("el")
    assert stanza.__version__ == CORPUS["model"]["stanza_version"]
    assert greek_producer.model_version("el") == CORPUS["model"]["model_version"]
    assert config.processors == CORPUS["model"]["processors"]
    assert config.package == CORPUS["model"]["package"]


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
        # A repaired token records a ticket's reviewed outcome; its raw spelling
        # is documentation, not an assertion. The ticket's acceptance is the
        # canonical lemma and UPOS.
        raw_lemma_matches = expected.get("repaired") or (
            observed.raw_lemma == expected["raw_lemma"]
        )
        replay.check(
            _key("token", entry["id"], start, "tokens"),
            f"token {expected['surface']}: {observed_span!r} {observed.surface!r} "
            f"{observed.raw_lemma!r} != {expected['span']!r} {expected['surface']!r} "
            f"{expected['raw_lemma']!r}",
            observed.surface == expected["surface"]
            and observed_span == expected["span"]
            and raw_lemma_matches,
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
        if "baseline_raw_lemma" in expected:
            replay.check(
                _key("token", entry["id"], start, "baseline"),
                f"token {expected['surface']}: baseline {observed.raw_lemma!r}/"
                f"{observed.canonical_lemma!r} != {expected['baseline_raw_lemma']!r}/"
                f"{expected['baseline_canonical_lemma']!r}",
                observed.raw_lemma == expected["baseline_raw_lemma"]
                and observed.canonical_lemma == expected["baseline_canonical_lemma"],
            )
    for start, queue in observed_queues.items():
        for _token in queue:
            replay.check(
                _key("token", entry["id"], start, "tokens"),
                f"unexpected token at {start}",
                False,
            )
    return observed_first


def _check_parse(entry: dict, sentences: list, replay: _Replay) -> None:
    """Verify dependency, head and morphology against the pinned parse.

    GDEX reads these fields (a root, its dependents and the finite-verb
    morphology), so a reviewed merge must keep the model's per-sentence parse
    with document-local head offsets. An inserted repair token has no model
    token at its start; its token invariant owns that difference.
    """
    cursor = 0
    for sentence in entry["sentences"]:
        start = entry["text"].index(sentence["text"], cursor)
        cursor = start + len(sentence["text"])
        end = cursor
        group = [
            observed
            for observed in sentences
            if observed.location.start_offset >= start and observed.location.end_offset <= end
        ]
        replay.check(
            _key("token", entry["id"], sentence["tokens"][0]["span"][0], "parse"),
            "sentence has no pinned-model sentence to verify",
            bool(group),
        )
        flat: list[tuple[object, int]] = []
        for observed in group:
            base = len(flat)
            flat.extend((token, base) for token in observed.tokens)
        index_by_start: dict[int, int] = {}
        for index, token in enumerate(sentence["tokens"]):
            index_by_start.setdefault(token["span"][0], index)
        for token in sentence["tokens"]:
            match = next(
                (item for item in flat if item[0].location.start_offset == token["span"][0]),
                None,
            )
            if match is None:
                continue
            observed, base = match
            expected_head = None
            head_index = base + observed.head
            if 0 <= head_index < len(flat):
                expected_head = index_by_start.get(flat[head_index][0].location.start_offset)
            replay.check(
                _key("token", entry["id"], token["span"][0], "parse"),
                f"token {token['surface']}: dependency/head/morphology "
                f"{observed.dependency}/{expected_head}/{observed.morphology} != "
                f"{token['dependency']}/{token['head']}/{token['morphology']}",
                observed.dependency == token["dependency"]
                and expected_head == token["head"]
                and observed.morphology == token["morphology"],
            )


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
            # A written ordinal that is never vocabulary records the reviewed
            # lemma as a measurement label; no ticket repairs its canonical
            # rewrite, so the gate does not make it a condition of the retag.
            if target["pos"] != "NUM" or target["vocabulary"]:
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
            # The baseline is the pinned model's output, kept separate from the
            # reviewed label so an accuracy measurement (#3942) reads the truth.
            replay.check(
                _key("target", entry["id"], start, "baseline"),
                f"{target['form']}: baseline {observed.canonical_lemma!r}/{observed.pos!r} != "
                f"{target['baseline_lemma']!r}/{target['baseline_pos']!r}",
                observed.canonical_lemma == target["baseline_lemma"]
                and observed.pos == target["baseline_pos"],
            )


def _replay_entry(entry: dict, artifact, replay: _Replay) -> None:
    sentences = list(artifact.sentences)
    _check_boundaries(entry, sentences, replay)
    observed_first = _check_tokens(entry, sentences, replay)
    _check_parse(entry, sentences, replay)
    _check_multiwords(entry, sentences, replay)
    _check_targets(entry, observed_first, replay)


@requires_provisioned_models
def test_greek_golden_corpus_matches_the_pinned_models(greek_producer: Producer) -> None:
    allowlisted = {
        _exception_key(item, item.get("span")): item
        for item in _allowlist()
        if item["check"] == "python"
    }
    replay = _Replay(allowlisted)
    for entry in CORPUS["strings"]:
        artifact = greek_producer.analyze(entry["text"], "el")
        assert artifact.normalization_profile.name == "modern-greek", entry["id"]
        _replay_entry(entry, artifact, replay)
    messages = replay.finish()
    assert not messages, "\n".join(messages)

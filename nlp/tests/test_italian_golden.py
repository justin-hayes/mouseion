"""Opt-in pinned-model golden check for Italian, the release gate for `it`.

This is not part of default CI. It replays the committed 90-string Italian
regression corpus (``testdata/italian_golden_corpus.json``) through the real,
pinned Stanza 1.15.1 combined pipeline and asserts the reviewed sentence
boundaries, tokens, canonical lemmas and parts of speech, including every
target's document-absolute span. The corpus holds the #3872 probe's reviewed
observations with its corpus fixes applied; targets that depend on the #3873
identity policy are marked ``pending_policy``.

The corpus also carries an allowlist of today's failing targets, each with its
defect class, and of the entries whose sentence boundaries are not yet repaired.
Each repair ticket deletes its own entries. The check fails when an allowlisted
target starts passing, so the allowlist can only shrink.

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
import stanza

from mouseion_nlp import Producer
from mouseion_nlp.model_config import model_config_for_language

STANZA_RESOURCES_ENV = "MOUSEION_TEST_STANZA_RESOURCES_DIR"
CORPUS = json.loads(
    (Path(__file__).parent / "testdata" / "italian_golden_corpus.json").read_text(encoding="utf-8")
)
EXPECTED_STRINGS = 90
EXPECTED_CATEGORIES = 13
EXPECTED_SENTENCES = 111
EXPECTED_TOKENS = 1323
EXPECTED_TARGETS = 386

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


def _target_key(entry_id: str, target: dict) -> str:
    return f"{entry_id}\u0000{target['form']}\u0000{target['span'][0]}"


def _allowlisted(check: str) -> dict[str, dict]:
    return {
        _target_key(item["id"], item): item
        for item in CORPUS["allowlist"]["targets"]
        if check in item["checks"]
    }


def _boundary_allowlist() -> dict[str, dict]:
    return {item["id"]: item for item in CORPUS["allowlist"]["boundaries"]}


def _check_sentence_shape(
    entry: dict, sentence: dict, cursor: int, target_keys: set[str]
) -> tuple[int, int, int]:
    """Check one reviewed sentence and return (end, tokens, targets)."""
    start = entry["text"].index(sentence["text"], cursor)
    end = start + len(sentence["text"])
    assert sentence["tokens"], (entry["id"], sentence["text"])
    for token in sentence["tokens"]:
        token_start, token_end = token["span"]
        assert start <= token_start <= token_end <= end, (entry["id"], token)
    for multiword in sentence["multiword_tokens"]:
        first, last = multiword["first_word_ordinal"], multiword["last_word_ordinal"]
        assert 0 <= first <= last < len(sentence["tokens"]), (entry["id"], multiword)
        mwt_start, mwt_end = multiword["span"]
        assert start <= mwt_start < mwt_end <= end, (entry["id"], multiword)
    for target in sentence["targets"]:
        key = _target_key(entry["id"], target)
        assert key not in target_keys, (entry["id"], target["form"])
        target_keys.add(key)
        target_start, target_end = target["span"]
        assert start <= target_start < target_end <= end, (entry["id"], target)
        observed = _clean_lexical_surface(entry["text"][target_start:target_end])
        expected = _clean_lexical_surface(target["form"])
        assert observed.casefold() == expected.casefold(), (entry["id"], target)
        covered = any(token["span"][0] == target_start for token in sentence["tokens"])
        covered = covered or any(
            multiword["span"][0] == target_start and multiword["span"][1] >= target_end
            for multiword in sentence["multiword_tokens"]
        )
        assert covered, (entry["id"], target)
    return end, len(sentence["tokens"]), len(sentence["targets"])


def test_italian_golden_corpus_is_self_consistent() -> None:
    """The committed corpus stays complete and its spans slice to their forms.

    This runs in default CI, without models: it guards the corpus itself rather
    than the pinned-model analysis, which the opt-in tests below assert.
    """
    assert len(CORPUS["strings"]) == EXPECTED_STRINGS
    categories = {entry["category"] for entry in CORPUS["strings"]}
    assert len(categories) == EXPECTED_CATEGORIES, categories

    sentences = tokens = targets = 0
    target_keys: set[str] = set()
    entries: dict[str, dict] = {}
    for entry in CORPUS["strings"]:
        assert entry["id"] not in entries, entry["id"]
        entries[entry["id"]] = entry
        cursor = 0
        assert entry["sentences"], entry["id"]
        for sentence in entry["sentences"]:
            cursor, sentence_tokens, sentence_targets = _check_sentence_shape(
                entry, sentence, cursor, target_keys
            )
            sentences += 1
            tokens += sentence_tokens
            targets += sentence_targets

    assert sentences == EXPECTED_SENTENCES
    assert tokens == EXPECTED_TOKENS
    assert targets == EXPECTED_TARGETS

    allow_targets = CORPUS["allowlist"]["targets"]
    assert len({_target_key(item["id"], item) for item in allow_targets}) == len(allow_targets)
    for item in allow_targets:
        assert item["checks"], item
        assert set(item["checks"]) <= {"python", "go"}, item
        assert item["defect"], item
        assert _target_key(item["id"], item) in target_keys, item
        assert "reason" not in item or item["defect"] == "accepted-model-limit", item

    allowed_boundaries = CORPUS["allowlist"]["boundaries"]
    assert len({item["id"] for item in allowed_boundaries}) == len(allowed_boundaries)
    for item in allowed_boundaries:
        assert item["id"] in entries, item
        assert item["defect"] == "sentence-boundary", item


@pytest.fixture(scope="module")
def italian_producer() -> Producer:
    """Build the real Italian pipeline from the provisioned pinned models."""
    from mouseion_nlp import producer as producer_module

    producer_module._stanza_pipeline.cache_clear()
    environment = {"STANZA_RESOURCES_DIR": os.environ[STANZA_RESOURCES_ENV]}
    try:
        with patch.dict(os.environ, environment, clear=False):
            producer = Producer()
            producer.warmup("it")
            yield producer
    finally:
        producer_module._stanza_pipeline.cache_clear()


@requires_provisioned_models
def test_italian_golden_models_are_the_pinned_ones(italian_producer: Producer) -> None:
    config = model_config_for_language("it")
    assert stanza.__version__ == CORPUS["model"]["stanza_version"]
    assert italian_producer.model_version("it") == CORPUS["model"]["model_version"]
    assert config.processors == CORPUS["model"]["processors"]
    assert config.package == CORPUS["model"]["package"]


def _compare_tokens(entry: dict, sentences: list) -> list[str]:
    failures = []
    for expected, sentence in zip(entry["sentences"], sentences, strict=True):
        observed_tokens = [
            {
                "surface": token.surface,
                "raw_lemma": token.raw_lemma,
                "canonical_lemma": token.canonical_lemma,
                "pos": token.pos,
                "span": [token.location.start_offset, token.location.end_offset],
            }
            for token in sentence.tokens
        ]
        if observed_tokens != expected["tokens"]:
            failures.append(f"{entry['id']}/{expected['text']}: tokens differ")
    return failures


def _compare_targets(
    entry: dict, by_start: dict, python_allowlist: dict[str, dict]
) -> tuple[list[str], list[str], set[str]]:
    failures: list[str] = []
    passing: list[str] = []
    seen: set[str] = set()
    for sentence in entry["sentences"]:
        for target in sentence["targets"]:
            key = _target_key(entry["id"], target)
            token = by_start.get(target["span"][0])
            passed = (
                token is not None
                and token.canonical_lemma == target["lemma"]
                and token.pos == target["pos"]
            )
            if passed:
                if key in python_allowlist:
                    passing.append(key)
                    seen.add(key)
            elif key in python_allowlist:
                seen.add(key)
            else:
                observed = None if token is None else (token.canonical_lemma, token.pos)
                failures.append(
                    f"{entry['id']}/{target['form']}: expected "
                    f"{(target['lemma'], target['pos'])}, observed {observed}"
                )
    return failures, passing, seen


def _replay_entry(
    entry: dict, artifact, python_allowlist: dict[str, dict], boundary_allowlist: dict[str, dict]
) -> tuple[list[str], list[str], set[str], bool]:
    """Compare one entry; return (failures, passing allowlist, seen targets, boundary seen)."""
    sentences = list(artifact.sentences)
    observed_texts = [sentence.text for sentence in sentences]
    expected_texts = [expected["text"] for expected in entry["sentences"]]
    failures: list[str] = []
    boundary_seen = False
    if observed_texts != expected_texts:
        if entry["id"] in boundary_allowlist:
            boundary_seen = True
        else:
            failures.append(f"{entry['id']}: boundaries {observed_texts!r} != {expected_texts!r}")
        # Tokens cannot be compared across different boundaries; targets below
        # still are, on their own document-absolute spans.
    else:
        failures.extend(_compare_tokens(entry, sentences))

    by_start: dict = {}
    for sentence in sentences:
        for token in sentence.tokens:
            by_start.setdefault(token.location.start_offset, token)
    target_failures, passing, seen = _compare_targets(entry, by_start, python_allowlist)
    failures.extend(target_failures)
    return failures, passing, seen, boundary_seen


@requires_provisioned_models
def test_italian_golden_corpus_matches_the_pinned_models(italian_producer: Producer) -> None:
    python_allowlist = _allowlisted("python")
    boundary_allowlist = _boundary_allowlist()
    failures: list[str] = []
    passing_allowlist: list[str] = []
    seen_allowlist: set[str] = set()
    seen_boundaries: set[str] = set()

    for entry in CORPUS["strings"]:
        artifact = italian_producer.analyze(entry["text"], "it")
        assert artifact.normalization_profile.name == "unicode-casefold", entry["id"]
        entry_failures, entry_passing, entry_seen, boundary_seen = _replay_entry(
            entry, artifact, python_allowlist, boundary_allowlist
        )
        failures.extend(entry_failures)
        passing_allowlist.extend(entry_passing)
        seen_allowlist.update(entry_seen)
        if boundary_seen:
            seen_boundaries.add(entry["id"])

    for key in python_allowlist.keys() - seen_allowlist:
        failures.append(f"allowlisted target {key!r} is not in the corpus")
    for key in passing_allowlist:
        failures.append(f"allowlisted target {key!r} now passes: delete its allowlist entry")
    for entry_id in boundary_allowlist.keys() - seen_boundaries:
        failures.append(f"allowlisted boundary {entry_id!r} now passes: delete its allowlist entry")

    assert not failures, "\n".join(failures)

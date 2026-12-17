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
Multiword-token and Named-entity spans the vocabulary decision consumes. The
replay compares the live boundaries, tokens, lemmas, UPOS, dependency/head,
Multiword tokens and Named entities against the committed copy, so an analyzer
change cannot leave a stale exception green, and runs the production Idiom
headword normalisation over the same tokens. The deterministic Go companion
(``internal/sentencequality/french_golden_test.go``) checks eligibility,
canonical parity and anchoring over the same file.

The optional allowlist has one record per currently failing invariant:

    {"scope": "target", "id": "el-01", "span": [0, 7], "member": 0,
     "check": "go", "invariant": "eligibility",
     "defect": "tokenization-hyphenated-imperative", "ticket": "#3907"}

``scope`` is one of boundary, token, target, multiword or entity; ``check`` is
python or go; ``invariant`` names the exact assertion (boundaries, tokens,
lemma, upos, raw_lemma, dependency, idiom, multiword, contraction, source_text,
entity, eligibility, parity or anchor). ``member`` is the object's 0-based index
among objects of the same scope and span, so the two words of *auquel* at ``[16, 22]`` are addressed
separately. A repairable record names its defect class and the ticket that
repairs it, so a ticket deletes only its own records. An
``accepted-model-limit`` record carries a ``reason`` instead of a ticket; the
French close-out (#3915) left only those. A record whose invariant starts
passing fails the check, which keeps the allowlist shrinking. The whole
``allowlist`` key may be absent once it is empty.

To iterate on one ticket's entries without replaying all 90:

```sh
MOUSEION_FRENCH_GOLDEN_ONLY=op-01,ng-04,#3908 \\
  PYTHONPATH=nlp/src:gen/python .venv/bin/pytest -q nlp/tests/test_french_golden.py -k learner
```

A ``#ticket`` selects the entries that own one of its allowlist records. To
refresh one entry's observed analysis after an intended analyzer change, set
``MOUSEION_FRENCH_GOLDEN_REFRESH`` to the same list and run with ``-k refresh``
instead of ``-k learner``; the refresh rewrites only that entry's
sentences/tokens/Multiword/Named-entity records, keeps every reviewed target
verbatim, and never touches the allowlist. Run the gate without the variable
afterwards and delete the ticket's now-passing records. The unfiltered
``make french-golden`` remains the final check.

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
import pytest
from golden_invariants import (
    CapturedProducer,
    contraction_component_checks,
    raw_lemma_checks,
    source_text_checks,
)

from mouseion_nlp.french_tables import FRENCH_CONTRACTIONS

STANZA_RESOURCES_ENV = "MOUSEION_TEST_STANZA_RESOURCES_DIR"
# Select a ticket's entries without the whole 90-entry replay:
#   MOUSEION_FRENCH_GOLDEN_ONLY=op-01,op-03,#3908 pytest -q \
#     nlp/tests/test_french_golden.py -k learner
# A `#ticket` token selects the entries that own one of the ticket's records.
SELECT_ENV = "MOUSEION_FRENCH_GOLDEN_ONLY"
# Rewrite the selected entries' observed analysis in place, preserving every
# reviewed target and leaving the allowlist untouched. Then run the gate
# without this variable and delete the ticket's now-passing records.
REFRESH_ENV = "MOUSEION_FRENCH_GOLDEN_REFRESH"
CORPUS_PATH = Path(__file__).parent / "testdata" / "french_golden_corpus.json"
CORPUS = json.loads(CORPUS_PATH.read_text(encoding="utf-8"))
ANCHORING_SECTION = [entry for entry in CORPUS["strings"] if "category" not in entry]
LEARNER_SECTION = [entry for entry in CORPUS["strings"] if "category" in entry]
EXPECTED_STRINGS = 47
EXPECTED_TOKENS = 345
EXPECTED_TARGETS = 116
EXPECTED_OFFSET_ANCHORED = 19
EXPECTED_LEARNER_STRINGS = 90
EXPECTED_LEARNER_CATEGORIES = 12
EXPECTED_LEARNER_SENTENCES = 105
EXPECTED_LEARNER_TOKENS = 1523
EXPECTED_LEARNER_TARGETS = 552

# Every allowlist record must name one of these check/invariant pairs, so an
# exception can never waive a whole object or the wrong assertion.
INVARIANTS = {
    ("python", "boundary"): {"boundaries", "source_text"},
    ("python", "token"): {"tokens", "lemma", "upos", "dependency", "raw_lemma", "source_text"},
    ("python", "target"): {"lemma", "upos", "idiom"},
    ("python", "multiword"): {"multiword", "contraction", "source_text"},
    ("python", "entity"): {"entity"},
    ("go", "target"): {"eligibility", "parity", "anchor", "entity"},
    ("go", "multiword"): {"multiword"},
    ("go", "entity"): {"entity"},
}
SCOPES = {"boundary", "token", "target", "multiword", "entity"}
CHECKS = {"python", "go"}
NAMED_ENTITY_TYPES = {"person", "place", "organisation", "other"}
# idiom.DefaultGapBound: the reviewed ordered matcher allows two other tokens
# between consecutive headword words.
IDIOM_GAP_BOUND = 2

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


def _selection(raw: str | None, records: list[dict] | None = None) -> set[str] | None:
    """Return the selected entry IDs from an entry-ID/ticket list.

    ``raw`` is a comma-separated list of entry IDs and ``#ticket`` owners; a
    ticket selects every entry that owns one of its allowlist records. None
    means the whole corpus. An unknown ticket fails instead of selecting
    nothing, so a typo cannot silently skip a ticket's cases.
    """
    if not raw:
        return None
    if records is None:
        records = _allowlist()
    requested = {part.strip() for part in raw.split(",") if part.strip()}
    ids = {part for part in requested if not part.startswith("#")}
    tickets = {part for part in requested if part.startswith("#")}
    owned = {item["id"] for item in records if item.get("ticket") in tickets}
    missing = tickets - {item.get("ticket") for item in records}
    if missing:
        raise ValueError(f"no allowlist records own {', '.join(sorted(missing))}")
    ids |= owned
    return ids


SELECTED_ENTRY_IDS = _selection(os.environ.get(SELECT_ENV) or os.environ.get(REFRESH_ENV))
REFRESH_ENTRY_IDS = _selection(os.environ.get(REFRESH_ENV))
LEARNER_CASES = [
    entry
    for entry in LEARNER_SECTION
    if SELECTED_ENTRY_IDS is None or entry["id"] in SELECTED_ENTRY_IDS
]


def _exception_key(item: dict) -> tuple:
    """Return the exact address of one allowlist record.

    The full span and ``member`` (the object's 0-based index among objects of
    the same scope and span) identify one object, so two words that share a
    span cannot mask each other's failure.
    """
    span = item.get("span")
    return (
        item["scope"],
        item["id"],
        None if span is None else tuple(span),
        item.get("member", 0),
        item["check"],
        item["invariant"],
    )


def _derived_span(tokens: list[dict], first: int, last: int) -> list[int]:
    return [tokens[first]["span"][0], tokens[last]["span"][1]]


def _members(spans: list[tuple[int, int]]) -> list[int]:
    """Return each span's 0-based index among the spans that repeat it."""
    seen: dict[tuple[int, int], int] = {}
    members = []
    for span in spans:
        members.append(seen.get(span, 0))
        seen[span] = seen.get(span, 0) + 1
    return members


def _sentence_objects(sentence: dict) -> list[tuple[str, tuple[int, int], int, dict]]:
    """Return every allowlist-addressable object in one sentence."""
    objects: list[tuple[str, tuple[int, int], int, dict]] = []
    tokens = sentence["tokens"]
    token_spans = [tuple(token["span"]) for token in tokens]
    for token, member in zip(tokens, _members(token_spans), strict=True):
        objects.append(("token", tuple(token["span"]), member, token))
    multiwords = sentence.get("multiword_tokens", [])
    for multiword, member in zip(
        multiwords, _members([tuple(multiword["span"]) for multiword in multiwords]), strict=True
    ):
        objects.append(("multiword", tuple(multiword["span"]), member, multiword))
    entities = sentence.get("named_entities", [])
    entity_spans = [
        tuple(_derived_span(tokens, entity["first_word_ordinal"], entity["last_word_ordinal"]))
        for entity in entities
    ]
    for entity, span, member in zip(entities, entity_spans, _members(entity_spans), strict=True):
        objects.append(("entity", span, member, entity))
    targets = sentence["targets"]
    for target, member in zip(
        targets, _members([tuple(target["span"]) for target in targets]), strict=True
    ):
        objects.append(("target", tuple(target["span"]), member, target))
    return objects


def _entry_objects(entry: dict) -> dict[tuple[str, tuple[int, int], int], dict]:
    """Map every allowlist-addressable corpus object to its record."""
    objects: dict[tuple[str, tuple[int, int], int], dict] = {}
    for sentence in entry["sentences"]:
        for scope, span, member, item in _sentence_objects(sentence):
            objects[(scope, span, member)] = item
    return objects


def test_french_golden_corpus_is_self_consistent() -> None:
    """The committed corpus stays complete and its anchors slice to their forms.

    This runs in default CI, without models: it guards the corpus itself rather
    than the pinned-model analysis, which the opt-in tests below assert.
    """
    _check_anchoring_section()
    entries = _check_learner_section()
    _check_allowlist(entries)
    _check_corpus_idioms(entries)


def _golden_idiom_token(
    surface: str, lemma: str, pos: str, head: int, dependency: str = ""
) -> dict:
    return {
        "surface": surface,
        "canonical_lemma": lemma,
        "pos": pos,
        "head": head,
        "dependency": dependency,
    }


def test_french_golden_idiom_mirror_requires_the_reflexive_class() -> None:
    """The Python check mirrors the matcher's refused non-reflexive sentence."""
    reflexive = [
        _golden_idiom_token("il", "lui", "PRON", 2),
        _golden_idiom_token("se", "soi", "PRON", 2, "expl:pv"),
        _golden_idiom_token("rend", "rendre", "VERB", 2),
        _golden_idiom_token("compte", "compte", "NOUN", 2),
    ]
    assert _idiom_matches("se rendre compte", reflexive)
    # rendre compte must not match a headword with the required word class.
    assert not _idiom_matches("se rendre compte", reflexive[:1] + reflexive[2:])

    # Every person fills the class, and s'il's s' keeps its surface match.
    first_person = [
        _golden_idiom_token("je", "lui", "PRON", 3, "nsubj"),
        _golden_idiom_token("m'", "soi", "PRON", 3, "expl:pv"),
        _golden_idiom_token("en", "en", "PRON", 3, "expl:comp"),
        _golden_idiom_token("prends", "prendre", "VERB", 3),
        _golden_idiom_token("à", "à", "ADP", 3),
    ]
    assert _idiom_matches("s'en prendre à", first_person)
    please = [
        _golden_idiom_token("s'", "si", "SCONJ", 3, "expl:pv"),
        _golden_idiom_token("il", "lui", "PRON", 3, "nsubj"),
        _golden_idiom_token("te", "lui", "PRON", 3, "iobj"),
        _golden_idiom_token("plaît", "plaire", "VERB", 3),
    ]
    assert _idiom_matches("s'il te plaît", please)

    # A subject pronoun with the clitic surface is not a clitic.
    subject_only = [
        _golden_idiom_token("nous", "lui", "PRON", 2, "nsubj"),
        _golden_idiom_token("en", "en", "PRON", 2, "expl:comp"),
        _golden_idiom_token("sortirons", "sortir", "VERB", 2),
    ]
    assert not _idiom_matches("s'en sortir", subject_only)
    nous_nous = [
        _golden_idiom_token("nous", "lui", "PRON", 3, "nsubj"),
        _golden_idiom_token("nous", "soi", "PRON", 3, "obj"),
        _golden_idiom_token("en", "en", "PRON", 3, "expl:comp"),
        _golden_idiom_token("sortirons", "sortir", "VERB", 3),
    ]
    assert _idiom_matches("s'en sortir", nous_nous)

    # s'y connaître, the acceptance's third example.
    connaitre = [
        _golden_idiom_token("il", "lui", "PRON", 3, "nsubj"),
        _golden_idiom_token("s'", "soi", "PRON", 3, "expl:pv"),
        _golden_idiom_token("y", "y", "PRON", 3, "iobj"),
        _golden_idiom_token("connaît", "connaître", "VERB", 3),
    ]
    assert _idiom_matches("s'y connaître", connaitre)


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
            assert isinstance(item.get("member", 0), int), item
            assert item.get("member", 0) >= 0, item
        key = _exception_key(item)
        assert key not in seen, item
        seen.add(key)
        assert item["id"] in entries, item
        _check_allowlist_address(entries[item["id"]], item)
        if item["defect"] == "accepted-model-limit":
            assert item.get("reason"), item
            assert "ticket" not in item, item
        else:
            assert item.get("ticket"), item
            assert item["ticket"].startswith("#"), item
            assert item["ticket"][1:].isdigit(), item


def _check_allowlist_address(entry: dict, item: dict) -> None:
    """Check one record addresses exactly one object in the entry it names."""
    if item["scope"] == "boundary":
        return
    address = (item["scope"], tuple(item["span"]), item.get("member", 0))
    if address in _entry_objects(entry):
        return
    # An observed-only Multiword or Named-entity span is waived by a record the
    # corpus does not carry; only its bounds are checkable.
    assert item["scope"] in {"multiword", "entity"}, item
    start, end = item["span"]
    assert 0 <= start < end <= len(entry["text"]), item


def _derivation_module():
    """Load the dictionary derivation without importing its package."""
    import importlib.util
    import sys

    path = Path(__file__).parents[1] / "scripts" / "derive_dictionary_index.py"
    spec = importlib.util.spec_from_file_location("derive_dictionary_index", path)
    assert spec
    assert spec.loader
    module = sys.modules.get(spec.name)
    if module is not None:
        return module
    module = importlib.util.module_from_spec(spec)
    # Register before exec: dataclasses resolves string annotations through
    # sys.modules[cls.__module__] under ``from __future__ import annotations``.
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def _idiom_token_matches(word: str, token) -> bool:
    word = unicodedata.normalize("NFC", word).casefold()
    return word in {
        unicodedata.normalize("NFC", _token_field(token, "surface")).casefold(),
        unicodedata.normalize("NFC", _token_field(token, "canonical_lemma")).casefold(),
    }


_FRENCH_REFLEXIVE_SURFACES = frozenset({"me", "te", "se", "nous", "vous", "m'", "t'", "s'"})


def _idiom_is_reflexive_clitic(token) -> bool:
    """Mirror idiom.isFrenchReflexiveClitic: the clitic's surface, not lemma."""
    dependency = _token_field(token, "dependency")
    if dependency.split(":", 1)[0] in {"nsubj", "csubj"}:
        return False
    surface = unicodedata.normalize("NFC", _token_field(token, "surface")).casefold()
    return surface.replace("\u2019", "'") in _FRENCH_REFLEXIVE_SURFACES


def _idiom_reflexives_attached(tokens: list, matched: tuple[int, ...], reflexives) -> bool:
    """Mirror idiom.reflexivesAttached: every class word hangs off the verb."""
    if not reflexives:
        return True
    verb = next(
        (position for position in matched if _token_field(tokens[position], "pos") == "VERB"),
        None,
    )
    if verb is None:
        verb = next(
            (position for position in matched if _token_field(tokens[position], "pos") == "AUX"),
            None,
        )
    if verb is None:
        return False
    return all(
        _token_field(tokens[matched[word_index]], "head") == verb for word_index in reflexives
    )


def _idiom_ordered_match(  # noqa: PLR0913 - mirrors idiom.searchWords' state
    words: list[str],
    tokens: list[dict],
    reflexives=frozenset(),
    word_index: int = 0,
    start: int = 0,
    last: int = -1,
    matched: tuple[int, ...] = (),
) -> bool:
    """Mirror idiom.searchWords: ordered words with at most the gap bound."""
    if word_index == len(words):
        return _idiom_reflexives_attached(tokens, matched, reflexives)
    for position in range(start, len(tokens)):
        if last >= 0 and position - last - 1 > IDIOM_GAP_BOUND:
            break
        if word_index in reflexives:
            if not _idiom_is_reflexive_clitic(tokens[position]):
                continue
        elif not _idiom_token_matches(words[word_index], tokens[position]):
            continue
        if _idiom_ordered_match(
            words,
            tokens,
            reflexives,
            word_index + 1,
            position + 1,
            position,
            (*matched, position),
        ):
            return True
    return False


def _idiom_matches(headword: str, tokens: list[dict]) -> bool:
    """Run the production headword gate and ordered match over the tokens."""
    module = _derivation_module()
    words = module.idiom_headword_words(headword)
    if not module.idiom_within_word_bound("fr", words):
        return False
    matching = module.idiom_matching_words("fr", words)
    reflexives = frozenset(module.idiom_reflexive_positions("fr", matching))
    return _idiom_ordered_match(matching, tokens, reflexives)


def _check_corpus_idioms(entries: dict[str, dict]) -> None:
    """Ratchet the reviewed Idiom expectations against the recorded tokens.

    The ordered match runs the production headword normalisation over the
    frozen analysis, so a headword shape the dictionary cannot match fails
    here until #3911 repairs the derivation. It needs no models.
    """
    allowlisted = {
        _exception_key(item): item
        for item in _allowlist()
        if item["check"] == "python" and item["invariant"] == "idiom"
    }
    replay = _Replay(allowlisted)
    for entry in entries.values():
        for sentence in entry["sentences"]:
            targets = sentence["targets"]
            spans = [tuple(target["span"]) for target in targets]
            for target, member in zip(targets, _members(spans), strict=True):
                if not target.get("idiom"):
                    continue
                replay.check(
                    _key("target", entry["id"], target["span"], member, "idiom"),
                    f"{target['form']}: {target['idiom']!r} does not match the analysis",
                    _idiom_matches(target["idiom"], sentence["tokens"]),
                )
    messages = replay.finish()
    assert not messages, "\n".join(messages)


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
        if "idiom" in target:
            assert isinstance(target["idiom"], str), (entry["id"], target)
            assert target["idiom"], (entry["id"], target)
        if "token_member" in target:
            member = target["token_member"]
            assert isinstance(member, int), (entry["id"], target)
            candidates = [token for token in tokens if token["span"][0] == target_start]
            assert 0 <= member < len(candidates), (entry["id"], target)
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
def french_producer() -> CapturedProducer:
    """Build the real French pipeline and capture each Document before mapping."""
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
            producer.warmup("fr")
            yield producer
    finally:
        producer_module._stanza_pipeline.cache_clear()


@requires_provisioned_models
def test_french_golden_anchoring_section_matches_the_pinned_models(
    french_producer: CapturedProducer,
) -> None:
    anchored = 0
    offset_anchored = 0
    replay = _Replay({})
    for entry in ANCHORING_SECTION:
        artifact = french_producer.analyze(entry["text"], "fr")
        assert artifact.normalization_profile.name == "french", entry["id"]
        _check_source_and_component_invariants(entry, artifact, french_producer.document, replay)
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
    messages = replay.finish()
    assert not messages, "\n".join(messages)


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
            scope, entry_id, span, member, _check, invariant = key
            self.messages.append(
                f"{entry_id}: {scope} {span} member {member} {invariant}: {detail}"
            )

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


def _key(scope: str, entry_id: str, span: list[int] | None, member: int, invariant: str) -> tuple:
    return (scope, entry_id, None if span is None else tuple(span), member, "python", invariant)


def _check_boundaries(entry: dict, sentences: list, replay: _Replay) -> None:
    expected = [sentence["text"] for sentence in entry["sentences"]]
    observed = [sentence.text for sentence in sentences]
    replay.check(
        _key("boundary", entry["id"], None, 0, "boundaries"),
        f"boundaries {observed!r} != {expected!r}",
        observed == expected,
    )


def _check_tokens(entry: dict, sentences: list, replay: _Replay) -> list:
    """Check the flattened tokens and return the observed tokens.

    The key carries the full span and the word's ``member`` among words that
    share it, so one failing word cannot keep another's passing exception
    alive. Dependency and head are compared too: the Go companion and the
    later repairs read the live syntax, not the frozen copy.
    """
    observed_queues: dict[tuple[int, int, int], list] = {}
    observed_tokens: list = []
    for sentence in sentences:
        tokens = list(sentence.tokens)
        spans = [(token.location.start_offset, token.location.end_offset) for token in tokens]
        for token, member in zip(tokens, _members(spans), strict=True):
            key = (token.location.start_offset, token.location.end_offset, member)
            observed_queues.setdefault(key, []).append(token)
            observed_tokens.append(token)
    for sentence in entry["sentences"]:
        spans = [tuple(token["span"]) for token in sentence["tokens"]]
        for expected, member in zip(sentence["tokens"], _members(spans), strict=True):
            span = expected["span"]
            queue = observed_queues.get((span[0], span[1], member))
            observed = queue.pop(0) if queue else None
            address = _key("token", entry["id"], span, member, "tokens")
            if observed is None:
                replay.check(
                    address,
                    f"missing token {expected['surface']}",
                    False,
                )
                continue
            observed_span = [observed.location.start_offset, observed.location.end_offset]
            replay.check(
                address,
                f"token {expected['surface']}: {observed_span!r} {observed.surface!r} "
                f"{observed.raw_lemma!r} != {expected['span']!r} {expected['surface']!r} "
                f"{expected['raw_lemma']!r}",
                observed.surface == expected["surface"]
                and observed_span == expected["span"]
                and observed.raw_lemma == expected["raw_lemma"],
            )
            replay.check(
                _key("token", entry["id"], span, member, "lemma"),
                f"token {expected['surface']}: {observed.canonical_lemma!r} != "
                f"{expected['canonical_lemma']!r}",
                observed.canonical_lemma == expected["canonical_lemma"],
            )
            replay.check(
                _key("token", entry["id"], span, member, "upos"),
                f"token {expected['surface']}: {observed.pos!r} != {expected['pos']!r}",
                observed.pos == expected["pos"],
            )
            replay.check(
                _key("token", entry["id"], span, member, "dependency"),
                f"token {expected['surface']}: {observed.dependency!r}/{observed.head} != "
                f"{expected['dependency']!r}/{expected['head']}",
                observed.dependency == expected["dependency"] and observed.head == expected["head"],
            )
    for (start, end, member), queue in observed_queues.items():
        for _token in queue:
            replay.check(
                _key("token", entry["id"], [start, end], member, "tokens"),
                f"unexpected token at {start}:{end} member {member}",
                False,
            )
    return observed_tokens


def _observed_multiwords(sentences: list) -> set[tuple[int, int, str]]:
    return {
        (multiword.location.start_offset, multiword.location.end_offset, multiword.written_form)
        for sentence in sentences
        for multiword in sentence.multiword_tokens
    }


def _expected_multiwords(entry: dict) -> set[tuple[int, int, str]]:
    return {
        (multiword["span"][0], multiword["span"][1], multiword["written_form"])
        for sentence in entry["sentences"]
        for multiword in sentence.get("multiword_tokens", [])
    }


def _check_multiwords(entry: dict, sentences: list, replay: _Replay) -> None:
    expected = _expected_multiwords(entry)
    observed = _observed_multiwords(sentences)
    for sentence in entry["sentences"]:
        multiwords = sentence.get("multiword_tokens", [])
        spans = [tuple(multiword["span"]) for multiword in multiwords]
        for multiword, member in zip(multiwords, _members(spans), strict=True):
            item = (multiword["span"][0], multiword["span"][1], multiword["written_form"])
            replay.check(
                _key("multiword", entry["id"], multiword["span"], member, "multiword"),
                f"multiword {item!r}: expected {item in expected}, observed {item in observed}",
                item in expected and item in observed,
            )
    for sentence in sentences:
        multiwords = list(sentence.multiword_tokens)
        spans = [
            (multiword.location.start_offset, multiword.location.end_offset)
            for multiword in multiwords
        ]
        for multiword, member in zip(multiwords, _members(spans), strict=True):
            item = (
                multiword.location.start_offset,
                multiword.location.end_offset,
                multiword.written_form,
            )
            if item in expected:
                continue
            replay.check(
                _key("multiword", entry["id"], [item[0], item[1]], member, "multiword"),
                f"unexpected multiword {item!r}",
                False,
            )


def _observed_entities(sentences: list) -> set[tuple[int, int, str]]:
    entities = set()
    for sentence in sentences:
        tokens = list(sentence.tokens)
        for entity in sentence.named_entities:
            entities.add(
                (
                    tokens[entity.first_word_ordinal].location.start_offset,
                    tokens[entity.last_word_ordinal].location.end_offset,
                    entity.type,
                )
            )
    return entities


def _expected_entities(entry: dict) -> set[tuple[int, int, str]]:
    entities = set()
    for sentence in entry["sentences"]:
        tokens = sentence["tokens"]
        for entity in sentence.get("named_entities", []):
            span = _derived_span(tokens, entity["first_word_ordinal"], entity["last_word_ordinal"])
            entities.add((span[0], span[1], entity["type"]))
    return entities


def _check_entities(entry: dict, sentences: list, replay: _Replay) -> None:
    expected = _expected_entities(entry)
    observed = _observed_entities(sentences)
    for sentence in entry["sentences"]:
        tokens = sentence["tokens"]
        entities = sentence.get("named_entities", [])
        spans = [
            tuple(_derived_span(tokens, entity["first_word_ordinal"], entity["last_word_ordinal"]))
            for entity in entities
        ]
        for entity, span, member in zip(entities, spans, _members(spans), strict=True):
            item = (span[0], span[1], entity["type"])
            replay.check(
                _key("entity", entry["id"], list(span), member, "entity"),
                f"entity {item!r}: expected {item in expected}, observed {item in observed}",
                item in expected and item in observed,
            )
    for sentence in sentences:
        tokens = list(sentence.tokens)
        entities = list(sentence.named_entities)
        spans = [
            (
                tokens[entity.first_word_ordinal].location.start_offset,
                tokens[entity.last_word_ordinal].location.end_offset,
            )
            for entity in entities
        ]
        for entity, span, member in zip(entities, spans, _members(spans), strict=True):
            item = (span[0], span[1], entity.type)
            if item in expected:
                continue
            replay.check(
                _key("entity", entry["id"], [span[0], span[1]], member, "entity"),
                f"unexpected entity {item!r}",
                False,
            )


def _target_token(target: dict, observed_tokens: list):
    """Return the persisted token a target names.

    ``token_member`` names the word among the tokens that share the target's
    start (``auquel`` is *à* + *lequel*), so the replay never picks the member
    that happens to carry the expected lemma. An inversion-hyphen token
    (``dit-il``) carries the preceding hyphen in its span, so a target inside
    the token falls back to it.
    """
    candidates = [
        token for token in observed_tokens if token.location.start_offset == target["span"][0]
    ]
    if candidates:
        member = target.get("token_member", 0)
        if 0 <= member < len(candidates):
            return candidates[member]
        return candidates[0]
    for token in observed_tokens:
        if token.location.start_offset <= target["span"][0] < token.location.end_offset:
            return token
    return None


def _check_targets(entry: dict, observed_tokens: list, replay: _Replay) -> None:
    for sentence in entry["sentences"]:
        targets = sentence["targets"]
        spans = [tuple(target["span"]) for target in targets]
        for target, member in zip(targets, _members(spans), strict=True):
            observed = _target_token(target, observed_tokens)
            if observed is None:
                replay.check(
                    _key("target", entry["id"], target["span"], member, "lemma"),
                    f"{target['form']}: missing token",
                    False,
                )
                replay.check(
                    _key("target", entry["id"], target["span"], member, "upos"),
                    f"{target['form']}: missing token",
                    False,
                )
                continue
            replay.check(
                _key("target", entry["id"], target["span"], member, "lemma"),
                f"{target['form']}: lemma {observed.canonical_lemma!r} != {target['lemma']!r}",
                observed.canonical_lemma == target["lemma"],
            )
            replay.check(
                _key("target", entry["id"], target["span"], member, "upos"),
                f"{target['form']}: upos {observed.pos!r} != {target['pos']!r}",
                observed.pos == target["pos"],
            )


def _token_field(token, name: str):
    return token[name] if isinstance(token, dict) else getattr(token, name)


def _check_idioms(entry: dict, observed_tokens: list, replay: _Replay) -> None:
    """Ratchet the reviewed Idiom expectations against the live analysis."""
    cursor = 0
    for sentence in entry["sentences"]:
        start = entry["text"].index(sentence["text"], cursor)
        end = start + len(sentence["text"])
        cursor = end
        sentence_tokens = [
            token
            for token in observed_tokens
            if start <= token.location.start_offset and token.location.end_offset <= end
        ]
        targets = sentence["targets"]
        spans = [tuple(target["span"]) for target in targets]
        for target, member in zip(targets, _members(spans), strict=True):
            if not target.get("idiom"):
                continue
            replay.check(
                _key("target", entry["id"], target["span"], member, "idiom"),
                f"{target['form']}: {target['idiom']!r} does not match the analysis",
                _idiom_matches(target["idiom"], sentence_tokens),
            )


def _check_source_and_component_invariants(
    entry: dict, artifact, document, replay: _Replay
) -> None:
    sentences = list(artifact.sentences)
    for check in raw_lemma_checks(document, sentences, "fr"):
        replay.check(
            _key(
                "token",
                entry["id"],
                [check.start, check.end],
                check.member,
                "raw_lemma",
            ),
            f"token {check.start}:{check.end} member {check.member}: {check.detail}",
            check.passed,
        )
    for check in contraction_component_checks(sentences, FRENCH_CONTRACTIONS):
        replay.check(
            _key(
                "multiword",
                entry["id"],
                [check.start, check.end],
                check.member,
                "contraction",
            ),
            f"multiword {check.start}:{check.end} member {check.member}: {check.detail}",
            check.passed,
        )
    for check in source_text_checks(entry["text"], sentences):
        if check.scope == "boundary":
            key = _key("boundary", entry["id"], None, 0, "source_text")
        elif check.scope == "multiword":
            key = _key(
                "multiword",
                entry["id"],
                [check.start, check.end],
                check.member,
                "source_text",
            )
        else:
            key = _key(
                "token",
                entry["id"],
                [check.start, check.end],
                check.member,
                "source_text",
            )
        replay.check(key, check.detail, check.passed)


def _replay_entry(entry: dict, artifact, document, replay: _Replay) -> None:
    sentences = list(artifact.sentences)
    _check_boundaries(entry, sentences, replay)
    observed_tokens = _check_tokens(entry, sentences, replay)
    _check_multiwords(entry, sentences, replay)
    _check_entities(entry, sentences, replay)
    _check_targets(entry, observed_tokens, replay)
    _check_idioms(entry, observed_tokens, replay)
    _check_source_and_component_invariants(entry, artifact, document, replay)


def _python_allowlist(entry_ids: set[str] | None = None) -> dict[tuple, dict]:
    return {
        _exception_key(item): item
        for item in _allowlist()
        if item["check"] == "python" and (entry_ids is None or item["id"] in entry_ids)
    }


@requires_provisioned_models
@pytest.mark.skipif(REFRESH_ENTRY_IDS is not None, reason="refresh mode writes the corpus")
@pytest.mark.parametrize("entry", LEARNER_CASES, ids=lambda entry: entry["id"])
def test_french_golden_learner_entry_matches_the_pinned_models(
    french_producer: CapturedProducer, entry: dict
) -> None:
    replay = _Replay(_python_allowlist({entry["id"]}))
    artifact = french_producer.analyze(entry["text"], "fr")
    assert artifact.normalization_profile.name == "french", entry["id"]
    _replay_entry(entry, artifact, french_producer.document, replay)
    messages = replay.finish()
    assert not messages, "\n".join(messages)


def _observed_sentence(sentence) -> dict:
    tokens = []
    for token in sentence.tokens:
        tokens.append(
            {
                "surface": token.surface,
                "raw_lemma": token.raw_lemma,
                "canonical_lemma": token.canonical_lemma,
                "pos": token.pos,
                "span": [token.location.start_offset, token.location.end_offset],
                "morphology": dict(token.morphology),
                "dependency": token.dependency,
                "head": token.head,
            }
        )
    return {
        "text": sentence.text,
        "tokens": tokens,
        "multiword_tokens": [
            {
                "written_form": multiword.written_form,
                "first_word_ordinal": multiword.first_word_ordinal,
                "last_word_ordinal": multiword.last_word_ordinal,
                "span": [multiword.location.start_offset, multiword.location.end_offset],
            }
            for multiword in sentence.multiword_tokens
        ],
        "named_entities": [
            {
                "type": entity.type,
                "first_word_ordinal": entity.first_word_ordinal,
                "last_word_ordinal": entity.last_word_ordinal,
            }
            for entity in sentence.named_entities
        ],
        "targets": [],
    }


def _refreshed_entry(entry: dict, artifact) -> dict:
    """Return the entry with its observed analysis, keeping every decision.

    Reviewed target records (lemma, UPOS, vocabulary, idiom, policy markers
    and spans) and the entry text are preserved verbatim; only the analyzer's
    boundaries, tokens, Multiword tokens and Named entities move. The
    allowlist is never touched.
    """
    sentences = [_observed_sentence(sentence) for sentence in artifact.sentences]
    cursor = 0
    starts = []
    for sentence in artifact.sentences:
        start = entry["text"].index(sentence.text, cursor)
        end = start + len(sentence.text)
        cursor = end
        starts.append((start, end, sentence.text))
    for old in entry["sentences"]:
        for target in old["targets"]:
            start, end = target["span"]
            homes = [
                index
                for index, (sentence_start, sentence_end, _text) in enumerate(starts)
                if sentence_start <= start and end <= sentence_end
            ]
            assert len(homes) == 1, (entry["id"], target["form"], homes)
            sentences[homes[0]]["targets"].append(target)
    refreshed = dict(entry)
    refreshed["sentences"] = sentences
    refreshed["sentence_count"] = len(sentences)
    return refreshed


def _write_corpus_entry(entry: dict) -> None:
    corpus = json.loads(CORPUS_PATH.read_text(encoding="utf-8"))
    for index, current in enumerate(corpus["strings"]):
        if current.get("id") == entry["id"]:
            corpus["strings"][index] = entry
            break
    else:
        raise AssertionError(f"{entry['id']} is not in the corpus")
    CORPUS_PATH.write_text(
        json.dumps(corpus, ensure_ascii=False, indent=1) + "\n", encoding="utf-8"
    )


@pytest.mark.skipif(
    REFRESH_ENTRY_IDS is None, reason="set MOUSEION_FRENCH_GOLDEN_REFRESH to rewrite"
)
@pytest.mark.parametrize(
    "entry",
    [entry for entry in LEARNER_SECTION if entry["id"] in (REFRESH_ENTRY_IDS or set())],
    ids=lambda entry: entry["id"],
)
def test_french_golden_refresh_entry(french_producer: CapturedProducer, entry: dict) -> None:
    artifact = french_producer.analyze(entry["text"], "fr")
    _write_corpus_entry(_refreshed_entry(entry, artifact))


def test_french_golden_entry_selection_reads_ids_and_tickets() -> None:
    records = [
        {"id": "op-01", "ticket": "#3904"},
        {"id": "op-03", "ticket": "#3904"},
        {"id": "rg-06", "defect": "accepted-model-limit", "reason": "model limit"},
    ]
    assert _selection(None, records) is None
    assert _selection("op-01, ct-04", records) == {"op-01", "ct-04"}
    assert _selection("#3904", records) == {"op-01", "op-03"}
    assert _selection("ct-04,#3904", records) == {"ct-04", "op-01", "op-03"}
    with pytest.raises(ValueError, match="#3999"):
        _selection("#3999", records)


def test_french_golden_refresh_preserves_reviewed_targets_and_allowlist() -> None:
    from types import SimpleNamespace

    entry = next(entry for entry in LEARNER_SECTION if entry["id"] == "op-05")
    sentence = entry["sentences"][0]
    tokens = [
        SimpleNamespace(
            surface=token["surface"],
            raw_lemma=token["raw_lemma"],
            canonical_lemma=token["canonical_lemma"],
            pos=token["pos"],
            location=SimpleNamespace(start_offset=token["span"][0], end_offset=token["span"][1]),
            morphology=token["morphology"],
            dependency=token["dependency"],
            head=token["head"],
        )
        for token in sentence["tokens"]
    ]
    artifact = SimpleNamespace(
        sentences=[
            SimpleNamespace(
                text=sentence["text"],
                tokens=tokens,
                multiword_tokens=[],
                named_entities=[],
            )
        ]
    )
    allowlist = json.dumps(CORPUS.get("allowlist"))
    refreshed = _refreshed_entry(entry, artifact)
    assert refreshed["sentence_count"] == 1
    assert refreshed["sentences"][0]["targets"] == sentence["targets"]
    assert "allowlist" not in refreshed
    assert json.dumps(CORPUS.get("allowlist")) == allowlist


def test_french_golden_allowlist_keys_distinguish_shared_spans() -> None:
    """Both ratchet directions address two words that share a span.

    ``auquel`` is *à* + *lequel*, both at ``[16, 22]``. An allowlist record for
    one member must not be kept alive by the other member's failure, and the
    record must name the exact member that passes.
    """
    entry = next(entry for entry in LEARNER_SECTION if entry["id"] == "ct-04")
    objects = _entry_objects(entry)
    assert objects[("token", (16, 22), 0)]["surface"] == "à"
    assert objects[("token", (16, 22), 1)]["surface"] == "lequel"
    allowlisted = {_key("token", "ct-04", [16, 22], 0, "lemma"): {"defect": "d"}}
    replay = _Replay(allowlisted)
    replay.check(_key("token", "ct-04", [16, 22], 0, "lemma"), "first passes", True)
    replay.check(_key("token", "ct-04", [16, 22], 1, "lemma"), "second fails", False)
    messages = replay.finish()
    assert len(messages) == 2, messages
    assert any("now passes" in message for message in messages), messages
    assert any("member 1" in message for message in messages), messages

    allowlisted = {_key("token", "ct-04", [16, 22], 1, "lemma"): {"defect": "d"}}
    replay = _Replay(allowlisted)
    replay.check(_key("token", "ct-04", [16, 22], 0, "lemma"), "first fails", False)
    replay.check(_key("token", "ct-04", [16, 22], 1, "lemma"), "second passes", True)
    messages = replay.finish()
    assert len(messages) == 2, messages
    assert any("now passes" in message for message in messages), messages
    assert any("member 0" in message for message in messages), messages

"""Opt-in pinned-model golden check for Modern Greek, the release gate for `el`.

This is not part of default CI. It replays the committed 90-string Greek
regression corpus (``testdata/greek_golden_corpus.json``) through the real,
pinned Stanza 1.15.1 Greek pipeline and the Greek-BERT dependency parser. The
corpus holds the #3926 probe's reviewed observations with its corpus fixes
applied. Modern Greek has no pinned Named-entity recogniser, so it carries no
entities.

The convention every Greek repair ticket follows:

- The replay compares live output with the reviewed expectation only: sentence
  boundaries, token segmentation (surface and span), Multiword tokens, every
  target's canonical lemma and UPOS, and the lemma and UPOS of tokens marked
  ``reviewed`` (a ticket's repaired outcome, or the analysis an idiom candidate
  is matched against). Every mismatch is an allowlist record owned by the
  ticket that repairs it, or an ``accepted-model-limit`` with a reason. A
  listed record that now passes fails the check.
- ``baseline_*`` fields document the pinned model's output when the corpus was
  made; they are never asserted against live output, so a repair that stops
  emitting the old output breaks nothing. The other fields of an unreviewed
  token (raw and canonical lemma, UPOS) are documentation too.
- The parse fields GDEX reads (dependency, head, morphology) are asserted only
  for a sentence whose pinned parse is a real single-sentence parse that no
  repair changes. A sentence a repair re-tokenises or merges names that ticket
  in ``parse_ticket``; its parse is not evidence until the ticket replaces it
  with the new pinned parse and deletes the marker.
- The deterministic default-CI Go companion
  (``internal/sentencequality/greek_golden_test.go``) reads only reviewed labels
  and generated inputs: eligibility and headword display over each target's
  reviewed lemma and UPOS, the boundary rule over the reviewed sentences, and
  canonical parity and idiom matching over ``greek_golden_go_inputs.json``,
  which ``nlp/scripts/derive_greek_golden_go_inputs.py`` generates from the
  producer's canonicalization and the dictionary derivation. The freshness test
  below fails when that file is stale, so a canonicalization or derivation
  change regenerates it and retires its own Go records.

No target is marked ``pending_policy``: every #3927 identity decision records
its reviewed expectation, and an invariant the pinned model still misses is an
``accepted-model-limit`` allowlist record with a reason. A written ordinal that
is never vocabulary records its reviewed lemma as a measurement label without
asserting it: no ticket in this spec repairs an ineligible numeral's canonical
rewrite.

The optional allowlist has one record per currently failing invariant:

    {"scope": "target", "id": "vi-01", "span": [57, 61],
     "check": "python", "invariant": "lemma",
     "defect": "lemma-invented", "ticket": "#3940"}

``scope`` is one of boundary, token, target, multiword, sentence or idiom;
``check`` is python or go; ``invariant`` names the exact assertion
(boundaries, tokens, lemma, upos, raw_lemma, multiword, contraction,
source_text, parse, boundary, eligibility, parity, display or match). Each
record is owned by the ticket that repairs it,
so later tickets delete only their own records. An ``accepted-model-limit``
record carries a ``reason`` instead of a ticket and is the only kind that
survives #3948. The whole ``allowlist`` key may be absent once it is empty.

To iterate on one ticket's entries without replaying all 90:

```sh
MOUSEION_EL_GOLDEN_ONLY=rg-02,#3950 \\
  PYTHONPATH=nlp/src:gen/python .venv/bin/pytest -q nlp/tests/test_greek_golden.py
```

The selector takes entry IDs and ``#ticket`` tokens; a ticket selects the
entries that own one of its allowlist records. ``MOUSEION_EL_GOLDEN_REFRESH``
selects the same way for a later ticket's refresh run; Greek has no corpus
rewrite yet, so the refresh mode only narrows the replay.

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
import runpy
import sys
import unicodedata
from pathlib import Path
from types import ModuleType
from unittest.mock import patch

import pytest
import pytest
from golden_invariants import (
    CapturedProducer,
    contraction_component_checks,
    raw_lemma_checks,
    source_text_checks,
)

from mouseion_nlp.greek_tables import GREEK_CONTRACTIONS

STANZA_RESOURCES_ENV = "MOUSEION_TEST_STANZA_RESOURCES_DIR"
# Select a ticket's entries without the whole 90-entry replay:
#   MOUSEION_EL_GOLDEN_ONLY=rg-02,wp-01,#3950 pytest -q \
#     nlp/tests/test_greek_golden.py
# A `#ticket` token selects the entries that own one of the ticket's records.
SELECT_ENV = "MOUSEION_EL_GOLDEN_ONLY"
# A refresh run selects the same entries; the corpus rewrite follows the French
# gate's refresh convention and is not implemented for Greek yet.
REFRESH_ENV = "MOUSEION_EL_GOLDEN_REFRESH"
TESTDATA = Path(__file__).parent / "testdata"
CORPUS = json.loads((TESTDATA / "greek_golden_corpus.json").read_text(encoding="utf-8"))
GO_INPUTS_PATH = TESTDATA / "greek_golden_go_inputs.json"
EXPECTED_STRINGS = 90
EXPECTED_CATEGORIES = 12
EXPECTED_SENTENCES = 115
EXPECTED_TOKENS = 1454
EXPECTED_MULTIWORD_TOKENS = 44
EXPECTED_TARGETS = 711

# Every allowlist record must name one of these check/invariant pairs, so an
# exception can never waive a whole object or the wrong assertion.
INVARIANTS = {
    ("python", "boundary"): {"boundaries", "source_text"},
    ("python", "token"): {"tokens", "lemma", "upos", "raw_lemma", "source_text"},
    ("python", "target"): {"lemma", "upos"},
    ("python", "multiword"): {"multiword", "contraction", "source_text"},
    ("python", "sentence"): {"parse"},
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


def _script_module(name: str) -> ModuleType:
    """Load an ``nlp/scripts`` module the same way its own tests do."""
    path = Path(__file__).parents[1] / "scripts" / f"{name}.py"
    spec = importlib.util.spec_from_file_location(name, path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def _clean_lexical_surface(surface: str) -> str:
    """Mirror ``textmatch.CleanLexicalSurface`` for span checks."""
    surface = surface.strip()
    if not surface:
        return ""
    runes = list(surface)
    start, end = 0, len(runes)

    def is_edge_decoration(character: str) -> bool:
        return character not in {"'", "’"} and unicodedata.category(character)[0] in {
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
    return ids | owned


SELECTED_ENTRY_IDS = _selection(os.environ.get(SELECT_ENV) or os.environ.get(REFRESH_ENV))
SELECTED_STRINGS = [
    entry
    for entry in CORPUS["strings"]
    if SELECTED_ENTRY_IDS is None or entry["id"] in SELECTED_ENTRY_IDS
]


def test_greek_golden_entry_selection_reads_ids_and_tickets() -> None:
    """The selector takes entry IDs and ticket owners, and rejects a typo."""
    records = [
        {"id": "rg-02", "ticket": "#3950"},
        {"id": "rg-06", "ticket": "#3954"},
        {"id": "wp-01", "defect": "accepted-model-limit", "reason": "model limit"},
    ]
    assert _selection(None, records) is None
    assert _selection("rg-02, wp-01", records) == {"rg-02", "wp-01"}
    assert _selection("#3950", records) == {"rg-02"}
    assert _selection("wp-01,#3954", records) == {"wp-01", "rg-06"}
    with pytest.raises(ValueError, match="#3999"):
        _selection("#3999", records)


def test_greek_golden_selection_restricts_only_the_replayed_entries() -> None:
    """A selected run replays the selected entries; the self-check stays whole."""
    selected = {entry["id"] for entry in SELECTED_STRINGS}
    assert selected
    if SELECTED_ENTRY_IDS is not None:
        assert selected <= SELECTED_ENTRY_IDS
    assert len(CORPUS["strings"]) == EXPECTED_STRINGS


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
    for idiom in entry.get("idioms", []):
        objects[("idiom", idiom["span"][0])] = idiom
    return objects


def _entry_sentence_spans(entry: dict) -> set[tuple[int, int]]:
    """Return each sentence's first-token start and last-token end."""
    return {
        (sentence["tokens"][0]["span"][0], sentence["tokens"][-1]["span"][1])
        for sentence in entry["sentences"]
        if sentence["tokens"]
    }


def _is_ticket(value: object) -> bool:
    return isinstance(value, str) and value.startswith("#") and value[1:].isdigit()


def _check_token_shape(entry: dict, token: dict, start: int, end: int) -> None:
    token_start, token_end = token["span"]
    assert start <= token_start < token_end <= end, (entry["id"], token)
    assert token["surface"], (entry["id"], token)
    if "reviewed" in token:
        assert token["reviewed"] is True, (entry["id"], token)
    assert not any(field.startswith("baseline_") for field in token), (entry["id"], token)


def _check_target_shape(entry: dict, sentence: dict, target: dict, bounds: tuple) -> None:
    start, end = bounds
    target_start, target_end = target["span"]
    assert start <= target_start < target_end <= end, (entry["id"], target)
    observed = _clean_lexical_surface(entry["text"][target_start:target_end])
    expected = _clean_lexical_surface(target["form"])
    assert observed.casefold() == expected.casefold(), (entry["id"], target)
    covered = any(token["span"][0] == target_start for token in sentence["tokens"])
    assert covered, (entry["id"], target)
    for field in ("lemma", "pos", "baseline_raw_lemma", "baseline_pos"):
        assert isinstance(target[field], str), (entry["id"], target, field)
        assert target[field], (entry["id"], target, field)
    assert isinstance(target["baseline_lemma"], str), (entry["id"], target)
    assert isinstance(target["vocabulary"], bool), (entry["id"], target)
    if "pending_policy" in target:
        assert target["pending_policy"] is True, (entry["id"], target)


def _check_sentence_shape(
    entry: dict, sentence: dict, cursor: int, target_keys: set[str]
) -> tuple[int, int, int, int]:
    """Check one reviewed sentence and return (end, tokens, targets, mwt)."""
    start = entry["text"].index(sentence["text"], cursor)
    end = start + len(sentence["text"])
    assert sentence["tokens"], (entry["id"], sentence["text"])
    if "parse_ticket" in sentence:
        assert _is_ticket(sentence["parse_ticket"]), (entry["id"], sentence["text"])
    tokens = sentence["tokens"]
    for token in tokens:
        _check_token_shape(entry, token, start, end)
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
        _check_target_shape(entry, sentence, target, (start, end))
    return (
        end,
        len(tokens),
        len(sentence["targets"]),
        len(sentence["multiword_tokens"]),
    )


def _target_key(entry_id: str, target: dict) -> str:
    return f"{entry_id}\u0000{target['form']}\u0000{target['span'][0]}"


def _check_idioms(entry: dict) -> None:
    """An idiom candidate is a reviewed headword at a span of its entry.

    Its matching words are not recorded here: the Go companion reads them from
    the generated inputs, so a derivation change (#3944) reaches the matcher.
    """
    for idiom in entry.get("idioms", []):
        assert set(idiom) == {"headword", "span"}, (entry["id"], idiom)
        start, end = idiom["span"]
        assert entry["text"][start:end] == idiom["headword"], (entry["id"], idiom)
        assert 2 <= len(idiom["headword"].split()) <= 4, (entry["id"], idiom)
        covered = [
            token
            for sentence in entry["sentences"]
            for token in sentence["tokens"]
            if start <= token["span"][0] and token["span"][1] <= end
        ]
        assert covered, (entry["id"], idiom)
        assert all(token.get("reviewed") for token in covered), (entry["id"], idiom)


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
    for entry in CORPUS["strings"]:
        assert entry["id"] not in entries, entry["id"]
        entries[entry["id"]] = entry
        _check_idioms(entry)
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


def test_greek_golden_go_inputs_are_fresh() -> None:
    """The Go companion's generated inputs match what their owners derive now.

    A change to the producer's Greek canonicalization or to the dictionary
    derivation's idiom headword normalisation fails here until the inputs are
    regenerated with ``nlp/scripts/derive_greek_golden_go_inputs.py``.
    """
    generator = _script_module("derive_greek_golden_go_inputs")
    expected = generator.render(generator.derive(CORPUS))
    assert GO_INPUTS_PATH.read_text(encoding="utf-8") == expected, (
        "greek_golden_go_inputs.json is stale: run PYTHONPATH=nlp/src:gen/python "
        ".venv/bin/python nlp/scripts/derive_greek_golden_go_inputs.py"
    )


def test_greek_golden_go_inputs_generator_writes_its_output(tmp_path: Path) -> None:
    generator = _script_module("derive_greek_golden_go_inputs")
    output = tmp_path / "inputs.json"
    corpus = {
        "strings": [
            {
                "id": "x-01",
                "idioms": [{"headword": "κάτω κάτω", "span": [0, 9]}],
                "sentences": [{"targets": [{"span": [0, 6], "baseline_raw_lemma": "Λιμάνι·"}]}],
            }
        ]
    }
    source = tmp_path / "corpus.json"
    source.write_text(json.dumps(corpus, ensure_ascii=False), encoding="utf-8")

    assert generator.main(["--corpus", str(source), "--output", str(output)]) == 0

    written = json.loads(output.read_text(encoding="utf-8"))
    assert written["idioms"] == [
        {
            "id": "x-01",
            "headword": "κάτω κάτω",
            "span": [0, 9],
            "words": ["κάτω", "κάτω"],
            "reflexives": [],
        }
    ]
    assert written["parity"] == [
        {"id": "x-01", "span": [0, 6], "raw_lemma": "Λιμάνι·", "canonical_lemma": "λιμάνι"}
    ]


def test_greek_golden_go_inputs_emit_the_weak_pronoun_word_class(tmp_path: Path) -> None:
    """An idiom candidate's class positions reach the Go companion.

    Ticket #3954 adds the real clitic-idiom candidates; this synthetic corpus
    proves the generator emits the derivation's positions today.
    """
    generator = _script_module("derive_greek_golden_go_inputs")
    output = tmp_path / "inputs.json"
    corpus = {
        "strings": [
            {
                "id": "x-02",
                "idioms": [{"headword": "μου τη δίνει", "span": [0, 11]}],
                "sentences": [],
            }
        ]
    }
    source = tmp_path / "corpus.json"
    source.write_text(json.dumps(corpus, ensure_ascii=False), encoding="utf-8")

    assert generator.main(["--corpus", str(source), "--output", str(output)]) == 0

    written = json.loads(output.read_text(encoding="utf-8"))
    assert written["idioms"] == [
        {
            "id": "x-02",
            "headword": "μου τη δίνει",
            "span": [0, 11],
            "words": ["μου", "τη", "δίνει"],
            "reflexives": [0],
        }
    ]


def test_greek_golden_go_inputs_reports_a_missing_derivation_module(monkeypatch) -> None:
    generator = _script_module("derive_greek_golden_go_inputs")
    monkeypatch.setattr(generator.importlib.util, "spec_from_file_location", lambda *_args: None)

    with pytest.raises(ImportError):
        generator._derivation_module()


def test_greek_golden_go_inputs_generator_entry_point_exits_with_main_status(
    monkeypatch, tmp_path: Path
) -> None:
    generator = _script_module("derive_greek_golden_go_inputs")
    source = tmp_path / "corpus.json"
    source.write_text(json.dumps({"strings": []}), encoding="utf-8")
    output = tmp_path / "inputs.json"
    monkeypatch.setattr(
        sys, "argv", [str(generator.__file__), "--corpus", str(source), "--output", str(output)]
    )

    with pytest.raises(SystemExit) as exit:
        runpy.run_path(str(generator.__file__), run_name="__main__")

    assert exit.value.code == 0
    assert output.exists()


def _check_allowlist_target(item: dict, entry: dict) -> None:
    if item["scope"] == "boundary":
        assert "span" not in item, item
    elif item["scope"] == "sentence":
        assert tuple(item["span"]) in _entry_sentence_spans(entry), item
    elif (item["scope"], item["span"][0]) in _entry_objects(entry):
        pass
    else:
        # An observed-only Multiword span is waived by a record the corpus
        # does not carry; only its bounds are checkable.
        assert item["scope"] == "multiword", item
        start, end = item["span"]
        assert 0 <= start < end <= len(entry["text"]), item


def _check_allowlist(entries: dict[str, dict]) -> None:
    """Each record names a real object, invariant and owner."""
    seen: set[tuple] = set()
    for item in _allowlist():
        assert item["scope"] in SCOPES, item
        assert item["check"] in CHECKS, item
        assert item["invariant"] in INVARIANTS[(item["check"], item["scope"])], item
        assert item["defect"], item
        if item["scope"] != "boundary":
            assert len(item["span"]) == 2, item
        key = _exception_key(item, item.get("span"))
        assert key not in seen, item
        seen.add(key)
        assert item["id"] in entries, item
        _check_allowlist_target(item, entries[item["id"]])
        if item["defect"] == "accepted-model-limit":
            assert item.get("reason"), item
            assert "ticket" not in item, item
        else:
            assert _is_ticket(item.get("ticket")), item


@pytest.fixture(scope="module")
def greek_producer() -> CapturedProducer:
    """Build the real Greek pipeline and capture each Document before mapping."""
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
            producer.warmup("el")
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


def _check_reviewed_token(entry: dict, expected: dict, observed, replay: _Replay) -> None:
    """Assert a reviewed token's lemma and UPOS (a target asserts its own)."""
    start = expected["span"][0]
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


def _check_tokens(entry: dict, sentences: list, replay: _Replay) -> dict[int, object]:
    """Check the reviewed segmentation and return the first observed token per start.

    Segmentation is the token's surface and span. Only a ``reviewed`` token's
    lemma and UPOS are asserted here, and only where no target starts: a
    target asserts its own reviewed labels.
    """
    target_starts = {
        target["span"][0] for sentence in entry["sentences"] for target in sentence["targets"]
    }
    observed_queues: dict[int, list] = {}
    observed_first: dict[int, object] = {}
    for sentence in sentences:
        for token in sentence.tokens:
            observed_queues.setdefault(token.location.start_offset, []).append(token)
            observed_first.setdefault(token.location.start_offset, token)
    seen_starts: set[int] = set()
    for sentence in entry["sentences"]:
        for expected in sentence["tokens"]:
            start = expected["span"][0]
            first_at_start = start not in seen_starts
            seen_starts.add(start)
            queue = observed_queues.get(start)
            observed = queue.pop(0) if queue else None
            reviewed = expected.get("reviewed") and not (first_at_start and start in target_starts)
            if observed is None:
                # A missing reviewed token fails its labels too, so the ticket
                # that inserts it owns them from the start.
                for invariant in ("tokens", "lemma", "upos") if reviewed else ("tokens",):
                    replay.check(
                        _key("token", entry["id"], start, invariant),
                        f"missing token {expected['surface']}",
                        False,
                    )
                continue
            observed_span = [observed.location.start_offset, observed.location.end_offset]
            replay.check(
                _key("token", entry["id"], start, "tokens"),
                f"token {expected['surface']}: {observed_span!r} {observed.surface!r} != "
                f"{expected['span']!r} {expected['surface']!r}",
                observed.surface == expected["surface"] and observed_span == expected["span"],
            )
            if reviewed:
                _check_reviewed_token(entry, expected, observed, replay)
    for start, queue in observed_queues.items():
        for _token in queue:
            replay.check(
                _key("token", entry["id"], start, "tokens"),
                f"unexpected token at {start}",
                False,
            )
    return observed_first


def _parse_differences(expected_tokens: list[dict], observed) -> list[str]:
    """List the tokens whose pinned parse differs from the recorded one."""
    observed_tokens = list(observed.tokens)
    if [token.location.start_offset for token in observed_tokens] != [
        token["span"][0] for token in expected_tokens
    ]:
        return ["the pinned sentence has different tokens"]
    differences = []
    for expected, token in zip(expected_tokens, observed_tokens, strict=True):
        morphology = dict(token.morphology)
        if (token.dependency, token.head, morphology) != (
            expected["dependency"],
            expected["head"],
            expected["morphology"],
        ):
            differences.append(
                f"{expected['surface']}: {token.dependency}/{token.head}/{morphology}"
            )
    return differences


def _check_parse(entry: dict, sentences: list, replay: _Replay) -> None:
    """Assert the recorded parse of every sentence no repair changes.

    GDEX reads dependency, head and morphology, so a pinned sentence must be
    exactly one sentence of the pinned model's analysis, with the same tokens
    and the same parse. A sentence with a ``parse_ticket`` is skipped: its
    parse changes with that ticket's repair.
    """
    for sentence in entry["sentences"]:
        if "parse_ticket" in sentence:
            continue
        start = sentence["tokens"][0]["span"][0]
        observed = next(
            (
                candidate
                for candidate in sentences
                if candidate.text == sentence["text"]
                and candidate.tokens
                and candidate.tokens[0].location.start_offset == start
            ),
            None,
        )
        differences = (
            ["no single pinned sentence has this text"]
            if observed is None
            else _parse_differences(sentence["tokens"], observed)
        )
        replay.check(
            _key("sentence", entry["id"], start, "parse"),
            "; ".join(differences),
            not differences,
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


def _check_source_and_component_invariants(
    entry: dict, artifact, document, replay: _Replay
) -> None:
    sentences = list(artifact.sentences)
    for check in raw_lemma_checks(document, sentences, "el"):
        replay.check(
            _key("token", entry["id"], check.start, "raw_lemma"),
            f"token {check.start}:{check.end} member {check.member}: {check.detail}",
            check.passed,
        )
    for check in contraction_component_checks(sentences, GREEK_CONTRACTIONS):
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
    _check_parse(entry, sentences, replay)
    _check_multiwords(entry, sentences, replay)
    _check_targets(entry, observed_first, replay)
    _check_source_and_component_invariants(entry, artifact, document, replay)


@requires_provisioned_models
def test_greek_golden_corpus_matches_the_pinned_models(
    greek_producer: CapturedProducer,
) -> None:
    allowlisted = {
        _exception_key(item, item.get("span")): item
        for item in _allowlist()
        if item["check"] == "python"
        and (SELECTED_ENTRY_IDS is None or item["id"] in SELECTED_ENTRY_IDS)
    }
    replay = _Replay(allowlisted)
    for entry in SELECTED_STRINGS:
        artifact = greek_producer.analyze(entry["text"], "el")
        assert artifact.normalization_profile.name == "modern-greek", entry["id"]
        _replay_entry(entry, artifact, greek_producer.document, replay)
    messages = replay.finish()
    assert not messages, "\n".join(messages)

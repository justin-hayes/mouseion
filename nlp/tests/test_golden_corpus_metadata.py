"""Default-CI check that every golden corpus records the pinned pipeline.

Each pinned-model golden corpus (``testdata/<name>_golden_corpus.json``)
records the model it was reviewed against in a top-level ``model`` object. The
replays that compare live output with that corpus are opt-in (they need the
provisioned models), but the recorded metadata can drift from the pinned
pipeline configuration without any model present. This check compares the two
in ``make test``, so a processor, package, model-tag or Stanza change that the
corpus does not record fails default CI; the scheduled golden workflow then
replays the corpus against the models themselves.

A new golden corpus is covered by adding its file-name prefix to
``GOLDEN_CORPUS_LANGUAGES``; an unregistered corpus fails the check.
"""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest
import stanza

from mouseion_nlp import Producer
from mouseion_nlp.model_config import model_config_for_language

TESTDATA = Path(__file__).parent / "testdata"
CORPUS_SUFFIX = "_golden_corpus.json"
# File-name prefix of each committed golden corpus -> its analysis language.
GOLDEN_CORPUS_LANGUAGES = {
    "french": "fr",
    "italian": "it",
    "greek": "el",
}
FIELDS = ("processors", "package", "model_version", "stanza_version")


def pinned_metadata(language: str) -> dict[str, Any]:
    """Return the model metadata the pinned pipeline would record for a language."""
    config = model_config_for_language(language)
    return {
        "processors": config.processors,
        "package": config.package,
        # Producer.model_version needs no pipeline, so no models are loaded.
        "model_version": Producer().model_version(language),
        "stanza_version": stanza.__version__,
    }


def metadata_mismatches(language: str, recorded: dict[str, Any]) -> list[str]:
    """Name every field where a corpus's recorded model differs from the pin."""
    pinned = pinned_metadata(language)
    return [
        f"{language}: model.{field} is {recorded.get(field)!r}, "
        f"the pinned pipeline gives {pinned[field]!r}"
        for field in FIELDS
        if recorded.get(field) != pinned[field]
    ]


def _corpus_paths() -> list[Path]:
    return sorted(TESTDATA.glob(f"*{CORPUS_SUFFIX}"))


def _load_model(path: Path) -> dict[str, Any]:
    model: dict[str, Any] = json.loads(path.read_text(encoding="utf-8"))["model"]
    return model


def test_every_golden_corpus_is_registered() -> None:
    prefixes = {path.name.removesuffix(CORPUS_SUFFIX) for path in _corpus_paths()}
    assert prefixes == set(GOLDEN_CORPUS_LANGUAGES), (
        "register each golden corpus's language in GOLDEN_CORPUS_LANGUAGES"
    )


@pytest.mark.parametrize(
    ("prefix", "language"), sorted(GOLDEN_CORPUS_LANGUAGES.items()), ids=lambda value: value
)
def test_golden_corpus_records_the_pinned_pipeline(prefix: str, language: str) -> None:
    recorded = _load_model(TESTDATA / f"{prefix}{CORPUS_SUFFIX}")
    assert metadata_mismatches(language, recorded) == []


@pytest.mark.parametrize(
    ("field", "value"),
    [
        ("processors", "tokenize,mwt,pos,lemma,depparse"),
        ("package", {"tokenize": "combined_nocharlm"}),
        ("model_version", "stanza-1.14.0-fr-combined"),
        ("stanza_version", "1.14.0"),
    ],
)
def test_a_drifted_field_is_reported_with_its_language(field: str, value: object) -> None:
    recorded = pinned_metadata("fr")
    recorded[field] = value

    mismatches = metadata_mismatches("fr", recorded)

    assert len(mismatches) == 1
    assert mismatches[0].startswith(f"fr: model.{field} is {value!r}")


def test_a_missing_field_is_reported() -> None:
    recorded = pinned_metadata("it")
    del recorded["processors"]

    assert metadata_mismatches("it", recorded) == [
        "it: model.processors is None, the pinned pipeline gives "
        "'tokenize,mwt,pos,lemma,depparse,ner'"
    ]

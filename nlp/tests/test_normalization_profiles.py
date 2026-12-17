"""The shared normalization-profile manifest stays current with the producer."""

from __future__ import annotations

import json
from pathlib import Path

from mouseion_nlp.model_config import _LANGUAGE_MODEL_CONFIGS
from mouseion_nlp.producer import Producer

MANIFEST = Path(__file__).parent.parent / "testdata" / "normalization_profiles.json"

# The Classical catalog's languages have no Stanza pipeline configuration; the
# Go Classical importer stamps their profiles from the Go registry, which the
# Go check verifies. The producer's Classical rules still declare their stamps.
CLASSICAL_LANGUAGES = ("grc", "la")


def test_normalization_profile_manifest_matches_the_producer() -> None:
    """A producer version bump fails here until the shared manifest is current."""
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    producer = Producer(pipeline_factory=lambda _language: lambda _value: None)

    languages = {*_LANGUAGE_MODEL_CONFIGS, *CLASSICAL_LANGUAGES}
    assert set(manifest) == languages, "the manifest must list every language the producer serves"
    for language in sorted(languages):
        profile, version = producer.normalization_identity(language)
        assert manifest[language] == {"profile": profile, "version": version}, language

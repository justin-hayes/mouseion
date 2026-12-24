"""Configured analysis languages and the public features their pipelines provide.

Kept separate from :mod:`mouseion_nlp.model_process` so provisioning and the
model-free parent process (:mod:`mouseion_nlp.server`) can read the configured
language set without importing the model process's offline model loading setup
(:mod:`mouseion_nlp.offline`) or Stanza. Provisioning keeps network access to
download the models the model process later loads offline.
"""

from __future__ import annotations

import os
from dataclasses import dataclass

from mouseion.v1 import normalized_corpus_pb2

from .model_config import model_config_for_language

SUPPORTED_FEATURES = ("tokenize", "pos", "lemma", "depparse")
NER_FEATURE = "ner"
LANGUAGE_DISPLAY_NAMES = {
    "de": "German",
    "el": "Greek",
    "fr": "French",
    "it": "Italian",
}


@dataclass
class LanguageDescriptor:
    """Configured language metadata and its independently tracked runtime state."""

    language: str
    display_name: str
    supported_features: tuple[str, ...]
    model_version: str = ""
    normalization_profile: str = ""
    normalization_version: str = ""
    native_tag_scheme: str = ""
    ready: bool = False


def supported_features(language: str) -> tuple[str, ...]:
    """Return the public features the language's configured pipeline provides."""
    processors = model_config_for_language(language).processors.split(",")
    if NER_FEATURE in processors:
        return (*SUPPORTED_FEATURES, NER_FEATURE)
    return SUPPORTED_FEATURES


def describe_language(language: str) -> LanguageDescriptor:
    """Return one language's descriptor, with its display name and features."""
    code = language.strip().lower()
    return LanguageDescriptor(
        language=code,
        display_name=LANGUAGE_DISPLAY_NAMES.get(code, code),
        supported_features=supported_features(code),
    )


def configured_languages() -> list[LanguageDescriptor]:
    """Return configured languages in stable code order, honoring the legacy setting."""
    configured = os.getenv("MOUSEION_NLP_WARM_LANGUAGES")
    if configured is None:
        configured = os.getenv("MOUSEION_NLP_WARM_LANGUAGE", "de")
    codes = sorted({code.strip().lower() for code in configured.split(",") if code.strip()})
    if not codes:
        codes = ["de"]
    return [describe_language(code) for code in codes]


def language_capability(
    descriptor: LanguageDescriptor,
) -> normalized_corpus_pb2.LanguageCapability:
    """Return the gRPC capability message for one configured language descriptor."""
    return normalized_corpus_pb2.LanguageCapability(
        language=descriptor.language,
        display_name=descriptor.display_name,
        model_version=descriptor.model_version,
        supported_features=list(descriptor.supported_features),
        ready=descriptor.ready,
        normalization_profile=descriptor.normalization_profile,
        normalization_version=descriptor.normalization_version,
        native_tag_scheme=descriptor.native_tag_scheme,
    )

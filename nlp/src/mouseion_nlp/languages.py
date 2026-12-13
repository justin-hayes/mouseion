"""Configured analysis languages and the public features their pipelines provide.

Kept separate from :mod:`mouseion_nlp.server` so provisioning can read the
configured language set without importing the serving process's offline model
loading setup (:mod:`mouseion_nlp.offline`). Provisioning keeps network access
to download the models the serving process later loads offline.
"""

from __future__ import annotations

import os
from dataclasses import dataclass

from stanza.models.common.constant import lcode2lang

from .model_config import model_config_for_language

SUPPORTED_FEATURES = ("tokenize", "pos", "lemma", "depparse")
NER_FEATURE = "ner"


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


def configured_languages() -> list[LanguageDescriptor]:
    """Return configured languages in stable code order, honoring the legacy setting."""
    configured = os.getenv("MOUSEION_NLP_WARM_LANGUAGES")
    if configured is None:
        configured = os.getenv("MOUSEION_NLP_WARM_LANGUAGE", "de")
    codes = sorted({code.strip().lower() for code in configured.split(",") if code.strip()})
    if not codes:
        codes = ["de"]
    return [
        LanguageDescriptor(
            language=code,
            display_name=lcode2lang.get(code, code),
            supported_features=supported_features(code),
        )
        for code in codes
    ]

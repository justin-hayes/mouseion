"""Ingest-time NLP producer for Mouseion."""

from __future__ import annotations

from typing import TYPE_CHECKING, Any

if TYPE_CHECKING:
    from .producer import Producer, SourceDocument

__all__ = ["Producer", "SourceDocument"]


def __getattr__(name: str) -> Any:
    """Import the producer on first use instead of when the package loads.

    Importing the producer imports Stanza and then ``transformers``. The
    serving entry point must turn Hugging Face offline mode on before that (see
    :mod:`mouseion_nlp.offline`), so the package initializer cannot import the
    producer eagerly.
    """
    if name == "Producer":
        from .producer import Producer

        return Producer
    if name == "SourceDocument":
        from .producer import SourceDocument

        return SourceDocument
    raise AttributeError(f"module {__name__!r} has no attribute {name!r}")

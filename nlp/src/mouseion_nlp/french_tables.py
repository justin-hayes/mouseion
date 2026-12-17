"""Shared French table data.

The producer and the golden replay both read this table. An article and
preposition contraction (*au* -> *à + le*, *du* -> *de + le*) is one written
word whose components are ADP/DET and never vocabulary (ADR 0102).
"""

from __future__ import annotations

# The written forms the analyzer expands into a preposition and an article.
FRENCH_CONTRACTIONS: frozenset[str] = frozenset({"au", "aux", "du", "des"})

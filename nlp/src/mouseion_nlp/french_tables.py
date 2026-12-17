"""Shared French table data.

The golden replay reads this table to assert that an article and preposition
contraction (*au* -> *à + le*, *du* -> *de + le*) is one written word whose
components are ADP/DET and never vocabulary (ADR 0102). Keeping it beside the
other language tables lets producer repairs and the dictionary derivation share
the same closed set.
"""

from __future__ import annotations

# The written forms the analyzer expands into a preposition and an article.
FRENCH_CONTRACTIONS: frozenset[str] = frozenset({"au", "aux", "du", "des"})

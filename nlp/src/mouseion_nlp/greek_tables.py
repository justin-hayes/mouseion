"""Shared Greek table data.

``nlp/scripts/derive_greek_lemma_repair.py`` writes the committed form table in
the lemma-repair key and with these UPOS tags, and the producer reads it back
with the same definitions, so the two sides cannot drift apart. The golden
replay reads the contraction written-form table under ADR 0102. The module
imports nothing heavy: the generator runs without the analyzer.
"""

from __future__ import annotations

import unicodedata

# The Universal POS tags a Greek lemma-repair or lemma-exception record may
# name. The producer compares UPOS verbatim, so a value outside this closed set
# is malformed, and the empty POS the index gives a name or month is not one.
GREEK_LEMMA_REPAIR_UPOS = frozenset(
    {
        "ADJ",
        "ADP",
        "ADV",
        "AUX",
        "CCONJ",
        "DET",
        "INTJ",
        "NOUN",
        "NUM",
        "PART",
        "PRON",
        "PROPN",
        "PUNCT",
        "SCONJ",
        "SYM",
        "VERB",
        "X",
    }
)


# The written forms the analyzer expands into the preposition *σε* and a
# definite article. Their components are ADP/DET and never vocabulary.
GREEK_CONTRACTIONS: frozenset[str] = frozenset(
    {"στο", "στη", "στην", "στον", "στου", "στης", "στους", "στις", "στα"}
)


def greek_lemma_repair_key(value: str) -> str:
    """Return the Greek key the lemma-repair table is written in.

    NFC, trimmed, case folded and with inner whitespace collapsed: the
    Dictionary index's own key for a Greek lemma.
    """
    return " ".join(unicodedata.normalize("NFC", value.strip()).casefold().split())

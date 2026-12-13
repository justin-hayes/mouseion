"""Shared Italian table data.

The producer uses the contraction table to split an articulated preposition the
analyzer left whole, and the dictionary derivation uses it to expand an idiom
headword word into the analyzer's tokens. Keeping one table keeps the two in
step.

The apostrophe-apocope table is the closed identity table of ADR 0186 §5: the
producer and the dictionary derivation both map a truncated analyzer lemma to
its full form, and the Go profile duplicates it for the parity fixture. A new
entry needs reviewed evidence and a new Italian normalization version.
"""

# An Italian articulated preposition is one written word but two analysis
# tokens (*col* is *con* + *il*). The elided forms keep the apostrophe in the
# article component, as the analyzer writes it (*dell'* is *di* + *l'*).
ITALIAN_CONTRACTIONS: dict[str, tuple[str, str]] = {
    "al": ("a", "il"),
    "allo": ("a", "lo"),
    "alla": ("a", "la"),
    "all'": ("a", "l'"),
    "ai": ("a", "i"),
    "agli": ("a", "gli"),
    "alle": ("a", "le"),
    "del": ("di", "il"),
    "dello": ("di", "lo"),
    "della": ("di", "la"),
    "dell'": ("di", "l'"),
    "dei": ("di", "i"),
    "degli": ("di", "gli"),
    "delle": ("di", "le"),
    "nel": ("in", "il"),
    "nello": ("in", "lo"),
    "nella": ("in", "la"),
    "nell'": ("in", "l'"),
    "nei": ("in", "i"),
    "negli": ("in", "gli"),
    "nelle": ("in", "le"),
    "sul": ("su", "il"),
    "sullo": ("su", "lo"),
    "sulla": ("su", "la"),
    "sull'": ("su", "l'"),
    "sui": ("su", "i"),
    "sugli": ("su", "gli"),
    "sulle": ("su", "le"),
    "dal": ("da", "il"),
    "dallo": ("da", "lo"),
    "dalla": ("da", "la"),
    "dall'": ("da", "l'"),
    "dai": ("da", "i"),
    "dagli": ("da", "gli"),
    "dalle": ("da", "le"),
    "col": ("con", "il"),
    "collo": ("con", "lo"),
    "colla": ("con", "la"),
    "coll'": ("con", "l'"),
    "coi": ("con", "i"),
    "cogli": ("con", "gli"),
    "colle": ("con", "le"),
    "pel": ("per", "il"),
    "pello": ("per", "lo"),
    "pella": ("per", "la"),
    "pell'": ("per", "l'"),
    "pei": ("per", "i"),
    "pegli": ("per", "gli"),
    "pelle": ("per", "le"),
}

# ADR 0186 §5: identity is always the full form. The analyzer returns the full
# word for consonant apocopes (*bel* -> *bello*), but these apostrophised forms
# keep a truncated lemma. *sant'* is the lemma the analyzer returns for *Sant'*;
# *senz* is the apostrophe-less lemma it returns for *Senz'*, and *senz'* is
# listed too so both spellings reach the same entry.
ITALIAN_APOSTROPHE_APOCOPES: dict[str, str] = {
    "be'": "beh",
    "mo'": "modo",
    "po'": "poco",
    "sant'": "santo",
    "senz": "senza",
    "senz'": "senza",
}

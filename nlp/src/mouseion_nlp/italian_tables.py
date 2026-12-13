"""Shared Italian contraction data.

The producer uses the table to split an articulated preposition the analyzer
left whole, and the dictionary derivation uses it to expand an idiom headword
word into the analyzer's tokens. Keeping one table keeps the two in step.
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

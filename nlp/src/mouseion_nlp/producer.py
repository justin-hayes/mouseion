"""Coarse, batch-oriented Stanza NLP producer boundary."""

from __future__ import annotations

import json
import logging
import os
import re
import threading
import unicodedata
from collections.abc import Callable, Collection
from dataclasses import dataclass, replace
from datetime import UTC, datetime
from functools import cache
from pathlib import Path
from typing import Any, NamedTuple
from uuid import uuid4

import stanza
from mouseion.v1 import normalized_corpus_pb2
from stanza.pipeline.core import DownloadMethod
from stanza.resources.common import DEFAULT_MODEL_DIR

from .italian_tables import ITALIAN_APOSTROPHE_APOCOPES, ITALIAN_CONTRACTIONS
from .model_config import model_config_for_language, stanza_pretrain_path


@dataclass(frozen=True)
class SourceDocument:
    """Metadata and structural provenance for one analyzed document."""

    id: str = "document"
    source_identifier: str = ""
    title: str = ""
    chapter: str = ""
    section: str = ""


PipelineFactory = Callable[[str], Any]
# Stanza's tokenizer callback hands each sentence as token texts, wrapping a
# multiword token as ``(text, expansion)``.
TokenizerToken = str | tuple[str, object]


def _language_family(language: str) -> str:
    """Return the base language code, ignoring any region or script subtag."""
    return language.lower().replace("_", "-").split("-", 1)[0]


def _italian_version_at_least(version: str | None, minimum: int) -> bool:
    """Report whether an Italian normalization version includes a table.

    An unparseable version is treated as the active rules, so only the
    registered historical versions change their canonical output.
    """
    if version is None:
        return True
    try:
        return int(version) >= minimum
    except ValueError:
        return True


# The model's Named-entity labels map onto four types (ADR 0148). OTH and MISC
# are the models' catch-alls for a name that is none of the three specific
# types; an unrecognised label is recorded in the provenance and mapped to
# "other" with a warning, so a new model label never drops a span silently.
NAMED_ENTITY_TYPES = {
    "PER": "person",
    "LOC": "place",
    "ORG": "organisation",
    "OTH": "other",
    "MISC": "other",
}
NAMED_ENTITY_OTHER_TYPE = "other"
# Each normalization version is the producer's declaration that a language's
# evidence may change, and it is part of the Analysis pipeline identity
# (ADR 0107). Bump it whenever normalization, segmentation, or other analyzer
# output that can change a Book's evidence changes; learners are then offered an
# Analysis update for Books analysed under the earlier version. A model or
# dependency upgrade bumps it only when it can change evidence.
GERMAN_NORMALIZATION_PROFILE = "german-standard-post-1996"
# Version 10 adds Named entities, so words inside a person name stop being
# vocabulary evidence (ADR 0148). Version 11 keeps an ordinal inside its
# sentence (``des 14. Jahrhunderts``). Version 12 also rejoins the cut when the
# tokenizer splits the period off the ordinal (``des 14 .``). Version 13
# reattaches the separable particle *umhin* (*umhinkommen*, *umhinkönnen*).
# Version 14 moves a German Adjectival noun off a colliding noun's lemma when
# its surface and the determiner before it rule out every reading as that noun
# (ADR 0172).
# Version 15 stops reattaching a particle that precedes its verb across a
# conjunction or punctuation (*durch und rief*), where it belongs to an
# earlier verb (ADR 0182).
# Version 16 stops reattaching a circumposition's closing particle and a
# predicative adjective to the verb (ADR 0183).
GERMAN_NORMALIZATION_VERSION = "16"
GREEK_NORMALIZATION_PROFILE = "modern-greek"
# Version 5 retags a reviewed Modern Greek abbreviation as X when the analyzer
# marks it Abbr=Yes or writes it with its full stop, so it is never vocabulary.
# Version 7 retags a written ordinal NUM so eligibility keeps it out of
# vocabulary: a digit with a Greek ordinal suffix (*5ος*, *1η*, *20ό*) and a
# keraia numeral of one to three letters (*Αʹ*, *Γ΄*). The raw lemma stays
# untouched and a spelled-out ordinal (*πρώτος*) stays an adjective. Version 8
# splits a trailing ano teleia fused to a word (*δίνει·*) into the word and its
# own punctuation token before tagging, so the word is analyzed as a word
# instead of swallowing the punctuation and losing its lemma; the split-off ano
# teleia is PUNCT. Version 9 keeps a Greek sentence whole across an ano-teleia
# continuation (*άγρια· κανείς*), a dialogue question or exclamation followed by
# a lower-case attribution (*μας; ρώτησε*), a quoted sentence introduced by a
# colon with an orphan closing guillemet (*είπε: «…αύριο.»*), and an abbreviation
# followed by a lower-case word (*κ.ά. ανακοίνωσαν*); a question followed by a
# capital still ends the sentence. Version 10 repairs an invented or inflected
# analyzer lemma from the committed Dictionary-derived form-to-headword table
# (ADR 0188 §2): *είδα* stops being *έδω* and becomes *βλέπω*, *βιβλία* becomes
# *βιβλίο*, a compositional passive follows its active verb, and a deponent
# keeps its *-ομαι* headword. A lemma the dictionary gives an ordinary sense
# keeps its identity, diminutives stay their own words, and the raw lemma is
# never touched. Version 12 applies the reviewed surface, UPOS and morphology
# exception table after the form table, overriding what the dictionary-derived
# table cannot see: wrong real headwords (*ήπιε* -> *πίνω*, *κάθεται* ->
# *κάθομαι*), elided and aphaeretic forms (*'ρθω* -> *έρχομαι*, *φέρ'* ->
# *φέρνω*, *μ’* -> *εγώ*), and a reviewed UPOS where it differs (*απόψε* as
# ADV). The raw lemma is never touched. Later Greek producer repairs raise this
# version, and only this one, so an existing Greek Book is offered an Analysis
# update without touching another language.
GREEK_NORMALIZATION_VERSION = "12"
FRENCH_NORMALIZATION_PROFILE = "french"
# Version 4 adds Named entities (ADR 0148).
FRENCH_NORMALIZATION_VERSION = "4"
DEFAULT_NORMALIZATION_PROFILE = "unicode-casefold"
DEFAULT_NORMALIZATION_VERSION = "1.2.0"
ITALIAN_NORMALIZATION_PROFILE = "italian"
# Version 2 introduced the dedicated Italian profile: NFC plus case folding with
# accents preserved, the typographic apostrophe folded in the canonical lemma
# only, and the same lemma-edge cleaning as the Go profile. Version 1 stays
# addressable in the Go registry for reproducible historical analysis. Version 3
# keeps dialogue sentences whole: a closing ``”`` stays on the sentence it
# closes, a dash-led incise stays with the question it follows, and a lone
# leading dash joins the line it opens. Version 4 retags an adjective ordinal
# written as digits (optionally with a degree sign) or as a Roman numeral NUM,
# so it is never vocabulary. Version 5 keeps a title abbreviation inside its
# sentence, gives it the expanded title as its lemma, and marks the pieces of
# ``p. es.`` as UPOS X so they are not vocabulary. Version 6 splits an ellipsis
# fused to a word (*Era…*) into the word and its own punctuation token, so the
# word is analyzed as a word instead of swallowing the ellipsis and losing its
# lemma. Version 7 repairs articulated prepositions: a closed table forces the
# preposition + article split when Stanza leaves the written form whole, and the
# two spurious splits *bel* and *nulla* collapse back to one word. Version 8
# recovers a clitic-on-verb host: *dillo*, *Dimmi*, *dandoglielo* and their
# doubles get their host verb as canonical lemma and UPOS, guarded by the
# committed Study frequency table; a person Named entity no longer covers a
# recovered verb. Version 9 overrides a known analyzer lemma error with the
# reviewed surface+UPOS exception table (*arrossì* -> *arrossire*, *spensero* ->
# *spegnere*), applied after clitic-host recovery; every override target is in
# the committed Study frequency table. Version 10 repairs the final-review
# defects: a forced contraction split never feeds clitic-host recovery, a title
# abbreviation keeps the analyzer's raw lemma, and *p. es.* is recognised under
# both of the analyzer's tokenizations. Version 11 adds the closed
# grave-for-acute accent-misspelling table to the canonical lemma (*perchè* ->
# *perché*, *caffé* -> *caffè*, *E'* -> *è*), so a book's spelling cannot split
# one Italian word (ADR 0186 §4). Version 12 gives an inherently pronominal
# verb its *-si* headword when it carries a reflexive clitic, finite,
# participle-shaped or enclitic (*mi pento* -> *pentirsi*, *fidarti* ->
# *fidarsi*), while alternating reflexives and impersonal or passive *si* keep
# the base verb (ADR 0186 sections 3 and 6). Version 13 adds the closed
# apostrophe-apocope table (*mo'* -> *modo*, *be'* -> *beh*, *po'* -> *poco*,
# *Sant'* -> *santo*, *Senz'* -> *senza*, ADR 0186 §5); the same table
# normalizes Italian idiom headwords in the dictionary derivation. Version 14
# gives an opaque procomplementare from the closed list its Full lemma on a full
# clitic signature (*farcela*, *prendersela*, *cavarsela*, *avercela*,
# *sentirsela*, *metterci*, *volerci*, *entrarci*, *starci*), while an ambiguous
# signature and every §6 exclusion keep the base verb (ADR 0186 §2 and §6).
# Later Italian producer repairs raise this version, and only this one, so an
# existing Italian Book is offered an Analysis update without touching another
# language.
ITALIAN_NORMALIZATION_VERSION = "14"
# Each Native tag scheme is the language-specific tagset the producer emits
# beside Universal POS. A language with no declared scheme emits no Native tag.
GERMAN_NATIVE_TAG_SCHEME = "stts"
ITALIAN_NATIVE_TAG_SCHEME = "isdt"
GREEK_NATIVE_TAG_SCHEME = "gdt"
# The Greek ano teleia is punctuation in every use. U+0387 is the Greek
# keyboard's character and U+00B7 is its canonical twin, which NFC folds it to.
GREEK_ANO_TELEIA = frozenset({"\u00b7", "\u0387"})
# Which tokenizer token the Greek ano-teleia split produced, per final sentence.
# Stanza rebuilds its tokens from the split strings, so the origin cannot ride on
# the token itself; the post-processor and the same analyze() call's mapping run
# on one thread, so this holds the provenance for that thread only.
_GREEK_SPLIT_MARKS = threading.local()
# The reviewed Modern Greek abbreviations, written without their trailing full
# stop (the emitted surface strips it). The pinned model marks most of them
# Abbr=Yes, but not *κτλ.*, whose full stop it emits as a separate token, and it
# marks every all-capital word Abbr=Yes too. The list is the authority: only a
# listed token is retagged, so an all-capital word or an ordinary sentence-final
# word keeps its analysis. The list trades recall for safety: it names the
# reviewed common abbreviations rather than every Wiktionary abbreviation, so an
# unlisted one keeps its analysis and a listed short stem (*αρ*, *οδ*) that is
# also an ordinary word is retagged when it carries the abbreviations' full stop.
GREEK_ABBREVIATIONS = frozenset(
    {
        "π.χ",
        "κτλ",
        "κ",
        "δηλ",
        "αι",
        "μ.χ",
        "π.μ",
        "ο.η.ε",
        "ε.ε",
        "κ.ά",
        "κ.λπ",
        "κ.τ.λ",
        "βλ",
        "σελ",
        "μ.μ",
        "τηλ",
        "οδ",
        "αρ",
    }
)
# The typographic apostrophe French text uses for elision; the canonical lemma
# folds it to the ASCII apostrophe, so aujourd'hui and aujourd’hui are one item.
FRENCH_TYPOGRAPHIC_APOSTROPHE = "\u2019"
# Italian folds the same typographic apostrophe, so po' and po’ are one item.
ITALIAN_TYPOGRAPHIC_APOSTROPHE = "\u2019"
# The Italian normalization versions that introduced each closed canonical
# table. An analysis stamped with an earlier version keeps the canonical lemma
# it recorded; only a new analysis applies the table (ADR 0186 §8).
ITALIAN_ACCENT_CORRECTIONS_VERSION = 11
ITALIAN_APOSTROPHE_APOCOPES_VERSION = 13
# A closed table of grave-for-acute accent misspellings (ADR 0186 §4), applied
# to the canonical lemma only: a book that prints *perchè* and one that prints
# *perché* study one word, while the card keeps the printed spelling. It never
# folds one real word onto another, so the accent-distinct pairs (là/la,
# tè/te) stay distinct. New entries need reviewed evidence and a new
# normalization version.
ITALIAN_ACCENT_CORRECTIONS = {
    "perchè": "perché",
    "poichè": "poiché",
    "finchè": "finché",
    "affinchè": "affinché",
    "benchè": "benché",
    "giacchè": "giacché",
    "dacchè": "dacché",
    "nonchè": "nonché",
    "allorchè": "allorché",
    "sicchè": "sicché",
    "caffé": "caffè",
    "e'": "è",
}
# An Italian ordinal written as digits or a Roman numeral is an adjective with
# NumType=Ord whose surface matches this pattern. The producer retags that token
# NUM so eligibility, which sees only lemma and UPOS, keeps it out of vocabulary
# while a spelled-out ordinal such as diciassettesimo stays an adjective. The
# surface has already lost edge punctuation, so 1° arrives as 1.
ITALIAN_ORDINAL_SURFACE = re.compile(r"^(?:[IVXLCDM]+|\d+°?)$")
# A Greek ordinal written as digits carries an adjective suffix: *5ος*, *5ου*,
# *5ο*, *5ον*, *1η*, *1ης*, *20ό* and their other inflections. A spelled-out
# ordinal (*πρώτος*) carries no digits and stays an adjective. The surface has
# already lost edge punctuation. The suffix set is listed in full because every
# form is reviewed, and a regex encoding the same set in nested groups rates as
# needlessly complex to a static analyser: the -ου- and -οι- endings accent only
# their vowel.
GREEK_ORDINAL_DIGIT_SUFFIXES = frozenset(
    {
        "ο",
        "ό",
        "ος",
        "ός",
        "ον",
        "όν",
        "ου",
        "ού",
        "ους",
        "ούς",
        "οι",
        "οί",
        "ων",
        "ών",
        "η",
        "ή",
        "ης",
        "ής",
        "ην",
        "ήν",
        "ε",
        "έ",
        "ες",
        "ές",
        "α",
        "ά",
    }
)
# A Greek keraia numeral is one to three letters plus a keraia. U+0374 is the
# Greek numeral sign (NFC rewrites it to U+02B9), and writers use U+0384 (tonos)
# or U+00B4 (acute) in its place. The analyzer may keep the keraia on the raw
# lemma only (*Γ* with lemma *Γ΄*), so both written fields are checked.
GREEK_ORDINAL_KERAIA = "\u0374\u02b9\u0384\u00b4"
GREEK_ORDINAL_LETTERS = "ΑΒΓΔΕΖΗΘΙΚΛΜΝΞΟΠΡΣΤΥΦΧΨΩαβγδεζηθικλμνξοπρστυφχψω"
GREEK_ORDINAL_KERAIA_SURFACE = re.compile(
    rf"^[{GREEK_ORDINAL_LETTERS}]{{1,3}}[{GREEK_ORDINAL_KERAIA}]$"
)


def _is_greek_digit_ordinal_surface(surface: str) -> bool:
    """Whether a surface is a decimal digit run followed by an ordinal suffix."""
    digits_end = 0
    while digits_end < len(surface) and surface[digits_end].isdecimal():
        digits_end += 1
    return digits_end > 0 and surface[digits_end:] in GREEK_ORDINAL_DIGIT_SUFFIXES


def _retag_written_ordinals(tokens: list[Any], is_written_ordinal: Callable[[Any], bool]) -> None:
    """Emit a written ordinal as NUM so it is never vocabulary.

    Eligibility sees only lemma and UPOS, so retagging an adjective ordinal NUM
    keeps it out of vocabulary while the raw lemma and source text stay
    untouched. A spelled-out ordinal carries no written form and stays an
    adjective. Italian and Greek share this rule and differ only in which
    surfaces and tags mark the ordinal; the predicate owns the UPOS guard
    because a Greek keraia numeral can arrive as a noun.
    """
    for token in tokens:
        if is_written_ordinal(token):
            token.pos = "NUM"


def _is_italian_written_ordinal(token: Any) -> bool:
    return (
        token.pos == "ADJ"
        and token.morphology.get("NumType") == "Ord"
        and ITALIAN_ORDINAL_SURFACE.match(token.surface) is not None
    )


def _is_greek_written_ordinal(token: Any) -> bool:
    if token.pos not in {"ADJ", "NOUN"}:
        return False
    return (
        _is_greek_digit_ordinal_surface(token.surface)
        or GREEK_ORDINAL_KERAIA_SURFACE.match(token.surface) is not None
        or GREEK_ORDINAL_KERAIA_SURFACE.match(token.raw_lemma) is not None
    )


# ITALIAN_CONTRACTIONS comes from .italian_tables, shared with the dictionary
# derivation so an idiom headword expands the same way the analysis tokenizes.
# A contraction the analyzer leaves whole is split only when it is not a content
# word: *collo* (neck), *pelle* (skin) and *cogli* (*cogliere*) are nouns and
# verbs in their own right, and keep their analysis.
ITALIAN_CONTRACTION_CONTENT_UPOS = frozenset({"NOUN", "VERB"})
# The article's UD features in a forced split. The elided *l'* leaves the gender
# unresolved, as the analyzer's own split does. The article's canonical lemma is
# always *il*.
ITALIAN_ARTICLE_FEATURES = {
    "il": "Definite=Def|Gender=Masc|Number=Sing|PronType=Art",
    "lo": "Definite=Def|Gender=Masc|Number=Sing|PronType=Art",
    "la": "Definite=Def|Gender=Fem|Number=Sing|PronType=Art",
    "l'": "Definite=Def|Number=Sing|PronType=Art",
    "i": "Definite=Def|Gender=Masc|Number=Plur|PronType=Art",
    "gli": "Definite=Def|Gender=Masc|Number=Plur|PronType=Art",
    "le": "Definite=Def|Gender=Fem|Number=Plur|PronType=Art",
}
# Two splits the analyzer makes are wrong: *bel* is the adjective *bello*, not
# *ben* (bene) + *il*, and *nulla* is one pronoun, not *nu* + *la*. Their
# written form stays one word with the reviewed lemma, UPOS and morphology. The
# dependency is the analyzer's own on the fragment whose UPOS matches the
# merged word, except where no fragment carries that class (*bel*); then the
# entry names the relation and the head stays the first fragment's.
ITALIAN_SPURIOUS_SPLITS: dict[str, tuple[str, str, str, str | None]] = {
    "bel": ("bello", "ADJ", "Gender=Masc|Number=Sing", "amod"),
    "nulla": ("nulla", "PRON", "Gender=Masc|Number=Sing|PronType=Ind", None),
}
# Every reviewed Italian clitic-on-verb written form (#3882 evidence). A
# Multiword split the analyzer makes is accepted only for one of these or for a
# contraction; an unreviewed split is rebuilt as one word, because the analyzer
# cannot be trusted to have found a real boundary.
ITALIAN_CLITIC_CLUSTERS = frozenset(
    {
        "mangiarlo",
        "dandoglielo",
        "dimmi",
        "fallo",
        "alzati",
        "dillo",
        "fammi",
        "dirtelo",
        "fidarti",
        "prendertela",
        "prendersela",
        "farcela",
        "cavarsela",
        "avercela",
        "sentirsela",
        "metterci",
        "volerci",
        "entrarci",
        "starci",
        "prepararti",
        "lasciarla",
        "andarsene",
        "aprirlo",
        "mettilo",
        "lasciala",
        "smettila",
        "dimostramelo",
        "lamentarsi",
        "prendermi",
        "pensarci",
        "dirgli",
        "ferendosi",
    }
)
# The clitic chains that make a written form a clitic host, longest first so a
# double cluster (*dandoglielo*) is removed before its last pronoun (*lo*).
ITALIAN_CLITIC_CHAINS = (
    "glielo",
    "gliela",
    "glieli",
    "gliele",
    "gliene",
    "gliel'",
    "melo",
    "mela",
    "meli",
    "mele",
    "mene",
    "telo",
    "tela",
    "teli",
    "tele",
    "tene",
    "celo",
    "cela",
    "celi",
    "cele",
    "cene",
    "selo",
    "sela",
    "seli",
    "sele",
    "sene",
    "gli",
    "mi",
    "ti",
    "si",
    "ci",
    "vi",
    "lo",
    "la",
    "li",
    "le",
    "ne",
)
# The closed imperative table. A truncation keeps its apostrophe (*di'*, *fa'*,
# *da'*, *sta'*, *va'*) so a bare preposition *di*/*da* is never a verb. The
# doubled-clitic imperatives (*dimmi*, *fallo*, *fammi*, *dillo*) are reviewed
# whole forms: the analyzer's lemma for them is a real word (*fallo* NOUN,
# *alzato* NOUN) or a different POS (*Fammi* AUX), so the clitic suffix alone
# cannot decide.
ITALIAN_IMPERATIVE_CLITICS = {
    "di'": "dire",
    "fa'": "fare",
    "da'": "dare",
    "sta'": "stare",
    "va'": "andare",
    "dimmi": "dire",
    "dillo": "dire",
    "dille": "dire",
    "fammi": "fare",
    "fallo": "fare",
    "falle": "fare",
    "dammi": "dare",
    "dallo": "dare",
    "dalla": "dare",
    "dalli": "dare",
    "dalle": "dare",
    "alzati": "alzare",
    "mettilo": "mettere",
}
# An imperative ending in -a is the regular 2sg form of an -are verb; one ending
# in -i is the 2sg imperative of an -ere or -ire verb. A gerund keeps its
# conjugation (*dando* -> *dare*, *ferendo* -> *ferire*). Each candidate must be
# in the committed Italian Study frequency table (ADR 0160), so an invented stem
# never becomes a word.
ITALIAN_IMPERATIVE_ENDINGS = ("are", "ere", "ire")
# The closed list of inherently pronominal Italian verbs (ADR 0186 section 3),
# keyed by the analyzer's base lemma and mapped to the *-si* headword a
# dictionary cites. Each entry's dictionary evidence — the headword's glosses
# and the base verb's contrasting or absent sense — is committed beside this
# module in italian_pronominal_headwords.json, and
# test_italian_pronominal_headword_evidence_covers_the_closed_list keeps the two
# in step. Every headword is in the committed Italian Study frequency table
# (ADR 0160). The recovery reads a reflexive clitic surface, never the clitic
# lemma.
ITALIAN_PRONOMINAL_HEADWORDS = {
    "accorgere": "accorgersi",
    "arrabbiare": "arrabbiarsi",
    "fidare": "fidarsi",
    "lamentare": "lamentarsi",
    "pentire": "pentirsi",
    "vergognare": "vergognarsi",
}
# The clitic pronoun surfaces an Italian verb can take, apostrophe folded. The
# reader matches the written surface, because an elided clitic's analyzer lemma
# flips between *lo* and *il* with the apostrophe form (*l'*), while the surface
# stays stable. The elided forms (*m'*, *t'*, *s'*, *c'*, *v'*) are included.
ITALIAN_CLITIC_SURFACES = frozenset(
    {
        "mi",
        "ti",
        "si",
        "ci",
        "vi",
        "me",
        "te",
        "se",
        "ce",
        "ve",
        "lo",
        "la",
        "li",
        "le",
        "gli",
        "ne",
        "l'",
        "c'",
        "m'",
        "t'",
        "s'",
        "v'",
    }
)
# The surfaces that can mark a reflexive verb (ADR 0186 section 3), the elided
# forms included.
ITALIAN_REFLEXIVE_CLITICS = frozenset(
    {"mi", "ti", "si", "ci", "vi", "me", "te", "se", "ce", "ve", "m'", "t'", "s'", "c'", "v'"}
)
# The reflexive forms that only mark a verb when another clitic follows them
# (*me la*, *te ne*, *se lo*, *ce l'*): alone they are an object or oblique.
ITALIAN_CLUSTER_REFLEXIVES = frozenset({"me", "te", "se", "ce", "ve"})


def _italian_study_frequency_path() -> Path:
    """Return the committed Italian Study frequency table, repo copy first."""
    repository = (
        Path(__file__).resolve().parents[3] / "internal" / "domain" / "studyfrequency" / "it.txt"
    )
    container = Path("/src/internal/domain/studyfrequency/it.txt")
    return repository if repository.is_file() else container


@cache
def italian_study_frequency() -> dict[str, float]:
    """Load the committed Italian Study frequency table as form to Zipf score.

    The table is the Study gate's source of truth and the only lexicon a
    clitic-host recovery may consult; an invented lemma absent from it is
    rejected, so recovery never adds a word the learner could not study.
    """
    with _italian_study_frequency_path().open(encoding="utf-8") as source:
        table = {}
        for line in source:
            form, separator, zipf = line.partition("\t")
            if separator and form:
                table[form] = float(zipf)
    if not table:
        raise ValueError("the Italian Study frequency table is empty")
    return table


def _italian_lemma_exceptions_path() -> Path:
    """Return the reviewed Italian lemma-exception table beside the package."""
    return Path(__file__).resolve().parents[2] / "italian_lemma_exceptions.json"


# The Universal POS tags an exception key may name. A key outside this closed
# set is malformed: the producer compares UPOS verbatim, and the corpus records
# the analyzer's own tag.
ITALIAN_LEMMA_EXCEPTION_UPOS = frozenset(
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


def load_italian_lemma_exceptions(
    path: Path | None = None,
) -> dict[tuple[str, str], str]:
    """Load and validate the reviewed Italian lemma-exception table.

    The table repairs an analyzer lemma error on a correctly tokenized word,
    keyed by the cleaned surface and its UPOS. A malformed record or an
    override target absent from the committed Study frequency table is an
    error, so an exception can only name a word the learner could study.
    """
    with (path or _italian_lemma_exceptions_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    records = document.get("exceptions") if isinstance(document, dict) else None
    if not isinstance(records, list) or not records:
        raise ValueError("the Italian lemma-exception table has no exceptions")
    frequency = italian_study_frequency()
    exceptions: dict[tuple[str, str], str] = {}
    for record in records:
        if not isinstance(record, dict):
            raise ValueError(f"malformed Italian lemma exception: {record!r}")
        surface = record.get("surface")
        upos = record.get("upos")
        lemma = record.get("lemma")
        if (
            not isinstance(surface, str)
            or not surface
            or surface != surface.strip()
            or not isinstance(upos, str)
            or upos not in ITALIAN_LEMMA_EXCEPTION_UPOS
            or not isinstance(lemma, str)
            or not lemma
            or lemma != lemma.strip()
        ):
            raise ValueError(f"malformed Italian lemma exception: {record!r}")
        key = (surface.casefold(), upos)
        if key in exceptions:
            raise ValueError(f"duplicate Italian lemma exception {key!r}")
        if lemma not in frequency:
            raise ValueError(
                f"Italian lemma exception {surface!r} -> {lemma!r} "
                "is not in the Study frequency table"
            )
        exceptions[key] = lemma
    return exceptions


ITALIAN_LEMMA_EXCEPTIONS = load_italian_lemma_exceptions()


# The Universal POS tags a Greek lemma-repair record may name. The producer
# compares UPOS verbatim, so a key outside this closed set is malformed.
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


def _greek_lemma_repair_key(value: str) -> str:
    """Return the Greek key the committed lemma-repair table is written in."""
    return " ".join(unicodedata.normalize("NFC", value.strip()).casefold().split())


def _greek_lemma_repair_path() -> Path:
    """Return the dictionary-derived lemma-repair table beside the package."""
    return Path(__file__).resolve().parents[2] / "greek_lemma_repair.json"


@dataclass(frozen=True)
class GreekLemmaRepair:
    """The committed Greek form-to-headword table and its headword evidence."""

    forms: dict[tuple[str, str], tuple[str, str]]
    headwords: frozenset[tuple[str, str]]
    headword_lemmas: frozenset[str]
    surface_headwords: dict[str, str]
    unique_forms: dict[str, tuple[str, str] | None]


def _greek_repair_key(record: dict, *, upos_closed: frozenset[str]) -> tuple[str, str]:
    """Validate one lemma/UPOS pair in a grouped table and return its key."""
    lemma = record.get("lemma")
    upos = record.get("upos")
    if not isinstance(lemma, str) or not lemma or lemma != lemma.strip():
        raise ValueError(f"malformed Greek lemma-repair record: {record!r}")
    if lemma != _greek_lemma_repair_key(lemma) or not isinstance(upos, str):
        raise ValueError(f"malformed Greek lemma-repair record: {record!r}")
    if upos not in upos_closed:
        raise ValueError(f"malformed Greek lemma-repair record: {record!r}")
    return lemma, upos


def _greek_grouped_rows(document: dict, name: str) -> dict[str, list[str]]:
    """Read and validate one grouped UPOS-to-lemmas object."""
    groups = document.get(name)
    if not isinstance(groups, dict) or not groups:
        raise ValueError(f"the Greek lemma-repair table has no {name}")
    for upos, lemmas in groups.items():
        if upos not in GREEK_LEMMA_REPAIR_UPOS:
            raise ValueError(f"malformed Greek lemma-repair UPOS: {upos!r}")
        if not isinstance(lemmas, list) or not lemmas:
            raise ValueError(f"the Greek lemma-repair {upos} {name} are empty")
        seen: set[str] = set()
        for lemma in lemmas:
            if (
                not isinstance(lemma, str)
                or not lemma
                or lemma != lemma.strip()
                or lemma != _greek_lemma_repair_key(lemma)
                or lemma in seen
            ):
                raise ValueError(f"malformed Greek lemma-repair {name} entry: {lemma!r}")
            seen.add(lemma)
    return groups


def _greek_form_record(
    record: dict, headwords: frozenset[tuple[str, str]]
) -> tuple[tuple[str, str], tuple[str, str]]:
    """Validate one form record and return its key and target."""
    if not isinstance(record, dict):
        raise ValueError(f"malformed Greek lemma-repair form: {record!r}")
    form = record.get("form")
    if not isinstance(form, str) or not form or form != _greek_lemma_repair_key(form):
        raise ValueError(f"malformed Greek lemma-repair form: {record!r}")
    target = _greek_repair_key(record, upos_closed=GREEK_LEMMA_REPAIR_UPOS)
    if target not in headwords:
        raise ValueError(f"Greek lemma-repair form {form!r} targets non-headword {target!r}")
    return (form, target[1]), target


def load_greek_lemma_repair(path: Path | None = None) -> GreekLemmaRepair:
    """Load and validate the committed Greek form-to-headword lemma repair.

    The table maps an inflected form and its Universal POS to the unique
    Dictionary headword of the same POS, generated from the index's form-of and
    alt-of senses. The loader rejects a malformed record, a duplicate key and a
    target that is not one of the table's own headword rows; the dictionary
    evidence behind an entry is checked when the table is generated.
    """
    with (path or _greek_lemma_repair_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    if not isinstance(document, dict) or document.get("version") != 1:
        raise ValueError("the Greek lemma-repair table has no version 1")
    records = document.get("forms")
    if not isinstance(records, list) or not records:
        raise ValueError("the Greek lemma-repair table has no forms")
    headword_groups = _greek_grouped_rows(document, "headwords")
    surface_groups = _greek_grouped_rows(document, "surface_headwords")
    headwords = frozenset(
        (lemma, upos) for upos, lemmas in headword_groups.items() for lemma in lemmas
    )
    surface_headwords = {lemma: upos for upos, lemmas in surface_groups.items() for lemma in lemmas}
    forms: dict[tuple[str, str], tuple[str, str]] = {}
    by_form: dict[str, set[tuple[str, str]]] = {}
    for record in records:
        key, target = _greek_form_record(record, headwords)
        if key in forms:
            raise ValueError(f"duplicate Greek lemma-repair form {key!r}")
        forms[key] = target
        by_form.setdefault(key[0], set()).add(target)
    for lemma, upos in surface_headwords.items():
        if (lemma, upos) not in headwords:
            raise ValueError(f"Greek surface headword {lemma!r} is not a headword row")
    return GreekLemmaRepair(
        forms=forms,
        headwords=headwords,
        headword_lemmas=frozenset(lemma for lemma, _upos in headwords),
        surface_headwords=surface_headwords,
        unique_forms={
            form: (next(iter(targets)) if len(targets) == 1 else None)
            for form, targets in by_form.items()
        },
    )


GREEK_LEMMA_REPAIR = load_greek_lemma_repair()


# The Universal POS tags a Greek lemma-exception key or target may name. The
# producer compares UPOS verbatim, so a value outside this closed set is
# malformed; it is the same set the lemma-repair table uses.
GREEK_LEMMA_EXCEPTION_UPOS = GREEK_LEMMA_REPAIR_UPOS


def _greek_lemma_exception_path() -> Path:
    """Return the reviewed Greek lemma-exception table beside the package."""
    return Path(__file__).resolve().parents[2] / "greek_lemma_exceptions.json"


def _greek_morphology_key(morphology: dict[str, str]) -> tuple[tuple[str, str], ...]:
    """Return the exact analyzer FEATS a Greek exception key matches."""
    return tuple(sorted(morphology.items()))


def load_greek_lemma_exceptions(
    path: Path | None = None,
) -> dict[tuple[str, str, tuple[tuple[str, str], ...]], tuple[str, str]]:
    """Load and validate the reviewed Greek lemma-exception table.

    The table repairs an analyzer lemma error the dictionary-derived form table
    cannot see, keyed by the surface, the analyzer's UPOS and its exact
    morphology. A malformed record, an out-of-set UPOS or a duplicate key is an
    error. The target must be a Dictionary index headword; that is checked when
    the reviewed table is built, because the producer has no dictionary at
    analysis time.
    """
    with (path or _greek_lemma_exception_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    if not isinstance(document, dict) or document.get("version") != 1:
        raise ValueError("the Greek lemma-exception table has no version 1")
    records = document.get("exceptions")
    if not isinstance(records, list) or not records:
        raise ValueError("the Greek lemma-exception table has no exceptions")
    exceptions: dict[tuple[str, str, tuple[tuple[str, str], ...]], tuple[str, str]] = {}
    for record in records:
        if not isinstance(record, dict):
            raise ValueError(f"malformed Greek lemma exception: {record!r}")
        surface = record.get("surface")
        upos = record.get("upos")
        morphology = record.get("morphology")
        lemma = record.get("lemma")
        target_upos = record.get("target_upos", upos)
        if (
            not isinstance(surface, str)
            or not surface
            or surface != surface.strip()
            or not isinstance(upos, str)
            or upos not in GREEK_LEMMA_EXCEPTION_UPOS
            or not isinstance(morphology, dict)
            or any(
                not isinstance(key, str) or not key or not isinstance(value, str) or not value
                for key, value in morphology.items()
            )
            or not isinstance(lemma, str)
            or not lemma
            or lemma != lemma.strip()
            or not isinstance(target_upos, str)
            or target_upos not in GREEK_LEMMA_EXCEPTION_UPOS
        ):
            raise ValueError(f"malformed Greek lemma exception: {record!r}")
        key = (_greek_lemma_repair_key(surface), upos, _greek_morphology_key(morphology))
        if key in exceptions:
            raise ValueError(f"duplicate Greek lemma exception {key!r}")
        exceptions[key] = (lemma, target_upos)
    return exceptions


GREEK_LEMMA_EXCEPTIONS = load_greek_lemma_exceptions()


# French dialogue typography. Stanza's tokenizer splits a closing guillemet off
# the sentence it closes, sometimes emits an opening guillemet as its own
# sentence, splits a dialogue incise from the spoken sentence, and sometimes
# emits a leading dialogue dash as its own sentence. French introduces dialogue
# with a guillemet pair or with an em dash (U+2014), an en dash (U+2013) or a
# horizontal bar (U+2015). The producer rejoins these at the tokenizer boundary,
# before the syntactic processors run, so each representative sentence stays
# whole (ADR 0102). Tokens and source text are never rewritten.
FRENCH_OPENING_GUILLEMET = "«"
FRENCH_CLOSING_GUILLEMET = "»"
FRENCH_OPENING_GUILLEMETS = frozenset({FRENCH_OPENING_GUILLEMET})
FRENCH_CLOSING_GUILLEMETS = frozenset({FRENCH_CLOSING_GUILLEMET})
FRENCH_DIALOGUE_DASHES = frozenset({"—", "–", "―"})
FRENCH_INCISE_BOUNDARY = frozenset({"?", "!", "…", FRENCH_CLOSING_GUILLEMET})

# Italian reuses the French dialogue merge. It adds the typographic right double
# quote (U+201D) as a closer, and its tokenizer leaves the attribution dash at
# the start of the incise (``— Vieni? — chiese lui.``), so a lower-case word
# after a leading dash continues the sentence whose question it follows.
ITALIAN_CLOSING_DOUBLE_QUOTE = "\u201d"
ITALIAN_DIALOGUE_CLOSERS = frozenset({FRENCH_CLOSING_GUILLEMET, ITALIAN_CLOSING_DOUBLE_QUOTE})
ITALIAN_INCISE_BOUNDARY = frozenset(
    {"?", "!", "…", FRENCH_CLOSING_GUILLEMET, ITALIAN_CLOSING_DOUBLE_QUOTE}
)

# Italian dialogue and ellipsis typography. A word can arrive fused to a
# trailing ellipsis (``Era…``), which hides the word from the analyzer; the
# post-processor splits the ellipsis off as its own punctuation token.
ITALIAN_ELLIPSES = ("\u2026", "...")
# Italian title abbreviations never end a sentence, and their token carries the
# expanded title as its lemma (``Sig.`` → *signore*) so the identity is a word.
# The analyzer tags them PROPN, which keeps them out of vocabulary. *ecc.* ends a
# sentence only when a capital opens the next one. The pieces of *p. es.* are not
# words: they take UPOS X, which eligibility excludes.
ITALIAN_TITLE_ABBREVIATIONS = {
    "sig": "signore",
    "sigg": "signore",
    "dott": "dottore",
    "prof": "professore",
    "avv": "avvocato",
    "s": "santo",
}
ITALIAN_ECCETERA_ABBREVIATION = "ecc"

# Greek reuses the French dialogue merge. Greek dialogue is closed by a
# guillemet, and a spoken question or exclamation is followed by a lower-case
# attribution without a dash (``— Θα έρθεις μαζί μας; ρώτησε η Ελένη.``), so the
# Greek question mark (U+003B or U+037E), ``!``, ``?`` and a closing guillemet
# end the spoken sentence but a lower-case attribution continues it. A quoted
# sentence introduced by a colon belongs to its introduction, and a lone closing
# guillemet closes the sentence before it.
GREEK_INCISE_BOUNDARY = frozenset({";", "\u037e", "!", "?", FRENCH_CLOSING_GUILLEMET})
GREEK_DIALOGUE_CLOSERS = frozenset({FRENCH_CLOSING_GUILLEMET})
GREEK_QUOTE_INTRODUCTION = ":"

# German writes an ordinal as digits or a Roman numeral followed by a period.
# Stanza's tokenizer keeps ``14.`` as one token but may still end the sentence
# after it when a capitalised noun follows (``des 14. | Jahrhunderts``). The
# producer rejoins such a split when the next sentence starts with a lower-case
# word, a month name, or a noun that routinely follows an ordinal. Inside running
# text the tokenizer instead splits the period off (``des 14 | . | Jahrhunderts``),
# just as it does for a sentence that really ends on a number (``Es waren 14 .``).
# That split form is merged only when an article or an article-bearing
# preposition stands before the number, because no German sentence ends on
# ``des 14.``; ``bis 1918. Mai war …`` and ``im Jahr 1348. Jahrhunderte …`` stay
# split.
GERMAN_ORDINAL_TOKEN = re.compile(r"^(?:\d+|[IVXLCDM]+)\.$")
GERMAN_ORDINAL_NUMBER = re.compile(r"^(?:\d+|[IVXLCDM]+)$")
GERMAN_ORDINAL_DETERMINERS = frozenset(
    {
        "der",
        "des",
        "dem",
        "den",
        "die",
        "das",
        "am",
        "im",
        "vom",
        "zum",
        "zur",
        "beim",
        "ins",
        "ans",
        "aufs",
    }
)
GERMAN_ORDINAL_FOLLOWERS = (
    "januar",
    "jänner",
    "februar",
    "märz",
    "april",
    "mai",
    "juni",
    "juli",
    "august",
    "september",
    "oktober",
    "november",
    "dezember",
    "jahrhundert",
    "jahrtausend",
    "jahr",
    "jahrestag",
    "mal",
    "weltkrieg",
    "klasse",
    "auflage",
    "platz",
    "stock",
    "geburtstag",
    "kapitel",
    "band",
    "akt",
    "satz",
    "symphonie",
    "sinfonie",
)

logger = logging.getLogger(__name__)


def load_german_normalization_policy() -> dict[str, dict[str, str]]:
    """Load the same reviewed policy consumed by the Go runtime and index."""
    repository_policy = (
        Path(__file__).resolve().parents[3]
        / "internal"
        / "canonicalization"
        / "german_post1996.json"
    )
    container_policy = Path("/src/internal/canonicalization/german_post1996.json")
    policy_path = repository_policy if repository_policy.exists() else container_policy
    with policy_path.open(encoding="utf-8") as source:
        return json.load(source)


GERMAN_NORMALIZATION_POLICY = load_german_normalization_policy()
GERMAN_POST_1996_EQUIVALENCES = {
    **GERMAN_NORMALIZATION_POLICY["equivalences"],
    **GERMAN_NORMALIZATION_POLICY.get("v6_equivalences", {}),
}

# Circumpositions: the closing particle of `opener ... closer` is half of a
# preposition phrase, not the particle of a separable verb (ADR 0183).
GERMAN_CIRCUMPOSITIONS = frozenset(
    {
        ("von", "her"),
        ("aus", "heraus"),
        ("über", "hinweg"),
        ("in", "hinein"),
        ("um", "herum"),
    }
)

# A particle Stanza tags ADJ after one of these verbs is a predicative
# adjective (*die Hände frei*), not a separable prefix.
GERMAN_COPULAR_VERBS = frozenset({"haben", "sein", "werden", "bleiben"})


# Keep this closed: the dependency relation alone is not sufficient to
# distinguish separable particles from free adverbs and homographs.
GERMAN_SEPARABLE_PREFIXES = frozenset(
    {
        "ab",
        "an",
        "auf",
        "aus",
        "auseinander",
        "bei",
        "durch",
        "ein",
        "empor",
        "entgegen",
        "fest",
        "fort",
        "frei",
        "gegen",
        "her",
        "herab",
        "herauf",
        "heraus",
        "herein",
        "herum",
        "herunter",
        "hin",
        "hinab",
        "hinauf",
        "hinaus",
        "hinein",
        "hinweg",
        "hinunter",
        "hinzu",
        "hinter",
        "heim",
        "los",
        "mit",
        "nach",
        "nieder",
        "über",
        "um",
        "umhin",
        "unter",
        "vor",
        "voran",
        "vorbei",
        "voraus",
        "vorüber",
        "weg",
        "weiter",
        "wieder",
        "zu",
        "zurück",
        "zusammen",
    }
)

# Explicit, reviewed evidence for separable verbs whose particle Stanza attaches
# as an adverb (ADV/advmod) instead of compound:prt. A pair enters this table
# only when the combined form is an attested dictionary headword, so a free
# adverb that happens to follow a verb is never reattached. Keys are the
# particle surface and the verb's base canonical lemma; values are the combined
# canonical lemma. Sources: Duden, "fernsehen" (trennbar), reviewed 2026-10-29;
# Duden, "umhinkommen" and "umhinkönnen" (trennbar), reviewed 2026-12-08.
GERMAN_ADVMOD_SEPARABLE_VERBS: dict[tuple[str, str], str] = {
    ("fern", "sehen"): "fernsehen",
    ("umhin", "kommen"): "umhinkommen",
    ("umhin", "können"): "umhinkönnen",
}


class GermanNounReading(NamedTuple):
    """One case-and-number reading a noun form can carry."""

    case: str
    number: str


class GermanDeterminerReading(NamedTuple):
    """One case, number and gender reading a determiner can carry."""

    case: str
    number: str
    gender: str | None


@dataclass(frozen=True)
class GermanAdjectivalNounCollision:
    """One reviewed noun that collides with an Adjectival noun (ADR 0172)."""

    gender: str
    adjectival_lemma: str
    forms: dict[str, frozenset[GermanNounReading]]


# Explicit, reviewed collisions between an ordinary noun and an Adjectival noun
# (ADR 0172). A row holds the noun's gender, every inflected form with its case
# and number, and the Adjectival noun's weak canonical lemma. The table is
# reviewed data, not an ending rule: every row is a code change and a review.
#
# The proposals came from the pinned Kaikki dump (source_sha256
# 3a5feb5c03181cfaf49bb615618e7342cf42c6c40df836bc4476270b59517887) through
# nlp/scripts/propose_german_adjectival_noun_collisions.py, reviewed 2026-12-09.
# That run proposed 19 candidates; only the rows below are accepted. The rest
# were reviewed and left out pending precision evidence from a hand-labelled
# sample (ADR 0172 decision 7). That includes gut: the dump proposes it through
# a masculine Guter, but its common Adjectival noun is the abstract neuter
# das Gute, which ADR 0172 leaves out of the first table. Sources: Kaikki,
# "Arm" and "Reich", reviewed 2026-12-09.
GERMAN_ADJECTIVAL_NOUN_COLLISIONS: dict[str, GermanAdjectivalNounCollision] = {
    "arm": GermanAdjectivalNounCollision(
        gender="masc",
        adjectival_lemma="arme",
        forms={
            "arm": frozenset(
                {
                    GermanNounReading("nominative", "singular"),
                    GermanNounReading("dative", "singular"),
                    GermanNounReading("accusative", "singular"),
                }
            ),
            "arme": frozenset(
                {
                    GermanNounReading("nominative", "plural"),
                    GermanNounReading("genitive", "plural"),
                    GermanNounReading("dative", "singular"),
                    GermanNounReading("accusative", "plural"),
                }
            ),
            "armes": frozenset({GermanNounReading("genitive", "singular")}),
            "arms": frozenset({GermanNounReading("genitive", "singular")}),
            "armen": frozenset({GermanNounReading("dative", "plural")}),
        },
    ),
    "reich": GermanAdjectivalNounCollision(
        gender="neut",
        adjectival_lemma="reiche",
        forms={
            "reich": frozenset(
                {
                    GermanNounReading("nominative", "singular"),
                    GermanNounReading("dative", "singular"),
                    GermanNounReading("accusative", "singular"),
                }
            ),
            "reiche": frozenset(
                {
                    GermanNounReading("nominative", "plural"),
                    GermanNounReading("genitive", "plural"),
                    GermanNounReading("dative", "singular"),
                    GermanNounReading("accusative", "plural"),
                }
            ),
            "reiches": frozenset({GermanNounReading("genitive", "singular")}),
            "reichs": frozenset({GermanNounReading("genitive", "singular")}),
            "reichen": frozenset({GermanNounReading("dative", "plural")}),
        },
    ),
}

# German spells case, number and gender into the article, so the determiner
# before a noun narrows which readings of a surface are possible. Each entry
# lists the readings its surface can carry, with None gender for a plural,
# where the article does not distinguish gender.
GERMAN_DETERMINER_READINGS: dict[str, frozenset[GermanDeterminerReading]] = {
    "der": frozenset(
        {
            GermanDeterminerReading("nominative", "singular", "masc"),
            GermanDeterminerReading("genitive", "singular", "fem"),
            GermanDeterminerReading("dative", "singular", "fem"),
            GermanDeterminerReading("genitive", "plural", None),
        }
    ),
    "die": frozenset(
        {
            GermanDeterminerReading("nominative", "singular", "fem"),
            GermanDeterminerReading("accusative", "singular", "fem"),
            GermanDeterminerReading("nominative", "plural", None),
            GermanDeterminerReading("accusative", "plural", None),
        }
    ),
    "das": frozenset(
        {
            GermanDeterminerReading("nominative", "singular", "neut"),
            GermanDeterminerReading("accusative", "singular", "neut"),
        }
    ),
    "des": frozenset(
        {
            GermanDeterminerReading("genitive", "singular", "masc"),
            GermanDeterminerReading("genitive", "singular", "neut"),
        }
    ),
    "dem": frozenset(
        {
            GermanDeterminerReading("dative", "singular", "masc"),
            GermanDeterminerReading("dative", "singular", "neut"),
        }
    ),
    "den": frozenset(
        {
            GermanDeterminerReading("accusative", "singular", "masc"),
            GermanDeterminerReading("dative", "plural", None),
        }
    ),
    "ein": frozenset(
        {
            GermanDeterminerReading("nominative", "singular", "masc"),
            GermanDeterminerReading("nominative", "singular", "neut"),
            GermanDeterminerReading("accusative", "singular", "masc"),
            GermanDeterminerReading("accusative", "singular", "neut"),
        }
    ),
    "eine": frozenset(
        {
            GermanDeterminerReading("nominative", "singular", "fem"),
            GermanDeterminerReading("accusative", "singular", "fem"),
        }
    ),
    "eines": frozenset(
        {
            GermanDeterminerReading("genitive", "singular", "masc"),
            GermanDeterminerReading("genitive", "singular", "neut"),
        }
    ),
    "einem": frozenset(
        {
            GermanDeterminerReading("dative", "singular", "masc"),
            GermanDeterminerReading("dative", "singular", "neut"),
        }
    ),
    "einen": frozenset({GermanDeterminerReading("accusative", "singular", "masc")}),
    "einer": frozenset(
        {
            GermanDeterminerReading("genitive", "singular", "fem"),
            GermanDeterminerReading("dative", "singular", "fem"),
        }
    ),
}


def _adjectival_noun_forms(adjectival_lemma: str) -> frozenset[str]:
    """Return the weak and strong forms of an Adjectival noun's lemma."""
    stem = adjectival_lemma.removesuffix("e")
    return frozenset(stem + ending for ending in ("e", "en", "er", "em", "es"))


def _determiner_allows(determiner: Any, reading: GermanNounReading, gender: str) -> bool:
    """Return whether the determiner can carry the noun reading.

    A determiner outside the reviewed table keeps every reading, so an
    unfamiliar article never moves a token.
    """
    determiner_readings = GERMAN_DETERMINER_READINGS.get(determiner.surface.casefold())
    if determiner_readings is None:
        return True
    return any(
        candidate.case == reading.case
        and candidate.number == reading.number
        and (reading.number == "plural" or candidate.gender == gender)
        for candidate in determiner_readings
    )


def recovered_adjectival_noun_lemma(tokens: list[Any], token_ordinal: int) -> str | None:
    """Return the Adjectival noun lemma for a token the reviewed table decides.

    A token moves only when its surface and the determiner before it rule out
    every reading as the colliding noun and the surface is a weak or strong form
    of the Adjectival noun. The table, not an ending rule, decides; an
    undecidable token keeps the analyzer's lemma. A German noun is capitalized,
    so a lowercase word the analyzer tagged NOUN is an attributive adjective
    whose noun is elided (``die armen [Dörfer]``), not the Adjectival noun.
    """
    token = tokens[token_ordinal]
    if token.pos != "NOUN" or not token.surface[:1].isupper():
        return None
    collision = GERMAN_ADJECTIVAL_NOUN_COLLISIONS.get(token.canonical_lemma)
    if collision is None:
        return None
    readings = collision.forms.get(token.surface.casefold(), frozenset())
    if token_ordinal and tokens[token_ordinal - 1].pos == "DET":
        determiner = tokens[token_ordinal - 1]
        readings = frozenset(
            reading
            for reading in readings
            if _determiner_allows(determiner, reading, collision.gender)
        )
    if readings:
        return None
    if token.surface.casefold() not in _adjectival_noun_forms(collision.adjectival_lemma):
        return None
    return collision.adjectival_lemma


def _particle_split_from_verb(tokens: list[Any], particle_ordinal: int, verb_ordinal: int) -> bool:
    """Report a particle that precedes its verb across a conjunction or punctuation.

    A particle before its verb with a coordinating conjunction, subordinator or
    punctuation between them (*durch und rief*) belongs to an earlier verb, so
    Stanza's head is an attachment error.
    """
    if particle_ordinal > verb_ordinal:
        return False
    return any(
        token.pos in {"CCONJ", "SCONJ", "PUNCT"}
        for token in tokens[particle_ordinal + 1 : verb_ordinal]
    )


def recovered_advmod_particles(
    tokens: list[Any], verb_ordinal: int, base_lemma: str
) -> list[tuple[Any, str]]:
    """Return reviewed ADV/advmod particles for one verb and their full lemmas.

    A recoverable particle follows its head verb, has no dependents of its own,
    and is tagged ADV/advmod. The explicit evidence table decides whether the
    pair is a separable verb, so a true adverb such as *fern* in *fern der
    Stadt* keeps the base lemma. The caller supplies the verb's base canonical
    lemma because a reattached verb no longer carries it.
    """
    with_dependents = {token.head for token in tokens}
    recovered: list[tuple[Any, str]] = []
    for token_ordinal, token in enumerate(tokens):
        if token.head != verb_ordinal or token.dependency != "advmod" or token.pos != "ADV":
            continue
        if token_ordinal <= verb_ordinal or token_ordinal in with_dependents:
            continue
        full_lemma = GERMAN_ADVMOD_SEPARABLE_VERBS.get((token.surface.casefold(), base_lemma))
        if full_lemma is not None:
            recovered.append((token, full_lemma))
    return recovered


def _dialogue_token_text(token: TokenizerToken) -> str:
    """Return a Stanza tokenizer token's text, unwrapping a multiword token."""
    if isinstance(token, tuple):
        return str(token[0])
    return str(token)


def _dialogue_begins_lowercase(token: TokenizerToken) -> bool:
    text = _dialogue_token_text(token)
    return bool(text) and text[0].islower()


def _is_lone_dialogue_marker(token: TokenizerToken, markers: frozenset[str]) -> bool:
    """Detect a marker token alone, optionally with attached spacing.

    A no-break space (U+00A0) or narrow no-break space (U+202F) sometimes stays
    attached to a marker token when it follows it; an ordinary space is handled
    the same way.
    """
    text = _dialogue_token_text(token)
    return bool(text) and text[0] in markers and not text[1:].strip()


def _is_dialogue_dash(token: TokenizerToken) -> bool:
    """Detect a dialogue dash, alone or with an attached no-break space.

    French and Italian mark dialogue with an em dash, an en dash or a horizontal
    bar.
    """
    return _is_lone_dialogue_marker(token, FRENCH_DIALOGUE_DASHES)


def _is_opening_guillemet(token: TokenizerToken) -> bool:
    """Detect an opening guillemet emitted as its own sentence.

    Stanza sometimes emits ``«`` as a sentence of its own. The guillemet belongs
    to the sentence it opens, not to the preceding one.
    """
    return _is_lone_dialogue_marker(token, FRENCH_OPENING_GUILLEMETS)


def _continues_dialogue_incise(
    previous: list[TokenizerToken],
    current: list[TokenizerToken],
    boundaries: frozenset[str],
    *,
    allow_leading_dash: bool,
) -> bool:
    """Detect a dialogue incise split from the spoken sentence.

    French leaves the incise dash on the spoken sentence (``demanda-t-il``).
    Italian's tokenizer instead starts the incise with a dash (``— chiese lui``),
    so a lower-case word after that dash continues the preceding sentence; a
    capital after the dash opens a new one.
    """
    if not previous or not current:
        return False
    if _dialogue_token_text(previous[-1]) not in boundaries:
        return False
    if allow_leading_dash and _is_dialogue_dash(current[0]):
        return len(current) > 1 and _dialogue_begins_lowercase(current[1])
    return _dialogue_begins_lowercase(current[0])


def _rejoin_leading_dialogue_markers(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin leading dialogue markers emitted as their own sentence.

    A leading dialogue dash or opening guillemet belongs to the sentence that
    follows it.
    """
    rejoined: list[list[TokenizerToken]] = []
    index = 0
    while index < len(sentences):
        tokens = list(sentences[index])
        if (
            tokens
            and all(_is_dialogue_dash(token) or _is_opening_guillemet(token) for token in tokens)
            and index + 1 < len(sentences)
        ):
            rejoined.append(tokens + list(sentences[index + 1]))
            index += 2
            continue
        rejoined.append(tokens)
        index += 1
    return rejoined


def _merge_dialogue_sentences(
    sentences: list[list[TokenizerToken]],
    *,
    closing_quotes: frozenset[str],
    incise_boundaries: frozenset[str],
    incise_after_leading_dash: bool,
) -> list[list[TokenizerToken]]:
    """Rejoin dialogue sentences that Stanza's tokenizer splits.

    The machinery is shared by French, Italian and Greek; ``closing_quotes``
    and ``incise_after_leading_dash`` carry the differences in their
    typography.
    """
    merged: list[list[TokenizerToken]] = []
    for tokens in _rejoin_leading_dialogue_markers(sentences):
        leading_closers = 0
        while (
            leading_closers < len(tokens)
            and _dialogue_token_text(tokens[leading_closers]) in closing_quotes
        ):
            leading_closers += 1
        if not merged:
            merged.append(tokens)
            continue
        if leading_closers:
            remainder = tokens[leading_closers:]
            # A close that stands alone, or one followed by a lower-case
            # continuation such as ``» demanda-t-il.``, closes the previous
            # sentence. A close followed by a capital opens the next one.
            if not remainder or _dialogue_begins_lowercase(remainder[0]):
                merged[-1].extend(tokens)
            else:
                merged[-1].extend(tokens[:leading_closers])
                merged.append(remainder)
            continue
        if _continues_dialogue_incise(
            merged[-1],
            tokens,
            incise_boundaries,
            allow_leading_dash=incise_after_leading_dash,
        ):
            merged[-1].extend(tokens)
            continue
        merged.append(tokens)
    return merged


def merge_french_dialogue_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin French dialogue sentences that Stanza's tokenizer splits.

    Stanza splits a closing guillemet off the sentence it closes, sometimes
    emits an opening guillemet as its own sentence, splits a dialogue dash
    incise such as ``demanda-t-il`` from the spoken sentence, and sometimes
    emits a leading dialogue dash (an em dash, en dash or horizontal bar) as
    its own sentence. Rejoining them here, at the tokenizer boundary, keeps
    each representative sentence whole and leaves the downstream processors to
    analyze one complete sentence.
    """
    return _merge_dialogue_sentences(
        sentences,
        closing_quotes=FRENCH_CLOSING_GUILLEMETS,
        incise_boundaries=FRENCH_INCISE_BOUNDARY,
        incise_after_leading_dash=False,
    )


def merge_italian_dialogue_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin Italian dialogue sentences that Stanza's tokenizer splits.

    Italian dialogue is closed by a guillemet or the typographic right double
    quote, and its tokenizer leaves the attribution dash at the start of the
    incise (``— Vieni? — chiese lui.``). A lone leading em or en dash joins the
    line it opens. Rejoining here, at the tokenizer boundary, keeps each
    representative sentence whole.
    """
    return _merge_dialogue_sentences(
        sentences,
        closing_quotes=ITALIAN_DIALOGUE_CLOSERS,
        incise_boundaries=ITALIAN_INCISE_BOUNDARY,
        incise_after_leading_dash=True,
    )


def split_italian_ellipsis_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Split a trailing ellipsis fused to an Italian word into its own token.

    Stanza's tokenizer sometimes emits a word and its trailing ellipsis as one
    token (``Era…``), so the downstream processors analyze the combined string
    and the word loses its lemma. Splitting the token here, at the tokenizer
    boundary, lets the word be tagged and lemmatized and keeps the ellipsis as
    punctuation. The source text and offsets are never rewritten: Stanza
    reassembles the document by searching for each token in the raw text, so
    both halves keep their true offsets. A standalone ellipsis, a
    punctuation-only token such as ``....``, and an ellipsis the tokenizer
    already emits separately mid-sentence, are left alone.
    """
    split_sentences: list[list[TokenizerToken]] = []
    for tokens in sentences:
        split_tokens: list[TokenizerToken] = []
        for token in tokens:
            # A Multiword token's written form is unwrapped by the dialogue
            # helpers; leave it whole so its expansion is not lost.
            if isinstance(token, tuple):
                split_tokens.append(token)
                continue
            split_tokens.extend(_split_fused_italian_ellipsis(token))
        split_sentences.append(split_tokens)
    return split_sentences


def _split_fused_italian_ellipsis(token: str) -> tuple[str, ...]:
    """Split ``token`` into a word and its trailing ellipsis, or keep it whole.

    Only a word fuses with an ellipsis: the part before the ellipsis must hold a
    letter or digit and must not itself end in a period or an ellipsis, so a
    punctuation-only token such as ``……`` or ``....`` is never split.
    """
    for ellipsis in ITALIAN_ELLIPSES:
        if not token.endswith(ellipsis):
            continue
        stem = token[: -len(ellipsis)]
        if any(character.isalnum() for character in stem) and stem[-1] not in ".\u2026":
            return (stem, ellipsis)
    return (token,)


def split_greek_ano_teleia_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Split a trailing ano teleia fused to a Greek word into its own token.

    Stanza's tokenizer sometimes emits a word and its trailing ano teleia
    (U+0387 or U+00B7) as one token (``δίνει·``), so the downstream processors
    analyze the combined string and the word loses its lemma. Splitting the
    token here, at the tokenizer boundary, lets the word be tagged and
    lemmatized and keeps the ano teleia as punctuation. The source text and
    offsets are never rewritten: Stanza reassembles the document by searching
    for each token in the raw text, so both halves keep their true offsets. A
    standalone ano teleia, a word-internal middle dot, and an ano teleia the
    tokenizer already emits separately are left alone. ``merge_greek_sentences``
    runs this split before the sentence merges.
    """
    return _split_greek_ano_teleia_sentences_with_marks(sentences)[0]


def _split_greek_ano_teleia_sentences_with_marks(
    sentences: list[list[TokenizerToken]],
) -> tuple[list[list[TokenizerToken]], list[bool]]:
    """Split the fused marks and report, per flattened token, which are new.

    The flags follow the flattened post-split token order; ``merge_greek_sentences``
    turns them into per-sentence indices after the sentence merges, which only
    concatenate token lists.
    """
    split_sentences: list[list[TokenizerToken]] = []
    split_flags: list[bool] = []
    for tokens in sentences:
        split_tokens: list[TokenizerToken] = []
        for token in tokens:
            # A Multiword token's written form is unwrapped by the dialogue
            # helpers; leave it whole so its expansion is not lost.
            if isinstance(token, tuple):
                split_tokens.append(token)
                split_flags.append(False)
                continue
            parts = _split_fused_greek_ano_teleia(token)
            split_tokens.extend(parts)
            split_flags.extend([False, True] if len(parts) == 2 else [False])
        split_sentences.append(split_tokens)
    return split_sentences, split_flags


def _split_fused_greek_ano_teleia(token: str) -> tuple[str, ...]:
    """Split ``token`` into a word and its trailing ano teleia, or keep it whole.

    Only a word fuses with an ano teleia: the part before it must hold a letter,
    so a punctuation-only token is never split, and a middle dot inside a word
    is not trailing and stays whole.
    """
    for ano_teleia in GREEK_ANO_TELEIA:
        if not token.endswith(ano_teleia):
            continue
        stem = token[: -len(ano_teleia)]
        if any(character.isalpha() for character in stem):
            return (stem, ano_teleia)
    return (token,)


def _italian_abbreviation_stem(token: TokenizerToken) -> str:
    """Return an abbreviation token's stem without its period, case-folded."""
    return _dialogue_token_text(token).strip().rstrip(".").casefold()


def _italian_trailing_abbreviation(tokens: list[TokenizerToken]) -> str | None:
    """Return the kind of abbreviation that ends a sentence, if one does.

    The tokenizer emits a title abbreviation's period as a separate token
    (``Sig`` ``.``), while *ecc.*, *p.* and *es.* may keep it attached.
    """
    if not tokens:
        return None
    last = _dialogue_token_text(tokens[-1]).strip()
    body_index = len(tokens) - 1
    if last == ".":
        body_index -= 1
    if body_index < 0 or (last != "." and not last.endswith(".")):
        return None
    stem = _italian_abbreviation_stem(tokens[body_index])
    if stem in ITALIAN_TITLE_ABBREVIATIONS:
        return "title"
    if stem == ITALIAN_ECCETERA_ABBREVIATION:
        return "eccetera"
    if stem == "es" and body_index >= 1:
        previous = body_index - 1
        if _dialogue_token_text(tokens[previous]).strip() == ".":
            previous -= 1
        if previous >= 0 and _italian_abbreviation_stem(tokens[previous]) == "p":
            return "example"
    return None


def _italian_trailing_period_stem(tokens: list[TokenizerToken]) -> str | None:
    """Return the stem of a sentence's last token when a period follows it.

    The analyzer either keeps the period on the abbreviation (*p.*, *es.*) or
    emits it as its own token (*p* ``.``).
    """
    if not tokens:
        return None
    last = _dialogue_token_text(tokens[-1]).strip()
    if last == ".":
        return _italian_abbreviation_stem(tokens[-2]) if len(tokens) >= 2 else None
    if last.endswith("."):
        return _italian_abbreviation_stem(tokens[-1])
    return None


def _italian_leading_period_stem(tokens: list[TokenizerToken]) -> str | None:
    """Return the stem of a sentence's first token when a period follows it."""
    if not tokens:
        return None
    first = _dialogue_token_text(tokens[0]).strip()
    if first != "." and first.endswith("."):
        return _italian_abbreviation_stem(tokens[0])
    if len(tokens) >= 2 and _dialogue_token_text(tokens[1]).strip() == ".":
        return _italian_abbreviation_stem(tokens[0])
    return None


def _italian_abbreviation_continues(
    previous: list[TokenizerToken], current: list[TokenizerToken]
) -> bool:
    """Detect a sentence cut after an Italian abbreviation.

    A title abbreviation never ends a sentence. *ecc.* continues only when the
    next sentence opens with a lower-case word; a sentence-final *ecc.* before a
    capital stays its own sentence. The two pieces of *p. es.* never end one,
    including a cut between *p.* and *es.* where the trailing sentence holds only
    the first piece.
    """
    kind = _italian_trailing_abbreviation(previous)
    if kind is None:
        return (
            _italian_trailing_period_stem(previous) == "p"
            and _italian_leading_period_stem(current) == "es"
        )
    if not current:
        return False
    if kind == "eccetera":
        return _dialogue_begins_lowercase(current[0])
    return True


def merge_italian_abbreviation_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin Italian sentences that Stanza's tokenizer cuts after an abbreviation.

    ``Il Sig. Ferri e il Dott. Galli arrivarono`` is split after each title
    because the following name starts with a capital, which looks like a
    sentence start. A sentence-final *ecc.* still ends a sentence when a capital
    opens the next one. Only sentence boundaries change; tokens are never fused.
    """
    merged: list[list[TokenizerToken]] = []
    for tokens in sentences:
        if merged and _italian_abbreviation_continues(merged[-1], tokens):
            merged[-1].extend(tokens)
        else:
            merged.append(list(tokens))
    return merged


def merge_italian_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Run every Italian tokenizer post-processor in pipeline order.

    Dialogue repair lands first, then abbreviation sentences are rejoined, and
    finally a fused ellipsis is split off; later Italian tokenizer repairs
    extend this function without changing its call site.
    """
    return split_italian_ellipsis_sentences(
        merge_italian_abbreviation_sentences(merge_italian_dialogue_sentences(sentences))
    )


def _greek_quoted_speech_continues(
    previous: list[TokenizerToken], current: list[TokenizerToken]
) -> bool:
    """Detect quoted speech split from the clause that introduces it.

    Greek introduces a quotation with a colon (``Μετά μου είπε: «…»``). When the
    tokenizer cuts after the colon, the opening guillemet still belongs to that
    sentence, whatever case the quotation opens with.
    """
    if not previous or not current:
        return False
    if _dialogue_token_text(previous[-1]).strip() != GREEK_QUOTE_INTRODUCTION:
        return False
    return _dialogue_token_text(current[0]).lstrip().startswith(FRENCH_OPENING_GUILLEMET)


def merge_greek_quoted_speech_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin Greek quoted speech that Stanza's tokenizer cuts after a colon."""
    merged: list[list[TokenizerToken]] = []
    for tokens in sentences:
        if merged and _greek_quoted_speech_continues(merged[-1], tokens):
            merged[-1].extend(tokens)
        else:
            merged.append(list(tokens))
    return merged


def merge_greek_dialogue_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin Greek dialogue sentences that Stanza's tokenizer splits.

    A question or exclamation plus a lower-case attribution stays one sentence,
    and a lone closing guillemet closes the sentence before it. Rejoining here,
    at the tokenizer boundary, keeps each representative sentence whole.
    """
    return _merge_dialogue_sentences(
        merge_greek_quoted_speech_sentences(sentences),
        closing_quotes=GREEK_DIALOGUE_CLOSERS,
        incise_boundaries=GREEK_INCISE_BOUNDARY,
        incise_after_leading_dash=False,
    )


def _greek_trailing_abbreviation(tokens: list[TokenizerToken]) -> str | None:
    """Return a Greek abbreviation that ends a sentence, without its full stop.

    The tokenizer emits the full stop of an abbreviation as a separate token
    (``κ.ά`` ``.``) or keeps it attached. Only a listed abbreviation counts.
    """
    if not tokens:
        return None
    last = _dialogue_token_text(tokens[-1]).strip()
    if last == ".":
        if len(tokens) < 2:
            return None
        body = _dialogue_token_text(tokens[-2]).strip()
    elif last.endswith("."):
        body = last
    else:
        return None
    stem = body.rstrip(".").casefold()
    if stem not in GREEK_ABBREVIATIONS:
        return None
    return stem


def _greek_abbreviation_continues(
    previous: list[TokenizerToken], current: list[TokenizerToken]
) -> bool:
    """Detect a sentence cut after a Greek abbreviation.

    A listed abbreviation continues only when the next sentence opens with a
    lower-case word; before a capital it stays sentence-final.
    """
    if _greek_trailing_abbreviation(previous) is None or not current:
        return False
    return _dialogue_begins_lowercase(current[0])


def merge_greek_abbreviation_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin Greek sentences that Stanza's tokenizer cuts after an abbreviation.

    ``Ο Ο.Η.Ε., η Ε.Ε. κ.ά. ανακοίνωσαν`` is split after *κ.ά.* because the
    following word looks like a sentence start. Only sentence boundaries change;
    tokens are never fused.
    """
    merged: list[list[TokenizerToken]] = []
    for tokens in sentences:
        if merged and _greek_abbreviation_continues(merged[-1], tokens):
            merged[-1].extend(tokens)
        else:
            merged.append(list(tokens))
    return merged


def _greek_ano_teleia_continues(
    previous: list[TokenizerToken], current: list[TokenizerToken]
) -> bool:
    """Detect a sentence cut after an ano teleia that continues lower-case.

    An ano teleia marks a pause inside a sentence, so a lower-case continuation
    after it belongs to the sentence it follows. A capital after it is left as
    the tokenizer cut it.
    """
    if not previous or not current:
        return False
    if _dialogue_token_text(previous[-1]).strip() not in GREEK_ANO_TELEIA:
        return False
    return _dialogue_begins_lowercase(current[0])


def merge_greek_ano_teleia_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin Greek sentences that Stanza's tokenizer cuts after an ano teleia.

    ``Η θάλασσα ήταν άγρια· κανείς δεν κολύμπησε.`` is split after the ano teleia
    because the next word's lower case is not enough for the tokenizer. Only
    sentence boundaries change; tokens are never fused.
    """
    merged: list[list[TokenizerToken]] = []
    for tokens in sentences:
        if merged and _greek_ano_teleia_continues(merged[-1], tokens):
            merged[-1].extend(tokens)
        else:
            merged.append(list(tokens))
    return merged


def merge_greek_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Run every Greek tokenizer post-processor in pipeline order.

    The fused ano teleia is split off first so the ano-teleia merge can see it
    as a boundary token, then dialogue is rejoined, then abbreviation sentences,
    and finally an ano-teleia continuation; later Greek tokenizer repairs extend
    this function without changing its call site. The split it made is recorded
    for the same-thread mapping pass, which retags only that punctuation.
    """
    split_sentences, split_flags = _split_greek_ano_teleia_sentences_with_marks(sentences)
    merged = merge_greek_ano_teleia_sentences(
        merge_greek_abbreviation_sentences(merge_greek_dialogue_sentences(split_sentences))
    )
    _record_greek_split_marks(_split_marks_by_sentence(merged, split_flags))
    return merged


def _split_marks_by_sentence(
    sentences: list[list[TokenizerToken]], split_flags: list[bool]
) -> list[frozenset[int]]:
    """Return each merged sentence's indices of the tokens the split produced.

    The dialogue and abbreviation merges only concatenate token lists, so the
    flattened token order is unchanged; walking it in the merged sentences'
    lengths recovers each sentence's positions.
    """
    marks: list[frozenset[int]] = []
    cursor = 0
    for tokens in sentences:
        end = cursor + len(tokens)
        sentence_marks = [index - cursor for index in range(cursor, end) if split_flags[index]]
        marks.append(frozenset(sentence_marks))
        cursor = end
    return marks


def _record_greek_split_marks(marks: list[frozenset[int]]) -> None:
    _GREEK_SPLIT_MARKS.sentences = marks


def _take_greek_split_marks() -> list[frozenset[int]]:
    marks = getattr(_GREEK_SPLIT_MARKS, "sentences", None)
    _GREEK_SPLIT_MARKS.sentences = None
    return list(marks) if marks else []


def _german_ordinal_continues(
    previous: list[TokenizerToken], current: list[TokenizerToken]
) -> bool:
    """Detect a sentence cut straight after a German ordinal such as ``14.``."""
    if not previous or not current:
        return False
    if not (
        GERMAN_ORDINAL_TOKEN.match(_dialogue_token_text(previous[-1]))
        or _ends_on_a_split_ordinal(previous)
    ):
        return False
    following = _dialogue_token_text(current[0])
    if not following or not following[0].isalpha():
        return False
    if following[0].islower():
        return True
    return following.lower().startswith(GERMAN_ORDINAL_FOLLOWERS)


def _ends_on_a_split_ordinal(tokens: list[TokenizerToken]) -> bool:
    """Detect ``des 14`` ``.``: an article, a bare number, then a lone period."""
    if len(tokens) < 3 or _dialogue_token_text(tokens[-1]) != ".":
        return False
    if not GERMAN_ORDINAL_NUMBER.match(_dialogue_token_text(tokens[-2])):
        return False
    return _dialogue_token_text(tokens[-3]).lower() in GERMAN_ORDINAL_DETERMINERS


def merge_german_ordinal_sentences(
    sentences: list[list[TokenizerToken]],
) -> list[list[TokenizerToken]]:
    """Rejoin German sentences that Stanza's tokenizer cuts after an ordinal.

    ``Zeitgenossen des 14. Jahrhunderts`` is split after ``14.`` because a
    capitalised noun follows, which looks like a sentence start; in running
    text the cut comes as ``des 14`` ``.``, which is rejoined too because of
    the article before the number. Tokens are never fused. A sentence that
    ends on a numeral and a following capital that is not a known ordinal
    follower (``Es waren 14. Dann kam der Winter``) stays split; a bare
    capitalised word after a Roman-numeral name (``Karl IV. Sein Sohn``) is
    likewise left alone.
    """
    merged: list[list[TokenizerToken]] = []
    for tokens in sentences:
        if merged and _german_ordinal_continues(merged[-1], tokens):
            merged[-1].extend(tokens)
        else:
            merged.append(list(tokens))
    return merged


@cache
def _stanza_pipeline(language: str) -> Any:
    config = model_config_for_language(language)
    model_dir = os.getenv("STANZA_RESOURCES_DIR", DEFAULT_MODEL_DIR)
    kwargs: dict[str, Any] = {
        "lang": config.language,
        "model_dir": model_dir,
        "processors": config.processors,
        "download_method": DownloadMethod.NONE,
        "verbose": False,
    }
    if config.package is not None:
        kwargs["package"] = config.package
    if Producer._is_french(config.language):
        # Rejoin French dialogue before the syntactic processors run (ADR 0102).
        kwargs["tokenize_postprocessor"] = merge_french_dialogue_sentences
    elif Producer._is_german(config.language):
        # Keep a German ordinal inside its sentence.
        kwargs["tokenize_postprocessor"] = merge_german_ordinal_sentences
    elif Producer._is_italian(config.language):
        # Rejoin Italian dialogue before the syntactic processors run.
        kwargs["tokenize_postprocessor"] = merge_italian_sentences
    elif Producer._is_greek(config.language):
        # Split a fused ano teleia, then rejoin the sentence repairs it and the
        # analyzer split apart, before the syntactic processors run.
        kwargs["tokenize_postprocessor"] = merge_greek_sentences
    for processor, package in (config.pretrain_dependencies or {}).items():
        # Stanza declares no pretrain dependency for the Greek lemma package, so
        # its checkpoint would otherwise fall back to the absolute path from the
        # training machine. Point the processor at the provisioned copy instead.
        kwargs[f"{processor}_pretrain_path"] = str(
            stanza_pretrain_path(model_dir, config.language, package)
        )
    return stanza.Pipeline(**kwargs)


def _default_pipeline_factory(language: str) -> Any:
    return _stanza_pipeline(language)


def _morphology(feats: str | None) -> dict[str, str]:
    if not feats:
        return {}
    return {
        key: value
        for key, separator, value in (part.partition("=") for part in feats.split("|"))
        if separator
    }


def _clean_surface(surface: str) -> str:
    """Remove Unicode punctuation/symbol edges while preserving lexical internals."""

    def is_edge_decoration(character: str) -> bool:
        # Apostrophes are lexical in elided forms such as Italian L' and dell'.
        return character not in {"'", "’"} and unicodedata.category(character)[0] in {"P", "S"}

    start, end = 0, len(surface)
    while start < end and is_edge_decoration(surface[start]):
        start += 1
    while end > start and is_edge_decoration(surface[end - 1]):
        end -= 1
    # Preserve standalone punctuation tokens; only lexical surfaces are derived.
    return surface[start:end] or surface


def _primary_lemma(lemma: str) -> str:
    """Return the first usable alternative from Stanza's pipe lemma form."""
    alternatives = [alternative.strip() for alternative in lemma.split("|") if alternative.strip()]
    if len(set(alternatives)) > 1:
        logger.warning(
            "analyzer returned differing lemma alternatives; using the first",
            extra={"raw_lemma": lemma, "lemma_alternatives": alternatives},
        )
    return alternatives[0] if alternatives else ""


def _aligned_word_ordinals(
    spans: list[tuple[int, int, int]], start: int | None, end: int | None
) -> list[int] | None:
    """Return the covered word ordinals if an entity span aligns, else None.

    Every word the span overlaps must lie wholly inside it, and the covered
    words must be contiguous; otherwise the entity would emit a dangling range.
    """
    if start is None or end is None:
        return None
    overlapping = [
        (ordinal, word_start, word_end)
        for ordinal, word_start, word_end in spans
        if word_start < end and word_end > start
    ]
    covered = [ordinal for ordinal, _word_start, _word_end in overlapping]
    if (
        not overlapping
        or any(word_start < start or word_end > end for _, word_start, word_end in overlapping)
        or covered != list(range(covered[0], covered[-1] + 1))
    ):
        return None
    return covered


@dataclass(frozen=True)
class _SyntheticWord:
    """An analyzer word the producer rebuilds for an Italian contraction repair."""

    text: str
    lemma: str
    upos: str
    feats: str | None
    start_char: int | None
    end_char: int | None
    id: int
    head: int
    deprel: str
    xpos: str | None = None


@dataclass(frozen=True)
class _SyntheticToken:
    """A tokenizer token rebuilt from synthetic words, with the written form kept."""

    text: str
    start_char: int | None
    end_char: int | None
    words: list[Any]


def _italian_folded_surface(text: str) -> str:
    """Return an Italian written form folded for the contraction tables."""
    return _clean_surface(text).casefold().replace(ITALIAN_TYPOGRAPHIC_APOSTROPHE, "'")


def _split_italian_contraction(
    token: Any, written_form: str, next_id: int
) -> tuple[_SyntheticToken, int]:
    """Rebuild a whole token as its preposition and article components.

    The first component keeps the written form as its surface, so a card anchors
    the target on the whole written span; the article takes its own form. Only
    the lemma and UPOS describe the split.
    """
    preposition, article = ITALIAN_CONTRACTIONS[written_form]
    written = getattr(token, "text", "")
    word = token.words[0]
    start = getattr(token, "start_char", None)
    end = getattr(token, "end_char", None)
    head = getattr(word, "head", 0)
    first_id = getattr(word, "id", None)
    if first_id is None:
        first_id = next_id
        next_id += 1
    components = [
        _SyntheticWord(
            text=written,
            lemma=preposition,
            upos="ADP",
            feats=None,
            start_char=start,
            end_char=end,
            id=first_id,
            head=head,
            deprel="case",
        ),
        _SyntheticWord(
            text=article,
            lemma="il",
            upos="DET",
            feats=ITALIAN_ARTICLE_FEATURES[article],
            start_char=start,
            end_char=end,
            id=next_id,
            head=head,
            deprel="det",
        ),
    ]
    return (
        _SyntheticToken(
            text=getattr(token, "text", ""),
            start_char=start,
            end_char=end,
            words=components,
        ),
        next_id + 1,
    )


def _collapse_italian_spurious_split(
    token: Any, written_form: str
) -> tuple[_SyntheticToken, dict[int, int]]:
    """Rebuild a spurious split as the one word its written form is."""
    lemma, upos, feats, deprel = ITALIAN_SPURIOUS_SPLITS[written_form]
    word = token.words[0]
    # Keep the analyzer's own relation from the fragment that carries the merged
    # word's class (*la* in *nu* + *la*), so *nulla* is a subject or object
    # where the analyzer read it as one. The first fragment keeps its id so the
    # other words that head to it still resolve; a head that named a dropped
    # fragment is remapped to it.
    source = next((fragment for fragment in token.words if fragment.upos == upos), token.words[-1])
    if deprel is None:
        deprel = str(getattr(source, "deprel", ""))
    start = getattr(token, "start_char", None)
    end = getattr(token, "end_char", None)
    kept_id = getattr(word, "id", None) or 0
    remap = {
        fragment.id: kept_id
        for fragment in token.words
        if getattr(fragment, "id", None) is not None and fragment.id != kept_id
    }
    return (
        _SyntheticToken(
            text=getattr(token, "text", ""),
            start_char=start,
            end_char=end,
            words=[
                _SyntheticWord(
                    text=getattr(token, "text", ""),
                    lemma=lemma,
                    upos=upos,
                    feats=feats,
                    start_char=start,
                    end_char=end,
                    id=kept_id,
                    head=getattr(source, "head", 0),
                    deprel=deprel,
                )
            ],
        ),
        remap,
    )


def _collapse_italian_unaccepted_split(token: Any) -> tuple[_SyntheticToken, dict[int, int]]:
    """Rebuild an unreviewed multiword split as the one written word.

    Italian multiword tokens are only contractions and clitic clusters. A split
    outside both closed sets is an analyzer error. The verb fragment's lemma is
    kept when the split did start with a verb (*vederla* -> *vedere*); otherwise
    the written form is the safest lemma, never a fragment such as *pa*.
    """
    word = token.words[0]
    written = getattr(token, "text", "")
    start = getattr(token, "start_char", None)
    end = getattr(token, "end_char", None)
    lemma = word.lemma if word.upos in {"VERB", "AUX"} else written
    kept_id = getattr(word, "id", None) or 0
    remap = {
        fragment.id: kept_id
        for fragment in token.words
        if getattr(fragment, "id", None) is not None and fragment.id != kept_id
    }
    return (
        _SyntheticToken(
            text=written,
            start_char=start,
            end_char=end,
            words=[
                _SyntheticWord(
                    text=written,
                    lemma=lemma,
                    upos=word.upos,
                    feats=getattr(word, "feats", None),
                    start_char=start,
                    end_char=end,
                    id=kept_id,
                    head=getattr(word, "head", 0),
                    deprel=str(getattr(word, "deprel", "")),
                    xpos=getattr(word, "xpos", None),
                )
            ],
        ),
        remap,
    )


def _remap_italian_heads(tokens: list[Any], remap: dict[int, int]) -> None:
    """Point every head that named a dropped split fragment at its merged word."""
    if not remap:
        return
    for token in tokens:
        words = getattr(token, "words", [])
        for index, word in enumerate(words):
            head = getattr(word, "head", 0)
            if head not in remap:
                continue
            if isinstance(word, _SyntheticWord):
                words[index] = replace(word, head=remap[head])
            else:
                word.head = remap[head]


def _italian_clitic_host(surface: str) -> str | None:
    """Return the verb stem before a clitic chain, undoing raddoppiamento.

    A clitic beginning with a consonant doubles the host's final consonant
    (*fa* + *lo* -> *fallo*, *di* + *mi* -> *dimmi*), so the doubled letter is
    removed before the host is restored to an infinitive.
    """
    folded = _italian_folded_surface(surface)
    for chain in ITALIAN_CLITIC_CHAINS:
        if not folded.endswith(chain):
            continue
        host = folded[: -len(chain)]
        if len(host) < 2:
            continue
        if host[-1] == chain[0] and host[-1].isalpha():
            host = host[:-1]
        if len(host) >= 2:
            return host
    return None


def _italian_host_lemmas(host: str) -> list[str]:
    """Restore a clitic host to its infinitive candidates (*dir* -> *dire*)."""
    if host.endswith("ando") and len(host) > 4:
        return [host[:-4] + "are"]
    if host.endswith("endo") and len(host) > 4:
        return [host[:-4] + "ere", host[:-4] + "ire"]
    if host.endswith("a") and len(host) > 1:
        return [host[:-1] + "are"]
    if host.endswith("i") and len(host) > 1:
        return [host[:-1] + "ere", host[:-1] + "ire"]
    if host[-1].isalpha() and host[-1] not in "aeiou":
        candidate = host + "e"
        if candidate.endswith(ITALIAN_IMPERATIVE_ENDINGS):
            return [candidate]
    return []


def _italian_clitic_surface(text: str) -> str | None:
    """Return the folded clitic surface a written form carries, or None."""
    folded = _italian_folded_surface(text)
    return folded if folded in ITALIAN_CLITIC_SURFACES else None


@dataclass(frozen=True)
class ItalianClitic:
    """One clitic read from an Italian verb's dependents or written form.

    ``relation`` and ``head`` are the analyzer's actual dependency relation and
    head ordinal for a clitic token. A clitic that only the written form shows
    has no dependency evidence: ``origin`` is ``enclitic`` and ``relation`` is
    empty, while ``head`` is ``None`` when the clitic is not a token at all
    (*fidarti*) or the token's real head when the analyzer split it off but
    attached it elsewhere (*lamentar si* under *lamentarsi*). ``ordinal`` is
    the clitic token's ordinal, or the verb's when the clitic is written on it,
    and ``placement`` is ``attached`` when the clitic and verb share a
    Multiword token, ``separate`` otherwise.
    """

    surface: str
    relation: str
    head: int | None
    ordinal: int
    placement: str
    origin: str


def _italian_shared_written_form(multiword_tokens: Any, verb_ordinal: int, clitic: int) -> bool:
    """Report whether the verb and clitic are words of one Multiword token."""
    return any(
        token.first_word_ordinal <= verb_ordinal <= token.last_word_ordinal
        and token.first_word_ordinal <= clitic <= token.last_word_ordinal
        for token in multiword_tokens
    )


def _italian_dependent_clitics(
    tokens: list[Any], verb_ordinal: int, multiword_tokens: Any
) -> list[ItalianClitic]:
    """Read the clitic tokens that depend on the verb, by surface and relation."""
    clitics: list[ItalianClitic] = []
    for ordinal, token in enumerate(tokens):
        if ordinal == verb_ordinal or token.head != verb_ordinal:
            continue
        if token.dependency not in {"obj", "iobj"} and not token.dependency.startswith("expl"):
            # A strong pronoun (*di me*, *con lui*) is a dependent of the verb
            # too, but it is not a clitic; its relation is obl, nsubj and so on.
            continue
        clitic = _italian_clitic_surface(token.surface)
        if clitic is not None:
            clitics.append(
                ItalianClitic(
                    surface=clitic,
                    relation=token.dependency,
                    head=token.head,
                    ordinal=ordinal,
                    placement=(
                        "attached"
                        if _italian_shared_written_form(multiword_tokens, verb_ordinal, ordinal)
                        else "separate"
                    ),
                    origin="dependency",
                )
            )
    return clitics


def _italian_enclitic(
    tokens: list[Any],
    verb_ordinal: int,
    stem: str,
    surface: str,
    multiword_tokens: Any,
) -> ItalianClitic | None:
    """Read a clitic written on the verb, attached or split off as its own token."""
    for clitic in sorted(ITALIAN_REFLEXIVE_CLITICS):
        if surface == stem + clitic:
            return ItalianClitic(clitic, "", None, verb_ordinal, "attached", "enclitic")
    next_ordinal = verb_ordinal + 1
    if next_ordinal >= len(tokens):
        return None
    following = tokens[next_ordinal]
    following_clitic = _italian_clitic_surface(following.surface)
    if (
        following_clitic is not None
        and following_clitic in ITALIAN_REFLEXIVE_CLITICS
        and following.dependency in {"expl", "iobj"}
        and surface == stem
        and following.location.start_offset == tokens[verb_ordinal].location.end_offset
        and _italian_shared_written_form(multiword_tokens, verb_ordinal, next_ordinal)
    ):
        return ItalianClitic(
            following_clitic,
            following.dependency,
            following.head,
            next_ordinal,
            "attached",
            "enclitic",
        )
    return None


def italian_verb_clitics(
    tokens: list[Any],
    verb_ordinal: int,
    *,
    base_lemma: str | None = None,
    multiword_tokens: Any = (),
    include_spelling: bool = False,
) -> tuple[ItalianClitic, ...]:
    """Read an Italian verb's clitics by surface and relation, never by lemma.

    A proclitic is a dependent token, so it carries the analyzer's dependency
    relation (``expl``, ``obj``, ``iobj``, ...), head and ordinal. A clitic
    written on the verb is either a dependent token of the same Multiword token
    (*prendertela*: ``te/expl`` and ``la/obj``, both ``attached``) or only
    visible in the written form. The written-form read is a spelling fallback,
    not dependency evidence, and a caller must ask for it with
    ``include_spelling``: section 3 needs it for *fidarti* and a misattached
    split *lamentarsi*, while section 2 signature matching must not treat it as
    a dependent. Only surfaces are matched, because an elided clitic's analyzer
    lemma flips between *lo* and *il* with the apostrophe form while its
    surface does not.

    ``multiword_tokens`` is the artifact Sentence's list, so a clitic and verb
    that share a written form report ``attached``; pass it whenever the caller
    has the Sentence. The verb's canonical lemma is the base the written-form
    fallback is checked against, so the reader must run on the base lemma,
    before a caller rewrites it, or take the analyzer's base through
    ``base_lemma``.
    """
    clitics = _italian_dependent_clitics(tokens, verb_ordinal, multiword_tokens)
    if clitics:
        return tuple(clitics)
    if not include_spelling:
        return ()
    lemma = _italian_folded_surface(base_lemma or tokens[verb_ordinal].canonical_lemma)
    stem = lemma[:-1] if lemma.endswith("e") else lemma
    enclitic = _italian_enclitic(
        tokens,
        verb_ordinal,
        stem,
        _italian_folded_surface(tokens[verb_ordinal].surface),
        multiword_tokens,
    )
    return (enclitic,) if enclitic is not None else ()


def italian_reflexive_clitic(clitics: tuple[ItalianClitic, ...]) -> ItalianClitic | None:
    """Return the clitic that marks an inherently pronominal verb, if any.

    A reflexive is ``mi``/``ti``/``si``/``ci``/``vi`` (or an elided form) as an
    ``expl``/``iobj`` dependent or written on the verb. The cluster forms
    ``me``/``te``/``se``/``ce``/``ve`` only mark a reflexive before another
    clitic (ADR 0186 section 3), so alone they are an object or oblique.
    """
    for clitic in clitics:
        if clitic.surface not in ITALIAN_REFLEXIVE_CLITICS:
            continue
        if clitic.surface in ITALIAN_CLUSTER_REFLEXIVES and not any(
            other.ordinal > clitic.ordinal for other in clitics
        ):
            continue
        if clitic.origin == "enclitic":
            return clitic
        if clitic.relation in {"expl", "iobj"}:
            return clitic
    return None


@dataclass(frozen=True)
class ItalianCliticRequirement:
    """One clitic a procomplementare signature requires (ADR 0186 §2).

    ``surfaces`` are the folded written surfaces, ``relations`` the analyzer's
    dependency relations to the verb, and ``placements`` whether the clitic is
    written on the verb or a separate token.
    """

    surfaces: frozenset[str]
    relations: frozenset[str]
    placements: frozenset[str]


@dataclass(frozen=True)
class ItalianProcomplementare:
    """One opaque procomplementare and the full signature it needs (§2).

    ``clitics`` is the signature proper. The remaining flags are the shape
    guards ADR 0186 §2 names beyond the clitics, so an ambiguous signature
    keeps the base verb.
    """

    headword: str
    clitics: tuple[ItalianCliticRequirement, ...]
    requires_a_infinitive: bool = False
    forbids_infinitive: bool = False
    requires_con_oblique: bool = False
    forbids_bare_infinitive: bool = False
    forbids_non_con_oblique: bool = False
    forbids_first_or_second_person: bool = False
    forbidden_complements: frozenset[str] = frozenset()


_ITALIAN_BOTH_PLACEMENTS = frozenset({"attached", "separate"})


def _italian_clitic_requirement(
    surfaces: Collection[str], relations: Collection[str]
) -> ItalianCliticRequirement:
    """Build one signature requirement accepting attached and separate placement."""
    return ItalianCliticRequirement(
        frozenset(surfaces), frozenset(relations), _ITALIAN_BOTH_PLACEMENTS
    )


_ITALIAN_REFLEXIVE_EXPL = _italian_clitic_requirement(ITALIAN_REFLEXIVE_CLITICS, {"expl"})
_ITALIAN_CLUSTER_EXPL = _italian_clitic_requirement(ITALIAN_CLUSTER_REFLEXIVES, {"expl"})
_ITALIAN_LA_OBJ = _italian_clitic_requirement({"la", "l'"}, {"obj"})
_ITALIAN_CE_EXPL = _italian_clitic_requirement({"ce", "c'"}, {"expl"})
_ITALIAN_CI_EXPL = _italian_clitic_requirement({"ci", "c'"}, {"expl"})

# The closed list of opaque procomplementari (ADR 0186 §2), keyed by the
# analyzer's base lemma. The canonical lemma becomes the Full lemma only on a
# full signature match; the raw lemma and the source text stay untouched, and
# an ambiguous signature keeps the base verb. Eight of the nine Full lemmas are
# in the committed Italian Study frequency table (ADR 0160), so they enter Study
# under the normal rules; sentirsela itself is absent (the table has only
# sentirselo), but the floor also sums the observed surface forms, and sento
# alone scores 5.12 against the 3.0 floor, so the identity can enter Study when
# the text supplies such a form. The clitic tokens of a recovered expression
# are PRON, so OccurrenceEligible never counts them.
ITALIAN_PROCOMPLEMENTARI = {
    "avere": ItalianProcomplementare(
        "avercela",
        (_italian_clitic_requirement({"ce", "c'"}, {"expl", "iobj"}), _ITALIAN_LA_OBJ),
        requires_con_oblique=True,
    ),
    "cavare": ItalianProcomplementare("cavarsela", (_ITALIAN_REFLEXIVE_EXPL, _ITALIAN_LA_OBJ)),
    "entrare": ItalianProcomplementare(
        "entrarci", (_ITALIAN_CI_EXPL,), forbids_non_con_oblique=True
    ),
    "fare": ItalianProcomplementare("farcela", (_ITALIAN_CE_EXPL, _ITALIAN_LA_OBJ)),
    "mettere": ItalianProcomplementare("metterci", (_ITALIAN_CI_EXPL,), requires_a_infinitive=True),
    "prendere": ItalianProcomplementare("prendersela", (_ITALIAN_CLUSTER_EXPL, _ITALIAN_LA_OBJ)),
    "sentire": ItalianProcomplementare(
        "sentirsela",
        (_ITALIAN_REFLEXIVE_EXPL, _ITALIAN_LA_OBJ),
        # §2: a bare infinitival complement is the perception construction (*me
        # la sentivo rombare*), not *sentirsela*; no complement (*Me la sento*)
        # or a *di*-marked one (*non me la sento di uscire*) still recovers.
        forbids_bare_infinitive=True,
    ),
    "stare": ItalianProcomplementare(
        "starci",
        (_ITALIAN_CI_EXPL,),
        # §2: *ci* is the verb's only complement. A subject (nominal or
        # clausal), object, locative/oblique complement or clause complement
        # keeps *stare*; xcomp and csubj are the clausal complements apart
        # from ccomp.
        forbidden_complements=frozenset(
            {"nsubj", "csubj", "obj", "iobj", "obl", "nmod", "ccomp", "xcomp"}
        ),
    ),
    "volere": ItalianProcomplementare(
        "volerci",
        (_ITALIAN_CI_EXPL,),
        # §2: a first- or second-person *ci* is reciprocal or locative (*ci
        # volevamo bene*), not the impersonal third-person *volerci*.
        forbids_infinitive=True,
        forbids_first_or_second_person=True,
    ),
}


def _italian_clitic_satisfies(
    clitic: ItalianClitic,
    requirement: ItalianCliticRequirement,
    clitics: tuple[ItalianClitic, ...],
    used: set[int],
) -> bool:
    """Report whether one clitic satisfies a requirement and was not used."""
    if clitic.ordinal in used:
        return False
    if (
        clitic.surface not in requirement.surfaces
        or clitic.relation not in requirement.relations
        or clitic.placement not in requirement.placements
    ):
        return False
    return clitic.surface not in ITALIAN_CLUSTER_REFLEXIVES or any(
        other.ordinal > clitic.ordinal and other.ordinal not in used for other in clitics
    )


def _italian_match_clitic_requirements(
    clitics: tuple[ItalianClitic, ...], requirements: tuple[ItalianCliticRequirement, ...]
) -> tuple[ItalianClitic, ...] | None:
    """Return one distinct clitic per requirement, or None on a partial match."""
    matched: list[ItalianClitic] = []
    used: set[int] = set()
    for requirement in requirements:
        match = next(
            (
                clitic
                for clitic in clitics
                if _italian_clitic_satisfies(clitic, requirement, clitics, used)
            ),
            None,
        )
        if match is None:
            return None
        matched.append(match)
        used.add(match.ordinal)
    return tuple(matched)


def _italian_has_complement(
    tokens: list[Any], verb_ordinal: int, dependencies: set[str] | frozenset[str]
) -> bool:
    """Report a dependent token of the verb in one of the relations."""
    return any(token.head == verb_ordinal and token.dependency in dependencies for token in tokens)


def _italian_has_marker(tokens: list[Any], ordinal: int, surfaces: Collection[str]) -> bool:
    """Report a case or mark child of the token with one of the surfaces."""
    return any(
        token.head == ordinal
        and token.dependency in {"case", "mark"}
        and _italian_folded_surface(token.surface) in surfaces
        for token in tokens
    )


def _italian_has_a_infinitive(tokens: list[Any], verb_ordinal: int) -> bool:
    """Report an infinitival xcomp/ccomp complement introduced by *a*."""
    return any(
        token.head == verb_ordinal
        and token.dependency in {"xcomp", "ccomp"}
        and token.pos == "VERB"
        and _italian_has_marker(tokens, ordinal, {"a"})
        for ordinal, token in enumerate(tokens)
    )


def _italian_has_con_oblique(tokens: list[Any], verb_ordinal: int) -> bool:
    """Report a *con*-marked obl complement of the verb."""
    return any(
        token.head == verb_ordinal
        and token.dependency == "obl"
        and _italian_has_marker(tokens, ordinal, {"con"})
        for ordinal, token in enumerate(tokens)
    )


def _italian_has_bare_infinitive(tokens: list[Any], verb_ordinal: int) -> bool:
    """Report an infinitival xcomp/ccomp complement not introduced by *di*.

    *sentire* + *la* + a bare infinitive is the perception construction (*me la
    sentivo rombare*), not *sentirsela*. The idiom takes either no complement
    (*Me la sento*) or a *di*-marked one (*non me la sento di uscire*), so only
    the unmarked shape keeps the base verb.
    """
    return any(
        token.head == verb_ordinal
        and token.dependency in {"xcomp", "ccomp"}
        and token.pos == "VERB"
        and not _italian_has_marker(tokens, ordinal, {"di"})
        for ordinal, token in enumerate(tokens)
    )


def _italian_has_non_con_oblique(tokens: list[Any], verb_ordinal: int) -> bool:
    """Report an obl or nmod complement not introduced by *con*.

    A spatial, temporal or measure oblique marks the literal *entrare* (*quando
    c'entrai la prima volta*, *ci sarebbe entrato per ritto un pagliaio*), so
    only a *con* oblique recovers the idiomatic *entrarci* (*non c'entra con
    te*). The clause's own marker is not a complement and is not read here.
    """
    return any(
        token.head == verb_ordinal
        and token.dependency in {"obl", "nmod"}
        and not _italian_has_marker(tokens, ordinal, {"con"})
        for ordinal, token in enumerate(tokens)
    )


def _italian_person(token: Any) -> str | None:
    """Return the token's analyzer Person, when it supplied one."""
    morphology = getattr(token, "morphology", None)
    if not morphology:
        return None
    return morphology.get("Person") or None


def _italian_first_or_second_person(tokens: list[Any], verb_ordinal: int) -> bool:
    """Report a first- or second-person finite verb or auxiliary.

    The finite verb carries the person; a compound form carries it on the
    auxiliary and its participle has none. No Person evidence is not a first or
    second person, so a parse without morphology keeps the third-person reading.
    """
    candidates = [tokens[verb_ordinal]]
    candidates.extend(
        token
        for token in tokens
        if token.head == verb_ordinal and token.dependency.startswith("aux")
    )
    return any(_italian_person(token) in {"1", "2"} for token in candidates)


def _italian_forbidden_shape(
    entry: ItalianProcomplementare, tokens: list[Any], verb_ordinal: int
) -> bool:
    """Report a complement or person guard that keeps the base verb (§2)."""
    return (
        (
            bool(entry.forbidden_complements)
            and _italian_has_complement(tokens, verb_ordinal, entry.forbidden_complements)
        )
        or (entry.forbids_infinitive and _italian_has_complement(tokens, verb_ordinal, {"xcomp"}))
        or (entry.forbids_bare_infinitive and _italian_has_bare_infinitive(tokens, verb_ordinal))
        or (entry.forbids_non_con_oblique and _italian_has_non_con_oblique(tokens, verb_ordinal))
        or (
            entry.forbids_first_or_second_person
            and _italian_first_or_second_person(tokens, verb_ordinal)
        )
    )


def _italian_missing_required_shape(
    entry: ItalianProcomplementare, tokens: list[Any], verb_ordinal: int
) -> bool:
    """Report a signature shape the entry requires and the parse lacks (§2)."""
    return (
        entry.requires_a_infinitive and not _italian_has_a_infinitive(tokens, verb_ordinal)
    ) or (entry.requires_con_oblique and not _italian_has_con_oblique(tokens, verb_ordinal))


def italian_procomplementare_match(
    base_lemma: str,
    tokens: list[Any],
    verb_ordinal: int,
    multiword_tokens: Any = (),
) -> tuple[ItalianClitic, ...] | None:
    """Return the clitics that give ``base_lemma`` its Full lemma, or None.

    The read is the shared clitic-dependent one: surfaces, actual relations and
    placement, never the clitic lemma and never the spelling fallback §3 uses.
    A partial match, an ambiguous complement or a shape the entry excludes
    returns None, so the caller keeps the base verb (ADR 0186 §2).
    """
    entry = ITALIAN_PROCOMPLEMENTARI.get(base_lemma)
    if entry is None or tokens[verb_ordinal].pos != "VERB":
        return None
    if _italian_has_complement(tokens, verb_ordinal, {"expl:impers"}):
        return None
    clitics = italian_verb_clitics(tokens, verb_ordinal, multiword_tokens=multiword_tokens)
    matched = _italian_match_clitic_requirements(clitics, entry.clitics)
    if matched is None:
        return None
    blocked = _italian_forbidden_shape(
        entry, tokens, verb_ordinal
    ) or _italian_missing_required_shape(entry, tokens, verb_ordinal)
    return None if blocked else matched


def italian_clitic_host_lemma(
    surface: str, raw_lemma: str, upos: str, previous_upos: str | None
) -> str | None:
    """Return the host verb lemma a clitic-on-verb written form names.

    The closed imperative table decides the reviewed doubled forms and
    truncations whose analyzer lemma is a real non-verb word (*fallo* NOUN,
    *Fammi* AUX, *Di'* ADP). Otherwise the clitic chain and infinitive
    restoration recover an invented lemma (*dandoglielo* -> *dare*,
    *dirgli* -> *dire*). A real analyzer lemma means the ending is an
    inflection, not a pronoun (*stati*, *addormentati*), so the token is left
    alone. A determiner, preposition or adjective before a noun keeps the noun
    reading (*il fallo*, *del fallo*). Every candidate must be in the committed
    Study frequency table.
    """
    folded = _italian_folded_surface(surface)
    table = italian_study_frequency()
    if upos == "ADP" and folded in ITALIAN_CONTRACTIONS:
        # A forced contraction split makes its preposition component carry the
        # whole written form, so *dalla* must not become the verb *dare*.
        return None
    if upos == "NOUN" and previous_upos in {"DET", "ADP", "ADJ"}:
        return None
    imperative = ITALIAN_IMPERATIVE_CLITICS.get(folded)
    if imperative is not None:
        return imperative if imperative in table else None
    host = _italian_clitic_host(surface)
    if (
        upos not in {"VERB", "AUX"}
        or host is None
        or len(host) < 3
        or _italian_folded_surface(raw_lemma) in table
    ):
        return None
    candidates = [lemma for lemma in _italian_host_lemmas(host) if lemma in table]
    if not candidates:
        return None
    return max(candidates, key=lambda lemma: (table[lemma], lemma))


def _repair_italian_multiword_token(token: Any, written_form: str, remap: dict[int, int]) -> Any:
    """Keep a reviewed multiword split, or rebuild it as one word.

    Drops orphaned head ids into ``remap`` so a dependent of a discarded
    fragment resolves to the word that survived.
    """
    if written_form in ITALIAN_CONTRACTIONS or written_form in ITALIAN_CLITIC_CLUSTERS:
        return token
    if written_form in ITALIAN_SPURIOUS_SPLITS:
        collapsed, dropped = _collapse_italian_spurious_split(token, written_form)
    else:
        logger.warning(
            "Italian multiword split is not a reviewed contraction or clitic cluster; "
            "rejoining it as one word",
            extra={"written_form": written_form},
        )
        collapsed, dropped = _collapse_italian_unaccepted_split(token)
    remap.update(dropped)
    return collapsed


def repair_italian_multiword_tokens(tokens: list[Any]) -> list[Any]:
    """Split or rejoin Italian articulated prepositions before mapping tokens.

    Stanza's tokenizer expands most articulated prepositions into a Multiword
    token, but leaves some whole (*col*, *pel*, *Agli*, *“Alle*) and makes two
    spurious splits (*bel* → *ben* + *il*, *nulla* → *nu* + *la*). A table
    contraction forces the missing split; a listed spurious split collapses
    back to one word. A split is accepted only for a contraction or one of the
    reviewed clitic clusters; any other split is rejoined as one word.
    """
    highest_id = max(
        (getattr(word, "id", None) or 0 for token in tokens for word in token.words),
        default=0,
    )
    next_id = highest_id + 1
    repaired: list[Any] = []
    remap: dict[int, int] = {}
    for token in tokens:
        words = getattr(token, "words", [])
        written_form = _italian_folded_surface(getattr(token, "text", "") or "")
        if not words or not written_form:
            repaired.append(token)
            continue
        if len(words) > 1:
            repaired.append(_repair_italian_multiword_token(token, written_form, remap))
            continue
        if (
            written_form in ITALIAN_CONTRACTIONS
            and words[0].upos not in ITALIAN_CONTRACTION_CONTENT_UPOS
        ):
            split_token, next_id = _split_italian_contraction(token, written_form, next_id)
            repaired.append(split_token)
            continue
        repaired.append(token)
    _remap_italian_heads(repaired, remap)
    return repaired


def is_reattachable_particle(tokens: list[Any], verb_ordinal: int, particle_ordinal: int) -> bool:
    """Say whether a `compound:prt` dependent joins its verb's lemma (ADR 0061, 0182, 0183)."""
    particle = tokens[particle_ordinal]
    surface = particle.surface.casefold()
    if surface not in GERMAN_SEPARABLE_PREFIXES:
        return False
    if _particle_split_from_verb(tokens, particle_ordinal, verb_ordinal):
        return False
    if particle.pos == "ADJ" and tokens[verb_ordinal].canonical_lemma in GERMAN_COPULAR_VERBS:
        return False
    for opener_ordinal in range(particle_ordinal - 1, -1, -1):
        opener = tokens[opener_ordinal]
        if opener.pos == "PUNCT":
            break
        if opener.pos == "ADP" and (opener.surface.casefold(), surface) in GERMAN_CIRCUMPOSITIONS:
            return False
    return True


class Producer:
    """Run Stanza once per complete document and emit the protobuf contract."""

    def __init__(
        self,
        *,
        normalization_profile: str | None = None,
        normalization_version: str | None = None,
        pipeline_factory: PipelineFactory = _default_pipeline_factory,
    ) -> None:
        self.normalization_profile = normalization_profile
        self.normalization_version = normalization_version
        self._pipeline_factory = pipeline_factory
        self._last_greek_split_starts: frozenset[int] = frozenset()
        self._last_greek_lemma_repairs: dict[int, tuple[str, str, str, str, str, str]] = {}

    def warmup(self, language: str) -> None:
        """Load (and, on first run, download) the Stanza pipeline for a language.

        Delegates to the (lru-cached) pipeline factory so a subsequent analyze()
        for the same language reuses the warmed pipeline.
        """
        self._pipeline_factory(language)

    def model_version(self, language: str) -> str:
        """Return the configured model tag, or Stanza's version by default."""
        return model_config_for_language(language).model_version or stanza.__version__

    def analyze(
        self,
        text: str,
        language: str,
        document: SourceDocument | None = None,
        *,
        run_id: str | None = None,
        analyzed_at: datetime | None = None,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        """Analyze a whole document in one Stanza pipeline invocation.

        Stanza character offsets are copied as half-open Unicode code-point
        offsets. Sentence offsets use their first and last token.
        """
        source = document or SourceDocument()
        analyzed = analyzed_at or datetime.now(UTC)
        pipeline = self._pipeline_factory(language)
        if self._is_greek(language):
            # A failed run must not leak its split provenance into the next one.
            _GREEK_SPLIT_MARKS.sentences = None
            self._last_greek_lemma_repairs = {}
        stanza_document = pipeline(text)
        split_marks = _take_greek_split_marks() if self._is_greek(language) else []
        self._record_split_starts(stanza_document.sentences, split_marks)
        sentences = [
            self._map_sentence(
                stanza_sentence,
                source,
                language,
                split_marks[ordinal] if ordinal < len(split_marks) else frozenset(),
            )
            for ordinal, stanza_sentence in enumerate(stanza_document.sentences)
        ]
        profile_name, profile_version = self.normalization_identity(language)

        return normalized_corpus_pb2.NormalizedCorpus(
            schema_version="1.2.0",
            language=language,
            sentences=sentences,
            source_documents=[
                normalized_corpus_pb2.SourceDocument(
                    id=source.id, source_identifier=source.source_identifier, title=source.title
                )
            ],
            analysis=normalized_corpus_pb2.AnalysisProvenance(
                run_id=run_id or str(uuid4()),
                analyzed_at=analyzed.astimezone(UTC).isoformat().replace("+00:00", "Z"),
                analyzer_name="stanza",
                analyzer_version=stanza.__version__,
                named_entity_labels=self._model_named_entity_labels(pipeline),
            ),
            normalization_profile=normalized_corpus_pb2.NormalizationProfile(
                name=profile_name, version=profile_version
            ),
            native_tag_scheme=self.native_tag_scheme(language),
        )

    def greek_split_starts(self) -> frozenset[int]:
        """Return the source offsets of the marks the last Greek analyze split.

        Measurement tooling reads it to separate the split's output from marks
        the tokenizer already emitted. Serving never reads it, and it describes
        only the most recent call on this instance.
        """
        return self._last_greek_split_starts

    def _record_split_starts(
        self, stanza_sentences: list[Any], split_marks: list[frozenset[int]]
    ) -> None:
        starts = set()
        for stanza_sentence, marks in zip(stanza_sentences, split_marks, strict=False):
            for index in marks:
                if index < len(stanza_sentence.tokens):
                    start = stanza_sentence.tokens[index].start_char
                    if start is not None:
                        starts.add(start)
        self._last_greek_split_starts = frozenset(starts)

    @staticmethod
    def _model_named_entity_labels(pipeline: Any) -> list[str]:
        """Return the loaded NER model's whole label set, sorted and verbatim.

        The provenance records the model's own vocabulary, not only the labels
        it happened to emit for this corpus. A pipeline without NER yields none.
        """
        processors = getattr(pipeline, "processors", None) or {}
        ner = processors.get("ner")
        if ner is None:
            return []
        return sorted(set(ner.get_known_tags()))

    def _map_sentence(
        self,
        sentence: Any,
        source: SourceDocument,
        language: str,
        split_marks: frozenset[int] = frozenset(),
    ) -> Any:
        # A language without a declared Native tag scheme emits no tag, even when
        # its pipeline supplies a language-specific POS.
        sentence_tokens = sentence.tokens
        if self._is_italian(language):
            sentence_tokens = repair_italian_multiword_tokens(sentence_tokens)
        words = self._sentence_words(sentence_tokens)
        tokens = self._sentence_tokens(
            sentence, source, language, words, bool(self.native_tag_scheme(language))
        )
        multiword_tokens = self._multiword_tokens(source, sentence_tokens, words)
        recovered: set[int] = set()
        if self._is_german(language):
            self._reattach_separable_verbs(tokens)
            self._recover_adjectival_nouns(tokens)
        elif self._is_italian(language):
            _retag_written_ordinals(tokens, _is_italian_written_ordinal)
            self._repair_italian_abbreviations(tokens)
            recovered = self._recover_italian_clitic_hosts(tokens)
            self._apply_italian_lemma_exceptions(tokens, recovered)
            self._rewrite_italian_pronominal_headwords(tokens, multiword_tokens)
            self._rewrite_italian_procomplementari(tokens, multiword_tokens)
        elif self._is_greek(language):
            self._retag_greek_abbreviations(tokens)
            _retag_written_ordinals(tokens, _is_greek_written_ordinal)
            split_starts = {
                sentence.tokens[index].start_char
                for index in split_marks
                if index < len(sentence.tokens) and sentence.tokens[index].start_char is not None
            }
            self._retag_greek_ano_teleia(tokens, split_starts)
            analyzer_upos = self._apply_greek_lemma_repair(tokens)
            self._apply_greek_lemma_exceptions(tokens, analyzer_upos)

        named_entities = self._named_entities(sentence, words, recovered)

        start = tokens[0].location.start_offset if tokens else 0
        end = tokens[-1].location.end_offset if tokens else start
        return normalized_corpus_pb2.Sentence(
            text=sentence.text,
            tokens=tokens,
            location=self._location(source, start, end),
            multiword_tokens=multiword_tokens,
            named_entities=named_entities,
        )

    @staticmethod
    def _sentence_words(sentence_tokens: list[Any]) -> list[Any]:
        """Flatten each token's words, resolving offsets a word may omit."""
        words = []
        for token in sentence_tokens:
            for word in token.words:
                start: int | None = getattr(word, "start_char", None)
                end: int | None = getattr(word, "end_char", None)
                if start is None:
                    start = getattr(token, "start_char", 0)
                if end is None:
                    end = getattr(token, "end_char", start + len(word.text))
                lemma = word.lemma or word.text
                primary_lemma = _primary_lemma(lemma)
                if not primary_lemma:
                    logger.warning(
                        "analyzer token has no usable lemma alternative; rejecting token",
                        extra={"raw_lemma": lemma},
                    )
                    continue
                words.append(
                    (word, token, start, end, _clean_surface(word.text), lemma, primary_lemma)
                )
        return words

    def _sentence_tokens(
        self,
        sentence: Any,
        source: SourceDocument,
        language: str,
        words: list[Any],
        emits_native_tag: bool,
    ) -> list[Any]:
        """Build the sentence's tokens from its flattened words."""
        word_ordinals = {
            getattr(word, "id", None) or ordinal + 1: ordinal
            for ordinal, (word, *_rest) in enumerate(words)
        }
        tokens = []
        for ordinal, (word, _token, start, end, surface, lemma, primary_lemma) in enumerate(words):
            head_id = getattr(word, "head", 0)
            if head_id == 0:
                dependency = "root"
                head: int | None = ordinal
            else:
                dependency = getattr(word, "deprel", "")
                head = word_ordinals.get(head_id)
            if not dependency or head is None:
                raise ValueError(
                    f"dependency parse did not resolve token {ordinal} in sentence {sentence.text!r}"
                )
            tokens.append(
                normalized_corpus_pb2.Token(
                    surface=surface,
                    raw_lemma=lemma,
                    canonical_lemma=self._canonical_lemma(language, _clean_surface(primary_lemma)),
                    pos=word.upos or "",
                    morphology=_morphology(word.feats),
                    location=self._location(source, start, end),
                    dependency=dependency,
                    head=head,
                    native_tag=(getattr(word, "xpos", None) or "") if emits_native_tag else "",
                )
            )
        return tokens

    def _named_entities(
        self, sentence: Any, words: list[Any], recovered: set[int] | None = None
    ) -> list[Any]:
        """Map the sentence's Named entities onto the emitted words they cover.

        Each entity's character span must lie inside emitted words: every word
        the span overlaps is wholly inside it, and the covered words are
        contiguous. A span that does not align, such as one whose offsets are
        missing, partly outside a word, or in no word at all, is dropped and
        logged rather than emitted as a dangling range. An entity over a
        Multiword token covers every word that shares the written token's span.
        A person entity that covers a clitic-recovered verb is a misread of the
        verb (*Dimostramelo*), so it is dropped too.
        """
        recovered = recovered or set()
        spans = [
            (ordinal, start, end)
            for ordinal, (_word, _token, start, end, *_rest) in enumerate(words)
        ]
        entities: list[Any] = []
        for entity in getattr(sentence, "ents", None) or []:
            label = getattr(entity, "type", None) or ""
            start: int | None = getattr(entity, "start_char", None)
            end: int | None = getattr(entity, "end_char", None)
            entity_type = NAMED_ENTITY_TYPES.get(label)
            if entity_type is None:
                logger.warning(
                    "unknown named-entity label; recording the span as other",
                    extra={"named_entity_label": label, "sentence_text": sentence.text},
                )
                entity_type = NAMED_ENTITY_OTHER_TYPE
            covered = _aligned_word_ordinals(spans, start, end)
            if covered is None:
                logger.warning(
                    "named-entity span does not align with emitted words; dropping it",
                    extra={
                        "named_entity_label": label,
                        "start_char": start,
                        "end_char": end,
                        "sentence_text": sentence.text,
                    },
                )
                continue
            if entity_type == "person" and recovered.intersection(covered):
                logger.warning(
                    "person named-entity covers a recovered clitic verb; dropping it",
                    extra={
                        "named_entity_label": label,
                        "start_char": start,
                        "end_char": end,
                        "sentence_text": sentence.text,
                    },
                )
                continue
            entities.append(
                normalized_corpus_pb2.NamedEntity(
                    first_word_ordinal=covered[0],
                    last_word_ordinal=covered[-1],
                    type=entity_type,
                )
            )
        return entities

    def _multiword_tokens(
        self, source: SourceDocument, sentence_tokens: list[Any], words: list[Any]
    ) -> list[Any]:
        """Map the sentence's tokens that expanded to more than one word.

        A token none of whose words were emitted is skipped, so no range dangles.
        """
        emitted: dict[int, list[int]] = {}
        for ordinal, (_word, token, *_rest) in enumerate(words):
            emitted.setdefault(id(token), []).append(ordinal)
        return [
            self._multiword_token(source, token, emitted[id(token)], words)
            for token in sentence_tokens
            if len(token.words) > 1 and id(token) in emitted and bool(getattr(token, "text", None))
        ]

    def _multiword_token(
        self, source: SourceDocument, token: Any, emitted: list[int], words: list[Any]
    ) -> Any:
        """Map a Stanza token that expanded to several words.

        The range covers the emitted words only; the span is the token's own,
        falling back to the span its first emitted word took.
        """
        start = getattr(token, "start_char", None)
        end = getattr(token, "end_char", None)
        if start is None:
            start = words[min(emitted)][2]
        if end is None:
            end = words[max(emitted)][3]
        return normalized_corpus_pb2.MultiwordToken(
            first_word_ordinal=min(emitted),
            last_word_ordinal=max(emitted),
            written_form=token.text,
            location=self._location(source, start, end),
        )

    def normalization_identity(self, language: str) -> tuple[str, str]:
        """Return the normalization profile name and version emitted for a language."""
        if self.normalization_profile is not None:
            return self.normalization_profile, self.normalization_version or ""
        if self._is_german(language):
            return GERMAN_NORMALIZATION_PROFILE, GERMAN_NORMALIZATION_VERSION
        if self._is_greek(language):
            return GREEK_NORMALIZATION_PROFILE, GREEK_NORMALIZATION_VERSION
        if self._is_french(language):
            return FRENCH_NORMALIZATION_PROFILE, FRENCH_NORMALIZATION_VERSION
        if self._is_italian(language):
            return ITALIAN_NORMALIZATION_PROFILE, ITALIAN_NORMALIZATION_VERSION
        return DEFAULT_NORMALIZATION_PROFILE, DEFAULT_NORMALIZATION_VERSION

    def native_tag_scheme(self, language: str) -> str:
        """Return the Native tag scheme emitted for a language, or '' for none."""
        if self._is_german(language):
            return GERMAN_NATIVE_TAG_SCHEME
        if self._is_greek(language):
            return GREEK_NATIVE_TAG_SCHEME
        if _language_family(language) == "it":
            return ITALIAN_NATIVE_TAG_SCHEME
        return ""

    @classmethod
    def _reattach_separable_verbs(cls, tokens: list[Any]) -> None:
        for verb_ordinal, verb in enumerate(tokens):
            if verb.pos != "VERB":
                continue
            particles = [
                token
                for token_ordinal, token in enumerate(tokens)
                if token.head == verb_ordinal
                and token.dependency == "compound:prt"
                and is_reattachable_particle(tokens, verb_ordinal, token_ordinal)
            ]
            recovered = recovered_advmod_particles(tokens, verb_ordinal, verb.canonical_lemma)
            if particles:
                verb.canonical_lemma = cls._canonical_lemma(
                    "de",
                    "".join(token.canonical_lemma for token in particles) + verb.canonical_lemma,
                )
            elif recovered:
                # The evidence table already names the complete lemma.
                verb.canonical_lemma = cls._canonical_lemma("de", recovered[0][1])

    @classmethod
    def _recover_adjectival_nouns(cls, tokens: list[Any]) -> None:
        for token_ordinal in range(len(tokens)):
            recovered = recovered_adjectival_noun_lemma(tokens, token_ordinal)
            if recovered is not None:
                tokens[token_ordinal].canonical_lemma = cls._canonical_lemma("de", recovered)

    @staticmethod
    def _italian_token_carries_period(token: Any) -> bool:
        """Detect a period attached to a token.

        The emitted surface strips edge punctuation, so an attached period shows
        up either in the raw lemma or as a span longer than the surface.
        """
        if token.raw_lemma.strip().endswith("."):
            return True
        return token.location.end_offset - token.location.start_offset > len(token.surface)

    @staticmethod
    def _italian_period_follows(tokens: list[Any], ordinal: int) -> bool:
        """Report a period on the token or emitted as the next token."""
        return Producer._italian_token_carries_period(tokens[ordinal]) or (
            ordinal + 1 < len(tokens) and tokens[ordinal + 1].surface == "."
        )

    @classmethod
    def _repair_italian_abbreviations(cls, tokens: list[Any]) -> None:
        """Give a title abbreviation its expanded lemma and mark *p. es.* pieces.

        A title keeps the analyzer's PROPN, which keeps it out of vocabulary,
        but its canonical lemma names the expanded title so canonicals stay in
        parity. The raw lemma stays exactly as the analyzer returned it. The
        pieces of *p. es.* are not words and take UPOS X; the analyzer may keep
        each period attached or emit it as its own token.
        """
        cls._repair_italian_title_lemmas(tokens)
        cls._mark_italian_example_pieces(tokens)

    @classmethod
    def _repair_italian_title_lemmas(cls, tokens: list[Any]) -> None:
        for ordinal, token in enumerate(tokens):
            expanded = ITALIAN_TITLE_ABBREVIATIONS.get(token.surface.casefold())
            if expanded is not None and cls._italian_period_follows(tokens, ordinal):
                token.canonical_lemma = expanded

    @classmethod
    def _italian_example_pieces(cls, tokens: list[Any], ordinal: int) -> tuple[Any, Any] | None:
        """Return the *p* and *es* tokens of *p. es.* starting at ``ordinal``."""
        if tokens[ordinal].surface.casefold() != "p" or not cls._italian_period_follows(
            tokens, ordinal
        ):
            return None
        second_ordinal = ordinal + 1
        if second_ordinal < len(tokens) and tokens[second_ordinal].surface == ".":
            second_ordinal += 1
        if second_ordinal >= len(tokens):
            return None
        second = tokens[second_ordinal]
        if second.surface.casefold() != "es" or not cls._italian_period_follows(
            tokens, second_ordinal
        ):
            return None
        return tokens[ordinal], second

    @classmethod
    def _mark_italian_example_pieces(cls, tokens: list[Any]) -> None:
        for ordinal in range(len(tokens)):
            pieces = cls._italian_example_pieces(tokens, ordinal)
            if pieces is not None:
                pieces[0].pos = "X"
                pieces[1].pos = "X"

    @classmethod
    def _recover_italian_clitic_hosts(cls, tokens: list[Any]) -> set[int]:
        """Give a clitic-on-verb token its host verb as canonical lemma and VERB.

        The raw lemma and the source text stay untouched. The returned token
        ordinals let the Named-entity mapping drop a person entity that had
        swallowed a recovered verb.
        """
        recovered: set[int] = set()
        for ordinal, token in enumerate(tokens):
            previous_upos = tokens[ordinal - 1].pos if ordinal else None
            lemma = italian_clitic_host_lemma(
                token.surface, token.raw_lemma, token.pos, previous_upos
            )
            if lemma is None:
                continue
            token.canonical_lemma = cls._canonical_lemma("it", lemma)
            token.pos = "VERB"
            recovered.add(ordinal)
        return recovered

    @classmethod
    def _apply_italian_lemma_exceptions(cls, tokens: list[Any], recovered: set[int]) -> None:
        """Give a known analyzer lemma error its reviewed canonical lemma.

        The table is keyed by the cleaned surface and the analyzer's UPOS. It
        runs after clitic-host recovery, so a recovered token keeps the host
        verb and is never re-overridden. The raw lemma and the source text stay
        untouched; only the canonical lemma changes.
        """
        for ordinal, token in enumerate(tokens):
            if ordinal in recovered:
                continue
            lemma = ITALIAN_LEMMA_EXCEPTIONS.get(
                (_italian_folded_surface(token.surface), token.pos)
            )
            if lemma is None:
                continue
            token.canonical_lemma = cls._canonical_lemma("it", lemma)

    def _apply_greek_lemma_repair(self, tokens: list[Any]) -> list[str]:
        """Repair an invented or inflected analyzer lemma from the committed table.

        ADR 0188 §2: the Greek producer may rewrite a lemma from committed,
        dictionary-derived artifacts. The repair fires only when the analyzer's
        lemma has no ordinary dictionary sense for its UPOS (it is absent or
        only a form-of entry), so an alt-of doublet or a word with its own
        meaning keeps its identity. The surface's unique form-of/alt-of target
        supplies the headword; a target listed only as "passive of X" already
        followed that hop when the table was generated. An invented lemma whose
        surface is itself a sole dictionary headword becomes that headword, and
        its UPOS follows. The raw lemma and the source text stay untouched.

        Returns each token's analyzer UPOS before any repair, so a later
        reviewed exception still matches the key the corpus reviewed after this
        repair changed a UPOS.
        """
        analyzer_upos = [token.pos for token in tokens]
        for token in tokens:
            target = self.greek_lemma_repair_target(token.surface, token.canonical_lemma, token.pos)
            if target is None:
                continue
            start = token.location.start_offset
            self._last_greek_lemma_repairs[start] = (
                token.surface,
                token.raw_lemma,
                token.canonical_lemma,
                token.pos,
                target[0],
                target[1],
            )
            token.canonical_lemma = self._canonical_lemma("el", target[0])
            token.pos = target[1]
        return analyzer_upos

    def _apply_greek_lemma_exceptions(self, tokens: list[Any], analyzer_upos: list[str]) -> None:
        """Give a reviewed analyzer error its committed canonical lemma and UPOS.

        ADR 0188 §2: a reviewed, committed exception table overrides what the
        dictionary-derived form table cannot see (a wrong real headword or an
        elided or aphaeretic form). It runs after the form table and before
        canonicalization, keyed by the analyzer's surface, UPOS and exact
        morphology captured before any repair, so a reviewed exception
        supersedes the form table for the same token. Only the canonical lemma
        and the UPOS change; the raw lemma and the source text stay untouched.
        """
        for token, analyzer_pos in zip(tokens, analyzer_upos, strict=True):
            target = GREEK_LEMMA_EXCEPTIONS.get(
                (
                    _greek_lemma_repair_key(token.surface),
                    analyzer_pos,
                    _greek_morphology_key(dict(token.morphology)),
                )
            )
            if target is None:
                continue
            token.canonical_lemma = self._canonical_lemma("el", target[0])
            token.pos = target[1]

    def greek_lemma_repairs(self) -> dict[int, tuple[str, str, str, str, str, str]]:
        """Return the lemma repairs the last Greek analyze made, by start offset.

        Measurement tooling reads the analyzer lemma and UPOS beside the
        repaired headword; serving never reads it.
        """
        return dict(self._last_greek_lemma_repairs)

    @classmethod
    def greek_lemma_repair_target(
        cls, surface: str, lemma: str, upos: str
    ) -> tuple[str, str] | None:
        """Return the dictionary headword a Greek token repairs to, if any.

        The rule is shared by the producer and the precision measurement, so
        the measured rewrites are exactly the applied ones. The lemma is the
        analyzer's canonical lemma and the UPOS its tag; the surface supplies
        the dictionary form.
        """
        # Greek has no Named-entity recogniser, so a proper name must never be
        # repaired to a common-word homograph (ADR 0188 §7).
        if upos in {"PUNCT", "SYM", "X", "PROPN"}:
            return None
        table = GREEK_LEMMA_REPAIR
        if (lemma, upos) in table.headwords:
            return None
        folded_surface = cls._canonical_lemma("el", surface)
        target = table.forms.get((folded_surface, upos))
        if target is not None or lemma in table.headword_lemmas:
            return target
        surface_upos = table.surface_headwords.get(folded_surface)
        if surface_upos is not None:
            return folded_surface, surface_upos
        unique = table.unique_forms.get(folded_surface)
        # A lexicalised -μένος participle is a Full lemma only from the closed
        # list of ADR 0188 §4 (#3952), never from the form table's adjective
        # forms. The analyzer's VERB reading of *γραμμένο* stays, while the
        # adjective *ήσυχο* and the verb *φαίνεται* still recover their UPOS.
        if unique is not None and not (unique[1] == "ADJ" and unique[0].endswith("μένοσ")):
            return unique
        return None

    @classmethod
    def _rewrite_italian_pronominal_headwords(
        cls, tokens: list[Any], multiword_tokens: Any
    ) -> None:
        """Give an inherently pronominal verb its *-si* headword (ADR 0186 §3).

        The verb must be on the closed list and carry a reflexive clitic
        dependent or a clitic written on the verb; only the canonical lemma
        changes, so the raw lemma and the source text stay untouched.
        Alternating reflexives are not on the list, and an impersonal or
        passive *si* is not a reflexive clitic (ADR 0186 §6).
        """
        for ordinal, token in enumerate(tokens):
            headword = ITALIAN_PRONOMINAL_HEADWORDS.get(token.canonical_lemma)
            if headword is None or token.pos != "VERB":
                continue
            if cls._italian_clause_is_passive(tokens, ordinal):
                continue
            clitics = italian_verb_clitics(
                tokens,
                ordinal,
                multiword_tokens=multiword_tokens,
                include_spelling=True,
            )
            if italian_reflexive_clitic(clitics) is not None:
                token.canonical_lemma = headword

    @classmethod
    def _rewrite_italian_procomplementari(cls, tokens: list[Any], multiword_tokens: Any) -> None:
        """Give an opaque procomplementare its Full lemma (ADR 0186 §2).

        The verb must be on the closed list and match its full clitic
        signature, guards included; only the canonical lemma changes, so the
        raw lemma and the source text stay untouched. An ambiguous signature
        keeps the base verb, and the §6 exclusions are not on the list.
        """
        for ordinal, token in enumerate(tokens):
            entry = ITALIAN_PROCOMPLEMENTARI.get(token.canonical_lemma)
            if entry is None:
                continue
            if (
                italian_procomplementare_match(
                    token.canonical_lemma, tokens, ordinal, multiword_tokens
                )
                is None
            ):
                continue
            token.canonical_lemma = entry.headword

    @staticmethod
    def _italian_clause_is_passive(tokens: list[Any], verb_ordinal: int) -> bool:
        """Report a passive clause: an *aux:pass* or *nsubj:pass* dependent."""
        return any(
            token.head == verb_ordinal and token.dependency in {"aux:pass", "nsubj:pass"}
            for token in tokens
        )

    @classmethod
    def _retag_greek_abbreviations(cls, tokens: list[Any]) -> None:
        """Emit a reviewed Modern Greek abbreviation as X so it is never vocabulary.

        Only a listed abbreviation is considered, so an all-capital word (which
        the pinned model also marks Abbr=Yes) or an ordinary sentence-final word
        keeps its analysis. A listed token is an abbreviation when the analyzer
        marks it Abbr=Yes or writes it with its full stop: the raw lemma keeps
        the stop, the span may absorb it, or the stop is the next token
        (*κτλ.*). The raw lemma and the source text stay untouched; only UPOS
        changes.
        """
        for ordinal, token in enumerate(tokens):
            if token.surface.casefold() not in GREEK_ABBREVIATIONS:
                continue
            if token.morphology.get("Abbr") == "Yes" or cls._greek_written_with_period(
                tokens, ordinal
            ):
                token.pos = "X"

    @classmethod
    def _greek_written_with_period(cls, tokens: list[Any], ordinal: int) -> bool:
        """Report a listed abbreviation's full stop, attached or the next token."""
        return cls._italian_token_carries_period(tokens[ordinal]) or (
            ordinal + 1 < len(tokens) and tokens[ordinal + 1].surface == "."
        )

    @staticmethod
    def _retag_greek_ano_teleia(tokens: list[Any], split_starts: set[int]) -> None:
        """Emit the ano teleia the splitter produced as punctuation.

        The tagger labels the split-off ano teleia SCONJ, ADV or NOUN in some
        contexts. Only a mark the split produced is retagged; one the tokenizer
        already emitted separately keeps its analysis (ticket #3933). The
        surface, raw lemma and source span stay untouched.
        """
        for token in tokens:
            if token.surface in GREEK_ANO_TELEIA and token.location.start_offset in split_starts:
                token.pos = "PUNCT"

    @staticmethod
    def _is_german(language: str) -> bool:
        return _language_family(language) == "de"

    @staticmethod
    def _is_greek(language: str) -> bool:
        return _language_family(language) == "el"

    @staticmethod
    def _is_french(language: str) -> bool:
        return _language_family(language) == "fr"

    @staticmethod
    def _is_italian(language: str) -> bool:
        return _language_family(language) == "it"

    @staticmethod
    def _canonical_lemma(language: str, lemma: str, *, version: str | None = None) -> str:
        if Producer._is_german(language):
            lowered = lemma.lower()
            return GERMAN_POST_1996_EQUIVALENCES.get(lowered, lowered)
        if Producer._is_italian(language):
            # Clean the edges before normalizing as well as after: the analyst
            # may leave decoration separated by whitespace (*« S. »*), and the
            # Go profile applies the same two-step cleaning.
            lemma = _clean_surface(lemma)
        if Producer._is_greek(language):
            # The Greek profile applies the same lemma-edge cleaning as Go, so
            # an abbreviation's trailing full stop (κ.) and a glued ano teleia
            # (δίνει·) stay out of the canonical lemma.
            lemma = _clean_surface(lemma)
        value = " ".join(unicodedata.normalize("NFC", lemma).casefold().split())
        if Producer._is_french(language):
            # NFC plus case folding keeps accents significant, so où≠ou and
            # sûr≠sur. Only the canonical lemma folds the typographic
            # apostrophe; the raw lemma and source text are untouched.
            value = value.replace(FRENCH_TYPOGRAPHIC_APOSTROPHE, "'")
        elif Producer._is_italian(language):
            # The Italian profile applies the same lemma-edge cleaning as Go,
            # so S. becomes s and 1° becomes 1, and folds the typographic
            # apostrophe in the canonical lemma only. Each closed table applies
            # from the version that introduced it, so an analysis stamped with
            # an earlier version reproduces its recorded canonical lemma.
            value = _clean_surface(value).replace(ITALIAN_TYPOGRAPHIC_APOSTROPHE, "'")
            italian_version = version if version is not None else ITALIAN_NORMALIZATION_VERSION
            if _italian_version_at_least(italian_version, ITALIAN_ACCENT_CORRECTIONS_VERSION):
                value = ITALIAN_ACCENT_CORRECTIONS.get(value, value)
            if _italian_version_at_least(italian_version, ITALIAN_APOSTROPHE_APOCOPES_VERSION):
                # ADR 0186 §5: identity is always the full form. The closed
                # table runs after the apostrophe fold, so both spellings reach
                # one entry.
                value = ITALIAN_APOSTROPHE_APOCOPES.get(value, value)
        elif Producer._is_greek(language):
            # The second clean removes what the first exposed after NFC and
            # case folding, mirroring the Go profile.
            value = _clean_surface(value)
        return value

    @staticmethod
    def _location(source: SourceDocument, start: int, end: int) -> Any:
        return normalized_corpus_pb2.SourceLocation(
            source_document_id=source.id,
            chapter=source.chapter,
            section=source.section,
            start_offset=start,
            end_offset=end,
        )


def canonical_lemma(language: str, lemma: str, *, version: str | None = None) -> str:
    """Return a language's canonical lemma for an analyzer lemma.

    ``version`` selects the Italian normalization version whose closed tables
    apply; omit it for the active version. This is the public form of
    ``Producer._canonical_lemma`` for readers that re-derive an analyzer lemma
    from an already normalized artifact.
    """
    return Producer._canonical_lemma(language, lemma, version=version)

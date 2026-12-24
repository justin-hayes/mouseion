"""Coarse, batch-oriented Stanza NLP producer boundary."""

from __future__ import annotations

import json
import logging
import os
import re
import threading
import unicodedata
from collections.abc import Callable, Collection, Mapping
from contextvars import ContextVar
from dataclasses import dataclass, replace
from datetime import UTC, datetime
from functools import cache
from pathlib import Path
from typing import Any, NamedTuple
from uuid import uuid4

import stanza
import torch
from mouseion.v1 import normalized_corpus_pb2
from stanza.pipeline.core import DownloadMethod
from stanza.resources.common import DEFAULT_MODEL_DIR

from .french_spelling_variants import load_french_spelling_variants
from .greek_doublets import greek_doublets
from .greek_normalization import normalize_tagging_input
from .greek_tables import GREEK_LEMMA_REPAIR_UPOS, greek_lemma_repair_key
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


def _version_at_least(version: str | None, minimum: int) -> bool:
    """Report whether a numeric normalization version includes a table.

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
# Version 17 adds the separable prefixes *heran*, *hervor*, *herbei*, *herüber*,
# *hinüber*, *umher*, *dar*, *statt*, *teil* and *wider*.
GERMAN_NORMALIZATION_VERSION = "17"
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
# (ADR 0188 §2), which maps a form only to a headword of the same UPOS: *είδα*
# stops being *έδω* and becomes *βλέπω*, *βιβλία* becomes *βιβλίο*, a
# compositional passive follows its active verb, and a deponent keeps its
# *-ομαι* headword. A lemma the dictionary gives an ordinary sense keeps its
# identity, diminutives and nominalised plurals (*φτωχούς*) stay apart, the UPOS
# never changes, and the raw lemma is never touched. Version 11 drops the
# enclitic second accent from a Greek lemma that carries two acute accents (*το
# αυτοκίνητό μου* -> *αυτοκίνητο*, *ο δάσκαλός μας* -> *δάσκαλοσ*), so the
# enclitic does not create a second identity; the de-accented surface recovers the verb from the same-UPOS form
# table where the table has it, and a one-accent or diaeresis word is unchanged.
# Version 12 applies the reviewed surface, UPOS and morphology exception table
# after the form table, overriding what the dictionary-derived table cannot see:
# wrong real headwords (*ήπιε* -> *πίνω*, *κάθεται* -> *κάθομαι*), elided and
# aphaeretic forms (*'ρθω* -> *έρχομαι*, *φέρ'* -> *φέρνω*, *μ’* -> *εγώ*), and
# a reviewed UPOS where it differs (*απόψε* as ADV). The raw lemma is never
# touched. Later Greek producer repairs raise this version, and only this one,
# so an existing Greek Book is offered an Analysis update without touching
# another language.
# Version 13 folds the reviewed dictionary alt-of doublet table to the
# dictionary's main headword in the canonical lemma only (*μιλώ* -> *μιλάω*,
# *λέγω* -> *λέω*, *χτες* -> *χθες*, *φοβούμαι* -> *φοβάμαι*, *γονιός* ->
# *γονέας*), from the closed table in internal/canonicalization/
# greek_doublets.json; a true diglossic pair with its own senses (*ύδωρ*/*νερό*)
# stays separate. Version 16 normalises the tagger's input code point for code
# point: polytonic characters fold to monotonic, and an all-caps word
# lowercases with its accent restored only when the committed,
# dictionary-derived table maps its bare key to exactly one headword form
# (ADR 0188 §6). Surfaces, sentence text and every source offset stay the
# original text's. Later Greek producer repairs raise this version, and only
# this one, so an existing Greek Book is offered an Analysis update without
# touching another language.
# Version 14 recovers an opaque mediopassive's Full lemma from the closed,
# reviewed list (ADR 0188 §1): *Χάθηκα* is studied as *χάνομαι*, not *χάνω*,
# when the surface has mediopassive morphology (Voice=Pass or a written
# mediopassive ending, including an active-tagged second-person form). The raw
# lemma is never touched, a compositional passive keeps its active verb, and a
# token the form table already moved to the mediopassive is unchanged.
# Version 15 gives a lexicalised *-μένος* participle its own headword from the
# closed, dictionary-derived list of ADR 0188 §4: *κουρασμένος* stops being
# *κουράζω* and an invented *αγαπημένη* lemma becomes *αγαπημένος*. Only the
# canonical lemma changes, the analyzer's UPOS and raw lemma are kept, a
# participle the dictionary lists only as a verb form (*μορφωμένο*) stays with
# its verb, and a noun with its own headword keeps the noun identity.
GREEK_NORMALIZATION_VERSION = "16"
# The Greek normalization version that introduced the closed doublet table
# (ADR 0188 §3). An analysis stamped with an earlier version keeps the canonical
# lemma it recorded; only a new analysis applies the table.
GREEK_DOUBLETS_VERSION = 13
FRENCH_NORMALIZATION_PROFILE = "french"
# Per-version French history: internal/canonicalization/french.go. Version 11
# folds the reviewed 1990 and œ/oe spelling variants to the dictionary's main
# headword in the canonical lemma only (ADR 0187 §5).
FRENCH_NORMALIZATION_VERSION = "11"
ANCIENT_GREEK_NORMALIZATION_PROFILE = "ancient-greek"
ANCIENT_GREEK_NORMALIZATION_VERSION = "1"
LATIN_NORMALIZATION_PROFILE = "latin"
LATIN_NORMALIZATION_VERSION = "1"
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
# The shared unicode-casefold version Italian analyses stamped before the
# dedicated profile existed (internal/canonicalization/italian.go). A lookup by
# this stamp keeps the language-neutral normalization it actually recorded.
ITALIAN_LEGACY_NORMALIZATION_VERSION = "1.5.0"
# The normalization profile each served language stamps on its analyses. A new
# language or version must also be registered in Go and updated in
# nlp/testdata/normalization_profiles.json, which nlp/tests/test_normalization_profiles.py
# verifies against this producer.
NORMALIZATION_PROFILES = {
    "de": (GERMAN_NORMALIZATION_PROFILE, GERMAN_NORMALIZATION_VERSION),
    "el": (GREEK_NORMALIZATION_PROFILE, GREEK_NORMALIZATION_VERSION),
    "fr": (FRENCH_NORMALIZATION_PROFILE, FRENCH_NORMALIZATION_VERSION),
    "grc": (ANCIENT_GREEK_NORMALIZATION_PROFILE, ANCIENT_GREEK_NORMALIZATION_VERSION),
    "it": (ITALIAN_NORMALIZATION_PROFILE, ITALIAN_NORMALIZATION_VERSION),
    "la": (LATIN_NORMALIZATION_PROFILE, LATIN_NORMALIZATION_VERSION),
}
# German canonicalization version gates (internal/canonicalization/german.go):
# version 3 selects the first analyzer lemma alternative, version 4 strips edge
# decoration, and version 6 adds the reviewed pre-1996 equivalences. The
# producer's active version is later than 6 because analysis-level repairs
# raise it too, so every numeric version at or above each gate applies that rule.
GERMAN_PRIMARY_LEMMA_VERSION = 3
GERMAN_EDGE_CLEANUP_VERSION = 4
GERMAN_V6_EQUIVALENCES_VERSION = 6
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
# The French normalization version that introduced the closed spelling-variant
# table (ADR 0187 §5). An analysis stamped with an earlier version keeps the
# canonical lemma it recorded; only a new analysis applies the table.
FRENCH_SPELLING_VARIANTS_VERSION = 11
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
# A French ordinal written as digits carries one of these suffixes, optionally
# pluralised: *1er*, *2e*, *1re*, *2nd*.
FRENCH_ORDINAL_DIGIT_SURFACE = re.compile(r"^\d+(?:e|er|re|ère|ème|nd|nde)s?$")
# A French ordinal written as a Roman numeral carries a suffix too: *XIXe*,
# *IIIe*. *Le*, *Ce*, *De* and *Me* are a single Roman letter plus *e*, so a
# one-letter numeral is only an ordinal when the analyzer tags it NumType=Ord or
# it has at least two Roman letters; the surface has already lost edge
# punctuation. The suffix set is narrower than the digit one because *ère*,
# *nd* and *nde* are not written on Roman numerals, and a plural *XIXes* is not
# an ordinal.
FRENCH_ORDINAL_ROMAN_SURFACE = re.compile(r"^([IVXLCDM]+)(?:e|er|re|ème)$")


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
# Modern Greek writes its accent as tonos; a proparoxytone that takes an
# enclitic gains a second one (*το αυτοκίνητό μου*) and the analyzer keeps it
# in the lemma. The rule counts and drops the combining acute in NFD, so a
# precomposed or decomposed spelling behaves the same. A diaeresis is
# significant (*προϊόν*, *γαϊδούρι*), so a word that carries one is never
# touched.
GREEK_ACUTE = "\u0301"
GREEK_DIAERESIS = "\u0308"


def _greek_acute_accents(value: str) -> int:
    """Count a Greek word's acute accents (tonoi) in NFD."""
    return unicodedata.normalize("NFD", value).count(GREEK_ACUTE)


def _drop_greek_enclitic_acute(value: str) -> str:
    """Drop the last acute accent of a word that carries two.

    A one-accent word is returned unchanged, so a surface that does not repeat
    the enclitic accent is never de-accented.
    """
    decomposed = unicodedata.normalize("NFD", value)
    if decomposed.count(GREEK_ACUTE) < 2:
        return value
    index = decomposed.rfind(GREEK_ACUTE)
    return unicodedata.normalize("NFC", decomposed[:index] + decomposed[index + 1 :])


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
    adjective. Italian, Greek and French share this rule and differ only in
    which surfaces and tags mark the ordinal; the predicate owns the UPOS
    guard because a Greek keraia numeral can arrive as a noun, and French
    applies its surface rule whatever the analyzer's UPOS, because a *2e*
    tagged NOUN or an *XIXe* tagged ADV is still a written ordinal.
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


def _is_french_written_ordinal(token: Any) -> bool:
    if FRENCH_ORDINAL_DIGIT_SURFACE.match(token.surface):
        return True
    roman = FRENCH_ORDINAL_ROMAN_SURFACE.match(token.surface)
    if roman is None:
        return False
    return token.morphology.get("NumType") == "Ord" or len(roman.group(1)) >= 2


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
# the analyzer's own tag. French and Italian share the set.
LEMMA_EXCEPTION_UPOS = frozenset(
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
            or upos not in LEMMA_EXCEPTION_UPOS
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


def _greek_repair_key(record: dict, *, upos_closed: frozenset[str]) -> tuple[str, str]:
    """Validate one lemma/UPOS pair in a grouped table and return its key."""
    lemma = record.get("lemma")
    upos = record.get("upos")
    if not isinstance(lemma, str) or not lemma or lemma != lemma.strip():
        raise ValueError(f"malformed Greek lemma-repair record: {record!r}")
    if lemma != greek_lemma_repair_key(lemma) or not isinstance(upos, str):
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
                or lemma != greek_lemma_repair_key(lemma)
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
    if not isinstance(form, str) or not form or form != greek_lemma_repair_key(form):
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
    for record in records:
        key, target = _greek_form_record(record, headwords)
        if key in forms:
            raise ValueError(f"duplicate Greek lemma-repair form {key!r}")
        forms[key] = target
    for lemma, upos in surface_headwords.items():
        if (lemma, upos) not in headwords:
            raise ValueError(f"Greek surface headword {lemma!r} is not a headword row")
    return GreekLemmaRepair(
        forms=forms,
        headwords=headwords,
        headword_lemmas=frozenset(lemma for lemma, _upos in headwords),
        surface_headwords=surface_headwords,
    )


GREEK_LEMMA_REPAIR = load_greek_lemma_repair()


GREEK_PARTICIPLE_HEADWORDS_VERSION = "greek-participle-headwords/1"


def _greek_participle_headwords_path() -> Path:
    """Return the dictionary-derived lexicalised-participle list beside the module."""
    return Path(__file__).resolve().with_name("greek_participle_headwords.json")


@dataclass(frozen=True)
class GreekParticipleHeadwords:
    """The committed Greek participle headwords and their inflected-form map."""

    headwords: frozenset[str]
    forms: dict[str, str]


def _greek_participle_sense(sense: object, headword: str) -> None:
    """Validate one own-sense evidence row."""
    if (
        not isinstance(sense, dict)
        or not isinstance(sense.get("gloss"), str)
        or not sense["gloss"].strip()
        or not isinstance(sense.get("tags"), list)
        or any(not isinstance(tag, str) for tag in sense["tags"])
    ):
        raise ValueError(f"malformed Greek participle sense for {headword!r}: {sense!r}")


def _greek_participle_senses(record: dict, headword: str) -> None:
    """Validate one participle record's own-sense evidence."""
    senses = record.get("senses")
    if not isinstance(senses, list) or not senses:
        raise ValueError(f"the Greek participle headword {headword!r} has no senses")
    for sense in senses:
        _greek_participle_sense(sense, headword)


def _greek_participle_record_key(record: object) -> str:
    """Validate one record's headword and UPOS and return its key."""
    if not isinstance(record, dict):
        raise ValueError(f"malformed Greek participle headword record: {record!r}")
    headword = record.get("headword")
    if (
        not isinstance(headword, str)
        or not headword
        or headword != greek_lemma_repair_key(headword)
    ):
        raise ValueError(f"malformed Greek participle headword: {headword!r}")
    if record.get("upos") not in GREEK_LEMMA_REPAIR_UPOS:
        raise ValueError(f"malformed Greek participle UPOS: {record.get('upos')!r}")
    _greek_participle_senses(record, headword)
    return headword


def _greek_participle_record_forms(record: dict, headword: str) -> list[str]:
    """Validate one record's form list and return it."""
    record_forms = record.get("forms")
    if not isinstance(record_forms, list) or not record_forms:
        raise ValueError(f"the Greek participle headword {headword!r} has no forms")
    seen: set[str] = set()
    for form in record_forms:
        if (
            not isinstance(form, str)
            or not form
            or form != greek_lemma_repair_key(form)
            or form in seen
        ):
            raise ValueError(f"malformed Greek participle form: {form!r}")
        seen.add(form)
    if headword not in seen:
        raise ValueError(f"Greek participle headword {headword!r} is not in its forms")
    return record_forms


def load_greek_participle_headwords(path: Path | None = None) -> GreekParticipleHeadwords:
    """Load and validate the committed Greek lexicalised-participle list.

    ADR 0188 §4: a *-μένος* headword with its own dictionary senses gives its
    tokens the participle headword as canonical lemma, with the UPOS kept. The
    artifact maps every inflected form to its headword and records the own-sense
    evidence; the generator checks that evidence against the Dictionary index.
    The loader rejects a malformed record, a duplicate headword or form, an
    ambiguous form and a headword missing from its own forms.
    """
    with (path or _greek_participle_headwords_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    if not isinstance(document, dict) or document.get("version") != (
        GREEK_PARTICIPLE_HEADWORDS_VERSION
    ):
        raise ValueError(
            f"the Greek participle list has no {GREEK_PARTICIPLE_HEADWORDS_VERSION} version"
        )
    records = document.get("headwords")
    if not isinstance(records, list) or not records:
        raise ValueError("the Greek participle list has no headwords")
    headwords: set[str] = set()
    forms: dict[str, str] = {}
    for record in records:
        headword = _greek_participle_record_key(record)
        if headword in headwords:
            raise ValueError(f"duplicate Greek participle headword {headword!r}")
        for form in _greek_participle_record_forms(record, headword):
            existing = forms.get(form)
            if existing is not None and existing != headword:
                raise ValueError(f"duplicate Greek participle form {form!r}")
            forms[form] = headword
        headwords.add(headword)
    return GreekParticipleHeadwords(frozenset(headwords), forms)


GREEK_PARTICIPLE_HEADWORDS = load_greek_participle_headwords()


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
        key = (greek_lemma_repair_key(surface), upos, _greek_morphology_key(morphology))
        if key in exceptions:
            raise ValueError(f"duplicate Greek lemma exception {key!r}")
        exceptions[key] = (lemma, target_upos)
    return exceptions


GREEK_LEMMA_EXCEPTIONS = load_greek_lemma_exceptions()


def _greek_mediopassive_headwords_path() -> Path:
    """Return the reviewed mediopassive Full-lemma list beside the package."""
    return Path(__file__).resolve().with_name("greek_mediopassive_headwords.json")


GREEK_MEDIOPASSIVE_HEADWORDS_VERSION = "greek-mediopassive-headwords/1"


def _greek_mediopassive_record(record: dict, headwords: dict[str, str]) -> None:
    """Validate one mediopassive record and add it to the closed list."""
    active = record.get("active")
    headword = record.get("headword")
    for value in (active, headword):
        if (
            not isinstance(value, str)
            or not value
            or value != value.strip()
            or value != greek_lemma_repair_key(value)
        ):
            raise ValueError(f"malformed Greek mediopassive record: {record!r}")
    if not isinstance(active, str) or not isinstance(headword, str):
        raise ValueError(f"malformed Greek mediopassive record: {record!r}")
    if active == headword:
        raise ValueError(f"Greek mediopassive headword {headword!r} duplicates its active")
    if active in headwords:
        raise ValueError(f"duplicate Greek mediopassive active {active!r}")
    for field in ("headword_glosses", "active_glosses"):
        glosses = record.get(field)
        if (
            not isinstance(glosses, list)
            or not glosses
            or not all(isinstance(gloss, str) and gloss.strip() for gloss in glosses)
        ):
            raise ValueError(f"Greek mediopassive record {headword!r} has no {field}")
    if set(record["headword_glosses"]) == set(record["active_glosses"]):
        raise ValueError(f"Greek mediopassive record {headword!r} has no differing senses")
    headwords[active] = headword


def load_greek_mediopassive_headwords(path: Path | None = None) -> dict[str, str]:
    """Load and validate the closed, reviewed Greek mediopassive Full lemmas.

    ADR 0188 §1: the list maps the active lemma the producer leaves on a token
    to the opaque ``-ομαι`` headword that is the learner's identity. Each record
    carries its dictionary evidence — the headword's own senses and the active's
    differing senses — so the closed list is generated, evidenced and reviewed,
    not a bare allowlist. The loader rejects a malformed record, a duplicate
    active, a headword that equals its active, missing evidence and a record
    whose two sense lists do not differ.
    """
    with (path or _greek_mediopassive_headwords_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    if not isinstance(document, dict) or document.get("version") != (
        GREEK_MEDIOPASSIVE_HEADWORDS_VERSION
    ):
        raise ValueError(
            f"the Greek mediopassive headwords have no version {GREEK_MEDIOPASSIVE_HEADWORDS_VERSION}"
        )
    records = document.get("headwords")
    if not isinstance(records, list) or not records:
        raise ValueError("the Greek mediopassive headwords have no headwords")
    headwords: dict[str, str] = {}
    for record in records:
        if not isinstance(record, dict):
            raise ValueError(f"malformed Greek mediopassive record: {record!r}")
        _greek_mediopassive_record(record, headwords)
    return headwords


GREEK_MEDIOPASSIVE_HEADWORDS = load_greek_mediopassive_headwords()


# The surface endings that mark a mediopassive form. The analyzer tags a
# second-person singular *-εσαι* form Voice=Act, so recovery reads the written
# ending as well as Voice=Pass; the same read applies to every person (ADR 0188
# §1). The list is keyed by the active lemma, so a non-mediopassive surface of a
# listed active cannot match here.
GREEK_MEDIOPASSIVE_ENDINGS = (
    "ομαι",
    "εσαι",
    "εται",
    "ομαστε",
    "εστε",
    "ονται",
    "άμαι",
    "άσαι",
    "άται",
    "όμαστε",
    "άστε",
    "ούνται",
    "ιέμαι",
    "ιέσαι",
    "ιέται",
    "ιόμαστε",
    "ιέστε",
    "ιούνται",
    "ούμαι",
    "ούσαι",
    "ούται",
    "ούμαστε",
    "ούστε",
    "ομουν",
    "όμουν",
    "οσουν",
    "όσουν",
    "οταν",
    "όταν",
    "ομασταν",
    "όμασταν",
    "οσασταν",
    "όσασταν",
    "ονταν",
    "ιόμουν",
    "ιόσουν",
    "ιόταν",
    "ιόμασταν",
    "ιόσασταν",
    "ιόνταν",
    "ούμουν",
    "ούσουν",
    "ούταν",
    "ούμασταν",
    "ούσασταν",
)


def _french_compound_headwords_path() -> Path:
    """Return the reviewed French compound-headword artifact beside the package."""
    return Path(__file__).resolve().parents[2] / "french_compound_headwords.json"


# The Universal POS tags a compound-headword record may name. A record outside
# this closed set is malformed: the merge stamps the dictionary's own reading.
FRENCH_COMPOUND_UPOS = frozenset(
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
FRENCH_COMPOUND_SEPARATORS = frozenset({"-", "'", "\u2019"})
# French elides these function words before the word they introduce. A merge
# must never absorb one into the next word, so they are refused before the
# headword lookup even when the joined string is a dictionary entry
# (*d'abord*, *jusqu'à*). Content-word elisions (*presqu'île*, *aujourd'hui*,
# *quelqu'un*, *entr'ouvrir*) are not in this closed set.
FRENCH_ELIDED_FUNCTION_WORDS = frozenset(
    {
        "c'",
        "d'",
        "j'",
        "l'",
        "lorsqu'",
        "m'",
        "n'",
        "puisqu'",
        "qu'",
        "quoiqu'",
        "s'",
        "t'",
        "jusqu'",
    }
)
# A French hyphen after a verb introduces a pronoun clitic: an inversion
# (*a-t-il*, *puis-je*) or an imperative cluster (*donne-le-moi*, *vas-y*). The
# written form may be a dictionary entry, but it is a verb phrase, not one
# lexical compound, so the headword guard must not keep it whole. The closed
# suffix table is shared with the hyphenated-imperative split.
FRENCH_CLITIC_SUFFIXES = frozenset(
    {
        "-je",
        "-tu",
        "-il",
        "-elle",
        "-on",
        "-nous",
        "-vous",
        "-ils",
        "-elles",
        "-moi",
        "-toi",
        "-le",
        "-la",
        "-les",
        "-lui",
        "-leur",
        "-y",
        "-en",
        "-t-il",
        "-t-elle",
        "-t-on",
        "-t-en",
        "-t-y",
        "-m'en",
        "-t'en",
    }
)


@cache
def load_french_compound_headwords(
    path: Path | None = None,
) -> dict[str, tuple[str, str]]:
    """Load and validate the reviewed French compound-headword artifact.

    The artifact is closed: each key is a single word joined by a hyphen or an
    internal apostrophe, and each value is the dictionary's current headword and
    its Universal POS. The producer cannot read the SQLite dictionary index at
    serve time, so this committed derivation from the same Kaikki dump is the
    only headword evidence a re-merge may consult.
    """
    with (path or _french_compound_headwords_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    if not isinstance(document, dict) or document.get("version") != ("french-compound-headwords/1"):
        raise ValueError("the French compound-headword artifact has an unknown version")
    records = document.get("headwords")
    if not isinstance(records, dict) or not records:
        raise ValueError("the French compound-headword artifact has no headwords")
    headwords: dict[str, tuple[str, str]] = {}
    for surface, record in records.items():
        if (
            not isinstance(surface, str)
            or not surface
            or surface != surface.strip()
            or surface != surface.casefold()
            or "\u2019" in surface
            or any(character.isspace() for character in surface)
            or not any(separator in surface[1:-1] for separator in FRENCH_COMPOUND_SEPARATORS)
            or not isinstance(record, list)
            or len(record) != 2
            or not all(isinstance(value, str) and value for value in record)
        ):
            raise ValueError(f"malformed French compound headword: {surface!r} -> {record!r}")
        lemma, upos = record
        if (
            lemma != lemma.strip()
            or lemma != lemma.casefold()
            or any(character.isspace() for character in lemma)
        ):
            raise ValueError(f"malformed French compound lemma: {surface!r} -> {lemma!r}")
        if upos not in FRENCH_COMPOUND_UPOS:
            raise ValueError(f"unknown French compound UPOS: {surface!r} -> {upos!r}")
        headwords[surface] = (lemma, upos)
    return headwords


def french_compound_headwords() -> dict[str, tuple[str, str]]:
    """Return the reviewed French compound-headword lexicon, loaded once."""
    return load_french_compound_headwords()


def _french_nfc_folded_surface(text: str) -> str:
    """Return a French written form NFC-composed and folded for table lookups.

    NFC composition comes first so a decomposed surface matches the composed
    keys of the compound and lemma-exception tables.
    """
    return (
        _clean_surface(unicodedata.normalize("NFC", text))
        .casefold()
        .replace(FRENCH_TYPOGRAPHIC_APOSTROPHE, "'")
    )


def french_hyphenates_a_clitic(surface: str) -> bool:
    """Say whether a French written form ends in a pronoun clitic chain."""
    folded = _french_nfc_folded_surface(surface)
    return any(folded.endswith(suffix) for suffix in FRENCH_CLITIC_SUFFIXES)


def french_compound_headword(surface: str) -> tuple[str, str] | None:
    """Return a French compound word's current headword and UPOS, or None.

    This is the shared headword guard: a component the analyzer split at the
    same hyphen or apostrophe is one dictionary word and must not be split (or
    must be rejoined), while a form the dictionary does not hold stays as the
    analyzer produced it. A hyphenated verb plus clitic (*a-t-il*,
    *appelez-vous*, *excusez-moi*) is a verb phrase even when the dictionary
    lists the written form, so the guard refuses it; a noun that happens to end
    in a clitic-looking word (*rendez-vous*) is still a compound.
    """
    folded = _french_nfc_folded_surface(surface)
    entry = french_compound_headwords().get(folded)
    if entry is None:
        return None
    _lemma, upos = entry
    if upos in {"VERB", "AUX", "INTJ"} and french_hyphenates_a_clitic(folded):
        return None
    return entry


def french_is_elided_function_word(surface: str) -> bool:
    """Say whether a French surface is an elided function word that never merges."""
    return _french_nfc_folded_surface(surface) in FRENCH_ELIDED_FUNCTION_WORDS


# The closed clitic suffixes a hyphenated imperative cluster may carry (#3907).
# Longest first, so a chained cluster is stripped one pronoun at a time
# (*donne-le-moi* loses *-moi*, then *-le*). The headword guard's
# FRENCH_CLITIC_SUFFIXES also names the inversion subject pronouns *-je*, *-tu*,
# *-il*, *-elle*, *-on*, *-ils*, *-elles* and the euphonic *-t-* forms the
# analyzer already splits; those are absent here. *-nous* and *-vous* stay
# because they also form object imperatives (*donne-nous*, *dites-vous*) and the
# analyzer sometimes leaves an inversion whole (*êtes-vous*).
FRENCH_IMPERATIVE_CLITIC_SUFFIXES = (
    "-t'en",
    "-m'en",
    "-nous",
    "-vous",
    "-leur",
    "-moi",
    "-toi",
    "-lui",
    "-les",
    "-la",
    "-le",
    "-en",
    "-y",
)
# The analyzer readings a whole clitic cluster may carry. A noun, adjective or
# adverb reading means the written form is a lexical compound (*rendez-vous*),
# never a verb phrase, so the split is refused; a dictionary headword is refused
# by the shared guard even when its recorded class is verb-like.
FRENCH_CLITIC_HOST_UPOS = frozenset({"INTJ", "VERB", "AUX"})
# Reviewed French host forms whose infinitive the regular ending rule cannot
# recover (aller, prendre, dire and the other irregulars). Every value is in the
# committed French Study frequency table, so a recovered lemma is always a word
# the learner could study; an unreviewed form falls through to the ending rule
# and is rejected when no candidate is in that table.
FRENCH_IMPERATIVE_HOST_LEMMAS = {
    "va": "aller",
    "vas": "aller",
    "allons": "aller",
    "allez": "aller",
    "avons": "avoir",
    "avez": "avoir",
    "sommes": "être",
    "êtes": "être",
    "fais": "faire",
    "faisons": "faire",
    "faites": "faire",
    "dis": "dire",
    "disons": "dire",
    "dites": "dire",
    "pouvons": "pouvoir",
    "pouvez": "pouvoir",
    "voulons": "vouloir",
    "voulez": "vouloir",
    "savons": "savoir",
    "savez": "savoir",
    "prends": "prendre",
    "prenons": "prendre",
    "prenez": "prendre",
    "mets": "mettre",
    "mettons": "mettre",
    "mettez": "mettre",
    "tiens": "tenir",
    "tenons": "tenir",
    "tenez": "tenir",
    "viens": "venir",
    "venons": "venir",
    "venez": "venir",
    "vois": "voir",
    "voyons": "voir",
    "voyez": "voir",
    "crois": "croire",
    "croyons": "croire",
    "croyez": "croire",
    "souviens": "souvenir",
    "taisez": "taire",
    # Future forms: the ending rule cannot recover these, and an unreviewed
    # *-rons/-rez/-ront* host is rejected rather than guessed (*ferons* must
    # never become the unrelated verb *ferrer*).
    "ferons": "faire",
    "ferez": "faire",
    "serons": "être",
    "serez": "être",
    "aurons": "avoir",
    "aurez": "avoir",
    "irons": "aller",
    "irez": "aller",
    "pourrons": "pouvoir",
    "pourrez": "pouvoir",
    "voudrons": "vouloir",
    "voudrez": "vouloir",
    "saurons": "savoir",
    "saurez": "savoir",
    "viendrons": "venir",
    "viendrez": "venir",
    "verrons": "voir",
    "verrez": "voir",
    "dirons": "dire",
    "direz": "dire",
    "prendrons": "prendre",
    "prendrez": "prendre",
    "mettrons": "mettre",
    "mettrez": "mettre",
}
# Closed-list hosts that are not verbs: a preposition or conjunction before a
# clitic-looking word is never an imperative (*chez-nous*, *sans-gêne*). The
# ending rule could otherwise invent a verb from the host (*chez* -> *cher*).
FRENCH_CLITIC_NONVERB_HOSTS = frozenset(
    {
        "après",
        "chez",
        "contre",
        "depuis",
        "dès",
        "durant",
        "entre",
        "malgré",
        "parmi",
        "pendant",
        "selon",
        "sans",
        "sous",
        "vers",
        "voici",
        "voilà",
    }
)
# The canonical lemma of each clitic word the split emits. An elided clitic is
# two words (*t'en*, *m'en*), each with the full pronoun as its lemma.
FRENCH_CLITIC_LEMMAS = {
    "nous": "nous",
    "vous": "vous",
    "moi": "moi",
    "toi": "toi",
    "le": "le",
    "la": "la",
    "les": "les",
    "lui": "lui",
    "leur": "leur",
    "y": "y",
    "en": "en",
    "t'": "te",
    "m'": "me",
}


def _french_host_lemmas(host: str) -> list[str]:
    """Return infinitive candidates for a French verb form before a clitic."""
    reviewed = FRENCH_IMPERATIVE_HOST_LEMMAS.get(host)
    if reviewed is not None:
        return [reviewed]
    if host in FRENCH_CLITIC_NONVERB_HOSTS:
        return []
    if host.endswith(("rons", "rez", "ront", "rai", "ras", "ra")):
        # A future or conditional form whose infinitive the ending rule cannot
        # recover. An unreviewed one is left whole rather than guessed.
        return []
    candidates: list[str] = []
    if host.endswith("ez") and len(host) > 2:
        candidates += [host[:-2] + "er", host[:-2] + "re", host[:-2] + "ir"]
    if host.endswith("ons") and len(host) > 3:
        candidates += [host[:-3] + "er", host[:-3] + "re", host[:-3] + "ir"]
    if host.endswith("es") and len(host) > 2:
        candidates.append(host[:-2] + "er")
    if host.endswith(("is", "it")) and len(host) > 2:
        candidates += [host[:-1] + "re", host[:-1] + "r"]
    if host.endswith("s") and len(host) > 1:
        candidates += [host[:-1] + "re", host[:-1] + "ir"]
    if host.endswith("e") and len(host) > 1:
        candidates.append(host[:-1] + "er")
    return candidates


def _french_clitic_host_lemma(host: str) -> str | None:
    """Return the host verb lemma a clitic chain identifies, or None.

    The reviewed irregular table decides the forms the ending rule cannot
    recover; otherwise the infinitive candidates are filtered by the committed
    French Study frequency table, so an invented stem never becomes a word.
    """
    table = french_study_frequency()
    candidates = [lemma for lemma in _french_host_lemmas(host) if lemma in table]
    if not candidates:
        return None
    return max(candidates, key=lambda lemma: (table[lemma], lemma))


def _french_clitic_host(surface: str, upos: str) -> tuple[str, list[str]] | None:
    """Return a cluster's folded host and clitic chain, or None.

    The guards are all here: a verb-like analyzer reading, no dictionary
    compound (the shared #3906 guard), offsets that index the word text
    unchanged, and at least one closed suffix with a two-letter host left.
    """
    if upos not in FRENCH_CLITIC_HOST_UPOS or french_compound_headword(surface) is not None:
        return None
    cleaned = _clean_surface(surface)
    remaining = cleaned.casefold().replace(FRENCH_TYPOGRAPHIC_APOSTROPHE, "'")
    if cleaned != surface or len(remaining) != len(cleaned):
        # The cut offsets index the analyzer's word text; edge decoration or a
        # length-changing fold would shift them, so the form is left alone.
        return None
    segments: list[str] = []
    while True:
        suffix = next(
            (
                candidate
                for candidate in FRENCH_IMPERATIVE_CLITIC_SUFFIXES
                if remaining.endswith(candidate)
            ),
            None,
        )
        if suffix is None:
            break
        host = remaining[: -len(suffix)]
        if len(host) < 2:
            return None
        segments.insert(0, suffix[1:])
        remaining = host
    if not segments:
        return None
    return remaining, segments


def french_clitic_split(surface: str, upos: str) -> tuple[int, tuple[str, ...], str] | None:
    """Return a hyphenated cluster's host length, clitics and host lemma.

    A form is split only when the analyzer left the whole cluster as one
    verb-like word, the joined written form is not a dictionary compound
    (the shared #3906 guard), a chain of closed clitic suffixes ends it, and the
    host restores to a verb lemma in the Study frequency table. The host length
    is in folded characters; the emitted words are cut from ``surface`` at that
    boundary so the source spelling is preserved.
    """
    host = _french_clitic_host(surface, upos)
    if host is None:
        return None
    remaining, segments = host
    lemma = _french_clitic_host_lemma(remaining)
    if lemma is None:
        return None
    return len(remaining), tuple(segments), lemma


def _french_study_frequency_path() -> Path:
    """Return the committed French Study frequency table, repo copy first."""
    repository = (
        Path(__file__).resolve().parents[3] / "internal" / "domain" / "studyfrequency" / "fr.txt"
    )
    container = Path("/src/internal/domain/studyfrequency/fr.txt")
    return repository if repository.is_file() else container


@cache
def french_study_frequency() -> dict[str, float]:
    """Load the committed French Study frequency table as form to Zipf score.

    The table is the Study gate's source of truth and the only lexicon a lemma
    exception may consult; an invented lemma absent from it is rejected, so an
    exception never adds a word the learner could not study.
    """
    with _french_study_frequency_path().open(encoding="utf-8") as source:
        table = {}
        for line in source:
            form, separator, zipf = line.partition("\t")
            if separator and form:
                table[form] = float(zipf)
    if not table:
        raise ValueError("the French Study frequency table is empty")
    return table


def _french_lemma_exceptions_path() -> Path:
    """Return the reviewed French lemma-exception table beside the package."""
    return Path(__file__).resolve().parents[2] / "french_lemma_exceptions.json"


# A French exception keyed by folded surface, analyzer UPOS and reviewed
# morphology; its value is the reviewed repair.
FrenchLemmaExceptionKey = tuple[str, str, tuple[tuple[str, str], ...]]


@dataclass(frozen=True)
class FrenchLemmaException:
    """One reviewed French lemma repair and its optional head guard.

    A guard restricts the repair to a reviewed construction: the token's head
    must carry the named lemma (``faire``) through one of the reviewed
    dependencies (``obj`` or ``xcomp``). *Semblant* under *faire* is a noun; a
    participle or gerund of *sembler* is not.
    """

    lemma: str
    target_upos: str | None = None
    head_lemma: str | None = None
    head_dependencies: frozenset[str] = frozenset()


def _valid_french_lemma_exception_morphology(morphology: object) -> bool:
    """Whether a reviewed morphology key is a non-empty string mapping."""
    return isinstance(morphology, dict) and all(
        isinstance(name, str) and name and isinstance(value, str) and value
        for name, value in morphology.items()
    )


def _valid_french_lemma_exception_target_upos(target_upos: object) -> bool:
    """Whether an optional reviewed UPOS is absent or a known tag."""
    return target_upos is None or (
        isinstance(target_upos, str) and target_upos in LEMMA_EXCEPTION_UPOS
    )


def _french_lemma_exception_head(
    record: object,
) -> tuple[str | None, frozenset[str]]:
    """Read a record's optional head guard: a lemma and its dependencies.

    An absent guard is valid and matches any head. A guard must name a non-empty
    lemma and at least one dependency, so a review can never half-restrict a
    repair and quietly widen it back to every token.
    """
    head = record.get("head") if isinstance(record, dict) else None
    if head is None:
        return None, frozenset()
    if not isinstance(head, dict):
        raise ValueError(f"malformed French lemma exception: {record!r}")
    lemma = head.get("lemma")
    dependencies = head.get("dependencies")
    well_formed_dependencies = isinstance(dependencies, list) and all(
        isinstance(dependency, str) and dependency and dependency.strip() == dependency
        for dependency in dependencies
    )
    if (
        not isinstance(lemma, str)
        or not lemma
        or lemma != lemma.strip()
        or not well_formed_dependencies
        or not dependencies
    ):
        raise ValueError(f"malformed French lemma exception: {record!r}")
    return lemma, frozenset(dependencies)


def load_french_lemma_exceptions(
    path: Path | None = None,
) -> dict[FrenchLemmaExceptionKey, FrenchLemmaException]:
    """Load and validate the reviewed French lemma-exception table.

    The table repairs an analyzer lemma error on a correctly tokenized word,
    keyed by the cleaned surface, its UPOS and a reviewed morphology subset
    (``VerbForm=Part``). A record may also set the reviewed UPOS and an optional
    head guard. A malformed record or an override target absent from the
    committed Study frequency table is an error, so an exception can only name a
    word the learner could study.
    """
    with (path or _french_lemma_exceptions_path()).open(encoding="utf-8") as source:
        document = json.load(source)
    records = document.get("exceptions") if isinstance(document, dict) else None
    if not isinstance(records, list) or not records:
        raise ValueError("the French lemma-exception table has no exceptions")
    frequency = french_study_frequency()
    exceptions: dict[FrenchLemmaExceptionKey, FrenchLemmaException] = {}
    for record in records:
        if not isinstance(record, dict):
            raise ValueError(f"malformed French lemma exception: {record!r}")
        surface = record.get("surface")
        upos = record.get("upos")
        lemma = record.get("lemma")
        morphology = record.get("morphology", {})
        target_upos = record.get("pos")
        if (
            not isinstance(surface, str)
            or not surface
            or surface != surface.strip()
            or not isinstance(upos, str)
            or upos not in LEMMA_EXCEPTION_UPOS
            or not isinstance(lemma, str)
            or not lemma
            or lemma != lemma.strip()
            or not _valid_french_lemma_exception_morphology(morphology)
            or not _valid_french_lemma_exception_target_upos(target_upos)
        ):
            raise ValueError(f"malformed French lemma exception: {record!r}")
        head_lemma, head_dependencies = _french_lemma_exception_head(record)
        key = (surface.casefold(), upos, tuple(sorted(morphology.items())))
        if key in exceptions:
            raise ValueError(f"duplicate French lemma exception {key!r}")
        if lemma not in frequency:
            raise ValueError(
                f"French lemma exception {surface!r} -> {lemma!r} "
                "is not in the Study frequency table"
            )
        exceptions[key] = FrenchLemmaException(
            lemma=lemma,
            target_upos=target_upos,
            head_lemma=head_lemma,
            head_dependencies=head_dependencies,
        )
    return exceptions


FRENCH_LEMMA_EXCEPTIONS = load_french_lemma_exceptions()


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

# French negation. Stanza gives a *plus* that takes part in a negation
# (ne…plus, plus jamais, non plus) the feature Polarity=Neg, and never gives it
# to the comparative or quantitative *plus* (plus étroit, plus d'un million).
# The producer retags that token as PART, UD's negation particle, so
# eligibility, which sees only lemma and UPOS, keeps it out of vocabulary while
# the raw lemma and the source text stay untouched. The rule is a closed list:
# *guère* and *jamais* also carry Polarity=Neg and stay vocabulary.
FRENCH_NEGATION_PARTICLES = frozenset({"plus"})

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


def french_spelling_variants() -> dict[str, str]:
    """Return the reviewed French spelling-variant table, loaded once."""
    return load_french_spelling_variants()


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
        "dar",
        "durch",
        "ein",
        "empor",
        "entgegen",
        "fest",
        "fort",
        "frei",
        "gegen",
        "her",
        "heran",
        "herab",
        "herauf",
        "heraus",
        "herbei",
        "herein",
        "herüber",
        "herum",
        "herunter",
        "hervor",
        "hin",
        "hinab",
        "hinauf",
        "hinaus",
        "hinein",
        "hinüber",
        "hinweg",
        "hinunter",
        "hinzu",
        "hinter",
        "heim",
        "los",
        "mit",
        "nach",
        "nieder",
        "statt",
        "teil",
        "über",
        "um",
        "umher",
        "umhin",
        "unter",
        "vor",
        "voran",
        "vorbei",
        "voraus",
        "vorüber",
        "weg",
        "weiter",
        "wider",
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


# Stanza calls the tokenizer post-processor with token texts only, never the
# document, so the source text rides along in a context variable that
# Producer.analyze sets around the pipeline call. It lets the semicolon rule
# tell an in-paragraph cut from a paragraph break.
_french_source_text: ContextVar[str] = ContextVar("french_source_text", default="")
# A blank line separates paragraphs in extracted unit text; a single newline is
# an authorial line break inside a paragraph.
_FRENCH_PARAGRAPH_BREAK = re.compile(r"\n[^\S\n]*\n")


def _source_token_spans(
    sentences: list[list[TokenizerToken]], source_text: str
) -> list[list[tuple[int, int]]] | None:
    """Locate every token in its source text, in the order Stanza reassembles them."""
    spans: list[list[tuple[int, int]]] = []
    position = 0
    for tokens in sentences:
        sentence_spans: list[tuple[int, int]] = []
        for token in tokens:
            text = _dialogue_token_text(token)
            start = source_text.find(text, position)
            if start < 0:
                return None
            sentence_spans.append((start, start + len(text)))
            position = start + len(text)
        spans.append(sentence_spans)
    return spans


def _semicolon_continues(
    previous: list[TokenizerToken],
    current: list[TokenizerToken],
    *,
    source_text: str,
    previous_span: tuple[int, int] | None,
    current_span: tuple[int, int] | None,
) -> bool:
    """Detect a French sentence cut straight after a semicolon.

    A semicolon joins two clauses of one sentence. The tokenizer sometimes
    splits after it, and a lower-case start on the next sentence proves the
    cut is not a real boundary; a capitalised start opens a new sentence. A
    semicolon that ends a paragraph stays sentence-final even when the next
    paragraph starts lower-case.
    """
    if not previous or not current:
        return False
    if _dialogue_token_text(previous[-1]) != ";":
        return False
    if not _dialogue_begins_lowercase(current[0]):
        return False
    if source_text and previous_span is not None and current_span is not None:
        gap = source_text[previous_span[1] : current_span[0]]
        if _FRENCH_PARAGRAPH_BREAK.search(gap):
            return False
    return True


def _merge_semicolon_sentences(
    sentences: list[list[TokenizerToken]], source_text: str
) -> list[list[TokenizerToken]]:
    """Rejoin a sentence cut after a semicolon with its lower-case continuation."""
    spans = _source_token_spans(sentences, source_text) if source_text else None
    merged: list[list[TokenizerToken]] = []
    previous_span: tuple[int, int] | None = None
    for index, tokens in enumerate(sentences):
        current_start = spans[index][0] if spans and spans[index] else None
        current_end = spans[index][-1] if spans and spans[index] else None
        if merged and _semicolon_continues(
            merged[-1],
            tokens,
            source_text=source_text,
            previous_span=previous_span,
            current_span=current_start,
        ):
            merged[-1].extend(tokens)
        else:
            merged.append(list(tokens))
        previous_span = current_end
    return merged


def merge_french_dialogue_sentences(
    sentences: list[list[TokenizerToken]],
    *,
    source_text: str | None = None,
) -> list[list[TokenizerToken]]:
    """Rejoin French sentences that Stanza's tokenizer splits.

    Stanza splits a closing guillemet off the sentence it closes, sometimes
    emits an opening guillemet as its own sentence, splits a dialogue dash
    incise such as ``demanda-t-il`` from the spoken sentence, and sometimes
    emits a leading dialogue dash (an em dash, en dash or horizontal bar) as
    its own sentence. It also splits after a semicolon in running prose, which
    cuts one sentence into two fragments. Rejoining them here, at the
    tokenizer boundary, keeps each representative sentence whole and leaves
    the downstream processors to analyze one complete sentence. A semicolon
    followed by a capitalised start is a real boundary and stays split, as
    does one that ends a paragraph. ``source_text`` defaults to the document
    text Producer.analyze carries in ``_french_source_text``.
    """
    text = _french_source_text.get() if source_text is None else source_text
    return _merge_semicolon_sentences(
        _merge_dialogue_sentences(
            sentences,
            closing_quotes=FRENCH_CLOSING_GUILLEMETS,
            incise_boundaries=FRENCH_INCISE_BOUNDARY,
            incise_after_leading_dash=False,
        ),
        text,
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


def _processor_model(processors: Mapping[str, Any], name: str) -> Any:
    processor = processors.get(name)
    return getattr(getattr(processor, "trainer", None), "model", None)


def _character_states_match(ner_state: Mapping[str, Any], pos_state: Mapping[str, Any]) -> bool:
    if ner_state.keys() != pos_state.keys():
        return False
    return all(
        isinstance(value, torch.Tensor)
        and isinstance(pos_state[key], torch.Tensor)
        and torch.equal(value, pos_state[key])
        for key, value in ner_state.items()
    )


def _share_word_vectors(ner_model: Any, foundation_cache: Any) -> None:
    weight = getattr(getattr(ner_model, "word_emb", None), "weight", None)
    if weight is None:
        return
    pretrains = getattr(foundation_cache, "pretrains", None) or {}
    for pretrain in pretrains.values():
        embedding = getattr(pretrain, "emb", None)
        if embedding is None:
            continue
        if embedding.shape == weight.shape and torch.equal(weight, embedding):
            weight.data = embedding
            return


def _share_named_entity_weights(pipeline: Any) -> None:
    """Let a pipeline's named-entity model reuse equal weights it already holds.

    A missing processor, trainer, model or attribute and an unequal weight are
    all left alone silently: a future Stanza or model change only loses the
    sharing and never breaks the pipeline.
    """
    processors = getattr(pipeline, "processors", None) or {}
    ner_model = _processor_model(processors, "ner")
    if ner_model is None:
        return

    _share_word_vectors(ner_model, getattr(pipeline, "foundation_cache", None))
    pos_model = _processor_model(processors, "pos")
    for attribute in ("charmodel_forward", "charmodel_backward"):
        ner_charmodel = getattr(ner_model, attribute, None)
        pos_charmodel = getattr(pos_model, attribute, None)
        if ner_charmodel is None or pos_charmodel is None:
            continue
        if _character_states_match(ner_charmodel.state_dict(), pos_charmodel.state_dict()):
            setattr(ner_model, attribute, pos_charmodel)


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
    pipeline = stanza.Pipeline(**kwargs)
    _share_named_entity_weights(pipeline)
    return pipeline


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


def _clean_edges(value: str, preserved: Collection[str], categories: Collection[str]) -> str:
    """Strip Unicode category decoration from both edges, keeping standalone tokens."""

    def is_edge_decoration(character: str) -> bool:
        return character not in preserved and unicodedata.category(character)[0] in categories

    start, end = 0, len(value)
    while start < end and is_edge_decoration(value[start]):
        start += 1
    while end > start and is_edge_decoration(value[end - 1]):
        end -= 1
    return value[start:end] or value


def _clean_surface(surface: str) -> str:
    """Remove Unicode punctuation/symbol edges while preserving lexical internals."""
    # Apostrophes are lexical in elided forms such as Italian L' and dell'.
    return _clean_edges(surface, {"'", "’"}, {"P", "S"})


def _clean_german_edges(value: str) -> str:
    """Strip the German policy's configured edge decoration, as Go does."""
    edge_cleanup = GERMAN_NORMALIZATION_POLICY["edge_cleanup"]
    return _clean_edges(
        value,
        edge_cleanup["preserve_characters"],
        edge_cleanup["strip_unicode_categories"],
    )


def _simple_lower(value: str) -> str:
    """Lowercase code point by code point, matching Go's strings.ToLower.

    Unicode's only lowercase expansion is U+0130, whose simple mapping is i;
    Python's str.lower would expand it to i plus a combining dot above.
    """
    return "".join("i" if character == "\u0130" else character.lower() for character in value)


def _canonical_unicode_casefold_lemma(lemma: str) -> str:
    """Apply the language-neutral profile's whitespace, NFC, and case folding."""
    joined = " ".join(lemma.split())
    return unicodedata.normalize("NFC", joined).casefold()


def _lemma_alternatives(lemma: str) -> list[str]:
    """Return the usable pipe-separated lemma alternatives in order."""
    return [
        alternative for alternative in (part.strip() for part in lemma.split("|")) if alternative
    ]


def _primary_lemma(lemma: str) -> str:
    """Return the first usable alternative from Stanza's pipe lemma form."""
    alternatives = _lemma_alternatives(lemma)
    if len(set(alternatives)) > 1:
        logger.warning(
            "analyzer returned differing lemma alternatives; using the first",
            extra={"raw_lemma": lemma, "lemma_alternatives": alternatives},
        )
    return alternatives[0] if alternatives else ""


def _first_lemma_alternative(lemma: str) -> str:
    """Return the first usable pipe-separated alternative without logging."""
    alternatives = _lemma_alternatives(lemma)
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
    """An analyzer word the producer rebuilds for a language repair."""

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
    raw_lemma: str | None = None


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
                    raw_lemma=getattr(word, "lemma", None) or getattr(word, "text", ""),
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
                    raw_lemma=getattr(word, "lemma", None) or getattr(word, "text", ""),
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


def _remap_merged_heads(tokens: list[Any], remap: dict[int, int]) -> None:
    """Point every head that named a dropped merged fragment at its kept word."""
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
    _remap_merged_heads(repaired, remap)
    return repaired


def _single_word(token: Any) -> Any | None:
    """Return a token's only word, or None when it has several or none."""
    words = getattr(token, "words", [])
    return words[0] if len(words) == 1 else None


def _french_boundary_is_tight(left: Any, right: Any) -> bool:
    """Say whether two tokens are adjacent with no source character between."""
    left_end = getattr(left, "end_char", None)
    right_start = getattr(right, "start_char", None)
    return left_end is not None and right_start is not None and left_end == right_start


def _french_joined_surface(tokens: list[Any], first: int, last: int) -> str | None:
    """Return a token run's written form, or None when it holds whitespace.

    Analyzer offsets are document-global, so the written form comes from the
    tokens themselves rather than from a slice of the sentence text.
    """
    joined = "".join(str(getattr(token, "text", "")) for token in tokens[first : last + 1])
    if not joined or any(character.isspace() for character in joined):
        return None
    return joined


def _french_split_reads_as_imperative_clitic(tokens: list[Any], first: int) -> bool:
    """Say whether a split run is an imperative verb plus a clitic.

    *Rendez-vous* in *Rendez-vous à la gare* is the imperative of *se rendre*,
    so its split reading (a VERB/AUX host with ``Mood=Imp`` followed by a
    clitic from the #3907 table) must not be re-merged into the noun
    *rendez-vous*. It belongs to the imperative split or stays as analysed.
    """
    head = _single_word(tokens[first])
    if head is None or head.upos not in {"VERB", "AUX"}:
        return False
    if _morphology(getattr(head, "feats", None)).get("Mood") != "Imp":
        return False
    position = first
    while position + 1 < len(tokens) and _french_boundary_is_tight(
        tokens[position], tokens[position + 1]
    ):
        position += 1
        word = _single_word(tokens[position])
        if word is None:
            return False
        if not word.upos or word.upos == "PUNCT":
            continue
        surface = _clean_surface(
            str(getattr(word, "text", "") or getattr(tokens[position], "text", ""))
        )
        folded = surface.casefold().replace(FRENCH_TYPOGRAPHIC_APOSTROPHE, "'")
        return f"-{folded.lstrip('-')}" in FRENCH_IMPERATIVE_CLITIC_SUFFIXES
    return False


def _french_compound_run(tokens: list[Any], first: int) -> tuple[int, tuple[str, str]] | None:
    """Return the longest compound headword run starting at one lexical token."""
    head = _single_word(tokens[first])
    if head is None or not head.upos or head.upos == "PUNCT":
        return None
    if french_is_elided_function_word(getattr(head, "text", "")):
        return None
    best: tuple[int, tuple[str, str]] | None = None
    last = first
    while last + 1 < len(tokens):
        if not _french_boundary_is_tight(tokens[last], tokens[last + 1]):
            break
        last += 1
        word = _single_word(tokens[last])
        if word is None:
            break
        if not word.upos or word.upos == "PUNCT":
            continue
        joined = _french_joined_surface(tokens, first, last)
        if joined is None:
            break
        entry = french_compound_headword(joined)
        if entry is not None:
            best = (last, entry)
    return best


def _merge_french_compound(
    tokens: list[Any], first: int, last: int, entry: tuple[str, str]
) -> tuple[_SyntheticToken, dict[int, int]]:
    """Rebuild one split French compound as the dictionary's single word.

    The fragment whose analyzer reading the dictionary's part of speech matches
    keeps its id, dependency and morphology, so the compound lands where the
    analyzer put the word inside it; every dropped fragment's id is remapped.
    """
    lemma, upos = entry
    parts = [tokens[index].words[0] for index in range(first, last + 1)]
    # The rightmost reading that matches the dictionary's part of speech is the
    # compound's lexical head (*ouvrit* after the dated *entr'*), so its
    # morphology describes the joined word.
    source = next((word for word in reversed(parts) if word.upos == upos), parts[-1])
    written = _french_joined_surface(tokens, first, last) or "".join(
        getattr(part, "text", "") for part in parts
    )
    start = getattr(tokens[first], "start_char", None)
    end = getattr(tokens[last], "end_char", None)
    kept_id = getattr(source, "id", None) or 0
    dropped = {
        word.id for word in parts if getattr(word, "id", None) is not None and word.id != kept_id
    }
    remap = dict.fromkeys(dropped, kept_id)
    head = getattr(source, "head", 0)
    deprel = str(getattr(source, "deprel", ""))
    if head in dropped or head == kept_id:
        # The source fragment's own governor is inside the compound (*ouvrit*
        # heads to the dropped *entr'*), so take a governor from outside it.
        outside = next(
            (
                word
                for word in parts
                if getattr(word, "head", 0) not in dropped and getattr(word, "head", 0) != kept_id
            ),
            None,
        )
        head = getattr(outside, "head", 0) if outside is not None else 0
        deprel = str(getattr(outside, "deprel", "root")) if outside is not None else "root"
    return (
        _SyntheticToken(
            text=written,
            start_char=start,
            end_char=end,
            words=[
                _SyntheticWord(
                    text=written,
                    lemma=lemma,
                    raw_lemma=getattr(source, "lemma", None) or getattr(source, "text", ""),
                    upos=upos,
                    feats=getattr(source, "feats", None),
                    start_char=start,
                    end_char=end,
                    id=kept_id,
                    head=head,
                    deprel=deprel,
                    xpos=getattr(source, "xpos", None),
                )
            ],
        ),
        remap,
    )


def repair_french_compound_tokens(tokens: list[Any]) -> list[Any]:
    """Rejoin a French compound the analyzer split at a hyphen or apostrophe.

    Adjacent words with no space between them are re-merged only when the joined
    written form is a committed dictionary headword, and the canonical lemma is
    the dictionary's current headword (*entr'ouvrit* -> *entrouvrir*). Elided
    function words (*l'*, *d'*, *qu'*, *jusqu'*) never merge.
    """
    repaired: list[Any] = []
    remap: dict[int, int] = {}
    index = 0
    while index < len(tokens):
        if _french_split_reads_as_imperative_clitic(tokens, index):
            repaired.append(tokens[index])
            index += 1
            continue
        matched = _french_compound_run(tokens, index)
        if matched is None:
            repaired.append(tokens[index])
            index += 1
            continue
        last, entry = matched
        merged, dropped = _merge_french_compound(tokens, index, last, entry)
        repaired.append(merged)
        remap.update(dropped)
        index = last + 1
    _remap_merged_heads(repaired, remap)
    return repaired


def _french_clitic_word_spans(
    written: str, host_length: int, segments: tuple[str, ...]
) -> list[tuple[str, int, int]]:
    """Cut the written cluster into (surface, start, end) words.

    The verb is the host prefix; each clitic follows one separating hyphen. An
    elided *t'en*/*m'en* is two words (*t'* + *en*), so the emitted words match
    the way the analyzer tokenizes *Va-t'en*.
    """
    words = [(written[:host_length], 0, host_length)]
    cursor = host_length
    for segment in segments:
        cursor += 1
        end = cursor + len(segment)
        if segment in {"t'en", "m'en"}:
            words.append((written[cursor : cursor + 2], cursor, cursor + 2))
            words.append((written[cursor + 2 : end], cursor + 2, end))
        else:
            words.append((written[cursor:end], cursor, end))
        cursor = end
    return words


def _split_french_clitic_token(
    token: Any,
    word: Any,
    written: str,
    split: tuple[int, tuple[str, ...], str],
    next_id: int,
) -> tuple[_SyntheticToken, int] | None:
    """Rebuild one whole imperative cluster as its verb and clitic words.

    The verb keeps the analyzer word's id, governor and relation, so the
    cluster stays where the analyzer put it; each clitic is a PRON headed by
    that verb. A word without analyzer offsets is left alone rather than given
    a dangling span.
    """
    host_length, segments, lemma = split
    feats = getattr(word, "feats", None)
    morphology = _morphology(feats)
    base = getattr(word, "start_char", None)
    start = getattr(token, "start_char", None) or base
    end = getattr(token, "end_char", None) or getattr(word, "end_char", None)
    if base is None or start is None or end is None:
        return None
    kept_id = getattr(word, "id", None)
    if kept_id is None:
        kept_id = next_id
        next_id += 1
    spans = _french_clitic_word_spans(written, host_length, segments)
    host_surface, host_start, host_end = spans[0]
    # An inversion's host is the auxiliary *être* (*êtes-vous*), which must stay
    # AUX so eligibility still counts it; only an INTJ or VERB host becomes VERB.
    host_upos = "AUX" if getattr(word, "upos", "") == "AUX" else "VERB"
    synthetic_words = [
        _SyntheticWord(
            text=host_surface,
            lemma=lemma,
            upos=host_upos,
            feats=feats,
            start_char=base + host_start,
            end_char=base + host_end,
            id=kept_id,
            head=getattr(word, "head", 0),
            deprel=str(getattr(word, "deprel", "")),
            xpos=getattr(word, "xpos", None),
        )
    ]
    # *nous* and *vous* are subjects in an interrogative inversion
    # (*êtes-vous*) and objects in an imperative (*tenez-vous*). The analyzer's
    # finite non-imperative morphology is the only evidence the cluster gives.
    inversion_subject = morphology.get("VerbForm") == "Fin" and morphology.get("Mood") in {
        "Ind",
        "Sub",
        "Cnd",
    }
    for surface, word_start, word_end in spans[1:]:
        folded = surface.casefold().replace(FRENCH_TYPOGRAPHIC_APOSTROPHE, "'")
        deprel = "nsubj" if inversion_subject and folded in {"nous", "vous"} else "obj"
        synthetic_words.append(
            _SyntheticWord(
                text=surface,
                lemma=FRENCH_CLITIC_LEMMAS.get(folded, folded),
                upos="PRON",
                feats=None,
                start_char=base + word_start,
                end_char=base + word_end,
                id=next_id,
                head=kept_id,
                deprel=deprel,
                xpos=None,
            )
        )
        next_id += 1
    return (
        _SyntheticToken(
            text=getattr(token, "text", "") or written,
            start_char=start,
            end_char=end,
            words=synthetic_words,
        ),
        next_id,
    )


def repair_french_clitic_tokens(tokens: list[Any]) -> list[Any]:
    """Split a French hyphenated imperative cluster the analyzer left whole.

    Only a token the analyzer emitted as one verb-like word is considered. A
    closed clitic suffix chain must end it, the joined form must not be a
    dictionary compound, and the host restores to a Study-frequency verb (see
    ``french_clitic_split``). Forms the analyzer already splits are separate
    tokens and are never touched.
    """
    highest_id = max(
        (
            getattr(word, "id", None) or 0
            for token in tokens
            for word in getattr(token, "words", [])
        ),
        default=0,
    )
    next_id = highest_id + 1
    repaired: list[Any] = []
    for token in tokens:
        words = getattr(token, "words", [])
        if len(words) != 1:
            repaired.append(token)
            continue
        word = words[0]
        written = str(getattr(word, "text", "") or getattr(token, "text", "") or "")
        split = french_clitic_split(written, str(getattr(word, "upos", "") or ""))
        if split is None:
            repaired.append(token)
            continue
        rebuilt = _split_french_clitic_token(token, word, written, split, next_id)
        if rebuilt is None:
            repaired.append(token)
            continue
        synthetic, next_id = rebuilt
        repaired.append(synthetic)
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
        self._last_greek_mediopassive_repairs: dict[
            int, tuple[str, str, str, str, str, str, str]
        ] = {}
        self._last_greek_participle_repairs: dict[int, tuple[str, str, str, str, str, str]] = {}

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
            self._last_greek_mediopassive_repairs = {}
            self._last_greek_participle_repairs = {}
        # Stanza's tokenizer post-processor sees token texts only. Carry the
        # source text alongside the call so the French semicolon rule can tell
        # a paragraph break from an in-paragraph cut.
        # The tagger only knows monotonic accented lower case. Greek hands it a
        # code-point-for-code-point normalised text; the offsets still name the
        # same characters in the original, which every surface is read from.
        tagging_text = normalize_tagging_input(text) if self._is_greek(language) else text
        french_source = _french_source_text.set(text) if self._is_french(language) else None
        try:
            stanza_document = pipeline(tagging_text)
        finally:
            if french_source is not None:
                _french_source_text.reset(french_source)
        split_marks = _take_greek_split_marks() if self._is_greek(language) else []
        self._record_split_starts(stanza_document.sentences, split_marks)
        sentences = [
            self._map_sentence(
                stanza_sentence,
                source,
                language,
                split_marks[ordinal] if ordinal < len(split_marks) else frozenset(),
                original_text=text if self._is_greek(language) else None,
                tagging_text=tagging_text if self._is_greek(language) else None,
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

    def _map_sentence(  # noqa: PLR0913 - the sentence, language and source views are one mapping
        self,
        sentence: Any,
        source: SourceDocument,
        language: str,
        split_marks: frozenset[int] = frozenset(),
        original_text: str | None = None,
        tagging_text: str | None = None,
    ) -> Any:
        # A language without a declared Native tag scheme emits no tag, even when
        # its pipeline supplies a language-specific POS.
        sentence_tokens = sentence.tokens
        if self._is_french(language):
            sentence_tokens = repair_french_compound_tokens(sentence_tokens)
            sentence_tokens = repair_french_clitic_tokens(sentence_tokens)
        if self._is_italian(language):
            sentence_tokens = repair_italian_multiword_tokens(sentence_tokens)
        words = self._sentence_words(sentence_tokens, original_text, tagging_text)
        tokens = self._sentence_tokens(
            sentence, source, language, words, bool(self.native_tag_scheme(language))
        )
        multiword_tokens = self._multiword_tokens(source, sentence_tokens, words, original_text)
        recovered: set[int] = set()
        if self._is_german(language):
            self._reattach_separable_verbs(tokens)
            self._recover_adjectival_nouns(tokens)
        elif self._is_french(language):
            # Every other French repair runs first, then the reviewed lemma
            # exceptions correct what those repairs and the analyzer left.
            _retag_written_ordinals(tokens, _is_french_written_ordinal)
            self._retag_french_negation_particles(tokens)
            self._apply_french_lemma_exceptions(tokens)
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
            analyzer_upos = [token.pos for token in tokens]
            self._drop_greek_enclitic_accent(tokens)
            self._apply_greek_lemma_repair(tokens)
            self._apply_greek_participle_headwords(tokens)
            self._apply_greek_lemma_exceptions(tokens, analyzer_upos)
            self._rewrite_greek_mediopassive_headwords(tokens)

        named_entities = self._named_entities(sentence, words, recovered)

        start = tokens[0].location.start_offset if tokens else 0
        end = tokens[-1].location.end_offset if tokens else start
        text = self._original_sentence_text(sentence, original_text) or sentence.text
        return normalized_corpus_pb2.Sentence(
            text=text,
            tokens=tokens,
            location=self._location(source, start, end),
            multiword_tokens=multiword_tokens,
            named_entities=named_entities,
        )

    @staticmethod
    def _original_sentence_text(sentence: Any, original_text: str | None) -> str | None:
        """Return a Greek sentence's text from the original source, by span.

        The span covers every tokenizer token, including one whose word the
        producer later rejects, so a dropped word cannot shorten the card text.
        """
        if original_text is None:
            return None
        spans = []
        for token in sentence.tokens:
            token_start = getattr(token, "start_char", None)
            token_end = getattr(token, "end_char", None)
            if token_start is None or token_end is None:
                words = getattr(token, "words", None) or []
                if not words:
                    continue
                token_start = getattr(words[0], "start_char", None)
                token_end = getattr(words[-1], "end_char", None)
            if token_start is not None and token_end is not None:
                spans.append((token_start, token_end))
        if not spans:
            return None
        first, last = min(pair[0] for pair in spans), max(pair[1] for pair in spans)
        if not 0 <= first <= last <= len(original_text):
            return None
        return original_text[first:last]

    @staticmethod
    def _sentence_words(
        sentence_tokens: list[Any],
        original_text: str | None = None,
        tagging_text: str | None = None,
    ) -> list[Any]:
        """Flatten each token's words, resolving offsets a word may omit.

        A Greek document is tagged on normalised input, so a single-word token's
        written surface is read back from the original source by its span. A
        Multiword token keeps its expanded words' own text (the original is its
        ``written_form``), and every other language keeps the analyzer's text.
        """
        words = []
        for token in sentence_tokens:
            for word in token.words:
                start: int | None = getattr(word, "start_char", None)
                end: int | None = getattr(word, "end_char", None)
                if start is None:
                    start = getattr(token, "start_char", 0)
                if end is None:
                    end = getattr(token, "end_char", start + len(word.text))
                surface = Producer._written_surface(
                    token, word, start, end, original_text, tagging_text
                )
                lemma = word.lemma or word.text
                raw_lemma = getattr(word, "raw_lemma", None) or lemma
                primary_lemma = _primary_lemma(lemma)
                if not primary_lemma:
                    logger.warning(
                        "analyzer token has no usable lemma alternative; rejecting token",
                        extra={"raw_lemma": raw_lemma},
                    )
                    continue
                words.append((word, token, start, end, surface, raw_lemma, primary_lemma))
        return words

    @staticmethod
    def _written_surface(  # noqa: PLR0913 - span, source and tagged text are one lookup
        token: Any,
        word: Any,
        start: int,
        end: int,
        original_text: str | None,
        tagging_text: str | None,
    ) -> str:
        """Return a word's written surface, reading Greek back from the source.

        The tagger saw normalised Greek text, so a single-word token's span
        identifies its original written surface. A word whose span does not
        slice the normalised text it was tagged from (a Multiword expansion, or
        a caller's synthetic fixture) keeps the analyzer's own text.
        """
        if (
            original_text is not None
            and tagging_text is not None
            and 0 <= start <= end <= len(original_text)
            and tagging_text[start:end] == word.text
        ):
            return _clean_surface(original_text[start:end])
        if original_text is not None and tagging_text is not None and len(token.words) == 1:
            logger.warning(
                "Greek surface span does not slice the tagged text; keeping the analyzer text",
                extra={"start_char": start, "end_char": end, "surface": word.text},
            )
        return _clean_surface(word.text)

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
        self,
        source: SourceDocument,
        sentence_tokens: list[Any],
        words: list[Any],
        original_text: str | None = None,
    ) -> list[Any]:
        """Map the sentence's tokens that expanded to more than one word.

        A token none of whose words were emitted is skipped, so no range dangles.
        """
        emitted: dict[int, list[int]] = {}
        for ordinal, (_word, token, *_rest) in enumerate(words):
            emitted.setdefault(id(token), []).append(ordinal)
        return [
            self._multiword_token(source, token, emitted[id(token)], words, original_text)
            for token in sentence_tokens
            if len(token.words) > 1 and id(token) in emitted and bool(getattr(token, "text", None))
        ]

    def _multiword_token(
        self,
        source: SourceDocument,
        token: Any,
        emitted: list[int],
        words: list[Any],
        original_text: str | None = None,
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
        written_form = token.text
        if original_text is not None and 0 <= start <= end <= len(original_text):
            written_form = original_text[start:end]
        return normalized_corpus_pb2.MultiwordToken(
            first_word_ordinal=min(emitted),
            last_word_ordinal=max(emitted),
            written_form=written_form,
            location=self._location(source, start, end),
        )

    def normalization_identity(self, language: str) -> tuple[str, str]:
        """Return the normalization profile name and version emitted for a language."""
        if self.normalization_profile is not None:
            return self.normalization_profile, self.normalization_version or ""
        return NORMALIZATION_PROFILES.get(
            _language_family(language),
            (DEFAULT_NORMALIZATION_PROFILE, DEFAULT_NORMALIZATION_VERSION),
        )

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

    def _apply_greek_lemma_repair(self, tokens: list[Any]) -> None:
        """Repair an invented or inflected analyzer lemma from the committed table.

        ADR 0188 §2: the Greek producer may rewrite a lemma from committed,
        dictionary-derived artifacts. The repair fires only when the analyzer's
        lemma has no ordinary dictionary sense for its UPOS (it is absent or
        only a form-of entry), so an alt-of doublet or a word with its own
        meaning keeps its identity. The surface's unique form-of/alt-of target
        supplies the headword; a target listed only as "passive of X" already
        followed that hop when the table was generated. An invented lemma whose
        surface is itself a sole dictionary headword of the same UPOS becomes
        that headword. The UPOS never changes here; a mistagged token is a
        reviewed exception. The raw lemma and the source text stay untouched.
        """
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

    def _apply_greek_participle_headwords(self, tokens: list[Any]) -> None:
        """Give a lexicalised *-μένος* participle its own canonical lemma.

        ADR 0188 §4: a token whose surface is a form of a listed participle
        headword takes that headword as its canonical lemma, while the
        analyzer's UPOS is kept. The list is closed and dictionary-derived: a
        participle the dictionary lists only as a verb form (*μορφωμένο*) is
        absent, so it stays with its verb, and a noun homograph keeps its
        noun identity. The raw lemma and the source text stay untouched. A
        reviewed lemma exception runs after this and still supersedes it.
        """
        for token in tokens:
            target = self.greek_participle_headword_target(
                token.surface, token.canonical_lemma, token.pos
            )
            if target is None:
                continue
            start = token.location.start_offset
            self._last_greek_participle_repairs[start] = (
                token.surface,
                token.raw_lemma,
                token.canonical_lemma,
                token.pos,
                target,
                token.pos,
            )
            token.canonical_lemma = self._canonical_lemma("el", target)

    def greek_participle_repairs(self) -> dict[int, tuple[str, str, str, str, str, str]]:
        """Return the participle headword rewrites the last Greek analyze made.

        Measurement tooling reads the analyzer lemma and UPOS beside the
        repaired headword; serving never reads it.
        """
        return dict(self._last_greek_participle_repairs)

    @classmethod
    def greek_participle_headword_target(cls, surface: str, lemma: str, upos: str) -> str | None:
        """Return the listed participle headword a Greek token takes, if any.

        The rule is shared by the producer and the precision measurement, so
        the measured rewrites are exactly the applied ones. Only the canonical
        lemma changes; the analyzer's UPOS survives whatever it is.
        """
        # A proper name is never a common-word headword, and punctuation or a
        # symbol is no word at all (ADR 0188 §7).
        if upos in {"PUNCT", "SYM", "X", "PROPN"}:
            return None
        headword = GREEK_PARTICIPLE_HEADWORDS.forms.get(cls._canonical_lemma("el", surface))
        if headword is None:
            return None
        analyzer_lemma = cls._canonical_lemma("el", lemma)
        if analyzer_lemma == headword:
            return None
        # A noun with its own dictionary headword (*αγαπημένη*, "sweetheart")
        # keeps that noun identity; the participle reading is the verbal and
        # adjectival one. This is the lemma repair's ordinary-sense rule.
        if upos == "NOUN" and (analyzer_lemma, "NOUN") in GREEK_LEMMA_REPAIR.headwords:
            return None
        return headword

    def _apply_greek_lemma_exceptions(self, tokens: list[Any], analyzer_upos: list[str]) -> None:
        """Give a reviewed analyzer error its committed canonical lemma and UPOS.

        ADR 0188 §2: a reviewed, committed exception table overrides what the
        dictionary-derived form table cannot see (a wrong real headword or an
        elided or aphaeretic form). It runs after the form table and before
        canonicalization, keyed by the analyzer's surface, UPOS and exact
        morphology captured before any repair, so a reviewed exception
        supersedes the form table for the same token, and its form-table
        measurement row is dropped so the precision report never credits the
        form table with a superseded repair. Only the canonical lemma and the
        UPOS change; the raw lemma and the source text stay untouched.
        """
        for token, analyzer_pos in zip(tokens, analyzer_upos, strict=True):
            target = GREEK_LEMMA_EXCEPTIONS.get(
                (
                    greek_lemma_repair_key(token.surface),
                    analyzer_pos,
                    _greek_morphology_key(dict(token.morphology)),
                )
            )
            if target is None:
                continue
            self._last_greek_lemma_repairs.pop(token.location.start_offset, None)
            self._last_greek_participle_repairs.pop(token.location.start_offset, None)
            token.canonical_lemma = self._canonical_lemma("el", target[0])
            token.pos = target[1]

    def _rewrite_greek_mediopassive_headwords(self, tokens: list[Any]) -> None:
        """Give an opaque mediopassive its Full lemma (ADR 0188 §1).

        The recovery runs after the form and exception tables and before
        canonicalization. A token qualifies when the canonical lemma the tables
        left is a listed active and the surface has mediopassive morphology —
        Voice=Pass or a written mediopassive ending, whatever the person — so an
        active-tagged second-person form still recovers. Only the canonical
        lemma changes; the raw lemma and the source text stay untouched. When
        the form table already produced the mediopassive headword the lookup is
        a no-op. A proper name, punctuation, symbol or unknown token is never
        rewritten.
        """
        for token in tokens:
            headword = GREEK_MEDIOPASSIVE_HEADWORDS.get(token.canonical_lemma)
            if headword is None or token.pos in {"PUNCT", "SYM", "X", "PROPN"}:
                continue
            if not self._greek_surface_is_mediopassive(token):
                continue
            self._last_greek_mediopassive_repairs[token.location.start_offset] = (
                token.surface,
                token.raw_lemma,
                token.canonical_lemma,
                token.pos,
                headword,
                token.pos,
                "voice-passive"
                if token.morphology.get("Voice") == "Pass"
                else "mediopassive-ending",
            )
            token.canonical_lemma = self._canonical_lemma("el", headword)

    @staticmethod
    def _greek_surface_is_mediopassive(token: Any) -> bool:
        """Whether a Greek token's surface carries mediopassive morphology."""
        if token.morphology.get("Voice") == "Pass":
            return True
        return token.surface.casefold().endswith(GREEK_MEDIOPASSIVE_ENDINGS)

    def greek_mediopassive_repairs(self) -> dict[int, tuple[str, str, str, str, str, str, str]]:
        """Return the mediopassive recoveries the last Greek analyze made, by offset.

        Measurement tooling reads the analyzer lemma and UPOS beside the Full
        lemma and the rule that fired; serving never reads it.
        """
        return dict(self._last_greek_mediopassive_repairs)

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
        folded_surface = cls._greek_folded_surface(surface)
        target = table.forms.get((folded_surface, upos))
        if target is not None or lemma in table.headword_lemmas:
            return target
        # Every repair keeps the analyzer's UPOS (#3940): a form or a surface
        # headword of another POS is never a target, so a mistagged token
        # (*ήσυχο* as NOUN) needs a reviewed exception, and the noun *χάριν*
        # never becomes the preposition. A lexicalised -μένος participle is
        # therefore never reached from the analyzer's VERB reading either; it
        # is a Full lemma only from the closed list of ADR 0188 §4 (#3952).
        if table.surface_headwords.get(folded_surface) == upos:
            return folded_surface, upos
        return None

    @classmethod
    def _apply_french_lemma_exceptions(cls, tokens: list[Any]) -> None:
        """Give a known analyzer lemma error its reviewed canonical lemma.

        The table is keyed by the cleaned surface, the analyzer's UPOS and a
        reviewed morphology subset, so a homograph with a different tag keeps
        the analyzer's lemma. It runs after the other French repairs and before
        canonicalization. A record may also set the reviewed UPOS (*faire
        semblant* is a noun) and guard the repair on the token's head, so a
        participle or gerund of *sembler* outside *faire* keeps its analysis.
        The raw lemma and the source text stay untouched; only the canonical
        lemma and, on a reviewed retag, the UPOS change.
        """
        for ordinal, token in enumerate(tokens):
            exception = cls._french_lemma_exception_for(tokens, ordinal)
            if exception is None:
                continue
            token.canonical_lemma = cls._canonical_lemma("fr", exception.lemma)
            if exception.target_upos is not None:
                token.pos = exception.target_upos

    @classmethod
    def _french_lemma_exception_for(
        cls, tokens: list[Any], ordinal: int
    ) -> FrenchLemmaException | None:
        """Return the reviewed repair matching a token, if the table has one.

        A record matches only when the folded surface, the analyzer UPOS and
        the reviewed morphology subset all agree, and its optional head guard
        accepts the token's head.
        """
        token = tokens[ordinal]
        surface = _french_nfc_folded_surface(token.surface)
        morphology = token.morphology
        for (
            reviewed_surface,
            reviewed_upos,
            features,
        ), exception in FRENCH_LEMMA_EXCEPTIONS.items():
            if reviewed_surface != surface or reviewed_upos != token.pos:
                continue
            if not all(morphology.get(name) == value for name, value in features):
                continue
            if not cls._french_head_matches(tokens, ordinal, exception):
                continue
            return exception
        return None

    @staticmethod
    def _french_head_matches(
        tokens: list[Any], ordinal: int, exception: FrenchLemmaException
    ) -> bool:
        """Whether a token's head carries the exception's reviewed lemma and relation."""
        if exception.head_lemma is None:
            return True
        head = tokens[ordinal].head
        if not isinstance(head, int) or not 0 <= head < len(tokens) or head == ordinal:
            return False
        if tokens[ordinal].dependency not in exception.head_dependencies:
            return False
        head_lemma = _french_nfc_folded_surface(tokens[head].canonical_lemma)
        return head_lemma == exception.head_lemma.casefold()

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
    def _retag_french_negation_particles(tokens: list[Any]) -> None:
        """Emit a negative *plus* as PART so it is never vocabulary.

        Stanza marks the *plus* of *ne…plus*, *plus jamais* and *non plus* with
        Polarity=Neg, and never marks the comparative or quantitative *plus*,
        so the morphology is the discriminator. Eligibility sees only lemma and
        UPOS, so retagging the token PART keeps it out of vocabulary while the
        raw lemma and the source text stay untouched. Only the closed list is
        retagged: *guère* and *jamais* also carry Polarity=Neg and stay
        vocabulary.
        """
        for token in tokens:
            if token.pos != "ADV" or token.morphology.get("Polarity") != "Neg":
                continue
            if token.surface.casefold() in FRENCH_NEGATION_PARTICLES:
                token.pos = "PART"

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

    def _drop_greek_enclitic_accent(self, tokens: list[Any]) -> None:
        """Drop the enclitic second accent from a Greek lemma (ADR 0188 §2).

        A proparoxytone followed by an enclitic gains a second acute accent
        (*το αυτοκίνητό μου*, *ο δάσκαλός μας*) and the analyzer keeps it in
        the lemma, creating a second identity. When the lemma carries two acute
        accents, the last one is dropped. A one-accent word and a word with a
        diaeresis are never touched, so an accent-distinct pair (*πού*/*που*)
        keeps its identity. The de-accented surface is then looked up in the
        committed dictionary form table where the table has it, so a gerund
        tagged VERB recovers its verb; where the table is silent only the
        accent goes. The raw lemma and the source text stay untouched.
        """
        for token in tokens:
            lemma = token.canonical_lemma
            if _greek_acute_accents(lemma) != 2 or GREEK_DIAERESIS in unicodedata.normalize(
                "NFD", lemma
            ):
                continue
            deaccented_lemma = _drop_greek_enclitic_acute(lemma)
            target = self.greek_lemma_repair_target(
                _drop_greek_enclitic_acute(token.surface), deaccented_lemma, token.pos
            )
            if target is None:
                token.canonical_lemma = deaccented_lemma
                continue
            self._last_greek_lemma_repairs[token.location.start_offset] = (
                token.surface,
                token.raw_lemma,
                lemma,
                token.pos,
                target[0],
                target[1],
            )
            token.canonical_lemma = self._canonical_lemma("el", target[0])
            token.pos = target[1]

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
            return Producer._canonical_german_lemma(lemma, version)
        if _language_family(language) == "grc":
            return Producer._canonical_ancient_greek_lemma(lemma)
        if _language_family(language) == "la":
            return Producer._canonical_latin_lemma(lemma)
        if Producer._is_italian(language) and version == ITALIAN_LEGACY_NORMALIZATION_VERSION:
            return _canonical_unicode_casefold_lemma(lemma)
        return Producer._canonical_folded_lemma(language, lemma, version)

    @staticmethod
    def _canonical_folded_lemma(language: str, lemma: str, version: str | None) -> str:
        if (
            Producer._is_french(language)
            or Producer._is_italian(language)
            or Producer._is_greek(language)
        ):
            # Clean the edges before normalizing as well as after: the analyst
            # may leave decoration separated by whitespace (*« S. »*), and the
            # Go profiles apply the same two-step cleaning.
            lemma = _clean_surface(lemma)
        value = " ".join(unicodedata.normalize("NFC", lemma).casefold().split())
        if Producer._is_french(language):
            return Producer._canonical_french_lemma(value, version)
        if Producer._is_italian(language):
            return Producer._canonical_italian_lemma(value, version)
        if Producer._is_greek(language):
            # The second clean removes what the first exposed after NFC and
            # case folding, mirroring the Go profile, and the doublet table
            # folds a formal or variant headword to the dictionary's main one.
            return Producer._canonical_greek_lemma(value, version)
        return value

    @staticmethod
    def _canonical_german_lemma(lemma: str, version: str | None) -> str:
        """Apply the German profile, including its historical version gates."""
        german_version = version if version is not None else GERMAN_NORMALIZATION_VERSION
        if _version_at_least(german_version, GERMAN_PRIMARY_LEMMA_VERSION):
            lemma = _first_lemma_alternative(lemma)
        if _version_at_least(german_version, GERMAN_EDGE_CLEANUP_VERSION):
            lemma = _clean_german_edges(lemma)
        value = lemma.strip().lower()
        equivalences = GERMAN_NORMALIZATION_POLICY["equivalences"]
        if value in equivalences:
            return equivalences[value]
        if _version_at_least(german_version, GERMAN_V6_EQUIVALENCES_VERSION):
            return GERMAN_NORMALIZATION_POLICY.get("v6_equivalences", {}).get(value, value)
        return value

    @staticmethod
    def _canonical_ancient_greek_lemma(lemma: str) -> str:
        """Apply the Ancient Greek profile: NFC, simple lowercase, fold final sigma."""
        value = unicodedata.normalize("NFC", lemma)
        value = _simple_lower(value).replace("ς", "σ")
        return unicodedata.normalize("NFC", value)

    @staticmethod
    def _canonical_latin_lemma(lemma: str) -> str:
        """Apply the Latin profile: drop combining marks, lowercase, fold u/v and i/j."""
        decomposed = unicodedata.normalize("NFD", lemma)
        characters = []
        for character in decomposed:
            if unicodedata.category(character).startswith("M"):
                continue
            lowered = _simple_lower(character)
            if lowered == "v":
                lowered = "u"
            elif lowered == "j":
                lowered = "i"
            characters.append(lowered)
        return unicodedata.normalize("NFC", "".join(characters))

    @staticmethod
    def _greek_folded_surface(value: str) -> str:
        """Return the folded, edge-cleaned Greek key before the doublet table.

        The lemma-repair form table is keyed by the surface's own headword
        reading, so a variant surface (*λέγω*, *αγαπώ*) still reaches its row
        before the doublet table folds the lemma to the dictionary's main
        headword (*λέω*, *αγαπάω*); ADR 0188 §3 changes the lemma, not which
        dictionary form a surface is.
        """
        value = _clean_surface(value)
        return _clean_surface(" ".join(unicodedata.normalize("NFC", value).casefold().split()))

    @staticmethod
    def _canonical_greek_lemma(value: str, version: str | None) -> str:
        """Apply the Greek rules to an NFC-composed, case-folded value.

        NFC plus case folding keeps accents and diaeresis significant, so
        πού≠που and προϊόν≠προιον. Only the canonical lemma strips edge
        decoration; the raw lemma and source text are untouched. The closed
        doublet table applies from its introducing version, so a historical
        analysis reproduces the canonical lemma it recorded (ADR 0188 §3, §8).
        """
        value = _clean_surface(value)
        greek_version = version if version is not None else GREEK_NORMALIZATION_VERSION
        if _version_at_least(greek_version, GREEK_DOUBLETS_VERSION):
            value = greek_doublets().get(value, value)
        return value

    @staticmethod
    def _canonical_french_lemma(value: str, version: str | None) -> str:
        """Apply the French rules to an NFC-composed, case-folded value.

        NFC plus case folding keeps accents significant, so où≠ou and sûr≠sur.
        Only the canonical lemma folds the typographic apostrophe and strips
        edge decoration; the raw lemma and source text are untouched. The
        closed spelling-variant table applies from its introducing version, so
        a historical analysis reproduces the canonical lemma it recorded
        (ADR 0187 §5, ADR 0186 §8).
        """
        value = _clean_surface(value).replace(FRENCH_TYPOGRAPHIC_APOSTROPHE, "'")
        french_version = version if version is not None else FRENCH_NORMALIZATION_VERSION
        if _version_at_least(french_version, FRENCH_SPELLING_VARIANTS_VERSION):
            value = french_spelling_variants().get(value, value)
        return value

    @staticmethod
    def _canonical_italian_lemma(value: str, version: str | None) -> str:
        """Apply the Italian rules to an NFC-composed, case-folded value.

        The profile applies the same lemma-edge cleaning as Go, so S. becomes s
        and 1° becomes 1, and folds the typographic apostrophe in the canonical
        lemma only. Each closed table applies from the version that introduced
        it, so an analysis stamped with an earlier version reproduces its
        recorded canonical lemma.
        """
        value = _clean_surface(value).replace(ITALIAN_TYPOGRAPHIC_APOSTROPHE, "'")
        italian_version = version if version is not None else ITALIAN_NORMALIZATION_VERSION
        if _version_at_least(italian_version, ITALIAN_ACCENT_CORRECTIONS_VERSION):
            value = ITALIAN_ACCENT_CORRECTIONS.get(value, value)
        if _version_at_least(italian_version, ITALIAN_APOSTROPHE_APOCOPES_VERSION):
            # ADR 0186 §5: identity is always the full form. The closed table
            # runs after the apostrophe fold, so both spellings reach one entry.
            value = ITALIAN_APOSTROPHE_APOCOPES.get(value, value)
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

    ``version`` selects the normalization profile version whose rules apply
    (including the historical French, Italian, German, and Greek versions);
    omit it for the active version. This is the public form of
    ``Producer._canonical_lemma`` for readers that re-derive an analyzer lemma
    from an already normalized artifact.
    """
    return Producer._canonical_lemma(language, lemma, version=version)

#!/usr/bin/env python3
"""Derive Mouseion's compact lexical index from a Kaikki JSONL dump."""

from __future__ import annotations

import argparse
import copy
import gzip
import hashlib
import json
import os
import re
import shutil
import sqlite3
import sys
import tempfile
import unicodedata
from collections import OrderedDict
from collections.abc import Callable, Iterator
from dataclasses import dataclass, field, replace
from datetime import date
from io import TextIOWrapper
from pathlib import Path
from urllib.request import urlopen
from xml.etree import ElementTree

# The script runs directly from the Makefile without PYTHONPATH, so put the
# package root on the path before importing the shared Italian contraction table.
# Importing mouseion_nlp loads its producer, which needs the generated protobuf
# modules, so gen/python goes on the path too.
sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "gen" / "python"))
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "src"))
from mouseion_nlp.french_spelling_variants import load_french_spelling_variants
from mouseion_nlp.italian_tables import ITALIAN_APOSTROPHE_APOCOPES, ITALIAN_CONTRACTIONS

LANGUAGES = {"de", "it", "el", "fr"}
# Ancient Greek entries come from English Wiktionary too, but they are stored
# differently: one row per source entry, with the NFC source headword and no
# normalization key. Go derives the ancient-greek/1 key when it opens the
# index. The index format version tells an older index apart so it can report
# grc as unavailable.
ANCIENT_GREEK_LANGUAGE = "grc"
FRENCH_LANGUAGE = "fr"
GREEK_LANGUAGE = "el"
ITALIAN_LANGUAGE = "it"
# The LSJ (Perseus) derivation is optional: it is present only when an operator
# points --lsj-dir at the pinned PerseusDL/lexica tree. Its table and the
# metadata pin are what distinguish an LSJ index from a Kaikki-only one.
LSJ_PIN = "56061ca127f4a2844980baffc5f2b6d1332897b3"
# Lewis & Short comes from the same PerseusDL/lexica revision (ADR 0132); its
# table and the ls_pin metadata mark an index that carries it.
LS_PIN = LSJ_PIN
# tlg0032 is Xenophon in the Perseus/Cts URN space; only Xenophon citations are
# kept on an LSJ sense.
XENOPHON_URN_PREFIX = "urn:cts:greekLit:tlg0032"
# index format 3 introduced the French h_status column (ticket #2163); format 4
# adds the LSJ table and the lsj_pin metadata (ticket #2169); format 5 adds the
# LSJ sub-entry classification that keeps a phrase sub-entry or a redirect stub
# from counting as a homograph (ticket #2214); format 6 (and non-LSJ format 4)
# adds French form-of links and headword membership for lemma-risk review
# (ticket #2244); format 7 (and non-LSJ format 5) adds the word-to-multi-word
# idiom lookup (ticket #2361); format 8 (and non-LSJ format 5) adds the source's
# Lewis & Short homograph number to each ls_entries row (spec #2674 story 44);
# format 9 (and non-LSJ format 6) adds each German idiom entry's placeholder
# positions (spec #3361, ticket #3370); format 10 (and non-LSJ format 7) drops
# the unread Greek form lists and the French form-of tables
# (issue #3467); format 11 adds the greek_noun_forms table, an Ancient Greek
# noun's head-template genitive and gender (issue #3478, ADR 0168); format 12
# adds the greek_verb_forms table, an Ancient Greek verb's principal parts
# (issue #3481, ADR 0170); format 13 adds the greek_adjective_forms table, an
# Ancient Greek adjective's feminine and neuter forms (issue #3482, ADR 0171);
# format 14 adds the german_adjectival_nouns table, linking a German
# Adjectival noun's weak -e lemma to its masculine -er entry (issue #3575,
# ADR 0172); format 15 adds each French idiom entry's reflexive word-class
# positions (spec #3899, ticket #3917, ADR 0187 §2); format 16 adds each
# reviewed Greek idiom entry's weak-pronoun word-class positions (spec #3927,
# ticket #3953, ADR 0188 §5). The LSJ format is not bumped: the Go reader probes
# the column, not the number.
INDEX_FORMAT_VERSION = 16
LSJ_INDEX_FORMAT_VERSION = 14
# Idiom candidates are two to four words. Longer expressions are not idioms for
# the matcher; shorter ones are a single lemma already. French allows a fifth
# written word, because *au fur et à mesure* is five written words whose
# contraction expands to six analysed ones (ADR 0114).
IDIOM_MIN_WORDS = 2
IDIOM_MAX_WORDS = 4
FRENCH_IDIOM_MAX_WORDS = 5
# The derived index records which evidence source supplied an idiom entry.
# Wiktionary entries keep the index's provider version; Mouseion's reviewed list
# carries its own version so a refresh can be told apart from dictionary data.
WIKTIONARY_IDIOM_SOURCE = "wiktionary"
REVIEWED_IDIOM_SOURCE = "reviewed-idioms"
DEFAULT_REVIEWED_IDIOM_VERSION = "reviewed-idioms/1"
# ADR 0187 §3: a reviewed Idiom carries its own reviewed senses, so the index
# records where the evidence came from rather than borrowing the dictionary's
# origin.
REVIEWED_IDIOM_ORIGIN = "Mouseion reviewed idiom list"
# ADR 0158 §4: a German entry whose every word is a function word is not an
# Idiom. The list is reviewed data, versioned with the derivation and recorded
# in the index metadata; only German is filtered.
GERMAN_LANGUAGE = "de"
DEFAULT_GERMAN_FUNCTION_WORD_VERSION = "german-function-words/1"
# ADR 0158 §3: a German headword word that stands for whatever fills its place
# in a sentence. The sentence may fill it with any word or leave it out, so the
# entry keeps it for display but matching and the 2-4 word limit ignore it.
GERMAN_IDIOM_PLACEHOLDERS = frozenset(
    {"jemand", "jemandem", "jemanden", "jemandes", "etwas", "sich", "einen", "einem"}
)
# ADR 0187 §2: in a French idiom headword a standalone se/s' is a required
# reflexive word class, not an optional German-style placeholder. The analysis
# spells the clitic by person (me, te, se, nous, vous, m', t', s'), so matching
# reads the clitic's surface and its head, never its lemma or relation.
FRENCH_REFLEXIVE_WORDS = frozenset({"se", "s'"})
# ADR 0188 §5: in a reviewed Greek idiom headword a person-fixed
# indirect-object clitic is a required weak-pronoun word class, not a literal
# word, so it matches any person's weak pronoun. A dictionary-derived Greek row
# keeps its του/της/τους literal: they may be articles or possessives. Object
# clitics (τη, τα) stay literal. normalize()
# casefolds and folds a word-final sigma, so the set stores the normalised
# spellings (της -> τησ, τους -> τουσ) the derivation records.
GREEK_WEAK_PRONOUN_WORDS = frozenset({"μου", "σου", "του", "τησ", "μασ", "σασ", "τουσ"})
# An Italian idiom headword word must expand to the same pair the producer
# splits, or the ordered matcher never sees the tokens the analyzer produced.
# The producer and this script share one table (mouseion_nlp.italian_tables).
ITALIAN_IDIOM_CONTRACTIONS = ITALIAN_CONTRACTIONS
# A consonant apocope drops the final vowel in fixed phrases (*voler dire*,
# *per amor del cielo*). The analysis restores the full word, so the headword
# word maps to that full form too.
ITALIAN_IDIOM_APOCOPES = {
    "amor": "amore",
    "aver": "avere",
    "buon": "buono",
    "dir": "dire",
    "dottor": "dottore",
    "esser": "essere",
    "far": "fare",
    "gran": "grande",
    "professor": "professore",
    "saper": "sapere",
    "signor": "signore",
    "veder": "vedere",
    "voler": "volere",
}
# A French contraction is one written word but two analysis tokens (*au* is
# *à* + *le*). The analyzer splits all four correctly, so the headword word
# expands to the same pair or the ordered matcher never sees the tokens.
# French has no idiom apocope rule.
FRENCH_IDIOM_CONTRACTIONS = {
    "au": ("à", "le"),
    "aux": ("à", "les"),
    "du": ("de", "le"),
    "des": ("de", "les"),
}
# A Greek idiom headword spells an articulated preposition as one word (*στο*),
# while the analyzer emits the preposition and the article as two tokens (*σ*
# *το*). The headword word must expand to the same pair or the ordered matcher
# never sees the tokens. The article component is the analyzer's written form,
# not its lemma, because the analyzer lemmatises every article as *ο*. The keys
# are case-folded because that is the normaliser's lookup form, and a word-final
# ς folds to σ.
GREEK_IDIOM_CONTRACTIONS: dict[str, tuple[str, str]] = {
    form.casefold(): expansion
    for form, expansion in {
        "στο": ("σε", "το"),
        "στη": ("σε", "τη"),
        "στην": ("σε", "την"),
        "στον": ("σε", "τον"),
        "στα": ("σε", "τα"),
        "στους": ("σε", "τους"),
        "στις": ("σε", "τις"),
    }.items()
}
# Wiktionary's part of speech for proper nouns. Such entries are never idioms.
WIKTIONARY_NAME_POS = "name"
# ADR 0158 §4: German demonym entries are nouns that match ordinary text.
# Wiktionary marks most with the `demonym` tag and files the rest under this
# category; no other language drops them. The rule is code, not reviewed data,
# so removing an entry here moves the index's idiom digest like any other
# derivation change.
DEMONYM_TAG = "demonym"
DEMONYM_CATEGORY = "de:demonyms"
# Wiktionary's gloss for a sense that only points at the literal reading of a
# multi-word entry, as in "Used other than figuratively or idiomatically: see …".
LITERAL_USE_MARKER = re.compile(r"used other than figuratively or idiomatically", re.IGNORECASE)
KAIKKI_DOWNLOAD_URL = "https://kaikki.org/dictionary/raw-wiktextract-data.jsonl.gz"
POS = {
    "adj": "ADJ",
    "adjective": "ADJ",
    "adv": "ADV",
    "adverb": "ADV",
    "noun": "NOUN",
    "proper noun": "PROPN",
    "propn": "PROPN",
    "verb": "VERB",
    "pron": "PRON",
    "pronoun": "PRON",
    "prep": "ADP",
    "preposition": "ADP",
    "art": "DET",
    "article": "DET",
    "det": "DET",
    "determiner": "DET",
    "conj": "CCONJ",
    "conjunction": "CCONJ",
    "subordinating conjunction": "SCONJ",
    "int": "INTJ",
    "intj": "INTJ",
    "interj": "INTJ",
    "interjection": "INTJ",
    "num": "NUM",
    "numeral": "NUM",
    "number": "NUM",
    "cardinal number": "NUM",
    "particle": "PART",
}
GENDERS = {
    "masculine": "Masc",
    "masc": "Masc",
    "feminine": "Fem",
    "fem": "Fem",
    "neuter": "Neut",
    "neut": "Neut",
}
IPA_ACCEPTED_TAGS = frozenset({"standard"})
# French pronunciation evidence is only trustworthy when it is untagged or
# explicitly France, Europe or Paris. Any other regional tag alone omits IPA
# rather than presenting one region's pronunciation as the standard.
FRENCH_IPA_ACCEPTED_TAGS = frozenset({"france", "europe", "paris"})
# Wiktionary marks an aspirated h only through this maintenance category. Its
# absence means unknown, never mute.
FRENCH_ASPIRATED_H_CATEGORY = "french terms with aspirated h"
# A French head template records an invariable noun in its expansion, for
# example "prix m (invariable)" or "héros m (invariable, feminine héroïne)".
FRENCH_INVARIABLE_PATTERN = re.compile(r"\binvariable\b")
OPTIONAL_SEGMENT_PATTERN = re.compile(r"\([^()]*\)")
PRINCIPAL_PARTS_PATTERN = re.compile(
    r"third-person singular present\s+(?P<present>[^,]+),\s*"
    r"past tense\s+(?P<preterite>[^,]+),\s*"
    r"past participle\s+(?P<participle>[^,)]+)"
)
# Italian principal parts read the entry's tagged forms: each slot needs all of
# its required tags and none of the tags that mark another tense, mood or person.
ITALIAN_FORM_SLOTS = (
    frozenset({"first-person", "present", "singular"}),
    frozenset({"first-person", "historic", "past", "singular"}),
    frozenset({"participle", "past"}),
)
ITALIAN_OTHER_FORM_TAGS = frozenset(
    {
        "plural",
        "second-person",
        "third-person",
        "subjunctive",
        "imperative",
        "conditional",
        "imperfect",
        "future",
        "gerund",
        "masculine",
        "feminine",
        "present participle",
    }
)
# A form carrying one of these tags is a variant, not the learner's first choice.
VARIANT_FORM_TAGS = frozenset(
    {
        "uncommon",
        "archaic",
        "obsolete",
        "rare",
        "dated",
        "poetic",
        "literary",
        "dialectal",
        "regional",
    }
)
# French verb forms read the conjugation table's tagged forms too: the past
# participle, and the auxiliary a compound-tense head names ("avoir + past
# participle"). Agreement forms are not the learner's citation form.
FRENCH_PAST_PARTICIPLE_SLOT = frozenset({"participle", "past"})
FRENCH_OTHER_FORM_TAGS = frozenset({"plural", "masculine", "feminine"})
FRENCH_AUXILIARY_HEAD_TAGS = frozenset({"infinitive", "multiword-construction"})
FRENCH_AUXILIARIES = frozenset({"avoir", "être"})
FRENCH_PAST_PARTICIPLE_SUFFIX = " + past participle"
# Modern Greek aorist reads the entry's tagged forms. Verified against Kaikki's
# el-verb entries: the conjugation tables tag the first-person singular aorist
# with first-person, singular, indicative, past, perfective plus active or
# passive. The active form is the verb's aorist and the passive form its passive
# aorist; a deponent's only past is tagged passive and is that verb's own aorist
# (ticket #3947). When the entry has no conjugation table, the head template's
# single plain "past" form is the verb's simple past; it counts unless it is
# also the recorded first-person singular imperfect, which is what a defective
# verb such as έχω has instead of an aorist.
GREEK_AORIST_TAGS = frozenset({"first-person", "singular", "indicative", "past", "perfective"})
GREEK_SUMMARY_PAST_TAGS = frozenset({"past"})
GREEK_SUMMARY_IMPERFECT_TAGS = frozenset({"imperfect"})
GREEK_IMPERFECT_TAGS = frozenset({"first-person", "singular", "imperfect", "indicative"})
# A form carrying one of these tags is a variant, not the learner's first choice.
GREEK_VARIANT_TAGS = frozenset(
    {
        "archaic",
        "rare",
        "informal",
        "dated",
        "colloquial",
        "katharevousa",
        "formal",
        "dialectal",
        "vernacular",
        "uncommon",
        "literary",
        "nonstandard",
        "regional",
        "polytonic",
    }
)
# Wiktionary marks a form's status with a superscript footnote in some entries
# ("υπερέβηκα¹") and wraps a learned alternative in brackets ("[{ελέχθην}]");
# some forms are a bound stem ("-έστειλα") or list alternatives with a dash
# ("καταφρόνησα - καταφρόνεσα"). None of these is a word the card should show.
GREEK_FORM_MARKERS = "[]{}()¹²³⁴⁵⁶⁷⁸⁹⁰-‑’'→"
# Wiktionary accents these one-syllable forms, but ordinary spelling does not.
ITALIAN_UNACCENTED_FORMS = {"hò": "ho", "dò": "do"}
ITALIAN_ACCENTED_VOWELS = str.maketrans("àèéìíòóùú", "aeeiioouu")
SCHEMA = """
PRAGMA journal_mode = DELETE;
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (
    language TEXT NOT NULL,
    lemma TEXT NOT NULL,
    upos TEXT NOT NULL,
    senses_json TEXT NOT NULL,
    gender TEXT NOT NULL,
    article TEXT NOT NULL,
    plural TEXT NOT NULL,
    ipa TEXT NOT NULL,
    principal_parts TEXT NOT NULL,
    h_status TEXT NOT NULL,
    PRIMARY KEY (language, lemma, upos)
);
CREATE TABLE greek_entries (
    headword TEXT NOT NULL,
    upos TEXT NOT NULL,
    etymology_number TEXT NOT NULL,
    senses_json TEXT NOT NULL
);
CREATE TABLE greek_noun_forms (
    headword TEXT NOT NULL,
    etymology_number TEXT NOT NULL,
    genitives_json TEXT NOT NULL,
    genders_json TEXT NOT NULL,
    plural_only INTEGER NOT NULL
);
CREATE TABLE greek_adjective_forms (
    headword TEXT NOT NULL,
    etymology_number TEXT NOT NULL,
    feminines_json TEXT NOT NULL,
    neuters_json TEXT NOT NULL
);
CREATE TABLE greek_verb_forms (
    headword TEXT NOT NULL,
    etymology_number TEXT NOT NULL,
    future TEXT NOT NULL,
    aorist TEXT NOT NULL,
    perfect_active TEXT NOT NULL,
    perfect_middle_passive TEXT NOT NULL,
    aorist_passive TEXT NOT NULL
);
CREATE TABLE german_adjectival_nouns (
    weak TEXT NOT NULL,
    masculine TEXT NOT NULL,
    female_equivalent INTEGER NOT NULL
);
CREATE TABLE lsj_entries (
    entry_id TEXT NOT NULL,
    headword TEXT NOT NULL,
    senses_json TEXT NOT NULL,
    subordinate INTEGER NOT NULL
);
CREATE TABLE ls_entries (
    entry_id TEXT NOT NULL,
    headword TEXT NOT NULL,
    orth TEXT NOT NULL,
    senses_json TEXT NOT NULL,
    homograph INTEGER NOT NULL
);
CREATE TABLE idiom_entries (
    language TEXT NOT NULL,
    headword TEXT NOT NULL,
    upos TEXT NOT NULL,
    words_json TEXT NOT NULL,
    placeholder_positions_json TEXT NOT NULL,
    reflexive_positions_json TEXT NOT NULL,
    senses_json TEXT NOT NULL,
    source TEXT NOT NULL,
    version TEXT NOT NULL,
    PRIMARY KEY (language, headword, upos, source)
);
CREATE TABLE idiom_words (
    language TEXT NOT NULL,
    word TEXT NOT NULL,
    headword TEXT NOT NULL,
    upos TEXT NOT NULL,
    source TEXT NOT NULL,
    PRIMARY KEY (language, word, headword, upos, source)
);
CREATE INDEX idiom_words_lookup ON idiom_words(language, word);
"""
INSERT_ENTRIES_SQL = (
    "INSERT INTO entries"
    "(language, lemma, upos, senses_json, gender, article, plural, ipa, principal_parts, h_status) "
    "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
)
INSERT_GREEK_ENTRIES_SQL = (
    "INSERT INTO greek_entries(headword, upos, etymology_number, senses_json) VALUES (?, ?, ?, ?)"
)
INSERT_GREEK_NOUN_FORMS_SQL = (
    "INSERT INTO greek_noun_forms"
    "(headword, etymology_number, genitives_json, genders_json, plural_only) "
    "VALUES (?, ?, ?, ?, ?)"
)
INSERT_GREEK_ADJECTIVE_FORMS_SQL = (
    "INSERT INTO greek_adjective_forms(headword, etymology_number, feminines_json, neuters_json) "
    "VALUES (?, ?, ?, ?)"
)
INSERT_GREEK_VERB_FORMS_SQL = (
    "INSERT INTO greek_verb_forms"
    "(headword, etymology_number, future, aorist, perfect_active, "
    "perfect_middle_passive, aorist_passive) VALUES (?, ?, ?, ?, ?, ?, ?)"
)
INSERT_GERMAN_ADJECTIVAL_NOUNS_SQL = (
    "INSERT INTO german_adjectival_nouns(weak, masculine, female_equivalent) VALUES (?, ?, ?)"
)
INSERT_LSJ_ENTRIES_SQL = (
    "INSERT INTO lsj_entries(entry_id, headword, senses_json, subordinate) VALUES (?, ?, ?, ?)"
)
INSERT_LS_ENTRIES_SQL = (
    "INSERT INTO ls_entries(entry_id, headword, orth, senses_json, homograph) "
    "VALUES (?, ?, ?, ?, ?)"
)
INSERT_IDIOM_ENTRIES_SQL = (
    "INSERT INTO idiom_entries(language, headword, upos, words_json, placeholder_positions_json, reflexive_positions_json, senses_json, source, version) "
    "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)"
)
INSERT_IDIOM_WORDS_SQL = (
    "INSERT INTO idiom_words(language, word, headword, upos, source) VALUES (?, ?, ?, ?, ?)"
)


def load_german_normalization_policy() -> dict:
    path = (
        Path(__file__).resolve().parents[2]
        / "internal"
        / "canonicalization"
        / "german_post1996.json"
    )
    with path.open(encoding="utf-8") as source:
        return json.load(source)


GERMAN_NORMALIZATION_POLICY = load_german_normalization_policy()
GERMAN_V6_EQUIVALENCES = GERMAN_NORMALIZATION_POLICY.get("v6_equivalences", {})


def primary_lemma(value: str) -> str:
    for alternative in value.split("|"):
        alternative = alternative.strip()
        if alternative:
            return alternative
    return ""


def clean_lemma_edges(value: str) -> str:
    edge_cleanup = GERMAN_NORMALIZATION_POLICY["edge_cleanup"]
    preserved = set(edge_cleanup["preserve_characters"])
    categories = set(edge_cleanup["strip_unicode_categories"])

    def is_edge_decoration(character: str) -> bool:
        return character not in preserved and unicodedata.category(character)[0] in categories

    start, end = 0, len(value)
    while start < end and is_edge_decoration(value[start]):
        start += 1
    while end > start and is_edge_decoration(value[end - 1]):
        end -= 1
    return value[start:end] or value


def normalize(language: str, value: str) -> str:
    if language == "de":
        # German orthography treats ß as a distinct letter; casefold would
        # collapse it to ss and diverge from the runtime lookup key.
        value = " ".join(clean_lemma_edges(primary_lemma(value)).strip().lower().split())
        equivalences = GERMAN_NORMALIZATION_POLICY["equivalences"]
        return GERMAN_V6_EQUIVALENCES.get(value, equivalences.get(value, value))
    if language == FRENCH_LANGUAGE:
        # The French profile keeps accents significant (où≠ou, sûr≠sur),
        # folds the typographic apostrophe to ASCII in the canonical lemma
        # only, so aujourd'hui and aujourd’hui share one identity, and strips
        # lemma-edge decoration before and after normalizing. This mirrors
        # Go's french profile and the producer, including the reviewed
        # spelling-variant table (ADR 0187 §5).
        value = clean_lemma_edges(value)
    normalized = " ".join(unicodedata.normalize("NFC", value.strip()).casefold().split())
    if language == FRENCH_LANGUAGE:
        folded = clean_lemma_edges(normalized).replace("\u2019", "'")
        return load_french_spelling_variants().get(folded, folded)
    return normalized


def values(value: object) -> list[str]:
    if isinstance(value, str):
        return [value]
    if isinstance(value, list):
        return [item for item in value if isinstance(item, str)]
    return []


def tags_for(item: dict, sense: dict) -> list[str]:
    tags = values(item.get("tags")) + values(sense.get("tags"))
    return list(OrderedDict((tag, None) for tag in tags).keys())


def gender_for(item: dict, sense: dict) -> str:
    genders = set()
    candidates = tags_for(item, sense)
    for value in candidates:
        if value.casefold() in GENDERS:
            genders.add(GENDERS[value.casefold()])
    for category in values(item.get("categories")):
        lowered = category.casefold()
        for name, gender in GENDERS.items():
            if name in lowered:
                genders.add(gender)
    return next(iter(genders)) if len(genders) == 1 else ""


def plural_for(item: dict) -> str:
    for form in item.get("forms", []):
        if not isinstance(form, dict):
            continue
        tags = {tag.casefold() for tag in values(form.get("tags"))}
        if "plural" in tags or "pl" in tags:
            value = form.get("form")
            if isinstance(value, str) and value.strip():
                return value.strip()
    return ""


def french_invariable(item: dict) -> bool:
    """Report whether a French head template marks the noun invariable.

    Wiktionary records invariability in the head-template expansion rather
    than in an inflection form, for example "prix m (invariable)".
    """
    for template in item.get("head_templates", []):
        if not isinstance(template, dict):
            continue
        expansion = template.get("expansion")
        if isinstance(expansion, str) and FRENCH_INVARIABLE_PATTERN.search(expansion):
            return True
    return False


def plural_or_invariable(language: str, upos: str, item: dict) -> str:
    if upos != "NOUN":
        return ""
    if language == FRENCH_LANGUAGE and french_invariable(item):
        return "invariable"
    return plural_for(item)


def h_status_for(language: str, upos: str, item: dict) -> str:
    """Record French aspirated-h evidence for a noun, else nothing.

    Only Wiktionary's "French terms with aspirated h" category is evidence of
    an aspirated h. Its absence is unknown, never mute. The evidence serves the
    noun article rule, so it is recorded on NOUN rows only.
    """
    if language != FRENCH_LANGUAGE or upos != "NOUN":
        return ""
    for category in values(item.get("categories")):
        if category.casefold().strip() == FRENCH_ASPIRATED_H_CATEGORY:
            return "aspirated"
    return ""


def article_for(language: str, word: str, gender: str, forms: object) -> str:
    supplied = supplied_article_for(language, forms)
    if supplied:
        return supplied
    if language == "de":
        return {"Masc": "der", "Fem": "die", "Neut": "das"}.get(gender, "")
    if language == "el":
        return {"Masc": "ο", "Fem": "η", "Neut": "το"}.get(gender, "")
    # French articles depend on the noun's initial letter and its aspirated-h
    # evidence, so card export resolves them from the derived gender and
    # h-status rather than storing a fixed article here (ADR 0102).
    if language != "it":
        return ""
    return italian_article_for(word, gender)


def italian_article_for(word: str, gender: str) -> str:
    word = word.casefold().strip()
    if not word or not gender:
        return ""
    if word[0] in "aeiouàèéìòóù":
        return "l'"
    if gender == "Fem":
        return "la"
    if word.startswith(("z", "x", "y", "gn", "ps", "pn")) or (
        word.startswith("s") and len(word) > 1 and word[1] not in "aeiouàèéìòóù"
    ):
        return "lo"
    return "il"


def supplied_article_for(language: str, forms: object) -> str:
    article_values = {
        "de": {"der", "die", "das"},
        "it": {"il", "lo", "la", "l'"},
        "el": {"ο", "η", "το"},
    }.get(language, set())
    for form in forms if isinstance(forms, list) else []:
        if not isinstance(form, dict):
            continue
        tags = {tag.casefold() for tag in values(form.get("tags"))}
        if not tags.intersection({"article", "definite", "definite article"}):
            continue
        if "nominative" not in tags or tags.intersection({"plural", "inflected", "inflected form"}):
            continue
        value = form.get("form")
        if isinstance(value, str) and value.strip() and value.casefold().strip() in article_values:
            return value.casefold().strip()
    return ""


def ipa_tags_acceptable(language: str, tags: set[str]) -> bool:
    if language == FRENCH_LANGUAGE:
        # Untagged, or carrying at least one of France, Europe or Paris. IPA
        # that is only otherwise regional is omitted.
        return not tags or bool(tags & FRENCH_IPA_ACCEPTED_TAGS)
    return tags.issubset(IPA_ACCEPTED_TAGS)


def sound_ipa(sound: object, language: str) -> str:
    """Return one sound entry's acceptable IPA, or "" when it is not usable."""
    candidate = ""
    if isinstance(sound, dict):
        if sound.get("note"):
            return ""
        raw = sound.get("ipa")
        if isinstance(raw, str) and raw.strip():
            tags = {tag.casefold() for tag in values(sound.get("tags"))}
            if ipa_tags_acceptable(language, tags):
                candidate = raw.strip()
                if language != FRENCH_LANGUAGE:
                    candidate = OPTIONAL_SEGMENT_PATTERN.sub("", candidate).strip()
    return candidate


def ipa_for(item: dict, language: str) -> str:
    best = ""
    best_rank = None
    for sound in item.get("sounds", []):
        candidate = sound_ipa(sound, language)
        if not candidate:
            continue
        rank = 0 if candidate.startswith("/") and candidate.endswith("/") else 1
        if best_rank is None or rank < best_rank:
            best = candidate
            best_rank = rank
    return best


def italian_plain_spelling(form: str) -> str:
    """Drop Wiktionary's stress marks, keeping an accent on a word's last vowel."""
    words = []
    for word in form.split():
        word = ITALIAN_UNACCENTED_FORMS.get(unicodedata.normalize("NFC", word), word)
        words.append(word[:-1].translate(ITALIAN_ACCENTED_VOWELS) + word[-1:])
    return " ".join(words)


def italian_tagged_forms(forms: object) -> list[tuple[str, set[str]]]:
    """The entry's usable forms in plain spelling, each with its lowercased tags."""
    tagged = []
    for form in forms if isinstance(forms, list) else []:
        if not isinstance(form, dict) or not isinstance(form.get("form"), str):
            continue
        text = italian_plain_spelling(form["form"].strip())
        if text and text != "-":
            tagged.append((text, {tag.casefold() for tag in values(form.get("tags"))}))
    return tagged


def italian_slot_form(tagged: list[tuple[str, set[str]]], required: frozenset[str]) -> str:
    """The first non-variant form carrying every required tag, or ""."""
    for text, tags in tagged:
        if required <= tags and not tags & (ITALIAN_OTHER_FORM_TAGS | VARIANT_FORM_TAGS):
            return text
    return ""


def italian_auxiliaries(tagged: list[tuple[str, set[str]]]) -> str:
    """Every auxiliary not tagged "also" (anywhere), uncommon or archaic, joined by "/"."""
    auxiliaries = [(text, tags) for text, tags in tagged if "auxiliary" in tags]
    excluded = {text for text, tags in auxiliaries if "also" in tags}
    found: list[str] = []
    for text, tags in auxiliaries:
        if text not in excluded and text not in found and not tags & {"uncommon", "archaic"}:
            found.append(text)
    return "/".join(found)


def italian_principal_parts(forms: object) -> str:
    """First-person present, past historic, past participle, then the auxiliary.

    All three verb forms are required; the auxiliary is optional. Only the
    entry's tagged forms are read, so nothing is invented.
    """
    tagged = italian_tagged_forms(forms)
    parts = [italian_slot_form(tagged, required) for required in ITALIAN_FORM_SLOTS]
    if not all(parts):
        return ""
    auxiliary = italian_auxiliaries(tagged)
    return " · ".join([*parts, auxiliary] if auxiliary else parts)


def french_tagged_forms(forms: object) -> list[tuple[str, set[str]]]:
    """The entry's usable forms, each with its lowercased tags."""
    tagged = []
    for form in forms if isinstance(forms, list) else []:
        if not isinstance(form, dict) or not isinstance(form.get("form"), str):
            continue
        text = " ".join(form["form"].strip().split())
        if text and text != "-":
            tagged.append((text, {tag.casefold() for tag in values(form.get("tags"))}))
    return tagged


def french_slot_form(tagged: list[tuple[str, set[str]]], required: frozenset[str]) -> str:
    """The first non-variant form carrying every required tag, or ""."""
    for text, tags in tagged:
        if required <= tags and not tags & (FRENCH_OTHER_FORM_TAGS | VARIANT_FORM_TAGS):
            return text
    return ""


def french_auxiliaries(tagged: list[tuple[str, set[str]]]) -> str:
    """Every auxiliary a compound-tense head names, joined by "/" in its order."""
    found: list[str] = []
    for text, tags in tagged:
        if not tags >= FRENCH_AUXILIARY_HEAD_TAGS:
            continue
        auxiliary = text.removesuffix(FRENCH_PAST_PARTICIPLE_SUFFIX).strip()
        if auxiliary in FRENCH_AUXILIARIES and auxiliary not in found:
            found.append(auxiliary)
    return "/".join(found)


def french_verb_forms(forms: object) -> str:
    """The past participle, then the auxiliary or auxiliaries it takes.

    Both parts are required, and only the entry's tagged forms are read, so
    nothing is invented. A verb taking both auxiliaries keeps the table's
    order ("passé · avoir/être").
    """
    tagged = french_tagged_forms(forms)
    participle = french_slot_form(tagged, FRENCH_PAST_PARTICIPLE_SLOT)
    auxiliary = french_auxiliaries(tagged)
    if not participle or not auxiliary:
        return ""
    return " · ".join([participle, auxiliary])


def greek_tagged_form(form: object) -> tuple[str, set[str]] | None:
    """A usable form's text and lowercased tags, or None for a rejected one.

    A variant (rare, archaic, Katharevousa, ...) is not the learner's first
    choice, and a footnote-marked, bracketed, bound or multi-variant form is not
    a word the card should show.
    """
    if not isinstance(form, dict) or not isinstance(form.get("form"), str):
        return None
    text = form["form"].strip()
    if not text or not text[0].isalpha() or any(marker in text for marker in GREEK_FORM_MARKERS):
        return None
    tags = {tag.casefold() for tag in values(form.get("tags"))}
    if tags & GREEK_VARIANT_TAGS:
        return None
    return text, tags


def greek_aorist_forms(forms: object) -> tuple[str, str]:
    """The first active aorist and first passive aorist among the tagged forms."""
    active = passive = ""
    for form in forms if isinstance(forms, list) else []:
        reading = greek_tagged_form(form)
        if reading is None:
            continue
        text, tags = reading
        if not tags.issuperset(GREEK_AORIST_TAGS):
            continue
        if "active" in tags:
            active = active or text
        elif "passive" in tags:
            passive = passive or text
    return active, passive


def greek_summary_past(forms: object) -> tuple[str, set[str]]:
    """The head template's plain "past" form and the recorded imperfects."""
    summary = ""
    imperfects: set[str] = set()
    for form in forms if isinstance(forms, list) else []:
        reading = greek_tagged_form(form)
        if reading is None:
            continue
        text, tags = reading
        if tags == GREEK_SUMMARY_PAST_TAGS:
            summary = summary or text
        elif tags == GREEK_SUMMARY_IMPERFECT_TAGS or tags >= GREEK_IMPERFECT_TAGS:
            imperfects.add(text)
    return summary, imperfects


def modern_greek_aorist(forms: object) -> tuple[str, str]:
    """The entry's first-person singular aorist and passive aorist, or "".

    Only tagged forms are read. The head template's plain "past" form is a
    fallback for a verb whose conjugation table is absent, unless it is the
    recorded imperfect.
    """
    active, passive = greek_aorist_forms(forms)
    if active or passive:
        return active, passive
    summary, imperfects = greek_summary_past(forms)
    if summary and summary not in imperfects:
        return summary, ""
    return "", ""


def modern_greek_principal_parts(forms: object) -> str:
    """A Modern Greek verb's aorist, then its passive aorist when both exist.

    A deponent verb has no active aorist; its passive-tagged past is its own
    aorist, so it fills the first slot alone. A verb the dictionary gives no
    past perfective form has "" and the card omits the line.
    """
    active, passive = modern_greek_aorist(forms)
    if active:
        return " · ".join([active, passive] if passive else [active])
    return passive


def principal_parts_for(language: str, upos: str, item: dict) -> str:
    if upos != "VERB":
        return ""
    if language == "el":
        return modern_greek_principal_parts(item.get("forms"))
    if language == ITALIAN_LANGUAGE:
        return italian_principal_parts(item.get("forms"))
    if language == FRENCH_LANGUAGE:
        return french_verb_forms(item.get("forms"))
    for template in item.get("head_templates", []):
        if not isinstance(template, dict):
            continue
        expansion = template.get("expansion")
        if not isinstance(expansion, str):
            continue
        match = PRINCIPAL_PARTS_PATTERN.search(expansion)
        if not match:
            continue
        parts = [
            match.group("present").strip(),
            match.group("preterite").strip(),
            match.group("participle").strip(),
        ]
        if all(parts):
            return " · ".join(parts)
    return ""


def upos_for(item: dict, sense: dict) -> list[str]:
    raw_pos = str(item.get("pos", "")).casefold()
    if raw_pos in {"conj", "conjunction"}:
        tags = {tag.casefold() for tag in tags_for(item, sense)}
        if "subordinating" in tags:
            return ["SCONJ"]
        if "coordinating" in tags:
            return ["CCONJ"]
        # Raw conjunction entries do not always carry a qualifier. Keep both
        # analyzer identities available rather than dropping one.
        return ["CCONJ", "SCONJ"]
    upos = POS.get(raw_pos)
    # Keep otherwise eligible meanings when Wiktionary has no POS or a POS we
    # do not map to analyzer identities. The empty index key is deliberately
    # not an invented UPOS; retrieval labels it as weaker lemma-only evidence.
    return [upos] if upos else [""]


def sense_from(item: dict, raw: dict, upos: str) -> dict | None:
    glosses = [gloss.strip() for gloss in values(raw.get("glosses")) if gloss.strip()]
    if not glosses:
        return None
    examples = []
    for example in raw.get("examples", []):
        if isinstance(example, dict) and isinstance(example.get("text"), str):
            examples.append(example["text"])
        elif isinstance(example, str):
            examples.append(example)
    tags = tags_for(item, raw)
    source_phrase = raw.get("phrase")
    phrase = source_phrase if isinstance(source_phrase, str) else ""
    if not phrase and " " in item.get("word", ""):
        phrase = item["word"]
    language = item["lang_code"]
    # French page categories leak gender onto non-noun parts of speech, so the
    # derivation records gender on NOUN rows only.
    gender = "" if language == FRENCH_LANGUAGE and upos != "NOUN" else gender_for(item, raw)
    return {
        "Gloss": glosses[0].strip(),
        "Examples": examples,
        "Topics": values(raw.get("topics")),
        "Tags": tags,
        "Phrase": phrase.strip(),
        "Gender": gender,
        "Article": article_for(language, item["word"], gender, item.get("forms"))
        if upos == "NOUN"
        else "",
        "Plural": plural_or_invariable(language, upos, item),
        "IPA": ipa_for(item, language),
    }


def open_input(path: Path) -> TextIOWrapper:
    if path.suffix == ".gz":
        return gzip.open(path, mode="rt", encoding="utf-8")
    return path.open(encoding="utf-8")


def parsed_items(input_path: Path) -> Iterator[dict]:
    """Yield each non-empty JSON object from a Kaikki dump."""
    with open_input(input_path) as source:
        for line in source:
            if line.strip():
                yield json.loads(line)


def file_sha256(path: Path) -> str:
    open_binary = gzip.open if path.suffix == ".gz" else Path.open
    digest = hashlib.sha256()
    with open_binary(path, "rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def download_cache_path() -> Path:
    cache_root = os.environ.get("XDG_CACHE_HOME") or str(Path.home() / ".cache")
    return Path(cache_root) / "mouseion" / "raw-wiktextract-data.jsonl.gz"


def download_input(force: bool) -> Path:
    output = download_cache_path()
    if output.exists() and not force:
        return output
    if not KAIKKI_DOWNLOAD_URL.startswith(("http://", "https://")):
        # S310: urlopen also accepts file: and custom schemes, so reject
        # anything but the fixed http(s) dump URL before opening it.
        raise RuntimeError(f"refusing to download from a non-http(s) URL: {KAIKKI_DOWNLOAD_URL}")
    output.parent.mkdir(parents=True, exist_ok=True)
    descriptor, temporary_name = tempfile.mkstemp(
        dir=output.parent, prefix=output.name + ".", suffix=".tmp"
    )
    temporary_path = Path(temporary_name)
    try:
        with os.fdopen(descriptor, "wb") as destination, urlopen(KAIKKI_DOWNLOAD_URL) as source:
            shutil.copyfileobj(source, destination)
        temporary_path.replace(output)
    finally:
        temporary_path.unlink(missing_ok=True)
    return output


def new_entry() -> dict:
    return {
        "senses": [],
        "gender": "",
        "genders": set(),
        "article": "",
        "article_from_source": False,
        "fallback_article": "",
        "plural": "",
        "ipa": "",
        "principal_parts": "",
        "h_status": "",
    }


def record_sense(
    entries: dict[tuple[str, str, str], dict],
    key: tuple[str, str, str],
    sense: dict,
    item: dict,
    upos: str,
) -> None:
    language = key[0]
    entry = entries.setdefault(key, new_entry())
    identity = json.dumps(sense, ensure_ascii=False, sort_keys=True)
    if not any(
        json.dumps(existing, ensure_ascii=False, sort_keys=True) == identity
        for existing in entry["senses"]
    ):
        entry["senses"].append(sense)
    if sense["Gender"]:
        entry["genders"].add(sense["Gender"])
    entry["gender"] = next(iter(entry["genders"])) if len(entry["genders"]) == 1 else ""
    source_article = supplied_article_for(language, item.get("forms"))
    if source_article:
        entry["article"] = source_article
        entry["article_from_source"] = True
    elif not entry["fallback_article"]:
        entry["fallback_article"] = sense["Article"]
    if not entry["article_from_source"]:
        entry["article"] = entry["fallback_article"] if entry["gender"] else ""
    entry["plural"] = entry["plural"] or sense["Plural"]
    entry["ipa"] = entry["ipa"] or ipa_for(item, language)
    entry["principal_parts"] = entry["principal_parts"] or principal_parts_for(language, upos, item)
    entry["h_status"] = entry["h_status"] or h_status_for(language, upos, item)


def senses_for_item(item: dict) -> Iterator[tuple[str, dict]]:
    for raw_sense in item.get("senses", []):
        if not isinstance(raw_sense, dict):
            continue
        for upos in upos_for(item, raw_sense):
            sense = sense_from(item, raw_sense, upos)
            if sense is not None:
                yield upos, sense


def indexed_key(item: dict) -> tuple[str, str] | None:
    language = item.get("lang_code")
    if language not in LANGUAGES:
        return None
    word = item.get("word")
    if not isinstance(word, str) or not word.strip():
        return None
    return language, normalize(language, word)


def collect_entries(input_path: Path) -> dict[tuple[str, str, str], dict]:
    entries: dict[tuple[str, str, str], dict] = {}
    for item in parsed_items(input_path):
        key = indexed_key(item)
        if key is None:
            continue
        language, lemma = key
        for upos, sense in senses_for_item(item):
            record_sense(entries, (language, lemma, upos), sense, item, upos)
    return entries


def idiom_headword_words(value: str) -> list[str]:
    """Return the whitespace-separated words of a multi-word headword."""
    return unicodedata.normalize("NFC", value).split()


def _italian_idiom_full_form(word: str) -> str | None:
    """Return one Italian headword word's full form, or None when it is whole.

    ADR 0186 §5: identity is always the full form, so a consonant apocope
    (*far*) and an apostrophe apocope (*mo'*) both stand for the word the
    analyzer returns. A joined elision whose prefix is an apostrophe apocope
    expands too (*sant'antonio* -> *santo antonio*), matching the analyzer's
    token forms and keeping one Idiom from splitting. Case is kept from the
    headword's display.
    """
    normalized = unicodedata.normalize("NFC", word)
    folded = normalized.casefold().replace("\u2019", "'")
    full = ITALIAN_APOSTROPHE_APOCOPES.get(folded) or ITALIAN_IDIOM_APOCOPES.get(folded)
    if full is not None:
        if word[:1].isupper():
            return full[:1].upper() + full[1:]
        return full
    apostrophe = folded.find("'")
    if 0 < apostrophe < len(folded) - 1:
        prefix = folded[: apostrophe + 1]
        expanded = ITALIAN_APOSTROPHE_APOCOPES.get(prefix)
        if expanded is not None:
            display_apostrophe = normalized.find("'")
            if display_apostrophe < 0:
                display_apostrophe = normalized.find("\u2019")
            rest = normalized[display_apostrophe + 1 :]
            if word[:1].isupper():
                expanded = expanded[:1].upper() + expanded[1:]
            return f"{expanded} {rest}"
    return None


def _italian_idiom_identity(language: str, words: list[str]) -> str:
    """Join an idiom headword's words in the form its identity stores."""
    if language != ITALIAN_LANGUAGE:
        return " ".join(words)
    return " ".join(_italian_idiom_full_form(word) or word for word in words)


@dataclass(frozen=True)
class IdiomWordRules:
    """The per-language tables the shared idiom-word normaliser reads.

    contractions and apocopes are the fused words and consonant apocopes the
    analysis expands, and apostrophe_apocopes the apostrophe apocopes it
    restores (*mo'*). drop_commas removes a word's in-word commas, and
    expand_contraction_suffix also expands a contraction that follows an
    elision (*jusqu'aux* is *jusqu'* *à* *les*).
    """

    contractions: dict[str, tuple[str, str]]
    apocopes: dict[str, str] = field(default_factory=dict)
    apostrophe_apocopes: dict[str, str] = field(default_factory=dict)
    drop_commas: bool = False
    expand_contraction_suffix: bool = False


def _idiom_word_tokens(word: str, rules: IdiomWordRules) -> list[str]:
    """Return the analyzer's token forms of one idiom headword word.

    The analysis separates a fused word the way prose does not: a contraction
    (*al*, *au*, *στο*) becomes its two words, and an elided word (*d'accordo*,
    *s'en*, *dell'acqua*) splits at its apostrophe. A consonant apocope takes
    the full form the analysis restores, and an apostrophe apocope (*mo'*,
    *sant'*) its full form. A Greek headword's commas are normalised away:
    most are edge punctuation the analysis emits as its own token (*άκουσον,*),
    and the rule drops every comma, so the matcher sees the word without it.
    When the language also splits a contraction that follows an elision
    (*jusqu'aux* is *jusqu'* *à* *les*), the split's suffix expands too.
    """
    folded = unicodedata.normalize("NFC", word).casefold().replace("\u2019", "'")
    if rules.drop_commas:
        folded = folded.replace(",", "")
        if not folded:
            return []
    contraction = rules.contractions.get(folded)
    if contraction is not None:
        return list(contraction)
    apostrophe = folded.find("'")
    if 0 < apostrophe < len(folded) - 1:
        return _elided_idiom_word_tokens(folded[: apostrophe + 1], folded[apostrophe + 1 :], rules)
    # An apostrophe apocope (*mo'*) ends in its apostrophe, so it never
    # reaches the elision split above.
    apocope = rules.apostrophe_apocopes.get(folded) or rules.apocopes.get(folded)
    return [apocope] if apocope is not None else [folded]


def _elided_idiom_word_tokens(prefix: str, rest: str, rules: IdiomWordRules) -> list[str]:
    """Split an elided idiom word at its apostrophe.

    When the elided prefix is a fused preposition and article (*dell'*), the
    prefix expands first; an apostrophe apocope prefix takes its full form
    (*sant'antonio*).
    """
    contraction = rules.contractions.get(prefix)
    if contraction is not None:
        return [*contraction, rest]
    if rules.expand_contraction_suffix:
        suffix = rules.contractions.get(rest)
        if suffix is not None:
            return [prefix, *suffix]
    apocope = rules.apostrophe_apocopes.get(prefix)
    if apocope is not None:
        return [apocope, rest]
    return [prefix, rest]


# The per-language rules the shared normaliser reads. A language absent from
# this map keeps its headword words unchanged.
IDIOM_WORD_RULES: dict[str, IdiomWordRules] = {
    ITALIAN_LANGUAGE: IdiomWordRules(
        ITALIAN_IDIOM_CONTRACTIONS,
        apocopes=ITALIAN_IDIOM_APOCOPES,
        apostrophe_apocopes=ITALIAN_APOSTROPHE_APOCOPES,
    ),
    GREEK_LANGUAGE: IdiomWordRules(GREEK_IDIOM_CONTRACTIONS, drop_commas=True),
    FRENCH_LANGUAGE: IdiomWordRules(FRENCH_IDIOM_CONTRACTIONS, expand_contraction_suffix=True),
}


def idiom_matching_words(language: str, words: list[str]) -> list[str]:
    """Return an idiom's words in the forms the analysis matches.

    Italian, Greek and French headwords spell words the way prose does, while
    the analyzer expands contractions, splits elisions and (for Italian)
    restores consonant apocopes; a Greek headword may also carry commas inside
    a word. Normalising the headword words the same way lets the ordered
    matcher see them (spec #3872, spec #3926, spec #3898). Every other
    language, such as German, keeps its headword words.
    """
    rules = IDIOM_WORD_RULES.get(language)
    if rules is None:
        return list(words)
    matching: list[str] = []
    for word in words:
        matching.extend(_idiom_word_tokens(word, rules))
    return matching


def sense_is_form_or_alt_of(item: dict, raw_sense: dict) -> bool:
    """Report whether a sense only points at an inflected or alternative form."""
    tags = {tag.casefold() for tag in tags_for(item, raw_sense)}
    return (
        bool(raw_sense.get("form_of"))
        or bool(raw_sense.get("alt_of"))
        or bool(tags & {"form-of", "alt-of"})
    )


def is_demonym(item: dict) -> bool:
    """Report whether a German entry is a demonym.

    Most German demonyms carry Wiktionary's `demonym` tag; others such as
    *New Yorker* carry only the `de:Demonyms` category on their sense.
    """
    if item.get("lang_code") != GERMAN_LANGUAGE:
        return False
    for raw_sense in item.get("senses", []):
        if not isinstance(raw_sense, dict):
            continue
        if DEMONYM_TAG in {tag.casefold() for tag in tags_for(item, raw_sense)}:
            return True
        categories = values(item.get("categories")) + values(raw_sense.get("categories"))
        if any(category.casefold().strip() == DEMONYM_CATEGORY for category in categories):
            return True
    return False


def idiom_senses_for_item(item: dict) -> Iterator[tuple[str, dict]]:
    """Yield only the ordinary senses that make a multi-word entry an idiom.

    Yields nothing for an entry that is not an idiom at all: a proper name, a
    German demonym, or an entry whose only senses are references or the
    literal-use marker.
    """
    # A proper name (surname, place, institution) is never an idiom, and its
    # case-folded words would match ordinary text (#2380).
    if str(item.get("pos", "")).casefold() == WIKTIONARY_NAME_POS:
        return
    # A German demonym is a noun with the same problem (#3369).
    if is_demonym(item):
        return
    senses = []
    for raw_sense in item.get("senses", []):
        if not isinstance(raw_sense, dict) or sense_is_form_or_alt_of(item, raw_sense):
            continue
        for upos in upos_for(item, raw_sense):
            sense = sense_from(item, raw_sense, upos)
            if sense is not None:
                senses.append((upos, sense))
    # An entry that only points at the literal reading has no idiomatic sense.
    # Beside a real sense the marker stays, as evidence of literal use (#2378).
    if all(LITERAL_USE_MARKER.match(sense["Gloss"]) for _upos, sense in senses):
        return
    yield from senses


@dataclass(frozen=True)
class ReviewedSense:
    """One reviewed sense of a reviewed Idiom, with its stable evidence ID."""

    gloss: str
    evidence_id: str


@dataclass(frozen=True)
class ReviewedIdiom:
    headword: str
    words: tuple[str, ...]
    senses: tuple[ReviewedSense, ...] = ()


@dataclass(frozen=True)
class ReviewedIdioms:
    version: str = DEFAULT_REVIEWED_IDIOM_VERSION
    languages: dict[str, tuple[ReviewedIdiom, ...]] = field(default_factory=dict)
    # Normalized Wiktionary headwords the reviewed list drops, per language.
    exclude: dict[str, frozenset[str]] = field(default_factory=dict)


def default_reviewed_idioms_path() -> Path:
    return Path(__file__).resolve().parents[1] / "reviewed_idioms.json"


def _reviewed_idiom_rows(language: str, value: object, version: str) -> tuple[ReviewedIdiom, ...]:
    if not isinstance(value, list):
        raise ValueError(f"reviewed idioms for {language!r} must be a list")
    return tuple(_reviewed_idiom_row(language, row, version) for row in value)


def _reviewed_idiom_senses(headword: str, version: str, value: object) -> tuple[ReviewedSense, ...]:
    """Read a reviewed Idiom's reviewed senses and give each its stable ID.

    ADR 0187 §3: a reviewed Idiom is confirmed by citing its own reviewed
    sense, so its row may carry a gloss the index turns into a citable sense.
    The ID is derived from the reviewed list's version and the sense's
    position, never authored in the reviewed data.
    """
    if not isinstance(value, list):
        raise ValueError(f"reviewed idiom {headword!r} senses must be a list")
    senses = []
    for ordinal, raw_sense in enumerate(value, start=1):
        if not isinstance(raw_sense, dict) or set(raw_sense) != {"gloss"}:
            raise ValueError(
                f"reviewed idiom {headword!r} sense {ordinal} must be an object with only a gloss"
            )
        gloss = raw_sense["gloss"]
        if not isinstance(gloss, str) or not gloss.strip():
            raise ValueError(f"reviewed idiom {headword!r} sense {ordinal} needs a non-empty gloss")
        senses.append(
            ReviewedSense(
                gloss=gloss.strip(),
                evidence_id=f"{version}:{headword}:{ordinal}",
            )
        )
    return tuple(senses)


def _reviewed_idiom_row(language: str, row: object, version: str) -> ReviewedIdiom:
    if not isinstance(row, dict):
        raise ValueError(f"reviewed idiom in {language!r} must be an object")
    headword = row.get("headword")
    words = row.get("words")
    if not isinstance(headword, str) or not headword.strip():
        raise ValueError(f"reviewed idiom in {language!r} needs a headword")
    if not isinstance(words, list) or not all(
        isinstance(word, str) and word.strip() for word in words
    ):
        raise ValueError(f"reviewed idiom {headword!r} needs non-empty words")
    normalized_headword = " ".join(unicodedata.normalize("NFC", headword).split())
    normalized_words = tuple(unicodedata.normalize("NFC", word.strip()) for word in words)
    headword_words = normalized_headword.split()
    # The bound is counted the same way as in the dictionary path: an Italian
    # contraction expands to two analyzed tokens without lengthening the
    # headword, a German placeholder does not count, and French counts the
    # analysis's words for its minimum and the written headword's words for its
    # maximum.
    if not idiom_within_word_bound(language, headword_words):
        minimum, maximum = idiom_word_bounds(language)
        raise ValueError(f"reviewed idiom {headword!r} must have {minimum}-{maximum} words")
    # A row spells its headword either exactly as it reads or with the
    # analysis's words, so an Italian contraction row writes *a il* where
    # the headword writes *al* and still matches.
    if (
        tuple(headword_words) != normalized_words
        and tuple(idiom_matching_words(language, headword_words)) != normalized_words
    ):
        raise ValueError(
            f"reviewed idiom {normalized_headword!r} does not spell its words {normalized_words!r}"
        )
    return ReviewedIdiom(
        headword=normalized_headword,
        words=normalized_words,
        senses=_reviewed_idiom_senses(normalized_headword, version, row.get("senses", [])),
    )


def _reviewed_idiom_excludes(language: str, value: object) -> frozenset[str]:
    """Return the normalized headwords a language's exclude list drops."""
    if not isinstance(value, list):
        raise ValueError(f"reviewed idiom exclude for {language!r} must be a list")
    excluded: set[str] = set()
    for headword in value:
        if not isinstance(headword, str) or not headword.strip():
            raise ValueError(f"reviewed idiom exclude in {language!r} needs a headword")
        words = idiom_headword_words(headword)
        excluded.add(_italian_idiom_identity(language, words))
    return frozenset(excluded)


def load_reviewed_idioms(path: Path) -> ReviewedIdioms:
    """Load Mouseion's reviewed idiom list for every language.

    The list is reviewed data, not dictionary input: malformed rows fail the
    derivation instead of silently disappearing from the index.
    """
    with path.open(encoding="utf-8") as source:
        data = json.load(source)
    if not isinstance(data, dict):
        raise ValueError("reviewed idioms must be an object")
    version = data.get("version")
    if not isinstance(version, str) or not version.strip():
        version = DEFAULT_REVIEWED_IDIOM_VERSION
    version = version.strip()
    languages = data.get("languages", {})
    if not isinstance(languages, dict):
        raise ValueError("reviewed idioms languages must be an object")
    reviewed: dict[str, tuple[ReviewedIdiom, ...]] = {}
    for raw_language, rows in languages.items():
        language = str(raw_language).strip().lower()
        if language not in LANGUAGES:
            raise ValueError(f"reviewed idioms name an unsupported language: {raw_language!r}")
        reviewed[language] = _reviewed_idiom_rows(language, rows, version)
    raw_excludes = data.get("exclude", {})
    if not isinstance(raw_excludes, dict):
        raise ValueError("reviewed idiom exclude must be an object")
    exclude: dict[str, frozenset[str]] = {}
    for raw_language, headwords in raw_excludes.items():
        language = str(raw_language).strip().lower()
        if language not in LANGUAGES:
            raise ValueError(f"reviewed idioms name an unsupported language: {raw_language!r}")
        exclude[language] = _reviewed_idiom_excludes(language, headwords)
    return ReviewedIdioms(version=version.strip(), languages=reviewed, exclude=exclude)


@dataclass(frozen=True)
class GermanFunctionWords:
    """The reviewed German function words an Idiom entry may not consist of."""

    version: str = DEFAULT_GERMAN_FUNCTION_WORD_VERSION
    words: frozenset[str] = frozenset()

    def contains(self, word: str) -> bool:
        return word in self.words


def default_german_function_words_path() -> Path:
    return Path(__file__).resolve().parents[1] / "german_function_words.json"


def load_german_function_words(path: Path) -> GermanFunctionWords:
    """Load the reviewed German function-word list.

    The list is reviewed data, not dictionary input: malformed rows fail the
    derivation instead of silently letting function-word entries into the index.
    Entries are normalized the way a German headword word is, so the list
    matches without repeating every surface form.
    """
    with path.open(encoding="utf-8") as source:
        data = json.load(source)
    if not isinstance(data, dict):
        raise ValueError("german function words must be an object")
    version = data.get("version")
    if not isinstance(version, str) or not version.strip():
        version = DEFAULT_GERMAN_FUNCTION_WORD_VERSION
    raw_words = data.get("words")
    if not isinstance(raw_words, list):
        raise ValueError("german function words must be a list")
    words: set[str] = set()
    for raw_word in raw_words:
        if not isinstance(raw_word, str) or not raw_word.strip():
            raise ValueError("german function words must be non-empty strings")
        word = normalize(GERMAN_LANGUAGE, raw_word)
        if not word:
            raise ValueError(f"german function word {raw_word!r} has no normalized form")
        words.add(word)
    return GermanFunctionWords(version=version.strip(), words=frozenset(words))


def german_function_words_fingerprint(german_function_words: GermanFunctionWords) -> str:
    """Fingerprint the function-word list's contents, not only its version."""
    payload = "\n".join(sorted(german_function_words.words))
    return hashlib.sha256(payload.encode("utf-8")).hexdigest()


def reviewed_exclude_fingerprint(reviewed: ReviewedIdioms) -> str:
    """Fingerprint the reviewed denylist's contents, not only the list version."""
    payload = {
        language: sorted(headwords) for language, headwords in sorted(reviewed.exclude.items())
    }
    return hashlib.sha256(
        json.dumps(payload, ensure_ascii=False, separators=(",", ":"), sort_keys=True).encode(
            "utf-8"
        )
    ).hexdigest()


@dataclass
class IdiomAccumulator:
    """The deduplicated idiom entries and their word lookup rows."""

    entries: dict[tuple[str, str, str, str], dict] = field(default_factory=dict)

    def add(  # noqa: PLR0913 - one row's columns, kept explicit for provenance
        self,
        language: str,
        headword: str,
        upos: str,
        words: list[str],
        senses: list[dict],
        source: str,
        version: str,
    ) -> None:
        normalized_words = [normalize(language, word) for word in words]
        if not normalized_words or any(not word for word in normalized_words):
            return
        key = (language, headword, upos, source)
        entry = self.entries.setdefault(
            key,
            {
                "words": normalized_words,
                # ADR 0158 §3: record which words are placeholders, so no
                # consumer has to keep a second copy of the list.
                "placeholders": [
                    index
                    for index, word in enumerate(words)
                    if is_german_placeholder(language, word)
                ],
                # ADR 0187 §2, ADR 0188 §5: a French reflexive or reviewed
                # Greek weak pronoun is a required word class, so its positions
                # are recorded for matching. It is not a placeholder.
                "reflexives": [
                    index
                    for index, word in enumerate(words)
                    if is_reflexive_word_class(language, word, source)
                ],
                "senses": [],
                "version": version,
            },
        )
        known = {json.dumps(sense, ensure_ascii=False, sort_keys=True) for sense in entry["senses"]}
        for sense in senses:
            identity = json.dumps(sense, ensure_ascii=False, sort_keys=True)
            if identity not in known:
                known.add(identity)
                entry["senses"].append(sense)

    def rows(self) -> tuple[list[tuple], list[tuple]]:
        entries = []
        words = []
        for (language, headword, upos, source), entry in sorted(self.entries.items()):
            words_json = json.dumps(entry["words"], ensure_ascii=False, separators=(",", ":"))
            placeholders_json = json.dumps(
                entry["placeholders"], ensure_ascii=False, separators=(",", ":")
            )
            reflexives_json = json.dumps(
                entry["reflexives"], ensure_ascii=False, separators=(",", ":")
            )
            senses_json = json.dumps(entry["senses"], ensure_ascii=False, separators=(",", ":"))
            entries.append(
                (
                    language,
                    headword,
                    upos,
                    words_json,
                    placeholders_json,
                    reflexives_json,
                    senses_json,
                    source,
                    entry["version"],
                )
            )
            for word in dict.fromkeys(entry["words"]):
                words.append((language, word, headword, upos, source))
        return entries, words


def is_german_function_word_entry(
    language: str, words: list[str], german_function_words: GermanFunctionWords
) -> bool:
    """Report whether every word of a German entry is a reviewed function word.

    ADR 0158 §4: such an entry is not an Idiom, and it would match ordinary
    sentences everywhere. Other languages keep their entries unchanged.
    """
    return language == GERMAN_LANGUAGE and all(
        german_function_words.contains(normalize(language, word)) for word in words
    )


def is_german_placeholder(language: str, word: str) -> bool:
    """Report whether a headword word is a German Idiom placeholder."""
    return language == GERMAN_LANGUAGE and normalize(language, word) in GERMAN_IDIOM_PLACEHOLDERS


def is_french_reflexive(language: str, word: str) -> bool:
    """Report whether a headword word is the French reflexive word class.

    ADR 0187 §2: a standalone se/s' is required, unlike a German placeholder.
    """
    return language == FRENCH_LANGUAGE and normalize(language, word) in FRENCH_REFLEXIVE_WORDS


def is_greek_weak_pronoun(language: str, word: str) -> bool:
    """Report whether a headword word is the Greek weak-pronoun word class.

    ADR 0188 §5: a person-fixed indirect-object clitic is required, unlike a
    German placeholder, and matches any person's weak pronoun.
    """
    return language == GREEK_LANGUAGE and normalize(language, word) in GREEK_WEAK_PRONOUN_WORDS


def is_reflexive_word_class(language: str, word: str, source: str | None = None) -> bool:
    """Report whether a headword word is a clitic word class for ``source``.

    ADR 0187 §2: every French se/s' is the reflexive word class. ADR 0188 §5:
    Greek clitic idioms come from the reviewed-idioms source, and a
    dictionary-derived Greek headword may contain του/της/τους as an article or
    a possessive, so only a reviewed Greek row records the weak-pronoun class.
    """
    if is_french_reflexive(language, word):
        return True
    return source == REVIEWED_IDIOM_SOURCE and is_greek_weak_pronoun(language, word)


def idiom_reflexive_positions(
    language: str, words: list[str], source: str | None = None
) -> list[int]:
    """Return the positions of a headword's clitic word-class words.

    ADR 0187 §2 and ADR 0188 §5 share one mechanism: a required class word
    matches any person's clitic. The Greek class is recorded for a reviewed row
    only, because a dictionary headword's του/της may be an article.
    """
    return [
        index for index, word in enumerate(words) if is_reflexive_word_class(language, word, source)
    ]


def german_matching_words(language: str, words: list[str]) -> list[str]:
    """Return the words matching reads: a German entry without its placeholders."""
    return [word for word in words if not is_german_placeholder(language, word)]


def idiom_word_bounds(language: str) -> tuple[int, int]:
    """Return the minimum and maximum words an idiom headword may have."""
    if language == FRENCH_LANGUAGE:
        return IDIOM_MIN_WORDS, FRENCH_IDIOM_MAX_WORDS
    return IDIOM_MIN_WORDS, IDIOM_MAX_WORDS


def idiom_within_word_bound(language: str, words: list[str]) -> bool:
    """Report whether an idiom headword has the words its language allows.

    An elision splits one written French word into two analysed ones
    (*d'accord* is *d'* *accord*), so the French minimum counts the analysis's
    words. A contraction expands without lengthening the written headword
    (*au* is *à* *le*), so the maximum counts the written words and allows the
    five of *au fur et à mesure*. Every other language counts the headword's
    own words and leaves out a German placeholder.
    """
    if language == FRENCH_LANGUAGE:
        return (
            len(idiom_matching_words(language, words)) >= IDIOM_MIN_WORDS
            and len(words) <= FRENCH_IDIOM_MAX_WORDS
        )
    return IDIOM_MIN_WORDS <= len(german_matching_words(language, words)) <= IDIOM_MAX_WORDS


def collect_german_verb_lemmas(input_path: Path) -> frozenset[str]:
    """Collect the German verb lemmas the dump lists.

    A German headword's last word is its verb, but Wiktionary may label a verb
    frame as a phrase (*zu etwas kommen*). The verb lemmas let the content-word
    rule apply to every German entry regardless of its label (ADR 0158 §3).
    """
    lemmas: set[str] = set()
    for item in parsed_items(input_path):
        if item.get("lang_code") != GERMAN_LANGUAGE:
            continue
        if POS.get(str(item.get("pos", "")).casefold()) != "VERB":
            continue
        word = item.get("word")
        if not isinstance(word, str) or not word.strip():
            continue
        # A German headword puts its verb last, so a verb entry's lemma is its
        # last word (*zu etwas kommen* names *kommen*).
        words = idiom_headword_words(word)
        if not words:
            continue
        lemma = normalize(GERMAN_LANGUAGE, words[-1])
        if lemma:
            lemmas.add(lemma)
    return frozenset(lemmas)


def german_idiom_filters_drop(
    language: str,
    words: list[str],
    german_function_words: GermanFunctionWords,
    german_verb_lemmas: frozenset[str],
) -> bool:
    """Report whether a German-only rule drops the entry (ADR 0158 §3-4)."""
    return is_german_function_word_entry(
        language, words, german_function_words
    ) or not german_entry_has_content_word(
        language, words, german_function_words, german_verb_lemmas
    )


def german_entry_has_content_word(
    language: str,
    words: list[str],
    german_function_words: GermanFunctionWords,
    german_verb_lemmas: frozenset[str],
) -> bool:
    """Report whether a German entry has a content word besides its verb.

    ADR 0158 §3: placeholders and function words do not count, so *zu etwas
    kommen* is not an Idiom. The rule applies to every German entry, not only
    one Wiktionary labels a verb: a frame named as a phrase is the same frame.
    Other languages keep their existing rules.
    """
    if language != GERMAN_LANGUAGE:
        return True
    matching = german_matching_words(language, words)
    if not matching:
        return True
    # German headwords put the verb last. When the last matching word is a
    # verb the entry needs another content word to be an Idiom; otherwise the
    # entry has no verb and the rule does not apply.
    verb = normalize(language, matching[-1])
    if verb not in german_verb_lemmas:
        return True
    return any(
        not german_function_words.contains(normalize(language, word)) for word in matching[:-1]
    )


def idiom_entry_candidate(
    item: dict,
    german_function_words: GermanFunctionWords,
    german_verb_lemmas: frozenset[str],
) -> tuple[str, str, list[str]] | None:
    """Return the language, headword and words of an item that is an Idiom."""
    key = indexed_key(item)
    if key is None:
        return None
    language = key[0]
    word = item.get("word")
    if not isinstance(word, str) or not word.strip():
        return None
    words = idiom_headword_words(word)
    # The word bound is counted the way matching reads the entry: an Italian
    # contraction expands to two analyzed tokens without lengthening the
    # headword, a German placeholder does not count (ADR 0158 §3), and French
    # counts the analysis's words for its minimum and the written headword's
    # words for its maximum.
    if not idiom_within_word_bound(language, words):
        return None
    if german_idiom_filters_drop(language, words, german_function_words, german_verb_lemmas):
        return None
    return language, _italian_idiom_identity(language, words), idiom_matching_words(language, words)


def collect_idiom_entries(
    input_path: Path,
    provider_version: str,
    reviewed: ReviewedIdioms | None = None,
    german_function_words: GermanFunctionWords | None = None,
    german_verb_lemmas: frozenset[str] = frozenset(),
) -> IdiomAccumulator:
    """Collect the two-to-four-word dictionary entries that contain a word.

    A reviewed exclusion drops a Wiktionary entry by headword for its language
    only, and a German entry made only of function words is not an Idiom. German
    placeholders do not count toward the word bound, and a German entry needs a
    content word besides its verb whatever label Wiktionary gives it. Another
    language indexes the same headword unless its own rules drop it.
    """
    if german_function_words is None:
        german_function_words = GermanFunctionWords()
    accumulator = IdiomAccumulator()
    excluded = reviewed.exclude if reviewed is not None else {}
    for item in parsed_items(input_path):
        candidate = idiom_entry_candidate(item, german_function_words, german_verb_lemmas)
        if candidate is None:
            continue
        language, headword, words = candidate
        if headword in excluded.get(language, frozenset()):
            continue
        grouped: dict[str, list[dict]] = {}
        for upos, sense in idiom_senses_for_item(item):
            grouped.setdefault(upos, []).append(sense)
        for upos, senses in grouped.items():
            accumulator.add(
                language,
                headword,
                upos,
                words,
                senses,
                WIKTIONARY_IDIOM_SOURCE,
                provider_version,
            )
    return accumulator


def add_reviewed_idioms(
    accumulator: IdiomAccumulator,
    reviewed: ReviewedIdioms,
    german_function_words: GermanFunctionWords | None = None,
    german_verb_lemmas: frozenset[str] = frozenset(),
) -> None:
    """Add the reviewed list's rows under their own source and version.

    A reviewed German row obeys the same content-word rule as dictionary input;
    a frame the rule rejects fails the derivation rather than becoming an
    entry silently. A row's reviewed senses become the entry's citable senses
    (ADR 0187 §3).
    """
    if german_function_words is None:
        german_function_words = GermanFunctionWords()
    for language, rows in reviewed.languages.items():
        for row in rows:
            words = list(row.words)
            if german_idiom_filters_drop(
                language, words, german_function_words, german_verb_lemmas
            ):
                raise ValueError(f"reviewed idiom {row.headword!r} is not an Idiom")
            accumulator.add(
                language,
                row.headword,
                "",
                words,
                [
                    {
                        "Gloss": sense.gloss,
                        "evidence_id": sense.evidence_id,
                        "Source": REVIEWED_IDIOM_SOURCE,
                        "Origin": REVIEWED_IDIOM_ORIGIN,
                        "Version": reviewed.version,
                    }
                    for sense in row.senses
                ],
                REVIEWED_IDIOM_SOURCE,
                reviewed.version,
            )


def greek_etymology_number(item: dict) -> str:
    value = item.get("etymology_number")
    if isinstance(value, bool):
        return ""
    if isinstance(value, int):
        return str(value)
    if isinstance(value, str) and value.strip():
        return value.strip()
    return ""


def greek_rows_for_item(item: dict) -> list[tuple[str, str, str, str]]:
    word = item.get("word")
    if not isinstance(word, str) or not word.strip():
        return []
    headword = unicodedata.normalize("NFC", word.strip())
    grouped: dict[str, list[dict]] = {}
    for upos, sense in senses_for_item(item):
        grouped.setdefault(upos, []).append(sense)
    if not grouped:
        return []
    etymology_number = greek_etymology_number(item)
    rows = []
    for upos in sorted(grouped):
        senses_json = json.dumps(grouped[upos], ensure_ascii=False, separators=(",", ":"))
        rows.append((headword, upos, etymology_number, senses_json))
    return rows


def collect_greek_entries(input_path: Path) -> list[tuple[str, str, str, str]]:
    # One row per source entry (never merged by key): two Wiktionary homographs
    # that share a headword and part of speech stay separate rows.
    rows: list[tuple[str, str, str, str]] = []
    for item in parsed_items(input_path):
        if item.get("lang_code") != ANCIENT_GREEK_LANGUAGE:
            continue
        rows.extend(greek_rows_for_item(item))
    return sorted(rows)


# ---- Ancient Greek noun forms (issue #3478) ---------------------------------
#
# The forms line of an Ancient Greek noun is its head-template genitive and
# gender, read from the tagged Wiktextract entry. The declension tables in
# "forms" are never read: they mix in Epic and other dialect genitives. The
# expansion looks like "λόγος • (lógos) m (genitive λόγου); second declension".

GREEK_NOUN_HEAD_TEMPLATE = "grc-noun"
GREEK_NOUN_HEAD = re.compile(
    r" • \([^)]*\)(?: (?P<gender>[^(;]+?))?"
    r"(?: \((?:genitive (?P<genitive>.+)|[^)]*)\))?(?:;.*)?$"
)
GREEK_NOUN_GENDER = re.compile(r"^[mfn](?P<plural> pl)?$")
# Greek letters and marks; the only parenthesis allowed is a movable nu, "(ν)".
GREEK_NOUN_FORM = re.compile(r"^(?:[\u0300-\u036f\u0370-\u03ff\u1f00-\u1fff ]|\(ν\))+$")


def greek_noun_genders(gender: str) -> tuple[list[str], bool]:
    """Return the genders ("m", "f", "n") and whether the noun is plural-only.

    A gender that is unknown, dual, or mixes plural and singular readings gives
    no genders: the card then shows no article rather than a wrong one.
    """
    genders: list[str] = []
    plural_flags: set[bool] = set()
    for token in gender.split(" or "):
        match = GREEK_NOUN_GENDER.match(token.strip())
        if match is None:
            return [], False
        if token.strip()[0] not in genders:
            genders.append(token.strip()[0])
        plural_flags.add(match.group("plural") is not None)
    if len(plural_flags) != 1:
        return [], False
    return genders, plural_flags == {True}


def greek_noun_genitives(genitive: str | None) -> list[str]:
    """Return the head template's genitives in its order, or none if any is odd."""
    if not genitive:
        return []
    genitives: list[str] = []
    for part in genitive.split(" or "):
        form = unicodedata.normalize("NFC", part.strip())
        if not GREEK_NOUN_FORM.match(form):
            return []
        if form not in genitives:
            genitives.append(form)
    return genitives


def greek_noun_forms_for_item(item: dict) -> list[tuple[str, str, str, str, int]]:
    """One row per distinct head template of a Wiktextract noun entry."""
    word = item.get("word")
    if item.get("pos") != "noun" or not isinstance(word, str) or not word.strip():
        return []
    headword = unicodedata.normalize("NFC", word.strip())
    etymology_number = greek_etymology_number(item)
    rows: list[tuple[str, str, str, str, int]] = []
    for template in item.get("head_templates") or []:
        if not isinstance(template, dict) or template.get("name") != GREEK_NOUN_HEAD_TEMPLATE:
            continue
        expansion = template.get("expansion")
        match = GREEK_NOUN_HEAD.search(expansion) if isinstance(expansion, str) else None
        if match is None:
            continue
        genders, plural_only = greek_noun_genders(match.group("gender") or "")
        genitives = greek_noun_genitives(match.group("genitive"))
        row = (
            headword,
            etymology_number,
            json.dumps(genitives, ensure_ascii=False, separators=(",", ":")),
            json.dumps(genders, separators=(",", ":")),
            int(plural_only),
        )
        if row not in rows:
            rows.append(row)
    return rows


def collect_greek_noun_forms(input_path: Path) -> list[tuple[str, str, str, str, int]]:
    rows: list[tuple[str, str, str, str, int]] = []
    for item in parsed_items(input_path):
        if item.get("lang_code") != ANCIENT_GREEK_LANGUAGE:
            continue
        rows.extend(greek_noun_forms_for_item(item))
    return sorted(rows)


# ---- Ancient Greek adjective forms (issue #3482) ----------------------------
#
# The forms line of an Ancient Greek adjective is its feminine and neuter, read
# from the head template of a tagged Wiktextract entry, as for nouns. Only the
# four grc-adj templates are read. A three-ending expansion looks like
# "ἀγαθός • (agathós) m (feminine ἀγαθή, neuter ἀγαθόν); first/second declension"
# and a two-ending one like "ἄδικος • (ádikos) m or f (neuter ἄδικον); second
# declension", which stores no feminine. A template that cannot be read stores
# empty forms, so it disagrees with the lemma's readable templates.

GREEK_ADJECTIVE_THREE_ENDING_TEMPLATES = frozenset({"grc-adj-1&2", "grc-adj-1&3"})
GREEK_ADJECTIVE_TWO_ENDING_TEMPLATES = frozenset({"grc-adj-2nd", "grc-adj-3rd"})
GREEK_ADJECTIVE_HEAD = re.compile(
    r" • \([^)]*\) (?P<gender>m|m or f)"
    r"(?: \((?:feminine (?P<feminine>[^,()]+), )?neuter (?P<neuter>[^,()]+)\))?(?:;.*)?$"
)
GREEK_ADJECTIVE_FORM = re.compile(r"^[\u0300-\u036f\u0370-\u03ff\u1f00-\u1fff]+$")


def greek_adjective_forms_list(text: str | None) -> list[str]:
    """Return the alternatives of one template slot in order, or none if any is odd."""
    if not text:
        return []
    forms: list[str] = []
    for part in text.split(" or "):
        form = unicodedata.normalize("NFC", part.strip())
        if not GREEK_ADJECTIVE_FORM.match(form):
            return []
        if form not in forms:
            forms.append(form)
    return forms


def greek_adjective_template_forms(template: object) -> tuple[list[str], list[str]] | None:
    """Return a grc-adj template's feminines and neuters, or None for another template.

    A template whose neuter (or, for three endings, feminine) is missing or not
    plain Greek gives empty lists, so it is stored with no forms.
    """
    if not isinstance(template, dict):
        return None
    name = template.get("name")
    three = name in GREEK_ADJECTIVE_THREE_ENDING_TEMPLATES
    if not three and name not in GREEK_ADJECTIVE_TWO_ENDING_TEMPLATES:
        return None
    expansion = template.get("expansion")
    match = GREEK_ADJECTIVE_HEAD.search(expansion) if isinstance(expansion, str) else None
    if match is None or (match.group("gender") == "m") != three:
        return [], []
    neuters = greek_adjective_forms_list(match.group("neuter"))
    feminines = greek_adjective_forms_list(match.group("feminine")) if three else []
    if not neuters or (three and not feminines):
        return [], []
    return feminines, neuters


def greek_adjective_forms_for_item(item: dict) -> list[tuple[str, str, str, str]]:
    """One row per distinct grc-adj head template of a Wiktextract adjective entry.

    A template that cannot be read, such as an indeclinable adjective's, still
    gives a row, with no forms: it then disagrees with any readable template of
    the same lemma, so the card shows no line rather than half of one. An
    inflected-form entry carries no grc-adj template, so it gives none.
    """
    word = item.get("word")
    if item.get("pos") != "adj" or not isinstance(word, str) or not word.strip():
        return []
    headword = unicodedata.normalize("NFC", word.strip())
    etymology_number = greek_etymology_number(item)
    rows: list[tuple[str, str, str, str]] = []
    for template in item.get("head_templates") or []:
        forms = greek_adjective_template_forms(template)
        if forms is None:
            continue
        row = (
            headword,
            etymology_number,
            json.dumps(forms[0], ensure_ascii=False, separators=(",", ":")),
            json.dumps(forms[1], ensure_ascii=False, separators=(",", ":")),
        )
        if row not in rows:
            rows.append(row)
    return rows


def collect_greek_adjective_forms(input_path: Path) -> list[tuple[str, str, str, str]]:
    rows: list[tuple[str, str, str, str]] = []
    for item in parsed_items(input_path):
        if item.get("lang_code") != ANCIENT_GREEK_LANGUAGE:
            continue
        rows.extend(greek_adjective_forms_for_item(item))
    return sorted(rows)


# ---- German Adjectival nouns (issue #3575) ---------------------------------
#
# Kaikki splits a German Adjectival noun into a masculine -er entry with the
# general meaning (Adliger: "nobleman, noble, aristocrat") and, where it has
# one, a weak -e entry that its structured form_of or forms data marks as the
# female equivalent (Adlige). The table records the link so a lookup of the
# weak form can read the masculine entry, and whether the linking entry has a
# female equivalent. A linked row is dropped when the weak lemma is a noun of
# its own (Dicke "thickness", Taube "dove"), because that lemma is looked up as
# today. A masculine entry with no linking -e entry (Beamter) still gets a row
# under the -er lemma without its final r, unless the weak lemma is a word of
# its own (Rechte, Weise). The gloss text is never read.

GERMAN_ADJECTIVAL_TAG = "adjectival"


def german_adjectival_senses(item: dict) -> list[dict]:
    """Return the entry's senses tagged adjectival."""
    return [
        raw_sense
        for raw_sense in item.get("senses") or []
        if isinstance(raw_sense, dict)
        and GERMAN_ADJECTIVAL_TAG in {tag.casefold() for tag in tags_for(item, raw_sense)}
    ]


def german_form_of_words(sense: dict) -> list[str]:
    """Return the words a sense's structured form_of data points at."""
    words: list[str] = []
    for link in sense.get("form_of") or []:
        if isinstance(link, dict) and isinstance(link.get("word"), str):
            words.append(link["word"])
    return words


def german_masculine_forms(item: dict) -> list[str]:
    """Return the words the entry's forms list tags masculine."""
    words: list[str] = []
    for form in item.get("forms") or []:
        if not isinstance(form, dict) or not isinstance(form.get("form"), str):
            continue
        tags = {tag.casefold() for tag in values(form.get("tags"))}
        if "masculine" in tags:
            words.append(form["form"])
    return words


def german_has_non_form_of_sense(item: dict) -> bool:
    """Report whether a non-adjectival entry carries a sense of its own."""
    return any(
        isinstance(raw_sense, dict) and not sense_is_form_or_alt_of(item, raw_sense)
        for raw_sense in item.get("senses") or []
    )


def german_links_masculine(senses: list[dict], item: dict) -> set[str]:
    """Return the normalized masculine lemmas a weak entry's structured data names."""
    targets = {
        normalize(GERMAN_LANGUAGE, target)
        for sense in senses
        for target in german_form_of_words(sense)
    }
    targets.update(normalize(GERMAN_LANGUAGE, word) for word in german_masculine_forms(item))
    return targets


@dataclass
class GermanAdjectivalLinks:
    """The structured links among German Adjectival-noun entries."""

    masculine: set[str] = field(default_factory=set)
    weak_adjectival: set[str] = field(default_factory=set)
    weak_link_has_non_rare_sense: dict[tuple[str, str], bool] = field(default_factory=dict)
    weak_links: dict[str, set[str]] = field(default_factory=dict)
    independent: set[str] = field(default_factory=set)

    def add(self, item: dict) -> None:
        """Record the links one German noun entry carries."""
        if item.get("lang_code") != GERMAN_LANGUAGE or item.get("pos") != "noun":
            return
        word = item.get("word")
        if not isinstance(word, str) or not word.strip():
            return
        lemma = normalize(GERMAN_LANGUAGE, word)
        senses = german_adjectival_senses(item)
        if not senses:
            if german_has_non_form_of_sense(item):
                self.independent.add(lemma)
            return
        if lemma.endswith("er"):
            self.masculine.add(lemma)
        elif lemma.endswith("e"):
            self.add_weak(lemma, item, senses)

    def add_weak(self, lemma: str, item: dict, senses: list[dict]) -> None:
        """Record a weak -e entry and the masculine lemmas its data names."""
        self.weak_adjectival.add(lemma)
        has_non_rare_sense = any(
            "rare" not in {tag.casefold() for tag in tags_for(item, sense)} for sense in senses
        )
        targets = german_links_masculine(senses, item)
        for target in targets:
            key = (lemma, target)
            self.weak_link_has_non_rare_sense[key] = (
                self.weak_link_has_non_rare_sense.get(key, False) or has_non_rare_sense
            )
        if targets:
            self.weak_links.setdefault(lemma, set()).update(targets)

    def rows(self) -> list[tuple[str, str, int]]:
        """One row per masculine -er entry, linked to its weak -e form."""
        rows: dict[str, tuple[str, str, int]] = {}
        linked_masculine: set[str] = set()
        for weak in sorted(self.weak_links):
            for masculine_lemma in sorted(self.weak_links[weak] & self.masculine):
                linked_masculine.add(masculine_lemma)
                if weak not in self.independent:
                    has_female_equivalent = self.weak_link_has_non_rare_sense[
                        (weak, masculine_lemma)
                    ]
                    rows.setdefault(
                        weak,
                        (weak, masculine_lemma, int(has_female_equivalent)),
                    )
        for masculine_lemma in sorted(self.masculine):
            weak = masculine_lemma[:-1]
            if (
                masculine_lemma in linked_masculine
                or weak in self.weak_adjectival
                or weak in self.independent
            ):
                continue
            rows.setdefault(weak, (weak, masculine_lemma, 0))
        return sorted(rows.values())


def collect_german_adjectival_nouns(input_path: Path) -> list[tuple[str, str, int]]:
    """One row per masculine -er Adjectival noun, linked to its weak -e form.

    A weak -e entry links to a masculine -er entry when its adjectival senses'
    form_of data names it or its forms list it tagged masculine. The female
    equivalent counts when the linking entry has a sense not tagged rare; a
    separate non-linking entry for the same lemma does not. A masculine entry
    with no linking entry gets the weak lemma without its final r, unless that
    lemma is a word of its own.
    """
    links = GermanAdjectivalLinks()
    for item in parsed_items(input_path):
        links.add(item)
    return links.rows()


# ---- Ancient Greek verb principal parts (issue #3481) -----------------------
#
# A verb's principal parts are read from the conjugation tables in "forms". A
# table starts with a row tagged "table-tags" whose form names it ("present",
# "Epic aorist", "contracted present", ...); the rows after it, up to the next
# marker, are that table's forms. Only the plain future, aorist and perfect
# tables count: dialect, Koine and contracted tables are ignored. The present is
# the card's headword, so it is not read here.

GREEK_VERB_HEAD_TEMPLATE = "grc-verb"
GREEK_LENGTH_MARKS = dict.fromkeys((0x0304, 0x0306))
GREEK_VERB_TABLES = ("future", "aorist", "perfect")
GREEK_VERB_FIRST_PERSON = frozenset({"first-person", "singular", "indicative"})


def strip_greek_length_marks(form: str) -> str:
    """Remove the combining macron and breve; accents, breathings and iota stay."""
    decomposed = unicodedata.normalize("NFD", form).translate(GREEK_LENGTH_MARKS)
    return unicodedata.normalize("NFC", decomposed)


def greek_verb_form_row(entry: object) -> tuple[str, set[str]] | None:
    """A conjugation row's form and tags, or None when the row is malformed."""
    if not isinstance(entry, dict):
        return None
    form, tags = entry.get("form"), entry.get("tags")
    if not isinstance(form, str) or not isinstance(tags, list):
        return None
    return form.strip(), {tag for tag in tags if isinstance(tag, str)}


def greek_verb_table_forms(item: dict) -> dict[str, list[tuple[str, set[str]]]]:
    """Each plain table's first-person singular indicatives, in order, with tags.

    A table starts at a "table-tags" row and runs to the next one; rows before
    the first marker, and rows of any other table, are skipped.
    """
    collected: dict[str, list[tuple[str, set[str]]]] = {name: [] for name in GREEK_VERB_TABLES}
    table = ""
    for entry in item.get("forms") or []:
        row = greek_verb_form_row(entry)
        if row is None:
            continue
        form, tags = row
        if "table-tags" in tags:
            table = form
        elif table in collected and tags >= GREEK_VERB_FIRST_PERSON:
            cleaned = strip_greek_length_marks(unicodedata.normalize("NFC", form))
            if cleaned:
                collected[table].append((cleaned, tags))
    return collected


def greek_verb_parts(item: dict) -> tuple[str, str, str, str, str]:
    """Future, aorist, perfect active, perfect middle/passive, aorist passive.

    Each is the first first-person singular indicative of the plain table in
    its order, length marks stripped, or "" when the table has none. A future or
    aorist with no active form takes its first middle form; the perfect active
    never does, because its middle form is already the fourth part.
    """
    collected = greek_verb_table_forms(item)

    def first(table_name: str, wanted: Callable[[set[str]], bool]) -> str:
        return next((form for form, tags in collected[table_name] if wanted(tags)), "")

    def active(tags: set[str]) -> bool:
        return "active" in tags

    def middle(tags: set[str]) -> bool:
        return "middle" in tags

    def passive(tags: set[str]) -> bool:
        return "passive" in tags and "active" not in tags

    def passive_only(tags: set[str]) -> bool:
        return passive(tags) and "middle" not in tags

    return (
        first("future", active) or first("future", middle),
        first("aorist", active) or first("aorist", middle),
        first("perfect", active),
        first("perfect", passive),
        first("aorist", passive_only),
    )


def greek_verb_forms_for_item(item: dict) -> list[tuple[str, str, str, str, str, str, str]]:
    """One row per lemma verb entry: its headword, etymology number and parts."""
    word = item.get("word")
    if item.get("pos") != "verb" or not isinstance(word, str) or not word.strip():
        return []
    templates = item.get("head_templates") or []
    if not any(
        isinstance(template, dict) and template.get("name") == GREEK_VERB_HEAD_TEMPLATE
        for template in templates
    ):
        return []
    headword = unicodedata.normalize("NFC", word.strip())
    return [(headword, greek_etymology_number(item), *greek_verb_parts(item))]


def collect_greek_verb_forms(input_path: Path) -> list[tuple[str, str, str, str, str, str, str]]:
    rows: list[tuple[str, str, str, str, str, str, str]] = []
    for item in parsed_items(input_path):
        if item.get("lang_code") != ANCIENT_GREEK_LANGUAGE:
            continue
        rows.extend(greek_verb_forms_for_item(item))
    return sorted(rows)


# ---- LSJ (Perseus TEI P4) derivation --------------------------------------
#
# The Perseus LSJ files are TEI P4: each main entry is an <entryFree type="main">
# whose key is Beta Code. Senses are nested <sense> elements carrying the source
# numbering (n) and nesting level; English glosses are <tr> elements and passage
# citations are <bibl> elements linked to a CTS URN. The native entry and sense
# ids and the hierarchy are preserved; only Xenophon citations are kept.

LSJ_LETTERS = {
    "a": "α",
    "b": "β",
    "g": "γ",
    "d": "δ",
    "e": "ε",
    "z": "ζ",
    "h": "η",
    "q": "θ",
    "i": "ι",
    "k": "κ",
    "l": "λ",
    "m": "μ",
    "n": "ν",
    "c": "ξ",
    "o": "ο",
    "p": "π",
    "r": "ρ",
    "s": "σ",
    "t": "τ",
    "u": "υ",
    "f": "φ",
    "x": "χ",
    "y": "ψ",
    "w": "ω",
    "v": "ϝ",
}
LSJ_MARKS = {
    ")": "\u0313",
    "(": "\u0314",
    "/": "\u0301",
    "\\": "\u0300",
    "=": "\u0342",
    "+": "\u0308",
    "|": "\u0345",
}
# LSJ keys mark a vowel's quantity with "^" (long) or "_" (short). Quantity is
# not part of the ancient-greek/1 key and OGA lemmas do not carry it, so the
# mark is dropped rather than rendered.
LSJ_LENGTH_MARKS = frozenset({"_", "^"})


def strip_trailing_digits(value: str) -> str:
    """Drop a Beta Code homograph's trailing digits from its key."""
    end = len(value)
    while end > 0 and value[end - 1] in "0123456789":
        end -= 1
    return value[:end]


def strip_length_marks(value: str) -> str:
    """Drop LSJ's "^"/"_" vowel-quantity marks; quantity is not part of the key."""
    return "".join(character for character in value if character not in LSJ_LENGTH_MARKS)


def beta_to_greek(value: str) -> tuple[str, list[str]]:
    """Return (NFC Greek, unknown characters) for a Perseus Beta Code key."""
    out: list[str] = []
    unknown: list[str] = []
    capital = False
    pending = ""
    for character in value:
        if character == "*":
            capital = True
            continue
        if character in LSJ_MARKS:
            if out and not capital:
                out[-1] = out[-1] + LSJ_MARKS[character]
            else:
                pending += LSJ_MARKS[character]
            continue
        base = LSJ_LETTERS.get(character.lower())
        if base is None:
            unknown.append(character)
            continue
        if capital or character.isupper():
            base = base.upper()
            capital = False
        out.append(base + pending)
        pending = ""
    return unicodedata.normalize("NFC", "".join(out)), unknown


def lsj_headword(key: str) -> tuple[str, bool]:
    """Return (NFC headword, admitted). The trailing homograph digit is dropped;
    the homograph is preserved by the row's native entry id, never by numbering."""
    key = strip_trailing_digits(key)
    greek, unknown = beta_to_greek(strip_length_marks(key))
    headword = greek.strip()
    return headword, bool(headword) and not unknown


# LSJ marks a real homograph with a letter in parentheses after the headword
# ("a)/n (A)", "a)/n (B)"). Such an entry is a distinct lexeme even when it only
# redirects, so it stays a competing homograph.
LSJ_HOMOGRAPH_MARKERS = tuple(f"({letter})" for letter in "ABCDEFGHIJKLMNOPQRSTUVWXYZ")


def lsj_has_homograph_marker(preamble: str) -> bool:
    """Report whether LSJ marks the entry as a real homograph, "(A)".."(Z)"."""
    return any(marker in preamble for marker in LSJ_HOMOGRAPH_MARKERS)


def lsj_homograph_number(key: str) -> int:
    """Return a key's trailing homograph number, or 1 when it has none."""
    stripped = strip_trailing_digits(key)
    return int(key[len(stripped) :]) if stripped != key else 1


def lsj_first_orth(element: ElementTree.Element) -> str:
    """Return the entry's first <orth>, the headword it spells."""
    for child in element:
        if child.tag == "orth":
            return "".join(child.itertext()).strip()
    return ""


def lsj_preamble(element: ElementTree.Element) -> str:
    """Return the entry's own text before its first sense."""
    parts: list[str] = []
    for child in element:
        if child.tag == "sense":
            break
        parts.append("".join(child.itertext()))
        parts.append(child.tail or "")
    return " ".join(parts)


def lsj_has_gloss(element: ElementTree.Element) -> bool:
    """Report whether the entry states any English gloss of its own."""
    return any(clean_gloss(element_text(tr)) for tr in element.iter("tr"))


def lsj_has_cross_reference(element: ElementTree.Element) -> bool:
    """Report whether the entry carries a cross-reference ("v. ..." / "= ...")."""
    return element.find(".//xr") is not None


def lsj_subordinate(element: ElementTree.Element) -> bool:
    """Report whether a numbered LSJ entry is a sub-entry, not a homograph.

    LSJ files a phrase ("ou) ga/r") or a redirect stub ("h)/dh, v. *ei)/dw")
    under the bare word's key with a trailing homograph number. Neither is the
    bare lemma's own entry, so neither makes it ambiguous when the bare lemma is
    looked up. A real homograph LSJ marks (A)/(B)/(C) still competes.
    """
    if lsj_homograph_number(element.get("key") or "") < 2:
        return False
    if lsj_has_homograph_marker(lsj_preamble(element)):
        return False
    if " " in lsj_first_orth(element):
        return True
    return not lsj_has_gloss(element) and lsj_has_cross_reference(element)


def element_text(element: ElementTree.Element) -> str:
    return " ".join("".join(element.itertext()).split())


def lsj_citation(bibl: ElementTree.Element) -> str:
    """Return the Xenophon citation text for one <bibl>, or the empty string."""
    urn = bibl.get("n") or ""
    if not urn.startswith(XENOPHON_URN_PREFIX):
        return ""
    parts = []
    for tag in ("author", "title", "biblScope"):
        child = bibl.find(tag)
        if child is not None:
            text = element_text(child)
            if text:
                parts.append(text)
    return " ".join(parts) if parts else urn


# LSJ also marks cognates and loan-words with <tr>: after a language
# abbreviation, usually in the closing "(Cf. Skt. ..., Lat. ...)" etymology.
# Those are not English glosses, so a <tr> after one, or inside a parenthesis
# that names one, is skipped.
#
# LSJ sometimes omits the period after the abbreviations it uses constantly
# ("cf. Lith girdziù", "OHG ei"), so the period is optional for those. The rest
# are written with one, and the abbreviations that are also ordinary words
# ("Copt", "Sumer", "Egypt") only count with it, so prose such as "the entrance
# to Egypt" is not read as a citation. Grammar and citation abbreviations
# (Adv., Subst., Comp., Lit., Rom.) are absent: they introduce English glosses,
# not cognates.
LSJ_COGNATE_LANGUAGES = (
    "Skt",
    "Lat",
    "Lith",
    "Goth",
    "Engl",
    "OE",
    "OHG",
    "Slav",
    "Arm",
    "OIr",
    "Umbr",
    "Osc",
    "Russ",
    "Icel",
    "Av",
    "Hitt",
)
LSJ_COGNATE_LANGUAGE_WORDS = (
    "Heb",
    "Hebr",
    "Aram",
    "Assyr",
    "Bab",
    "Sumer",
    "Accad",
    "Egypt",
    "Copt",
    "Skr",
    "Avest",
    "Lett",
    "OPruss",
    "OSlav",
    "Serb",
    "Celt",
    "Ir",
    "Ital",
    "Armen",
    "Phryg",
)


def lsj_language_pattern(languages: tuple[str, ...]) -> str:
    """Match one LSJ language abbreviation at a word boundary."""
    return r"\b(?:" + "|".join(languages) + r")"


LSJ_COGNATE_LANGUAGE = re.compile(
    lsj_language_pattern(LSJ_COGNATE_LANGUAGES)
    + r"\.?\s*$"
    + "|"
    + lsj_language_pattern(LSJ_COGNATE_LANGUAGE_WORDS)
    + r"\.\s*$"
)
LSJ_COGNATE_LANGUAGE_ANYWHERE = re.compile(
    lsj_language_pattern(LSJ_COGNATE_LANGUAGES + LSJ_COGNATE_LANGUAGE_WORDS) + r"\."
)
LSJ_ETYMOLOGY_NOTE = re.compile(r"\(\s*Cf\.")
LSJ_GLOSS_TRIM = " \t\n,;:"
LSJ_MEANING_START = ":\u2014"


def open_parenthesis(flow: str) -> str:
    """Return the text of the outermost still-open parenthesis, or ''."""
    starts: list[int] = []
    for index, character in enumerate(flow):
        if character == "(":
            starts.append(index)
        elif character == ")" and starts:
            starts.pop()
    return flow[starts[0] :] if starts else ""


def is_cognate(flow: str) -> bool:
    """Report whether a <tr> preceded by flow is a cognate, not an English gloss."""
    if LSJ_COGNATE_LANGUAGE.search(flow):
        return True
    parenthesis = open_parenthesis(flow)
    # A capitalised "(Cf." opens LSJ's closing etymology note.
    return bool(LSJ_ETYMOLOGY_NOTE.match(parenthesis)) or bool(
        LSJ_COGNATE_LANGUAGE_ANYWHERE.search(parenthesis)
    )


def clean_gloss(text: str) -> str:
    """Trim list punctuation; a gloss with no letters is dropped."""
    text = text.strip(LSJ_GLOSS_TRIM)
    return text if any(character.isalpha() for character in text) else ""


@dataclass
class SenseContent:
    """One LSJ sense's own content, gathered in document order. Definitions are
    the glosses LSJ states before the sense's first citation; later glosses
    translate cited usages."""

    glosses: list[str] = field(default_factory=list)
    definitions: list[str] = field(default_factory=list)
    citations: list[str] = field(default_factory=list)
    # flow is the sense's own non-Greek text so far, so each <tr> can be judged
    # by what precedes it.
    flow: list[str] = field(default_factory=list)
    cited: bool = False


def collect_gloss(tr: ElementTree.Element, content: SenseContent) -> None:
    """Record one <tr> as a gloss unless it is a cognate or only punctuation."""
    text = element_text(tr)
    cleaned = "" if is_cognate("".join(content.flow)) else clean_gloss(text)
    if cleaned:
        content.glosses.append(cleaned)
        if not content.cited:
            content.definitions.append(cleaned)
    content.flow.append(text)


def add_flow(content: SenseContent, text: str) -> None:
    """Append sense text. LSJ's ":—" ends a forms paragraph and starts the
    meaning, so the definitions after it are uncited again."""
    content.flow.append(text)
    if LSJ_MEANING_START in text:
        content.cited = False


def collect_sense_content(
    element: ElementTree.Element, content: SenseContent, track_flow: bool = True
) -> None:
    if element.text and track_flow:
        add_flow(content, element.text)
    for child in element:
        # A nested sense is derived on its own; only its tail belongs here.
        if child.tag == "tr":
            collect_gloss(child, content)
        elif child.tag == "bibl":
            content.cited = True
            if citation := lsj_citation(child):
                content.citations.append(citation)
        elif child.tag != "sense":
            # Beta Code writes rough breathing as "(", so Greek text stays out of
            # the flow that parenthesis tracking reads.
            collect_sense_content(child, content, track_flow and child.get("lang") != "greek")
        if child.tail and track_flow:
            add_flow(content, child.tail)


def dedupe(values: list[str]) -> list[str]:
    return list(OrderedDict((value, None) for value in values).keys())


def lsj_sense(element: ElementTree.Element) -> dict:
    content = SenseContent()
    collect_sense_content(element, content)
    sense: dict = {
        "id": (element.get("id") or "").strip(),
        "glosses": dedupe(content.glosses),
        "citations": dedupe(content.citations),
    }
    if content.definitions:
        sense["definitions"] = dedupe(content.definitions)
    if number := (element.get("n") or "").strip():
        sense["n"] = number
    try:
        sense["level"] = int(element.get("level") or "0")
    except ValueError:
        sense["level"] = 0
    children = [lsj_sense(child) for child in element if child.tag == "sense"]
    if children:
        sense["senses"] = children
    return sense


def lsj_rows_for_file(path: Path) -> list[tuple[str, str, str, int]]:
    rows: list[tuple[str, str, str, int]] = []
    # The LSJ files are operator-supplied and digest-pinned (ADR 0101), never
    # fetched from an untrusted source, so entity-expansion attacks are out of
    # scope here.
    for _, element in ElementTree.iterparse(path, events=("end",)):  # noqa: S314
        if element.tag not in ("entryFree", "entry") or element.get("type") != "main":
            continue
        entry_id = (element.get("id") or "").strip()
        headword, admitted = lsj_headword(element.get("key") or "")
        subordinate = lsj_subordinate(element)
        senses = [lsj_sense(child) for child in element if child.tag == "sense"]
        element.clear()
        if not admitted or not entry_id or not senses:
            continue
        senses_json = json.dumps(senses, ensure_ascii=False, separators=(",", ":"))
        rows.append((entry_id, headword, senses_json, int(subordinate)))
    return rows


def collect_lsj_entries(lsj_dir: Path) -> list[tuple[str, str, str, int]]:
    rows: list[tuple[str, str, str, int]] = []
    for path in sorted(lsj_dir.glob("grc.lsj.perseus-eng*.xml")):
        rows.extend(lsj_rows_for_file(path))
    return sorted(rows)


# ---- Lewis & Short (Perseus TEI P4) derivation -----------------------------
#
# L&S is the Latin counterpart of LSJ (ADR 0132). Its entries are
# <entryFree type="main"> (or "hapax") with the same flat <sense> siblings, but
# the English definitions are italic <hi rend="ital"> text rather than <tr>
# (which only translates quoted usages), and its cross-references name a
# headword in <xr><ref>.
# Every entry type is indexed. A "gloss" entry is a word the dictionary knows
# only from an ancient glossary, and most carry a defined sense like any other;
# one that carries no text of its own (ls_keep) is left out.
LS_GLOSS_TYPE = "gloss"
# The pinned lexica holds two encodings of the dictionary; indexing both would
# duplicate every entry id.
LS_FILE = "lat.ls.perseus-eng1.xml"
# "v. pueritia" and "v. 1. lego": the optional number is the L&S homograph
# number, written before the headword and moved to its end by ls_reference_key.
# Each redirect is read by a small helper (ls_plain_redirects and friends) over
# these simple patterns, which keeps every pattern linear.
LS_V_MARK = re.compile(r"\bv\.\s+")
LS_NEIGHBOUR_REFERENCE = re.compile(r"the\s+(?:foll|preced)\.?")
LS_NUMBER_PREFIX = re.compile(r"\d+\.\s+")
LS_HEADWORD_REFERENCE = re.compile(r"[^\W\d_]+\d?")
LS_SPACE = re.compile(r"\s*")
LS_REQUIRED_SPACE = re.compile(r"\s+")
# A participle entry names the verb it comes from, after its <mood>Part.</mood>
# or <pos>P. a.</pos> label: "Part., from percello", "Part. and P. a., from 2. insero".
LS_PARTICIPLE_LABELS = frozenset({"mood", "pos"})
LS_PARTICIPLE_AND = re.compile(r"and\s+P\.\s*a\.\s*[,.]?")
LS_PARTICIPLE_SOURCE = re.compile(r"(?:from|of)\s+")
# "= clueo, q. v." names its entry too.
LS_QV_MARK = re.compile(r"(?:\bfrom|=)\s+")
LS_QV_TAIL = re.compile(r",?\s+q\.\s*v\.")
# "v." written before a child element, as in "v. <itype>prior</itype>".
LS_REDIRECT_LEAD = re.compile(r"\bv\.$")
LS_NUMBERED_REFERENCE = re.compile(r"(\d+)\.\s+")
# A sense that only points at the end of another entry ("v. 1. lego" followed by
# a sense holding "fin. 1."): it carries no text of its own.
LS_POINTER_SENSE = re.compile(r"^fin\.(?:\s*(\d+)\.?)?$")
# A sub-entry opens a sense with its own headword and a grammatical label, as
# "Rōmānus, a, um, adj." does inside "Roma".
LS_SUBENTRY_LABELS = frozenset({"itype", "pos", "gen"})
LS_SUBENTRY_HEADWORD = re.compile(r"^[^\W\d_]+$")
# Italic text after the first citation counts as a definition only when the
# sense has none before it (a sense that opens with a citation, as "turtur" does).
LS_LATE_DEFINITIONS = 3
# A sense that holds this many translations of Latin phrases (translations inside
# quotations, and italic text that Latin prose led) is a list of example phrases;
# its italic text after the first citation is phrase translations, not meanings.
LS_PHRASE_LIST_MIN = 4
# What a redirect copies from the entry it names.
LS_INHERITED_KEYS = ("id", "n", "level", "definitions", "glosses", "phrases")
# Italic text in an L&S sense is a definition unless it is one of the dictionary's
# own abbreviations, a grammatical label or a connective. Compared after
# casefolding and dropping punctuation and spaces.
LS_ABBREVIATIONS = frozenset(
    {
        "abl", "absol", "acc", "act", "adj", "adv", "al", "also", "and", "comp", "cf", "dat",
        "dim", "e g", "esp", "fem", "fig", "freq", "gen", "i e", "id", "imp", "impers",
        "inf", "init", "masc", "n", "neutr", "nom", "or", "part", "pass", "perf", "pl", "plur",
        "poet", "prop", "sc", "sing", "subj", "subst", "sup", "sync", "transf", "trans", "viz",
        "voc", "fin", "med", "extr", "ib", "et", "sq", "sqq", "etc", "ap", "v", "q v", "ad",
        "ad fin", "ad init", "l c", "loc cit",
    }
)  # fmt: skip
# L&S's grammatical notes ("v. inch. n", "gen. sing", "p. a. fin") are written
# only in the dictionary's own abbreviations. The words are the grammatical
# entries of L&S's list of abbreviations, "Other Abbreviations, Signs, etc."
# (Perseus: https://perseus.uchicago.edu/LewisShortAbbreviations.html), plus
# "praes", which the dictionary writes in the same notation as "plqpf". A string
# made only of these words is a grammatical note, not a meaning.
LS_SHORTHAND_WORDS = frozenset(
    {
        "a", "abl", "abs", "absol", "act", "acc", "adj", "adv", "comm", "comp", "conj",
        "dat", "decl", "dep", "dim", "f", "fem", "fin", "finit", "freq", "fut", "gen",
        "imper", "imperf", "impers", "inch", "indecl", "indic", "inf", "init", "intr", "m",
        "masc", "med", "mid", "n", "neutr", "nom", "num", "numer", "p", "part", "pass",
        "perf", "pers", "pl", "plqpf", "plur", "pos", "posit", "pr", "praes", "pres", "pron",
        "propr",
        "sing", "subj", "subst", "sup", "tant", "trans", "v", "voc",
        "sync", "obsol", "conject", "rel",
    }
)  # fmt: skip
# "2d pers" and "first pers" are grammatical only beside a shorthand word, so an
# ordinal never makes a fragment alone.
LS_ORDINAL_WORDS = frozenset({"1st", "2d", "3d", "first", "second", "third"})
# Latin function words the dictionary italicises as construction notes ("With
# quantus", "usually with ut or qui") and correlatives. None is an English word,
# so an italic run made only of them and shorthand is a note, not a meaning.
LS_CONSTRUCTION_WORDS = frozenset(
    {
        "ab", "ac", "adversus", "apud", "atque", "aut", "cum", "de", "deinde", "dum",
        "donec", "enim", "etiam", "etsi", "ex", "igitur", "ita", "itaque", "magis",
        "ne", "nec", "neque", "nisi", "postquam", "potius", "priusquam", "quam",
        "quamquam", "quamvis", "quando", "quanta", "quanto", "quantum", "quantus",
        "quasi", "que", "qui", "quidem", "quin", "quod", "quominus", "se", "sed", "seu",
        "si", "sic", "sive", "tam", "tamen", "tamquam", "tanta", "tanto", "tantum",
        "tantus", "ubi", "ut", "uti", "vel", "vero", "quot", "quotiens", "quoties", "tot",
        "totiens", "toties",
    }
)  # fmt: skip
# Italic text that follows Latin prose translates that prose (a phrase, not the
# sense's meaning); these words do not make the text before it Latin.
LS_LEAD_CONNECTIVES = frozenset({"also", "and", "or"})
LS_LEAD_WORD = re.compile(r"[^\W\d_]+")
LS_DASH = "—"
# An opening connective is an English word, not shorthand.
LS_SHORTHAND_NOT_FIRST = frozenset({"and", "or"})
LS_REPEAT_AUTHORS = frozenset({"id"})
LS_PUNCTUATION = re.compile(r"[^\w]+")


def ls_headword(key: str) -> tuple[str, bool]:
    """Return (headword, admitted): the key without its homograph digit."""
    headword = strip_trailing_digits(key.strip())
    return headword, any(character.isalpha() for character in headword)


def ls_plain(text: str) -> str:
    """Casefold and drop vowel-length marks, so a spelling matches a key."""
    decomposed = unicodedata.normalize("NFD", text.strip())
    return "".join(c for c in decomposed if not unicodedata.combining(c)).casefold()


def ls_is_abbreviation(text: str) -> bool:
    return LS_PUNCTUATION.sub(" ", text.casefold()).strip() in LS_ABBREVIATIONS


def ls_opens_with_article(text: str, words: list[str]) -> bool:
    """ "a part" opens with the English article; "a." and "a. inch" open with the
    abbreviation for active, which the dictionary always writes with its stop."""
    return words[0] == "a" and len(words) > 1 and not text.lstrip().casefold().startswith("a.")


def ls_is_fragment(text: str) -> bool:
    """Whether text is only grammatical shorthand and Latin construction words
    ("gen. sing", "2d pers", "rel. qui", "ut, ne"): a note, not a meaning."""
    words = LS_PUNCTUATION.sub(" ", text.casefold()).split()
    if not words or words[0] in LS_SHORTHAND_NOT_FIRST or ls_opens_with_article(text, words):
        return False
    known = LS_SHORTHAND_WORDS | LS_CONSTRUCTION_WORDS
    return all(word in known or word in LS_ORDINAL_WORDS for word in words) and any(
        word in known for word in words
    )


def ls_drop_open_parenthesis(text: str) -> str:
    """Cut a parenthetical the source text never closes ("(2d pers"): the italic
    run ended inside it, so what is left of it is a fragment."""
    opening = text.rfind("(")
    return text[:opening] if opening >= 0 and ")" not in text[opening:] else text


def ls_drop_dash_fragments(text: str) -> str:
    """Drop each dash-joined part that is only a fragment ("ex conject.—Inf")."""
    parts = [part for part in text.split(LS_DASH) if not ls_is_fragment(part.strip(" ,;:."))]
    return LS_DASH.join(parts)


def ls_normalize_italic_run(text: str) -> str:
    """One italic run with its list punctuation trimmed."""
    return clean_gloss(" ".join(text.split())).rstrip(".")


def ls_definition(text: str) -> str:
    """Clean one italic run into a definition, or the empty string."""
    text = ls_normalize_italic_run(text)
    text = clean_gloss(ls_drop_dash_fragments(ls_drop_open_parenthesis(text))).rstrip(".")
    return "" if not text or ls_is_abbreviation(text) or ls_is_fragment(text) else text


def ls_lost_to_shorthand(text: str) -> bool:
    """Whether a definition run is dropped only because it is a fragment; a run the
    older abbreviation list already dropped does not count."""
    base = ls_normalize_italic_run(text)
    return bool(base) and not ls_is_abbreviation(base) and not ls_definition(text)


def ls_lead_is_latin(lead: str) -> bool:
    """Whether the text before an italic run holds words of its own: the Latin it
    translates. Connectives and punctuation between italic runs do not."""
    words = LS_LEAD_WORD.findall(lead.casefold())
    return any(word not in LS_LEAD_CONNECTIVES for word in words)


def ls_homograph_number(key: str) -> int:
    """The source's homograph number: the key's trailing digits (Pennus2 -> 2),
    or 0 for an entry whose key carries none."""
    stripped = key.strip()
    digits = stripped[len(strip_trailing_digits(stripped)) :]
    return int(digits) if digits else 0


def ls_id_order(identifier: str) -> tuple[int, ...]:
    """Order a source id by its numeric parts, so n9.10 follows n9.2."""
    return tuple(
        int(part) if part.isdigit() else 0 for part in re.split(r"\D+", identifier) if part
    )


def ls_urn_author(urn: str) -> str:
    """The author part of a CTS URN ("phi0474" in ...latinLit:phi0474.phi001:1:2)."""
    match = re.match(r"urn:cts:\w+:([^.:]+)", urn)
    return match.group(1) if match else ""


def ls_bibl(bibl: ElementTree.Element, previous_author: str) -> tuple[dict, str]:
    """Return one citation with its author reference, and the running author.

    "id." repeats the preceding author within the entry. A <bibl> with no author
    element, or an "id." with nothing before it, has no author reference."""
    text = element_text(bibl)
    author_element = bibl.find("author")
    author = element_text(author_element) if author_element is not None else ""
    if ls_plain(author).rstrip(".") in LS_REPEAT_AUTHORS:
        author = previous_author
    elif author:
        previous_author = author
    if not author:
        author = ls_urn_author(bibl.get("n") or "")
    citation = {"author": author, "text": text} if author else {"text": text}
    return citation, previous_author


@dataclass
class LsContent:
    """One L&S sense's own content, gathered in document order."""

    definitions: list[str] = field(default_factory=list)
    translations: list[str] = field(default_factory=list)
    # Translations of quoted or example Latin: kept apart from the meanings.
    phrases: list[str] = field(default_factory=list)
    citations: list[dict] = field(default_factory=list)
    crossrefs: list[dict] = field(default_factory=list)
    # Italic text after the first citation, each with whether Latin prose led it.
    late_definitions: list[tuple[str, bool]] = field(default_factory=list)
    cited: bool = False
    # Inside a <cit>, where a <tr> translates the quotation.
    quoting: int = 0
    # The italic run just read follows Latin prose, so a run that continues it does too.
    phrase_run: bool = False
    # A phrase translation has been read: italic text after it is an example's too.
    phrased: bool = False
    author: str = ""
    shorthand: bool = False


def ls_reference_at(text: str, position: int) -> tuple[str, int] | None:
    """The headword reference ("pueritia", "1. lego", "lego1") that starts at
    position, with the position after it."""
    start = position
    if prefix := LS_NUMBER_PREFIX.match(text, position):
        position = prefix.end()
    if word := LS_HEADWORD_REFERENCE.match(text, position):
        return text[start : word.end()], word.end()
    return None


def ls_plain_redirects(text: str) -> list[str]:
    """The entries named by each "v. word" in the text."""
    found = []
    resume = 0
    for mark in LS_V_MARK.finditer(text):
        if mark.start() < resume:
            continue
        if neighbour := LS_NEIGHBOUR_REFERENCE.match(text, mark.end()):
            found.append(neighbour.group())
            resume = neighbour.end()
        elif reference := ls_reference_at(text, mark.end()):
            found.append(reference[0])
            resume = reference[1]
    return found


def ls_qv_redirects(text: str) -> list[str]:
    """The entries named by each "from word, q. v." or "= word, q. v."."""
    found = []
    resume = 0
    for mark in LS_QV_MARK.finditer(text):
        if mark.start() < resume:
            continue
        reference = ls_reference_at(text, mark.end())
        if reference and (tail := LS_QV_TAIL.match(text, reference[1])):
            found.append(reference[0])
            resume = tail.end()
    return found


def ls_space_end(text: str, position: int = 0) -> int:
    """Return the end of the whitespace run at position; LS_SPACE always matches."""
    match = LS_SPACE.match(text, position)
    return match.end() if match else position


def ls_participle_source(tail: str) -> str:
    """The verb named after a participle label, as in ", from percello" or
    " and P. a., from 2. insero", or the empty string."""
    position = ls_space_end(tail)
    if tail[position : position + 1] in (",", "."):
        position += 1
    position = ls_space_end(tail, position)
    if conjunction := LS_PARTICIPLE_AND.match(tail, position):
        position = ls_space_end(tail, conjunction.end())
    source = LS_PARTICIPLE_SOURCE.match(tail, position)
    reference = ls_reference_at(tail, source.end()) if source else None
    return reference[0] if reference else ""


def ls_text(text: str | None, content: LsContent) -> None:
    """Read the source's own prose: ":—" restarts the definition window, and a
    plain "v. word" outside <xr> is a redirect."""
    if not text:
        return
    if LSJ_MEANING_START in text:
        content.cited = False
    for found in (ls_plain_redirects(text), ls_qv_redirects(text)):
        content.crossrefs.extend({"text": match} for match in found)


def ls_participle_reference(label: ElementTree.Element) -> str:
    """The verb a participle label names in the text after it, or the empty string."""
    tail = label.tail or ""
    if label.tag not in LS_PARTICIPLE_LABELS or not tail.strip():
        return ""
    if not re.match(r"(?:Part|P\. ?a)", element_text(label)):
        return ""
    return ls_participle_source(tail)


def ls_collect(element: ElementTree.Element, content: LsContent) -> None:
    ls_text(element.text, content)
    lead = element.text or ""
    for child in element:
        if (
            child.tag == "itype"
            and LS_REDIRECT_LEAD.search(lead.rstrip())
            and element_text(child).strip()
        ):
            content.crossrefs.append({"text": element_text(child).strip()})
        ls_collect_child(child, content, lead)
        ls_text(child.tail, content)
        lead = child.tail or ""
        if child.tag == "hi" and ls_plain(element_text(child)).rstrip(".") == "v":
            # An italic "v." names the entry in the text after it.
            content.crossrefs.extend({"text": match} for match in ls_plain_redirects("v. " + lead))
        if reference := ls_participle_reference(child):
            content.crossrefs.append({"text": reference})


def ls_collect_child(child: ElementTree.Element, content: LsContent, lead: str) -> None:
    """Read one child of a sense; lead is the text written just before it."""
    if child.tag == "sense":
        return
    italic = child.tag == "hi" and child.get("rend") == "ital"
    if not italic:
        content.phrase_run = False
    if child.tag in ("bibl", "cit"):
        content.cited = True
    if child.tag == "bibl":
        citation, content.author = ls_bibl(child, content.author)
        content.citations.append(citation)
    elif child.tag == "xr":
        if reference := ls_reference(child):
            content.crossrefs.append({"text": reference})
    elif child.tag == "tr":
        ls_add_translation(child, content)
    elif italic:
        ls_add_definition(child, content, lead)
    else:
        quoting = child.tag == "cit"
        content.quoting += quoting
        ls_collect(child, content)
        content.quoting -= quoting


def ls_add_translation(element: ElementTree.Element, content: LsContent) -> None:
    """A <tr> inside a <cit> translates the quotation, a phrase and not a meaning;
    one outside any quotation is a translation of the headword."""
    if gloss := clean_gloss(element_text(element)):
        (content.phrases if content.quoting else content.translations).append(gloss)
        content.phrased |= bool(content.quoting)


def ls_add_definition(element: ElementTree.Element, content: LsContent, lead: str) -> None:
    """Record italic text before the first citation as a definition, and keep
    the italic text after it for a sense that has no definition before it. After
    a citation, italic text that follows Latin prose may translate that prose
    rather than state the meaning; ls_sense decides, by how many such phrases the
    sense holds."""
    if not (definition := ls_definition(element_text(element))):
        content.shorthand |= ls_lost_to_shorthand(element_text(element))
    elif not content.cited:
        content.phrase_run = False
        content.definitions.append(definition)
    else:
        led = content.phrase_run or ls_lead_is_latin(lead)
        content.phrase_run = led
        led = led or content.phrased
        content.phrased = led
        content.late_definitions.append((definition, led))


def ls_reference(xr: ElementTree.Element) -> str:
    ref = xr.find("ref")
    return element_text(ref) if ref is not None else ""


def ls_split_phrases(content: LsContent) -> tuple[list[str], list[str]]:
    """Split a sense's text into its phrase translations and the late meanings it
    falls back on when it has no definition.

    A <tr> inside a quotation is always a phrase. Italic text after the first
    citation that Latin prose led is one too, but only in a sense that holds many
    of them (a list of example phrases, as under "multus"): one such italic in a
    sense with few is how the dictionary states a meaning after an example. Italic
    text that no Latin led is a meaning."""
    led = [text for text, is_led in content.late_definitions if is_led]
    phrase_list = len(content.phrases) + len(led) >= LS_PHRASE_LIST_MIN
    if content.definitions:
        meanings: list[str] = []
    else:
        meanings = [
            text for text, is_led in content.late_definitions if not (is_led and phrase_list)
        ][:LS_LATE_DEFINITIONS]
    phrases = content.phrases + (led if phrase_list else [])
    return phrases, meanings


def ls_sense(element: ElementTree.Element, content: LsContent) -> dict:
    sense: dict = {"id": (element.get("id") or "").strip()}
    if number := (element.get("n") or "").strip():
        sense["n"] = number
    try:
        sense["level"] = int(element.get("level") or "0")
    except ValueError:
        sense["level"] = 0
    if content.definitions:
        sense["definitions"] = dedupe(content.definitions)
    phrases, late = ls_split_phrases(content)
    glosses = dedupe(content.definitions + late + content.translations)
    sense["glosses"] = glosses
    if phrases := [phrase for phrase in dedupe(phrases) if phrase not in glosses]:
        sense["phrases"] = phrases
    if content.citations:
        sense["citations"] = [dict(item) for item in dedupe_dicts(content.citations)]
    if content.crossrefs:
        sense["crossrefs"] = content.crossrefs
    return sense


def dedupe_dicts(values: list[dict]) -> list[dict]:
    seen: dict[str, dict] = OrderedDict()
    for value in values:
        seen.setdefault(json.dumps(value, sort_keys=True, ensure_ascii=False), value)
    return list(seen.values())


def ls_entry_level_sense(entry_id: str, content: LsContent) -> list[dict]:
    """Keep citations and redirects written outside any <sense> on a leading
    level-0 pseudo-sense that carries the entry's own id."""
    if not content.citations and not content.crossrefs:
        return []
    sense: dict = {"id": entry_id, "level": 0, "glosses": []}
    if content.citations:
        sense["citations"] = dedupe_dicts(content.citations)
    if content.crossrefs:
        sense["crossrefs"] = content.crossrefs
    return [sense]


def ls_pointer(element: ElementTree.Element) -> tuple[bool, str]:
    """Whether a sense only points at the end of another entry ("fin. 1."), and
    the number it names. Such a sense carries no text of its own."""
    match = LS_POINTER_SENSE.match(" ".join("".join(element.itertext()).split()))
    return (True, match.group(1) or "") if match else (False, "")


def ls_plain_letters(text: str) -> str:
    """Drop vowel-length marks, keeping case."""
    decomposed = unicodedata.normalize("NFD", text.strip())
    return unicodedata.normalize(
        "NFC", "".join(c for c in decomposed if not unicodedata.combining(c))
    )


def ls_subentry_orth(sense: ElementTree.Element) -> str:
    """The headword a sense opens with, as in "Rōmānus, a, um, adj." inside
    "Roma", or the empty string for a sense that opens with prose."""
    children = list(sense)
    if (sense.text or "").strip():
        return ""
    # A grammatical label may precede the headword ("Subst. absolutorium").
    while children and children[0].tag == "hi" and ls_is_abbreviation(element_text(children[0])):
        if (children[0].tail or "").strip(" ,.;:"):
            return ""
        children = children[1:]
    if not children or children[0].tag != "orth":
        return ""
    first = children[0]
    following = children[1] if len(children) > 1 else None
    if first.get("type") == "alt" or following is None or following.tag not in LS_SUBENTRY_LABELS:
        return ""
    if (first.tail or "").strip(" ,") != "":
        return ""
    return element_text(first)


def ls_span_end(senses: list[dict], start: int) -> int:
    """The index after the senses that belong under the sense at start: the run up
    to the next sense of the same or a higher level. A heading with no text of its
    own ("1. lēgātus, i, m.") is followed by senses written one level above it, so
    its run ends only at the next sense of its own level."""
    level = senses[start].get("level", 0)
    bare = not ls_sense_has_text(senses[start])
    for index in range(start + 1, len(senses)):
        later = senses[index].get("level", 0)
        if later == level or (later < level and not bare):
            return index
    return len(senses)


def ls_subentries(
    entry_id: str, headword: str, senses: list, contents: list[dict], lost: list[bool]
) -> list[dict]:
    """The entries written inside this entry's senses (ls_subentry_orth), each
    with its own sense and the deeper senses that follow it. Their ids are their
    sense ids, so a citation still names the sense it cites."""
    found: list[dict] = []
    for index, sense in enumerate(senses):
        orth = ls_subentry_orth(sense)
        plain = ls_plain_letters(orth)
        if not LS_SUBENTRY_HEADWORD.match(plain) or ls_plain(plain) == ls_plain(headword):
            continue
        end = ls_span_end(contents, index)
        span = [copy.deepcopy(item) for item in contents[index:end]]
        found.append(
            {
                "id": contents[index]["id"],
                "key": plain,
                "headword": plain,
                "orth": orth,
                "homograph": 0,
                "senses": span,
                "parent": entry_id,
                "shorthand": any(lost[index:end]),
            }
        )
    return found


def ls_entry(element: ElementTree.Element) -> dict | None:
    """Derive one L&S entry, or None when it is not an indexable main entry."""
    entry_id = (element.get("id") or "").strip()
    key = element.get("key") or ""
    headword, admitted = ls_headword(key)
    if not admitted or not entry_id:
        return None
    contents = []
    lost = []
    kept = []
    pointer = None
    entry_content = LsContent()
    ls_collect(element, entry_content)
    shorthand = entry_content.shorthand
    author = entry_content.author
    for sense in sorted(element.iter("sense"), key=lambda item: ls_id_order(item.get("id") or "")):
        content = LsContent(author=author)
        ls_collect(sense, content)
        author = content.author
        shorthand |= content.shorthand
        is_pointer, number = ls_pointer(sense)
        if is_pointer and not content.citations:
            pointer = number
            continue
        contents.append(ls_sense(sense, content))
        lost.append(content.shorthand)
        kept.append(sense)
    return {
        "id": entry_id,
        "key": key.strip(),
        "headword": headword,
        "orth": lsj_first_orth(element),
        "homograph": ls_homograph_number(key),
        "senses": ls_entry_level_sense(entry_id, entry_content) + contents,
        "type": element.get("type"),
        "pointer": pointer,
        "shorthand": shorthand,
        "subentries": ls_subentries(entry_id, headword, kept, contents, lost),
    }


def ls_reference_key(text: str) -> str:
    """Move a leading homograph number to the end ("1. lego" names key lego1)."""
    stripped = text.strip()
    match = LS_NUMBERED_REFERENCE.match(stripped)
    if not match:
        return text
    headword = stripped[match.end() :]
    return f"{headword}{match.group(1)}" if headword and "\n" not in headword else text


def ls_neighbour(entries: list[dict], position: int, text: str) -> dict | None:
    """The entry "the foll. art." or "the preced. word" names: the next or the
    previous entry in the dictionary's own order."""
    if text.startswith("the foll"):
        step = 1
    elif text.startswith("the preced"):
        step = -1
    else:
        return None
    index = position + step
    return entries[index] if 0 <= index < len(entries) else None


def ls_resolve_reference(
    entries: list[dict],
    position: int,
    reference: dict,
    by_key: dict[str, list[dict]],
    by_headword: dict[str, list[dict]],
) -> dict | None:
    """The one entry a cross-reference names, or None when it names none or
    several."""
    plain = ls_plain(ls_reference_key(reference["text"])).strip()
    if neighbour := ls_neighbour(entries, position, plain):
        return neighbour
    candidates = by_key.get(plain, []) if plain[-1:].isdigit() else by_headword.get(plain, [])
    if len(candidates) > 1:
        # "asper" names the adjective, not the surname "Asper".
        spelled = ls_plain_letters(ls_reference_key(reference["text"]))
        candidates = [item for item in candidates if ls_plain_letters(item["headword"]) == spelled]
    return candidates[0] if len(candidates) == 1 else None


def ls_resolve(entries: list[dict]) -> None:
    """Resolve each cross-reference to the one entry it names.

    A reference with a homograph digit names its entry by full key; a bare
    headword resolves only when exactly one entry carries it. Anything else
    ("infra", "the foll.", an ambiguous homograph) stays unresolved."""
    by_key: dict[str, list[dict]] = {}
    by_headword: dict[str, list[dict]] = {}
    for entry in entries:
        by_key.setdefault(ls_plain(entry["key"]), []).append(entry)
        by_headword.setdefault(ls_plain(entry["headword"]), []).append(entry)
    for position, entry in enumerate(entries):
        for sense in entry["senses"]:
            for reference in sense.get("crossrefs", []):
                target = ls_resolve_reference(entries, position, reference, by_key, by_headword)
                if target:
                    reference["entry_id"] = target["id"]
                    reference["headword"] = target["headword"]


def ls_sense_has_text(sense: dict) -> bool:
    """Whether a sense has any text of its own, meaning or phrase."""
    return bool(sense.get("glosses") or sense.get("phrases"))


def ls_has_text(entry: dict) -> bool:
    return any(ls_sense_has_text(sense) for sense in entry["senses"])


def ls_keep(entry: dict) -> bool:
    """Every entry stays, but a glossary-only word with no sense text of its own
    (a bare "Gloss. Philox." line) is not a dictionary entry. One whose text was
    only grammatical shorthand stays, so its id and citations keep resolving."""
    return entry.get("type") != LS_GLOSS_TYPE or ls_has_text(entry) or entry.get("shorthand", False)


def ls_pointed_senses(target: list[dict], number: str | None) -> list[dict]:
    """The target's own senses a stub points at. "fin. N." is the last sense
    numbered N with the deeper senses that follow it; a bare "fin." is the entry's
    last top-level section; no pointer is the whole entry."""
    own = [sense for sense in target if sense.get("level", 0) > 0 and ls_sense_has_text(sense)]
    if number is None:
        return own
    if number == "":
        tops = [i for i, sense in enumerate(target) if sense.get("level", 0) == 1]
        if len(tops) < 2:
            return own
        return [sense for sense in target[tops[-1] :] if ls_sense_has_text(sense)]
    start = next(
        (i for i in range(len(target) - 1, -1, -1) if target[i].get("n") == number),
        None,
    )
    if start is None:
        return []
    end = ls_span_end(target, start)
    return [sense for sense in target[start:end] if ls_sense_has_text(sense)]


def ls_redirect_targets(entry: dict) -> list[str]:
    """The ids of the other entries an entry's cross-references resolve to."""
    ids: list[str] = []
    for sense in entry["senses"]:
        for reference in sense.get("crossrefs", []):
            target = reference.get("entry_id")
            if target and target != entry["id"] and target not in ids:
                ids.append(target)
    return ids


def ls_settle(entry: dict, by_id: dict[str, dict], visiting: frozenset[str]) -> None:
    """Give a redirect-only entry the text of the single entry it resolves to."""
    if entry.get("settled"):
        return
    entry["settled"] = True
    if ls_has_text(entry):
        return
    targets = ls_redirect_targets(entry)
    if len(targets) != 1 or targets[0] in visiting:
        return
    target = by_id[targets[0]]
    ls_settle(target, by_id, visiting | {entry["id"]})
    copied = [
        {key: value for key, value in sense.items() if key in LS_INHERITED_KEYS}
        for sense in ls_pointed_senses(target["senses"], entry.get("pointer"))
    ]
    entry["senses"] = entry["senses"] + copied


def ls_inherit(entries: list[dict]) -> None:
    """Give an entry that only redirects ("v. pueritia") the text of the one entry
    it resolves to: the definitions and glosses of that entry's senses, or the
    span "fin. N." points at. A redirect that resolves to no single entry, or to
    an entry with no text, stays as written. Citations are not copied."""
    by_id = {entry["id"]: entry for entry in entries}
    for entry in entries:
        ls_settle(entry, by_id, frozenset())


def ls_add_subentries(entries: list[dict]) -> list[dict]:
    """Add the entries written inside other entries' senses whose headword has no
    entry with text of its own, once per source sense."""
    held = {ls_plain(entry["headword"]) for entry in entries if ls_has_text(entry)}
    added = []
    for entry in entries:
        for sub in entry["subentries"]:
            plain = ls_plain(sub["headword"])
            if plain not in held and (ls_has_text(sub) or sub["shorthand"]):
                held.add(plain)
                added.append(sub)
    return entries + added


def collect_ls_entries(ls_dir: Path) -> list[tuple[str, str, str, str, int]]:
    entries: list[dict] = []
    for path in sorted(ls_dir.glob(LS_FILE)):
        # Operator-supplied and digest-pinned, as for LSJ.
        for _, element in ElementTree.iterparse(path, events=("end",)):  # noqa: S314
            if element.tag in ("entryFree", "entry"):
                if entry := ls_entry(element):
                    entries.append(entry)
                element.clear()
    entries = [entry for entry in entries if ls_keep(entry)]
    entries.sort(key=lambda item: (ls_id_order(item["id"]), item["id"]))
    ls_resolve(entries)
    ls_inherit(entries)
    entries = ls_add_subentries(entries)
    entries.sort(key=lambda item: (ls_id_order(item["id"]), item["id"]))
    return [
        (
            entry["id"],
            entry["headword"],
            entry["orth"],
            json.dumps(entry["senses"], ensure_ascii=False, separators=(",", ":")),
            entry["homograph"],
        )
        for entry in entries
    ]


@dataclass(frozen=True)
class SourceMetadata:
    """The dump provenance recorded in the index's metadata table."""

    dump_date: str = ""
    extraction_date: str = ""
    wiktextract_commit: str = ""
    # The sha256 of the raw Kaikki/Wiktextract input file. `derive` computes it
    # from the input when a caller does not supply one.
    source_sha256: str = ""


@dataclass(frozen=True)
class LsjSource:
    """The pinned PerseusDL/lexica LSJ TEI directory and its revision pin."""

    directory: Path
    pin: str = LSJ_PIN


@dataclass(frozen=True)
class LsSource:
    """The pinned PerseusDL/lexica Lewis & Short TEI directory and its pin."""

    directory: Path
    pin: str = LS_PIN


@dataclass
class DerivedRows:
    """The row sets a derivation collects before writing the index."""

    entries: dict[tuple[str, str, str], dict]
    greek_entries: list[tuple[str, str, str, str]]
    greek_noun_forms: list[tuple[str, str, str, str, int]]
    greek_adjective_forms: list[tuple[str, str, str, str]]
    greek_verb_forms: list[tuple[str, str, str, str, str, str, str]]
    german_adjectival_nouns: list[tuple[str, str, int]]
    lsj_entries: list[tuple[str, str, str, int]]
    ls_entries: list[tuple[str, str, str, str, int]]
    idiom_entries: list[tuple[str, str, str, str, str, str, str, str, str]]
    idiom_words: list[tuple[str, str, str, str, str]]


def metadata_rows(  # noqa: PLR0913 - one pin per derived dictionary source
    provider_version: str,
    source: SourceMetadata,
    lsj_pin: str,
    ls_pin: str = "",
    german_function_words_version: str = "",
    german_function_words_sha256: str = "",
    reviewed_exclude_sha256: str = "",
) -> dict[str, str]:
    rows = {
        "index_format": str(
            LSJ_INDEX_FORMAT_VERSION if lsj_pin or ls_pin else INDEX_FORMAT_VERSION
        ),
        "provider_version": provider_version,
        "license": "Wiktionary-derived data: CC BY-SA 4.0 / GFDL",
        "generated_at": date.today().isoformat(),
        "source": "Kaikki.org Wiktextract enwiktionary JSONL",
        "attribution": "Wiktionary contributors; CC BY-SA 4.0 / GFDL",
        "dump_date": source.dump_date,
        "extraction_date": source.extraction_date,
        "wiktextract_commit": source.wiktextract_commit,
        "source_sha256": source.source_sha256,
    }
    if lsj_pin:
        rows["lsj_pin"] = lsj_pin
    if ls_pin:
        rows["ls_pin"] = ls_pin
    # The reviewed function-word list and denylist decide which German entries
    # exist, so the index records their versions and a fingerprint of their
    # contents. The idiom digest folds both in, so a reviewed-data change
    # rebuilds counts even when it changes no entry row.
    if german_function_words_version:
        rows["german_function_words_version"] = german_function_words_version
    if german_function_words_sha256:
        rows["german_function_words_sha256"] = german_function_words_sha256
    if reviewed_exclude_sha256:
        rows["reviewed_idioms_exclude_sha256"] = reviewed_exclude_sha256
    return rows


def entry_rows(
    entries: dict[tuple[str, str, str], dict],
) -> Iterator[tuple[str, str, str, str, str, str, str, str, str, str]]:
    for (language, lemma, upos), entry in sorted(entries.items()):
        yield (
            language,
            lemma,
            upos,
            json.dumps(entry["senses"], ensure_ascii=False, separators=(",", ":")),
            entry["gender"],
            entry["article"],
            entry["plural"],
            entry["ipa"],
            entry["principal_parts"],
            entry["h_status"],
        )


def write_index(  # noqa: PLR0913 - one pin per derived dictionary source
    output_path: Path,
    rows: DerivedRows,
    provider_version: str,
    source: SourceMetadata,
    lsj_pin: str,
    ls_pin: str = "",
    german_function_words_version: str = "",
    german_function_words_sha256: str = "",
    reviewed_exclude_sha256: str = "",
) -> None:
    output_path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(
        dir=output_path.parent, prefix=output_path.name + ".", suffix=".tmp", delete=False
    ) as temporary:
        temporary_path = Path(temporary.name)
    try:
        connection = sqlite3.connect(temporary_path)
        connection.executescript(SCHEMA)
        connection.executemany(
            "INSERT INTO metadata(key, value) VALUES (?, ?)",
            metadata_rows(
                provider_version,
                source,
                lsj_pin,
                ls_pin,
                german_function_words_version,
                german_function_words_sha256,
                reviewed_exclude_sha256,
            ).items(),
        )
        connection.executemany(INSERT_ENTRIES_SQL, entry_rows(rows.entries))
        connection.executemany(INSERT_GREEK_ENTRIES_SQL, rows.greek_entries)
        connection.executemany(INSERT_GREEK_NOUN_FORMS_SQL, rows.greek_noun_forms)
        connection.executemany(INSERT_GREEK_ADJECTIVE_FORMS_SQL, rows.greek_adjective_forms)
        connection.executemany(INSERT_GREEK_VERB_FORMS_SQL, rows.greek_verb_forms)
        connection.executemany(INSERT_GERMAN_ADJECTIVAL_NOUNS_SQL, rows.german_adjectival_nouns)
        connection.executemany(INSERT_LSJ_ENTRIES_SQL, rows.lsj_entries)
        connection.executemany(INSERT_LS_ENTRIES_SQL, rows.ls_entries)
        connection.executemany(INSERT_IDIOM_ENTRIES_SQL, rows.idiom_entries)
        connection.executemany(INSERT_IDIOM_WORDS_SQL, rows.idiom_words)
        connection.commit()
        connection.execute("PRAGMA journal_mode = OFF")
        connection.close()
        temporary_path.chmod(0o644)
        temporary_path.replace(output_path)
    finally:
        temporary_path.unlink(missing_ok=True)


def derive(  # noqa: PLR0913 - the derivation's optional inputs, one per source
    input_path: Path,
    output_path: Path,
    provider_version: str,
    source: SourceMetadata | None = None,
    lsj: LsjSource | None = None,
    reviewed_idioms: ReviewedIdioms | None = None,
    ls: LsSource | None = None,
    german_function_words: GermanFunctionWords | None = None,
) -> None:
    source = source or SourceMetadata()
    if not source.source_sha256:
        source = replace(source, source_sha256=file_sha256(input_path))
    if reviewed_idioms is None:
        reviewed_idioms = load_reviewed_idioms(default_reviewed_idioms_path())
    if german_function_words is None:
        german_function_words = load_german_function_words(default_german_function_words_path())
    german_verb_lemmas = collect_german_verb_lemmas(input_path)
    idioms = collect_idiom_entries(
        input_path,
        provider_version,
        reviewed_idioms,
        german_function_words,
        german_verb_lemmas,
    )
    add_reviewed_idioms(idioms, reviewed_idioms, german_function_words, german_verb_lemmas)
    idiom_entries, idiom_words = idioms.rows()
    rows = DerivedRows(
        entries=collect_entries(input_path),
        greek_entries=collect_greek_entries(input_path),
        greek_noun_forms=collect_greek_noun_forms(input_path),
        greek_adjective_forms=collect_greek_adjective_forms(input_path),
        greek_verb_forms=collect_greek_verb_forms(input_path),
        german_adjectival_nouns=collect_german_adjectival_nouns(input_path),
        lsj_entries=collect_lsj_entries(lsj.directory) if lsj else [],
        ls_entries=collect_ls_entries(ls.directory) if ls else [],
        idiom_entries=idiom_entries,
        idiom_words=idiom_words,
    )
    write_index(
        output_path,
        rows,
        provider_version,
        source,
        lsj.pin if lsj else "",
        ls.pin if ls else "",
        german_function_words.version,
        german_function_words_fingerprint(german_function_words),
        reviewed_exclude_fingerprint(reviewed_idioms),
    )


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser()
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--input", type=Path, help="raw Kaikki/Wiktextract JSONL(.gz)")
    source.add_argument(
        "--download", action="store_true", help="download the raw Kaikki dump first"
    )
    parser.add_argument("--force-download", action="store_true", help="redownload the Kaikki dump")
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--provider-version")
    parser.add_argument("--dump-date", default="")
    parser.add_argument("--extraction-date", default=date.today().isoformat())
    parser.add_argument("--wiktextract-commit", default="")
    parser.add_argument("--lsj-dir", type=Path, help="PerseusDL/lexica grc/lsj TEI directory")
    parser.add_argument("--lsj-pin", default=LSJ_PIN, help="pinned PerseusDL/lexica revision")
    parser.add_argument("--ls-dir", type=Path, help="PerseusDL/lexica lat/ls TEI directory")
    parser.add_argument("--ls-pin", default=LS_PIN, help="pinned PerseusDL/lexica revision")
    parser.add_argument(
        "--reviewed-idioms",
        type=Path,
        help="reviewed idiom list (default: nlp/reviewed_idioms.json)",
    )
    return parser


def check_options(parser: argparse.ArgumentParser, args: argparse.Namespace) -> None:
    """Refuse option combinations argparse cannot express."""
    if args.force_download and not args.download:
        parser.error("--force-download requires --download")
    for option, directory in (("--lsj-dir", args.lsj_dir), ("--ls-dir", args.ls_dir)):
        if directory and not directory.is_dir():
            parser.error(f"{option} is not a directory: {directory}")


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    check_options(parser, args)
    input_path = args.input
    if args.download:
        try:
            input_path = download_input(args.force_download)
        except (OSError, RuntimeError) as error:
            parser.error(f"could not download Kaikki dump: {error}")
    provider_version = (
        args.provider_version
        or f"dump={args.dump_date or 'unknown'};extraction={args.extraction_date};wiktextract={args.wiktextract_commit or 'unknown'}"
    )
    try:
        reviewed_idioms = load_reviewed_idioms(
            args.reviewed_idioms or default_reviewed_idioms_path()
        )
    except (OSError, ValueError) as error:
        parser.error(f"could not load reviewed idioms: {error}")
    try:
        german_function_words = load_german_function_words(default_german_function_words_path())
    except (OSError, ValueError) as error:
        parser.error(f"could not load German function words: {error}")
    derive(
        input_path,
        args.output,
        provider_version,
        SourceMetadata(
            dump_date=args.dump_date,
            extraction_date=args.extraction_date,
            wiktextract_commit=args.wiktextract_commit,
        ),
        LsjSource(directory=args.lsj_dir, pin=args.lsj_pin) if args.lsj_dir else None,
        reviewed_idioms,
        LsSource(directory=args.ls_dir, pin=args.ls_pin) if args.ls_dir else None,
        german_function_words,
    )
    print(f"Wrote {args.output}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

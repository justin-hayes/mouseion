# ADR 0168: Ancient Greek noun forms line from Kaikki, LSJ stays the meaning evidence

Status: **Accepted; implemented (#3478)** · Date: 2026-12-08 · Author: Justin + OpenCode · Extended to verbs by [ADR 0170](0170-ancient-greek-verb-principal-parts.md)

Amends [ADR 0101](0101-ancient-greek-cards-from-source-evidence.md) ("LSJ
replaces Wiktionary for Greek") for the forms line only. Extends the Study forms
line of #3201. Tracked by [#3478](https://github.com/justin-hayes/mouseion/issues/3478);
verb principal parts ([#3481](https://github.com/justin-hayes/mouseion/issues/3481))
and adjective endings ([#3482](https://github.com/justin-hayes/mouseion/issues/3482))
are separate. It adds an index table and a format version; it changes no
Postgres schema and needs no migration.

## Context

ADR 0110 lists principal parts and irregular forms among the dictionary
evidence learners need, and an Ancient Greek (`grc`) Study card is a
source-evidence card whose Dictionary entry display is LSJ. LSJ carries the
article in the preamble of only 41,382 of 111,895 entries and rarely a
structured genitive. The pinned Kaikki `grc` dump carries a genitive and gender
for almost every noun lemma in its head template, for example
`λόγος • (lógos) m (genitive λόγου); second declension`. The declension tables
in `forms` mix in Epic and other dialect genitives (`λόγοιο`), and the index's
old `greek_entries.forms_json` kept form strings without tags (#3467 dropped it).

## Decision

1. **Kaikki is Ancient Greek's forms source; LSJ stays its only meaning
   evidence.** The forms feed the Study forms line only. LSJ remains the only
   Meaning evidence and Dictionary entry display for `grc`. Forms are never
   derived from Corpus analysis, LSJ prose or a guess.
2. **Scope is nouns.** UPOS `NOUN` only. Verbs, adjectives and proper nouns show
   no line (verbs: see [ADR 0170](0170-ancient-greek-verb-principal-parts.md);
   adjectives: see [ADR 0171](0171-ancient-greek-adjective-forms-line.md)).
3. **Format.** The headword, the full genitive, then the article:
   `Noun · λόγος, λόγου, ὁ`. Gender unknown: `λόγος, λόγου`. Genitive unknown:
   `λόγος, ὁ`. Both unknown: no line. A noun the head template marks common
   gender (`m or f`) shows `ὁ, ἡ`; one it marks plural-only shows the nominative
   plural article (οἱ, αἱ, τά), for example `Ἀθῆναι, Ἀθηνῶν, αἱ`. A gender the
   template does not state plainly (`?`, dual, or mixed plural and singular)
   counts as unknown.
4. **Genitive source.** Only the head template's genitive and gender, read from
   its expansion. Never the declension tables. Several genitives in the template
   all show, joined by ` / ` in the template's order. A genitive that is not
   plain Greek (for example "…, variously declined") is dropped whole.
5. **Length marks.** The combining macron (U+0304) and breve (U+0306) are
   stripped from the genitive, so the line matches the unmarked headword.
   Accents, breathings and the iota subscript stay.
6. **Matching and homographs.** The card's canonical lemma matches the Kaikki
   `word` through the same ancient-greek/1 key as the Greek entries, after
   stripping length marks from `word`, using
   noun entries whose head template is `grc-noun` only. When several entries
   match (separate etymologies) the line shows only if they all agree on
   genitive and gender; agreeing entries collapse into one line, and
   disagreeing entries show none. Kaikki entries are not paired with LSJ
   homographs.
7. **Derivation and index.** The dictionary-index derivation gains a
   `greek_noun_forms` table, one row per distinct `grc-noun` head template of a
   noun entry (`headword`, `etymology_number`, `genitives_json`, `genders_json`,
   `plural_only`), and index format 11 (LSJ and non-LSJ alike). The Go index loads
   it with the Greek entries and its `Lookup` for `grc` + `NOUN` returns the
   fields on `enrichment.LexicalEntry` (`Genitives`, `Genders`, `PluralOnly`);
   the LSJ lookup and display are unchanged. An index built before format 11
   has no such data, so the card shows no line and no error, exactly as when
   the index is missing; the operator rebuilds the index to get the lines.
8. **Attribution.** A `grc` card with a forms line shows
   `dictionary.AttributionNotice` under Sources through the existing rule (a
   card showing a forms line credits Wiktionary); a `grc` card without one is
   unchanged.

## Coverage

Measured on the pinned raw Wiktextract dump, counting distinct ancient-greek/1
keys of `grc` noun entries that carry a `grc-noun` head template (8,879; triage's
figure of 8,819 lemma entries counted entries without that template filter
and a different key, so the two are not comparable):

| Outcome | Nouns | Share |
|---|---:|---:|
| Full line (genitive and gender) | 8,637 | 97.3% |
| Genitive only | 2 | 0.0% |
| Gender only | 179 | 2.0% |
| No line (neither stated) | 15 | 0.2% |
| No line (entries disagree) | 46 | 0.5% |

A full or genitive-only line covers 97.3%, above the 95% bar set in triage. The
development database holds no Ancient Greek Study words and no Greek corpus, so
its Greek Study share is not measurable there (0 of 0); the production share
follows the dump's.

## Consequences

- Wiktionary text reaches the learner for `grc` nouns, so the third-party
  register's Wiktionary row names it.
- Verb principal parts and adjective endings stay out of scope, as do
  shortened endings (`-ου`), article-first layouts and keeping length marks.
  Verb principal parts are taken up in
  [ADR 0170](0170-ancient-greek-verb-principal-parts.md) and adjectives in
  [ADR 0171](0171-ancient-greek-adjective-forms-line.md).

# ADR 0171: Ancient Greek adjective forms line from Kaikki

Status: **Accepted; implemented (#3482)** · Date: 2026-12-08 · Author: Justin + OpenCode

Extends [ADR 0168](0168-ancient-greek-noun-forms-line.md) (Ancient Greek noun
forms line) from nouns to adjectives. Tracked by
[#3482](https://github.com/justin-hayes/mouseion/issues/3482); verb principal
parts ([#3481](https://github.com/justin-hayes/mouseion/issues/3481)) are
separate. It adds an index table and a format version; it changes no Postgres
schema and needs no migration.

## Context

ADR 0168 settled that Kaikki (Wiktionary) is Ancient Greek's forms source and
LSJ stays its only meaning evidence. Study's forms line covered no adjective in
any language. LSJ carries the endings in `<itype>` in the preamble of about
half its entries, mixing nouns and adjectives, and ADR 0168 rejects shortened
endings because they hide accent and stem changes. The pinned Kaikki `grc`
dump carries the feminine and neuter of an adjective in the head template, for
example `ἀγᾰθός • (agăthós) m (feminine ἀγᾰθή, neuter ἀγᾰθόν); first/second
declension`, and `ἄδικος • (ádikos) m or f (neuter ἄδικον); second declension`
for a two-ending adjective.

## Decision

1. **Source.** Only the head template of a Kaikki `grc` entry with `pos` `adj`
   whose head template is `grc-adj-1&2`, `grc-adj-1&3`, `grc-adj-2nd` or
   `grc-adj-3rd`; the feminine and neuter are read from its expansion. Never the
   declension tables, LSJ (`<itype>` or prose), Corpus analysis or a guess.
   Entries with only a generic `head` template, `grc-adjective form` entries
   and form-of entries give no line. LSJ stays the only meaning evidence and
   Dictionary entry display for `grc`.
2. **Format.** Full forms, never shortened endings, after the part of speech,
   separated by ", ". A three-ending adjective (`grc-adj-1&2`, `grc-adj-1&3`)
   shows masculine, feminine, neuter: `Adjective · ἀγαθός, ἀγαθή, ἀγαθόν`. A
   two-ending adjective (`grc-adj-2nd`, `grc-adj-3rd`, whose template marks the
   headword `m or f`) shows masculine/feminine and neuter: `ἄδικος, ἄδικον`,
   `ἀληθής, ἀληθές`. No article and no gender note.
3. **Length marks.** The combining macron (U+0304) and breve (U+0306) are
   stripped from every form, as for nouns; accents, breathings and the iota
   subscript stay.
4. **Alternatives.** Alternatives inside one template slot all show, joined by
   ` / ` in the template's order (`ἁλία / ἁλίη`).
5. **Matching and homographs.** As for nouns: the card's canonical lemma matches
   the Kaikki `word` with length marks stripped through the ancient-greek/1
   key. When several templates match (separate entries, or one entry carrying
   both a two-ending and a three-ending template, such as θνητός), the line
   shows only if they all agree after stripping; agreeing templates collapse
   into one line (καλός, with κᾱλός and κᾰλός), and disagreeing ones show no
   line.
6. **No neuter, no line.** A template whose neuter (or, for three endings,
   feminine) is missing or not plain Greek (indeclinable `σῦφαρ`, `neuter —`)
   is stored with no forms, so it gives no line alone and, like a template that
   disagrees, no line for a lemma whose other templates are readable.
7. **Derivation and index.** The dictionary-index derivation gains a
   `greek_adjective_forms` table, one row per distinct `grc-adj-*` head template
   of an adjective entry (`headword`, `etymology_number`, `feminines_json`,
   `neuters_json`; a two-ending adjective stores no feminines), and index
   format 13 (LSJ and non-LSJ alike). The Go index loads it with the Greek
   entries and its `Lookup` for `grc` + `ADJ` returns the forms on
   `enrichment.LexicalEntry` (`Feminines`, `Neuters`). An index built before
   format 13 has no such data, so the card shows no line and no error; the
   operator rebuilds the index to get the lines.
8. **Attribution.** A `grc` card with an adjective forms line shows
   `dictionary.AttributionNotice` under Sources through the existing rule (a
   card showing a forms line credits Wiktionary); a card without one is
   unchanged.

## Coverage

Measured on the pinned raw Wiktextract dump with the final derivation, counting
distinct ancient-greek/1 keys of `grc` adjective entries that carry a
`grc-adj-*` or `grc-adj-indecl` head template, or a generic `head` template
and a sense that is not a form-of (entries with only a `grc-adjective form`
template are left out). Comparatives and superlatives that carry a `grc-adj-*`
template count and get a line, as the template gives their forms.

| Outcome | Adjectives | Share |
|---|---:|---:|
| Line | 3,828 | 90.6% |
| No line (entries disagree) | 62 | 1.5% |
| No line (generic `head` template only) | 303 | 7.2% |
| No line (`grc-adj-*` template without a readable form) | 32 | 0.8% |
| No line (indeclinable) | 1 | 0.0% |
| Total | 4,226 | |

Triage counted about 3,860 lines of about 4,060 keys; the lines agree and the
denominator here counts more generic-`head` entries, so the share is lower.

The development database holds no Ancient Greek Study words, so the Greek Study
share is not measurable there; the production share follows the dump's.

## Consequences

- More Wiktionary text reaches the learner for `grc`, already named by the
  third-party register's Wiktionary row.
- Verb principal parts, shortened endings, articles or gender labels on
  adjectives, comparative and superlative forms, determiners and pronominal
  adjectives Kaikki files elsewhere (πᾶς is `det`), participles, and any
  LSJ-derived forms stay out of scope.

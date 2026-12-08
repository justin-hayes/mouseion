# ADR 0170: Ancient Greek verb principal parts on the forms line, from Kaikki

Status: **Accepted; implemented (#3481)** · Date: 2026-12-08 · Author: Justin + OpenCode

Extends [ADR 0168](0168-ancient-greek-noun-forms-line.md) (the Ancient Greek
noun forms line) to verbs. Tracked by
[#3481](https://github.com/justin-hayes/mouseion/issues/3481); adjective endings
([#3482](https://github.com/justin-hayes/mouseion/issues/3482)) stay separate.
It adds an index table and a format version; it changes no Postgres schema and
needs no migration.

## Context

ADR 0110 lists principal parts among the dictionary evidence a classical reader
needs. ADR 0168 made Kaikki (Wiktionary) Ancient Greek's forms source, with LSJ
the only meaning evidence, and left verbs out. Kaikki `grc` verb head templates
carry no principal parts (`λῡ̆́ω • (lū̆́ō)`). The conjugation tables are in
`forms`: each starts with a row tagged `table-tags` whose `form` names the table
(`present`, `future`, `aorist`, `perfect`, `Epic aorist`, `contracted present`,
`Koine future`, …), and the rows after it, up to the next marker, are that
table's forms, tagged with person, number, mood and voice. Dialect tables are
mixed in alongside the plain ones. LSJ gives principal parts only inline in
prose, which is not a usable structured source.

## Decision

1. **Scope.** UPOS `VERB` of `grc`. The forms still come from Kaikki only; LSJ
   stays the only meaning evidence, and parts are never derived from Corpus
   analysis, LSJ prose or a guess.
2. **Parts and order.** The six conventional principal parts, each a
   first-person singular indicative, joined by ` · ` as German and Italian are:
   present, future active, aorist active, perfect active, perfect middle/passive
   and aorist passive: `Verb · λύω · λύσω · ἔλυσα · λέλυκα · λέλυμαι · ἐλύθην`.
   The present is the card's existing headword and is not read from the tables.
3. **Tables.** Only the plain `future`, `aorist` and `perfect` tables count.
   Dialect (`Epic …`), Koine, `Attic …`, `contracted …` and every other prefixed
   or differently named table (`present`, `imperfect`, `pluperfect`, `future
   perfect`) are ignored. Because the present is the headword, a contract verb
   needs no rule of its own. The aorist passive is the passive-only form in the
   `aorist` table, and the perfect middle/passive is a `middle`+`passive` form,
   or a passive-only form, in the `perfect` table.
4. **Middle fallback.** When the future or aorist has no active form, its slot
   takes the table's first middle form (`ἀκούσομαι`, `γενήσομαι`, `ἐγενόμην`).
   The perfect active never falls back: its middle form is already part 5.
5. **Missing part.** A part still missing shows as `—` in its slot, so every part
   keeps its position: `λύω · λύσω · ἔλυσα · — · — · ἐλύθην`. When parts 2–6 are
   all missing, the card shows no forms line, though the present is known.
6. **Several forms in one slot.** Only the first form in the table's order shows
   (`ἄγω`'s perfect active is `ἦχα`, not every form the table lists).
7. **Length marks.** The combining macron (U+0304) and breve (U+0306) are
   stripped, as ADR 0168 does for nouns; accents, breathings and the iota
   subscript stay. The derivation strips them, and the Go index strips again when
   loading, so a headword or part that still carries them matches and shows
   unmarked.
8. **Matching and homographs.** The card's canonical lemma matches the Kaikki
   `word` with length marks stripped, through the same ancient-greek/1 key as
   the Greek entries, using lemma verb entries only, those whose head template is
   `grc-verb`; form-of entries (`grc-verb form`) and participles are never used.
   When several entries match, they collapse into one line when their parts
   agree, and show none when they disagree. An entry without tables counts as
   disagreeing with one that has parts.
9. **Derivation and index.** The dictionary-index derivation gains a
   `greek_verb_forms` table, one row per `grc-verb` lemma entry (`headword`,
   `etymology_number`, and the five parts `future`, `aorist`, `perfect_active`,
   `perfect_middle_passive`, `aorist_passive`, each empty when missing, after
   fallback and first-form selection), and index format 12 (LSJ and non-LSJ
   alike). The Go index loads it with the Greek noun forms, and its `Lookup` for
   `grc` + `VERB` returns the five parts on `enrichment.LexicalEntry`
   (`GreekVerbParts`); German and Italian `PrincipalParts` are unchanged. The
   LSJ lookup and display are unchanged. An index built before format 12 has no
   such data, so the card shows no line and no error, exactly as when the index
   is missing; the operator rebuilds the index to get the lines.
10. **Attribution.** A `grc` card with a forms line shows
    `dictionary.AttributionNotice` under Sources through the existing rule.

## Coverage

Measured on the pinned raw Wiktextract dump with the final derivation, counting
distinct headwords (length marks stripped) of the 3,077 `grc-verb` lemma entries
(3,024 headwords; the Go index keys by ancient-greek/1, which can merge a few
more):

| Outcome | Verbs | Share |
|---|---:|---:|
| All six parts | 1,005 | 33.2% |
| Some parts, with `—` for the rest | 1,192 | 39.4% |
| No line (no part in any plain table) | 801 | 26.5% |
| No line (entries disagree) | 26 | 0.9% |

A full or partial line covers 72.7% of verbs, above the 65% bar set in triage;
33.2% have all six. Parts with a form, of verbs with an agreed record: future
1,942, aorist 2,030, perfect active 1,370, perfect middle/passive 1,414, aorist
passive 1,466. These figures count distinct headwords after the middle fallback and are not
comparable with triage's per-entry counts, which preceded the fallback. A
lemma entry with no table at all counts as disagreeing with a homograph that has
parts (decision 8). The development database holds no Ancient Greek Study words and no
Greek corpus, so the share of verbs in Greek Study is not measurable there (0 of
0); the production share follows the dump's.

## Consequences

- Wiktionary text reaches the learner for `grc` verbs as well as nouns, so the
  third-party register's Wiktionary row names it.
- Adjective endings stay out of scope, as do several attested forms per slot,
  dialect or Koine parts, a separate contracted present, LSJ's inline principal
  parts and keeping length marks.

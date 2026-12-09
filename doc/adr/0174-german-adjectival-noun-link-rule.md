# ADR 0174: The German Adjectival-noun link rule

Status: **Accepted; implemented by [#3572](https://github.com/justin-hayes/mouseion/issues/3572)** · Date: 2026-12-09 · Author: Justin + OpenCode

Amends decision 3 of
[ADR 0172](0172-german-adjectival-nouns.md) (German Adjectival nouns are their
own words), which assumed Kaikki marks the weak *-e* entry as a form-of
"female equivalent" of the masculine *-er* entry. Evidence:
[German adjectival-noun collisions](../evidence/german-adjectival-noun-collisions-2026-12-09.md).
It changes no Postgres schema and needs no migration.

## Context

Probing the pinned real Wiktextract dump showed that the weak-to-masculine link
is not always a `form_of` "female equivalent", and that some weak forms are
words of their own:

- *Adlige* has no `form_of` data. Its only structured link is
  `forms: [{"form": "Adliger", "tags": ["masculine"]}]`; its gloss still reads
  "noblewoman".
- *Beamte* is tagged `rare`; the link to *Beamter* is real, but the female
  equivalent does not count.
- *Rechter* lists *Rechte* as its feminine, so *Rechte* is an adjectival weak
  entry that does not link back and *Rechter* must not get a synthetic row
  under *rechte*.
- Independent nouns share weak forms: *Taube* ("dove"), *Weise* ("way") and
  *Dicke* ("thickness").

With this rule the derivation produces 403 rows, 293 with a female equivalent.

## Decision

1. **Link.** A German `NOUN` entry tagged `adjectival` whose lemma ends in *-e*
   is linked to a masculine adjectival *-er* entry when one of its adjectival
   senses' `form_of` names that entry, or its `forms` list it tagged
   `masculine`. Both are structured fields; gloss text is never read.
2. **Female equivalent.** The female equivalent counts only when the linking
   *-e* entry has a sense not tagged `rare`, so the rare feminine *Beamte*
   links without one. Entries that do not link never supply it.
3. **No link.** A *-e* entry that does not link is used as it is, as today.
4. **Synthetic row.** An *-er* entry with no linking *-e* entry gets a row
   under its lemma without the final *r*, unless that weak lemma has its own
   `adjectival` entry that does not link back (*Rechte*) or its own
   non-adjectival noun entry (*Weise* "way"); those lemmas are looked up as
   today.
5. **Linked row dropped.** A linked row is dropped when the weak lemma has its
   own non-adjectival noun entry (*Dicke* "thickness", *Taube* "dove"), so a
   linking *-e* entry next to an independent noun of the same weak lemma gives
   no row and is looked up as today.

## Consequences

- The dictionary index records the link from the structured `form_of` or
  masculine `forms` data, and records a female equivalent from the linking
  entry alone.
- A weak lemma that is also a noun of its own keeps its own meaning and shows
  today's lookup and forms line.
- Rebuilding the dictionary index is still the operator's step; an older index
  keeps today's behaviour.

## References

- [ADR 0172: German Adjectival nouns are their own words](0172-german-adjectival-nouns.md)
- [German adjectival-noun collisions, 2026-12-09](../evidence/german-adjectival-noun-collisions-2026-12-09.md)
- [#3572: German Adjectival-noun lookup and forms line](https://github.com/justin-hayes/mouseion/issues/3572)

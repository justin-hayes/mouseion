# ADR 0155: Reading spans all study languages

Status: **Accepted; partially implemented (spec #3245: the Current reading tiers ship on the per-language pages); §2 amended by ADR 0156** · Date: 2026-12-04 ·
Author: Justin + OpenCode

Amends [ADR 0131](0131-the-url-carries-the-study-language.md) for Reading only
and [ADR 0153](0153-book-reading-state-is-a-projection.md) §2 (Current
reading). The design proposal it settles is the
[Reading across all languages handoff](../design/reading-all-languages/README.md).

## Context

Reading is one page per study language at `/{language}/reading`, and its hero
is that language's Current reading (ADR 0131, ADR 0153). A learner who reads in
several languages sees only the Books of the language in the address: the
Italian Book read three minutes ago and the German Book read an hour ago are
never on one page, and switching the study language is the only way to find
what they were reading.

The Current reading also needs a qualifying Reading day of 5 minutes or more,
so that a brief look into another Book does not take the hero. Without such a
day there is no hero at all, even when a Book has been Started and read on a
Device.

## Decision

1. **Reading is one page for all study languages, at `/reading`.** Its address
   carries no study language; ADR 0131 keeps applying to Study, Corpus and
   Catalog. `?language=` on Reading filters the "Your books" sections and
   combines with the existing filter, search and sort; it is not a study
   language. `/{language}/reading` and `/{language}/library` redirect
   permanently to `/reading?language={language}` with the rest of their query.
   `/` leads to Reading. Reading neither sets nor follows the Last study
   language, has no study-language picker, and Book details and Boost do not
   change any page's language.
2. **The Current reading is one across all study languages.** It is chosen in
   tiers, the first tier that yields a Book winning:
   1. the Started Book with the latest qualifying Reading day in its current
      run, ranked as in ADR 0153 §2 but without partitioning by language;
   2. while no Started Book has a qualifying day, the Started Book with the
      latest Last read; "Reading since" is its first Reading day;
   3. while no Started Book has been read on a Device, the Started Book with the
      latest Reading status report; "Reading since" is that report.

   A Book from a lower tier never displaces one from a higher tier, so a brief
   look still never moves an established Current reading, and Reading has a
   Current reading whenever a Book is Started. It remains a projection of the
   same facts and never affects Study (ADR 0141).
3. **Last read is derived, not stored.** A Book's Last read is the end of its
   latest Page visit; a Book without Page visits has none. No timestamp of
   device synchronisation is recorded for it, and no migration is needed.
4. **Also reading and Not read recently.** Below the hero, Reading shows up to
   three other Started Books whose Last read lies within the last 14 days, most
   recent first, then a summary of every other Started Book. A Started Book
   with no Last read in the last 14 days is Not read recently and is listed
   apart within Started. The 14 days are one named constant, not configuration.
5. **The rest of Reading becomes cross-language unchanged.** Needs your
   attention, the Updates notice and the sections Preparing, Started, On hold,
   To Read and Read keep their rules and cover every study language; rows show
   the Book's language whenever the Started Books span two or more languages.

## Considered options

- **Keep `/{language}/reading` and add other languages' Books to it.** Rejected:
  the page would still belong to one language, with a picker that no longer
  decides what it shows.
- **Rank the hero by the latest Device synchronisation, as the handoff
  proposed.** Rejected: a two-minute look into another Book would take the
  hero, the problem the qualifying day was introduced to prevent (ADR 0153), and
  it would need a new stored timestamp that Page visits already provide.
- **One Current reading per language, the hero the most recent of them.**
  Rejected: the other languages' Current readings would be shown nowhere,
  leaving a term without a use.
- **No hero without a qualifying day.** Rejected: a learner who has Started a
  Book and read it briefly would see an empty top of Reading.
- **Pinning a Book to the hero or a card.** Deferred: it would be a new learner
  assertion, while ADR 0153 retired the manual reading actions in favour of
  Device signals.

## Consequences

- The Last study language is set only by Study, Corpus and Catalog pages, and
  `/` no longer depends on it.
- Links that build `/{language}/reading`, the fixture server and the browser
  smoke tests move to `/reading`; the redirects keep old bookmarks working.
- Coverage on Reading is computed for Books of every language in one request.
- Delivery is split: a Current reading with stand-ins, Last read and Not read
  recently can ship on the per-language pages first; the move to `/reading`
  follows as one cutover. The information architecture, screen inventory,
  terminology, components and Reading workflow documents change with the code.

## Related

- [ADR 0131: The URL carries the study language](0131-the-url-carries-the-study-language.md)
- [ADR 0141: Boosts order new words; the Current reading is a focus](0141-boosts-order-new-words-the-current-reading-is-a-focus.md)
- [ADR 0151: A Reading position comes only from Devices](0151-a-reading-position-comes-only-from-devices.md)
- [ADR 0153: Book reading state is a projection of learner assertions and Device signals](0153-book-reading-state-is-a-projection.md)

## Amendment (2026-12-04)

[ADR 0156](0156-reading-driven-new-words.md) narrows §2's "never affects Study":
the Current reading orders new words in its own study language, and a Started
Book contributes its Upcoming text to the order. It is still a projection of the
same facts, and it never changes Study progress, scheduling or grading.

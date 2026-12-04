# Reading across all languages — design handoff

The dated design handoff (December 4, 2026) for one Reading page that shows
the learner's Books in every study language. Start with
[`HANDOFF.md`](HANDOFF.md); the mockups are in [`mockups/`](mockups/).

This folder is kept as it was handed over and is not updated. The decision it
led to is [ADR 0155](../../adr/0155-reading-spans-all-study-languages.md), with
the terms in [`CONTEXT.md`](../../../CONTEXT.md). Where the handoff disagrees
with them or with the notes below, they win.

## Repository notes

The handoff was written from the screens, not from the domain model. These
points of it were settled differently:

- **Hero.** The hero is the Current reading, one across all languages and chosen
  in tiers: the latest qualifying Reading day first, so a brief look never takes
  the hero; a Started Book stands in only while none qualifies (ADR 0155 §2).
  It is not ranked by the latest Palma synchronisation.
- **`last_read_at`.** It is **Last read**, the end of a Book's latest Page visit,
  derived from Device reading statistics and not stored. No migration is needed
  (ADR 0155 §3).
- **Wording.** "in progress" is an avoided term for Started, and the domain
  has no "opening": the meta line and summary row drop "in progress", "opened …
  ago" becomes "read … ago", and "Not opened recently" is **Not read
  recently**.
- **Language filter.** The parameter is `?language=`, not `?lang=`. It filters
  only the "Your books" sections, and its counts count every Book of the
  language on Reading.
- **Your books.** Needs your attention, the Updates notice and the sections
  Preparing, Started, On hold, To Read and Read all stay, across every
  language; Not read recently is a group within Started.
- **Language names.** Languages are named in English everywhere in the app
  (German, Italian, French, Greek, Latin, Ancient Greek), not by endonym; this
  replaces the endonym rule in `components.md` and ships on its own. The pill
  therefore carries no `lang`; titles and authors keep theirs.
- **Open questions of the handoff.** The header has no empty slot: Reading has
  no picker, like Devices and Activity. Book details and Boost do not change the
  study language. 14 days is one named constant. Pinning is deferred.
- **Mobile navigation.** The phone mockups keep the destinations in the header;
  below 768px the shipped bottom tab bar stays. The phone mockups apply to the
  page content only.

## About the mockups

- The PNGs are losslessly recompressed from the handoff; their content is
  unchanged.
- The HTML files are static reference pages with inline styles and literal hex
  values; map them to the tokens in
  `internal/webapp/styles/tokens.css`. They load Commissioner and Literata from
  Google Fonts, whereas the app self-hosts both.
- Only "Nel mare ci sono i coccodrilli" and "Der ferne Spiegel" carry real
  figures. Values in square brackets are placeholders; never ship sample data.

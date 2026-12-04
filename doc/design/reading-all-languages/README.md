# Reading across all languages — design handoff

The dated design handoff (December 4, 2026) for one Reading page that shows
the learner's Books in every study language. Start with
[`HANDOFF.md`](HANDOFF.md); the mockups are in [`mockups/`](mockups/).

This folder is kept as it was handed over and is not updated. It is a proposal,
not a decision: it does not change the documents in `doc/design/`, the ADRs or
`CONTEXT.md` until a decision is recorded there. Where it disagrees with them,
the repository documents win.

## Repository notes

The handoff was written from the screens, not from the domain model. Before it
can be implemented, these conflicts with recorded decisions need to be settled:

- **Current reading is per study language.** `CONTEXT.md` and
  [ADR 0153](../../adr/0153-book-reading-state-is-a-projection.md) define at
  most one Current reading per study language, chosen by the latest qualifying
  Reading day (5 minutes or more of Reading time). A Started Book with no
  qualifying day is never current. The handoff's hero is one Book across all
  languages, shown whenever any Book is Started.
- **`last_read_at` is not a Palma sync timestamp.** Palma is a Device. A
  Reading position comes only from Devices
  ([ADR 0151](../../adr/0151-a-reading-position-comes-only-from-devices.md)),
  and Reading time and Reading days already derive from Device page visits.
  The ranking should be expressed in those terms, which may answer the
  handoff's first open question without a migration.
- **The URL carries the study language.**
  [ADR 0131](../../adr/0131-the-url-carries-the-study-language.md) and
  [`information-architecture.md`](../information-architecture.md) place Reading
  at `/{language}/reading`, with the study-language picker on per-language
  pages. The **Last study language** is remembered from the per-language page
  most recently viewed and decides where `/` leads; a page without a language
  changes how it is set.
- **New terms.** "Also reading", "Not opened recently" and the 14-day window
  are not in `CONTEXT.md`; "in progress" is listed there as a term to avoid
  for Started.
- **Mobile navigation.** The phone mockups keep the destinations in the header;
  below 768px the shipped design moves them into a bottom tab bar
  ([`information-architecture.md`](../information-architecture.md)).

## About the mockups

- The PNGs are losslessly recompressed from the handoff; their content is
  unchanged.
- The HTML files are static reference pages with inline styles and literal hex
  values; map them to the tokens in
  `internal/webapp/styles/tokens.css`. They load Commissioner and Literata from
  Google Fonts, whereas the app self-hosts both.
- Only "Nel mare ci sono i coccodrilli" and "Der ferne Spiegel" carry real
  figures. Values in square brackets are placeholders; never ship sample data.

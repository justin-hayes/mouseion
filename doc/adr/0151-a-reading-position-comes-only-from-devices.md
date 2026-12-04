# ADR 0151: A Reading position comes only from Devices

Status: **Accepted; implemented (#3100); amended by ADR 0153 (decision 4: Mark reading finished and Read again retired)** · Date: 2026-12-01 ·
Author: Justin + OpenCode

Tracked by [#3090](https://github.com/justin-hayes/mouseion/issues/3090)
(child of [#3085](https://github.com/justin-hayes/mouseion/issues/3085)).
Reverses the manual entry introduced with Position reports
([#2860](https://github.com/justin-hayes/mouseion/issues/2860)) under spec
[#2859](https://github.com/justin-hayes/mouseion/issues/2859). Leaves
[ADR 0143](0143-device-credentials-and-the-koreader-integration.md) decision 9
unchanged.

## Context

[#2860](https://github.com/justin-hayes/mouseion/issues/2860) introduced
Position reports with manual entry: the learner typed a Page, Page count or
Percentage on Book detail, which recorded a manual report. The KOReader
integration later added the Device sources. A Device reports a position
through KOReader's progress sync, and KOReader's reading statistics report one
for each Reading day.

A manual report competes with the Device under "the latest report wins". A
position typed after a KOReader push replaces it, and the next push replaces
the typed one in turn. The typed position carries no chapter and no anchored
sentence, so while it is latest it hides the richer position the Device gave.
Every reader of Position reports has to handle a third source.

KOReader is the premier way to read in Mouseion: Books arrive for it, it is
served the Reading feed and it reports progress. A position belongs to that
reading, in the place the learner actually reads. Mouseion does not model
reading a paper copy, and a typed-in position is the only place it suggested
otherwise.

## Decision

1. **A Book's Reading position comes only from its Devices.** KOReader's
   progress sync and its reading statistics are the only sources of a Position
   report, and Mouseion models no reading of a paper copy.
2. **This reverses the manual entry introduced with Position reports (#2860).**
   The learner can no longer type in a Page, Page count or Percentage, and no
   manual source remains.
3. **KOReader is the premier way to read.** A typed-in position has no chapter
   and no anchored sentence, so it hides the richer Device position under "the
   latest report wins". Fewer sources are simpler: every reader of Position
   reports handles only progress sync and statistics.
4. **Previously read, Mark reading finished and Read again stay.** "I've read
   this" and "Mark as previously read" record what the learner read and
   when, not where they are in a Book, and so do **Mark reading finished**
   and **Read again**. They are reading history, not position. (Calibre's
   "Send as read" was listed here until ADR 0144's amendment of 2026-12-02
   removed it.)
5. **ADR 0143 decision 9 stands.** What a Device reports is still a signal
   only: a Position report never changes the Book, its Study material or its
   reading history by itself.

## Alternatives considered

- **Keep manual entry for paper books.** Rejected: KOReader is the premier way
  to read, Mouseion does not model a paper copy, and the typed position hides
  the chapter and sentence the Device gives.
- **Keep a manual report as a fallback when no Device has reported.** Rejected:
  it keeps the third source and presents a bare number as a Reading position,
  claiming more than the learner gave.
- **Turn manual reports into Device reports.** Rejected: they are not Device
  data, and they have no Device, Document digest or anchor to attribute.

## Consequences

- The manual source and the page place leave the domain, the database refuses
  a manual Position report, and the stored manual reports are deleted. These
  are #3086–#3089.
- A Book whose latest report was manual falls back to its latest remaining
  Device report, or shows **No position yet**. Anchors belong only to progress
  sync reports, so no anchor is affected.
- Recovering a deleted manual report is only a database backup
  ([ADR 0038](0038-schema-change-governance.md)); nothing else restores it.
- Deleting a manual report changes no disposition, Current reading or reading
  history, as a Reading position never did.

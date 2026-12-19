# Excluding undeclared front matter from Main text

When an EPUB declares no `bodymatter` landmark, Mouseion treats its whole
snapshot as Main text. Mouseion does not try to find and drop leading front
matter (a title page, copyright notice, ISBN, or map credit) that the EPUB
doesn't declare. Such units stay in Study material and in the "What you've
read" share.

## Why this is out of scope

ADR 0066 lets main-text selection drop only what the EPUB declares: "never
infer from titles, text, length, or density." It already considered and
rejected the alternatives:

- **A heuristic for unlabelled front matter.** For example, "a leading unit
  with no heading, shorter than a threshold, before the first headed unit."
  This infers from length and structure. It is the kind of signal the retired
  classifier used (ADR 0039), which was retired because its false positives
  dropped real chapters. A wrongly dropped chapter is a correctness bug, while
  a few hundred extra code points of front matter cost almost nothing.
- **Declared front-matter labels without a `bodymatter` boundary.** ADR 0066
  defers EPUB 2 `guide` support and per-unit ancillary exclusion, and notes
  that front matter is usually unlabelled. Supporting them wouldn't help the
  books that raised this request anyway. Calibre conversions often declare only
  a `cover` guide reference and an NCX that points at the cover, so nothing
  marks the title and copyright unit.
- **Excluding front matter from the reading share only.** This still needs a
  way to tell front matter apart, so it has the same inference problem. It
  would also make "What you've read" disagree with the Main text that Study
  uses.

Accepting the unit as Main text costs little:

- **Reading share.** Front matter blocks 100% only when the learner's Read span
  over it is refused as too coarse. The fix for a title page that begins and
  ends on images is to place spans whose start or end lands on an element with
  no text (#3840), not to drop the unit.
- **Study.** The sentence-quality gate (`internal/sentencequality`) rejects
  sentences with incomplete boundaries, fragments, lists, and English "all
  rights reserved" lines, so most copyright and ISBN lines never become Study
  material. A complete prose sentence in front matter, such as a note that
  names were changed, can still pass. Rejecting more localized rights notices
  belongs in that gate, which judges sentences by their text, not in main-text
  selection.

Reconsidering this means amending ADR 0066.

## Convention-declared Ancillary text is a separate route

ADR 0203 accepts a different route: when a Book matches a recognised producer
Markup convention (ADR 0200), the units that convention declares Ancillary
text, by the classes its markup uses, are removed from Main text. That is a
declaration, not inference, and it applies only to Books whose whole markup
matches the convention's fingerprint. Undeclared front matter in Books that
match no producer convention stays out of scope, as above.

## Prior requests

- #3843: "Front matter counts as Main text when an EPUB declares no landmarks"

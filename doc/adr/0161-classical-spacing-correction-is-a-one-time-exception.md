# ADR 0161: The classical text spacing correction is a one-time exception

Status: **Accepted; implementation follows #3398–#3401** · Date: 2026-12-06 · Author: Justin + OpenCode

Amends [ADR 0122](0122-ancient-greek-native-agdt-syntax.md) decision 5 for
exactly one interpretation version per language. The decision is specified in
[#3393](https://github.com/justin-hayes/mouseion/issues/3393).

## Context

Mouseion rebuilds a classical Reading unit's text from the pinned OGA and OLA
sources. Nothing pinned records the original spacing, so the rebuilt text joins
every printed token with one space and drops it only before a few punctuation
marks. The result has visible defects: Latin enclitics stand apart from their
host (`minime que`), brackets and quotations are spaced on both sides
(`[ Eorum`, `( ... )`), Greek crasis is split (`τ ἆλλα`), and 25 Greek elisions
are split from their apostrophe (`ἀλλ ’`).

[ADR 0122](0122-ancient-greek-native-agdt-syntax.md) decision 5 made the
rebuilt text an invariant: a new interpretation version must not change
`reconstruct` or the sentence-inclusion rules, so every printed token keeps its
source span. [ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md)'s
carry-over depends on that. Correcting the spacing necessarily changes the
rebuilt text, so it cannot ship under the invariant unchanged.

The exception is acceptable now because no learner data is anchored to
classical offsets yet: no classical Book has been prepared by a learner, and no
device anchors exist. The learner-facing data that does anchor classical text —
Highlights, Lookups and Reading positions — re-resolves by text.

## Decision

**One recorded, versioned exception, then the invariant stands again.**

1. **The exception is versioned and one-time.** The corrected spacing ships
   under the new interpretation versions `oga-agdt-syntax/3` (Greek) and
   `ola-agdt-syntax/3` (Latin). Those two versions may change the rebuilt text.
   Every later interpretation version is again bound by ADR 0122 decision 5:
   it must not change `reconstruct`, the sentence-inclusion rules, or any
   printed token's ordinals, offsets, surface or lemma.
2. **Only spaces change.** Token count, ordinals, surfaces, lemmas, morphology,
   syntax, citations and sentence boundaries are unchanged. Ellipsis tokens are
   still dropped, and each token's span still covers exactly its own surface.
3. **The spacing rules, in full.** The rule lives where the text is rebuilt,
   not in a renderer, and both dialects read it from the same place:
   - **Both dialects:** no space after `(`, `[`, `‘` or `“`; no space before
     `)`, `]`, `’` or `”`. The spaces outside the pair are kept.
   - **Latin enclitics:** matching is case-sensitive on the exact surfaces,
     and the previous token must end in a letter, so punctuation never hosts a
     join. `que`, `ve` and `ue` join the previous token; `ne` joins only after
     `an` or `num`; `cum` joins only when it is the preposition (native part of
     speech `r`, relation `AuxP`), not the conjunction, and only after `me`,
     `te`, `se`, `nobis` or `vobis`. Everything else stays spaced, because a
     missed join reads acceptably while a wrong join corrupts the text.
   - **Latin straight quotes:** for each of `'` and `"` separately, the
     occurrences across the whole Reading unit are counted; with an even count
     the odd-numbered occurrences open and the even-numbered ones close, and
     with an odd count that character keeps the previous spacing throughout.
   - **Greek crasis and elision:** a token whose surface is exactly a single `τ`
     or `κ` joins the following token. The coronis is not restored, because the
     source lost it. A standalone `’` closes up against the previous token,
     which also fixes the 25 split elisions.
   - **Out of scope:** spaced em dashes, `†` cruxes, stray `>`-prefixed Greek
     tokens and Latin abbreviation splits such as `Ti. itum`.
4. **Revisions and baselines move once.** Every live Definition takes a
   revision bump with the new version, the committed manifest is regenerated
   from the pinned files, and the A2 span baseline and pinned-span digests are
   recaptured deliberately under the new versions. Later interpretation changes
   are held to the unchanged-text invariant again.

## Consequences

- A classical Book prepared before the correction is offered the usual
  Analysis update and gets a new content revision: the corrected text is
  different bytes, and unchanged bytes would reuse the revision. Under
  [ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md)
  and [ADR 0127](0127-decision-carry-over-requires-the-same-extracted-unit-snapshot.md)
  the update matches decisions only when the replaced and new runs share a
  content revision and snapshot, so the new revision blocks carry-over before
  any offsets are compared. No Lemma correction or Occurrence exclusion is
  carried over. Study material locators stop resolving. This one-time loss is
  accepted because no classical Book has been prepared.
- Highlights, Lookups and Reading positions re-resolve by text against the new
  revision.
- The Openings derived from the reconstruction change wherever they contain one
  of the marks, and the catalog shows the corrected text.
- The span baseline records the new text once; every interpretation version
  after these two must again leave every printed ordinal, offset, surface and
  lemma exactly as it was.

**What would reopen this:** anchoring learner data to classical offsets, or a
second spacing correction. Neither is permitted by this ADR; the invariant is
restored for every version after `/3`.

## Related

- [ADR 0122](0122-ancient-greek-native-agdt-syntax.md): decision 5, the
  unchanged-text invariant this amends once.
- [ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md):
  the carry-over rule this exception leaves nothing for.
- [ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md) and
  [ADR 0116](0116-classical-catalog.md): the Analysis update this rides on.

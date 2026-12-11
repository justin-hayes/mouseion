# ADR 0182: A German particle before its verb across a conjunction is not reattached

Status: **Accepted; implemented (#3709)** · Date: 2026-12-11 · Author: Justin + OpenCode

Amends [ADR 0061](0061-german-separable-verb-lemmatization.md); follows the
analysis identity of [ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md).

## Context

ADR 0061 reattaches a particle to its verb when Stanza labels it `compound:prt`
with the verb as head. In *… König durch und rief* Stanza heads *durch* on
*rief*, although *durch* completes an earlier verb. The producer then invents
*durchrufen*, which becomes a vocabulary identity in Study, coverage and
Screening.

## Decision

- A `compound:prt` particle that **precedes** its head verb with a coordinating
  conjunction, subordinator or punctuation token between them is not reattached;
  the verb keeps its base lemma. A particle that follows its verb, or directly
  precedes it, is unchanged.
- The German normalization version moves from 14 to 15, so analysed Books are
  offered an Analysis update (ADR 0107).

## Consequences

- *durch und rief* yields *rufen*. Correct recoveries (*stand … auf*) are
  unaffected.
- A rare true particle separated from its verb by a conjunction is no longer
  joined; the base lemma is the safe fallback.

## Related

- [ADR 0061](0061-german-separable-verb-lemmatization.md)
- [ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md)
- [ADR 0113](0113-german-advmod-separable-verb-recovery.md)

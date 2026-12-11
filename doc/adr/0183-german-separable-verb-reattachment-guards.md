# ADR 0183: Guard German separable-verb reattachment against circumpositions and predicative adjectives

Status: **Accepted; implemented (#3707)** · Date: 2026-12-11 · Author: Justin + OpenCode

Amends [ADR 0061](0061-german-separable-verb-lemmatization.md); the analysis
identity follows [ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md).

## Context

ADR 0061 joins a `compound:prt` particle in the curated prefix set to its verb.
Stanza also labels the closing half of a circumposition (*von … her*,
*aus … heraus*, *über … hinweg*) and a predicative adjective (*die Hände frei*)
`compound:prt`, so the producer invented *hertreffen*, *herauswissen*,
*hinwegverbinden* and *freihaben*.

## Decision

- **Circumpositions.** A particle is not reattached when an `ADP` earlier in
  the same clause (no punctuation between) forms a reviewed circumposition pair
  with it: *von/her*, *aus/heraus*, *über/hinweg*, *in/hinein*, *um/herum*. Pairs
  whose opener also governs genuine separable verbs (*auf die Gefahr hinweisen*,
  *an dem Haus vorbeigehen*) stay out of the table. Verbs such as *auf sie einsprechen* are unaffected.
- **Predicative adjectives.** A particle Stanza tags `ADJ` whose verb is
  *haben*, *sein*, *werden* or *bleiben* is not reattached.
- **Not addressed.** Particles that belong to an earlier verb are handled by [ADR 0182](0182-german-particle-before-its-verb-across-a-conjunction-is-not-reattached.md).
- The rule is shared by the lemma producer and the precision measurement.
- The German normalization version moves from 15 to 16, so analyzed Books are
  updated through the normal analysis update (ADR 0107).

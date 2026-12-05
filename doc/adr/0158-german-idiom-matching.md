# ADR 0158: German Idiom matching

Status: **Proposed** · Date: 2026-12-05 · Author: Justin + OpenCode

Accepted by merging this ADR's pull request. Decided in a grilling session on
enabling Idioms for German.

It amends:

- [ADR 0114](0114-idiom-cards-from-dictionary-evidence.md): matching rules and
  dictionary idiom entries become language-scoped;
- [ADR 0115](0115-idiom-review-gate-tolerates-near-misses.md): the frozen case
  set gains German cases;
- [ADR 0137](0137-idioms-are-study-items.md) §7: it settles the German matching
  that rollout waits for.

## Context

ADR 0137 keeps German Idioms off "until German matching handles reordered
verb-second clauses and passes its review". The matcher (`idiom-matcher/2`)
requires a headword's words in headword order with at most two tokens between
them. German dictionary headwords put the verb last (*den Löffel abgeben*), so a
main clause (*Er gab den Löffel ab*) never matches. The analysis already gives a
separable verb its whole lemma (*gab … ab* is *abgeben*), so lemma matching is
not the problem; word order is.

A probe over *Der ferne Spiegel* (13,298 sentences, 790 German verb entries)
found 68 verb Idioms with the current matcher. Dependency-anchored matching
found 39 more, among them *Feuer fangen*, *aus den Fugen geraten*, *zu Kopf
steigen*, *auf der Hand liegen* and *einen Besuch abstatten*.

The same probe showed the opposite failure. Entries made only of function words
matched everywhere and would lead German's new-word order, which ranks by
unconfirmed candidate counts: *der und der* (773 candidates), *zu haben* (123),
*an sein* (97), *sein wie* (67). Placeholders such as *jemanden* are matched as
literal words, so entries carrying them almost never match, and they count
toward the four-word limit, so *jemanden auf den Arm nehmen* is not even indexed.

## Decision

### 1. Matching rules are language-scoped

German gets its own matching rules under a new matcher version. Italian keeps
`idiom-matcher/2` and the entries its review of record ran against. A matcher
change rebuilds every language's Idiom candidate counts once, which is accepted
rather than versioning counts per language. Greek and French may adopt the
German rules later, each through its own review.

### 2. German verb Idioms are anchored on the verb's dependents

For a German headword whose last word is its verb, the verb matches a verb or
auxiliary token by lemma, in any position. Every other word must match a
distinct token whose chain of heads reaches that verb within 3 steps without
passing through another verb, in any order. Another verb in between marks
another clause. German non-verb headwords (*vor allem*, *auf der Stelle*) keep
ordered matching with the gap bound.

### 3. Idiom placeholders are never matched

German *jemanden*, *jemandem*, *jemand*, *jemandes*, *etwas*, *sich*, *einen*
and *einem* in a headword are Idiom placeholders (see `CONTEXT.md`). The
sentence may fill them with any word or leave them out. They do not count toward
the 2-4 word limit when the index is built, and Study's candidate-sentence lookup
does not require them. An entry needs at least one content word besides its
verb, so *zu etwas kommen* is not an Idiom.

### 4. Function-word entries are excluded, with a reviewed denylist

When the index is built, a German entry made only of function words
(determiners, pronouns, prepositions, conjunctions, particles, and *sein*,
*haben*, *werden*) is dropped. A reviewed denylist removes what the rule leaves,
such as *ich bin Jude*, *just for fun* and demonyms like *Bad Kissingerin*. The
reviewed idiom list, which until now only adds entries, gains this denylist.
Both apply to German only; Italian keeps its reviewed entries.

### 5. The German review adds German cases

The case set becomes `idiom-review-v4`: every `idiom-review-v3` case unchanged,
plus German cases for a verb-second positive (*Er gab den Löffel ab.*), a
separable verb with a reordered object (*Er stattete ihr einen Besuch ab.*), a
filled placeholder (*Sie fiel ihm in den Rücken.*), a cross-clause negative that
must not become a candidate, and a literal-use control (*Er hielt den Mund des
Kindes zu.* against *den Mund halten*). Italian's run of record stands. The ADR
0115 gate is unchanged, and the German sample is 30 confirmed Idioms from one
Book's Idiom candidates.

## Considered options

- **Any order within a token window.** Rejected: a window joins words from
  different clauses, which the dependency chain keeps apart.
- **One dependency matcher for every language.** Rejected for now: it would
  change Italian's candidates and void its passed review.
- **Placeholders as literal words.** Rejected: such entries almost never match,
  and five-word headwords are never indexed.
- **Let the provider reject function-word entries.** Rejected: ranking uses
  unconfirmed counts, so the noise would lead the new-word order before any
  provider call.

## Consequences

- Every Book's Idiom candidate counts rebuild once when the new matcher version
  ships.
- German Idioms stay off until a German `idiom-review-v4` report passes and a
  German idiom-card provider assessment is recorded.
- The idiom review command, removed with the Prepared deck in #2803, must
  return, sampling from a Book's Idiom candidates.

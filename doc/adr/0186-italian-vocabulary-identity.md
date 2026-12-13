# ADR 0186: Italian vocabulary identity

Status: **Accepted** · Date: 2026-12-13 · Author: Justin + OpenCode

Decided in [spec #3873](https://github.com/justin-hayes/mouseion/issues/3873)
and recorded in [issue #3889](https://github.com/justin-hayes/mouseion/issues/3889).
Every later ticket in that spec cites one of this ADR's §1–§8 and is blocked by
it.

Amends [ADR 0102](0102-french-language-support.md)'s vocabulary-identity
section: French's base-lemma grouping is the compositional case of §1, with no
change to French behaviour. Builds on [ADR 0061](0061-german-separable-verb-lemmatization.md),
[ADR 0067](0067-recognition-card-morphology-presentation.md),
[ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md),
[ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md),
[ADR 0137](0137-idioms-are-study-items.md),
[ADR 0154](0154-study-material-follows-its-occurrence-across-analysis-updates.md),
[ADR 0160](0160-study-frequency-floor.md) and
[ADR 0173](0173-modern-language-glosses-receive-dictionary-senses.md).

## Context

German learners study a separable verb as its Full lemma (*aufstehen*), not as
the analyzer's base (`stehen`). Italian has no equivalent. The analyzer follows
the Universal Dependencies lemma policy, so a verb whose meaning lives in its
fixed clitics collapses onto its base verb: *ce l'ho fatta* ("I managed")
counts as *fare* ("do"), *se la prende* ("takes offence") as *prendere*
("take"), *ci vogliono due ore* ("it takes two hours") as *volere* ("want").
Inherently pronominal verbs lose their *-si* (*pentirsi* becomes *pentire*, not
a standard word), accent misspellings split one word into two identities, and
apostrophe apocopes keep a truncated lemma.

French settled the same question the other way ([ADR 0102](0102-french-language-support.md)):
*s'en aller* is studied as *aller*. Italian cannot copy German or French without
a rule, so this ADR sets one rule for both Romance languages and decides the
Italian cases the following tickets implement.

## Decision

### 1. Opaque vs compositional

A pronominal or mediopassive verb whose meaning cannot be composed from the base
verb and its clitics or voice, and which the dictionary lists under its own
headword, is reached through that headword. A compositional one keeps the base
verb. Mediopassive covers Greek *-ομαι* verbs such as *βρίσκομαι* "be located"
beside *βρίσκω* "find"; a separate decision applies this rule to Greek.

The mechanism follows the headword's shape:

- A **single-word headword** (Italian *farcela*, *pentirsi*) becomes a **Full
  lemma**, the token's vocabulary identity. Full lemmas are decided per headword
  by a **closed list**, never at run time.
- A **multiword headword** (French *s'en prendre à*, *s'en sortir*) is reached as
  an **Idiom** under [ADR 0137](0137-idioms-are-study-items.md). The token keeps
  its base-verb identity, and no Analysis update is needed. Idioms come from the
  Dictionary index.
- A pronominal meaning the dictionary lists **only as a sense under the base
  verb** (French *s'apercevoir* under *apercevoir*) stays on the base verb.

French's base-lemma grouping is this compositional case, so §1 changes nothing
for French. The French probe ([#3898](https://github.com/justin-hayes/mouseion/issues/3898),
[#3899](https://github.com/justin-hayes/mouseion/issues/3899)) found French
opaque pronominals are either multiword headwords or senses under the base verb,
never single-word headwords, so French's grouping is exactly this case.

### 2. Italian procomplementari

The closed list is *farcela*, *prendersela*, *cavarsela*, *avercela*,
*sentirsela*, *metterci*, *volerci*, *entrarci* and *starci*. Each carries a
clitic signature: the clitic **surfaces**, their dependency relations to the
verb (`expl`, `obj`, `iobj`), and attached or separate placement. Detection
reads clitic surfaces and dependents, never clitic lemmas, so the *l'*/*l’*
lemma flip (*lo* vs *il*) cannot change the result.

| Full lemma | Base verb | Signature |
|---|---|---|
| *farcela* | *fare* | `ce`/`c'` `expl` + `la`/`l'` `obj` |
| *prendersela* | *prendere* | reflexive clitic `me`/`te`/`se`/`ce`/`ve` `expl` + `la`/`l'` `obj` |
| *cavarsela* | *cavare* | reflexive clitic `expl` + `la`/`l'` `obj` |
| *sentirsela* | *sentire* | reflexive clitic `expl` + `la`/`l'` `obj`, with no bare infinitival `xcomp`/`ccomp` complement |
| *avercela* | *avere* | `ce`/`c'` `iobj` or `expl` + `la`/`l'` `obj`, with a `con`-marked `obl` complement |
| *metterci* | *mettere* | `ci` `expl` plus an infinitival `xcomp`/`ccomp` introduced by *a* |
| *volerci* | *volere* | `ci` `expl`, with no infinitival `xcomp` complement; a first- or second-person verb or auxiliary keeps *volere* |
| *entrarci* | *entrare* | `ci` `expl`, with no `obl`/`nmod` complement other than a `con`-marked one |
| *starci* | *stare* | `ci` `expl`, and the clitic is the verb's only complement |

A proclitic (separate: *ce l'ho fatta*) and an enclitic written on the verb
(*farcela*, *prendertela*, which the analyzer records as a Multiword token with
the clitics split out) are the same signature. The producer recovers the Full
lemma only on a full signature match: the raw lemma is preserved and the
canonical lemma becomes the Full lemma. The clitic tokens of a recovered
expression are excluded from selection, as German separable particles are.

**Ambiguity keeps the base verb.** False negatives are preferred to false
positives:

- *ci* + *mettere* with a direct object and no *a*-infinitive (*ci metti il
  sale*) keeps *mettere*.
- *la* + *prendere* with no reflexive clitic (*la prende*) keeps *prendere*.
- *sentire* + *la* with a bare infinitival complement (*me la sentivo rombare*)
  keeps *sentire*; *sentirsela* takes no complement (*Me la sento*) or a
  *di*-marked one (*non me la sento di uscire*).
- locative *ci* + *volere* with an infinitival complement (*ci voglio andare*)
  keeps *volere*.
- a first- or second-person *ci* + *volere* (*ci volevamo bene*) keeps
  *volere*; the idiom is the impersonal third person (*ci vuole*, *ci
  vogliono*, *ci è voluto*).
- *ci* + *entrare* with a locative, temporal or other non-*con* `obl`/`nmod`
  complement (*quando c'entrai la prima volta*, *ci sarebbe entrato per ritto
  un pagliaio*) keeps *entrare*; a *con* oblique still recovers *entrarci*
  (*non c'entra con te*).
- *ci* + *stare* with a subject, an object, a locative or oblique complement, or
  a clause complement keeps *stare*. The one unambiguous signature is the bare
  *ci* + *stare*: *ci* is `expl` and the verb's only complement, with no
  `nsubj`, `obj`, `iobj`, `obl`, `nmod` or `ccomp` dependent (adverbs,
  auxiliaries and punctuation aside), as in *Ci sto* "I'm in" or *Sì, ci sta*
  "yes, that works". An `iobj` *ci* with no other dependent is still ambiguous
  and keeps *stare*. This is deliberately narrow: *ci sta tutto*, *questo
  vestito ci sta* and locative *ci sta* keep *stare*. The corpus's *e lui ci
  sta* ("he's up for it") has the subject *lui* and *ci* as `iobj`, so it keeps
  *stare* too.

### 3. Inherently pronominal *-si* headwords

A closed list — initially *pentirsi*, *accorgersi*, *vergognarsi*,
*arrabbiarsi*, *lamentarsi* and *fidarsi* — is rewritten to its *-si* headword
whenever the verb has a reflexive clitic dependent. The list is sourced from
dictionary headwords ending in *-rsi* that have no non-pronominal sense, or
whose non-pronominal sense differs: *lamentare* qualifies because "to lament"
differs from *lamentarsi* "to complain". Adding an entry needs that evidence,
reviewed and committed.

The recovery reads the clitic surface (`mi`/`ti`/`si`/`ci`/`vi`, or
`me`/`te`/`se`/`ce`/`ve` before another clitic) and its dependent relation
(`expl` or `iobj`), never the clitic lemma. It applies to finite forms, the
participle and the enclitic infinitive (*fidarti*, *lamentarsi*) alike. The raw
lemma is preserved; only the canonical lemma becomes the *-si* headword.

**Alternating reflexives stay on the base verb.** A reflexive whose
non-reflexive use means the same thing is not an identity of its own: *mi
alzo* and *si lava* stay *alzare* and *lavare*, as French *se laver* stays
*laver*. Impersonal and passive *si* never triggers the recovery (§6).

### 4. Accent-misspelling table

A **closed table** in the Italian canonicalization profile, applied to the
canonical lemma only, identically in Go and the producer. It never touches the
raw lemma, the surfaces or the source text: a book that spells *perchè* and one
that spells *perché* study one word, and the card still shows the printed
spelling.

The table is the grave-for-acute misspellings of the *-ché* words (*perchè →
perché*, *poichè → poiché*, *finchè → finché*, *affinchè → affinché*, *benchè →
benché*, *giacchè → giacché*, *dacchè → dacché*, *nonchè → nonché*, *allorchè →
allorché*, *sicchè → sicché*), *caffé → caffè*, and *E' → è* (case-folded
*e' → è*). New entries need reviewed evidence and a new profile version.

There is **no generic accent folding** and no entry may fold one real word onto
another. The accent-distinct pairs *là*/*la*, *lì*/*li*, *dà*/*da*,
*sé*/*se*, *né*/*ne*, *è*/*e* and *tè*/*te* stay distinct, and the parity
fixture pins them.

### 5. Apocope

**Identity is always the full form.** The analyzer already returns the full
form for consonant apocopes (*bel → bello*, *signor → signore*, *gran →
grande*), so those need no table entry. U+2019 folds to the ASCII apostrophe in
the canonical lemma, so both apostrophe forms reach the same entry.

A closed apostrophe table holds the apostrophised forms whose analyzer lemma is
a truncation:

- *mo' → modo*, *be' → beh*, *po' → poco*;
- *Sant' → santo* and *Senz' → senza* — the elisions whose analyzer lemma
  stops at the truncation (*sant'*, *senz*);
- the imperatives *di'*, *fa'*, *da'*, *sta'* and *va'* already reach
  *dire*, *fare*, *dare*, *stare* and *andare* in the pinned analysis — directly,
  or through the clitic-host recovery Spec A ([#3872](https://github.com/justin-hayes/mouseion/issues/3872))
  introduced — so the table does not repeat them, and their identity is still
  the full form.

A form whose analyzer lemma is already the full word (*d' → di*, *l' → il*,
*anch' → anche*, *com' → come*) needs no entry. The table is closed; a new
entry needs reviewed evidence and a new profile version.

The same normalization applies to **idiom headword words** in dictionary
derivation, so *far finta* and *fare finta* are one Idiom and no apocope splits
an idiom's identity.

### 6. Exclusions

These never become a Full lemma; they keep the base verb and only change from
pending policy to their expected base identity:

- ***esserci*** stays *essere*: *c'è*, *c'erano* and every *ci* + *essere* keep
  the base verb.
- ***andarsene*** stays *andare*: *me ne vado*, *andarsene* and every *andare*
  with *ne* (and a reflexive clitic) keep the base verb, as French *s'en aller*
  keeps *aller*.
- ***smetterla*** stays *smettere*: *smettila* and every *smettere* with *la*
  keep the base verb.
- **Impersonal and passive *si*** never triggers a §3 *-si* headword. A *si*
  the analyzer marks `expl:impers`, or a passive clause (`aux:pass` or
  `nsubj:pass`), is not a reflexive clitic; a *si* on a verb outside the §3 list
  triggers nothing.

The corpus's exclusion targets (*me ne vado* → *andare*, *andarsene* →
*andare*, *smettila* → *smettere*) keep the base verb.

### 7. Dictionary and card presentation

The Dictionary index looks up the **Full lemma's own headword**: *farcela* is
looked up as *farcela*, never as *fare*. The derivation normalizes headwords
through the same profile (§5), so the lookup key agrees on both sides.

When the index has no entry for the Full lemma, the card uses the **contextual
Gloss and never the base verb's dictionary senses** ([ADR 0173](0173-modern-language-glosses-receive-dictionary-senses.md)).
A missing entry never blocks the word.

Cards mark **every component** of a recovered expression in the sentence — the
verb and each clitic — as [ADR 0067](0067-recognition-card-morphology-presentation.md)
does for German separable particles. The source text is never rewritten: *fatta*
stays printed while the identity is *farcela*.

### 8. Versioning and Analysis update

Each ticket that changes an identity in §2–§6 raises the **Italian
normalization version** once, in the profile Spec A ([#3872](https://github.com/justin-hayes/mouseion/issues/3872))
introduces, identically in the producer and the Go canonicalization registry.
The parity test pins the two sides together.

Raising the version offers an **Analysis update** to existing Italian Books
under [ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md);
German, French and Greek Books are offered nothing. The update carries the
learner's Lemma corrections and Occurrence exclusions on unchanged words
([ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md)),
and Study state follows its identity ([ADR 0154](0154-study-material-follows-its-occurrence-across-analysis-updates.md)).

An occurrence that moves to a new identity adds evidence to that identity, and
the new word enters Study under the normal rules, including the Study frequency
floor ([ADR 0160](0160-study-frequency-floor.md)). The raw lemma and the source
text are preserved, and only new analyses are affected: the change is
roll-forward.

## Consequences

- Identities stay `(language, canonical lemma, upos, lexical discriminator)`.
  There is no schema change, migration, table or enum.
- Italian and French now share one written rule: opaque → own headword,
  compositional → base verb. Future languages decide the same way.
- Every Italian identity change is a normalization-version bump and a
  learner-confirmed Analysis update, not a silent rewrite.
- A procomplementare or *-si* headword can split an existing base-verb
  identity. The base verb keeps its progress, and the new word starts fresh
  under the normal Study rules.

## Alternatives considered

- **Copy French's base-lemma grouping for Italian.** Rejected: *farcela* and
  *pentirsi* are the headwords a dictionary lists and a learner needs; grouping
  them under *fare* and *pentire* teaches the wrong word.
- **Copy German's run-time reattachment.** Rejected: clitic ambiguity (*ci
  metti il sale*, *la prende*, *ci sta*) is wider than a separable particle's,
  so the lists and signatures are closed and reviewed instead.
- **A generic accent fold or a generic elision rule.** Rejected: Italian has
  real accent-distinct pairs and truncations that are words; only a closed,
  reviewed table may change an identity.
- **Reach a multiword pronominal meaning as a Full lemma.** Rejected:
  multiword headwords are Idioms (ADR 0137), and an Idiom keeps the token's
  base-verb identity.

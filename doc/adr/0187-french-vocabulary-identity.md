# ADR 0187: French vocabulary identity

Status: **Accepted** · Date: 2026-12-13 · Author: Justin + OpenCode

Decided in [spec #3899](https://github.com/justin-hayes/mouseion/issues/3899)
and recorded in [issue #3916](https://github.com/justin-hayes/mouseion/issues/3916).
Every later ticket in that spec cites one of this ADR's §1–§7 and is blocked by
it.

Amends [ADR 0102](0102-french-language-support.md)'s vocabulary-identity
section and deletes its pronominal-only limitation. Applies
[ADR 0186](0186-italian-vocabulary-identity.md) §1 to French. Builds on
[ADR 0065](0065-german-pre-1996-sharp-s-canonicalization.md),
[ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md),
[ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md),
[ADR 0137](0137-idioms-are-study-items.md) and
[ADR 0158](0158-german-idiom-matching.md).

## Context

ADR 0102 made French vocabulary identity the base lemma: *je me lave* is
*laver*, and *s'en aller* is *aller*. It accepted that a meaning existing only
under its own pronominal headword could not be reached by dictionary lookup, so
a learner reading *il s'en prend à l'arbitre* ("he takes it out on the
referee") studied *prendre* ("take") and relied on the contextual Gloss alone.

The French probe (90 reviewed sentences, 552 targets) checked the Dictionary
index and found:

- **Some opaque pronominal verbs have their own multiword headword**, both as a
  verb and as an Idiom entry: *s'en prendre à*, *s'en sortir*, *en vouloir à*,
  *s'y connaître*. The idiom matcher never finds them: their headwords contain a
  fused elision (*s'en*), and a headword `se`/`s'` matches only third-person
  text (*je me doutais* has the surface *me*). Of the 14,835 French idiom
  entries, 152 contain a standalone `se`/`s'`.
- **Others are only senses under the base verb**, tagged reflexive: *se douter*
  under *douter*, *s'apercevoir* under *apercevoir*, *s'attendre* under
  *attendre*, *s'y faire* under *faire*. Base-lemma identity already reaches
  them, but the Gloss may pick a non-reflexive sense.
- ***se rendre compte*** ("to realise") has no headword at all. Only *rendre
  compte* ("to report") is an Idiom, so a learner who meets *se rendre compte*
  is pointed to the wrong meaning.
- **1990 spelling rectifications and œ/oe variants** split one word into two
  identities. The analyzer maps *maitre*, *aout* and *connaitre* to their
  traditional forms, but *évènement*/*événement*, *ognon*/*oignon* and
  *coeur*/*cœur* stay apart.
- **The reflexive clitic's dependency relation is inconsistent.** It was
  `expl:pv` 14 times, `expl:pass` 3 times, `obj` 3 times and `iobj` once.

ADR 0186 §1 sets the cross-language rule: an opaque pronominal verb is reached
through its own headword, and a compositional one keeps the base verb; a
single-word headword becomes a Full lemma and a multiword headword is reached as
an Idiom. This ADR applies that rule to French. It follows
[#3898](https://github.com/justin-hayes/mouseion/issues/3898) (French analysis
repairs), which extended the `french-golden` corpus and normalised French idiom
headwords for elisions and contractions.

## Decision

### 1. French under ADR 0186 §1

French tokens keep base-lemma identity ([ADR 0102](0102-french-language-support.md)):
*je me lave* and *je lave* are both *laver*, and the token *prend* in *s'en
prend* is *prendre*.

- An opaque pronominal verb with its own **multiword headword** (*s'en prendre
  à*, *s'en sortir*, *en vouloir à*, *s'y connaître*) is reached as an
  **Idiom** under [ADR 0137](0137-idioms-are-study-items.md). The token keeps its
  base-verb identity.
- A meaning listed **only as a reflexive sense under the base verb** (*se
  douter* under *douter*, *s'apercevoir* under *apercevoir*) stays on the base
  verb.

French has **no Full lemmas and no closed verb list**. ADR 0186 §1's
headword-shape rule applied to the French dictionary yields only multiword
headwords and reflexive senses, never a single-word pronominal headword, so the
entire application flows through Idioms.

### 2. Reflexive word class

In a French idiom headword, a standalone `se`/`s'` token is a **reflexive word
class**. In text it matches any reflexive clitic surface — *me*, *te*, *se*,
*nous*, *vous*, *m'*, *t'*, *s'* — attached to the Idiom's verb, so *je m'en
prends à moi-même* and *nous nous en sortirons* match *s'en prendre à* and *s'en
sortir* in every person and tense.

It matches by **clitic surface attachment** — not by the clitic's lemma and not
by one dependency relation, because the probe saw the reflexive as `expl:pv`,
`expl:pass`, `obj` and `iobj`.

Unlike the German `sich` Idiom placeholder ([ADR 0158](0158-german-idiom-matching.md)),
which a sentence may leave out, the reflexive word class **must be present**: a
sentence without a reflexive clitic attached to the verb does not match. So *se
rendre compte* never collapses into *rendre compte*.

Surface-based matching preserves **non-reflexive elisions**. *s'il te plaît*
keeps matching because its elided `s'` is an analysis token attached to the verb:
the corpus records it as surface `s'`, lemma *si*, attached to *plaît*. A
lemma- or dependency-based reading of this rule would break that match, and the
implementation must not read it that way.

The word class builds on the elision and contraction normalisation of idiom
headwords from Spec A ([#3973](https://github.com/justin-hayes/mouseion/pull/3973)),
which splits fused headword elisions such as *s'en* into their words.

### 3. Verb + bare-noun locutions

*se rendre compte* ("to realise") has no dictionary headword, so it becomes a
**reviewed Idiom** from the reviewed-idioms source, using the §2 reflexive word
class.

**Sense evidence.** ADR 0137's confirmation requires a Gloss that cites at least
one dictionary sense (`internal/study`'s `AcceptsIdiomMeaning`). A
reviewed-idiom row therefore carries its own reviewed sense or senses with
stable identifiers, which the index derivation records as the entry's senses. A
reviewed Idiom is confirmable by citing its reviewed sense, without inventing a
dictionary entry.

The noun (*compte*) stays vocabulary, as with *faire semblant*.

When Idiom candidates overlap, **the longer Idiom wins**: *il se rend compte*
yields *se rendre compte*, and *il rend compte de la réunion* yields *rendre
compte*.

### 4. Reflexive-sense Gloss preference

When a reflexive clitic attaches to a French verb and the dictionary has
reflexive-tagged senses for that verb, those senses rank first as Gloss
evidence: *je me doutais* → *douter* "to suspect"; *il s'aperçut* →
*apercevoir* "to realise". Without the clitic, sense order is unchanged, so *je
lave la voiture* keeps the ordinary sense of *laver*.

The preference **ships only if the French gloss review set from Spec A shows
that it improves the Gloss**. Otherwise the evidence is committed and the
preference stays off.

### 5. Spelling-variant table

A **closed table** in the French canonicalization profile maps 1990 rectified
spellings and œ/oe variants to the dictionary's main headword — the main
headword decides the direction, so a pre-1990 spelling folds to its rectified
form — **in the canonical lemma only**. The raw lemma, the source text and card
sentences keep the original spelling. It is applied identically in Go and the
producer.

- *évènement* → *événement*, *ognon* → *oignon*, *coeur* → *cœur*.
- The dictionary's main headword decides the fold direction: *nénuphar* folds
  to *nénufar*, because the dictionary lists the reformed spelling as main.

The table is generated from the dictionary's spelling-variant senses
("post-1990 spelling of", "nonstandard spelling of"), then reviewed and
committed, paralleling the German post-1996 equivalences
(`internal/canonicalization/german_post1996.json`,
[ADR 0065](0065-german-pre-1996-sharp-s-canonicalization.md)).

There is **no generic `oe` → `œ` fold**: *coexister* and *moelle* are unchanged,
and accent-distinct pairs stay distinct. Accent restoration for all-caps text
(*ETAT* → *état*) is deferred.

### 6. Accepted identities

These keep their current identity:

- **Gender doublets** share `(lemma, NOUN)`, with ADR 0102's bare-headword rule
  for conflicting gender (*le livre* / *la livre*); the contextual Gloss
  distinguishes them.
- ***voilà*** and ***voici*** stay vocabulary.
- **Answer *si*** stays a subordinating conjunction.

### 7. Versioning

The §5 spelling table **raises the French normalization version**, identically
in the producer and the Go canonicalization registry; the ticket that raises it
assigns the number. Existing French Books are offered an **Analysis update**
([ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md)) that the
learner confirms, and the learner's Lemma corrections and Occurrence exclusions
carry onto unchanged words ([ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md)).
German, Italian and Greek Books are offered nothing.

**Idiom changes need no Analysis update.** Idiom matching runs over the
persisted analysis, and Idiom counts rebuild on the idiom index version, so
§2 and §3 reach existing Books once the Dictionary index is rebuilt.

**Rollout scope.** Study introduction of Idioms stays gated per language by
ADR 0137 §7's idiom switch and review gate: it is on for Italian only today, and
the French idiom-review-v5 baseline from Spec A awaits operator confirmation and
a Book sample. This ADR changes matching and identity, not that gate.

## Consequences

- **No schema change.** Identities stay `(language, canonical lemma, upos)`.
  There is no migration, table or language enum.
- French learners meet *s'en prendre à*, *s'en sortir* and *se rendre compte*
  as Idioms with their own meanings, while the token identities of *prendre*,
  *sortir* and *rendre* and their Study state are unchanged.
- ADR 0102's pronominal-only limitation is gone: pronominal headwords are
  reached as Idioms, and reflexive senses under the base verb are reached by
  base-lemma lookup (§4 may rank them first).
- The absence of French Full lemmas is a decision, not an oversight.
- German `sich` matching and Italian identities are unchanged.
- A spelling-variant fold can merge two existing identities on Analysis update.
  The merged occurrences add evidence to the main headword's identity.

## Alternatives considered

- **French Full lemmas from a probe-backed closed list** (*s'en prendre (à)*,
  *s'en sortir*, *en vouloir (à)*, *s'y connaître*, *s'en faire*, *s'y
  prendre*). Rejected under ADR 0186 §1's headword-shape rule: these are
  multiword headwords, which are Idioms, and an Idiom keeps the token's
  base-verb identity.
- **Treat French `se`/`s'` as an optional placeholder, like German `sich`.**
  Rejected: *se rendre compte* would collapse into *rendre compte* and teach "to
  report" for "to realise".
- **Match the reflexive by one dependency relation or by clitic lemma.**
  Rejected: the parser's relation is inconsistent (`expl:pv`, `expl:pass`,
  `obj`, `iobj`), and a lemma- or relation-based rule would break non-reflexive
  elisions such as *s'il te plaît*.
- **A generic `oe` → `œ` fold or a generic 1990-reform rule.** Rejected: it
  would invent spellings (*coexister*, *moelle*); only a closed, reviewed table
  may change an identity.
- **Statistical or run-time detection of opaque verbs.** Out of scope.

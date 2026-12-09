# German adjectival-noun collisions, 2026-12-09

This measures how often German Adjectival nouns (*die Reichen*, "the rich") are
filed under a real noun spelled like them (*das Reich*, "empire"), and what the
dictionary gives the ones that are not. It is the evidence for
[ADR 0172](../adr/0172-german-adjectival-nouns.md). Nothing here changes code.

## What prompted it

A New-word card in Study showed *Reichen* in *Da sie sich der Gunst der Reichen
sicher waren …* as **Reich**, Noun, forms "Reich, die Reiche", meaning "rich
person". The meaning came from the sentence; the headword and forms came from
*das Reich*, "empire".

## Inputs

- **Corpus:** Justin's German account, Barbara Tuchman, *Der ferne Spiegel*,
  current analysis run `e3bd83c7`, 293,066 tokens.
- **Database:** the live deployment, read with
  `default_transaction_read_only=on`; nothing was written.
- **Dictionary:** the deployment's `dictionary-index.sqlite` (Kaikki), read
  from a copy that was deleted afterwards.
- **Method:** SQL over `corpus_tokens` for German `NOUN` tokens whose
  canonical lemma is also an `ADJ` lemma in the same run, then every token of
  the five colliding lemmas below read in its sentence and labelled by hand.

## Collisions

Each row is one Study item (canonical lemma, `NOUN`). "Adjectival noun" counts
tokens that mean the adjective used as a noun; "real noun" counts tokens of the
noun the lemma names.

| Study item | Tokens | Adjectival noun | Real noun | Other |
|---|---|---|---|---|
| `reich` | 72 | 20 *die/der Reichen* (the rich) | 50 *das Reich* (empire) | 2 adjectives tagged `NOUN` (*reichste*, one *Reichen*) |
| `arm` | 91 | 60 *die Armen*, *der Arme*, *die Ärmsten* (the poor) | 27 *der Arm* (arm) | 3 elliptical adjectives (*in den armen [Häusern]*), 1 *Arme* for *Armee* |
| `gut` | 33 | 8 *das Gute*, *Gutes*, *Bestes* | 25 *das Gut*, *Güter* | |
| `recht` | 76 | 3 *zur Rechten* (on the right) | 73 *Recht*, *Rechte* | |
| `weise` | 40 | 2 *Stein der Weisen* | ~37 *die Weise* (way) | 1 adjective tagged `NOUN` |

`fest` (26 tokens) has no adjectival noun, but *die östlichen Festen der
Christenheit* is *die Feste* (fortress), a homograph of another kind.

Two of these items were already in study when measured: `arm` with the Learned
meaning "poor person" and `recht` with "right", both in review. `reich` had
ready New-word material glossed "rich person".

### Which signals separate them

- **Stanza's gender works in the singular only.** Every *das Reich* token is
  `Neut`; *zur Rechten* is `Fem` against neuter *Recht*. In the plural it is
  close to random: *die Armen* comes out `Masc` as often as `Fem`.
- **Ending plus article separate most tokens.** *die/der Reichen* and *die/der
  Armen* are no form of *Reich* or *Arm* (their nominative, accusative and
  genitive plurals are *Reiche* and *Arme*, their genitive singular *Reiches*
  and *Arms*); *das Gute* is no form of *das Gut*.
- **The dative plural is genuinely ambiguous.** *in den Armen seiner Mutter*
  (arms) and *unter den Armen* (the poor) have the same form, article and
  case. All 5 body-part *Armen* tokens are dative plurals, as are about 15 of
  the *the poor* ones; context alone decides them.

## Adjectival nouns without a collision

Where no real noun shares the spelling, Stanza already gives every form the
weak *-e* lemma: `adlige` (151 tokens, *Adlige*, *Adligen*, *Adliger*),
`geistliche` (33), `heilige` (19), `reisende` (16), `bürgerliche` (6), `edle`
(6), `bewaffnete` (4), `abgeordnete` (3), `hofbeamte` (2), `verantwortliche`
(2). Their identity is right. `adlige` was in review with the Learned meaning
"nobleman".

## What the dictionary gives them

Kaikki splits each Adjectival noun into two entries and tags both
`adjectival`:

| Lemma | Gender, article | Plural field | First gloss |
|---|---|---|---|
| `reicher` | Masc, der | Reiche | rich person (male or of unspecified gender) |
| `reiche` | (none) | Reiche | female equivalent of Reicher: rich woman or girl |
| `adliger` | Masc, der | Adlige | nobleman, noble, patrician, aristocrat (male or of unspecified gender) |
| `adlige` | Fem, die | Adlige | noblewoman |
| `armer` | Masc, der | Arme | pauper, poor person (male or of unspecified gender) |
| `arme` | (none) | Arme | female equivalent of Armer: female pauper |

The index holds 837 German `NOUN` entries tagged `adjectival`: 437 ending in
*-er*, 346 in *-e*. So a lookup of `adlige` finds the *noblewoman* entry, and
the forms line built from it reads "die Adlige, die Adlige": the plural field
is the strong plural, and after *die* the weak *Adligen* is correct. The
*-er* entry would give "der Adliger", which is ungrammatical. Neither entry's
fields make a correct forms line.

## What an Analysis update would do today

Nothing moves Study progress between identities. If an analysis moved the
*the poor* tokens from `arm` to `arme`, the next due check would find that
`arm`'s introducing occurrence no longer resolves to `arm`, supersede its
material, and re-introduce `arm` from a body-part sentence with its progress
kept (`internal/study/reports.go`, `internal/domain/study_corrections.go`).
`arme` would then be planned as an ordinary New word.

Review contexts are not checked against the current identity: one whose token
moved stays until the word's `corrected_at` advances, which re-introduction
does and withdrawal does not.

## Limits

One Book, one learner. The collision list covers lemmas whose canonical form is
also an adjective lemma in the same run, so a collision whose adjective never
appears as an adjective in the Book would be missed.

# Language Support

Status: Implemented; French, Italian and Modern Greek guarded by opt-in pinned-model golden checks · Date: 2026-12-13 · Issues: #222, #223, #224, #225, #2156, #3872, #3926

> **Study cutover.** [ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)
> retired Known, Generated and Reserved vocabulary, the prepared-deck path and
> its `.apkg` output. The validation steps below that mention them record the
> pre-cutover end-to-end checks; the language-specific analysis, identity and
> dictionary contracts they exercise still hold, and vocabulary is now studied
> in [Study](study.md).

## Runtime contract

The NLP service is authoritative for language availability. Capability
discovery reports every configured language, including one whose startup check
failed with `ready=false`, with its display name and supported features; only
languages whose startup check passed are offered for new analysis.
Chosen-language Books, pushed or added from the Classical catalog,
derive each learner's study-language set. The web application does not maintain
a learner-selected language allowlist; the learner's active study language
([ADR 0050](../adr/0050-active-study-language.md)) is a context selection into
the derived set, never an allowlist. German (`de`, display name **German**),
Italian (`it`, display name **Italian**), French (`fr`, display name
**French**), and Modern Greek (`el`, display name **Greek**) are provisioned by
the standard deployment.

If discovery is unavailable, stored display-name references keep derived
language labels legible, while sync and actions requiring a newly ready
capability are unavailable. Before listening, the parent service checks each
configured language in a model process; a failed check leaves that language not
ready without hiding other successfully checked languages or deleting existing
Books and vocabulary. Analyses then use at most one model process for the
current language.

## Italian vertical

Italian (`it`, display name **Italian**) follows the same learner loop as
German and French. [#3872](https://github.com/justin-hayes/mouseion/issues/3872)
landed the analysis repairs that bring it to the German standard, and this
section is the acceptance contract.

### Proof tiers

1. **Deterministic Italian regression fixture, in default CI.** It proves the
   learner loop without a live model or database:
   1. capability discovery exposes an Italian pipeline whose startup check passed as **Italian**;
   2. the ready Italian capability is used for analysis and Italian Books
      become the learner's derived study language;
   3. Go consumes the Python/Stanza fixture with Italian contractions, accents,
      morphology, and clitics intact;
   4. selection aggregates canonical content-word lemmas while filtering
      punctuation, determiners, adpositions, pronouns, conjunctions, and proper
      names under the same rules used for German;
   5. coverage and the 95/97/99 threshold insights use Italian lemma
      occurrences and the learner's owner-scoped Study vocabulary;
   6. the prepared-deck path emits an APKG containing cards tagged `lang::it`
      in the hierarchy `Mouseion::it::<book title>`, suitable for the Book's
      Goal's prepared artifact and historical provenance.
2. **Deterministic Go companion, in default CI.**
   `TestItalianGoldenCompanion` in `internal/sentencequality` reads the committed
   corpus and asserts every target's vocabulary decision, Go/Python canonical
   parity, card anchoring and Sentence quality outcome, plus the recorded
   Multiword-token and person Named-entity spans those decisions consume. It
   needs no model or database, so the Go path cannot drift from the corpus.
3. **Pinned-model golden check, opt-in.** This is the recorded Italian release
   gate, run outside default CI. The committed corpus is
   `nlp/tests/testdata/italian_golden_corpus.json`: the #3872 probe's 90
   reviewed sentences in 13 categories (111 sentences, 1,330 tokens and 386
   targets), with the probe's corpus fixes applied (nominalised infinitives and
   *Fui* take the UD UPOS, *poveri* is ADJ, *po'* and *Monte* are eligible under
   ADR 0148, *usati* maps to *usare*). Each target records its surface,
   expected canonical lemma, UPOS, vocabulary decision and document-absolute
   span. Sentences also record
   the reviewed Multiword-token and person Named-entity spans, and tokens carry
   the analyzer morphology, dependency and head the Italian overlay reads. The
   check replays the corpus through the exact pinned Stanza 1.15.1 combined
   package (`tokenize,mwt,pos,lemma,depparse,ner`, NER package `fbk`) and
   asserts the reviewed sentence boundaries, tokens, lemmas, parts of speech,
   Multiword spans, person Named-entity spans and target spans. Run it with
   `MOUSEION_TEST_STANZA_RESOURCES_DIR=<provisioned dir> make italian-golden`;
   `make test` skips it, so default CI never needs the models. The
   [operations guide](../operations.md) has the provisioning steps.

The shared allowlist is retired. The gate and companion keep an optional
allowlist with one record per failing invariant: the object's scope, id and
span, the check (`python` or `go`), the invariant and its defect class. A check
fails when an allowlisted invariant starts passing, so each repair deleted only
its own records, and #3888 deleted the last defect record. The list now holds
only accepted model limits, each with a reason. The limits are the pinned model
tagging the common noun *monti* a person and PROPN, the main verb *volere* AUX, the
quantifier *poca* and the adjective *pure* ADV, and the boat name *Speranza*
NOUN, where the corpus reviews the content-word reading; the focus particle
*pure*, which the corpus reviews as ineligible but which shares the ADV tag
with a real adverb; and *né* ADV where the corpus reviews CCONJ, a tag
disagreement that leaves eligibility unchanged because both tags are function
words.

### Identity contract

Italian follows the shared opaque-versus-compositional rule (ADR 0186 §1). A
pronominal or mediopassive verb whose meaning cannot be composed from its base
verb and its clitics, and which the dictionary lists under its own headword, is
studied through that headword. A compositional one keeps the analyzer's base
verb, and a pronominal meaning the dictionary lists only as a sense under the
base verb stays there. A single-word headword becomes a Full lemma; a multiword
headword is reached as an Idiom (ADR 0137) and keeps the token's base-verb
identity. Full lemmas are decided by closed, reviewed lists, never at run time,
and the producer rewrites only the canonical lemma: the raw lemma and the source
text stay as printed.

The procomplementari list, with each entry's clitic signature:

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

A proclitic (*ce l'ho fatta*) and an enclitic written on the verb (*farcela*,
*prendertela*, which the analyzer records as a Multiword token with the clitics
split out) are one signature. Detection reads the clitic surfaces, their actual
dependency relations and attached or separate placement, never the clitic lemma,
so the *l'*/*l’* lemma flip (*lo* vs *il*) cannot change the result. A partial
match, a missing complement or an excluded shape keeps the base verb (see
[Accepted limitations](#accepted-limitations)). The clitic tokens of a recovered
expression are PRON, so they are never eligible occurrences.

The inherently pronominal list is *pentirsi*, *accorgersi*, *vergognarsi*,
*arrabbiarsi*, *lamentarsi* and *fidarsi*. A verb on it takes its *-si* headword
when it carries a reflexive clitic dependent (`expl` or `iobj`) or an enclitic,
in finite forms, the participle and the enclitic infinitive alike. Alternating
reflexives (*mi alzo*, *si lava*) keep the base verb, and impersonal or passive
*si* never triggers the list.

Two closed tables in the Italian canonicalization profile, mirrored in Go and
the producer, change the canonical lemma only. The accent-misspelling table maps
the grave-for-acute *-ché* words (*perchè → perché*, *poichè → poiché*, *finchè
→ finché*, *affinchè → affinché*, *benchè → benché*, *giacchè → giacché*,
*dacchè → dacché*, *nonchè → nonché*, *allorchè → allorché*, *sicchè →
sicché*), *caffé → caffè* and *E' → è*. The apostrophe-apocope table maps *mo'*
and *mo’* to *modo*, *be'* to *beh*, *po'* to *poco*, *Sant'* to *santo* and
*Senz'* to *senza*; consonant apocopes (*bel*, *signor*, *gran*) already reach
their full form from the analyzer. Identity is always the full form, U+2019
folds to the ASCII apostrophe, and the same tables normalise idiom headword
words in dictionary derivation, so *far finta* and *fare finta* are one Idiom.
There is no generic accent folding or elision rule, and no entry folds one real
word onto another: *là*/*la*, *lì*/*li*, *dà*/*da*, *sé*/*se*, *né*/*ne*,
*è*/*e* and *tè*/*te* stay distinct.

### Acceptance checks

| Area | Check |
|---|---|
| Function words | The closed-list function words *non*, *mica* and *eccetera* as ADV, and *né* as ADV or CCONJ, never become vocabulary: they are excluded from Study new words and coverage and added to the Italian context stopwords through the same domain list as French negation (ADR 0102), the Ancient Greek and Latin words (ADR 0140) and the eligibility rule (ADR 0180). A content-word homograph tagged NOUN, VERB or ADJ stays eligible, and every other language is unchanged. |
| Ordinals | *XVII*, *XIV* and *1°* are emitted as `NUM` and are never vocabulary, while a spelled-out *diciassettesimo* keeps its adjective and stays eligible. Lower-case lookalikes (*Mi*, *di*, *mille*) and *CD* as a noun are unchanged. |
| Articulated prepositions | *col*, *coi*, *pel*, *pei*, sentence-initial *Agli* and quote-adjacent *“Alle* split into ADP + DET, and none of the components is eligible. The analyzer's *bel* → *ben* + *il* and *nulla* → *nu* + *la* splits collapse back, so *bel* is *bello* ADJ and *nulla* is one PRON. The 43 everyday contractions the analyzer already splits are unchanged, a content word that shares a written form (*collo*, *pelle*) keeps its analysis, and any other Multiword split is rejoined as one word. |
| Clitic-on-verb recovery | *dillo* → *dire*, *dandoglielo* → *dare*, *Dimostramelo* → *dimostrare*, *Alzati* → *alzare* and *fallo* → *fare* VERB, with *di'*, *fa'*, *da'*, *sta'* and *va'* as their verbs. A recovery is accepted only when the recovered lemma is in the committed Italian Study frequency table; the noun *fallo* and a stripped stem outside that table are untouched; a person Named entity that covered a recovered verb is dropped. The raw lemma and the source text are never rewritten, and the [precision report](../evidence/italian-clitic-recovery-precision.md) records the reviewed rows. |
| Lemma exceptions | A reviewed, committed table (`nlp/italian_lemma_exceptions.json`) repairs *arrossì* → *arrossire*, *spensero* → *spegnere*, *accorse* → *accorgere*, *pentito* → *pentire* and *addormentati* → *addormentare*, keyed by the cleaned surface and the analyzer's UPOS. It applies after clitic-host recovery; the loader rejects a malformed key and any override target absent from the Italian Study frequency table; the raw lemma and the source text are never rewritten. |
| Full lemmas | *farcela*, *prendersela*, *cavarsela*, *avercela*, *sentirsela*, *metterci*, *volerci*, *entrarci* and *starci* take their Full lemma only on the clitic signature above, in the proclitic, separated and enclitic spellings; the raw lemma and source text are unchanged, and the recovered clitic tokens are never eligible. Every signature and exclusion is pinned by the producer tests (`test_italian_procomplementari_take_their_full_lemma`, `test_italian_procomplementari_keep_the_base_verb_on_an_ambiguous_signature`), the corpus's proc targets, the deterministic companion (`TestItalianProcomplementareCliticsAreNotEligible`, `TestItalianFullLemmaComponentsAnchor`) and the [precision report](../evidence/italian-procomplementare-recovery-precision.md). |
| Pronominal *-si* headwords | *pentirsi*, *accorgersi*, *vergognarsi*, *arrabbiarsi*, *lamentarsi* and *fidarsi* take their *-si* headword from a reflexive clitic surface and relation, in finite forms, the participle and the enclitic infinitive, while alternating reflexives and impersonal or passive *si* keep the base verb. The corpus's refl and encl targets and the producer tests (`test_italian_inherently_pronominal_verbs_take_their_si_headword`, `test_italian_enclitic_infinitives_take_the_si_headword`, `test_italian_alternating_reflexives_keep_the_base_verb`, `test_italian_impersonal_and_passive_si_keep_the_base_verb`) pin it, and the [precision report](../evidence/italian-pronominal-recovery-precision.md) records the reviewed rows. |
| Full-lemma cards | A Full lemma's card looks up and cites its own dictionary headword and never the base verb's senses; a missing entry falls back to the contextual Gloss without blocking the word. Every written component (the verb and each separate clitic) is marked in the sentence, and an enclitic written on the verb is covered by the written form the card bolds. `TestItalianFullLemmaCardLooksUpItsOwnHeadword`, `TestItalianFullLemmaWithoutADictionaryEntryGetsAContextualGloss`, `TestItalianFullLemmaMarksEveryComponent`, `TestItalianFullLemmaLookupReadsItsOwnHeadword` and `TestItalianFullLemmaLookupDoesNotFallBackToTheBaseVerb` pin it. |
| Dialogue sentences | The three probe dialogue cases persist as the reviewed number of complete sentences: a closing `”` stays on the sentence it closes, a dash-led incise `— Vieni? — chiese lui.` stays with the question it follows, and a lone leading em or en dash joins the line it opens. Plain prose and the French and German behaviours are unchanged, and such a sentence is eligible as a Representative when the sentence-quality boundary rule otherwise accepts it. |
| Abbreviations | A title abbreviation from *Sig.*, *Sigg.*, *Dott.*, *Prof.*, *Avv.* and *S.* never ends a sentence, so `Il Sig. Ferri e il Dott. Galli arrivarono` stays one. Mid-sentence *p. es.* joins, while *ecc.* continues the sentence only before a lowercase word and still ends it before a capital. A title token keeps the analyzer's raw lemma and carries the expanded title as its canonical lemma (*Sig.* → *signore*), the pieces of *p. es.* are UPOS `X` and ineligible under either of the analyzer's tokenizations, and *S. Pietro* does not regress. |
| Ellipsis tokens | A trailing `…` or ASCII `...` fused to a word is split into its own punctuation token, so *Era…* yields *Era* with its own lemma and part of speech; a mid-sentence ellipsis followed by a lower-case word continues the sentence, and source text and offsets are unchanged. |
| Canonical identity | Italian analyses carry the `italian` profile, registered under the same name and version in the Go canonicalization registry and the producer, so a `Lookup` by the stamped version always resolves. It applies NFC and full case folding with accents significant, so *là*/*la*, *lì*/*li*, *dà*/*da*, *sé*/*se*, *né*/*ne*, *è*/*e* and *tè*/*te* stay distinct. In the canonical lemma only, U+2019 folds to the ASCII apostrophe, the same Unicode punctuation and symbol edge cleaning runs in both implementations, and a closed table corrects the grave-for-acute accent misspellings *perchè* → *perché*, *poichè* → *poiché*, *finchè* → *finché*, *caffé* → *caffè* and *E'* → *è* without touching the raw lemma or the source text. Version 2 introduced the profile; the dialogue, ordinal, abbreviation, ellipsis, contraction, clitic and lemma repairs each raised it once, the final analysis repairs raised it to version 10, the accent-misspelling table raised it to version 11, the inherently pronominal *-si* headword recovery raised it to version 12, the closed apostrophe-apocope table raised it to version 13, and the opaque procomplementare recovery raised it to version 14. That table maps *mo'* and *mo’* to *modo*, *be'* to *beh*, *po'* to *poco*, *Sant'* to *santo* and *Senz'* to *senza*, applied to the canonical lemma only, identically in Go and the producer (ADR 0186 §5). |
| Analysis updates | Raising the Italian identity raises Italian's Analysis pipeline identity only. An existing Italian Book analysed under an earlier identity is offered an Analysis update that carries the learner's Lemma corrections and Occurrence exclusions onto unchanged words (ADR 0107, ADR 0126); German, French and Greek Books are offered nothing. |
| Target anchoring | Every target in the committed corpus anchors on its written span through a persisted token or Multiword offset, including the ASCII and typographic apostrophe forms, the contraction splits and the elided articles. |
| Representative sentences | Italian Representative sentences are ranked by the Italian GDEX overlay: a finite verb carrying `Person` morphology counts as having a subject, and the sentence-initial deictic openers *questo*, *quello*, *lì* and *allora* count against a candidate. It was measured against the generic rubric on the corpus and on real Italian books before switching on; the reviewed result and its limits are in the [evidence report](../evidence/italian-sentence-quality-overlay.md). `GateVersion` rose to 4 for that change and is 7 since the Modern Greek and French overlays; German scoring is unchanged. |
| Idioms | *in bocca al lupo*, *per amor del cielo*, *essere d'accordo* and *voler dire* reach Study as Idiom candidates, and the 16 existing Italian matches still match. The dictionary derivation stores each headword word in its full form, so *far finta* and *fare finta* are one Idiom and an elision or contraction keeps its written form, while the matching words normalise the way the analysis tokenises text: *al* → *a il*, *d'accordo* → *d' accordo*. The ordered matcher stays, German and French headwords are unchanged, and Greek headwords take the Greek normalisation described under Greek vertical. |
| Provisioning and provenance | `it` joins the Compose default `MOUSEION_NLP_WARM_LANGUAGES`. The provisioner fetches the pinned Stanza 1.15.1 artifacts (`tokenize,mwt,pos,lemma,depparse,ner`, NER package `fbk`) at the pinned manifest and Hugging Face revision and verifies their sha256, failing fatally on a mismatch. Serving is offline, and the marker records the Italian package selection and checksums. |
| Failure isolation | A failed Italian startup check leaves `de`, `el` and `fr` ready, and stored Italian labels stay legible. |

### Proposed validations

The human runs these after implementation. They have not been measured yet and
are not CI checks. The clitic recovery and the Sentence quality overlay were
measured on bounded real-book samples, but there is no accuracy figure on the
learner's own books.

- **Dictionary coverage.** Derive the full pinned `it` index. Take the most
  frequent content lemmas from the analysis of 2–3 real Italian books in the
  human's own catalogue; these stay local and are never committed. At least 95%
  of the top 2,000 must have an English gloss row. Misses are triaged as
  isolated or systematic, not failed automatically.
- **Real-book card review.** Review 50 random prepared cards from one real
  Italian book. Each card is checked for a correct identity under canonical
  lemma grouping, an anchored target, a whole and unmodified sentence, a
  defensible Gloss and translation, and no wrong article, gender or IPA
  (omission is fine). The pass bar is at least 90% clean, with zero wrong
  articles and zero rewritten sentences.

### Accepted limitations

- **Analyzer model limits are recorded, not repaired.** The pinned model tags
  the common noun *monti* a person and PROPN, the main verb *volere* AUX, the
  quantifier *poca* and the adjective *pure* ADV, and the boat name *Speranza*
  NOUN, and it reads the conjunction *né* as ADV. The five content-word limits
  keep the reviewed reading in the corpus, so the identity is wrong even though
  the word is real. The focus particle *pure* is tagged ADV, the same tag a real
  adverb carries, so eligibility keeps it although the corpus reviews it as
  ineligible. *né* is a function word under either tag, so its vocabulary
  decision is unchanged. Each is an accepted-model-limit record with its reason
  in the corpus, not a regression.
- **The contraction table is closed.** A contraction outside it keeps the
  analyzer's analysis, and only the listed clitic clusters may stay as a
  Multiword split.
- **Clitic recovery is limited by the Study frequency table.** A clitic-on-verb
  form is recovered only when its host verb is in the committed Italian table,
  so a rare host keeps the analyzer's lemma. The form also keeps its written
  span instead of being segmented into verb and clitic tokens; forcing the
  analyzer's Multiword expander was measured and rejected because it false-split
  common forms and did not improve the identity
  ([evidence](../evidence/italian-clitic-mwt-forcing.md)).
- **Ambiguous clitic signatures keep the base verb.** Locative *ci* +
  *mettere* with an object (*ci metti il sale*), *la* + *prendere* with no
  reflexive clitic (*la prende*), locative *ci* + *volere* with an infinitive
  (*ci voglio andare*), *ci* + *stare* with a subject, object, locative or
  clause complement, *ci* + *entrare* with any non-*con* `obl`/`nmod`
  complement (*quando c'entrai la prima volta*), *sentire* + *la* with a bare
  infinitive (*me la sentivo rombare*), and first- or second-person *ci* +
  *volere* (*ci volevamo bene*) all keep the analyzer's base verb. A *con*
  oblique still recovers *entrarci* (*non c'entra con te*). *Esserci*,
  *andarsene* and *smetterla* keep *essere*, *andare* and *smettere*, including
  *c'è*, *me ne vado* and *smettila* (ADR 0186 §6). The corpus's *e lui ci sta*
  keeps *stare* because *ci* is `iobj` beside the subject.
- **A recovered Full lemma clears the Study frequency floor on its own form.**
  *sentirsela* is absent from the committed Italian table (which has only
  *sentirselo*), but the floor sums the lemma and the observed surface forms,
  and *sento* alone scores 5.12 against the 3.0 floor. The identity can
  therefore enter Study when the learner's text supplies such a form, like any
  other word.
- **An identity split starts the new word fresh.** When a procomplementare or
  *-si* headword splits an existing base-verb identity, the base verb keeps its
  progress and the Full lemma enters Study under the normal rules, including the
  floor. The raw lemma and source text are preserved, and only new analyses are
  affected.
- **A multiword headword is an Idiom, not a Full lemma.** It keeps the token's
  base-verb identity and is reached through the Dictionary index (ADR 0137), so
  it never becomes a Full lemma.
- **The lemma package stays `combined_nocharlm`.** The character-model variant
  fixed one hallucination and one clitic lemma but produced its own bad lemmas,
  for a marginal corpus score change and a larger checkpoint, so it was not
  adopted. The reviewed exception table covers the known cases; an invented
  lemma outside it stays out of Study through the frequency floor but still
  damages coverage
  ([evidence](../evidence/italian-lemma-package-charlm.md)).
- **The Sentence quality overlay inherits the German knock-out shape.** It
  rejects verbless fragments and can still prefer or lose a sentence whose
  finite verb hangs off the root clause; the measured losses are verbless
  exclamations and such parses
  ([evidence](../evidence/italian-sentence-quality-overlay.md)).
- **Idioms use the ordered matcher only.** German verb-anchored matching is not
  applied, because Italian headwords put the verb first, so a separated idiom
  in real prose stays unmatched until a measurement justifies the change.
- **An Analysis update carries the learner's decisions only onto unchanged
  tokens.** A Lemma correction or Occurrence exclusion on a word the repair
  re-tokenised is not carried onto the new tokens (ADR 0126).

The Italian contract adds no language enum, persistence table, migration or
Italian-specific workflow state. German remains covered by its existing
analysis, selection, coverage, display, and export regressions; language
columns and identities are general text values, so Italian required no database
migration.

### Licence and provenance

Italian artifacts are downloaded at deployment time and never baked into the
image or redistributed. Stanza is Apache-2.0. The `it` package is trained on UD
Italian treebanks whose notices are non-commercial: ISDT (CC BY-NC-SA 3.0), VIT
(CC BY-NC-SA 3.0) and PoSTWITA (CC BY-NC-SA 4.0), with TWITTIRO under CC BY-SA
4.0. The Italian `fbk` NER package was licensed to Stanza from FBK and trained
on KIND, whose public release is CC BY-NC 4.0 or, for the De Gasperi writings,
CC BY-NC-SA 4.0. The conll17 embeddings under `pos` and `depparse` are
CC BY-NC-SA 4.0, as they are for every warmed language. The dictionary index is
derived from English Wiktionary through Wiktextract/Kaikki; Wiktionary text is
available under CC BY-SA 4.0 or GFDL with attribution, and the extractor's MIT
licence does not cover the content. Italian support is assessed for personal
self-hosted use only under
[ADR 0111](../adr/0111-third-party-licence-posture.md); no third-party licence
question is declared resolved, and redistribution and public or commercial
hosting are unsupported. [Third-party data](../third-party-data.md) records the
per-layer evidence.

## Greek vertical

Modern Greek (`el`, display name **Greek**) follows the same learner loop.
[#3926](https://github.com/justin-hayes/mouseion/issues/3926) landed the
analysis repairs that bring it to the German standard, and
[ADR 0188](../adr/0188-modern-greek-vocabulary-identity.md) records its
vocabulary-identity policy. This section is the acceptance contract.

### Proof tiers

1. **Deterministic Greek regression fixture, in default CI.** It proves the
   learner loop without a live model or database:
   1. capability discovery exposes a Greek pipeline whose startup check passed as **Greek**;
   2. a pushed or added Greek Book is admitted from capability identity, without
      an application language allowlist;
   3. chosen Greek Books derive Greek as a study language and can be selected as
      the active study-language context;
   4. the normalized corpus preserves accents, capitalization, final sigma,
      `στο`/`στην` Multiword-token expansion, noun gender, inflected verbs and
      dependency heads;
   5. selection and coverage, including the 95/97/99 threshold insights,
      aggregate the shared Greek canonical lemma identity while keeping Study
      vocabulary owner- and language-scoped;
   6. the prepared deck uses `Mouseion::el::<book title>` and the `lang::el`
      tag, and stays separate from Study vocabulary; dictionary articles,
      glosses, plurals, IPA and a verb's aorist (with its passive aorist when the
      dictionary records one) render through the frozen card contract.
2. **Deterministic Go companion, in default CI.**
   `TestGreekGoldenCompanion` in `internal/sentencequality` reads the committed
   corpus and the generated `greek_golden_go_inputs.json` and asserts every
   target's eligibility and learner-visible headword display over its reviewed
   lemma and UPOS, Go/Python canonical parity, the boundary rule over every
   reviewed sentence, the reviewed Idiom candidates, and the Greek GDEX
   overlay's accept/reject and deictic outcomes. It needs no model or database,
   so the Go path cannot drift from the corpus.
3. **Pinned-model golden check, opt-in.** This is the recorded Greek release
   gate, run outside default CI. The committed corpus is
   `nlp/tests/testdata/greek_golden_corpus.json`: the #3926 probe's 90 reviewed
   sentences in 12 categories (114 sentences, 1,448 tokens, 44 Multiword tokens
   and 711 targets), with the probe's corpus fixes applied (*πού*, *πώς*,
   *πότε*, *πριν* and *ως* are vocabulary; *γονείς* → *γονέας*,
   *αργότερα* → *αργά* and *μορφωμένο* → *μορφώνω*; months and feasts are
   PROPN). The #3927 decisions record *Χάθηκα* as *χάνομαι* and
   *δυσκολεύτηκε* as *δυσκολεύομαι*. Each target
   records its surface, expected canonical lemma, UPOS, vocabulary decision and
   document-absolute span. The check replays the corpus through the exact pinned
   Stanza 1.15.1 Greek pipeline (`tokenize`/`mwt` package `gdt`,
   `pos`/`lemma` package `gdt_nocharlm`, `depparse` package `gdt_greek-bert`,
   model version `stanza-1.15.0-gdt-accurate`) and asserts the reviewed
   sentence boundaries, tokens and document-absolute spans, Multiword tokens,
   every target's lemma and UPOS, the lemma and UPOS of reviewed tokens, and
   the parse fields GDEX reads on the sentences whose parse is evidence. An
   allowlist carries only accepted model limits, each with a reason; a record
   whose invariant starts passing fails the check. No target is marked
   `pending_policy`: the #3927 identity decisions are recorded as their reviewed
   expectations. Run it with
   `MOUSEION_TEST_STANZA_RESOURCES_DIR=<provisioned dir> make greek-golden`;
   `make test` skips it, so default CI never needs the models. The
   [operations guide](../operations.md) has the provisioning steps.
4. **Frozen enrichment review cases, opt-in.** `gloss-review-v4` adds five
   Greek cases (two formal doublets and three opaque mediopassives); the first
   Greek Gloss baseline is 5/5 on the case set
   ([report](../reviews/contextual-gloss-v22-greek-2026-12-13.md)).
   `idiom-review-v6` adds six Greek cases (four clitic idioms and two
   literal-use controls); the first Greek Idiom baseline confirms 4/4 positives
   and omits 2/2 controls as `literal_use`
   ([report](../reviews/idiom-review-v6-greek-2026-12-13.md)). The reports are
   drafted and await operator confirmation. The *τι να σου πω* control is the
   guard for a confirmed matcher-level false positive that stays latent because
   the reviewed list carries no such entry. These are measurements, not
   default-CI checks.

### Identity contract

Modern Greek follows
[ADR 0188](../adr/0188-modern-greek-vocabulary-identity.md). The profile may
rewrite lemmas (§2), and the producer does so only from committed,
dictionary-derived or reviewed artifacts. Tagging-input normalisation runs
before tagging, then the abbreviation, ordinal and ano-teleia repairs, the
enclitic-accent rule, the form table, the participle list, the reviewed
exception table and the mediopassive recovery, before canonicalization folds
the doublet table. Only the canonical lemma and UPOS change; the raw lemma and
the source text are never rewritten.

- **Mediopassive Full lemmas (§1).** An opaque mediopassive with its own
  dictionary senses takes its *-ομαι* headword from a closed, reviewed list
  (*βρίσκομαι*, *χάνομαι*, *παντρεύομαι*, *δυσκολεύομαι*, *χαίρομαι*),
  recovered when the token's canonical lemma is the listed active and its
  surface has mediopassive morphology (`Voice=Pass` or a mediopassive ending,
  because some forms are tagged active). A compositional passive keeps the
  active verb (*γράφτηκε* → *γράφω*, *πλύθηκα* → *πλένω*) and a deponent is a
  lemma fix (*φοβάμαι*). *λυπούμαι* and *φοβούμαι* reach *λυπάμαι* and
  *φοβάμαι* through the doublet table.
- **Doublet table (§3).** A closed, dictionary-derived table folds a formal or
  variant headword to the dictionary's main headword in the canonical lemma
  only (*μιλώ* → *μιλάω*, *λέγω* → *λέω*, *χτες* → *χθες*, *φοβούμαι* →
  *φοβάμαι*, *γονιός* → *γονέας*). It is applied identically in Go and the
  producer, the canonicalization parity test pins the two sides together, and a
  true diglossic pair with its own senses (*ύδωρ*/*νερό*) stays separate.
- **Lexicalised participles (§4).** A closed, dictionary-derived list of
  *-μένος* headwords with their own senses gives those tokens the participle
  headword as canonical lemma with the UPOS kept (*κουρασμένος* →
  *κουρασμένοσ*, *αγαπημένος* → *αγαπημένοσ*, *παντρεμένος* →
  *παντρεμένοσ*, *χαμένος* → *χαμένοσ*); a participle the dictionary lists only
  as a verb form (*μορφωμένο*) stays with the verb.
- **Weak-pronoun clitic Idioms (§5).** Greek clitic idioms are Idioms from the
  reviewed list (*μου τη δίνει*, *την πατάω*, *τα φτιάχνω*, *τα καταφέρνω*,
  *κάνω πλάκα*, *παίρνω τα βουνά*). Their tokens keep their own identity, and a
  weak-pronoun word class in a headword lets a person-fixed indirect-object
  clitic (*μου*) match any person (*σου*, *του*, *της*, *μας*, *σας*, *τους*),
  while object clitics (*τη*, *τα*) stay literal. Idiom changes need no Analysis
  update. The idioms are matched, counted and reviewed in this change, but Greek
  Study idiom cards stay gated off: they wait for a Book sample and the
  operator's approval of the drafted `idiom-review-v6` report. The *τι να σου
  πω* control stays omitted and unmatched because it is not a reviewed entry.
- **Tagging-input normalisation (§6).** Before tagging, polytonic folds to
  monotonic and all-caps runs fold to lowercase, code point for code point so
  every source offset survives; the accent is restored only when the dictionary
  maps the bare key to exactly one accented headword form, so an ambiguous key
  (*ΠΟΤΕ*, *ΠΟΥ*) is left to the tagger, and an atonic function word takes the
  dictionary's unaccented spelling (*τὸ* → *το*). A lone all-caps word in
  mixed-case prose is read as an acronym (*ΗΠΑ*, *ΝΑΤΟ*) and left as printed.
  Surfaces and source text come from the original, so cards show the sentence
  exactly as printed.
- **Accepted identities and limits (§7).** *πού*, *πώς* and *πότε* are
  vocabulary; months and feasts are PROPN; a nominalised neuter takes the
  adjective's identity (*το καλό* is ADJ *καλός*); Greek has no NER, so a name
  tagged NOUN merges into its common homograph.

Study state stays with its identity (ADR 0154); an identity split starts the
new word under the normal rules, including the Study frequency floor
(ADR 0160).

### Acceptance checks

| Area | Check |
|---|---|
| Headword display | Every learner-facing headword restores a word-final ς from the folded vocabulary key, so Study, discards, reports, the forms line, sentence study and concordance show *δάσκαλος* and *πώς*, never *δάσκαλοσ* or *πώσ*. Medial σ is never changed, and the stored identity keeps the folded σ, so there is no normalization version change. |
| Sentence boundaries | A Greek question ending in `;` (U+003B) or the Greek question mark (U+037E) is complete, as Ancient Greek already accepts; the ano teleia stays non-terminal and the capitalised-start rule is unchanged. |
| Ano-teleia split | A trailing ano teleia (U+0387, or its canonical U+00B7 twin) no longer hides the word it follows: the tokenizer post-processor splits the word and its attached ano teleia before tagging, so the word is analysed and lemmatised as a word and the punctuation is its own PUNCT token with unchanged offsets and source text. Only the token the split produced is retagged PUNCT when the tagger would call it SCONJ, ADV or NOUN; one the tokenizer already emitted separately keeps its analysis. A middle dot inside a word stays put, and an abbreviation's full stop is untouched. The split's precision on a local Modern Greek novel is recorded in the [evidence report](../evidence/greek-ano-teleia-split.md). |
| Sentence repairs | A Greek sentence stays one representative sentence across the tokenizer's cuts: an ano-teleia continuation (*Η θάλασσα ήταν άγρια· κανείς δεν κολύμπησε.*), a dialogue question or exclamation followed by a lower-case attribution (*— Θα έρθεις μαζί μας; ρώτησε η Ελένη.*), a quoted sentence introduced by a colon with its orphan closing guillemet (*Μετά μου είπε: «Μην ανησυχείς, θα τα πούμε αύριο.»*), and an abbreviation followed by a lower-case word (*Ο Ο.Η.Ε., η Ε.Ε. κ.ά. ανακοίνωσαν νέα μέτρα…*) each merge at the tokenizer boundary; a question followed by a capital still ends the sentence, and plain prose is unchanged. Only sentence boundaries change, and the French and Italian dialogue and abbreviation repairs are unchanged. |
| Abbreviations | The reviewed abbreviations *π.χ.*, *κτλ.*, *κ.*, *δηλ.*, *αι.*, *π.Χ.*, *μ.Χ.*, *π.μ.*, *μ.μ.*, *κ.λπ.*, *κ.τ.λ.*, *βλ.*, *σελ.*, *τηλ.*, *οδ.*, *αρ.*, *Ο.Η.Ε.*, *Ε.Ε.* and *κ.ά.* are never vocabulary: the producer retags a listed abbreviation `X` when the analyzer marks it `Abbr=Yes` or writes it with its full stop, whether the stop stays on the token's raw lemma or span or arrives as the next token (as with *κτλ.*). The list trades recall for safety: an unlisted abbreviation keeps its analysis, and a listed short stem (*αρ*, *οδ*) that is also an ordinary word is retagged when it carries the abbreviations' full stop. An all-capital word, an ordinary sentence-final word, and *κα* written without the stop keep their analysis; *κα* as the title abbreviation is an accepted model limit. Eligibility sees only lemma and UPOS, so `X` is excluded. |
| Ordinals | A written ordinal is retagged NUM, so it never becomes vocabulary: a digit with a Greek ordinal suffix (*5ος*, *1η*, *20ό*) and a keraia numeral of one to three letters (*Αʹ*, *Βʹ*, *Γ΄*) keep their raw lemma and stop counting as new words or coverage, while a spelled-out ordinal (*πρώτος*) and a word ending in an acute accent or apostrophe are unchanged. |
| Function words | The closed-list function words *δε*, *μα* and *καν* as ADV never become vocabulary: they are excluded from Study new words and coverage and added to the Greek context stopwords through the same domain list as French negation (ADR 0102), the Ancient Greek and Latin words (ADR 0140) and the eligibility rule (ADR 0180). *πού*, *πώς*, *πότε*, *πριν* and *ως* stay eligible as interrogative adverbs, a content-word homograph tagged NOUN, VERB or ADJ stays eligible, and every other language is unchanged. |
| Latin script | For Greek, a lemma written in Latin script is not admissible, following the Latin script check in the admissibility rule, so *email* stays in the text but never becomes a Greek identity, card or Recurring vocabulary. A Greek-script loanword (*ίντερνετ*) stays admissible, and a diaeresis and final sigma pass. Other languages are unchanged. |
| Idioms | Idioms whose headword spells an articulated preposition (*στο κάτω κάτω*), an elision (*σχωρέσ' την*) or a comma (*άκουσον, άκουσον*, *ό,τι*) reach Study as Idiom candidates: the dictionary derivation normalises each headword word the way the analysis tokenises text — *στο* → *σε το*, *στη* → *σε τη*, *στην* → *σε την*, *στον* → *σε τον*, *στα* → *σε τα*, *στους* → *σε τους* and *στις* → *σε τις*; an elision keeps the one word the analyzer emits, folding its typographic apostrophe to the ASCII one; and every comma in a headword word is dropped. The source headword stays the display form, the ordered matcher stays, every other language's idiom headwords are unchanged, and no Analysis update is needed because matching runs over the persisted analysis and the counts rebuild on the idiom index version. |
| Lemma repair | A lemma the analyzer invented or left as an inflected form is repaired from the committed, dictionary-derived form-to-headword table (`nlp/greek_lemma_repair.json`), which maps a form only to a headword of the same UPOS: *είδα* becomes *βλέπω* and *βιβλία* becomes *βιβλίο*, a compositional passive follows its active verb (*πλύθηκα* → *πλένω*, *ντύθηκα* → *ντύνω*) while a deponent keeps its *-ομαι* headword (*φοβάμαι*), and a lemma the dictionary gives an ordinary sense keeps its identity. Diminutives and augmentatives (*σπιτάκι*, *κοριτσάκι*) stay their own words, and a nominalised masculine plural (*φτωχοί*, "the poor") is never a target, so *φτωχούς* keeps the adjective *φτωχός* (ADR 0188 §7); the table also records the headword evidence, so the NLP service needs no dictionary at analysis time. The generator derives it from the Dictionary index's form-of and alt-of senses (`nlp/scripts/derive_greek_lemma_repair.py`, with `--check` reproducing the committed bytes), every record is validated on load, and a malformed, duplicate or non-headword record is rejected. Only the canonical lemma changes, never the UPOS: a token the analyzer tags with another part of speech is left to the reviewed lemma-exception table, and the raw lemma and the source text are never rewritten. The repair's precision on a local Modern Greek novel is in the [evidence report](../evidence/greek-lemma-repair-precision.md). |
| Enclitic accent | A proparoxytone followed by an enclitic no longer keeps the second accent in its lemma: when a lemma carries two acute accents, the last one is dropped, so *το αυτοκίνητό μου* gives *αυτοκίνητο* and *ο δάσκαλός μας* gives *δάσκαλοσ*, and the word no longer splits into a second identity. The de-accented surface is then looked up in the committed dictionary form table where the table has it, so a gerund tagged VERB recovers its verb (*ακούγοντάς* → *ακούω*); where the table has no row, only the accent goes, and the reviewed lemma-exception table repairs the forms the table cannot see. A one-accent word and a word with a diaeresis are unchanged, an accent-distinct pair (*πού*/*που*, *πώς*/*πως*) keeps its identity, and only the canonical lemma and the UPOS change while the raw lemma and the source text are never rewritten. |
| Lemma exceptions | A reviewed, committed Greek lemma-exception table (`nlp/greek_lemma_exceptions.json`) overrides what the dictionary-derived form table cannot see: wrong real headwords (*ήπιε* → *πίνω*, *κάθεται* → *κάθομαι*, *βρέχει* → *βρέχω*, *απόψε* as ADV), elided or aphaeretic forms (*'ρθω* → *έρχομαι*, *'πα* → *λέω*, *'χω* → *έχω*, *'ναι* → *είμαι*, *φέρ'* → *φέρνω*, *μ'* → *εγώ*), the de-accented gerund *λέγοντάς* → *λέω* VERB, and a token tagged with the wrong part of speech, which the same-UPOS form table never changes (*Φαίνεσαι* AUX → *φαίνομαι* VERB, *ήσυχο* NOUN → *ήσυχος* ADJ, *ίντερνετ* ADJ → NOUN, *μωρέ* VERB → INTJ). Each record is keyed by the surface, the analyzer's UPOS and its exact morphology, so a homograph with another morphology or UPOS keeps its analysis. It applies after the form table and before canonicalization, and a reviewed exception supersedes the form table for the same token; only the canonical lemma and the UPOS change, and the raw lemma and source text are never rewritten. Every target is a Dictionary index headword, checked when the table is reviewed because the producer has no dictionary at analysis time, and every record is validated on load, so a malformed, out-of-set or duplicate record is rejected. |
| Representative sentences | Representative sentences are ranked by the Greek GDEX overlay: a finite verb carrying `Person` morphology counts as having a subject, because Greek drops its subject pronouns and voice is never read; the weak object clitics never count as deixis, while a strong personal pronoun, the space and time adverbs *εδώ*, *εκεί*, *τότε*, *σήμερα*, *χθες* and *αύριο*, and the sentence-initial demonstratives *αυτός*, *αυτή* and *αυτό* do. It was measured against the generic rubric on the corpus and on real Greek books before switching on; the reviewed result and its limits are in the [evidence report](../evidence/greek-sentence-quality-overlay.md). `GateVersion` rose to 6 because acceptance and ranking changed, and is 7 since the French overlay; German and Italian scoring is unchanged. |
| Verb forms | A Greek verb card shows the aorist, and the passive aorist where the dictionary records one, derived only from tagged dictionary forms in the shared index. A verb the dictionary records no aorist for keeps a card without one; nothing is invented. |
| Analysis update | The producer's Greek normalization version is 16, so existing Greek Books are offered an Analysis update; German (17), Italian (14) and French (11) Books are offered one when analysed under an earlier version. The update carries the learner's Lemma corrections and Occurrence exclusions on unchanged words (ADR 0126). |
| Offline serving | The model process runs with Hugging Face offline mode on: `mouseion_nlp.model_process` imports `mouseion_nlp.offline` before Stanza, which sets `HF_HUB_OFFLINE=1` and `TRANSFORMERS_OFFLINE=1`, overriding an explicit opt-out; the parent `mouseion_nlp.server` imports no models. Provisioning imports `mouseion_nlp.languages` and keeps network access; tests assert both. Serving therefore loads only the models `nlp-init` provisioned, honouring ADR 0073's no-egress promise. |
| Package selection | The running configuration is `tokenize: gdt`, `mwt: gdt`, `pos: gdt_nocharlm`, `lemma: gdt_nocharlm`, `depparse: gdt_greek-bert` (`nlp/src/mouseion_nlp/model_config.py`). ADR 0073's package block records `pos = gdt_nocharlm` as Stanza's `default_accurate`; that is inaccurate, because the pinned manifest's accurate default for POS is `gdt_greek-bert`. The #3942 measurement compared them on the corpus: POS `gdt_greek-bert` with lemma `gdt_nocharlm` moves UPOS matches from 620 to 626 (+0.8 pp) and lemma matches from 549 to 554 (+0.7 pp), below the report's 1 pp bar, and lemma `gud_nocharlm` moves lemma matches from 549 to 494 (−7.7 pp). The measurement therefore keeps `pos: gdt_nocharlm` and `lemma: gdt_nocharlm`, and this contract corrects ADR 0073's description while keeping its package decision ([evidence](../evidence/greek-package-measurement.md)). |
| Failure isolation | A failed Greek startup check leaves the other configured languages ready, and stored Greek labels stay legible. |

### Proposed validations

The human runs these after implementation. They have not been measured yet and
are not CI checks; the probe's bounded results and the repair precision reports
on a local novel are the only measurements so far.

- **Dictionary coverage.** Derive the full pinned Greek index. Take the most
  frequent content lemmas from the analysis of 2–3 real Modern Greek books in
  the human's own catalogue; these stay local and are never committed. At least
  95% of the top 2,000 must have an English gloss row. Misses are triaged as
  isolated or systematic, not failed automatically.
- **Real-book card review.** Review 50 random prepared cards from one real
  Greek book. Each card is checked for a correct identity under the repaired
  lemma, an anchored target, a whole and unmodified sentence, a defensible Gloss
  and translation, and no wrong article, gender or IPA (omission is fine). The
  pass bar is at least 90% clean, with zero wrong articles and zero rewritten
  sentences.

### Accepted limitations

- **There is no Greek Named-entity recogniser.** The pinned Stanza resources
  carry no Greek NER package. A capitalised name tagged NOUN therefore merges
  into its common homograph (*Νίκη*/*νίκη*, *Ελπίδα*/*ελπίδα*, *Ζωή*/*ζωή*),
  and the month *Μαΐου* is tagged a common noun. The corpus reviews those tokens
  PROPN and not vocabulary and records the mismatch as accepted model limits;
  ADR 0188 §7 records the limit.
- **Tagging-input normalisation leaves four pinned-model misses.** Polytonic
  and all-capital input is normalised before tagging (ADR 0188 §6), but an
  ambiguous all-caps key (*ΚΑΝΕΙΣ*, *ΠΟΥ*) is deliberately left unaccented and
  keeps the tagger's reading (the verb *κάνω* for *ΚΑΝΕΙΣ*, the conjunction
  *που* for *ΠΟΥ*), the contextual pronoun *τὸ* keeps the tagger's lemma *εγώ*
  where the corpus reviews *αυτός*, and the modal *ΘΑ* is tagged AUX against
  the reviewed PART. The corpus reviews the intended reading and records these
  as accepted model limits; no rule in this spec retags a function word.
- **Katharevousa forms outside the Dictionary index are not repaired.**
  Normalisation folds polytonic input to monotonic before tagging, but a form
  the index does not carry keeps the analyzer's reading (*εν πάση περιπτώσει*
  keeps *πάση* as ADJ *πας*).
- **A nominalised neuter takes the adjective's identity.** *το καλό* keeps ADJ
  *καλός* rather than becoming a separate noun, and no NOUN identity is given
  to a nominalised neuter (ADR 0188 §7).
- **The repair tables are closed.** An invented lemma outside the committed
  form table and reviewed exception table keeps the analyzer's identity; the
  lemma-repair precision report records the measured rows.
- **The lexical verb *έχω* is tagged AUX and is not counted.** The pinned model
  tags a lexical *έχει* AUX, which the eligibility rule treats as a function
  word, so the occurrence is not vocabulary even though the corpus reviews it
  VERB. The lemma is already *έχω*, and lexical AUX tagging is out of scope.
- **The copula *είμαι* is tagged VERB, not AUX.** The Dictionary lists *είμαι*
  as VERB, so the form table repairs *ήμουν* to *είμαι* VERB; the corpus
  reviews AUX, which no form-table repair or reviewed exception can derive from
  the Dictionary. In production the copula is therefore counted under *είμαι*
  VERB, while the corpus records the reviewed AUX as an accepted model limit.
- **A multiword headword is an Idiom, not a Full lemma.** It keeps the token's
  base-verb identity and is reached through the Dictionary index (ADR 0137).
- **`ενδιαφερόμενος` is absent from the Dictionary index.** The closed
  participle list cannot give the token its reviewed headword, so it keeps the
  analyzer's identity; the corpus records the reviewed label as an accepted
  dictionary limit.
- **Three listed participles have no frequency-table form key.**
  *αποκλεισμένοσ*, *καμωμένοσ* and *στενοχωρημένοσ* are recovered as their
  participle headword, but `internal/domain/studyfrequency/el.txt` holds no
  form of them, so the Study frequency floor keeps them out of Study
  (ADR 0160). The table is not regenerated for them.
- **The *τι να σου πω* false positive stays latent.** The matcher would pair
  *τι*, *να*, *σου* and *πω* across *έχω* if the reviewed list carried *τι να
  σου πω*; it does not, so no card reaches a learner. The `idiom-review-v6`
  control is the guard.
- **A verb the dictionary records no aorist for shows no aorist line**, and no
  value is invented.
- **An Analysis update carries the learner's decisions only onto unchanged
  tokens.** A Lemma correction or Occurrence exclusion on a word the repair
  re-tokenised is not carried onto the new tokens (ADR 0126).

The Greek contract adds no language enum, persistence table, migration or
Greek-specific workflow state.

### Licence and provenance

Greek artifacts are downloaded at deployment time and never baked into the
image or redistributed. Stanza is Apache-2.0, GreekBERT is MIT, and the UD
Greek-GDT data used by the Stanza package is CC BY-NC-SA 3.0. The `conll17`
embeddings the lemma package depends on are CC BY-NC-SA 4.0, as they are for
every warmed language. The dictionary index is derived from English Wiktionary
through Wiktextract/Kaikki; Wiktionary text is available under CC BY-SA 4.0 or
GFDL with attribution, and the extractor's MIT licence does not cover the
content. Greek support is assessed for personal self-hosted use only under
[ADR 0111](../adr/0111-third-party-licence-posture.md); no third-party licence
question is declared resolved, and redistribution and public or commercial
hosting are unsupported. [Third-party data](../third-party-data.md) records the
per-layer evidence.

## French vertical

French (`fr`, display name **French**) follows the same learner loop.
[ADR 0102](../adr/0102-french-language-support.md) records its decisions, and
[#2156](https://github.com/justin-hayes/mouseion/issues/2156) tracks the
implementation. French is provisioned by the standard deployment and guarded by
the opt-in pinned-model golden check below. This section is the acceptance
contract.

### Proof tiers

1. **Deterministic French regression fixture, in default CI.** It proves the
   full product loop without a live model or database:
   1. capability discovery exposes a French pipeline whose startup check passed as **French**;
   2. a pushed French Book is admitted from capability identity,
      without an application language allowlist;
   3. chosen French Books derive French as a study language, which can be the
      active study-language context;
   4. the normalized corpus preserves accents, elision, contractions, clitics,
      morphology and dependency heads;
   5. selection and coverage, including the 95/97/99 threshold insights, use the
      base-lemma identity, with owner- and language-scoped Known, Reserved and
      Generated vocabulary;
   6. the prepared deck becomes an APKG in `Mouseion::fr::<book title>` with the
      `lang::fr` tag, and stays separate from Known vocabulary.
2. **Pinned-model golden check, opt-in.** This is the recorded French release
   gate, run outside default CI. The committed corpus is
   `nlp/tests/testdata/french_golden_corpus.json`, in two sections: the
   47-string anchoring corpus (the #2152 probe's 17 approved inputs, 5
   typographic-apostrophe copies and 25 extended inputs, the last five covering
   the ADR 0102 dialogue repairs) and the #3898 learner-outcome corpus (90
   strings, 552 targets). The check replays both through the exact pinned
   Stanza 1.15.1 runtime and `stanza-1.15.0-fr-combined` package and compares
   the reviewed sentence boundaries, tokens, canonical lemmas, parts of speech,
   dependency relations and heads, Multiword tokens, Named entities, target
   lemmas and UPOS, and the production Idiom headword normalisation. Every
   anchoring-section target keeps its reviewed span and anchor (116/116, 19 of
   which only the persisted-token anchor reaches). An allowlist carries only
   accepted model limits, each with a reason; a record whose invariant starts
   passing fails the check. No French target remains marked `pending_policy`: the
   #3899 identity decisions are recorded as their reviewed expectations. Run it
   with
   `MOUSEION_TEST_STANZA_RESOURCES_DIR=<provisioned dir> make
   french-golden`; the [operations guide](../operations.md) has the provisioning
   steps. `make test` skips it, so default CI never needs the models. The
   deterministic companion in `internal/sentencequality` checks eligibility,
   canonical parity, anchoring and the pinned Sentence-quality outcome over the
   same file in default CI, so the Go implementation and the corpus cannot
   drift.

### Acceptance checks

| Area | Check |
|---|---|
| Target anchoring | 116/116 eligible corpus targets are anchored, in both ASCII and curly apostrophe forms and before inversion hyphens, with byte-identical persisted sentences. Targets the existing word-bounded matcher misses are anchored on persisted token offsets, for every language. An Italian `L'uomo` elision regression is added, and German and Greek match results are unchanged. |
| Sentence boundaries | Each of these persists as one complete sentence: a sentence closed by `»` followed by an ordinary space, U+202F, a paragraph break or more text in the same paragraph; `« Tu viens ? » demanda-t-il.`; dialogue led by an em dash `—`, an en dash `–` or a horizontal bar `―` (including `– Tu viens ? demanda-t-il.` and a dash followed by a no-break space); a lone opening `«` followed by an ordinary space, U+00A0 or U+202F joins the sentence it opens, and a quotation spanning several sentences keeps `«` on its first sentence while later sentences are unchanged. A sentence the tokenizer cuts after a semicolon rejoins its lower-case continuation (`… trop vite ; je l'ai cru aussi.`); a semicolon followed by a capitalised start, or a paragraph-final semicolon, stays split. Plain-prose counts are unchanged on the corpus otherwise. German `„…“` and Italian segmentation do not regress. |
| Representative sentences | Dialogue sentences are eligible representative sentences: a dialogue dash followed by an ordinary space, U+00A0 or U+202F and a capitalised, numeric or quoted start passes the sentence-quality boundary rule. A card shows such a sentence verbatim, including its leading dash, with the target anchored. Sentences ending in `…`, or in terminal punctuation followed by `»`, `”`, `"` or `’`, are also eligible. A French GDEX overlay applies the German finite-verb-and-subject knock-out with the subject relations French emits — `nsubj` and its subtypes, `csubj` and its subtypes, and the impersonal `expl:subj` (*il y a*, *il faut*) — and penalises the deictic openers *ceci*, *cela*, *ça*, *ici*, *là* and *alors* at a sentence's start. No pro-drop rule is needed, because French writes its subjects. The [overlay measurement](../evidence/french-sentence-quality-overlay.md) records the acceptance and ranking decision. |
| Eligibility | ADV `ne`/`n'` (lemma *ne*), ADV `pas`, the answer *non*, literary *point* (*je n'en veux point*) and restrictive *que* (*ne… que*) are excluded from French vocabulary and coverage and added to the French context stopwords. A negative *plus* (*ne…plus*, *plus jamais*, *non plus*) that Stanza marks `Polarity=Neg` is retagged PART and excluded; comparative and quantitative *plus* (*plus étroit*, *plus d'un million*), which carry no polarity, and *guère* and *jamais*, which do, stay eligible. NOUN *pas*, NOUN *point*, `près`, `là` and `où` stay eligible. A written ordinal — digits or a Roman numeral with an ordinal suffix, as in *XIXe* and *2e* — is tagged NUM and never counts as vocabulary, while a spelled-out ordinal such as *deuxième* stays an adjective. *Voilà* and *voici* stay vocabulary, and the answer *si* stays a subordinating conjunction. |
| Study frequency | The domain, not the table generator, scores a hyphenated word the table does not hold from its parts' combined wordfreq frequency (`1/f = Σ 1/fᵢ`), so *grand-mère*, *après-midi*, *arc-en-ciel* and *peut-être* clear the Study frequency floor and can be offered (ADR 0160). A part the table does not hold contributes nothing, and a form the table does hold is used unchanged; unhyphenated words are unaffected. The rule is generic, so German *U-Bahn* and every other language get it too. |
| Canonical identity | A dedicated French profile: NFC + casefold, accents preserved (`où`≠`ou`, `sûr`≠`sur`), U+2019 → U+0027 in the canonical lemma only, so `aujourd'hui` and `aujourd’hui` are one identity. From version 11 a closed, reviewed table folds 1990 rectified and œ/oe spellings to the dictionary's main headword in the canonical lemma only (*évènement* → *événement*, *ognon* → *oignon*, *coeur* → *cœur*, *nénuphar* → *nénufar* because the dictionary lists the reformed spelling as main), with no generic `oe` → `œ` fold (*coexister*, *moelle*), and the raw lemma and source text keep the printed spelling. It is applied identically in the producer, the dictionary derivation, Go lookup and the canonicalization registry. Source text is never rewritten. Accent restoration for all-caps text (*ETAT* → *état*) is deferred, so an all-caps *ETAT* keeps lemma *etat*. The version-11 spelling table offers existing French Books an Analysis update that the learner confirms, carrying their Lemma corrections and Occurrence exclusions onto unchanged words (ADR 0187 §7, ADR 0107, ADR 0126). |
| Compound identity | When the analyzer splits a French compound at a hyphen or an internal apostrophe with no space, the two pieces are rejoined if the joined written form is a committed French Dictionary headword: *rendez-vous* and *presqu'île* become one NOUN, and the canonical lemma is the dictionary's current headword (*entr'ouvrit* → *entrouvrir*). Elided function words (*l'*, *d'*, *qu'*, *jusqu'*) never merge, and a joined form the dictionary does not hold stays split. The headword guard is shared with the hyphenated-imperative split. |
| Hyphenated imperatives | A hyphenated imperative cluster the analyzer leaves as one token is split into its verb and clitic words when a closed clitic-suffix chain (*-moi*, *-toi*, *-le*, *-la*, *-les*, *-lui*, *-leur*, *-nous*, *-vous*, *-y*, *-en*, *-t'en*, *-m'en*, chained) ends it: *Donne-le-moi* → *donner* VERB + *le* / *moi* PRON, *Attends-moi* → *attendre*, *Vas-y* → *aller* + *y*, *Prends-en* → *prendre* + *en*. The verb is accepted only when its infinitive is in the French Study frequency table, and a noun-class dictionary headword (*rendez-vous*, *chez-soi*) is never split; a headword the dictionary lists as a verb plus clitic (*excusez-moi*) is a verb phrase, not a compound, and is split. The verb keeps the analyzer's morphology, and *nous*/*vous* take `nsubj` in a finite inversion (*êtes-vous*) but `obj` in an imperative (*tenez-vous*). Forms the analyzer already splits (*Va-t'en*, *allez-y*, *A-t-elle*) are unchanged, and the [precision report](../evidence/french-imperative-split-precision.md) records the reviewed rows. |
| Lemma identity | A reviewed, committed exception table (`nlp/french_lemma_exceptions.json`), keyed by surface, UPOS and morphology, overrides known analyzer lemma errors on correctly tokenized words: participle *tue* → *taire*, *crû* → *croître*, *fous* → *foutre*, *fiche* → *ficher*, *paissaient* → *paître*, *prud'hommes* → *prud'homme*, *clous* → *clou*, and *faire semblant* → NOUN *semblant*. The *semblant* record carries a head guard: it applies only when the token's head is *faire* with an *obj* or *xcomp* relation, so a participle or gerund of *sembler* outside that construction keeps its analysis. The table applies after the other French repairs and before canonicalization; every target is in the French Study frequency table, and *tué* (from *tuer*) and *cru* (from *croire*) keep their analyzer lemmas. |
| Pronominal identity | Pronominal and plain uses share the base verb: `je me lave` counts as *laver*, and a word in study as *aller* covers `s'en aller`. An opaque pronominal verb with its own multiword headword is reached as an Idiom while the token keeps that base-verb identity, and a meaning listed only as a reflexive sense under the base verb stays on it. Contraction components never become content-word identities. |
| Idioms | The dictionary derivation normalises each French idiom headword word the way the analysis tokenises text, so *coup d'œil*, *s'il te plaît*, *pour l'instant*, *au fur et à mesure*, *d'accord*, *s'en prendre à*, *s'en sortir*, *s'y connaître* and *s'en aller* match as Idiom candidates and the 14 idioms the probe already matched still match. Elisions split (*s'en* → *s'* *en*, *d'œil* → *d'* *œil*) and contractions expand (*au* → *à le*, *du* → *de le*, *des* → *de les*, *aux* → *à les*) through one function shared with the Italian normalisation. In a headword, a standalone `se`/`s'` is a required reflexive word class: it matches any reflexive clitic surface (*me*, *te*, *se*, *nous*, *vous*, *m'*, *t'*, *s'*) attached to the Idiom's verb, in every person and tense, so *je m'en prends* matches *s'en prendre à* and *nous nous en sortirons* matches *s'en sortir*. Unlike the German `sich` placeholder it must be present, so *se rendre compte* never collapses into *rendre compte*. *Se rendre compte* is a reviewed Idiom from the reviewed-idioms source with its own reviewed sense, the noun *compte* stays vocabulary, and the longer Idiom wins when candidates overlap. The source headword stays the display form, the ordered matcher stays, and German, Italian and Greek headwords are unchanged. |
| Articles and gender | Conflicting or missing gender always gives a bare headword with no gender; gender doublets such as *le livre* and *la livre* share `(lemma, NOUN)`, and the contextual Gloss distinguishes them. The rules below need one supported gender. Consonant-initial nouns get `le`/`la`. Vowel-initial nouns get `l'` plus a gender label. An h-initial noun gets `le`/`la` only with the aspirated-h category; otherwise it shows the bare headword with gender, so *héros* is shown bare. Gender appears only on NOUN rows. |
| IPA and plurals | `(ə)` is preserved verbatim. Untagged transcriptions and those tagged France, Europe or Paris are accepted; IPA is omitted when only other regional transcriptions exist. "invariable" is shown when the head says so. A missing plural, conjugation summary or IPA is omitted, never invented. |
| Verb forms | A verb card shows the past participle and, in parentheses, the auxiliary its conjugation table names: *venir* → *venu (être)*, *prendre* → *pris (avoir)*. A table that names both auxiliaries shows both in its order (*passer* → *passé (avoir/être)*). Kaikki tags the participle but names the auxiliary only in the compound-tense head (`avoir + past participle`, `être + past participle`); both are read from those tagged forms, so a verb missing either part shows no line and nothing is invented. On the pinned 2026-09-02 dump, the regenerated index carries the line on 7,265 French verb rows, 33 of them naming both auxiliaries; 3,343 entries tagged for a conjugation template carry no forms, and 31 carry only one part. Noun forms and the German and Italian lines are unchanged. |
| Contextual Gloss and translation | Requests are labelled "French". A card succeeds only with a defensible contextual Gloss and sentence translation; otherwise the [ADR 0100](../adr/0100-retryable-provider-omissions-preparation.md) retryable omission applies. `Il s'en va…` gets a "go away/leave" contextual Gloss. |
| Provisioning and provenance | `fr` joins the Compose default `MOUSEION_NLP_WARM_LANGUAGES`. The provisioner fetches the eight pinned artifacts (manifest `569db9d`, Hugging Face `caeb7742`) and verifies their sha256, failing fatally on a mismatch. The mechanism is generic, but only French uses it at launch. The marker records the French package selection and checksums, and serving is offline. The dictionary index records the Kaikki dump date (2026-09-02), extraction date (2026-10-03) and source hash. |
| Failure isolation | A failed French startup check leaves `de`, `it` and `el` ready, and stored French labels stay legible. |

French emits no Native tag. The pinned `fr/pos/combined_charlm.pt` XPOS
vocabulary is empty (`<PAD>`, `<UNK>`, `<EMPTY>`, `<ROOT>`, with `_` ignored), so
a French analysis records no raw tag or tagset name, and there is nothing to add
until the pinned part-of-speech model changes.

### Proposed validations

The human runs these after implementation. They have not been measured yet and
are not CI checks; so far only the probe's bounded results exist, and no
accuracy figure on real books.

- **Dictionary coverage.** Derive the full pinned `fr` index. Take the most
  frequent content lemmas from the analysis of 2–3 real contemporary French
  books in the human's own catalogue; these stay local and are never committed.
  At least 95% of the top 2,000 must have an English gloss row. Misses are
  triaged as isolated or systematic, not failed automatically.
- **Real-book card review.** Review 50 random prepared cards from one real
  French book. Each card is checked for a correct identity under base-lemma
  grouping, an anchored target, a whole and unmodified sentence, a defensible
  Gloss and translation, and no wrong article, gender or IPA (omission is
  fine). The pass bar is at least 90% clean, with zero wrong articles and zero
  rewritten sentences.

### Accepted limitations

- **Spaced compounds that are not Dictionary Idioms are split.** *chemin de
  fer*, *pomme de terre* and *petit déjeuner* are Dictionary Idiom entries and
  match, as do the fused and contracted *d'accord*, *coup d'œil*, *au fur et à
  mesure* and *s'il te plaît*; a compound the Dictionary does not hold as an
  Idiom is still reached through its content word. Multiword-expression
  detection beyond the Dictionary is a later refinement.
- **Pronominal-only meanings are unreachable by dictionary lookup.** Base-lemma
  lookup on *aller* cannot reach `s'en aller` "go away". The contextual Gloss
  covers the meaning on the card.
- **Isolated merged-entry errors are accepted.** For example, `ciel` takes
  `cieux` as its plural for every sense. Systematic gaps in common vocabulary are
  not accepted.
- Omitted IPA, plurals or conjugation summaries are acceptable; invented values
  are not.

The French contract adds no language enum, persistence table, migration or
French-specific workflow state. Cover-title article styling is deferred.

### Licence and provenance

French artifacts are downloaded at deployment time and never baked into the
image or redistributed. Stanza is Apache-2.0. The French model notices are not
reconciled: Stanza's older model notice is a qualified ODC-By/"unclear", the
treebank notices include CC BY-SA and LGPL-LR, the CoNLL17 embedding source
carries CC BY-NC-SA 4.0, and the `newswiki` character-model corpus is
unidentified. The dictionary index is derived from English Wiktionary through
Wiktextract/Kaikki. Wiktionary text is available under CC BY-SA 4.0 or GFDL with
attribution, and the extractor's MIT licence does not cover the content. French
support is assessed for personal self-hosted use only; no third-party licence
question is declared resolved, and redistribution and public or commercial
hosting are unsupported. Operators should review these terms for their
deployment. The
[provenance research note](https://github.com/justin-hayes/mouseion/blob/c90b50de9583fa367986a3cac13700b6d19835df/doc/research/french-resource-provenance.md)
records the evidence.

## Ancient Greek and Latin function words

The Greek and Latin treebanks tag some conjunctions, particles and negations
ADV, so the part-of-speech filter lets them through.
[ADR 0140](../adr/0140-classical-function-words-leave-vocabulary.md) records the
closed lists, as [ADR 0102](../adr/0102-french-language-support.md) did for
French `ne` and `pas`. Ancient Greek `δέ`, `καί`, `μέν`, `οὐ`, `μή` and the rest
of the list, and Latin `et`, `non`, `ne`, `tamen` and the rest, are excluded
from Study new words and coverage, and added to the
language's context stopwords. The match is canonical lemma plus part of speech
ADV, so a content-word homograph (Latin VERB `uero`) stays eligible, and real
adverbs (`ὡς`, `νῦν`, `nunc`, `ita`) and pronouns do too. Modern languages are
unchanged.

## Model cache and deployment

`MOUSEION_NLP_WARM_LANGUAGES` selects which Stanza pipelines to provision,
check at startup, and advertise, and is the single setting that drives all three operations.
The Compose `nlp-init` service reuses the NLP image and provisions each
configured language into the named `stanza-data` volume mounted at
`STANZA_RESOURCES_DIR=/opt/stanza_resources` using the language's effective
Stanza package and processor set. The `nlp` service mounts the same volume and
starts only after the init service completes successfully.

Greek's accurate package also requires the
`nlpaueb/bert-base-greek-uncased-v1` GreekBERT snapshot. The snapshot is
approximately 454 MB and is stored in the named `huggingface-data` volume at
`/opt/huggingface`, alongside the Stanza resources in `stanza-data` at
`/opt/stanza_resources`. The init container checks both caches before writing
its success marker; the serving container mounts both volumes and does not
need model-source network access.

Provisioning writes a marker containing the Stanza version, configured language
set, and each language's effective model configuration. An unchanged restart
completes without a download. If the language set grows, the init step downloads
only the missing language; update
`MOUSEION_NLP_WARM_LANGUAGES` in `.env` and run `docker compose up -d`, without
rebuilding the image. When the Stanza dependency version changes, the marker
causes the volume to be wiped and the complete configured bundle to be
provisioned again. A changed package, processor set, or external model
dependency has the same full-reprovision behavior. A missing or legacy marker,
including on an existing volume containing only the old partially-baked model
set, also triggers full reprovisioning.
Provisioning failure is fatal, so the NLP service does not start with an
incomplete cache.

For a manual launch, set persistent `STANZA_RESOURCES_DIR` and `HF_HOME`
directories, set `MOUSEION_NLP_WARM_LANGUAGES`, and run
`python -m mouseion_nlp.provision` before `python -m mouseion_nlp.server`.
Rerun the provisioner after adding a language or upgrading Stanza. Missing or
incompatible resources leave that language not ready after the startup check.
Artifacts are downloaded at deployment time rather than baked or redistributed
in the application image. Stanza is Apache-2.0, GreekBERT is MIT, and the UD
Greek-GDT data used by the Stanza package is CC BY-NC-SA 3.0; operators should
review those licenses for their deployment.

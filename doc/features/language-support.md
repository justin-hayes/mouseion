# Language Support

Status: Implemented; French guarded by an opt-in pinned-model golden check · Date: 2026-08-25 · Issues: #222, #223, #224, #225, #2156

> **Study cutover.** [ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)
> retired Known, Generated and Reserved vocabulary, the prepared-deck path and
> its `.apkg` output. The validation steps below that mention them record the
> pre-cutover end-to-end checks; the language-specific analysis, identity and
> dictionary contracts they exercise still hold, and vocabulary is now studied
> in [Study](study.md).

## Runtime contract

The NLP service is authoritative for language availability. It advertises only
configured pipelines that warmed successfully, including their display names
and supported features. Chosen-language Books, pushed or added from the Classical catalog,
derive each learner's study-language set. The web application does not maintain
a learner-selected language allowlist; the learner's active study language
([ADR 0050](../adr/0050-active-study-language.md)) is a context selection into
the derived set, never an allowlist. German (`de`, display name **German**),
Italian (`it`, display name **Italian**), French (`fr`, display name
**French**), and Modern Greek (`el`, display name **Greek**) are provisioned by
the standard deployment.

If discovery is unavailable, stored display-name references keep derived
language labels legible, while sync and actions requiring a newly ready
capability are unavailable. A failed pipeline warmup leaves that language not
ready without hiding other successfully warmed languages or deleting existing
Books and vocabulary.

## Italian vertical

The deterministic Italian regression fixture validates the complete product
contract where a live model or database is unavailable:

1. capability discovery exposes ready Italian as **Italian**;
2. the ready Italian capability is used for analysis and Italian Books
   become the learner's derived study language;
3. Go consumes the Python/Stanza fixture with Italian contractions, accents,
   morphology, and clitics intact;
4. selection aggregates canonical content-word lemmas while filtering
   punctuation, determiners, adpositions, pronouns, conjunctions, and proper
   names under the same rules used for German;
5. the closed-list function words *non*, *mica* and *eccetera* (as ADV) and
   *né* (as CCONJ or ADV) never become vocabulary in Italian, and they are
   context stopwords for lexical sense ordering, under the same mechanism as
   French negation (ADR 0102) and the Ancient Greek and Latin function words
   (ADR 0140), under the domain eligibility rule (ADR 0180; #3876);
6. coverage and 95/97/99 threshold insights use Italian lemma occurrences and
   the learner's owner-scoped known and reserved vocabulary;
7. the prepared-deck path emits an APKG containing cards tagged `lang::it` in
   the hierarchy `Mouseion::it::<book title>`, suitable for the Book's
    Goal's prepared artifact and historical provenance.

Italian Idioms use the ordered matcher (ADR 0158). When the Dictionary index is
built, each Italian headword word is normalised to the analyzer's token forms:
articulated prepositions expand (*al* → *a il*, *del* → *di il*), elisions
split (*d'accordo* → *d' accordo*), and consonant apocopes take the full word
(*voler* → *volere*, *amor* → *amore*). The source headword stays the display
form, so *in bocca al lupo*, *per amor del cielo*, *essere d'accordo* and
*voler dire* reach Study as Idiom candidates.

Italian is also guarded by the spec #3872 proof tiers:

- **Deterministic fixture in default CI.** A Go companion test in
  `internal/sentencequality` reads the committed corpus and asserts every
  target's vocabulary decision, Go/Python canonical parity, card anchoring and
  Sentence quality outcome, so the Go path cannot drift without a model or
  database.
- **Italian Sentence quality overlay.** Italian Representative sentences are
  ranked by an Italian GDEX overlay: a finite verb carrying `Person` morphology
  counts as having a subject, because Italian drops subject pronouns, and the
  sentence-initial deictic openers *questo*, *quello*, *lì* and *allora* count
  against a candidate. It was measured against the generic rubric on the corpus
  and on real Italian books before switching on; the reviewed result and its
  accepted limitations are in
  [the evidence report](../evidence/italian-sentence-quality-overlay.md).
  The package's `GateVersion` moves to 4 because acceptance changed; German,
  French and Greek scoring is still unchanged.
- **Pinned-model golden check, opt-in.** The committed corpus is
  `nlp/tests/testdata/italian_golden_corpus.json`: the #3872 probe's 90
  reviewed sentences in 13 categories, with the probe's corpus fixes applied
  (nominalised infinitives and *Fui* take the UD UPOS, *poveri* is ADJ, *po'*
  and *Monte* are eligible under ADR 0148, *usati* maps to *usare*). Each target
  records its surface, expected canonical lemma, UPOS, vocabulary decision and
  document-absolute span; targets that wait on the #3873 identity policy are
  marked `pending_policy` and expected at today's UD base form. Sentences also
  record the reviewed Multiword-token and person Named-entity spans, and tokens
  carry the analyzer morphology, dependency and head #3887 reads. The check
  replays the corpus through the exact pinned Stanza 1.15.1 combined package
  and asserts the reviewed sentence boundaries, tokens, lemmas, parts of speech,
  Multiword spans, person Named-entity spans and target spans. Run it with
  `MOUSEION_TEST_STANZA_RESOURCES_DIR=<provisioned dir> make italian-golden`;
  the [operations guide](../operations.md) has the provisioning steps.
- **Shrinking allowlist.** The gate and companion share an optional allowlist
  with one record per currently failing invariant: the corpus object's scope,
  id and span, the check (`python` or `go`) and invariant (`boundaries`,
  `tokens`, `lemma`, `upos`, `multiword`, `entity`, `eligibility`, `parity` or
  `anchor`), its defect class, and the ticket that repairs it. An accepted model
  limit names its reason instead of a ticket. A check fails when an allowlisted
  invariant starts passing, so every repair ticket deletes only its own records
  and the allowlist can only shrink; the list may be absent once empty.
- **Articulated prepositions (producer).** A closed contraction table forces
  the preposition + article split when the analyzer leaves the written form
  whole: *col* → *con il*, *coi* → *con i*, *pel* → *per il*, *pei* → *per i*,
  including sentence-initial *Agli* and a quote-adjacent *“Alle*. The
  analyzer's spurious *bel* → *ben* + *il* and *nulla* → *nu* + *la* splits
  collapse back to one word, so *bel* is *bello* ADJ and *nulla* is one PRON.
  Contraction components are ADP + DET, never content-word identities
  ([ADR 0102](../adr/0102-french-language-support.md)), and a content word
  that shares a written form (*collo*, *pelle*) keeps its analysis. A
  Multiword split is accepted only for a table contraction or one of the
  reviewed clitic clusters; any other analyzer split is rejoined as one word.
  This raised Italian's Analysis pipeline identity to version 7, so existing
  Italian Books are offered an Analysis update.
- **Clitic-on-verb host recovery (producer).** When the analyzer leaves a
  clitic-on-verb written form whole, the producer gives it the host verb as
  canonical lemma and VERB: *dillo* → *dire*, *dandoglielo* → *dare*,
  *Dimostramelo* → *dimostrare*, *Alzati* → *alzare*. It uses the clitic-chain
  suffixes (*-mi*, *-ti*, *-si*, *-ci*, *-vi*, *-lo*, *-la*, *-li*, *-le*,
  *-ne*, *-gli*, *-glie-* and the doubled chains), a closed imperative table
  (*di'*, *fa'*, *da'*, *sta'*, *va'* and the doubled-clitic imperatives), and
  infinitive restoration (*dir* → *dire*). A recovery is accepted only when
  the recovered lemma is in the committed Italian Study frequency table, so an
  invented stem never becomes a word; a determiner before a noun keeps the
  noun reading (*il fallo*). The raw lemma and the source text are never
  rewritten. A person Named entity that had covered a recovered verb
  (*Dimostramelo*) is dropped. The precision measurement is
  [evidence](../evidence/italian-clitic-recovery-precision.md). This raised
  Italian's Analysis pipeline identity to version 8, so existing Italian Books
  are offered an Analysis update.
- **Lemma-exception table (producer).** A reviewed, committed table
  (`nlp/italian_lemma_exceptions.json`) repairs an analyzer lemma error on a
  correctly tokenized word, keyed by the cleaned surface and the analyzer's
  UPOS: *arrossì* → *arrossire*, *spensero* → *spegnere*, *accorse* →
  *accorgere*, *pentito* → *pentire* and the unlemmatised participle
  *addormentati* → *addormentare*. It applies after clitic-host recovery, so a
  recovered verb keeps its host lemma. The loader rejects a malformed key and
  any override target absent from the committed Italian Study frequency table,
  so an exception can only name a word the learner could study. The raw lemma
  and the source text are never rewritten. This raised Italian's Analysis
  pipeline identity to version 9, so existing Italian Books are offered an
  Analysis update.
- **Dedicated normalization profile.** Italian analyses carry the `italian`
  profile, registered under the same name in the Go canonicalization registry
  and the producer (the canonicalization profile is version 2). It applies NFC
  and full case folding with accents significant, so *là*/*la*, *lì*/*li*,
  *dà*/*da*, *sé*/*se*, *né*/*ne* and *è*/*e* stay distinct. In the canonical
  lemma only,
  U+2019 folds to the ASCII apostrophe (*po'* and *po’* are one item) and the
  same Unicode punctuation and symbol edge cleaning runs in both
  implementations (*S.* → *s*, *1°* → *1*). The raw lemma and the source text
  are never rewritten. Raising the version raises only Italian's Analysis
  pipeline identity, so existing Italian Books are offered an Analysis update
  that carries Lemma corrections and Occurrence exclusions onto unchanged words
  ([ADR 0107](../adr/0107-analysis-pipeline-identity-and-analysis-updates.md),
  [ADR 0126](../adr/0126-analysis-updates-carry-decisions-onto-identical-tokens.md)).
- **Dialogue sentence repairs.** Italian reuses the French tokenizer dialogue
  merge, generalised to the typographic closing quote `”`. A closing `”` stays
  on the sentence it closes, a dash-led incise such as
  `— Vieni? — chiese lui.` stays with the question it follows, and a lone
  leading em or en dash joins the line it opens. Plain prose and the French and
  German behaviours are unchanged, and tokens and source text are never
  rewritten. This raised Italian's Analysis pipeline identity to version 3.
- **Ordinal retagging.** An Italian ordinal written as digits (with an optional
  `°`) or as a Roman numeral is an adjective with `NumType=Ord` whose lemma is
  the spelled-out ordinal, and that lemma clears the Study frequency floor. The
  producer emits such a token with UPOS `NUM`, so *XVII*, *XIV* and *1°* are
  never vocabulary while a spelled-out *diciassettesimo* keeps its adjective and
  stays eligible. The raw lemma and the source text are never rewritten, and
  lower-case lookalikes (*Mi*, *di*, *mille*) and *CD* as a noun are unchanged.
  This raised Italian's Analysis pipeline identity to version 4.
- **Abbreviation sentence repairs.** A title abbreviation in the closed list
  (*Sig.*, *Sigg.*, *Dott.*, *Prof.*, *Avv.*, *S.*) never ends a sentence, so
  `Il Sig. Ferri e il Dott. Galli arrivarono` stays one sentence. Mid-sentence
  *p. es.* joins too, while *ecc.* opens a new sentence only before a capital.
  A title token carries the expanded title as its raw and canonical lemma
  (*Sig.* → *signore*), so its identity is a word, while the analyzer's PROPN
  keeps it out of vocabulary. The two pieces of *p. es.* are not words and take
  UPOS `X`, outside the vocabulary set, so *p* is never eligible. This raised
  Italian's Analysis pipeline identity to version 5.
- **Ellipsis token split.** Stanza's tokenizer fuses a trailing ellipsis to a
  word (as in `Era…`), so the word is lost as a lemma. The tokenizer
  post-processor now splits `…` and ASCII `...` off the word as their own
  punctuation token, backing the word's lemma and part of speech. A
  mid-sentence ellipsis followed by a lower-case word still continues the
  sentence, and source text and offsets are unchanged. This raises Italian's
  Analysis pipeline identity to version 6, so existing Italian Books are
  offered an Analysis update.

German remains covered by its existing analysis, selection, coverage, display,
and export regressions. Language columns and identities are general text values;
the persistence schema contains no German-only constraint, so Italian requires
no database migration.

## Greek vertical

The deterministic Greek regression fixture proves the same learner loop for
Modern Greek (`el`):

1. capability discovery exposes a warmed Greek pipeline as **Greek**;
2. a pushed or added Greek Book is admitted from capability identity, without
   an application language allowlist;
3. chosen Greek Books derive Greek as a study language and can be selected as
   the active study-language context;
4. the normalized-corpus boundary preserves accents, capitalization, final
   sigma, `στο`/`στην` multiword-token expansion, noun gender, inflected verbs,
   and dependency heads;
5. selection and coverage aggregate the shared Greek canonical lemma identity
   while keeping Known, Generated, and Reserved vocabulary owner- and
   language-scoped;
6. representative sentences use the generic quality rubric. German GDEX
   resources are intentionally not applied to Greek;
7. prepared decks remain separate from Known vocabulary and use
   `Mouseion::el::<book title>` with the `lang::el` tag. Greek dictionary
   articles, glosses, plurals, and IPA are rendered through the frozen card
   contract.

The Greek contract deliberately does not add a language enum, persistence table,
or Greek-specific workflow state. Principal-part extraction remains Germanic,
and Greek sentence quality remains on the generic path until language-specific
resources are justified. If Greek warmup fails, cached/stored labels remain
legible and ready German and Italian capabilities remain available.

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
   1. capability discovery exposes a warmed French pipeline as **French**;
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
   `nlp/tests/testdata/french_golden_corpus.json`: the 47-string French
   regression corpus, made of the #2152 probe's 17 approved inputs, 5
   typographic-apostrophe copies and 25 extended inputs, with their reviewed
   sentence boundaries, tokens, lemmas and target anchors. The last five
   extended inputs cover the ADR 0102 dialogue repairs. The check replays
   them through the exact pinned Stanza 1.15.0 combined package and passes only
   when every eligible target anchors with byte-identical persisted sentences:
   116/116 targets, 19 of which only the persisted-token anchor reaches. The 116
   are the probe's eligibility set, which predates the product's French negation
   exclusion. Run it with
   `MOUSEION_TEST_STANZA_RESOURCES_DIR=<provisioned dir> make
   french-golden`; the [operations guide](../operations.md) has the provisioning
   steps. `make test` skips it, so default CI never needs the models. A
   deterministic companion test in `internal/cardexport` anchors the same
   committed corpus in default CI, so the Go anchor implementation and the
   corpus cannot drift; together, the deterministic anchor test and the opt-in
   model replay cover the product path end to end.

### Acceptance checks

| Area | Check |
|---|---|
| Target anchoring | 116/116 eligible corpus targets are anchored, in both ASCII and curly apostrophe forms and before inversion hyphens, with byte-identical persisted sentences. Targets the existing word-bounded matcher misses are anchored on persisted token offsets, for every language. An Italian `L'uomo` elision regression is added, and German and Greek match results are unchanged. |
| Sentence boundaries | Each of these persists as one complete sentence: a sentence closed by `»` followed by an ordinary space, U+202F, a paragraph break or more text in the same paragraph; `« Tu viens ? » demanda-t-il.`; dialogue led by an em dash `—`, an en dash `–` or a horizontal bar `―` (including `– Tu viens ? demanda-t-il.` and a dash followed by a no-break space); a lone opening `«` followed by an ordinary space, U+00A0 or U+202F joins the sentence it opens, and a quotation spanning several sentences keeps `«` on its first sentence while later sentences are unchanged. Plain-prose counts are unchanged on the corpus. German `„…“` and Italian segmentation do not regress. |
| Representative sentences | Dialogue sentences are eligible representative sentences: a dialogue dash followed by an ordinary space, U+00A0 or U+202F and a capitalised, numeric or quoted start passes the sentence-quality boundary rule. A card shows such a sentence verbatim, including its leading dash, with the target anchored. Sentences ending in `…`, or in terminal punctuation followed by `»`, `”`, `"` or `’`, are also eligible. |
| Eligibility | ADV `ne`/`n'` (lemma *ne*) and ADV `pas` are excluded from French vocabulary and coverage and added to the French context stopwords. NOUN *pas*, `près`, `là` and `où` stay eligible. |
| Canonical identity | A dedicated French profile: NFC + casefold, accents preserved (`où`≠`ou`, `sûr`≠`sur`), U+2019 → U+0027 in the canonical lemma only, so `aujourd'hui` and `aujourd’hui` are one identity. It is applied identically in the producer, the dictionary derivation, Go lookup and the canonicalization registry. Source text is never rewritten. |
| Pronominal identity | Pronominal and plain uses share the base verb: `je me lave` counts as *laver*, and a word in study as *aller* covers `s'en aller`. Contraction components never become content-word identities. |
| Articles and gender | Conflicting or missing gender always gives a bare headword with no gender; the rules below need one supported gender. Consonant-initial nouns get `le`/`la`. Vowel-initial nouns get `l'` plus a gender label. An h-initial noun gets `le`/`la` only with the aspirated-h category; otherwise it shows the bare headword with gender, so *héros* is shown bare. Gender appears only on NOUN rows. |
| IPA and plurals | `(ə)` is preserved verbatim. Untagged transcriptions and those tagged France, Europe or Paris are accepted; IPA is omitted when only other regional transcriptions exist. "invariable" is shown when the head says so. A missing plural, conjugation summary or IPA is omitted, never invented. |
| Contextual Gloss and translation | Requests are labelled "French". A card succeeds only with a defensible contextual Gloss and sentence translation; otherwise the [ADR 0100](../adr/0100-retryable-provider-omissions-preparation.md) retryable omission applies. `Il s'en va…` gets a "go away/leave" contextual Gloss. |
| Provisioning and provenance | `fr` joins the Compose default `MOUSEION_NLP_WARM_LANGUAGES`. The provisioner fetches the eight pinned artifacts (manifest `569db9d`, Hugging Face `caeb7742`) and verifies their sha256, failing fatally on a mismatch. The mechanism is generic, but only French uses it at launch. The marker records the French package selection and checksums, and serving is offline. The dictionary index records the Kaikki dump date (2026-09-02), extraction date (2026-10-03) and source hash. |
| Failure isolation | A failed French warmup leaves `de`, `it` and `el` ready, and stored French labels stay legible. |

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

- **Spaced compounds and fixed expressions are split.** `petit déjeuner` yields
  *déjeuner*, and `d'accord` yields *accord*. The golden corpus records the split
  as the expected output. Multiword-expression detection is a later refinement.
- **Pronominal-only meanings are unreachable by dictionary lookup.** Base-lemma
  lookup on *aller* cannot reach `s'en aller` "go away". The contextual Gloss
  covers the meaning on the card.
- **Isolated merged-entry errors are accepted.** For example, `ciel` takes
  `cieux` as its plural for every sense. Systematic gaps in common vocabulary are
  not accepted.
- Omitted IPA, plurals or conjugation summaries are acceptable; invented values
  are not.

The French contract adds no language enum, persistence table, migration or
French-specific workflow state. Verb principal parts, a French sentence-quality
rubric, a subject gate and cover-title article styling are deferred.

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

`MOUSEION_NLP_WARM_LANGUAGES` selects which Stanza pipelines to provision, load,
and advertise, and is the single setting that drives all three operations.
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
incompatible resources make only that language unavailable after startup.
Artifacts are downloaded at deployment time rather than baked or redistributed
in the application image. Stanza is Apache-2.0, GreekBERT is MIT, and the UD
Greek-GDT data used by the Stanza package is CC BY-NC-SA 3.0; operators should
review those licenses for their deployment.

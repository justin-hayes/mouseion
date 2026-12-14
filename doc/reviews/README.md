# Reviews

Dated operator reviews of provider output that cannot run in CI. Each report
records the date, model, reasoning setting, prompt contract, the exact cases
checked and the operator verdicts. Reports are evidence for a rollout decision,
not automated pass/fail gates.

## Contextual Gloss review

`cmd/glossreview` runs the frozen case set in
`cmd/glossreview/testdata/gloss_review_cases.json` through the real contextual
Gloss codec and the configured OpenAI-compatible provider, at the deployed model
and reasoning setting. It writes a dated Markdown report under `doc/reviews/`.
The command never runs in CI and the case set is repository test data, so a
review is tied to the code that produced it.

The command sends only what normal preparation sends: the lemma, target form,
one representative sentence and public lexical evidence. It sends no learner
identity, Book title, whole Book or reading history.

### Usage

Run from the repository root with the deployed provider configuration:

```sh
export MOUSEION_LLM_ENABLED=true
export MOUSEION_LLM_API_KEY=...
export MOUSEION_LLM_MODEL=...
# Optional, matching the deployment:
export MOUSEION_LLM_BASE_URL=...
export MOUSEION_LLM_REASONING_EFFORT=low
export MOUSEION_LLM_SUPPORTS_REASONING_EFFORT=false

go run ./cmd/glossreview
```

The default report path is
`doc/reviews/contextual-gloss-<YYYY-MM-DD>.md`. Choose a different path or a
fixed report date when reproducing a run:

```sh
go run ./cmd/glossreview \
  -out doc/reviews/contextual-gloss-v15-baseline-2026-10-29.md \
  -date 2026-10-29
```

The date defaults to today in UTC. The command refuses to run when no provider is
configured, rather than writing a report with empty provider output.

### Case set

The case set is versioned (`gloss-review-v4`) and carries the v15 failure and win
classes from #2325:

- `plain_equivalent` — must become the plain lemma equivalent.
- `drop_sentence_material` — must drop the sentence's inflection, number and
  arguments.
- `protected_win` — a genuine contextual improvement that must be kept.
- `lemma_mismatch` — the sentence uses a different lexeme, so the card must be
  omitted instead of glossed.
- `spot_check` — function words, idioms, and Italian or Modern Greek coverage.

`gloss-review-v2` keeps every v1 case unchanged and adds harder German cases:

- **Missed-particle mismatches** — `de-ruft-an`, `de-steht-auf` and
  `de-kauft-ein` freeze the bare base-verb lemma (`rufen`, `stehen`, `kaufen`)
  although the sentence uses the separable verb (*anrufen*, *aufstehen*,
  *einkaufen*). Each must return `lemma_mismatch`.
- **Lookalike controls** — `de-liegt-fern` is a *fern* homograph where the word
  is an adverb ("far from"), not a separable prefix, and it must be glossed as
  *liegen* ("to lie"). `de-fernsehen` is the *sieht … fern* sentence with the
  correctly analysed lemma *fernsehen*, which re-analysed books produce since
  #2329; its Gloss must be "to watch television". Both controls fail the
  automatic `lemma_mismatch` check if a provider flags them.

`gloss-review-v3` keeps every v2 case unchanged and adds French cases:

- **Pronominal senses** — `fr-se-douter` (*se douter*), `fr-s-apercevoir`
  (*s'apercevoir*) and `fr-s-attendre` (*s'attendre*) use the reflexive sense,
  so each Gloss must prefer it over the base verb's literal meaning.
- **Gender doublets** — `fr-livre-feminine`/`fr-livre-masculine`,
  `fr-tour-feminine`/`fr-tour-masculine` and
  `fr-mode-feminine`/`fr-mode-masculine` disambiguate *livre*, *tour* and *mode*
  by the article: *une livre* is a pound and *un livre* a book; *la tour* is a
  tower and *le tour* a turn or a trick; *la mode* is fashion and *le mode* a
  method.

`gloss-review-v4` keeps every v3 case unchanged and adds Greek cases:

- **Formal doublets** — `el-milo-doublet` (*μιλώ* mapped to *μιλάω*) and
  `el-agapo-doublet` (*αγαπώ* mapped to *αγαπάω*) follow ADR 0188 §3's headword
  mapping. They guard the post-repair path: the provider is offered the
  everyday headword's real senses, and each Gloss must give them rather than a
  lemma mismatch. The "formal variant" meta-sense is not offered as evidence.
- **Mediopassive senses** — `el-vriskomai-mediopassive`,
  `el-hanomai-mediopassive` and `el-pantrevomai-mediopassive` follow ADR 0188
  §1's opaque Full lemmas: *βρίσκομαι* ("to be located"), *χάνομαι* ("to
  disappear") and *παντρεύομαι* ("to marry"), not the active verbs' meanings.

`cmd/glossreview/testdata/gloss_review_cases_v1.json`,
`gloss_review_cases_v2.json` and `gloss_review_cases_v3.json` preserve the
earlier sets, and a test asserts every v1, v2 and v3 case still appears
unchanged in v4.

Every case carries language, lemma, UPOS, target form, representative sentence,
frozen meaning evidence, an expected verdict class and, unless it is a mismatch
case, an expected Gloss. `loadCaseSet` rejects a case set that misses a language
or verdict class.

### What the report contains

For each case the report records the request summary, the raw Gloss, the
translation, the outcome, and two automatic checks. When the codec rejects an
answer, the report also shows the rejected answer as the provider sent it, in
both the Gloss and the idiom reports.

- **Gloss equals translation** — compares the resolved Gloss with the plain
  translation, ignoring case and surrounding whitespace.
- **outcome is `lemma_mismatch`** — compares the provider's `unresolved_kind`
  with the case's expected verdict. A `lemma_mismatch` case passes only when the
  provider returns `lemma_mismatch`; any other case fails if the provider does.
  Each case also shows the unresolved kind it returned.

The command always runs the contract compiled into the binary (currently
`translation-v22-target-only-alignment`). To reproduce a v15 run, check out a
commit from before v16 and run the command there.

The summary reports the full review-corpus "Gloss contains translation" rate
for information only. It does not gate rollout, and it does not read cached
enrichment results; the library-wide rate remains the separate #2325
measurement.

The report leaves a blank reviewer verdict for every judgement-based rubric item:

- citation form;
- no definition paraphrase;
- no sentence inflection or arguments;
- protected win kept.

Automatic checks never fill these in. A report is complete only when the
operator has recorded every verdict.

## Idiom card review

`cmd/glossreview -review idiom` runs the frozen idiom case set
`idiom-review-v6` through the real idiom codec and the configured provider, at
the deployed model and reasoning setting. The reasoning setting is
`MOUSEION_LLM_IDIOM_REASONING_EFFORT` when set, otherwise
`MOUSEION_LLM_REASONING_EFFORT`; set the same value the deployment uses. It
records the date, model, reasoning setting, prompt contract, the requested
language's matcher version, matcher gap bound, the version of the dictionary
index named by `MOUSEION_DICTIONARY_INDEX`, and the idiom index version the
sample reads at (every language's matcher version, that dictionary index
version, the reviewed German function-word list version and a digest of the
index's idiom entries and reviewed filters), and writes a dated Markdown
report under `doc/reviews/`. The command never runs in CI.

It needs no database to run the case set. It does need the dictionary index,
because the lemma-card controls check Study's avoidance rule through it; a run
without `MOUSEION_DICTIONARY_INDEX` stops with an error. The report states that
the gate cannot pass without a Book sample. A Book sample with `-book` also
needs `MOUSEION_DATABASE_URL`.

The idiom request carries only the headword, the matched forms, one
representative sentence and the idiom's bounded public senses. When the
dictionary lists one headword under several parts of speech (*di fronte* is
both an adjective and an adverb), the senses of every part of speech are pooled
in part-of-speech order before the bound applies (`idiom-matcher/2`, #2378). It
sends no learner identity, Book title, whole Book or reading history.

French matches under its own `idiom-matcher/5`: a French headword's bound is two
to five words, counting analyzed words for the minimum and written words for the
maximum, so it is wider than the default, and a reflexive headword word matches
any person's reflexive clitic attached to the entry's verb (ADR 0187 §2). The
v5 French baseline (`idiom-review-v5-fr-2026-12-13.md`) predates both changes
and records `idiom-matcher/2`. The reflexive-class measurement
(`idiom-review-v5-fr-reflexive-2026-12-13.md`) runs the same case set under
`idiom-matcher/5` against a rebuilt index and records the French precision (3/3
on the case set). The case set does not exercise §2's accepted surface-matching
cost — a non-reflexive recipient clitic such as *te* in *je te rends compte*
can fill the required reflexive position — so the report records the precision
and leaves that cost to the rule, while the *en fait* controls exercise a
different, adjacent surface pairing.

Greek matches under its own `idiom-matcher/6`: a headword's person-fixed
indirect-object clitic is a required weak-pronoun class that matches any
person's clitic attached to the entry's verb, while object clitics stay literal
(ADR 0188 §5).

### Usage

Run the case set with the configured provider:

```sh
export MOUSEION_LLM_ENABLED=true
export MOUSEION_LLM_API_KEY=...
export MOUSEION_LLM_MODEL=...
export MOUSEION_DICTIONARY_INDEX=dictionary/dictionary-index.sqlite

go run ./cmd/glossreview -review idiom -language it
```

`-review` defaults to `gloss`, so the idiom review is opt-in. `-language`
defaults to `it`; the frozen case set itself covers Italian, German and Greek,
so every class runs whichever language is named, but the report pins the
requested language's matcher version. A German run therefore records the German
matcher version the review approves. The default report path is
`doc/reviews/idiom-review-<YYYY-MM-DD>.md`. Choose a different path or a fixed
report date when reproducing a run:

```sh
go run ./cmd/glossreview -review idiom \
  -out doc/reviews/idiom-review-2026-11-08.md \
  -date 2026-11-08 -language it
```

Add `-book <Book-ID>` to draw the 30-card sample from that Book's Idiom
candidates. The Book must be in Reading, have a current analysis, and have
Idiom candidate counts ready at the index version named by
`MOUSEION_DICTIONARY_INDEX`; otherwise the command stops and says why. `-seed`
fixes the sample order and defaults to the report date:

```sh
export MOUSEION_DATABASE_URL=postgres://...
go run ./cmd/glossreview -review idiom -language it \
  -book <Book-ID> -seed 2026-12-05
```

### Case set

`idiom-review-v6` contains five review classes. It keeps every
`idiom-review-v5` case unchanged (`testdata/idiom_review_cases_v5.json`), which
kept every `idiom-review-v4` case (`testdata/idiom_review_cases_v4.json`), which
kept every `idiom-review-v3` case (`testdata/idiom_review_cases_v3.json`), which
kept every `idiom-review-v2` case (`testdata/idiom_review_cases_v2.json`) and,
through v2, every `idiom-review-v1` case
(`testdata/idiom_review_cases_v1.json`). v2 added cards 4, 13 and 25 of the
failed [2026-11-08 Italian review](idiom-review-2026-11-08.md) (#2378); v3 added
cards 8 and 18 of the failed v2 re-run (#2389); v4 adds the German cases from
[ADR 0158](../adr/0158-german-idiom-matching.md) §5; v5 adds the French cases.
The classes are:

- **Positive cases** — *in gamba*, *in bocca al lupo* ("good luck"), *macchina
  da scrivere* ("typewriter"), *κάνω τα στραβά μάτια* ("to turn a blind eye")
  *di fronte* with its pooled adjective and adverb senses, where the
  sentence uses the adverb ("in front", not the noun "front"), *in giro* in
  *andare in giro per la città*, whose Gloss must be "around", not the
  sentence's verb ("to go around"), and the German *Er gab den Löffel ab.*
  against *den Löffel abgeben* ("to kick the bucket"), *Er stattete ihr einen
  Besuch ab.* against *einen Besuch abstatten* ("to pay a visit"), *Sie fiel
  ihm in den Rücken.* against *jemandem in den Rücken fallen* ("to stab in the
  back"), and the French *Il s'en est pris à son frère.* against *s'en prendre
  à* ("to blame"). Each must be confirmed with a citation-form Gloss.
- **Literal-use controls** — *Tagliò la corda del pacco.* against *tagliare la
  corda*, *Sie nimmt das Kind auf den Arm.* against *jemanden auf den Arm
  nehmen*, *fare le cose fatte bene* against *fare bene*, whose senses include
  Wiktionary's "Used other than figuratively or idiomatically" marker, *Er
  hielt den Mund des Kindes zu.* against *den Mund halten*, and the French
  *Tenons-nous-en aux faits.* against *en fait*. The words are meant literally,
  so each must return `literal_use`.
- **Ambiguous controls** — the comparative *rispetto a* ("compared with"),
  whose dictionary senses list only "with respect to" and "in relation to", and
  *casa isolata* for a remote house beyond the hills, whose senses list only
  "detached house" and "homestead", and the French *Elle s'en fait pour lui.*
  against *en fait*, where the clitic *en* plus *fait* forms *s'en faire* ("to
  worry"). No candidate sense fits, so each must return `ambiguous` rather than
  a Gloss from context.
- **Lemma-card controls** — *gamba* and *Arm*. Each records the idiom sentence
  and the idiom-free sentence the anchor's own card must use instead. With the
  language's Idiom switch on, the command runs Study's avoidance rule over both
  sentences and checks that the rule prefers the idiom-free sentence for the
  anchor. A control whose language needs syntax records the analyzed tokens of
  both sentences in the case set's `lemma_card_analyses`, keyed by case ID; a
  control without them is split into words with the same surface form and lemma,
  which is enough for an ordered-match language. The German rule anchors a verb
  entry on its verb, so *Arm* records the nouns, parts of speech and heads of
  both sentences. A lemma-card control whose idiom sentence carries no candidate
  for its headword is reported as *inconclusive*, not passed or failed: it proves
  nothing either way, and the operator's verdict stays blank. A control whose
  idiom sentence does match keeps its pass or fail.
- **Cross-clause negatives** — *Er gab den Auftrag ab, weil sie den Löffel
  ablegte.* holds *den Löffel* and *abgeben* in two clauses against *den Löffel
  abgeben*. The case records the analyzed tokens (surface form, lemma,
  part of speech, dependency and head) because a raw sentence cannot express
  the dependency chain. The matcher alone checks it with no provider call: it
  passes only when the dictionary index carries the headword, the analysis
  carries its matching words, and the matcher yields no candidate for it, so a
  token window that joined the clauses would fail it. Missing the entry or a
  word makes the check *inconclusive* rather than a false pass.

`idiom-review-v6` adds the Greek cases:

- **Clitic idioms** — *μου τη δίνει* ("to get on someone's nerves"), with the
  second-person *σου τη δίνει* proving the weak-pronoun class of ADR 0188 §5,
  *την πάτησα* ("to get caught out") and *τα φτιάχνω* ("to make up"). The weak
  pronoun and the object clitics belong to the headword. Their senses are
  provisional reviewed data until `nlp/reviewed_idioms.json` carries the
  entries.
- **Literal-use controls** — *Τα έφτιαξα μόνος μου.* against *τα φτιάχνω*,
  where the pronoun is literal, and *άκου τι έχω να σου πω* against *τι να σου
  πω*, where the matcher pairs the idiom's words (ordinals 7, 9, 10, 11) across
  *έχω* within the gap bound but the clause means "what I have to tell you".
  Both must return `literal_use`. The *τι να σου πω* case is the guard for the
  confirmed false positive: it is latent today only because the index has no
  Greek idiom entry, and #3954 must keep it passing when it adds Greek clitic
  Idioms (spec #3926 user story 25).

Every provider case carries language, headword, matched forms, one
representative sentence, frozen dictionary senses, and its expected outcome. A
positive case also carries an expected Gloss; a literal-use or ambiguous
control must not. A positive case may list `gloss_excludes`: sentence words,
such as the verb that governs the idiom, its confirmed Gloss must not
contain. A cross-clause negative carries the analyzed tokens instead of
evidence; a lemma-card control whose language needs syntax records the analyzed
tokens of both sentences in the case set's `lemma_card_analyses`, keyed by case
ID. `loadIdiomCaseSet` rejects a set that misses a language,
review class or required field.

### Sample mode

The sample is 30 distinct confirmed idiom cards from one Book in the requested
language. The command reads the Book's stored Idiom candidate headwords — the
headwords with at least one candidate in the Book's current analysis — at the
current idiom index version, so it never counts on the fly and never trusts a
Book whose counts are stale or still being rebuilt. It orders the headwords by
a SHA-256 of the Book ID, seed and headword, so the same Book and seed give the
same order regardless of database order. It then confirms each headword through
the same operation Study uses to prepare an Idiom's material: Study's sentence
choice, restricted to the Book, and the same provider request, with the
language's switch treated as on. It stops at 30 confirmed. An item counts as
confirmed only when Study accepts the Gloss: it cites a dictionary sense and
carries the sentence translation. Items returned as `literal_use`, `ambiguous`,
unresolved, an invalid response or a provider error, and items whose usable
sentences lie only outside the Book's Read text, are listed under "Not
confirmed" with their reason; a Book with no Read text confirms nothing. Every read runs in one read-only transaction that
is always rolled back. Nothing is written and no assessment is recorded.

The report quotes each sampled item's representative sentence; commit it under
the same source-rights review as any other review excerpt.

### What the idiom report contains

The report header pins the provider, prompt contract, matcher version and gap
bound. For each case it shows the headword, matched words, representative
sentence, provider outcome, raw Gloss, and automatic checks:

- **outcome is `confirmed`** — a positive case passes only when the provider
  resolved a Gloss.
- **Gloss leaves out the excluded sentence words** — a positive case with
  `gloss_excludes` passes only when its confirmed Gloss contains none of them
  as a whole word, ignoring case. It is not applicable when the case was not
  confirmed.
- **card is omitted (`literal_use` or `ambiguous`)** — a literal-use or
  ambiguous control passes when the provider returned either kind, because
  both keep the card out of the deck (ADR 0115). An unresolved answer with no
  kind, an invalid response or a provider error fails.
- **lemma card moves off the idiom sentence** — a lemma-card control passes when
  Study's avoidance rule prefers its recorded card sentence for the anchor: the
  anchor is inside an Idiom candidate in the idiom sentence and outside every
  candidate in the lemma-card sentence. A tie, where neither sentence is a
  candidate or both are, fails. The failure names the sentence the rule observed.
  A control whose idiom sentence carries no candidate for its headword, because
  the current matcher cannot see that Idiom yet, is reported as *inconclusive*
  with that explanation; it proves nothing either way and leaves the operator's
  verdict blank.

The sample header names the Book, language and seed and counts the distinct
Idiom candidates the stored counts held, how many were sent and how many were
confirmed. Each confirmed item shows its headword, matched words, representative
sentence, Gloss, translation and sentence translation; each item the provider
did not confirm shows its outcome and reason. Every case and confirmed sample
item leaves a blank reviewer verdict; the command never judges citation form or
meaning. The meaning verdict is one of three grades:

- **correct** — the Gloss fits the sense the sentence uses;
- **near-miss** — close to that sense and would not mislead a learner about the
  sentence, but a careful reviewer would word it differently;
- **misleading** — teaches a meaning the sentence does not have.

### Gate

Italian idiom cards stay off until a committed report shows all of
([ADR 0115](../adr/0115-idiom-review-gate-tolerates-near-misses.md)):

- every positive case is confirmed with a citation-form Gloss;
- every lemma-card control passes;
- the sample contains 30 confirmed cards;
- no card, in a control or the sample, teaches a misleading meaning;
- at most 3 cards, across the controls and the sample, are near-misses.

A literal-use or ambiguous control whose card is omitted passes. One whose
card is confirmed fails its automatic check, which flags the card for grading;
the gate then counts it like any other card. The report states this gate and leaves the final verdict to the operator. The
case set stays frozen at `idiom-review-v6`: a failed review does not add its
failures as cases. Reports written before ADR 0115 used a zero-tolerance gate
and are not re-graded.

### Reports

- [Contextual Gloss v15 baseline](contextual-gloss-v15-baseline-2026-10-29.md) —
  baseline pending; the implementation environment had no configured provider.
- [Contextual Gloss v16 review, 2026-11-07](contextual-gloss-v16-2026-11-07.md) —
  gate failed on the *fern-sehen* `lemma_mismatch` case; v16 does not roll out.
- [Contextual Gloss v17 review, 2026-11-09](contextual-gloss-v17-2026-11-09.md) —
  gate failed: the codec rejected a blank `translation` on *kauft … ein*.
  Superseded by the re-run below.
- [Contextual Gloss v17 re-run, 2026-11-09](contextual-gloss-v17-2026-11-09-rerun.md)
  — after the codec accepted a blank `translation` on an omitted answer; gate
  passed, v17 approved (#2354).
- [English target alignment quality review](english-target-alignment.md) —
  configured-model review pending.
- [Idiom card v1 review, 2026-11-08](idiom-review-2026-11-08.md) — gate failed
  on three wrong-meaning sample cards; Italian idiom cards stay off (#2378).
- [Idiom card v2 review, 2026-11-08](idiom-review-v2-2026-11-08.md) — gate
  failed on four case checks and a sample of 1 confirmed card; Italian idiom
  cards stay off (#2385).
- [Idiom card v2 re-run, 2026-11-08](idiom-review-v2-2026-11-08-rerun.md) —
  after #2387; gate failed on the *fare bene* literal control and two
  wrong-meaning sample cards; Italian idiom cards stay off (#2389).
- [Idiom card v3 review, 2026-11-08](idiom-review-v3-2026-11-08.md) — at the
  deployed `low` setting; gate failed on the *fare bene*, *rispetto a* and
  *casa isolata* controls and one wrong-meaning sample card (*casa isolata*);
  Italian idiom cards stay off (#2389).
- [Idiom card v3 review at `medium`, 2026-11-08](idiom-review-v3-medium-2026-11-08.md)
  — diagnostic run; gate failed on the *fare bene* control, *casa isolata*
  returned as `literal_use`, and the same wrong-meaning sample card (#2389).
  Both v3 reports were graded under ADR 0114's zero-tolerance gate and are
  superseded by the run of record below.
- [Idiom card v3 run of record, 2026-11-08](idiom-review-v3-gate2-2026-11-08.md)
  — at `medium`, under ADR 0115; gate passed with 3 near-miss control cards and
  no misleading card. Italian idiom cards may be enabled (#2389).
- [Contextual Gloss v22 French baseline, 2026-12-13](contextual-gloss-v22-french-2026-12-13.md)
  — first French Gloss measurement on `gloss-review-v3`: 9/9 French cases
  correct; the other 25 match the v22 run of record (#3912).
- [Idiom card French baseline, 2026-12-13](idiom-review-v5-fr-2026-12-13.md)
  — first French idiom measurement on `idiom-review-v5`, without a Book
  sample: 3/3 French cases correct, both *en fait* clitic controls omitted
  (#3912).
- [Contextual Gloss v22 Greek baseline, 2026-12-13](contextual-gloss-v22-greek-2026-12-13.md)
  — first Greek Gloss measurement on `gloss-review-v4`: 5/5 Greek cases
  correct; the other 34 match the French baseline within run-to-run variance
  (#3945).
- [Idiom card Greek baseline, 2026-12-13](idiom-review-v6-greek-2026-12-13.md)
  — first Greek idiom measurement on `idiom-review-v6`, without a Book sample:
  4/4 clitic positives confirmed (including the weak-pronoun *σου τη δίνει*),
  both Greek controls omitted, and the *τι να σου πω* matcher false positive
  confirmed but latent (#3945); #3954 owns the guard when it adds Greek clitic
  Idioms.

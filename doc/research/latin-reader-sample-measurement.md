# Latin reader pilot: measuring preparation routes on a sample (agent part)

Ticket: [Task: measure preparation routes, including trained taggers, on a sample of the pilot reader](https://github.com/justin-hayes/mouseion/issues/3867),
on the map [Wayfinder: Latin graded reader pilot](https://github.com/justin-hayes/mouseion/issues/3857).
This is a throwaway research branch that is never merged. It holds aggregates and scripts only, with no tool output and no
treebank text.

**Status.** Done. The human gold and timed review groups were dropped (the driving dev can't hand-annotate Latin at
gold level), so accuracy is measured on a **proxy**: held-out classical prose from existing gold treebanks, chiefly
Caesar and Cicero. See [Proxy evaluation](#proxy-evaluation-held-out-treebank-gold). Numbers in the reader sections
below are still *agreement between tools*, not accuracy.

## Sample

- **Text:** *Fabulae Faciles*, Gutenberg `files/8997/8997-8.txt` (SHA-256 `a647a4a1…5d13d47`, verified). `extract.py` reads
  lines 323–1883 and drops the English summaries, story headings, section titles and illustrations. It finds 100
  sections, numbered `1`–`100` with `II.` read as 11, none missing or duplicated, 11,118 words. It maps acutes to
  macrons.
- **Sample:** §§69–73 (*The Sowing of the Dragon's Teeth* to *The Return to the Argo*). It has 30 sentences, 733 tokens and
  641 words, with many participles (ablative absolutes, *ortā lūce*, *portīs apertīs*), indirect speech
  (*nesciēbat … fīliam suam auxilium eī dedisse*, *nec dubitābat quīn …*) and coordination.
- **Tokenisation (`skeleton.py`):** words and punctuation. The only enclitic in the sample is *galeīsque*, split as
  *galeīs* + *que*. Sentences end at `.?!`.

## Acute-to-macron check (against the 1903 scan)

- **Scan:** archive.org `ritchiesfabulaef00ritc_0`, confirmed as Longmans, New York, 1903. §§69–73 are on leaves n64–n67
  (pp. 39–42), compared word by word from the page images.
- **Result:** the print has 449 long marks and the digitisation has 449 acutes, at identical letter positions in all 346
  marked words. No acute marks a short vowel, no print macron is missing, and there are no other word-level or
  punctuation differences. One reading (*Quō* in §73) is on a damaged glyph.
- **Print conventions:** the print marks hidden quantities (*māgnopere*, *īnfēcit*, *īnsciente*, *cōnsilium*) and Greek
  names (*Iāsōn*, *Mēdēa*, *Argō*, *Pȳthia*). It leaves diphthongs unmarked and puts macrons on capitals (*Ēius* §6,
  *Ōlim* §15). The mapping therefore reproduces the print and does not correct it.
- **Whole file:** in the 100 sections every acute sits on a vowel, and `áéíóúý`/`ÁÉÍÓÚ` → macron covers them all. The
  other diacritics (ä, ö, ü, è, ë, ÿ) occur only in the English front matter, notes and vocabulary.
- **Limit:** this is one reader's pass over 5% of the text, with sections 6, 15 and 20 spot-checked.

## Long vowels and what each tool needs

**No tool should receive macrons.** On macron input, a tool's agreement with the other tools drops by 15–25 points on
lemma and by up to 20 on UPOS. Between the macron and the plain run, a tool changes lemma, UPOS or FEATS on 302–376 of
733 tokens.

| Tool | Best input |
|---|---|
| LatinCy lg and trf | macrons stripped, `v`→`u` (its own `normer` also maps j→i) |
| Stanza `perseus`, LatinPipe | macrons stripped, `v` kept |
| Collatinus (Qt and PyCollatinus) | macrons stripped; it returns "unknown" for *diēs* |
| Morpheus | macrons stripped; it is case-sensitive, so run both the form and its lower-case and take the union |
| Whitaker's Words | plain input |

The best-input choices rest on agreement between tools, so they are a proxy. The converter must re-attach the
reader's macron FORM after tagging.

## Route (a): trained taggers

| Tool | Pin | Output shape |
|---|---|---|
| LatinCy `la_core_web_lg` 3.9.8 | HF `latincy/la_core_web_lg@eef57207` | UD; XPOS is LatinCy's own (`noun`, `verb/deponent`) |
| LatinCy `la_core_web_trf` 3.9.9 | HF `latincy/la_core_web_trf@8e4accad` | UD |
| Stanza 1.15.1 `la/perseus` | `conll17` pretrain | AGDT 9-position XPOS, but UD FEATS and DEPREL; XPOS and FEATS are predicted separately and can disagree |
| LatinPipe | code `ufal/evalatin2024-latinpipe@cb25e7d0`; weights HF `bowphs/latinpipe-evalatin@0e1ef4f9` (10.4 GB) | **AGDT throughout**: POS and morphology letters, AGDT relations with `_CO`, AuxX, AuxK, COORD, AuxV, AtvV and PNOM |

- **LatinCy's `lookup_lemmatizer`:** it is the only pipe that reads a lookup table (`la_latincy_lookups`), and it was
  disabled. `harmonizer` embeds one short hand-written list of deponent lemmas, which affects XPOS and AUX only; I note
  it under the emit-verbatim test, and it is not a copied NC resource.
- **LatinCy environments:** the two wheels cannot share a venv, because lg's patch of `HFShim.from_bytes` breaks the trf
  tokenizer.
- **LatinPipe:** it ran on CPU in about 90 s. The HF repo has no licence and no model card, and its training set includes
  `la_giuseppe`, which I could not identify. That is admissible under the lineage ruling (learned output, whatever the
  model's licence), but worth asking the author about before the corpus depends on it.
- **Agreement (plain input):** all six runs agree on the lemma for 62% of tokens and on UPOS for 72%. Pairwise lemma/UPOS
  agreement among LatinCy trf, Stanza `perseus` and LatinPipe is 88–90% / 90–96%. LatinCy lg and trf agree 94% / 98%,
  so they are not independent. Stanza `proiel` trails at about 80% UPOS against every other tool.

## UD-to-AGDT conversion loss (scheme A from a UD tagger)

**Method.** I wrote a throwaway `ud2agdt.py` converter. I measured it on UD_Latin-Perseus (`63aba6ff`) against its own
AGDT source, PerseusDL treebank_data v2.1 (`bf4334f0`). 2,012 sentences and 24,024 tokens aligned. The converter never
reads UD-Perseus's XPOS. The input is perfect UD, so the numbers below are a floor on the loss.

| | Result |
|---|---|
| 9-position postag exact | 94.1% |
| DEPREL exact | 90.4% (90.9% as Mouseion reads it: category + `_CO`) |
| UAS / LAS | 92.2% / 85.4% |
| Fields a reviewer edits per 100 tokens, from perfect UD | ≈ 23 (5.9 postag, 7.8 head, 9.6 relation) |
| Sentences with at least one error | 77% |

**Losses inherent to UD**, at about 7.7 relation and 3.5 head errors per 100 tokens:
- OBJ vs ADV (UD `obl`), the largest single loss.
- AuxY/AuxZ vs ADV (`advmod`): AuxY recall 44%, AuxZ 57%.
- ATV/AtvV/OCOMP/PNOM vs OBJ (`xcomp`): ATV recall 20%, OCOMP and AtvV 0%.
- Apposition and ExD.
- Whether a dependent of a coordination is shared or private, which UD cannot express.
- In the postag: the `a`/`p` determiner split, deponent voice, and superlative degree.

**Losses from my quick converter:** about 1.9 relation, 3 head and 0.5 postag errors per 100 tokens, mostly
punctuation and COORD placement.

**Implication.** Conversion leaves unflagged errors in most sentences, so every token still needs reading. It saves
typing, not reading. LatinPipe and the LLM produce AGDT natively and skip this loss altogether.

**What Mouseion reads.** OLA's Latin CoNLL-U has an empty XPOS column and puts AGDT letters in FEATS. Mouseion's
construction detectors read the relation (base category plus the `_CO` flag), HEAD, lemma, UPOS, and VerbForm, Mood,
Case, Tense, Aspect, Gender and Number. The converter writes the 9-position XPOS and OLA-style FEATS.

## Route (b): dictionary and rule lemmatisers

| Tool (pin) | Covered | Lemmas/token mean | Lemma+morph/token mean | Single lemma |
|---|---|---|---|---|
| Whitaker's Words `mk270/whitakers-words@e958a5bb` | 95.6%; the 28 misses are all proper names | 1.36 | 2.95 | 67.5% |
| PyCollatinus 0.1.6 | 100%; it always answers, so this says little | 1.71 | 3.80 | 54.1% |
| Morpheus `perseids-tools/morpheus@ab6898ff` (`cruncher -L`) | 99.8% | 1.41 | 2.57 | 68.1% |
| Collatinus 11 LASLA tagger (`biblissima/collatinus@e1fef788`) | 640/641, one in-context pick each | 1 | 1 | — |

- **Combined:** taking the union of Whitaker, PyCollatinus and Morpheus, 45.9% of tokens have a single lemma, and no
  token is left without a candidate.
- **Tagger agreement:** the tagger's pick is among the candidates for 95–100% of the tokens each tool covers. On the
  612 tokens all three tools cover, it agrees with all three on 569.
- **Building the tagger:** the Qt Collatinus builds headless by linking its GUI-free core (`LemCore`, `Lemmatiseur`,
  `Tagueur`) into a small `QCoreApplication` that calls `Tagueur::tagTexte`, with no X server. It merges *galeīsque*
  into one row.
- **Still needed:** gold-lemma-in-candidates and "does (b) catch (a)'s or (c)'s lemma errors" wait for the gold.

## Route (c): LLM proposal

- **What was done:** Claude proposed the full AGDT annotation blind, with no tools, for all 733 tokens, in about
  5 minutes. It passes the structural checks: one root per sentence, no cycles, and valid AGDT XPOS and relations.
- **Prior art:** CLTK 1.5 has no `LatinGenAIPipeline`; it first appears in CLTK 2.x. I read v2.5.0
  (`51dab19e`, `src/cltk/genai/prompts.py`). It runs in two stages, morphology and then dependencies on a frozen token
  table, with a float confidence per field. I kept the two stages and wrote categorical `ConfHead`/`ConfRel` in MISC
  only where unsure.
- **Confidence:** 23 of 733 tokens are flagged, 6 of them low. This understates the real doubt.
- **Untested conventions:** lemma spelling (lower-case, no macrons, `sum1`, `sui`) was not checked against OLA, which
  keeps its editions' `v`/`j`. The scorer normalises spelling away. Asyndetic clauses are rooted on a semicolon COORD;
  OLA may do this differently.

## NC-treebank overlap (lineage ruling, point 5)

- **Coverage:** all 100 sections, against UD Latin Perseus, PROIEL, ITTB, LLCT, UDante and CIRCSE (HEAD of 2026-11-10,
  commits in the scratch results), Perseus AGDT v1–v2.1, and LASLA (`CIRCSE/LASLA`: 242 files, 95,732 sentences,
  CC BY-NC-SA 4.0).
- **Exact matches:** none. No treebank contains Ritchie's text: *Perseus filius erat Iovis*, *Argonautae* and *Acrisius*
  have 0 hits anywhere.
- **Near matches (a shared run of 8 or more tokens):** three, all Virgil quotations matching LASLA.
  - §92 s2 matches *Aen.* 1.52–54 with 16 tokens.
  - §97 s8 matches *Aen.* 4.277–278 with 13 tokens, and a parallel passage in *Aen.* 9 with 10 tokens.
  - Under the ruling, those two sentences are annotated without NC-trained taggers.
  - The sample (§§69–73) has no hits.
- **latincy-readers' `LatinUDReader`** (v1.9.0 `2a625f2`): it loads the six UD treebanks correctly, and its sentence
  counts match a direct parse. It does not cover LASLA or the AGDT XML, so it is not enough for this check on its own.

## latincy-readers' correction overlay as the review store

- **Verdict:** not recommended as the store. Borrow its ideas instead: per-field `was`/`evidence` records and a
  sentence-context anchor.
- **What it stores:** one JSON record per token and field, with `was`, `evidence` and an anchor.
- **What it lacks:**
  - It refuses `head`.
  - It cannot record "reviewed, accepted as-is".
  - It validates no AGDT tags.
  - It re-tokenises and normalises forms (`diēs` → `dies`, `vēnit` → `uenit`) and mints its own token ids.
- **Alternative:** its `.conlluc` `extract_corrections` handles `head` but keys by sentence index, and nothing calls it.
  A CoNLL-U diff keyed by `sent_id` and token index, plus `Proposer`/`Review` MISC keys, is simpler.

## Proxy evaluation (held-out treebank gold)

Ritchie wrote *Fabulae Faciles* as preparation for Caesar, so each pipeline is scored on held-out classical prose from
existing gold treebanks. This is measurement only: the gold's NC licences don't matter, and only aggregates are recorded
here, with no treebank text and no per-token gold.

### Gold sets and what is held out

| Set | Source | Scheme | Tokens |
|---|---|---|---|
| `proiel_att_test` | UD_Latin-PROIEL test, Cicero *Ad Atticum* | UD (PROIEL), no punctuation | 3,116 |
| `proiel_bg_test` | UD_Latin-PROIEL test, Caesar *BG* | UD (PROIEL), no punctuation | 2,114 |
| `agdt_prose_heldout` | LatinPipe's AGDT training corpus (`la_giuseppe`), non-UD-Perseus prose: Sallust, Cicero *Cat.*, *Res Gestae*, Suetonius, Tacitus, a little Caesar | AGDT | 4,752 |
| `agdt_caesar` | AGDT 2.1, Caesar *BG* 2 | AGDT | 1,564 |
| `lasla_bg_sample` | LASLA Caesar *BG*, every 10th sentence | lemma + morphology, no syntax | 4,294 |

PROIEL *BG* dev and *De officiis* test were also scored; they agree with the sets above.

What each model trained on, from primary sources:
- **LatinPipe** (`bowphs/latinpipe-evalatin`): `la_giuseppe`, a random sentence split of 19 AGDT-scheme documents
  (`bowphs/latin_experiments@ef7a0a9`). It never saw PROIEL or LASLA. Its AGDT test split is the same works, not the
  same sentences, so the AGDT numbers flatter it a little.
- **LatinCy trf 3.9.9**: the harmonised UD treebanks (train splits) plus LASLA dev and test. Which LASLA authors went
  in is unpublished, so Caesar may have been seen. A probe (LASLA-flagged vs clean sentences) shows no exposure gap,
  but it can't rule exposure out.
- **Stanza `perseus`**: UD-Perseus train.
- **Collatinus 11 tagger**: all of LASLA, Caesar included.
- **Claude**: may have seen any public treebank in pretraining. It recognised the texts, not their annotations.

No set is held out for every pipeline on Caesar. Each pipeline is compared with LatinPipe on the **intersection of both
pipelines' held-out tokens**, with a paired sentence bootstrap (95% CI). The headline sets are `proiel_att_test`
(held out for all four taggers; lemma and POS) and the LatinPipe-test part of `agdt_prose_heldout` (lemma, POS and LAS
in AGDT space; 2,285 tokens also held out for LatinCy and Stanza). Lemmas are compared after a documented normaliser
(case, v/u, j/i, homograph digits, a small alias table), which moves scores by 1–2 points. UPOS is read from the AGDT
POS letter wherever a tool derives its UPOS from it. "No worse" means the CI's lower bound is at least −2 points; #3871
set no margin, so this margin is the measurement's own choice.

### Floor comparison against LatinPipe

Accuracy %, difference to LatinPipe [95% CI].

`agdt_prose_heldout`, LatinPipe-test part (2,285 tokens; Collatinus on its 679 clean tokens):

| Pipeline | Lemma | POS letter | LAS |
|---|---|---|---|
| LatinPipe | 90.8 | 96.4 | 70.0 |
| LatinCy trf (→ `ud2agdt`) | 93.6 (+2.8 [+1.4, +4.3]) better | 91.1 (−5.3) worse | 46.7 (−23.2) worse |
| Stanza `perseus` (→ `ud2agdt`) | 89.0 (−1.8 [−3.1, −0.4]) worse | 91.6 (−4.8) worse | 34.5 (−36.0) worse |
| Collatinus tagger | 89.4 (+1.0 [−2.0, +4.4]) no worse | 89.2 (−8.2) worse | none |
| LatinPipe + LatinCy lemma | 93.6 (+2.8) better | 96.4 (same) | 70.0 (same) |
| **Ensemble:** LatinPipe + LLM adjudication of flagged tokens | 94.5 (+3.7 [+2.6, +4.9]) better | 95.5 (−0.9 [−1.6, −0.2]) worse, within 2 | 69.8 (−0.1 [−0.4, +0.1]) no worse |
| Oracle (any tool right; not implementable) | 98.2 | 98.7 | 76.8 |

`proiel_att_test` (3,092 tokens, held out for all four):

| Pipeline | Lemma | POS letter |
|---|---|---|
| LatinPipe | 86.4 | 90.3 |
| LatinCy trf | 93.8 (+7.3 [+6.2, +8.5]) better | 94.6 (+4.3 [+2.9, +5.7]) better |
| Stanza `perseus` | 83.1 (−3.2) worse | 86.4 (−3.9) worse |
| Collatinus tagger | 89.6 (+3.3 [+2.0, +4.6]) better | 85.6 (−4.7) worse |
| LatinPipe + LatinCy lemma | 93.8 (+7.3) better | 90.3 (same) |
| **Ensemble** | 93.9 (+7.5 [+6.5, +8.4]) better | 89.2 (−1.1 [−2.0, −0.2]) worse, within 2 |

**LLM alone** (Claude proposing AGDT with no tools, on about 900-token subsets of three sets, against LatinPipe on the
same tokens):
- **Lemma:** no worse on AGDT (+1.2 [−0.8, +3.3]); better on Cicero's letters (+5.5) and Caesar *BG* (+6.4).
- **POS letter:** worse on AGDT (−3.7).
- **LAS:** much worse (−16.0; 61.0 without punctuation).
- **Speed:** about 21 s per 100 tokens.
- **Its own "unsure" flags:** 81% precision, but only 6% recall of errors.

On Caesar itself (PROIEL *BG* test, held out for LatinPipe and Stanza; LatinCy and Collatinus may have seen the text
through LASLA), LatinPipe scores 86.8 lemma and 94.1 POS letter. LatinCy's numbers there (94.2, 95.8) are an upper
bound. Detector-relevant morphology (VerbForm, Mood, Case, Tense, Aspect, Gender, Number) is strong for LatinPipe:
97.9–99.2 per feature on AGDT.

**Verdicts.**
- **Only LatinPipe's tree meets the LAS floor.** No other parser, head vote or adjudication reaches it. The best of
  them, a head-majority vote, is −3.8.
- **LatinCy is the best lemmatiser** on every set, ahead of LatinPipe by 2.8–7.5 points. Swapping its lemma into
  LatinPipe's analysis meets the floor on all three fields. After the swap, 1.6% of tokens carry a lemma whose own
  part of speech differs from LatinPipe's POS letter.
- **The LLM-adjudicated ensemble helps lemma only.** Its lemma decisions fixed 121 LatinPipe errors and broke 34 on
  AGDT, and fixed 245 and broke 10 on Cicero's letters. Its POS decisions did net harm (21 fixed and 40 broken on
  AGDT, mostly at medium confidence), and its 17 head changes were neutral. Its lemma gain over the free LatinCy
  swap is inconclusive: +0.9 [−0.1, +1.8] on AGDT and +0.2 [−0.5, +0.9] on the letters. Keeping only its lemma
  decisions on top of LatinPipe would meet the floor on all three fields, but that variant was defined after seeing
  the results.
- **Stanza `perseus` fails the floor** on every field. **Collatinus** helps lemma on the clean set, but it has no
  syntax and its POS is worse.
- **Cost of the ensemble:** about 17.5 s of adjudicator time per 100 flagged tokens, which is a lower bound. That is
  about 9–18 minutes for the whole reader (about 3,960 flagged tokens), plus about 4 minutes of LatinPipe.

### Why the converted UD parsers score so low on LAS

The 85.4 LAS converter ceiling above was measured against AGDT XML. Against `la_giuseppe` it is lower, because that
corpus (and LatinPipe) attaches AuxK to the clause root and the converter puts it on 0. Re-attaching AuxK to the root
gives a realistic ceiling of about **80.5 LAS** on these documents. LatinCy never emits `obl:arg`, which costs about
3.6 more points. Neither explains the gap: LatinCy's 46.7 and Stanza's 34.5 sit far below 80.5, and the shortfall is
head error spread across all relation groups and sentence lengths. Running LatinCy and Stanza on UD-Perseus test would
settle parser vs convention, and it was not run. For the pipeline choice this doesn't matter, because nothing beats
LatinPipe's native AGDT tree.

### Disagreement as an error signal

Four voters: LatinPipe, LatinCy, Stanza and the Collatinus tagger, on normalised lemma and POS letter. The head flag
fires where LatinCy's and Stanza's converted trees agree with each other and differ from LatinPipe's. Held-out tokens,
punctuation excluded, precision / recall of LatinPipe's errors:

| Flag | Flagged share (AGDT / letters) | Lemma errors (AGDT) | POS errors (AGDT) | LAS errors (AGDT) |
|---|---|---|---|---|
| Lemma disagreement | 23.9% / 23.6% | 40 / 89 | 8 / 49 | 29 / 23 |
| POS-letter disagreement | 20.7% / 21.5% | 16 / 31 | 14 / 68 | 33 / 22 |
| Head (LatinCy + Stanza vs LatinPipe) | 9.6% / n/a | 12 / 10 | 3 / 6 | 48 / 16 |
| Union of the three | 40.3% / 33.9% | 25 / 95 | 8 / 76 | 33 / 44 |

On Cicero's letters, lemma disagreement has 51% precision and 89% recall of LatinPipe's lemma errors.

**Lemma disagreement is a usable signal.** It flags about a quarter of tokens and catches about 89% of LatinPipe's
lemma errors, or 78% of those left after the LatinCy swap (precision 15–21%). POS disagreement catches 68–90% of POS
errors. **No flag is useful for syntax.** LatinPipe's LAS error rate is already 30%, and tree errors are mostly
invisible to disagreement. Holding flagged tokens back from Study would withhold about a quarter of tokens to avoid
most wrong lemmas, at 15–50% precision.

**Reader sample** (641 words, the same voters on the route (a)/(b) outputs): the union flags 35.7% [31.9, 39.5].
Counting only lemma or POS disagreement, it flags 28.7% [25.5, 31.7], against 34.1% on AGDT and 34.2% on the letters.
The flags cluster on these classes:

| Class | Flagged |
|---|---|
| Capitalised non-initial words (proper names) | 79%, mostly lemma (Iaso/Iason) |
| Participles | 68% |
| Pronouns and determiners | 47% |
| Adverbs | 43% |
| Finite verbs, nouns and *sum* | 25–30% |

The adjudicated ensemble changes 7.5% of the sample's lemmas, matching AGDT's 7.0%. It changes 5.1% of postags and
1.2% of heads.

### The reader against the proxy

These are estimates, not a guarantee.
- **Easier:** Ritchie's sentences are short, with simple vocabulary and syntax built for learners. The tools disagree
  5–6 points less on the reader than on the proxy (CIs separated).
- **Harder:** mythological and Greek proper names are dense, and they are the reader's hottest flag cluster. The tools
  were trained on classical authors, not on school Latin. Macrons must be stripped before tagging (see above).
- **Expected accuracy:** on balance, the proxy should be a mild underestimate for lemma and POS. That puts roughly 94%
  lemma, 96% POS letter and 70% LAS for LatinPipe with LatinCy's lemmas.
- **Caveat:** the reader sample is 30 sentences, so its interval is wide.

### What this hands to the pipeline choice

- **LatinPipe** provides the tree, POS and morphology. It is the only floor-meeting parser.
- **LatinCy trf** (no lookup lemmatiser) provides the lemma. It is better than LatinPipe's own on every set.
- **An LLM lemma adjudicator** on disagreement tokens is an optional step. It is not shown to beat the plain LatinCy
  swap, so it doesn't earn its cost yet. Its POS and head decisions should not be taken.
- **Lemma disagreement** among the four taggers is the per-token error signal to record in MISC.

## Scripts here

`extract.py`, `skeleton.py`, `ud2agdt.py`, and for the proxy `proxy/build_gold.py` and `proxy/score.py`. The sample-gold scripts `build_gold.py` and `score.py` are kept for a later human gold. The full per-agent results with pins, logs and
tool outputs are kept outside the repo, in the session's scratch directory.

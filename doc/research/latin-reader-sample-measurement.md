# Latin reader pilot: measuring preparation routes on a sample (agent part)

Ticket: [Task: measure preparation routes, including trained taggers, on a sample of the pilot reader](https://github.com/justin-hayes/mouseion/issues/3867),
on the map [Wayfinder: Latin graded reader pilot](https://github.com/justin-hayes/mouseion/issues/3857).
This is a throwaway research branch that is never merged. It holds aggregates and scripts only, with no tool output and no
treebank text.

**Status.** The agent half of the measurement is done. The human gold and the review timings are still to come. Until
they arrive, every accuracy number for routes (a), (b) and (c) below is *agreement between tools*, not accuracy.
`score.py` produces the accuracy table once the gold exists.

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

## Human half: how the gold and timings are produced

- **Groups:** the sample is split into six groups of 120–124 tokens each (5 sentences), balanced by length (`build_gold.py`).
- **Gold:** the union of the reviewed groups is the gold. Each route's headline accuracy is taken on the groups that
  did not start from it.

| Group | Starts from | Measures |
|---|---|---|
| A | forms only | (d) hand annotation |
| B | forms plus the route (b) candidate sheet, with the tagger's pick starred | (b) |
| C | Claude's AGDT proposal | (c) |
| D | LatinCy trf → `ud2agdt.py` | (a), scheme A by conversion |
| E | LatinCy trf native UD, corrected to UD gold, then converted and corrected to AGDT | (a), scheme B, plus the cost of conversion on its own |
| F | LatinPipe AGDT | (a), scheme A with no conversion |

`score.py` scores every route in AGDT space: lemma, the exact postag and each of its positions, UAS and LAS. It also
scores LatinCy against the group E UD gold (scheme B), reports route (b)'s gold-in-candidates per tool, and gives
minutes per 100 tokens per group. It was tested end to end on dummy gold.

## Scripts here

`extract.py`, `skeleton.py`, `build_gold.py`, `score.py`, `ud2agdt.py`. The full per-agent results with pins, logs and
tool outputs are kept outside the repo, in the session's scratch directory.

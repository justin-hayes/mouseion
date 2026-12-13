# Italian Clitic-on-Verb MWT Forcing Evidence

This is the spike for #3882. It asks one question: when a tokenizer
post-processor marks an Italian clitic-on-verb form as a Multiword token,
does the pinned Stanza MWT expander split it correctly? It replays the
committed #3874 golden corpus and a set of homograph probes through the
real Mouseion NLP producer, with and without forcing. No production
code changes with this report; #3883 decides what to implement.

## Provenance

- Corpus: `nlp/tests/testdata/italian_golden_corpus.json` (90 strings,
  13 categories, 386 targets), landed by #3874.
- Stanza: `1.15.1`; processors `tokenize,mwt,pos,lemma,depparse,ner`;
  NER package `fbk`. The MWT model is the Italian `combined` package
  (`it/mwt/combined.pt`).
- Producer: the real `mouseion_nlp.producer.Producer`, with only the
  pipeline construction changed: the same `stanza.Pipeline` the producer
  builds, plus a `tokenize_postprocessor` (the way
  `producer.py::_stanza_pipeline` wires the French and German
  post-processors).
- Measured: 2026-12-13, on the #3882 worktree.
- Harness: a scratch script. Like the Livy scale check, it was not
  committed; Method below is complete enough to rebuild it. Rebuild and
  run it with
  `STANZA_RESOURCES_DIR=<provisioned> HF_HOME=<provisioned> PYTHONPATH=nlp/src:gen/python .venv/bin/python <harness>.py`;
  it replays the corpus and probes through the real producer under the
  post-processor in Method. It has no SKIP path: without the provisioned
  pinned Italian models at
  `~/.cache/scratch/italian-probe/stanza_resources` it cannot run, and
  the committed report is left unchanged.
- Models were loaded once per variant, not per document.

## Method

Three runs over the same input:

1. **Baseline** — the production pipeline (no Italian post-processor),
   reused from the #3872 probe output; its entry texts are byte-identical
   to the committed corpus.
2. **Targeted forcing** — mark a token as a Multiword token when its
   casefolded surface is one of the corpus's clitic hosts (the closed
   list below). The post-processor returns `(word, True)`; Stanza then
   runs the MWT model on that token.
3. **Broad forcing** — mark any token that ends in a clitic-pronoun
   suffix (`-mi -ti -si -ci -vi -lo -la -li -le -ne -gli -glie-*`,
   `-sene`, doubled chains) with a stem of at least two characters. This
   POS-free suffix rule is the selector a tokenizer post-processor could
   plausibly use without a lexicon; it measures the false-split risk.

For each clitic host, the run reports the MWT written form, the expanded
words, and each word's canonical lemma and UPOS from the producer. The
homograph probes are eleven short sentences where a clitic-looking
surface is an ordinary word (`Il fallo dell'arbitro …`, `Il pane …`,
`La stazione …`, `La sorella …`, `La tentazione …`, `La stella …`,
`Nulla …`, `La mente …`, `Finalmente …`, `Il cavallo …`,
`Ho mangiato una mela.`).

## Counts

| Measure | Count |
| --- | ---: |
| Corpus strings replayed | 90 |
| Clitic-on-verb host occurrences | 24 |
| … of which are reviewed targets | 22 |
| Baseline hosts already split by the MWT model | 8 |
| Hosts split when targeted-forced | 24 |
| Targeted-forced targets whose host word has the target lemma | 20 / 22 |
| Targeted-forced targets whose host word has the target UPOS | 21 / 22 |
| Homograph probes | 11 |
| Broad-rule new non-host splits on the corpus | 70 spans, 37 surfaces |
| Broad-flagged non-host candidates the model left single | 27 |

The pinned MWT expander splits every marked host. Forcing alone does not
give the desired identity: *dillo* expands to `di/ADP + lo/PRON`, and
*smettila* to `smettere` where the corpus reviews `smetterla`.

## Per-form results

"Baseline" is the production analysis. "Forced" is targeted forcing;
`+` separates the expanded words and each word carries `lemma/UPOS`. The
last column compares the host word's lemma and UPOS with the reviewed
target.

| Entry | Written form | Baseline | Forced expansion | Target match |
| --- | --- | --- | --- | --- |
| encl-01 | *mangiarlo* | `mangiar/mangiare/VERB + lo` | `mangiar/mangiare/VERB + lo/PRON` | *mangiare* VERB — yes |
| encl-02 | *dandoglielo* | `dandoglielo/dandogliere/VERB` | `dando/dare/VERB + glie/gli/PRON + lo/PRON` | *dare* VERB — yes |
| encl-03 | *Dimmi* | `Dimmi/dimmi/VERB` | `Dim/dire/VERB + mi/PRON` | *dire* VERB — yes |
| encl-04 | *fallo* | `fallo/fallo/NOUN` | `fal/fare/VERB + lo/PRON` | *fare* VERB — yes |
| encl-05 | *Alzati* | `Alzati/alzato/NOUN` | `Alza/alzare/VERB + ti/PRON` | *alzare* VERB — yes |
| encl-06 | *dillo* | `dillo/dillare/VERB` | `di/di/ADP + lo/PRON` | *dire* VERB — **no** (lemma and UPOS) |
| encl-06 | *Fammi* | `Fammi/fare/AUX` | `Fam/fare/VERB + mi/PRON` | *fare* VERB — yes |
| encl-07 | *dirtelo* | `dirtelo/dirtelare/VERB` | `dir/dire/VERB + te/PRON + lo/PRON` | *dire* VERB — yes |
| encl-07 | *fidarti* | `fidarti/fidare/VERB` | `fidar/fidare/VERB + ti/PRON` | *fidare* VERB — yes |
| proc-04 | *prendertela* | `prender/prendere/VERB + te + la` | `prender/prendere/VERB + te/PRON + la/PRON` | *prendere* VERB — yes |
| proc-07 | *prepararti* | `prepararti/preparare/VERB` | `preparar/preparare/VERB + ti/PRON` | *preparare* VERB — yes |
| proc-09 | *lasciarla* | `lasciar/lasciare/VERB + la` | `lasciar/lasciare/VERB + la/PRON` | *lasciare* VERB — yes |
| proc-10 | *andarsene* | `andarsene/andare/VERB` | `andar/andare/VERB + se/PRON + ne/PRON` | *andare* VERB — yes |
| prep-05 | *aprirlo* | `aprir/aprire/VERB + lo` | `aprir/aprire/VERB + lo/PRON` | *aprire* VERB — yes |
| acc-04 | *Mettilo* | `Mettilo/mettere/VERB` | `Metti/mettere/VERB + lo/PRON` | *mettere* VERB — yes |
| acc-04 | *lasciala* | `lasciala/lascialare/VERB` | `lascia/lasciare/VERB + la/il/DET` | not a target |
| apoc-04 | *smettila* | `smettila/smettilare/VERB` | `smetti/smettere/VERB + la/PRON` | *smetterla* VERB — **no** (lemma) |
| sent-04 | *Dimostramelo* | `Dimostramelo/dimostramelale/VERB` | `Dimostra/dimostrare/VERB + me/PRON + lo/PRON` | *dimostrare* VERB — yes |
| nomi-05 | *lamentarsi* | `lamentar/lamentare/VERB + si` | `lamentar/lamentare/VERB + si/PRON` | *lamentare* VERB — yes |
| mwe-05 | *prendermi* | `prender/prendere/VERB + mi` | `prender/prendere/VERB + mi/PRON` | *prendere* VERB — yes |
| mwe-05 | *Smettila* | `Smettila/smettilare/VERB` | `Smetti/smettere/VERB + la/PRON` | not a target |
| mwe-08 | *pensarci* | `pensar/pensare/VERB + ci` | `pensar/pensare/VERB + ci/PRON` | *pensare* VERB — yes |
| morph-02 | *dirgli* | `dirgli/dirglire/VERB` | `dir/dire/VERB + gli/PRON` | *dire* VERB — yes |
| morph-07 | *ferendosi* | `ferendo/ferire/VERB + si` | `ferendo/ferire/VERB + si/PRON` | *ferire* VERB — yes |

Two further notes:

- *lasciala* is split, but the clitic is tagged `la/il/DET`; the
  downstream POS model can mis-tag a clitic after forcing.
- The 24 hosts above are the corpus's clitic clusters. *averti*
  (refl-04) is a 25th enclitic form, but the corpus reviews its target as
  AUX *avere*, which the baseline already produces; broad forcing splits
  it to `aver/avere/AUX + ti/PRON`. The #3872 probe's "25 hosts" count
  includes this form.

Double clusters expand with a bound allomorph as its own word:
*dandoglielo* → `dando + glie + lo`, *dirtelo* → `dir + te + lo`,
*Dimostramelo* → `Dimostra + me + lo`.

## False-split risk

**The exact host list cannot tell a homograph.** The noun *fallo* in
`Il fallo dell'arbitro era evidente` is in the closed list, so targeted
forcing splits it: `fal/fare/NOUN + lo/PRON`. The word is now a NOUN
token lemmatised *fare* — a bogus vocabulary occurrence — and a
deterministic recovery guarded by the frequency table would have to
reject it. *lasciala*'s clitic tag above is the same class of problem.

**A POS-free suffix rule is far too broad.** Over the 54 corpus strings
that contain a suffix candidate, broad forcing introduced 70 new
non-host MWT spans across 37 surfaces: `addormentati`, `Alle`,
`amici`, `arrivi`, `averti`, `avessi`, `chiavi`, `cielo`,
`coltello`, `devi`, `falliti`, `figli`, `fratello`, `galla`,
`Galli`, `lenzuola`, `luci`, `minuti`, `nazionale`, `nazione`,
`nulla`, `occhiali`, `pane`, `pensi`, `quella`, `quelle`, `quello`,
`Rossi`, `scaffali`, `secolo`, `settimane`, `sorella`, `stati`,
`tentativi`, `usati`, `venne`, `volle`. The expanded words are frequently nonsense:
`pane` → `pa + ne`, `sorella` → `sor + la`, `stati` → `sta + ti`,
`cielo` → `cie + lo`, `settimane` → `settima + ne`, `Galli` →
`Ga + li`. The probes reproduce it: `pane` → `pa + ne`,
`sorella` → `sor + la`, `stella` → `ste/questo + la/la`,
`cavallo` → `cava + lo`, `cielo` → `cie + lo`, `mela` →
`In/in + la/il`, `nulla` → `nu + la`. The model is not a safety net:
it left 27 other flagged non-host candidates single (for example
*stazione*, *tentazione*, *mente*, *finalmente*, *Paolo*).

**Forcing rewrites the token stream.** A forced split changes the
sentence's tokens and Multiword spans; it would require the golden
corpus's reviewed token and Multiword records for these entries to be
rewritten, and #3881's Multiword acceptance rule to pass the new
clusters. The deterministic recovery rewrites only canonical lemma and
UPOS, which is the #3883 contract.

## Recommendation

**Use deterministic recovery only; do not adopt forced MWT expansion in
#3883.**

- Forcing is mechanically capable: the pinned expander splits all 24
  host occurrences, and the lemma model then returns the host verb for
  20 of the 22 targets. That is the answer to the spike question.
- It is not sufficient for the ticket's goal. *dillo* becomes
  `di/ADP`, *smettila* becomes *smettere* (the corpus reviews
  *smetterla*), and *lasciala*'s clitic is tagged DET. The
  deterministic recovery the ticket already requires is what makes the
  identity correct, so forcing does not replace it.
- Its selector is the hard part. The closed list false-splits the noun
  *fallo*, and a POS-free suffix rule false-splits 70 corpus spans; a
  tokenizer post-processor has no POS to do better.
- It buys segmentation the ticket does not ask for, at the cost of
  rewriting reviewed tokens and Multiword expectations, and of feeding
  sub-word fragments such as `fal`, `Fam`, `Dim`, `glie` into the
  token stream.

If a later ticket does want segmentation, forced expansion must use the
exact reviewed host list (never a suffix rule), stay subordinate to the
recovery for canonical lemma and UPOS, and reject a split whose host
word is not VERB (the noun *fallo*). The clitic-cluster set #3881's
acceptance rule needs is the 24 host forms listed above.

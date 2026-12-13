# Italian lemma package: character-model measurement

Compares Stanza's Italian default lemma package (`lemma: combined_nocharlm`, used by Mouseion today) with `lemma: combined_charlm` on the committed Italian golden corpus. This is evidence only: no production model configuration changes in this report's commit.

## Provenance

- Corpus: `nlp/tests/testdata/italian_golden_corpus.json` — Pinned-model golden corpus for Italian: the #3872 probe's 90 reviewed sentences in 13 categories (enclitic, procomplementare, pronominal, articulated-preposition, elision, accent, apocope, function-word, sentence-boundary, nominalisation, multiword-expression, proper-name, irregular-morphology). Expected sentence boundaries and tokens are the reviewed observations; each target records its surface, expected canonical lemma, UPOS, vocabulary decision and document-absolute Unicode code-point span. Sentences also record the reviewed Multiword-token and person Named-entity spans, and tokens carry the analyzer morphology, dependency and head the #3887 GDEX overlay reads. The optional allowlist holds one record per today's failing invariant: scope (boundary, token, target, multiword, entity), the corpus object's id and span, the check (python or go) and invariant that fails, its defect class and the ticket that owns the repair. A check fails when its allowlisted invariant starts passing, so each ticket deletes exactly its own records; accepted-model-limit records carry a reason instead of an owner.
- Corpus SHA-256: `b2ccfa48865b08d9103b794bb70d083f3c885b5c1e54321ad817648400cf50a4`
- Stanza version: `1.15.1`
- Resources: `$STANZA_RESOURCES_DIR` (the pinned models plus the variant lemma checkpoint)
- Regenerate: `STANZA_RESOURCES_DIR=.stanza_resources PYTHONPATH=nlp/src:gen/python .venv/bin/python nlp/scripts/measure_italian_lemma_package.py`
- Provision the pinned models first with `python -m mouseion_nlp.provision`, then fetch the variant checkpoint into the same directory:

  ```sh
  PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'
  import stanza
  stanza.download(
      "it", model_dir=".stanza_resources", processors="lemma",
      package={"lemma": "combined_charlm"},
  )
  PY
  ```

- A missing Italian lemma model makes the generator print `SKIP`, exit with status 3 and write no report; this committed report is then left unchanged.

## Method

Both runs use the real `Producer` over the whole corpus. The product pipeline supplies every processor and model exactly as the server does; the variant changes only `package["lemma"]`. A corpus target counts as a raw-lemma match when the expected lemma is the raw lemma of at least one emitted word overlapping the target's document-absolute span. Multiword tokens contribute every word they expand to. Canonical matches apply the same test to the producer's canonical lemma. Targets marked `pending` in the appendix depend on the #3873 identity policy and are still measured, because the marker is metadata, not a waiver.

Token surfaces and document-absolute spans were identical in both runs: **yes**. The lemma checkpoint is therefore the only difference.

## Headline

| Measure | `combined_nocharlm` (current) | `combined_charlm` (variant) | Delta |
| --- | ---: | ---: | ---: |
| Raw lemma matches | 359 (93.0%) | 360 (93.3%) | +1 |
| Canonical lemma matches | 360 (93.3%) | 361 (93.5%) | +1 |

- Targets whose raw or canonical lemma changed: 8
- Fixed by the variant: 2 (`arrossì`, `dirgli`)
- Broken by the variant: 1 (`Senz'`)
- Targets pending the #3873 identity policy: 25

## Stanza lemma-error targets (D5)

The five targets the #3872 probe recorded as Stanza lemma errors on correctly tokenized words:

| Target | Expected | `combined_nocharlm` raw lemma | `combined_charlm` raw lemma | Outcome |
| --- | --- | --- | --- | --- |
| `arrossì` | `arrossire` | `arrossiressiessiassiassiare` | `arrossire` | **fixed** |
| `spensero` | `spegnere` | `spendere` | `spengere` | changed (both miss) |
| `accorse` | `accorgere` | `accorrere` | `accorrere` | same (miss) |
| `pentito` | `pentire` | `pentito` | `pentito` | same (miss) |
| `addormentati` | `addormentare` | `addormentato` | `addormentato` | same (miss) |

## Targets whose lemma changed

| Target id | Form | Expected | `combined_nocharlm` raw lemma | `combined_charlm` raw lemma | Outcome |
| --- | --- | --- | --- | --- | --- |
| encl-02 | `dandoglielo` | `dare` | `dandogliere` | `dandoglielo` | changed (both miss) |
| encl-02 | `arrossì` | `arrossire` | `arrossiressiessiassiassiare` | `arrossire` | **fixed** |
| prep-04 | `col` | `con` | `col` | `mosto` | changed (both miss) |
| prep-04 | `coi` | `con` | `coi` | `co` | changed (both miss) |
| elis-06 | `spensero` | `spegnere` | `spendere` | `spengere` | changed (both miss) |
| elis-07 | `Senz'` | `senz` | `senz` | `senza` | **broken** |
| sent-04 | `Dimostramelo` | `dimostrare` | `dimostramelale` | `dimostramele` | changed (both miss) |
| morph-02 | `dirgli` | `dire` | `dirglire` | `dire` | **fixed** |

## Per category

| Category | Targets | Raw matches current | Raw matches variant | Delta | Changed |
| --- | ---: | ---: | ---: | ---: | ---: |
| enclitic | 24 | 17 | 18 | +1 | 2 |
| procomplementare | 35 | 35 | 35 | +0 | 0 |
| pronominal | 19 | 16 | 16 | +0 | 0 |
| articulated-preposition | 34 | 28 | 28 | +0 | 2 |
| elision | 31 | 30 | 29 | -1 | 2 |
| accent | 36 | 36 | 36 | +0 | 0 |
| apocope | 29 | 27 | 27 | +0 | 0 |
| function-word | 28 | 27 | 27 | +0 | 0 |
| sentence-boundary | 41 | 35 | 35 | +0 | 1 |
| nominalisation | 20 | 20 | 20 | +0 | 0 |
| multiword-expression | 27 | 27 | 27 | +0 | 0 |
| proper-name | 26 | 26 | 26 | +0 | 0 |
| irregular-morphology | 36 | 35 | 36 | +1 | 1 |

## Provisioning cost

| Model file | Bytes |
| --- | ---: |
| lemma combined_nocharlm | 2,711,120 |
| lemma combined_charlm | 9,265,773 |
| forward charlm conll17 | 22,585,136 |
| backward charlm conll17 | 22,585,138 |

The lemma checkpoint grows by 6,554,653 bytes (6.25 MiB).

The variant declares these dependencies: `forward_charlm/conll17`, `backward_charlm/conll17`.
The pinned Italian default already provisions the same `conll17` character models for `pos` and `depparse`, so switching the lemma package adds no character-model download to a deployment that runs the default package.

## Recommendation

Keep `lemma: combined_nocharlm`. The variant moves the corpus raw-lemma score from 359 to 360 (+0.3 percentage points) and the canonical score from 360 to 361. It fixes the `arrossì` hallucination and the invented `dirglire` clitic lemma, but it changes 8 targets and introduces its own bad lemmas on targets that miss under either package: the preposition `col` becomes the noun `mosto` and `coi` becomes `co`. Four of the five D5 targets stay wrong: `spensero` changes to a different wrong lemma, and `accorse`, `pentito` and `addormentati` are unchanged. The one corpus-listed regression, `Senz'` -> `senza`, is a pending-policy target: the corpus records today's UD base form `senz`, and the #3873 identity spec's apocope table may adopt the full `senza`, so it is not by itself a reason to reject the checkpoint. A marginal score change does not justify a 6.25 MiB checkpoint, a fresh Book-evidence change and the Italian identity bump that follows. The reviewed lemma-exception table and invented-lemma fallback remain necessary under either package.

## Every corpus target

| Target id | Form | Expected | Current raw lemma | Variant raw lemma | Raw outcome | Policy |
| --- | --- | --- | --- | --- | --- | --- |
| encl-01 | `mangiarlo` | `mangiare` | `mangiare`, `lo` | `mangiare`, `lo` | same (match) |  |
| encl-01 | `resistette` | `resistere` | `resistere` | `resistere` | same (match) |  |
| encl-01 | `caldo` | `caldo` | `caldo` | `caldo` | same (match) |  |
| encl-01 | `non` | `non` | `non` | `non` | same (match) |  |
| encl-02 | `dandoglielo` | `dare` | `dandogliere` | `dandoglielo` | changed (both miss) |  |
| encl-02 | `mani` | `mano` | `mano` | `mano` | same (match) |  |
| encl-02 | `arrossì` | `arrossire` | `arrossiressiessiassiassiare` | `arrossire` | **fixed** |  |
| encl-02 | `tornò` | `tornare` | `tornare` | `tornare` | same (match) |  |
| encl-03 | `Dimmi` | `dire` | `Dimmi` | `Dimmi` | same (miss) |  |
| encl-03 | `verità` | `verità` | `verità` | `verità` | same (match) |  |
| encl-04 | `fallo` | `fare` | `fallo` | `fallo` | same (miss) |  |
| encl-04 | `chiedere` | `chiedere` | `chiedere` | `chiedere` | same (match) |  |
| encl-04 | `permesso` | `permesso` | `permesso` | `permesso` | same (match) |  |
| encl-04 | `sia` | `essere` | `essere` | `essere` | same (match) |  |
| encl-05 | `Alzati` | `alzare` | `alzato` | `alzato` | same (miss) |  |
| encl-05 | `aspetta` | `aspettare` | `aspettare` | `aspettare` | same (match) |  |
| encl-05 | `tardi` | `tardi` | `tardi` | `tardi` | same (match) |  |
| encl-06 | `Fammi` | `fare` | `fare` | `fare` | same (match) |  |
| encl-06 | `dillo` | `dire` | `dillare` | `dillare` | same (miss) |  |
| encl-06 | `arrivi` | `arrivare` | `arrivare` | `arrivare` | same (match) |  |
| encl-06 | `sapere` | `sapere` | `sapere` | `sapere` | same (match) |  |
| encl-07 | `dirtelo` | `dire` | `dirtelare` | `dirtelare` | same (miss) |  |
| encl-07 | `fidarti` | `fidare` | `fidare` | `fidare` | same (match) | pending |
| encl-07 | `posso` | `potere` | `potere` | `potere` | same (match) |  |
| proc-01 | `fatta` | `fare` | `fare` | `fare` | same (match) | pending |
| proc-01 | `tentativi` | `tentativo` | `tentativo` | `tentativo` | same (match) |  |
| proc-01 | `falliti` | `fallito` | `fallito` | `fallito` | same (match) |  |
| proc-01 | `superare` | `superare` | `superare` | `superare` | same (match) |  |
| proc-01 | `esame` | `esame` | `esame` | `esame` | same (match) |  |
| proc-02 | `fatta` | `fare` | `fare` | `fare` | same (match) | pending |
| proc-02 | `esame` | `esame` | `esame` | `esame` | same (match) |  |
| proc-03 | `vado` | `andare` | `andare` | `andare` | same (match) | pending |
| proc-03 | `stanco` | `stanco` | `stanco` | `stanco` | same (match) |  |
| proc-03 | `discussioni` | `discussione` | `discussione` | `discussione` | same (match) |  |
| proc-04 | `prendertela` | `prendere` | `prendere`, `te`, `la` | `prendere`, `te`, `la` | same (match) | pending |
| proc-04 | `scherzavo` | `scherzare` | `scherzare` | `scherzare` | same (match) |  |
| proc-04 | `soltanto` | `soltanto` | `soltanto` | `soltanto` | same (match) |  |
| proc-05 | `prende` | `prendere` | `prendere` | `prendere` | same (match) | pending |
| proc-05 | `entra` | `entrare` | `entrare` | `entrare` | same (match) | pending |
| proc-05 | `minore` | `minore` | `minore` | `minore` | same (match) |  |
| proc-05 | `Lucia` | `lucia` | `Lucia` | `Lucia` | same (match) |  |
| proc-06 | `vogliono` | `volere` | `volere` | `volere` | same (match) | pending |
| proc-06 | `piedi` | `piede` | `piede` | `piede` | same (match) |  |
| proc-06 | `minuti` | `minuto` | `minuto` | `minuto` | same (match) |  |
| proc-07 | `metti` | `mettere` | `mettere` | `mettere` | same (match) | pending |
| proc-07 | `prepararti` | `preparare` | `preparare` | `preparare` | same (match) |  |
| proc-07 | `taxi` | `taxi` | `taxi` | `taxi` | same (match) |  |
| proc-08 | `cavava` | `cavare` | `cavare` | `cavare` | same (match) | pending |
| proc-08 | `sveglio` | `sveglio` | `sveglio` | `sveglio` | same (match) |  |
| proc-09 | `sento` | `sentire` | `sentire` | `sentire` | same (match) | pending |
| proc-09 | `hai` | `avere` | `avere` | `avere` | same (match) | pending |
| proc-09 | `lasciarla` | `lasciare` | `lasciare`, `la` | `lasciare`, `la` | same (match) |  |
| proc-09 | `sola` | `solo` | `solo` | `solo` | same (match) |  |
| proc-09 | `stasera` | `stasera` | `stasera` | `stasera` | same (match) |  |
| proc-10 | `sta` | `stare` | `stare` | `stare` | same (match) | pending |
| proc-10 | `proposto` | `proporre` | `proporre` | `proporre` | same (match) |  |
| proc-10 | `andarsene` | `andare` | `andare` | `andare` | same (match) | pending |
| proc-10 | `facesse` | `fare` | `fare` | `fare` | same (match) |  |
| proc-10 | `buio` | `buio` | `buio` | `buio` | same (match) |  |
| refl-01 | `alzo` | `alzare` | `alzare` | `alzare` | same (match) |  |
| refl-01 | `lavo` | `lavare` | `lavare` | `lavare` | same (match) |  |
| refl-01 | `fredda` | `freddo` | `freddo` | `freddo` | same (match) |  |
| refl-01 | `mattina` | `mattina` | `mattina` | `mattina` | same (match) |  |
| refl-02 | `pentito` | `pentire` | `pentito` | `pentito` | same (miss) | pending |
| refl-02 | `pronunciate` | `pronunciare` | `pronunciare` | `pronunciare` | same (match) |  |
| refl-02 | `parole` | `parola` | `parola` | `parola` | same (match) |  |
| refl-03 | `accorse` | `accorgere` | `accorrere` | `accorrere` | same (miss) | pending |
| refl-03 | `rimasta` | `rimanere` | `rimanere` | `rimanere` | same (match) |  |
| refl-03 | `aperta` | `aperto` | `aperto` | `aperto` | same (match) |  |
| refl-04 | `vergogno` | `vergognare` | `vergognare` | `vergognare` | same (match) | pending |
| refl-04 | `scritto` | `scrivere` | `scrivere` | `scrivere` | same (match) |  |
| refl-04 | `po'` | `poco` | `poco` | `poco` | same (match) |  |
| refl-04 | `prima` | `prima` | `prima` | `prima` | same (match) |  |
| refl-05 | `addormentati` | `addormentare` | `addormentato` | `addormentato` | same (miss) |  |
| refl-05 | `arrabbiati` | `arrabbiare` | `arrabbiare` | `arrabbiare` | same (match) | pending |
| refl-05 | `guardavamo` | `guardare` | `guardare` | `guardare` | same (match) |  |
| refl-05 | `divano` | `divano` | `divano` | `divano` | same (match) |  |
| refl-05 | `Ci` | `ci` | `ci` | `ci` | same (match) |  |
| prep-01 | `sul` | `su` | `su`, `il` | `su`, `il` | same (match) |  |
| prep-01 | `della` | `di` | `di`, `il` | `di`, `il` | same (match) |  |
| prep-01 | `tetto` | `tetto` | `tetto` | `tetto` | same (match) |  |
| prep-01 | `accanto` | `accanto` | `accanto` | `accanto` | same (match) |  |
| prep-01 | `dormiva` | `dormire` | `dormire` | `dormire` | same (match) |  |
| prep-02 | `Nella` | `in` | `in`, `il` | `in`, `il` | same (match) |  |
| prep-02 | `erano` | `essere` | `essere` | `essere` | same (match) |  |
| prep-02 | `chiavi` | `chiave` | `chiave` | `chiave` | same (match) |  |
| prep-02 | `occhiali` | `occhiale` | `occhiale` | `occhiale` | same (match) |  |
| prep-02 | `sigarette` | `sigaretta` | `sigaretta` | `sigaretta` | same (match) |  |
| prep-03 | `sugli` | `su` | `su`, `il` | `su`, `il` | same (match) |  |
| prep-03 | `negli` | `in` | `in`, `il` | `in`, `il` | same (match) |  |
| prep-03 | `scaffali` | `scaffale` | `scaffale` | `scaffale` | same (match) |  |
| prep-03 | `armadi` | `armadio` | `armadio` | `armadio` | same (match) |  |
| prep-04 | `col` | `con` | `col` | `mosto` | changed (both miss) |  |
| prep-04 | `coi` | `con` | `coi` | `co` | changed (both miss) |  |
| prep-04 | `coltello` | `coltello` | `coltello` | `coltello` | same (match) |  |
| prep-04 | `gesti` | `gesto` | `gesto` | `gesto` | same (match) |  |
| prep-04 | `lenti` | `lento` | `lento` | `lento` | same (match) |  |
| prep-05 | `pel` | `per` | `pel` | `pel` | same (miss) |  |
| prep-05 | `pel` | `per` | `pel` | `pel` | same (miss) |  |
| prep-05 | `dono` | `dono` | `dono` | `dono` | same (match) |  |
| prep-05 | `volle` | `volere` | `volere` | `volere` | same (match) |  |
| prep-05 | `aprirlo` | `aprire` | `aprire`, `lo` | `aprire`, `lo` | same (match) |  |
| prep-06 | `Dai` | `da` | `da`, `il` | `da`, `il` | same (match) |  |
| prep-06 | `nelle` | `in` | `in`, `il` | `in`, `il` | same (match) |  |
| prep-06 | `ossa` | `osso` | `osso` | `osso` | same (match) |  |
| prep-06 | `gelido` | `gelido` | `gelido` | `gelido` | same (match) |  |
| prep-06 | `monti` | `monte` | `monti` | `monti` | same (miss) |  |
| prep-07 | `Agli` | `a` | `Agli` | `Agli` | same (miss) |  |
| prep-07 | `dell'` | `di` | `di`, `il` | `di`, `il` | same (match) |  |
| prep-07 | `università` | `università` | `università` | `università` | same (match) |  |
| prep-07 | `trasferimento` | `trasferimento` | `trasferimento` | `trasferimento` | same (match) |  |
| prep-07 | `detto` | `dire` | `dire` | `dire` | same (match) |  |
| elis-01 | `uomo` | `uomo` | `uomo` | `uomo` | same (match) |  |
| elis-01 | `osteria` | `osteria` | `osteria` | `osteria` | same (match) |  |
| elis-01 | `acqua` | `acqua` | `acqua` | `acqua` | same (match) |  |
| elis-01 | `ordinò` | `ordinare` | `ordinare` | `ordinare` | same (match) |  |
| elis-02 | `amica` | `amico` | `amico` | `amico` | same (match) |  |
| elis-02 | `anno` | `anno` | `anno` | `anno` | same (match) |  |
| elis-02 | `gelato` | `gelato` | `gelato` | `gelato` | same (match) |  |
| elis-02 | `lago` | `lago` | `lago` | `lago` | same (match) |  |
| elis-03 | `è` | `essere` | `essere` | `essere` | same (match) |  |
| elis-03 | `po’` | `poco` | `poco` | `poco` | same (match) |  |
| elis-03 | `fame` | `fame` | `fame` | `fame` | same (match) |  |
| elis-03 | `pane` | `pane` | `pane` | `pane` | same (match) |  |
| elis-04 | `Di'` | `dire` | `dire` | `dire` | same (match) |  |
| elis-04 | `va’` | `andare` | `andare`, `’` | `andare`, `’` | same (match) |  |
| elis-04 | `fa’` | `fare` | `fare`, `’` | `fare`, `’` | same (match) |  |
| elis-04 | `chiesto` | `chiedere` | `chiedere` | `chiedere` | same (match) |  |
| elis-05 | `Be'` | `be'` | `Be'` | `be'` | same (match) | pending |
| elis-05 | `mo'` | `mo'` | `mo'` | `mo'` | same (match) | pending |
| elis-05 | `esempio` | `esempio` | `esempio` | `esempio` | same (match) |  |
| elis-05 | `successo` | `succedere` | `succedere` | `succedere` | same (match) |  |
| elis-06 | `accordo` | `accordo` | `accordo` | `accordo` | same (match) |  |
| elis-06 | `Sant'` | `sant'` | `Sant'` | `Sant'` | same (match) | pending |
| elis-06 | `Antonio` | `antonio` | `Antonio` | `Antonio` | same (match) |  |
| elis-06 | `improvviso` | `improvviso` | `improvviso` | `improvviso` | same (match) |  |
| elis-06 | `spensero` | `spegnere` | `spendere` | `spengere` | changed (both miss) |  |
| elis-06 | `luci` | `luce` | `luce` | `luce` | same (match) |  |
| elis-07 | `Senz'` | `senz` | `senz` | `senza` | **broken** | pending |
| elis-07 | `anch'` | `anche` | `anche` | `anche` | same (match) |  |
| elis-07 | `com'` | `come` | `come` | `come` | same (match) |  |
| elis-07 | `verrò` | `venire` | `venire` | `venire` | same (match) |  |
| elis-07 | `nuova` | `nuovo` | `nuovo` | `nuovo` | same (match) |  |
| acc-01 | `È` | `essere` | `essere` | `essere` | same (match) |  |
| acc-01 | `e` | `e` | `e` | `e` | same (match) |  |
| acc-01 | `stati` | `essere` | `essere` | `essere` | same (match) |  |
| acc-01 | `città` | `città` | `città` | `città` | same (match) |  |
| acc-01 | `mai` | `mai` | `mai` | `mai` | same (match) |  |
| acc-01 | `vero` | `vero` | `vero` | `vero` | same (match) |  |
| acc-02 | `E'` | `essere` | `essere` | `essere` | same (match) |  |
| acc-02 | `caffè` | `caffè` | `caffè` | `caffè` | same (match) |  |
| acc-02 | `raffreddato` | `raffreddare` | `raffreddare` | `raffreddare` | same (match) |  |
| acc-03 | `dà` | `dare` | `dare` | `dare` | same (match) |  |
| acc-03 | `da` | `da` | `da` | `da` | same (match) |  |
| acc-03 | `passaggio` | `passaggio` | `passaggio` | `passaggio` | same (match) |  |
| acc-03 | `lavoro` | `lavoro` | `lavoro` | `lavoro` | same (match) |  |
| acc-04 | `là` | `là` | `là` | `là` | same (match) |  |
| acc-04 | `la` | `il` | `il` | `il` | same (match) |  |
| acc-04 | `Mettilo` | `mettere` | `mettere` | `mettere` | same (match) |  |
| acc-04 | `Lì` | `lì` | `lì` | `lì` | same (match) |  |
| acc-04 | `li` | `li` | `li` | `li` | same (match) |  |
| acc-04 | `visti` | `vedere` | `vedere` | `vedere` | same (match) |  |
| acc-05 | `sé` | `sé` | `sé` | `sé` | same (match) |  |
| acc-05 | `né` | `né` | `né` | `né` | same (match) |  |
| acc-05 | `ne` | `ne` | `ne` | `ne` | same (match) |  |
| acc-05 | `vergognava` | `vergognare` | `vergognare` | `vergognare` | same (match) | pending |
| acc-05 | `stesso` | `stesso` | `stesso` | `stesso` | same (match) |  |
| acc-06 | `Perchè` | `perché` | `perché` | `perché` | same (match) | pending |
| acc-06 | `perché` | `perché` | `perché` | `perché` | same (match) |  |
| acc-06 | `Più` | `più` | `più` | `più` | same (match) |  |
| acc-06 | `caldo` | `caldo` | `caldo` | `caldo` | same (match) |  |
| acc-06 | `andremo` | `andare` | `andare` | `andare` | same (match) |  |
| acc-06 | `ieri` | `ieri` | `ieri` | `ieri` | same (match) |  |
| acc-07 | `tè` | `tè` | `tè` | `tè` | same (match) |  |
| acc-07 | `Te` | `te` | `te` | `te` | same (match) |  |
| acc-07 | `offro` | `offrire` | `offrire` | `offrire` | same (match) |  |
| acc-07 | `Così` | `così` | `così` | `così` | same (match) |  |
| acc-07 | `finì` | `finire` | `finire` | `finire` | same (match) |  |
| acc-07 | `serata` | `serata` | `serata` | `serata` | same (match) |  |
| apoc-01 | `bel` | `bello` | `bene`, `il` | `bene`, `il` | same (miss) |  |
| apoc-01 | `signor` | `signore` | `signore` | `signore` | same (match) |  |
| apoc-01 | `decise` | `decidere` | `decidere` | `decidere` | same (match) |  |
| apoc-01 | `primavera` | `primavera` | `primavera` | `primavera` | same (match) |  |
| apoc-01 | `Rossi` | `rossi` | `Rossi` | `Rossi` | same (match) |  |
| apoc-02 | `buon` | `buono` | `buono` | `buono` | same (match) |  |
| apoc-02 | `gran` | `grande` | `grande` | `grande` | same (match) |  |
| apoc-02 | `brutto` | `brutto` | `brutto` | `brutto` | same (match) |  |
| apoc-02 | `carattere` | `carattere` | `carattere` | `carattere` | same (match) |  |
| apoc-03 | `vuol` | `volere` | `volere` | `volere` | same (match) |  |
| apoc-03 | `dire` | `dire` | `dire` | `dire` | same (match) |  |
| apoc-03 | `dottor` | `dottore` | `dottore` | `dottore` | same (match) |  |
| apoc-03 | `fin` | `fino` | `fino` | `fino` | same (match) |  |
| apoc-03 | `visitato` | `visitare` | `visitare` | `visitare` | same (match) |  |
| apoc-03 | `Bianchi` | `bianchi` | `Bianchi` | `Bianchi` | same (match) |  |
| apoc-04 | `amor` | `amore` | `amore` | `amore` | same (match) |  |
| apoc-04 | `cielo` | `cielo` | `cielo` | `cielo` | same (match) |  |
| apoc-04 | `smettila` | `smetterla` | `smettilare` | `smettilare` | same (miss) |  |
| apoc-04 | `gridare` | `gridare` | `gridare` | `gridare` | same (match) |  |
| apoc-05 | `saper` | `sapere` | `sapere` | `sapere` | same (match) |  |
| apoc-05 | `voler` | `volere` | `volere` | `volere` | same (match) |  |
| apoc-05 | `Bisogna` | `bisognare` | `bisognare` | `bisognare` | same (match) |  |
| apoc-05 | `aspettare` | `aspettare` | `aspettare` | `aspettare` | same (match) |  |
| apoc-06 | `bei` | `bello` | `bello` | `bello` | same (match) |  |
| apoc-06 | `Quei` | `quello` | `quello` | `quello` | same (match) |  |
| apoc-06 | `ricordi` | `ricordo` | `ricordo` | `ricordo` | same (match) |  |
| apoc-06 | `professor` | `professore` | `professore` | `professore` | same (match) |  |
| apoc-06 | `galla` | `galla` | `galla` | `galla` | same (match) |  |
| apoc-06 | `infanzia` | `infanzia` | `infanzia` | `infanzia` | same (match) |  |
| func-01 | `Non` | `non` | `non` | `non` | same (match) |  |
| func-01 | `ci` | `ci` | `ci` | `ci` | same (match) |  |
| func-01 | `mica` | `mica` | `mica` | `mica` | same (match) |  |
| func-01 | `andato` | `andare` | `andare` | `andare` | same (match) |  |
| func-01 | `solo` | `solo` | `solo` | `solo` | same (match) |  |
| func-02 | `Ne` | `ne` | `ne` | `ne` | same (match) |  |
| func-02 | `ne` | `ne` | `ne` | `ne` | same (match) |  |
| func-02 | `comprate` | `comprare` | `comprare` | `comprare` | same (match) |  |
| func-02 | `servivano` | `servire` | `servire` | `servire` | same (match) |  |
| func-03 | `si` | `si` | `si` | `si` | same (match) |  |
| func-03 | `si` | `si` | `si` | `si` | same (match) |  |
| func-03 | `mangia` | `mangiare` | `mangiare` | `mangiare` | same (match) |  |
| func-03 | `bene` | `bene` | `bene` | `bene` | same (match) |  |
| func-03 | `molti` | `molto` | `molto` | `molto` | same (match) |  |
| func-03 | `usati` | `usare` | `usare` | `usare` | same (match) |  |
| func-04 | `pure` | `pure` | `pure` | `pure` | same (match) |  |
| func-04 | `Vieni` | `venire` | `venire` | `venire` | same (match) |  |
| func-04 | `pure` | `puro` | `pure` | `pure` | same (miss) |  |
| func-04 | `acque` | `acqua` | `acqua` | `acqua` | same (match) |  |
| func-05 | `parlò` | `parlare` | `parlare` | `parlare` | same (match) |  |
| func-05 | `seppe` | `sapere` | `sapere` | `sapere` | same (match) |  |
| func-05 | `non` | `non` | `non` | `non` | same (match) |  |
| func-05 | `nulla` | `nulla` | `nulla` | `nulla` | same (match) |  |
| func-05 | `settimane` | `settimana` | `settimana` | `settimana` | same (match) |  |
| func-06 | `Pure` | `pure` | `pure` | `pure` | same (match) |  |
| func-06 | `proprio` | `proprio` | `proprio` | `proprio` | same (match) |  |
| func-06 | `niente` | `niente` | `niente` | `niente` | same (match) |  |
| func-06 | `fare` | `fare` | `fare` | `fare` | same (match) |  |
| sent-01 | `chiese` | `chiedere` | `chiedere` | `chiedere` | same (match) |  |
| sent-01 | `rispose` | `rispondere` | `rispondere` | `rispondere` | same (match) |  |
| sent-01 | `resto` | `restare` | `restare` | `restare` | same (match) |  |
| sent-02 | `domandò` | `domandare` | `domandare` | `domandare` | same (match) |  |
| sent-02 | `parte` | `partire` | `partire` | `partire` | same (match) |  |
| sent-02 | `ore` | `ora` | `ora` | `ora` | same (match) |  |
| sent-02 | `8.30` | `8.30` | `8.30` | `8.30` | same (match) |  |
| sent-02 | `signore` | `signore` | `signore` | `signore` | same (match) |  |
| sent-03 | `chiese` | `chiedere` | `chiedere` | `chiedere` | same (match) |  |
| sent-03 | `rispose` | `rispondere` | `rispondere` | `rispondere` | same (match) |  |
| sent-03 | `Forse` | `forse` | `forse` | `forse` | same (match) |  |
| sent-03 | `alzare` | `alzare` | `alzare` | `alzare` | same (match) |  |
| sent-04 | `credo` | `credere` | `credere` | `credere` | same (match) |  |
| sent-04 | `disse` | `dire` | `dire` | `dire` | same (match) |  |
| sent-04 | `Dimostramelo` | `dimostrare` | `dimostramelale` | `dimostramele` | changed (both miss) |  |
| sent-05 | `Aspettava` | `aspettare` | `aspettare` | `aspettare` | same (match) |  |
| sent-05 | `arrivò` | `arrivare` | `arrivare` | `arrivare` | same (match) |  |
| sent-05 | `persona` | `persona` | `persona` | `persona` | same (match) |  |
| sent-05 | `strana` | `strano` | `strano` | `strano` | same (match) |  |
| sent-06 | `Sig.` | `signore` | `Sig`, `.` | `Sig`, `.` | same (miss) |  |
| sent-06 | `Dott.` | `dottore` | `Dott`, `.` | `Dott`, `.` | same (miss) |  |
| sent-06 | `arrivarono` | `arrivare` | `arrivare` | `arrivare` | same (match) |  |
| sent-06 | `riunione` | `riunione` | `riunione` | `riunione` | same (match) |  |
| sent-06 | `verbi` | `verbo` | `verbo` | `verbo` | same (match) |  |
| sent-06 | `irregolari` | `irregolare` | `irregolare` | `irregolare` | same (match) |  |
| sent-07 | `ecc.` | `eccetera` | `eccetera`, `.` | `eccetera`, `.` | same (match) |  |
| sent-07 | `frutta` | `frutta` | `frutta` | `frutta` | same (match) |  |
| sent-07 | `verdura` | `verdura` | `verdura` | `verdura` | same (match) |  |
| sent-07 | `torna` | `tornare` | `tornare` | `tornare` | same (match) |  |
| sent-08 | `S.` | `santo` | `S.` | `S.` | same (miss) |  |
| sent-08 | `XVII` | `XVII` | `diciassettesimo` | `diciassettesimo` | same (miss) |  |
| sent-08 | `secolo` | `secolo` | `secolo` | `secolo` | same (match) |  |
| sent-08 | `completata` | `completare` | `completare` | `completare` | same (match) |  |
| sent-08 | `1°` | `1` | `1°` | `1°` | same (miss) |  |
| sent-08 | `maggio` | `maggio` | `maggio` | `maggio` | same (match) |  |
| sent-08 | `festa` | `festa` | `festa` | `festa` | same (match) |  |
| sent-09 | `XIV` | `xiv` | `XIV` | `XIV` | same (match) |  |
| sent-09 | `regnò` | `regnare` | `regnare` | `regnare` | same (match) |  |
| sent-09 | `settantadue` | `settantadue` | `settantadue` | `settantadue` | same (match) |  |
| sent-09 | `corteo` | `corteo` | `corteo` | `corteo` | same (match) |  |
| sent-09 | `partì` | `partire` | `partire` | `partire` | same (match) |  |
| nomi-01 | `bello` | `bello` | `bello` | `bello` | same (match) |  |
| nomi-01 | `annoia` | `annoiare` | `annoiare` | `annoiare` | same (match) |  |
| nomi-01 | `lavoro` | `lavoro` | `lavoro` | `lavoro` | same (match) |  |
| nomi-02 | `giovani` | `giovane` | `giovane` | `giovane` | same (match) |  |
| nomi-02 | `leggono` | `leggere` | `leggere` | `leggere` | same (match) |  |
| nomi-02 | `meno` | `meno` | `meno` | `meno` | same (match) |  |
| nomi-02 | `nonni` | `nonno` | `nonno` | `nonno` | same (match) |  |
| nomi-03 | `mangiare` | `mangiare` | `mangiare` | `mangiare` | same (match) |  |
| nomi-03 | `bere` | `bere` | `bere` | `bere` | same (match) |  |
| nomi-03 | `uniche` | `unico` | `unico` | `unico` | same (match) |  |
| nomi-03 | `passioni` | `passione` | `passione` | `passione` | same (match) |  |
| nomi-04 | `sapere` | `sapere` | `sapere` | `sapere` | same (match) |  |
| nomi-04 | `occupa` | `occupare` | `occupare` | `occupare` | same (match) |  |
| nomi-04 | `diceva` | `dire` | `dire` | `dire` | same (match) |  |
| nomi-04 | `spazio` | `spazio` | `spazio` | `spazio` | same (match) |  |
| nomi-05 | `poveri` | `povero` | `povero` | `povero` | same (match) |  |
| nomi-05 | `lamentarsi` | `lamentare` | `lamentare`, `si` | `lamentare`, `si` | same (match) | pending |
| nomi-05 | `continuo` | `continuo` | `continuo` | `continuo` | same (match) |  |
| nomi-05 | `stancava` | `stancare` | `stancare` | `stancare` | same (match) |  |
| nomi-05 | `coraggio` | `coraggio` | `coraggio` | `coraggio` | same (match) |  |
| mwe-01 | `bocca` | `bocca` | `bocca` | `bocca` | same (match) |  |
| mwe-01 | `lupo` | `lupo` | `lupo` | `lupo` | same (match) |  |
| mwe-02 | `avere` | `avere` | `avere` | `avere` | same (match) |  |
| mwe-02 | `fare` | `fare` | `fare` | `fare` | same (match) |  |
| mwe-02 | `gente` | `gente` | `gente` | `gente` | same (match) |  |
| mwe-03 | `Faceva` | `fare` | `fare` | `fare` | same (match) |  |
| mwe-03 | `finta` | `finta` | `finta` | `finta` | same (match) |  |
| mwe-03 | `ascoltava` | `ascoltare` | `ascoltare` | `ascoltare` | same (match) |  |
| mwe-04 | `dato` | `dare` | `dare` | `dare` | same (match) |  |
| mwe-04 | `retta` | `retta` | `retta` | `retta` | same (match) |  |
| mwe-04 | `avessi` | `avere` | `avere` | `avere` | same (match) |  |
| mwe-04 | `guaio` | `guaio` | `guaio` | `guaio` | same (match) |  |
| mwe-05 | `prendermi` | `prendere` | `prendere`, `mi` | `prendere`, `mi` | same (match) |  |
| mwe-05 | `giro` | `giro` | `giro` | `giro` | same (match) |  |
| mwe-06 | `forza` | `forza` | `forza` | `forza` | same (match) |  |
| mwe-06 | `lavorato` | `lavorare` | `lavorare` | `lavorare` | same (match) |  |
| mwe-06 | `notte` | `notte` | `notte` | `notte` | same (match) |  |
| mwe-07 | `poco` | `poco` | `poco` | `poco` | same (match) |  |
| mwe-07 | `poco` | `poco` | `poco` | `poco` | same (match) |  |
| mwe-07 | `apparve` | `apparire` | `apparire` | `apparire` | same (match) |  |
| mwe-07 | `nebbia` | `nebbia` | `nebbia` | `nebbia` | same (match) |  |
| mwe-07 | `diradò` | `diradare` | `diradare` | `diradare` | same (match) |  |
| mwe-07 | `nuovo` | `nuovo` | `nuovo` | `nuovo` | same (match) |  |
| mwe-08 | `venne` | `venire` | `venire` | `venire` | same (match) |  |
| mwe-08 | `mente` | `mente` | `mente` | `mente` | same (match) |  |
| mwe-08 | `meno` | `meno` | `meno` | `meno` | same (match) |  |
| mwe-08 | `pensarci` | `pensare` | `pensare`, `ci` | `pensare`, `ci` | same (match) |  |
| ner-01 | `Giovanni` | `giovanni` | `Giovanni` | `Giovanni` | same (match) |  |
| ner-01 | `Roma` | `roma` | `Roma` | `Roma` | same (match) |  |
| ner-01 | `alba` | `alba` | `alba` | `alba` | same (match) |  |
| ner-01 | `salutare` | `salutare` | `salutare` | `salutare` | same (match) |  |
| ner-02 | `Monte` | `monte` | `monte` | `monte` | same (match) |  |
| ner-02 | `Bianco` | `bianco` | `Bianco` | `Bianco` | same (match) |  |
| ner-02 | `coperto` | `coperto` | `coperto` | `coperto` | same (match) |  |
| ner-02 | `neve` | `neve` | `neve` | `neve` | same (match) |  |
| ner-02 | `terrazza` | `terrazza` | `terrazza` | `terrazza` | same (match) |  |
| ner-03 | `Repubblica` | `repubblica` | `repubblica` | `repubblica` | same (match) |  |
| ner-03 | `Corriere` | `corriere` | `Corriere` | `Corriere` | same (match) |  |
| ner-03 | `Sera` | `sera` | `Sera` | `Sera` | same (match) |  |
| ner-03 | `sera` | `sera` | `sera` | `sera` | same (match) |  |
| ner-03 | `presidente` | `presidente` | `presidente` | `presidente` | same (match) |  |
| ner-04 | `Rosa` | `rosa` | `Rosa` | `Rosa` | same (match) |  |
| ner-04 | `rosa` | `rosa` | `rosa` | `rosa` | same (match) |  |
| ner-04 | `raccolto` | `raccogliere` | `raccogliere` | `raccogliere` | same (match) |  |
| ner-04 | `Speranza` | `speranza` | `speranza` | `speranza` | same (match) |  |
| ner-04 | `speranza` | `speranza` | `speranza` | `speranza` | same (match) |  |
| ner-04 | `poca` | `poco` | `poco` | `poco` | same (match) |  |
| ner-05 | `Sabato` | `sabato` | `sabato` | `sabato` | same (match) |  |
| ner-05 | `Bianchi` | `bianchi` | `Bianchi` | `Bianchi` | same (match) |  |
| ner-05 | `Ieri` | `ieri` | `ieri` | `ieri` | same (match) |  |
| ner-05 | `cenato` | `cenare` | `cenare` | `cenare` | same (match) |  |
| ner-05 | `Trastevere` | `trastevere` | `Trastevere` | `Trastevere` | same (match) |  |
| ner-05 | `trattoria` | `trattoria` | `trattoria` | `trattoria` | same (match) |  |
| morph-01 | `vado` | `andare` | `andare` | `andare` | same (match) |  |
| morph-01 | `uova` | `uovo` | `uovo` | `uovo` | same (match) |  |
| morph-01 | `fresche` | `fresco` | `fresco` | `fresco` | same (match) |  |
| morph-01 | `compro` | `comprare` | `comprare` | `comprare` | same (match) |  |
| morph-02 | `Fui` | `essere` | `essere` | `essere` | same (match) |  |
| morph-02 | `disse` | `dire` | `dire` | `dire` | same (match) |  |
| morph-02 | `dirgli` | `dire` | `dirglire` | `dire` | **fixed** |  |
| morph-03 | `esco` | `uscire` | `uscire` | `uscire` | same (match) |  |
| morph-03 | `uscito` | `uscire` | `uscire` | `uscire` | same (match) |  |
| morph-03 | `presto` | `presto` | `presto` | `presto` | same (match) |  |
| morph-03 | `solito` | `solito` | `solito` | `solito` | same (match) |  |
| morph-04 | `Bevve` | `bere` | `bere` | `bere` | same (match) |  |
| morph-04 | `mise` | `mettere` | `mettere` | `mettere` | same (match) |  |
| morph-04 | `ridere` | `ridere` | `ridere` | `ridere` | same (match) |  |
| morph-04 | `bicchiere` | `bicchiere` | `bicchiere` | `bicchiere` | same (match) |  |
| morph-05 | `posto` | `porre` | `porre` | `porre` | same (match) |  |
| morph-05 | `posto` | `posto` | `posto` | `posto` | same (match) |  |
| morph-05 | `sbagliato` | `sbagliato` | `sbagliato` | `sbagliato` | same (match) |  |
| morph-05 | `problema` | `problema` | `problema` | `problema` | same (match) |  |
| morph-06 | `verrei` | `venire` | `venire` | `venire` | same (match) |  |
| morph-06 | `stia` | `stare` | `stare` | `stare` | same (match) |  |
| morph-06 | `crescano` | `crescere` | `crescere` | `crescere` | same (match) |  |
| morph-06 | `avessi` | `avere` | `avere` | `avere` | same (match) |  |
| morph-06 | `volentieri` | `volentieri` | `volentieri` | `volentieri` | same (match) |  |
| morph-06 | `sani` | `sano` | `sano` | `sano` | same (match) |  |
| morph-07 | `uomini` | `uomo` | `uomo` | `uomo` | same (match) |  |
| morph-07 | `braccia` | `braccio` | `braccio` | `braccio` | same (match) |  |
| morph-07 | `dita` | `dito` | `dito` | `dito` | same (match) |  |
| morph-07 | `ferendosi` | `ferire` | `ferire`, `si` | `ferire`, `si` | same (match) |  |
| morph-07 | `sollevarono` | `sollevare` | `sollevare` | `sollevare` | same (match) |  |
| morph-08 | `Valse` | `valere` | `valere` | `valere` | same (match) |  |
| morph-08 | `rimasero` | `rimanere` | `rimanere` | `rimanere` | same (match) |  |
| morph-08 | `lenzuola` | `lenzuolo` | `lenzuolo` | `lenzuolo` | same (match) |  |
| morph-08 | `stese` | `stendere` | `stendere` | `stendere` | same (match) |  |
| morph-08 | `pena` | `pena` | `pena` | `pena` | same (match) |  |
| morph-08 | `risplendevano` | `risplendere` | `risplendere` | `risplendere` | same (match) |  |

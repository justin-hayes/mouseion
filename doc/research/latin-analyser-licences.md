# Latin analyser, lemmatiser and lexicon licences, and whether they reach output

**Research date:** 2026-12-12

**Scope:** Research ticket #3859 of the wayfinder map #3857 (Latin graded readers
as a Mouseion analysis). Which Latin analysers, lemmatisers and lexicons could
prepare a **Mouseion analysis** offline that Mouseion may publish no more
restrictively than share-alike (ADR 0111's Source-content floor: public domain,
CC0, CC BY, CC BY-SA or GFDL)? Do their terms claim anything about output? What
tag set does each emit? How does OLA state its licence relative to LatinPipe's?
What do LLM providers say about output?

Facts only. The policy ruling, including whether an NC model's terms reach its
output at all, belongs to the grilling ticket. Primary sources only: licence
files, model cards, treebank `LICENSE.txt`, LINDAT records, provider terms. Every
GitHub repository was read at the commit named in the Sources section. No author
was contacted. No project detail was sent to any outside service.

## Answer

1. **No off-the-shelf Latin tagger or parser passes the no-NC rule on the
   instruments in force.** Every model whose training lineage is documented
   trains on at least one of UD Latin-Perseus (CC BY-NC-SA 2.5), UD Latin-PROIEL
   (CC BY-NC-SA), UD Latin-ITTB (CC BY-NC-SA 3.0) or LASLA (CC BY-NC-SA 4.0), or
   on the `conll17` embeddings (CC BY-NC-SA 4.0). That covers LatinPipe (LINDAT
   model), UDPipe, Stanza `la`, LatinCy and, through Stanza, CLTK 1.5.
2. **The model that produced OLA is a different artefact from the one with a
   licence.** OLA's README names the Hugging Face model `bowphs/latinpipe-evalatin`,
   not the ÚFAL LINDAT release. The Hugging Face repository has no model card,
   no licence field and no description of its training data (its `options.json`
   points at a local `la_giuseppe` treebank). The LINDAT model is CC BY-NC-SA 4.0,
   but that licence is not stated for the OLA model. OLA's own licence line
   covers the corpus and says nothing about the model.
3. **OLA's licence is stated two ways.** Zenodo `10.5281/zenodo.15183688` and the
   GitHub README say CC BY-SA 4.0. The OLA website says CC BY-NC 4.0 in the
   page body and the footer. The sister OGA website says CC BY-SA 4.0.
4. **Only dictionary and rule tools have a permissive or share-alike-compatible
   instrument of their own:** Whitaker's Words (a bespoke "any and all use of
   program and data" grant), Collatinus (GPL-3.0 code, GPL v2-or-later data
   headers) and Morpheus Latin (MPL-2.0 fork, CC BY-SA 3.0 US upstream). None
   disambiguates in context, and none emits AGDT tags. Collatinus's optional
   tagger is trained on LASLA text (CC BY-NC-SA 4.0). Lemlat 3 is CC BY-NC-SA 4.0.
   The LiLa Lemma Bank is CC BY-SA 4.0 but its lemma list comes from Lemlat's.
5. **No instrument read here claims anything about output** except the LINDAT
   `conll17` record (carried over from ADR 0111's register), which licenses "the
   automatically generated annotations and word embeddings" CC BY-NC-SA, and
   Llama 3.1's naming rule. Whether a model licence reaches output is a legal
   reading, not a fact the instruments settle.
6. **LLM providers assign or disclaim output rights**, with use restrictions that
   matter for a published artefact only if it trains a competing model (Anthropic,
   OpenAI, Google) or is itself a model (Llama, Gemma). Copyrightability of
   unreviewed model output is unverified here.

## Verdict table

"Verdict" is against "the result is publishable no more restrictively than
share-alike". **Fail** = a documented NC term sits in code, model, data or
lineage. **Unclear** = no instrument settles it. **Pass** = no NC term found in
what was read, with the caveat in the last column.

| Tool | Code licence | Model or data licence | Training or lexicon lineage | Output clause | Tag set emitted | Verdict |
|---|---|---|---|---|---|---|
| LatinPipe, ÚFAL release `latinpipe-evalatin24-240520` (LINDAT `11234/1-5671`) | MPL-2.0 (`LICENSE`) | CC BY-NC-SA 4.0 (LINDAT record; repo README) | UD 2.13 ITTB, LLCT, Perseus, PROIEL (harmonised), UDante, plus Archimedes Latinus and Sabellicus; PhilBerta transformer (Apache-2.0) | None | UD (UPOS, FEATS, UD deprels, lemma) | **Fail**: NC model, NC-SA treebanks |
| LatinPipe, OLA's model `bowphs/latinpipe-evalatin` (HF) | MPL-2.0 (the ÚFAL code that `options.json` names as `script`) | **None stated** (no card, no licence field) | Trained on a local `la_giuseppe` treebank, unidentified; transformers LaBerta and PhilBerta (Apache-2.0), XLM-R large (MIT) | None | AGDT-style syntax as published in OLA | **Unclear** |
| UDPipe 1 and 2 | MPL-2.0 (`ufal/udpipe` `LICENSE`; UDPipe 2 code not separately read) | CC BY-NC-SA, stated for every UD model release and for the EvaLatin 2020 models | UD treebanks "solely" (as the models page states), plus multilingual BERT | None | UD | **Fail** |
| Stanza `la` (stanza 1.15.x, resources 1.15.0) | Apache-2.0 (HF card) | Card says Apache-2.0; the NC terms sit in the dependencies below | `pos` and `depparse` of every `la` package depend on pretrain `conll17` (CC BY-NC-SA 4.0). Default package `ittb`; others `circse`, `llct`, `perseus`, `proiel`, `udante` | None | UD; XPOS is per treebank (AGDT 9-character in Perseus, own codes in ITTB) | **Fail**: `conll17` plus NC treebanks. Only the `circse` package's `lemma` model lacks a `conll17` dependency |
| LatinCy `la_core_web_lg` 3.9.8 | MIT (repo and card) | MIT (card) | UD Perseus, PROIEL, ITTB, LLCT, UDante, CIRCSE plus LASLA 1.0.1 (card's Sources row); vector source not stated | None | UD, harmonised and remapped (card lists `harmonizer`, `remorpher`) | **Fail**: NC-SA treebanks and LASLA in lineage |
| CLTK 1.5.0 (Latin) | MIT | n/a: the Latin pipeline is `LatinStanzaPipeline` (Stanza) or `LatinGenAIPipeline` (OpenAI or Ollama backends) | Inherits Stanza's lineage, or the LLM provider's terms | None | UD (Stanza) | **Fail** via Stanza; LLM backend: see below |
| CLTK data repo `lat_models_cltk` (pre-1.5 classic lemmatiser data) | MIT (`LICENSE`) | MIT; `lemmata/README.md` is a placeholder | Contains a `collatinus` lemmata directory; `latin_pos_lemmata_cltk` (MIT) built from Perseus data | None | Own | **Unclear**: lineage undocumented |
| Collatinus 11 (biblissima) | GPL-3.0 (repo `LICENSE`, README) | Data headers: GPL v2 or later (`lemmes.la`, `modeles.la`, `tags.la`), © Yves Ouvrard 2011-2017 | Lexicon compiled from paper dictionaries; the optional tagger's trigram counts were learned from LASLA texts, shared with LASLA's permission (`NOTES_Tagger.md`) | GPL silent on output | Own morphology strings; tagger tags derive from LASLA categories | **Pass** for lemmatisation without the tagger; tagger lineage touches LASLA (CC BY-NC-SA 4.0 as published) |
| Whitaker's Words (`mk270/whitakers-words`) | Bespoke: "Permission is hereby freely given for any and all use of program and data ... source code and data files, are made freely available to anyone who wishes to use them, for whatever purpose." | Same text covers data | `DICTLINE.GEN` entry sources not documented in the files read | Grant covers "any and all use"; no output clause | Own codes (for example `N 3 1 NOM S`) | **Pass**; lexicon provenance unverified |
| Lemlat 3.0 (CIRCSE) | CC BY-NC-SA 4.0 (README Copyright section) | Same | Lexicon compiled from Georges (1913-18), Glare's *Oxford Latin Dictionary* (2012), Gradenwitz (1904), Forcellini's Onomasticon and Du Cange (JOHD paper) | None | Own; types, not tokens: "doesn't disambiguate words in context" | **Fail** |
| LiLa Lemma Bank v1.2 | n/a (data) | CC BY-SA 4.0 (`LICENSE`, README, JOHD data paper) | Lemma list drawn from Lemlat's lexicon (above); the CLARIN-IT Turtle release "under a more restrictive license (CC-BY-SA-NC 4.0)" | None | Lemma, flectional category, universal POS tag; no tokens | **Unclear**: BY-SA data derived from an NC-SA list, no relicensing statement |
| Morpheus, Latin stemlib (`perseids-tools/morpheus` `ab6898ff`) | MPL-2.0 (`LICENSE`) | Stemlib in the same repo; upstream `PerseusDL/morpheus` README: CC BY-SA 3.0 US | `stemsrc` files (`lemlist`, `ls.nom`, `nom.livy` and others) have no stated origin | None | Perseus morphology; all parses per word, no disambiguation, no AGDT postag | **Pass** by instrument; stemlib origin unverified (as for Greek, #2301) |

### Remarks on the table

- **UD Latin treebank instruments.** `LICENSE.txt` in force: Perseus CC BY-NC-SA 2.5,
  PROIEL CC BY-NC-SA 4.0 (its README says 3.0; both NC), ITTB CC BY-NC-SA 3.0,
  LLCT CC BY-SA 4.0, UDante CC BY-SA 4.0 (its README says CC BY-NC-SA 3.0 twice;
  the `LICENSE.txt` is the later and says BY-SA), CIRCSE CC BY-SA 4.0. UD
  Latin-CIRCSE's README says its lemmas, POS and morphology were received from
  LASLA, which publishes CC BY-NC-SA 4.0 (the repo README and the LASLA
  Dataverse announcement). The BY-SA relicensing of that derived layer is not
  explained in either instrument.
- **LDT, the Latin Dependency Treebank.** `PerseusDL/treebank_data` README: all
  contents CC BY-SA 3.0 US. UD Latin-Perseus, a conversion of LDT 2.1, carries
  CC BY-NC-SA 2.5. The two instruments disagree about the same data. This is the
  same lineage question ADR 0111 left unresolved for OGA.
- **`circse` Stanza package.** Stanza's `resources_1.15.0.json` lists no pretrain
  dependency for `circse`'s `lemma` model, but lists `conll17` for its `pos`
  and `depparse`. Its treebank (29,055 tokens per ADR 0132) is the one with a BY-SA
  `LICENSE.txt` and LASLA-derived annotation.
- **Sabellicus and Archimedes Latinus**, two small corpora in LatinPipe's training
  set: GitHub reports no licence file for either, and their READMEs have no
  licence line. Lineage for the LINDAT model is therefore partly unlicensed as
  well as NC.

## OLA's licence statement against LatinPipe's

| Source | What it says |
|---|---|
| Zenodo `10.5281/zenodo.15183688` v0.2.0 (only one version) | `license: cc-by-sa-4.0` |
| `OperaLatinaAdnotata/OLA` README at `5cd6b06` and on `master` | "Creative Commons Attribution-ShareAlike 4.0 International License (for more details, look also at the repositories of the base texts mentioned above)". Base texts: Perseus `canonical-latinLit`, `csel-dev`, OpenGreekAndLatin `Latin`, `digiliblt`, `priapeia`, `additional-texts`. The repo has no `LICENSE` file |
| OLA website `learn_more.html` (last modified 2025-08-07) | "The texts can be freely downloaded from Zenodo and used under the CC BY-NC 4.0 license." The footer of the pages read (`learn_more`, `syntactic_annotation`): "licensed under a Creative Commons Attribution-NonCommercial 4.0 International License" |
| OGA website `learn_more.html`, same author and template | "used under the CC BY-SA 4.0 license" |
| OLA README on the model | "The morphosyntactic annotation was performed using Latinpipe, whose model can be dowloaded from Hugging Face (`bowphs/latinpipe-evalatin`)". It reports test-set results (POS 97.15, Lemmas 91.38, UAS 84.10, LAS 77.53) and says nothing about the model's licence or training data |
| `bowphs/latinpipe-evalatin` on Hugging Face (`0e1ef4f9`) | No `README.md`, no licence field, no tags beyond `region:us`. `options.json`: `script: latinpipe_evalatin24.py`, train/dev/test `la_giuseppe/*.conllu`, transformers `bowphs/LaBerta`, `bowphs/PhilBerta`, `FacebookAI/xlm-roberta-large` |
| ÚFAL release of LatinPipe (LINDAT `11234/1-5671`) | CC BY-NC-SA 4.0, stated on the LINDAT record and the repo README. Trained on UD 2.13 (NC-SA treebanks), plus two small corpora |

OLA's README does not state any relationship between its licence and the model's.
The ÚFAL code is MPL-2.0, which covers the code, not trained weights. A reader
cannot tell from the instruments whether the Hugging Face weights inherit the
ÚFAL NC-SA terms, carry their own, or carry none. This is the "LDT lineage
unverified" the register records, with one addition: the weights OLA used are not
the weights LINDAT licenses.

## Tag sets and distance from OLA's AGDT CoNLL-U

OLA stores AGDT postags (nine characters), AGDT relations (with `_CO`, `_AP`,
`_ExD` suffixes) and a PAULA Citation layer (ADR 0132). Distance in order, nearest first:

1. **UD Latin-Perseus-trained output.** UD Perseus carries the AGDT 9-character
   postag in the XPOS column (observed in `la_perseus-ud-train.conllu` at
   `63aba6ff`: `v3spsa---`, `n-s---fn-`). A Stanza `perseus` package could emit
   AGDT XPOS, but UD deprels, not AGDT relations. It is also the NC-SA lineage.
2. **UD output** (LatinPipe LINDAT, UDPipe, Stanza others, LatinCy, CLTK): UPOS,
   FEATS and UD deprels. Mapping to AGDT postag is a conversion, not a
   relabelling, and the relations differ in structure (copula, preposition and
   coordination heads).
3. **Dictionary and rule tools** (Collatinus, Whitaker's, Lemlat, Morpheus): own
   morphology, no syntax, ambiguity unresolved. They give candidate lemmas and
   parses per token, so disambiguation and heads would come from a human or an
   LLM.
4. **LiLa Lemma Bank**: a lemma inventory with POS, not an analyser.

## LLM provider terms on output (route c)

Read from the live instruments on 2026-12-12. Quotes are exact.

| Provider and instrument | Output ownership | Use restriction that could reach a published annotation layer |
|---|---|---|
| Anthropic Commercial Terms (effective Jun 17, 2025) | "Customer ... owns its Outputs ... Anthropic hereby assigns to Customer its right, title and interest (if any) in and to Outputs" | D.4: no use "to build a competing product or service, including to train competing AI models" |
| Anthropic Consumer Terms (effective Oct 8, 2025) | "Subject to your compliance with our Terms, we assign to you all our right, title, and interest (if any) in Outputs" | No use "to develop any products or services that compete with our Services, including to develop or train any artificial intelligence or machine learning algorithms or models" |
| OpenAI Terms of Use (effective Jan 1, 2026) | "you ... own the Output. We hereby assign to you all our right, title, and interest, if any, in and to Output." "Our assignment above does not extend to other users' output or any Third Party Output" | "Use Output to develop models that compete with OpenAI" |
| OpenAI Services Agreement | Customer Content terms not separately quoted here | "except for a Permitted Exception, use Output to develop artificial intelligence models that compete with OpenAI's products and services" |
| Google Gemini API Additional Terms | "Google won't claim ownership over that content ... Google may generate the same or similar content for others" | "You may not use the Services to develop models that compete with the Services" |
| Gemma Terms of Use (open weights) | §3.3: "Google claims no rights in Outputs you generate using Gemma" | Prohibited Use Policy incorporated. Outputs "are not deemed Model Derivatives" |
| Llama 3.1 Community License (open weights) | No ownership clause read | If Llama Materials "or any outputs or results" are used "to create, train, fine tune, or otherwise improve an AI model, which is distributed or made available", the model name must begin with "Llama". Output and results are "AS IS" |
| Qwen3-32B, Mistral-Small-24B-Instruct-2501 (Hugging Face cards) | Apache-2.0 | No output clause in an Apache-2.0 licence |

Not read: Mistral's hosted-service terms (the page fetched had no output
section), DeepSeek's model licence, xAI and Cohere terms.

- A grammatical annotation of a public-domain text is "an Output" under each
  provider's terms. None of the terms read says the output must carry a licence or
  attribution, except Llama's naming rule, which applies when output trains a
  distributed model.
- The US Copyright Office published *Copyright and Artificial Intelligence, Part 2:
  Copyrightability* on 2025-01-29 (the index page `copyright.gov/ai/` confirms the
  date and topic). The report's conclusions were **not read** for this note, so
  whether unreviewed model output is protectable at all is unverified here.
- CLTK 1.5's `LatinGenAIPipeline` and Ollama backends already run an LLM over
  Latin. Their prompts and output schema were not read.

## Open uncertainties

1. **The weights behind OLA.** No licence, card or training-data description for
   `bowphs/latinpipe-evalatin`; training data is a local `la_giuseppe` treebank.
2. **OLA's own licence.** Zenodo and GitHub say BY-SA 4.0; the OLA website says BY-NC
   4.0. Which is intended is unknown; no author was contacted.
3. **LDT licence.** `treebank_data` says BY-SA 3.0 US; UD Perseus, converted from LDT
   2.1, says BY-NC-SA 2.5.
4. **LASLA relicensing.** UD Latin-CIRCSE (BY-SA 4.0) and the LiLa lemma bank (BY-SA
   4.0, from Lemlat's NC-SA list) each republish NC-SA-derived content under BY-SA
   without an explanatory statement in the instruments read.
5. **Whether any NC model licence reaches output.** The instruments are silent;
   it is a legal reading and belongs to the policy ruling.
6. **Whitaker's `DICTLINE.GEN` sources and Morpheus Latin `stemsrc` origins** are
   undocumented in the files read.
7. **Collatinus tagger** lineage: LASLA text used "with permission" for training; the
   scope of that permission is not stated.
8. **LLM route:** the US Copyright Office report's conclusions, Mistral hosted terms
   and DeepSeek's model licence were not read; no accuracy was measured for any tool.
9. **Latin accuracy** for the permissive tools (Whitaker's, Collatinus, Morpheus) was
   not measured. That is a measurement for a sample task, not a licence fact.

## Sources

All read 2026-12-12 unless stated.

- ÚFAL LatinPipe: `ufal/evalatin2024-latinpipe` at `cb25e7d0` (`README.md`,
  `LICENSE` MPL-2.0, `latinpipe-evalatin24-240520/README.md`, `data/fetch_data.sh`);
  LINDAT `https://lindat.mff.cuni.cz/repository/xmlui/handle/11234/1-5671`.
- OLA: `https://zenodo.org/api/records/15183688`; `OperaLatinaAdnotata/OLA` at
  `5cd6b06` and `0bdcb7c`; `https://varro.informatik.uni-leipzig.de/ola/en/learn_more.html`
  and `.../oga/en/learn_more.html`;
  `https://huggingface.co/bowphs/latinpipe-evalatin` at `0e1ef4f9` (`options.json`);
  `bowphs/PhilBerta` `acfe65d4` and `bowphs/LaBerta` `94fab857` (Apache-2.0).
- UDPipe: `https://ufal.mff.cuni.cz/udpipe/2/models`, `.../udpipe/1/models`;
  `ufal/udpipe` at `9158bf7b`.
- Stanza: `stanfordnlp/stanza-la` card (Apache-2.0); `stanfordnlp/stanza` tags
  v1.15.0 `default_packages.py`; `stanfordnlp/stanza-resources` `resources_1.15.0.json`
  (read on `main`, `c6c01701`; the pinned commit is `569db9d` per
  `doc/third-party-data.md`).
- UD treebanks at `LICENSE.txt` and README: Perseus `63aba6ff`, PROIEL `56e6e8c8`,
  ITTB `16cc97fc`, LLCT `9c3ae5a1`, UDante `7acfe95c`, CIRCSE `751d2114`.
- LASLA: `CIRCSE/LASLA` `c2e2bb65`; the Dataverse announcement
  (`https://www.mail-archive.com/corpora@list.elra.info/msg02216.html`).
- LatinCy: `https://huggingface.co/latincy/la_core_web_lg` at `eef57207` (card);
  `latincy/latincy` MIT per GitHub.
- CLTK: `cltk/cltk` `33e16533` (`pipelines.py`, `nlp.py`, `docs/pipelines.md`);
  `cltk/lat_models_cltk` `ea86177d`.
- Collatinus: `biblissima/collatinus-11` `e1fef788` (`README.md`, `LISEZ-MOI.md`,
  `NOTES_Tagger.md`, `bin/data/*.la` headers).
- Whitaker's Words: `mk270/whitakers-words` `e958a5bb` (`README.md` Licensing,
  `LICENCE.txt`).
- Lemlat and LiLa: `CIRCSE/LEMLAT3` `e8328948`; `CIRCSE/LiLa_Lemma-Bank`
  `1a1ee929`; Mambrini and Passarotti, *The LiLa Lemma Bank*, JOHD,
  `https://doi.org/10.5334/johd.145`.
- Morpheus: `perseids-tools/morpheus` `ab6898ff`; `PerseusDL/morpheus` `b1b33c56`;
  `PerseusDL/treebank_data` `bf4334f0`. Prior survey: #2301
  (`research/grc-non-nc-lemmatisation`).
- Mouseion: ADR 0111, ADR 0132, `doc/third-party-data.md`,
  `doc/research/oga-src-agdt-lineage.md`.
- LLM terms: Anthropic `https://www.anthropic.com/legal/commercial-terms` and
  `.../consumer-terms`; OpenAI `https://openai.com/policies/row-terms-of-use/` and
  `.../services-agreement/`; `https://ai.google.dev/gemini-api/terms`;
  `https://ai.google.dev/gemma/terms`; `meta-llama/llama-models` Llama 3.1
  `LICENSE`; Hugging Face cards for `Qwen/Qwen3-32B` and
  `mistralai/Mistral-Small-24B-Instruct-2501`; `https://www.copyright.gov/ai/`.

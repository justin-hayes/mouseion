# Named-Entity Recognition Probe

This report measures the three CPU Named-entity packages ADR 0148
decision 4 proposes: German `germeval2014`, Italian `fbk` and French
`wikinergold_charlm`. It records cold load time, process peak RSS,
median per-sentence latency and a hand-checked precision sample on
committed public-domain literary excerpts. No production NLP behaviour
changes with this report.

## Provenance

- Measured: 2026-12-01T15:34:37+00:00
- Host: `dev01`
- Platform: `Linux-6.12.111+deb13-cloud-amd64-x86_64-with-glibc2.41`
- CPUs: 16
- Total memory: 31.3 GiB
- Stanza version: `1.15.1`
- Resource manifest: `stanfordnlp/stanza-resources` at `569db9d983a47931673d7d265361ca93af85d176`
- Regenerate: `PYTHONPATH=nlp/src:gen/python .venv/bin/python nlp/scripts/measure_ner.py --download --model-dir ~/.cache/mouseion-ner-probe --output doc/evidence/ner-probe.md`
- An unavailable model causes the generator to print `SKIP`, exit with
  status 3, and write no report; a committed report is left untouched.

## Method

- Each language is measured in its own process, so `ru_maxrss`
  (Linux, KiB converted to MiB) is that language's peak RSS for the
  whole process lifetime, including model load and tokenization.
- `--download` provisions the three pinned packages into `--model-dir`;
  without it, a missing model makes the run print `SKIP` and write
  nothing.
- Load time is `stanza.Pipeline(...)` construction on a cold process,
  before any text is processed.
- Latency is the median of `perf_counter` timings around one pipeline
  call per sentence. Each timing re-runs tokenization and NER for that
  sentence; a whole-document call before the timings warms the model.
- The sample measures precision only. Recall is not measured: an entity
  the model misses does not appear. Repeated mentions of one name count
  separately, so one frequent character can dominate the sample.
- The sample is hand-judged entity by entity. `Correct` records whether
  the predicted span and label are right; `Homograph` records whether a
  predicted person span is also an ordinary word in the language.
  These judgements were made by the implementing agent and await human
  confirmation.

## Recommendation rule

This is the probe's own rule, not an ADR decision. A package is recommended to adopt when every prediction has a judgement, at least 20 entities are judged, precision is at least 85%, and at least 80% of the person homographs are correct (when the sample contains any). Otherwise the report recommends trying that language's transformer variant.

## German (`de`)

- Sample: [Die Judenbuche — Annette von Droste-Hülshoff](https://www.gutenberg.org/ebooks/45798)
- Sample SHA-256: `4df686b0ebd4cd4cd0091fad6b1dd5cc67cd00c733ec3dc86f161e8aa4b90659`
- Sample file: `nlp/testdata/ner/de_die_judenbuche_excerpt.txt`
- Judgements: `nlp/testdata/ner/de_die_judenbuche_judgements.json`
- Model package: `germeval2014`
- Hugging Face revision: `6b928a48d4c8d8096b9dc75c887da3652f8ef671`
- Transformer variant if needed: `germeval2014_german-nlp-electra`

| Measure | Value |
| --- | ---: |
| Sentences | 278 |
| Tokens | 5011 |
| Load time | 2.22 s |
| Peak RSS | 1339.8 MiB |
| Median per-sentence latency | 12.8 ms |
| Entities found | 113 |
| Entities judged | 113 |
| Entities correct | 100 |
| Precision | 88.5% |
| Person homographs found | 3 |
| Person homographs correct | 3 |
| Predictions without a judgement | 0 |
| Judgements not predicted | 0 |

### Labels

| Label | Predicted | Correct |
| --- | ---: | ---: |
| `PER` | 106 | 100 |
| `LOC` | 4 | 0 |
| `MISC` | 3 | 0 |

### Entities

| # | Sentence | Entity | Label | Correct | Homograph |
| ---: | ---: | --- | --- | :---: | :---: |
| 1 | 1 | `Margret` | `PER` | yes | no |
| 2 | 2 | `Friedrich` | `PER` | yes | no |
| 3 | 6 | `Friedrich` | `PER` | yes | no |
| 4 | 9 | `Margret` | `PER` | yes | no |
| 5 | 10 | `Friedrich` | `PER` | yes | no |
| 6 | 12 | `Friedrich` | `PER` | yes | no |
| 7 | 14 | `Margret` | `PER` | yes | no |
| 8 | 15 | `Semmler` | `PER` | yes | no |
| 9 | 20 | `Margret` | `PER` | yes | no |
| 10 | 22 | `Friedrich` | `PER` | yes | no |
| 11 | 22 | `Friedrich` | `PER` | yes | no |
| 12 | 25 | `Johannes` | `PER` | yes | no |
| 13 | 28 | `Johannes` | `PER` | yes | no |
| 14 | 28 | `Margret` | `PER` | yes | no |
| 15 | 29 | `Margret` | `PER` | yes | no |
| 16 | 31 | `Friedrichs` | `PER` | yes | no |
| 17 | 34 | `Friedrich` | `PER` | yes | no |
| 18 | 35 | `Friedrich` | `PER` | yes | no |
| 19 | 36 | `Friedrich` | `PER` | yes | no |
| 20 | 36 | `Simon` | `PER` | yes | no |
| 21 | 37 | `Drillich` | `PER` | no | no |
| 22 | 40 | `Johannes` | `PER` | yes | no |
| 23 | 40 | `Margret` | `PER` | yes | no |
| 24 | 43 | `Johannes` | `PER` | yes | no |
| 25 | 44 | `Margret` | `PER` | yes | no |
| 26 | 46 | `Friedrich` | `PER` | yes | no |
| 27 | 49 | `Johannes` | `PER` | yes | no |
| 28 | 49 | `Friedrich` | `PER` | yes | no |
| 29 | 50 | `Margret` | `PER` | yes | no |
| 30 | 52 | `Simon` | `PER` | yes | no |
| 31 | 53 | `Margret` | `PER` | yes | no |
| 32 | 60 | `Friedrich` | `PER` | yes | no |
| 33 | 61 | `Friedrich` | `PER` | yes | no |
| 34 | 62 | `Margret` | `PER` | yes | no |
| 35 | 65 | `Simon` | `PER` | yes | no |
| 36 | 65 | `Simon` | `PER` | yes | no |
| 37 | 67 | `Friedrich` | `PER` | yes | no |
| 38 | 72 | `Friedrich` | `PER` | yes | no |
| 39 | 73 | `Simon` | `PER` | yes | no |
| 40 | 75 | `Simon` | `PER` | yes | no |
| 41 | 85 | `Margret` | `PER` | yes | no |
| 42 | 88 | `Simon` | `PER` | yes | no |
| 43 | 92 | `Friedrich` | `PER` | yes | no |
| 44 | 93 | `Simon` | `PER` | yes | no |
| 45 | 96 | `Ohm` | `PER` | no | no |
| 46 | 96 | `Friedrich` | `PER` | yes | no |
| 47 | 98 | `Margret` | `PER` | yes | no |
| 48 | 99 | `Friedrich` | `PER` | yes | no |
| 49 | 100 | `Margret` | `PER` | yes | no |
| 50 | 100 | `Friedrich` | `PER` | yes | no |
| 51 | 110 | `Förster` | `PER` | no | no |
| 52 | 112 | `Blaukittel` | `LOC` | no | no |
| 53 | 116 | `Mond` | `LOC` | no | no |
| 54 | 118 | `Mond` | `LOC` | no | no |
| 55 | 119 | `Friedrich` | `PER` | yes | no |
| 56 | 123 | `Walde` | `LOC` | no | no |
| 57 | 125 | `Friedrich` | `PER` | yes | no |
| 58 | 128 | `Friedrich` | `PER` | yes | no |
| 59 | 135 | `Friedrich, was war das?` | `MISC` | no | no |
| 60 | 140 | `Friedrich` | `PER` | yes | no |
| 61 | 141 | `Friedrich` | `PER` | yes | no |
| 62 | 144 | `Brandis` | `PER` | yes | no |
| 63 | 152 | `Wohin Ihr sie geschickt habt` | `MISC` | no | no |
| 64 | 154 | `Brandis` | `PER` | yes | no |
| 65 | 155 | `Brandis` | `PER` | yes | no |
| 66 | 155 | `Friedrich` | `PER` | yes | no |
| 67 | 158 | `gottlob` | `PER` | no | no |
| 68 | 160 | `Friedrich` | `PER` | yes | no |
| 69 | 174 | `Friedrich` | `PER` | yes | no |
| 70 | 175 | `Brandis` | `PER` | yes | no |
| 71 | 177 | `Heinrich Flintenriemen` | `PER` | yes | no |
| 72 | 180 | `Friedrich` | `PER` | yes | no |
| 73 | 186 | `Friedrichs` | `PER` | yes | no |
| 74 | 187 | `Förster` | `PER` | no | no |
| 75 | 192 | `Friedrich` | `PER` | yes | no |
| 76 | 194 | `Margret` | `PER` | yes | no |
| 77 | 195 | `Friedrich` | `PER` | yes | no |
| 78 | 196 | `Margret` | `PER` | yes | no |
| 79 | 200 | `Friedrich` | `PER` | yes | no |
| 80 | 203 | `Margret` | `PER` | yes | no |
| 81 | 206 | `Friedrich` | `PER` | yes | no |
| 82 | 207 | `Margret` | `PER` | yes | no |
| 83 | 208 | `Hülsmeyer` | `PER` | yes | no |
| 84 | 209 | `Friedrich` | `PER` | yes | no |
| 85 | 210 | `Gretchen Siemers` | `PER` | yes | no |
| 86 | 212 | `Friedrich` | `PER` | yes | no |
| 87 | 214 | `Margret` | `PER` | yes | no |
| 88 | 215 | `Kapp` | `PER` | yes | no |
| 89 | 217 | `Mergel` | `PER` | yes | yes |
| 90 | 217 | `M.` | `PER` | no | no |
| 91 | 217 | `Mergel` | `PER` | yes | yes |
| 92 | 217 | `Friedrich` | `PER` | yes | no |
| 93 | 224 | `Margret` | `PER` | yes | no |
| 94 | 227 | `Brandis` | `PER` | yes | no |
| 95 | 229 | `Margret` | `PER` | yes | no |
| 96 | 236 | `Margret` | `PER` | yes | no |
| 97 | 240 | `Margret` | `PER` | yes | no |
| 98 | 241 | `Friedrich` | `PER` | yes | no |
| 99 | 242 | `Friedrich` | `PER` | yes | no |
| 100 | 247 | `Friedrich` | `PER` | yes | no |
| 101 | 247 | `, Friedrich, antworte doch, soll ich zum Doktor?` | `MISC` | no | no |
| 102 | 253 | `Mergel` | `PER` | yes | yes |
| 103 | 253 | `Friedrich` | `PER` | yes | no |
| 104 | 256 | `Brandis` | `PER` | yes | no |
| 105 | 261 | `Friedrich` | `PER` | yes | no |
| 106 | 265 | `Johannes` | `PER` | yes | no |
| 107 | 267 | `Friedrich` | `PER` | yes | no |
| 108 | 269 | `Friedrich` | `PER` | yes | no |
| 109 | 271 | `Johannes` | `PER` | yes | no |
| 110 | 273 | `Friedrich` | `PER` | yes | no |
| 111 | 274 | `Margret` | `PER` | yes | no |
| 112 | 275 | `Friedrich` | `PER` | yes | no |
| 113 | 277 | `Johannes` | `PER` | yes | no |

### Recommendation

**Adopt.** precision 88% on 113 judged entities clears the probe's floors.

## Italian (`it`)

- Sample: [I promessi sposi — Alessandro Manzoni](https://www.gutenberg.org/ebooks/45334)
- Sample SHA-256: `706fdf6a507ac24c5f444ebb5724ac236056414810fa2b19d9b48fdcb9eeff9a`
- Sample file: `nlp/testdata/ner/it_i_promessi_sposi_excerpt.txt`
- Judgements: `nlp/testdata/ner/it_i_promessi_sposi_judgements.json`
- Model package: `fbk`
- Hugging Face revision: `56584df8218c8db87a8941383cd3ab9741bc28d2`
- Transformer variant if needed: `fbk_bert`

| Measure | Value |
| --- | ---: |
| Sentences | 229 |
| Tokens | 5227 |
| Load time | 2.07 s |
| Peak RSS | 1022.6 MiB |
| Median per-sentence latency | 18.6 ms |
| Entities found | 51 |
| Entities judged | 51 |
| Entities correct | 43 |
| Precision | 84.3% |
| Person homographs found | 9 |
| Person homographs correct | 6 |
| Predictions without a judgement | 0 |
| Judgements not predicted | 0 |

### Labels

| Label | Predicted | Correct |
| --- | ---: | ---: |
| `PER` | 51 | 43 |

### Entities

| # | Sentence | Entity | Label | Correct | Homograph |
| ---: | ---: | --- | --- | :---: | :---: |
| 1 | 9 | `don Abbondio` | `PER` | yes | no |
| 2 | 10 | `Renzo Tramaglino` | `PER` | yes | no |
| 3 | 10 | `Lucia Mondella` | `PER` | yes | no |
| 4 | 12 | `Abbondio` | `PER` | yes | no |
| 5 | 20 | `don Abbondio` | `PER` | yes | no |
| 6 | 23 | `Orsù` | `PER` | no | no |
| 7 | 31 | `Zitto` | `PER` | no | no |
| 8 | 32 | `don Rodrigo` | `PER` | yes | no |
| 9 | 34 | `don Abbondio` | `PER` | yes | no |
| 10 | 44 | `don Rodrigo` | `PER` | yes | no |
| 11 | 55 | `Don Abbondio` | `PER` | yes | no |
| 12 | 57 | `don Abbondio` | `PER` | yes | no |
| 13 | 59 | `Don Abbondio` | `PER` | yes | no |
| 14 | 82 | `Abbondio` | `PER` | yes | no |
| 15 | 86 | `Don Abbondio` | `PER` | yes | no |
| 16 | 96 | `Abbondio` | `PER` | yes | no |
| 17 | 103 | `don Abbondio` | `PER` | yes | no |
| 18 | 104 | `Renzo` | `PER` | yes | no |
| 19 | 105 | `Lucia` | `PER` | yes | no |
| 20 | 113 | `don Rodrigo` | `PER` | yes | no |
| 21 | 118 | `don Abbondio` | `PER` | yes | no |
| 22 | 119 | `don Abbondio` | `PER` | yes | no |
| 23 | 119 | `Perpetua` | `PER` | yes | yes |
| 24 | 122 | `don Abbondio` | `PER` | yes | no |
| 25 | 137 | `Perpetua` | `PER` | yes | yes |
| 26 | 138 | `don Abbondio` | `PER` | yes | no |
| 27 | 139 | `Perpetua` | `PER` | yes | yes |
| 28 | 152 | `don Abbondio` | `PER` | yes | no |
| 29 | 153 | `Perpetua` | `PER` | yes | yes |
| 30 | 153 | `Abbondio` | `PER` | yes | no |
| 31 | 156 | `Perpetua` | `PER` | yes | yes |
| 32 | 157 | `Dio` | `PER` | no | yes |
| 33 | 164 | `don Abbondio` | `PER` | yes | no |
| 34 | 177 | `Dio` | `PER` | no | yes |
| 35 | 190 | `Abbondio` | `PER` | yes | no |
| 36 | 206 | `Condé` | `PER` | yes | no |
| 37 | 206 | `Rocroi` | `PER` | no | no |
| 38 | 207 | `Don Abbondio` | `PER` | yes | no |
| 39 | 209 | `Renzo` | `PER` | yes | no |
| 40 | 210 | `Dio` | `PER` | no | yes |
| 41 | 213 | `Abbondio` | `PER` | yes | no |
| 42 | 213 | `Perpetua` | `PER` | yes | yes |
| 43 | 219 | `Renzo` | `PER` | yes | no |
| 44 | 221 | `Ruminò` | `PER` | no | no |
| 45 | 224 | `Bravi` | `PER` | no | no |
| 46 | 224 | `don Rodrigo` | `PER` | yes | no |
| 47 | 224 | `Renzo` | `PER` | yes | no |
| 48 | 227 | `don Abbondio` | `PER` | yes | no |
| 49 | 227 | `Renzo` | `PER` | yes | no |
| 50 | 228 | `Lorenzo` | `PER` | yes | no |
| 51 | 228 | `Renzo` | `PER` | yes | no |

### Recommendation

**Try the transformer variant.** precision 84% is below the probe's 85% floor.

## French (`fr`)

- Sample: [Candide, ou l'optimisme — Voltaire](https://www.gutenberg.org/ebooks/4650)
- Sample SHA-256: `b49edff20c55610233643352cd82076a31d23cccff8d207480d0747dece2f44a`
- Sample file: `nlp/testdata/ner/fr_candide_excerpt.txt`
- Judgements: `nlp/testdata/ner/fr_candide_judgements.json`
- Model package: `wikinergold_charlm`
- Hugging Face revision: `caeb7742148cb0368e4a0f2c68a0f7b09bc22880`
- Transformer variant if needed: `wikinergold_camembert-large`

| Measure | Value |
| --- | ---: |
| Sentences | 96 |
| Tokens | 1814 |
| Load time | 2.12 s |
| Peak RSS | 879.7 MiB |
| Median per-sentence latency | 16.1 ms |
| Entities found | 49 |
| Entities judged | 49 |
| Entities correct | 40 |
| Precision | 81.6% |
| Person homographs found | 20 |
| Person homographs correct | 19 |
| Predictions without a judgement | 0 |
| Judgements not predicted | 0 |

### Labels

| Label | Predicted | Correct |
| --- | ---: | ---: |
| `PER` | 46 | 38 |
| `LOC` | 3 | 2 |

### Entities

| # | Sentence | Entity | Label | Correct | Homograph |
| ---: | ---: | --- | --- | :---: | :---: |
| 1 | 1 | `Vestphalie` | `LOC` | yes | no |
| 2 | 1 | `M. le baron de Thunder-ten-tronckh` | `PER` | yes | no |
| 3 | 4 | `Candide` | `PER` | yes | yes |
| 4 | 6 | `Westphalie` | `LOC` | yes | no |
| 5 | 12 | `Madame la baronne` | `PER` | yes | no |
| 6 | 13 | `Cunégonde` | `PER` | yes | no |
| 7 | 15 | `Pangloss` | `PER` | yes | no |
| 8 | 15 | `Candide` | `PER` | yes | yes |
| 9 | 16 | `Pangloss` | `PER` | yes | no |
| 10 | 27 | `Candide` | `PER` | yes | yes |
| 11 | 28 | `Cunégonde` | `PER` | yes | no |
| 12 | 29 | `Thunder-ten-tronckh` | `PER` | yes | no |
| 13 | 29 | `Cunégonde` | `PER` | yes | no |
| 14 | 31 | `Pangloss` | `PER` | yes | no |
| 15 | 32 | `Cunégonde` | `PER` | yes | no |
| 16 | 32 | `Pangloss` | `PER` | yes | no |
| 17 | 33 | `mademoiselle Cunégonde` | `PER` | yes | no |
| 18 | 34 | `Candide` | `PER` | yes | yes |
| 19 | 35 | `Candide` | `PER` | yes | yes |
| 20 | 35 | `Candide` | `PER` | yes | yes |
| 21 | 37 | `Candide` | `PER` | yes | yes |
| 22 | 38 | `Cunégonde` | `PER` | yes | no |
| 23 | 38 | `Candide` | `PER` | yes | yes |
| 24 | 39 | `Cunégonde` | `PER` | yes | no |
| 25 | 39 | `Candide` | `PER` | yes | yes |
| 26 | 43 | `M. le baron de Thunder-ten-tronckh` | `PER` | yes | no |
| 27 | 43 | `Candide` | `PER` | yes | yes |
| 28 | 44 | `Cunégonde` | `PER` | yes | no |
| 29 | 46 | `Candide` | `PER` | yes | yes |
| 30 | 49 | `Candide` | `PER` | yes | yes |
| 31 | 49 | `Valdberghoff-trarbk-dikdorff` | `PER` | no | no |
| 32 | 51 | `Camarade` | `PER` | no | no |
| 33 | 52 | `Candide` | `PER` | yes | yes |
| 34 | 53 | `—Messieurs` | `PER` | no | no |
| 35 | 53 | `Candide` | `PER` | yes | yes |
| 36 | 60 | `Candide` | `PER` | yes | yes |
| 37 | 61 | `M. Pangloss` | `PER` | yes | no |
| 38 | 66 | `Cunégonde` | `PER` | yes | no |
| 39 | 67 | `Bulgares` | `PER` | no | no |
| 40 | 74 | `Bulgares` | `PER` | no | no |
| 41 | 80 | `Candide` | `PER` | yes | yes |
| 42 | 85 | `Dieu` | `PER` | no | yes |
| 43 | 89 | `Candide` | `PER` | yes | yes |
| 44 | 93 | `Bulgares` | `PER` | no | no |
| 45 | 94 | `Candide` | `PER` | yes | yes |
| 46 | 95 | `Candide` | `PER` | yes | yes |
| 47 | 95 | `Dioscoride` | `PER` | yes | no |
| 48 | 96 | `Bulgares` | `PER` | no | no |
| 49 | 96 | `Abares` | `LOC` | no | no |

### Recommendation

**Try the transformer variant.** precision 82% is below the probe's 85% floor.

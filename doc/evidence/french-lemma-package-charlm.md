# French lemma package: character-model measurement

Compares Stanza's French default lemma package (`lemma: combined_nocharlm`, used by Mouseion today) with `lemma: combined_charlm` on the committed French golden corpus. This is evidence only: no production model configuration changes in this report's commit.

## Provenance

- Corpus: `nlp/tests/testdata/french_golden_corpus.json` — Pinned-model golden corpus for French. Section one is the 47-string French regression corpus made of the #2152 probe's 17 approved inputs, 5 typographic-apostrophe copies and 25 extended inputs; the last five extended inputs add en-dash, horizontal-bar and lone-opening-guillemet dialogue. Its expected sentences, tokens, lemmas and target anchors are the reviewed observations. Section two is the #3898 probe's 90-string learner-outcome corpus (552 targets): each target records the reviewed canonical lemma, UPOS and vocabulary decision with its corpus fixes applied, and any invariant the pinned model still gets wrong is in the allowlist, owned by the ticket that repairs it or recording an accepted model limit. Sentence boundaries include the ADR 0102 dialogue repairs.
- Corpus SHA-256: `366fa809ee98ec21b6c0dece7c6d1c861e14a4b5b1143308d36d7c2f3c5587fe`
- Stanza version: `1.15.1`
- Resources: `$STANZA_RESOURCES_DIR` (the pinned models plus the variant lemma checkpoint)
- Regenerate: `STANZA_RESOURCES_DIR=.stanza_resources PYTHONPATH=nlp/src:gen/python .venv/bin/python nlp/scripts/measure_french_lemma_package.py`
- Provision the pinned models first with `python -m mouseion_nlp.provision`, then fetch the variant checkpoint into the same directory:

  ```sh
  PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'
  import stanza
  stanza.download(
      "fr", model_dir=".stanza_resources", processors="lemma",
      package={"lemma": "combined_charlm"},
  )
  PY
  ```

- A missing French lemma model makes the generator print `SKIP`, exit with status 3 and write no report; this committed report is then left unchanged.

## Method

Both runs use the real `Producer` over the whole corpus. The product pipeline supplies every processor and model exactly as the server does; the variant changes only `package["lemma"]`. A corpus target counts as a raw-lemma match when the expected lemma is the raw lemma of at least one emitted word overlapping the target's document-absolute span. Multiword tokens contribute every word they expand to. Canonical matches apply the same test to the producer's canonical lemma. Targets marked `pending` in the appendix depend on the #3899 spelling and referent policy and are still measured, because the marker is metadata, not a waiver.

Token surfaces and document-absolute spans were identical in both runs: **yes**. The lemma checkpoint is therefore the only difference.

## Headline

| Measure | `combined_nocharlm` (current) | `combined_charlm` (variant) | Delta |
| --- | ---: | ---: | ---: |
| Raw lemma matches | 650 (97.3%) | 648 (97.0%) | -2 |
| Canonical lemma matches | 651 (97.5%) | 651 (97.5%) | +0 |

- Targets whose raw or canonical lemma changed: 8
- Fixed by the variant: 2 (`clous`, `paissaient`)
- Broken by the variant: 4 (`tenons`, `Aujourd’hui`, `eussent`, `ETAT`)
- Targets pending the #3899 spelling and referent policy: 15

Historical note (2026-12-13): #3899 has since resolved those 15 targets, and the
French golden corpus now records each one as its reviewed expectation rather
than a pending-policy target. The counts above are the measurement as run and
are not rewritten.

## Lemma-error targets (#3908)

The eight reviewed lemma-error targets from #3908: correctly tokenized words whose pinned-package lemma the corpus records wrong.

| Target | Expected | `combined_nocharlm` raw lemma | `combined_charlm` raw lemma | Outcome |
| --- | --- | --- | --- | --- |
| `tue` | `taire` | `tuer` | `tuer` | same (miss) |
| `crû` | `croître` | `croire` | `creudre` | changed (both miss) |
| `fous` | `foutre` | `fou` | `fou` | same (miss) |
| `fiche` | `ficher` | `fiche` | `fiche` | same (miss) |
| `paissaient` | `paître` | `paisser` | `paître` | **fixed** |
| `prud’hommes` | `prud'homme` | `prud'home` | `prud’homme` | changed (both miss) |
| `clous` | `clou` | `clous` | `clou` | **fixed** |
| `semblant` | `semblant` | `sembler` | `sembler` | same (miss) |

## Targets whose lemma changed

| Target id | Form | Expected | `combined_nocharlm` raw lemma | `combined_charlm` raw lemma | Outcome |
| --- | --- | --- | --- | --- | --- |
| op-08 | `tenons` | `tenir` | `tenir` | `tenen-nour` | **broken** |
| el-05 | `Aujourd’hui` | `aujourd'hui` | `aujourd'hui` | `aujourd’hui` | **broken** |
| el-05 | `prud’hommes` | `prud'homme` | `prud'home` | `prud’homme` | changed (both miss) |
| sb-02 | `clous` | `clou` | `clous` | `clou` | **fixed** |
| vm-04 | `crû` | `croître` | `croire` | `creudre` | changed (both miss) |
| vm-08 | `eussent` | `avoir` | `avoir` | `aux` | **broken** |
| na-01 | `paissaient` | `paître` | `paisser` | `paître` | **fixed** |
| or-05 | `ETAT` | `etat` | `ETAT` | `état` | **broken** |

## Per category

| Category | Targets | Raw matches current | Raw matches variant | Delta | Changed |
| --- | ---: | ---: | ---: | ---: | ---: |
| anchoring | 116 | 116 | 116 | +0 | 0 |
| opaque-pronominal | 63 | 61 | 60 | -1 | 1 |
| inversion-clitic | 37 | 33 | 33 | +0 | 0 |
| elision | 41 | 36 | 35 | -1 | 2 |
| contraction | 37 | 37 | 37 | +0 | 0 |
| negation-particle | 45 | 45 | 45 | +0 | 0 |
| multiword-expression | 52 | 51 | 51 | +0 | 0 |
| sentence-boundary | 63 | 60 | 61 | +1 | 1 |
| verb-morphology | 46 | 45 | 44 | -1 | 2 |
| noun-adjective | 41 | 40 | 41 | +1 | 1 |
| orthography | 39 | 39 | 38 | -1 | 1 |
| proper-name | 44 | 44 | 44 | +0 | 0 |
| register | 44 | 43 | 43 | +0 | 0 |

## Provisioning cost

| Model file | Bytes |
| --- | ---: |
| lemma combined_nocharlm | 2,813,969 |
| lemma combined_charlm | 9,368,669 |
| forward charlm newswiki | 20,094,072 |
| backward charlm newswiki | 20,094,073 |

The lemma checkpoint grows by 6,554,700 bytes (6.25 MiB).

The variant declares these dependencies: `forward_charlm/newswiki`, `backward_charlm/newswiki`.
The pinned French default already provisions the same forward and backward `newswiki` character models for `pos` and `depparse`, so switching the lemma package adds no character-model download to a deployment that runs the default package.

## Recommendation

Keep `lemma: combined_nocharlm`. The variant moves the corpus raw-lemma score from 650 to 648 (-0.3 percentage points) and the canonical score from 651 to 651, a net regression of 2 raw targets. It changes 8 targets. Of the 8 #3908 lemma-error targets it fixes 2 (`clous`, `paissaient`), leaves 6 wrong (`fiche`, `prud’hommes`, `semblant`, `tue`, `crû`, `fous`), breaks 0 and changes 2 between two wrong lemmas (`prud’hommes`, `crû`). It fixes 2 targets overall and breaks 4 (`tenons`, `Aujourd’hui`, `eussent`, `ETAT`). The lemma checkpoint grows by 6.25 MiB. Under the variant the 6 remaining #3908 targets still need the reviewed lemma-exception table, so a checkpoint switch does not retire that table. Switching the French lemma package is a later decision; this measurement does not make it.

## Every corpus target

| Target id | Form | Expected | Current raw lemma | Variant raw lemma | Raw outcome | Policy |
| --- | --- | --- | --- | --- | --- | --- |
| S01 | `vois` | `voir` | `voir` | `voir` | same (match) |  |
| S01 | `homme` | `homme` | `homme` | `homme` | same (match) |  |
| S01 | `près` | `près` | `près` | `près` | same (match) |  |
| S01 | `marché` | `marché` | `marché` | `marché` | same (match) |  |
| S02 | `accord` | `accord` | `accord` | `accord` | same (match) |  |
| S02 | `point` | `point` | `point` | `point` | same (match) |  |
| S03 | `habille` | `habiller` | `habiller` | `habiller` | same (match) |  |
| S03 | `avant` | `avant` | `avant` | `avant` | same (match) |  |
| S03 | `partir` | `partir` | `partir` | `partir` | same (match) |  |
| S04 | `va` | `aller` | `aller` | `aller` | same (match) |  |
| S04 | `fermer` | `fermer` | `fermer` | `fermer` | same (match) |  |
| S04 | `porte` | `porte` | `porte` | `porte` | same (match) |  |
| S05 | `donne` | `donner` | `donner` | `donner` | same (match) |  |
| S05 | `ne` | `ne` | `ne` | `ne` | same (match) |  |
| S05 | `parle` | `parler` | `parler` | `parler` | same (match) |  |
| S05 | `pas` | `pas` | `pas` | `pas` | same (match) |  |
| S06 | `lave` | `laver` | `laver` | `laver` | same (match) |  |
| S06 | `chemise` | `chemise` | `chemise` | `chemise` | same (match) |  |
| S06 | `repas` | `repas` | `repas` | `repas` | same (match) |  |
| S07 | `lave` | `laver` | `laver` | `laver` | same (match) |  |
| S07 | `petit` | `petit` | `petit` | `petit` | same (match) |  |
| S07 | `déjeuner` | `déjeuner` | `déjeuner` | `déjeuner` | same (match) |  |
| S08 | `lave` | `laver` | `laver` | `laver` | same (match) |  |
| S08 | `mains` | `main` | `main` | `main` | same (match) |  |
| S08 | `avant` | `avant` | `avant` | `avant` | same (match) |  |
| S08 | `manger` | `manger` | `manger` | `manger` | same (match) |  |
| S09 | `va` | `aller` | `aller` | `aller` | same (match) |  |
| S09 | `marché` | `marché` | `marché` | `marché` | same (match) |  |
| S09 | `sœur` | `sœur` | `sœur` | `sœur` | same (match) |  |
| S10 | `revient` | `revenir` | `revenir` | `revenir` | same (match) |  |
| S10 | `mêmes` | `même` | `même` | `même` | same (match) |  |
| S10 | `questions` | `question` | `question` | `question` | same (match) |  |
| S10 | `soir` | `soir` | `soir` | `soir` | same (match) |  |
| S11 | `revient` | `revenir` | `revenir` | `revenir` | same (match) |  |
| S11 | `marché` | `marché` | `marché` | `marché` | same (match) |  |
| S11 | `pommes` | `pomme` | `pomme` | `pomme` | same (match) |  |
| S12 | `prix` | `prix` | `prix` | `prix` | same (match) |  |
| S12 | `pommes` | `pomme` | `pomme` | `pomme` | same (match) |  |
| S12 | `augmenté` | `augmenter` | `augmenter` | `augmenter` | same (match) |  |
| S13 | `boit` | `boire` | `boire` | `boire` | same (match) |  |
| S13 | `café` | `café` | `café` | `café` | same (match) |  |
| S13 | `mange` | `manger` | `manger` | `manger` | same (match) |  |
| S13 | `fruits` | `fruit` | `fruit` | `fruit` | same (match) |  |
| S14 | `Où` | `où` | `où` | `où` | same (match) |  |
| S14 | `va` | `aller` | `aller` | `aller` | same (match) |  |
| S14 | `magasin` | `magasin` | `magasin` | `magasin` | same (match) |  |
| S14 | `fermé` | `fermer` | `fermer` | `fermer` | same (match) |  |
| S15 | `sûr` | `sûr` | `sûr` | `sûr` | same (match) |  |
| S15 | `viendra` | `venir` | `venir` | `venir` | same (match) |  |
| S15 | `soir` | `soir` | `soir` | `soir` | same (match) |  |
| S16 | `là` | `là` | `là` | `là` | same (match) |  |
| S16 | `dit` | `dire` | `dire` | `dire` | same (match) |  |
| S16 | `repart` | `repartir` | `repartir` | `repartir` | same (match) |  |
| S16 | `demain` | `demain` | `demain` | `demain` | same (match) |  |
| S17 | `faut` | `falloir` | `falloir` | `falloir` | same (match) |  |
| S17 | `partir` | `partir` | `partir` | `partir` | same (match) |  |
| S01c | `vois` | `voir` | `voir` | `voir` | same (match) |  |
| S01c | `homme` | `homme` | `homme` | `homme` | same (match) |  |
| S01c | `près` | `près` | `près` | `près` | same (match) |  |
| S01c | `marché` | `marché` | `marché` | `marché` | same (match) |  |
| S02c | `accord` | `accord` | `accord` | `accord` | same (match) |  |
| S02c | `point` | `point` | `point` | `point` | same (match) |  |
| S03c | `habille` | `habiller` | `habiller` | `habiller` | same (match) |  |
| S03c | `avant` | `avant` | `avant` | `avant` | same (match) |  |
| S03c | `partir` | `partir` | `partir` | `partir` | same (match) |  |
| S04c | `va` | `aller` | `aller` | `aller` | same (match) |  |
| S04c | `fermer` | `fermer` | `fermer` | `fermer` | same (match) |  |
| S04c | `porte` | `porte` | `porte` | `porte` | same (match) |  |
| S05c | `donne` | `donner` | `donner` | `donner` | same (match) |  |
| S05c | `ne` | `ne` | `ne` | `ne` | same (match) |  |
| S05c | `parle` | `parler` | `parler` | `parler` | same (match) |  |
| S05c | `pas` | `pas` | `pas` | `pas` | same (match) |  |
| X01 | `lave` | `laver` | `laver` | `laver` | same (match) |  |
| X02 | `aperçois` | `apercevoir` | `apercevoir` | `apercevoir` | same (match) |  |
| X02 | `pleut` | `pleuvoir` | `pleuvoir` | `pleuvoir` | same (match) |  |
| X03 | `souviens` | `souvenir` | `souvenir` | `souvenir` | same (match) |  |
| X04 | `parlent` | `parler` | `parler` | `parler` | same (match) |  |
| X04 | `jour` | `jour` | `jour` | `jour` | same (match) |  |
| X05 | `levée` | `lever` | `lever` | `lever` | same (match) |  |
| X05 | `tôt` | `tôt` | `tôt` | `tôt` | same (match) |  |
| X06 | `allons` | `aller` | `aller` | `aller` | same (match) |  |
| X07 | `vais` | `aller` | `aller` | `aller` | same (match) |  |
| X07 | `demain` | `demain` | `demain` | `demain` | same (match) |  |
| X08 | `Va` | `aller` | `aller` | `aller` | same (match) |  |
| X09 | `trompes` | `tromper` | `tromper` | `tromper` | same (match) |  |
| X10 | `vont` | `aller` | `aller` | `aller` | same (match) |  |
| X10 | `ensemble` | `ensemble` | `ensemble` | `ensemble` | same (match) |  |
| X11 | `lave` | `laver` | `laver` | `laver` | same (match) |  |
| X11 | `mains` | `main` | `main` | `main` | same (match) |  |
| X12 | `aime` | `aimer` | `aimer` | `aimer` | same (match) |  |
| X12 | `huile` | `huile` | `huile` | `huile` | same (match) |  |
| X12 | `olive` | `olive` | `olive` | `olive` | same (match) |  |
| X13 | `hôtel` | `hôtel` | `hôtel` | `hôtel` | same (match) |  |
| X13 | `fermé` | `fermer` | `fermer` | `fermer` | same (match) |  |
| X14 | `héros` | `héros` | `héros` | `héros` | same (match) |  |
| X14 | `arrive` | `arriver` | `arriver` | `arriver` | same (match) |  |
| X15 | `dit` | `dire` | `dire` | `dire` | same (match) |  |
| X16 | `viens` | `venir` | `venir` | `venir` | same (match) |  |
| X16 | `demanda` | `demander` | `demander` | `demander` | same (match) |  |
| X17 | `viens` | `venir` | `venir` | `venir` | same (match) |  |
| X17 | `demanda` | `demander` | `demander` | `demander` | same (match) |  |
| X18 | `n'` | `ne` | `ne` | `ne` | same (match) |  |
| X18 | `sais` | `savoir` | `savoir` | `savoir` | same (match) |  |
| X19 | `vu` | `voir` | `voir` | `voir` | same (match) |  |
| X19 | `hier` | `hier` | `hier` | `hier` | same (match) |  |
| X20 | `Aujourd'hui` | `aujourd'hui` | `aujourd'hui` | `aujourd'hui` | same (match) |  |
| X20 | `prend` | `prendre` | `prendre` | `prendre` | same (match) |  |
| X20 | `petit-déjeuner` | `petit-déjeuner` | `petit-déjeuner` | `petit-déjeuner` | same (match) |  |
| X21 | `viens` | `venir` | `venir` | `venir` | same (match) |  |
| X21 | `demanda` | `demander` | `demander` | `demander` | same (match) |  |
| X22 | `viens` | `venir` | `venir` | `venir` | same (match) |  |
| X22 | `demanda` | `demander` | `demander` | `demander` | same (match) |  |
| X23 | `faut` | `falloir` | `falloir` | `falloir` | same (match) |  |
| X23 | `partir` | `partir` | `partir` | `partir` | same (match) |  |
| X24 | `viens` | `venir` | `venir` | `venir` | same (match) |  |
| X25 | `viens` | `venir` | `venir` | `venir` | same (match) |  |
| op-01 | `prend` | `prendre` | `prendre` | `prendre` | same (match) | pending |
| op-01 | `prend` | `prendre` | `prendre` | `prendre` | same (match) |  |
| op-01 | `arbitre` | `arbitre` | `arbitre` | `arbitre` | same (match) |  |
| op-01 | `mérite` | `mérite` | `mérite` | `mérite` | same (match) |  |
| op-01 | `perd` | `perdre` | `perdre` | `perdre` | same (match) |  |
| op-02 | `faite` | `faire` | `faire` | `faire` | same (match) | pending |
| op-02 | `semblait` | `sembler` | `sembler` | `sembler` | same (match) |  |
| op-02 | `dure` | `dur` | `dur` | `dur` | same (match) |  |
| op-02 | `campagne` | `campagne` | `campagne` | `campagne` | same (match) |  |
| op-02 | `mois` | `mois` | `mois` | `mois` | same (match) |  |
| op-03 | `sortis` | `sortir` | `sortir` | `sortir` | same (match) | pending |
| op-03 | `sortit` | `sortir` | `sortir` | `sortir` | same (match) |  |
| op-03 | `tempête` | `tempête` | `tempête` | `tempête` | same (match) |  |
| op-03 | `marins` | `marin` | `marin` | `marin` | same (match) |  |
| op-03 | `malle` | `malle` | `malle` | `malle` | same (match) |  |
| op-03 | `ouvrit` | `ouvrir` | `ouvrir` | `ouvrir` | same (match) |  |
| op-04 | `fiche` | `ficher` | `fiche` | `fiche` | same (miss) |  |
| op-04 | `fait` | `faire` | `faire` | `faire` | same (match) | pending |
| op-04 | `complètement` | `complètement` | `complètement` | `complètement` | same (match) |  |
| op-04 | `semaines` | `semaine` | `semaine` | `semaine` | same (match) |  |
| op-05 | `veut` | `vouloir` | `vouloir` | `vouloir` | same (match) | pending |
| op-05 | `encore` | `encore` | `encore` | `encore` | same (match) |  |
| op-05 | `vendu` | `vendre` | `vendre` | `vendre` | same (match) |  |
| op-05 | `frère` | `frère` | `frère` | `frère` | same (match) |  |
| op-05 | `parents` | `parent` | `parent` | `parent` | same (match) |  |
| op-06 | `va` | `aller` | `aller` | `aller` | same (match) |  |
| op-06 | `y` | `y` | `y` | `y` | same (match) |  |
| op-06 | `on` | `on` | `on` | `on` | same (match) |  |
| op-06 | `tard` | `tard` | `tard` | `tard` | same (match) |  |
| op-06 | `Vas` | `aller` | `vas-y` | `vas-y` | same (miss) |  |
| op-06 | `rejoins` | `rejoindre` | `rejoindre` | `rejoindre` | same (match) |  |
| op-07 | `connaît` | `connaître` | `connaître` | `connaître` | same (match) | pending |
| op-07 | `oncle` | `oncle` | `oncle` | `oncle` | same (match) |  |
| op-07 | `mécanique` | `mécanique` | `mécanique` | `mécanique` | same (match) |  |
| op-07 | `garagiste` | `garagiste` | `garagiste` | `garagiste` | same (match) |  |
| op-07 | `mieux` | `mieux` | `mieux` | `mieux` | same (match) |  |
| op-08 | `tenons` | `tenir` | `tenir` | `tenen-nour` | **broken** | pending |
| op-08 | `faits` | `fait` | `fait` | `fait` | same (match) |  |
| op-08 | `rumeurs` | `rumeur` | `rumeur` | `rumeur` | same (match) |  |
| op-08 | `laissons` | `laisser` | `laisser` | `laisser` | same (match) |  |
| op-08 | `instant` | `instant` | `instant` | `instant` | same (match) |  |
| op-09 | `doutais` | `douter` | `douter` | `douter` | same (match) | pending |
| op-09 | `doute` | `douter` | `douter` | `douter` | same (match) |  |
| op-09 | `viendrait` | `venir` | `venir` | `venir` | same (match) |  |
| op-09 | `exprès` | `exprès` | `exprès` | `exprès` | same (match) |  |
| op-09 | `bien` | `bien` | `bien` | `bien` | same (match) |  |
| op-10 | `aperçue` | `apercevoir` | `apercevoir` | `apercevoir` | same (match) | pending |
| op-10 | `aperçu` | `apercevoir` | `apercevoir` | `apercevoir` | same (match) |  |
| op-10 | `panneau` | `panneau` | `panneau` | `panneau` | same (match) |  |
| op-10 | `tard` | `tard` | `tard` | `tard` | same (match) |  |
| op-11 | `rendu` | `rendre` | `rendre` | `rendre` | same (match) | pending |
| op-11 | `compte` | `compte` | `compte` | `compte` | same (match) |  |
| op-11 | `rendu` | `rendre` | `rendre` | `rendre` | same (match) |  |
| op-11 | `clés` | `clé` | `clé` | `clé` | same (match) |  |
| op-11 | `propriétaire` | `propriétaire` | `propriétaire` | `propriétaire` | same (match) |  |
| op-11 | `rien` | `rien` | `rien` | `rien` | same (match) |  |
| op-12 | `allèrent` | `aller` | `aller` | `aller` | same (match) |  |
| op-12 | `lava` | `laver` | `laver` | `laver` | same (match) |  |
| op-12 | `invités` | `invité` | `invité` | `invité` | same (match) |  |
| op-12 | `vieille` | `vieux` | `vieux` | `vieux` | same (match) |  |
| op-12 | `dame` | `dame` | `dame` | `dame` | same (match) |  |
| op-12 | `longuement` | `longuement` | `longuement` | `longuement` | same (match) |  |
| op-12 | `mains` | `main` | `main` | `main` | same (match) |  |
| inv-01 | `dit` | `dire` | `dire` | `dire` | same (match) |  |
| inv-01 | `il` | `lui` | `lui` | `lui` | same (match) |  |
| inv-01 | `refermant` | `refermer` | `refermer` | `refermer` | same (match) |  |
| inv-01 | `valise` | `valise` | `valise` | `valise` | same (match) |  |
| inv-01 | `aube` | `aube` | `aube` | `aube` | same (match) |  |
| inv-01 | `partirons` | `partir` | `partir` | `partir` | same (match) |  |
| inv-02 | `A` | `avoir` | `avoir` | `avoir` | same (match) |  |
| inv-02 | `elle` | `lui` | `lui` | `lui` | same (match) |  |
| inv-02 | `oublié` | `oublier` | `oublier` | `oublier` | same (match) |  |
| inv-02 | `vraiment` | `vraiment` | `vraiment` | `vraiment` | same (match) |  |
| inv-02 | `rendez-vous` | `rendez-vous` | `rendre`, `vous` | `rendre`, `vous` | same (miss) |  |
| inv-03 | `Va` | `aller` | `aller` | `aller` | same (match) |  |
| inv-03 | `reviens` | `revenir` | `revenir` | `revenir` | same (match) |  |
| inv-03 | `plus` | `plus` | `plus` | `plus` | same (match) |  |
| inv-03 | `jamais` | `jamais` | `jamais` | `jamais` | same (match) |  |
| inv-03 | `ici` | `ici` | `ici` | `ici` | same (match) |  |
| inv-04 | `Donne` | `donner` | `donne-le-moi` | `donne-le-moi` | same (miss) |  |
| inv-04 | `le` | `le` | `donne-le-moi` | `donne-le-moi` | same (miss) |  |
| inv-04 | `moi` | `moi` | `donne-le-moi` | `donne-le-moi` | same (miss) |  |
| inv-04 | `soir` | `soir` | `soir` | `soir` | same (match) |  |
| inv-04 | `plaît` | `plaire` | `plaire` | `plaire` | same (match) |  |
| inv-05 | `reste` | `rester` | `rester` | `rester` | same (match) |  |
| inv-05 | `cerises` | `cerise` | `cerise` | `cerise` | same (match) |  |
| inv-05 | `allez` | `aller` | `aller` | `aller` | same (match) |  |
| inv-05 | `y` | `y` | `y` | `y` | same (match) |  |
| inv-05 | `prenez` | `prendre` | `prendre` | `prendre` | same (match) |  |
| inv-05 | `en` | `en` | `en` | `en` | same (match) |  |
| inv-05 | `autant` | `autant` | `autant` | `autant` | same (match) |  |
| inv-05 | `voulez` | `vouloir` | `vouloir` | `vouloir` | same (match) |  |
| inv-06 | `Qu’` | `que` | `que` | `que` | same (match) |  |
| inv-06 | `racontes` | `raconter` | `raconter` | `raconter` | same (match) |  |
| inv-06 | `là` | `là` | `là` | `là` | same (match) |  |
| inv-06 | `étonna` | `étonner` | `étonner` | `étonner` | same (match) |  |
| inv-07 | `Est` | `être` | `être` | `être` | same (match) |  |
| inv-07 | `voyez` | `voir` | `voir` | `voir` | same (match) |  |
| inv-07 | `souvent` | `souvent` | `souvent` | `souvent` | same (match) |  |
| inv-07 | `cousin` | `cousin` | `cousin` | `cousin` | same (match) |  |
| el-01 | `jusqu'` | `jusque` | `jusque` | `jusque` | same (match) |  |
| el-01 | `puisqu'` | `puisque` | `puisque` | `puisque` | same (match) |  |
| el-01 | `on` | `on` | `on` | `on` | same (match) |  |
| el-01 | `Attends` | `attendre` | `attends-moi` | `attends-moi` | same (miss) |  |
| el-01 | `midi` | `midi` | `midi` | `midi` | same (match) |  |
| el-01 | `doit` | `devoir` | `devoir` | `devoir` | same (match) |  |
| el-01 | `ensemble` | `ensemble` | `ensemble` | `ensemble` | same (match) |  |
| el-02 | `jusqu’` | `jusque` | `jusque` | `jusque` | same (match) |  |
| el-02 | `puisqu’` | `puisque` | `puisque` | `puisque` | same (match) |  |
| el-02 | `on` | `on` | `on` | `on` | same (match) |  |
| el-02 | `Attends` | `attendre` | `attends-moi` | `attends-moi` | same (miss) |  |
| el-02 | `midi` | `midi` | `midi` | `midi` | same (match) |  |
| el-02 | `doit` | `devoir` | `devoir` | `devoir` | same (match) |  |
| el-02 | `ensemble` | `ensemble` | `ensemble` | `ensemble` | same (match) |  |
| el-03 | `Lorsqu’` | `lorsque` | `lorsque` | `lorsque` | same (match) |  |
| el-03 | `quelqu’un` | `quelqu'un` | `quelqu'un` | `quelqu'un` | same (match) |  |
| el-03 | `rentré` | `rentrer` | `rentrer` | `rentrer` | same (match) |  |
| el-03 | `fermé` | `fermer` | `fermer` | `fermer` | same (match) |  |
| el-03 | `volets` | `volet` | `volet` | `volet` | same (match) |  |
| el-04 | `presqu'île` | `presqu'île` | `presque`, `île` | `presque`, `île` | same (miss) |  |
| el-04 | `qu'` | `que` | `que` | `que` | same (match) |  |
| el-04 | `accessible` | `accessible` | `accessible` | `accessible` | same (match) |  |
| el-04 | `marée` | `marée` | `marée` | `marée` | same (match) |  |
| el-04 | `basse` | `bas` | `bas` | `bas` | same (match) |  |
| el-05 | `Aujourd’hui` | `aujourd'hui` | `aujourd'hui` | `aujourd’hui` | **broken** |  |
| el-05 | `prud’hommes` | `prud'homme` | `prud'home` | `prud’homme` | changed (both miss) |  |
| el-05 | `conseil` | `conseil` | `conseil` | `conseil` | same (match) |  |
| el-05 | `rendu` | `rendre` | `rendre` | `rendre` | same (match) |  |
| el-05 | `décision` | `décision` | `décision` | `décision` | same (match) |  |
| el-06 | `entr'ouvrit` | `entrouvrir` | `entrer`, `ouvrir` | `entrer`, `ouvrir` | same (miss) |  |
| el-06 | `œil` | `œil` | `œil` | `œil` | same (match) |  |
| el-06 | `coup` | `coup` | `coup` | `coup` | same (match) |  |
| el-06 | `jeta` | `jeter` | `jeter` | `jeter` | same (match) |  |
| el-06 | `couloir` | `couloir` | `couloir` | `couloir` | same (match) |  |
| el-07 | `S'` | `si` | `si` | `si` | same (match) |  |
| el-07 | `quoiqu'` | `quoique` | `quoique` | `quoique` | same (match) |  |
| el-07 | `pleut` | `pleuvoir` | `pleuvoir` | `pleuvoir` | same (match) |  |
| el-07 | `resterons` | `rester` | `rester` | `rester` | same (match) |  |
| el-07 | `intérieur` | `intérieur` | `intérieur` | `intérieur` | same (match) |  |
| el-07 | `dise` | `dire` | `dire` | `dire` | same (match) |  |
| el-07 | `en` | `en` | `en` | `en` | same (match) |  |
| ct-01 | `Au` | `à` | `à`, `le` | `à`, `le` | same (match) |  |
| ct-01 | `aux` | `à` | `à`, `le` | `à`, `le` | same (match) |  |
| ct-01 | `printemps` | `printemps` | `printemps` | `printemps` | same (match) |  |
| ct-01 | `jardinier` | `jardinier` | `jardinier` | `jardinier` | same (match) |  |
| ct-01 | `arbres` | `arbre` | `arbre` | `arbre` | same (match) |  |
| ct-01 | `vieux` | `vieux` | `vieux` | `vieux` | same (match) |  |
| ct-01 | `amis` | `ami` | `ami` | `ami` | same (match) |  |
| ct-02 | `des` | `un` | `un` | `un` | same (match) |  |
| ct-02 | `du` | `de` | `de`, `le` | `de`, `le` | same (match) |  |
| ct-02 | `œufs` | `œuf` | `œuf` | `œuf` | same (match) |  |
| ct-02 | `beurre` | `beurre` | `beurre` | `beurre` | same (match) |  |
| ct-02 | `lait` | `lait` | `lait` | `lait` | same (match) |  |
| ct-02 | `acheté` | `acheter` | `acheter` | `acheter` | same (match) |  |
| ct-02 | `pris` | `prendre` | `prendre` | `prendre` | same (match) |  |
| ct-03 | `des` | `de` | `de`, `le` | `de`, `le` | same (match) |  |
| ct-03 | `du` | `de` | `de`, `le` | `de`, `le` | same (match) |  |
| ct-03 | `billets` | `billet` | `billet` | `billet` | same (match) |  |
| ct-03 | `dépend` | `dépendre` | `dépendre` | `dépendre` | same (match) |  |
| ct-03 | `date` | `date` | `date` | `date` | same (match) |  |
| ct-03 | `départ` | `départ` | `départ` | `départ` | same (match) |  |
| ct-04 | `auquel` | `lequel` | `à`, `lequel` | `à`, `lequel` | same (match) |  |
| ct-04 | `projet` | `projet` | `projet` | `projet` | same (match) |  |
| ct-04 | `pense` | `penser` | `penser` | `penser` | same (match) |  |
| ct-04 | `mois` | `mois` | `mois` | `mois` | same (match) |  |
| ct-05 | `duquel` | `lequel` | `de`, `lequel` | `de`, `lequel` | same (match) |  |
| ct-05 | `au` | `à` | `à`, `le` | `à`, `le` | same (match) |  |
| ct-05 | `fleuve` | `fleuve` | `fleuve` | `fleuve` | same (match) |  |
| ct-05 | `bord` | `bord` | `bord` | `bord` | same (match) |  |
| ct-05 | `campaient` | `camper` | `camper` | `camper` | same (match) |  |
| ct-05 | `débordé` | `déborder` | `déborder` | `déborder` | same (match) |  |
| ct-05 | `nuit` | `nuit` | `nuit` | `nuit` | same (match) |  |
| ct-06 | `desquelles` | `lequel` | `de`, `lequel` | `de`, `lequel` | same (match) |  |
| ct-06 | `archives` | `archive` | `archive` | `archive` | same (match) |  |
| ct-06 | `historien` | `historien` | `historien` | `historien` | same (match) |  |
| ct-06 | `tiré` | `tirer` | `tirer` | `tirer` | same (match) |  |
| ct-06 | `essentiel` | `essentiel` | `essentiel` | `essentiel` | same (match) |  |
| ct-06 | `livre` | `livre` | `livre` | `livre` | same (match) |  |
| ng-01 | `ne` | `ne` | `ne` | `ne` | same (match) |  |
| ng-01 | `ment` | `mentir` | `mentir` | `mentir` | same (match) |  |
| ng-01 | `jamais` | `jamais` | `jamais` | `jamais` | same (match) |  |
| ng-01 | `plus` | `plus` | `plus` | `plus` | same (match) |  |
| ng-01 | `boit` | `boire` | `boire` | `boire` | same (match) |  |
| ng-01 | `hiver` | `hiver` | `hiver` | `hiver` | same (match) |  |
| ng-01 | `dernier` | `dernier` | `dernier` | `dernier` | same (match) |  |
| ng-02 | `rien` | `rien` | `rien` | `rien` | same (match) |  |
| ng-02 | `vu` | `voir` | `voir` | `voir` | same (match) |  |
| ng-02 | `entendu` | `entendre` | `entendre` | `entendre` | same (match) |  |
| ng-02 | `personne` | `personne` | `personne` | `personne` | same (match) |  |
| ng-02 | `guère` | `guère` | `guère` | `guère` | same (match) |  |
| ng-02 | `patience` | `patience` | `patience` | `patience` | same (match) |  |
| ng-02 | `seule` | `seul` | `seul` | `seul` | same (match) |  |
| ng-02 | `présente` | `présent` | `présent` | `présent` | same (match) |  |
| ng-02 | `Personne` | `personne` | `personne` | `personne` | same (match) |  |
| ng-03 | `ne` | `ne` | `ne` | `ne` | same (match) |  |
| ng-03 | `crains` | `craindre` | `craindre` | `craindre` | same (match) |  |
| ng-03 | `trop` | `trop` | `trop` | `trop` | same (match) |  |
| ng-03 | `tard` | `tard` | `tard` | `tard` | same (match) |  |
| ng-03 | `prévenir` | `prévenir` | `prévenir` | `prévenir` | same (match) |  |
| ng-04 | `que` | `que` | `que` | `que` | same (match) |  |
| ng-04 | `pas` | `pas` | `pas` | `pas` | same (match) |  |
| ng-04 | `mange` | `manger` | `manger` | `manger` | same (match) |  |
| ng-04 | `légumes` | `légume` | `légume` | `légume` | same (match) |  |
| ng-04 | `encore` | `encore` | `encore` | `encore` | same (match) |  |
| ng-04 | `jours` | `jour` | `jour` | `jour` | same (match) |  |
| ng-05 | `faim` | `faim` | `faim` | `faim` | same (match) |  |
| ng-05 | `Si` | `si` | `si` | `si` | same (match) |  |
| ng-05 | `non` | `non` | `non` | `non` | same (match) |  |
| ng-05 | `très` | `très` | `très` | `très` | same (match) |  |
| ng-05 | `dessert` | `dessert` | `dessert` | `dessert` | same (match) |  |
| ng-06 | `point` | `point` | `point` | `point` | same (match) |  |
| ng-06 | `argent` | `argent` | `argent` | `argent` | same (match) |  |
| ng-06 | `même` | `même` | `même` | `même` | same (match) |  |
| ng-06 | `heureux` | `heureux` | `heureux` | `heureux` | same (match) |  |
| ng-07 | `Voilà` | `voilà` | `voilà` | `voilà` | same (match) |  |
| ng-07 | `on` | `on` | `on` | `on` | same (match) |  |
| ng-07 | `y` | `y` | `y` | `y` | same (match) |  |
| ng-07 | `ça` | `ça` | `ça` | `ça` | same (match) |  |
| ng-07 | `comprend` | `comprendre` | `comprendre` | `comprendre` | same (match) |  |
| ng-07 | `énerve` | `énerver` | `énerver` | `énerver` | same (match) |  |
| ng-07 | `problème` | `problème` | `problème` | `problème` | same (match) |  |
| ng-07 | `Voici` | `voici` | `voici` | `voici` | same (match) |  |
| ng-07 | `propose` | `proposer` | `proposer` | `proposer` | same (match) |  |
| mw-01 | `chemin` | `chemin` | `chemin` | `chemin` | same (match) |  |
| mw-01 | `fer` | `fer` | `fer` | `fer` | same (match) |  |
| mw-01 | `pommes` | `pomme` | `pomme` | `pomme` | same (match) |  |
| mw-01 | `terre` | `terre` | `terre` | `terre` | same (match) |  |
| mw-01 | `Autrefois` | `autrefois` | `autrefois` | `autrefois` | same (match) |  |
| mw-01 | `apportait` | `apporter` | `apporter` | `apporter` | same (match) |  |
| mw-01 | `village` | `village` | `village` | `village` | same (match) |  |
| mw-02 | `coup` | `coup` | `coup` | `coup` | same (match) |  |
| mw-02 | `arc-en-ciel` | `arc-en-ciel` | `arc-en-ciel` | `arc-en-ciel` | same (match) |  |
| mw-02 | `grand-mère` | `grand-mère` | `grand-mère` | `grand-mère` | same (match) |  |
| mw-02 | `après-midi` | `après-midi` | `après-midi` | `après-midi` | same (match) |  |
| mw-02 | `apparut` | `apparaître` | `apparaître` | `apparaître` | same (match) |  |
| mw-02 | `interrompit` | `interrompre` | `interrompre` | `interrompre` | same (match) |  |
| mw-02 | `sieste` | `sieste` | `sieste` | `sieste` | same (match) |  |
| mw-03 | `beau` | `beau` | `beau` | `beau` | same (match) |  |
| mw-03 | `protester` | `protester` | `protester` | `protester` | same (match) |  |
| mw-03 | `écoute` | `écouter` | `écouter` | `écouter` | same (match) |  |
| mw-03 | `personne` | `personne` | `personne` | `personne` | same (match) |  |
| mw-04 | `semblant` | `semblant` | `sembler` | `sembler` | same (miss) |  |
| mw-04 | `fait` | `faire` | `faire` | `faire` | same (match) |  |
| mw-04 | `repas` | `repas` | `repas` | `repas` | same (match) |  |
| mw-04 | `entendre` | `entendre` | `entendre` | `entendre` | same (match) |  |
| mw-04 | `rien` | `rien` | `rien` | `rien` | same (match) |  |
| mw-05 | `mouche` | `mouche` | `mouche` | `mouche` | same (match) |  |
| mw-05 | `prends` | `prendre` | `prendre` | `prendre` | same (match) |  |
| mw-05 | `si` | `si` | `si` | `si` | same (match) |  |
| mw-05 | `peu` | `peu` | `peu` | `peu` | same (match) |  |
| mw-05 | `yeux` | `œil` | `œil` | `œil` | same (match) |  |
| mw-05 | `tête` | `tête` | `tête` | `tête` | same (match) |  |
| mw-05 | `coûté` | `coûter` | `coûter` | `coûter` | same (match) |  |
| mw-05 | `manteau` | `manteau` | `manteau` | `manteau` | same (match) |  |
| mw-06 | `a` | `avoir` | `avoir` | `avoir` | same (match) |  |
| mw-06 | `y` | `y` | `y` | `y` | same (match) |  |
| mw-06 | `peu` | `peu` | `peu` | `peu` | same (match) |  |
| mw-06 | `près` | `près` | `près` | `près` | same (match) |  |
| mw-06 | `kilomètres` | `kilomètre` | `kilomètre` | `kilomètre` | same (match) |  |
| mw-06 | `gare` | `gare` | `gare` | `gare` | same (match) |  |
| mw-06 | `trois` | `trois` | `trois` | `trois` | same (match) |  |
| mw-07 | `fur` | `fur` | `fur` | `fur` | same (match) |  |
| mw-07 | `mesure` | `mesure` | `mesure` | `mesure` | same (match) |  |
| mw-07 | `c'est-à-dire` | `c'est-à-dire` | `c'est-à-dire` | `c'est-à-dire` | same (match) |  |
| mw-07 | `plus` | `plus` | `plus` | `plus` | same (match) |  |
| mw-07 | `sentier` | `sentier` | `sentier` | `sentier` | same (match) |  |
| mw-07 | `étroit` | `étroit` | `étroit` | `étroit` | same (match) |  |
| mw-07 | `impraticable` | `impraticable` | `impraticable` | `impraticable` | same (match) |  |
| mw-07 | `avançait` | `avancer` | `avancer` | `avancer` | same (match) |  |
| mw-07 | `presque` | `presque` | `presque` | `presque` | same (match) |  |
| mw-08 | `accord` | `accord` | `accord` | `accord` | same (match) |  |
| mw-08 | `peut-être` | `peut-être` | `peut-être` | `peut-être` | same (match) |  |
| mw-08 | `retrouve` | `retrouver` | `retrouver` | `retrouver` | same (match) |  |
| mw-08 | `cinéma` | `cinéma` | `cinéma` | `cinéma` | same (match) |  |
| mw-08 | `heures` | `heure` | `heure` | `heure` | same (match) |  |
| sb-01 | `M.` | `monsieur` | `monsieur` | `monsieur` | same (match) |  |
| sb-01 | `Mme` | `mme` | `Mme` | `Mme` | same (match) |  |
| sb-01 | `Mlle` | `mlle` | `Mlle` | `Mlle` | same (match) |  |
| sb-01 | `Dupont` | `dupont` | `Dupont` | `Dupont` | same (match) |  |
| sb-01 | `arrivés` | `arriver` | `arriver` | `arriver` | same (match) |  |
| sb-01 | `Dr` | `dr` | `Dr` | `Dr` | same (match) |  |
| sb-01 | `Martin` | `martin` | `Martin` | `Martin` | same (match) |  |
| sb-01 | `St-Malo` | `st-malo` | `St-Malo` | `St-Malo` | same (match) |  |
| sb-01 | `attendait` | `attendre` | `attendre` | `attendre` | same (match) |  |
| sb-02 | `vis` | `vis` | `vis` | `vis` | same (match) |  |
| sb-02 | `etc.` | `etc` | `etc.` | `etc.` | same (miss) |  |
| sb-02 | `outils` | `outil` | `outil` | `outil` | same (match) |  |
| sb-02 | `clous` | `clou` | `clous` | `clou` | **fixed** |  |
| sb-02 | `remise` | `remise` | `remise` | `remise` | same (match) |  |
| sb-02 | `chapitre` | `chapitre` | `chapitre` | `chapitre` | same (match) |  |
| sb-02 | `note` | `note` | `note` | `note` | same (match) |  |
| sb-02 | `graines` | `graine` | `graine` | `graine` | same (match) |  |
| sb-03 | `conquit` | `conquérir` | `conquérir` | `conquérir` | same (match) |  |
| sb-03 | `César` | `césar` | `César` | `César` | same (match) |  |
| sb-03 | `Gaule` | `gaule` | `Gaule` | `Gaule` | same (match) |  |
| sb-03 | `province` | `province` | `province` | `province` | same (match) |  |
| sb-03 | `resta` | `rester` | `rester` | `rester` | same (match) |  |
| sb-03 | `romaine` | `romain` | `romain` | `romain` | same (match) |  |
| sb-04 | `XIXe` | `xixe` | `XIXe` | `XIXe` | same (match) |  |
| sb-04 | `siècle` | `siècle` | `siècle` | `siècle` | same (match) |  |
| sb-04 | `habitants` | `habitant` | `habitant` | `habitant` | same (match) |  |
| sb-04 | `comptait` | `compter` | `compter` | `compter` | same (match) |  |
| sb-04 | `Paris` | `paris` | `Paris` | `Paris` | same (match) |  |
| sb-04 | `1er` | `1er` | `1er` | `1er` | same (match) |  |
| sb-04 | `janvier` | `janvier` | `janvier` | `janvier` | same (match) |  |
| sb-04 | `fêta` | `fêter` | `fêter` | `fêter` | same (match) |  |
| sb-05 | `XIV` | `xiv` | `XIV` | `XIV` | same (match) |  |
| sb-05 | `Louis` | `louis` | `Louis` | `Louis` | same (match) |  |
| sb-05 | `soixante-dix` | `soixante-dix` | `soixante-dix` | `soixante-dix` | same (match) |  |
| sb-05 | `régna` | `régner` | `régner` | `régner` | same (match) |  |
| sb-05 | `2e` | `2e` | `2e` | `2e` | same (match) |  |
| sb-05 | `trouvait` | `trouver` | `trouver` | `trouver` | same (match) |  |
| sb-05 | `étage` | `étage` | `étage` | `étage` | same (match) |  |
| sb-05 | `aile` | `aile` | `aile` | `aile` | same (match) |  |
| sb-05 | `nord` | `nord` | `nord` | `nord` | same (match) |  |
| sb-06 | `hésita` | `hésiter` | `hésiter` | `hésiter` | same (match) |  |
| sb-06 | `sortit` | `sortir` | `sortir` | `sortir` | same (match) |  |
| sb-06 | `mot` | `mot` | `mot` | `mot` | same (match) |  |
| sb-06 | `taux` | `taux` | `taux` | `taux` | same (match) |  |
| sb-06 | `an` | `an` | `an` | `an` | same (match) |  |
| sb-06 | `attendait` | `attendre` | `attendre` | `attendre` | same (match) | pending |
| sb-06 | `Personne` | `personne` | `personne` | `personne` | same (match) |  |
| sb-07 | `répétait` | `répéter` | `répéter` | `répéter` | same (match) |  |
| sb-07 | `lentement` | `lentement` | `lentement` | `lentement` | same (match) |  |
| sb-07 | `sûrement` | `sûrement` | `sûrement` | `sûrement` | same (match) |  |
| sb-07 | `tue` | `taire` | `tuer` | `tuer` | same (miss) |  |
| sb-07 | `Revenez` | `revenir` | `revenir` | `revenir` | same (match) |  |
| sb-07 | `lança` | `lancer` | `lancer` | `lancer` | same (match) |  |
| sb-07 | `referma` | `refermer` | `refermer` | `refermer` | same (match) |  |
| sb-07 | `gardien` | `gardien` | `gardien` | `gardien` | same (match) |  |
| sb-07 | `grille` | `grille` | `grille` | `grille` | same (match) |  |
| sb-08 | `CHAPITRE` | `chapitre` | `chapitre` | `chapitre` | same (match) |  |
| sb-08 | `PREMIER` | `premier` | `premier` | `premier` | same (match) |  |
| sb-08 | `RETOUR` | `retour` | `retour` | `retour` | same (match) |  |
| sb-08 | `SOLDAT` | `soldat` | `SOLDAT` | `soldat` | same (match) |  |
| sb-08 | `soldat` | `soldat` | `soldat` | `soldat` | same (match) |  |
| sb-08 | `rentra` | `rentrer` | `rentrer` | `rentrer` | same (match) |  |
| sb-08 | `avril` | `avril` | `avril` | `avril` | same (match) |  |
| vm-01 | `fut` | `être` | `être` | `être` | same (match) |  |
| vm-01 | `ouvrit` | `ouvrir` | `ouvrir` | `ouvrir` | same (match) |  |
| vm-01 | `fallait` | `falloir` | `falloir` | `falloir` | same (match) |  |
| vm-01 | `lût` | `lire` | `lire` | `lire` | same (match) |  |
| vm-01 | `tombât` | `tomber` | `tomber` | `tomber` | same (match) |  |
| vm-01 | `ne` | `ne` | `ne` | `ne` | same (match) |  |
| vm-01 | `seul` | `seul` | `seul` | `seul` | same (match) |  |
| vm-02 | `faille` | `falloir` | `falloir` | `falloir` | same (match) |  |
| vm-02 | `irai` | `aller` | `aller` | `aller` | same (match) |  |
| vm-02 | `lever` | `lever` | `lever` | `lever` | same (match) |  |
| vm-02 | `tôt` | `tôt` | `tôt` | `tôt` | same (match) |  |
| vm-02 | `marché` | `marché` | `marché` | `marché` | same (match) |  |
| vm-03 | `mort` | `mourir` | `mourir` | `mourir` | same (match) |  |
| vm-03 | `née` | `naître` | `naître` | `naître` | same (match) |  |
| vm-03 | `grand-père` | `grand-père` | `grand-père` | `grand-père` | same (match) |  |
| vm-03 | `année` | `année` | `année` | `année` | same (match) |  |
| vm-03 | `mère` | `mère` | `mère` | `mère` | same (match) |  |
| vm-04 | `dû` | `devoir` | `devoir` | `devoir` | same (match) |  |
| vm-04 | `croire` | `croire` | `croire` | `croire` | same (match) |  |
| vm-04 | `crû` | `croître` | `croire` | `creudre` | changed (both miss) |  |
| vm-04 | `cru` | `croire` | `croire` | `croire` | same (match) |  |
| vm-04 | `blés` | `blé` | `blé` | `blé` | same (match) |  |
| vm-04 | `vite` | `vite` | `vite` | `vite` | same (match) |  |
| vm-04 | `aussi` | `aussi` | `aussi` | `aussi` | same (match) |  |
| vm-05 | `ouverte` | `ouvert` | `ouvert` | `ouvert` | same (match) |  |
| vm-05 | `claquait` | `claquer` | `claquer` | `claquer` | same (match) |  |
| vm-05 | `vent` | `vent` | `vent` | `vent` | same (match) |  |
| vm-05 | `écrites` | `écrire` | `écrire` | `écrire` | same (match) |  |
| vm-05 | `brûlées` | `brûler` | `brûler` | `brûler` | same (match) |  |
| vm-05 | `lettres` | `lettre` | `lettre` | `lettre` | same (match) |  |
| vm-06 | `lavées` | `laver` | `laver` | `laver` | same (match) |  |
| vm-06 | `promenées` | `promener` | `promener` | `promener` | same (match) |  |
| vm-06 | `souriant` | `sourire` | `sourire` | `sourire` | same (match) |  |
| vm-06 | `rivière` | `rivière` | `rivière` | `rivière` | same (match) |  |
| vm-06 | `long` | `long` | `long` | `long` | same (match) |  |
| vm-07 | `fait` | `faire` | `faire` | `faire` | same (match) |  |
| vm-07 | `fait` | `faire` | `faire` | `faire` | same (match) |  |
| vm-07 | `réparer` | `réparer` | `réparer` | `réparer` | same (match) |  |
| vm-07 | `attendre` | `attendre` | `attendre` | `attendre` | same (match) |  |
| vm-07 | `voiture` | `voiture` | `voiture` | `voiture` | same (match) |  |
| vm-07 | `heure` | `heure` | `heure` | `heure` | same (match) |  |
| vm-08 | `fûmes` | `être` | `être` | `être` | same (match) |  |
| vm-08 | `eussent` | `avoir` | `avoir` | `aux` | **broken** |  |
| vm-08 | `vendu` | `vendre` | `vendre` | `vendre` | same (match) |  |
| vm-08 | `ferme` | `ferme` | `ferme` | `ferme` | same (match) |  |
| vm-08 | `naquirent` | `naître` | `naître` | `naître` | same (match) |  |
| na-01 | `chevaux` | `cheval` | `cheval` | `cheval` | same (match) |  |
| na-01 | `prés` | `pré` | `pré` | `pré` | same (match) |  |
| na-01 | `travaux` | `travail` | `travail` | `travail` | same (match) |  |
| na-01 | `champs` | `champ` | `champ` | `champ` | same (match) |  |
| na-01 | `paissaient` | `paître` | `paisser` | `paître` | **fixed** |  |
| na-01 | `reprenaient` | `reprendre` | `reprendre` | `reprendre` | same (match) |  |
| na-02 | `jeux` | `jeu` | `jeu` | `jeu` | same (match) |  |
| na-02 | `neveux` | `neveu` | `neveu` | `neveu` | same (match) |  |
| na-02 | `cheveux` | `cheveu` | `cheveu` | `cheveu` | same (match) |  |
| na-02 | `bruyants` | `bruyant` | `bruyant` | `bruyant` | same (match) |  |
| na-02 | `pleins` | `plein` | `plein` | `plein` | same (match) |  |
| na-02 | `vitraux` | `vitrail` | `vitrail` | `vitrail` | same (match) |  |
| na-02 | `sable` | `sable` | `sable` | `sable` | same (match) |  |
| na-02 | `brillaient` | `briller` | `briller` | `briller` | same (match) |  |
| na-03 | `livre` | `livre` | `livre` | `livre` | same (match) |  |
| na-03 | `livre` | `livre` | `livre` | `livre` | same (match) |  |
| na-03 | `cuisine` | `cuisine` | `cuisine` | `cuisine` | same (match) |  |
| na-03 | `cerises` | `cerise` | `cerise` | `cerise` | same (match) |  |
| na-04 | `tour` | `tour` | `tour` | `tour` | same (match) |  |
| na-04 | `tour` | `tour` | `tour` | `tour` | same (match) |  |
| na-04 | `mode` | `mode` | `mode` | `mode` | same (match) |  |
| na-04 | `mode` | `mode` | `mode` | `mode` | same (match) |  |
| na-04 | `vieille` | `vieux` | `vieux` | `vieux` | same (match) |  |
| na-04 | `emploi` | `emploi` | `emploi` | `emploi` | same (match) |  |
| na-04 | `appareil` | `appareil` | `appareil` | `appareil` | same (match) |  |
| na-04 | `pourtant` | `pourtant` | `pourtant` | `pourtant` | same (match) |  |
| na-05 | `heureuse` | `heureux` | `heureux` | `heureux` | same (match) |  |
| na-05 | `nerveuse` | `nerveux` | `nerveux` | `nerveux` | same (match) |  |
| na-05 | `silencieuse` | `silencieux` | `silencieux` | `silencieux` | same (match) |  |
| na-05 | `sœur` | `sœur` | `sœur` | `sœur` | same (match) |  |
| na-05 | `paraissait` | `paraître` | `paraître` | `paraître` | same (match) |  |
| na-05 | `restait` | `rester` | `rester` | `rester` | same (match) |  |
| na-06 | `pauvres` | `pauvre` | `pauvre` | `pauvre` | same (match) |  |
| na-06 | `riches` | `riche` | `riche` | `riche` | same (match) |  |
| na-06 | `beau` | `beau` | `beau` | `beau` | same (match) |  |
| na-06 | `utile` | `utile` | `utile` | `utile` | same (match) |  |
| na-06 | `méprise` | `mépriser` | `mépriser` | `mépriser` | same (match) |  |
| na-06 | `savoir` | `savoir` | `savoir` | `savoir` | same (match) |  |
| na-06 | `dîner` | `dîner` | `dîner` | `dîner` | same (match) |  |
| na-06 | `soucis` | `souci` | `souci` | `souci` | same (match) |  |
| na-06 | `mêmes` | `même` | `même` | `même` | same (match) |  |
| or-01 | `évènement` | `évènement` | `évènement` | `évènement` | same (match) | pending |
| or-01 | `événement` | `événement` | `événement` | `événement` | same (match) |  |
| or-01 | `marqué` | `marquer` | `marquer` | `marquer` | same (match) |  |
| or-01 | `reproduira` | `reproduire` | `reproduire` | `reproduire` | same (match) |  |
| or-02 | `maitre` | `maître` | `maître` | `maître` | same (match) |  |
| or-02 | `aout` | `août` | `août` | `août` | same (match) |  |
| or-02 | `connaitre` | `connaître` | `connaître` | `connaître` | same (match) |  |
| or-02 | `parait` | `paraître` | `paraître` | `paraître` | same (match) |  |
| or-02 | `reconnaître` | `reconnaître` | `reconnaître` | `reconnaître` | same (match) |  |
| or-02 | `école` | `école` | `école` | `école` | same (match) |  |
| or-03 | `ognon` | `ognon` | `ognon` | `ognon` | same (match) | pending |
| or-03 | `oignons` | `oignon` | `oignon` | `oignon` | same (match) |  |
| or-03 | `garçon` | `garçon` | `garçon` | `garçon` | same (match) |  |
| or-03 | `reçut` | `recevoir` | `recevoir` | `recevoir` | same (match) |  |
| or-03 | `leçon` | `leçon` | `leçon` | `leçon` | same (match) |  |
| or-03 | `couper` | `couper` | `couper` | `couper` | same (match) |  |
| or-03 | `rouges` | `rouge` | `rouge` | `rouge` | same (match) |  |
| or-04 | `nénufars` | `nénufar` | `nénufar` | `nénufar` | same (match) |  |
| or-04 | `nénuphars` | `nénuphar` | `nénuphar` | `nénuphar` | same (match) |  |
| or-04 | `étang` | `étang` | `étang` | `étang` | same (match) |  |
| or-04 | `flottaient` | `flotter` | `flotter` | `flotter` | same (match) |  |
| or-04 | `peints` | `peindre` | `peindre` | `peindre` | same (match) |  |
| or-04 | `Monet` | `monet` | `Monet` | `Monet` | same (match) |  |
| or-05 | `ETAT` | `etat` | `ETAT` | `état` | **broken** | pending |
| or-05 | `DOIT` | `devoir` | `devoir` | `devoir` | same (match) |  |
| or-05 | `AGIR` | `agir` | `AGIR` | `agir` | same (match) |  |
| or-05 | `A` | `à` | `à` | `à` | same (match) |  |
| or-05 | `maison` | `maison` | `maison` | `maison` | same (match) |  |
| or-05 | `cesse` | `cesse` | `cesse` | `cesse` | same (match) |  |
| or-05 | `parle` | `parler` | `parler` | `parler` | same (match) |  |
| or-06 | `cœur` | `cœur` | `cœur` | `cœur` | same (match) |  |
| or-06 | `coeur` | `coeur` | `coeur` | `coeur` | same (match) | pending |
| or-06 | `œuvre` | `œuvre` | `œuvre` | `œuvre` | same (match) |  |
| or-06 | `mis` | `mettre` | `mettre` | `mettre` | same (match) |  |
| or-06 | `plus` | `plus` | `plus` | `plus` | same (match) |  |
| or-07 | `mur` | `mur` | `mur` | `mur` | same (match) |  |
| or-07 | `mûres` | `mûre` | `mûre` | `mûre` | same (match) |  |
| or-07 | `mûres` | `mûr` | `mûr` | `mûr` | same (match) |  |
| or-07 | `jardin` | `jardin` | `jardin` | `jardin` | same (match) |  |
| pn-01 | `Président` | `président` | `président` | `président` | same (match) |  |
| pn-01 | `République` | `république` | `république` | `république` | same (match) |  |
| pn-01 | `maire` | `maire` | `maire` | `maire` | same (match) |  |
| pn-01 | `Lyon` | `lyon` | `Lyon` | `Lyon` | same (match) |  |
| pn-01 | `Élysée` | `élysée` | `Élysée` | `Élysée` | same (match) |  |
| pn-01 | `reçu` | `recevoir` | `recevoir` | `recevoir` | same (match) |  |
| pn-02 | `Rouge` | `rouge` | `rouge` | `rouge` | same (match) |  |
| pn-02 | `Pierre` | `pierre` | `Pierre` | `Pierre` | same (match) |  |
| pn-02 | `Boulanger` | `boulanger` | `Boulanger` | `Boulanger` | same (match) |  |
| pn-02 | `boulanger` | `boulanger` | `boulanger` | `boulanger` | same (match) |  |
| pn-02 | `boulangerie` | `boulangerie` | `boulangerie` | `boulangerie` | same (match) |  |
| pn-02 | `colère` | `colère` | `colère` | `colère` | same (match) |  |
| pn-02 | `quitta` | `quitter` | `quitter` | `quitter` | same (match) |  |
| pn-02 | `travaille` | `travailler` | `travailler` | `travailler` | same (match) |  |
| pn-03 | `Lundi` | `lundi` | `lundi` | `lundi` | same (match) |  |
| pn-03 | `Marie` | `marie` | `Marie` | `Marie` | same (match) |  |
| pn-03 | `Bordeaux` | `bordeaux` | `Bordeaux` | `Bordeaux` | same (match) |  |
| pn-03 | `Lefèvre` | `lefèvre` | `Lefèvre` | `Lefèvre` | same (match) |  |
| pn-03 | `partie` | `partir` | `partir` | `partir` | same (match) |  |
| pn-03 | `dernier` | `dernier` | `dernier` | `dernier` | same (match) |  |
| pn-04 | `Monde` | `monde` | `Monde` | `Monde` | same (match) |  |
| pn-04 | `Banque` | `banque` | `banque` | `banque` | same (match) |  |
| pn-04 | `Assemblée` | `assemblée` | `assemblée` | `assemblée` | same (match) |  |
| pn-04 | `France` | `france` | `France` | `France` | same (match) |  |
| pn-04 | `enquête` | `enquête` | `enquête` | `enquête` | same (match) |  |
| pn-04 | `longue` | `long` | `long` | `long` | same (match) |  |
| pn-04 | `publié` | `publier` | `publier` | `publier` | same (match) |  |
| pn-05 | `Hier` | `hier` | `hier` | `hier` | same (match) |  |
| pn-05 | `Rose` | `rose` | `Rose` | `Rose` | same (match) |  |
| pn-05 | `roses` | `rose` | `rose` | `rose` | same (match) |  |
| pn-05 | `cueilli` | `cueillir` | `cueillir` | `cueillir` | same (match) |  |
| pn-05 | `Lapierre` | `lapierre` | `Lapierre` | `Lapierre` | same (match) |  |
| pn-05 | `jardin` | `jardin` | `jardin` | `jardin` | same (match) |  |
| pn-06 | `été` | `été` | `été` | `été` | same (match) |  |
| pn-06 | `Parisiens` | `parisien` | `parisien` | `parisien` | same (match) |  |
| pn-06 | `partent` | `partir` | `partir` | `partir` | same (match) |  |
| pn-06 | `Bretagne` | `bretagne` | `Bretagne` | `Bretagne` | same (match) |  |
| pn-06 | `Côte` | `côte` | `Côte` | `Côte` | same (match) |  |
| pn-06 | `souvent` | `souvent` | `souvent` | `souvent` | same (match) |  |
| pn-07 | `mardi` | `mardi` | `mardi` | `mardi` | same (match) |  |
| pn-07 | `juillet` | `juillet` | `juillet` | `juillet` | same (match) |  |
| pn-07 | `Garde` | `garde` | `garde` | `garde` | same (match) |  |
| pn-07 | `défile` | `défiler` | `défiler` | `défiler` | same (match) |  |
| pn-07 | `Champs-Élysées` | `champs-élysées` | `Champs-Élysées` | `Champs-Élysées` | same (match) |  |
| rg-01 | `J'` | `moi` | `moi` | `moi` | same (match) |  |
| rg-01 | `sais` | `savoir` | `savoir` | `savoir` | same (match) |  |
| rg-01 | `pas` | `pas` | `pas` | `pas` | same (match) |  |
| rg-01 | `t'` | `toi` | `toi` | `toi` | same (match) |  |
| rg-01 | `as` | `avoir` | `avoir` | `avoir` | same (match) |  |
| rg-01 | `vu` | `voir` | `voir` | `voir` | same (match) |  |
| rg-01 | `fait` | `faire` | `faire` | `faire` | same (match) |  |
| rg-02 | `Y` | `y` | `y` | `y` | same (match) |  |
| rg-02 | `a` | `avoir` | `avoir` | `avoir` | same (match) |  |
| rg-02 | `souci` | `souci` | `souci` | `souci` | same (match) |  |
| rg-02 | `appelle` | `appeler` | `appeler` | `appeler` | same (match) |  |
| rg-02 | `demain` | `demain` | `demain` | `demain` | same (match) |  |
| rg-03 | `inquiète` | `inquiéter` | `inquiéter` | `inquiéter` | same (match) |  |
| rg-03 | `grave` | `grave` | `grave` | `grave` | same (match) |  |
| rg-03 | `viendra` | `venir` | `venir` | `venir` | same (match) |  |
| rg-03 | `même` | `même` | `même` | `même` | same (match) |  |
| rg-03 | `pas` | `pas` | `pas` | `pas` | same (match) |  |
| rg-04 | `parla` | `parler` | `parler` | `parler` | same (match) |  |
| rg-04 | `vieillard` | `vieillard` | `vieillard` | `vieillard` | same (match) |  |
| rg-04 | `nul` | `nul` | `nul` | `nul` | same (match) |  |
| rg-04 | `osa` | `oser` | `oser` | `oser` | same (match) |  |
| rg-04 | `répondre` | `répondre` | `répondre` | `répondre` | same (match) |  |
| rg-04 | `saurais` | `savoir` | `savoir` | `savoir` | same (match) |  |
| rg-04 | `ne` | `ne` | `ne` | `ne` | same (match) |  |
| rg-04 | `Ainsi` | `ainsi` | `ainsi` | `ainsi` | same (match) |  |
| rg-05 | `amis` | `ami` | `ami` | `ami` | same (match) |  |
| rg-05 | `de` | `un` | `un` | `un` | same (match) |  |
| rg-05 | `vin` | `vin` | `vin` | `vin` | same (match) |  |
| rg-05 | `viande` | `viande` | `viande` | `viande` | same (match) |  |
| rg-05 | `boit` | `boire` | `boire` | `boire` | same (match) |  |
| rg-05 | `jamais` | `jamais` | `jamais` | `jamais` | same (match) |  |
| rg-05 | `mange` | `manger` | `manger` | `manger` | same (match) |  |
| rg-06 | `Point` | `point` | `point` | `point` | same (match) |  |
| rg-06 | `besoin` | `besoin` | `besoin` | `besoin` | same (match) |  |
| rg-06 | `crier` | `crier` | `crier` | `crier` | same (match) |  |
| rg-06 | `ouïr` | `ouïr` | `ouïr` | `ouïr` | same (match) |  |
| rg-06 | `suffit` | `suffire` | `suffire` | `suffire` | same (match) |  |
| rg-06 | `aïeul` | `aïeul` | `aïeul` | `aïeul` | same (match) |  |
| rg-06 | `disait` | `dire` | `dire` | `dire` | same (match) |  |
| rg-07 | `fous` | `foutre` | `fou` | `fou` | same (miss) |  |
| rg-07 | `Ouais` | `ouais` | `ouais` | `ouais` | same (match) |  |
| rg-07 | `ben` | `ben` | `ben` | `ben` | same (match) |  |
| rg-07 | `moi` | `moi` | `moi` | `moi` | same (match) |  |
| rg-07 | `vois` | `voir` | `voir` | `voir` | same (match) |  |

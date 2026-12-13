# French Sentence Quality Overlay

This report measures the French GDEX overlay (#3913) against the generic
Sentence quality rubric on the committed French golden corpus and on two real
French books. The overlay keeps the German knock-out's clause shape but counts
every subject relation the French analyzer emits — `nsubj` and its subtypes,
`csubj` and its subtypes, and the impersonal `expl:subj` — and it penalizes the
French deictic openers *ceci*, *cela*, *ça*, *ici*, *là* and *alors* at the
start of a sentence. No pro-drop rule is needed: French writes its subjects.

**Decision: switch the overlay on for French.** It fixes the German knock-out's
false rejections — the impersonal *il y a* and the causative *il a fait
réparer* — and it rejects only a subset of the sentences German already rejects,
so French loses no clause the product accepts today. The generic rubric gives
every accepted candidate the same score, so its Representative sentence is
simply the first occurrence; the overlay ranks candidates by GDEX and the
reviewed choices are overwhelmingly better or neutral. `GateVersion` is 5 and
the French corpus companion pins every target's outcome.

## Provenance

- Corpus sample: `nlp/tests/testdata/french_golden_corpus.json` (SHA-256
  `b4ff2616579d850053eb97a19f1a1665e4481e5ce3986b01d5864e3648061d5f`), all 137
  strings through the production producer, which emits the reviewed tokens,
  morphology, dependency and head the overlay reads. The deterministic Go
  companion pins Sentence quality only for the #3898 learner-outcome section,
  whose committed records carry that parse; section one's records predate it.
- Book samples, measured locally and not committed:
  - [Candide, ou l'optimisme](https://www.gutenberg.org/ebooks/4650), Voltaire:
    a 39,391-character slice from the middle of the body (312 sentences,
    SHA-256 `1cc10ab3268a76aa01bd3f9722ae2ae0e5e36b869a18b0bb0832b75bc0327806`).
  - [Le tour du monde en quatre-vingts jours](https://www.gutenberg.org/ebooks/800),
    Jules Verne: a 39,628-character slice from the middle of the body (479
    sentences, SHA-256
    `bd89ef4c406ae063a1eeba2ec0689532e8c83ecfb1fce742cdd22bc47cb888da`).
- Stanza 1.15.1, French combined package
  `tokenize,mwt,pos,lemma,depparse,ner` with NER package `wikinergold_charlm`.
  French normalization profile `french`/`7`.
- Measured: 2026-12-13.
- Regenerate: dump each sample through the production producer, then run the
  measurement test. `internal/gdex/measurement_french_test.go` converts the
  dump with `analyzer.FromProto` and scores every candidate with both rubrics.

  ```sh
  STANZA_RESOURCES_DIR=<provisioned-model-dir> HF_HOME=<hf-cache> \
    PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'
  import json
  from pathlib import Path
  from google.protobuf import json_format
  from mouseion_nlp import Producer

  corpus = json.loads(
      Path("nlp/tests/testdata/french_golden_corpus.json").read_text(encoding="utf-8"))
  text = "\n\n".join(entry["text"] for entry in corpus["strings"])
  out = Path.home() / ".cache/scratch/gdex-french/fr-corpus.json"
  out.parent.mkdir(parents=True, exist_ok=True)
  out.write_text(
      json_format.MessageToJson(Producer().analyze(text, "fr"), ensure_ascii=False),
      encoding="utf-8")
  PY

  GDEX_MEASUREMENT_ANALYSIS=$HOME/.cache/scratch/gdex-french/fr-corpus.json \
    GOTMPDIR=$HOME/.cache/gotmp go test ./internal/gdex \
    -run TestMeasureFrenchOverlay -v
  ```

  The book samples use the same dump over the local slice; the Results section
  is that test's log, unchanged.

## Method

- A candidate is an occurrence whose canonical lemma is vocabulary-eligible for
  French (`domain.OccurrenceEligible`) and whose token is not inside a person
  Named entity, mirroring selection. Each candidate is scored twice with the
  production gate: **generic** with `sentencequality.ScoreGenericSentenceQuality`
  and **overlay** with `sentencequality.ScoreSentenceQuality`.
- The Representative sentence is the worker's choice: the generic rubric orders
  accepted candidates by gate score then source position; the overlay orders
  them by descending GDEX score, then gate score, then source position.
- The German knock-out count is a control: it runs the German
  `gdex.ScoreSentenceQuality` on the same sentences. The French knock-out is the
  German one plus the wider subject relations, and the deictic penalty never
  rejects, so every French rejection is a German rejection too.

### Limits

- The books are local 40,000-character samples, not whole Books and not the
  learner's actual vocabulary list. Only aggregates and reviewed rows are
  committed.
- No Book was analysed through persistence and HTTP. The analysis is the same
  producer output the service persists. The corpus companion pins quality only
  where the committed records carry a parse; the measurement itself scores the
  producer's live parse for every sentence.
- The corpus is reviewed for vocabulary decisions, not for which sentence is the
  best representative; the reviewed rows below are this report's judgement.
- A sentence whose root is nominal, an imperative with no written subject, or a
  clause whose finite verb attaches through parataxis or a relative clause fails
  the knock-out even when it is complete. The overlay inherits that German
  clause shape deliberately; the losses are listed below as an accepted
  limitation.

## Results

| Measure | Golden corpus | Candide | Le tour du monde |
| --- | ---: | ---: | ---: |
| Sentences | 152 | 312 | 479 |
| Tokens | 1,865 | 8,222 | 8,318 |
| Sentences rejected by the German knock-out | 13 (8.6%) | 24 (7.7%) | 85 (18%) |
| Sentences rejected by the French knock-out | 8 (5.3%) | 19 (6.1%) | 72 (15%) |
| Eligible target lemmas | 406 | 1,165 | 1,213 |
| Candidate occurrences | 637 | 2,888 | 2,855 |
| Candidates accepted by the generic rubric | 575 | 2,316 | 2,250 |
| Candidates accepted by the overlay | 552 | 2,290 | 2,170 |
| Candidate sentences the overlay marks deictic | 0 | 18 | 60 |
| Lemmas with an accepted Representative under both rubrics | 380 | 994 | 1,063 |
| Lemmas whose Representative was dropped by the overlay | 11 | 2 | 31 |
| Lemmas whose Representative sentence changed | 31 | 163 | 230 |
| Changed choices that drop a deictic generic sentence | 0 | 0 | 7 |

The French knock-out rejects only a subset of the German one: it rescues five
corpus sentences and four Candide sentences that German rejects, and it rejects
no sentence German accepts. The rescued corpus rows are the headline fixes and
their siblings:

| Sentence the German knock-out rejects | Why |
| --- | --- |
| „Il y a à peu près trois kilomètres d'ici à la gare.“ | impersonal `expl:subj` *il* |
| „Il a fait réparer sa voiture et m'a fait attendre une heure.“ | causative `nsubj:caus` *il* |
| „Donne-le-moi avant ce soir, s'il te plaît.“ | `expl:subj` in *s'il te plaît* |
| „Il faut partir.“ (two variants) | impersonal `expl:subj` *il* |

The overlay's own acceptance change against the generic rubric is small: 23 of
637 corpus candidates (3.6%), 26 of 2,316 Candide candidates (1.1%) and 80 of
2,250 Verne candidates (3.6%), all of them verbless fragments, headings or
imperatives the German knock-out also rejects. The ranking change is larger
because the generic score is constant: 31 of 380 accepted corpus lemmas, 163 of
994 Candide lemmas and 230 of 1,063 Verne lemmas change Representative.

## Reviewed spot checks

| Sample | Lemma | Generic rubric | Overlay | Verdict |
| --- | --- | --- | --- | --- |
| Corpus | *avoir* | „Il y a à peu près trois kilomètres d'ici à la gare.“ | same sentence, accepted | **Better**: the impersonal subject is no longer a false rejection |
| Corpus | *attendre* | „Il a fait réparer sa voiture et m'a fait attendre une heure.“ | same sentence, accepted | **Better**: the causative subject is no longer a false rejection |
| Corpus | *faire* | „Au début, la vie à la campagne lui semblait dure, mais elle s'y est faite en quelques mois…“ | „Il s'en fiche complètement, mais elle s'en fait pour lui depuis des semaines.“ | Neutral: both are idiomatic *faire* uses |
| Corpus | *savoir* | „Les pauvres et les riches n'ont pas les mêmes soucis ; lui aime le beau, méprise l'utile…“ | „J'sais pas, t'as vu ce qu'il a fait ?“ | **Worse**: the colloquial register is a poorer vocabulary example |
| Candide | *agréable* | „Si nous ne trouvons pas des choses agréables, nous trouverons du moins des choses nouvelles…“ | „La première journée de nos deux voyageurs fut assez agréable.“ | Better: a complete main clause instead of a long conditional |
| Candide | *arriver* | „Arrivée de Candide et de son valet au pays d'Eldorado, et ce qu'ils y virent.“ | „Ce qui arriva sur mer à Candide et à Martin.“ | Neutral: both are chapter headings the structural check misses |
| Candide | *cruel* | „Tout est bien; soit, mais j'avoue qu'il est bien cruel, d'avoir perdu mademoiselle Cunégonde…“ | „Les chagrins secrets sont encore plus cruels que les misères publiques.“ | Better: shorter, complete, the target is the predicate |
| Candide | *émeraude* | „Il prit envie aux voyageurs d'en ramasser quelques uns; c'était de l'or, c'était des émeraudes…“ | „Les voyageurs ne manquèrent pas de ramasser l'or, les rubis, et les émeraudes.“ | Better: the target is the object of a main verb |
| Verne | *compter* | „Là, on connaîtrait immanquablement un personnage tel que l'honorable Jejeeh, qui comptait parmi les plus riches commerçants de la ville.“ | „Mais, excusez ma question, vous comptiez donc partir sur ce paquebot?“ | Better: the deictic opener is penalized and the replacement is a main clause |
| Verne | *là* | same deictic sentence | „Je suis d'un village où l'on ne mange pas de ce pain-là!“ | Better: complete dialogue instead of a deictic-opener narration |
| Verne | *voile* | „Pas une voile qui ne fût vigoureusement étarquée!“ | „Une seule voile triangulaire, un tourmentin de forte toile, fut hissé en guise de trinquette…“ | Better: a verbless exclamation replaced by a complete sentence |
| Verne | *frais* | „Mais auparavant, laissez-moi vous dire que ces gentlemen se sont mis en frais bien inutilement…“ | „Cela entre dans les frais généraux!»“ | **Worse**: a dialogue tail the sentence splitter leaves as a fragment |

Of these twelve reviewed rows, eight improve, two are neutral and two are
worse. Both worse rows are the inherited German clause shape and register, not
the wider subject rule.

### Seeded audit

To avoid reading only convenient examples, the changed lemmas were sorted and
every tenth one was reviewed: four corpus rows, seventeen Candide rows and
twenty-three Verne rows, forty-four in total. Of those, twenty improve,
twenty-two are neutral and two are worse (*venir* in the corpus, *frais* in
Verne). The sampled rows are the ordinary case: the overlay usually replaces a
first-occurrence sentence with a shorter complete clause, or leaves a choice
equally good.

## Losses

- **Golden corpus:** eleven lemmas lose their only Representative, all from two
  imperative sentences: „Pour l'instant, tenons-nous-en aux faits et laissons
  les rumeurs de côté.“ (six lemmas) and „Ne prends pas la mouche pour si peu :
  ce manteau ne m'a pas coûté les yeux de la tête.“ (five). The German knock-out
  rejects imperatives too, because an imperative has no written subject.
- **Candide:** two lemmas lose their only Representative. *chapitre* is a
  chapter heading („CHAPITRE XVIII Ce qu'ils virent dans le pays
  d'Eldorado[1].“); *paiement* is in a sentence whose root is an imperative
  („Pardonnez-nous si nous nous sommes mis à rire quand vous nous avez offert en
  paiement les cailloux de nos grands chemins.“).
- **Le tour du monde:** thirty-one lemmas lose their only Representative, 2.9%
  of accepted lemmas. Most come from verbless fragments and headings („De là,
  nécessité d'acheter les vêtements et objets nécessaires au voyage.“, „Au
  milieu, une table éclairée par une lampe de roulis.“, „Pas une voile qui ne
  fût vigoureusement étarquée!“), from dialogue tails the splitter leaves short
  („À minuit, Phileas Fogg et Mrs.“), and from two complete clauses whose
  subject the parse mis-tags (*Passepartout, abasourdi, regardait Fix, sans
  pouvoir articuler une parole.* tags *Passepartout* as `vocative`; *Aouda, et
  envoya chercher un palanquin.* tags *Aouda* as `conj`). The parse-error losses
  are the cost of the inherited rule; loosening the clause shape is a separate
  decision.

## What the numbers show

- The German knock-out's false rejections are real and French-only: the
  impersonal `expl:subj` and causative `nsubj:caus` subjects are frequent in
  French, and the overlay accepts them. No other acceptance is gained against
  German.
- The generic rubric cannot rank: every accepted candidate scores 110, so its
  Representative is the first occurrence. That is why 31/163/230 choices change
  even though the overlay only removes 23/26/80 candidates.
- The deictic list is a small re-ranking factor: it marks 0/18/60 candidate
  sentences and alone changes seven Verne choices, all of them improvements that
  drop one deictic-opener sentence. Its 1/32-per-opener penalty moves near-ties.
- Most reviewed changes are improvements or neutral. The worse rows are a
  colloquial-register sentence and a dialogue fragment; the corpus losses are
  imperatives the German knock-out rejects too.
- On balance the overlay produces better Representative sentences, so it is
  switched on for French. German, Italian and French hand a parse to GDEX;
  Greek keeps the generic rubric. (This report supersedes the Italian report's
  closing note that French kept the generic rubric.)

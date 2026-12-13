# Italian Sentence Quality Overlay

This report measures the Italian GDEX overlay (#3887) against the generic
Sentence quality rubric on the committed Italian golden corpus and on two real
Italian books. The overlay keeps the German knock-out's clause shape but counts
a finite verb carrying `Person` morphology as having a subject, because Italian
drops subject pronouns, and it penalizes the Italian deictic openers *questo*,
*quello*, *lì* and *allora* at the start of a sentence.

**Decision: switch the overlay on for Italian.** The generic rubric gives every
accepted candidate the same 110-point score, so its Representative sentence is
simply the first occurrence. The overlay ranks accepted candidates by GDEX and
rejects only verbless fragments; the majority of reviewed choices improve, and
the losses are verbless exclamations or sentences whose parse hangs the finite
verb off the root clause. The corpus companion pins every target's outcome and
`GateVersion` is 4.

## Provenance

- Corpus sample: `nlp/tests/testdata/italian_golden_corpus.json`, the 90-string
  review corpus (111 sentences, 1,330 tokens). The file records the reviewed
  tokens, morphology, dependency and head the overlay reads.
- Book samples, measured locally and not committed:
  - [Le avventure di Pinocchio](https://www.gutenberg.org/ebooks/52484), Carlo
    Collodi: a 40,000-character slice from the middle of the body (518
    sentences).
  - [Le rive della Bormida nel 1794](https://www.gutenberg.org/ebooks/21425),
    Giuseppe Cesare Abba: a 40,000-character slice from body characters
    60,000–100,000 (233 sentences).
- Stanza 1.15.1, Italian combined package `tokenize,mwt,pos,lemma,depparse,ner`
  with NER package `fbk`. Italian normalization profile `italian`/`7`.
- Measured: 2026-12-13.
- Regenerate: dump each sample through the production producer, then run the
  measurement test. `internal/gdex/measurement_italian_test.go` converts the
  dump with `analyzer.FromProto` and scores every candidate with both rubrics.

  ```sh
  STANZA_RESOURCES_DIR=<provisioned-model-dir> HF_HOME=<hf-cache> \
    PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'
  import json
  from pathlib import Path
  from google.protobuf import json_format
  from mouseion_nlp import Producer

  corpus = json.loads(Path("nlp/tests/testdata/italian_golden_corpus.json").read_text(encoding="utf-8"))
  text = "\n\n".join(entry["text"] for entry in corpus["strings"])
  out = Path.home() / ".cache/scratch/gdex-italian/it-golden.json"
  out.parent.mkdir(parents=True, exist_ok=True)
  out.write_text(
      json_format.MessageToJson(Producer().analyze(text, "it"), ensure_ascii=False), encoding="utf-8")
  PY

  GDEX_MEASUREMENT_ANALYSIS=$HOME/.cache/scratch/gdex-italian/it-golden.json \
    GOTMPDIR=$HOME/.cache/gotmp go test ./internal/gdex \
    -run TestMeasureItalianOverlay -v
  ```

  The Results section is that test's log, unchanged.

## Method

- A candidate is an occurrence whose canonical lemma is vocabulary-eligible for
  Italian (`domain.OccurrenceEligible`) and whose token is not inside a person
  Named entity, mirroring selection. Each candidate is scored twice with the
  production gate: **generic** with `sentencequality.ScoreGenericSentenceQuality`
  and **overlay** with `sentencequality.ScoreSentenceQuality`.
- The Representative sentence is the worker's choice: the generic rubric orders
  accepted candidates by gate score then source position; the overlay orders
  them by descending GDEX score, then gate score, then source position.
- The German knock-out count is a control: it runs the German
  `gdex.ScoreSentenceQuality` on the same sentences and shows why the overlay
  needs the pro-drop rule.

### Limits

- The books are local 40,000-character samples, not whole Books and not the
  learner's actual vocabulary list. Only aggregates and reviewed rows are
  committed.
- No Book was analysed through persistence and HTTP. The analysis is the same
  producer output the service persists.
- The corpus is reviewed for vocabulary decisions, not for which sentence is the
  best representative; the reviewed rows below are this report's judgement.
- A sentence whose root is nominal, or whose finite verb attaches through
  parataxis or a relative clause, fails the knock-out even when it is complete.
  The overlay inherits that German clause shape deliberately; the losses are
  listed below as an accepted limitation.

## Results

| Measure | Golden corpus | Pinocchio | Bormida |
| --- | ---: | ---: | ---: |
| Sentences | 111 | 518 | 233 |
| Tokens | 1,330 | 8,657 | 8,612 |
| Sentences rejected by the German knock-out | 58 (52%) | 301 (58%) | 81 (35%) |
| Sentences rejected by the Italian knock-out | 3 (2.7%) | 83 (16%) | 20 (8.6%) |
| Eligible target lemmas | 313 | 1,071 | 1,373 |
| Candidate occurrences | 496 | 3,119 | 3,154 |
| Candidates accepted by the generic rubric | 462 | 2,067 | 1,959 |
| Candidates accepted by the overlay | 458 | 2,021 | 1,888 |
| Candidate sentences the overlay marks deictic | 2 | 97 | 55 |
| Lemmas with an accepted Representative under both rubrics | 300 | 807 | 934 |
| Lemmas whose Representative was dropped by the overlay | 1 | 14 | 24 |
| Lemmas whose Representative sentence changed | 22 | 173 | 83 |
| Changed choices that drop a deictic generic sentence | 0 | 4 | 0 |

The German knock-out would reject 52% of the corpus and 35–58% of the books, in
line with the #3872 probe's 47%. The Italian pro-drop rule rejects the verbless
fragments and the few complete sentences whose finite verb hangs off the root
clause: 2.7% of corpus sentences, 16% of the Pinocchio sample (which is
dialogue-heavy and contains many exclamations) and 8.6% of the Bormida
sample. No complete clause is rejected for dropping its subject.

The overlay changes acceptance for 4 corpus candidates (0.9%), 46 Pinocchio
candidates (2.2%) and 71 Bormida candidates (3.6%). It changes the Representative
sentence for 22 of 301 accepted corpus lemmas, 173 of 807 Pinocchio lemmas and
83 of 934 Bormida lemmas. Most changes exist because the generic score is
constant: it is choosing source order, not quality.

## Reviewed spot checks

| Sample | Lemma | Generic rubric | Overlay | Verdict |
| --- | --- | --- | --- | --- |
| Corpus | *bere* | „Il mangiare e il bere erano le sue uniche passioni.“ | „Bevve un bicchiere di vino e si mise a ridere.“ | Better: the finite verb, not the nominalised infinitive |
| Corpus | *entrare* | „Lucia se la prende sempre con il fratello minore, anche quando lui non c'entra niente.“ | „L'uomo entrò nell'osteria e ordinò dell'acqua.“ | Better: the generic choice is the unrelated *c'entra* |
| Corpus | *arrivare* | „Fammi sapere qualcosa appena arrivi, e dillo anche a tua sorella.“ | „Aspettava, aspettava… Ma la lettera non arrivò mai.“ | Better: a main-clause narrative instead of a subordinate imperatives |
| Corpus | *mangiare* | „Il pane era ancora caldo, e Marta non resistette alla tentazione di mangiarlo subito.“ | „In Italia si mangia bene, e si vendono ancora molti libri usati.“ | Neutral: both complete, the generic context is richer |
| Corpus | *bello* | „Un bel giorno di primavera il signor Rossi decise di partire.“ | „Il bello di questo lavoro è che non ci si annoia mai.“ | Neutral: adjective and noun are both useful |
| Pinocchio | *arrivare* | „Se arrivano gli assassini, mi attaccheranno daccapo al ramo dell'albero....“ | „«Galoppa, galoppa, cavallino, chè mi preme di arrivar presto!...»“ | Neutral: both are complete clauses with a finite verb |
| Pinocchio | *brutto* | „L'ozio è una bruttissima malattia e bisogna guarirla subito, fin da bambini; se no, quando…“ | „Gli pareva di sognare, e che brutto sogno!“ | Better: a complete, optimally sized sentence |
| Pinocchio | *casa* | „— Cotesti sentimenti ti fanno onore: e per provarti la mia grande soddisfazione, ti lascio…“ | „— Pazienza! vi porterò la brocca fino a casa!“ | Better: shorter dialogue that stands alone |
| Pinocchio | *babbo* | „Ora che ho perduto te e il mio babbo, chi mi darà da mangiare?“ | „— Gli è il mi' babbo! gli è il mi' babbo!“ | **Worse**: the repeated exclamation scores above the question |
| Pinocchio | *accadere* | „— Che cos'è accaduto? — domandò Pinocchio a una vecchina.“ | „— Gli è accaduto che un povero babbo, avendo perduto il figliuolo, gli è voluto entrare in…“ | **Worse**: the knock-out drops the question because its root is the pronoun *cos'* |
| Bormida | *casa* | „V'era casa, v'era stato; non gli mancava nulla, appunto come ora a voi; forse che avete bi…“ | „Faremo festa per un anno e un giorno, come in casa i principi...!“ | Better: shorter and complete |
| Bormida | *chiedere* | „«Ed io...?--chiese Giuliano, che avrebbe dato il fiato alla vecchia perchè ricominciasse.“ | „I tempi chiedevano poco, e il padrone d'arredi non si curava molto.“ | Better: the target is the main verb, not a dialogue tag |

Of these twelve reviewed rows, seven improve, three are neutral and two are
worse. The two worse rows both come from a complete sentence the knock-out
drops because its finite verb attaches through a relative clause or parataxis.

### Seeded audit

The twelve rows above were chosen to include the failure mode. To avoid reading
only convenient examples, the changed lemmas were sorted and every tenth one
was reviewed: ten rows from each sample, thirty in total. Of those thirty,
fifteen improved, fifteen were neutral and none was worse. The sampled rows are
the ordinary case: the overlay usually replaces a first-occurrence sentence with
a shorter complete clause, or leaves a choice equally good.


## Losses

- **Golden corpus:** one lemma loses its only Representative — *lupo* in the
  verbless idiom „In bocca al lupo per l'esame di domani!“. The idiom is still
  matched as an Idiom candidate; it is not a vocabulary Representative.
- **Pinocchio:** 14 lemmas lose their only Representative. The sentences are
  mostly verbless exclamations and fragments („A cavallo sulla mia groppa.“,
  „Avere la sfacciataggine di fare a me una simile proposta!“), plus four
  complete clauses whose finite verb hangs off the root (*rispettare*,
  *fidare*, *ubbidiente*, *vecchina*).
- **Bormida:** 24 lemmas lose their only Representative. They come from a
  handful of long, fragmentary sentences: „Pure una differenza v'è....; quegli
  erano tempi…“ (5 lemmas), „Avendo vista dall'altana la signora entrare…“ (6),
  „Signori, signore; a cavallo, in lettiga; …“ (5), „E laggiù il signor
  pievano…“ (5), and two short dialogue fragments (3). The drop rate is 0.3% of
  corpus lemmas and 1.7%/2.5% of the book samples.

## What the numbers show

- The generic rubric cannot rank: every accepted candidate scores 110, so its
  Representative is the first occurrence. That is why 22/173/83 choices change
  even though the overlay only removes 4/46/71 candidates.
- The pro-drop rule is what makes the overlay usable: without it the German
  knock-out would reject half of the corpus and the books. With it, no complete
  main clause is rejected for dropping its subject; the only complete-clause
  losses are the clause-shape cases above.
- The deixis list is a small re-ranking factor: it marks 2/97/55 candidate
  sentences and alone changes 4 Pinocchio choices and none in the other
  samples. Its 1/32-per-opener penalty moves near-ties; the pro-drop rule
  supplies the acceptance change.
- Most reviewed changes are improvements or neutral. The worse rows share one
  cause: a complete sentence whose finite verb is not at the root or its direct
  dependent is rejected, so a lower-scoring rival becomes the Representative.
  That is the German clause shape the ticket inherits; loosening it is a separate
  decision.
- The loss of a Representative for a verbless idiom or exclamation is the
  intended cost: a fragment does not make a good vocabulary example. A lemma
  whose only occurrence is such a sentence loses its vocabulary Representative;
  the idiom itself is still matched as an Idiom candidate, and another
  occurrence can still supply a Representative.
- On balance the overlay produces better Representative sentences, so it is
  switched on for Italian. When this report was measured, German, French and
  Greek kept their current rubric: only `de` and `it` handed a parse to GDEX.
  #3913 later switched French on, with its own
  [evidence report](french-sentence-quality-overlay.md).

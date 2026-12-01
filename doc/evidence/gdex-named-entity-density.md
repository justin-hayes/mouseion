# GDEX Named-Entity Span Density

This report measures how counting Named-entity spans instead of `PROPN` words
changes German GDEX sentence quality and the Representative sentence choice
(ADR 0148 decision 6, #3061). It changes no production behaviour beyond that
rule.

## Provenance

- Sample: [Die Judenbuche — Annette von Droste-Hülshoff](https://www.gutenberg.org/ebooks/45798), excerpt committed at `nlp/testdata/ner/de_die_judenbuche_excerpt.txt`
- Sample SHA-256: `4df686b0ebd4cd4cd0091fad6b1dd5cc67cd00c733ec3dc86f161e8aa4b90659`
- Stanza: `1.15.1`
- German pipeline: `tokenize,mwt,pos,lemma,depparse,ner`, package `germeval2014`, resources pinned at `stanfordnlp/stanza-resources@569db9d983a47931673d7d265361ca93af85d176`
- Measured: 2026-12-01
- Regenerate: dump the committed text through the production producer, then run
  the measurement test. `internal/gdex/measurement_test.go` converts the dump
  with `analyzer.FromProto` and scores it with the production
  `internal/sentencequality` and `internal/gdex` code.

  ```sh
  STANZA_RESOURCES_DIR=<provisioned-model-dir> PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'
  from pathlib import Path
  from google.protobuf import json_format
  from mouseion_nlp.producer import Producer
  text = Path("nlp/testdata/ner/de_die_judenbuche_excerpt.txt").read_text(encoding="utf-8")
  corpus = Producer().analyze(text, "de")
  Path("/tmp/de-judenbuche.json").write_text(json_format.MessageToJson(corpus, ensure_ascii=False), encoding="utf-8")
  PY
  GDEX_MEASUREMENT_ANALYSIS=/tmp/de-judenbuche.json \
    GOTMPDIR=$HOME/.cache/gotmp go test ./internal/gdex \
    -run TestMeasureNamedEntityDensity -v
  ```

  The Results section is that test's log, unchanged.

## Method

- The sample is the committed German excerpt, not a sample Book from a running
  library. It is the same public-domain text and digest the #3057 NER probe
  measured, so its hand-checked entity judgements apply to this report.
- Each sentence is scored twice with the production Sentence-quality gate:
  - **Before:** `Entities` is empty, so GDEX counts `PROPN` words exactly as it
    did before #3061.
  - **After:** `Entities` is the persisted entity list, so GDEX counts spans.
- A candidate is one sentence containing a token of a fixed target lemma. The
  Representative sentence is the candidate with the highest GDEX score, then
  the highest gate score, then source order — the worker's `bestChoice`
  ordering.
- Fixed targets: `friedrich`, `margret`, `johannes`, `simon`, `haus`, `hand`,
  `kind`, `mutter`, `geld`, `zeit`, `kopf`, `junge`, `wald`, `nacht`, `mond`,
  `auge`.
- The fixed list includes the person names *friedrich*, *margret*,
  *johannes* and *simon* to compare their span counts, although #3060 will
  reject them as representative-sentence targets. The ordinary nouns and the
  every-lemma sweep are the production-shaped evidence.
- This measures German only. GDEX is the German overlay; the committed Italian
  and French excerpts run no GDEX, so they cannot exercise this change.
- #3060 keeps a Representative sentence's target outside every entity, so GDEX
  counts every span and does not special-case one that contains the target.

### Limits

- One German excerpt of 278 sentences; the chosen targets are illustrative, not
  a Book's actual vocabulary list.
- The gate and ranking are measured, but no Book was analysed through
  persistence and HTTP. The analysis is the same producer output the service
  persists.
- Entity quality is the #3057 probe's, not re-judged here. German person names
  were 100/106 correct, but German place and other spans were **0 of 7**
  correct (`doc/evidence/ner-probe.md`). GDEX counts every span regardless of
  type, so a wrong span now penalizes an ordinary word. Every changed choice
  the exhaustive scan finds is caused by that error: *Förster* (an ordinary
  noun) was predicted `PER` and *Mond* was predicted `LOC`; both are judged
  wrong in the probe, as is *Walde*, whose place span lowers a score without
  changing a choice. On this sample the
  GDEX change is therefore neutral-to-slightly-worse for choices until entity
  precision on ordinary nouns improves; the rule itself is still justified
  because the person spans it is for were 94% correct.
- Five multi-word spans were predicted. Two are correct person names
  (*Heinrich Flintenriemen*, *Gretchen Siemers*); three are `MISC` catch-alls
  over clauses (*Friedrich, was war das?*, *Wohin Ihr sie geschickt habt*,
  *Friedrich, Friedrich, antworte doch…*), so the "count a multi-word name
  once" benefit is only partly exercised here.

## Results

| Measure | Value |
| --- | ---: |
| Sentences | 278 |
| Tokens | 5067 |
| Named-entity spans | 112 |
| Multi-word Named-entity spans | 5 |
| Fixed targets | 16 |
| Candidate occurrences | 165 |
| Candidates whose entity count changed | 26 |
| Targets whose Representative sentence changed | 0 |

## Representative sentence choice

| Target | Candidates | Count changed | Before: GDEX / sentence | After: GDEX / sentence | Choice |
| --- | ---: | ---: | --- | --- | --- |
| friedrich | 44 | 9 | 0.917 / „Von dieser Zeit an war Friedrich selten mehr zu Hause.“ | 0.917 / „Von dieser Zeit an war Friedrich selten mehr zu Hause.“ | same |
| margret | 24 | 0 | 0.917 / „Margret stand ganz still und ließ die Kinder gewähren.“ | 0.917 / „Margret stand ganz still und ließ die Kinder gewähren.“ | same |
| johannes | 8 | 1 | 0.742 / „Johannes heißt er.« -- »Nun --?« sagte Margret.“ | 0.742 / „Johannes heißt er.« -- »Nun --?« sagte Margret.“ | same |
| simon | 0 | 0 | — | — | none accepted |
| haus | 8 | 0 | 0.917 / „Von dieser Zeit an war Friedrich selten mehr zu Hause.“ | 0.917 / „Von dieser Zeit an war Friedrich selten mehr zu Hause.“ | same |
| hand | 10 | 1 | 0.917 / „Friedrich saß aufrecht im Bette, das Gesicht in die Hände gedrückt, und ächzte wie ein Ste…“ | 0.917 / „Friedrich saß aufrecht im Bette, das Gesicht in die Hände gedrückt, und ächzte wie ein Ste…“ | same |
| kind | 11 | 0 | 0.969 / „Sprich, wer sorgt für dich!« -- »Niemand«, stotterte das Kind.“ | 0.969 / „Sprich, wer sorgt für dich!« -- »Niemand«, stotterte das Kind.“ | same |
| mutter | 12 | 4 | 0.969 / „Der Ruf seiner Mutter störte ihn aus Gedanken, die ihm ebenso neu als angenehm waren.“ | 0.969 / „Der Ruf seiner Mutter störte ihn aus Gedanken, die ihm ebenso neu als angenehm waren.“ | same |
| geld | 0 | 0 | — | — | none accepted |
| zeit | 6 | 2 | 0.917 / „Von dieser Zeit an war Friedrich selten mehr zu Hause.“ | 0.917 / „Von dieser Zeit an war Friedrich selten mehr zu Hause.“ | same |
| kopf | 7 | 0 | 0.984 / „Er war totenbleich, und seine Augen schienen wie Kristallkugeln aus dem Kopfe schießen zu …“ | 0.984 / „Er war totenbleich, und seine Augen schienen wie Kristallkugeln aus dem Kopfe schießen zu …“ | same |
| junge | 0 | 0 | — | — | none accepted |
| wald | 0 | 0 | — | — | none accepted |
| nacht | 7 | 1 | 1.000 / „Tag und Nacht wurde patrouilliert, Ackerknechte, Hausbediente mit Gewehren versehen und de…“ | 1.000 / „Tag und Nacht wurde patrouilliert, Ackerknechte, Hausbediente mit Gewehren versehen und de…“ | same |
| mond | 2 | 2 | 0.700 / „Das währte länger als ein volles Jahr, Wächter und Blaukittel, Blaukittel und Wächter, wie…“ | 0.667 / „Das währte länger als ein volles Jahr, Wächter und Blaukittel, Blaukittel und Wächter, wie…“ | same |
| auge | 5 | 0 | 0.984 / „Er war totenbleich, und seine Augen schienen wie Kristallkugeln aus dem Kopfe schießen zu …“ | 0.984 / „Er war totenbleich, und seine Augen schienen wie Kristallkugeln aus dem Kopfe schießen zu …“ | same |

## Candidate sentences whose entity count changed

Only these candidates can score differently: every other sentence counts the same entities before and after. `PROPN words` is the old count, `spans` the new one, and `before`/`after` are the GDEX scores.

| Target | Sentence start | PROPN words | Spans | Multi-word spans | Before | After | Reasons before | Reasons after |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- | --- |
| friedrich | 782 | 2 | 1 | 0 | 0.000 | 0.000 | too short or fragmented, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, no finite verb and subject | too short or fragmented, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, no finite verb and subject |
| friedrich | 3648 | 4 | 2 | 0 | 0.500 | 0.500 | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length |
| friedrich | 4729 | 3 | 2 | 0 | 0.555 | 0.573 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length |
| friedrich | 8044 | 1 | 2 | 0 | 0.500 | 0.500 | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, outside optimal length | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, outside optimal length |
| friedrich | 17805 | 2 | 1 | 0 | 0.544 | 0.555 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length |
| friedrich | 20849 | 6 | 4 | 0 | 0.500 | 0.500 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, deictic context, named-entity density, outside optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, deictic context, named-entity density, outside optimal length |
| friedrich | 22643 | 2 | 1 | 0 | 0.750 | 0.812 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, optimal length |
| friedrich | 22912 | 2 | 1 | 1 | 0.823 | 0.904 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, optimal length |
| friedrich | 23780 | 2 | 1 | 0 | 0.750 | 0.812 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, optimal length |
| geld | 6098 | 2 | 1 | 0 | 0.000 | 0.000 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, no finite verb and subject | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, no finite verb and subject |
| hand | 8044 | 1 | 2 | 0 | 0.500 | 0.500 | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, outside optimal length | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, outside optimal length |
| johannes | 4729 | 3 | 2 | 0 | 0.555 | 0.573 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length |
| junge | 3648 | 4 | 2 | 0 | 0.500 | 0.500 | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, deictic context, named-entity density, outside optimal length | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, deictic context, named-entity density, outside optimal length |
| mond | 12387 | 0 | 1 | 0 | 0.700 | 0.667 | usable length, useful context window, target present, valid source location, complete sentence boundaries, no obvious structural noise, outside optimal length | usable length, useful context window, target present, valid source location, complete sentence boundaries, no obvious structural noise, named-entity density, outside optimal length |
| mond | 12596 | 0 | 1 | 0 | 0.500 | 0.500 | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, outside optimal length | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length |
| mutter | 4729 | 3 | 2 | 0 | 0.541 | 0.555 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, deictic context, named-entity density, outside optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, deictic context, named-entity density, outside optimal length |
| mutter | 16579 | 0 | 1 | 0 | 0.727 | 0.689 | usable length, useful context window, target present, valid source location, complete sentence boundaries, no obvious structural noise, deictic context, outside optimal length | usable length, useful context window, target present, valid source location, complete sentence boundaries, no obvious structural noise, deictic context, named-entity density, outside optimal length |
| mutter | 22643 | 2 | 1 | 0 | 0.833 | 0.917 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, named-entity density, optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, named-entity density, optimal length |
| mutter | 23780 | 2 | 1 | 0 | 0.833 | 0.917 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, named-entity density, optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, named-entity density, optimal length |
| nacht | 11775 | 0 | 1 | 0 | 0.650 | 0.625 | usable length, useful context window, target present, valid source location, complete sentence boundaries, no obvious structural noise, outside optimal length | usable length, useful context window, target present, valid source location, complete sentence boundaries, no obvious structural noise, named-entity density, outside optimal length |
| simon | 3648 | 4 | 2 | 0 | 0.500 | 0.500 | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, deictic context, named-entity density, outside optimal length | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, target in subordinate clause, deictic context, named-entity density, outside optimal length |
| simon | 4980 | 2 | 1 | 0 | 0.700 | 0.750 | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, named-entity density, outside optimal length | usable length, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, named-entity density, outside optimal length |
| simon | 6098 | 2 | 1 | 0 | 0.000 | 0.000 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, no finite verb and subject | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, no finite verb and subject |
| wald | 13622 | 0 | 1 | 0 | 1.000 | 0.917 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, named-entity density, optimal length |
| zeit | 11775 | 0 | 1 | 0 | 0.613 | 0.594 | usable length, useful context window, target present, valid source location, complete sentence boundaries, no obvious structural noise, target in subordinate clause, outside optimal length | usable length, useful context window, target present, valid source location, complete sentence boundaries, no obvious structural noise, target in subordinate clause, named-entity density, outside optimal length |
| zeit | 13622 | 0 | 1 | 0 | 1.000 | 0.917 | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, optimal length | usable length, useful context window, target present, valid source location, incomplete sentence boundaries, no obvious structural noise, named-entity density, optimal length |

## Every lemma in the sample

Lemmas measured: 1175; lemmas with an accepted Representative sentence: 667; lemmas whose choice changed: 4.

| Lemma | Before: GDEX / sentence | After: GDEX / sentence |
| --- | --- | --- |
| dass | 0.863 / „Seltsam war es, daß das Landvolk umher ebenso unwissend und gespannt schien als die Förste…“ | 0.852 / „Sie war ärgerlich und ängstlich und wußte, daß sie beides ohne Grund war.“ |
| es | 1.000 / „Seltsam war es, daß das Landvolk umher ebenso unwissend und gespannt schien als die Förste…“ | 0.938 / „Wir wollen es gegeneinander aufgehen lassen, und nun will ich Euch sagen, was Ihr verlangt…“ |
| lang | 0.700 / „Das währte länger als ein volles Jahr, Wächter und Blaukittel, Blaukittel und Wächter, wie…“ | 0.689 / „In diesem Augenblick trat Johannes Niemand in die Kammer; dünn und lang wie eine Hopfensta…“ |
| seltsam | 0.984 / „Seltsam war es, daß das Landvolk umher ebenso unwissend und gespannt schien als die Förste…“ | 0.904 / „Margret blieb in der Tennentür stehen, so seltsam verändert kam ihr das Kind vor.“ |

## What the numbers show

- 112 entity spans replace the old `PROPN` count. Most person names are a
  single `PROPN`, so most sentences have the same count before and after; only
  26 of the 165 fixed-target candidates change.
- None of the 16 fixed targets changes its Representative sentence. The
  exhaustive scan over all 1,175 lemmas in the sample finds 4 changes among the
  667 lemmas that have an accepted sentence. Each is a sentence with a wrong
  *Förster* `PER` or *Mond* `LOC` span dropping below a rival, so the change is
  an artefact of entity precision, not evidence for the new rule.
- The multi-word name *Heinrich Flintenriemen* is the direct demonstration of
  the rule: two `PROPN` words become one span, and the sentence's GDEX score
  rises from 0.823 to 0.904. The other multi-word spans are the false-positive
  `MISC` clauses above. The benefit is real but too small to change a choice on
  this sample.
- Reasons stay the same except `named-entity density` appearing or
  disappearing when the count crosses zero; every changed candidate's reason
  list is in the table above.

No learner-facing message changes: a run without entities keeps the `PROPN`
fallback (Modern Greek, imported analyses, and every analysis made before the
#3059 version raise).

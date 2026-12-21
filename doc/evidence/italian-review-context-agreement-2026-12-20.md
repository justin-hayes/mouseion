# Italian Review-context agreement on `fluency-agreement-v3`, 2026-12-20

Issue: [#3608](https://github.com/justin-hayes/mouseion/issues/3608), the Italian measurement of [spec #4267](https://github.com/justin-hayes/mouseion/issues/4267), following [#3595's German measurement](german-review-context-alignment-width-2026-12-09.md) and [#3596's German v3 review](german-review-context-alignment-width-v3-2026-12-09.md). It measures the first real Italian Review contexts prepared after #3607 recorded Italian's learned-meaning agreement assessment.

The learner is Justin's Italian (`it`) account, whose two Italian Books are *Nel mare ci sono i coccodrilli (Italian Edition)* and *Seta*. It holds 2567 Italian words in study, 2454 of them Mature by the query in Exhaustion. The snapshot was read read-only from the Production local install's `mouseion-db-1` on 2026-12-20 at about 10:03 UTC (the count query below returned 82). It held 82 `study_review_context` rows (earliest 2026-12-19 16:34:09Z, newest 2026-12-20 06:19:47Z), 65 `study_review_context_scan` rows, and a Corpus last changed at 2026-12-17 06:22:55Z. Every SQL statement is read-only; no stored row was written. Raw provider answers are not persisted, so `sentence_translation_targets` is the validated value `ValidateSentenceTranslationTargets` stored, not separate raw and stored values. The quoted sentences are committed under the same source-rights review as any other review excerpt ([`doc/reviews/README.md`](../reviews/README.md#sample-mode)).

Precondition check:

```sql
SELECT count(*) FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'it';
```

Returned `82` (at least 30).

## Agreement

Count of every Italian Review context by `reason`:

```sql
SELECT c.reason, count(*) AS contexts
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'it'
GROUP BY c.reason
ORDER BY c.reason;
```

| Reason | Contexts |
|---|---:|
| `same-meaning` | 52 |
| `different-meaning` | 26 |
| `idiomatic` | 1 |
| `not-this-lemma` | 3 |
| `undefendable` | 0 |
| **Total** | **82** |

All 52 `same-meaning` rows have `agreement = 'agrees'`; the 30 others have `agreement = 'disagrees'`:

```sql
SELECT c.agreement, count(*)
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'it' AND c.reason = 'same-meaning'
GROUP BY c.agreement;
```

Returned `agrees | 52`.

The first 20 `same-meaning` contexts by creation order, from:

```sql
SELECT p.canonical_lemma, p.learned_meaning, c.target_word, c.sentence,
       c.gloss, c.sentence_translation, c.sentence_translation_targets,
       c.created_at
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'it' AND c.reason = 'same-meaning'
ORDER BY c.created_at, c.id
LIMIT 20;
```

The target surface is bold in each sentence. All 20 really use the Learned meaning.

| # | Lemma | Sentence | Learned meaning | Gloss | Uses Learned meaning |
|---:|---|---|---|---|---|
| 1 | affare | Poi un giorno ha detto che lui non sapeva come fare per risarcirli e che comunque non era **affare** suo, perché lui aveva la sua famiglia cui pensare, cosa che peraltro era vera e perciò non posso dargli torto. | affair, matter | business | Yes |
| 2 | aggiungere | Ci sono un sacco di cose che non ho ancora visto nella mia vita e che vorrei vedere, e se a questo **aggiungiamo** che anche a Qom, anche qui, ogni volta che metto piede fuori dalla fabbrica, anche qui è pericoloso, be’, sapete cosa vi dico? | to add, to append | add | Yes |
| 3 | ascoltare | Ma prima, **ascolta**, ti conviene ancora tentare la strada dell’asilo politico per motivi di salute. | to listen to | listen | Yes |
| 4 | bocca | Ho cominciato a respirare con la **bocca**, ma avevo male al petto. | mouth | mouth | Yes |
| 5 | azienda | I muratori, i carpentieri, gli impiantisti di quella **azienda** erano tutti senza documenti. | company | company | Yes |
| 6 | brutto | Girava voce che a Patrasso la polizia fosse violenta, che certi ragazzi erano tornati indietro con le gambe rotte o le braccia rotte o peggio, e che, anche se il viaggio verso l’Italia era più corto, si finiva con il viaggiare in modi **brutti** e senza igiene, assieme ai topi. | bad | bad | Yes |
| 7 | caldo | La terza mattina, dopo quel giorno, era una mattina d’autunno, di quelle con il sole ancora **caldo** che la prima neve sciolta nel vento non riesce a raffreddare, ma solo a insaporire; una giornata perfetta per far volare gli aquiloni. | warm | warm | Yes |
| 8 | capacità | Oppure non si giravano neppure e chiamavano e basta, come se fossi già lì davanti, come se avessi la **capacità** di materializzarmi appena pronunciato il mio nome. | ability | ability | Yes |
| 9 | cielo | Ha alzato gli occhi al **cielo**, per pensare. | sky | sky | Yes |
| 10 | costruire | Era blu e giallo, il gommone; non tanto grande, a dirla tutta, e il peso massimo per cui era stato **costruito** era più basso del peso complessivo di noi cinque, ma abbiamo fatto finta di nulla. | to build, construct | built | Yes |
| 11 | crescere | In quei mesi sia lui sia io (lui più di me) eravamo **cresciuti**, e prima di riconoscerci ci siamo studiati a distanza per alcuni secondi. | to grow | had grown | Yes |
| 12 | direzione | Poi tornavamo giù e ripartivamo nella stessa **direzione**. | direction | direction | Yes |
| 13 | esattamente | Non so chi fosse **esattamente** quel barbalunga. | exactly | exactly | Yes |
| 14 | fila | Il nostro trafficante e i suoi soci hanno preso posto a tre o quattro **file** da me e da Sufi e da tutti gli altri afghani, in modo da poterci controllare confusi tra i passeggeri. | line | rows | Yes |
| 15 | grosso | Una cosa che avevo fatto, in questura, fin tanto che ero lì (bisogna saper sfruttare tutte le occasioni, da clandestino), era stato curiosare su una **grossa** mappa dell’isola appesa al muro: il posto dove ci trovavamo era segnato in rosso, Miti- lene in blu. | large | large | Yes |
| 16 | interessare | A me **interessa** quello che è successo. | to interest | interests | Yes |
| 17 | isola | Su una di queste **isole** è sepolto Hulagu Khan, nipote di Gengis Khan e conquistatore di Baghdad. | island | islands | Yes |
| 18 | monte | Il sole aveva afferrato ogni angolo del cielo, l’azzurro non era azzurro ma giallo, le nuvole dorate e san-guinanti per le ferite inferte dai **monti**. | mountain | mountains | Yes |
| 19 | palazzo | Respirano tutti durante quell’incontro, anche gli alberi e i **palazzi**. | building | buildings | Yes |
| 20 | peggio | Sì, ma la prossima volta sarebbe stato **peggio**. | worse | worse | Yes |

## Highlights

Counts of `same-meaning` contexts by whether the stored translation alignment is empty:

```sql
SELECT count(*) AS same_meaning,
       count(*) FILTER (WHERE jsonb_array_length(c.sentence_translation_targets) = 0) AS empty_targets
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'it' AND c.reason = 'same-meaning';
```

Returned `52 | 0`: no `same-meaning` context has empty `sentence_translation_targets`. Each of the 52 stores exactly one target excerpt:

```sql
SELECT count(*) AS same_meaning,
       count(*) FILTER (WHERE jsonb_array_length(c.sentence_translation_targets) <> 1) AS not_one_target
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
WHERE p.language='it' AND c.reason='same-meaning';
```

Returned `52 | 0`. Because `ValidateSentenceTranslationTargets` discards invalid, duplicate or whole-sentence alignments all-or-nothing (`internal/enrichment/target_alignment.go`), a non-empty stored target means the provider's raw alignment was not discarded here; the raw alignment itself is not persisted.

All `same-meaning` rows inspected:

```sql
SELECT c.id, p.canonical_lemma, c.target_word, c.form_surface, c.sentence,
       c.gloss, c.sentence_translation, c.sentence_translation_targets,
       c.matched_token_ordinals
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'it' AND c.reason = 'same-meaning'
ORDER BY c.created_at, c.id;
```

**Over-wide highlights: 1 of 52.** The one case is:

- **crescere**, target `cresciuti` ("In quei mesi sia lui sia io (lui più di me) eravamo **cresciuti**..." → "During those months, both he and I (he more than me) **had grown**..."): stored target `["had grown"]` includes `had`, which renders the separate auxiliary token *eravamo*, not the target participle *cresciuti*. This is the shared analytic-perfect auxiliary pattern, not an Italian-specific form.

The other 51 highlights render only the target form (or the target's clitic written form below). The candidate Italian-risk filter (broad by design):

```sql
SELECT c.id, p.canonical_lemma, c.target_word, c.form_surface, c.sentence,
       c.gloss, c.sentence_translation, c.sentence_translation_targets
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
JOIN study_material m ON m.owner_id=p.owner_id AND m.id=p.material_id
WHERE p.language='it' AND c.reason='same-meaning'
  AND (c.target_word ~ $$['’]$$ OR c.sentence ~ $$[[:alpha:]][’'][[:alpha:]]$$
       OR c.target_word ~ '(lo|la|li|le|ne|ci|vi|mi|ti|si)$'
       OR c.target_word ~* '^(della|dello|dell|dei|degli|delle|alla|allo|all|alle|agli|dalla|dallo|dall|dalle|dagli|nella|nello|nell|nelle|negli|sulla|sullo|sull|sulle|sugli)$'
       OR c.sentence ~* '[[:space:]](della|dello|dell|dei|degli|delle)[[:space:]]')
ORDER BY c.created_at, c.id;
```

It matched 23 of the 52 rows, all because the sentence contains an elided article elsewhere (`l’`, `dell’`) or an articulated preposition (`della`), not because the target is one. Target-form risks:

```sql
SELECT count(*) AS same_meaning,
       count(*) FILTER (WHERE c.form_split) AS form_split,
       count(*) FILTER (WHERE c.target_word ~ $$['’]$$) AS elided,
       count(*) FILTER (WHERE c.target_word ~* '^(della|dello|dell|dei|degli|delle|alla|allo|all|alle|agli|dalla|dallo|dall|dalle|dagli|nella|nello|nell|nelle|negli|sulla|sullo|sull|sulle|sugli)$') AS articulated
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
WHERE p.language='it' AND c.reason='same-meaning';
```

Returned `52 | 0 | 0 | 0`: no `same-meaning` target is an elided form (`l'`, `dell'`, `c'è`) or an articulated-preposition token. The `articulated` count is the articulated-preposition evidence; no row has `form_split = true`, but `form_split` is the separable-verb split marker, not evidence about articulated prepositions. One target is a clitic attached to a verb: **presentare**, sentence "... e il mio cognome e **presentandomi**.", stored `target_word = presentando`, with the analyzer's multiword written form `presentandomi` covering the verb and clitic tokens:

```sql
SELECT p.canonical_lemma, c.target_word, c.form_split, mw.written_form,
       mw.first_word_ordinal, mw.last_word_ordinal
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
JOIN corpus_multiword_tokens mw ON mw.owner_id=c.owner_id AND mw.analysis_run_id=c.analysis_run_id
  AND mw.corpus_id=c.corpus_id AND mw.sentence_ordinal=c.sentence_ordinal
  AND c.token_ordinal BETWEEN mw.first_word_ordinal AND mw.last_word_ordinal
WHERE p.language='it' AND c.reason='same-meaning'
ORDER BY p.canonical_lemma, mw.first_word_ordinal;
```

Returned the single row `presentare | presentando | f | presentandomi | 32 | 33`. Its stored target `["introducing me"]` renders `presentandomi` including the clitic, so it is tight.

## Rotation

Operational definition: a context in a different sentence from the word's introducing sentence, chosen at step 4 (`ranking_step = 4`, the introducing form's same-form fallback), for an agreeing context. Query:

```sql
SELECT p.upos, count(DISTINCT p.id) AS words, count(*) AS contexts
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
JOIN study_material m ON m.owner_id = p.owner_id AND m.id = p.material_id
WHERE p.language = 'it' AND c.agreement = 'agrees' AND c.ranking_step = 4
  AND c.sentence <> m.sentence
GROUP BY p.upos ORDER BY p.upos;
```

| UPOS | Words | Contexts |
|---|---:|---:|
| ADJ | 1 | 1 |
| ADV | 4 | 4 |
| NOUN | 16 | 16 |
| **Total** | **21** | **21** |

So 21 of the 52 agreeing words (40%) got a step-4 context in a different sentence from their introducing one: all 4 adverbs (in Italian, adverbs have one form), 16 of 26 nouns, 1 of 10 adjectives, and 0 of 12 verbs. No preposition appears among the 52 agreeing contexts. The agreeing-context totals by UPOS:

```sql
SELECT p.upos, count(DISTINCT p.id) AS words, count(*) AS contexts
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'it' AND c.agreement = 'agrees'
GROUP BY p.upos ORDER BY p.upos;
```

Returned ADJ `10 | 10`, ADV `4 | 4`, NOUN `26 | 26`, VERB `12 | 12`. The same-form different-sentence fallback therefore covers one-form words as intended by ADR 0157's "Require a different form" rejection.

## Exhaustion

Query E from the original spec review:

```sql
WITH mature AS (
  SELECT p.owner_id, p.id, p.language, p.canonical_lemma, p.upos
  FROM study_progress p
  WHERE p.language = 'it' AND p.item_kind = 'word' AND p.withdrawn_at IS NULL
    AND p.state = 'review' AND p.scheduled_days >= 21
    AND NOT EXISTS (SELECT 1 FROM study_report r
      WHERE r.owner_id=p.owner_id AND r.item_kind=p.item_kind AND r.language=p.language
        AND r.canonical_lemma=p.canonical_lemma AND r.upos=p.upos
        AND r.lexical_discriminator=p.lexical_discriminator
        AND r.kind='wrong_word' AND r.ended_at IS NULL)
    AND NOT EXISTS (SELECT 1 FROM study_discard d
      WHERE d.owner_id=p.owner_id AND d.item_kind=p.item_kind AND d.language=p.language
        AND d.canonical_lemma=p.canonical_lemma AND d.upos=p.upos
        AND d.lexical_discriminator=p.lexical_discriminator)
),
ready AS (
  SELECT DISTINCT p.id
  FROM study_review_context c
  JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
  WHERE p.language='it' AND c.agreement='agrees'
    AND NOT EXISTS (SELECT 1 FROM study_review_log l
      WHERE l.owner_id=c.owner_id AND l.review_context_id=c.id)
    AND NOT EXISTS (SELECT 1 FROM study_report r
      WHERE r.owner_id=c.owner_id AND r.item_kind=p.item_kind AND r.language=p.language
        AND r.canonical_lemma=p.canonical_lemma AND r.upos=p.upos
        AND r.lexical_discriminator=p.lexical_discriminator
        AND r.kind='unsuitable_context' AND r.end_reason IS DISTINCT FROM 'undone'
        AND r.book_id=c.book_id AND r.analysis_run_id=c.analysis_run_id
        AND r.corpus_id=c.corpus_id AND r.sentence_ordinal=c.sentence_ordinal)
),
no_ready AS (SELECT m.* FROM mature m LEFT JOIN ready r ON r.id=m.id WHERE r.id IS NULL),
scanned AS (SELECT DISTINCT n.id FROM no_ready n
  JOIN study_review_context_scan s ON s.owner_id=n.owner_id AND s.progress_id=n.id),
has_disagree AS (SELECT DISTINCT n.id FROM no_ready n
  JOIN study_review_context c ON c.owner_id=n.owner_id AND c.progress_id=n.id
  WHERE c.agreement='disagrees'),
has_agree AS (SELECT DISTINCT n.id FROM no_ready n
  JOIN study_review_context c ON c.owner_id=n.owner_id AND c.progress_id=n.id
  WHERE c.agreement='agrees')
SELECT count(*) AS mature_no_ready,
       count(*) FILTER (WHERE s.id IS NOT NULL) AS corpus_exhausted_scan,
       count(*) FILTER (WHERE s.id IS NULL AND a.id IS NULL AND d.id IS NOT NULL) AS only_disagreeing_answers,
       count(*) FILTER (WHERE s.id IS NULL AND a.id IS NULL AND d.id IS NULL) AS residual_outside_read_or_unscanned
FROM no_ready n
LEFT JOIN scanned s ON s.id=n.id
LEFT JOIN has_disagree d ON d.id=n.id
LEFT JOIN has_agree a ON a.id=n.id;
```

Returned `2402 | 60 | 7 | 2335`:

| Bucket | Words |
|---|---:|
| Mature Italian words with no ready context | 2402 |
| — a `study_review_context_scan` row (Corpus exhausted) | 60 |
| — only disagreeing answers | 7 |
| — residual: outside Read text or unscanned | 2335 |

The buckets sum to 2402 (`60 + 7 + 2335 = 2402`). The 2454 Mature Italian words split into 52 with a ready agreeing context plus 2402 with none.

**Staleness check.** There are 65 Italian `study_review_context_scan` rows: 60 fall in the bucket above, and 5 belong to words outside it:

```sql
SELECT p.canonical_lemma, p.withdrawn_at IS NOT NULL AS withdrawn,
       p.scheduled_days, s.exhausted_at,
       (SELECT max(l.reviewed_at) FROM study_review_log l
        WHERE l.owner_id=p.owner_id AND l.progress_id=p.id AND l.grade='again') AS last_lapse
FROM study_review_context_scan s
JOIN study_progress p ON p.owner_id=s.owner_id AND p.id=s.progress_id
WHERE p.language='it' AND (p.withdrawn_at IS NOT NULL OR p.scheduled_days < 21)
ORDER BY p.canonical_lemma;
```

Returned `a` (withdrawn, scan 2026-12-11), `dovuto` (below Mature, scan 2026-12-16), `fa` (withdrawn, scan 2026-12-11), `seconda` (withdrawn, scan 2026-12-15) and `tratta` (below Mature, scan 2026-12-15); only `dovuto` and `tratta` have a last lapse (2026-12-17 06:16:39Z and 2026-12-15 21:31:52Z).

Under `ReviewContextScan.Exhausts` (a scan stands only while `exhausted_at - 35 minutes` is later than the Corpus change time and later than the word's last lapse), the Corpus change time and scan status are:

```sql
WITH owners AS (SELECT DISTINCT owner_id AS owner FROM study_progress WHERE language='it'),
changed AS (
  SELECT o.owner, GREATEST(
    COALESCE((SELECT max(d.updated_at) FROM occurrence_lemma_corrections d JOIN books b ON b.owner_id=d.owner_id AND b.id=d.book_id WHERE d.owner_id=o.owner AND b.language_tag='it'), 'epoch'::timestamptz),
    COALESCE((SELECT max(c.ready_at) FROM idiom_candidate_count_readiness c WHERE c.owner_id=o.owner AND c.language='it'), 'epoch'::timestamptz),
    COALESCE((SELECT max(p.corrected_at) FROM study_progress p WHERE p.owner_id=o.owner AND p.language='it'), 'epoch'::timestamptz),
    COALESCE((SELECT max(r.ended_at) FROM study_report r WHERE r.owner_id=o.owner AND r.language='it' AND r.end_reason IN ('undone','corrected','excluded')), 'epoch'::timestamptz),
    COALESCE((SELECT max(b.created_at) FROM books b WHERE b.owner_id=o.owner AND b.language_tag='it'), 'epoch'::timestamptz),
    COALESCE((SELECT max(r.completed_at) FROM analysis_runs r JOIN source_materials sm ON sm.owner_id=r.owner_id AND sm.id=r.source_material_id JOIN books b ON b.owner_id=sm.owner_id AND b.id=sm.book_id WHERE r.owner_id=o.owner AND r.state='completed' AND b.language_tag='it'), 'epoch'::timestamptz)
  ) AS at FROM owners o
)
SELECT ch.at AS corpus_changed_at, count(*) AS scans,
       count(*) FILTER (WHERE (s.exhausted_at - interval '35 minutes') > ch.at) AS stand_vs_corpus,
       count(*) FILTER (WHERE (s.exhausted_at - interval '35 minutes') <= ch.at) AS stale_vs_corpus,
       count(*) FILTER (WHERE l.last_lapse IS NOT NULL) AS with_lapse,
       count(*) FILTER (WHERE l.last_lapse IS NOT NULL AND (s.exhausted_at - interval '35 minutes') <= l.last_lapse) AS stale_vs_lapse
FROM study_review_context_scan s
JOIN study_progress p ON p.owner_id=s.owner_id AND p.id=s.progress_id
JOIN changed ch ON ch.owner=s.owner_id
LEFT JOIN LATERAL (
  SELECT max(l.reviewed_at) AS last_lapse FROM study_review_log l
  WHERE l.owner_id=s.owner_id AND l.progress_id=s.progress_id AND l.grade='again'
) l ON true
WHERE p.language='it'
GROUP BY ch.at;
```

Returned `2026-12-17 06:22:55.156236+00 | 65 | 30 | 35 | 2 | 2`. So a scan stands only if it was recorded after 2026-12-17 06:57:55Z: 30 of all 65 stand and 35 are stale against the Corpus change. All 5 scans outside the bucket predate 06:57:55Z (and include the only 2 lapsed words), so of the 60 bucket scans 30 stand and 30 are stale against that Corpus change, and none of the 60 has an "again" lapse after it. Thus the 60 is the count of stored scan rows, and half of them no longer exhaust their word.

**Residual caveat.** The 2335 residual words have no scan row, no agreeing answer and no disagreeing answer. `skippedOutsideRead` is not persisted, and exhaustion is recorded only when the ranked candidate list is empty, the read is complete and zero outside-Read skips occurred. A word whose passing sentences all lie outside Read text therefore leaves no scan row and falls in this residual together with a word never attempted (or refused at the assessment gate before #3607, or not yet queued by one-ahead preparation). The database cannot split those causes, so 2335 is an upper bound on never-attempted plus outside-Read/unscanned words rather than a single cause. The SQL also leaves one logically possible uncovered cell: a word with an agreeing context that is used or retired, and no scan or disagreement, would appear in no bucket. The measured sum equality shows that cell is empty here; no agreeing context has a used review log or a retiring report:

```sql
SELECT count(*) FILTER (WHERE EXISTS (SELECT 1 FROM study_review_log l
                  WHERE l.owner_id=c.owner_id AND l.review_context_id=c.id)) AS used,
       count(*) FILTER (WHERE EXISTS (SELECT 1 FROM study_report r
                  WHERE r.owner_id=c.owner_id AND r.item_kind=p.item_kind AND r.language=p.language
                    AND r.canonical_lemma=p.canonical_lemma AND r.upos=p.upos
                    AND r.lexical_discriminator=p.lexical_discriminator
                    AND r.kind='unsuitable_context' AND r.end_reason IS DISTINCT FROM 'undone'
                    AND r.book_id=c.book_id AND r.analysis_run_id=c.analysis_run_id
                    AND r.corpus_id=c.corpus_id AND r.sentence_ordinal=c.sentence_ordinal)) AS retired,
       count(*) AS agrees
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
WHERE p.language='it' AND c.agreement='agrees';
```

Returned `0 | 0 | 52`.

## Defects

No Italian-specific defect found.

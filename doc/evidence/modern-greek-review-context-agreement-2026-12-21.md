# Modern Greek Review-context agreement on `fluency-agreement-v3`, 2026-12-21

Issue: [#4263](https://github.com/justin-hayes/mouseion/issues/4263), the Modern Greek measurement of [spec #4267](https://github.com/justin-hayes/mouseion/issues/4267), following [#3595's German measurement](german-review-context-alignment-width-2026-12-09.md), [#3596's German v3 review](german-review-context-alignment-width-v3-2026-12-09.md) and [#3608's Italian measurement](italian-review-context-agreement-2026-12-20.md). It measures the first real Modern Greek Review contexts prepared after #4262 recorded Modern Greek's learned-meaning agreement assessment.

The learner is Justin's Modern Greek (`el`) account. Production has one Modern Greek Book, *Παραμύθι Χωρίς Όνομα*, with 3553 sentences. The account holds 299 Modern Greek words in study, 154 of them Mature by the query in Exhaustion. The snapshot was read read-only from the Production local install's `mouseion-db-1` on 2026-12-21 at about 10:00 UTC (the count query below returned 31). It held 31 `study_review_context` rows (earliest 2026-12-20 04:01:54Z, newest 2026-12-21 04:02:11Z), all from that Book, 42 `study_review_context_scan` rows, and a Corpus last changed at 2026-12-20 06:37:49Z. Every SQL statement is read-only; no stored row was written. Raw provider answers are not persisted, so `sentence_translation_targets` is the validated value `ValidateSentenceTranslationTargets` stored, not separate raw and stored values. The quoted sentences are committed under the same source-rights review as any other review excerpt ([`doc/reviews/README.md`](../reviews/README.md#sample-mode)).

Precondition check:

```sql
SELECT count(*) FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'el';
```

Returned `31` (at least 30).

## Agreement

Count of every Modern Greek Review context by `reason`:

```sql
SELECT c.reason, count(*) AS contexts
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'el'
GROUP BY c.reason
ORDER BY c.reason;
```

| Reason | Contexts |
|---|---:|
| `same-meaning` | 21 |
| `different-meaning` | 5 |
| `idiomatic` | 1 |
| `not-this-lemma` | 4 |
| `undefendable` | 0 |
| **Total** | **31** |

All 21 `same-meaning` rows have `agreement = 'agrees'`; the 10 others have `agreement = 'disagrees'`:

```sql
SELECT c.agreement, count(*)
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'el' AND c.reason = 'same-meaning'
GROUP BY c.agreement;
```

Returned `agrees | 21`. Across all reasons, `agrees` is 21 and `disagrees` is 10 (8 distinct words hold the 10 disagreeing contexts).

The first 20 `same-meaning` contexts by creation order, from:

```sql
SELECT p.canonical_lemma, p.learned_meaning, c.target_word, c.sentence,
       c.gloss, c.sentence_translation, c.sentence_translation_targets,
       c.created_at
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'el' AND c.reason = 'same-meaning'
ORDER BY c.created_at, c.id
LIMIT 20;
```

The target surface is bold in each sentence. All 20 really use the Learned meaning.

| # | Lemma | Sentence | Learned meaning | Gloss | Uses Learned meaning |
|---:|---|---|---|---|---|
| 1 | γιοσ | — Ο **γιος** του Βασιλιά! αναφώνησε ο γερο-πλάτανος. | son | son | Yes |
| 2 | δάσοσ | Μα θυμούμαι έναν καιρό που το **δάσος** μας γέμιζε από όμοιούς του. | forest | forest | Yes |
| 3 | κάστρο | Πεδιάδες απέραντες, γυμνές, ακαλλιέργητες απλώνουνταν ως τα σύνορα του βασιλείου, και μονάχα μερικές ερειπωμένες πέτρες μαρτυρούσαν ακόμα τα μέρη όπου άλλοτε έστεκαν, υπερήφανα και απειλητικά, τα φοβερά **κάστρα** του Συνετού Α΄. | castle | castle | Yes |
| 4 | όπου | Πεδιάδες απέραντες, γυμνές, ακαλλιέργητες απλώνουνταν ως τα σύνορα του βασιλείου, και μονάχα μερικές ερειπωμένες πέτρες μαρτυρούσαν ακόμα τα μέρη **όπου** άλλοτε έστεκαν, υπερήφανα και απειλητικά, τα φοβερά κάστρα του Συνετού Α΄. | where | where | Yes |
| 5 | όμορφοσ | Και όπου γύριζε το μάτι του ο νέος βασιλιάς, από πάνω από τον ψηλό πύργο του παλατιού του, έβλεπε απέραντα χωράφια σπαρμένα, ρεματιές και λαγκάδια κατάφυτα, χώρες και χωριά με παστρικά **όμορφα** σπιτάκια, βουνά δασωμένα και λιβάδια καταπράσινα. | beautiful | beautiful | Yes |
| 6 | παλάτι | Τα φλουριά ξεχειλούσαν από τα σεντούκια του γερο-Συνετού· κάστρα γερά και γεμάτα στρατιώτες τειχογύριζαν το βασίλειο· το λαμπρό **παλάτι**, χτισμένο ψηλά σ’ ένα κατάφυτο βουνό, δέσποζε τη χώρα όπου ζούσαν με άνεση οι πολίτες· δρόμοι φαρδείς και καλοστρωμένοι ένωναν το βασίλειο των Μοιρολάτρων με όλα τα γειτονικά βασίλεια. | palace | palace | Yes |
| 7 | σαν | Εσύ κοίταξε να κυβερνήσεις **σαν** καλός βασιλιάς. | like | like | Yes |
| 8 | αλλάζω | — Μα γιατί δεν **αλλάζει** ρούχα; ρώτησε το πεύκο σκανδαλισμένο. | to change | change clothes | Yes |
| 9 | άλλοτε | Τα μονοπάτια, που περνούσαν **άλλοτε** ανάμεσα στα δέντρα, είχαν σβήσει και αυτά από τον καιρό που είχε να τα πατήσει ανθρώπινο πόδι. | formerly | once | Yes |
| 10 | απλώνω | Ο σκοίνος, περίεργος, **άπλωσε** τα κλαδιά του να τον δει από πιο κοντά. | to spread, spread out | spread out | Yes |
| 11 | βλέπω | Άκουσέ με μένα, που πάγω κι έρχομαι στα παράθυρα του παλατιού και **βλέπω** τι γίνεται μέσα. | to see | to see | Yes |
| 12 | καρπόσ | Πλήθος αγριοφραουλιές άνθιζαν και καρποφορούσαν αδελφικά με τις βατομουριές, και οι **καρποί** τους σάπιζαν κι έπεφταν στο χώμα άχρηστοι. | fruit, grain | fruit | Yes |
| 13 | ολόκληροσ | Μόνο τα πυκνά δάση έμεναν στη θέση τους, ξεχασμένα και αδούλευτα, κρύβοντας κάτω από το φουντωμένο τους φύλλωμα **ολόκληρο** κόσμο πεταλούδες, μαμούνια και μέλισσες, που χαίρουνταν ανενόχλητα τα μυρωδάτα αγριολούλουδα. | whole, entire, complete | entire | Yes |
| 14 | έρχομαι | Άκουσέ με μένα, που πάγω κι **έρχομαι** στα παράθυρα του παλατιού και βλέπω τι γίνεται μέσα. | to come | to come | Yes |
| 15 | βουνό | Και όπου γύριζε το μάτι του ο νέος βασιλιάς, από πάνω από τον ψηλό πύργο του παλατιού του, έβλεπε απέραντα χωράφια σπαρμένα, ρεματιές και λαγκάδια κατάφυτα, χώρες και χωριά με παστρικά όμορφα σπιτάκια, **βουνά** δασωμένα και λιβάδια καταπράσινα. | mountain | mountains | Yes |
| 16 | γειτονικόσ | Τα φλουριά ξεχειλούσαν από τα σεντούκια του γερο-Συνετού· κάστρα γερά και γεμάτα στρατιώτες τειχογύριζαν το βασίλειο· το λαμπρό παλάτι, χτισμένο ψηλά σ’ ένα κατάφυτο βουνό, δέσποζε τη χώρα όπου ζούσαν με άνεση οι πολίτες· δρόμοι φαρδείς και καλοστρωμένοι ένωναν το βασίλειο των Μοιρολάτρων με όλα τα **γειτονικά** βασίλεια. | neighboring | neighboring | Yes |
| 17 | έχω | Μήπως νομίζεις πως ο Βασιλιάς **έχει** τίποτα περισσότερο από τον τσοπάνη ή τον βαρκάρη; | to have | has | Yes |
| 18 | πεδιάδα | Πού και πού κανένα γκρεμισμένο παλιόσπιτο ξεχώριζε στη μονοτονία της έρημης **πεδιάδας**. | plain | plain | Yes |
| 19 | περνάω | Τα μονοπάτια, που **περνούσαν** άλλοτε ανάμεσα στα δέντρα, είχαν σβήσει και αυτά από τον καιρό που είχε να τα πατήσει ανθρώπινο πόδι. | to pass | ran | Yes |
| 20 | πέτρα | Και σφυρίζοντας ανάμεσα στις **πέτρες** και στους βράχους, ο άνεμος μοιρολογούσε το ρήμαγμα του τόπου. | stone | stones | Yes |

The 21st `same-meaning` context, στέκω ("to stand", "…τα μέρη όπου άλλοτε **έστεκαν**… τα φοβερά κάστρα…" → "…the places where the fearsome castles of Synetos I had once stood…"), also uses its Learned meaning. In row 19 the English translation uses "ran" for Greek περνούσαν ("passed/went through"), a loose rendering of the same "to pass" sense, not a different meaning.

## Highlights

Counts of `same-meaning` contexts by whether the stored translation alignment is empty:

```sql
SELECT count(*) AS same_meaning,
       count(*) FILTER (WHERE jsonb_array_length(c.sentence_translation_targets) = 0) AS empty_targets
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'el' AND c.reason = 'same-meaning';
```

Returned `21 | 0`: no `same-meaning` context has empty `sentence_translation_targets`. Each of the 21 stores exactly one target excerpt:

```sql
SELECT count(*) AS same_meaning,
       count(*) FILTER (WHERE jsonb_array_length(c.sentence_translation_targets) <> 1) AS not_one_target
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
WHERE p.language='el' AND c.reason='same-meaning';
```

Returned `21 | 0`. Because `ValidateSentenceTranslationTargets` discards invalid, duplicate or whole-sentence alignments all-or-nothing (`internal/enrichment/target_alignment.go`), a non-empty stored target means the provider's raw alignment was not discarded here; the raw alignment itself is not persisted.

All `same-meaning` rows inspected:

```sql
SELECT c.id, p.canonical_lemma, c.target_word, c.form_surface, c.sentence,
       c.gloss, c.sentence_translation, c.sentence_translation_targets,
       c.matched_token_ordinals
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'el' AND c.reason = 'same-meaning'
ORDER BY c.created_at, c.id;
```

**Over-wide highlights: 1 of 21.** The one case is:

- **βουνό**, target `βουνά` ("... **βουνά** δασωμένα ..." → "... **forested** mountains ..."): stored target `["forested mountains"]` includes `forested`, which renders the separate preceding modifier *δασωμένα*, not the target noun *βουνά*. This is the shared modifier-inclusion pattern, not a Modern Greek-specific form.

The other 20 highlights render only the target form. The candidate Modern Greek-risk filter:

```sql
SELECT c.id, p.canonical_lemma, c.target_word, c.form_surface, c.sentence,
       c.gloss, c.sentence_translation, c.sentence_translation_targets
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
WHERE p.language='el' AND c.reason='same-meaning'
  AND (
    c.sentence ~ '(^|[^[:alpha:]])(μου|σου|του|της|μας|σας|τους)([^[:alpha:]]|$)'
    OR c.sentence ~ '(^|[^[:alpha:]])(θα|να)[[:space:]]'
    OR c.target_word ~* '^(ο|η|το|τον|την|της|του|των|οι|τα|τους|τις|μία|μια|ένα|έναν)$'
    OR c.sentence ~ '(^|[^[:alpha:]])(τον|την|της|του|των|τους|τις)[[:space:]]'
  )
ORDER BY c.created_at, c.id;
```

matched 20 of the 21 rows, all because the sentence contains an article or pronoun elsewhere (for example *του*, *της*, *τα*, *τον*, *την*) rather than because the target is one. Target-form and sentence risks:

```sql
SELECT count(*) AS same_meaning,
       count(*) FILTER (WHERE c.form_split) AS form_split,
       count(*) FILTER (WHERE c.target_word ~ '^(ο|η|το|τον|την|της|του|των|οι|τα|τους|τις|μία|μια|ένα|έναν)$') AS article_target,
       count(*) FILTER (WHERE c.sentence ~ '(^|[^[:alpha:]])(θα|να)[[:space:]]') AS particle_sentence,
       count(*) FILTER (WHERE c.target_word ~ '^[^[:space:]]*[άέήίόύώΆΈΉΊΌΎΏΐΰ][^[:space:]]*[άέήίόύώΆΈΉΊΌΎΏΐΰ]') AS target_two_accents,
       count(*) FILTER (WHERE c.sentence ~ '(^|[^[:alpha:]])[^[:space:]]*[άέήίόύώΆΈΉΊΌΎΏΐΰ][^[:space:]]*[άέήίόύώΆΈΉΊΌΎΏΐΰ][^[:space:]]*([^[:alpha:]]|$)') AS sentence_two_accent_words
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
WHERE p.language='el' AND c.reason='same-meaning';
```

Returned `21 | 0 | 0 | 4 | 0 | 3`:

- **Enclitic possessives and pronouns adding a second accent:** no target has two accents, and no target is an enclitic host. Three sentence words carry two accent marks: *όμοιούς* once, and *Άκουσέ* twice (in *Άκουσέ με*, the enclitic *με* adding the second accent to the host). None is a target, so the risk does not reach any highlight here.
- **Verb forms after `θα` and `να`:** four rows contain a standalone particle (*να* in the σαν, άλλοτε, απλώνω and περνάω sentences); none has `θα`, and none has its target immediately after `θα` or `να`. The targets in those sentences are *σαν*, *άλλοτε*, *άπλωσε* and *περνούσαν*, and each highlight renders only its target.
- **Articles inflected with the noun they precede:** zero targets are an article (`article_target = 0`), and all 21 highlights render the target form.
- **Multiword tokens:** none joins a `same-meaning` row (the `corpus_multiword_tokens` join returned 0 rows), and no row has `form_split = true`.

## Rotation

Operational definition: a context in a different sentence from the word's introducing sentence, chosen at step 4 (`ranking_step = 4`, the introducing form's same-form fallback), for an agreeing context. Query:

```sql
SELECT p.upos, count(DISTINCT p.id) AS words, count(*) AS contexts
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
JOIN study_material m ON m.owner_id = p.owner_id AND m.id = p.material_id
WHERE p.language = 'el' AND c.agreement = 'agrees' AND c.ranking_step = 4
  AND c.sentence <> m.sentence
GROUP BY p.upos ORDER BY p.upos;
```

| UPOS | Words | Contexts |
|---|---:|---:|
| ADV | 3 | 3 |
| NOUN | 1 | 1 |
| **Total** | **4** | **4** |

So 4 of the 21 agreeing words (19%) got a step-4 context in a different sentence from their introducing one: all 3 adverbs (in Modern Greek, adverbs have one form: άλλοτε, όπου, σαν) and 1 of 8 nouns (κάστρο), 0 of 3 adjectives and 0 of 7 verbs. No preposition or particle appears among the 21 agreeing contexts. The agreeing-context totals by UPOS:

```sql
SELECT p.upos, count(DISTINCT p.id) AS words, count(*) AS contexts
FROM study_review_context c
JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
WHERE p.language = 'el' AND c.agreement = 'agrees'
GROUP BY p.upos ORDER BY p.upos;
```

Returned ADJ `3 | 3`, ADV `3 | 3`, NOUN `8 | 8`, VERB `7 | 7`. The same-form different-sentence fallback therefore covers every one-form adverb present, as intended by ADR 0157's "Require a different form" rejection.

## Exhaustion

Query E from the original spec review, with `'el'`:

```sql
WITH mature AS (
  SELECT p.owner_id, p.id, p.language, p.canonical_lemma, p.upos
  FROM study_progress p
  WHERE p.language = 'el' AND p.item_kind = 'word' AND p.withdrawn_at IS NULL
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
  WHERE p.language='el' AND c.agreement='agrees'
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

Returned `136 | 2 | 7 | 124`, and the Mature count is 154. The four E columns sum to 133, not 136, because 3 words hold an agreeing context that has already been used (the "uncovered cell" the Italian report checked): they have no ready context and no scan or disagreement. Query:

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
WHERE p.language='el' AND c.agreement='agrees';
```

Returned `3 | 0 | 21`. The 3 used agreeing contexts belong to βουνό, γειτονικόσ and έρχομαι. The full split:

| Bucket | Words |
|---|---:|
| Mature Modern Greek words | 154 |
| — with a ready agreeing context | 18 |
| — no ready context | 136 |
| &nbsp;&nbsp;&nbsp;&nbsp;— a `study_review_context_scan` row (Corpus exhausted) | 2 |
| &nbsp;&nbsp;&nbsp;&nbsp;— only disagreeing answers | 7 |
| &nbsp;&nbsp;&nbsp;&nbsp;— used agreeing context, no ready context | 3 |
| &nbsp;&nbsp;&nbsp;&nbsp;— residual: outside Read text or unscanned | 124 |

The buckets sum to the total (`18 + 136 = 154`; `2 + 7 + 3 + 124 = 136`). The 21 agreeing contexts split into 18 ready and 3 used.

**Staleness check.** There are 42 Modern Greek `study_review_context_scan` rows: 2 fall in the bucket above (γάμοσ and μαρτυρώ) and 40 belong to withdrawn words. Query:

```sql
WITH owners AS (SELECT DISTINCT owner_id AS owner FROM study_progress WHERE language='el'),
changed AS (
  SELECT o.owner, GREATEST(
    COALESCE((SELECT max(d.updated_at) FROM occurrence_lemma_corrections d JOIN books b ON b.owner_id=d.owner_id AND b.id=d.book_id WHERE d.owner_id=o.owner AND b.language_tag='el'), 'epoch'::timestamptz),
    COALESCE((SELECT max(c.ready_at) FROM idiom_candidate_count_readiness c WHERE c.owner_id=o.owner AND c.language='el'), 'epoch'::timestamptz),
    COALESCE((SELECT max(p.corrected_at) FROM study_progress p WHERE p.owner_id=o.owner AND p.language='el'), 'epoch'::timestamptz),
    COALESCE((SELECT max(r.ended_at) FROM study_report r WHERE r.owner_id=o.owner AND r.language='el' AND r.end_reason IN ('undone','corrected','excluded')), 'epoch'::timestamptz),
    COALESCE((SELECT max(b.created_at) FROM books b WHERE b.owner_id=o.owner AND b.language_tag='el'), 'epoch'::timestamptz),
    COALESCE((SELECT max(r.completed_at) FROM analysis_runs r JOIN source_materials sm ON sm.owner_id=r.owner_id AND sm.id=r.source_material_id JOIN books b ON b.owner_id=sm.owner_id AND b.id=sm.book_id WHERE r.owner_id=o.owner AND r.state='completed' AND b.language_tag='el'), 'epoch'::timestamptz)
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
WHERE p.language='el'
GROUP BY ch.at;
```

Returned `2026-12-20 06:37:49.688286+00 | 42 | 0 | 42 | 4 | 4`. Under `ReviewContextScan.Exhausts` (a scan stands only while `exhausted_at - 35 minutes` is later than the Corpus change time and later than the word's last lapse), no scan stands: all 42 are stale against the Corpus change at 2026-12-20 06:37:49Z. The 4 lapsed words are all withdrawn and outside the bucket (διασκευή, περίπτωση, πνευματικόσ, σχετικόσ). Both bucket scans (γάμοσ 2026-12-20 06:19:52Z, μαρτυρώ 2026-12-20 04:02:18Z) are stale, so neither currently stands as exhausted.

**Residual caveat.** The 124 residual words have no scan row and no disagreeing context. `skippedOutsideRead` is not persisted, and exhaustion is recorded only when the ranked candidate list is empty, the read is complete and zero outside-Read skips occurred. A word whose passing sentences all lie outside Read text therefore leaves no scan row and falls in this residual together with a word never attempted (or not yet queued by one-ahead preparation). The database cannot split those causes. Of the 124 residual words, 96 were introduced by the single Book and 28 are Mature words whose current Study material is an `unpreparable` screening placeholder with no Book or sentence; the latter cannot receive a Review context from the Book at all. The residual is therefore an upper bound on outside-Read/unscanned words rather than a single cause.

**Single-Book Corpus.** Production has one Modern Greek Book. Queries:

```sql
SELECT b.owner_id, b.id AS book_id, b.title,
       count(DISTINCT cs.sentence_ordinal) AS sentences
FROM books b
JOIN current_analysis_identity cai ON cai.owner_id=b.owner_id AND cai.book_id=b.id
JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id
  AND cs.analysis_run_id=cai.analysis_run_id AND cs.corpus_id=cai.corpus_id
WHERE b.language_tag='el'
GROUP BY b.owner_id, b.id, b.title;

SELECT m.book_id, count(*) AS mature_words
FROM study_progress p
JOIN study_material m ON m.owner_id=p.owner_id AND m.id=p.material_id
WHERE p.language='el' AND p.item_kind='word' AND p.withdrawn_at IS NULL
  AND p.state='review' AND p.scheduled_days >= 21
GROUP BY m.book_id;
```

The Book is *Παραμύθι Χωρίς Όνομα* (`191285b7-93ec-4b06-87b1-15ba60ca9648`) with **3553** sentences. All 31 Review contexts come from this Book:

```sql
SELECT b.title, count(*) AS contexts
FROM study_review_context c
JOIN study_progress p ON p.owner_id=c.owner_id AND p.id=c.progress_id
JOIN books b ON b.owner_id=c.owner_id AND b.id=c.book_id
WHERE p.language='el'
GROUP BY b.title;
```

Returned `Παραμύθι Χωρίς Όνομα | 31`. Of the 154 Mature Modern Greek words, **124** were introduced by this Book and **30** have no introducing Book (the `unpreparable` screening placeholders above). Among the 136 no-ready words, 106 were introduced by the Book (2 scan, 5 only disagreeing, 3 used agreeing context, 96 residual) and 30 have no Book (2 only disagreeing, 28 residual). So a single-Book Corpus bounds the candidate sentences of the Book-introduced share — 124 of 154 Mature words and 106 of 136 no-ready words (78%) — to one 3553-sentence Book, and both exhausted-scan words belong to it. It cannot explain the 30 no-Book words (22% of no-ready), whose material has no sentence at all. Among the 106 Book-introduced no-ready words only 2 carry an exhaustion scan (both stale), so the data cannot say how much of the 96 Book residual is due to the one Book's finite sentences versus the Read-text boundary or never-attempted words.

## Defects

No Modern Greek-specific defect found.

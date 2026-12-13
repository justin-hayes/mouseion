# Modern Greek POS and lemma package measurement

Compares the Stanza packages Mouseion runs for Modern Greek (`pos: gdt_nocharlm`, `lemma: gdt_nocharlm`) with `pos: gdt_greek-bert` and `lemma: gud_nocharlm` on the committed Greek golden corpus. The reference is the corpus's reviewed label on every target; `baseline_*` fields document the pinned model's output and are never measured. This is evidence only: no production model configuration changes in this report's commit.

## Provenance

- Corpus: `nlp/tests/testdata/greek_golden_corpus.json` — Pinned-model golden corpus for Greek: the #3926 probe's 90 reviewed sentences in 12 categories (weak-pronoun, verb-identity, mediopassive, participle, noun-adjective, contraction, function-word, sentence-boundary, orthography, proper-name, multiword-expression, register), with the probe's corpus fixes applied. Reviewed and asserted against live output: sentence boundaries, token segmentation (surface and span), Multiword tokens, every target's canonical lemma and UPOS, and the lemma and UPOS of tokens marked reviewed (a ticket's repaired outcome, or an idiom candidate's analysis). Each target also records its reviewed vocabulary decision and document-absolute Unicode code-point span. Fields named baseline_* record the pinned model's output when the corpus was made and are documentation, never asserted; so are an unreviewed token's lemma and UPOS. Dependency, head and morphology are asserted only for sentences without a parse_ticket, whose pinned parse no repair changes. Targets that depend on the #3927 identity policy are marked pending_policy: they record today's output where the policy can still choose it (or, where a glued ano teleia hid the lemma, the identity the model gives once the split repairs it) and the reviewed label where the model is wrong under every policy; the marker is metadata, never a waiver. An ineligible written ordinal records its reviewed lemma as a measurement label without asserting it. Idiom candidates record a reviewed headword and span; their matching words, and the producer canonical lemma for each target's baseline_raw_lemma, are generated into greek_golden_go_inputs.json for the Go companion. The allowlist has one record per currently failing invariant, owned by the ticket that repairs it or an accepted model limit with a reason, and fails when the invariant starts passing.
- Corpus SHA-256: `436197439b91c0ae96f87c48e9e4137e4f9edeeacc37d8e424f35252e2293900`
- Stanza version: `1.15.1`
- CPU threads: `4` (`OMP_NUM_THREADS=4`); torch oversubscribes a multi-core host, and the thread count is a runtime cost, not a model input
- Resources: `$STANZA_RESOURCES_DIR` (the pinned models plus the two variant checkpoints)
- Regenerate: `OMP_NUM_THREADS=4 STANZA_RESOURCES_DIR=.stanza_resources PYTHONPATH=nlp/src:gen/python .venv/bin/python nlp/scripts/measure_greek_packages.py`
- Provision the pinned models first with `python -m mouseion_nlp.provision`, then fetch the two variant checkpoints from the pinned manifest and model revision into the same directory:

  ```sh
  PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'
  import stanza
  from mouseion_nlp.model_config import STANZA_RESOURCES_URL, stanza_model_url
  common = {
      "model_dir": ".stanza_resources",
      "resources_url": STANZA_RESOURCES_URL,
      "model_url": stanza_model_url("el"),
      "verbose": False,
  }
  stanza.download("el", processors="pos", package={"pos": "gdt_greek-bert"}, **common)
  stanza.download("el", processors="lemma", package={"lemma": "gud_nocharlm"}, **common)
  PY
  ```

- A missing variant checkpoint makes the generator print `SKIP`, exit with status 3 and write no report; this committed report is then left unchanged.

## Method

All four runs use the real `Producer` over the whole corpus. The product pipeline supplies every processor, package and pretrain path exactly as the server does; each variant changes only `package["pos"]`, `package["lemma"]`, or both. A target is measured on the emitted token whose span starts where the target starts — the token the golden gate asserts. Its UPOS matches when it equals the target's reviewed `pos`, and its lemma matches when its canonical lemma equals the reviewed `lemma`. `pending_policy` targets are measured too: the marker is metadata, not a waiver. A written ordinal's reviewed lemma is a measurement label, not a gate condition, and is measured like every other target's. The corpus is a hand-selected probe set of defect classes, so a percentage is a measure of these reviewed labels, not a general accuracy estimate.

Token surfaces and document-absolute spans were identical in all four runs: **yes**. The package choice is therefore the only difference.

## Headline

| Combination | UPOS matches | Lemma matches |
| --- | ---: | ---: |
| pos `gdt_nocharlm`, lemma `gdt_nocharlm` (current) | 620 (87.2%) | 549 (77.2%) |
| pos `gdt_greek-bert`, lemma `gdt_nocharlm` | 626 (88.0%) | 554 (77.9%) |
| pos `gdt_nocharlm`, lemma `gud_nocharlm` | 620 (87.2%) | 494 (69.5%) |
| pos `gdt_greek-bert`, lemma `gud_nocharlm` | 626 (88.0%) | 498 (70.0%) |

## POS package

Switching `pos` from `gdt_nocharlm` to `gdt_greek-bert` with `lemma: gdt_nocharlm` fixed moves UPOS matches from 620 to 626 and lemma matches from 549 to 554.

- Targets whose UPOS changes: 50
- Fixed by the variant: 23 (`έχει`, `Ήμουν`, `αγαπημένη`, `δε`, `μουσική`, `ήσυχο`, `Μαΐου`, `ΑΝΟΙΞΕΙ`, `ΒΡΙΣΚΕΤΑΙ`, `ΔΕΝ`, `Ἡ`, `ψωμὶ`, `τῆς`, `ίντερνετ`, `κύριο`, `τη`, `κατάφερε`, `τα`, `απόψε`, `Έλα`, `φίλε`, `τω`, `'πα`)
- Broken by the variant: 17 (`λιμάνι`, `κουρασμένος`, `που`, `στενά`, `κουρασμένος`, `ενδιαφερόμενοι`, `πλούσιοι`, `Μ'`, `μα`, `Τ'`, `κουρασμένος`, `2025`, `ΝΕΟ`, `γέρος`, `τελειώνω`, `Ψαρά`, `άλλο`)

### Targets whose UPOS changes

| Target id | Form | Reviewed UPOS | `gdt_nocharlm` UPOS | `gdt_greek-bert` UPOS | Outcome |
| --- | --- | --- | --- | --- | --- |
| wp-05 | `έχει` | `VERB` | `AUX` | `VERB` | **fixed** |
| mp-05 | `λιμάνι` | `NOUN` | `NOUN` | `PUNCT` | **broken** |
| mp-06 | `κουρασμένος` | `VERB` | `VERB` | `ADJ` | **broken** |
| mp-06 | `που` | `SCONJ` | `SCONJ` | `ADV` | **broken** |
| mp-07 | `στενά` | `ADJ` | `ADJ` | `NOUN` | **broken** |
| mp-08 | `πέρσι` | `ADV` | `ADP` | `SCONJ` | changed (both miss) |
| pt-02 | `κουρασμένος` | `VERB` | `VERB` | `ADJ` | **broken** |
| pt-02 | `Ήμουν` | `AUX` | `VERB` | `AUX` | **fixed** |
| pt-03 | `αγαπημένη` | `ADJ` | `VERB` | `ADJ` | **fixed** |
| pt-05 | `ενδιαφερόμενοι` | `NOUN` | `NOUN` | `ADJ` | **broken** |
| na-06 | `πλούσιοι` | `ADJ` | `ADJ` | `NOUN` | **broken** |
| ct-04 | `Μ'` | `PRON` | `PRON` | `ADV` | **broken** |
| ct-04 | `δε` | `PART` | `ADV` | `PART` | **fixed** |
| ct-04 | `μουσική` | `NOUN` | `ADJ` | `NOUN` | **fixed** |
| ct-05 | `μα` | `CCONJ` | `CCONJ` | `ADV` | **broken** |
| ct-06 | `Τ'` | `DET` | `DET` | `NUM` | **broken** |
| fw-05 | `ήσυχο` | `ADJ` | `NOUN` | `ADJ` | **fixed** |
| sb-03 | `κουρασμένος` | `VERB` | `VERB` | `ADJ` | **broken** |
| sb-04 | `π.χ.` | `X` | `ADV` | `NOUN` | changed (both miss) |
| sb-04 | `δηλ.` | `X` | `NOUN` | `ADV` | changed (both miss) |
| sb-06 | `Γ΄` | `NUM` | `NOUN` | `X` | changed (both miss) |
| sb-07 | `2025` | `NUM` | `NUM` | `NOUN` | **broken** |
| or-01 | `Μαΐου` | `PROPN` | `NOUN` | `PROPN` | **fixed** |
| or-03 | `ΑΝΟΙΞΕΙ` | `VERB` | `NOUN` | `VERB` | **fixed** |
| or-03 | `ΝΕΟ` | `ADJ` | `ADJ` | `NOUN` | **broken** |
| or-03 | `ΒΡΙΣΚΕΤΑΙ` | `VERB` | `NOUN` | `VERB` | **fixed** |
| or-03 | `ΔΕΝ` | `PART` | `NOUN` | `PART` | **fixed** |
| or-04 | `γέρος` | `NOUN` | `NOUN` | `ADJ` | **broken** |
| or-05 | `τελειώνω` | `VERB` | `VERB` | `ADV` | **broken** |
| or-07 | `Ἡ` | `DET` | `ADP` | `DET` | **fixed** |
| or-07 | `ψωμὶ` | `NOUN` | `PRON` | `NOUN` | **fixed** |
| or-07 | `τῆς` | `DET` | `ADP` | `DET` | **fixed** |
| or-09 | `ίντερνετ` | `NOUN` | `ADJ` | `NOUN` | **fixed** |
| pn-02 | `κύριο` | `NOUN` | `ADJ` | `NOUN` | **fixed** |
| pn-07 | `Ψαρά` | `PROPN` | `PROPN` | `NOUN` | **broken** |
| mw-02 | `πλάκα` | `NOUN` | `ADV` | `PUNCT` | changed (both miss) |
| mw-03 | `δίνει` | `VERB` | `NOUN` | `PUNCT` | changed (both miss) |
| mw-03 | `τη` | `PRON` | `DET` | `PRON` | **fixed** |
| mw-06 | `κατάφερε` | `VERB` | `NOUN` | `VERB` | **fixed** |
| mw-06 | `τα` | `PRON` | `DET` | `PRON` | **fixed** |
| mw-07 | `μία` | `NUM` | `DET` | `PRON` | changed (both miss) |
| mw-07 | `άλλο` | `PRON` | `PRON` | `DET` | **broken** |
| rg-01 | `απόψε` | `ADV` | `NOUN` | `ADV` | **fixed** |
| rg-02 | `Έλα` | `VERB` | `PRON` | `VERB` | **fixed** |
| rg-02 | `ρε` | `INTJ` | `PRON` | `X` | changed (both miss) |
| rg-02 | `φίλε` | `NOUN` | `VERB` | `NOUN` | **fixed** |
| rg-02 | `μωρέ` | `INTJ` | `VERB` | `ADV` | changed (both miss) |
| rg-05 | `τω` | `DET` | `ADP` | `DET` | **fixed** |
| rg-05 | `Θεώ` | `PROPN` | `PRON` | `NOUN` | changed (both miss) |
| rg-07 | `'πα` | `VERB` | `NOUN` | `VERB` | **fixed** |

- Targets whose lemma changes with the POS package: 19
- Fixed by the variant: 10 (`αγαπημένη`, `ενδιαφερόμενοι`, `μουσική`, `ήσυχο`, `Ἡ`, `τῆς`, `ίντερνετ`, `κατάφερε`, `απόψε`, `μωρέ`)
- Broken by the variant: 5 (`κουρασμένος`, `κουρασμένος`, `πλούσιοι`, `Τ'`, `κουρασμένος`)

### Targets whose lemma changes with the POS package

The lemmatiser conditions on UPOS, so a POS switch also moves lemmas.

| Target id | Form | Reviewed lemma | `gdt_nocharlm POS` lemma | `gdt_greek-bert POS` lemma | Outcome |
| --- | --- | --- | --- | --- | --- |
| mp-06 | `κουρασμένος` | `κουράζω` | `κουράζω` | `κουράσμενοσ` | **broken** |
| pt-02 | `κουρασμένος` | `κουράζω` | `κουράζω` | `κουράσμενοσ` | **broken** |
| pt-03 | `αγαπημένη` | `αγαπημένοσ` | `αγαπημένομαι` | `αγαπημένοσ` | **fixed** |
| pt-05 | `ενδιαφερόμενοι` | `ενδιαφερόμενοσ` | `ενδιαφέρομενοσ` | `ενδιαφερόμενοσ` | **fixed** |
| na-06 | `πλούσιοι` | `πλούσιοσ` | `πλούσιοσ` | `πλούσιο` | **broken** |
| ct-04 | `μουσική` | `μουσική` | `μουσικόσ` | `μουσική` | **fixed** |
| ct-06 | `Τ'` | `ο` | `ο` | `τ'` | **broken** |
| fw-05 | `ήσυχο` | `ήσυχοσ` | `ήσυχο` | `ήσυχοσ` | **fixed** |
| sb-03 | `κουρασμένος` | `κουράζω` | `κουράζω` | `κουράσμενοσ` | **broken** |
| or-07 | `Ἡ` | `ο` | `ἡ` | `ο` | **fixed** |
| or-07 | `τῆς` | `ο` | `εγώ` | `ο` | **fixed** |
| or-09 | `ίντερνετ` | `ίντερνετ` | `ίντερνοσ` | `ίντερνετ` | **fixed** |
| mw-03 | `τη` | `αυτόσ` | `ο` | `εγώ` | changed (both miss) |
| mw-06 | `κατάφερε` | `καταφέρνω` | `κατάφερο` | `καταφέρνω` | **fixed** |
| mw-06 | `τα` | `αυτόσ` | `ο` | `εγώ` | changed (both miss) |
| rg-01 | `απόψε` | `απόψε` | `άποψη` | `απόψε` | **fixed** |
| rg-02 | `Έλα` | `έρχομαι` | `έλοσ` | `έλμομαι` | changed (both miss) |
| rg-02 | `φίλε` | `φίλοσ` | `φίνω` | `φίλε` | changed (both miss) |
| rg-02 | `μωρέ` | `μωρέ` | `μέρω` | `μωρέ` | **fixed** |

## Lemma package

Switching `lemma` from `gdt_nocharlm` to `gud_nocharlm` with `pos: gdt_nocharlm` fixed moves lemma matches from 549 to 494. The lemma package does not change UPOS, so only lemmas are compared.

- Targets whose lemma changes: 216
- Targets whose raw lemma changes but canonical lemma does not: 1
- Fixed by the variant: 54 (`είδα`, `μου`, `μού`, `γιαγιά`, `μου`, `μου`, `αυτοκίνητό`, `μου`, `σκέφτεσαι`, `είδα`, `είπα`, `βγήκα`, `καφέ`, `μάθει`, `φύγει`, `γράψει`, `κάθεται`, `κοιμάται`, `ήρθες`, `αγαπημένη`, `παντρεμένη`, `μου`, `ενδιαφερόμενοι`, `Πατησίων`, `Μ'`, `αρέσει`, `αρέσουν`, `δε`, `τραγούδια`, `'ρθω`, `φύγουμε`, `άφησα`, `ήσυχο`, `άγρια`, `Παπαδάκης`, `κ.ά.`, `Μαΐου`, `έρθεις`, `ανέβασα`, `Έστειλα`, `φέρε`, `καρέκλα`, `ήλιο`, `έσπασε`, `έφτιαξα`, `Κώστας`, `λες`, `'ρθει`, `απόψε`, `πάμε`, `καφέ`, `καθαρό`, `Δε`, `'χω`)
- Broken by the variant: 109 (`Δώσε`, `παλιό`, `κάλεσε`, `Διάβασέ`, `γράψε`, `πήγα`, `έφυγε`, `γράψω`, `πω`, `βουνό`, `καναπέ`, `χωριό`, `γλώσσες`, `κουρασμένος`, `Χάθηκα`, `έχασα`, `λυπάμαι`, `Πλάκας`, `εργάζεται`, `χτίστηκε`, `κουρασμένος`, `διάβασα`, `ποιητή`, `μορφωμένο`, `Περπατώντας`, `τραγουδώντας`, `τρέχοντος`, `ισχύοντες`, `υποβάλουν`, `μήνα`, `υπάρχουσα`, `πόλης`, `χωριά`, `πόλεως`, `δικαιώματα`, `γυναικών`, `παλιό`, `νέο`, `σπιτάκι`, `πλούσιοι`, `φτωχούς`, `προβλήματα`, `λόγια`, `κινηματογράφο`, `Σ'`, `πονούσαν`, `γιατρό`, `αργήσουμε`, `έχασα`, `χαιρετήσει`, `γυρίσεις`, `αναβάλαμε`, `κολύμπησε`, `είπε`, `κουρασμένος`, `είπε`, `πούμε`, `πορτοκάλια`, `5ο`, `6ο`, `χτίστηκε`, `επισκέπτονται`, `εκατομμύρια`, `Αʹ`, `Βʹ`, `Γ΄`, `Πόλεμο`, `αιώνα`, `1η`, `Σεπτεμβρίου`, `έφυγε`, `ωρών`, `ανακοίνωσαν`, `εφαρμοστούν`, `προϊόν`, `άργησαν`, `ΜΙΚΡΗ`, `ΜΟΥΣΕΙΟ`, `πολλούς`, `πήγαμε`, `μοίρασε`, `γειτονιᾶς`, `τω`, `εξ`, `Πανεπιστημίου`, `φοιτητές`, `διαμαρτυρήθηκαν`, `λένε`, `κυρία`, `γιατρό`, `βουνά`, `βουνά`, `Ηπείρου`, `έχασε`, `πεζοδρομίου`, `πίστεψα`, `Πρόσεχε`, `βράχο`, `γονείς`, `δυσκολεύτηκε`, `πάση`, `τηλεφωνεί`, `Χριστούγεννα`, `ρε`, `βαριέσαι`, `νερό`, `δικαστή`, `τω`, `πω`)
- Targets pending the identity policy: 72

### Targets whose lemma changes

| Target id | Form | Reviewed lemma | `gdt_nocharlm` lemma | `gud_nocharlm` lemma | Outcome |
| --- | --- | --- | --- | --- | --- |
| wp-01 | `Τον` | `αυτόσ` | `ο` | `εγώ` | changed (both miss) |
| wp-01 | `είδα` | `βλέπω` | `έδω` | `βλέπω` | **fixed** |
| wp-02 | `μου` | `εγώ` | `μου` | `εγώ` | **fixed** |
| wp-02 | `μού` | `εγώ` | `μού` | `εγώ` | **fixed** |
| wp-02 | `γιαγιά` | `γιαγιά` | `γιαγί` | `γιαγιά` | **fixed** |
| wp-03 | `μου` | `εγώ` | `μου` | `εγώ` | **fixed** |
| wp-03 | `Δώσε` | `δίνω` | `δίνω` | `βλέπω` | **broken** |
| wp-03 | `μου` | `εγώ` | `μου` | `εγώ` | **fixed** |
| wp-03 | `φέρ'` | `φέρνω` | `φέρ'` | `φέρα` | changed (both miss) |
| wp-04 | `του` | `αυτόσ` | `μου` | `εγώ` | changed (both miss) |
| wp-04 | `ένιωσε` | `νιώθω` | `νιώχω` | `νίνω` | changed (both miss) |
| wp-05 | `αυτοκίνητό` | `αυτοκίνητο` | `αυτοκίνητό` | `αυτοκίνητο` | **fixed** |
| wp-05 | `μου` | `εγώ` | `μου` | `εγώ` | **fixed** |
| wp-05 | `μας` | `εμείσ` | `μου` | `εγώ` | changed (both miss) |
| wp-05 | `παλιό` | `παλιόσ` | `παλιόσ` | `παλέόσ` | **broken** |
| wp-06 | `της` | `αυτόσ` | `μου` | `εγώ` | changed (both miss) |
| wp-06 | `μας` | `εμείσ` | `μου` | `εγώ` | changed (both miss) |
| wp-06 | `κάλεσε` | `καλώ` | `καλώ` | `κάλω` | **broken** |
| wp-07 | `Διάβασέ` | `διαβάζω` | `διαβάζω` | `υιάζω` | **broken** |
| wp-07 | `γράψε` | `γράφω` | `γράφω` | `γίνομαι` | **broken** |
| wp-07 | `σκέφτεσαι` | `σκέφτομαι` | `σκτφτεύω` | `σκέφτομαι` | **fixed** |
| vi-01 | `έγραψα` | `γράφω` | `γράττω` | `γράω` | changed (both miss) |
| vi-01 | `είδα` | `βλέπω` | `έδω` | `βλέπω` | **fixed** |
| vi-01 | `είπα` | `λέω` | `έπποσ` | `λέω` | **fixed** |
| vi-01 | `του` | `αυτόσ` | `μου` | `εγώ` | changed (both miss) |
| vi-02 | `πήγα` | `πηγαίνω` | `πηγαίνω` | `παίγνω` | **broken** |
| vi-02 | `βγήκα` | `βγαίνω` | `βγάκω` | `βγαίνω` | **fixed** |
| vi-03 | `έφυγε` | `φεύγω` | `φεύγω` | `φέγω` | **broken** |
| vi-03 | `ήπιε` | `πίνω` | `θέτω` | `πέφτω` | changed (both miss) |
| vi-03 | `καφέ` | `καφέσ` | `καφέ` | `καφέσ` | **fixed** |
| vi-04 | `γράψω` | `γράφω` | `γράφω` | `γράβω` | **broken** |
| vi-04 | `μάθει` | `μαθαίνω` | `μαθβαίνω` | `μαθαίνω` | **fixed** |
| vi-04 | `φύγει` | `φεύγω` | `φύνω` | `φεύγω` | **fixed** |
| vi-05 | `γράψει` | `γράφω` | `γράω` | `γράφω` | **fixed** |
| vi-06 | `Έλα` | `έρχομαι` | `έλμομαι` | `έλω` | changed (both miss) |
| vi-06 | `κάτσε` | `κάθομαι` | `κάνω` | `κάτω` | changed (both miss) |
| vi-06 | `άκου` | `ακούω` | `άκου` | `άκόνω` | changed (both miss) |
| vi-06 | `πω` | `λέγω` | `λέγω` | `λέω` | **broken** |
| vi-06 | `σου` | `εσύ` | `σου` | `εγώ` | changed (both miss) |
| vi-07 | `Ανέβηκε` | `ανεβαίνω` | `ανέρχομαι` | `ανίβω` | changed (both miss) |
| vi-07 | `βουνό` | `βουνό` | `βουνό` | `βουνόσ` | **broken** |
| vi-08 | `αγαπούσε` | `αγαπάω` | `αγαπούδω` | `αγαπώ` | changed (both miss) |
| vi-08 | `Τον` | `αυτόσ` | `ο` | `εγώ` | changed (both miss) |
| mp-01 | `κάθεται` | `κάθομαι` | `κάνω` | `κάθομαι` | **fixed** |
| mp-01 | `κοιμάται` | `κοιμάμαι` | `κοιμώ` | `κοιμάμαι` | **fixed** |
| mp-01 | `καναπέ` | `καναπέσ` | `καναπέσ` | `καναπέ` | **broken** |
| mp-02 | `χωριό` | `χωριό` | `χωριό` | `χωριόσ` | **broken** |
| mp-03 | `γράφτηκε` | `γράφω` | `γραφωτώ` | `γραφτάκω` | changed (both miss) |
| mp-03 | `γλώσσες` | `γλώσσα` | `γλώσσα` | `γλώσση` | **broken** |
| mp-04 | `πλύθηκα` | `πλένω` | `πλύω` | `πλαθαίνω` | changed (both miss) |
| mp-04 | `ντύθηκα` | `ντύνω` | `ντύω` | `ντυθαμαι` | changed (both miss) |
| mp-04 | `χτενίστηκα` | `χτενίζω` | `χτενιστώ` | `χτενιστάζω` | changed (both miss) |
| mp-06 | `Φαίνεσαι` | `φαίνομαι` | `φαίνεσαι` | `φαίνω` | changed (both miss) |
| mp-06 | `κουρασμένος` | `κουράζω` | `κουράζω` | `κουρασμένοσ` | **broken** |
| mp-06 | `ήρθες` | `έρχομαι` | `γίνομαι` | `έρχομαι` | **fixed** |
| mp-07 | `Χάθηκα` | `χάνω` | `χάνω` | `χαθαίνω` | **broken** |
| mp-07 | `έχασα` | `χάνω` | `χάνω` | `έχω` | **broken** |
| mp-07 | `λυπάμαι` | `λυπούμαι` | `λυπούμαι` | `λυπώ` | **broken** |
| mp-07 | `Πλάκας` | `πλάκα` | `πλάκα` | `πλάκασ` | **broken** |
| mp-08 | `εργάζεται` | `εργάζομαι` | `εργάζομαι` | `εργάζω` | **broken** |
| mp-08 | `παντρεύτηκε` | `παντρεύομαι` | `παντρέπω` | `παντρεύω` | changed (both miss) |
| mp-08 | `χτίστηκε` | `χτίζω` | `χτίζω` | `χτι` | **broken** |
| mp-08 | `παππού` | `παππούσ` | `παππό` | `παππόσ` | changed (both miss) |
| mp-08 | `τους` | `αυτόσ` | `μου` | `εγώ` | changed (both miss) |
| pt-02 | `κουρασμένος` | `κουράζω` | `κουράζω` | `κουρασμένοσ` | **broken** |
| pt-02 | `γραμμένο` | `γράφω` | `γραμμένω` | `γραμμένοσ` | changed (both miss) |
| pt-02 | `διάβασα` | `διαβάζω` | `διαβάζω` | `διάνω` | **broken** |
| pt-02 | `ποιητή` | `ποιητήσ` | `ποιητήσ` | `ποιητό` | **broken** |
| pt-03 | `αγαπημένη` | `αγαπημένοσ` | `αγαπημένομαι` | `αγαπημένοσ` | **fixed** |
| pt-03 | `παντρεμένη` | `παντρεμένοσ` | `παντρέω` | `παντρεμένοσ` | **fixed** |
| pt-03 | `μορφωμένο` | `μορφώνω` | `μορφώνω` | `μορφωμένοσ` | **broken** |
| pt-03 | `μου` | `εγώ` | `μου` | `εγώ` | **fixed** |
| pt-04 | `Περπατώντας` | `περπατώ` | `περπατώ` | `περπατώντασ` | **broken** |
| pt-04 | `τραγουδώντας` | `τραγουδώ` | `τραγουδώ` | `τραγουδώντασ` | **broken** |
| pt-05 | `ενδιαφερόμενοι` | `ενδιαφερόμενοσ` | `ενδιαφέρομενοσ` | `ενδιαφερόμενοσ` | **fixed** |
| pt-05 | `τρέχοντος` | `τρέχων` | `τρέχων` | `τρέχοντοσ` | **broken** |
| pt-05 | `ισχύοντες` | `ισχύων` | `ισχύων` | `ισχύοντησ` | **broken** |
| pt-05 | `υποβάλουν` | `υποβάλλω` | `υποβάλλω` | `υποβάλω` | **broken** |
| pt-05 | `μήνα` | `μήνασ` | `μήνασ` | `μήνα` | **broken** |
| pt-06 | `υπάρχουσα` | `υπάρχων` | `υπάρχων` | `υπάρχοσ` | **broken** |
| na-01 | `πόλης` | `πόλη` | `πόλη` | `πόλοσ` | **broken** |
| na-01 | `χωριά` | `χωριό` | `χωριό` | `χωριά` | **broken** |
| na-03 | `πόλεως` | `πόλη` | `πόλη` | `πόλεωσ` | **broken** |
| na-03 | `δικαιώματα` | `δικαίωμα` | `δικαίωμα` | `δικαιώμα` | **broken** |
| na-03 | `γυναικών` | `γυναίκα` | `γυναίκα` | `γυναικάν` | **broken** |
| na-04 | `παλιό` | `παλιόσ` | `παλιόσ` | `παλέόσ` | **broken** |
| na-04 | `νέο` | `νέοσ` | `νέοσ` | `νέο` | **broken** |
| na-05 | `σπιτάκι` | `σπιτάκι` | `σπιτάκι` | `σπίτακι` | **broken** |
| na-05 | `γιαγιάς` | `γιαγιά` | `γιαγία` | `γιαγιάσ` | changed (both miss) |
| na-06 | `πλούσιοι` | `πλούσιοσ` | `πλούσιοσ` | `πλούσ` | **broken** |
| na-06 | `φτωχούς` | `φτωχόσ` | `φτωχόσ` | `φτώχοσ` | **broken** |
| na-07 | `Πατησίων` | `πατησίων` | `πατήσι` | `πατησίων` | **fixed** |
| na-08 | `προβλήματα` | `πρόβλημα` | `πρόβλημα` | `προβλήμα` | **broken** |
| na-08 | `λόγια` | `λόγοσ` | `λόγοσ` | `λόγια` | **broken** |
| ct-01 | `κινηματογράφο` | `κινηματογράφοσ` | `κινηματογράφοσ` | `κινηματογράφο` | **broken** |
| ct-02 | `μαγαζιά` | `μαγαζί` | `μαγαζία` | `μαγαζιά` | changed (both miss) |
| ct-03 | `Σ'` | `σε` | `σε` | `εγώ` | **broken** |
| ct-04 | `Μ'` | `εγώ` | `μ'` | `εγώ` | **fixed** |
| ct-04 | `μ’` | `εγώ` | `μα` | `μ’` | changed (both miss) |
| ct-04 | `αρέσει` | `αρέσω` | `αρασαίνω` | `αρέσω` | **fixed** |
| ct-04 | `αρέσουν` | `αρέσω` | `αρέρω` | `αρέσω` | **fixed** |
| ct-04 | `δε` | `δεν` | `δε` | `δεν` | **fixed** |
| ct-04 | `τραγούδια` | `τραγούδι` | `τραγούδια` | `τραγούδι` | **fixed** |
| ct-05 | `'ρθω` | `έρχομαι` | `'ρθω` | `έρχομαι` | **fixed** |
| ct-06 | `πονούσαν` | `πονώ` | `πονώ` | `πονούω` | **broken** |
| ct-06 | `γιατρό` | `γιατρόσ` | `γιατρόσ` | `γιατρό` | **broken** |
| ct-07 | `τους` | `αυτόσ` | `μου` | `εγώ` | changed (both miss) |
| fw-01 | `φύγουμε` | `φεύγω` | `φύγω` | `φεύγω` | **fixed** |
| fw-01 | `αργήσουμε` | `αργώ` | `αργώ` | `αργάζω` | **broken** |
| fw-03 | `έχασα` | `χάνω` | `χάνω` | `έχω` | **broken** |
| fw-03 | `άφησα` | `αφήνω` | `άφω` | `αφήνω` | **fixed** |
| fw-05 | `Άσε` | `αφήνω` | `άνω` | `ασέπω` | changed (both miss) |
| fw-05 | `ήσυχο` | `ήσυχοσ` | `ήσυχο` | `ήσυχοσ` | **fixed** |
| fw-06 | `χαιρετήσει` | `χαιρετώ` | `χαιρετώ` | `χαιρετήζω` | **broken** |
| fw-07 | `σε` | `εσύ` | `σε` | `εγώ` | changed (both miss) |
| sb-01 | `πας` | `πηγαίνω` | `λέγω` | `παίρνω` | changed (both miss) |
| sb-01 | `γυρίσεις` | `γυρίζω` | `γυρίζω` | `γύριω` | **broken** |
| sb-02 | `αναβάλαμε` | `αναβάλλω` | `αναβάλλω` | `αναβάλω` | **broken** |
| sb-02 | `άγρια` | `άγριοσ` | `άγρια` | `άγριοσ` | **fixed** |
| sb-02 | `κολύμπησε` | `κολυμπώ` | `κολυμπώ` | `κολομαι` | **broken** |
| sb-03 | `είπε` | `λέγω` | `λέγω` | `λέω` | **broken** |
| sb-03 | `κουρασμένος` | `κουράζω` | `κουράζω` | `κουρασμένοσ` | **broken** |
| sb-03 | `είπε` | `λέγω` | `λέγω` | `λέω` | **broken** |
| sb-03 | `πούμε` | `λέγω` | `λέγω` | `λέω` | **broken** |
| sb-04 | `πορτοκάλια` | `πορτοκάλι` | `πορτοκάλι` | `πορτοκάλια` | **broken** |
| sb-04 | `Παπαδάκης` | `παπαδάκησ` | `παπαδάκη` | `παπαδάκησ` | **fixed** |
| sb-05 | `5ο` | `5οσ` | `5οσ` | `ο` | **broken** |
| sb-05 | `6ο` | `6οσ` | `6οσ` | `6ό` | **broken** |
| sb-05 | `χτίστηκε` | `χτίζω` | `χτίζω` | `χτι` | **broken** |
| sb-05 | `επισκέπτονται` | `επισκέπτομαι` | `επισκέπτομαι` | `επισκέπτω` | **broken** |
| sb-05 | `εκατομμύρια` | `εκατομμύριο` | `εκατομμύριο` | `εκατομμύρι` | **broken** |
| sb-06 | `Αʹ` | `αʹ` | `αʹ` | `αʹόσ` | **broken** |
| sb-06 | `Βʹ` | `βʹ` | `βʹ` | `εγώ` | **broken** |
| sb-06 | `Γ΄` | `γ` | `γ` | `γεν` | **broken** |
| sb-06 | `20ό` | `20όσ` | `20οσ` | `εγώ` | changed (both miss) |
| sb-06 | `Πόλεμο` | `πόλεμοσ` | `πόλεμοσ` | `πόλεμο` | **broken** |
| sb-06 | `αιώνα` | `αιώνασ` | `αιώνασ` | `αιώνα` | **broken** |
| sb-07 | `1η` | `1οσ` | `1οσ` | `1ην` | **broken** |
| sb-07 | `Σεπτεμβρίου` | `σεπτέμβριοσ` | `σεπτέμβριοσ` | `σεπτεμβρίου` | **broken** |
| sb-07 | `έφυγε` | `φεύγω` | `φεύγω` | `φέγω` | **broken** |
| sb-07 | `ωρών` | `ώρα` | `ώρα` | `ωρών` | **broken** |
| sb-08 | `κ.ά.` | `κ.ά` | `κ.άσ` | `κ.ά` | **fixed** |
| sb-08 | `ανακοίνωσαν` | `ανακοινώνω` | `ανακοινώνω` | `ανακοίνω` | **broken** |
| sb-08 | `εφαρμοστούν` | `εφαρμόζω` | `εφαρμόζω` | `εφαρμούμαι` | **broken** |
| or-01 | `προϊόν` | `προϊόν` | `προϊόν` | `προϊοσ` | **broken** |
| or-01 | `Μαΐου` | `μάιοσ` | `μαΐοσ` | `μάιοσ` | **fixed** |
| or-01 | `ρολόγια` | `ρολόι` | `ρολόγι` | `ρολόγιο` | changed (both miss) |
| or-01 | `άργησαν` | `αργώ` | `αργώ` | `αργήζω` | **broken** |
| or-02 | `ΜΙΚΡΗ` | `μικροσ` | `μικροσ` | `μικρσ` | **broken** |
| or-02 | `ΜΙΑ` | `ένασ` | `ο` | `μινόσ` | changed (both miss) |
| or-03 | `ΜΟΥΣΕΙΟ` | `μουσειο` | `μουσειο` | `μουσειοσ` | **broken** |
| or-03 | `ΞΕΡΕΙ` | `ξέρω` | `ξερει` | `ξείω` | changed (both miss) |
| or-05 | `έρθεις` | `έρχομαι` | `έρχοσ` | `έρχομαι` | **fixed** |
| or-06 | `ψαράδες` | `ψαράσ` | `ψαράδη` | `ψαράδα` | changed (both miss) |
| or-06 | `πολλούς` | `πολύσ` | `πολύσ` | `πολλόσ` | **broken** |
| or-06 | `πήγαμε` | `πηγαίνω` | `πηγαίνω` | `παίγαμαι` | **broken** |
| or-07 | `Ἡ` | `ο` | `ἡ` | `ἡε` | changed (both miss) |
| or-07 | `ἔφτιαξε` | `φτιάχνω` | `ἔφτιάζω` | `πφτιάζω` | changed (both miss) |
| or-07 | `τὸ` | `αυτόσ` | `τὸ` | `εγώ` | changed (both miss) |
| or-07 | `μοίρασε` | `μοιράζω` | `μοιράζω` | `μαιράζω` | **broken** |
| or-07 | `τῆς` | `ο` | `εγώ` | `τεσ` | changed (both miss) |
| or-07 | `γειτονιᾶς` | `γειτονιά` | `γειτονιά` | `γειτονιᾶσ` | **broken** |
| or-08 | `τω` | `ο` | `ο` | `τω` | **broken** |
| or-08 | `εξ` | `εκ` | `εκ` | `εξ` | **broken** |
| or-09 | `ανέβασα` | `ανεβάζω` | `αναβάζω` | `ανεβάζω` | **fixed** |
| or-09 | `Έστειλα` | `στέλνω` | `έστω` | `στέλνω` | **fixed** |
| pn-02 | `φέρε` | `φέρνω` | `φέρω` | `φέρνω` | **fixed** |
| pn-02 | `καρέκλα` | `καρέκλα` | `καρέκλο` | `καρέκλα` | **fixed** |
| pn-03 | `Πανεπιστημίου` | `πανεπιστήμιο` | `πανεπιστήμιο` | `πανεπιστημόσ` | **broken** |
| pn-03 | `φοιτητές` | `φοιτητήσ` | `φοιτητήσ` | `φοιτητή` | **broken** |
| pn-03 | `διαμαρτυρήθηκαν` | `διαμαρτύρομαι` | `διαμαρτύρομαι` | `διαμαρτύρω` | **broken** |
| pn-06 | `ήλιο` | `ήλιοσ` | `ήλιο` | `ήλιοσ` | **fixed** |
| pn-06 | `λένε` | `λέγω` | `λέγω` | `λέω` | **broken** |
| pn-07 | `Οικονόμου` | `οικονόμου` | `οικόνομοσ` | `οικόνόμοσ` | changed (both miss) |
| pn-07 | `κυρία` | `κυρία` | `κυρία` | `κύριοσ` | **broken** |
| pn-07 | `γιατρό` | `γιατρόσ` | `γιατρόσ` | `γιατρό` | **broken** |
| mw-01 | `βουνά` | `βουνό` | `βουνό` | `βουνά` | **broken** |
| mw-01 | `βουνά` | `βουνό` | `βουνό` | `βουνά` | **broken** |
| mw-01 | `Ηπείρου` | `ήπειροσ` | `ήπειροσ` | `ηπείρου` | **broken** |
| mw-01 | `έχασε` | `χάνω` | `χάνω` | `έχω` | **broken** |
| mw-02 | `πεζοδρομίου` | `πεζοδρόμιο` | `πεζοδρόμιο` | `πεζοδρομίου` | **broken** |
| mw-02 | `έσπασε` | `σπάω` | `σπάττω` | `σπάω` | **fixed** |
| mw-04 | `πάτησα` | `πατάω` | `παθώ` | `πατώ` | changed (both miss) |
| mw-04 | `Την` | `αυτόσ` | `ο` | `εγώ` | changed (both miss) |
| mw-04 | `πλήρωσα` | `πληρώνω` | `πλήτω` | `πλορώνω` | changed (both miss) |
| mw-04 | `πίστεψα` | `πιστεύω` | `πιστεύω` | `πιζω` | **broken** |
| mw-04 | `πατάς` | `πατάω` | `παίαω` | `πατώ` | changed (both miss) |
| mw-04 | `Πρόσεχε` | `προσέχω` | `προσέχω` | `πρώνω` | **broken** |
| mw-04 | `βράχο` | `βράχοσ` | `βράχοσ` | `βράχο` | **broken** |
| mw-05 | `γονείς` | `γονέασ` | `γονέασ` | `γονή` | **broken** |
| mw-06 | `κατάφερε` | `καταφέρνω` | `κατάφερο` | `κατάφερε` | changed (both miss) |
| mw-06 | `δυσκολεύτηκε` | `δυσκολεύω` | `δυσκολεύω` | `δυσκολούμαι` | **broken** |
| mw-07 | `έφτιαξα` | `φτιάχνω` | `φτάνω` | `φτιάχνω` | **fixed** |
| mw-08 | `πάση` | `πασ` | `πασ` | `πάσησ` | **broken** |
| mw-08 | `τηλεφωνεί` | `τηλεφωνώ` | `τηλεφωνώ` | `τηλεφώνω` | **broken** |
| mw-08 | `Χριστούγεννα` | `χριστούγεννα` | `χριστούγεννα` | `χριστούγενοσ` | **broken** |
| rg-01 | `'ναι` | `είμαι` | `'ναι` | `ένω` | changed (both miss) |
| rg-01 | `Κώστας` | `κώστασ` | `κώστα` | `κώστασ` | **fixed** |
| rg-01 | `λες` | `λέω` | `εγώ` | `λέω` | **fixed** |
| rg-01 | `'ρθει` | `έρχομαι` | `λρνω` | `έρχομαι` | **fixed** |
| rg-01 | `απόψε` | `απόψε` | `άποψη` | `απόψε` | **fixed** |
| rg-02 | `Έλα` | `έρχομαι` | `έλοσ` | `εγώ` | changed (both miss) |
| rg-02 | `ρε` | `ρε` | `ρε` | `εγώ` | **broken** |
| rg-02 | `πάμε` | `πηγαίνω` | `παίνω` | `πηγαίνω` | **fixed** |
| rg-02 | `φίλε` | `φίλοσ` | `φίνω` | `φέλω` | changed (both miss) |
| rg-02 | `καφέ` | `καφέσ` | `καφέ` | `καφέσ` | **fixed** |
| rg-02 | `βαριέσαι` | `βαριέμαι` | `βαριέμαι` | `βαριέζω` | **broken** |
| rg-03 | `νερό` | `νερό` | `νερό` | `νερόσ` | **broken** |
| rg-03 | `καθαρό` | `καθαρόσ` | `καθάροσ` | `καθαρόσ` | **fixed** |
| rg-04 | `δικαστή` | `δικαστήσ` | `δικαστήσ` | `δικαστή` | **broken** |
| rg-05 | `τω` | `ο` | `ο` | `τω` | **broken** |
| rg-05 | `πήγαν` | `πηγαίνω` | `πέφτω` | `παίγνω` | changed (both miss) |
| rg-06 | `πω` | `λέγω` | `λέγω` | `λέω` | **broken** |
| rg-06 | `Δε` | `δεν` | `δε` | `δεν` | **fixed** |
| rg-07 | `'χω` | `έχω` | `'χω` | `έχω` | **fixed** |
| rg-07 | `Τα` | `αυτόσ` | `ο` | `εγώ` | changed (both miss) |

## Per category

| Category | Targets | UPOS `gdt_nocharlm` | UPOS `gdt_greek-bert` | Lemma `gdt_nocharlm` | Lemma `gud_nocharlm` |
| --- | ---: | ---: | ---: | ---: | ---: |
| weak-pronoun | 54 | 48 | 49 | 31 | 35 |
| verb-identity | 65 | 63 | 63 | 44 | 46 |
| mediopassive | 58 | 55 | 51 | 45 | 38 |
| participle | 41 | 38 | 38 | 35 | 28 |
| noun-adjective | 55 | 54 | 53 | 52 | 41 |
| contraction | 56 | 52 | 51 | 44 | 46 |
| function-word | 52 | 42 | 43 | 43 | 43 |
| sentence-boundary | 82 | 63 | 61 | 66 | 45 |
| orthography | 79 | 61 | 66 | 59 | 53 |
| proper-name | 54 | 46 | 46 | 47 | 44 |
| multiword-expression | 59 | 52 | 54 | 47 | 36 |
| register | 56 | 46 | 51 | 36 | 39 |

## Provisioning cost

| Model file | Bytes | SHA-256 |
| --- | ---: | --- |
| pos gdt_nocharlm | 18,818,644 | `8fe91472db07f0256c15c7f6c85de245fca3754f819b1fc451bbded0d1a8a9ce` |
| pos gdt_greek-bert | 26,209,684 | `962b7ca05234c4aaac207f7d86214621786ce7c856ac128febfe9503e2e93524` |
| lemma gdt_nocharlm | 4,936,867 | `b8a7b1cbfa2ad7084845028e24388f69e243befb22fa07444e69a93223fb03d4` |
| lemma gud_nocharlm | 2,018,761 | `dfcd87fa7ddda148a19a73f324183fb31344ab4b9eb51b694b62fe4995194d93` |
| pretrain conll17 | 108,206,888 | `5e75683f123652b583db5269e72aae798afe442e426d075f709f5f9635005fc2` |
| depparse gdt_greek-bert | 110,618,392 | `f1fc2363ce4e39dd78831878b3c7f113686f949b9e5f1d195765e7acd4897654` |

The `gdt_greek-bert` POS checkpoint is +7,391,040 bytes (+7.05 MiB) against `gdt_nocharlm`.

The `gud_nocharlm` lemma checkpoint is -2,918,106 bytes (-2.78 MiB) against `gdt_nocharlm`.

The variant POS package declares these dependencies: `pretrain/conll17`. The Greek-BERT foundation model (`nlpaueb/bert-base-greek-uncased-v1`) is already required by `depparse: gdt_greek-bert`, so neither switch adds a Hugging Face download. `gdt_greek-bert` also replaces the small `gdt_nocharlm` POS model with a Greek-BERT forward pass, so a POS switch adds per-token inference time; this report measures accuracy, not runtime.

## Recommendation

Keep `pos: gdt_nocharlm`. `gdt_greek-bert` fixes 23 targets' UPOS and breaks 17 (3 of the 17 are `κουρασμένος`), moving UPOS matches from 620 to 626 of 711 (+0.8 pp) and lemma matches from 549 to 554 (+0.7 pp). That is below the 1-percentage-point improvement this report requires before a switch, and the corpus is a hand-selected probe set of defect classes, not a general accuracy sample. It loses UPOS in mediopassive, noun-adjective, contraction, sentence-boundary. It would also add +7,391,040 bytes and a Greek-BERT POS forward pass. Keep `lemma: gdt_nocharlm`. With `pos: gdt_nocharlm`, `gud_nocharlm` fixes 54 targets' lemmas and breaks 109 (3 of the 109 are `κουρασμένος`), moving lemma matches from 549 to 494 of 711 (-7.7 pp), below the bar. The recommended configuration is `pos: gdt_nocharlm`, `lemma: gdt_nocharlm`.

## Every corpus target

Each observation cell is `UPOS canonical-lemma` under that combination.

| Target id | Form | Reviewed | Current | POS variant | Lemma variant | Both variant | Policy |
| --- | --- | --- | --- | --- | --- | --- | --- |
| wp-01 | `Τον` | `PRON` `αυτόσ` | `PRON` `ο` | `PRON` `ο` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-01 | `είδα` | `VERB` `βλέπω` | `VERB` `έδω` | `VERB` `έδω` | `VERB` `βλέπω` | `VERB` `βλέπω` |  |
| wp-01 | `μου` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-01 | `μίλησε` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | pending |
| wp-01 | `αγορά` | `NOUN` `αγορά` | `NOUN` `αγορά` | `NOUN` `αγορά` | `NOUN` `αγορά` | `NOUN` `αγορά` |  |
| wp-01 | `χθες` | `ADV` `χθεσ` | `ADV` `χθεσ` | `ADV` `χθεσ` | `ADV` `χθεσ` | `ADV` `χθεσ` |  |
| wp-02 | `μου` | `PRON` `εγώ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-02 | `μού` | `PRON` `εγώ` | `PRON` `μού` | `PRON` `μού` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-02 | `το` | `PRON` `αυτόσ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-02 | `το` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| wp-02 | `έδωσε` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` |  |
| wp-02 | `γιαγιά` | `NOUN` `γιαγιά` | `NOUN` `γιαγί` | `NOUN` `γιαγί` | `NOUN` `γιαγιά` | `NOUN` `γιαγιά` |  |
| wp-02 | `πρωί` | `NOUN` `πρωί` | `NOUN` `πρωί` | `NOUN` `πρωί` | `NOUN` `πρωί` | `NOUN` `πρωί` |  |
| wp-03 | `μου` | `PRON` `εγώ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-03 | `το` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| wp-03 | `Βρήκες` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` |  |
| wp-03 | `πορτοφόλι` | `NOUN` `πορτοφόλι` | `NOUN` `πορτοφόλι` | `NOUN` `πορτοφόλι` | `NOUN` `πορτοφόλι` | `NOUN` `πορτοφόλι` |  |
| wp-03 | `Δώσε` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `βλέπω` | `VERB` `βλέπω` |  |
| wp-03 | `μου` | `PRON` `εγώ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-03 | `το` | `PRON` `αυτόσ` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| wp-03 | `το` | `PRON` `αυτόσ` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| wp-03 | `φέρ'` | `VERB` `φέρνω` | `ADP` `φέρ'` | `ADP` `φέρ'` | `ADP` `φέρα` | `ADP` `φέρα` |  |
| wp-03 | `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` |  |
| wp-03 | `τώρα` | `ADV` `τώρα` | `ADV` `τώρα` | `ADV` `τώρα` | `ADV` `τώρα` | `ADV` `τώρα` |  |
| wp-04 | `Λέγοντάς` | `VERB` `λέω` | `ADV` `λέγοντάσ` | `ADV` `λέγοντάσ` | `ADV` `λέγοντάσ` | `ADV` `λέγοντάσ` |  |
| wp-04 | `του` | `PRON` `αυτόσ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-04 | `την` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| wp-04 | `αλήθεια` | `NOUN` `αλήθεια` | `NOUN` `αλήθεια` | `NOUN` `αλήθεια` | `NOUN` `αλήθεια` | `NOUN` `αλήθεια` |  |
| wp-04 | `ένιωσε` | `VERB` `νιώθω` | `VERB` `νιώχω` | `VERB` `νιώχω` | `VERB` `νίνω` | `VERB` `νίνω` |  |
| wp-04 | `αμέσως` | `ADV` `αμέσωσ` | `ADV` `αμέσωσ` | `ADV` `αμέσωσ` | `ADV` `αμέσωσ` | `ADV` `αμέσωσ` |  |
| wp-05 | `αυτοκίνητό` | `NOUN` `αυτοκίνητο` | `NOUN` `αυτοκίνητό` | `NOUN` `αυτοκίνητό` | `NOUN` `αυτοκίνητο` | `NOUN` `αυτοκίνητο` |  |
| wp-05 | `δάσκαλός` | `NOUN` `δάσκαλοσ` | `NOUN` `δάσκαλόσ` | `NOUN` `δάσκαλόσ` | `NOUN` `δάσκαλόσ` | `NOUN` `δάσκαλόσ` |  |
| wp-05 | `μου` | `PRON` `εγώ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-05 | `μας` | `PRON` `εμείσ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-05 | `είναι` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` |  |
| wp-05 | `παλιό` | `ADJ` `παλιόσ` | `ADJ` `παλιόσ` | `ADJ` `παλιόσ` | `ADJ` `παλέόσ` | `ADJ` `παλέόσ` |  |
| wp-05 | `έχει` | `VERB` `έχω` | `AUX` `έχω` | `VERB` `έχω` | `AUX` `έχω` | `VERB` `έχω` |  |
| wp-05 | `καινούργιο` | `ADJ` `καινούργιοσ` | `ADJ` `καινούργιοσ` | `ADJ` `καινούργιοσ` | `ADJ` `καινούργιοσ` | `ADJ` `καινούργιοσ` |  |
| wp-06 | `της` | `PRON` `αυτόσ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-06 | `μας` | `PRON` `εμείσ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-06 | `μας` | `PRON` `εμείσ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-06 | `κάλεσε` | `VERB` `καλώ` | `VERB` `καλώ` | `VERB` `καλώ` | `VERB` `κάλω` | `VERB` `κάλω` |  |
| wp-06 | `γνωρίσει` | `VERB` `γνωρίζω` | `VERB` `γνωρίζω` | `VERB` `γνωρίζω` | `VERB` `γνωρίζω` | `VERB` `γνωρίζω` |  |
| wp-06 | `τον` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| wp-06 | `άντρα` | `NOUN` `άντρασ` | `NOUN` `άντρασ` | `NOUN` `άντρασ` | `NOUN` `άντρασ` | `NOUN` `άντρασ` |  |
| wp-06 | `μητέρα` | `NOUN` `μητέρα` | `NOUN` `μητέρα` | `NOUN` `μητέρα` | `NOUN` `μητέρα` | `NOUN` `μητέρα` |  |
| wp-06 | `σπίτι` | `NOUN` `σπίτι` | `NOUN` `σπίτι` | `NOUN` `σπίτι` | `NOUN` `σπίτι` | `NOUN` `σπίτι` |  |
| wp-07 | `Διάβασέ` | `VERB` `διαβάζω` | `VERB` `διαβάζω` | `VERB` `διαβάζω` | `VERB` `υιάζω` | `VERB` `υιάζω` |  |
| wp-07 | `το` | `PRON` `αυτόσ` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| wp-07 | `γράψε` | `VERB` `γράφω` | `VERB` `γράφω` | `VERB` `γράφω` | `VERB` `γίνομαι` | `VERB` `γίνομαι` |  |
| wp-07 | `μου` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| wp-07 | `σκέφτεσαι` | `VERB` `σκέφτομαι` | `VERB` `σκτφτεύω` | `VERB` `σκτφτεύω` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` |  |
| wp-07 | `προσεκτικά` | `ADV` `προσεκτικά` | `ADV` `προσεκτικά` | `ADV` `προσεκτικά` | `ADV` `προσεκτικά` | `ADV` `προσεκτικά` |  |
| wp-07 | `τι` | `PRON` `τι` | `PRON` `τι` | `PRON` `τι` | `PRON` `τι` | `PRON` `τι` |  |
| vi-01 | `έγραψα` | `VERB` `γράφω` | `VERB` `γράττω` | `VERB` `γράττω` | `VERB` `γράω` | `VERB` `γράω` |  |
| vi-01 | `είδα` | `VERB` `βλέπω` | `VERB` `έδω` | `VERB` `έδω` | `VERB` `βλέπω` | `VERB` `βλέπω` |  |
| vi-01 | `είπα` | `VERB` `λέω` | `VERB` `έπποσ` | `VERB` `έπποσ` | `VERB` `λέω` | `VERB` `λέω` |  |
| vi-01 | `γράμμα` | `NOUN` `γράμμα` | `NOUN` `γράμμα` | `NOUN` `γράμμα` | `NOUN` `γράμμα` | `NOUN` `γράμμα` |  |
| vi-01 | `φίλο` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` |  |
| vi-01 | `νέα` | `ADJ` `νέοσ` | `ADJ` `νέοσ` | `ADJ` `νέοσ` | `ADJ` `νέοσ` | `ADJ` `νέοσ` |  |
| vi-01 | `ένα` | `DET` `ένασ` | `DET` `ένασ` | `DET` `ένασ` | `DET` `ένασ` | `DET` `ένασ` |  |
| vi-01 | `έναν` | `DET` `ένασ` | `DET` `ένασ` | `DET` `ένασ` | `DET` `ένασ` | `DET` `ένασ` |  |
| vi-01 | `του` | `PRON` `αυτόσ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| vi-02 | `Ήρθα` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` |  |
| vi-02 | `πήγα` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `παίγνω` | `VERB` `παίγνω` |  |
| vi-02 | `βγήκα` | `VERB` `βγαίνω` | `VERB` `βγάκω` | `VERB` `βγάκω` | `VERB` `βγαίνω` | `VERB` `βγαίνω` |  |
| vi-02 | `θάλασσα` | `NOUN` `θάλασσα` | `NOUN` `θάλασσα` | `NOUN` `θάλασσα` | `NOUN` `θάλασσα` | `NOUN` `θάλασσα` |  |
| vi-02 | `βράδυ` | `NOUN` `βράδυ` | `NOUN` `βράδυ` | `NOUN` `βράδυ` | `NOUN` `βράδυ` | `NOUN` `βράδυ` |  |
| vi-02 | `φίλους` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` |  |
| vi-02 | `Αθήνα` | `PROPN` `αθήνα` | `PROPN` `αθήνα` | `PROPN` `αθήνα` | `PROPN` `αθήνα` | `PROPN` `αθήνα` |  |
| vi-02 | `2010` | `NUM` `2010` | `NUM` `2010` | `NUM` `2010` | `NUM` `2010` | `NUM` `2010` |  |
| vi-02 | `στη` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| vi-03 | `έφυγε` | `VERB` `φεύγω` | `VERB` `φεύγω` | `VERB` `φεύγω` | `VERB` `φέγω` | `VERB` `φέγω` |  |
| vi-03 | `ήπιε` | `VERB` `πίνω` | `VERB` `θέτω` | `VERB` `θέτω` | `VERB` `πέφτω` | `VERB` `πέφτω` |  |
| vi-03 | `έφαγε` | `VERB` `τρώω` | `VERB` `φάγω` | `VERB` `φάγω` | `VERB` `φάγω` | `VERB` `φάγω` |  |
| vi-03 | `καφέ` | `NOUN` `καφέσ` | `NOUN` `καφέ` | `NOUN` `καφέ` | `NOUN` `καφέσ` | `NOUN` `καφέσ` |  |
| vi-03 | `γλυκό` | `NOUN` `γλυκόσ` | `NOUN` `γλυκόσ` | `NOUN` `γλυκόσ` | `NOUN` `γλυκόσ` | `NOUN` `γλυκόσ` | pending |
| vi-03 | `νωρίς` | `ADV` `νωρίσ` | `ADV` `νωρίσ` | `ADV` `νωρίσ` | `ADV` `νωρίσ` | `ADV` `νωρίσ` |  |
| vi-03 | `Νίκος` | `PROPN` `νίκοσ` | `PROPN` `νίκοσ` | `PROPN` `νίκοσ` | `PROPN` `νίκοσ` | `PROPN` `νίκοσ` |  |
| vi-03 | `Ελένη` | `PROPN` `ελένη` | `PROPN` `ελένη` | `PROPN` `ελένη` | `PROPN` `ελένη` | `PROPN` `ελένη` |  |
| vi-04 | `θα` | `PART` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` |  |
| vi-04 | `γράψω` | `VERB` `γράφω` | `VERB` `γράφω` | `VERB` `γράφω` | `VERB` `γράβω` | `VERB` `γράβω` |  |
| vi-04 | `να` | `PART` `να` | `AUX` `να` | `AUX` `να` | `AUX` `να` | `AUX` `να` |  |
| vi-04 | `μάθει` | `VERB` `μαθαίνω` | `VERB` `μαθβαίνω` | `VERB` `μαθβαίνω` | `VERB` `μαθαίνω` | `VERB` `μαθαίνω` |  |
| vi-04 | `φύγει` | `VERB` `φεύγω` | `VERB` `φύνω` | `VERB` `φύνω` | `VERB` `φεύγω` | `VERB` `φεύγω` |  |
| vi-04 | `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` |  |
| vi-04 | `γιατί` | `SCONJ` `γιατί` | `SCONJ` `γιατί` | `SCONJ` `γιατί` | `SCONJ` `γιατί` | `SCONJ` `γιατί` |  |
| vi-04 | `πριν` | `ADV` `πριν` | `ADV` `πριν` | `ADV` `πριν` | `ADV` `πριν` | `ADV` `πριν` |  |
| vi-05 | `Έχω` | `AUX` `έχω` | `AUX` `έχω` | `AUX` `έχω` | `AUX` `έχω` | `AUX` `έχω` |  |
| vi-05 | `γράψει` | `VERB` `γράφω` | `VERB` `γράω` | `VERB` `γράω` | `VERB` `γράφω` | `VERB` `γράφω` |  |
| vi-05 | `είχα` | `AUX` `έχω` | `AUX` `έχω` | `AUX` `έχω` | `AUX` `έχω` | `AUX` `έχω` |  |
| vi-05 | `διαβάσει` | `VERB` `διαβάζω` | `VERB` `διαβάζω` | `VERB` `διαβάζω` | `VERB` `διαβάζω` | `VERB` `διαβάζω` |  |
| vi-05 | `βιβλία` | `NOUN` `βιβλίο` | `NOUN` `βιβλία` | `NOUN` `βιβλία` | `NOUN` `βιβλία` | `NOUN` `βιβλία` |  |
| vi-05 | `ποίηση` | `NOUN` `ποίηση` | `NOUN` `ποίηση` | `NOUN` `ποίηση` | `NOUN` `ποίηση` | `NOUN` `ποίηση` |  |
| vi-05 | `ποτέ` | `ADV` `ποτέ` | `ADV` `ποτέ` | `ADV` `ποτέ` | `ADV` `ποτέ` | `ADV` `ποτέ` |  |
| vi-05 | `τρία` | `NUM` `τρία` | `NUM` `τρεισ` | `NUM` `τρεισ` | `NUM` `τρεισ` | `NUM` `τρεισ` |  |
| vi-05 | `τριάντα` | `NUM` `τριάντα` | `NUM` `τριάντα` | `NUM` `τριάντα` | `NUM` `τριάντα` | `NUM` `τριάντα` |  |
| vi-06 | `Έλα` | `VERB` `έρχομαι` | `VERB` `έλμομαι` | `VERB` `έλμομαι` | `VERB` `έλω` | `VERB` `έλω` |  |
| vi-06 | `κάτσε` | `VERB` `κάθομαι` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάτω` | `VERB` `κάτω` |  |
| vi-06 | `άκου` | `VERB` `ακούω` | `VERB` `άκου` | `VERB` `άκου` | `VERB` `άκόνω` | `VERB` `άκόνω` |  |
| vi-06 | `πω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέω` | `VERB` `λέω` | pending |
| vi-06 | `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` |  |
| vi-06 | `εδώ` | `ADV` `εδώ` | `ADV` `εδώ` | `ADV` `εδώ` | `ADV` `εδώ` | `ADV` `εδώ` |  |
| vi-06 | `λίγο` | `ADV` `λίγο` | `ADV` `λίγο` | `ADV` `λίγο` | `ADV` `λίγο` | `ADV` `λίγο` |  |
| vi-06 | `σου` | `PRON` `εσύ` | `PRON` `σου` | `PRON` `σου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| vi-07 | `Ανέβηκε` | `VERB` `ανεβαίνω` | `VERB` `ανέρχομαι` | `VERB` `ανέρχομαι` | `VERB` `ανίβω` | `VERB` `ανίβω` |  |
| vi-07 | `μπήκε` | `VERB` `μπαίνω` | `VERB` `μπαίνω` | `VERB` `μπαίνω` | `VERB` `μπαίνω` | `VERB` `μπαίνω` |  |
| vi-07 | `βρήκε` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` |  |
| vi-07 | `πήρε` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` |  |
| vi-07 | `βουνό` | `NOUN` `βουνό` | `NOUN` `βουνό` | `NOUN` `βουνό` | `NOUN` `βουνόσ` | `NOUN` `βουνόσ` |  |
| vi-07 | `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` |  |
| vi-07 | `χρήματα` | `NOUN` `χρήμα` | `NOUN` `χρήμα` | `NOUN` `χρήμα` | `NOUN` `χρήμα` | `NOUN` `χρήμα` |  |
| vi-08 | `αγαπούσε` | `VERB` `αγαπάω` | `VERB` `αγαπούδω` | `VERB` `αγαπούδω` | `VERB` `αγαπώ` | `VERB` `αγαπώ` |  |
| vi-08 | `αγαπά` | `VERB` `αγαπώ` | `VERB` `αγαπώ` | `VERB` `αγαπώ` | `VERB` `αγαπώ` | `VERB` `αγαπώ` | pending |
| vi-08 | `ρώτησε` | `VERB` `ρωτώ` | `VERB` `ρωτώ` | `VERB` `ρωτώ` | `VERB` `ρωτώ` | `VERB` `ρωτώ` | pending |
| vi-08 | `Τον` | `PRON` `αυτόσ` | `PRON` `ο` | `PRON` `ο` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| vi-08 | `τον` | `PRON` `αυτόσ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| vi-08 | `πολύ` | `ADV` `πολύ` | `ADV` `πολύ` | `ADV` `πολύ` | `ADV` `πολύ` | `ADV` `πολύ` |  |
| vi-08 | `αν` | `SCONJ` `αν` | `SCONJ` `αν` | `SCONJ` `αν` | `SCONJ` `αν` | `SCONJ` `αν` |  |
| mp-01 | `έρχεται` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` |  |
| mp-01 | `κάθεται` | `VERB` `κάθομαι` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάθομαι` | `VERB` `κάθομαι` |  |
| mp-01 | `κοιμάται` | `VERB` `κοιμάμαι` | `VERB` `κοιμώ` | `VERB` `κοιμώ` | `VERB` `κοιμάμαι` | `VERB` `κοιμάμαι` |  |
| mp-01 | `καναπέ` | `NOUN` `καναπέσ` | `NOUN` `καναπέσ` | `NOUN` `καναπέσ` | `NOUN` `καναπέ` | `NOUN` `καναπέ` |  |
| mp-01 | `βράδυ` | `NOUN` `βράδυ` | `NOUN` `βράδυ` | `NOUN` `βράδυ` | `NOUN` `βράδυ` | `NOUN` `βράδυ` |  |
| mp-01 | `κάθε` | `DET` `κάθε` | `DET` `κάθε` | `DET` `κάθε` | `DET` `κάθε` | `DET` `κάθε` |  |
| mp-01 | `Άννα` | `PROPN` `άννα` | `PROPN` `άννα` | `PROPN` `άννα` | `PROPN` `άννα` | `PROPN` `άννα` |  |
| mp-02 | `Θυμάμαι` | `VERB` `θυμάμαι` | `VERB` `θυμάμαι` | `VERB` `θυμάμαι` | `VERB` `θυμάμαι` | `VERB` `θυμάμαι` |  |
| mp-02 | `φοβάμαι` | `VERB` `φοβούμαι` | `VERB` `φοβούμαι` | `VERB` `φοβούμαι` | `VERB` `φοβούμαι` | `VERB` `φοβούμαι` | pending |
| mp-02 | `σκέφτομαι` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` |  |
| mp-02 | `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` |  |
| mp-02 | `χωριό` | `NOUN` `χωριό` | `NOUN` `χωριό` | `NOUN` `χωριό` | `NOUN` `χωριόσ` | `NOUN` `χωριόσ` |  |
| mp-02 | `παρελθόν` | `NOUN` `παρελθόν` | `NOUN` `παρελθόν` | `NOUN` `παρελθόν` | `NOUN` `παρελθόν` | `NOUN` `παρελθόν` |  |
| mp-02 | `ακόμα` | `ADV` `ακόμα` | `ADV` `ακόμα` | `ADV` `ακόμα` | `ADV` `ακόμα` | `ADV` `ακόμα` |  |
| mp-03 | `γράφτηκε` | `VERB` `γράφω` | `VERB` `γραφωτώ` | `VERB` `γραφωτώ` | `VERB` `γραφτάκω` | `VERB` `γραφτάκω` |  |
| mp-03 | `μεταφράστηκε` | `VERB` `μεταφράζω` | `VERB` `μεταφράζω` | `VERB` `μεταφράζω` | `VERB` `μεταφράζω` | `VERB` `μεταφράζω` |  |
| mp-03 | `γλώσσες` | `NOUN` `γλώσσα` | `NOUN` `γλώσσα` | `NOUN` `γλώσσα` | `NOUN` `γλώσση` | `NOUN` `γλώσση` |  |
| mp-03 | `βιβλίο` | `NOUN` `βιβλίο` | `NOUN` `βιβλίο` | `NOUN` `βιβλίο` | `NOUN` `βιβλίο` | `NOUN` `βιβλίο` |  |
| mp-03 | `δέκα` | `NUM` `δέκα` | `NUM` `δέκα` | `NUM` `δέκα` | `NUM` `δέκα` | `NUM` `δέκα` |  |
| mp-03 | `1950` | `NUM` `1950` | `NOUN` `1950` | `NOUN` `1950` | `NOUN` `1950` | `NOUN` `1950` |  |
| mp-03 | `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| mp-04 | `πλύθηκα` | `VERB` `πλένω` | `VERB` `πλύω` | `VERB` `πλύω` | `VERB` `πλαθαίνω` | `VERB` `πλαθαίνω` |  |
| mp-04 | `ντύθηκα` | `VERB` `ντύνω` | `VERB` `ντύω` | `VERB` `ντύω` | `VERB` `ντυθαμαι` | `VERB` `ντυθαμαι` |  |
| mp-04 | `χτενίστηκα` | `VERB` `χτενίζω` | `VERB` `χτενιστώ` | `VERB` `χτενιστώ` | `VERB` `χτενιστάζω` | `VERB` `χτενιστάζω` |  |
| mp-04 | `καθρέφτη` | `NOUN` `καθρέφτησ` | `NOUN` `καθρέφτη` | `NOUN` `καθρέφτη` | `NOUN` `καθρέφτη` | `NOUN` `καθρέφτη` |  |
| mp-04 | `γρήγορα` | `ADV` `γρήγορα` | `ADV` `γρήγορα` | `ADV` `γρήγορα` | `ADV` `γρήγορα` | `ADV` `γρήγορα` |  |
| mp-04 | `μπροστά` | `ADV` `μπροστά` | `ADV` `μπροστά` | `ADV` `μπροστά` | `ADV` `μπροστά` | `ADV` `μπροστά` |  |
| mp-05 | `βρίσκεται` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | pending |
| mp-05 | `βρήκα` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` |  |
| mp-05 | `χαμένο` | `VERB` `χαμένοσ` | `VERB` `χαμένοσ` | `VERB` `χαμένοσ` | `VERB` `χαμένοσ` | `VERB` `χαμένοσ` | pending |
| mp-05 | `ξενοδοχείο` | `NOUN` `ξενοδοχείο` | `NOUN` `ξενοδοχείο` | `NOUN` `ξενοδοχείο` | `NOUN` `ξενοδοχείο` | `NOUN` `ξενοδοχείο` |  |
| mp-05 | `λιμάνι` | `NOUN` `λιμάνι` | `NOUN` `λιμάνι` | `PUNCT` `λιμάνι` | `NOUN` `λιμάνι` | `PUNCT` `λιμάνι` |  |
| mp-05 | `διαβατήριο` | `NOUN` `διαβατήριο` | `NOUN` `διαβατήριο` | `NOUN` `διαβατήριο` | `NOUN` `διαβατήριο` | `NOUN` `διαβατήριο` |  |
| mp-05 | `κοντά` | `ADV` `κοντά` | `ADV` `κοντά` | `ADV` `κοντά` | `ADV` `κοντά` | `ADV` `κοντά` |  |
| mp-05 | `εκεί` | `ADV` `εκεί` | `ADV` `εκεί` | `ADV` `εκεί` | `ADV` `εκεί` | `ADV` `εκεί` |  |
| mp-06 | `Φαίνεσαι` | `VERB` `φαίνομαι` | `AUX` `φαίνεσαι` | `AUX` `φαίνεσαι` | `AUX` `φαίνω` | `AUX` `φαίνω` |  |
| mp-06 | `έγινε` | `VERB` `γίνομαι` | `VERB` `γίνομαι` | `VERB` `γίνομαι` | `VERB` `γίνομαι` | `VERB` `γίνομαι` |  |
| mp-06 | `κουρασμένος` | `VERB` `κουράζω` | `VERB` `κουράζω` | `ADJ` `κουράσμενοσ` | `VERB` `κουρασμένοσ` | `ADJ` `κουρασμένοσ` | pending |
| mp-06 | `κάτι` | `PRON` `κάτι` | `PRON` `κάτι` | `PRON` `κάτι` | `PRON` `κάτι` | `PRON` `κάτι` |  |
| mp-06 | `Χαίρομαι` | `VERB` `χαίρω` | `VERB` `χαίρω` | `VERB` `χαίρω` | `VERB` `χαίρω` | `VERB` `χαίρω` | pending |
| mp-06 | `ήρθες` | `VERB` `έρχομαι` | `VERB` `γίνομαι` | `VERB` `γίνομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` |  |
| mp-06 | `που` | `SCONJ` `που` | `SCONJ` `που` | `ADV` `που` | `SCONJ` `που` | `ADV` `όπου` |  |
| mp-07 | `Χάθηκα` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `χαθαίνω` | `VERB` `χαθαίνω` | pending |
| mp-07 | `έχασα` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `έχω` | `VERB` `έχω` |  |
| mp-07 | `λυπάμαι` | `VERB` `λυπούμαι` | `VERB` `λυπούμαι` | `VERB` `λυπούμαι` | `VERB` `λυπώ` | `VERB` `λυπώ` | pending |
| mp-07 | `άργησα` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` |  |
| mp-07 | `στενά` | `ADJ` `στενόσ` | `ADJ` `στενόσ` | `NOUN` `στενόσ` | `ADJ` `στενόσ` | `NOUN` `στενά` | pending |
| mp-07 | `Πλάκας` | `PROPN` `πλάκα` | `PROPN` `πλάκα` | `PROPN` `πλάκα` | `PROPN` `πλάκασ` | `PROPN` `πλάκασ` |  |
| mp-07 | `λεωφορείο` | `NOUN` `λεωφορείο` | `NOUN` `λεωφορείο` | `NOUN` `λεωφορείο` | `NOUN` `λεωφορείο` | `NOUN` `λεωφορείο` |  |
| mp-07 | `πολύ` | `ADV` `πολύ` | `ADV` `πολύ` | `ADV` `πολύ` | `ADV` `πολύ` | `ADV` `πολύ` |  |
| mp-08 | `εργάζεται` | `VERB` `εργάζομαι` | `VERB` `εργάζομαι` | `VERB` `εργάζομαι` | `VERB` `εργάζω` | `VERB` `εργάζω` |  |
| mp-08 | `παντρεύτηκε` | `VERB` `παντρεύομαι` | `VERB` `παντρέπω` | `VERB` `παντρέπω` | `VERB` `παντρεύω` | `VERB` `παντρεύω` | pending |
| mp-08 | `χτίστηκε` | `VERB` `χτίζω` | `VERB` `χτίζω` | `VERB` `χτίζω` | `VERB` `χτι` | `VERB` `χτι` |  |
| mp-08 | `τράπεζα` | `NOUN` `τράπεζα` | `NOUN` `τράπεζα` | `NOUN` `τράπεζα` | `NOUN` `τράπεζα` | `NOUN` `τράπεζα` |  |
| mp-08 | `πέρσι` | `ADV` `πέρυσι` | `ADP` `πέρσι` | `SCONJ` `πέρσι` | `ADP` `πέρσι` | `SCONJ` `πέρσι` | pending |
| mp-08 | `παππού` | `NOUN` `παππούσ` | `NOUN` `παππό` | `NOUN` `παππό` | `NOUN` `παππόσ` | `NOUN` `παππόσ` |  |
| mp-08 | `τους` | `PRON` `αυτόσ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| mp-08 | `Μαρία` | `PROPN` `μαρία` | `PROPN` `μαρία` | `PROPN` `μαρία` | `PROPN` `μαρία` | `PROPN` `μαρία` |  |
| pt-01 | `κλειστή` | `ADJ` `κλειστόσ` | `ADJ` `κλειστόσ` | `ADJ` `κλειστόσ` | `ADJ` `κλειστόσ` | `ADJ` `κλειστόσ` |  |
| pt-01 | `ανοιχτό` | `ADJ` `ανοιχτόσ` | `ADJ` `ανοιχτόσ` | `ADJ` `ανοιχτόσ` | `ADJ` `ανοιχτόσ` | `ADJ` `ανοιχτόσ` |  |
| pt-01 | `ήταν` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` |  |
| pt-01 | `έμεινε` | `VERB` `μένω` | `VERB` `μένω` | `VERB` `μένω` | `VERB` `μένω` | `VERB` `μένω` |  |
| pt-01 | `πόρτα` | `NOUN` `πόρτα` | `NOUN` `πόρτα` | `NOUN` `πόρτα` | `NOUN` `πόρτα` | `NOUN` `πόρτα` |  |
| pt-01 | `παράθυρο` | `NOUN` `παράθυρο` | `NOUN` `παράθυρο` | `NOUN` `παράθυρο` | `NOUN` `παράθυρο` | `NOUN` `παράθυρο` |  |
| pt-01 | `νύχτα` | `NOUN` `νύχτα` | `NOUN` `νύχτα` | `NOUN` `νύχτα` | `NOUN` `νύχτα` | `NOUN` `νύχτα` |  |
| pt-02 | `κουρασμένος` | `VERB` `κουράζω` | `VERB` `κουράζω` | `ADJ` `κουράσμενοσ` | `VERB` `κουρασμένοσ` | `ADJ` `κουρασμένοσ` | pending |
| pt-02 | `γραμμένο` | `VERB` `γράφω` | `VERB` `γραμμένω` | `VERB` `γραμμένω` | `VERB` `γραμμένοσ` | `VERB` `γραμμένοσ` | pending |
| pt-02 | `Ήμουν` | `AUX` `είμαι` | `VERB` `έμω` | `AUX` `έμω` | `VERB` `έμω` | `AUX` `είμαι` |  |
| pt-02 | `διάβασα` | `VERB` `διαβάζω` | `VERB` `διαβάζω` | `VERB` `διαβάζω` | `VERB` `διάνω` | `VERB` `διάνω` |  |
| pt-02 | `ποιητή` | `NOUN` `ποιητήσ` | `NOUN` `ποιητήσ` | `NOUN` `ποιητήσ` | `NOUN` `ποιητό` | `NOUN` `ποιητό` |  |
| pt-03 | `αγαπημένη` | `ADJ` `αγαπημένοσ` | `VERB` `αγαπημένομαι` | `ADJ` `αγαπημένοσ` | `VERB` `αγαπημένοσ` | `ADJ` `αγαπημένοσ` | pending |
| pt-03 | `παντρεμένη` | `ADJ` `παντρεμένοσ` | `VERB` `παντρέω` | `VERB` `παντρέω` | `VERB` `παντρεμένοσ` | `VERB` `παντρεμένοσ` | pending |
| pt-03 | `μορφωμένο` | `VERB` `μορφώνω` | `VERB` `μορφώνω` | `VERB` `μορφώνω` | `VERB` `μορφωμένοσ` | `VERB` `μορφωμένοσ` |  |
| pt-03 | `θεία` | `NOUN` `θεία` | `NOUN` `θεία` | `NOUN` `θεία` | `NOUN` `θεία` | `NOUN` `θεία` |  |
| pt-03 | `άνθρωπο` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` |  |
| pt-03 | `μου` | `PRON` `εγώ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| pt-04 | `Περπατώντας` | `VERB` `περπατώ` | `VERB` `περπατώ` | `VERB` `περπατώ` | `VERB` `περπατώντασ` | `VERB` `περπατώντασ` | pending |
| pt-04 | `τραγουδώντας` | `VERB` `τραγουδώ` | `VERB` `τραγουδώ` | `VERB` `τραγουδώ` | `VERB` `τραγουδώντασ` | `VERB` `τραγουδώντασ` | pending |
| pt-04 | `σκεφτόταν` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` | `VERB` `σκέφτομαι` |  |
| pt-04 | `παραλία` | `NOUN` `παραλία` | `NOUN` `παραλία` | `NOUN` `παραλία` | `NOUN` `παραλία` | `NOUN` `παραλία` |  |
| pt-04 | `παιδιά` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` |  |
| pt-04 | `σιγανά` | `ADV` `σιγανά` | `ADV` `σιγανά` | `ADV` `σιγανά` | `ADV` `σιγανά` | `ADV` `σιγανά` |  |
| pt-05 | `ενδιαφερόμενοι` | `NOUN` `ενδιαφερόμενοσ` | `NOUN` `ενδιαφέρομενοσ` | `ADJ` `ενδιαφερόμενοσ` | `NOUN` `ενδιαφερόμενοσ` | `ADJ` `ενδιαφερόμενοσ` | pending |
| pt-05 | `τρέχοντος` | `ADJ` `τρέχων` | `ADJ` `τρέχων` | `ADJ` `τρέχων` | `ADJ` `τρέχοντοσ` | `ADJ` `τρέχοντοσ` |  |
| pt-05 | `ισχύοντες` | `ADJ` `ισχύων` | `ADJ` `ισχύων` | `ADJ` `ισχύων` | `ADJ` `ισχύοντησ` | `ADJ` `ισχύοντησ` |  |
| pt-05 | `πρέπει` | `VERB` `πρέπει` | `VERB` `πρέπει` | `VERB` `πρέπει` | `VERB` `πρέπει` | `VERB` `πρέπει` |  |
| pt-05 | `υποβάλουν` | `VERB` `υποβάλλω` | `VERB` `υποβάλλω` | `VERB` `υποβάλλω` | `VERB` `υποβάλω` | `VERB` `υποβάλω` |  |
| pt-05 | `αίτηση` | `NOUN` `αίτηση` | `NOUN` `αίτηση` | `NOUN` `αίτηση` | `NOUN` `αίτηση` | `NOUN` `αίτηση` |  |
| pt-05 | `τέλος` | `NOUN` `τέλοσ` | `NOUN` `τέλοσ` | `NOUN` `τέλοσ` | `NOUN` `τέλοσ` | `NOUN` `τέλοσ` |  |
| pt-05 | `μήνα` | `NOUN` `μήνασ` | `NOUN` `μήνασ` | `NOUN` `μήνασ` | `NOUN` `μήνα` | `NOUN` `μήνα` |  |
| pt-05 | `κανόνες` | `NOUN` `κανόνασ` | `NOUN` `κανόνασ` | `NOUN` `κανόνασ` | `NOUN` `κανόνασ` | `NOUN` `κανόνασ` |  |
| pt-05 | `μέχρι` | `ADP` `μέχρι` | `ADP` `μέχρι` | `ADP` `μέχρι` | `ADP` `μέχρι` | `ADP` `μέχρι` |  |
| pt-06 | `υπάρχουσα` | `ADJ` `υπάρχων` | `ADJ` `υπάρχων` | `ADJ` `υπάρχων` | `ADJ` `υπάρχοσ` | `ADJ` `υπάρχοσ` |  |
| pt-06 | `κατάσταση` | `NOUN` `κατάσταση` | `NOUN` `κατάσταση` | `NOUN` `κατάσταση` | `NOUN` `κατάσταση` | `NOUN` `κατάσταση` |  |
| pt-06 | `ικανοποιεί` | `VERB` `ικανοποιώ` | `VERB` `ικανοποιώ` | `VERB` `ικανοποιώ` | `VERB` `ικανοποιώ` | `VERB` `ικανοποιώ` |  |
| pt-06 | `κανέναν` | `PRON` `κανένασ` | `PRON` `κανένασ` | `PRON` `κανένασ` | `PRON` `κανένασ` | `PRON` `κανένασ` |  |
| pt-06 | `μέλλον` | `NOUN` `μέλλον` | `NOUN` `μέλλον` | `NOUN` `μέλλον` | `NOUN` `μέλλον` | `NOUN` `μέλλον` |  |
| pt-06 | `φαίνεται` | `VERB` `φαίνομαι` | `VERB` `φαίνομαι` | `VERB` `φαίνομαι` | `VERB` `φαίνομαι` | `VERB` `φαίνομαι` |  |
| pt-06 | `αβέβαιο` | `ADJ` `αβέβαιοσ` | `ADJ` `αβέβαιοσ` | `ADJ` `αβέβαιοσ` | `ADJ` `αβέβαιοσ` | `ADJ` `αβέβαιοσ` |  |
| na-01 | `άνθρωποι` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` |  |
| na-01 | `ανθρώπων` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` | `NOUN` `άνθρωποσ` |  |
| na-01 | `πόλης` | `NOUN` `πόλη` | `NOUN` `πόλη` | `NOUN` `πόλη` | `NOUN` `πόλοσ` | `NOUN` `πόλοσ` |  |
| na-01 | `μιλούν` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | pending |
| na-01 | `ζωή` | `NOUN` `ζωή` | `NOUN` `ζωή` | `NOUN` `ζωή` | `NOUN` `ζωή` | `NOUN` `ζωή` |  |
| na-01 | `χωριά` | `NOUN` `χωριό` | `NOUN` `χωριό` | `NOUN` `χωριό` | `NOUN` `χωριά` | `NOUN` `χωριά` |  |
| na-01 | `συχνά` | `ADV` `συχνά` | `ADV` `συχνά` | `ADV` `συχνά` | `ADV` `συχνά` | `ADV` `συχνά` |  |
| na-01 | `των` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| na-01 | `για` | `ADP` `για` | `ADP` `για` | `ADP` `για` | `ADP` `για` | `ADP` `για` |  |
| na-02 | `γυναίκες` | `NOUN` `γυναίκα` | `NOUN` `γυναίκα` | `NOUN` `γυναίκα` | `NOUN` `γυναίκα` | `NOUN` `γυναίκα` |  |
| na-02 | `κρέατα` | `NOUN` `κρέασ` | `NOUN` `κρέατα` | `NOUN` `κρέατα` | `NOUN` `κρέατα` | `NOUN` `κρέατα` |  |
| na-02 | `ψάρια` | `NOUN` `ψάρι` | `NOUN` `ψάρι` | `NOUN` `ψάρι` | `NOUN` `ψάρι` | `NOUN` `ψάρι` |  |
| na-02 | `παιδιά` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` |  |
| na-02 | `γειτονιάς` | `NOUN` `γειτονιά` | `NOUN` `γειτονιά` | `NOUN` `γειτονιά` | `NOUN` `γειτονιά` | `NOUN` `γειτονιά` |  |
| na-02 | `αγόρασαν` | `VERB` `αγοράζω` | `VERB` `αγοράζω` | `VERB` `αγοράζω` | `VERB` `αγοράζω` | `VERB` `αγοράζω` |  |
| na-03 | `πόλεως` | `NOUN` `πόλη` | `NOUN` `πόλη` | `NOUN` `πόλη` | `NOUN` `πόλεωσ` | `NOUN` `πόλεωσ` |  |
| na-03 | `έθνους` | `NOUN` `έθνοσ` | `NOUN` `έθνοσ` | `NOUN` `έθνοσ` | `NOUN` `έθνοσ` | `NOUN` `έθνοσ` |  |
| na-03 | `δικαιώματα` | `NOUN` `δικαίωμα` | `NOUN` `δικαίωμα` | `NOUN` `δικαίωμα` | `NOUN` `δικαιώμα` | `NOUN` `δικαιώμα` |  |
| na-03 | `γυναικών` | `NOUN` `γυναίκα` | `NOUN` `γυναίκα` | `NOUN` `γυναίκα` | `NOUN` `γυναικάν` | `NOUN` `γυναικάν` |  |
| na-03 | `δήμαρχος` | `NOUN` `δήμαρχοσ` | `NOUN` `δήμαρχοσ` | `NOUN` `δήμαρχοσ` | `NOUN` `δήμαρχοσ` | `NOUN` `δήμαρχοσ` |  |
| na-03 | `ιστορία` | `NOUN` `ιστορία` | `NOUN` `ιστορία` | `NOUN` `ιστορία` | `NOUN` `ιστορία` | `NOUN` `ιστορία` |  |
| na-03 | `μίλησε` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | pending |
| na-04 | `μεγαλύτερο` | `ADJ` `μεγάλοσ` | `ADJ` `μεγάλοσ` | `ADJ` `μεγάλοσ` | `ADJ` `μεγάλοσ` | `ADJ` `μεγάλοσ` |  |
| na-04 | `καλύτερο` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` |  |
| na-04 | `χειρότερος` | `ADJ` `κακόσ` | `ADJ` `κακόσ` | `ADJ` `κακόσ` | `ADJ` `κακόσ` | `ADJ` `κακόσ` |  |
| na-04 | `παλιό` | `ADJ` `παλιόσ` | `ADJ` `παλιόσ` | `ADJ` `παλιόσ` | `ADJ` `παλέόσ` | `ADJ` `παλέόσ` |  |
| na-04 | `νέο` | `ADJ` `νέοσ` | `ADJ` `νέοσ` | `ADJ` `νέοσ` | `ADJ` `νέο` | `ADJ` `νέο` |  |
| na-04 | `κήπος` | `NOUN` `κήποσ` | `NOUN` `κήποσ` | `NOUN` `κήποσ` | `NOUN` `κήποσ` | `NOUN` `κήποσ` |  |
| na-04 | `από` | `ADP` `από` | `ADP` `από` | `ADP` `από` | `ADP` `από` | `ADP` `από` |  |
| na-05 | `κοριτσάκι` | `NOUN` `κοριτσάκι` | `NOUN` `κοριτσάκι` | `NOUN` `κοριτσάκι` | `NOUN` `κοριτσάκι` | `NOUN` `κοριτσάκι` |  |
| na-05 | `γατάκι` | `NOUN` `γατάκι` | `NOUN` `γατάκι` | `NOUN` `γατάκι` | `NOUN` `γατάκι` | `NOUN` `γατάκι` |  |
| na-05 | `σπιτάκι` | `NOUN` `σπιτάκι` | `NOUN` `σπιτάκι` | `NOUN` `σπιτάκι` | `NOUN` `σπίτακι` | `NOUN` `σπίτακι` |  |
| na-05 | `έπαιζε` | `VERB` `παίζω` | `VERB` `παίζω` | `VERB` `παίζω` | `VERB` `παίζω` | `VERB` `παίζω` |  |
| na-05 | `γιαγιάς` | `NOUN` `γιαγιά` | `NOUN` `γιαγία` | `NOUN` `γιαγία` | `NOUN` `γιαγιάσ` | `NOUN` `γιαγιάσ` |  |
| na-06 | `πλούσιοι` | `ADJ` `πλούσιοσ` | `ADJ` `πλούσιοσ` | `NOUN` `πλούσιο` | `ADJ` `πλούσ` | `NOUN` `πλού` | pending |
| na-06 | `φτωχούς` | `NOUN` `φτωχόσ` | `NOUN` `φτωχόσ` | `NOUN` `φτωχόσ` | `NOUN` `φτώχοσ` | `NOUN` `φτώχοσ` |  |
| na-06 | `καλό` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | pending |
| na-06 | `καταλαβαίνουν` | `VERB` `καταλαβαίνω` | `VERB` `καταλαβαίνω` | `VERB` `καταλαβαίνω` | `VERB` `καταλαβαίνω` | `VERB` `καταλαβαίνω` |  |
| na-06 | `προσπαθούν` | `VERB` `προσπαθώ` | `VERB` `προσπαθώ` | `VERB` `προσπαθώ` | `VERB` `προσπαθώ` | `VERB` `προσπαθώ` |  |
| na-06 | `πάντα` | `ADV` `πάντα` | `ADV` `πάντα` | `ADV` `πάντα` | `ADV` `πάντα` | `ADV` `πάντα` |  |
| na-06 | `κάποιοι` | `PRON` `κάποιοσ` | `PRON` `κάποιοσ` | `PRON` `κάποιοσ` | `PRON` `κάποιοσ` | `PRON` `κάποιοσ` |  |
| na-06 | `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` |  |
| na-07 | `είσοδος` | `NOUN` `είσοδοσ` | `NOUN` `είσοδοσ` | `NOUN` `είσοδοσ` | `NOUN` `είσοδοσ` | `NOUN` `είσοδοσ` |  |
| na-07 | `οδό` | `NOUN` `οδόσ` | `NOUN` `οδόσ` | `NOUN` `οδόσ` | `NOUN` `οδόσ` | `NOUN` `οδόσ` |  |
| na-07 | `έξοδος` | `NOUN` `έξοδοσ` | `NOUN` `έξοδοσ` | `NOUN` `έξοδοσ` | `NOUN` `έξοδοσ` | `NOUN` `έξοδοσ` |  |
| na-07 | `Πατησίων` | `PROPN` `πατησίων` | `PROPN` `πατήσι` | `PROPN` `πατήσι` | `PROPN` `πατησίων` | `PROPN` `πατησίων` |  |
| na-07 | `σχολείου` | `NOUN` `σχολείο` | `NOUN` `σχολείο` | `NOUN` `σχολείο` | `NOUN` `σχολείο` | `NOUN` `σχολείο` |  |
| na-07 | `μέρος` | `NOUN` `μέροσ` | `NOUN` `μέροσ` | `NOUN` `μέροσ` | `NOUN` `μέροσ` | `NOUN` `μέροσ` |  |
| na-07 | `πίσω` | `ADV` `πίσω` | `ADJ` `πίσω` | `ADJ` `πίσω` | `ADJ` `πίσω` | `ADJ` `πίσω` |  |
| na-08 | `προβλήματα` | `NOUN` `πρόβλημα` | `NOUN` `πρόβλημα` | `NOUN` `πρόβλημα` | `NOUN` `προβλήμα` | `NOUN` `προβλήμα` |  |
| na-08 | `κράτους` | `NOUN` `κράτοσ` | `NOUN` `κράτοσ` | `NOUN` `κράτοσ` | `NOUN` `κράτοσ` | `NOUN` `κράτοσ` |  |
| na-08 | `λύνονται` | `VERB` `λύνω` | `VERB` `λύνω` | `VERB` `λύνω` | `VERB` `λύνω` | `VERB` `λύνω` |  |
| na-08 | `χρήματα` | `NOUN` `χρήμα` | `NOUN` `χρήμα` | `NOUN` `χρήμα` | `NOUN` `χρήμα` | `NOUN` `χρήμα` |  |
| na-08 | `λόγια` | `NOUN` `λόγοσ` | `NOUN` `λόγοσ` | `NOUN` `λόγοσ` | `NOUN` `λόγια` | `NOUN` `λόγια` |  |
| na-08 | `όχι` | `PART` `όχι` | `PART` `όχι` | `PART` `όχι` | `PART` `όχι` | `PART` `όχι` |  |
| ct-01 | `στο` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| ct-01 | `στη` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| ct-01 | `στην` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| ct-01 | `στον` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| ct-01 | `Πήγαμε` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` |  |
| ct-01 | `θέατρο` | `NOUN` `θέατρο` | `NOUN` `θέατρο` | `NOUN` `θέατρο` | `NOUN` `θέατρο` | `NOUN` `θέατρο` |  |
| ct-01 | `συναυλία` | `NOUN` `συναυλία` | `NOUN` `συναυλία` | `NOUN` `συναυλία` | `NOUN` `συναυλία` | `NOUN` `συναυλία` |  |
| ct-01 | `παραλία` | `NOUN` `παραλία` | `NOUN` `παραλία` | `NOUN` `παραλία` | `NOUN` `παραλία` | `NOUN` `παραλία` |  |
| ct-01 | `κινηματογράφο` | `NOUN` `κινηματογράφοσ` | `NOUN` `κινηματογράφοσ` | `NOUN` `κινηματογράφοσ` | `NOUN` `κινηματογράφο` | `NOUN` `κινηματογράφο` |  |
| ct-02 | `Στους` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| ct-02 | `στα` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| ct-02 | `στις` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| ct-02 | `δρόμους` | `NOUN` `δρόμοσ` | `NOUN` `δρόμοσ` | `NOUN` `δρόμοσ` | `NOUN` `δρόμοσ` | `NOUN` `δρόμοσ` |  |
| ct-02 | `μαγαζιά` | `NOUN` `μαγαζί` | `NOUN` `μαγαζία` | `NOUN` `μαγαζία` | `NOUN` `μαγαζιά` | `NOUN` `μαγαζιά` |  |
| ct-02 | `πλατείες` | `NOUN` `πλατεία` | `NOUN` `πλατεία` | `NOUN` `πλατεία` | `NOUN` `πλατεία` | `NOUN` `πλατεία` |  |
| ct-02 | `υπήρχε` | `VERB` `υπάρχω` | `VERB` `υπάρχω` | `VERB` `υπάρχω` | `VERB` `υπάρχω` | `VERB` `υπάρχω` |  |
| ct-02 | `κανείς` | `PRON` `κανείσ` | `PRON` `κανένασ` | `PRON` `κανένασ` | `PRON` `κανένασ` | `PRON` `κανένασ` |  |
| ct-02 | `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` |  |
| ct-03 | `Σ'` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `εγώ` | `ADP` `εγώ` |  |
| ct-03 | `απ'` | `ADP` `από` | `ADP` `από` | `ADP` `από` | `ADP` `από` | `ADP` `από` |  |
| ct-03 | `κι` | `CCONJ` `και` | `CCONJ` `και` | `CCONJ` `και` | `CCONJ` `και` | `CCONJ` `και` |  |
| ct-03 | `αυτό` | `DET` `αυτόσ` | `DET` `αυτόσ` | `DET` `αυτόσ` | `DET` `αυτόσ` | `DET` `αυτόσ` |  |
| ct-03 | `μεγάλωσα` | `VERB` `μεγαλώνω` | `VERB` `μεγαλώνω` | `VERB` `μεγαλώνω` | `VERB` `μεγαλώνω` | `VERB` `μεγαλώνω` |  |
| ct-03 | `έβλεπα` | `VERB` `βλέπω` | `VERB` `βλέπω` | `VERB` `βλέπω` | `VERB` `βλέπω` | `VERB` `βλέπω` |  |
| ct-03 | `παράθυρο` | `NOUN` `παράθυρο` | `NOUN` `παράθυρο` | `NOUN` `παράθυρο` | `NOUN` `παράθυρο` | `NOUN` `παράθυρο` |  |
| ct-03 | `θάλασσα` | `NOUN` `θάλασσα` | `NOUN` `θάλασσα` | `NOUN` `θάλασσα` | `NOUN` `θάλασσα` | `NOUN` `θάλασσα` |  |
| ct-04 | `Μ'` | `PRON` `εγώ` | `PRON` `μ'` | `ADV` `μ'` | `PRON` `εγώ` | `ADV` `με` |  |
| ct-04 | `μ’` | `PRON` `εγώ` | `ADV` `μα` | `ADV` `μα` | `ADV` `μ’` | `ADV` `μ’` |  |
| ct-04 | `αρέσει` | `VERB` `αρέσω` | `VERB` `αρασαίνω` | `VERB` `αρασαίνω` | `VERB` `αρέσω` | `VERB` `αρέσω` |  |
| ct-04 | `αρέσουν` | `VERB` `αρέσω` | `VERB` `αρέρω` | `VERB` `αρέρω` | `VERB` `αρέσω` | `VERB` `αρέσω` |  |
| ct-04 | `δε` | `PART` `δεν` | `ADV` `δε` | `PART` `δε` | `ADV` `δεν` | `PART` `δεν` |  |
| ct-04 | `μουσική` | `NOUN` `μουσική` | `ADJ` `μουσικόσ` | `NOUN` `μουσική` | `ADJ` `μουσικόσ` | `NOUN` `μουσική` |  |
| ct-04 | `τραγούδια` | `NOUN` `τραγούδι` | `NOUN` `τραγούδια` | `NOUN` `τραγούδια` | `NOUN` `τραγούδι` | `NOUN` `τραγούδι` |  |
| ct-05 | `'ρθω` | `VERB` `έρχομαι` | `VERB` `'ρθω` | `VERB` `'ρθω` | `VERB` `έρχομαι` | `VERB` `έρχομαι` |  |
| ct-05 | `'θελα` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` |  |
| ct-05 | `Θα` | `PART` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` |  |
| ct-05 | `μα` | `CCONJ` `μα` | `CCONJ` `μα` | `ADV` `μα` | `CCONJ` `μα` | `ADV` `μα` |  |
| ct-05 | `ξέρω` | `VERB` `ξέρω` | `VERB` `ξέρω` | `VERB` `ξέρω` | `VERB` `ξέρω` | `VERB` `ξέρω` |  |
| ct-05 | `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` |  |
| ct-05 | `ανοίγει` | `VERB` `ανοίγω` | `VERB` `ανοίγω` | `VERB` `ανοίγω` | `VERB` `ανοίγω` | `VERB` `ανοίγω` |  |
| ct-05 | `μουσείο` | `NOUN` `μουσείο` | `NOUN` `μουσείο` | `NOUN` `μουσείο` | `NOUN` `μουσείο` | `NOUN` `μουσείο` |  |
| ct-06 | `Τ'` | `DET` `ο` | `DET` `ο` | `NUM` `τ'` | `DET` `ο` | `NUM` `τε` |  |
| ct-06 | `αυτιά` | `NOUN` `αυτί` | `NOUN` `αυτί` | `NOUN` `αυτί` | `NOUN` `αυτί` | `NOUN` `αυτί` |  |
| ct-06 | `γι'` | `ADP` `για` | `ADP` `για` | `ADP` `για` | `ADP` `για` | `ADP` `για` |  |
| ct-06 | `πονούσαν` | `VERB` `πονώ` | `VERB` `πονώ` | `VERB` `πονώ` | `VERB` `πονούω` | `VERB` `πονούω` | pending |
| ct-06 | `παιδιού` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` |  |
| ct-06 | `γιατρό` | `NOUN` `γιατρόσ` | `NOUN` `γιατρόσ` | `NOUN` `γιατρόσ` | `NOUN` `γιατρό` | `NOUN` `γιατρό` |  |
| ct-06 | `πήγε` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` |  |
| ct-07 | `τον` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| ct-07 | `τη` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| ct-07 | `την` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| ct-07 | `το` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| ct-07 | `τους` | `PRON` `αυτόσ` | `PRON` `μου` | `PRON` `μου` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| ct-07 | `πατέρα` | `NOUN` `πατέρασ` | `NOUN` `πατέρα` | `NOUN` `πατέρα` | `NOUN` `πατέρα` | `NOUN` `πατέρα` |  |
| ct-07 | `κόρη` | `NOUN` `κόρη` | `NOUN` `κόρη` | `NOUN` `κόρη` | `NOUN` `κόρη` | `NOUN` `κόρη` |  |
| ct-07 | `φίλο` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` | `NOUN` `φίλοσ` |  |
| fw-01 | `Ας` | `PART` `ασ` | `AUX` `ασ` | `AUX` `ασ` | `AUX` `ασ` | `AUX` `ασ` |  |
| fw-01 | `να` | `PART` `να` | `AUX` `να` | `AUX` `να` | `AUX` `να` | `AUX` `να` |  |
| fw-01 | `μην` | `PART` `μην` | `PART` `μην` | `PART` `μην` | `PART` `μην` | `PART` `μην` |  |
| fw-01 | `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` |  |
| fw-01 | `φύγουμε` | `VERB` `φεύγω` | `VERB` `φύγω` | `VERB` `φύγω` | `VERB` `φεύγω` | `VERB` `φεύγω` |  |
| fw-01 | `αργήσουμε` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργάζω` | `VERB` `αργάζω` |  |
| fw-01 | `περιμένουν` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` |  |
| fw-01 | `τώρα` | `ADV` `τώρα` | `ADV` `τώρα` | `ADV` `τώρα` | `ADV` `τώρα` | `ADV` `τώρα` |  |
| fw-02 | `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` | `SCONJ` `ότι` |  |
| fw-02 | `ό,τι` | `PRON` `ό,τι` | `PRON` `ό,τι` | `PRON` `ό,τι` | `PRON` `ό,τι` | `PRON` `ό,τι` |  |
| fw-02 | `κάνει` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` |  |
| fw-02 | `μπορεί` | `VERB` `μπορώ` | `VERB` `μπορώ` | `VERB` `μπορώ` | `VERB` `μπορώ` | `VERB` `μπορώ` |  |
| fw-02 | `βοηθήσει` | `VERB` `βοηθώ` | `VERB` `βοηθώ` | `VERB` `βοηθώ` | `VERB` `βοηθώ` | `VERB` `βοηθώ` | pending |
| fw-02 | `θα` | `PART` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` |  |
| fw-03 | `Πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` |  |
| fw-03 | `που` | `PRON` `που` | `PRON` `που` | `PRON` `που` | `PRON` `που` | `PRON` `που` |  |
| fw-03 | `έδωσες` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` |  |
| fw-03 | `πώς` | `ADV` `πώσ` | `ADV` `πώσ` | `ADV` `πώσ` | `ADV` `πώσ` | `ADV` `πώσ` |  |
| fw-03 | `πως` | `SCONJ` `πωσ` | `SCONJ` `πωσ` | `SCONJ` `πωσ` | `SCONJ` `πωσ` | `SCONJ` `πωσ` |  |
| fw-03 | `έχασα` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `έχω` | `VERB` `έχω` |  |
| fw-03 | `άφησα` | `VERB` `αφήνω` | `VERB` `άφω` | `VERB` `άφω` | `VERB` `αφήνω` | `VERB` `αφήνω` |  |
| fw-03 | `νομίζω` | `VERB` `νομίζω` | `VERB` `νομίζω` | `VERB` `νομίζω` | `VERB` `νομίζω` | `VERB` `νομίζω` |  |
| fw-03 | `τρένο` | `NOUN` `τρένο` | `NOUN` `τρένο` | `NOUN` `τρένο` | `NOUN` `τρένο` | `NOUN` `τρένο` |  |
| fw-04 | `και` | `CCONJ` `και` | `CCONJ` `και` | `CCONJ` `και` | `CCONJ` `και` | `CCONJ` `και` |  |
| fw-04 | `όμως` | `CCONJ` `όμωσ` | `CCONJ` `όμωσ` | `CCONJ` `όμωσ` | `CCONJ` `όμωσ` | `CCONJ` `όμωσ` |  |
| fw-04 | `μα` | `CCONJ` `μα` | `ADV` `μα` | `ADV` `μα` | `ADV` `μα` | `ADV` `μα` |  |
| fw-04 | `Ήθελε` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` | `VERB` `θέλω` |  |
| fw-04 | `έρθει` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` |  |
| fw-04 | `μπόρεσε` | `VERB` `μπορώ` | `VERB` `μπορώ` | `VERB` `μπορώ` | `VERB` `μπορώ` | `VERB` `μπορώ` |  |
| fw-04 | `κάνουμε` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` |  |
| fw-04 | `αδελφή` | `NOUN` `αδελφή` | `NOUN` `αδελφή` | `NOUN` `αδελφή` | `NOUN` `αδελφή` | `NOUN` `αδελφή` |  |
| fw-05 | `Άσε` | `VERB` `αφήνω` | `VERB` `άνω` | `VERB` `άνω` | `VERB` `ασέπω` | `VERB` `ασέπω` |  |
| fw-05 | `ας` | `PART` `ασ` | `AUX` `ασ` | `AUX` `ασ` | `AUX` `ασ` | `AUX` `ασ` |  |
| fw-05 | `με` | `PRON` `εγώ` | `ADP` `με` | `ADP` `με` | `ADP` `με` | `ADP` `με` |  |
| fw-05 | `ήσυχο` | `ADJ` `ήσυχοσ` | `NOUN` `ήσυχο` | `ADJ` `ήσυχοσ` | `NOUN` `ήσυχοσ` | `ADJ` `ήσυχοσ` |  |
| fw-05 | `συζητήσουμε` | `VERB` `συζητώ` | `VERB` `συζητώ` | `VERB` `συζητώ` | `VERB` `συζητώ` | `VERB` `συζητώ` | pending |
| fw-05 | `Να` | `INTJ` `να` | `AUX` `να` | `AUX` `να` | `AUX` `να` | `AUX` `να` |  |
| fw-05 | `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` | `NOUN` `κλειδί` |  |
| fw-06 | `ούτε` | `CCONJ` `ούτε` | `CCONJ` `ούτε` | `CCONJ` `ούτε` | `CCONJ` `ούτε` | `CCONJ` `ούτε` |  |
| fw-06 | `καν` | `ADV` `καν` | `ADV` `καν` | `ADV` `καν` | `ADV` `καν` | `ADV` `καν` |  |
| fw-06 | `ενώ` | `SCONJ` `ενώ` | `SCONJ` `ενώ` | `SCONJ` `ενώ` | `SCONJ` `ενώ` | `SCONJ` `ενώ` |  |
| fw-06 | `εμείς` | `PRON` `εμείσ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| fw-06 | `χαιρετήσει` | `VERB` `χαιρετώ` | `VERB` `χαιρετώ` | `VERB` `χαιρετώ` | `VERB` `χαιρετήζω` | `VERB` `χαιρετήζω` | pending |
| fw-06 | `περιμέναμε` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` |  |
| fw-06 | `πρωί` | `NOUN` `πρωί` | `NOUN` `πρωί` | `NOUN` `πρωί` | `NOUN` `πρωί` | `NOUN` `πρωί` |  |
| fw-06 | `ήρθε` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` | `VERB` `έρχομαι` |  |
| fw-07 | `Μη` | `PART` `μην` | `PART` `μην` | `PART` `μην` | `PART` `μην` | `PART` `μην` |  |
| fw-07 | `σε` | `PRON` `εσύ` | `PRON` `σε` | `PRON` `σε` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| fw-07 | `φοβάσαι` | `VERB` `φοβάμαι` | `VERB` `φοβάζω` | `VERB` `φοβάζω` | `VERB` `φοβάζω` | `VERB` `φοβάζω` |  |
| fw-07 | `αφήσω` | `VERB` `αφήνω` | `VERB` `αφήνω` | `VERB` `αφήνω` | `VERB` `αφήνω` | `VERB` `αφήνω` |  |
| fw-07 | `μόνο` | `ADJ` `μόνοσ` | `ADV` `μόνο` | `ADV` `μόνο` | `ADV` `μόνο` | `ADV` `μόνο` |  |
| fw-07 | `θα` | `PART` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` |  |
| sb-01 | `πας` | `VERB` `πηγαίνω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `παίρνω` | `VERB` `παίρνω` |  |
| sb-01 | `Πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` |  |
| sb-01 | `σχολείο` | `NOUN` `σχολείο` | `NOUN` `σχολείο` | `NOUN` `σχολείο` | `NOUN` `σχολείο` | `NOUN` `σχολείο` |  |
| sb-01 | `γυρίσεις` | `VERB` `γυρίζω` | `VERB` `γυρίζω` | `VERB` `γυρίζω` | `VERB` `γύριω` | `VERB` `γύριω` |  |
| sb-01 | `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` |  |
| sb-01 | `Στις` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| sb-01 | `πέντε` | `NUM` `πέντε` | `NUM` `πέντε` | `NUM` `πέντε` | `NUM` `πέντε` | `NUM` `πέντε` |  |
| sb-02 | `χάλασε` | `VERB` `χαλώ` | `VERB` `χάλω` | `VERB` `χάλω` | `VERB` `χάλω` | `VERB` `χάλω` | pending |
| sb-02 | `αναβάλαμε` | `VERB` `αναβάλλω` | `VERB` `αναβάλλω` | `VERB` `αναβάλλω` | `VERB` `αναβάλω` | `VERB` `αναβάλω` |  |
| sb-02 | `εκδρομή` | `NOUN` `εκδρομή` | `NOUN` `εκδρομή` | `NOUN` `εκδρομή` | `NOUN` `εκδρομή` | `NOUN` `εκδρομή` |  |
| sb-02 | `καιρός` | `NOUN` `καιρόσ` | `NOUN` `καιρόσ` | `NOUN` `καιρόσ` | `NOUN` `καιρόσ` | `NOUN` `καιρόσ` |  |
| sb-02 | `έτσι` | `ADV` `έτσι` | `ADV` `έτσι` | `ADV` `έτσι` | `ADV` `έτσι` | `ADV` `έτσι` |  |
| sb-02 | `άγρια` | `ADJ` `άγριοσ` | `ADJ` `άγρια` | `ADJ` `άγρια` | `ADJ` `άγριοσ` | `ADJ` `άγριοσ` |  |
| sb-02 | `κολύμπησε` | `VERB` `κολυμπώ` | `VERB` `κολυμπώ` | `VERB` `κολυμπώ` | `VERB` `κολομαι` | `VERB` `κολομαι` | pending |
| sb-03 | `μαζί` | `ADV` `μαζί` | `ADV` `μαζί` | `ADV` `μαζί` | `ADV` `μαζί` | `ADV` `μαζί` |  |
| sb-03 | `ρώτησε` | `VERB` `ρωτώ` | `VERB` `ρωτώ` | `VERB` `ρωτώ` | `VERB` `ρωτώ` | `VERB` `ρωτώ` | pending |
| sb-03 | `Ελένη` | `PROPN` `ελένη` | `PROPN` `ελένη` | `PROPN` `ελένη` | `PROPN` `ελένη` | `PROPN` `ελένη` |  |
| sb-03 | `είπε` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέω` | `VERB` `λέω` | pending |
| sb-03 | `Όχι` | `PART` `όχι` | `PART` `όχι` | `PART` `όχι` | `PART` `όχι` | `PART` `όχι` |  |
| sb-03 | `Πέτρος` | `PROPN` `πέτροσ` | `PROPN` `πέτροσ` | `PROPN` `πέτροσ` | `PROPN` `πέτροσ` | `PROPN` `πέτροσ` |  |
| sb-03 | `κουρασμένος` | `VERB` `κουράζω` | `VERB` `κουράζω` | `ADJ` `κουράσμενοσ` | `VERB` `κουρασμένοσ` | `ADJ` `κουρασμένοσ` | pending |
| sb-03 | `είπε` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέω` | `VERB` `λέω` | pending |
| sb-03 | `ανησυχείς` | `VERB` `ανησυχώ` | `VERB` `ανησυχώ` | `VERB` `ανησυχώ` | `VERB` `ανησυχώ` | `VERB` `ανησυχώ` |  |
| sb-03 | `πούμε` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέω` | `VERB` `λέω` | pending |
| sb-03 | `τα` | `PRON` `αυτόσ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| sb-04 | `π.χ.` | `X` `π.χ` | `ADV` `π.χ` | `NOUN` `π.χ` | `ADV` `π.χ` | `NOUN` `π.χ` |  |
| sb-04 | `κτλ.` | `X` `κτλ` | `ADV` `κτλ` | `ADV` `κτλ` | `ADV` `κτλ` | `ADV` `κτλ` |  |
| sb-04 | `μήλα` | `NOUN` `μήλο` | `NOUN` `μήλα` | `NOUN` `μήλα` | `NOUN` `μήλα` | `NOUN` `μήλα` |  |
| sb-04 | `αχλάδια` | `NOUN` `αχλάδι` | `NOUN` `αχλάδι` | `NOUN` `αχλάδι` | `NOUN` `αχλάδι` | `NOUN` `αχλάδι` |  |
| sb-04 | `πορτοκάλια` | `NOUN` `πορτοκάλι` | `NOUN` `πορτοκάλι` | `NOUN` `πορτοκάλι` | `NOUN` `πορτοκάλια` | `NOUN` `πορτοκάλια` |  |
| sb-04 | `φρούτα` | `NOUN` `φρούτο` | `NOUN` `φρούτα` | `NOUN` `φρούτα` | `NOUN` `φρούτα` | `NOUN` `φρούτα` |  |
| sb-04 | `κ.` | `X` `κύριοσ` | `NOUN` `κ` | `NOUN` `κ` | `NOUN` `κ` | `NOUN` `κ` |  |
| sb-04 | `κα` | `X` `κυρία` | `PROPN` `κα` | `PROPN` `κα` | `PROPN` `κα` | `PROPN` `κα` |  |
| sb-04 | `δηλ.` | `X` `δηλαδή` | `NOUN` `δηλ` | `ADV` `δηλ` | `NOUN` `δηλ` | `ADV` `δηλ` |  |
| sb-04 | `Παπαδάκης` | `PROPN` `παπαδάκησ` | `PROPN` `παπαδάκη` | `PROPN` `παπαδάκη` | `PROPN` `παπαδάκησ` | `PROPN` `παπαδάκησ` |  |
| sb-04 | `Νικολάου` | `PROPN` `νικολάου` | `PROPN` `νικόλαοσ` | `PROPN` `νικόλαοσ` | `PROPN` `νικόλαοσ` | `PROPN` `νικόλαοσ` |  |
| sb-04 | `αργότερα` | `ADV` `αργά` | `ADV` `αργά` | `ADV` `αργά` | `ADV` `αργά` | `ADV` `αργά` |  |
| sb-04 | `οκτώ` | `NUM` `οκτώ` | `NUM` `οκτώ` | `NUM` `οκτώ` | `NUM` `οκτώ` | `NUM` `οκτώ` |  |
| sb-05 | `αι.` | `X` `αιώνασ` | `NOUN` `αι` | `NOUN` `αι` | `NOUN` `αι` | `NOUN` `αι` |  |
| sb-05 | `π.Χ.` | `X` `π.χ` | `NOUN` `π.χ` | `NOUN` `π.χ` | `NOUN` `π.χ` | `NOUN` `π.χ` |  |
| sb-05 | `μ.Χ.` | `X` `μ.χ` | `NOUN` `μ.χ` | `NOUN` `μ.χ` | `NOUN` `μ.χ` | `NOUN` `μ.χ` |  |
| sb-05 | `5ο` | `NUM` `5οσ` | `ADJ` `5οσ` | `ADJ` `5οσ` | `ADJ` `ο` | `ADJ` `ο` |  |
| sb-05 | `6ο` | `NUM` `6οσ` | `ADJ` `6οσ` | `ADJ` `6οσ` | `ADJ` `6ό` | `ADJ` `6ό` |  |
| sb-05 | `Παρθενώνας` | `PROPN` `παρθενώνασ` | `PROPN` `παρθενώνασ` | `PROPN` `παρθενώνασ` | `PROPN` `παρθενώνασ` | `PROPN` `παρθενώνασ` |  |
| sb-05 | `εκκλησία` | `NOUN` `εκκλησία` | `NOUN` `εκκλησία` | `NOUN` `εκκλησία` | `NOUN` `εκκλησία` | `NOUN` `εκκλησία` |  |
| sb-05 | `χτίστηκε` | `VERB` `χτίζω` | `VERB` `χτίζω` | `VERB` `χτίζω` | `VERB` `χτι` | `VERB` `χτι` |  |
| sb-05 | `έγινε` | `VERB` `γίνομαι` | `VERB` `γίνομαι` | `VERB` `γίνομαι` | `VERB` `γίνομαι` | `VERB` `γίνομαι` |  |
| sb-05 | `τον` | `PRON` `αυτόσ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| sb-05 | `επισκέπτονται` | `VERB` `επισκέπτομαι` | `VERB` `επισκέπτομαι` | `VERB` `επισκέπτομαι` | `VERB` `επισκέπτω` | `VERB` `επισκέπτω` |  |
| sb-05 | `εκατομμύρια` | `NOUN` `εκατομμύριο` | `NOUN` `εκατομμύριο` | `NOUN` `εκατομμύριο` | `NOUN` `εκατομμύρι` | `NOUN` `εκατομμύρι` |  |
| sb-05 | `τουρίστες` | `NOUN` `τουρίστασ` | `NOUN` `τουρίστασ` | `NOUN` `τουρίστασ` | `NOUN` `τουρίστασ` | `NOUN` `τουρίστασ` |  |
| sb-06 | `Αʹ` | `NUM` `αʹ` | `ADJ` `αʹ` | `ADJ` `αʹ` | `ADJ` `αʹόσ` | `ADJ` `αʹόσ` |  |
| sb-06 | `Βʹ` | `NUM` `βʹ` | `ADJ` `βʹ` | `ADJ` `βʹ` | `ADJ` `εγώ` | `ADJ` `εγώ` |  |
| sb-06 | `Γ΄` | `NUM` `γ` | `NOUN` `γ` | `X` `γ` | `NOUN` `γεν` | `X` `γε` |  |
| sb-06 | `20ό` | `NUM` `20όσ` | `ADJ` `20οσ` | `ADJ` `20οσ` | `ADJ` `εγώ` | `ADJ` `εγώ` |  |
| sb-06 | `κεφάλαιο` | `NOUN` `κεφάλαιο` | `NOUN` `κεφάλαιο` | `NOUN` `κεφάλαιο` | `NOUN` `κεφάλαιο` | `NOUN` `κεφάλαιο` |  |
| sb-06 | `Παγκόσμιο` | `ADJ` `παγκόσμιοσ` | `ADJ` `παγκόσμιοσ` | `ADJ` `παγκόσμιοσ` | `ADJ` `παγκόσμιοσ` | `ADJ` `παγκόσμιοσ` |  |
| sb-06 | `Πόλεμο` | `NOUN` `πόλεμοσ` | `NOUN` `πόλεμοσ` | `NOUN` `πόλεμοσ` | `NOUN` `πόλεμο` | `NOUN` `πόλεμο` |  |
| sb-06 | `μιλάμε` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | `VERB` `μιλώ` | pending |
| sb-06 | `αφορά` | `VERB` `αφορώ` | `VERB` `αφορώ` | `VERB` `αφορώ` | `VERB` `αφορώ` | `VERB` `αφορώ` |  |
| sb-06 | `αιώνα` | `NOUN` `αιώνασ` | `NOUN` `αιώνασ` | `NOUN` `αιώνασ` | `NOUN` `αιώνα` | `NOUN` `αιώνα` |  |
| sb-07 | `1η` | `NUM` `1οσ` | `ADJ` `1οσ` | `ADJ` `1οσ` | `ADJ` `1ην` | `ADJ` `1ην` |  |
| sb-07 | `Σεπτεμβρίου` | `PROPN` `σεπτέμβριοσ` | `PROPN` `σεπτέμβριοσ` | `PROPN` `σεπτέμβριοσ` | `PROPN` `σεπτεμβρίου` | `PROPN` `σεπτεμβρίου` |  |
| sb-07 | `Δευτέρα` | `NOUN` `δευτέρα` | `NOUN` `δευτέρα` | `NOUN` `δευτέρα` | `NOUN` `δευτέρα` | `NOUN` `δευτέρα` |  |
| sb-07 | `π.μ.` | `X` `π.μ` | `NOUN` `π.μ` | `NOUN` `π.μ` | `NOUN` `π.μ` | `NOUN` `π.μ` |  |
| sb-07 | `7:45` | `NUM` `7:45` | `NUM` `7:45` | `NUM` `7:45` | `NUM` `7:45` | `NUM` `7:45` |  |
| sb-07 | `2025` | `NUM` `2025` | `NUM` `2025` | `NOUN` `2025` | `NUM` `2025` | `NOUN` `2025` |  |
| sb-07 | `έφυγε` | `VERB` `φεύγω` | `VERB` `φεύγω` | `VERB` `φεύγω` | `VERB` `φέγω` | `VERB` `φέγω` |  |
| sb-07 | `9.30` | `NUM` `9.30` | `NUM` `9.30` | `NUM` `9.30` | `NUM` `9.30` | `NUM` `9.30` |  |
| sb-07 | `καθυστέρηση` | `NOUN` `καθυστέρηση` | `NOUN` `καθυστέρηση` | `NOUN` `καθυστέρηση` | `NOUN` `καθυστέρηση` | `NOUN` `καθυστέρηση` |  |
| sb-07 | `ωρών` | `NOUN` `ώρα` | `NOUN` `ώρα` | `NOUN` `ώρα` | `NOUN` `ωρών` | `NOUN` `ωρών` |  |
| sb-07 | `Έφτασε` | `VERB` `φτάνω` | `VERB` `φτάνω` | `VERB` `φτάνω` | `VERB` `φτάνω` | `VERB` `φτάνω` |  |
| sb-07 | `δύο` | `NUM` `δύο` | `NUM` `δύο` | `NUM` `δύο` | `NUM` `δύο` | `NUM` `δύο` |  |
| sb-08 | `Ο.Η.Ε.` | `X` `ο.η.ε` | `NOUN` `ο.η.ε` | `NOUN` `ο.η.ε` | `NOUN` `ο.η.ε` | `NOUN` `ο.η.ε` |  |
| sb-08 | `Ε.Ε.` | `X` `ε.ε` | `NOUN` `ε.ε` | `NOUN` `ε.ε` | `NOUN` `ε.ε` | `NOUN` `ε.ε` |  |
| sb-08 | `κ.ά.` | `X` `κ.ά` | `NOUN` `κ.άσ` | `NOUN` `κ.άσ` | `NOUN` `κ.ά` | `NOUN` `κ.ά` |  |
| sb-08 | `ανακοίνωσαν` | `VERB` `ανακοινώνω` | `VERB` `ανακοινώνω` | `VERB` `ανακοινώνω` | `VERB` `ανακοίνω` | `VERB` `ανακοίνω` |  |
| sb-08 | `μέτρα` | `NOUN` `μέτρο` | `NOUN` `μέτρο` | `NOUN` `μέτρο` | `NOUN` `μέτρο` | `NOUN` `μέτρο` |  |
| sb-08 | `εφαρμοστούν` | `VERB` `εφαρμόζω` | `VERB` `εφαρμόζω` | `VERB` `εφαρμόζω` | `VERB` `εφαρμούμαι` | `VERB` `εφαρμούμαι` |  |
| sb-08 | `όμως` | `CCONJ` `όμωσ` | `CCONJ` `όμωσ` | `CCONJ` `όμωσ` | `CCONJ` `όμωσ` | `CCONJ` `όμωσ` |  |
| sb-08 | `Κανείς` | `PRON` `κανείσ` | `PRON` `κανένασ` | `PRON` `κανένασ` | `PRON` `κανένασ` | `PRON` `κανένασ` |  |
| sb-08 | `Περιμένουμε` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` | `VERB` `περιμένω` |  |
| or-01 | `προϊόν` | `NOUN` `προϊόν` | `NOUN` `προϊόν` | `NOUN` `προϊόν` | `NOUN` `προϊοσ` | `NOUN` `προϊοσ` |  |
| or-01 | `Μαΐου` | `PROPN` `μάιοσ` | `NOUN` `μαΐοσ` | `PROPN` `μαΐοσ` | `NOUN` `μάιοσ` | `PROPN` `μάιοσ` |  |
| or-01 | `ρολόι` | `NOUN` `ρολόι` | `NOUN` `ρολόσ` | `NOUN` `ρολόσ` | `NOUN` `ρολόσ` | `NOUN` `ρολόσ` |  |
| or-01 | `ρολόγια` | `NOUN` `ρολόι` | `NOUN` `ρολόγι` | `NOUN` `ρολόγι` | `NOUN` `ρολόγιο` | `NOUN` `ρολόγιο` |  |
| or-01 | `καΐκι` | `NOUN` `καΐκι` | `NOUN` `καΐκι` | `NOUN` `καΐκι` | `NOUN` `καΐκι` | `NOUN` `καΐκι` |  |
| or-01 | `κυκλοφόρησε` | `VERB` `κυκλοφορώ` | `VERB` `κυκλοφορώ` | `VERB` `κυκλοφορώ` | `VERB` `κυκλοφορώ` | `VERB` `κυκλοφορώ` |  |
| or-01 | `γεμάτο` | `ADJ` `γεμάτοσ` | `ADJ` `γεμάτοσ` | `ADJ` `γεμάτοσ` | `ADJ` `γεμάτοσ` | `ADJ` `γεμάτοσ` |  |
| or-01 | `άργησαν` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργήζω` | `VERB` `αργήζω` |  |
| or-02 | `Η` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| or-02 | `ΕΛΛΑΔΑ` | `PROPN` `ελλαδα` | `NOUN` `ελλαδα` | `NOUN` `ελλαδα` | `NOUN` `ελλαδα` | `NOUN` `ελλαδα` | pending |
| or-02 | `ΕΙΝΑΙ` | `AUX` `είμαι` | `NOUN` `ειναι` | `NOUN` `ειναι` | `NOUN` `ειναι` | `NOUN` `ειναι` | pending |
| or-02 | `ΜΙΚΡΗ` | `ADJ` `μικροσ` | `ADJ` `μικροσ` | `ADJ` `μικροσ` | `ADJ` `μικρσ` | `ADJ` `μικρσ` | pending |
| or-02 | `ΧΩΡΑ` | `NOUN` `χωρα` | `NOUN` `χωρα` | `NOUN` `χωρα` | `NOUN` `χωρα` | `NOUN` `χωρα` | pending |
| or-02 | `ΜΕΓΑΛΗ` | `ADJ` `μεγάλοσ` | `NOUN` `μεγαλη` | `NOUN` `μεγαλη` | `NOUN` `μεγαλη` | `NOUN` `μεγαλη` | pending |
| or-02 | `ΙΣΤΟΡΙΑ` | `NOUN` `ιστορια` | `NOUN` `ιστορια` | `NOUN` `ιστορια` | `NOUN` `ιστορια` | `NOUN` `ιστορια` | pending |
| or-02 | `ΜΕ` | `ADP` `με` | `ADP` `με` | `ADP` `με` | `ADP` `με` | `ADP` `με` |  |
| or-02 | `ΜΙΑ` | `DET` `ένασ` | `DET` `ο` | `DET` `ο` | `DET` `μινόσ` | `DET` `μινόσ` | pending |
| or-03 | `ΑΘΗΝΑ` | `PROPN` `αθηνα` | `NOUN` `αθηνα` | `NOUN` `αθηνα` | `NOUN` `αθηνα` | `NOUN` `αθηνα` | pending |
| or-03 | `ΠΟΤΕ` | `ADV` `ποτε` | `NOUN` `ποτε` | `NOUN` `ποτε` | `NOUN` `ποτε` | `NOUN` `ποτε` | pending |
| or-03 | `ΑΝΟΙΞΕΙ` | `VERB` `ανοίγω` | `NOUN` `ανοιξει` | `VERB` `ανοιξει` | `NOUN` `ανοιξει` | `VERB` `ανοιω` | pending |
| or-03 | `ΝΕΟ` | `ADJ` `νέοσ` | `ADJ` `νεο` | `NOUN` `νεο` | `ADJ` `νεο` | `NOUN` `νεο` | pending |
| or-03 | `ΜΟΥΣΕΙΟ` | `NOUN` `μουσειο` | `NOUN` `μουσειο` | `NOUN` `μουσειο` | `NOUN` `μουσειοσ` | `NOUN` `μουσειοσ` | pending |
| or-03 | `ΘΑ` | `PART` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` | `AUX` `θα` | pending |
| or-03 | `ΠΟΥ` | `ADV` `που` | `ADV` `που` | `ADV` `που` | `ADV` `που` | `ADV` `που` | pending |
| or-03 | `ΞΕΡΕΙ` | `VERB` `ξέρω` | `VERB` `ξερει` | `VERB` `ξερει` | `VERB` `ξείω` | `VERB` `ξείω` | pending |
| or-03 | `ΒΡΙΣΚΕΤΑΙ` | `VERB` `βρίσκομαι` | `NOUN` `βρισκεται` | `VERB` `βρισκεται` | `NOUN` `βρισκεται` | `VERB` `βρισκεται` | pending |
| or-03 | `ΚΑΝΕΙΣ` | `PRON` `κανεισ` | `NOUN` `κανεισ` | `NOUN` `κανεισ` | `NOUN` `κανεισ` | `NOUN` `κανεισ` | pending |
| or-03 | `ΔΕΝ` | `PART` `δεν` | `NOUN` `δεν` | `PART` `δεν` | `NOUN` `δεν` | `PART` `δεν` | pending |
| or-04 | `νόμος` | `NOUN` `νόμοσ` | `NOUN` `νόμοσ` | `NOUN` `νόμοσ` | `NOUN` `νόμοσ` | `NOUN` `νόμοσ` |  |
| or-04 | `νομό` | `NOUN` `νομόσ` | `NOUN` `νομόσ` | `NOUN` `νομόσ` | `NOUN` `νομόσ` | `NOUN` `νομόσ` |  |
| or-04 | `γέρος` | `NOUN` `γέροσ` | `NOUN` `γέροσ` | `ADJ` `γέροσ` | `NOUN` `γέροσ` | `ADJ` `γέροσ` |  |
| or-04 | `γερός` | `ADJ` `γερόσ` | `ADJ` `γερόσ` | `ADJ` `γερόσ` | `ADJ` `γερόσ` | `ADJ` `γερόσ` |  |
| or-04 | `ισχύει` | `VERB` `ισχύω` | `VERB` `ισχύω` | `VERB` `ισχύω` | `VERB` `ισχύω` | `VERB` `ισχύω` |  |
| or-04 | `χώρας` | `NOUN` `χώρα` | `NOUN` `χώρα` | `NOUN` `χώρα` | `NOUN` `χώρα` | `NOUN` `χώρα` |  |
| or-04 | `νέος` | `ADJ` `νέοσ` | `ADJ` `νέοσ` | `ADJ` `νέοσ` | `ADJ` `νέοσ` | `ADJ` `νέοσ` |  |
| or-04 | `ακόμα` | `ADV` `ακόμα` | `ADV` `ακόμα` | `ADV` `ακόμα` | `ADV` `ακόμα` | `ADV` `ακόμα` |  |
| or-05 | `Πότε` | `ADV` `πότε` | `ADV` `πότε` | `ADV` `πότε` | `ADV` `πότε` | `ADV` `πότε` |  |
| or-05 | `έρθεις` | `VERB` `έρχομαι` | `VERB` `έρχοσ` | `VERB` `έρχοσ` | `VERB` `έρχομαι` | `VERB` `έρχομαι` |  |
| or-05 | `Ποτέ` | `ADV` `ποτέ` | `ADV` `ποτέ` | `ADV` `ποτέ` | `ADV` `ποτέ` | `ADV` `ποτέ` |  |
| or-05 | `ή` | `CCONJ` `ή` | `CCONJ` `ή` | `CCONJ` `ή` | `CCONJ` `ή` | `CCONJ` `ή` |  |
| or-05 | `η` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `ο` |  |
| or-05 | `τελειώνω` | `VERB` `τελειώνω` | `VERB` `τελειώνω` | `ADV` `τελειώνω` | `VERB` `τελειώνω` | `ADV` `τελειώνω` |  |
| or-05 | `τελειώσει` | `VERB` `τελειώνω` | `VERB` `τελειώνω` | `VERB` `τελειώνω` | `VERB` `τελειώνω` | `VERB` `τελειώνω` |  |
| or-05 | `αργήσω` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` |  |
| or-05 | `δουλειά` | `NOUN` `δουλειά` | `NOUN` `δουλειά` | `NOUN` `δουλειά` | `NOUN` `δουλειά` | `NOUN` `δουλειά` |  |
| or-06 | `διακοπές` | `NOUN` `διακοπή` | `NOUN` `διακοπή` | `NOUN` `διακοπή` | `NOUN` `διακοπή` | `NOUN` `διακοπή` | pending |
| or-06 | `ψαράδες` | `NOUN` `ψαράσ` | `NOUN` `ψαράδη` | `NOUN` `ψαράδη` | `NOUN` `ψαράδα` | `NOUN` `ψαράδα` |  |
| or-06 | `πολλούς` | `ADJ` `πολύσ` | `ADJ` `πολύσ` | `ADJ` `πολύσ` | `ADJ` `πολλόσ` | `ADJ` `πολλόσ` |  |
| or-06 | `νησί` | `NOUN` `νησί` | `NOUN` `νησί` | `NOUN` `νησί` | `NOUN` `νησί` | `NOUN` `νησί` |  |
| or-06 | `πήγαμε` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` | `VERB` `παίγαμαι` | `VERB` `παίγαμαι` |  |
| or-07 | `Ἡ` | `DET` `ο` | `ADP` `ἡ` | `DET` `ο` | `ADP` `ἡε` | `DET` `ο` | pending |
| or-07 | `ἔφτιαξε` | `VERB` `φτιάχνω` | `VERB` `ἔφτιάζω` | `VERB` `ἔφτιάζω` | `VERB` `πφτιάζω` | `VERB` `πφτιάζω` | pending |
| or-07 | `ψωμὶ` | `NOUN` `ψωμὶ` | `PRON` `ψωμὶ` | `NOUN` `ψωμὶ` | `PRON` `ψωμὶ` | `NOUN` `ψωμὶ` | pending |
| or-07 | `καὶ` | `CCONJ` `καὶ` | `ADP` `καὶ` | `ADP` `καὶ` | `ADP` `καὶ` | `ADP` `καὶ` | pending |
| or-07 | `τὸ` | `PRON` `αυτόσ` | `PRON` `τὸ` | `PRON` `τὸ` | `PRON` `εγώ` | `PRON` `εγώ` | pending |
| or-07 | `μοίρασε` | `VERB` `μοιράζω` | `VERB` `μοιράζω` | `VERB` `μοιράζω` | `VERB` `μαιράζω` | `VERB` `μαιράζω` |  |
| or-07 | `στὰ` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| or-07 | `παιδιὰ` | `NOUN` `παιδί` | `NOUN` `παιδιὰ` | `NOUN` `παιδιὰ` | `NOUN` `παιδιὰ` | `NOUN` `παιδιὰ` | pending |
| or-07 | `τῆς` | `DET` `ο` | `ADP` `εγώ` | `DET` `ο` | `ADP` `τεσ` | `DET` `ο` | pending |
| or-07 | `γειτονιᾶς` | `NOUN` `γειτονιά` | `NOUN` `γειτονιά` | `NOUN` `γειτονιά` | `NOUN` `γειτονιᾶσ` | `NOUN` `γειτονιᾶσ` |  |
| or-07 | `μητέρα` | `NOUN` `μητέρα` | `NOUN` `μητέρα` | `NOUN` `μητέρα` | `NOUN` `μητέρα` | `NOUN` `μητέρα` |  |
| or-08 | `Εν` | `ADP` `εν` | `ADP` `εν` | `ADP` `εν` | `ADP` `εν` | `ADP` `εν` |  |
| or-08 | `τω` | `DET` `ο` | `DET` `ο` | `DET` `ο` | `DET` `τω` | `DET` `τω` |  |
| or-08 | `μεταξύ` | `ADV` `μεταξύ` | `ADV` `μεταξύ` | `ADV` `μεταξύ` | `ADV` `μεταξύ` | `ADV` `μεταξύ` |  |
| or-08 | `εξ` | `ADP` `εκ` | `ADP` `εκ` | `ADP` `εκ` | `ADP` `εξ` | `ADP` `εξ` |  |
| or-08 | `αιτίας` | `NOUN` `αιτία` | `NOUN` `αιτία` | `NOUN` `αιτία` | `NOUN` `αιτία` | `NOUN` `αιτία` |  |
| or-08 | `ούτως` | `ADV` `ούτωσ` | `ADV` `ούτωσ` | `ADV` `ούτωσ` | `ADV` `ούτωσ` | `ADV` `ούτωσ` |  |
| or-08 | `άλλως` | `ADV` `άλλωσ` | `ADV` `άλλωσ` | `ADV` `άλλωσ` | `ADV` `άλλωσ` | `ADV` `άλλωσ` |  |
| or-08 | `απεργίας` | `NOUN` `απεργία` | `NOUN` `απεργία` | `NOUN` `απεργία` | `NOUN` `απεργία` | `NOUN` `απεργία` |  |
| or-08 | `αργούσε` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` | `VERB` `αργώ` |  |
| or-09 | `email` | `X` `email` | `NOUN` `email` | `NOUN` `email` | `NOUN` `email` | `NOUN` `email` |  |
| or-09 | `manager` | `X` `manager` | `X` `manager` | `X` `manager` | `X` `manager` | `X` `manager` |  |
| or-09 | `Instagram` | `PROPN` `instagram` | `X` `instagram` | `X` `instagram` | `X` `instagram` | `X` `instagram` |  |
| or-09 | `laptop` | `X` `laptop` | `X` `laptop` | `X` `laptop` | `X` `laptop` | `X` `laptop` |  |
| or-09 | `ίντερνετ` | `NOUN` `ίντερνετ` | `ADJ` `ίντερνοσ` | `NOUN` `ίντερνετ` | `ADJ` `ίντερνοσ` | `NOUN` `ίντερνετ` |  |
| or-09 | `φωτογραφίες` | `NOUN` `φωτογραφία` | `NOUN` `φωτογραφία` | `NOUN` `φωτογραφία` | `NOUN` `φωτογραφία` | `NOUN` `φωτογραφία` |  |
| or-09 | `ανέβασα` | `VERB` `ανεβάζω` | `VERB` `αναβάζω` | `VERB` `αναβάζω` | `VERB` `ανεβάζω` | `VERB` `ανεβάζω` |  |
| or-09 | `έπεσε` | `VERB` `πέφτω` | `VERB` `πέφτω` | `VERB` `πέφτω` | `VERB` `πέφτω` | `VERB` `πέφτω` |  |
| or-09 | `Έστειλα` | `VERB` `στέλνω` | `VERB` `έστω` | `VERB` `έστω` | `VERB` `στέλνω` | `VERB` `στέλνω` |  |
| pn-01 | `Γιώργος` | `PROPN` `γιώργοσ` | `PROPN` `γιώργοσ` | `PROPN` `γιώργοσ` | `PROPN` `γιώργοσ` | `PROPN` `γιώργοσ` |  |
| pn-01 | `Μαρία` | `PROPN` `μαρία` | `PROPN` `μαρία` | `PROPN` `μαρία` | `PROPN` `μαρία` | `PROPN` `μαρία` |  |
| pn-01 | `Θεσσαλονίκη` | `PROPN` `θεσσαλονίκη` | `PROPN` `θεσσαλονίκη` | `PROPN` `θεσσαλονίκη` | `PROPN` `θεσσαλονίκη` | `PROPN` `θεσσαλονίκη` |  |
| pn-01 | `Κρήτη` | `PROPN` `κρήτη` | `PROPN` `κρήτη` | `PROPN` `κρήτη` | `PROPN` `κρήτη` | `PROPN` `κρήτη` |  |
| pn-01 | `αδελφός` | `NOUN` `αδελφόσ` | `NOUN` `αδελφόσ` | `NOUN` `αδελφόσ` | `NOUN` `αδελφόσ` | `NOUN` `αδελφόσ` |  |
| pn-01 | `ζει` | `VERB` `ζω` | `VERB` `ζω` | `VERB` `ζω` | `VERB` `ζω` | `VERB` `ζω` |  |
| pn-01 | `έμειναν` | `VERB` `μένω` | `VERB` `μένω` | `VERB` `μένω` | `VERB` `μένω` | `VERB` `μένω` |  |
| pn-02 | `κύριε` | `NOUN` `κύριοσ` | `NOUN` `κύριοσ` | `NOUN` `κύριοσ` | `NOUN` `κύριοσ` | `NOUN` `κύριοσ` |  |
| pn-02 | `Παπαδόπουλε` | `PROPN` `παπαδόπουλοσ` | `NOUN` `παπαδόπουλοσ` | `NOUN` `παπαδόπουλοσ` | `NOUN` `παπαδόπουλοσ` | `NOUN` `παπαδόπουλοσ` |  |
| pn-02 | `Καλημέρα` | `NOUN` `καλημέρα` | `VERB` `καλημέρα` | `VERB` `καλημέρα` | `VERB` `καλημέρα` | `VERB` `καλημέρα` |  |
| pn-02 | `Γιώργο` | `PROPN` `γιώργοσ` | `PROPN` `γιώργοσ` | `PROPN` `γιώργοσ` | `PROPN` `γιώργοσ` | `PROPN` `γιώργοσ` |  |
| pn-02 | `κύριο` | `NOUN` `κύριοσ` | `ADJ` `κύριοσ` | `NOUN` `κύριοσ` | `ADJ` `κύριοσ` | `NOUN` `κύριοσ` |  |
| pn-02 | `φέρε` | `VERB` `φέρνω` | `VERB` `φέρω` | `VERB` `φέρω` | `VERB` `φέρνω` | `VERB` `φέρνω` |  |
| pn-02 | `καρέκλα` | `NOUN` `καρέκλα` | `NOUN` `καρέκλο` | `NOUN` `καρέκλο` | `NOUN` `καρέκλα` | `NOUN` `καρέκλα` |  |
| pn-03 | `Βουλή` | `NOUN` `βουλή` | `NOUN` `βουλή` | `NOUN` `βουλή` | `NOUN` `βουλή` | `NOUN` `βουλή` |  |
| pn-03 | `Πανεπιστημίου` | `NOUN` `πανεπιστήμιο` | `NOUN` `πανεπιστήμιο` | `NOUN` `πανεπιστήμιο` | `NOUN` `πανεπιστημόσ` | `NOUN` `πανεπιστημόσ` |  |
| pn-03 | `Αθηνών` | `PROPN` `αθήνα` | `PROPN` `αθήνα` | `PROPN` `αθήνα` | `PROPN` `αθήνα` | `PROPN` `αθήνα` |  |
| pn-03 | `Σύνταγμα` | `PROPN` `σύνταγμα` | `NOUN` `σύνταγμα` | `NOUN` `σύνταγμα` | `NOUN` `σύνταγμα` | `NOUN` `σύνταγμα` |  |
| pn-03 | `ψήφισε` | `VERB` `ψηφίζω` | `VERB` `ψηφίζω` | `VERB` `ψηφίζω` | `VERB` `ψηφίζω` | `VERB` `ψηφίζω` |  |
| pn-03 | `νόμο` | `NOUN` `νόμοσ` | `NOUN` `νόμοσ` | `NOUN` `νόμοσ` | `NOUN` `νόμοσ` | `NOUN` `νόμοσ` |  |
| pn-03 | `φοιτητές` | `NOUN` `φοιτητήσ` | `NOUN` `φοιτητήσ` | `NOUN` `φοιτητήσ` | `NOUN` `φοιτητή` | `NOUN` `φοιτητή` |  |
| pn-03 | `διαμαρτυρήθηκαν` | `VERB` `διαμαρτύρομαι` | `VERB` `διαμαρτύρομαι` | `VERB` `διαμαρτύρομαι` | `VERB` `διαμαρτύρω` | `VERB` `διαμαρτύρω` |  |
| pn-04 | `Ελπίδα` | `PROPN` `ελπίδα` | `NOUN` `ελπίδα` | `NOUN` `ελπίδα` | `NOUN` `ελπίδα` | `NOUN` `ελπίδα` |  |
| pn-04 | `Νίκη` | `PROPN` `νίκη` | `NOUN` `νίκη` | `NOUN` `νίκη` | `NOUN` `νίκη` | `NOUN` `νίκη` |  |
| pn-04 | `νίκη` | `NOUN` `νίκη` | `NOUN` `νίκη` | `NOUN` `νίκη` | `NOUN` `νίκη` | `NOUN` `νίκη` |  |
| pn-04 | `ελπίδα` | `NOUN` `ελπίδα` | `NOUN` `ελπίδα` | `NOUN` `ελπίδα` | `NOUN` `ελπίδα` | `NOUN` `ελπίδα` |  |
| pn-04 | `χαρά` | `NOUN` `χαρά` | `NOUN` `χαρά` | `NOUN` `χαρά` | `NOUN` `χαρά` | `NOUN` `χαρά` |  |
| pn-04 | `γιόρτασαν` | `VERB` `γιορτάζω` | `VERB` `γιορτάζω` | `VERB` `γιορτάζω` | `VERB` `γιορτάζω` | `VERB` `γιορτάζω` |  |
| pn-04 | `ομάδας` | `NOUN` `ομάδα` | `NOUN` `ομάδα` | `NOUN` `ομάδα` | `NOUN` `ομάδα` | `NOUN` `ομάδα` |  |
| pn-04 | `μέλλον` | `NOUN` `μέλλον` | `NOUN` `μέλλον` | `NOUN` `μέλλον` | `NOUN` `μέλλον` | `NOUN` `μέλλον` |  |
| pn-05 | `Άνοιξη` | `PROPN` `άνοιξη` | `NOUN` `άνοιξη` | `NOUN` `άνοιξη` | `NOUN` `άνοιξη` | `NOUN` `άνοιξη` |  |
| pn-05 | `άνοιξης` | `NOUN` `άνοιξη` | `NOUN` `άνοιξη` | `NOUN` `άνοιξη` | `NOUN` `άνοιξη` | `NOUN` `άνοιξη` |  |
| pn-05 | `γεννήθηκε` | `VERB` `γεννώ` | `VERB` `γεννώ` | `VERB` `γεννώ` | `VERB` `γεννώ` | `VERB` `γεννώ` | pending |
| pn-05 | `ονόμασαν` | `VERB` `ονομάζω` | `VERB` `ονομάζω` | `VERB` `ονομάζω` | `VERB` `ονομάζω` | `VERB` `ονομάζω` |  |
| pn-05 | `κόρη` | `NOUN` `κόρη` | `NOUN` `κόρη` | `NOUN` `κόρη` | `NOUN` `κόρη` | `NOUN` `κόρη` |  |
| pn-05 | `πρώτη` | `ADJ` `πρώτοσ` | `ADJ` `πρώτοσ` | `ADJ` `πρώτοσ` | `ADJ` `πρώτοσ` | `ADJ` `πρώτοσ` |  |
| pn-05 | `μέρα` | `NOUN` `μέρα` | `NOUN` `μέρα` | `NOUN` `μέρα` | `NOUN` `μέρα` | `NOUN` `μέρα` |  |
| pn-06 | `Σήμερα` | `ADV` `σήμερα` | `ADV` `σήμερα` | `ADV` `σήμερα` | `ADV` `σήμερα` | `ADV` `σήμερα` |  |
| pn-06 | `βρέχει` | `VERB` `βρέχω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` |  |
| pn-06 | `Χθες` | `ADV` `χθεσ` | `ADV` `χθεσ` | `ADV` `χθεσ` | `ADV` `χθεσ` | `ADV` `χθεσ` |  |
| pn-06 | `είχε` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` |  |
| pn-06 | `ήλιο` | `NOUN` `ήλιοσ` | `NOUN` `ήλιο` | `NOUN` `ήλιο` | `NOUN` `ήλιοσ` | `NOUN` `ήλιοσ` |  |
| pn-06 | `Αύριο` | `ADV` `αύριο` | `ADV` `αύριο` | `ADV` `αύριο` | `ADV` `αύριο` | `ADV` `αύριο` |  |
| pn-06 | `λένε` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέω` | `VERB` `λέω` | pending |
| pn-06 | `χιονίσει` | `VERB` `χιονίζω` | `VERB` `χιονίζω` | `VERB` `χιονίζω` | `VERB` `χιονίζω` | `VERB` `χιονίζω` |  |
| pn-06 | `Πάρνηθα` | `PROPN` `πάρνηθα` | `PROPN` `πάρνηθα` | `PROPN` `πάρνηθα` | `PROPN` `πάρνηθα` | `PROPN` `πάρνηθα` |  |
| pn-07 | `Οικονόμου` | `PROPN` `οικονόμου` | `PROPN` `οικόνομοσ` | `PROPN` `οικόνομοσ` | `PROPN` `οικόνόμοσ` | `PROPN` `οικόνόμοσ` |  |
| pn-07 | `Ψαρά` | `PROPN` `ψαράσ` | `PROPN` `ψαρά` | `NOUN` `ψαρά` | `PROPN` `ψαρά` | `NOUN` `ψαρά` |  |
| pn-07 | `Μαυρίδη` | `PROPN` `μαυρίδησ` | `PROPN` `μαυρίδη` | `PROPN` `μαυρίδη` | `PROPN` `μαυρίδη` | `PROPN` `μαυρίδη` |  |
| pn-07 | `κυρία` | `NOUN` `κυρία` | `NOUN` `κυρία` | `NOUN` `κυρία` | `NOUN` `κύριοσ` | `NOUN` `κύριοσ` |  |
| pn-07 | `κύριο` | `NOUN` `κύριοσ` | `ADJ` `κύριοσ` | `ADJ` `κύριοσ` | `ADJ` `κύριοσ` | `ADJ` `κύριοσ` |  |
| pn-07 | `γιατρό` | `NOUN` `γιατρόσ` | `NOUN` `γιατρόσ` | `NOUN` `γιατρόσ` | `NOUN` `γιατρό` | `NOUN` `γιατρό` |  |
| pn-07 | `γραφείο` | `NOUN` `γραφείο` | `NOUN` `γραφείο` | `NOUN` `γραφείο` | `NOUN` `γραφείο` | `NOUN` `γραφείο` |  |
| pn-07 | `συνάντησε` | `VERB` `συναντώ` | `VERB` `συναντώ` | `VERB` `συναντώ` | `VERB` `συναντώ` | `VERB` `συναντώ` | pending |
| mw-01 | `πήρε` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` |  |
| mw-01 | `βουνά` | `NOUN` `βουνό` | `NOUN` `βουνό` | `NOUN` `βουνό` | `NOUN` `βουνά` | `NOUN` `βουνά` |  |
| mw-01 | `πήραμε` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` | `VERB` `παίρνω` |  |
| mw-01 | `βουνά` | `NOUN` `βουνό` | `NOUN` `βουνό` | `NOUN` `βουνό` | `NOUN` `βουνά` | `NOUN` `βουνά` |  |
| mw-01 | `Ηπείρου` | `PROPN` `ήπειροσ` | `PROPN` `ήπειροσ` | `PROPN` `ήπειροσ` | `PROPN` `ηπείρου` | `PROPN` `ηπείρου` |  |
| mw-01 | `λεωφορείο` | `NOUN` `λεωφορείο` | `NOUN` `λεωφορείο` | `NOUN` `λεωφορείο` | `NOUN` `λεωφορείο` | `NOUN` `λεωφορείο` |  |
| mw-01 | `έχασε` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `έχω` | `VERB` `έχω` |  |
| mw-02 | `κάνει` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` |  |
| mw-02 | `πλάκα` | `NOUN` `πλάκα` | `ADV` `πλάκα` | `PUNCT` `πλάκα` | `ADV` `πλάκα` | `PUNCT` `πλάκα` |  |
| mw-02 | `πλάκα` | `NOUN` `πλάκα` | `NOUN` `πλάκα` | `NOUN` `πλάκα` | `NOUN` `πλάκα` | `NOUN` `πλάκα` |  |
| mw-02 | `πιστεύεις` | `VERB` `πιστεύω` | `VERB` `πιστεύω` | `VERB` `πιστεύω` | `VERB` `πιστεύω` | `VERB` `πιστεύω` |  |
| mw-02 | `πεζοδρομίου` | `NOUN` `πεζοδρόμιο` | `NOUN` `πεζοδρόμιο` | `NOUN` `πεζοδρόμιο` | `NOUN` `πεζοδρομίου` | `NOUN` `πεζοδρομίου` |  |
| mw-02 | `έσπασε` | `VERB` `σπάω` | `VERB` `σπάττω` | `VERB` `σπάττω` | `VERB` `σπάω` | `VERB` `σπάω` |  |
| mw-03 | `δίνει` | `VERB` `δίνω` | `NOUN` `δίνει` | `PUNCT` `δίνει` | `NOUN` `δίνει` | `PUNCT` `δίνει` |  |
| mw-03 | `τη` | `PRON` `αυτόσ` | `DET` `ο` | `PRON` `εγώ` | `DET` `ο` | `PRON` `εγώ` |  |
| mw-03 | `δίνει` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` | `VERB` `δίνω` |  |
| mw-03 | `θόρυβος` | `NOUN` `θόρυβοσ` | `NOUN` `θόρυβοσ` | `NOUN` `θόρυβοσ` | `NOUN` `θόρυβοσ` | `NOUN` `θόρυβοσ` |  |
| mw-03 | `συμβουλές` | `NOUN` `συμβουλή` | `NOUN` `συμβουλή` | `NOUN` `συμβουλή` | `NOUN` `συμβουλή` | `NOUN` `συμβουλή` |  |
| mw-03 | `καλές` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` | `ADJ` `καλόσ` |  |
| mw-03 | `αντίθετα` | `ADV` `αντίθετα` | `ADV` `αντίθετα` | `ADV` `αντίθετα` | `ADV` `αντίθετα` | `ADV` `αντίθετα` |  |
| mw-04 | `πάτησα` | `VERB` `πατάω` | `VERB` `παθώ` | `VERB` `παθώ` | `VERB` `πατώ` | `VERB` `πατώ` |  |
| mw-04 | `Την` | `PRON` `αυτόσ` | `PRON` `ο` | `PRON` `ο` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| mw-04 | `αγγελία` | `NOUN` `αγγελία` | `NOUN` `αγγελία` | `NOUN` `αγγελία` | `NOUN` `αγγελία` | `NOUN` `αγγελία` |  |
| mw-04 | `πλήρωσα` | `VERB` `πληρώνω` | `VERB` `πλήτω` | `VERB` `πλήτω` | `VERB` `πλορώνω` | `VERB` `πλορώνω` |  |
| mw-04 | `κινητό` | `NOUN` `κινητό` | `NOUN` `κινητό` | `NOUN` `κινητό` | `NOUN` `κινητό` | `NOUN` `κινητό` |  |
| mw-04 | `πίστεψα` | `VERB` `πιστεύω` | `VERB` `πιστεύω` | `VERB` `πιστεύω` | `VERB` `πιζω` | `VERB` `πιζω` |  |
| mw-04 | `πατάς` | `VERB` `πατάω` | `VERB` `παίαω` | `VERB` `παίαω` | `VERB` `πατώ` | `VERB` `πατώ` |  |
| mw-04 | `Πρόσεχε` | `VERB` `προσέχω` | `VERB` `προσέχω` | `VERB` `προσέχω` | `VERB` `πρώνω` | `VERB` `πρώνω` |  |
| mw-04 | `βράχο` | `NOUN` `βράχοσ` | `NOUN` `βράχοσ` | `NOUN` `βράχοσ` | `NOUN` `βράχο` | `NOUN` `βράχο` |  |
| mw-05 | `έφτιαξαν` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` |  |
| mw-05 | `τα` | `PRON` `αυτόσ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| mw-05 | `έφτιαξαν` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` |  |
| mw-05 | `Ζωή` | `PROPN` `ζωή` | `NOUN` `ζωή` | `NOUN` `ζωή` | `NOUN` `ζωή` | `NOUN` `ζωή` |  |
| mw-05 | `καλοκαίρι` | `NOUN` `καλοκαίρι` | `NOUN` `καλοκαίρι` | `NOUN` `καλοκαίρι` | `NOUN` `καλοκαίρι` | `NOUN` `καλοκαίρι` |  |
| mw-05 | `γονείς` | `NOUN` `γονέασ` | `NOUN` `γονέασ` | `NOUN` `γονέασ` | `NOUN` `γονή` | `NOUN` `γονή` |  |
| mw-05 | `κουζίνα` | `NOUN` `κουζίνα` | `NOUN` `κουζίνα` | `NOUN` `κουζίνα` | `NOUN` `κουζίνα` | `NOUN` `κουζίνα` |  |
| mw-06 | `κατάφερε` | `VERB` `καταφέρνω` | `NOUN` `κατάφερο` | `VERB` `καταφέρνω` | `NOUN` `κατάφερε` | `VERB` `καταφέρνω` |  |
| mw-06 | `κατάφερε` | `VERB` `καταφέρνω` | `VERB` `καταφέρνω` | `VERB` `καταφέρνω` | `VERB` `καταφέρνω` | `VERB` `καταφέρνω` |  |
| mw-06 | `τα` | `PRON` `αυτόσ` | `DET` `ο` | `PRON` `εγώ` | `DET` `ο` | `PRON` `εγώ` |  |
| mw-06 | `δυσκολεύτηκε` | `VERB` `δυσκολεύω` | `VERB` `δυσκολεύω` | `VERB` `δυσκολεύω` | `VERB` `δυσκολούμαι` | `VERB` `δυσκολούμαι` | pending |
| mw-06 | `τελικά` | `ADV` `τελικά` | `ADV` `τελικά` | `ADV` `τελικά` | `ADV` `τελικά` | `ADV` `τελικά` |  |
| mw-06 | `αρχή` | `NOUN` `αρχή` | `NOUN` `αρχή` | `NOUN` `αρχή` | `NOUN` `αρχή` | `NOUN` `αρχή` |  |
| mw-06 | `βρει` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` | `VERB` `βρίσκω` |  |
| mw-07 | `πειράζει` | `VERB` `πειράζω` | `VERB` `πειράζω` | `VERB` `πειράζω` | `VERB` `πειράζω` | `VERB` `πειράζω` |  |
| mw-07 | `μία` | `NUM` `ένασ` | `DET` `ένασ` | `PRON` `ένασ` | `DET` `ένασ` | `PRON` `ένασ` |  |
| mw-07 | `κάτω` | `ADV` `κάτω` | `ADV` `κάτω` | `ADV` `κάτω` | `ADV` `κάτω` | `ADV` `κάτω` |  |
| mw-07 | `κάτω` | `ADV` `κάτω` | `ADV` `κάτω` | `ADV` `κάτω` | `ADV` `κάτω` | `ADV` `κάτω` |  |
| mw-07 | `άλλο` | `PRON` `άλλοσ` | `PRON` `άλλοσ` | `DET` `άλλοσ` | `PRON` `άλλοσ` | `DET` `άλλοσ` |  |
| mw-07 | `δύσκολο` | `ADJ` `δύσκολοσ` | `ADJ` `δύσκολοσ` | `ADJ` `δύσκολοσ` | `ADJ` `δύσκολοσ` | `ADJ` `δύσκολοσ` |  |
| mw-07 | `έφτιαξα` | `VERB` `φτιάχνω` | `VERB` `φτάνω` | `VERB` `φτάνω` | `VERB` `φτιάχνω` | `VERB` `φτιάχνω` |  |
| mw-07 | `ήταν` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` | `AUX` `είμαι` |  |
| mw-08 | `Πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` |  |
| mw-08 | `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` | `ADV` `πού` |  |
| mw-08 | `πάση` | `ADJ` `πασ` | `ADJ` `πασ` | `ADJ` `πασ` | `ADJ` `πάσησ` | `ADJ` `πάσησ` | pending |
| mw-08 | `περιπτώσει` | `NOUN` `περίπτωση` | `NOUN` `περιπτώσει` | `NOUN` `περιπτώσει` | `NOUN` `περιπτώσει` | `NOUN` `περιπτώσει` |  |
| mw-08 | `τηλεφωνεί` | `VERB` `τηλεφωνώ` | `VERB` `τηλεφωνώ` | `VERB` `τηλεφωνώ` | `VERB` `τηλεφώνω` | `VERB` `τηλεφώνω` |  |
| mw-08 | `δούμε` | `VERB` `βλέπω` | `VERB` `βλέπω` | `VERB` `βλέπω` | `VERB` `βλέπω` | `VERB` `βλέπω` |  |
| mw-08 | `Χριστούγεννα` | `PROPN` `χριστούγεννα` | `PROPN` `χριστούγεννα` | `PROPN` `χριστούγεννα` | `PROPN` `χριστούγενοσ` | `PROPN` `χριστούγενοσ` |  |
| mw-08 | `εν` | `ADP` `εν` | `ADP` `εν` | `ADP` `εν` | `ADP` `εν` | `ADP` `εν` |  |
| rg-01 | `'ναι` | `AUX` `είμαι` | `AUX` `'ναι` | `AUX` `'ναι` | `AUX` `ένω` | `AUX` `ένω` |  |
| rg-01 | `Κώστας` | `PROPN` `κώστασ` | `PROPN` `κώστα` | `PROPN` `κώστα` | `PROPN` `κώστασ` | `PROPN` `κώστασ` |  |
| rg-01 | `λες` | `VERB` `λέω` | `VERB` `εγώ` | `VERB` `εγώ` | `VERB` `λέω` | `VERB` `λέω` |  |
| rg-01 | `'ρθει` | `VERB` `έρχομαι` | `VERB` `λρνω` | `VERB` `λρνω` | `VERB` `έρχομαι` | `VERB` `έρχομαι` |  |
| rg-01 | `απόψε` | `ADV` `απόψε` | `NOUN` `άποψη` | `ADV` `απόψε` | `NOUN` `απόψε` | `ADV` `απόψε` |  |
| rg-01 | `Τι` | `PRON` `τι` | `PRON` `τι` | `PRON` `τι` | `PRON` `τι` | `PRON` `τι` |  |
| rg-02 | `Έλα` | `VERB` `έρχομαι` | `PRON` `έλοσ` | `VERB` `έλμομαι` | `PRON` `εγώ` | `VERB` `έλω` | pending |
| rg-02 | `ρε` | `INTJ` `ρε` | `PRON` `ρε` | `X` `ρε` | `PRON` `εγώ` | `X` `ρε` |  |
| rg-02 | `πάμε` | `VERB` `πηγαίνω` | `VERB` `παίνω` | `VERB` `παίνω` | `VERB` `πηγαίνω` | `VERB` `πηγαίνω` |  |
| rg-02 | `φίλε` | `NOUN` `φίλοσ` | `VERB` `φίνω` | `NOUN` `φίλε` | `VERB` `φέλω` | `NOUN` `φίλε` |  |
| rg-02 | `καφέ` | `NOUN` `καφέσ` | `NOUN` `καφέ` | `NOUN` `καφέ` | `NOUN` `καφέσ` | `NOUN` `καφέσ` |  |
| rg-02 | `μωρέ` | `INTJ` `μωρέ` | `VERB` `μέρω` | `ADV` `μωρέ` | `VERB` `μέρω` | `ADV` `μωρέ` |  |
| rg-02 | `βαριέσαι` | `VERB` `βαριέμαι` | `VERB` `βαριέμαι` | `VERB` `βαριέμαι` | `VERB` `βαριέζω` | `VERB` `βαριέζω` |  |
| rg-03 | `οικία` | `NOUN` `οικία` | `NOUN` `οικία` | `NOUN` `οικία` | `NOUN` `οικία` | `NOUN` `οικία` |  |
| rg-03 | `σπίτι` | `NOUN` `σπίτι` | `NOUN` `σπίτι` | `NOUN` `σπίτι` | `NOUN` `σπίτι` | `NOUN` `σπίτι` |  |
| rg-03 | `νερό` | `NOUN` `νερό` | `NOUN` `νερό` | `NOUN` `νερό` | `NOUN` `νερόσ` | `NOUN` `νερόσ` |  |
| rg-03 | `ύδατος` | `NOUN` `ύδωρ` | `NOUN` `ύδατοσ` | `NOUN` `ύδατοσ` | `NOUN` `ύδατοσ` | `NOUN` `ύδατοσ` |  |
| rg-03 | `ανάλυση` | `NOUN` `ανάλυση` | `NOUN` `ανάλυση` | `NOUN` `ανάλυση` | `NOUN` `ανάλυση` | `NOUN` `ανάλυση` |  |
| rg-03 | `έδειξε` | `VERB` `δείχνω` | `VERB` `δείχνω` | `VERB` `δείχνω` | `VERB` `δείχνω` | `VERB` `δείχνω` |  |
| rg-03 | `καθαρό` | `ADJ` `καθαρόσ` | `ADJ` `καθάροσ` | `ADJ` `καθάροσ` | `ADJ` `καθαρόσ` | `ADJ` `καθαρόσ` |  |
| rg-03 | `απλό` | `ADJ` `απλόσ` | `ADJ` `απλόσ` | `ADJ` `απλόσ` | `ADJ` `απλόσ` | `ADJ` `απλόσ` |  |
| rg-04 | `Ευχαρίστως` | `ADV` `ευχαρίστωσ` | `ADV` `ευχαρίστωσ` | `ADV` `ευχαρίστωσ` | `ADV` `ευχαρίστωσ` | `ADV` `ευχαρίστωσ` |  |
| rg-04 | `ενώπιον` | `ADP` `ενώπιον` | `ADP` `ενώπιον` | `ADP` `ενώπιον` | `ADP` `ενώπιον` | `ADP` `ενώπιον` |  |
| rg-04 | `λόγω` | `ADP` `λόγω` | `ADP` `λόγω` | `ADP` `λόγω` | `ADP` `λόγω` | `ADP` `λόγω` |  |
| rg-04 | `καταθέσω` | `VERB` `καταθέτω` | `VERB` `καταθέτω` | `VERB` `καταθέτω` | `VERB` `καταθέτω` | `VERB` `καταθέτω` |  |
| rg-04 | `βοηθήσω` | `VERB` `βοηθώ` | `VERB` `βοηθώ` | `VERB` `βοηθώ` | `VERB` `βοηθώ` | `VERB` `βοηθώ` | pending |
| rg-04 | `δικαστή` | `NOUN` `δικαστήσ` | `NOUN` `δικαστήσ` | `NOUN` `δικαστήσ` | `NOUN` `δικαστή` | `NOUN` `δικαστή` |  |
| rg-04 | `υπόθεσης` | `NOUN` `υπόθεση` | `NOUN` `υπόθεση` | `NOUN` `υπόθεση` | `NOUN` `υπόθεση` | `NOUN` `υπόθεση` |  |
| rg-04 | `πρέπει` | `VERB` `πρέπει` | `VERB` `πρέπει` | `VERB` `πρέπει` | `VERB` `πρέπει` | `VERB` `πρέπει` |  |
| rg-04 | `σας` | `PRON` `εσείσ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` | `PRON` `εγώ` |  |
| rg-05 | `Δόξα` | `NOUN` `δόξα` | `NOUN` `δόξα` | `NOUN` `δόξα` | `NOUN` `δόξα` | `NOUN` `δόξα` |  |
| rg-05 | `τω` | `DET` `ο` | `ADP` `ο` | `DET` `ο` | `ADP` `τω` | `DET` `τω` |  |
| rg-05 | `Θεώ` | `PROPN` `θεόσ` | `PRON` `θεώ` | `NOUN` `θεώ` | `PRON` `θεώ` | `NOUN` `θεώ` |  |
| rg-05 | `πήγαν` | `VERB` `πηγαίνω` | `VERB` `πέφτω` | `VERB` `πέφτω` | `VERB` `παίγνω` | `VERB` `παίγνω` |  |
| rg-05 | `καλά` | `ADV` `καλά` | `ADV` `καλά` | `ADV` `καλά` | `ADV` `καλά` | `ADV` `καλά` |  |
| rg-05 | `κατά` | `ADP` `κατά` | `ADP` `κατά` | `ADP` `κατά` | `ADP` `κατά` | `ADP` `κατά` |  |
| rg-05 | `παραμένει` | `VERB` `παραμένω` | `VERB` `παραμένω` | `VERB` `παραμένω` | `VERB` `παραμένω` | `VERB` `παραμένω` |  |
| rg-05 | `ως` | `ADV` `ωσ` | `ADV` `ωσ` | `ADV` `ωσ` | `ADV` `ωσ` | `ADV` `ωσ` |  |
| rg-05 | `έχει` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` |  |
| rg-05 | `κατάσταση` | `NOUN` `κατάσταση` | `NOUN` `κατάσταση` | `NOUN` `κατάσταση` | `NOUN` `κατάσταση` | `NOUN` `κατάσταση` |  |
| rg-06 | `πω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέγω` | `VERB` `λέω` | `VERB` `λέω` | pending |
| rg-06 | `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` | `NOUN` `παιδί` |  |
| rg-06 | `Δε` | `PART` `δεν` | `ADV` `δε` | `ADV` `δε` | `ADV` `δεν` | `ADV` `δεν` |  |
| rg-06 | `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` | `PART` `δεν` |  |
| rg-06 | `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` | `VERB` `κάνω` |  |
| rg-06 | `κέφι` | `NOUN` `κέφι` | `NOUN` `κέφι` | `NOUN` `κέφι` | `NOUN` `κέφι` | `NOUN` `κέφι` |  |
| rg-06 | `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` | `VERB` `έχω` |  |
| rg-07 | `'χω` | `AUX` `έχω` | `AUX` `'χω` | `AUX` `'χω` | `AUX` `έχω` | `AUX` `έχω` |  |
| rg-07 | `χάσει` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `χάνω` | `VERB` `χάνω` |  |
| rg-07 | `σ'` | `PRON` `εσύ` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` | `ADP` `σε` |  |
| rg-07 | `'πα` | `VERB` `λέω` | `NOUN` `'πα` | `VERB` `'πα` | `NOUN` `'πα` | `VERB` `έπαθ` |  |
| rg-07 | `καταφέρνω` | `VERB` `καταφέρνω` | `VERB` `καταφέρνω` | `VERB` `καταφέρνω` | `VERB` `καταφέρνω` | `VERB` `καταφέρνω` |  |
| rg-07 | `κομπιούτερ` | `NOUN` `κομπιούτερ` | `NOUN` `κομπιούτερ` | `NOUN` `κομπιούτερ` | `NOUN` `κομπιούτερ` | `NOUN` `κομπιούτερ` |  |
| rg-07 | `εντελώς` | `ADV` `εντελώσ` | `ADV` `εντελώσ` | `ADV` `εντελώσ` | `ADV` `εντελώσ` | `ADV` `εντελώσ` |  |
| rg-07 | `πως` | `SCONJ` `πωσ` | `SCONJ` `πωσ` | `SCONJ` `πωσ` | `SCONJ` `πωσ` | `SCONJ` `πωσ` |  |
| rg-07 | `Τα` | `PRON` `αυτόσ` | `PRON` `ο` | `PRON` `ο` | `PRON` `εγώ` | `PRON` `εγώ` |  |

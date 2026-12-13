# Greek Sentence Quality Overlay

This report measures the Modern Greek GDEX overlay (#3946) against the generic
Sentence quality rubric on the committed Greek golden corpus and on two real
Greek books. The overlay reuses the Italian pro-drop rule — a finite verb
carrying `Person` morphology counts as having a subject, and voice is never read
— and counts only strong pronouns, the space and time adverbs *εδώ*, *εκεί*,
*τότε*, *σήμερα*, *χθες* and *αύριο*, and the sentence-initial demonstratives
*αυτός*, *αυτή* and *αυτό*. The weak object clitics Greek attaches to a verb
never count.

**Decision: switch the overlay on for Greek.** The generic rubric gives every
accepted candidate the same 110-point score, so its Representative sentence is
simply the first occurrence; the overlay rejects the verbless fragments and
ranks the rest by GDEX. Acceptance falls by 1.7–3.5%, and the losses are long
verbless descriptions, two all-caps headlines and a few complete clauses whose
finite verb hangs off a nominal root. Across every changed Representative, the
overlay moves the target from a subordinate clause to a main clause 171 times
against 21 the other way, and the sentence into the optimal length window 164
times against 24 out. A seeded review of 42 changed choices found 8 better, 30
neutral and 4 worse. The Representative sentences improve, so the corpus
companion pins their outcomes and `GateVersion` is 6.

## Provenance

- Corpus sample: `nlp/tests/testdata/greek_golden_corpus.json`, the 90-string
  review corpus (114 sentences, 1,448 tokens), joined in order and analysed as
  one document. The file records the reviewed tokens and the parse the opt-in
  Python gate verifies.
- Book samples, measured locally and not committed:
  - [Καλαμιές στον άνεμο](https://www.gutenberg.org/ebooks/28658), Grazia
    Deledda in Greek translation: a 40,000-character prose slice from body
    character 60,000 (467 sentences).
  - [Μαλβίνα](https://www.gutenberg.org/ebooks/38800): a 40,000-character prose
    slice from body character 120,000 (533 sentences). The edition is polytonic
    and its narration is Katharevousa-leaning.
- Stanza 1.15.1, Greek package `tokenize,mwt` `gdt`, `pos,lemma`
  `gdt_nocharlm`, `depparse` `gdt_greek-bert`, model version
  `stanza-1.15.0-gdt-accurate`. Modern Greek has no pinned Named-entity
  recogniser, so the samples carry no entities.
- Modern Greek normalization profile `modern-greek`/`9`, native tag scheme `gdt`.
- Measured: 2026-12-13.
- Regenerate: slice each book body between the Project Gutenberg markers, dump
  every sample through the production producer, then run the measurement test.
  `internal/gdex/measurement_greek_test.go` converts the dump with
  `analyzer.FromProto` and scores every candidate with both rubrics.

  ```sh
  STANZA_RESOURCES_DIR=<provisioned-model-dir> HF_HOME=<hf-cache> \
    HF_HUB_OFFLINE=1 PYTHONPATH=nlp/src:gen/python .venv/bin/python - <<'PY'
  import json
  import re
  from pathlib import Path
  from google.protobuf import json_format
  from mouseion_nlp import Producer

  corpus = json.loads(Path("nlp/tests/testdata/greek_golden_corpus.json").read_text(encoding="utf-8"))
  samples = {"el-golden": "\n\n".join(entry["text"] for entry in corpus["strings"])}
  for name, offset in (("kalamies", 60_000), ("malvina", 120_000)):
      text = Path(f"~/.cache/<local>/pg-{name}.txt").expanduser().read_text(encoding="utf-8")
      start = re.search(r"\*\*\* START OF THE PROJECT GUTENBERG EBOOK.*?\*\*\*", text)
      end = re.search(r"\*\*\* END OF THE PROJECT GUTENBERG EBOOK.*?\*\*\*", text)
      body = text[start.end() : end.start()]
      begin = body.index("\n\n", offset) + 2
      stop = body.rindex("\n\n", begin + 38_000, begin + 42_000)
      samples[f"el-{name}"] = body[begin:stop]
  for name, text in samples.items():
      out = Path.home() / ".cache" / "gdex-greek" / f"{name}.json"
      out.parent.mkdir(parents=True, exist_ok=True)
      out.write_text(json_format.MessageToJson(Producer().analyze(text, "el"), ensure_ascii=False), encoding="utf-8")
  PY

  GDEX_MEASUREMENT_ANALYSIS=$HOME/.cache/gdex-greek/el-golden.json \
    GOTMPDIR=$HOME/.cache/gotmp go test ./internal/gdex \
    -run TestMeasureGreekOverlay -v
  ```

  The Results section is that test's log, one run per sample. The `Malvina`
  slice starts and ends on paragraph breaks; the script above reproduces the
  same offsets.

## Method

- A candidate is an occurrence whose canonical lemma is vocabulary-eligible for
  Greek (`domain.OccurrenceEligible`) and whose token is not inside a person
  Named entity, mirroring selection. Each candidate is scored twice with the
  production gate: **generic** with `sentencequality.ScoreGenericSentenceQuality`
  and **overlay** with `sentencequality.ScoreSentenceQuality`.
- The Representative sentence is the worker's choice: the generic rubric orders
  accepted candidates by gate score then source position; the overlay orders
  them by descending GDEX score, then gate score, then source position.
- The German knock-out and deixis counts are controls: they run the German
  `gdex.ScoreSentenceQuality` on the same sentences and show why the overlay
  needs the pro-drop rule and the clitic-aware list. The pronoun control counts
  accepted sentences the German deixis marks deictic through a personal pronoun
  the Greek deixis leaves alone.
- Every changed choice is classified by structure as well as by reading: whether
  the target moved from a subordinate clause (`acl`, `advcl`, `ccomp`, `csubj`)
  to a main clause, and whether the sentence moved into the 10–20 token optimal
  length window. These are the two largest ranking factors the overlay reads.

### Limits

- The books are local 40,000-character samples, not whole Books and not the
  learner's actual vocabulary list. Only aggregates and reviewed rows are
  committed.
- No Book was analysed through persistence and HTTP. The analysis is the same
  producer output the service persists.
- The corpus is reviewed for vocabulary decisions, not for which sentence is the
  best representative; the reviewed rows below are this report's judgement.
- Greek has no pinned Named-entity recogniser, so the named-entity density never
  applies to these samples.
- The pinned analyzer mis-lemmatises some book forms (*γυάλλω*, *θάλω*,
  *κλάττω*, *αφίζω*), so a few changed candidates name a lemma the learner never
  meets. #3940 repairs the table; the representative for a repaired lemma will
  re-rank from its corrected occurrence.
- A sentence whose root is nominal, or whose finite verb attaches through a
  subordinate clause, fails the knock-out even when it is complete. The overlay
  inherits that German clause shape deliberately; the losses are listed below as
  an accepted limitation.

## Results

| Measure | Golden corpus | Kalamies | Malvina |
| --- | ---: | ---: | ---: |
| Sentences | 114 | 467 | 533 |
| Tokens | 1,448 | 8,471 | 8,071 |
| Sentences rejected by the German knock-out | 57 (50%) | 211 (45%) | 221 (41%) |
| Sentences rejected by the Greek knock-out | 5 (4.4%) | 59 (13%) | 51 (9.6%) |
| Sentences the German deixis marks deictic | 31 | 175 | 220 |
| Sentences the Greek deixis marks deictic | 20 | 59 | 75 |
| Sentences the German deixis marks through a pronoun the Greek deixis leaves alone | 16 | 126 | 157 |
| Eligible target lemmas | 384 | 1,494 | 1,720 |
| Candidate occurrences | 559 | 3,393 | 3,086 |
| Candidates accepted by the generic rubric | 524 | 2,881 | 2,824 |
| Candidates accepted by the overlay | 513 | 2,779 | 2,776 |
| Candidate sentences the overlay marks deictic | 85 | 514 | 549 |
| Lemmas with an accepted Representative under both rubrics | 356 | 1,281 | 1,579 |
| Lemmas whose Representative was dropped by the overlay | 11 | 36 | 28 |
| Lemmas whose Representative sentence changed | 35 | 190 | 192 |
| Changed choices whose target moved from a subordinate clause to a main clause | 15 | 75 | 81 |
| Changed choices whose target moved from a main clause to a subordinate clause | 0 | 11 | 10 |
| Changed choices whose sentence moved into the optimal length window | 5 | 78 | 81 |
| Changed choices whose sentence moved out of the optimal length window | 2 | 15 | 7 |
| Changed choices that replace a deictic generic sentence | 13 | 25 | 40 |

The German knock-out would reject 41–50% of the samples, in line with the
probe's 52%. The Greek pro-drop rule rejects only the verbless fragments and the
few complete sentences whose finite verb hangs off the root clause: 4.4% of
corpus sentences, 13% of the Kalamies sample and 9.6% of the Malvina sample.
Without the shared rule the German knock-out would reject half the corpus.

The clitic list is why the Greek deixis marks 20/59/75 sentences where the
German list marks 31/175/220. Most of that difference is the personal-pronoun
control above: the German list counts every weak object clitic as pointing at
the text, and the Greek list does not. The overlay's deictic penalty therefore
no longer pushes down almost every dialogue sentence. The #3926 probe's
119-sentence sample showed the same split: the German knock-out rejected 62, the
pro-drop rule rescued 55, and 30 of the 57 accepted sentences carried the
clitic penalty. These samples reproduce both corrections.

The deixis counts cover sentences the Greek knock-out accepts, so the German and
Greek lists are compared over the same sentences.

The overlay changes acceptance for 11 corpus candidates (2.1%), 102 Kalamies
candidates (3.5%) and 48 Malvina candidates (1.7%). It changes the
Representative for 35 of 367 accepted corpus lemmas (9.5%), 190 of 1,317
Kalamies lemmas (14%) and 192 of 1,607 Malvina lemmas (12%). The structural
counts are the reason to switch it on: 171 changed choices move the target into
a main clause against 21 the other way, and 164 move the sentence into the
optimal length window against 24 out. Most of the remaining changes are neutral:
two complete sentences of similar length are both usable examples.

## Reviewed spot checks

| Sample | Lemma | Generic rubric | Overlay | Verdict |
| --- | --- | --- | --- | --- |
| Corpus | *ξέρω* | „Θα 'ρθω αύριο, μα θα 'θελα να ξέρω τι ώρα ανοίγει το μουσείο.“ | „Δεν ξέρω πώς το έχασα, αλλά νομίζω πως το άφησα στο τρένο.“ | Better: the target is the main predicate of an optimally sized sentence |
| Corpus | *θάλασσα* | „Ήρθα στην Αθήνα το 2010, πήγα αμέσως στη θάλασσα και βγήκα το βράδυ με φίλους.“ | „Σ' αυτό το σπίτι μεγάλωσα, κι απ' το παράθυρο έβλεπα τη θάλασσα.“ | Better: the target is the direct object of the main verb, not an adverbial |
| Corpus | *έρχομαι* | „Ήρθα στην Αθήνα το 2010, πήγα αμέσως στη θάλασσα και βγήκα το βράδυ με φίλους.“ | „Δεν ήρθε ούτε καν να μας χαιρετήσει, ενώ εμείς τον περιμέναμε όλο το πρωί.“ | Neutral: both are complete main-clause examples |
| Corpus | *καφέ* | „Ο Νίκος έφυγε νωρίς, ενώ η Ελένη ήπιε έναν καφέ και έφαγε ένα γλυκό.“ | „Έλα ρε φίλε, πάμε για καφέ!“ | **Worse**: an exclamation replaces a complete narrative |
| Kalamies | *θέση* | „Ήθελε να πάει στο Νούορο όπου υπήρχε ένας διαχειριστής ενός ατμοκίνητου μύλου, φίλος του πατέρα του, που του είχε υποσχεθεί μια θέση.“ | „Να, η φιγούρα του «παλικαριού» είχε ήδη πάρει μέσα στη ζωή του την καλύτερη θέση, όπως στον κύκλο του χορού.“ | Better: the target leaves a relative clause for the main clause |
| Kalamies | *μέρα* | „Άδικα όμως τις μέρες που ακολούθησαν και για εβδομάδες οι αδελφές Πιντόρ περίμεναν τον ανιψιό.“ | „Το πανηγύρι διαρκούσε εννιά μέρες και οι τρεις τελευταίες ήταν όλο κυκλικούς χορούς με μουσικές και τραγούδια.“ | Better: the target is the subject of the main clause |
| Kalamies | *δυνατός* | „Ο Τζατσίντο έσπαζε τα καρύδια με τα δυνατά του χέρια και έστηνε το αυτί στα κουδουνίσματα των κοπαδιών που περνούσαν πίσω από το σπίτι.“ | „Θα πρέπει να ήσουν δυνατός στα νιάτα σου!» «Ναι, ήμουν δυνατός!“ | **Worse**: two quoted sentences persist as one and the stitched parse scores highest |
| Kalamies | *πλησιάζω* | „Καθώς ο Μιλέζος πλησίασε στην πόρτα και γελούσε με κάτι που ο ντον Πρέντου του έλεγε χαμηλόφωνα, ο Έφις αναφώνησε με αξιοπρέπεια.“ | „Η λάμψη της φωτιάς φώτιζε τις μυστηριώδεις μορφές τους όσο πλησίαζαν ανεβαίνοντας.“ | **Worse**: the target moves into a subordinate clause |
| Kalamies | *ντουλάπα* | „Η ίδια σκοροφαγωμένη ντουλάπα που επάνω της ήταν τοποθετημένα στη σειρά πορτοκάλια και λεμόνια…“ | „Σιωπηλή, σκουρόχρωμη φιγούρα μπροστά στο διάχυτο φως ανάμεσα στο παραθυράκι και στην ντουλάπα…“ | **Worse**: a longer, poetic sentence replaces a direct description |
| Malvina | *άνθρωπος* | „Η Κίττη με στενοχώριαν ανθρώπου που δεν έχει τα μέσα ναποφύγη επερχόμενον κακόν, υπέκυψε στο πεπρωμένο.“ | „Είδαν εμπρός τους ένα άνθρωπον γέροντα, ένα αόμματον.“ | Better: the target is the direct object, not a comparison |
| Malvina | *υποθέτω* | „Από τη στιγμή εκείνη εννόησε πλέον ότι εκείνος αυτήν αγαπούσε πράγματι και όχι την Κίττην, όπως υπέθετε.“ | „— Υποθέτετε λοιπόν, είπε μετά πικρίας ο κ. Έδμον, ότι δεν μπορώ τελοσπάντων να είμαι και σοβαρός από καμιά φορά;“ | Better: the target is the main verb, not a relative-clause verb |
| Malvina | *φροντίζω* | „Αυτή για να με προφυλάξη διά την Λαίδην Σούμεριλ θα φροντίση το ταχύτερο να εύρη κάποιον για να παντρέψη την Κίττη.“ | „Η ευγενής ψυχή σας λοιπόν δεν απαξιοί να φροντίζη και δι' εμένα!“ | **Worse**: the target moves into a subordinate construction |

Of these twelve reviewed rows, six improve, one is neutral and five are worse.
The worse rows are not the common case: the seeded audit below is the unbiased
sample.

### Seeded audit

The changed choices were sorted by lemma and every tenth one was reviewed: four
from the corpus, nineteen from each book, forty-two rows in total. Of those
forty-two, eight improved, thirty were neutral and four were worse. The four
worse rows are the stitched dialogue (*δυνατός*), a target moved into a
subordinate clause (*πλησιάζω*, *φροντίζω*) and a long poetic sentence that the
optimal-length factor still preferred (*ντουλάπα*). The ordinary case is a
neutral swap between two complete sentences, or a shorter main-clause sentence
in place of a long first occurrence.

## Losses

- **Golden corpus:** 11 lemmas lose their only Representative. All come from the
  two all-caps headlines (*Η ΕΛΛΑΔΑ ΕΙΝΑΙ…*, *ΑΘΗΝΑ: ΠΟΤΕ ΘΑ ΑΝΟΙΞΕΙ…*), whose
  parse has no finite verb (the tagger reads *ΕΙΝΑΙ* as a noun) and whose form
  is not a good vocabulary example anyway.
- **Kalamies:** 36 lemmas lose their only Representative. They come from long
  verbless descriptive or list sentences — „Το ίδιο κρεβάτι από σκουριασμένο
  σίδερο…“ (4 lemmas), „Οι ίδιοι τοίχοι ασβεστωμένοι…“ (3), „Να ακόμη, ανάμεσα
  στις δυο καλύβες…“ (2) — and from complete clauses whose finite verb hangs
  off a nominal root. The drop rate is 2.7% of the sample's lemmas.
- **Malvina:** 28 lemmas lose their only Representative, 1.7% of the sample's
  lemmas. They share the same shapes: nominal-root sentences (*Αλλά διατί
  τάχα; η καθαρότης… την έθετον…*) and short fragments (*Το τρυφερόν εκείνο και
  άδολον βλέμμα!*).

## What the numbers show

- The generic rubric cannot rank: every accepted candidate scores 110, so its
  Representative is the first occurrence. That is why 35/190/192 choices change
  even though the overlay only removes 11/102/48 candidates.
- The pro-drop rule is what makes the overlay usable. The German knock-out would
  reject 41–50% of the samples; with the shared rule the Greek knock-out rejects
  4–13%, and no complete main clause is rejected for dropping its subject.
- The clitic-aware deixis is a large correction: the German list marks
  31/175/220 sentences deictic, the Greek list 20/59/75. Most of the removed
  penalty is the weak object pronoun the German list counts.
- The structural counts, not the twelve hand-picked rows, are the decision
  evidence: the overlay moves targets out of subordinate clauses and sentences
  into the optimal length window by roughly eight to one.
- The losses share one cause: a complete sentence whose finite verb is not at
  the root or a direct dependent is rejected, so a lower-scoring rival becomes
  the Representative. That is the German clause shape the ticket inherits;
  loosening it is a separate decision. The stitched-dialogue row is a producer
  boundary defect for a later repair, not a ranking rule.
- On balance the overlay produces better Representative sentences, so it is
  switched on for Greek. German, Italian and French scoring is unchanged;
  `GateVersion` is 6.

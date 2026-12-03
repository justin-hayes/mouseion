# Linguistic Design Notes

Mouseion treats each book a learner wants to read as a small annotated corpus.
These notes describe the linguistic decisions behind that corpus: what counts
as the text, what counts as a word, how coverage is measured, how vocabulary
and example sentences are chosen, where dictionary and model evidence come
from, and how the results are evaluated. Each section links to the feature
specification and the architecture decision record (ADR) that govern it. For the
software architecture, see [ARCHITECTURE.md](../ARCHITECTURE.md).

## 1. The text

**Unit of analysis.** An EPUB is extracted in spine order into readable units
(chapters or sections), each keeping its title, declared landmarks, and
character offsets into the source. Every token later produced by analysis
points back to an exact span in a specific unit of a specific content revision,
so any statistic or example sentence can be traced to its place in the book
([spec](features/epub-analysis-scope.md)).

**Main text versus paratext.** Front matter, bibliographies, indexes,
glossaries, and colophons inflate a book's vocabulary without being part of
the work being read. Mouseion selects the main text from the EPUB 3 landmarks
a publisher declares: from the unit marked `bodymatter` up to the first
back-matter unit. Notes, endnotes, and appendices are deliberately kept,
because learners often read them. Selection is fail-safe: if no unit or more
than one unit is marked as body matter, or the main-text run would be empty,
the whole book is analyzed. Boundaries are judged at whole-document
granularity, so the selector can keep some ancillary text but never drops a
later body document. The
selection algorithm is versioned in the analysis identity, so a change produces
a new, distinguishable analysis rather than silently altering an old one
([spec](features/main-text-selection.md),
[ADR 0066](adr/0066-main-text-selection-from-epub-structure.md)).

## 2. Annotation

Text is annotated by [Stanza](https://stanfordnlp.github.io/stanza/) 1.15 into
[Universal Dependencies](https://universaldependencies.org/) categories:
tokenization, multi-word-token expansion where the language needs it, universal
part-of-speech (UPOS) tags, morphological features, lemmas, and basic
dependency relations.

| Language | Pipeline | Native tag scheme |
| --- | --- | --- |
| German (`de`) | Stanza default package: tokenize, multi-word-token expansion, POS, lemma, dependency parse | STTS (`stts`) |
| Italian (`it`) | Stanza default package: tokenize, multi-word-token expansion, POS, lemma, dependency parse | ISDT (`isdt`) |
| French (`fr`) | Stanza combined package: tokenize, multi-word-token expansion, POS, lemma, dependency parse ([ADR 0102](adr/0102-french-language-support.md)) | none |
| Modern Greek (`el`) | Greek Dependency Treebank (GDT) models with multi-word-token expansion, and the [Greek-BERT](https://huggingface.co/nlpaueb/bert-base-greek-uncased-v1) dependency parser | GDT (`gdt`) |

The Greek choice followed a survey of available Modern Greek tools
([research](research/modern-greek-nlp.md),
[ADR 0073](adr/0073-modern-greek-language-support.md)). Multi-word-token
expansion matters for Greek because contractions such as *στο* and *στην*
combine a preposition with an article (*σε* + *το*); the expanded words are
counted separately, so neither inflates the other's frequency. German (*zum*,
*im*), Italian (*della*, *dirglielo*) and French (*du*, *au*) Multiword tokens
are expanded the same way.

**Sentence boundaries and German ordinals.** German writes an ordinal as
digits or a Roman numeral plus a period (*des 14. Jahrhunderts*, *am 3. Mai*,
*Karl IV.*). Stanza's German tokenizer keeps `14.` as one token but, when a
capitalised noun follows, may still end the sentence after it, so a Study
card would end "…die Zeitgenossen des 14." The producer therefore rejoins the
two sentences at the tokenizer boundary (`merge_german_ordinal_sentences`,
before the syntactic processors run; German only). The rule: when a sentence's
last token is digits or a Roman numeral plus `.`, and the next sentence starts
with a lower-case word, a month name, or a noun that routinely follows an
ordinal (*Jahrhundert*, *Jahr*, *Mal*, *Weltkrieg*, *Klasse*, *Auflage* and a
few similar), the sentences are one. A real sentence end after a number is
tokenized `14` `.` and is never merged ("Es waren 14. Dann kam der Winter."
stays two sentences). Evidence: with the pinned German tokenizer, "des 14.
Jahrhunderts" was the only split among a probe of dates, regnal numbers and
true ends, and only when its sentence opened a paragraph; the same sentence in
running text, and the other probes (*am 3. Mai 1348*, *Karl IV. starb*), were
already whole. In running text, though, the tokenizer cuts the same phrase
differently: it splits the period off (`des 14` `.` | `Jahrhunderts`), exactly
as it tokenizes a true end. So the split form is rejoined too, but only when
an article or an article-bearing preposition (*der*, *des*, *dem*, *den*,
*die*, *das*, *am*, *im*, *vom*, *zum*, *zur*, *beim*, *ins*, *ans*, *aufs*)
stands before the number and the next sentence starts as above: no German
sentence ends on *des 14.*, while a year can (*bis 1918. Mai war …*, *im Jahr
1348. Jahrhunderte später …* stay two sentences). Merging moves tokens only:
the sentence text and every token's source span stay exact (the ordinal's span
is `14.`, or `14` and `.` when the tokenizer split them; tokens are never
fused), while a lexical surface drops the edge period like any other token's
(`14`). Limits: the follower list is closed, so an ordinal before another
capitalised noun (*der 5. Straße*, *Karl IV. Sein Sohn*) is cut where the
tokenizer cuts it, and an ordinal that truly ends a sentence before a month or
listed noun is wrongly joined. Italian
and Modern Greek write ordinals without a trailing period (*XIV secolo*,
*14ο*), so the rule does not apply to them. Each change to the rule bumps the
German normalization version, so Books analysed earlier are offered an Analysis update
([ADR 0107](adr/0107-analysis-pipeline-identity-and-analysis-updates.md)).

Named entity recognition, constituency parsing, coreference, sentiment and
language identification are not run; [ADR 0148](adr/0148-named-entities-from-the-analysis.md)
proposes named entities and records why the others are deferred.

The full annotation is persisted: surface form, the analyzer's raw lemma, the
canonical lemma, UPOS, the language-specific Native tag when the analysis
records a scheme, morphological features, dependency relation and head, and
source offsets. Everything downstream (coverage, selection, the
concordance, sentence scoring, and learner review) reads this stored corpus
instead of re-running the models
([ADR 0059](adr/0059-persisted-normalized-corpus-for-concordance.md),
[ADR 0060](adr/0060-persist-dependency-parses.md)).

## 3. What counts as a word

A vocabulary item is identified by **(language, canonical lemma, UPOS)**
([ADR 0005](adr/0005-vocabulary-identity-normalization-ranking.md)). The same
spelling with a different part of speech is a different item. The canonical
lemma comes from a versioned, per-language normalization profile applied to
the analyzer's lemma; the raw lemma is kept alongside it.

**German.** The profile `german-standard-post-1996` lowercases lemmas and
applies a small, reviewed table of equivalences from documented pre-1996
spellings to their reformed forms (*daß* → *dass*, *Fluß* → *Fluss*,
*Schloß* → *Schloss*). The authority is the official *Regelwerk* of the Rat für
deutsche Rechtschreibung. The table is deliberately not a general rule: modern
*ß* after long vowels (*Straße*) and distinct lexemes (*Maße* vs. *Masse*)
must not collapse, and each new mapping needs a fixture, a source citation, and
a profile-version review. One JSON file feeds both the Go runtime and the
Python dictionary-index builder, and a shared parity fixture keeps them
identical ([ADR 0065](adr/0065-german-pre-1996-sharp-s-canonicalization.md)).

**German separable verbs.** In *Er fängt morgen mit der Arbeit an*, the
lemmatizer returns *fangen* for *fängt* and treats *an* as a separate token.
Counted that way, the learner would study *fangen* ("catch") instead of
*anfangen* ("begin"). The NLP producer reattaches a particle to its verb when
the dependency parse marks it `compound:prt` *and* its surface form is in a
closed list of 49 separable prefixes. The relation alone isn't enough,
because it doesn't reliably separate particles from free adverbs and
homographs. When Stanza instead tags the particle `ADV`/`advmod`, the producer
recovers the full lexeme only for an explicit, reviewed particle-and-verb
evidence pair (for example *fern* + *sehen* → *fernsehen*); a clause-final
position and the table, not the relation alone, are the guards. The verb's
canonical lemma becomes the full lexeme (*anfangen*, *fernsehen*), and the
particle is excluded from candidates and included in the card's bolded target
([spec](features/separable-verb-lemmatization.md),
[ADR 0061](adr/0061-german-separable-verb-lemmatization.md),
[ADR 0113](adr/0113-german-advmod-separable-verb-recovery.md)).

**Modern Greek.** The `modern-greek` profile applies Unicode NFC normalization
and full case folding, which also unifies final *ς* with medial *σ*. It is
deliberately **accent-sensitive**: the tonos distinguishes words in Greek
(*πότε* "when?" vs. *ποτέ* "never"), so stripping accents would merge distinct
lexemes.

**Ancient Greek.** The `ancient-greek` profile (version 1) keeps accents,
breathings, diaeresis and iota subscript significant: Unicode NFC, then *simple*
Unicode lowercase (not full case folding), then final *ς* → *σ*, then NFC
again. Simple lowercase is deliberate, because full case folding would expand
an iota subscript into an adscript *ι* and merge distinct words. Only canonical
equivalence unifies spellings, so oxia and tonos, or NFC and NFD input, give
one key while acute and grave stay apart. The profile is pinned to Unicode
17.0.0. It is a **dedicated-profile language**: profile resolution and version
lookup never fall back to the generic case-fold profile, and a caller with its
own fallback branch reports *grc* as unsupported instead. *grc* and Modern
Greek *el* stay separate.

**Italian** and other unregistered languages use Unicode NFC normalization with
case folding.

**Learner corrections.** Analyzers make mistakes, and the corpus is
immutable, so corrections are stored as an owner-scoped layer of decisions
about individual occurrences (identified by their source span). A learner can
assign a different lemma or exclude an occurrence; the *effective* vocabulary
is the analysis plus these decisions. A conservative detector flags only
occurrences whose lemma is missing from the local dictionary *and* for which
sentence-level evidence supports a competing lemma that would affect recurring
vocabulary. A missing dictionary entry alone never triggers a flag
([spec](features/lemma-review-and-correction.md),
[ADR 0081](adr/0081-learner-owned-occurrence-lemma-corrections.md)).

## 4. Measuring coverage

Reading research commonly places comfortable unassisted reading at roughly
95–98% coverage of a text's running words. Mouseion reports coverage against
the learner's own vocabulary, using an explicit and reproducible definition
([ADR 0025](adr/0025-analysis-coverage-threshold-metrics.md)):

- An **analyzable token** is an occurrence kept by the analysis and selection
  filters; punctuation, proper names, and stop words are excluded. The
  denominator is the total number of analyzable tokens.
- **Known-token coverage** is the share of analyzable tokens whose identity the
  learner knows. Words that only appeared in generated decks are never counted
  as known.
- **Threshold investment** answers "how many new words to reach 95%, 97%, or
  99%?" It orders eligible unknown identities by descending frequency in the
  book (ties broken lexically) and takes the shortest prefix whose occurrences
  reach the target. The comparison uses integer arithmetic, so rounding never
  changes the answer. If a target cannot be reached, it is reported as
  unreachable rather than approximated.

A structural profile of the text (sentence count, median and 90th-percentile
sentence length, long sentences) is reported alongside, without being combined
into a single "difficulty" score that the data can't support
([ADR 0026](adr/0026-structural-text-profile.md)).

## 5. Choosing vocabulary

Deck candidates are **content words** (NOUN, VERB, ADJ, ADV) that recur:

- at least **three** occurrences in the book, or
- exactly **two** in the book and at least **ten** across the learner's other
  analyzed books in the same language, so a word that is rare here but common
  in the learner's reading still qualifies.

Known vocabulary and the vocabulary reserved by the current reading are
excluded. Cards are ordered by each word's first appearance in the book, so
studying the deck follows reading order
([ADR 0048](adr/0048-frequency-floor-deck-selection.md),
[ADR 0085](adr/0085-reading-owned-book-vocabulary.md)). Starting a book
freezes its eligible vocabulary as a snapshot; finishing it marks that snapshot
as known. Generating cards never does: having been shown a card is not
evidence of knowing the word ([ADR 0036](adr/0036-primary-goal-justified-graduation.md),
[ADR 0078](adr/0078-book-dispositions-and-current-reading.md)).

## 6. Choosing example sentences

Each card shows one complete sentence from the book with the target word in
bold ([ADR 0029](adr/0029-recognition-card-sentence-presentation.md)). Choosing
that sentence is the lexicographic problem of selecting good dictionary
examples. Mouseion adapts the rule-based
[GDEX](https://github.com/zentrum-lexikographie/gdex) approach
(Good Dictionary Examples, as implemented for German at the Zentrum für
digitale Lexikographie der deutschen Sprache), computed over the persisted
parses ([spec](features/sentence-quality-scoring.md),
[ADR 0062](adr/0062-derived-sentence-quality-scoring.md)):

- **Knock-out criteria** reject a sentence outright: no finite verb with a
  subject in the main clause (a fragment), wrong length, broken boundaries, structural
  noise, or a missing target.
- **Gradual criteria** rank the remainder. A sentence is penalized when the
  target sits only in a subordinate clause, when it relies on deictic words
  that need outside context (German space, time, and sentence-initial deixis),
  or when it is dense with named entities. It is rewarded for falling in an
  optimal length window.
- The knock-out and gradual halves have equal weight, as in GDEX. Source order
  breaks ties, so the choice is deterministic. The score and reasons are
  recorded on the deck manifest for each card.

German has the language-specific resources; Italian and Greek use the generic
rubric until their own deixis lists exist. Because scoring is derived at
export time from stored parses, a rubric change applies to existing analyses
without re-running NLP.

## 7. Dictionary and model evidence

**Dictionary.** Glosses and morphology come from an index derived from
[Kaikki.org](https://kaikki.org/)'s Wiktextract dumps of Wiktionary, filtered
to German, Italian, Modern Greek, and Ancient Greek. Each entry carries senses,
gender, article, plural, and IPA; German verbs also get principal parts
(*geht · ging · gegangen*). Ancient Greek entries keep one row per source
entry, and the server derives their `ancient-greek/1` key when it opens the
index, so two homographs that share a lemma and part of speech both reach a
card's meaning evidence. The index records its provenance: dump date,
extraction date, Wiktextract commit, source, and license (CC BY-SA 4.0 / GFDL).
That makes any card's dictionary evidence traceable to a dated source
([spec](features/dictionary-gloss-enrichment.md),
[ADR 0064](adr/0064-dictionary-enrichment-provider.md),
[ADR 0067](adr/0067-recognition-card-morphology-presentation.md),
[ADR 0068](adr/0068-recognition-card-meaning-and-form-presentation.md)).

**Contextual glosses.** A dictionary lists senses; a reader needs the sense
*in this sentence*. For each card, an LLM receives the lemma, the target form,
the one example sentence, and a bounded, frozen set of Wiktionary senses with
stable IDs. It returns a short English gloss for that use and cites the senses
supporting it, or states that the gloss is inferred from context. Cited IDs are
validated. If no defensible gloss is possible, the card is omitted and
reported rather than guessed
([spec](features/contextual-gloss-preparation.md),
[ADR 0079](adr/0079-contextual-glosses-require-llm.md)).

**Alignment.** The same call translates the whole sentence and proposes which
English words correspond to the target, which may be a discontinuous span such
as a separable verb. The proposal is validated: each excerpt must occur
exactly once, in order, with word boundaries, without covering the whole
sentence. An invalid proposal is discarded in full, and the translation is
shown without emphasis
([ADR 0080](adr/0080-llm-proposed-english-target-alignment.md)).

**What models do not decide.** No model output changes a vocabulary identity,
a coverage figure, or which words are selected; those come from the
annotation, the normalization profiles, and the rules above. Only the lemma,
target form, one sentence, and public dictionary evidence leave the
installation; book titles, full texts, and reading history do not
([ADR 0007](adr/0007-enrichment-providers-caching-privacy.md)).

## 8. Concordance

The concordance is a keyword-in-context (KWIC) view over the persisted corpus:
every occurrence of a lemma across the learner's current analyses in one
language. The current reading comes first, then the other books in title
order, and each line can be expanded to the full sentence or opened for study
with its token and dependency evidence. It
queries canonical lemmas and UPOS directly, so a German separable verb is
found under *anfangen* whether it appears as *anfangen* or *fängt … an*
([spec](features/concordance-foundation.md),
[ADR 0083](adr/0083-concordance-server-rendering-and-htmx-4.md),
[ADR 0086](adr/0086-reading-working-desk-hidden-visibility-and-concordance.md)).

## 9. Evaluation and limitations

**Measured.** The separable-verb rule is evaluated by a script that runs the
real producer over a committed public-domain sample: a 99-sentence excerpt
(2,090 tokens) from Goethe's *Die Leiden des jungen Werther*. On that sample, it made 10
reattachments, accepted 11 particle observations, skipped 2 candidates outside
the prefix list, recorded no `advmod` particle recoveries, and one reattachment
was marked debatable on review. The report records the sample's hash and the
Stanza version, counts `advmod` recoveries alongside the skipped-particle
observations, and can be regenerated
([evidence](evidence/german-separable-verb-precision.md)). The contextual-gloss
and alignment contracts have deterministic fixture certification; a review of
the configured model's output is pending ([review](reviews/english-target-alignment.md)).

**Known limitations.**

- Lemmas are only as good as the models. Errors are visible in the
  concordance and correctable per occurrence, but they are not detected
  exhaustively. For example, the Greek pipeline lemmatizes *είδα* ("I saw")
  as *έδαι* rather than *βλέπω*; suppletive forms like this are hard for a
  lemmatizer to recover from the surface form.
- Proper names are excluded by UPOS tag only. Names tagged as common nouns can
  reach a deck.
- Main-text selection reads EPUB 3 landmarks only; EPUB 2 `guide` references
  are not used, so such books are analyzed whole.
- The separable-verb evaluation is small and covers one late-18th-century
  text; precision on other registers and periods is not yet measured.
- "Known" vocabulary is modeled, not verified: finishing a book marks its
  snapshot as known without testing recall.
- GDEX resources exist for German only.

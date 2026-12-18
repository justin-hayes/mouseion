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
part-of-speech (UPOS) tags, morphological features, lemmas, basic dependency
relations, and, for German, Italian and French, named entities.

| Language | Pipeline | Native tag scheme |
| --- | --- | --- |
| German (`de`) | Stanza default package: tokenize, multi-word-token expansion, POS, lemma, dependency parse, NER (`germeval2014`) | STTS (`stts`) |
| Italian (`it`) | Stanza default package: tokenize, multi-word-token expansion, POS, lemma, dependency parse, NER (`fbk`) | ISDT (`isdt`) |
| French (`fr`) | Stanza combined package: tokenize, multi-word-token expansion, POS, lemma, dependency parse, NER (`wikinergold_charlm`) ([ADR 0102](adr/0102-french-language-support.md)) | none |
| Modern Greek (`el`) | Greek Dependency Treebank (GDT) models with multi-word-token expansion, and the [Greek-BERT](https://huggingface.co/nlpaueb/bert-base-greek-uncased-v1) dependency parser | GDT (`gdt`) |

The Greek choice followed a survey of available Modern Greek tools
([research](research/modern-greek-nlp.md),
[ADR 0073](adr/0073-modern-greek-language-support.md)). Multi-word-token
expansion matters for Greek because contractions such as *στο* and *στην*
combine a preposition with an article (*σε* + *το*); the expanded words are
counted separately, so neither inflates the other's frequency. German (*zum*,
*im*), Italian (*della*, *dirglielo*) and French (*du*, *au*) Multiword tokens
are expanded the same way. The analysis keeps the written token and its words,
and when a study target is a word inside one, its sentence is anchored to the
whole written form (*dirglielo*) while the word (*dire*) stays the target
([ADR 0150](adr/0150-a-target-inside-a-multiword-token-anchors-to-its-written-form.md)).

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

**Named entities.** Each entity is a typed span of one or more words: person,
place, organisation or other. Modern Greek has no pinned NER package, and
imported Ancient Greek and Latin analyses carry no entities, so for them the
`PROPN` part of speech is the only signal. A hand-checked sample of literary
text measured precision at 88.5% for German, 84.3% for Italian and 81.6% for
French ([evidence](evidence/ner-probe.md),
[ADR 0148](adr/0148-named-entities-from-the-analysis.md)). Constituency
parsing, coreference, sentiment and language identification are not run.

The full annotation is persisted: surface form, the analyzer's raw lemma, the
canonical lemma, UPOS, the language-specific Native tag when the analysis
records a scheme, morphological features, dependency relation and head, source
offsets, Multiword tokens and Named entities. Everything downstream (coverage,
Study, the concordance and sentence scoring) reads this stored corpus instead
of re-running the models
([ADR 0059](adr/0059-persisted-normalized-corpus-for-concordance.md),
[ADR 0060](adr/0060-persist-dependency-parses.md)).

## 3. What counts as a word

A vocabulary item is identified by **(language, canonical lemma, UPOS)**
([ADR 0005](adr/0005-vocabulary-identity-normalization-ranking.md)). The same
spelling with a different part of speech is a different item. The canonical
lemma comes from a versioned, per-language normalization profile applied to
the analyzer's lemma; the raw lemma is kept alongside it.

**Profile versioning.** Every registered profile version keeps the canonical
output it shipped with, because a stored analysis records the profile name and
version that derived its canonical lemma ([ADR 0107](adr/0107-analysis-pipeline-identity-and-analysis-updates.md)).
`nlp/testdata/canonicalization_frozen.jsonl` pins an input and expected
canonical output for every registered version of every language, and both the
Go canonicalization tests and the Python producer tests check it in the default
suite. A change that alters any registered version's output fails that check;
new rules belong to a new active version only. Retiring a version from active
to historical requires its frozen rows to be present in the fixture, including
every closed-table entry the version introduced and a row showing the previous
version did not apply it. Historical rows are never edited to match a new
implementation.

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
closed list of separable prefixes. The relation alone isn't enough,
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

**German Adjectival-noun collisions.** A noun formed from an adjective keeps
adjective endings (*der Reiche*, "the rich"), and when its stem is also a real
noun (*das Reich*, "empire") the analyzer gives it the real noun's lemma. The
producer moves a token to the Adjectival noun's weak lemma only through a
reviewed table, every row of which is a code change and a review
([ADR 0172](adr/0172-german-adjectival-nouns.md)). Each row carries the noun's
gender and its inflected forms with their case and number. A `NOUN` token whose
canonical lemma is in the table moves only when no reading of its surface as
that noun survives the determiner before it and the surface is a weak or strong
form of the Adjectival noun. With no determiner every reading survives, so a
bare surface the noun can carry (*Armen*, dative plural) stays on the analyzer's
lemma; a surface that is no reading of the noun at all (*Armer*) can still move.
Otherwise it keeps the analyzer's lemma, and the raw lemma is always kept. A
maintainer builds the proposal for that table by running
`nlp/scripts/propose_german_adjectival_noun_collisions.py` on the pinned Kaikki
dump:

    PYTHONPATH=nlp/src:gen/python .venv/bin/python \
      nlp/scripts/propose_german_adjectival_noun_collisions.py \
      --input <kaikki.jsonl.gz> --output <proposal.json>

Each proposed row carries the colliding noun's canonical lemma, its gender, its
declension forms by case and number, and the Adjectival noun's weak lemma
(*Reich* → *reiche*). It proposes nothing when the weak lemma is the noun's own
(*die Weise*). The pinned dump does propose *gut*, through a masculine *Guter*;
that row was held back for lack of precision evidence and because its common
Adjectival noun, the abstract neuter *das Gute*, is outside ADR 0172's first
table. The file is a proposal only; a person reads every row
before any of it enters the producer's table. The German normalization version
moved from 13 to 14, so Books analysed earlier are offered an Analysis update
(ADR 0107). German capitalizes a noun, so a lowercase word the analyzer tags
`NOUN` — an attributive adjective whose noun is elided — stays on its lemma;
the precision measurement that found and fixed that case is
[German Adjectival-noun recovery](evidence/german-adjectival-noun-recovery-precision.md).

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

**Italian.** The `italian` profile applies Unicode NFC normalization and full
case folding while keeping accents significant, folds U+2019 to the ASCII
apostrophe and strips edge decoration in the canonical lemma only, corrects the
closed grave-for-acute accent table from version 11, and expands the closed
apostrophe-apocope table from version 13. Analyses stamped with the shared
`unicode-casefold` profile's `1.5.0` version predate the dedicated profile and
keep the language-neutral output. Other unregistered languages use Unicode NFC
normalization with case folding.

**Learner corrections.** Analyzers make mistakes, and the corpus is
immutable, so corrections are stored as an owner-scoped layer of decisions
about individual occurrences (identified by their source span). A learner can
assign a different lemma or exclude an occurrence; the *effective* vocabulary
is the analysis plus these decisions. Nothing flags occurrences in advance: a
learner who meets a wrong word in Study reports it, previews and confirms the
correction on that occurrence, and is offered the other occurrences in the
Corpus with the same surface and source lemma. When a Book is reanalysed, a
decision carries over to the same word (same source span, surface and source
lemma) in the new analysis
([spec](features/study.md),
[ADR 0081](adr/0081-learner-owned-occurrence-lemma-corrections.md),
[ADR 0126](adr/0126-analysis-updates-carry-decisions-onto-identical-tokens.md)).

## 4. Measuring coverage

Reading research commonly places comfortable unassisted reading at roughly
95–98% coverage of a text's running words. Mouseion reports coverage against
the learner's own vocabulary, using an explicit and reproducible definition
([ADR 0025](adr/0025-analysis-coverage-threshold-metrics.md),
[ADR 0136](adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)):

- An **analyzable token** is an occurrence kept by the analysis and selection
  filters; punctuation, proper names, and stop words are excluded. Excluded
  occurrences stay in the total, and words the learner has Discarded leave it.
  The denominator is the total number of analyzable tokens.
- **Mature coverage** is the share of analyzable tokens whose effective
  vocabulary identity is Mature in Study, so confirmed Lemma corrections apply.
  It is the only claim of knowledge: a word that merely appeared in a Study
  batch is not counted. A lighter second figure also counts words in study.
- A Book is placed in a **coverage band** by exact integer comparison, at least
  99%, 97% to 99%, 95% to 97%, or below 95%, so rounding never changes the band.
  The Book shows how many more Mature occurrences reach the next band. A Book
  with no analyzable tokens has no comparison rather than zero coverage.

A structural profile of the text (sentence count, median and 90th-percentile
sentence length, long sentences) is reported alongside, without being combined
into a single "difficulty" score that the data can't support
([ADR 0026](adr/0026-structural-text-profile.md)).

## 5. Choosing vocabulary

Study draws its words from the **Corpus**, the analyzed Books the learner
has in Reading in one language, Read Books included. A word is a candidate when
its occurrence is a **content word** (NOUN, VERB, ADJ or ADV) with a valid
lemma, and is none of these:

- a separable-verb particle, which belongs to its verb's full lemma;
- a function word of its language, such as French *ne* and *pas*, or an Ancient
  Greek or Latin adverb that only structures a sentence;
- a word inside a person entity, where the analysis records entities.

There is no frequency floor: a word that occurs once is a candidate. New words
come first by the reading-driven tiers of ADR 0156, and finally by frequency
across the whole Corpus. Starting
or finishing a Book changes nothing in Study. Idioms found from dictionary
evidence are Study items alongside words and do not change coverage
([ADR 0136](adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md),
[ADR 0137](adr/0137-idioms-are-study-items.md),
[ADR 0156](adr/0156-reading-driven-new-words.md)).
Knowing a word means it is Mature: its review interval has reached 21 days. A
word becomes Mature only through graded reviews; Already known is retired (ADR
0202), and nothing else, finishing a Book included, marks a word as known, and
having been shown a word is not evidence of knowing it.

### Idiom entries

An Idiom is selected from dictionary evidence rather than from the Corpus
alone. The index keeps two-to-four-word entries that have at least one ordinary
sense, and drops entries made up only of form-of or alt-of senses, proper names,
and entries whose only sense is Wiktionary's literal-use marker. German adds
two selection rules (ADR 0158 §3-4), both German-only:

- A German entry whose every word is a function word (a determiner, pronoun,
  preposition, conjunction, particle, or *sein*, *haben* or *werden*) is a
  frame, not an Idiom. The reviewed list is `nlp/german_function_words.json`.
- German Idiom placeholders (*jemanden*, *jemandem*, *jemand*, *jemandes*,
  *etwas*, *sich*, *einen*, *einem*) are part of the headword for display but
  are never matched and do not count toward the two-to-four-word limit. An
  entry needs at least one content word besides its verb, so *zu etwas kommen*
  is not an Idiom whatever label Wiktionary gives it.

A reviewed denylist in `nlp/reviewed_idioms.json` removes matching Wiktionary
entries by headword and language; the German list starts with *ich bin Jude*
and *just for fun*. German demonyms such as *Bad Kissingerin* are dropped by
Wiktionary's `demonym` tag or `de:Demonyms` category instead. Italian, Greek and
French keep their entries unchanged.

## 6. Choosing example sentences

Each Study card shows one complete sentence from the book with the target word
in bold ([ADR 0029](adr/0029-recognition-card-sentence-presentation.md)); a
target inside a Multiword token bolds the whole written form, and a word inside
a Named entity is never the target. Choosing that sentence is the
lexicographic problem of selecting good dictionary examples. Mouseion adapts the rule-based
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
  or when it is dense with named entities, each entity span counting once. It
  is rewarded for falling in an optimal length window.
- The knock-out and gradual halves have equal weight, as in GDEX. Source order
  breaks ties, so the choice is deterministic.

German has the language-specific resources; Italian and Greek use the generic
rubric until their own deixis lists exist. Because scoring is derived from
stored parses when Study prepares a word's material, a rubric change applies
to existing analyses without re-running NLP. When an Analysis update changes a
word's sentence, for example one that is now whole where it was cut, Study
replaces the material from the same occurrence in the new analysis and keeps
the word's progress
([ADR 0154](adr/0154-study-material-follows-its-occurrence-across-analysis-updates.md)).

## 7. Dictionary and model evidence

**Dictionary.** Glosses and morphology come from an index derived from
[Kaikki.org](https://kaikki.org/)'s Wiktextract dumps of Wiktionary, filtered
to German, Italian, French, Modern Greek, and Ancient Greek, with the
Liddell-Scott-Jones lexicon for Ancient Greek and Lewis & Short for Latin
compiled into the same index from operator-supplied files. Each entry carries
senses,
gender, article, plural, and IPA; German, Italian and Modern Greek verbs also get
principal parts (*geht · ging · gegangen*, *vado · andai · andato · essere*,
*έγραψα · γράφτηκα*). Ancient Greek entries keep one row per source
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
validated. If no defensible gloss is possible, the word gets no Study material
rather than a guess. For Ancient Greek and Latin, the call also receives the
passage context and must cite at least one dictionary sense
([ADR 0138](adr/0138-study-for-source-evidence-languages.md))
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
language, the Corpus. The Current reading comes first, then the other books in
title order, and each line can be expanded to the full sentence or opened for study
with its token and dependency evidence. It
queries canonical lemmas and UPOS directly, so a German separable verb is
found under *anfangen* whether it appears as *anfangen* or *fängt … an*
([spec](features/concordance-foundation.md),
[ADR 0083](adr/0083-concordance-server-rendering-and-htmx-4.md),
[ADR 0086](adr/0086-reading-working-desk-hidden-visibility-and-concordance.md)).

## 9. Evaluation and limitations

**Precision evidence.** Recovery precision reports are reproducible
measurements over real prose; they commit provenance, counts and reviewed
sample rows, never the measured book text. A report claims a precision
percentage only when its reviewed sample has at least **15 reviewed rewrites**
and every lemma on the rule's closed list has at least one reviewed rewrite.
When either condition fails, the report states **"insufficient sample"** in
place of the percentage, with the reviewed count and the uncovered lemmas
that fell short. The shared gate lives in
`nlp/src/mouseion_nlp/precision_evidence.py`, so new recovery reports inherit
the same rule.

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
- Names are excluded by UPOS tag, and by Named entity where NER runs (German,
  Italian, French; precision of 82–89% on the sample above). A name the tagger
  calls a common noun and the model misses can reach Study, and Modern Greek
  and the imported classical texts have no entities at all. Words inside
  place, organisation and other entities stay vocabulary on purpose.
- Main-text selection reads EPUB 3 landmarks only; EPUB 2 `guide` references
  are not used, so such books are analyzed whole.
- The separable-verb evaluation is small and covers one late-18th-century
  text; precision on other registers and periods is not yet measured.
- Knowledge is inferred from review grades. A word is Mature when its review
  interval reaches 21 days, so coverage rests on the learner's answers in Study
  and on historical Already-known answers recorded before ADR 0202, not on a
  separate test of recall.
- GDEX resources exist for German only.

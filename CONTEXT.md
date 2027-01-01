# Mouseion

Mouseion is a self-hosted reading environment for the languages of classical
philology: Ancient Greek and Latin, and German, French, Italian and Modern Greek
([ADR 0110](doc/adr/0110-philological-reading-competence-boundary.md)).
A learner finds texts in one Catalog, which holds the curated Classical catalog,
and pushes the books of their own Calibre libraries to Mouseion. Both become a
personal library; Mouseion analyzes each Book according to its declared EPUB structure, and studies
the vocabulary of the Books they read in Study.

This glossary is the project's ubiquitous language: each term below names one
concept and is used with that meaning in code, interface text, and
documentation. Each entry gives the definition and, under _Avoid_, the
synonyms that are deliberately not used.

**Status notes.** [ADR 0078](doc/adr/0078-book-dispositions-and-current-reading.md)
recorded the disposition and current-reading contract, as amended by ADR 0136
below; [ADR 0153](doc/adr/0153-book-reading-state-is-a-projection.md) replaced
it: a Book's bucket and the Current reading are projections of Reading events
and Device facts.
[ADR 0072](doc/adr/0072-goal-owned-vocabulary-and-journey-forecast.md)
records the historical Goal and ordered-Journey model.
[ADR 0079](doc/adr/0079-contextual-glosses-require-llm.md) records the
implemented contextual Gloss vocabulary below;
[ADR 0112](doc/adr/0112-gloss-is-lemma-sense-in-citation-form.md) records the
citation-form Gloss definition, whose implementation is pending.
[ADR 0117](doc/adr/0117-one-catalog-my-books-holds-chosen-books.md) (accepted)
defines **Catalog**, **Catalog index**, **Catalog entry**, **Book**, **Book
disposition**, **Book workflow bucket**, **Reading** and **Previously read**
below, and retires **Inbox** and **Hidden**. Reading, which that ADR called My
Books, holds only chosen Books. (Catalog sync and the Catalog index it
maintained are retired, ADR 0147.)
ADRs [0122](doc/adr/0122-ancient-greek-native-agdt-syntax.md)–[0126](doc/adr/0126-analysis-updates-carry-decisions-onto-identical-tokens.md)
(accepted, implemented) define the Construction terms, **Unprinted
syntax node**, **Grammar reference** and **Concept note** below, the
`native_agdt` reading of **Imported analysis**, and the carry-over of decisions
in an **Analysis update**.
[ADR 0147](doc/adr/0147-retire-opds-catalog-connections.md)
retires OPDS catalog connections: the **Catalog** holds only the Classical
catalog, and **Catalog connection**, **Catalog sync**, **Catalog index**,
**Catalog sync scope** and the OPDS sense of **Catalog entry** are retired. **Catalog file** remains only as the file an existing
content revision was acquired from.
The Study terms (**Study**, **Study day**, **Today** and the terms after them)
are defined by [ADR 0134](doc/adr/0134-study-in-mouseion-vocabulary-review.md),
[ADR 0135](doc/adr/0135-study-reports.md) and
[ADR 0137](doc/adr/0137-idioms-are-study-items.md), as amended by ADR 0136.
[ADR 0136](doc/adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)
made Study the only vocabulary workflow at one cutover. It defines **Corpus**,
**Already known** and **Book detail** below. **Read next** is retired (ADR 0153).
[ADR 0156](doc/adr/0156-reading-driven-new-words.md) defines **Upcoming text**,
the **New-word reason** and **Study evidence**, and lets reading order new words
(implemented in #3261; it supersedes ADR 0141's ordering).
[ADR 0157](doc/adr/0157-mature-reviews-rotate-contexts.md) defines **Review
context** and makes Mature reviews rotate; its D2, which retires Fluency, is
implemented.
The cutover retired **Known vocabulary**, **Prepared deck** and every term that
served them, marked retired below the way **Inbox** is: **Recurring
vocabulary**, **Book vocabulary candidates**, **Reserved vocabulary**,
**Unknown vocabulary**, **Current-reading vocabulary snapshot**, **Generated
vocabulary**, every **Omission** kind, **Deck specification**, **Card
presentation**, **Presentation version**, **Render-input version**, **Deck
revision**, **Vocabulary transition** and **Graduation**. It also retired
**Lemma review**, **Lemma review flag** and **Lemma suggestion**, and **Reading**
as a page. Reading completion records history only.
Superseded decisions ([ADR 0036](doc/adr/0036-primary-goal-justified-graduation.md),
[0085](doc/adr/0085-reading-owned-book-vocabulary.md),
[0086](doc/adr/0086-reading-working-desk-hidden-visibility-and-concordance.md),
[0090](doc/adr/0090-library-total-book-vocabulary-selection.md),
[0100](doc/adr/0100-retryable-provider-omissions-preparation.md),
[0114](doc/adr/0114-idiom-cards-from-dictionary-evidence.md)) remain as
history.

## Language

**Study language**:
A language the learner studies. The set is inferred from the languages present
in the learner's library (books with a chosen language), never configured by
the learner.
_Avoid_: configured language, preferred language, library language (as a stored
selection defining the set).

**Active study language**:
The study language of the per-language page in view (Study, Corpus,
Concordance, Sentence study), named by that page's address. It is context, not
configuration: it never defines which languages are studied, and two pages open
at once may each have their own. Reading is one page across every study language
and `?language=` only filters its book sections, so Reading has none; the
Catalog, a Book's own pages and pages without a language have none either.
_Avoid_: current language, mode, active profile, stored language.

**Last study language**:
The study language of the per-language page the learner most recently viewed,
remembered only to choose where an address without a language leads. The
**Study details page** is the exception: opening it prepares and records
nothing, so it leaves it unchanged. Reading has no language, so it neither sets
nor follows it, and `/` leads to Reading.
It points
into the derived study-language set: when the set is unambiguous it defaults
deterministically, and if it leaves the set it resets. Its absence is never a
learner selection.
_Avoid_: active study language (the page's own), preferred language, default
language (as configuration).

**Catalog sync scope** (retired):
The set of offerings eligible for a connection's Catalog index. In the OPDS
flow, this is the non-English language feeds whose NLP service reports ready,
independent of learner configuration. Retired by ADR 0147.
_Avoid_: study-language scope, synced languages.

**Known vocabulary** (retired):
Retired by ADR 0136: knowledge is Study progress, and the one claim of knowledge
is **Mature**. The Known vocabulary table was replaced by Already-known Study
progress, with first reviews spread over several weeks, and Study, coverage and
every vocabulary surface no longer consult it.
_Avoid_: known words, learned vocabulary, Mature (a different, verified fact).

**Recurring vocabulary** (retired):
Retired by ADR 0136 with Book vocabulary candidates: no Book has a vocabulary
pool selected for it. Study orders new words from the Corpus instead.
_Avoid_: frequent words, deck coverage.

**Book vocabulary candidates** (retired):
Retired by ADR 0136 with the Current-reading vocabulary snapshot: nothing selects
a Book's vocabulary for a deck. A candidate for Study is any effective vocabulary
identity in the Corpus that is not in study.
_Avoid_: recurring vocabulary, corpus words.

**Personal analyzed-Book occurrences**:
The learner-and-study-language-scoped total of an effective vocabulary identity's
eligible occurrences across currently analyzed Books, after confirmed occurrence
decisions. Distinct editions and overlapping Reading units contribute separately;
the total is not a count of unique textual encounters.
_Avoid_: global frequency, unique corpus occurrences, external corpus frequency.

**External frequency evidence**:
Source-attributed vocabulary occurrence counts or ranks from a corpus independent
of the learner's analyzed Books. It is not personal analyzed-Book occurrences or
evidence of learner knowledge.
_Avoid_: personal corpus counts, universal Greek frequency.

**Part-of-speech share** (retired by
[ADR 0197](doc/adr/0197-the-checklist-is-retired.md)):
How much of a lemma's use in the learner's analyzed Books one vocabulary
identity accounts for: its Personal analyzed-Book occurrences divided by the
lemma's analyzed-Book occurrences under every part of speech, after the same
confirmed occurrence decisions, including parts of speech that are never
vocabulary such as PART, ADP, AUX or DET. A rare mis-tag has a
tiny share: *nicht*/ADV is 1 of 1,319 *nicht* occurrences. The retired Most
common source's order used it (ADR 0181); it is not part of the Study frequency
floor.
_Avoid_: POS ratio, tag confidence, lemma share.

**Study frequency floor**:
The least External frequency evidence a word needs before Study offers it as a
new word. A word below it is *too rare to study*, however often it occurs in the
learner's Books: it is never offered as a new word, while a word already in
study keeps its progress. Idioms have no floor, and neither
has a study language without External frequency evidence (ADR 0160).
_Avoid_: rare word list, minimum frequency, cutoff.

**Reserved vocabulary** (retired):
Retired by ADR 0136 with the Current-reading vocabulary snapshot it was frozen
from. Starting, switching, ending or finishing a Book reserves and releases
nothing.
_Avoid_: active-campaign vocabulary, Goal vocabulary, known vocabulary.

**Unknown vocabulary** (retired):
Retired by ADR 0136: with no Known or Reserved vocabulary, a word is either in
study or not yet introduced, and Mature once its interval is long enough. The
Corpus page and a Book's detail page show those Study states.
_Avoid_: difficult words, never generated vocabulary.

**Current-reading vocabulary snapshot** (retired):
Retired by ADR 0136: Read next freezes nothing, and a Book's later analysis is
the only evidence of its words. Reading history keeps the Book and the time of a
completion, not a vocabulary set.
_Avoid_: deck contents, generated vocabulary, study snapshot.

**Generated vocabulary** (retired):
Retired by ADR 0136 with the Prepared deck: no deck is generated, so no
identity carries generation provenance.
_Avoid_: assigned knowledge, known vocabulary, reserved vocabulary.

**Omission** (retired):
Retired by ADR 0136 with the Prepared deck, together with every kind it had
(sentence-quality, meaning, lemma-mismatch and provider omissions). Study has
no equivalent: a learner who meets a wrong word reports it.
_Avoid_: failure, dropped card, excluded word (an Occurrence exclusion is an
analysis-time decision).

**Sentence-quality omission** (retired):
A kind of Omission, retired with it by ADR 0136.
_Avoid_: quality failure, invalid sentence.

**Meaning omission** (retired):
A kind of Omission, retired with it by ADR 0136.
_Avoid_: unresolved gloss, unknown word.

**Lemma-mismatch omission** (retired):
A kind of Omission, retired with it by ADR 0136. A learner meets a wrong word in
Study and reports it as a Wrong word.
_Avoid_: wrong lemma, ambiguous omission.

**Idiom**:
A multi-word lexeme with its own dictionary entry, such as Italian *in gamba*
("capable") or *macchina da scrivere* ("typewriter"), whose meaning belongs to
the whole expression rather than to any one of its words. A Named entity
(*La Calamita*, *Palazzo Madama*) is never an idiom. It is a Study item in its
own right, matched across the Corpus and confirmed by the provider sentence by
sentence, and it does not change coverage. It is not a
Construction, which is a syntactic pattern rather than a lexeme.
_Avoid_: multi-word expression (fine in prose), collocation, phrase,
construction.

**Idiom candidate**:
A match of an idiom's words in one sentence of the Corpus, found from dictionary
evidence. It is unconfirmed until the provider glosses it as an idiom in that
sentence.
_Avoid_: detected idiom, idiom occurrence.

**Idiom placeholder**:
A word in an Idiom's dictionary headword that stands for whatever fills that
place in a sentence, such as German *jemanden* in *jemanden auf den Arm nehmen*
or *etwas*, *sich*. It is never matched as a word: the sentence may fill it with
any word or leave it out. An Idiom needs at least one content word besides its
verb, so a headword made only of placeholders, function words and a verb is not
an Idiom. A French reflexive (`se`/`s'`) in a headword is not a placeholder
but a required word class (ADR 0187): the match fails without a reflexive clitic
attached to the verb, and any person's clitic surface (*me*, *te*, *se*,
*nous*, *vous*, *m'*, *t'*, *s'*) satisfies it.
_Avoid_: slot, wildcard, variable.

**Weak-pronoun word class**:
A word in a Greek Idiom's dictionary headword that stands for any weak
indirect-object pronoun, so a person-fixed clitic matches every person: *μου*
in *μου τη δίνει* ("it gets on my nerves") also matches *σου*, *του*, *της*,
*μας*, *σας* and *τους*. Unlike an Idiom placeholder it is matched, but as a
class rather than a literal word; object clitics (*τη*, *τα*) stay literal. It
shares its mechanism with the French reflexive word class (ADR 0188 §5).
_Avoid_: clitic placeholder, person wildcard.

**Idiom card** (retired):
Retired by ADR 0136 with the Prepared deck. An Idiom is a Study item
(ADR 0137), taught from its own Study material.
_Avoid_: phrase card, lemma card (for an idiom).

**Idiom omission** (retired):
A kind of Omission, retired with it by ADR 0136.
_Avoid_: lemma-mismatch omission, meaning omission.

**Idiom-card bound** (retired):
Retired by ADR 0136 with the Prepared deck. Idioms rank with words in one Study
stream and have no per-deck bound.
_Avoid_: idiom cap, phrase limit.

**Idiom overflow** (retired):
Retired by ADR 0136 with the Prepared deck and the idiom-card bound it reported.
_Avoid_: omitted idiom (for overflow), idiom omission.

**Provider omission** (retired):
A kind of Omission, retired with it by ADR 0136.
_Avoid_: failed card, provider failure, partial deck.

**Separable particle**:
The prefix component of a separable verb that detaches from the finite form in
some clauses (for example `auf` in `ich stehe auf`), identified by its
dependency relation (`compound:prt`) to the verb. A particle is a component of
the verb's full lemma, never its own vocabulary item.
_Avoid_: prefix (ambiguous with derivational prefix), verb particle.

**Separable verb**:
A German verb whose particle separates from the finite form in some clause
positions and rejoins in others (`aufstehen` → `ich stehe auf`, `aufgestanden`).
Its vocabulary identity is the full lemma, not the analyzer's base lemma.
_Avoid_: particle verb, prefix verb.

**Prepared deck** (retired):
Retired by ADR 0136: there is no Anki export, and vocabulary is studied only in
Study. The preparation, status and download pages and their jobs are removed.
_Avoid_: study plan, in-app review deck.

**Deck specification** (retired):
Retired by ADR 0136 with the Prepared deck.
_Avoid_: manifest, deck content.

**Card presentation** (retired):
Retired by ADR 0136 with the Prepared deck. Study's card is presented by the
Study surface itself.
_Avoid_: rendering, formatting.

**English target alignment**:
The optional correspondence between the tested vocabulary in a representative
sentence and one or more spans of its complete English translation. A confident
correspondence can be discontinuous; an uncertain one leaves the translation
unemphasised.
_Avoid_: English bolding (the presentation of an alignment, not the
alignment), highlight (a Highlight is a device annotation).

**Passage context**:
The labelled English of the cited section or sections that contain a
representative sentence, from a source translation. It is explicitly not a
translation of the sentence and carries no English target alignment.
_Avoid_: sentence translation, wider translation, study context.

**Source-evidence card**:
A Study card built from imported sources (the study context, its passage context
and the language's dictionary entry) with a contextual Gloss that cites the
dictionary (ADR 0138). Each study language has one card policy: it either uses
source-evidence cards or takes the modern-language provider route, never both.
_Avoid_: classical card, offline card, Greek card.

**Evidence-assisted provider pass**:
The preparation layer for a language that uses source-evidence cards, which
sends the study context, its passage context and its meaning evidence to the
provider. Its contextual Gloss, which must cite at least one dictionary sense,
and its sentence translation are provider-proposed and labelled as such. A
failed or abstaining answer leaves the word without usable Study material; there
is no providerless fallback.
_Avoid_: LLM card, fallback, provider path.

**Presentation version** (retired):
Retired by ADR 0136 with the Prepared deck.
_Avoid_: template version, model version.

**Render-input version** (retired):
Retired by ADR 0136 with the Prepared deck.
_Avoid_: schema version, manifest version.

**Deck revision** (retired):
Retired by ADR 0136 with the Prepared deck.
_Avoid_: version, regeneration.

**Reading completion**:
An append-only, Book-anchored fact recorded when a Device reports a Finished
Book status. It ends the current-reading role when it is the Current reading,
clears To Read, and has no vocabulary effect: finishing records history only
(ADR 0136). A Device completion records the Device that reported it, and only
that Device can withdraw it by taking the status back while the new status date
is within one day of the Finished report's (ADR 0153).
_Avoid_: Journey completion, deck completion, mastery.

**Book status**:
The Reading, On hold or Finished status KOReader keeps for a Book on a Device,
with the date it last changed. It is what the Device reports, and every status
is a Reading event that places the Book: Reading is Started, On hold is On hold,
and Finished is Read. Finished also records a Reading completion, and a Reading
or On hold status withdraws that Device's completion when it is a same-day
mistaken tap, while a later change is a reread (ADR 0153).
_Avoid_: Book disposition, Book workflow bucket.

**Previously read**:
A one-time assertion that the learner read a Book outside its current-reading
workflow. It records assertion time, not a historical reading date, and implies
no acquisition, analysis or vocabulary effect by itself. Recording it from the
Catalog adds the Book as Read; a pushed Book is recorded from Reading, since a
push never places a Book as Read.
_Avoid_: reading completion, known vocabulary.

**Vocabulary transition** (retired):
Retired by ADR 0136: finishing a Book changes no vocabulary. See Reading
completion.
_Avoid_: mastery, deck review, vocabulary study.

**Graduation** (retired):
Retired by ADR 0136 with Known vocabulary. A word becomes Mature through graded
reviews (or, before ADR 0202, at once through Already known), never because a
Book was finished.
_Avoid_: completion, mastering, promotion.

**Analysis evidence** (book evidence state):
The classification of a Book's current acquired source against its analysis
standing, owned per Book and derived from raw acquisition and analysis signals
rather than stored by hand or persisted as learner state. It is the single
state every surface presents: not acquired, unavailable (content present but no
current revision), stale (a prior analysis no longer matches the current
content or its current extraction), analyzed, or acquired-but-unassessed
(current content present, analysis not yet complete). It reflects the Book's
published analysis: a newer analysis run that is still in progress, failed, or
was cancelled does not change it while the published analysis still matches
the current content.
_Avoid_: book status, analysis state (the raw signal the classification reads,
not the classification itself), evidence status.

**Source structure update**:
The learner-confirmed re-extraction of a Book's unchanged acquired content
under a newer extraction contract, offered only when the extracted result
differs (text, role spans, heading resets or ancillary units); a changed
convention set on its own leaves the check unchanged. It adds a new extraction of the
same content and makes the Book's analysis evidence stale until reanalysis; it
never rewrites earlier extractions, analyses or Lemma corrections, which keep the
evidence they froze.
_Avoid_: re-import, reacquisition, migration, backfill.

**Analysis pipeline identity**:
The analyzer-side identity that produced an analysis: the analyzer's version and
selection configuration together with the language's normalization profile and
version reported by the running analysis service. A model or dependency change
alone does not change it; only a change that can alter a Book's evidence does.
_Avoid_: model version, pipeline generation, analyzer version (one part of it).

**Analysis update**:
The learner-confirmed reanalysis of a Book's unchanged content and extraction
under a newer Analysis pipeline identity, offered when the identity that
produced the Book's published analysis differs from the current one. For a
classical Book, the offer compares the prepared definition's source pin and
interpretation version with the current definition; a curatorial or
translation-pin change alone gives no offer. It is not stale evidence: the
published analysis stays in effect until the update publishes, and the update
never rewrites earlier analyses or Lemma corrections. Lemma corrections and Occurrence exclusions on unchanged
words carry over; the earlier analysis keeps its own.
_Avoid_: stale analysis, outdated evidence, re-import, migration.

**Vocabulary coverage band**:
A neutral label of a trustworthy analyzed To Read Book by its Mature
coverage, the share of its analyzable tokens whose effective vocabulary identity
is Mature in Study or Marked known: at least 99%, at least 97% but below 99%, at least
95% but below 97%, or below 95%. Coverage counts word tokens by effective vocabulary identity, so
confirmed Lemma corrections apply, excluded occurrences remain in the
analyzable-token total, Discarded words leave it, and an Idiom changes nothing. A lighter second figure
also counts words in study. It reads the Book's Vocabulary
count projection, the same per-Book counts Reading uses, and shows Updating
instead of a band while that projection is not ready. It is evidence, not a
reading recommendation.
_Avoid_: accessibility, readiness, difficulty band.

**No vocabulary comparison**:
The chooser band for a successfully analyzed Book with no analyzable-token
denominator. It means neither zero coverage nor failed evidence.
_Avoid_: 0% coverage, Needs attention.

**Main text**:
The text of a Book that is the body of the work. The EPUB structure may declare
it as a run of readable units: from a declared body-matter start to a declared
back-matter start, or to the end when none is declared. Absent a declared
body-matter start, the whole snapshot is the starting point. Either way,
recognised Distributor text, and units the Book's recognised Markup convention
declares Ancillary text wherever they fall, are removed from it, so main text
need not be contiguous. When nothing would remain, the whole snapshot is main
text.
_Avoid_: body text, main matter (the retired classifier category).

**Main text decision**:
What makes a Library file acceptable for analysis (ADR 0205 §1): *declared*
when one unambiguous EPUB 3 `bodymatter` landmark selects a non-empty run of
readable units; *recognised* when the Distributor text rule or a recognised
Markup convention removes Ancillary text; or *confirmed* when the learner
confirms that the whole file is Main text. More than one `bodymatter`
landmark, or a declaration whose selected run would be empty, has no decision
(ADR 0205 §4). A confirmation belongs to the Library file it was given for.
_Avoid_: main text override, selection mode.

**Distributor text**:
Text a distributor wraps around the work, such as a header, a licence, and
pages after the licence, recognised only from that distributor's published
packaging convention and never inferred from what the text says.
_Avoid_: boilerplate, front matter, ancillary text (which the EPUB or the Markup
convention declares).

**Ancillary text**:
The readable units of a Book that the EPUB structure, or the Book's recognised
Markup convention, declares to lie outside the main text — front matter such as
a title page, copyright page or table of contents, and back matter such as a
bibliography, index, glossary, or an edition note.
_Avoid_: boilerplate, main_matter.

**Source line**:
Text of a readable unit bounded by authorial line breaks or line-group breaks.
It is a fact of the source, not a line as wrapped on a screen, and it does not
assert that the text is verse.
_Avoid_: verse line (asserts a genre), display line.

**Line group**:
A run of source lines bounded by group breaks: a source block boundary or a
blank line, unless the Book's recognised Markup convention declares that block
boundary a line break or declares where groups start. It may be a stanza, part
of a speech, or a prose paragraph; the source markup does not say which.
_Avoid_: stanza (not established by markup), paragraph (as a generic term).

**Structural role**:
A declared, typed function of source text: a **speaker label** or a **stage
direction**. It is recognized only from an accepted Markup convention and is
never inferred from the text itself; unrecognized markup has no role.
_Avoid_: speaker detection, drama mode.

**Markup convention**:
One producer's habits for marking source structure inside its EPUB markup:
which elements are structural roles, which block boundaries are line breaks or
group starts, which elements are apparatus that contributes no text, such as
printed line numbers, and which readable units are Ancillary text. The base
conventions apply to every Book. A producer's own convention applies only when
its fingerprint in the markup matches the whole Book; publisher metadata never
selects one, and when more than one matches, or one matches only partly, none
applies. A Book's extraction records which convention it followed. It is
distinct from a distributor's packaging convention, which identifies
Distributor text around the work.
_Avoid_: profile, publisher profile, house style, drama mode.

**Unmatched verse layout**:
A Book under the base Markup convention whose text has the layout of verse or
drama marked one line per block, or interleaved bare numbers, which no Markup
convention declares. It is a diagnostic only and never changes extraction.
_Avoid_: verse detection, genre detection, drama mode.

**Sentence**:
The analyzer's linguistic segmentation of a readable unit's text. A sentence
may span several source lines and may share a source line with other
sentences, but it never crosses a line group. It is not itself a source line or
a line group.
_Avoid_: line, verse.

**Study context**:
The complete source sentence a learner studies for one occurrence, exactly as
it appears in the readable unit, including any authorial line breaks. It is
always one analyzer sentence within one line group; a source line, a line
group, or a larger passage is never the study context, and it is never
truncated, paraphrased, modernized, or padded with adjacent text. The same
complete sentence supplies the representative sentence, the contextual Gloss,
the translation, and the English target alignment.
_Avoid_: study excerpt, verse line, passage, snippet.

**Speaker attribution**:
The speaker label a study context is attributed to, derived from the nearest
preceding speaker label in the same readable unit and reset at a heading. It is
display metadata shown beside the study context: it is not part of the context's
source text, is never counted as vocabulary, translated, emphasised, or sent to
a provider, and is absent rather than guessed when no label precedes.
_Avoid_: speaker detection, dialogue tag, character id.

**Book language**:
The one language tag every Book has. A tag is stored in one canonical base
form — lowercased, with `_` as `-` and region subtags collapsed, so `de_DE` and
`de-de` are the same as `de`. Chosen book languages are the raw material from
which a learner's study languages are derived, and a Book's tag is never absent,
so every Book belongs to a study language partition. A Catalog entry without a
language is never offered.
_Avoid_: detected language, inferred language (nothing is ever inferred from
content).

**Catalog**:
The one surface where a learner finds and adds texts: the Classical catalog
(OPDS catalog connections are retired, ADR 0147). It shows whether an entry is
in Reading, never its bucket, analysis or preparation. Sources are shown
side by side, each presented alike, and never merged. It is not a per-language
surface: its language filter may offer languages the learner does not study.
The learner's own books come from a Calibre library by push, and are found in
Calibre.
_Avoid_: Catalogs (the retired plural label), library, Browse (the vocabulary
view).

**Catalog index** (retired):
A connection's local, synced mirror of the Catalog entries its OPDS catalog
offers within the Catalog sync scope. It follows upstream, including removals,
and is not learner state. Retired by ADR 0147, with catalog sync.
_Avoid_: My Books, cache, feed.

**Catalog entry** (retired for OPDS; a Classical entry is a Reading unit):
An offering from a learner-owned catalog, identified by the catalog
connection plus that connection's stable entry identifier. It is not a Book:
adding it creates the learner's Book. A Book may have carried one catalog-entry
alias per connection in the OPDS flow; two connections may each offer the same
entry identifier without identifying the same offering. Retired by ADR 0147: a
Book whose entry identifier was `urn:uuid:<uuid>` keeps that identity as its
Calibre book identity, so a later push reaches the same Book.
_Avoid_: source identifier on its own, OPDS entry (as a standalone identity),
Book.

**Catalog file**:
The EPUB exactly as a Catalog entry's acquisition link serves it. Mouseion
streams it to a temporary file and derives the Retained EPUB from it; it is not
stored. Its digest is kept in processing history (ADR 0109), and its Document
digest is recorded on the content revision so that a device document can be
linked to the Book later (ADR 0142); a revision may accept several Document
digests (ADR 0149). Under ADR 0147 no Catalog file is fetched
again: a Book with none acquired is prepared by pushing it from Calibre, and
the digests already recorded keep linking.
_Avoid_: original EPUB, retained bytes.

**Retained EPUB**:
The EPUB Mouseion stores for a content revision: the Catalog file without the
image, font, audio and video resources Mouseion never reads, or the Catalog file
itself when it has none. Extraction, structure checks and the content digest
all use it (ADR 0109).
_Avoid_: slim EPUB, stripped EPUB, original bytes.

**Calibre library**:
The learner's Calibre library, named in Mouseion with its own revocable
credential, from which the learner pushes Books. Its credential only pushes: it
is not a Device, and a Device credential never pushes.
_Avoid_: Calibre-Web (an OPDS server), catalog connection, client.

**Push**:
Sending a book from a Calibre library to Mouseion. A push is the learner's Add:
it creates the Book as To Read and prepares it. A Book already in Reading keeps
its place, and only its metadata and Library file change. The book is identified
by the learner and Calibre's own book identity, whichever Calibre library sends
it, so pushing it again reaches the same Book, as does a Book added from a
Catalog entry that carries the same identity. A push without one ready,
non-English Book language, or without an EPUB, is refused and creates no Book.
A push of a new file Mouseion cannot extract is refused as `not_extractable`
whatever the confirmation says, and one without a Main text decision as
`main_text_undeclared` (ADR 0205). A push whose file is an Unchanged Library
file starts no analysis (ADR 0149). Removing a book from Calibre changes
nothing in Mouseion. Once a Book has been pushed, pushes alone change its title,
author and cover.
_Avoid_: upload, import, sync.

**Push check**:
A write-free Mouseion report of what a Push would decide for one file (ADR 0205
§7): its Main text decision and how it was reached, why it has none, the
sections it would analyse and leave out, its EPUB version, whether its bytes
are the Book's current Library file (so a re-push needs no decision), and the
Push refusals or extraction failures it would meet. The Calibre plugin's Check
for Mouseion asks it before pushing.
_Avoid_: dry run, preview push, validation.

**Library file**:
The EPUB Mouseion keeps and serves for a Book: the one a push sent, or the one
Mouseion generated for a classical Book. Mouseion keeps the current content
revision's Library file, serves it to the learner's Devices, and records its
Document digest; the Retained EPUB derived from a pushed file, or from the file
it matched when it is an Unchanged Library file, is what analysis reads, while a
generated file is never analysed. A superseded Library file is not kept, but
its Document digest is.
_Avoid_: original EPUB, Catalog file (a file Mouseion fetches and does not keep).

**Unchanged Library file**:
A pushed Library file whose extraction and content documents match the Book's
current content revision, so it joins that revision instead of starting a new
one: the Book keeps its analysis and decisions, and the revision accepts the
file's Document digest too (ADR 0149). Metadata, cover and image changes leave a
file unchanged; changed text or reformatted markup does not.
_Avoid_: duplicate file, metadata-only push, equivalent file.

**Work**:
The intellectual composition that groups its particular textual versions,
independent of a learner's Books or the sources offering it. Titles and authors
are descriptive metadata, not proof that two descriptions identify the same Work.
_Avoid_: Book (the learner-owned identity), Edition (a particular version).

**Edition**:
A particular textual version of a Work, distinct from the repository or producer
that supplies its text or annotations. Different Editions remain distinct even
when their text overlaps or their identifiers appear to agree.
_Avoid_: Work, annotation release.

**Reading unit**:
The defined extent of one Edition that a Book represents. For a Work divided
into Constituent books it is the whole Work in that Edition; a learner never
holds a Book for one constituent book. Its extent is stable across source
revisions and is not defined by whichever annotation fragments are available.
A sentence belongs to the Reading unit that holds its first word, so each
sentence of an Edition belongs to exactly one of its Reading units.
_Avoid_: readable unit (an extracted structural unit), annotation coverage.

**Opening**:
The first sentence of a Reading unit that is not a speaker label, exactly as
its Edition prints it and as the learner will read it. A Work's Opening is that
of its first Reading unit. It is derived from the source pin and the citation
range, so it never raises the Definition revision by itself. It identifies a
text by its words and says nothing about difficulty.
_Avoid_: incipit, first line, excerpt, preview.

**Constituent book**:
A Work's conventional top-level division that its citation scheme names a book,
such as Anabasis 1–7 or Iliad 1–24. It is not a chapter, a page, or a line, even
when one of those is the first citation level. It is a division inside a
learner's Book, located by citation, and never a Book or a Reading unit of its
own: a learner owns, studies the whole Work, not one of its books.
_Avoid_: Book (the learner-owned identity), volume, chapter.

**Citation**:
A position in a Work's own reference system, written as dotted components without
leading zeros (Anabasis `1.2.3`, Livy `1.pr.1`, `331a`). A component is a number
with an optional letter suffix or a named section from a reviewed list (`pr`,
`ep`); a name outside the list is refused. A preface section orders before the
numbers and an epilogue section after them, and a suffixed number follows its
bare number (`331` before `331a`). It runs from the Work's top-level divisions
down to the finest level its chosen Edition numbers. A page, a print line or a
heading is never a citation.
_Avoid_: line number, page reference.

**Reading-unit definition**:
A reviewed, keyed description of one Reading unit: its Work, Edition, citation
range, source pin, optional translation pin and interpretation version. It ships
with Mouseion, keeps its key permanently, and takes a new revision whenever a
content-bearing part changes.
_Avoid_: manifest entry, shelf item, catalog entry (an OPDS offering).

**Classical catalog**:
The installation-wide collection of Reading-unit definitions a learner can add
to Reading. They are curated, not learner-authored; adding one gives the
learner at most one Book for its Reading unit, which keeps that link when the
definition takes a new revision.
_Avoid_: shelf (a Book workflow bucket synonym), Browse (the vocabulary view),
library.

**Definition revision**:
A monotonic number on a Reading-unit definition that increases when a
content-bearing part changes: its source pin, translation pin, or interpretation
version. Curatorial corrections do not increase it, and a changed citation range
is a new Reading unit rather than a revision.
_Avoid_: version (the interpretation version is a separate fact), update.

**Withdrawn definition**:
A Reading-unit definition removed from the Classical catalog, kept as a
tombstone so existing Books never dangle. It is hidden from browsing and cannot
be added or prepared; a Book already prepared from it stays readable.
_Avoid_: deleted definition, removed Book.

**Book preparation**:
The durable work that makes a To Read Book readable. It has two kinds, chosen
by where the Book came from: Classical preparation and EPUB preparation. Every
Book preparation is described by the same lifecycle state (queued, running,
completed, failed or cancelled), the stage it has reached, and, when it fails, a
stable code.
_Avoid_: job (the queue's unit, not the learner's), import, processing.

**Taking longer than usual** (stuck threshold):
A Book's analysis, EPUB acquisition or Classical preparation that has been
running for at least its kind's stuck threshold, counted from when it started
running: 20 minutes for analysis, 2 minutes for EPUB acquisition, 5 minutes for
Classical preparation, each about twice its typical duration. Queued work never
takes longer than usual, because every Book job queue has one worker and
waiting behind another Book is normal. Reading presents it as a question beside
the elapsed time and the typical duration, never as a failure. It is Maybe
stuck, so the Book needs action, but it offers no action: the job may still
finish.
_Avoid_: stuck (as a settled verdict), hung, timed out (the job timeout is a
separate, later limit).

**Orphaned analysis run**:
An analysis run that is still recorded as queued or running while no River job
for it is in a live state: its job is gone, finalized, or discarded. Reading
says it stopped unexpectedly and offers Restart, which fails the orphaned
attempt with `analysis_interrupted` and queues the run again; Activity lists
it under Needs your attention by the same rule. It is Maybe stuck, so the Book needs action. Only an analysis run can be orphaned: an EPUB
acquisition's or Classical preparation's state is its River job's own state.
_Avoid_: zombie job, lost job, stuck (it is not taking longer; it has stopped).

**Analysis publication failure**:
An analysis run that completed but whose result was never published, while no
River job for it is live any more, so nothing will publish it. It is its own
evidence state, "Couldn't save analysis", that needs the learner's action:
Retry replays the publication without running the analysis again. While the
run's River work is still live, the result is merely being published.
_Avoid_: analysis in progress (for a publication nothing will finish),
analysis failed (the analysis itself succeeded).

**EPUB preparation**:
The Book preparation of an EPUB Book, one pushed from a Calibre library or added
earlier from a Catalog entry: it acquires the Book's EPUB, then analyzes it.
EPUB acquisition is its first stage, not a separate operation.
_Avoid_: EPUB analysis (only its second half), acquisition (when the whole
preparation is meant).

**Classical preparation**:
The Book preparation of a classical Book, a durable, serial import that makes
its Reading unit readable: it acquires and verifies the pinned work file, cuts the unit, publishes an
ordinary analysis, and records the definition it used. It is triggered by To
Read, runs on `classical_preparation`, and never calls the NLP service.
_Avoid_: analysis job (when the classical path is meant), EPUB analysis.

**Book preparation failure**:
The per-Book evidence of why a Book preparation last failed before any analysis
of the Book began, classified by the stage that failed and a stable code. It has
two kinds, a Classical preparation failure and an EPUB acquisition failure, and
both use the same stages and codes wherever the meaning matches. A failure
during analysis is evidence of the analysis itself, not a Book preparation
failure.
_Avoid_: job error, download error.

**Classical preparation failure**:
The Book preparation failure of a classical Book: the per-Book evidence of one
settled preparation attempt, classified by the stage that failed: fetch, import,
a refused source, the catalog precondition, or a withdrawn definition. It is recorded per Book, never per pinned file, so one
Book's failure does not fail its siblings.
_Avoid_: pin failure, download cache failure.

**EPUB acquisition failure**:
The Book preparation failure of an EPUB Book: the per-Book evidence of the
latest failed attempt to fetch and import its EPUB, classified by the stage that
failed: the entry, fetch, a refused source, or import. It is recorded per Book and cleared when an
acquisition succeeds. A Book pushed from Calibre is prepared from its Library
file rather than a Catalog entry, so its fetch stage can fail with
`library_file_missing`, a file the server no longer holds;
Retry succeeds once the file is restored.
_Avoid_: download error, acquisition flash.

**Annotation occurrence**:
A text-attested linguistic occurrence distinguished within one exact analysis,
even when it shares a source span with another occurrence. An unprinted syntax
node or Multiword token is not an additional vocabulary occurrence.
_Avoid_: source span (its textual anchor), native token ID (source-scoped evidence).

**Multiword token**:
One written token that the analysis expands into several words, such as German
*zum* (*zu* + *dem*), French *du* (*de* + *le*) or Italian *dirglielo* (*dir* +
*gli* + *lo*). Its words are the Annotation occurrences; it is not one itself and
never becomes vocabulary.
_Avoid_: contraction (one kind of it), MWT container, fused token.

**Native tag**:
The part-of-speech tag in an analysis's own language-specific tagset, such as
STTS for German or the AGDT postag for Ancient Greek and Latin, kept alongside
the universal part of speech. An analysis names its tagset, or has none.
_Avoid_: XPOS (fine in code), postag, fine tag.

**Named entity**:
A span of one or more words that the analysis identifies as naming a particular
person, place, organisation or other thing, with that type. Words inside a
person entity are not vocabulary evidence; words inside other entities are. The
Book's CoNLL-U download marks the words of a span `NE=B-<type>` on its first
word and `NE=I-<type>` on the rest; a run without entities marks none.
_Avoid_: proper name, proper noun (a part of speech, not a span), NE.

**Book**:
A learner's bibliographic identity for a defined Reading unit, owned per learner
and stable across acquisition, analysis, and content revisions. A Book is
addressed by its owner-scoped Book ID; its current acquired source and analysis
evidence are resolved underneath that identity. A Book comes into being only
when the learner adds a Catalog entry or Reading unit, pushes it from a
Calibre library, or records it as Previously read; a learner never creates one
by typing in its details, and listing or syncing an entry never creates one. A
Book, once it exists, stays in Reading for good (ADR 0167; see Remove from
Reading).
_Avoid_: source material (the acquired evidence, not the identity), acquired
book.

**Book cover**:
The image representing a Catalog entry and any Book added from it, supplied by
the catalog and retained with that entry, or supplied by a push for a pushed
Book; either is allowed to change as its metadata changes. It
supports the title and author but is never the sole learner-facing identity.
_Avoid_: cover art, thumbnail (a presentation size, not the Book metadata).

**Title plate**:
The image Mouseion composes from a text's own title and author where no Book
cover exists, such as for every Classical catalog Reading unit. It appears in
the web surfaces and inside a classical Book's Library file (the EPUB
manifest's `cover-image`), drawn in the Device's fonts. It is presentation, not
Book metadata: it is never stored in the cover store, never supplied by a
catalog, and never called a Book cover.
_Avoid_: generated cover, placeholder cover, cover (when no catalog supplied one).

**Book disposition** (retired):
Retired by ADR 0153. A Book's Reading placement is its **Book workflow
bucket**, worked out by the reading state projection from its Reading events;
no stored disposition is read or written. A newly added Book starts To Read,
and its bucket is worked out from its Reading events.
_Avoid_: book status, reading state, workflow state.

**Hidden (Book visibility)** (retired):
Retired by ADR 0117, and ADR 0167 retired its replacement, Remove from Reading.
The code no longer reads or writes the former owner-and-Book visibility
choice: no surface hides a Book, Hide/Unhide and Show hidden books are gone,
and their routes are unsupported. The `book_visibility` rows are retained for a
separate, reviewed data cleanup, and a Book with a stored row is an ordinary
Book.
_Avoid_: archived, deleted, set aside.

**Book workflow bucket**:
The one visible Reading placement of a Book in Reading, worked out by the
reading state projection: Started, On hold, To Read or Read, from the Book's
latest Reading event (ADR 0153). Every Book in Reading has exactly one. The
Current reading also opens Reading as its hero; it is a Started Book, not a
separate bucket.
_Avoid_: Book disposition, shelf.

**Started**:
The bucket of a Book in Reading whose latest Reading event is a Reading Book
status. It is a Book the learner has begun, not necessarily the Current
reading: a qualifying Reading day makes it current (ADR 0153), and a Started
Book stands in while none has one.
_Avoid_: in progress, reading (the page's name), current.

**On hold**:
The bucket of a Book in Reading whose latest Reading event is an On hold Book
status. Putting a Book aside on a Device moves it here without removing it from
Reading; setting it back to Reading makes it Started again (ADR 0153).
_Avoid_: paused, abandoned (KOReader's stored value), set aside.

**Reading event**:
A fact the reading state projection orders: a Book status report, from any
Device and any Document digest linked to the Book, or a Reading completion.
Events are ordered by date (a report's status date, a completion's UTC date),
then by time, so the order they reach Mouseion does not matter. The latest
event that is not a skipped Device opening decides the Book's bucket
(ADR 0153).
_Avoid_: disposition change, sync event.

**Device opening**:
A Device's first Reading Book status report for a Book, which KOReader writes
by itself when the Book is first opened. A Device opening is skipped when an
earlier Finished or On hold report from another Device exists, so opening a
Book on a second Device never undoes finishing or pausing it on the first
(ADR 0153). Different from a Reading unit's Opening, the text's first sentence.
_Avoid_: opening, start, first read, new reading, text opening.

**Reading**:
The learner's chosen Books, on one page at `/reading` for all study languages
(ADR 0155). Its retired per-language addresses redirect there permanently, the
language prefix becoming the language filter. It shows the one Current reading
hero at the top with its coverage, Also reading below the hero, then "Needs your
attention" listing every Book that needs action with its one main action, calm
notices of Unavailable Books and Updates, and the other Books in sections:
Preparing (the Wait group), then Started, On hold, To Read and Read by Reading
status. It owns Mark as previously read, but not finding texts (Catalog). A
language filter (All, then every language with a Book) and a segmented status
filter (All, Needs action, Preparing) show their counts and keep their choices
in the address.
Needs action counts Retry, Dead end, Stopped and Maybe stuck (see Book state
group). To Read is in title order unless the learner chooses the optional **most
readable** sort by Mature coverage, which the address keeps. It was called My
Books until the rename. A
separate, earlier Reading page that held the Current reading was retired by ADR
0136; its addresses still redirect, to Reading or to the Book detail page they
name. A classical Book is a whole Work in one Edition, so it is read, finished
and chosen as one unit; its Constituent books are locations within it, never
entries of their own. Reading keeps no learner-authored order.
_Avoid_: My Books, library queue, reading plan.

**Book state group**:
What the learner can do about a Book; every Book in Reading is in exactly one,
classified by `domain.ClassifyBookState` at the page's time. **Fine**: readable,
only its Reading status shows. **Wait**: preparation queued, running or not
started yet (Reading's Preparing). **Maybe stuck**: an Orphaned analysis run,
an interrupted analysis, an Analysis publication failure, or work Taking longer
than usual. **Retry**: a failed download, analysis, Classical preparation or
re-analysis, or content unavailable. **Dead end**: only a new push from Calibre
or a resync from Calibre helps (an unusable, oversize or missing pushed file,
the legacy not-on-the-server state).
**Stopped**: a cancelled analysis. **Unavailable**: cannot be prepared and
nothing in Mouseion or Calibre fixes it (a language this server cannot analyse,
a refused Classical source and the legacy Classical catalog-unavailable state);
named in one calm notice and never needing action. **Updates**: an Analysis
update, a main-text selection update, an out-of-date analysis or a withdrawn
catalog text; counted on their own and never needing action. **Degraded**:
readable but missing its cover or its coverage counts; no pill and no count.
**Needs action** is Retry, Dead end, Stopped and Maybe stuck together; the
header's activity pill shows "N books need attention" for it across every
language.
_Avoid_: error (Updates and Stopped are not errors), status (the Reading status
is a different thing).

**Unavailable**:
The Book state group of a Book that cannot be prepared and that nothing the
learner does in Mouseion or Calibre can fix: a language this server cannot
analyse, a Classical source refused until the catalog changes, and the legacy
Classical catalog-unavailable state (ADR 0167). Like Updates it is named in one
calm notice, which follows the language filter, and never counts as Needs
action; the Book stays in its Reading section. A Book whose language the NLP
service reports ready again is an ordinary Retry instead.
_Avoid_: dead end (the learner can fix a Dead end), broken, failed, error.

**Activity**:
The page (`/activity`) that shows the background work behind each of the
learner's Books, grouped by Book: **Needs your attention** (the Books whose
Book state group needs action), **In progress** (the Wait group and any Book
with a live job) and **Done**. Its **Step progress** is a preparing Book's
three steps: get the book file, analyse the text, finish up. The header's
activity pill links it, and its **ready notice** says a Book became ready to
read while a page was open. It replaced the Jobs page; `/jobs` and
`/jobs/{id}` redirect to it.
_Avoid_: Jobs, job queue, background tasks.

**Inbox** (retired):
Retired by ADR 0117: a Book does not exist before the learner chooses it, so
nothing is untriaged. Unread Inbox Books left Reading through the backfill and
their entries stay in the Catalog. ADR 0153 retired the stored disposition
itself: the `inbox` value no longer exists, and a Book with no Reading event is
To Read. A Book marked previously read, and a Book whose reading was finished,
appears in Read.
_Avoid_: unprocessed queue, notification.

**To Read**:
The bucket of a Book in Reading with no Reading event. It is a possible future
reading, with acquisition and analysis intent but nothing the learner or a
Device has begun (ADR 0153).
_Avoid_: Journey member, backlog, queue.

**Set Aside** (retired):
A former disposition for a Book removed from ordinary consideration. ADR 0086
retired it as a value and action: requests are rejected, not translated into
Hidden or End. The one production legacy row was mapped to Inbox by hand.
_Avoid_: current disposition, archived, rejected, abandoned.

**Current reading**:
The Started Book with the latest qualifying Reading day in its current run, at
most one across all study languages: the Book shown as the hero of Reading. A
Reading day qualifies at 5 minutes or more of Reading time, and of the Books
qualifying the one whose latest qualifying day last ended (the end of its latest
Page visit) wins, whatever their Reading times (ADR 0162). "Reading since" is the first qualifying day of
the run. Only while no Started Book has a qualifying day does the Started Book
with the latest Last read stand in ("Reading since" its first Reading day), and
while none has been read on a Device, the most recently reported Started Book
("Reading since" that report). A Book with a qualifying day is never displaced
by one without, so a brief look into another Book never changes it, and Reading
has a Current reading whenever a Book is Started. The Current reading needs no
analysis: an unanalysed Book shows coverage as unavailable. There is one
across all languages, with the stand-ins ADR 0155 adds. It orders new words only
in its own study language: words coming up in its Upcoming text come first, and
a word it earns is introduced from its Read text (ADRs 0156, 0159). While it is
in another language, that language's Started Books still order by their Upcoming
text. It never changes Study progress, scheduling or
grading.
_Avoid_: Primary Goal, reading status, current project.

**Also reading**:
Up to three Started Books besides the Current reading whose Last read falls
within the last 14 days, most recent first, shown on Reading below the hero
(ADR 0155). Unlike the Current reading they need no qualifying Reading day.
_Avoid_: in progress, secondary reading, recent books.

**Not read recently**:
A Started Book with no Last read in the last 14 days, including one never read
on a Device. It is still Started; Reading lists it apart from the other Started
Books (ADR 0155).
_Avoid_: not opened recently, stale, dormant, abandoned.

**End current reading** (retired):
Retired by ADR 0153 §3: the reading state is a projection of Device facts, so a
learner starts and stops a Book by reading it on a Device. The former action
cleared the Current reading role without a completion and left the Book To Read.
Its route is gone, and a request to it is an ordinary not-found; it was never a
pause.
_Avoid_: pause, stop, set aside.

**Remove from Reading** (retired):
Retired by ADR 0167: a Book, once it exists, stays in Reading for good.
KOReader's Book status decides where it is shown (an abandoned Book is On hold,
an unopened one To Read), and there is no Mouseion-side "not interested" state.
The former action ended a Book's membership of Reading without deleting the
Book, its evidence or its history; adding the same entry again, or pushing the
Book again from Calibre, restored it. Its route is gone, and a request to it is
an ordinary not-found.
_Avoid_: delete, archive, hide (the retired Hidden visibility).

**Read next** (retired):
Retired by ADR 0153 §3: the reading state is a projection of Device facts, so a
learner starts a Book by reading it on a Device, not by choosing it in Mouseion.
The former action made an analysed To Read Book the Current reading, switching
from one that was already current and leaving that Book in To Read. Its start
and switch routes and the To Read row's button are gone; a request to either
route is an ordinary not-found.
_Avoid_: Start, Switch (the retired two-step actions), commit.

**Read again** (retired):
Retired by ADR 0153 §3: the reading state is a projection of Device facts, and
every Book in Reading is prepared without it. The former action moved a Read
Book back to To Read and kept its completion history; a Device's Reading status
starts the Book again instead. Its route is gone, and a request to it is an
ordinary not-found.
_Avoid_: reread (as an action), reset, clear history.

**Book detail**:
The page for one Book in Reading, in the Book's own study language, at
`/books/{id}`. It hosts the Book's analysis actions (retry, Analysis update and
Source structure update), shows its Book language, and summarises the Book's
words: its counts for Not yet introduced, In study, Mature, Marked known and
Discarded (each positive count opening Vocabulary with the Book and that
state), its ten most frequent Not yet introduced words linking to Concordance
with a Vocabulary origin, and links into Vocabulary with the Book selected. It
offers no vocabulary edits; old filtered word-list addresses redirect to
Vocabulary. Other fixes start only from a Study report.
_Avoid_: working desk (the retired Reading surface), Reading page.

**Reading history**:
Append-only, Book-anchored reading completions and previously-read assertions.
History remains when a Book is reread on a Device.
_Avoid_: Read disposition, completed list, Journey history.

**Reading position**:
The learner's latest known place in a Book: its latest Position report. A Book
has at most one. Positions come only from the Book's Devices: KOReader's
progress sync and its reading statistics. The fraction is approximate because
pages and percentages depend on edition and layout; only the anchor is exact.
It never changes the Book workflow bucket, the Current reading or Reading
history, and they never change it.
_Avoid_: progress (Study progress is a different fact), bookmark, percentage
read.

**Position report**:
One recorded place in a Book: a fraction of the whole Book, where it came from
(a Device's progress sync or its reading statistics) and when, with an optional
text anchor (a readable unit, or a sentence) in the Book's current analysis.
Reports are never edited, so together they are the Book's reading history over
time; frequent device reports are thinned. The learner cannot remove a single
device report, only unlink the Document link they came through, which deletes
that digest's device reports with the link.
_Avoid_: progress update, sync, checkpoint.

**Upcoming text**:
The part of a Started Book's current analysis after its Reading position,
limited to a horizon of the next 15,000 word tokens in reading order. It counts
only the occurrences that count towards Personal analyzed-Book occurrences,
after Lemma corrections and Occurrence exclusions; punctuation, non-vocabulary
tokens and text the analysis leaves out are not counted. A sentence-precision
anchor starts it at the anchored sentence and a unit-precision anchor at the
start of that unit; a Started Book with no anchor in its current analysis starts
at its beginning, and a Reading fraction or page never starts it. On hold, Read
and To Read Books have none, and neither has a Started Book without a current
completed analysis or outside the study language. It is derived, never stored,
and only orders Study; it never changes Study progress, scheduling or grading
(ADR 0156). It is not Read text: Study may order by it but never quotes it (ADR
0159).
_Avoid_: upcoming words (not every new word is upcoming), unread part (the
Reading-position boundary ADR 0159 retires).

**Page visit**:
One stretch of time a Device recorded on one page of a document: the page, the
document's page count at that time, the start and the duration. Page visits
belong to the Document digest, so they follow its Document link, and reading
time is derived from them. Pages are layout units, so only the page's fraction
of the page count compares across layouts.
_Avoid_: session (a later grouping of visits), page view.

**Read span**:
A stretch of a Book's text a Device showed the learner, with when and for how
long. It belongs to the Document digest, like a Page visit, so it follows its
Document link. Only text positions a Device reported make a Read span; a Page
visit's page fraction is never turned into one. Read spans and the Encounters
they give may choose the sentence that introduces a new word; a Book's counting
Read spans decide its Read text, which bounds what Study may quote; they never
change Study progress, scheduling or grading (ADRs 0156, 0159).
_Avoid_: read range, page span, estimated position.

**Read text**:
The sentences of a Book's current analysis that its counting Read spans cover
entirely. A counting span is a Read span placed in that analysis that lasts at
least the Encounter threshold (5 seconds), the "too brief to have been read"
rule (ADR 0152); coverage is taken across spans together, so a sentence across
a page break counts once both pages were read, while a sentence only partly
covered is not read. The rule is the same in every Book workflow bucket: a Book with no
counting spans has no Read text, the Read bucket included. Study material and
Review contexts never come from outside it, and the Reading position no longer
bounds them; Upcoming text and new-word ordering are unchanged (ADR 0159).
_Avoid_: read part, read portion, unread part (the Reading-position boundary ADR
0159 retires), Read bucket (a Book's placement in Reading, not its text).

**Encounter**:
One time the learner met a word while reading: an Annotation occurrence of a
linked Book's current analysis that begins inside a Read span. A Read span gives
Encounters only for occurrences it newly shows, so scrolling or a redraw does
not count a word twice, while paging back or rereading counts again. A Read span
too brief to have been read, or whose ends cannot be placed in the text, gives
none. Encounters count by effective vocabulary identity, and text the analysis
leaves out gives none. An Encounter is not evidence the word is known; it may
choose the sentence that introduces a new word (ADR 0156), and it never changes
Study progress, scheduling or grading.
_Avoid_: exposure, sighting, view.

**Reading time**:
The time the learner spent reading a Book: the sum of the durations of the Page
visits of its linked Document digests, in total and per Reading day. It counts
only time a Device recorded.
_Avoid_: read time, time spent, session length.

**Last read**:
When the learner last read a Book: the end of its latest Page visit. A Book with
no Page visit has none. It orders the Started Books on Reading after the Current
reading (ADR 0155).
_Avoid_: last opened, last synced, last_read_at.

**Reading day**:
The day a Page visit counts towards. Like the Study day, it begins at a fixed
early-morning hour rather than at midnight, so late-night reading counts towards
the evening it began in. A visit counts for the day it started.
_Avoid_: calendar day, Study day (the same boundary, but Study's own term).

**Highlight**:
A passage the learner marked while reading on a Device, with its text, any
note, and its time. It resolves to the sentences it covers when its linked Book
is analysed, and otherwise stays unresolved. Like a Lookup, it is a signal only.
Deleting it on the Device deletes it in Mouseion.
_Avoid_: annotation (KOReader's wider term, which includes bookmarks), quote,
clipping.

**Document digest**:
KOReader's partial MD5 of a file on the learner's device, the identity its
progress sync and reading statistics report for a document.
_Avoid_: hash, MD5, book ID.

**Document link**:
A Document digest linked to one of the learner's Books, either automatically
because it equals the digest of that Book's Catalog file or Library file, or
because the learner confirmed it. A Book may have several; a digest links to at
most one Book. A digest with evidence that it stands for several documents is
ambiguous: its data is kept unlinked until the learner resolves it.
_Avoid_: book hash, alias (a Catalog-entry alias is a different link).

**Unlinked document**:
A Document digest the learner's device has reported that has no Document link.
Its data is kept and listed with a suggested Book, found by title, until the
learner confirms a link or dismisses it; a title match never links by itself,
and a dismissed document's later data is dropped.
_Avoid_: unknown book, orphan.

**Device**:
A reading device the learner has named in Mouseion, such as a KOReader
e-reader, with its own revocable credential. Every device protocol accepts the
device credential and never the learner's password.
_Avoid_: client, token, app password.

**Installed app**:
Mouseion added to a phone's home screen, opening in its own window. It is the
web app, signed in like any browser, and is not a Device: it has no device
credential and does not appear among the learner's Devices.
_Avoid_: mobile app, native app, PWA (in product language), phone Device.

**Reading feed**:
The OPDS catalog Mouseion offers the learner's Devices: one list of every Book
in Reading that has a Library file, whatever its bucket, which a Device
can sync. A Book never leaves it (ADR 0167), and removing a Book from a Device
is KOReader's concern.
_Avoid_: Catalog (where the learner finds texts), OPDS connection, library.

**Lookup**:
One dictionary lookup the learner made while reading on a Device: the string
looked up, the text selected, its surrounding context and its time. It resolves
to an Annotation occurrence only when its linked Book is analysed and its
context is found in one of that Book's sentences; otherwise it stays unresolved.
It is evidence only: the Book's Lookups section shows it, a Corpus Vocabulary row
shows a word as "looked up N×", and the Study evidence page counts it in Lookups
per 100 Encounters, but it never adds a word to Study, orders new words, chooses
a sentence or changes scheduling, and is never evidence a word is known ([ADR
0194](doc/adr/0194-lookups-are-evidence-only.md)). Mouseion keeps every lookup
it receives, so a re-lookup is a new one.
_Avoid_: look-up word, vocabulary builder word, saved word.

**Study**:
The learner's in-Mouseion review of vocabulary from their reading, on one card
surface: Today's daily plan of reviews and planned new words blended together.
A word the learner already knows can be Marked known instead of practising
recognition; a Mature word that otherwise qualifies can still practise
Production ([ADR 0207](doc/adr/0207-marked-known-holds-recognition-only.md)). A
Mature word's review rotates through Review contexts. It is one continuous stream per study language, drawn from the Corpus,
and it is the only way the learner studies vocabulary. New words come in three
reading tiers: words coming up in the Current reading, then in another Started
Book, and only then by frequency across the Books in Reading (ADR 0156, ADR 0194
§2). Lookups do not order them. Starting, putting aside or finishing a Book
never changes what the learner knows, but reading it reorders new words. It is
separate from Sentence study, which studies one sentence's grammar.
_Avoid_: review deck, practice, SRS, vocabulary study, Explore (a retired idea
for browsing upcoming words).

**Daily plan**:
One language's cards for one Study day, stored in Mouseion ([ADR 0193](doc/adr/0193-one-daily-session-works-from-a-daily-plan.md)
§2, §11). It is unique per learner, language and Study day and holds the day's
recognition reviews in due order, and under Acquiring or Maintaining its due
Production reviews and up to five First Production attempts, and under Acquiring
up to the language's **New words a day** setting of new-word entries, with their
kind, position and completion. Recognition reviews are the anchors, and
Production and new-word entries are spread evenly among them with sparse
positions, each kind keeping its order. A Paused plan holds recognition reviews
only. The Study-day rollover makes it, any Study page that finds none for today
makes it with the same idempotent operation, and the due chip's read does so on
any page. Once it holds an entry the plan does not grow that day: no change of
**New words a day** or **Study status**, and no newly ready material, adds a
card ([ADR 0193 amendment](doc/adr/0193-one-daily-session-works-from-a-daily-plan.md#amendment-2026-12-29-the-days-plan-does-not-grow)).
A plan that has never held an entry, as on the day a language is started, is
filled once: when the ready new words reach New words a day, or no new-word
material is being prepared, leaving aside material waiting for more reading. A
new word whose material has gone stale is swapped at its turn for another ready
word. A review that comes due later in the day is not added, and a plan is
kept as history after its day ends. Today serves its next active incomplete
entry and counts "N left" from it; the plan stays finished for the rest of the
Study day once every entry is complete, Production entries included. An entry
answered Again stays incomplete and returns after five further answers in the
session, before the next entry in plan order, or at once when no other card is
left. A card served before 05:00 and answered after it counts towards the new
day's plan. A Production entry that stops being eligible leaves the plan as
`ineligible` without moving its position or faking a grade, and a same-day
choice Undo restores it when the word is eligible again. The session header
carries tomorrow's forecast beside the reviews left today.
_Avoid_: deck, queue, daily session (Today is the session Today shows), daily
new allowance.

**Corpus**:
The analysed Books in Reading in one study language. Study draws Study
material and Review contexts from all of it, Read Books included, and
Concordance searches it. Adding a Book from the Catalog is how a
learner includes it. New words are ordered by the reading tiers, then by frequency
across all of its Books, Read Books included (ADR 0156); a Book's bucket does
not take it out of the frequency count.
The **Corpus page**, at `/{language}/corpus`, is the destination for the language
as a whole. It has two views, **Vocabulary**, which it opens on, and
**Concordance**. The language's complete lists of Discarded items, where the
learner restores them, and Marked known words, where the learner unmarks them,
have their own page beneath it.
_Avoid_: library, analysed library, collection.

**Boost** (retired):
A fixed list of up to 50 of a Book's most frequent words and Idioms, taken when
the learner boosted the Book. The reading-driven tiers replaced Boosts for
ordering new words (ADR 0156), and no surface offers or lists one; a word that
was on a Boost keeps its Study progress and is ordered like any other.
_Avoid_: focus, priority, pre-read list, Current reading boost.

**Target coverage** (retired by
[ADR 0141](doc/adr/0141-boosts-order-new-words-the-current-reading-is-a-focus.md)):
The fixed 98% coverage up to which the Current reading's words used to come
first among new words. It no longer orders anything and no screen shows it;
new words now follow the reading tiers (ADR 0156).
_Avoid_: readiness, goal, threshold (alone).

**Already known** (retired):
An answer the learner could give when Study introduced a word: the word entered
study already Mature. Retired by ADR 0202: it let a learner claim knowledge
without the early reviews that would catch a false claim, and Got it already
brings a known word to Mature through reviews. A word becomes Mature only
through graded reviews; Marked known is the later, separate claim of knowledge
for a word the learner does not want to study. Words answered
Already known before then, on introduction or on the retired Checklist, keep
their Mature progress, due dates and Already-known events, and their Study
evidence still shows the answer (ADR 0202, ADR 0197 §3). It was an answer, not
a status.
_Avoid_: Known (a retired fact), skip, ignore, Marked known (a status, not an
answer).

**Checklist** (retired):
The Study surface, apart from Today, where a learner answered Already known for
the language's most common words met in Read text (ADR 0191, [ADR
0196](doc/adr/0196-coming-up-is-retired.md) §5). Retired by [ADR
0197](doc/adr/0197-the-checklist-is-retired.md) §1; its landing address,
`/{language}/study/checklist`, its Most common page, its Confirm form and every
earlier Priming, Screening and Coming-up page and form address redirect to the
language's Study page and record nothing (ADR 0197 §5). Words answered there
keep their Mature progress, due dates and `screening` Already-known events
(ADR 0197 §3).
_Avoid_: Screening, Screening page, Priming, placement test, vocabulary test, bulk import.

**Checklist page** (retired):
Up to 40 words on the Checklist, each shown as its headword (with its article
where the dictionary gives one) and part of speech, each starting as Already
known, which the learner may turn into Not yet or Discard before confirming the
page. Retired by [ADR 0197](doc/adr/0197-the-checklist-is-retired.md) §1;
recorded answers stand (ADR 0197 §3).
_Avoid_: batch (a New-word batch), screen, sheet.

**Most common** (retired):
The Checklist source defined by ADR 0179 and ADR 0181: the language's most
common words met in Read text, above the Study frequency floor, shown in a
Checklist page of up to 40. Retired by [ADR
0197](doc/adr/0197-the-checklist-is-retired.md) §1 with the Checklist.
_Avoid_: Screening, common words, frequency deck.

**Coming up** (retired):
The Checklist source that offered the Primer words of the reading ahead over a
chosen span, checked them on Checklist pages and taught the Not-yet words on
Primer cards (ADR 0178, ADR 0190, ADR 0191 §2). Retired by [ADR
0196](doc/adr/0196-coming-up-is-retired.md) as too complex for its unproven
value, and the Checklist by [ADR
0197](doc/adr/0197-the-checklist-is-retired.md); Vocabulary's Coming up
filter shows the reading ahead, and Book detail's **Words in this book**
summary links to it with the Book selected. Its old addresses
redirect to the language's Study page, recording nothing (ADR 0197 §5). Study's
reading-driven new-word order and the New-word reason "Coming up N× in *Title*"
are not this source and stay.
_Avoid_: Priming, pre-reading round, warm-up, Primer batch.

**Not yet** (retired):
The answer on a Checklist page for a word the learner does not know or is not
sure of. Retired with the Checklist by [ADR
0197](doc/adr/0197-the-checklist-is-retired.md) §1; a word answered Not yet is
an ordinary candidate (ADR 0197 §3).
_Avoid_: unknown, don't know, skip.

**Discarded**:
A Study item the learner has judged not worth studying, such as German *31er*
("the number 31 bus"), in one study language across the whole Corpus. Study
never offers it again until the learner restores it. It claims no knowledge: it
is never Mature by being discarded, and its tokens leave the analyzable-token
total of Mature coverage. A Discarded item that was in study keeps its Study
progress but is held, getting no reviews, so restoring it resumes where it was.
The learner discards an item when Study introduces it or on one of its reviews,
by its vocabulary identity, so another part of speech of the same lemma stays a
separate item. Discards made on retired Checklist pages stand (ADR 0197 §3).
_Avoid_: ignored, suppressed, skipped, suspended, buried, dismissed (a Study
report's ending), Already known (a retired claim of knowledge), Occurrence exclusion
(one occurrence only).

**Marked known**:
A word the learner says they can recognise, in one study language across the
whole Corpus. Study skips its introduction and recognition reviews until the
learner unmarks it. The claim counts toward reading coverage without making
the word Mature. A word that otherwise qualifies for Production can still
practise it ([ADR 0207](doc/adr/0207-marked-known-holds-recognition-only.md)).
A word is never both Marked known and Discarded: either replaces the other.
Only words can be marked, by vocabulary identity, never Idioms.
_Avoid_: Known (a retired fact), Already known (a retired answer), familiar,
ignored, Mature (earned only through reviews).

**Study day**:
The learner's day for Study. It begins at a fixed early-morning hour rather
than at midnight, so late-night reviews count towards the day just ending.
_Avoid_: calendar day, session.

**Today**:
The graded part of Study with a daily finish line: it serves the day's **daily
plan** of recognition reviews, planned new words and Production cards blended
together, and is finished once every entry still in the plan is complete,
Production entries included. Planned new words are part of the plan and its
finish line; their first presentation binds progress and material, Got it
completes the entry and Again leaves it incomplete. The session header carries
tomorrow's forecast beside the reviews left today: "About N reviews tomorrow",
counting recognition reviews and eligible Production reviews due on the next
Study day or earlier, with Paused languages forecasting no Production reviews.
Lowering New words a day, or moving the Study status to Maintaining or Paused,
removes only unshown entries and re-spreads the rest of the day; raising the
setting or moving back towards Acquiring changes only later plans. Any other
removal, or its same-day Undo where it has one, also re-spreads the unshown
rest. Once
finished, Today stays finished for the rest of the Study day. Completing the
last entry redirects to the Study overview with a message naming the language,
and opening a finished Today returns there silently; there is no Done page.
_Avoid_: session, queue, daily deck.

**New-word batch** (retired):
A fixed-size group of new words that Today once offered after its reviews for
the learner to take or decline, limited by a daily cap and the backlog brake.
New words now join the daily plan up to **New words a day**; the batch offer,
take, decline, summary and carry-over are retired, and the old
batch addresses redirect to Today recording nothing.
_Avoid_: daily new allowance, new-card limit, quota.

**New words a day**:
A per-language setting of `0`, `5`, `10`, `20` or `30` (default `10`) that
decides how many **new-word** entries an Acquiring **daily plan** takes, blended
among its reviews in reading-driven order from ready material usable in Read
text. It is set on the language's **Study details page** with a plain form
(`POST /study/new-words-per-day`) in every Study status. Lowering it also
shortens today's plan: it removes unshown new words from the end with reason
`setting` and re-spreads the rest of the session. Raising it changes only later
plans and restores nothing that lowering removed that day. Shown and completed
entries count and stay. Maintaining and Paused plans hold none.
_Avoid_: new-word allowance, batch cap, quota.

**No new words today** (retired):
A one-tap control on today's **daily plan** that skipped new words for the rest
of this **Study day** without changing **New words a day**. The session
header's plain form set the flag and removed every active unshown new word with
reason `setting`; its undo cleared the flag and restored those same entries up
to the current setting, filling from ready candidates, then re-spread the
remaining unshown part. Retired by [ADR
0204](doc/adr/0204-no-new-words-today-is-retired.md): **New words a day** on
the Study details page is the only intake control (set it to 0 to skip new
words), the control and its Undo are gone, and a stale form posting
`POST /study/no-new-words-today` or its `/undo` redirects to the language's
Study page recording nothing.
_Avoid_: new-word freeze, pause new words, new-word quota.

**Primer word** (retired):
A word coming up often in the reading ahead that the learner had never met,
which the Checklist's Coming up source offered on a Primer card without any
context (ADR 0178, ADR 0191). Retired by [ADR
0196](doc/adr/0196-coming-up-is-retired.md) §1 and the Checklist by [ADR
0197](doc/adr/0197-the-checklist-is-retired.md); reading-driven new words and
Vocabulary's Coming up filter cover the reading ahead.
_Avoid_: pre-learning word, pre-read list, preview (an incipit), flashcard.

**Primer card** (retired):
The context-free card that showed a Primer word with the Gloss of its Study
material in a Primer session's card step. Retired by [ADR
0196](doc/adr/0196-coming-up-is-retired.md) §1 and the Checklist by [ADR
0197](doc/adr/0197-the-checklist-is-retired.md); a word discarded on one stays
Discarded.
_Avoid_: preview card, introduction card (a new word's first card).

**Primer session** (retired):
One run of the Checklist's Coming up source over a chosen span of upcoming
reading. Retired by [ADR 0196](doc/adr/0196-coming-up-is-retired.md) §1 and the
Checklist by [ADR 0197](doc/adr/0197-the-checklist-is-retired.md); its old
addresses redirect to the language's Study page and record nothing (ADR 0197
§5).
_Avoid_: Primer batch (retired), batch (a New-word batch), Priming, round.

**Pre-screened word** (retired):
A word answered Already known on a now-retired Coming-up Checklist page that had
no Study progress, waiting to enter study when first met in Read text. Retired
by [ADR 0196](doc/adr/0196-coming-up-is-retired.md) §4, and the Checklist by
[ADR 0197](doc/adr/0197-the-checklist-is-retired.md): a pending claim is
dropped and the word is introduced like any other new word; a word that already
entered study this way keeps its progress, its Already-known event with source
`priming` and its reviews.
_Avoid_: known word, pending known, provisional Mature.

**New-word reason**:
Why Study offered a new word, shown on its introduction card before the answer,
in the card's header area: "Coming up N× in *Title*" for a word upcoming in the
Current reading or another Started Book. It is the only reason: Lookups give
none, frequency-ordered words show none, and a review never shows one. It is
worked out from the reading evidence when the card is shown, so it says nothing
when the word no longer qualifies, and it is stored nowhere (ADR 0156,
ADR 0194 §2).
_Avoid_: tier (the ordering's internal place), reason line, explanation (the
Gloss explains the word).

**Keep going** (retired):
The optional stream after Today that served Early reviews and Production cards
(ADR 0164). Retired by ADR 0193 §10: Today's daily plan is the only Study
session; its page and form addresses redirect to the language's Today and
record nothing, and Production progress is kept and scheduled through the plan.
_Avoid_: extra study, bonus round, review ahead, custom study, session (which
any Study visit is).

**Early review** (retired):
A graded review, in Keep going, of a word that was not yet due (ADR 0164).
Retired with Keep going by ADR 0193 §10.
_Avoid_: review ahead, cramming, extra review, practice (ungraded Fluency's
word).

**Study status**:
A study language's standing in Study, chosen by the learner on the language's
**Study details page**: **Acquiring**, **Maintaining** or **Paused**. It decides whether the language takes new words,
never whether its reviews fall due. It configures how a language is studied,
not which languages are studied. Moving to Maintaining or Paused mid-day removes
unshown entries from today's plan with reason `status` and re-spreads the rest;
shown or completed entries and recognition reviews never change. Moving back
towards Acquiring changes only later plans, and nothing a status change removed
comes back that day.
_Avoid_: In study (a word's state), active (the Active study language's word),
mode, Maintenance.

**Acquiring**:
The Study status in which a language's fresh daily plan holds recognition
reviews, Production cards and planned new words up to its **New words a day**
setting, blended among its reviews. Moving to it adds nothing to a plan that
already holds an entry; its new words start with the next Study day.
_Avoid_: active, learning, In study.

**Maintaining**:
The Study status in which a language's fresh daily plan holds recognition
reviews and Production cards; it holds no new words and none are prepared for
it. Moving to it from Acquiring removes today's unshown new words; moving to it
from Paused adds nothing today, and Production cards start with the next Study
day.
_Avoid_: Maintenance, review-only mode, frozen.

**Paused**:
The Study status of a language the learner is not studying for now. Its plan
holds recognition reviews only while it stays Paused: pausing removes unshown
new words and unshown Production entries with reason `status`, while cards
already shown remain answerable. Resuming the language changes only later plans:
nothing that pausing removed comes back that day, and no First Production
attempt is added. It takes no new words and is left out of the counts
that gather the day's Study across languages. Its reviews still fall due, and
its Today still opens.
_Avoid_: suspended, frozen, inactive, archived.

**Study priority** (retired):
Retired by ADR 0195 §4-§5: the **Study overview** orders itself from each
language's status, cards left today and latest recognition or Production review,
so the learner maintains no order. The old priority form redirects to the
overview and records nothing, and the priority column is dropped.
_Avoid_: weight, ranking, preferred language.

**Study overview**:
The Study page across languages, at `/study`, listing each study language in
its automatic order: non-Paused served languages with cards left today first,
then the rest without, then the **Paused** group, then languages Study does not
serve; within the served groups the most recently studied comes first (the
latest recognition or Production review in the language), then by name, and
unserved languages are by name. Each served row shows the
language, its **Study status** only when not Acquiring, the incomplete entries
of today's daily plan (labelled **Cards**) or **Done**, one **Continue** link
to its Today, a **Marked known words** link with its count to the language's
Corpus page, and a **Details** link to its **Study details page**. A language
Study does not serve is last with "Study not
available yet" and its Discarded words and Marked known words links. Opening it
makes today's **daily plan** for every served language that has none, while
preparing nothing and changing no Last study language. It has no active study
language, and each language's Today stays its own page. The Study destination
in the navigation opens it.
_Avoid_: hub, dashboard, shared Today, Today (for the overview).

**Study details page**:
The per-language page under Study, at `/{language}/study/details`, for a
language Study serves (ADR 0195 §2). It holds the language's **Study status**
control, **New words a day** setting, Reported words, links to its Discarded
words and Marked known words on the Corpus page, and Study evidence, and links
back to Study. Each served overview row
links to it as **Details**, and Today's session header links beside **End
session**. Opening it prepares nothing and records nothing: it makes no daily
plan, reconciles no reports, queues no preparation and leaves the Last study
language unchanged. Its plain forms work without JavaScript and return there
with a message naming the saved value. A language Study does not serve has no
Study details page.
_Avoid_: settings page, preferences, language hub.

**Study item**:
What Study introduces and reviews: a word (a vocabulary identity) or an Idiom,
which is identified by its study language and dictionary headword. Each Study
item has its own Study progress and Learned meaning, and takes one place in the daily plan. Neither kind needs the other: an Idiom is introduced whether or
not its member words are in study. "Word" means a vocabulary identity only, so
coverage, which counts word tokens, is unchanged by Idioms.
_Avoid_: learning item, card, entry, word (for an Idiom).

**In study**:
A word Today has introduced, which therefore has Study progress. A word stays
in study whichever Book is the Current reading, and whichever Books are in
Reading.
_Avoid_: learning, active card, enrolled, learning item.

**Study progress**:
A learner's graded review record for one vocabulary identity in one study
language. It belongs to neither a Book nor a sentence, so a new sentence or a
change of Current reading does not reset it. It is the only record of what the
learner knows. Only Today's reviews change it; Already-known answers recorded
before ADR 0202 stand.
_Avoid_: mastery, card state, Known.

**Production progress**:
A learner's separate graded record of producing one Mature word, kept beside
its Study progress and never changing it. It claims no knowledge (ADR 0166).
_Avoid_: production memory, reverse progress, Study progress (the recognition
record).

**Production card**:
A card in Today's daily plan that asks the learner to produce a word that
practises production from a sentence Study has shown for it, with the word
blanked and the sentence's translation as the cue (ADR 0166, ADR 0192). Today
serves a planned production-review or first-production entry in its focus
layout, where it counts in "N left" and finishing.
_Avoid_: cloze card (names its current shape, not the concept), reverse card,
recall card (recognition recalls too).

**First Production attempt**:
The first graded Production card for an eligible word with no Production
progress. Either grade creates the word's separate Production progress, and an
Again repeats the original plan entry. Today plans up to five first attempts a
Study day per language (ADR 0193 §3): *include* choices first, then highest
language frequency, then the deterministic Study key, with a language without
frequency data admitting include-choice words only. They are chosen when the
plan is made: a setting or status change neither restores a removed attempt nor
fills an unused slot that day, while a same-day Production choice Undo restores
the same entry.
_Avoid_: new Production card, first production review, production new word.

**Production band**:
The language-frequency range in which a Mature word practises production by
default (ADR 0192 §2): its language frequency — ADR 0160's summed wordfreq
evidence for its canonical lemma and its distinct Corpus forms — is at least
`ProductionBandLow` (Zipf 3.5) and below `ProductionBandHigh` (Zipf 5.0). A
language without frequency data (Latin, Ancient Greek) has no band. A word
outside the band keeps its Production progress but gets no Production cards
unless included by the learner's Production choice.
_Avoid_: frequency band, intermediate band, production range.

**Production choice**:
The learner's answer to whether a word practises production (ADR 0192 §3,
§4), kept per word vocabulary identity in one study language: *include*
(Practise producing) or *exclude* (Don't practise producing). The latest
choice wins. Include makes a word practise production whatever its language
frequency, Latin and Ancient Greek included, once it is Mature; exclude stops
it practising production even in the band or after an earlier include, so no
first attempt or due Production review is served while it stands; with no
choice the Production band decides. An exclude offers an immediate **Undo**
on the next card, restoring the previous choice and its chosen time or
deleting the row when there was none; Undo closes once another Study action,
a later Production choice for the same word or a Production grade in the
language follows. Excluding a word removes any affected active Production
entry from today's plan as `ineligible` without moving its position or faking
a grade; a same-day Undo restores it when the word is eligible again. A choice
changes no Study progress, coverage, evidence or Production progress.
_Avoid_: production override, production setting, opt-in.

**Practise producing**:
The control in a word's recognition card secondary actions that records
*include* for a word item that does not practise production, naming the word
and its part of speech ("Practise producing *Gewissheit* (noun)"). It is never
offered for an Idiom, returns the learner to the card they came from, and
works without JavaScript. The recognition card of an excluded word offers it
again. A word added before it is Mature starts production practice once it is
Mature (ADR 0192 §4).
_Avoid_: add to production, force production, production card (the card it
leads to).

**Don't practise producing**:
The control on a Production card's answer side and in the recognition card's
secondary actions of a word that practises production that records *exclude*,
naming the word and its part of speech ("Don't practise producing
*Gewissheit* (noun)"). It is never offered for an Idiom, returns the learner
to the card they came from, keeps the word's Production progress, and works
without JavaScript (ADR 0192 §4).
_Avoid_: stop production, remove from production, exclude card.

**Mature**:
A word in study whose current review interval is at least 21 days. A lapse
that shortens the interval below that ends maturity until the word earns it
again. It is the claim of knowledge that reviews earn; coverage counts Mature
and Marked known words.
_Avoid_: known, mastered, graduated, Marked known (a claim no review checks).

**Study material**:
What Today needs in order to introduce a word and carry its learning and
relearning reviews: the one complete study context that introduces it,
together with that context's Gloss and translation. A Mature review uses a
Review context instead when one is ready. It is prepared one word at a time,
shortly before Today needs it, from current evidence with the learner's Lemma
corrections and Occurrence exclusions applied. It is prepared only from Read
text (ADR 0159 §4, [ADR 0196](doc/adr/0196-coming-up-is-retired.md) §3).
_Avoid_: card, deck.

**Study material refresh**:
Replacing a word's Study material whose study context an Analysis update
changed, such as a sentence that is now whole where it was cut before. The
replacement comes from the same occurrence in the new analysis, and the word
keeps its Study progress. Until the replacement is ready, the earlier
material stays in use. The new Gloss becomes the Learned meaning; the learner is
told only when that meaning changed. It is not a correction: a correction says
the occurrence was a different word, a refresh says the same occurrence now has
a different context. A sentence the learner retired with an Unsuitable-context
report stays retired.
_Avoid_: re-prepare, refreshed card, correction (for a refresh).

**Learned meaning**:
The Gloss a word showed when Today introduced it. Review contexts must agree
with it. In a language that uses source-evidence cards, the
Gloss comes from the Evidence-assisted provider pass and must cite at least one
sense of the language's dictionary; it records the senses it cites. If a
confirmed correction shows that the introducing context was not this word, the
next review re-introduces the word with valid Study material and re-anchors its
learned meaning, keeping its Study progress.
_Avoid_: sense (a dictionary entry's meaning), pedagogical sense, definition.

**Review context**:
A study context other than a word's Study material that agrees with its Learned
meaning, used by Mature reviews. Each Mature review shows the word's ready,
unused Review context in rank order: the lowest step first, then a Distinct
form, then a fixed occurrence order; with none ready it keeps the introducing
sentence. Review contexts are prepared one ahead, prefer a form the learner has
met or one coming up in their reading, and their sentence never comes from
outside the Book's Read text (ADR 0159). A Review context is shown once and
never again for that word.
_Avoid_: alternative sentence, variant card, context variant, example sentence.

**Distinct form**:
A form of a word whose written stem differs from every form Study has shown
for it, such as *sah* after *sehen* or *είδα* after *βλέπω*, rather than a new
ending on a stem the learner has seen (ADR 0165).
_Avoid_: irregular form (regularity is not what it measures), new form, unseen
form (it is about the forms Study has shown, not those the learner has met).

**Study report**:
A learner's report, made in Today, that a word's Study material is wrong. It
is one of two kinds:

- **Wrong word**: the occurrence in the study context belongs to a different
  vocabulary identity, such as `kam … umhin` taken as `kommen` rather than
  `umhinkommen`. The word is held: it gets no reviews, is not part of Today's
  finish line, and does not fall overdue, and it keeps its Study progress. The
  report ends when the learner confirms a Lemma correction or Occurrence
  exclusion on that occurrence, when the learner dismisses it, or when an
  Analysis update gives that occurrence a different effective vocabulary
  identity. It opens a remediation screen that previews and confirms the
  correction, and lists the other occurrences in the Corpus with the same
  surface and source lemma, none ticked, for the learner to correct too. It
  changes no vocabulary identity itself.
- **Unsuitable context**: the identity is right, but the study context does not
  teach the word's own meaning, for example because it is part of an Idiom
  (`immer` in *immer wieder*) or because its Gloss or translation is wrong. The
  word is not held. That sentence is never used again as this word's Study
  material or Review context, and the reported card leaves today's daily plan.
  On the introducing material the word is re-introduced from another context;
  on a Review context its Study material is unaffected, nothing is re-introduced,
  and the next Mature review uses the next Review context.

_Avoid_: flag, suspend, bury, bug report.

**Held**:
A word an open Wrong-word report keeps out of Today: it gets no reviews, is
not part of Today's finish line, does not fall overdue and keeps its Study
progress. Its count in plain words ("1 word is held because you reported it")
shows on the language's **Study details page** beside Reported words and on the
idle Today page, not in a focused Study session.
_Avoid_: suspended, paused, buried.

**Stale card**:
A card still on screen whose action can no longer be recorded, because it was
answered since, its word left Today, or its sentence was replaced by a Study
report or a correction. Acting on it records nothing and returns the learner to
Today. A change of Study day alone does not make a card stale.
_Avoid_: expired card, old card, invalid card.

**Study evidence**:
The per-language page at `/{language}/study/evidence` showing whether Study is
reducing the learner's dictionary use and whether Mature reviews rotate. Its
first table shows Lookups per 100 Encounters, with the Encounters and Lookups,
for words not in study, in study but not Mature, Mature in a form Study has
shown, Mature in a Distinct form Study has not shown, and Mature in another form
Study has not shown, each word classified by its Study state at the moment it
was met; forms Study has shown include used Review contexts. Its second table
shows the Again rate on Mature reviews, with a Review context and with the
introducing sentence, and the share of those reviews that had a Review context
ready. Only reviews since rotation began are counted. It is computed from
current Encounters, Lookups and the review log every time it is read and is
stored nowhere. It is not a Study report: that is a learner's Wrong-word or
Unsuitable-context report (ADR 0135).
_Avoid_: Study report, learning analytics, dictionary-use report.

**Fluency** (retired):
The ungraded, open-ended part of Study that once followed Today's reviews and
new words, cycling mature words through Fluency contexts. It changed no Study
progress. ADR 0157's D2 retired it, and #3295 dropped its tables; nothing
replaces it, because Review contexts are graded Mature reviews, not an ungraded
practice.
_Avoid_: Explore, free review, cram, extra reviews, Fluency Development.

**Fluency context** (retired):
A further study context of a mature word, beyond its Study material, in which
the word carried its learned meaning, preferably in a different form. It was
retired with Fluency in ADR 0157's D2, and #3295 dropped its table.
_Avoid_: example sentence, variant card, context variant, alternative sentence.

**Concordance**:
A listing of a word's (or lemma's) occurrences with their surrounding context,
at the scope of a Book or of a study language's Corpus. Context
covers both the linear text around each occurrence and the occurrence's
syntactic role from dependency parsing. It lists every occurrence, including
ones that are not vocabulary, such as proper nouns and separable particles. A
lemma query applies confirmed Lemma corrections, and excluded occurrences are
hidden from every word query. A Construction query lists the parallels of one
Construction, reached from Sentence study; it ignores corrections and
exclusions unless it is narrowed to an anchor lemma.
_Avoid_: KWIC (a rendering style, not the feature), occurrence list.

**Sentence study**:
The learner's study of one complete study context, with each word's analyzed
morphology and, where the analysis has syntax, its dependency relation and head.
It is where construction-level help belongs: where the analysis supports them,
it names the sentence's Constructions, each with its Concept note.
_Avoid_: sentence detail, parse view.

**Dependency relation**:
The syntactic function a token (the dependent) fulfils relative to its head
in a sentence's dependency parse, for example `nsubj` (subject), `obj`, or
`advcl` in Universal Dependencies, or `SBJ`, `OBJ`, `ADV` in an AGDT
(`native_agdt`) analysis; the analysis's syntax state says which scheme it
uses. One of the dimensions of a sentence's surrounding context; what makes
grammar-aware concordance queries and syntactic sentence scoring possible.
_Avoid_: parse tag, syntax label.

**Head** (governor):
The token a dependent attaches to in a dependency relation. The root of a
sentence is its own head. Headedness is part of an occurrence's persisted
context, so an occurrence can be located under its governor or its dependents.
_Avoid_: parent (implementation flavoured), controller.

**Dependent**:
A token whose dependency relation attaches it to a head. A queried lemma's
dependents in a specific relation are what a grammar query returns.
_Avoid_: child, argument.

**Unprinted syntax node**:
A node of a sentence's syntax tree with no printed word, such as an AGDT
ellipsis node standing for an understood verb. It keeps its relation, head and
tree position, and a printed word may depend on it, but it has no form, lemma,
morphology or vocabulary identity and is never an Annotation occurrence.
Learner-facing text calls it "an unprinted word" and never guesses what it is.
_Avoid_: ellipsis token, empty token, elided word (for the stored node).

**Construction**:
A syntactic pattern of a study language, such as the genitive absolute or a
result clause, that Mouseion identifies from an analysis's syntax and names in
Sentence study. It is defined per language over the analysis's syntax scheme
and has a stable construction id. It is not an Idiom: an Idiom is a lexical
multiword unit with its own dictionary entry, while a Construction is a
grammatical shape any words can fill.
_Avoid_: grammar point, pattern (alone), idiom, phrase.

**Construction occurrence**:
One Construction found in one exact analysis: its Construction anchor and its
Construction extent, with an optional Construction subtype. Occurrences may
nest and overlap; one anchor may carry several different Constructions, never
the same one twice. It is a derived reading of the analysis's frozen parse, not
evidence: it can change when the Construction detector version changes, and no
card or count depends on it.
_Avoid_: construction match, detected construction, hit (outside measurement).

**Construction anchor**:
The one Annotation occurrence that signals a Construction occurrence, such as
the conjunction of a conditional clause or the participle of a genitive
absolute. It is always a printed word, never an Unprinted syntax node.
Concordance centres a parallel on it, and a lemma filter applies to it.
_Avoid_: head (a dependency term), trigger, keyword.

**Construction extent**:
The set of printed words that belong to a Construction occurrence: the
anchor's subtree, read through the syntax scheme's adapter. It may be
discontinuous, so it is a set of words, not a span. Unprinted syntax nodes
inside it are not members.
_Avoid_: span, range, scope.

**Construction subtype**:
An attribute of one Construction that distinguishes its forms, such as natural
or actual result, or the case of an articular infinitive's article. A subtype
is not a separate Construction. One that cannot be determined is omitted, and
the Construction is still shown.
_Avoid_: construction type (for the attribute), variant.

**Subtype label**:
A Construction subtype that has cleared the shipping bar on its own and is
therefore shown to the learner, for example "natural result". An occurrence
whose subtype is not a Subtype label shows the Construction's name with no
subtype.
_Avoid_: hedged label, tentative subtype.

**Construction detector version**:
One integer per syntax scheme that identifies how Mouseion reads Constructions
from a parse: the scheme adapter's normalisation, the detectors, their
reviewed verb lists and the shipping gate that decides which Constructions and
Subtype labels are on. Changing any of them bumps it and rebuilds every
analysis's Construction occurrences without learner confirmation; until an
analysis is rebuilt it shows no Constructions. Where Mouseion is not confident
it abstains silently, with no hedged labels and no "none found" statement.
_Avoid_: detector model version, construction analysis version.

**Grammar reference**:
The printed reference grammar a study language's Constructions cite, with a
stable § numbering Mouseion can link to: Smyth 1920 for Ancient Greek, Allen &
Greenough for Latin. Mouseion shows the citation ("Smyth 1920 §2070") and
links to it, and never reproduces its wording.
_Avoid_: Smyth (for the general concept), grammar source.

**Concept note**:
Mouseion's own reviewed description of one Construction in one language: a
learner-facing name, a one- or two-sentence definition and one Grammar
reference citation. It is presentation looked up when the page renders, not
analysis evidence, so editing it changes no analysis.
_Avoid_: grammar entry, Smyth note, definition (alone).

**Full lemma** (compound lexeme):
The dictionary lemma a word's meaning lives in, reattached from the analyzer's
base form: *aufstehen* rather than *stehen* for a German separable verb,
*farcela* rather than *fare* and *pentirsi* rather than *pentire* for an
Italian procomplementare or inherently pronominal verb. A single-word headword
becomes a Full lemma, decided by a closed list, and the analyzer's base form is
preserved as the raw lemma. An opaque pronominal or mediopassive verb, whose
meaning cannot be composed from the base verb and its clitics or voice, is
reached through its own headword; a compositional one keeps the base verb; one
whose meaning the dictionary lists only as a sense under the base verb stays
there. A multiword headword is reached as an Idiom, not a Full lemma (ADR 0186
§1). A Greek opaque mediopassive verb is a Full lemma from a closed, reviewed
list: *χάνομαι* ("get lost") rather than *χάνω* ("lose"), *βρίσκομαι* ("be
located") rather than *βρίσκω* ("find"). A compositional passive (*γράφτηκε*)
keeps the active verb (ADR 0188 §1).
_Avoid_: compound lemma (ambiguous with lexical compounding), prefixed lemma.

**Adjectival noun**:
A German noun formed from an adjective that keeps adjective endings: *der
Reiche*, *ein Reicher*, *die Reichen* ("the rich"), *der Geistliche*. It is its
own vocabulary identity, separate from both the adjective (*reich*) and any noun
spelled like it (*das Reich*, "empire"). It is cited in its weak form
(*Reiche*), and its meaning is the gender-neutral one (*rich person*, not *rich
woman*). The analysis may not be able to tell an
occurrence apart from that noun, as with *den Armen* (the poor, or arms); such an
occurrence keeps the analyzer's identity, and the learner fixes it with a
Wrong-word report.
_Avoid_: noun form, nominalization (also covers *das Lesen*), substantive.

**Lemma**:
The citation form an analyzer assigns to a token (for example `stehen`), the
raw input from which a language-specific normalization profile derives the
canonical lemma. Not to be confused with a Full lemma, a reattached dictionary
headword.
_Avoid_: root (morphology), base form (ambiguous).

**Effective vocabulary identity**:
The language, canonical lemma, part-of-speech and lexical discriminator
attributed to an analyzed occurrence in learner-facing vocabulary after any
confirmed correction. It can differ from the preserved analyzer assignment; an
excluded occurrence contributes none.
_Avoid_: edited analyzer lemma, global corrected lemma.

**Eligible occurrence**:
An analyzed occurrence that counts as vocabulary, judged from the analysis alone:
its lemma is an admissible word in its language, its part of speech is NOUN,
VERB, ADJ or ADV, it is not a Separable particle, and it is not a closed-list
function word such as French *pas* or Greek *δέ*. The domain owns the rule
(ADR 0180), and SQL never restates it. Lemma corrections, Occurrence exclusions,
person names and speaker labels are separate decisions, not part of it, as are
Study's own checks such as the Study frequency floor.
_Avoid_: vocabulary token, content word, valid occurrence.

**Lexical discriminator**:
A scheme-qualified string that keeps two vocabulary identities with the same
language, canonical lemma and part of speech apart, such as `morpheus:2`. It is
empty for vocabulary with no source discriminator. A learner correction never
sets or clears it.
_Avoid_: homograph id, sense id.

**Citation headword**:
The learner-facing citation form of a vocabulary identity: for an imported
classical text, the source lemma with any trailing homograph number removed
(for example δέω for δέω2). Learner-facing views show the headword, while the
stored canonical lemma is the language profile's key.
_Avoid_: canonical lemma, dictionary key.

**Bare lemma with a numbered sibling**:
An imported classical vocabulary identity whose source lemma carries no
homograph number while its work numbers another form of the same lemma. It stays
a separate identity, and learner-facing views label it "the source gives no
homograph number" so the learner knows why it is listed apart from the numbered
form.
_Avoid_: unnumbered homograph, null discriminator.

**Imported analysis**:
Reading a pinned pre-annotated source file through one bounded, checked adapter
and writing it as an ordinary analysis run, without the NLP service. The run
records its versioned interpretation and its syntax state: `ud`, `native_agdt`
or `absent`. The syntax state names the scheme of every relation and head in the
run. Consumers show "Syntax unavailable" for an `absent` run. A `native_agdt`
run stores the source's AGDT relations and heads, with Unprinted syntax nodes;
generic UD consumers treat it as having no UD syntax, and its relations reach
the learner through Constructions, the plain-English Word relations in Sentence
study, and the Book's CoNLL-U download. That export keeps the AGDT relations
verbatim in DEPREL and, for a `native_agdt` run, writes the whole AGDT graph in
DEPS, with each Unprinted syntax node as an empty node; the `ud` and `absent`
runs keep DEPS `_`. The export carries the imported source's notice in its
header, and an analysis the NLP service produced for the same language carries
none.
_Avoid_: NLP analysis, corpus sync.

**Provider payload assessment**:
The reviewed, recorded disposition for sending one language's exact
external-provider payload (the Evidence-assisted provider pass, the LSJ sense
summary, or the Idiom card) to the configured provider for personal use. An
assessment names the payload kind it covers. It is compiled reviewed data,
pinned to a provider, prompt contract and transmitted field set. A payload whose
assessment is unrecorded, or whose configured provider, prompt or fields no
longer match the record, fails closed before any request is transmitted. An
assessed payload with no recorded assessment for its kind and language also
fails closed; a payload that is not assessed does not consult the gate.
_Avoid_: consent flag, provider allowlist.

**Vocabulary**:
The view of the Corpus page that lists the effective vocabulary identities
evidenced in one study language's Corpus, or in the Books of it the learner
selects, including single occurrences, each with its Study state. A word is
listed when any selected Book contains it. It lists words, never Idioms, and
only words with current evidence, so it is not the complete list of Discarded
items or Marked known words. A Book's detail page summarises that Book's words
and opens this view with the Book selected.
_Avoid_: Browse (the retired per-Book word list), known-vocabulary list,
prepared-deck candidates, Browse selection.

**Browse selection** (retired):
An owner- and study-language-scoped unnamed selection of effective vocabulary
identities that Vocabulary Browse once kept before creating a Custom deck. ADR
0085 retired it as a value and action: Browse shows no selection controls, and
the selection is neither read nor written. Stored rows may remain until a schema
cleanup is approved under ADR 0038 and ADR 0070.
_Avoid_: custom deck, prepared deck, temporary filter result.

**Lemma review** (retired):
Retired by ADR 0136: the Book-scoped queue is gone, and so is the lemma-risk
assessment. A wrong vocabulary identity is fixed only from a Wrong-word Study
report, on its remediation screen, with the existing preview-and-confirm step
for a **Lemma correction** or **Occurrence exclusion**.
_Avoid_: lemma fix, lemma audit, dictionary check.

**Lemma review flag** (retired):
Retired by ADR 0136: no occurrence is flagged in advance; the learner finds a
wrong word in Study and reports it.
_Avoid_: invalid lemma, unconfirmed lemma.

**Lemma suggestion** (retired):
Retired by ADR 0136 with Lemma review flags: nothing proposes a lemma in advance,
and the learner decides on the remediation screen.
_Avoid_: automatic correction, LLM correction.

**Lemma correction**:
A learner-confirmed alternative canonical lemma for one occurrence in a Book's
exact analysis, governing its effective vocabulary identity (and so Study and
coverage) while preserving analyzer evidence. It need not have a dictionary entry, can be made without a
flag, and is never applied globally. The only automatic step across analyses
is an Analysis update copying it onto the same word (same source span, surface
and source lemma) in the new analysis.
_Avoid_: spelling correction, dictionary correction, global lemma override.

**Occurrence exclusion**:
A learner-confirmed choice to omit one analyzed occurrence from vocabulary
selection while retaining it in the Book's source and analysis evidence. It
does not remove it from analyzable-token coverage or exclude other occurrences of
that lemma.
_Avoid_: delete token, ignore lemma.

**Collocation**:
Words that co-occur with a queried lemma within a limited span (typically the
same sentence), counted across an analyzed Book or study language. A
concordance enhancement considered for a later milestone, not part of the
persistence foundation.
_Avoid_: co-occurrence (fine in prose), n-gram.

**Knock-out criterion**:
A sentence-quality rule whose failure rejects a candidate sentence outright,
regardless of its gradual score — for example an incomplete boundary, or no
finite verb and subject. Distinct from the gradual criteria that only rank.
_Avoid_: hard rule, gate reason.

**Representative sentence**:
The sentence chosen for a lemma's recognition card: among accepted candidate
sentences, one whose target is not part of an idiom candidate leads when the
language's idiom-card switch is on; otherwise the highest-scoring accepted
candidate sentence, with source order breaking ties. It is always the learner's
complete source sentence — the occurrence's study context — never truncated or
paraphrased.
_Avoid_: example sentence (ambiguous with the historical
`example_sentences` store), best sentence.

**Sentence quality**:
The deterministic, explainable score a candidate sentence receives as a
potential representative, computed when Study prepares material from its tokens
and dependency structure (GDEX-informed). It has two parts: the knock-out gate (accept or
reject) and the gradual score (ranking among accepted candidates).
_Avoid_: sentence score (fine in prose), readability.

**Dictionary index**:
The local, read-only collection of dictionary entries (Wiktionary-derived,
LSJ-derived for Ancient Greek, and Lewis & Short-derived for Latin) used as
meaning evidence and dictionary-form evidence for cards. It is not learner or Book state.
_Avoid_: dictionary database, lexicon service.

**Sense**:
A distinct meaning of a lemma within a dictionary entry. It may have a
source-provided gloss and other identifying context. A sense is evidence for a
card's meaning, not necessarily the wording shown on the card.
_Avoid_: definition (the full native-language explanation, a separate deferred
field), translation.

**Gloss**:
The short English equivalent of the target lemma, in the sense its
representative sentence uses, rendered on the card back. It is in citation
form: verbs as "to …", nouns singular without an article, adjectives in their
base form. It is the common equivalent of the lemma unless the sentence clearly
uses a different or narrower sense. It is never a definition-style paraphrase
and never carries the sentence's inflection, number or arguments. It expresses
one meaning, not a list of senses; one to three words or close comma-separated
synonyms are preferred, with a longer phrase only where a short cue would
mislead. It is distinct from the English translation of the whole sentence.
_Avoid_: definition, translation (the contextual whole-sentence field).

**Dictionary gloss**:
A source-provided English explanation of a dictionary meaning, used as evidence
for a card's contextual Gloss rather than necessarily displayed verbatim.
_Avoid_: local gloss, definition.

**Meaning evidence**:
Source-attributed dictionary senses relevant to a target in its representative
sentence: Wiktionary for modern languages, LSJ for Ancient Greek, Lewis & Short for
Latin. Meaning evidence informs the contextual Gloss without dictating its wording; the
sentence itself may support a context-only gloss when no sense fits.
_Avoid_: card Gloss, undifferentiated definitions.

**Dictionary entry display**:
The target's dictionary entries, every one the lookup returns, in source order,
each with its whole sense hierarchy, shown on a card when no contextual Gloss is
supported. It abstains from choosing an entry or a sense rather than ranking or
truncating.
_Avoid_: definition, first sense, Gloss.

**Forms line**:
A word's key dictionary forms, shown on a Study card's answer side after its
part of speech, such as a noun's article and plural, a verb's principal parts,
an Ancient Greek adjective's feminine and neuter, or an Adjectival noun's
"der/die Reiche, ein Reicher, die Reichen".
Its forms are Wiktionary-derived in every language, including Ancient Greek,
whose Meaning evidence stays LSJ-only.
_Avoid_: inflection table, paradigm, Forms found (Concordance's forms seen in
the Corpus).

**Sense summary**:
A historical label for a provider-written, context-free condensation of one
dictionary entry, each part citing the entry's senses. It belonged to the
retired Prepared deck (ADR 0136); no current surface requests or shows one.
_Avoid_: Gloss, contextual meaning, definition.

**Fallback gloss**:
A historical label for a card's English meaning cue supplied when dictionary
evidence was absent or unsuitable for the representative sentence. It named the
fallback path, not a separate kind of learner-facing meaning.
_Avoid_: definition, Gloss (when referring to the historical fallback path).

**Analysis resource**:
A third-party layer from which the learner receives only derived linguistic
labels about a text: sentence boundaries, lemmas, parts of speech, morphology or
syntax. Models, embeddings, character models, treebanks and lemma tables are
typical. Classification is per layer, so one artifact can hold both an Analysis
resource and Source content.
_Avoid_: tool, data, asset, model (for the general category).

**Source content**:
A third-party layer whose own expression reaches the learner, either shown in
Mouseion: texts, translations, dictionary
definitions.
_Avoid_: data, asset, corpus (for the general category).

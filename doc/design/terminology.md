# Terminology

Status: **Canonical learner-facing design language.** It uses the glossary in
[`CONTEXT.md`](../../CONTEXT.md) and the copy of the shipped templates; when
they disagree, the glossary wins and the copy is a bug. Analysis terms follow
[ADR 0040](../adr/0040-one-current-analysis-per-book.md) and
[ADR 0049](../adr/0049-reading-intent-triggers-analysis.md); Current reading,
bucket and history language follows the
[Reading workflow](../features/reading-workflow.md) and
[ADR 0153](../adr/0153-book-reading-state-is-a-projection.md). Journey and
Primary Goal terms in older ADRs are historical; they must not become active
learner-facing navigation or plan labels.

Use these terms consistently in navigation, headings, actions, status messages,
future feature documents, and tests. Backend names may remain in code, APIs,
logs, and operational detail, but should not become primary learner-facing
language without a product reason.

## Principal learner-facing concepts

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Reading** | Every Book the learner has chosen, on one page at `/reading` across every study language: the Current reading hero, the **Also reading** cards and the **More started books** row, then **Needs your attention**, the Updates notice, the sections Preparing, Started, On hold, To Read and Read, and a language filter on Your books. It is a collection, not a task list or readiness ranking. | My Books, My Library, Dashboard |
| **To Read** | The visible bucket for a chosen Book with no Reading event, ensuring acquisition and analysis when needed. Started, On hold and Read are the other buckets; each Book appears in exactly one, and the Current reading is a Started Book, not a bucket. To Read is in title order unless the learner chooses the optional **most readable** sort by Mature coverage. | Inbox (retired), Reading status, Journey position, Set Aside (retired), Hidden (retired) |
| **Reading** (earlier page) | A separate Reading page that held the Current reading was retired by ADR 0136; Reading (formerly My Books) holds what it held, and `/reading?reading={bookID}` opens that Book's detail page. "Current reading" remains the role a Book has. | Reading Journey, learning queue, plan, roadmap |
| **Current reading** | The one Book currently being read across every study language, chosen in tiers (the latest qualifying Reading day, else the latest Last read, else the latest Reading status report) and shown as the hero of Reading. Its upcoming text orders new words in its own study language (ADR 0156) but never changes Study progress, scheduling or grading. Finishing records history and changes no vocabulary. | Primary Goal, current project |
| **Read next** (retired) | Retired by ADR 0153: a Book becomes Started from its Device's Reading Book status and Read from a completion, so no action makes a Book current; it becomes the Current reading by its Device's qualifying Reading days. | Start, Start reading, Switch, Switch current reading, Choose what to read next, Choose as Primary Goal, Where next? |
| **Read / Read again** | Read is the visible bucket for a Book with a completion, not a stored disposition. Read again is retired by ADR 0153; a Device's Reading status starts a Read Book again without deleting prior completions. | Read as a disposition; reread replaces history |

Reading intent is expressed by adding a Book (a Calibre push or Catalog
**Add**). Reading derives one visible bucket per Book from its latest Reading
event: To Read, Started, On hold or Read. The Current reading is the one Started
Book across every study language with the latest qualifying Reading day and
opens Reading as the hero; up to three other Started Books read in the last 14
days follow as **Also reading**, every other Started Book folds into the **More
started books** row, and one not read in the last 14 days is **Not read
recently**. None of these is a separate bucket. A learner may have no current
Book and no To Read Books; neither state implies failure or urgency.

**Reading Horizon** may remain an internal design metaphor for changing
possibility. **Campaign**, **milestone**, **destination**, and **Journey
completion** are not primary learner-facing concepts.

## Study reports

Owned by [ADR 0135](../adr/0135-study-reports.md).

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Report** | The control on a revealed Study card that says the card's material is wrong. A reported review is not graded. | Flag, Mark as wrong, Bury |
| **Wrong word** | The report kind for an occurrence that belongs to another word. The word is held and gets no reviews until its occurrence is repaired on the report's remediation screen. | Bad lemma, Error |
| **Unsuitable context** | The report kind for a sentence that does not teach its word, for example inside an Idiom. The sentence is never used for that word again. On an introducing card the word comes back on the next Study day from another one; on a Review-context card the word's material is unchanged and the next Mature review uses another context (ADR 0157 §12). | Bad sentence, Skip |
| **Reported words** | The page listing the words held by open Wrong-word reports. | Held words (as a destination), Reports |
| **Held** | A word an open Wrong-word report keeps out of Today; counted in plain words ("1 word is held because you reported it"). | Suspended, Paused |
| **Discard** | The control that removes a word or Idiom from Study everywhere, with Undo on the next card and Restore from the Corpus page or Book detail. A discard is never a grade and claims no knowledge. See [`study.md` § Discarding](../features/study.md#discarding). | Delete, Ignore, Suspend |
| **Discarded** | The state of an item the learner discarded, shown on Book detail and in the Corpus page's list. | Removed, Known |
| **Set aside** (proposed, [ADR 0194](../adr/0194-set-aside-replaces-discard-and-study-reports.md)) | The one control on every Study card besides its answers, and the state it leaves the item in: held, claiming no knowledge, until sorted on the Corpus page's Set aside list (Restore, Already known, Wrong word, Bad sentence). It will replace **Discard**, **Discarded** and the card's **Report**; until it ships, the rows above apply. | Discard, Park, Flag, Snooze, On hold |
| **Undo** | Takes back a Study action while its offer is shown: an Unsuitable-context report (**Next** moves on and ends it), a discard (any other Study action ends it), or **Don't practise producing** (another Study action, a later Production choice for the same word or a Production grade in the language ends it). | Revert, Cancel report |

## Study cards and the Checklist

Owned by [ADR 0178](../adr/0178-primer-words-prepare-the-learner-for-upcoming-reading.md),
[ADR 0190](../adr/0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md)
and [ADR 0191](../adr/0191-the-checklist-merges-priming-and-screening.md).

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Primer word** | A word coming up in the Current reading that the learner has never met, offered before it is read. A Primer word is not in study and a Primer session writes no Study progress. | Pre-taught word, upcoming word (as a kind of card), warm-up word |
| **Primer card** | The card for a Primer word in a Primer session's card step: the headword and New-word reason on the front, the Meaning, part-of-speech and forms line on the back, and never a sentence. Again and Got it answer it; Already known is on the Checklist page. | Preview card, pre-reading card, Priming |
| **Primer session** | One run of Coming up on the Checklist: every qualifying Primer word in the span of upcoming reading the learner chose, from their current Reading position, ready or not, checked on Checklist pages then served as Primer cards with waiting cards after ready ones. Leaving keeps what was answered; the next session starts afresh from wherever they are then. | Primer batch (retired), batch (a New-word batch), Priming, round |

## Production practice

Owned by ADR 0166 and
[ADR 0192](../adr/0192-production-cards-activate-intermediate-vocabulary.md).

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Production card** | A card in Today's daily plan that asks the learner to produce a Mature word that practises production from a sentence Study has shown for it, with the word blanked and the sentence's translation as the cue. **Again** and **Got it** answer it; nothing is typed. | Cloze card, reverse card, recall card |
| **Production band** | The language-frequency range in which a Mature word practises production by default (ADR 0192 §2): its language frequency is at least Zipf 3.5 and below Zipf 5.0. A language without frequency data has no band. | Frequency band, intermediate band, production range |
| **Production choice** | The learner's answer to whether a word practises production, kept per word vocabulary identity in one study language: *include* or *exclude*. The latest choice wins, and a choice changes no Study progress, coverage, evidence or Production progress. | Production override, production setting, opt-in |
| **Practise producing** | The quiet control in a word's recognition card secondary actions that records *include* for a word item that does not practise production, naming the word and its part of speech ("Practise producing *Gewissheit* (noun)"). It is never offered for an Idiom and works without JavaScript. | Add to production, force production, production card (the card it leads to) |
| **Don't practise producing** | The quiet control on a Production card's answer side and in the recognition card's secondary actions of a word that practises production, recording *exclude* and naming the word and its part of speech ("Don't practise producing *Gewissheit* (noun)"). It is never offered for an Idiom, keeps the word's Production progress and works without JavaScript; the next card carries its **Undo** status line. | Stop production, remove from production, exclude card |

## Books and acquisition

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Catalog** | The authenticated destination at `/catalogs` where one search and the Language filter (its only language control) cover the built-in, read-only Classical catalog as a card section. A learner's own books come from their Calibre libraries, which the Catalog points to. | Catalogs (the retired plural label), library, Browse (the vocabulary view), Import books, ingest books |
| **Add** | Choose a Catalog entry for Reading. It creates the Book as To Read, then acquires the current EPUB when needed and ensures whole-book analysis once. The control's copy says adding prepares the text for reading; the confirmation names the Book, keeps the Catalog's Language filter, and links to Reading, the same for every source. | Add to library, import, queue |
| **I've read this** | Record a Catalog entry the learner read outside Mouseion. It creates the Book as Read with a **Previously read** record, or records the completion on the existing Book, downloads nothing and changes no vocabulary. It is offered on every Catalog card and once per Edition of a classical Work on the Work page; a classical Work is one Book, so there is no per-book control. | Mark as read, import as read |
| **Mark as previously read** | The Reading form of **I've read this**. It appears only on an unstarted To Read Book and moves that Book to Read. | Mark as read, complete book |
| **Move to To Read** (retired) | Retired by ADR 0153 with the stored disposition. Add (a Calibre push or Catalog **Add**) creates the Book as To Read; Read again is gone. | Start analysis, import and analyze, add to queue |
| **Catalog connection** (retired, ADR 0147) | A learner-owned OPDS endpoint and credentials. Retired: the app no longer creates, manages, syncs or reads connections, and their data is deleted. Do not use it in new copy. | Global catalog, admin catalog |
| **Catalog sync** (retired, ADR 0147) | The periodic reconciliation that maintained each OPDS connection's Catalog index. Retired with the connections: no job runs it and Activity does not list it. | Import all books, mirror, admin sync |
| **Catalog entry** | One entry of the built-in Classical catalog. It is browsable and addable but is not a Book until the learner chooses it. (An entry of a retired OPDS connection's Catalog index is retired with it, ADR 0147.) | Imported book, synced Book |
| **Metadata-only Book** | A Book with active Reading membership and no validated EPUB source snapshot yet, such as a Classical Book awaiting preparation or a retired catalog Book that was never pushed. | Imported book, acquired book, placeholder source |
| **Lazy content acquisition** | Fetch or import and validate EPUB content only after the learner expresses intent to use a metadata-only Book. A Calibre push or Catalog **Add** triggers acquisition and analysis. A never-pushed catalog Book is not fetched: it asks to be pushed from Calibre. | Sync download, automatic analysis |
| **Book preparation** | The durable work that makes a To Read Book readable. It has two kinds, **Classical preparation** and **EPUB preparation** (acquire, then analyze), and **Activity** (`/activity`) shows every preparation job grouped by Book: in learner words on its timeline, and in its Technical details table with kind, status, stage, code where one exists, attempt, and created and finished times in UTC. An EPUB preparation appears as its acquisition row and its analysis row. Activity also shows a Book's **Device file** job, which is not preparation and never changes when the Book became ready. | Download job, import, processing |
| **Device file** | The EPUB Mouseion generates for a classical Book from its published analysis and serves through the Reading feed, so the Book can be read in KOReader. Its own Activity entry, "Couldn't make the device file", offers **Retry** when making it failed. Book detail says quietly when the Device will offer to replace the file after a confirmed Analysis update. A failed or replaced file never changes the Book's preparation, readiness or vocabulary. | Generated EPUB, export file |
| **Queued / Running / Completed / Failed / Cancelled** | The one lifecycle vocabulary every row of Activity's Technical details uses, for Book preparations. | Processing, Syncing, done |
| **Book** | The learner-facing bibliographic object, led by title and author and qualified by edition when evidence depends on it. | Source, corpus, artifact when referring to the book |
| **Book cover** | The optional catalog-supplied image representing a Book. It may lead visually in Reading and support identity on the Book detail page, but title and author remain visible and authoritative. | Cover art, thumbnail when referring to the metadata |
| **Title plate** | The image Mouseion composes from a text's own title, Greek title and author where no Book cover exists, such as for every Classical Reading unit. Presentation only: never retained, never supplied by a catalog. | Generated cover, placeholder cover, title initial |
| **Source snapshot** | Immutable acquired EPUB bytes and extracted units, used when provenance matters. | Book version when no content revision is meant |

Mouseion's EPUB acquisition path is the Calibre push; OPDS catalog connections
are retired (ADR 0147). Do not promise direct EPUB upload unless a shipped
route and feature contract support it. Reading intent — expressed by a push or
Catalog **Add** (Classical) — acquires and validates content when needed as an
ensure-once consequence. Historical compatibility artifacts may retain **Add to
My Books** or **Add to library**.

## Scope and analysis

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Current analysis input** | The analyzed portion of the current extracted EPUB snapshot: its identified main text when declared EPUB structure provides one, otherwise the complete snapshot. Source revision and extracted-unit provenance remain durable internal facts. | Unscoped text, inferred content |
| **Stale analysis** | Existing evidence belongs to an older EPUB content revision. | Current evidence, failed Journey membership |
| **Analysis trigger** | Adding a Book (Calibre push or Catalog **Add**) submits asynchronous preparation and analysis as needed. | Start analysis, continue, process book |
| **Analysis run** | One durable queued/running/completed/failed/cancelled analysis run. | Job in primary learner-facing copy |
| **Current analysis evidence** | The Book's current completed evidence, owned by the Book and presented from Reading and the Book detail page. Immutable runs and exact source/revision provenance remain backend and operational audit facts. | Completed analysis #N, latest result, analysis history on the learner surface |
| **Analysis evidence** | Current coverage and warning-only quality information used by Reading; internal thresholds and top-unknown data remain available to analysis services without a learner-facing detail page. | Dashboard metrics, difficulty score, text profile on the learner surface |
| **View in Reading** | The Catalog confirmation's link to the Book just added or recorded as read. Elsewhere a Book links to its **Book details**. | View job, view exact result |
| **Not analysed yet** | Current acquired content has no completed analysis; a recovery action may accompany the note when available. | Not assessed as 0%, analysis failure |
| **Analysis failed** / **Content unavailable** | A factual current-evidence state. Keep its adjacent recovery action when one is available, and do not expose an action whose route or preconditions are invalid. | Dead retry link, failure framing for absent evidence |
| **Re-analysis queued** / **Re-analysis running** / **Re-analysis failed** / **Re-analysis cancelled** | A newer analysis run of the Book's unchanged revision, shown as secondary information. The **Current analysis evidence** stays in effect while its content still matches; keep **Retry analysis** adjacent to a failed or cancelled run. | Analysis failed or Analysis running for a Book whose published evidence is still current |

Use **job** only for operational history or implementation-facing detail. A
Book's learner-facing state may be **ready to analyze**, **analysis queued**,
**analysis running**, **analysis result ready**, **stale**, or **unavailable**
even when backend state is expressed differently. **Activity** (`GET /activity`) holds the operational record, not
a learner-facing Book-page section; a failed preparation row states the same
stage and code Reading explains for that Book. Run-specific analysis URLs
remain only as compatibility redirects to Reading.

## Choosing what to read, and evidence

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Coverage band** | Classification of a Book's Mature coverage. A Reading row shows its coverage and the words missing to the next band ("16 more words to reach 99%"); a band provides no recommendation or predicted outcome. | Difficulty, readiness, best next book |
| **Work position** | A constituent Book's plain bibliographic place, such as "Book 2 of 24", from the reviewed definition rather than the learner's added Books. A whole-work unit has none, and it never becomes a pointer to the next Book. | Next Book, recommended order |
| **Move to To Read** (retired) | Retired by ADR 0153. A Book is To Read when it has no Reading event. | Add to Journey, queue, schedule |
| **Finish** / **End** (retired) | Retired by ADR 0153: the reading state is a projection of Device facts, so a Device's Finished Book status records the Reading completion. The former Finish action recorded a Reading completion, cleared the current role and To Read, and changed no vocabulary; End cleared the role without a completion. Neither action chooses the next Book. | Mark reading finished, Complete Goal, finish Journey, End current reading |
| **Read again** (retired) | Retired by ADR 0153. A Device's Reading status starts a Read Book again while later completions keep their history. | Clear history, erase prior completion |
| **Finished on &lt;Device&gt;** | The latest-completion label on a Read Book whose completion came from that Device's Finished Book status; it names the Device, or says **Finished on a Device** when the name is unavailable. It is a completion, shown with its date, and carries no claim about vocabulary. | Finished in KOReader, synced completion |

Reading's document order is not a learner-authored order or recommendation.
Never use coverage as a warning, readiness judgment, or literary evaluation.

## Reading, preparation, and vocabulary

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Started** | A Device reported the Book as being read. It is not necessarily the Current reading. | In progress, current |
| **Read** | A Device reported the Book finished, or the learner marked it previously read. This does not imply vocabulary knowledge. | Completed when the completed fact is unclear |
| **Vocabulary work in progress** | Study has words in study that are not yet Mature. | Nearly mastered |
| **Mature** | A word in study whose review interval is at least 21 days. The one claim of knowledge; coverage counts Mature words. | Known, mastered |
| **In study** | A word Study has introduced and that is not yet Mature. | Learning, enrolled |
| **Not yet introduced** | A word in a Book that Study has not introduced. | Unknown, new |
| **Already known** | The answer a learner can give when Study introduces a word, or for a word on a **Checklist page**. On Most common it enters study Mature; on Coming up it pre-screens the word until it is met in Read text. An answer, not a status. | Known, skip, mark as known |
| **Checklist** | The Study surface, apart from Today, where a learner answers Already known for words from their reading; its landing page is `/{language}/study/checklist`, its Most-common and Coming-up sources are live, and its Study page, Done page and Study overview row each carry one Checklist link while a source is offered, with each offered source's figures on the Study and Done links. The retired page and form addresses redirect to its matching source. | Screening, Screening page, Priming, Placement test, vocabulary test, bulk import |
| **Checklist page** | Up to 40 words on the Checklist, each starting as Already known, with Not yet and Discard and one Confirm. A page is computed when shown, records the whole page at once and has no undo once confirmed. | Batch, screen, sheet |
| **Most common** | The Checklist source defined by ADR 0179 and ADR 0181: the language's most common words met in Read text, most common first, in an Acquiring language with External frequency evidence. Already known makes a word Mature at once. | Screening, Common words, frequency deck |
| **Coming up** | The Checklist source defined by ADR 0178, ADR 0190 and ADR 0191 §2: the Primer words of the reading ahead in the source Book, over a span of about 10, 25 or 60 pages, counted ready or not; a session holds every qualifying word in the span, checks them on Checklist pages then serves Not-yet words as Primer cards with "N of M" progress, waiting cards after ready ones. | Priming, Pre-reading round, warm-up |
| **Not yet** | The answer on a Checklist page, from either source, for a word the learner does not know or is not sure of. From Most common it claims nothing and removes the word from that source; from Coming up it goes to the session's card step and stores nothing. | Unknown, don't know, skip |
| **Corpus** | The analysed Books in Reading in one study language. Study and Concordance draw on all of it. | Library, collection |
| **Target coverage** | Retired by ADR 0141: the fixed 98% coverage up to which the Current reading's words used to come first among new words. It orders nothing and no screen shows it. | Goal, readiness |

Known, Reserved, Unknown and Generated vocabulary, the reading vocabulary
snapshot, Graduated vocabulary, Recurring vocabulary and Book vocabulary
candidates are retired ([ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md));
do not use them in learner-facing copy.

Do not use **mastered** as a synonym for merely reviewed or encountered while
reading. Reading history and vocabulary
knowledge remain independent facts.

### Vocabulary terminology

| Term | Meaning | Avoid |
|---|---|---|
| **Browse** | The **Words in this book** table on a Book's detail page: owner-specific effective lemma + POS identities with current analyzed evidence in that Book, including singletons, frequency-ranked, each with its Study state (**Mature**, **In study**, **Not yet introduced** or **Discarded**). Restoring a Discarded word is its only action. | Book prepared-deck candidates, Known-vocabulary list, cross-Book inventory |
| **Concordance** | Occurrence exploration with both sentence/KWIC context and a focused, morphology-first sentence study view backed by analyzer-attributed evidence; effective lookup remains distinct from observed surface and analyzer-evidence lookup. | KWIC as the whole feature, global correction |
| **Sentence study** | The focused **Study this sentence** view reached from a Concordance occurrence: the complete sentence, a source-word-aligned morphology line with a notation key, and a named complete text alternative. | Analyzer-attributed token list, dependency chart, Gloss |
| **Multiword token** | One written token that the analysis expands into several words, such as German *zum* (*zu* + *dem*). Learners meet it as the written form with its words beneath it; it is never a word to study or count. | Contraction, fused token |

These terms follow the [current Vocabulary specification](../features/vocabulary-browse-and-concordance.md).
Browse selection and Custom decks are retired; do not use them for new
learner-facing copy. Exact surface/effective/analyzer lookup, scoped grammar
exploration, KWIC context, and focused, morphology-first sentence study are
available in Concordance. Browse never shows Known, Reserved or Unknown, and
apart from Restore it edits nothing: a fix starts only from a Wrong-word Study
report.

Finishing a Book records durable history and nothing else. It never changes
vocabulary, and the interface must not imply verified mastery. Earlier
Goal-specific behavior in ADR 0072 is historical.

## Coverage and projection

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Current coverage** | The share of a Book's analyzable tokens whose word is Mature, with in-study coverage as a lighter second figure, under the accepted metric contract. | Reading level |
| **Comprehension bar** | The one bar per Book (Current reading hero): Mature, then In study, the rest empty, with the two shares as figures and "To reach <band>%" beneath. | Progress bar, knowledge meter |
| **Projected coverage** | Historical term for a hypothetical result after a named vocabulary transition; not presented in Reading. | Predicted outcome, recommended route |
| **Evidence needs review** | Existing evidence is stale, questionable, or no longer safely comparable. | Low confidence as an unexplained score |
| **Not assessed** | Mouseion has no completed comparable analysis for this book. | 0% ready |
| **Cannot currently assess** | Mouseion lacks a supported source, language capability, or other prerequisite and should state which. | Unsupported with no explanation |

Always state whether a number is current, token-weighted, scoped, stale, or
unavailable. Coverage bands are evidence labels, not a literary judgment or a
claim that the learner can or cannot read a book. Study orders new words by the reading-driven tiers, then frequency; selection makes no coverage claim.

Reading may annotate a Book with current analysis state, current token-weighted
Mature coverage and the gap to the next coverage band, or the latest completion
date for a Read Book. Absent coverage is neutral, never `0%`. The Current reading hero also shows its in-study coverage. These notes report evidence;
they do not imply readiness, recommendation, or vocabulary mastery.

**Language view** and **language corpus view** were the names used for the panel
proposed by [ADR 0042](../adr/0042-derived-language-corpus-view.md). That panel is
retired by [ADR 0057](../adr/0057-retire-language-view-panel.md), so neither term
names a current learner-facing surface. **Corpus** now also names the learner's analysed Books in a study
language; the internal `CorpusID` and `normalized_corpus_artifacts` are analysis
artifacts, not that collection.

## Interface and Book states

| Canonical term | Meaning and usage | Avoid |
|---|---|---|
| **Book details** | The link from the Current reading hero to a Book's detail page (`/books/{id}`); the ready notice's link to the same page says **View**. | Open book (there is no in-app reader) |
| **Needs your attention** | The heading on Reading and Activity for the Books whose Book state group needs action: Retry, Dead end, Stopped and Maybe stuck. The activity pill says "N books need attention". | Errors, failed jobs |
| **Needs action** / **Preparing** | The status filter's choices beside **All** on Reading, next to the language filter; Preparing is also the section for the Wait group. | Problems, processing |
| **Updates** | Analysis updates, main-text updates and withdrawn texts, counted on their own and never needing action; reviewed with **Review updates**. | Warnings |
| **Taking longer than usual** | A running job past its kind's threshold; it is a hint with no action of its own. | Stuck, hung |
| **Ready to read** | A Book whose preparation finished; the ready notice says "<Title> is ready to read · View". | Done, complete |
| **Activity** | The page of background work per Book, reached from the account menu and the activity pill. | Jobs, job queue, background tasks |
| **Devices & sync** | The page for Devices, Calibre libraries, reported documents and setup guides, reached from the account menu. | Settings, connections |
| **Technical details** | The disclosure that holds codes, stages and UTC times; nowhere else shows them. | Debug, advanced |
| **End session** | The Study session's link back to the Study overview. | Quit, close |

Status pill labels are one or two words. A Reading status pill names the
bucket: **Started**, **On hold** (never "Paused"), **To Read** or **Read**. A
Preparing Book's pill names its Wait state: **Queued**, **Analysing text** or
**Waiting to start**. A Book that needs action leads with its group's short
pill: **Failed**, **Taking long**, **New file**, **Blocked** or **Stopped**,
followed by its sentence. Degraded Books (no cover, no coverage counts) get no
pill.

## Status and feedback

Use complete, factual labels where space permits:

- current reading;
- Started, On hold, To Read and Read as mutually exclusive visible buckets;
- reading history, including prior completions on current or To Read Books;
- vocabulary work in progress;
- analysis stale or unavailable;
- ready to analyze;
- analysis queued, running, failed, cancelled, or result ready;
- book preparation queued, running, completed, failed, or cancelled;
- cover pending, cover unavailable, or no cover available when a visual placeholder must distinguish those states;
- evidence needs review;
- not assessed;
- cannot currently assess.

Outside the Status pill vocabulary above, avoid ambiguous labels such as
**Reading**, **Completed** or **Ready** without naming the resource or fact.
Current reading and a Book's bucket are separate facts. Show local
(Europe/Berlin) dates and times; UTC belongs only in Technical details.

Use **error** for a failed request or operation, **warning** for risk or degraded
quality that does not block all progress, **notice** for neutral contextual
information, and **success** for a completed learner action. Messages say what
happened, what remained unchanged when material, and what the learner can do
next.

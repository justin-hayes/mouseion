# Interface components

> **Study cutover.** [ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md) merged the Reading page into My Books, moved Book-scoped vocabulary Browse to the Book detail page (`/books/{id}`), retired the Prepared deck and Known vocabulary, and made [Study](../features/study.md) the only vocabulary workflow. The Reading title-page and chooser patterns, and any deck pattern, are retired with their pages. Where this document names a Reading page or destination, a working desk, a prepared deck or Known vocabulary, read it as the retired design; the current contract is in the [Reading workflow](../features/reading-workflow.md).

Status: **Established implementation components plus shipped learner-facing
patterns.** My Books compact-list and Reading title-page/chooser patterns are shipped. The
JourneyOrder, JourneyForecast, and PrimaryGoalSummary sections below are
historical contracts, not current Reading UI. Current behavior is defined by the
[Reading workflow](../features/reading-workflow.md). The explicitly marked
[source-line target](#accepted-source-line-presentation-target) is accepted but
not implemented.

This document defines Mouseion's reusable server-rendered interface patterns.
Established patterns are the durable contract between product design, Templ
markup, shared CSS, and accessibility tests. The shipped My Books and Reading
surfaces use these patterns even where exact component boundaries remain
workflow-specific. This document complements the semantic
tokens and responsive rules in [`design-system.md`](design-system.md); it does
not define product lifecycle or storage behavior.

## Implementation boundary

The reusable layer is deliberately small:

- `internal/webapp/components.templ` owns semantic component markup;
- `internal/webapp/components.go` owns closed variants, view adapters, and safe
  state-to-presentation mappings;
- `internal/webapp/static/app.css` owns component layout and appearance through
  Mouseion semantic tokens; Tailwind Preflight is confined to its base layer,
  with Mouseion document typography, prose lists, and native-control behavior
  restored by the shared foundation;
- `internal/webapp/components_test.go` owns rendered structure, semantics,
  states, and keyboard-relevant contracts;
- `internal/webapp/foundations_test.go` verifies adoption on representative
  product surfaces and the accessible application shell.

Use a component when its purpose and behavior are the same across workflows.
Keep workflow-specific copy, eligibility rules, routes, and state transitions in
the owning view or handler. A shared CSS class is acceptable when a specialized
view needs the same visual and responsive contract but different semantic
markup.

## Established component index

| Pattern           | Purpose                                                                    | Variants or states                                | Adopted surfaces                                           |
| ----------------- | -------------------------------------------------------------------------- | ------------------------------------------------- | ---------------------------------------------------------- |
| Application shell | Consistent landmarks, primary navigation, and skip navigation              | Authenticated and anonymous                       | Every full page                                            |
| `PageHeader`      | Establish the page goal, context, and highest-priority action              | Optional description, status, and actions         | My Books, Catalog, Activity, Study, Vocabulary |
| `Breadcrumb`      | Return from a nested resource to its parent context                        | One parent link in the focused-task/Job workflow | Catalog source management and Classical catalog work |
| `StatusBadge`     | Compactly identify a resource state                                        | Neutral, information, success, warning, danger    | Book detail, Catalog, and Activity              |
| `StatusPill` | Name a Book's state in one or two words with a dot in its state group's colour (Lesepult) | Blue, green, neutral, amber, red, grey | Reading rows and the Book page title (the Reading status) |
| `Feedback`        | Explain a result, degraded state, or blocking error                        | Information, success, warning, error              | Book detail, My Books, Catalog, Activity, Vocabulary     |
| `EmptyState`      | Explain why a collection is empty and the next useful action (Lesepult: dashed outline, line icon, one sentence, one action) | With or without a title or an action              | Reading, Study, Activity, Devices & sync (and its documents tabs), Catalog, the Book word list |
| `OnboardingChecklist` | Walk a new learner through three steps, each derived from real state (Lesepult) | Step to do, done, locked; the step to take next is marked | Reading until all three steps are done or a Book is started |
| `ResourceCard`    | Group one resource's identity, metadata, status, and action                | Content-defined; not a generic marketing card     | My Books' current Book (page markup using the `resource-card` class) |
| `ActionGroup`     | Keep peer actions together while preserving reading order                  | Primary, secondary, and consequential children    | Activity, Catalog, and Classical catalog                 |
| `ResponsiveTable` | Contain tabular overflow without creating page-level horizontal scrolling  | Labeled focusable region                          | Classical catalog, Vocabulary, and Activity (the Book page's word table follows the same rules in its own markup) |
| `AsyncStatus`     | Present one live asynchronous operation with progress and recovery actions | Busy or settled; optional progress                | Analysis status on Activity              |
| `Confirmation`    | Reveal consequences before submitting a consequential server action        | Neutral or danger; copy remains workflow-specific | My Books and analysis or source-structure updates |
| `ComprehensionBar` | Show how much of one Book the learner can read: Mature, then In study, the rest empty, with its figures | Ready only; updating and unavailable counts show no bar | Current reading hero on Reading; the Book page's key figures reuse its Mature and In study shares |
| Key-figure strip | A Book's few real figures side by side in one bordered strip (Lesepult) | Present figures only; 2 × 2 on compact screens | Book page |
| Quote card | One passage from a Book with what it is about beside it (Lesepult) | Lookup (word beside the passage, marked text) or Highlight (passage, note, chapter) | Book page Lookups and Highlights |
| Word table | A Book's words by Study state with a state filter; one-line rows that expand on compact screens (Lesepult) | All states or one state; collapsed or expanded row | Book page |
| Row actions menu | Hold a row's less common actions behind one 44px icon button (Lesepult) | Closed or open; destructive items as red text | Reading rows |
| Device card | One KOReader Device or Calibre library with its status, last contact in local time and Revoke (Lesepult) | Active or Revoked; update notice; Revoke confirmation open or closed | Devices & sync |
| Documents worklist | The documents e-readers reported, as link tabs with counts and rows that expand on compact screens (Lesepult) | Not linked, Several matches or Linked tab; first 10 or all | Devices & sync |
| Credentials dialog | Show a new login once, with Copy buttons (Lesepult) | Inline (no JavaScript) or modal; copied; closed | Devices & sync |
| Study overview card | One language's review and New-word figures with its Study status switch (Lesepult) | Acquiring, Maintaining or Paused; done and empty states | Study overview |
| Study language picker | Open the same kind of page in another study language (ADR 0131) | Current, newly arrived, no books/read-only | Per-language pages only: My Books, Study, Vocabulary |

### Vocabulary Browse controls

Corpus has one view, Concordance (Lesepult, `doc/design/redesign/designs/Corpus.dc.html`
and `CorpusMobile.dc.html`). Its heading is the Literata page title “Corpus”
(40px; 24px on compact screens) with a one-line subtitle naming the study
language, and no peer-view links. Under it sit three blocks:

- **Search card:** one `role="search"` form with the lemma-or-form field
  (Literata, search icon, a visually hidden label), the “Only sentences I've
  read” checkbox and Find. On compact screens the field and Find share a row
  and the checkbox follows.
- **Lemma card:** the applied lookup as the card heading (the lemma in Literata
  with its part of speech as a chip when the lookup names one), the reading
  history line, and **Forms found**: “All forms” and one chip per form the
  lemma was found in, most frequent first. The chips are links that narrow the
  lemma lookup to one form (`form`), the current choice marked with
  `aria-current="true"`; they swap the results with htmx and work as plain links
  without JavaScript. The pill is 36px with a 44px target. They are the one
  thing on the page that may scroll sideways, and only on compact screens.
  A form or parallels lookup has no chips.
- **Hits card:** the results summary, “N matches in the table of contents are
  hidden” when there are any, per-Book group labels, the hits, and a footer with
  “Click a line to see the whole sentence” and Previous 25 / Next 25.

A hit's key word is a `<mark>`. On wide screens it sits in its own column
between the right-aligned left context and the right context, with “read” (the
occurrence was met while reading) and a Study icon link at the row end. Each side
is cut to a snippet of about 90 characters at a word boundary, marked with an
ellipsis; the complete sentence is one disclosure away, and the row keeps the
shared disclosure chevron (in the row's start margin on wide screens, so the
key-word column stays aligned; inline before the snippet on compact ones). Below 48rem the key word
loses its column: the hit is a wrapped sentence snippet with the key word
marked, and its Study link (“Study this sentence”, a 44px button) appears when
the row is opened.

Browse is the Book page's word table (see Book page below): a Lemma starts
with field and a native Study state `select`, with a Search button that applies
both without JavaScript, and Previous and Next paging links.

The application shell is one top bar at every width, one shared partial
(`siteHeader` in `internal/webapp/site_header.templ`) on every page. Its
document and keyboard order is wordmark, four destinations, study language,
activity pill (only while Books are in preparation or need attention), then account. Wide screens
show that same order on one horizontal bar when space permits, with the study
language, activity pill and account at the trailing end. Below 768px the
header is one row (wordmark, active study language, activity pill as icon and
count, account menu) and the four destinations become the bottom tab bar (see
Application shell); the document and keyboard order stays the same, so it
remains one navigation landmark. Long labels and enlarged text reflow without
clipping: the study language yields first, and at enlarged text the header's
tools wrap under the wordmark. The wordmark is
“Mouseion” in Literata with the italic Greek sub-mark “Μουσεῖον”, hidden from
assistive technology (it repeats the name) and dropped on compact screens. Do
not add icon-only destinations, counters, or a second navigation system. The
one exception is the Study due chip (see Application shell). All four
authenticated destinations share the same native-link treatment in `--muted`
text. The current destination is identified by `aria-current="page"` and a
quiet filled tab (`--fill` background, `--ink` text, weight 600), never the
primary-button blue or a button role. The study-language picker keeps its
label, native GET navigation, and no-JavaScript submit button. The account
menu (see Application shell) is a native `details` disclosure whose summary is
the learner's initial; keep its open state visible and all shell controls
keyboard-operable without JavaScript.

## Study session

Today's card flow (`/{language}/study` while a card, a Fluency card, the card
just reported or the batch summary is shown) is the **Study session**, in a focus layout
(`shellStyleFocus`) without the site header and main navigation
(`doc/design/redesign/designs/StudySession*.dc.html`). The skip link still
leads to `main#main-content`. Today with no card to answer (waiting, the
New-word offer, the Study run handoff, Fluency with no card yet) keeps the ordinary page, with
the tab bar on compact screens; the New-word offer's **Learn these words** and
**Not today** sit side by side, as two equal-width buttons on compact screens.

- **Header:** **End session**, a plain link to the Study overview (icon only,
  with the same accessible name, on compact widths); the segmented progress of
  the current New-word batch; and its label ("Word 4 of 10", "4 / 10" on
  compact widths). The progress is a `role="progressbar"` with one segment per
  word of the batch as taken, so a batch of three has three segments: answered
  words in `--ink-blue`, the word on screen in `--blue-soft`, the rest in
  `--track`. A review of an earlier day is in no batch, so its header shows the
  reviews left today instead, and the summary shows every segment answered and
  "Done". No figure is invented.
- **Card:** the kind as a pill (New word, Review, Reported, Fluency), the
  sentence large in Literata (`--font-serif`) with the studied word marked in
  the In-study tint and underline, and, once revealed, the answer panel: the
  headword in Literata with its part of speech, the Meaning, the sentence
  translation in italic Literata, the encounter line and any source sections.
- **Grades:** equal buttons in one row, `role="group"` named "How did it go?":
  **Again** (danger outline), **Got it** (primary) and, on an introduction,
  **Already known** (mature outline), each with a short hint. Fluency uses the
  same buttons for its two responses (**Didn't recognise it** 1, **Recognised** 2),
  and Fluency is in the focus layout like any card: its header says "Fluency"
  where the batch progress would be, the answer bar sits at the foot on compact
  widths, and a New-word offer or Study status line that applies sits under the
  card. Every control is a
  CSRF form that works without JavaScript.
- **Keyboard shortcuts** are progressive enhancement (`static/study.js`): Space
  is Show answer and 1–3 are the grades, from each button's `data-study-key`.
  The script sets `aria-keyshortcuts` and reveals the `kbd` key hints, which
  then join the buttons' accessible names; without it neither shows. A shortcut
  never fires while focus is in a text field or with a modifier held, and Space
  leaves a focused link, button or summary to its native action.
- **Compact widths:** the grades, or Show answer, are a bar fixed at the foot of
  the screen within thumb reach (`StudySessionMobile`); the page keeps room
  under its content for it, and while Report is open the grades step back into
  the page so the bar never covers the form.
- **Batch summary:** the answer that completes the current batch (a grade, an
  Already-known answer or a discard of its last unanswered word) returns to
  Today with `batch=done`, which shows the summary once: "Batch done", how many
  words (and Idioms) the batch added to study, and each word's first answer
  counted as Again, Got it or Already known, read from the review log (an
  Already-known answer is never a grade, so a word answered with no grade logged
  was answered Already known). **Continue** returns to Today, **Take another
  batch** is shown while one is on offer, and **Back to reading** leaves.
- The status lines of a card (the run, held words, waiting reviews, the
  discard's Undo) sit above the card, and the rest of Today (preparation,
  Boosts, Reported words, withdrawn words, source notices) at the foot of the
  session, below the card.
- A card note sits directly under the card's kind heading, as quiet pencil-tone
  text in the established `study-card__note` style. A correction's note says
  "Corrected: a new sentence for a word already in study." A refresh whose new
  Gloss changed the Learned meaning says "Updated: this word's sentence changed,
  and so did its meaning." until the learner answers. The two are mutually
  exclusive: a refresh never shows the Corrected mark, and a correction is the
  more recent event when both would apply.

## Study report controls

The Report control is a quiet native `details` disclosure under the grades of a
revealed Study card, its summary "Something wrong with this card?". It holds a
radio fieldset "What's wrong?" with the two report kinds, each asked in the
learner's words ("The highlighted word isn't *Haus*", "The sentence isn't good
for learning this word") with what the report does beneath, an optional note,
and **Send report**; **Cancel**, which closes the disclosure, is shown only once
the shortcuts script runs, since the summary closes it without JavaScript. The
form carries the CSRF token, language, card, reps and material like a grade
does. The reported card is a card face with **Undo** (outline) and **Next**
(primary), each its own CSRF form, so neither is a bare link. Reported words
entries reuse the Study card's sentence with its marked target and one
**Dismiss** form. See
[`screen-inventory.md`](screen-inventory.md#study-reports).

An Idiom's card (ADR 0137) offers one report kind only, **Unsuitable context**,
pre-selected and worded for an idiom: there is no Wrong-word choice, since an
Idiom is matched on a headword and has no single word to be wrong. While the
language's idiom switch is off the card has no Report control, because its
replacement material could not be prepared.

## Study discard controls

Discard, Undo and Restore are one workflow for removing an item the learner
will not learn (ADR 0146; [`study.md` § Discarding](../features/study.md#discarding)):

- **Discard** is a quiet button beside Report under the grades of a word's or
  Idiom's introduction and review card, in its own CSRF form. Its label names
  the item and its part of speech ("Never study **31er** (noun)"; an Idiom is
  "(idiom)"), and its accessible name ends with a visually hidden
  "everywhere", so it is not mistaken for a skip (ADR 0146). It is not offered
  on a card of an item already held.
- **Undo** is a status line (`role="status"`) on the next card, naming the
  discarded item, with an outline **Undo** button. Any other Study action ends
  the offer. There is no confirmation.
- **Restore** is an outline button with an `aria-label` naming the item, in one
  shared form. It sits on the Corpus page's **Discarded** list and on a
  Discarded word's row on Book detail, where it returns to the Book. A Discarded
  word shows the state **Discarded** on Book detail, never In study.
- The Discarded list is never shown as empty when its read failed: the section
  says the items could not be loaded and to reload to try again, and the rest of
  the Corpus page stays usable.

## Study run

In run mode Today shows one status line, `study-status` with `role="status"`
(polite), naming the current language and the next one; in the Study session it
sits above the card. The handoff is a section
with a heading, one sentence and an `ActionGroup`: **Continue** is the primary
link and comes first in document order, **Skip** and **Stop** are outline, and
"Stay for Fluency in {language}" is a plain text link under them, since it
leaves the run. Continue, Stop and Stay are links, not forms: they change
nothing. Skip is a GET form, so it too changes nothing stored: it carries the
run and the skips so far plus the next language. Its text names the language
("Skip Italiano"), like the other run controls. The
"Skipped" list on "All done for today" is a plain list of links to each
language's ordinary Today. Every form on Today
includes the `studyRunFields` fragment, so the run cannot be lost by a missed
form. See [`screen-inventory.md`](screen-inventory.md).

## Idiom card face

An Idiom's Study card, in Today and in Fluency alike, uses one face (ADR 0137,
the deck's idiom card, ADR 0067). The sentence marks every matched word in
bold, not one target; on Today the words come from the positions the material
stored, and a Fluency context, which stores its matched surfaces only, marks
them by surface. The answer side swaps the target rows for a definition list:
the headword with an **idiom** label, the Meaning, and the sentence translation
with its aligned excerpts highlighted. Today's Idiom card and Fluency's Idiom
card are the same markup (`cardFaceView`), and only the grades and responses
below it differ. The labels "Word" and "Translation" of a card's answer rows
are visually hidden: the headword and translation read as themselves, as in the
Study session design, and only "Meaning" is shown.

## Study source sections

A source-evidence word's (Ancient Greek, Latin) Study card shows two more
native `details` disclosures on the answer side, below the usual rows (ADR 0138
§3, [`0138`](../adr/0138-study-for-source-evidence-languages.md)). Both start
collapsed, so the answer stays the card's focus, and are keyboard-operable
without JavaScript. **Dictionary** is shown when a cited entry is still in the
dictionary: the compact outline of each cited entry (Lewis & Short entries
carry their number, and a senseless entry outlines the entry its cross-reference
names), with the senses the Gloss rests on marked only while the stored
dictionary pin is the dictionary's own. **Passage context** is shown only when
the word stores a passage whose translation the register credits: its label
states that it is not a translation of the sentence. A section with nothing to
show is omitted, never shown empty. A modern-language card has neither. The
imported-source notices, each with its pin and licence, sit at the foot of the
Study page, and of the Study session, whether or not a card is shown.

## Canonical shipped patterns

These names describe durable interaction purposes. They do not require a
one-pattern/one-Templ-component implementation.

| Pattern | Purpose | Required states | Canonical surfaces |
|---|---|---|---|
| `AnnotatedBookRow` | Keep title and author in a text column beside a cover, with status in a visibly edged margin and actions under the identity. | Started, On hold, To Read, Read; a classical Book as an ordinary row with its Work title, Edition label and position (none for a whole Work), two Editions of one Work as two rows; the ordinary per-Book Analysis update notice with current-Book status wording; per-Book preparation notes with their own recovery; long title/author; compact reflow | My Books; reusable by Reading |
| `ReadingChooser` (retired) | Retired by ADR 0153: Reading lists the Started, On hold, To Read and Read sections, and no chooser starts or switches a Book. | Retired with the chooser | Historical Reading |
| `CurrentReadingTitlePage` (retired) | Retired with the Reading title page; the Current reading is the hero of Reading. | Retired with the title page | Historical Reading |
| `ToReadCandidates` (retired) | Retired with the chooser by ADR 0153: To Read Books appear in the To Read section. | Retired with the chooser | Historical Reading |
| `PrimaryGoalSummary` | Present the one current commitment and independent reading, preparation, and vocabulary facts without dashboard-card dominance. The Goal leads with Book identity, shows current and after-completion coverage only, and keeps deck actions snapshot-bound. | No evidence, analysis active/failed/complete, reading active, vocabulary work active/complete, deck missing/active/ready/failed/empty | Reading Journey |
| `JourneyOrder` | Present one semantic ordered list with explicit provisional membership and accessible reordering. | Empty, no Goal, recalculating, recalculation failed, unavailable evidence, compact viewport | Reading Journey |
| `JourneyForecast` | Show current, after-Goal, and on-arrival coverage in the learner's one stored order, including lower-bound labeling. | No Goal, active Goal, unavailable predecessor, recalculating | Reading Journey |
| `EvidenceDelta` | State a current, prior, conditional, or lower-bound value and its exact unit/basis without relying on sign, color, or position alone. | Actual change, unchanged current value, future conditional effect, lower bound, stale/unavailable evidence | Journey books |
| `OutcomeSummary` | Identify the completed Book, report exact newly-Known and already-Known counts, and return to the neutral chooser without implying mastery or selecting another Book. | Non-empty snapshot, empty snapshot, zero counts, retry/idempotent completion | Reading completion receipt |
| `ClassicalWorkPage` | Show one Work's Editions, each with its Opening, length, one Add and one I've read this, above a read-only contents list. | Owned or not owned; Work with or without constituent books; compact reflow | Classical work page |
| `CatalogSourceSection` | Group Catalog results under the Classical catalog, with one search and the Language filter above it; it uses the one `CatalogEntryCard`. | Classical section; paged; no match, nothing in this language, each beside the Calibre pointer; owned or unowned entry; unowned entry offering Add and I've read this; generated cover; compact reflow | Catalog |

The patterns above should compose mostly through typography, ordered lists,
definition lists, actions, disclosures, and fine rules. They are not permission
to wrap every region in a card.

### `ClassicalWorkPage`

**Answers:** What does this Work contain, in which Editions, and how long is
each, before I add one?

The Classical catalog has no index page of its own: its Works are cards in the
Catalog's Classical section (see `CatalogSourceSection`), one card per Reading
unit, whose title links here. `GET /catalogs/classical` and the retired
author-detail URLs permanently redirect to the Catalog filtered to Ancient
Greek.

Each Edition shows its identity (Work title with its Greek title, Edition
label), the Opening set whole in the reading typeface, marked as Ancient Greek
and preceded by its starting citation and a visually hidden "Begins at", a
caption stating the word count and how many constituent books divide the Work,
and the passage range. A Work is one Book (ADR 0128), so each Edition offers one
**Add** and one **I've read this**, or an **In My Books**
link once owned, above a read-only contents list in a responsive table of
constituent book, passage and word count. The contents list has no actions and no
preparation state. A page-level attribution line credits the Greek text to its
source layer and licence. The page shows no preparation state, coverage or
difficulty.

Title links and every submit button follow document order and keep the shared
focus ring and 44px target. Add posts the existing form with CSRF and returns to
the confirmation through the shared `Feedback` live region. No interaction
requires a pointer. On compact screens the table reflows without sideways
scrolling.

Canonical surface: Classical work page.

### `CatalogSourceSection`

**Answers:** Which sources offer something for my search in this language, and
what does each one hold?

The Catalog has one **filter bar** above the Classical catalog (Lesepult,
`doc/design/redesign/designs/Catalog.dc.html`): a search field, the language as
a segmented group of toggle buttons (**All languages**, **Greek**, **Latin**,
the Classical languages present; the pressed one is raised and carries
`aria-pressed`), and **Search**, in one bordered card that wraps. On compact
screens the search field takes its own row, the toggle spans the width in equal
columns and Search fills the last row; only chips ever scroll sideways. The
bar is one GET form, so the surface works without JavaScript and its state
lives in the URL: every submit control posts the `language` value (a language
button its own; Search and Enter, through a visually hidden first submit
button, the current one), so a typed query and the language always travel
together. The filter defaults to the Last study language when the catalog has
it and otherwise to **All languages**; the old `?language=` and `?q=` links
keep working. The bar is the Catalog's only language control; the shell
language picker is not shown here. The Classical section is shown only when the
filter is a Classical language or all languages. Paging is an ordinary GET
parameter carried in real links.

The Classical section uses one `CatalogEntryCard`: a generated cover (see
`GeneratedCover` below), title (Literata), one line with the author and Edition
label, ownership, **Add** and **I've read this**. A Classical card is one
Reading unit (a Work in one Edition); its title and cover open the Work page.
The section is a grid (`minmax(180px, 1fr)` columns; two columns on compact
screens) ordered by title then author and paged 12 at a time. A search matches
author, English title and original title through the Go search key. An entry
linked to an active Book shows **In Reading** as a link to that Book. An
unowned entry offers **Add**, whose copy says "Adding prepares the text for
reading."; Add creates or restores the Book as To Read and starts the same
preparation as a Calibre push. The confirmation names the Book, links to
Reading, and receives focus after the ordinary POST redirect. Entries never
show a bucket, analysis or preparation state.

The Work page repeats the generated cover (150px, 120px on compact) beside the
title, original title, author, opening and length strip, then shows one card per
Edition with its Add, I've read this and the read-only contents table. On
compact screens Add and I've read this span the card, and the contents table
(Book, Passage, Words) drops its minimum width and fits the card, the word
count right-aligned and kept whole, so it never scrolls sideways.

There is one result-summary live region, in the section header ("5 texts from 1
source"), which announces the number of results after every search, filter or
page change. Distinct empty states
explain no match for the query and nothing in this language; each says whether
to rephrase or change the filter, and the Catalog points to **Calibre library
settings** for the learner's own books. The cover grid never scrolls sideways, and search, filter, paging and
ownership links follow document order with a 44px target.

Canonical surface: Catalog.

## Book cover patterns

[Book Covers](../features/book-covers.md) owns the complete cover experience. The
My Books one-column list pattern below and its Reading thumbnail variant are
shipped.

### `BookCoverMedia`

**Answers:** Is catalog-supplied visual identity available for this Book without
replacing its bibliographic identity?

Use one fixed portrait frame that preserves the complete image. The My Books
variant leads visually at approximately 2:3; the Reading Journey variant is a
modest aligned thumbnail. Both variants support valid image, no image advertised,
retrieval pending, and advertised image unavailable. A replacement in progress
continues showing the prior validated image.

Real images use empty alternative text when title text is adjacent. Where no image
is retained, the frame shows the **Title plate** (ADR 0130): the text's own title,
its Greek title when it has one, and its author, composed on a tinted surface. It
is presentation only, never stored or called a cover, and My Books and Reading
use it alike, including for every Classical Reading unit; the Catalog draws a
`GeneratedCover` instead. Plates are
hidden from the accessibility tree because the adjacent visible title and author
identify the text. Keep the visible pending, unavailable, or no-cover state label
where the surface shows one. A cover and title that navigate
to the same Reading Journey anchor form one link and one focus stop; when no
anchor exists, cover media does not become an implicit control. Reserve intrinsic
space, lazy-load below-viewport images, preserve visible focus on the containing
link, and never make cover content or actions hover-only.

### `GeneratedCover`

**Answers:** What does this text look like when it has no cover image?

A 2:3 cover drawn for a text without an image, in the Lesepult style
(`doc/design/redesign/designs/Components.dc.html`, "catalog, generated"): the
language ("GREEK", "LATIN"; tracked capitals), the text's **original title** in
Literata 600 with its `lang`, a short rule and the author in Literata italic, on
`--cover-greek` or `--cover-latin` with `--on-cover` text and `--shadow-cover`,
with a 3px/8px asymmetric radius for the spine. The English title is used when
the text has no distinct original title (ADR 0132). `newGeneratedCover` builds
it; the Catalog and the Classical Work page use it, and Activity and others may
adopt it.

The cover is its own size container: the title scales with the width it is drawn
at (`cqw`), a longer title (over 22 and over 44 characters) is set smaller, and
the title is clamped to whole lines with `overflow: hidden`, so a long polytonic
Greek title never overflows at any thumbnail size. Below 120px wide the author
and rule are dropped. The cover is decoration beside the visible title, so it is
`aria-hidden`, and its text meets 4.5:1 on both surfaces in light and dark
themes (the dark theme has its own surface tokens).

### `AnnotatedBookRow`

**Answers:** Which Book is this, where does it sit in my reading life, and what
can I do with it?

Reading (Lesepult, `doc/design/redesign/designs/Main.dc.html`) lists each
section as one card (`--radius-lg`) whose header strip names the section and
its count ("Started · 1"; the dot is hidden from assistive technology). Each
row is a semantic list item laid out left to right: a 52px cover beside the
title (Literata) and the author, without a "By" prefix; then a `StatusPill` for
the canonical visible bucket (**Started**, **On hold**, **To Read** or
**Read**) with how far the Book is read ("42% read" over a 6px simple progress
bar, nothing without a position); then the coverage or evidence; then the row
actions menu at the trailing edge. Do not use a “Disposition:” label. Rows are
separated by a light rule inside the card, with no coloured side border. On
compact screens the cover stays beside title and author, and the status,
coverage and menu follow below in reading order.

The row's less common actions sit in the row actions menu, not a labelled
**More actions** disclosure (see Row actions menu).
**View in Reading** is primary for the current Book and To Read Books. Do not
add standalone analysis/acquisition controls or next-action recommendations. Its
margin note may state concise current evidence: analysis running, failed,
unavailable, not yet analysed, or ready coverage as figures, "<Mature>%
Mature · <In study>% in study" with the Mature and In study shares in
`--mature` and `--in-study-text`, and its gap to the next coverage band
("16 more words to reach 99%").
In study there is the share in study but not yet Mature, so the two figures
never overlap. Coverage annotates evidence; it is never
readiness, recommendation, or failure framing. When there is no evidence, show
no note rather than `0%`. A Read Book may show its latest completion date. Deck
state is shown only for the current-reading Book. Failed-analysis and
unavailable-content notes retain an adjacent, valid recovery action whenever
recovery is available; do not show a dead route or offer refresh for the current
Book.

A classical Book is an ordinary row. The identity carries the Work title, the
Edition label that tells two Editions of one Work apart, the Work position such as
"Histories, Book 1" and "Book 1 of 9" for a leftover per-book Book (a whole Work
has none), the Greek title, and Classical catalog provenance. A leftover Book on a
withdrawn definition stays an ordinary row with its own Remove. My Books shows two
tabs, **To Read** and **Read**. On compact screens the cover stays beside title and
author, while the margin moves below the text column.

The retired between-Books chooser is replaced by the bucket sections: each Book
is one ordinary row, and no action starts or switches the Current reading. Rows
do not repeat a section badge. The margin carries current Mature coverage as a
rounded percentage, or an analysis/content problem with its recovery action; it
never ranks Books or frames coverage as readiness. Keep the list unordered.

Neither Reading nor My Books has a Work-level Analysis update offer: each
Book carries the ordinary per-Book notice.

Repeated items form one native unordered list at every width, not an ARIA grid.
Keep cover, title, author, action, and note content in document and keyboard
order, with long bibliographic text wrapping without truncation. Search-result
replacement uses one scoped live region and does not announce every cover or
item.

My Books search remains a native GET search form. Its shared input contract fills
and can shrink within the available search track; the submit button stays
adjacent at wide widths and the group stacks in compact layouts. HTMX may enhance
submission, history, recovery, and focus without replacing the server-rendered
form or result states. My Books actions use shared button/input states while
keeping navigation as links, mutations as submit buttons, and native
confirmation disclosures for consequential actions.

Reading and focused deck-preparation actions follow the same shared control
contract: routes and downloads remain links; state changes remain submit buttons;
secondary and destructive consequences use the shared outline and danger
variants. Native confirmations retain a visible disclosure marker and their
consequential copy without requiring JavaScript. Scope checkboxes and radios
remain native small controls inside generously clickable labels rather than
being enlarged into distorted glyphs.

### Activity (operational jobs)

`/activity` (`doc/design/redesign/designs/Activity.dc.html`,
`ActivityMobile.dc.html`) replaces the former Jobs table and analysis detail
page. It lists the learner's Books, grouped by Book, in three sections, each
headed by an uppercase label, Needs your attention and In progress with their
counts:

- **Needs your attention · N**: every Book whose state needs action
  (`domain.ClassifyBookState`; Retry, Dead end, Stopped, Maybe stuck), the same
  Books and count as the header pill. A card shows the cover, the linked title
  and author, the attention Status pill with the state phrase ("Failed · Analysis
  failed"), the sentence Reading explains, "Found <local time>" from the
  newest settled job, Step progress for a job running longer than usual, and
  the Book's main actions through `BookStateActions`, the partial Reading's
  attention rows use: the recovery (Retry, Restart, Start again), **How to push
  again** for a dead end only a new file fixes, and **Remove** or **Details**.
  A cancelled re-analysis over a published analysis (the Book stays readable)
  offers Start again and Details but never Remove; a stopped Book that is not
  readable keeps Remove.
  The recovery and Remove return to Activity.
- **In progress · N**: every Book in the Wait group, and a readable Book with
  a live job. A card shows "Usually takes …" for its job kind, **Step
  progress**, its timeline, "You can leave this page. We'll show a notice when
  <Title> is ready to read.", **Start now** for a Book with no job, and **Cancel
  analysis** (the job's own `POST /jobs/{id}/cancel`) while an analysis runs.
- **Done**: every other Book with a job, newest first, and Books that left
  Reading with their history ("no longer in Reading", no link). A segmented
  control chooses **Last 7 days** (default) or **All** (`?done=all`); older
  Books are offered as "Show N older Books". A Book in Reading shows the green
  "Ready to read" chip and "ready since <local time>".
- **Cover thumbnail**: a Book with a cover image shows it; a Book without one
  shows the `GeneratedCover` partial (no original title), scaled to the 52 px or
  36 px compact box, decorative and `aria-hidden`.

**Step progress** is three steps, Get book file, Analyse text, Finish up, each a
6 px bar and a line. The step the Book's job belongs to runs: an EPUB
acquisition or Classical preparation is step 1, an analysis step 2, and a
result being published step 3. The steps before it are done (green, "Done ·
<time the file arrived>" where a job records it) and the ones after wait. A
running analysis fills its bar to its real percent and reads "62% · running ·
18 min"; every other running step shows the soft blue bar with no percent. The
time is how long the job has been queued or running.

The **timeline** lists a Book's five latest jobs, oldest first, in learner words
("Book file received", "Text analysed · Took 1 h 20 min · succeeded on the 2nd
try", "Couldn't get the book file" with the reason Reading explains), with a
dot in the outcome's colour and Europe/Berlin times; older jobs are left to
Technical details. **Technical details** is a native `details` disclosure per
Book holding the operational table (kind, status, stage, code, attempt,
created and finished in UTC) inside a labelled, keyboard-focusable overflow
region. Codes, stages and UTC appear nowhere else. A blocked Classical catalog
shows as its own attention card with its code behind the same disclosure.

Compact screens (≤ 40rem) keep one column with 36 px covers, the timeline
under the title, and the card's actions as equal-width buttons side by side.
Focused Book deck preparation uses the same compact page heading and an
intentionally spaced bounded form; Book and analysis identity, eligibility,
external-translation consent, artifact state, download, cancellation/retry,
and re-prepare consequences remain explicit.

## Shared rules

### Server-rendered baseline

Every pattern must be complete and usable in the initial HTML response. HTMX may
refresh `AsyncStatus`, but retry and cancellation remain ordinary forms. The
`Confirmation` pattern uses native `details` and `summary`; revealing and
submitting it does not require JavaScript.

JavaScript may enhance an interaction only after the server-rendered path has a
coherent destination, error state, and recovery action. An HTMX fragment must
preserve the same component root and live-region semantics when it replaces
itself.

Every native disclosure uses the same chevron immediately before its visible
summary text. The cue points right while closed and turns down while open; it is
not replaced by browser markers, text glyphs, or workflow-specific variants. The
one exception is the header's account menu, whose summary has no text: its
single cue is a down chevron after the avatar that turns up while open.
Native Enter/Space behavior, visible keyboard focus, a 44px minimum target, and
reduced-motion support remain intact.

Concordance lookup, applied-scope filters, paging, and occurrence review use the
shared control and feedback states from the application foundation. Workflow
styles own only query/result composition and review layout; they must not replace
shared field, action, focus, or disabled-state treatment. Book and grammar filters
and occurrence decisions remain labeled native forms inside native disclosures.
Disclosure state is visible without color alone, checkable labels retain a
generous target around the native-size checkbox, and the result list remains one
server-rendered ordered list (with an explicit list role when CSS removes native
markers). Results read as one keyword-in-context list across Book boundaries: no
dividers between hits of one Book, numbered keys, or per-row titles. Only the
first occurrence in each page-local Book group carries a quiet static source
label (a single-line, visually ellipsized title plus an explicitly page-local
count) on its own line above the group (Lesepult); the label is plain text with no
disclosure, chevron, tooltip, or tab stop, keeps its complete text in the
DOM, and cannot enlarge the row or leave a gap after a one-hit Book. The
matched form sits directly between its right-aligned left context and
left-aligned right context. On compact screens closed rows are sentence
snippets and the expanded sentence takes the full row width. One sentence names the applied lookup,
Book scope, grammar filter, and result range. In the shipped implementation,
every occurrence has a Study link (the plus icon, named “Study this sentence”); the accepted source-line target
below adds the speaker-overlap exception. Sentence study remains a separate
named link, and return navigation keeps its occurrence/results-summary focus
contract. Playwright role/name assertions
are automated browser accessibility-tree evidence only; they are not real
VoiceOver verification. No manual VoiceOver verification is claimed by this
slice.

### Accepted source-line presentation target

Status: **Accepted — implementation pending.** Promoted from the human-reviewed
[Prototype: line-aware Faust excerpts in sentence study and Anki](https://github.com/justin-hayes/mouseion/issues/2149#issuecomment-6239826608),
variant A at `d01dfe62`, through
[Decision: accept the Faust I poetry specification and handoff](https://github.com/justin-hayes/mouseion/issues/2151).
[Basic poetry support](../features/basic-poetry-support.md) owns behavior and
release checks; [ADR 0103](../adr/0103-source-structure-and-poetry-evidence.md)
owns exact-snapshot roles and frozen inputs. Do not copy the throwaway prototype
into production or treat it as analyzer/provider/browser acceptance evidence.

Reuse the current disclosure, focus/return, text-alignment and safe-fallback
patterns. This changes source presentation, not navigation or the study-context
unit:

- A one-line Concordance summary substitutes a muted ` / ` for each authorial
  break; retain existing boundary-space handling. Literal source `/` remains
  ambiguous until expansion.
- Expanded context, sentence-study source text and the Anki front show actual
  source lines, with hanging indentation for viewport soft wraps. No-break prose
  keeps its shipped layout. Do not show containing-group orientation, surrounding
  lines or line numbers.
- Sentence-study morphology uses one row of aligned word units per source line
  at every width, with hanging wraps. Preserve gaps, punctuation and existing
  local/whole-line alignment fallback. Its complete text alternative says
  **end of source line** after the last word of each line; never fabricate a word
  for an unaligned gap. Other source text is heard as a continuous sentence.
- Quiet small-caps metadata above the sentence shows the **speaker name only**,
  omitting nested directions and optionally the terminal period. A direction
  sentence uses **Stage direction** instead. Unknown attribution leaves the slot
  absent without a warning. Escape metadata as text; it is neither sentence text
  nor emphasized target content.
- Keep raw speaker-label Concordance evidence searchable and identify it as such.
  An entire sentence overlapping a speaker label has no Study action, even when
  some direction words are eligible vocabulary. Do not visually remove a label
  to make a sentence appear studyable; server-side access follows the same rule.
- Anki puts frozen attribution on the front in its separate appended
  `Attribution` field. `Text` uses explicit per-source-line markup, escaping
  segments before adding markup; raw LF collapses in HTML. Keep target and
  separable-particle emphasis within the correct source lines. Old manifests
  have no attribution and never fetch it from newer evidence.
- Translation stays one complete English prose paragraph, without line pairing.
  No attribution, source notice or orientation enters the provider payload.

Use existing typography and semantic colors, not a script/facsimile treatment.
Check 375px and 1200px, both themes, enlarged text, no horizontal page overflow,
native keyboard/disclosure operation and no-JavaScript operation. Automated
role/name assertions are not manual screen-reader verification. Actual Anki
import/re-import and line/field compatibility are release checks, not claims
established by prototype HTML.

**Source structure update** is a Book-level notice and existing native
`Confirmation`, not a per-occurrence/card banner or a new destination. Before
submission, explain the source switch/reanalysis, the number of confirmed
corrections/exclusions that will not apply, and that active Reading/decks remain
pinned until explicit End/restart/re-preparation. Reuse existing asynchronous
status and retry patterns. No-change checks are quiet; original-unavailable and
failed-check states must not masquerade as unchanged or promise an automatic
repair. Source lifecycle belongs to the feature/ADR, not this component guide.

### Accepted construction-extract target

Status: **Accepted; implemented.** Promoted from the human-reviewed
[Prototype: constructions and syntax in Sentence study](https://github.com/justin-hayes/mouseion/issues/2609#issuecomment-7127948787),
variant C on the throwaway branch
[`research/grc-sentence-study-constructions-prototype`](https://github.com/justin-hayes/mouseion/tree/1c3bd586/doc/research/grc-sentence-study-constructions-prototype).
[Ancient Greek syntax and constructions](../features/ancient-greek-syntax-and-constructions.md#sentence-study)
owns behavior and the full entry contents. Do not copy the prototype into
production.

A **construction extract** shows which words of a sentence belong to one
Construction occurrence. Sentence study's Constructions list and Concordance's
expanded construction row use the same extract, one Construction per extract.

- Reprint the whole sentence. Set the Construction extent at full weight, and
  the rest of the sentence muted and at regular weight. Underline the anchor.
- A gap made only of punctuation counts as part of the extent. A discontinuous
  extent needs no further notation: the non-member words between its parts stay
  muted.
- Never mark extents inside the main sentence with brackets, colour alone or
  tiered rules. Nesting is stated in words ("Inside construction N").
- The extract is `aria-hidden`. Pair it with a visually hidden "Words: …" line
  listing the extent in textual order, with "…" between discontinuous parts.
- A focused entry (arriving from Concordance's Study) gets a thicker accent edge
  plus visible text "· from Concordance", and is scrolled into view; other
  entries are not dimmed.
- With nothing to show, render no region: no heading and no empty state.

Use existing typography and semantic tones. Check 375px and 1200px, both themes,
enlarged text, long Greek sentences without horizontal page overflow, and
no-JavaScript operation.

### Sentence study Multiword unit

Status: **Shipped.** [Vocabulary browse and Concordance](../features/vocabulary-browse-and-concordance.md#concordance-and-sentence-study)
owns behavior; this is the one presentation variant of the aligned word unit.

A Multiword token (*zum* = *zu* + *dem*) appears in the morphology line as one
unit that wraps as a whole: the written form once, in the same word style as its
neighbours, with its words beneath it in the metadata size, each word stacking
its own labels as an ordinary aligned word does. The identified target is
emphasised on the written form when it is one of the token's words. The words
are static, as every word of the line is. The text alternative and the Anki
front are unchanged; the construction extract reprints the written form. A token
that cannot be verified against the source slice is not shown as a unit: its
words degrade locally as before. Check 375px and 1200px, both themes and
enlarged text.

### Sentence study Native tag

Status: **Shipped.** [Vocabulary browse and Concordance](../features/vocabulary-browse-and-concordance.md#concordance-and-sentence-study)
owns behavior; this is the one presentation variant of the text alternative's
UPOS evidence.

A word whose analysis run records a Native tag scheme (*STTS* for German) shows
the raw analyzer tag and the tagset name in capitals beside the UPOS code in the
existing metadata role: `DET · ART (STTS)`. It is secondary detail and never
competes with UPOS or morphology; the tag is shown verbatim and not decoded. A
run that records no scheme, or a word with no tag, shows neither. Check 375px
and 1200px, both themes and enlarged text.

### Content hierarchy

- A full page has one `h1`, normally supplied by `PageHeader`.
- Breadcrumbs precede the page header and name the parent resource, not the
  current page.
- The page description explains the task or decision. It is not a second title,
  status message, or implementation note.
- Page-header actions are limited to the highest-value next action. Secondary
  resource actions belong beside the resource they affect.
- On book-led surfaces, title, author, and relevant edition identity precede
  intent, evidence, status, and action. Metrics never become a surrogate title.
- When a Book is current Reading, its full title is the page's single `h1` in
  Literata, preceded by the real “Reading since” date; cover, author, and
  lifecycle confirmations remain with that identity. The linked title uses ink
  rather than the accent-link treatment and gains a visible hover/focus cue.
  Finish, switch, and end controls stay together beneath the author.
  Separate “Book deck”, “Reserved vocabulary”, and “Analysis” notes keep
  preparation, learner vocabulary, and analysis evidence distinct; their actions
  stay beside the relevant note. The cover is prominent beside the identity.
  Margin notes move below the Book on compact screens, after its identity and
  lifecycle actions.
- Every To Read candidate collection is unordered. The between-Books chooser
  lists candidates in neutral title order, one ordinary entry per Book,
  including every Book of a Work. Each entry reuses the annotated Book row: cover
  beside full title, author, start/switch confirmation and word review beneath
  the author, and the band name plus rounded coverage and next-band
  distinct-word counts in a visibly edged margin. A Book's Analysis update offer
  is the ordinary per-Book notice. Bands describe evidence, not learner intent,
  difficulty, or a recommended order. Analysis
  progress and unavailable coverage occupy that margin while their review/retry
  action stays under the identity. Retry is an outline action. On compact
  screens the margin follows the identity and actions, and native disclosure,
  route, and stale-write safeguards remain unchanged.
- Reading Journey exposes one learner order. Forecast stages explain that order
  and never become a second route or recommendation.
- A status badge never replaces a heading, explanatory sentence, progress
  summary, or error message.

### State and tone mapping

Tone communicates meaning consistently:

- **neutral** — known state, learner preference, or conditional evidence without
  urgency or positive/negative judgment;
- **information** — queued, running, preparing, recalculating, or other active
  work;
- **success** — a completed learner action or ready artifact, not the Primary
  Goal role or a high readiness value;
- **warning** — degraded capability, stale/questionable evidence, or a state
  requiring review;
- **danger** — failed, cancelled, discarded, or destructive consequence.

State text is always visible; color is supplemental. Workflow code maps domain
states to these closed variants instead of constructing arbitrary class names.

### Focus and announcements

- The application shell begins with a visually hidden skip link targeting the
  focusable `main` landmark.
- `Feedback` errors use `role="alert"`, assertive announcement, and
  `tabindex="-1"` so a workflow can move focus to the message when appropriate.
- Success and informational feedback use `role="status"` with polite
  announcement. Warnings use `role="note"` with polite live behavior; warnings
  must not be used for blocking errors.
- `AsyncStatus` is atomic, polite, and exposes `aria-busy`; its progress element
  has an accessible label.
- A responsive table's scroll container is keyboard-focusable, visibly focused,
  and labeled by purpose.
- Journey reordering exposes visible Move earlier / Move later controls. After a
  move, focus stays with the moved book and a scoped polite live region announces
  its position and evidence-recalculation outcome.
- Drag-and-drop, animation, connectors, and spatial alignment never provide the
  only way to understand or operate a sequence.
- Components do not automatically steal focus after a full-page response.

### Responsive behavior

At the compact breakpoint:

- page-header content and actions stack in reading order;
- bibliographic items preserve title, author, relationship, evidence, then action;
- resource-list layouts and action groups stack without reordering document
  order;
- Journey order remains a semantic list and its per-book move controls stay
  adjacent to the affected book;
- labeled forecast values stack in document order rather than compressing into
  unreadable columns;
- buttons remain native controls and may occupy the available width where the
  surrounding workflow requires it.

Tables retain semantic table markup. Their labeled region owns horizontal
overflow; the page must not scroll horizontally.

## Pattern contracts

### Application shell

**Answers:** Where am I in the product, what are the primary destinations, and
how can I reach the main task quickly?

Use native `header`, `nav`, and `main` landmarks. The navigation label is
`Primary navigation`. The canonical authenticated destinations are exactly Reading,
Study, Corpus, and Catalog. Catalog owns the Classical catalog section at `/catalogs`.
Reading is the page of the learner's chosen Books, opening with the Current
reading hero; the Catalog owns per-book acquisition. The shipped shell
marks the current context while compatibility routes redirect without exposing
Learning as a peer destination.

**Compact shell: tab bar and back link.** Below 768px (`max-width:
47.99rem`, `styles/shell.css`; `ReadingMobile.dc.html` and the other
`*Mobile` artboards) the header's list of destinations is fixed to the foot
of the screen as the **tab bar**: four equal columns, each a 56px link with a
22px stroke icon (`aria-hidden`) above its 12px label, on `--surface` with a
`--line` top border and the bottom safe-area inset as padding. The current
destination keeps `aria-current="page"` and shows in `--ink-blue` at weight
600 instead of the wide screens' filled tab (in forced colours a Highlight bar
marks it). The Study due chip sits at the Study icon's top right and the link
keeps its "Study, N reviews due" name. The tab bar is the same `nav` landmark
as the header, not a second one, so the keyboard order is unchanged: skip
link, wordmark or back link, the four tabs, study language, activity pill,
account, then main. Main gets bottom padding for the tab bar's height plus the
inset, the ready notices sit just above it, and the root's
`scroll-padding-bottom` keeps a control scrolled into view by focus or a click
above it, so nothing is ever covered; only the page scrolls, never sideways.
The viewport meta sets `viewport-fit=cover`, so iOS draws the page under the
home indicator, the notch and the rounded corners and reports their insets.
The bottom inset pads the tab bar, main, the ready notices and the Study grade
bar; the side insets reach every horizontal gutter through `--safe-left` and
`--safe-right` (`env(safe-area-inset-left/right, 0px)`, defined on `:root`).
Every gutter is `max(<its normal gutter>, var(--safe-*))` (header, main, tab
bar, ready notices, the Study focus header, session and grade bar, the sign-in
panels), so devices without insets are unchanged and landscape content stays
clear of the notch. A new full-width or fixed element must do the same. A test
emulates an inset by setting the two properties. The tab bar stacks within the header (`z-index` 10),
so the ready notices, the account panel and dialogs sit above it. The Study session's focus layout has no
site header and therefore no tab bar.

A **sub-page** passes a `shellParent` to `ShellLayout` (Book, Activity, Devices
& sync); on compact screens its header shows a **back link** in place of the
wordmark: a chevron (`aria-hidden`) and the parent's name ("Reading"), named
"Back to Reading", a 44px target linking to the parent (the Book's Reading
search for its title; otherwise `shellParentReading`, Reading in the Last study
language). On wide screens the link is hidden and the Book page keeps its
breadcrumb, which compact screens hide instead. Sub-pages keep the tab bar (the
`BookMobile` and `ActivityMobile` artboards show it; `DevicesMobile` omits it
but reserves the same room) and the account menu, which the artboards leave
out of a sub-page header; the page title stays the page's own `h1` rather than
moving into the header. The back link shows the parent's name on every
sub-page, as `BookMobile` does, where `ActivityMobile` and `DevicesMobile`
show the arrow alone named "Back": the visible name tells where it leads. Only
these three pages are sub-pages; deeper pages in a section (Study reports, a
Classical work, Sentence study) keep the wordmark and their own breadcrumb or
links, since their section's tab is current and no artboard gives them a back
arrow.

**Account menu.** The account control is a native `details` disclosure, not an
ARIA `menu`: its `summary` shows the learner's initial in an `--ink-blue` circle
followed by a chevron, has the accessible name “Account: <username>” and a 44px
target. Its panel holds, in order: the learner's username and, when a study
language is active, “Studying <language>”; **Devices & sync** (`/devices`);
**Activity** (`/activity`); **Reported words** (the active language's
`/{language}/study/reports`, absent without a study language); then **Log out**,
a red text button in its own CSRF `POST /logout` form. Every item is a plain
link or button with a decorative inline icon (`aria-hidden`, `currentColor`).
Without JavaScript the disclosure opens and closes with Enter, Space or a
click; with JavaScript, Escape also closes it (returning focus to the summary)
and so does a click elsewhere.

**Activity pill.** While some of the learner's Books have a queued or running
Classical preparation, EPUB acquisition or analysis job, the header shows a
pill linking to `/activity`: a spinner icon and “Preparing N book(s)”, named
“Background activity: preparing N book(s)”. Compact screens show the icon and
the number only. The count is distinct Books, read once per page on the
server; when nothing runs the pill is absent (an empty, hidden placeholder).
While it shows, htmx refreshes it every five seconds from `GET
/shell/activity?preparing=<id>…`, which names the Books in preparation when
the pill rendered and returns the pill or the placeholder, so polling stops
when the work does; work that starts after that shows on the next page load. A failed read hides the pill on a page and leaves it as it
was on a refresh; it is not a live region.

While some of the learner's Books need action in any language (Retry, Dead
end, Stopped or Maybe stuck, `domain.ClassifyBookState`), the pill shows its
error variant instead: a circled exclamation icon and “N book(s) need(s)
attention” in `--danger` on `--danger-tint`, named “Background activity: N
book(s) need(s) attention”, still linking to `/activity`. It polls only while Books
are also in preparation. The attention count comes from the same evidence read
Reading uses; on Reading and Activity the page's own read primes it, elsewhere
the header reads it once per page.

**Ready notice.** Every signed-in page with the site header ends with an empty
polite live region (`#book-ready-notices`, `role="status"`), fixed bottom left.
When the pill's poll finds a Book it named has left preparation and is now
ready to read (in Reading, neither preparing nor needing action), the response
appends a notice to the region out of band: a check icon, “<Title> is ready to
read · View”, the View link (named “View <Title>”) to the Book page, and an
icon-only **Dismiss** button (`static/ready-notice.js` removes the notice). The
poll reads only the Books that left the set, at most 50; a page load never
shows a notice, and without JavaScript nothing polls. The notice is inverted
against the page in both themes (`--ink` ground, `--ground` text).

**Study due chip.** The Study tab alone carries a count: the reviews still due
today across every listed language Study serves that is not Paused, the sum
of the Study overview's rows outside the Paused group. On a language's Today, that language's part is Today's
reconciled count, the value Today shows as remaining reviews. It is read once
per page, on the server. It is a small outlined number after the label.

- Zero: the chip is absent, not a “0”, including when no listed language is
  served by Study.
- Unavailable: when the count cannot be read, the chip is absent and the page keeps serving (a degraded
  capability, see `Feedback`); the failure is logged, never shown as a zero.
  On a Today whose own count covers every language Study serves, the total is
  still complete, so the chip keeps showing it.
- Accessible name: the link's name is “Study, N reviews due” (“1 review due”
  for one); the visible number is `aria-hidden` so it is not read twice. The
  chip is never the only carrier of the count and is not announced as a
  live region.

The established shell provides landmarks, skip navigation, and explicit route
context for the active destination or workflow action.

Per-language pages (Reading, Study, Corpus and their deep pages) carry
the study-language picker; job status, the Catalog, and Book-addressed pages
(lemma review, deck preparation) do not. It is a native `select` backed by an
ordinary GET form that navigates to the same kind of page under the chosen
language prefix, and labeled “Study language”; the label is visually hidden at
every width while preserving its accessible name, and the select is a pill. JavaScript may submit
it immediately on change, while a no-script submit button remains available.
Name options by their language endonyms (Deutsch, Italiano, Ελληνικά), without
language codes.
Current study languages are selectable, newly arrived languages carry a visible
`new` marker, and known-vocabulary-only languages carry `no books` and remain
selectable for read-only Vocabulary. The selected option is the page's language,
read from the URL prefix; the stored Last study language never decides it, and
rendering never writes a default.

### `PageHeader`

**Answers:** What page is this, what can I accomplish here, and what is the most
important next action?

Use one concise title, an optional task-oriented description, an optional
non-interactive status, and at most one primary action group. Status belongs
with page identity rather than in the action slot. Do not place long metadata,
warnings, progress, or multiple resource actions in the header.

### `Breadcrumb`

Use for a nested resource where returning to the parent preserves task context.
The link label names the destination. Do not use breadcrumbs as a duplicate of
primary navigation or as a generic browser-back control.

### `StatusBadge`

Labels are short, explicit phrases such as **Deck ready**, **Analysis queued**,
**In Reading Journey**, or **Evidence needs review**. Never encode state only
through an icon or color. A badge is not interactive. Avoid ambiguous labels
such as **Active**, **Reading**, **Ready**, or **Completed** without the fact they
qualify. Primary Goal is a relationship role and should not receive generic
success styling.

Pair visible status words with a decorative shape hidden from assistive
technology: filled dot for current/ready, ring for neutral or in-progress, and
diamond for failure. A badge is set as a margin note, words and shape in the
status colour without a box or fill, and neutral states use pencil tone. Keep the shape distinguishable in both themes and
forced-colors mode; it supplements rather than replaces the label.

### `Feedback`

Feedback contains an optional short title and a message that answers:

1. What happened?
2. What remains unchanged when that matters?
3. What can the learner do next?

Use error only when the requested task failed or cannot proceed. Use warning for
degraded capability that leaves the current task or saved data intact. Do not
nest forms or unrelated content inside feedback. A confirmation may carry one
adjacent link to the next surface, such as opening the Books an Add created.

### `EmptyState`

Name the absent collection or resource, explain why it matters, and offer one
useful next action when one exists. Do not use an empty state when content is
still loading or when an error prevented loading.

The Lesepult look (`EmptyStates.dc.html`) is one pattern everywhere: a dashed
outline (`--field-line`, 1.5 px, 16 px radius) on `--subtle`, a 56 px icon tile
(`--fill`) holding a small line icon, a Literata title, one sentence of at most
about 26 rem, and the one action as a 44 px high button: primary when the step
fills the page (Browse the Catalog, Connect e-reader), outlined when it only
leads back or widens a view (Show all books, Clear search). The action is
always a real link or button to an existing route. Use `EmptyStateWithIcon`
with one of the `EmptyIcon` constants (book, check, search, list, device,
pulse); `EmptyState` uses the list icon. An empty title leaves the heading out
for a tab or list that has only its sentence (the Devices documents tabs and
the Book word list). The partial adds no live region: a result region that
announces itself (the Reading filter) wraps it in its own `role="status"`.

Where it is used: Reading (no Book in the language, no study language, a Needs
action filter with nothing in it), Study (no Book yet, done for today),
Activity (nothing running), Devices & sync (nothing connected, and each empty
documents tab), Catalog (a search with no match, and the Calibre pointer) and
the Book word list (no eligible word, a state or prefix that matches none).
The Corpus pages share the restyled partial for their two Concordance
states (no study languages, not available as study context); their templates
and CSS are untouched and get their own Lesepult pass.

### `OnboardingChecklist`

The new-user page of Reading (`Onboarding.dc.html`): a welcome line with the
learner's username, "Let's set up your reading desk", three numbered steps and
the dark "How Mouseion works" note (the illustration bar of the artboard is not
drawn: its 38 % and 20 % would be invented figures).

- **Add your first book** is done when the learner has a Book in Reading in any
  language. Actions: Browse the Catalog (`/catalogs`), Connect Calibre
  (`/devices#connect-calibre`).
- **Connect your e-reader** (Optional) is done when the learner has a Device or
  a Calibre library. Action: Connect e-reader (`/devices#connect-ereader`).
- **Learn your first words** is done when the learner has Study progress in any
  language. It is locked ("After step 1", no action) until there is a Book, and
  then links to Study.

A done step shows a check and loses its action; the first step still to do is
marked `aria-current="step"` and has the primary button; a locked step is dimmed.
Every fact comes from stores the page already has (My Books, Devices, Calibre
libraries, Study progress languages); nothing is stored. A failed read of one of
them is logged and leaves that step undone.

**Visibility rule.** The checklist stays visible until all three steps are
done, or until the learner has started a Book, whichever comes first. A Book
counts as started when its Reading state is Started, On hold or Read (ADR 0153);
a To Read Book, prepared or not, does not. While it shows, it takes the place of
the page's masthead and empty state, on `/{language}/reading` and on the
language-less `/reading`, and sits above the Book list, which appears with the
first Book: step 1 is then done, the Book's own progress is in its row, and
step 3 links to Study. The artboard's Preparing and Ready variants are covered
by this, without a separate progress bar in step 1. "Skip for now" is not
built, as skipping would need stored state; because the e-reader step is
optional, a learner who never connects one still loses the checklist once they
start a Book.

### `ResourceCard`

Lead with resource identity, then supporting metadata or relationship, evidence
state, and action. Cards in a list must use the same internal order. Avoid
nested cards and avoid using a card solely to add decoration around prose.

The shipped repeated My Books and Reading items normally use a bibliographic
row/list-item treatment with fine rules, not `ResourceCard`. `AnnotatedBookRow`
is a compact text-led list item with a small cover, not a cover-grid item or a
generic card license. Reserve a stronger contained surface for a genuinely
distinct region such as a consequential outcome; even there, typography should
carry more hierarchy than border, shadow, or background.

### `ActionGroup`

Group actions that affect the same resource or transition. The primary action
comes first in document order. Destructive or abandonment actions are visually
secondary and use `Confirmation` when the consequence is material.

### Metadata list (pattern)

Use native `dl`, `dt`, and `dd` for stable term-value facts. Activity renders it via
`OperationalJobMetadata` (`.operational-metadata`). It is a markup pattern, not a
shared component. Do not use it for a sequence of actions or for unrelated
paragraph content.

### `ResponsiveTable`

Use only for genuinely tabular data whose rows share columns. Supply a unique,
task-oriented region label. Preserve headers and native row order. Do not replace
a table with visually aligned `div` elements at narrow widths.

### `AsyncStatus`

The title names the operation's current state; the summary describes useful
progress or recovery context. Busy operations may refresh their component root
with HTMX. Settled states stop polling. Retry and cancel are server-rendered
forms grouped after status and error content.

A failed operation uses `Feedback` inside the status region and provides an
available recovery action. A settled successful state provides the next
workflow action; operational completion must not skip the learner-facing result
screen.

### `Confirmation`

Use native disclosure for consequential actions rather than an inline
`window.confirm`. The summary names the proposed action. The body explains what
changes, what remains, and whether the action can be undone. The final button
uses explicit outcome language; generic **Confirm** or **Mark complete** copy is
insufficient.

For a previewed occurrence-lemma decision, show the selected sentence contexts
and projected identity, recurrence, Known/Reserved matching, and eligibility
before applying it. Keep the preview read-only; the final button names the
specific decision and selected occurrences, and reject it if the relevant state
has changed since preview.

Use neutral confirmation for an irreversible positive transition and danger for
deletion or material abandonment. Goal completion confirmation must state that
the exact eligible identities in the frozen snapshot become modeled Known
vocabulary and that the transition cannot currently be undone. Clearing or
changing a Goal must state that its reservation is released while snapshot,
deck, and provenance history remain.

The shipped Primary Goal workflow names the accepted completion transition and
the independent artifact facts. Confirmations must not imply verified mastery or
that deck readiness is required.

## Shipped pattern contracts

### `BibliographicBookItem` (generic identity contract)

**Answers:** Which book is this, why is it here, what evidence is trustworthy,
and what can I do with it?

This is the generic bibliographic-identity guidance for surfaces that do not
use the canonical [`AnnotatedBookRow`](#annotatedbookrow) list composition. On
My Books, and when Reading/chooser rows adopt the shared margin composition, use
`AnnotatedBookRow` instead. Keep title/author identity primary, make any
relationship explicit, and put provenance and secondary actions behind normal
links or disclosures.

### `PrimaryGoalSummary`

**Answers:** What one book am I committed to finishing, what is actually true
about reading and vocabulary work, and what decision is next?

Lead with book identity and Goal role. Present reading, Reserved vocabulary,
artifact, and modeled-vocabulary facts independently. Pair current,
after-Goal, and on-arrival evidence only when each condition is written in full.
Do not use a destination flag, progress trophy, oversized metric, or generic
success card. (This section is historical.)

### `ComprehensionBar` (Current reading hero)

**Answers:** How much of this Book can I read: how much of its running text is
Mature, how much more is in study, and how far is the next coverage band?

Partial: `ComprehensionBar` and `ComprehensionFigures` in
`internal/webapp/comprehension_bar.templ`, fed by `newComprehensionView`
(Mature occurrences, occurrences with words in study, analyzable occurrences).
Design: `doc/design/redesign/designs/Main.dc.html` and `Components.dc.html`.

- One 12px bar, `role="img"`: Mature (`--mature`), then In study
  (`--in-study`), the rest the empty track (`--track`). "With words in study"
  includes Mature, so the In study segment is the difference, never the figure
  itself. Widths are percentages of the analyzable occurrences, capped at 100.
- Accessible name: all three shares, for example "37.0% Mature, 5.1% in study,
  57.9% not yet studied". The segments are `aria-hidden`; the figures repeat
  the values as text, so colour is never the only carrier.
- Figures beneath the bar: Mature in `--mature` and In study in
  `--in-study-text`, each captioned with its segment's swatch, then
  "To reach <band>%" with the Mature occurrences still missing, absent at the
  top band. Figures are 28px Commissioner 600 with tabular numerals (22px on
  compact screens); they never carry a trophy, delta arrow or recommendation.
- In the hero the block is headed "How much of this book you can read" with the
  analyzable occurrences ("123,456 word occurrences") opposite.
- Below the figures, on compact screens, **Book details** and **Boost** share
  one full-width row two to one (`ReadingMobile`), with Boost's explanation
  under both; Book details alone fills the row.
- States: shown only when coverage is ready. Without coverage the partials
  render nothing (Degraded: no bar, no figures, never 0%); the hero instead
  shows "Updating" or "Unavailable" in place of the two figures, muted and
  italic, with "Coverage returns when the counts are ready."
- Replaces the retired `CoverageBar` and the hero's large serif coverage
  figures.

### `StatusPill`

**Answers:** What state is this Book in, at a glance?

Partial: `StatusPill(label, tone)` in `internal/webapp/status_pill.templ`.
One or two words and a 7px dot in a 999px pill, 13px semibold. The dot is
`aria-hidden`; the word carries the state. Each tone is a text token on its tint,
held to 4.5:1 in both themes by `TestBuildingBlockTextMeetsContrastInBothThemes`:

| Tone | Text on fill | State groups (`doc/design/redesign/HANDOFF.md`, Book states) |
| --- | --- | --- |
| Blue | `--ink-blue` on `--blue-tint` | Started; Wait; Updates |
| Green | `--mature` on `--mature-tint` | Read |
| Neutral | `--text-2` on `--fill` | To Read, On hold; Dead end; Stopped |
| Amber | `--in-study-text` on `--in-study-tint` | Maybe stuck (taking longer than usual); a failed re-analysis |
| Red | `--danger` on `--danger-tint` | Retry; Maybe stuck (stopped unexpectedly, couldn't save) |
| Grey | `--muted` on `--subtle` | A withdrawn preparation |

A Reading row's pill names its Reading status: Started is blue, Read green,
To Read and On hold neutral. On hold is always "On hold", never "Paused". A
Preparing row's pill names its Wait state instead, in blue: "Queued",
"Analysing text" or "Waiting to start". An attention row leads with its
group's short pill: "Failed" (red, amber for a failed re-analysis), "Taking
long" (amber), "New file" or "Blocked" (neutral), "Stopped" (neutral).
Degraded states (cover or coverage unavailable) get no pill.

### Needs your attention, Updates notice and segmented filter

**Answers:** Which Books must I act on, and what can I filter to?

Partials in `internal/webapp/my_books.templ`: `MyBooksAttention` is one card
listing each Book that needs action as a row of pill, title · state, sentence
and actions (the primary filled for a failure, outlined for Stopped and a
failed update; Details or Remove as a quiet text button), with a summary such
as “1 to retry · 1 needs a new file · 1 stopped” and “Show only these”.
`MyBooksUpdatesNotice` is one calm line on `--blue-tint` naming each update
and “Review updates”. `MyBooksFilter` is a segmented control of links with
`aria-current="page"` on the chosen one, 44px tall (the artboard's 36px grows
to the touch target), on `--fill` with the chosen segment raised on
`--surface`. Reference: `designs/ReadingAttention.dc.html`.

### Book page (Lesepult)

**Answers:** Where am I in this Book, how much of it can I read, where was it
hard, which of its words do I know, and is its analysis in order?

Templates: `internal/webapp/book_detail.templ` (title page, key figures, What
you've read, Analysis, word table), `book_lookups.templ`,
`book_highlights.templ`, `book_reading_time.templ`, and `DocumentLinksList` in
`reading_position.templ`; styles in `internal/webapp/styles/book.css`; the
optional enhancements in `static/book.js`. Design:
`doc/design/redesign/designs/Book.dc.html` and `BookMobile.dc.html`.

- **Breadcrumb.** "Reading / <title>"; on compact screens the shell's back
  link ("Back to Reading", to the same address) replaces it.
- **Title page.** Cover, the Reading status `StatusPill` and the Book language
  by its English name in a neutral chip, the Literata title (52px, 30px
  compact) and author, then one muted line: "Pushed from <library> on <local
  date>" and the KOReader hint. The hint follows the Reading feed: "Read it in
  KOReader; it arrives through the reading feed" (linking to the Devices
  page's Reading feed) only for a Book with a current Library file, "Not
  available for e-readers yet" while a pushed file is acquired, and nothing for
  any other Book. There is no Open book action. **Boost this Book** is the one
  primary action (46px; full width on compact screens) with its one-line
  explanation and the active Boosts.
- **Key-figure strip.** One bordered strip of cells on `--line` with 1px gaps:
  Reading position (percentage, chapter, Device and age, or "No position
  yet", which is not 0%), Reading time ("on N days"), Mature (`--mature`, "N of
  M occurrences") and In study (`--in-study-text`, the share in study but not
  yet Mature, with the words missing to the next band). A figure the Book does
  not have is left out; coverage that is not ready shows no figures and the
  Analysis card says "Coverage updating." Values are 28px tabular (22px
  compact).
- **What you've read.** One row of cells, one per selected unit, filled from
  the bottom in `--ink-blue` by the unit's share on `--track`; the row is an
  image whose name lists the read units with their shares and counts the
  rest. Under it the first and last unit's titles, the three units read most
  recently, every unit behind "All N sections", the sentence the Reading
  position is anchored to, and the unplaced Read spans line.
- **Quote cards.** A Lookup card puts the word (Literata 21px, linked to its
  Concordance when resolved) and "<Device> · <local date>" beside the passage
  in Literata with the looked-up text in a `<mark>` on `--in-study-tint`; a
  Highlight card is the passage, its note, chapter, Device and date. On compact
  screens the word sits above the passage.
- **Word table.** Columns Lemma, Part of speech, In this book, All books and
  Study state (a dot in the state's colour, the word beside it). The filter is
  a plain GET form applied with Search (choosing a state alone sends nothing,
  so keyboard browsing of the options never moves focus); htmx swaps only the results, pushes the address and focuses the results
  heading. Below 768px the table keeps its semantics through explicit ARIA
  roles while each row becomes one line (lemma, "N×", the state dot, a 44px
  chevron); a tap on the row, or its native disclosure without JavaScript,
  expands it to show the state, part of speech, all-books count and Restore.
- **Side column.** Reading time (short local dates with bars against the
  longest day on the page, "A day starts at 5:00 Berlin time"), Linked
  documents (digest shortened to its first and last eight characters, Device,
  how linked, last push; Unlink on links made by the learner), and Analysis
  (the evidence sentence with a dot: red when the Book needs action, blue while
  a job runs, green once analysed; recovery, updates and the CoNLL-U download;
  codes and UTC times only behind **Technical details**), then **Remove from
  Reading** as a red text button (the same action as in the compact **More
  actions** disclosure, which wide screens hide; each width shows it once). On
  compact screens the side column follows the main column.

### Study overview (Lesepult)

**Answers:** What is due in each language today, how many New-word batches are
left, and how is each language being studied?

Templates: `internal/webapp/study_overview.templ` (`StudyOverviewPage`,
`studyOverviewItem`), helpers in `study_overview.go`, styles in
`internal/webapp/styles/study.css` (`study-overview__*`). Design:
`doc/design/redesign/designs/Study.dc.html` and `StudyMobile.dc.html`; the
empty states are `EmptyStates.dc.html`. The card flow is the Study session.

- **Header.** "Study" and "Your languages and what's due in each today."
  **Start all** is the one primary action (48px, with a play icon; full width
  on compact screens), in a form that posts to `/study/run`, shown only when a
  language has work left.
- **Language card.** One `<li class="study-overview__row">` per language on
  `--surface` with a `--line` border and 20px radius: a two-letter badge
  ("De") and the language name as an `h2` (Literata 26px), the **Reviews**
  figure ("Done" with a check in `--mature`, "N reviews due", or "Reviews due
  unavailable"), the **New words** figure ("N batches left", "None today", or
  "No new words (Maintaining)" for a language that is not Acquiring), and
  **Continue**, an outline link to that language's Today named "Continue
  Deutsch". A language Study does not serve has its name and "Study not
  available yet" only. All figures are real.
- **Study status switch.** Under the figures, on `--subtle`: the label "Study
  status for Deutsch" and a segmented control of three submit buttons
  (Acquiring, Maintaining, Paused) in a form that posts to `/study/status`. It
  needs no JavaScript. The chosen status is raised on `--surface`, disabled and
  `aria-pressed="true"` at full strength (the base layer dims disabled buttons,
  so the rule uses `!important`); the group is named "Deutsch Study status:
  Acquiring" and described by the chosen status's meaning. The control is
  called "Study status", never "mode". Buttons are 44px; on compact screens the
  switch spans the card in three equal columns.
- **What each status means.** Three cards, the chosen one outlined in
  `--ink-blue`, from the glossary: Acquiring "Today offers New-word batches
  after the reviews."; Maintaining "Reviews and Fluency, no new words."; Paused
  "No new words, and left out of the counts across languages. Its reviews
  still fall due." On compact screens only the chosen status's meaning shows.
- **Card footer.** The **Reported words** link (named "Reported words in
  Deutsch") and the Move up / Move down buttons of Study priority, each in its
  own form and hidden where no move applies. Paused cards stay in the
  collapsed "N paused" group after the others; a language Study does not
  serve comes last. A dashed note links to the Catalog to study another
  language.
- **Done state.** When no language Study serves has a review due (a Paused
  language's reviews count), none is unreadable and no Acquiring language has a
  batch left, `EmptyState` "You're done for today" says "No reviews are due.
  Your next ones start with the next Study day, at 5:00." (the hour is
  `domain.StudyDayStartHour`) with an outline **Back to reading** link. It sits
  above the cards, which stay so a status can be changed back.
- **No languages.** `EmptyState` "Nothing to study yet" ("Study picks words
  from the books you read. Add a book first, then come back here.") with a
  primary **Browse the Catalog** link.
- **Not built.** The mobile artboard's dark hero card, "Learn 10 new words"
  button, the "Reading: <book>" line and the "N more new words are ready"
  line, and the Discarded words link, are left out: the first two have no
  real source on this page, and the rest repeat figures Today shows.

### Devices & sync (Lesepult)

**Answers:** Which e-readers and libraries send reading data to Mouseion, which
documents they reported still need a Book, and how do I set one up?

Templates: `internal/webapp/devices.templ` (`DevicesPage`, `DeviceCardView`,
`DevicesSetup`), `devices_documents.templ` (the worklist), `devices_unlinked.templ`,
`devices_ambiguous.templ` and `devices_confirmed_links.templ` (the three tabs'
rows), `devices_credential.templ` (the dialog), helpers in `devices_view.go`,
styles in `internal/webapp/styles/devices.css`, optional enhancements in
`static/devices.js`. Design: `doc/design/redesign/designs/Devices.dc.html`,
`DevicesMobile.dc.html` and `DeviceAdded.dc.html`.

- **Header.** "Devices & sync" with its one-line explanation, an **Add
  e-reader** primary link and an **Add Calibre library** link, both anchors to
  the two dashed add cards (no JavaScript).
- **Connected.** A grid of cards, one per Device then one per Calibre library
  (`article.device-card`): icon, name (`h3`), kind, a Status pill (Active, or
  Revoked in `--danger`), then **Last sync** or **Last push** in Europe/Berlin
  local time ("Today, 07:22", "Never"), **Sends**, **Login** (the username) and
  **Added**. A Device that reads without sending Read spans shows the plugin
  update notice. **Technical details** holds the UTC times. The footer has the
  **Setup guide** link to the plugin's card and **Revoke access to <name>**.
  The two add cards hold the name forms; with nothing connected an `EmptyState`
  says so above them.
- **Revoke, Unlink and Dismiss** are red text buttons that open the shared
  `Confirmation` (a native `<details>`); the button inside the confirmation is a
  red-outlined text button, never a red fill (`.devices button.button--danger`).
- **Documents worklist.** A card with the heading "Documents from your
  e-reader", an "N need your attention" badge, and **tabs that are links**
  (`nav[aria-label="Document state"]`, `aria-current` on the current one) with
  real counts, backed by `?documents=unlinked|several|linked`. Only the current
  tab's rows render; at most 10 with "Showing 10 of N" and **Show all N**. A row
  is title (Literata), a one-line meta (authors, digest, position, device, age
  with the local time as its title) and the actions: Link (a select and a button),
  the suggestion, and Dismiss for Not linked; the matching Books or recorded
  titles, the remedy and a picker for Several matches; Unlink for Linked.
- **Compact layout.** Tabs become pills that scroll sideways. A row is one line
  with a 44px chevron (`details[data-doc-toggle]`); its actions open below, and a
  tap on the row outside its controls toggles it (`static/devices.js`, also
  working without JavaScript through the chevron).
- **Set up.** Three numbered cards: **KOReader plugin** (anchor
  `#koreader-plugin`), **Reading feed (OPDS)** (`#reading-feed`, with the feed
  address in a read-only field and Copy) and **Calibre plugin**
  (`#calibre-plugin`, which other pages link to).
- **Credentials dialog.** After adding a Device or Calibre library: a native
  `<dialog>` rendered open (an inline card without JavaScript), made modal by
  `devices.js`. It shows the address, username and password, each selectable
  text with a Copy button that appears only with JavaScript and a clipboard, the
  warning "This password will not be shown again.", a plugin download link and
  **Done**. Closing removes it and the password from the page.
- **Back link.** On compact screens the shell's header leads with "Back to
  Reading" (see Application shell).

### Row actions menu

**Answers:** What else can I do with this Book?

A native `details` disclosure whose `summary` is a 44px icon button (three
dots) with the visually hidden name "More actions for <title>"; its panel is a
popover (`--surface`, 12px radius, `--shadow-popover`) anchored to the
trailing edge and kept inside the viewport. It is not an ARIA `menu`: Tab moves
through its items, and, as for the account menu, Escape closes it and returns
focus to the summary, and a click elsewhere closes it. Without JavaScript it
still opens and closes natively. A destructive item such as **Remove from
Reading** is a red text button (`.button--danger-text`), never a red fill;
consequential items such as **Mark as previously read** keep their
`Confirmation`.

### `JourneyOrder`

**Answers:** What is my current order, which books are provisional, and how can I
change it?

Use an `ol` for the learner's sequence. Primary Goal is a separate anchored
region before the provisional list. Each later item has visible Move earlier and
Move later buttons with unavailable boundary actions disabled or omitted
consistently; compact layouts may place the two move controls side by side.
Choose as Primary Goal is the principal visible action for an eligible item.
Removal and uncommon secondary actions use a native More actions disclosure and
material consequences use Confirmation. Exceptional evidence states keep their
supported recovery action in the affected row. Removal does not delete the book
from My Books. Recalculation must not block acknowledging the accepted learner
order.

### `JourneyForecast`

**Answers:** What coverage is true now, what follows from the active Goal, and
what may be available when I arrive at each later Book in my order?

Use one semantic ordered list. Label **Current coverage**, **After Primary Goal
coverage**, and **On arrival coverage** in full, and keep the active Goal's
frozen snapshot and any lower-bound condition explicit. Each available stage
retains its one-decimal percentage; equal stages add **No change**, while
changed stages name the comparison stage and signed percentage-point delta.
Exact token counts and calculation context live in a compact evidence disclosure.
An unavailable or stale predecessor contributes no invented identities;
downstream values are labeled as lower bounds. Reordering recalculates forecasts
without changing learner state or creating another order. The anchored Primary
Goal uses only Current coverage and After Primary Goal coverage.

### `EvidenceDelta`

**Answers:** What value is this, when is it true, and what changed?

Every delta names its measure, unit, basis, and time/condition: for example,
**On-arrival coverage: 82% (lower bound; one earlier Book is unavailable)**. A
signed value alone is invalid. Pair old/new values only when both are
comparable. Missing evidence remains explicitly unavailable or lower-bound.

### `OutcomeSummary`

**Answers:** Which Book finished, how many vocabulary identities became Known,
and where can I choose again?

Use this order: identify the completed Book; show exact newly-Known and
already-Known counts, including zeros; link to the `/reading` candidate chooser.
Do not replay forecasts, select a Goal, use celebration chrome, or imply Journey
completion. The chooser handles empty candidate states and the path back to My
Books.

## Adding or changing a component

Before expanding this layer:

1. identify at least two occurrences with the same user goal and behavior;
2. document purpose, content, variants, states, focus, announcements, keyboard
   behavior, and compact layout;
3. add a failing rendered contract before changing markup or CSS;
4. preserve the server-rendered path and valid native semantics;
5. adopt the pattern on representative real screens and realistic edge states;
6. regenerate Templ output and run focused and full repository verification;
7. update this document when the reusable contract changes.

Do not add variants only to make one screen cosmetically different. If a new
workflow needs different semantics or interaction behavior, keep it local until
the boundary is understood.

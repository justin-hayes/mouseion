# Interface components

Status: **Shipped.** These are the reusable server-rendered patterns of the
Lesepult design as implemented; the dated handoff they came from is in
[`redesign/`](redesign/README.md) (`designs/Components.dc.html` holds the
shared blocks). The explicitly marked
[source-line target](#accepted-source-line-presentation-target) ships for the
Concordance and sentence-study surfaces, the Study card and the Reported words
list.

This document is the contract between product design, Templ markup, shared CSS
and accessibility tests. It complements the tokens and responsive rules in
[`design-system.md`](design-system.md); it does not define product lifecycle or
storage behavior.

## Implementation boundary

The reusable layer is deliberately small:

- `internal/webapp/components.templ` owns the generic partials (`PageHeader`,
  `Breadcrumb`, `StatusBadge`, `Feedback`, `EmptyState`,
  `EmptyStateWithIcon`, `ActionGroup`, `Confirmation`, `ResponsiveTable`,
  `BookCoverMedia`, `GeneratedCover`, `CoverImage`, the study-language picker
  and the Study tab's label);
- `site_header.templ` owns the header, activity pill, ready notice and account
  menu; `status_pill.templ`, `comprehension_bar.templ` and `onboarding.templ`
  own their building blocks; `layout.templ` owns the page frame (`ShellLayout`)
  and sign-in;
- `internal/webapp/components.go`, `status_pill.go` and `site_header.go` own
  closed variants, view adapters and safe state-to-presentation mappings;
- `internal/webapp/styles/*.css` own appearance through the tokens
  (`building-blocks.css` for the Status pill, Comprehension bar, simple
  progress, row actions menu and step bars; `shell.css` for the compact shell);
- `internal/webapp/components_test.go`, `status_pill_test.go` and
  `foundations_test.go` own rendered structure, semantics, states, contrast and
  adoption on representative pages.

Use a component when its purpose and behavior are the same across workflows.
Keep workflow-specific copy, eligibility rules, routes and state transitions in
the owning view or handler. A shared CSS class is acceptable when a specialized
view needs the same visual and responsive contract but different semantic
markup.

## Shared building blocks

The handoff's shared blocks, as built:

| Block | Partial | Where it is specified |
| --- | --- | --- |
| Header | `siteHeader` in `site_header.templ`, on every page through `ShellLayout` | [Application shell](#application-shell) |
| Account menu | `accountMenu` | [Application shell](#application-shell) |
| Activity pill | `ActivityIndicator`, polled through `ActivityIndicatorPoll` | [Application shell](#application-shell) |
| Ready notice | `bookReadyNotices` and `bookReadyNotice` | [Application shell](#application-shell) |
| Status pill | `StatusPill` in `status_pill.templ` | [`StatusPill`](#statuspill) |
| Comprehension bar | `ComprehensionBar` and `ComprehensionFigures` in `comprehension_bar.templ` | [`ComprehensionBar`](#comprehensionbar-current-reading-hero) |
| Step progress | `activityStepProgress` in `activity.templ` | [Activity](#activity) |
| Empty state | `EmptyState` and `EmptyStateWithIcon` in `components.templ` | [`EmptyState`](#emptystate) |

## Established component index

| Pattern | Purpose | Variants or states | Adopted surfaces |
| --- | --- | --- | --- |
| Application shell | Landmarks, the header, primary navigation, skip link, tab bar and back link | Authenticated, sign-in, focus layout; sub-page | Every full page |
| `PageHeader` | Establish the page goal, context and highest-priority action | Optional description, status and actions | Catalog, Classical Work page, Corpus, Study overview, Today, Reading's failure page |
| `Breadcrumb` | Return from a nested resource to its parent context | One parent link | Book detail (wide screens), Classical Work page |
| `StatusBadge` | Compactly identify a resource state that is not a Book state | Neutral, information, success, warning, danger | Devices & sync (Active, Revoked) |
| `StatusPill` | Name a Book's state in one or two words with a dot in its state group's colour | Blue, green, neutral, amber, red, grey | Reading rows, Needs your attention, Book detail, Activity |
| `Feedback` | Explain a result, degraded state or blocking error | Information, success, warning, error | Reading, Book detail, Catalog, Classical Work page, Corpus, Activity, Devices & sync |
| `EmptyState` | Explain why a collection is empty and the next useful action | With or without a title or an action; one of six icons | Reading, Study overview, Activity, Devices & sync (and its documents tabs), Catalog, Corpus |
| `OnboardingChecklist` | Walk a new learner through three steps, each derived from real state | Step to do, done, skipped, locked; the next step is marked | Reading until all three steps are done (a skipped e-reader step counts) or a Book is started |
| `ResponsiveTable` | Contain tabular overflow without page-level horizontal scrolling | Labelled focusable region | Classical Work page, Corpus (Vocabulary and Activity's Technical details follow the same rules in their own markup) |
| `Confirmation` | Reveal consequences before submitting a consequential server action | Neutral or danger; copy stays workflow-specific | Reading rows, Analysis and Source structure updates, Devices & sync |
| `ComprehensionBar` | Show how much of one Book the learner can read: Mature, then In study, the rest empty, with its figures | Ready only; updating and unavailable counts show no bar | Current reading hero; Book detail's key figures reuse its shares |
| Simple progress | How far a Book is read, as one 6px bar beside "N% read" | With a position only | Reading rows |
| Step progress | A preparing Book's three steps with percent and time elapsed | Waiting, running, done | Activity |
| Key-figure strip | A Book's few real figures side by side in one bordered strip | Present figures only; 2 × 2 on compact screens | Book detail |
| Quote card | One passage from a Book with what it is about beside it | Lookup or Highlight | Book detail |
| Word table | The Corpus Vocabulary view's words across Books with one filter bar (prefix, Study state, Books control, part of speech, Search) and the Coming up filter; rows carry the Restore, Mark known and Unmark row controls in their own last Action column (headed for screen readers only), row checkboxes and current-page bulk Mark known / Unmark bar that appears only when rows are ticked (served visible for no-JavaScript use) with a polite selected count and a select-all checkbox in the Lemma heading (in the results line on compact screens), and return to the same list position. An old Book detail `/books/{id}` `back` is refused with `400` and Corpus current, and Restore from an old Book detail form lands on the held page's Discarded section. One-line rows that expand on compact screens, showing actions only when opened | Collapsed or expanded row; Marked known state; notice and Undo receipt; refused old Book form | Corpus (Vocabulary) |
| Book words summary | The Words in this book card on Book detail: "N lemmas" and one entry per Study state in the Vocabulary filter's order, naming each "<State label>, N words" ("1 word"); a positive count links to Vocabulary with the Book and that state and zero is plain text. Below, up to ten most frequent Not yet introduced words in the Vocabulary order with their part of speech and "N× in this book", each linked to Concordance with a Vocabulary origin, then **Browse all words** and (when offered) **Coming up**; no edits or reading marks. Counts, preview or links are withheld or replaced in no-analysis, updating, unavailable, no-words and failed states | Counts and preview; no Not yet introduced words; no words; no completed analysis; counts updating or unavailable; failed read with **Try again** | Book detail |
| Corpus view switch | Two plain links under the Corpus heading, Vocabulary and Concordance, with `aria-current="page"` on the current one | Current view; works without JavaScript; wraps at 320px | Corpus (Vocabulary, Concordance) |
| Corpus sort links | Three chip links at the end of the Vocabulary results line order it by Most frequent, In most Books or A–Z under a visible **Sort** label, with `aria-current="true"` on the active order | Active order; works without JavaScript; wraps at 320px | Corpus (Vocabulary) |
| Row actions menu | Hold a row's less common actions behind one 44px icon button | Closed or open; destructive items as red text | Reading rows |
| Device card | One KOReader Device or Calibre library with its status, last contact in local time and Revoke | Active or Revoked; update notice; Revoke confirmation open or closed | Devices & sync |
| Documents worklist | The documents e-readers reported, as link tabs with counts and rows that expand on compact screens | Not linked, Several matches or Linked tab; first 10 or all | Devices & sync |
| Credentials dialog | Show a new login once, with Copy buttons | Inline (no JavaScript) or modal; copied; closed | Devices & sync |
| Study overview card | One language's cards left or Done, status label when not Acquiring, Continue and Details | Acquiring, Maintaining or Paused; done, unavailable-count and empty states | Study overview |
| Study language picker | Open the same kind of page in another study language (ADR 0131, ADR 0213 §2) | Current, newly arrived, no books | Today and Study reports in the top bar; Vocabulary, Concordance, Sentence study and Discarded and Marked known beside the page title |

## Corpus page

Corpus has two peer views, **Vocabulary** and **Concordance**, under one
Literata page title “Corpus” (40px; 24px on compact screens) with a one-line
subtitle naming the study language. The study language selector sits at the end
of the title row, wrapping below the title when space is short; its “Study
language” label is visible beside the select, and on the other Corpus pages
(Sentence study and Discarded and Marked known) the same selector sits at the
end of their `PageHeader` title row. Beneath the title row sits a
`nav[aria-label="Corpus views"]` of two links, **Vocabulary** and
**Concordance**, copied from the Devices & sync link tabs: 44px targets, a
2px ink underline on the current view, `aria-current="page"` on the current
one, wrapping rather than scrolling sideways. Both links are plain links that
work without JavaScript. The Concordance link opens an empty search. The base
address `/{language}/corpus` redirects `303`: to Concordance keeping its query
when the query has a `term` parameter, otherwise to Vocabulary without its
query. On Vocabulary, the subtitle and a **Discarded and Marked known** link
share the row below the view switch in every view state (the link wraps below
the subtitle when space is short) and opens
`/{language}/corpus/held#study-discards-heading`.

**Concordance** (Lesepult, `doc/design/redesign/designs/Corpus.dc.html` and
`CorpusMobile.dc.html`) has three blocks:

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

The held lists are no longer on the Concordance page; they have their own
**Discarded and Marked known** page (`/{language}/corpus/held`), reached from
Vocabulary (below its view switch, in every state) and Study.

A retired Book word-list origin (`from_book`) is dropped: the Concordance
results or Sentence study sentence open normally with no origin return link,
no link or form repeats any `from_*` origin parameter, and Sentence study
returns to the same Concordance lookup and page with every origin parameter
stripped. A Vocabulary origin keeps its **Back to Vocabulary** link and hidden
origin fields through searches, Forms found, Read by you, paging, refresh and
Sentence study.

## Discarded and Marked known page

The page's `h1` is "Discarded and Marked known", with a **Back to Corpus** link
above it to `/{language}/corpus`, and Corpus is the current destination. Below
the heading sit the language's **Discarded** and **Marked known words** cards,
each a dashed card with a heading and either a list or an explanation; a failed
held-list read says both could not be loaded rather than showing them empty.
The Discarded card lists items (including Idioms and words no longer in any
Book) with **Restore**. The Marked known words card lists words newest first by
disposition time, each row carrying a select checkbox (`select-checkbox`), its
headword and part of speech, and an outline **Unmark** form; one bulk
**Unmark** form heads the list with the select-page checkbox, revealed only
with the shared `book.js` enhancement, while without JavaScript the row
checkboxes and **Unmark** still post as a plain form. A returning Mark or
Unmark shows a `known-mark-receipt`: success `Feedback` with the notice beside
the shared batch **Undo** form (never inside `Feedback`). Restore, Unmark and
Undo return to the page at their section's anchor; the former `/corpus` and
`/corpus/concordance` return addresses are refused with 400, and so is a Book
detail `/books/{id}` on Mark, Unmark and Undo, while Restore from an old Book
detail form still restores and lands on the Discarded section.

**Vocabulary** (`/{language}/corpus/vocabulary`, new feature file
`corpus_vocabulary.templ`, styles in `corpus.css`) is a card holding the list
in `#vocabulary-workflow`. The bar shows whenever the language has at least one
Book and the page is not a malformed-address recovery page. One native GET
filter form (`data-vocabulary-filter`) holds **Lemma starts with** (`q`,
placeholder `Filter by prefix…`), a **Study state** select (All states, Not yet
introduced, In study, Mature, Marked known, Discarded), **Books**, a **Part of
speech** fieldset of Noun, Verb, Adjective and Adverb checkboxes (`pos`) and
**Search**; it has five columns on wide screens, two at 64rem and below and one
at 40rem and below. No checked part of speech means every part of speech;
duplicates drop, canonical order is NOUN, VERB, ADJ, ADV, and all four together
mean none. Every submit applies all fields, starts at page 1 and drops `page`,
`rev` and `row`, keeping the chosen `sort` and `upcoming` as hidden inputs. The
**Books** control is a native disclosure styled as a field with one marker at
its end; its summary reads **All analyzed Books (N)** with no selection, **No
analyzed Books** when there are none, the selected Book's title when one is
selected, or **N Books**, with a long title ellipsized visually and complete in
the accessible name `Books: ` plus the summary text. Its panel lists analyzed
Books in the language by case-insensitively title then id, while Books without
a current completed analysis sit in a nested **Not analyzed yet (N)**
disclosure, disabled as before, absent when none and open when it holds a
selected Book; a selected unanalyzed Book stays selected on submit. The panel's
foot holds **Apply books**, which submits the same form, and **All Books**,
which clears only the selection (dropping `book`, resetting page 1 and dropping
`rev` and `upcoming`, keeping `q`, `state`, `pos` and `sort`). It floats over
the table on wide screens and sits in flow at the field's width at 40rem and
below; Escape and outside click close it with the header menus, Escape
returning focus to its summary. htmx replaces the whole view region, controls
included, pushes the address and focuses `#vocabulary-results-heading`
(`tabindex="-1"`); without JavaScript a refined full-page response renders
`autofocus` on the heading and a plain link that clears to the unfiltered page
carries the `#vocabulary-results-heading` fragment, so filtering focuses the
heading either way, and a withheld or error state focuses `#vocabulary-recovery`.
Every link and the form also work without JavaScript. The results heading
reads `N words · Page X of Y` (`1 word` for one; `0 words` with no page part),
then each applied filter follows as visually hidden text inside it in order:
` · coming up`, ` · <parts of speech>` (the existing part-of-speech names in
canonical order, comma-separated), ` · <state>` and ` · starting with “<prefix>”`.
At the end of the results line sit the **Coming up** chip and the sort links
**Most frequent**, **In most Books** and **A–Z** under a visible **Sort** label
(no visible **Filter** label; the Coming up group stays named **Filter words**),
reusing the Forms found chip pattern: the active order carries
`aria-current="true"`, each is a plain link that also swaps
`#vocabulary-workflow` with htmx, and changing the order keeps the other
parameters except `page` and `rev`; the line wraps on narrow screens. The
`sort` parameter is `occurrences`
(default, omitted), `books` or `lemma`; any other value returns 400 with a
**Show most frequent** recovery link that keeps the other filters. While
**Coming up** is on, the sort links are hidden and `sort` is ignored for the
order, but the chosen sort stays dormant in the address and in links that keep
Coming up so turning it off restores it; a row action's `back` omits it. The table
has columns **Lemma**, **Part of speech**, **Occurrences**, **Books**,
**Study state** and **Action** without a selection, and **Lemma**, **Part of
speech**, **In selected Books**, **All Books**, **Books**, **Study state** and
**Action** with one, where "Books" counts selected Books containing the word
and frequency uses the selected-Books count, the **Part of speech** column
reads Noun, Verb, Adjective or Adverb, as the filter fieldset does, and the last
**Action** column is headed for screen readers only; on compact screens each
row collapses to the lemma, selected occurrence
count, state dot and a 44px disclosure, expanding to show the part of speech,
counts, state label and actions. Each row offers the same row controls with the
same routes in its **Action** column:
**Restore** and **Mark known** on a Discarded word, **Mark known** on a Not
yet introduced, In study or Mature word, **Unmark** on a Marked known word.
Between the results line and the table sits the current-page bulk **Mark
known** / **Unmark** form. The page is served with the bar visible and its
count hidden, so bulk marking works without JavaScript. With JavaScript it is
hidden while nothing is ticked, appears once a row is ticked with a polite
`role="status"` count ("3 selected") beside the buttons, and hides again at
zero; if it hides while focus is inside it, focus moves to the results heading.
**Select all on this page** is a checkbox in the **Lemma** column heading with
visually hidden text and, on compact screens where the headings are out of
sight, the same control in the results line with visible text; only one is
displayed at a time, both stay in step, and both are revealed only with
JavaScript. It is checked when every row is ticked, indeterminate when some
are and unchecked when none are, and the bar, count and checkboxes refresh on
load, after an htmx swap, on history restore and on `pageshow` (at most 25
rows; an Idiom row has no checkbox). The row actions are quiet text buttons in
`--ink-blue`, with no border, a blue-tint hover, the standard focus ring and a
44px target; they are always visible on wide screens and shown when a compact
row opens. Their accessible names contain the visible label and keep "for
recognition" ("Mark known for recognition Haus (noun)"); the bulk **Mark
known** button's accessible name is "Mark known for recognition". Study cards
keep **Mark as known for recognition** (ADR 0213 §1). Vocabulary excludes Idioms, proper nouns and
function words (ADR 0208 §2). A row action posts to
the shared routes with `scope=row`, validates its `back` as a local
`/{language}/corpus/vocabulary` in-language Vocabulary address with no
fragment, checks the page and loaded revision, and returns to the same filters,
sort, page, revision and row focus; the Vocabulary page renders the action's
notice and **Undo** receipt above its results in every state (including
withheld, 400, 404, 409 and failed responses) so Undo is never lost. A returned
row takes focus; when the row is gone the page shows the Vocabulary
missing-row message and focuses the results heading. Restore accepts the same
Vocabulary address and otherwise lands on the held page's Discarded section,
including for an old Book detail `/books/{id}` return address; Mark, Unmark
and Undo refuse a Book detail `/books/{id}` `back` with 400 and the word-list
refusal message, changing nothing. A pager (`Showing 1–25 of 42 words · Page 1 of 2`,
a single row number when the page holds one row, and `word` when the total is
1, with Previous/Next in `nav[aria-label="Word pages"]`) follows the table and
keeps applied filters, selected Books and chosen sort; Refresh status keeps
filters, Books and page with the revision dropped. The view has explicit messages for no Books in the language, no
analyzed Books, all selected Books unanalyzed, no words matching filters with **Clear filters** (drops `q`,
`state`, `pos` and `upcoming`, resets page 1 and drops `rev`, keeping selected
Books and sort), counts updating, counts unavailable, a failed or timed-out
read with a Retry form preserving all parameters, changed evidence with
Refresh words at first page keeping filters, and malformed or out-of-range
pages and malformed sort; counts and errors use the Vocabulary wording, and
the four withheld states keep rows out of the page. A malformed `state`
returns 400 with **Show all states**, a malformed `pos` returns 400 with
**Show all parts of speech**, and a malformed `page` returns 400 with **First
page**; each recovery link keeps other valid filters, resets page 1 and drops
`rev`. Any `upcoming` value other than exactly `1`, or a repeated value,
returns 400 with **Show all words** dropping `upcoming`, resetting page 1 and
dropping `rev`, while a valid
`upcoming=1` when Coming up is not offered redirects `303` to the same address
without `upcoming`, `page` and `rev`, keeping every other parameter including
receipt parameters, the chosen sort and row.

Book detail shows the Words in this book summary (see Book detail below); its
links open this Vocabulary view with the Book selected.

## Study session

Today's card flow (`/{language}/study` while a card, the card just reported or a
Production card is shown) is the **Study session**, in a focus
layout (`shellStyleFocus`) without the site header and main navigation
(`doc/design/redesign/designs/StudySession*.dc.html`). The skip link still
leads to `main#main-content`. Today with no card to answer keeps the ordinary
page, with the tab bar on compact screens. Completing the daily plan returns
to the Study overview with today's completion message; a finished Today with
an Undo receipt to show keeps the ordinary page with the receipt and a
**Back to Study overview** link, and opening it later redirects silently
(ADR 0195 §1).

- **Header:** **End session**, a plain link to the Study overview (icon only,
  with the same accessible name, on compact widths); **Details** to the
  language's Study details page; tomorrow's forecast, always shown beside the
  card-state label: "Reported" on a reported card with nothing left, or the
  reviews left today ("2 reviews left today") (ADR 0193 §9, ADR 0204 §2). The
  forecast and label stay together as one group when the header wraps on
  compact widths. No figure is invented.
- **Card:** the kind as a pill (New word, Review, Reported), the
  sentence large in Literata (`--font-serif`) with the studied word marked in
  the In-study tint and underline (a separable verb marks its verb and each
  particle, ADR 0067), and the answer panel, rendered hidden until
  **Show answer** reveals it in place: the headword in Literata with its part
  of speech, the Meaning, the sentence translation in italic Literata with its
  English target alignment emphasised in the In-study tint, the
  encounter line, a "From *Book*" line beside it whenever the sentence comes
  from a Book (D1, ADR 0157), and any source sections. Without JavaScript Show
  answer loads the `?answer=1` answer page instead.
- **Grades:** equal buttons in one row, `role="group"` named "How did it go?":
  the two grades **Again** (danger outline) and **Got it** (primary), each
  with a short hint. The grade row holds only these answers; Already known is
  retired (ADR 0202). Every control is a CSRF form that works without
  JavaScript.
- **More menu:** a word card's secondary actions gather in one native
  `<details class="study-more" id="study-more" data-study-more>` disclosure as
  the second row beneath the grades, its `summary.study-more__summary` saying
  "More" with a 44px target and the shared disclosure chevron. It is shown only
  once the answer is shown (before that it stays inside the hidden answer
  actions), works without JavaScript, and renders no menu when no action
  remains. Its actions come from one rule over card type and item kind, in
  fixed order: a word item's **Production choice**, then **Discard** *word*
  (part of speech) everywhere, then, on recognition cards only, **Mark as
  known for recognition** *word* (part of speech) everywhere, then **Report**
  *word* (part of speech); an Idiom offers Discard then Report only. A
  Production card's menu follows the Production card section below and
  excludes Mark as known for recognition (ADR 0207 §1). Each action is the
  existing form unchanged, and an action the card withholds (such as Report
  while an Idiom's idiom switch is off, or Mark as known for recognition on an
  Idiom or Production card) is left out.
  Mark as known for recognition takes effect at once with no confirmation and
  no key, and the next card carries its Undo status line while no later Study
  action followed.
- **Production choice:** a word item's quiet `.study-quiet` **Practise
  producing** control naming the word and its part of speech appears first in
  the More menu when the word does not practise production, or **Don't practise
  producing** when it does; an Idiom never gets it. The CSRF form works without
  JavaScript, records the choice without grading and returns to the revealed
  card, changing no Study progress, evidence or Production progress. After an
  exclude the next card carries the "Stopped practising producing <word> (part
  of speech)." status line above it in the established Discard pattern
  (`study-status`, `role="status"`, with an outline **Undo** button); its
  hidden fields preserve the card and revealed answer actually rendered beneath
  it, and Undo restores the previous choice or deletes the row.
- **Keyboard shortcuts** are progressive enhancement (`static/study.js`): Space
  is Show answer, revealing the card in place without a request, 1 and 2 are
  Again and Got it, and `m` toggles the More disclosure,
  from each control's `data-study-key` (the **More** summary takes `m`, focuses
  the summary when opening so Tab enters the menu, and ignores the key while
  the answer is hidden or an action is pending). Once the answer is shown Space
  does nothing more. The script takes over the Show answer form's submit, so a
  click, Enter and Space all reveal in place, and it replaces the history entry
  with the answer page's address, so a reload shows the revealed card and Back
  adds no question/answer pair. Revealing in place moves focus to the revealed
  card back, which takes `tabindex="-1"`, so the answer is read and the grades
  follow it in tab order; the revealed answer takes focus without a focus ring,
  because it is not a control. The script sets `aria-keyshortcuts` and reveals
  the `kbd` key hints, which then join the controls' accessible names; without
  it neither shows and Show answer loads `?answer=1`. A shortcut never fires
  while focus is in a text field or with a modifier held, and Space leaves a
  focused link, button or summary to its native action.
- **Compact widths:** the grades, or Show answer, are a bar fixed at the foot of
  the screen within thumb reach (`StudySessionMobile`); the More menu sits
  above that bar, and the page keeps room under its content for it. While the
  More menu and its nested Report are both open the grades step back into the
  page so the bar never covers the form; closing More with Report still open
  returns the grades to their fixed bar. Revealing in place swaps the Show
  answer bar for the grades bar without moving it.
- **Finished and receipts:** Completing the last incomplete plan entry returns
  to `/study?finished=today&language=<code>` with the completion message. A
  finished Today with an Undo receipt on the ordinary page—a discard, Mark as
  known or Production-choice Undo—stays on screen so the receipt remains
  actionable and offers a plain **Back to Study overview** link to the same
  completion message; an `Undone.` redirect lands on Today's notice while work
  remains; opening a finished Today later redirects silently to `/study`. A
  focused reported card keeps its **Next** completion path.
- The notice area above a card holds only the actionable receipts (a discard's
  Undo, a Mark as known for recognition's Undo and the Production-choice Undo); the **Sources**
  notices stay in the session footer below the card. On the language's **Study details page**, the
  preparation counts, the reviews waiting for their first sentence and the
  reviews waiting for a new sentence after a correction, the held-words count
  beside **Reported words**, and the withdrawn words appear.
- **New-word reason.** An introduction card whose word a reading tier placed
  says why under the kind heading, in the quiet `study-card__note` style
  (`data-study-reason`), before the answer: "Coming up 4× in *Der Process*" for
  tiers 1 and 2. A frequency-order word and a review show none, and the reason
  never changes ordering or scheduling. It is worked out for the card's word
  when shown and stored nowhere ([ADR 0156](../adr/0156-reading-driven-new-words.md);
  [ADR 0194](../adr/0194-lookups-are-evidence-only.md) §2).
- A card note sits directly under the card's kind heading, as quiet pencil-tone
  text in the established `study-card__note` style. A correction's note says
  "Corrected: a new sentence for a word already in study." A refresh whose new
  Gloss changed the Learned meaning says "Updated: this word's sentence changed,
  and so did its meaning." until the learner answers. The two are mutually
  exclusive: a refresh never shows the Corrected mark, and when both would
  apply the Corrected mark takes precedence. A Mature review that falls back to
  its introducing sentence because no Review context is ready says "Next
  sentence: waiting until another suitable occurrence of this word appears in
  text you've read." It does not claim exhaustion or a failed preparation, and
  a Review context card, an immature review, an Idiom and a relearning repeat
  show none.

## Production card

A **Production card** in Today asks the learner to produce a Mature word that
practises production from a sentence Study has shown for it (ADR 0166, ADR
0192), in the same card layout as the rest of Today's session.

- **Serving.** Today serves a planned production-review or first-production
  entry. The card shows the sentence with every marked span of the word blanked
  at a fixed width (a separable verb's verb and particles, or a multiword token,
  each its own blank), the sentence's translation below it as the cue with its
  English target alignment emphasised, and the word's part of speech below the
  translation.
- **Answer side.** Show answer fills each blank in place with the word as the
  sentence uses it, marked with the In-study target, so the sentence is never
  repeated. The part-of-speech hint gives way to the headword row — the citation
  headword, then its part of speech and forms — with the Meaning beneath it in
  the same face, and no back panel, divider or tinted answer background; focus
  moves to the revealed answer. The grade row holds only **Again** and **Got
  it**; Already known is retired (ADR 0202). Once the answer is
  shown the card's More menu gathers its secondary actions in order:
  **Don't practise producing**, **Discard**, then **Report**. A Production
  card does not offer Mark as known for recognition (ADR 0207 §1).
- **Don't practise producing.** It is a quiet `.study-quiet` button in the
  card's More menu beneath the grades naming the word and its part of speech,
  never offered for an Idiom; excluding removes the word's active Production
  entries from today's plan and keeps its Production progress. The next card
  carries the "Stopped practising producing <word> (<part of speech>)." status
  line in the established Discard Undo pattern (`study-status`,
  `role="status"`, outline **Undo** button) whose form preserves the rendered
  card and revealed answer. **Discard** follows it in the menu as the shared
  discard control, naming the word and part of speech and holding the word
  everywhere with Undo on the next card, keeping its Study and Production
  progress. **Report** follows Discard as the shared Report disclosure, applying to
  the sentence the card showed (the Study material or a used Review context):
  Wrong word holds the word and removes its active plan entries as `held`, while
  Unsuitable context retires the shown Review context or re-introduces the word
  from another context on the Study material, keeping its Production progress
  and log. Without the shortcuts script, Show answer loads Today with the card
  and sentence it names revealed. See
  [ADR 0192](../adr/0192-production-cards-activate-intermediate-vocabulary.md).

## Study pending actions

Once the shortcuts script runs, submitting a Study action (a grade, Send
report, the Reported card's Undo and Next, the discard's Undo, the Production
choice's Undo) marks
the pressed button `aria-busy="true"`
with a dashed-border pending style and keeps its label. The other buttons in
the Study card or offer are disabled a task later, so the submitter's own value
is still sent and a second click or key does nothing. A page restored from the
back/forward cache clears both. Show
answer reveals in place and is never pending. Without the script every form
submits as before.

## Study report controls

The Report control is an action in a revealed Study card's More menu, after the Production choice and Discard where those are offered: a quiet nested native `details` disclosure whose summary names the word and its part of speech, "Report *word* (*part of speech*)" ("Report *headword* (idiom)" for an Idiom). It holds a radio fieldset "What's wrong?" with the card's report kinds, each asked in the
learner's words ("The highlighted word isn't *Haus*", "The sentence isn't good
for learning this word") with what the report does beneath, an optional note,
and **Send report**; **Cancel**, which closes
the disclosure, is shown only once the shortcuts script runs, since the summary
closes it without JavaScript. The form carries the CSRF token, language, card,
reps, material and the context kind and Review context it showed like a grade
does; on a Production card it also carries the Study reps, Production
reps, plan entry and a signed cue token of the card's state and shown sentence.
The reported card is a card face with **Undo** (outline) and **Next**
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

- **Discard** is a quiet button in the revealed Study card's More menu, after
  the Production choice and before Report where those are offered (a Production
  card has Don't practise producing then Discard), in its own CSRF form. Its
  label names the item and its part of speech ("Never study **31er** (noun)";
  an Idiom is "(idiom)"), and its accessible name ends with a visually hidden
  "everywhere", so it is not mistaken for a skip (ADR 0146). It is not offered
  on a card of an item already held.
- **Undo** is a status line (`role="status"`) on the next card, naming the
  discarded item, with an outline **Undo** button. Any other Study action ends
  the offer. There is no confirmation.
- **Restore** is an outline button with an `aria-label` naming the item, in one
  shared form. It sits on the Discarded and Marked known page's **Discarded**
  list and on a Discarded word's row in the Corpus Vocabulary view, where it
  returns to the same Vocabulary list position. Book detail summarises
  Discarded words as a count linking to Vocabulary, never a word row. A
  Discarded word shows the state **Discarded** on Corpus Vocabulary, never In
  study.
- The Discarded list is never shown as empty when its read failed: the section
  says the items could not be loaded and to reload to try again, and the rest of
  the page stays usable.

## Marked known controls

Mark known (on Study cards, **Mark as known for recognition**), Unmark and
Undo are one learner-claim workflow (ADR 0206, ADR 0207, ADR 0213 §1;
[`study.md` § Marked known](../features/study.md#marked-known)):

- **Row and bulk actions.** In Corpus Vocabulary, a Not yet introduced, In
  study or Mature word row offers **Mark known**; a Marked known row offers
  **Unmark**; a Discarded row offers **Restore** and **Mark known** (which
  replaces the Discard). Study cards keep **Mark as known for recognition** in
  their current wording. The Vocabulary rows carry their controls in the last
  **Action** column with the accessible names above and the same routes. Each
  row in Corpus Vocabulary also has a `select-checkbox` checkbox for the
  current page's bulk **Mark known** (accessible name "Mark known for
  recognition") and **Unmark** form. That bar is served visible with its count
  hidden, so it works without JavaScript; with JavaScript it is hidden until a
  row is ticked, shows a polite `role="status"` count ("3 selected") and hides
  again at zero (moving focus to the results heading if focus was inside it).
  **Select all on this page** is revealed with JavaScript in the **Lemma**
  column heading with visually hidden text, and in the results line with
  visible text on compact screens; one is displayed at a time, both stay in
  step in the unchecked, indeterminate and checked states, and the bar, count
  and checkboxes refresh on load, after an htmx swap, on history restore and on
  `pageshow` (at most 25 rows; an Idiom row has no checkbox). Bulk Mark skips
  Discarded words and the notice says how many, and one Undo reverses exactly
  that batch. Vocabulary row and bulk forms bind to the Vocabulary list,
  reading a local in-language Vocabulary address with no fragment and
  validating 1 to 25 unique posted words against the current page and
  revision; a stale, off-page or foreign-batch submission writes nothing and
  explains why. Vocabulary marks, unmarks, restores and Undos accept the
  Vocabulary address and keep the list position.
- **Recognition only.** A Marked known word is held out of recognition Study;
  an active or eligible Production entry stays, including its Don't practise
  producing, Discard and Report controls, and Production progress, history and
  schedule are untouched by Mark and Unmark.
- **Notices and receipts.** A list page shows the action's notice
  ("Marked *Haus* (noun) known everywhere in German.", "Marked 3 words known",
  "1 Discarded word skipped", "No words to mark") and its batch **Undo** form
  beside it in a `known-mark-receipt`, never inside `Feedback`. The Discarded
  and Marked known page and Corpus Vocabulary render the receipt in every
  state, including Vocabulary withheld, 400, 404, 409 and failed pages, so Undo
  is never lost. Book detail has no word-list marks and shows only a plain
  `message` notice. A receipt only shows while its batch is
  undoable; an unknown, foreign or stale batch shows no notice, no Undo and no
  error. A Mark that skipped every checked Discarded word reports the count and
  creates no batch or Undo. After a Vocabulary row action the list returns to
  the same filters, page, loaded revision and row focus; a row still present
  takes focus, and a missing row shows the Vocabulary missing-row message with
  focus on the results heading.
- **Card Undo.** Marking known from a revealed Study card returns to Today with
  a `study-status` line "Marked *word* known." and an outline **Undo** form
  whose `back` is the Study page; it posts the batch Undo. The card's Undo is
  offered while no later Study action in the language followed.
- **Evidence.** The Study evidence page lists the language's remaining mark and
  unmark events newest first in a `ResponsiveTable` with Word, Part of speech,
  Event and When columns; each event reads "Marked known", "Unmarked" or
  "Marked known (was Discarded)" and Undo deletes the undone batch's events.

## Idiom card face

An Idiom's Study card uses one face (ADR 0137, the deck's idiom card, ADR 0067).
The sentence marks every matched word in bold, not one target; the words come
from the positions the material stored. The answer side swaps the target rows
for a definition list: the headword with an **idiom** label, the Meaning, and
the sentence translation with its aligned excerpts emphasised in the In-study
tint. The labels "Word" and "Translation" of a card's answer rows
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
| `AnnotatedBookRow` | Keep a Book's cover, title and author together with its Status pill, reading progress, coverage or evidence, and its row actions. | Preparing, Started, On hold, To Read, Read; a classical Book as an ordinary row with its Work title, Edition label and position (none for a whole Work); the per-Book Analysis update notice; per-Book preparation notes with their own recovery; long title/author; compact reflow | Reading |
| `ClassicalWorkPage` | Show one Work's Editions, each with its Opening, length, one Add and one I've read this, above a read-only contents list. | Owned or not owned; Work with or without constituent books; compact reflow | Classical Work page |
| `CatalogSourceSection` | Group Catalog results under the Classical catalog, with one filter bar above it; it uses the one `CatalogEntryCard`. | Classical section; paged; no match, nothing in this language, each beside the Calibre pointer; owned or unowned entry; generated cover; compact reflow | Catalog |

The patterns above compose mostly through typography, lists, definition lists,
actions, disclosures and cards with fine borders. They are not permission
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
**Add** and one **I've read this**, or an **In Reading**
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

Canonical surface: Classical Work page.

### `CatalogSourceSection`

**Answers:** Which sources offer something for my search in this language, and
what does each one hold?

The Catalog has one **filter bar** above the Classical catalog (Lesepult,
`doc/design/redesign/designs/Catalog.dc.html`): a search field, the language as
a segmented group of toggle buttons (**All languages**, **Ancient Greek**, **Latin**,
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
reading."; Add creates the Book as To Read and starts the same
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

[Book Covers](../features/book-covers.md) owns the cover behavior.

### `BookCoverMedia`

**Answers:** Is visual identity available for this Book without replacing its
bibliographic identity?

Use one fixed portrait frame that preserves the complete image: a 52px
thumbnail in Reading rows (36px on compact Activity cards), larger in the
Current reading hero and on Book detail, where it carries `--shadow-cover`.
Real images (`CoverImage`) use empty alternative text because the title is
adjacent, reserve their intrinsic size, and lazy-load. Where no image is
retained, the frame shows the **Title plate** (ADR 0130): the text's own title,
its Greek title when it has one, and its author, composed on a tinted surface,
with the pending, unavailable or no-cover state label. It is presentation only,
never stored or called a cover, and is hidden from the accessibility tree. A
cover beside a title link is `aria-hidden` and out of the tab order, so the
title is the one focus stop; cover content and actions are never hover-only.

### `GeneratedCover`

**Answers:** What does this text look like when it has no cover image?

A 2:3 cover drawn for a text without an image, in the Lesepult style
(`doc/design/redesign/designs/Components.dc.html`, "catalog, generated"): the
language ("GREEK", "LATIN"; tracked capitals), the text's **original title** in
Literata 600 with its `lang`, a short rule and the author in Literata italic, on
`--cover-greek` or `--cover-latin` with `--on-cover` text and `--shadow-cover`,
with a 3px/8px asymmetric radius for the spine. The English title is used when
the text has no distinct original title (ADR 0132). `newGeneratedCover` builds
it; the Catalog, the Classical Work page and Activity's cover thumbnails use
it.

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

The row's less common action (**Mark as previously read**) sits in the row
actions menu (see Row actions menu). Do not add
standalone analysis or acquisition controls or next-action recommendations;
a Book that needs action shows its one recovery action, and the same Book also
appears in Needs your attention. The coverage cell states concise current
evidence: analysis running, failed, unavailable or not yet analysed, or ready
coverage as "<Mature>% Mature · <In study>% in study" with the shares in
`--mature` and `--in-study-text`, and the gap to the next coverage band ("16
more words to reach 99%"). In study is the share in study but not yet Mature,
so the two figures never overlap. Coverage annotates evidence; it is never
readiness, recommendation or failure framing. When there is no evidence, show
no figure rather than `0%`. A Read Book may show its latest completion.
Failed-analysis and unavailable-content notes keep an adjacent, valid recovery
action whenever recovery is available.

A classical Book is an ordinary row. The identity carries the Work title, the
Edition label that tells two Editions of one Work apart, the Work position
("Book 1 of 9" for a leftover per-book Book; a whole Work has none), the Greek
title and Classical catalog provenance. A leftover Book on a withdrawn
definition stays an ordinary row. There is no Work-level
Analysis update offer: each Book carries the ordinary per-Book notice.

Rows form one native unordered list per section at every width, not an ARIA
grid. Keep cover, title, author, status, evidence and actions in document and
keyboard order, with long bibliographic text wrapping without truncation.

Reading's search is a native GET form (`role="search"`, "Search Reading",
placeholder "Title, author, or Greek title") whose field fills and can shrink
within its track; the submit button stays adjacent at wide widths. HTMX
replaces only `#library-results`, pushes the address and focuses the results
region; a failed request swaps in server-rendered recovery. The filter and the
**most readable** sort are links that keep their choice in the address.
Navigation stays links, mutations stay submit buttons, and consequential
actions keep their native `Confirmation`.

### Activity

`/activity` (`doc/design/redesign/designs/Activity.dc.html`,
`ActivityMobile.dc.html`) replaces the former Jobs table and analysis detail
page. It lists the learner's Books, grouped by Book, in three sections, each
headed by an uppercase label, Needs your attention and In progress with their
counts:

- **Needs your attention · N**: every Book whose state needs action
  (`domain.ClassifyBookState`; Retry, Dead end, Stopped, Maybe stuck), the same
  Books and count as the header pill. Unavailable Books never appear here. A
  card shows the cover, the linked title
  and author, the attention Status pill with the state phrase ("Failed · Analysis
  failed"), the sentence Reading explains, "Found <local time>" from the
  newest settled job, Step progress for a job running longer than usual, and
  the Book's main actions through `BookStateActions`, the partial Reading's
  attention rows use: the recovery (Retry, Restart, Start again), **How to push
  again** for a dead end only a new file fixes, and **Details**.
  A cancelled re-analysis over a published analysis (the Book stays readable)
  offers Start again alone.
  The recovery returns to Activity.
- **In progress · N**: every Book in the Wait group, and a readable Book with
  a live job. A card shows "Usually takes …" for its job kind, **Step
  progress**, its timeline, "You can leave this page. We'll show a notice when
  <Title> is ready to read.", **Start now** for a Book with no job, and **Cancel
  analysis** (the job's own `POST /jobs/{id}/cancel`) while an analysis runs.
- **Done**: every other Book with a job, newest first. A segmented
  control chooses **Last 7 days** (default) or **All** (`?done=all`); older
  Books are offered as "Show N older Books". A Book in Reading shows the green
  "Ready to read" chip and "ready since <local time>". An Unavailable Book
  shows its state note instead of "Ready to read".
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
Technical details. A failed device-file generation is its own entry,
"Couldn't make the device file", with the plain reason and a **Retry** form on
that entry; only the newest generation offers it. A device-file job is not one
of the three preparation steps and never changes a Done Book's "ready since",
which comes from its newest completed preparation job. **Technical details** is
a native `details` disclosure per Book holding the operational table (kind,
status, stage, code, attempt, created and finished in UTC) inside a labelled,
keyboard-focusable overflow region. Codes, stages and UTC appear nowhere else.
A blocked Classical catalog shows as its own attention card with its code
behind the same disclosure.

Compact screens (≤ 40rem) keep one column with 36 px covers, the timeline
under the title, and the card's actions as equal-width buttons side by side.

## Shared rules

### Server-rendered baseline

Every pattern must be complete and usable in the initial HTML response. HTMX may
refresh the activity pill and swap result regions, but retry and cancellation
remain ordinary forms. The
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

Status: **Implemented** for the Concordance one-line summary and expanded
context, sentence-study source text and morphology, the Study card (Today and
the reported state), the Reported words list and structural speaker
metadata. The Anki front is retired with the Anki export (ADR 0136). Promoted
from the human-reviewed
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
- Expanded context, sentence-study source text, the Study card (Today and the
  reported state) and the Reported words list show actual source lines,
  with hanging indentation for viewport soft wraps. No-break prose keeps its
  shipped layout. Do not show containing-group orientation, surrounding lines or
  line numbers.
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
- The Anki front is retired with the Anki export (ADR 0136). It formerly put
  frozen attribution on the front in a separate appended `Attribution` field
  and rendered `Text` with explicit per-source-line markup, escaping segments
  before adding markup; raw LF collapses in HTML. Old manifests have no
  attribution and never fetch it from newer evidence.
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
submission, explain the source switch and re-analysis, that the current
analysis becomes stale until the new one publishes, the number of confirmed
corrections and exclusions that will not apply, and that there is no way back.
Reuse the existing Activity status and retry patterns. No-change checks are quiet; original-unavailable and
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

- A full page has one `h1`, normally supplied by `PageHeader` or the page's own
  header (Reading's masthead, Book detail's title, the onboarding checklist).
- Breadcrumbs precede the page header and name the parent resource, not the
  current page.
- The page description explains the task or decision. It is not a second
  title, status message or implementation note.
- Page-header actions are limited to the highest-value next action. Secondary
  resource actions belong beside the resource they affect.
- On Book-led surfaces, title, author and relevant edition identity precede
  status, evidence and action. Figures never become a surrogate title.
- The Current reading hero leads with the cover, "Currently reading" with the
  Book's language label when the Started Books span two or more languages and
  "· read {relative time}" when it has a Last read, the title (Literata, an
  `h2` linking to Book detail) and "author · reading since <date>", then a
  status line only when the Book needs action, then the Comprehension bar,
  **Book details**, and the Reading position. It offers
  no lifecycle action: the Device starts and finishes Books.
- Every Book collection on Reading is unordered: sections list Books in
  neutral title order (To Read optionally by **most readable**), one ordinary
  entry per Book. Bands describe evidence, not intent, difficulty or a
  recommended order.
- A status pill or badge never replaces a heading, explanatory sentence,
  progress summary or error message.

### State and tone mapping

Tone communicates meaning consistently:

- **neutral** — known state, learner preference or conditional evidence without
  urgency or judgment;
- **information** — queued, running, preparing or other active work;
- **success** — a completed learner action, a ready Book or a done step, not a
  high coverage value;
- **warning** — degraded capability, taking longer than usual, or a state
  requiring review;
- **danger** — failed, discarded or destructive consequence.

Book states map to Status pill tones by Book state group (see `StatusPill`).
State text is always visible; colour is supplemental. Workflow code maps domain
states to these closed variants instead of constructing arbitrary class names.

### Focus and announcements

- The application shell begins with a visually hidden skip link targeting the
  focusable `main` landmark.
- `Feedback` errors use `role="alert"`, assertive announcement and
  `tabindex="-1"` so a workflow can move focus to the message when appropriate.
- Success and informational feedback use `role="status"` with polite
  announcement. Warnings use `role="note"`; warnings are not used for blocking
  errors.
- The ready notices region is one polite `role="status"` region; the activity
  pill and the Study due chip are not live regions.
- A responsive table's scroll container is keyboard-focusable, visibly
  focused and labelled by purpose.
- After an HTMX swap the enhanced result regions (Reading results, Corpus
  Vocabulary, Concordance results) move focus to their results heading or
  summary; components never steal focus after a full-page response.
- Book detail pages its Lookups, Highlights and Reading days in place. Paging
  one moves focus to its heading without scrolling and keeps the pager where
  it was on screen. Every list's links and forms carry the other lists' pages,
  so paging one never resets another.
- Animation, colour and spatial alignment never provide the only way to
  understand or operate a control.

### Responsive behavior

At the compact breakpoints:

- page-header content and actions stack in reading order;
- Book rows keep title and author beside the cover, then status, evidence and
  action;
- action groups stack, and paired actions become equal-width buttons, without
  reordering document order;
- tables either become one-line expandable rows (the Vocabulary list, the
  Devices documents) or keep a labelled region that owns its overflow;
- buttons remain native controls and may take the full width where the
  workflow requires it.

The page never scrolls horizontally.

## Pattern contracts

### Application shell

**Answers:** Where am I in the product, what are the primary destinations, and
how can I reach the main task quickly?

Partials: `ShellLayout` in `layout.templ` and `siteHeader` in
`site_header.templ`; design `Header.dc.html` and `HeaderDark.dc.html`. Use
native `header`, `nav` and `main` landmarks. The navigation label is `Primary
navigation`. The authenticated destinations are exactly Reading, Study, Corpus
and Catalog. Every page starts with a visually hidden skip link to the
focusable `main#main-content`. `ShellLayout` has three styles: the ordinary
page (site header, `main`, ready notices), the sign-in page (its own brand
panel and `main`, no site header) and the focus layout of the Study session
(its own header and `main`, no site header or tab bar).

The header is one top bar at every width, one shared partial on every page.
Its document and keyboard order is wordmark, four destinations, study
language (where the page shows it in the top bar; Corpus pages carry it beside
their page title instead, ADR 0213 §2), activity pill (only while Books are in
preparation or need attention), then account. Wide screens show that order on
one horizontal bar, with the study language, activity pill and account at the
trailing end. Below 768px the header is one row (wordmark, active study
language where present, activity pill as icon and count, account menu) and the
four destinations become the bottom tab bar (below); the document and keyboard
order stays the same, so it remains one navigation landmark. Long labels and
enlarged text reflow without clipping: the study language yields first, and at
enlarged text the header's tools wrap under the wordmark. The wordmark is the
Greek “Μουσεῖον” in Literata, with the
post-Attic pronunciation “/muˈsi.on/” as a smaller, lighter sub-mark. The link
is labelled “Mouseion”; the sub-mark is hidden from assistive technology and
dropped on compact screens. Do not add icon-only destinations,
counters or a second navigation system; the one exception is the Study due
chip. All four destinations share the same native-link treatment in `--muted`
text. The current destination is identified by `aria-current="page"` and a
quiet filled tab (`--fill` background, `--ink` text, weight 600), never the
primary-button blue or a button role. All shell controls are
keyboard-operable without JavaScript.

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
link, wordmark or back link, the four tabs, study language (where present in
the top bar), activity pill, account, then main. Main gets bottom padding for the tab bar's height plus the
inset, the ready notices sit just above it, and the root's
`scroll-padding-bottom` keeps a control scrolled into view by focus or a click
above it, so nothing is ever covered; only the page scrolls, never sideways.
The viewport meta sets `viewport-fit=cover`, so iOS draws the page under the
status bar, the home indicator, the notch and the rounded corners and reports
their insets. The four insets reach the layout through `--safe-top`,
`--safe-bottom`, `--safe-left` and `--safe-right`
(`env(safe-area-inset-*, 0px)`, defined on `:root`). The top inset pads the
header and the Study focus header; the bottom inset pads the tab bar, main,
the ready notices and the Study grade bar; the side insets reach every
horizontal gutter. Every gutter is `max(<its normal gutter>, var(--safe-*))`
(header, main, tab bar, ready notices, the Study focus header, session and
grade bar, the sign-in panels), so devices without insets are unchanged and
the content stays clear of the status bar, home indicator and notch. A new
full-width or fixed element must do the same. A test emulates an inset by
setting these properties. The tab bar stacks within the header (`z-index` 10),
so the ready notices, the account panel and dialogs sit above it. The Study session's focus layout has no
site header and therefore no tab bar.

A **sub-page** passes a `shellParent` to `ShellLayout` (Book, Activity, Devices
& sync); on compact screens its header shows a **back link** in place of the
wordmark: a chevron (`aria-hidden`) and the parent's name ("Reading"), named
"Back to Reading", a 44px target linking to the parent (the Book's Reading
search for its title; otherwise `shellParentReading`, Reading in the Last study
language). On wide screens the link is hidden and Book detail keeps its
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
`/{language}/study/reports`, absent without a study language); then an
**Appearance** group under a divider, a three-way segmented control of
**System**, **Light** and **Dark** (each a submit button in a CSRF `POST
/appearance` form, the current one `aria-pressed="true"`, 44px targets); then
**Log out**,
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
book(s) need(s) attention”, linking to `/activity` (below 768px; see the popover below). It polls only while Books
are also in preparation. The attention count comes from the same evidence read
Reading uses; on Reading and Activity the page's own read primes it, elsewhere
the header reads it once per page.

**Background activity popover.** From 768px the pill is the `<summary>` of a
native `<details class="activity-popover">`; its 420px panel
(`ActivityInline.dc.html`) is headed “Background activity” with a “See all”
link to `/activity`, then up to three groups of compact rows built from the
Activity page's own view (`newActivityView`), so states, steps and actions
agree: **Preparing** (cover, title, “Analysing text · step 2 of 3”, and a
percent and bar only when the job reports real progress), **Needs action**
(tinted, “Title couldn't be prepared” or the state phrase, the state message,
the non-destructive action from `bookStatePrimaryActions` and Details, which
lands on the Book's card on Activity) and **Ready**
(Books that became ready in the last 24 hours, newest first, at most three,
with their Europe/Berlin time). Below 768px the same pill is rendered as the
plain link to `/activity` and the popover is hidden by CSS, so both layouts
work without JavaScript. The page's shared close script handles Escape
(returning focus to the pill) and a click elsewhere. The poll replaces the
wrapper `#site-header-activity` (so its `hx-get` and hidden state follow) but
keeps the `<details>` with `hx-preserve`, and swaps the summary's pill and the
rows out of band by id, so an open popover stays open and focused across polls.
The popover is read only while the pill shows; Books or the whole view a page
already read prime it.

**Ready notice.** Every signed-in page with the site header ends with an empty
polite live region (`#book-ready-notices`, `role="status"`), fixed bottom left.
When the pill's poll finds a Book it named has left preparation and is now
ready to read (in Reading, neither preparing nor needing action), the response
appends a notice to the region out of band: a check icon, “<Title> is ready to
read · View”, the View link (named “View <Title>”) to the Book detail page, and an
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

**Study language picker** (`ActiveStudyLanguageSwitcher`). Per-language pages
(Today, Study reports and the Corpus pages) carry it; the Study overview, Book
detail, Activity, Devices & sync and the Catalog do not. Corpus pages
(Vocabulary, Concordance, Sentence study and Discarded and Marked known) carry
it once in their page header beside the page title, with the “Study language”
label visible, and not in the top bar; Today and Study reports keep it in the
top bar with the label visually hidden (ADR 0213 §2). It is a native `select`
in an ordinary GET form to `/study-language`, which redirects to the same kind
of page under the chosen language prefix (a deep page falls back to its
section's landing page). The select keeps a 44px target and is a pill.
JavaScript submits it on change; a no-script **Switch language** button
remains. Options
are named in English (German, Italian, Greek, Latin, Ancient Greek), the way
every list of study languages names them; the name comes from the standard
language library's English display name, with the code itself as the fallback
when the library has no name for it. No name carries a `lang` attribute. A
newly arrived language is marked “(new)” and a language with Study progress but
no Book “(no books)”. The selected option is the page's language, read from
the URL prefix, and rendering never writes a default.

### `PageHeader`

**Answers:** What page is this, what can I accomplish here, and what is the most
important next action?

Use one concise title, an optional task-oriented description, an optional
non-interactive status, and at most one primary action group. Status belongs
with page identity rather than in the action slot. Do not place long metadata,
warnings, progress, or multiple resource actions in the header. On Corpus
pages the study language selector is the action slot's one control, sitting on
the title row at the end and wrapping below when space is short (ADR 0213 §2).

### `Breadcrumb`

Use for a nested resource where returning to the parent preserves task context.
The link label names the destination. Do not use breadcrumbs as a duplicate of
primary navigation or as a generic browser-back control.

### `StatusBadge`

A Book's state uses `StatusPill`; `StatusBadge` is for other resources, today
a Device's or Calibre library's **Active** or **Revoked** on Devices & sync.
Labels are short, explicit words; the card around a badge names what it
qualifies. A badge is not interactive. Never encode state only through a shape
or colour.

Pair visible status words with a decorative shape hidden from assistive
technology: filled dot for current/ready, ring for neutral or in-progress, and
diamond for failure, in the status colour without a box or fill. Keep the
shape distinguishable in both themes and forced-colours mode; it supplements
rather than replaces the label.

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
the Vocabulary filter). The partial adds no live region: a result region that
announces itself (the Reading filter) wraps it in its own `role="status"`.

Where it is used: Reading (no Book in the language, no study language, a Needs
action filter with nothing in it), Study (no Book yet, done for today),
Activity (nothing running), Devices & sync (nothing connected, and each empty
documents tab), Catalog (a search with no match, and the Calibre pointer), Corpus (no
study languages, not available as study context, and Vocabulary filters that
match no word).

### `OnboardingChecklist`

The new-user page of Reading (`Onboarding.dc.html`): a welcome line with the
learner's username, "Let's set up your reading desk", three numbered steps and
the dark "How Mouseion works" note (the illustration bar of the artboard is not
drawn: its 38 % and 20 % would be invented figures).

- **Add your first book** is done when the learner has a Book in Reading in any
  language. Actions: Browse the Catalog (`/catalogs`), Connect Calibre
  (`/devices#connect-calibre`).
- **Connect your e-reader** (Optional) is done when the learner has a Device or
  a Calibre library. Actions: Connect e-reader (`/devices#connect-ereader`) and
  an outlined **Skip for now**, a CSRF-protected `POST /onboarding/ereader/skip`
  form that works without JavaScript and returns to Reading. A skip is stored
  per learner (`users.ereader_step_skipped_at`), permanent, and has no undo. A
  skipped step is tagged "Skipped", loses the Skip button, keeps its body copy
  and an outlined Connect e-reader button, and is never the step to take next;
  connecting a Device or a Calibre library still marks it "Connected".
- **Learn your first words** is done when the learner has Study progress in any
  language. It is locked ("After step 1", no action) until there is a Book, and
  then links to Study.

A done step shows a check and loses its action; the first step still to do is
marked `aria-current="step"` and has the primary button; a locked step is dimmed.
Every fact comes from stores the page already has (the Books in Reading,
Devices, Calibre libraries, Study progress languages), except the skip of the
e-reader step, which is stored on the learner. A failed read of one of them is
logged and leaves that step undone.

**Visibility rule.** The checklist stays visible until all three steps are
done (a skipped e-reader step counts as satisfied), or until the learner has started a Book, whichever comes first. A Book
counts as started when its Reading state is Started, On hold or Read (ADR 0153);
a To Read Book, prepared or not, does not. While it shows, it takes the place of
the page's masthead and empty state on `/reading`, and sits above the Book
list, which appears with the first Book: step 1 is then done, the Book's own
progress is in its row, and step 3 links to Study. The artboard's Preparing and
Ready variants are covered by this, without a separate progress bar in step 1.
"Skip for now" belongs to the e-reader step only, not to the whole checklist;
a learner who never skips still loses the checklist once they start a Book.

### `ActionGroup`

Group actions that affect the same resource or transition. The primary action
comes first in document order. Destructive or abandonment actions are visually
secondary and use `Confirmation` when the consequence is material.

### `ResponsiveTable`

Use only for genuinely tabular data whose rows share columns. Supply a unique,
task-oriented region label. Preserve headers and native row order. Do not replace
a table with visually aligned `div` elements at narrow widths.

### `Confirmation`

Use a native disclosure for consequential actions rather than an inline
`window.confirm`. The summary names the proposed action. The body explains what
changes, what remains and whether the action can be undone. The final button
uses explicit outcome language ("Confirm previously read", "Revoke access");
generic **Confirm** copy is insufficient. Use neutral confirmation for an
irreversible positive transition and danger for removal or revocation, whose
final button is red text, never a red fill.

For a previewed occurrence-lemma decision (Study remediation,
`lemma_decision_preview.templ`), show the selected sentence contexts and the
projected identity before applying it. Keep the preview read-only; the final
button names the specific decision and selected occurrences, and the server
rejects it if the relevant state has changed since the preview.

## Shipped pattern contracts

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
- Below the figures, on compact screens, **Book details** fills the full-width
  row (`ReadingMobile`).
- States: shown only when coverage is ready. Without coverage the partials
  render nothing (Degraded: no bar, no figures, never 0%); the hero instead
  shows "Updating" or "Unavailable" in place of the two figures, muted and
  italic, with "Coverage returns when the counts are ready."
- Replaces the retired `CoverageBar` and the hero's large serif coverage
  figures.

### `AlsoReadingCard` (Reading page)

**Answers:** Which other Books am I reading, and when did I last read each one?

Partial: `AlsoReadingCards` and `AlsoReadingCard` in
`internal/webapp/reading_cards.templ`, fed by `domain.FeatureReading`
(`internal/domain/reading_features.go`). Styles in
`internal/webapp/styles/my-books.css`; the 8px bar is the
`ComprehensionBarCompact` variant in `internal/webapp/comprehension_bar.templ`.
Reference: `design/reading-all-languages/mockups/reading-A6-6-books.html`.

- The block renders only when there are cards: no heading without cards. Its
  eyebrow is an h2 "Also reading · {n}" with the note "Most recently read · up
  to 3" opposite; cards are a 3-column grid that becomes one column on narrow
  screens. Card titles are h3.
- Each card carries a decorative cover (`alt=""`, link `aria-hidden`), the
  title and author with the Book's own `lang`, "read {relative time}" as a
  `<time datetime title>`, an 8px Comprehension bar (`role="img"`, the full
  "x% Mature, y% in study, z% not yet studied" name) with "x% Mature · y% in
  study", **Book details** on `--blue-tint`. All actions are at least 44px tall.
- States: no coverage draws no bar and no figures, never 0%; a Book without an
  author has no author line; a Book without a Last read in the last 14 days is
  never a card. Book details leaves the study language unchanged.

### Study today (Reading page, deliberately absent)

Reading leaves out the redesign artboards' **Study today** panel and its
"Today" aside on purpose: the Study overview is where the learner sees the
work left, and each language's Today stays its own page. Reading shows the
Current reading hero at the full width of the content column instead
(`Main.dc.html`, `ReadingMobile.dc.html` keep the panel; they are not edited).

### Reading time (Reading page, deliberately absent)

Reading leaves out the redesign artboards' **Reading time** panel on purpose:
Book detail is Reading time's home. (`Main.dc.html` keeps the panel; it is not
edited.)

### Recent lookups (Reading page, deliberately absent)

Reading leaves out the redesign artboards' **Recent lookups** panel on purpose:
the Current reading's Lookups live on Book detail's Lookups section, which is
where the panel's **All lookups** link already led, so Reading does not repeat
them.

### `StartedSummaryRow` (Reading page)

**Answers:** What else am I reading beyond the hero and the three cards?

Partial: `StartedSummaryRow` in `internal/webapp/reading_summary.templ`, fed by
`domain.FeatureReading`'s `Remaining` (`internal/domain/reading_features.go`).
Styles in `internal/webapp/styles/my-books.css`.
Reference: `design/reading-all-languages/mockups/reading-A6-6-books.html`.

- Renders only when a Started Book remains: no row when every Started Book is
  the hero or a card.
- One quiet row on `--subtle`, a 1px `--line` border and `--radius-lg`: up to
  three decorative 30 × 46 mini covers (`aria-hidden`; the titles carry the
  identity), then a bold lead "N more started books" (singular "1 more started
  book"), then the first two remaining titles in Last read order, each with the
  Book's own `lang` and "read {relative time}" as a `<time datetime title>`.
- **Show in Your books** is a 44px link to the Started section with no filter,
  built from `readingPath()` and `#reading-started`, so it follows the one
  Reading address. It wraps under the text on narrow screens.
- States: a Book read more than 14 days ago is in the row, never a card; "N"
  counts every remaining Started Book, including those the list splits under
  Not read recently.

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

An Unavailable Book gets no attention pill: it is never an attention row, and
its Reading row keeps its Reading-status pill.

A Reading row's pill names its Reading status: Started is blue, Read green,
To Read and On hold neutral. On hold is always "On hold", never "Paused". A
Preparing row's pill names its Wait state instead, in blue: "Queued",
"Analysing text" or "Waiting to start". An attention row leads with its
group's short pill: "Failed" (red, amber for a failed re-analysis), "Taking
long" (amber), "New file" or "Blocked" (neutral), "Stopped" (neutral).
Degraded states (cover or coverage unavailable) get no pill.

### `BookLanguageLabel` (Reading)

**Answers:** Which language is this Book in, when I am reading in several?

Partial: `BookLanguageLabel(language)` in `internal/webapp/language_label.templ`.
The `StatusPill` box without its dot: `--fill` on `--text-2`, 13px semibold,
`--radius-pill`, 3px 10px padding. The language is named in English
(`englishLanguageName`), so the label carries no `lang`; the title and author
beside it keep the Book's own.

- Reading labels the hero, each Also reading card and each "Your books" row
  only when the Started Books span two or more languages (ADR 0155 §5); with
  one language no label renders anywhere.
- The hero and cards show the pill; a row adds "· {language}" to its meta line
  before "read {relative time}".
  Each label carries `data-book-language` with the code, never a `lang`.
- Styles in `internal/webapp/styles/building-blocks.css`; the hero's spacing
  for the pill is in `internal/webapp/styles/reading.css`, and the row's meta
  line is `.library-book__meta` in `internal/webapp/styles/my-books.css`. In
  forced-colors mode the pill gets the `StatusPill` border.

### Needs your attention, Unavailable and Updates notices and the reading filters

**Answers:** Which Books must I act on, which Books cannot be prepared, and what
can I filter to?

Partials in `internal/webapp/my_books.templ`: `MyBooksAttention` is one card
listing each Book that needs action as a row of pill, title · state, sentence
and actions (the primary filled for a failure, outlined for Stopped and a
failed update; Details as a quiet text button), with a summary such
as “1 to retry · 1 needs a new file · 1 stopped” and “Show only these”.
`MyBooksUnavailableNotice` is one calm line on `--blue-tint` naming each
Unavailable Book and why it cannot be prepared, with “Review books”; it follows
the language filter. `MyBooksUpdatesNotice` is one calm line on `--blue-tint`
naming each update and “Review updates”. `MyBooksLanguageFilter` and
`MyBooksFilter` are two segmented controls, the language filter (All and every
language with a Book, with counts over every Book of that language on Reading)
beside the status filter (All, Needs action and Preparing): links with
`aria-current="page"` on the chosen one, 44px tall (the artboard's 36px grows
to the touch target), on `--fill` with the chosen segment raised on `--surface`.
The language filter is one strip until six languages make it wrapping chips.
Reference: `designs/ReadingAttention.dc.html`.

### Book detail (Lesepult)

**Answers:** Where am I in this Book, how much of it can I read, where was it
hard, which of its words do I know, and is its analysis in order?

Templates: `internal/webapp/book_detail.templ` (title page, key figures, What
you've read, Analysis, Words summary), `book_lookups.templ`,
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
  any other Book. There is no Open book action and no primary action.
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
  position is anchored to, the old-copy Device quiet notice and the unplaced
  Read spans line. The old-copy notice sits above the Read spans line: one line
  per Device reading an older copy ("<Device> is reading an older copy of this
  Book. Its reading since <date> isn't counting (<N> reading stretches).", with
  "1 reading stretch" singular and no parenthesis for 0), then one shared
  instruction line with the link to how to replace a book
  (`/devices#preparing-epubs`). Long unbroken Device names wrap at 320px
  without horizontal scrolling, and a failed read shows its alert in place
  while the rest of the card serves.
- **Quote cards.** A Lookup card puts the word (Literata 21px, linked to its
  Concordance when resolved) and "<Device> · <local date>" beside the passage
  in Literata with the looked-up text in a `<mark>` on `--in-study-tint`; a
  Highlight card is the passage, its note, chapter, Device and date. On compact
  screens the word sits above the passage.
- **Words in this book summary.** "N lemmas" (the sum of the five Study-state
  counts) and one entry for Not yet introduced, In study, Mature, Marked known
  and Discarded in that order, each "<State label>, N words" ("1 word");
  positive counts link to Vocabulary with `book` and `state`, zero counts are
  plain text. Below, "Most frequent, not yet introduced" lists up to ten Not yet
  introduced rows in Vocabulary order, each a learner-facing lemma (citation
  headword for an imported classical identity), a part-of-speech chip and "N×
  in this book", linked to Concordance with a Vocabulary origin (this Book,
  Not yet introduced, page 1, row, evidence revision). **Browse all words**
  opens Vocabulary with the Book selected; **Coming up** adds `upcoming=1` and
  appears only for a Started Book with a current completed analysis. There is
  no table, filter, checkbox, row action or reading mark. No completed analysis
  shows the present message with no counts or links; counts updating or
  unavailable show their message with **Refresh status** and **Browse all
  words**; an analyzed Book with no words says "This Book has no words to
  list."; no Not yet introduced words replaces the preview with "No words left
  to introduce in this Book." while counts and links stay; a failed or timed-out
  read says "Words could not be loaded" with **Try again** to the Book page and
  the page still returns 200. A Book without a language shows no card. Below
  768px the preview rows wrap without horizontal page scrolling, and all links
  work without JavaScript.
- **Side column.** Reading time (short local dates with bars against the
  longest day on the page, "A day starts at 5:00 Berlin time"), Linked
  documents (digest shortened to its first and last eight characters, Device,
  how linked, last push; Unlink on links made by the learner), and Analysis
  (the evidence sentence with a dot: red when the Book needs action, blue while
  a job runs, green once analysed; recovery, updates, the quiet device-file
  notices and the CoNLL-U download; codes and UTC times only behind
  **Technical details**). On compact screens the side column follows
  the main column: Reading time stays in view, and Linked documents and
  Analysis sit behind one native disclosure, **Linked documents & analysis**
  (the last item on the page; it works without JavaScript), which opens on
  load when the Book needs action so the recovery button shows without a tap.
  Wide screens show all three cards with no summary. A failed device-file generation shows a quiet notice,
  "Couldn't make the device file." with its plain reason and **Retry**; stable
  codes stay behind Technical details. After a generated file replaced an
  earlier one, a quiet notice says "Your Device will offer to replace this
  Book's file. What you already read from the old file stays with the Book."
  Neither notice otherwise appears. The old-copy Device notice in What you've
  read uses the same quiet notice treatment: muted text above the Read spans
  line, the replace-book guide link as a quiet action with a 44px target, and
  an in-place alert with the reload instruction when its read fails.

### Study overview (Lesepult)

**Answers:** How many cards are left in each language today, and how do I
continue one or open its details?

Templates: `internal/webapp/study_overview.templ` (`StudyOverviewPage`,
`studyOverviewItem`, `studyOverviewHeroCard`), helpers in
`study_overview.go`, styles in `internal/webapp/styles/study.css`
(`study-overview__*`, `study-hero*`). Design:
`doc/design/redesign/designs/Study.dc.html` and `StudyMobile.dc.html`; the
empty states are `EmptyStates.dc.html`. The card flow is the Study session.

- **Header.** "Study" and "Your languages and what's due in each today."
- **Completion message.** When the query names an allowlisted activity
  (`today`, `reports`) and a served row's language, one inline
  status paragraph says "<Label>: today's study is complete." or "<Label>: no
  reported words left."; raw query text is never reflected (ADR 0195 §1).
- **Language card.** One `<li class="study-overview__row">` per language in
  the automatic order (ADR 0195 §4) on `--surface` with a `--line` border and
  20px radius: a two-letter badge ("De") and the language name as an `h2`
  (Literata 26px), its Study status label ("Study status: Maintaining" or
  "Study status: Paused") only when not Acquiring, today's cards left from its
  incomplete daily-plan entries ("N cards left", "1 card left", "Done" with a
  check in `--mature`, or "Cards unavailable" when the count cannot be read),
  **Continue**, an outline link to that language's Today named "Continue
  German", and the card's controls: a **Marked known words** link with its
  count (named "Marked known words in German, 2" or "…, none") to the
  language's Discarded and Marked known page's Marked known section
  (`/de/corpus/held#study-known-marks-heading`), and a quiet **Details** link to its
  Study details page. A served row carries no new-word or batch figures, no
  Reported words, Discarded words or Study evidence link, and no Study status
  control.
- **Unserved language.** A language Study does not serve comes last, after the
  Paused group, with its name, "Study not available yet", and the **Discarded
  words** link (named "Discarded words in German, none" or "…, 3 items") to
  that language's Discarded and Marked known page's Discarded section
  (`/de/corpus/held#study-discards-heading`) beside the **Marked known words** link;
  it has no cards figure, Continue or Details link. The Discarded link counts
  Study items, so an Idiom is not called a word, and says "unavailable" when
  the count could not be read.
- **Paused group.** Paused languages sit after the other served languages in
  a collapsed native `<details>` group whose summary says "N paused"; each row
  inside keeps its cards count, status label, Continue, Marked known link and
  Details. The Study tab's due chip leaves them out.
- **Done note.** When no served language has cards left (a Paused language's
  cards count) and none is unreadable, `EmptyState` "You're done for today"
  says "No reviews are due. Your next ones start with the next Study day, at
  5:00." (the hour is `domain.StudyDayStartHour`) with an outline **Back to
  reading** link. It sits above the cards, which stay.
- **No languages.** `EmptyState` "Nothing to study yet" ("Study picks words
  from the books you read. Add a book first, then come back here.") with a
  primary **Browse the Catalog** link. A dashed note below the list links to
  the Catalog to study another language.
- **Compact focus card.** Below 48rem the page opens with the one focus card
  (the dark hero from `StudyMobile.dc.html`) above the language cards: the
  first served language with cards left in the overview's automatic order,
  including a Paused language when no non-Paused language has cards left, named
  as a small uppercase label on `--focus`. It shows its cards left ("N" with
  "card left" or "cards left") or "Cards done" with a check in
  `--on-focus-mature`, and a **Continue** link to that language's Today named
  "Continue". "Reading: <book>" follows when the learner's Current reading is
  in that language. Its action border and focus ring use `--on-focus-muted`
  and `--on-focus`: the focus-card palette is limited to the `--on-focus*`
  tokens, and `--ink-blue` is only 2.1:1 on the light `--focus` surface, so
  the usual ring would not be visible.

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
  (`article.device-card`): icon, name (`h3`), kind, a `StatusBadge` (Active, or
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
  titles, the remedy and a picker for Several matches; Unlink for Linked. Link,
  Dismiss and Unlink return to the tab they were taken from with their notice or
  refusal, even when the tab is now empty ([`devices.md`](../features/devices.md)).
- **Compact layout.** Tabs become pills that scroll sideways. A row is one line
  with a 44px chevron (`details[data-doc-toggle]`); its actions open below, and a
  tap on the row outside its controls toggles it (`static/devices.js`, also
  working without JavaScript through the chevron).
- **Set up.** Four numbered cards: **KOReader plugin** (anchor
  `#koreader-plugin`), **Reading feed (OPDS)** (`#reading-feed`, with the feed
  address in a read-only field and Copy), **Calibre plugin**
  (`#calibre-plugin`, which other pages link to) and **Preparing EPUBs**
  (`#preparing-epubs`, marking where a book's main text begins in EPUB 3
  books).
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
still opens and closes natively. A destructive item in a menu is a red text
button (`.button--danger-text`), never a red fill;
consequential items such as **Mark as previously read** keep their
`Confirmation`.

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

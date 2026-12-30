# Information architecture

Status: **Canonical shipped route and navigation contract.** It follows the
Lesepult redesign ([`redesign/`](redesign/README.md)) as implemented, and these
decisions: the study language is carried by the address
([ADR 0131](../adr/0131-the-url-carries-the-study-language.md)); Study is the
only vocabulary workflow, Vocabulary is the full word list, and Book detail
summarises its words ([ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md),
[ADR 0208](../adr/0208-corpus-opens-on-a-vocabulary-view-across-books.md));
OPDS catalog connections are retired and a learner's own books arrive by
Calibre push ([ADR 0147](../adr/0147-retire-opds-catalog-connections.md),
[ADR 0144](../adr/0144-push-from-calibre-and-serve-a-reading-feed.md)); a
Reading position comes only from Devices
([ADR 0151](../adr/0151-a-reading-position-comes-only-from-devices.md)); and
the reading state is a projection of learner assertions and Device facts
([ADR 0153](../adr/0153-book-reading-state-is-a-projection.md)). ADRs continue
to own persistence and historical decision details.

Mouseion is organized around literature the learner reads. It foregrounds
Books, their reading state and the learner's vocabulary in their own sentences,
rather than backend jobs, preparation mechanics or a generic dashboard.

## Learner goals

1. keep the Books they chose, per study language, and see how much of each they
   can read;
2. read on a Device (KOReader) and have Mouseion follow the reading: the
   Current reading, Reading position, Reading time, Lookups and Highlights;
3. study the words of their reading in Study;
4. explore the language of their Books in Corpus (Vocabulary, Concordance and
   Sentence study);
5. add texts from the Classical catalog, or push their own from Calibre;
6. connect Devices and Calibre libraries, and see what Mouseion is doing in
   the background.

The recurring rhythm is:

```text
Calibre push / Catalog Add -> To Read -> read on a Device -> Started -> Read
                       Study the words of every Book in Reading
```

Adding a Book expresses reading intent and prepares it once (acquisition, then
analysis). Starting, putting aside and finishing a Book happen on the Device;
Mouseion shows the result and offers no Start, Switch, End or Finish action.
None of this changes Study; reading signals from a Device may order its new
words (ADR 0156).

## Primary navigation

The authenticated shell (`siteHeader`, `internal/webapp/site_header.templ`)
exposes exactly four destinations, in this order:

- **Reading** (`/reading`) — the learner's chosen Books across every study
  language: the one Current reading hero, Needs your attention, Updates, and the
  Books grouped as Preparing, Started, On hold, To Read and Read, with a
  language filter on Your books;
- **Study** (`/study`) — the Study overview across languages; each language's
  Today is `/{language}/study`. The tab carries the due chip and is current on
  the overview, on Today, and on Study reports and remediation pages;
- **Corpus** (`/{language}/corpus`, which opens **Vocabulary** and keeps old
  `?term=` links on **Concordance**) — the language's **Vocabulary**
  (`/{language}/corpus/vocabulary`) and **Concordance**
  (`/{language}/corpus/concordance`) views, Sentence study, and the
  **Discarded and Marked known** page (`/{language}/corpus/held`);
- **Catalog** (`/catalogs`) — the built-in, read-only Classical catalog.

After the destinations come, in document and keyboard order, the **study
language** picker (only on per-language pages; Corpus pages carry it beside
their page title instead, ADR 0213 §2), the **activity pill** (only while Books
are in preparation or need attention) and the **account menu**.
The account menu holds **Devices & sync** (`/devices`), **Activity**
(`/activity`), **Reported words** (`/{language}/study/reports` for the page's
language, else the Last study language; absent without one), the **Appearance**
choice (System / Light / Dark, `POST /appearance`) and **Log out**.
There is no Dashboard, Explore, Settings or fifth destination and no hamburger
menu.

The wordmark links to `/`, which permanently redirects to `/reading`.

### Mobile navigation

Below 768px the four destinations leave the header for a **bottom tab bar**:
the same links in the same order, with an icon above each label, in the same
`nav` landmark. The header keeps the wordmark, the study-language picker where
the page has one in the top bar (Corpus pages keep it in their page header),
the activity pill (icon and count) and the account menu.

Book detail, Activity and Devices & sync are **sub-pages**: on compact screens
their header leads with a back link in place of the wordmark, "Back to Reading"
(for a Book, its Reading search for its title; otherwise Reading in the Last
study language). The tab bar stays on sub-pages: Book detail marks Reading as
current; Activity and Devices & sync mark no destination. Deeper pages within a
section (Study reports, a Classical Work, Sentence study) keep the wordmark and
their own breadcrumb or return links.

The **Study session** (Today while a card, the card just reported or a Production
card shows) uses a focus layout with neither header nor tab
bar; **End session** returns to the Study overview. **Sign in** has no site
header.

## Principal learner-facing model

### Reading

**Reading** is one page at `/reading`, across every study language. Its retired
per-language addresses redirect there permanently, the language prefix becoming
the `?language=` filter. It opens with the **Current reading** hero (cover,
title, author and "reading since", the Comprehension bar and figures, Book
details and the Reading position). The hero is the Started Book
with the latest qualifying Reading day in its current run (the one read
most recently, ADR 0162), across all
languages; while no Started Book qualifies, the most recently read Started Book
stands in, shown the same way and dated from its run's first Reading day; and
while none has been read on a Device, the most recently reported Started Book
stands in, dated from its run-starting report. A Started Book always gives
Reading a Current reading; without one the hero shows its empty state, whose
copy does not mention five minutes. Then:

- **Needs your attention**: every Book whose Book state group needs action
  (Retry, Dead end, Stopped, Maybe stuck), each with its one main action;
- an **Unavailable** notice naming every Unavailable Book in the active
  language and why it cannot be prepared, and an **Updates** notice when
  Analysis or source updates are available;
- **Your books**: a language filter (All, then one option per language with a
  Book), a segmented status filter (All, Needs action, Preparing), a search over
  title, author and Greek title, the optional **most readable** sort for To
  Read, and the sections **Preparing**, **Started**, **On hold**, **To Read**
  and **Read**, each a card headed "<Section> · <count>".

Each Book appears in exactly one place within Your books: a Book that needs
action is listed only under Needs your attention, never in a section. An
Unavailable Book is not Needs action: it stays in its section and is named in
the Unavailable notice. A Book
featured in the hero, the Also reading cards or the started summary row still
stays in Your books, so it can be opened there as well. A row shows the cover,
title and author, a Status pill, how far the Book is read, coverage ("<Mature>%
Mature · <In study>% in study") or its evidence note, and a row actions menu
(Mark as previously read). Coverage labels evidence; it
never ranks Books or points to a next Book.

A learner who has not started a Book and has not finished the three setup
steps sees the **onboarding checklist** (add a book, connect an e-reader, learn
first words; the optional e-reader step can be skipped for now, permanently) in place of the page heading. With no Book matching the search or
the language filter, an empty state leads to the Catalog.

### Book detail

**Book detail** (`/books/{id}`) is the page for one Book in Reading, under the
Book's own study language. It shows the title page (Status pill, language,
provenance, KOReader hint), the key-figure strip, What you've read,
Lookups, the **Words in this book** summary, Highlights, and a side column
with Reading time, Linked documents and Analysis (recovery, updates, CoNLL-U
download, Technical details). The summary shows the Book's word counts by
Study state, the ten most frequent Not yet introduced words and links into
Vocabulary with the Book selected; it makes no edits. Old addresses that
filtered the retired Book word list redirect to Vocabulary, and old Concordance
or Sentence study links that carried the retired Book origin open normally
without a return link to a word list. It is the only per-Book
page; there is no separate analysis result page.

### Study

The **Study overview** (`/study`) lists each study language as a card in its
automatic order (ADR 0195 §4): each served card shows the language, its status
label only when not Acquiring, today's cards left from its daily plan, Done
when the plan has held an entry and has none left, or Nothing yet when the plan
has never held an entry, **Continue** to its Today, **Details** to its Study
details page. A
Paused language sits in
the collapsed Paused group after the other served languages; a language Study
does not serve comes last with "Study not available yet" and its Discarded
words link to the Discarded and Marked known page. A finishing activity lands on the overview with
its completion message. **Today** (`/{language}/study`) holds the Study
session and the Study status lines; a finished Today redirects silently to the
overview unless an Undo receipt remains actionable. **Study details**
(`/{language}/study/details`) holds the language's Study status control, New
words a day, Reported words, Discarded words, Study evidence and what Study is
preparing and what has left it. **Reported
words** (`/{language}/study/reports`) lists words held by Wrong-word reports.
Every retired Checklist, Most-common, Coming-up, Priming and Screening page and
form address redirects to the language's Study page and records nothing (ADR
0197 §5).
**Study evidence** (`/{language}/study/evidence`) shows Lookups
per 100 Encounters by the word's Study state when the learner met it.

### Corpus

The **Corpus** is the language as a whole: the analyzed Books in Reading in
that study language. It keeps its name and has two peer views under one
heading, switched by two links (**Vocabulary**, **Concordance**) with
`aria-current="page"` on the current one. Vocabulary, Concordance, Sentence
study and Discarded and Marked known each show the study language selector once
beside the page title with its “Study language” label visible, and not in the
top bar (ADR 0213 §2). **Vocabulary**
(`/{language}/corpus/vocabulary`) lists every word evidenced in the language's
Books, 25 to a page, with Lemma, Part of speech, Occurrences, Books, Study
state and Action columns, ordered by **Most frequent** (the default `occurrences` order),
**In most Books** or **A–Z**, and offers **Coming up** (which replaces the sort
while it is on, keeping the chosen sort dormant so turning it off restores it)
when one Started Book with a current completed analysis is selected. Each row opens its word in Concordance carrying the
Vocabulary origin (Books, filters, sort, page, row and revision); **Back to
Vocabulary** returns to the same list and focuses the row, explaining a missing
row and asking to **Refresh words** when the evidence changed. A retired Book
word-list origin (`from_book`) has no origin: its Concordance or Sentence study
address opens normally without a return link to a word list, no link or form
repeats its origin parameters, and Sentence study returns to the same
Concordance lookup and page with every origin parameter stripped. Below its view
switch, Vocabulary links to the **Discarded and Marked known** page's Discarded
section (`/{language}/corpus/held#study-discards-heading`) in every view state. **Concordance** (`/{language}/corpus/concordance`) is the search
card, lemma card with Forms found, and hits. The base address
`/{language}/corpus` redirects with `303`: to Concordance, keeping its query,
when the query has a `term` parameter; otherwise to Vocabulary with its query
dropped. **Sentence study** (`/{language}/corpus/concordance/sentence`)
studies one sentence's grammar and returns to the result or Highlight it came
from. The **Discarded and Marked known** page (`/{language}/corpus/held`) holds
the language's complete **Discarded** items with Restore and **Marked known
words** with Unmark and bulk Unmark, including Idioms and words no longer in
any Book, and returns to Corpus. It is reached from Vocabulary and Study, and
those lists are no longer on Concordance. Corpus, Vocabulary and held items land
on Vocabulary when the language changes; Concordance and Sentence study land on
Concordance, and the query is dropped.

### Catalog

**Catalog** (`/catalogs`) shows the Classical catalog: one filter bar (search,
language as All languages / Ancient Greek / Latin, Search), a paged card grid (12 a
page, title then author) with generated covers, and a Work page per Work. Each
card offers **Add** and **I've read this**, or **In Reading** once owned. The
Language filter is the Catalog's only language control; the shell picker is not
shown. When nothing is listed the Catalog points to Calibre library settings on
`/devices`. The Catalog never shows a Book's reading state, analysis or
preparation.

### Supporting pages

- **Activity** (`/activity`) shows the background work behind each Book,
  grouped by Book under **Needs your attention**, **In progress** and
  **Done**, with Step progress, a timeline, the same actions as Reading, and a
  **Technical details** disclosure for kinds, codes and UTC times. When a Book
  becomes ready while a page is open, a **ready notice** appears bottom left.
- **Devices & sync** (`/devices`) lists Devices and Calibre libraries, the
  documents e-readers reported (Not linked, Several matches, Linked), and the
  setup guides for the KOReader plugin, the Reading feed, the Calibre plugin
  and Preparing EPUBs. A new credential is shown once in a dialog.
- **Sign in** (`/login`) is a split layout with the brand panel; on a fresh
  installation the same page creates the first learner account.

## Supporting product objects

These objects matter but do not define navigation:

- **Book** — the owner-scoped bibliographic identity at the centre of Reading,
  reading state, analysis and Study (ADR 0035). It may exist before its content
  is acquired.
- **Source snapshot** — immutable acquired EPUB content and extracted units;
  provenance rather than a destination.
- **Analysis run** and **current analysis** — one current analysis per Book
  ([ADR 0040](../adr/0040-one-current-analysis-per-book.md)); runs and their
  queue state are operational facts shown on Activity and in Book detail's
  Technical details.
- **Book preparation** — the durable work (Classical preparation, or EPUB
  acquisition then analysis) that makes a Book readable; Activity shows it.
- **Device**, **Calibre library**, **Document link** — the sources of reading
  facts and pushed Books, managed on Devices & sync.
- **Reading feed** — the OPDS feed (`/opds`) a Device syncs to receive the
  Books in Reading that have a Library file. It is served outside the web
  session with Device credentials and has no page of its own.
- **Study language** — a distinct normalized language of the learner's
  chosen-language Books, or a language with Study progress; derived, never
  configured.
- **Active study language** — the language named by the address of the
  per-language page in view. The **Last study language** is the one most
  recently viewed (or the language of a Book just opened); it only resolves
  addresses and links without a language.

## Route and screen hierarchy

```text
Sign in (/login; POST /login, POST /onboarding for the first account)

Reading (/reading; /{language}/reading redirects)
    Current reading hero
    Needs your attention, Updates notice
    filter, search, sort; Preparing, Started, On hold, To Read, Read
    onboarding checklist for a new learner
    Book detail (/books/{id})
        Lookups (?lookups=n), Highlights (?highlights=n), Reading days
        (?reading_days=n)
        Words summary; old word-list addresses redirect to Vocabulary
        with book=<id> (q, state, upcoming passed on; page, rev, row dropped)
        CoNLL-U download (/books/{id}/analysis.conllu)

Study (/study)
    Today and the Study session (/{language}/study)
    Reported words (/{language}/study/reports)
        remediation (/study/reports/{id}/remediation)
    Study evidence (/{language}/study/evidence)

Corpus (/{language}/corpus)
    Vocabulary (/{language}/corpus/vocabulary)
    Concordance (/{language}/corpus/concordance)
    Sentence study (/{language}/corpus/concordance/sentence)
    Discarded and Marked known (/{language}/corpus/held)
        Discarded items with Restore
        Marked known words with Unmark

Catalog (/catalogs)
    Classical Work page (/catalogs/classical/works/{work-key})
    In Reading (/catalogs/books/{book-id}/in-my-books and
        /catalogs/classical/books/{book-id}/in-my-books)

Account menu
    Devices & sync (/devices)
    Activity (/activity)
    Reported words
    Log out (POST /logout)
```

Mutation, fragment and download endpoints support a parent screen; they are
not destinations. The activity pill polls `/shell/activity`; the study-language
picker submits to `/study-language`, which redirects to the chosen page.

### Per-language addresses

Today, Study reports, Study evidence and the Corpus pages live under a
language prefix (`/de/study`, `/de/study/evidence`, `/de/corpus`,
`/de/corpus/held`). Their
unprefixed forms redirect to the prefixed form in the query's valid
`?language=`, else the Last study language. The retired `/vocabulary` address,
prefixed or not, follows the same `term` rule as `/{language}/corpus` directly
to its final address in one hop. Reading is one page at `/reading`;
its former per-language addresses are compatibility redirects whose prefix
becomes the language filter. The unprefixed `/study` is the Study overview, not
a redirect. Book detail, Activity, Devices & sync, the Catalog and Reading are
not per-language pages and show no picker.

The picker is a native `select` in a GET form. It lists the study languages by
English name, marks a language with Study progress but no Book "(no books)" and a
newly arrived one "(new)", and opens the same kind of page in the chosen
language (a deep page falls back to its section's landing page), always
dropping the query. Corpus, Vocabulary and the held-items page land on
Vocabulary in the new language; Concordance and Sentence study land on
Concordance. Corpus pages show it beside the page title with the “Study
language” label visible; other per-language pages keep it in the top bar with
the label visually hidden (ADR 0213 §2). It never switches language by itself.

### Compatibility redirects

Most redirects below are `303 See Other`. The retired Reading addresses, the
retired Classical pages and `/` are `301 Moved Permanently`, because their
targets never move back. `/` redirects to `/reading`.
`/{language}/corpus` redirects `303` to `/{language}/corpus/concordance`,
keeping its query, when the query has a `term` parameter; otherwise it redirects
to `/{language}/corpus/vocabulary` without its query.

| Former address | Now |
| --- | --- |
| `/{language}/reading` | `/reading?language={language}`, keeping the rest of the query (`301`) |
| `/library`, `/{language}/library` (My Books) | `/reading` (with the language filter when prefixed; `301`) |
| `/reading/switch`, `/{language}/reading/switch` | `/reading` |
| `/{language}/reading?reading={book-id}` | That Book's detail page, passing only `q` |
| `/books/{id}` with any of `q`, `state`, `upcoming`, `page`, `rev`, `row` | `/{language}/corpus/vocabulary` with `book={id}`, cloning every `q`, `state` and `upcoming` value as received and dropping the rest (`303`); a Book without a language keeps its page and shows no words summary |
| `/vocabulary` (and prefixed) | The final address of `/{language}/corpus`, in one hop with the same `term` rule |
| `/vocabulary/concordance`, `/vocabulary/concordance/sentence` (and prefixed) | The matching Concordance or Sentence study page |
| `/jobs`, `/jobs/{id}`, `/jobs/{id}/status` | Activity; a job's Book card (`/activity?done=all#activity-book-<id>`); an htmx poll gets `HX-Redirect` |
| `/books/{id}/analyses/{run-id}` | The Book's Reading anchor for a current To Read Book, otherwise 404 |
| `/catalogs/classical`, `/catalogs/classical/authors/{author}` | `/catalogs?language=grc` (`301`) |
| `/catalogs/sources`, `/connections` | `/devices#calibre-plugin` |
| `/settings` | `/reading` |
| `/` | `/reading` (`301`) |

The retired Checklist, Most-common, Coming-up, Priming and Screening page and
form addresses redirect to the language's Study page, recording nothing (ADR
0197 §5). Retired pages without a redirect (the Journey, Known vocabulary, deck
preparation and Custom deck routes) return 404.

### Outside the web session

Device and plugin protocols are served beside the web handler and take their
own credentials, never the session cookie: the Reading feed (`/opds`),
KOReader progress sync (`/kosync`), the KOReader plugin API (`/koreader/v1`)
and the Calibre push API (`/calibre/v1`). Static assets are under `/static/`.

## Information hierarchy

Reading answers, in order:

1. Which Book am I reading now, and how much of it can I read?
2. Which Books need me to act?
3. Which Books do I have, and where is each in my reading?

Book detail answers: where am I in this Book, how much is read and understood,
where was it hard, which of its words do I know, and is its analysis in order?

Activity answers: what is Mouseion doing for each Book, what needs me, and what
finished? Operational identifiers, attempts and UTC times stay behind
Technical details and never displace a Book's title, author or next action.

## Analysis continuity

A Book's analysis is presented in three places, each with one job: Reading
shows its state group, sentence and one main action; Book detail's Analysis
card shows the evidence sentence, recovery, Analysis and Source structure
updates and the CoNLL-U download; Activity shows the background work, its
timeline and its Technical details. All three use the same actions through the
same routes. The run-specific route `/books/{book-id}/analyses/{run-id}` is
only a compatibility redirect to the Book's Reading anchor for a current To
Read Book and returns 404 otherwise; there is no analysis result page.

## Active study language and study languages

Study languages are derived from the learner's active chosen-language Books
plus languages with Study progress; there is no Settings page. The active study
language is the one in the address; the Last study language is remembered only
to resolve unprefixed addresses and navigation links. It is set when a
per-language page renders (or a Book is opened from the Catalog), defaults
deterministically, and resets lazily when it leaves the set. A newly arrived
study language appears passively in the picker. See
[`workflows/study-languages.md`](workflows/study-languages.md).

<a id="contract-changes-requiring-planneradr-work"></a>

## Architecture decisions

Accepted ADRs own persistence, historical records and compatibility details.
Any change to these needs a new ADR, not only a design-document edit:

- the four destinations and the account menu's contents;
- the study language carried by the address, and derived study languages with
  no Settings page ([ADR 0043](../adr/0043-study-languages-derived-settings-removed.md),
  [ADR 0131](../adr/0131-the-url-carries-the-study-language.md));
- one current analysis per Book and its ensure-once trigger
  ([ADR 0040](../adr/0040-one-current-analysis-per-book.md),
  [ADR 0049](../adr/0049-reading-intent-triggers-analysis.md));
- Study as the only vocabulary workflow and Vocabulary as the full word list,
  with Book detail summarising a Book's words
  ([ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md),
  [ADR 0208](../adr/0208-corpus-opens-on-a-vocabulary-view-across-books.md));
- Calibre push and the Reading feed as the way a learner's own Books arrive
  and reach a Device ([ADR 0144](../adr/0144-push-from-calibre-and-serve-a-reading-feed.md),
  [ADR 0147](../adr/0147-retire-opds-catalog-connections.md));
- the reading state as a projection of learner assertions and Device facts,
  with no Start, Switch, End, Finish or Read again action
  ([ADR 0151](../adr/0151-a-reading-position-comes-only-from-devices.md),
  [ADR 0153](../adr/0153-book-reading-state-is-a-projection.md)).

The retired Journey, Primary Goal, Campaign, language view and Known
vocabulary models are recorded in their ADRs and are not current architecture.

## Cross-linking rules

Every principal or nested screen makes clear:

1. which Book, language, reading state or analysis is in context;
2. which facts are current and which are unavailable;
3. the learner's available next action and why it is available;
4. how to return to the parent context without reconstructing the route
   through global navigation (breadcrumb, back link or return link).

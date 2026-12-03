# Screen inventory

> **Study cutover.** [ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md) merged the earlier Reading page into Reading (formerly My Books), moved Book-scoped vocabulary Browse to the Book detail page (`/books/{id}`), retired the Prepared deck and Known vocabulary, and made [Study](../features/study.md) the only vocabulary workflow. Reading opens with the Current reading hero and shows a status line on Books that need action. Where this document names a working desk, a prepared deck or Known vocabulary, read it as the retired design; the current contract is in the [Reading workflow](../features/reading-workflow.md).

Status: **Canonical shipped learner-facing screen contract, including the
Reading workflow and Book cover behavior.** ADR 0074's Journey terminology and
ADR 0072's Goal snapshot/forecast behavior are historical; active screens use
current reading, To Read, and independent Read history.
It includes the
one-current-analysis contract in
[ADR 0040](../adr/0040-one-current-analysis-per-book.md) and the
reading-intent analysis trigger in
[ADR 0049](../adr/0049-reading-intent-triggers-analysis.md), with the
standalone learner action retired by [ADR 0054](../adr/0054-retire-standalone-analysis-action.md).
Language is the
app's organizing context per
[ADR 0131](../adr/0131-the-url-carries-the-study-language.md) and
[ADR 0051](../adr/0051-reading-journeys-and-goals-per-language.md): the address
carries the study language of Reading, Study, and Corpus; current reading
is scoped by language. Catalog maintenance is a fourth principal
destination per
[ADR 0058](../adr/0058-catalog-maintenance-principal-destination.md).
Catalog-sync and collection-browsing surfaces
follow [ADR 0041](../adr/0041-catalog-sync-metadata-first.md) and the related feature
contracts below. The proposed language-lens panel is retired by
[ADR 0057](../adr/0057-retire-language-view-panel.md) and has no current screen
contract. It is not a wireframe,
implementation plan, or persistence contract. Feature documents and ADRs
continue to own product behavior and historical decision details.

Every screen accounts for applicable loading, empty, error, disabled, success,
historical, degraded, stale-evidence, and narrow-viewport states. Mutation and
status endpoints that only support a parent screen are listed with that screen
rather than as independent destinations.

## Global shell

Authenticated screens use one shared shell with **Mouseion**, **Reading**,
**Study**, **Corpus**, **Catalog**, account identity, and **Log
out**. Reading, Study, Corpus, and Catalog are the destinations. The Study tab
always opens the Study overview at `/study`, and is current on it, on each
`/{language}/study` Today and on Study reports and remediation pages.
Catalog shows only the built-in, read-only Classical catalog at `/catalogs` as an
ordinary card section. The Catalog's one search and its Language filter (the
Catalog's only language control) cover it; its entries appear as a paged card
grid with a Title plate as the image. A learner's own books come from their
Calibre libraries, so an empty Catalog points to Calibre library settings on
`/devices`. Reading is
the sole bibliographic Book browse surface for synced metadata; its items own
acquisition and analysis intent. The accepted Corpus target adds identity
Browse, not a second Book catalog.

The shell identifies the current destination, supports skip navigation and
keyboard use, and preserves a clear path back to the parent Book or Reading.
There is no Dashboard, Explore, Reading Horizon, or Learning destination in the
canonical learner-facing architecture.

The shell also carries a native **study language** control on every
per-language page (not on job status, Catalog, or Book-addressed pages). It follows the four destinations in document and keyboard
order; wide screens place it at the trailing end, while compact screens show it
beside the wordmark above the destinations. It lists the learner's study
languages plus any known-vocabulary-only language marked "no books", marks a
newly arrived study language "new", and is keyboard-accessible and
server-rendered before enhancement. Changing it navigates to the same screen in
the new language on language-scoped screens and updates the stored mode
elsewhere; it never auto-switches on navigation or sync.

The shipped application routes `/` to `/reading` and serves Reading at `/{language}/reading`; the former `/library` address redirects to it.
Legacy `/journey` URLs redirect to Reading; former Journey anchors do not expose
a separate Book or analysis view. Focused deck preparation and operational
history remain supporting surfaces. No learner-facing ordered queue, campaign,
or plan is exposed.

The between-Books chooser is shipped at `GET /reading`: when there is no current
Book, it presents the active language's To Read candidates in neutral title
order, lists one ordinary entry per To Read Book, and
separates candidates with incomplete evidence. It does not recommend or rank
the next Book.

## Authentication

| Screen | Current/target route | Learner goal | Primary exit | Required states |
|---|---|---|---|---|
| First-account onboarding | Current `GET /login`, `POST /onboarding` | Create the first local learner account. | Reading | Fresh installation, validation error, password requirements, submission failure |
| Sign in | Current `GET /login`, `POST /login` | Access an existing learner account. | Requested protected page or Reading | Invalid credentials, expired-session redirect, service error |
| Devices | Current `GET /devices`, `POST /devices`, `POST /devices/{id}/revoke`, `POST /devices/documents/{digest}/link`, `POST /devices/documents/{digest}/resolve`, `POST /devices/documents/{digest}/dismiss`, `POST /library/books/{id}/links/{digest}/unlink`, `GET /devices/koreader-plugin.zip`, `POST /devices/calibre-libraries`, `POST /devices/calibre-libraries/{id}/revoke`; linked as Devices & sync from the account menu | Add a reading device such as a KOReader e-reader and copy its username and password once; revoke a Device with no confirmation; link an Unlinked document to a Book or dismiss it, choose the Book an ambiguous document belongs to (or dismiss it); unlink a confirmed Document link. A **Reading feed** section shows the OPDS address (`http://<host>/opds`) and the KOReader steps: add it as one catalog with a Device credential, tick Sync catalog and choose a sync folder, raise "max files" above the number of Books in Reading or run Force sync once, then choose Sync; each entry says Currently reading, To Read or Read. A **KOReader plugin** section offers the Mouseion KOReader plugin download (a zip holding the `mouseion.koplugin` folder, with its version) and the setup steps (copy the folder into `koreader/plugins/`; restart KOReader; open Tools, Mouseion and enter the address, username and password of a Device; Test connection). A **Calibre libraries** section below offers the Mouseion Calibre plugin download (with its version) and the setup steps (install the zip through Preferences, Plugins, Load plugin from file; restart Calibre; enter the address, username and password; Test connection), adds a Calibre library the same way (name, then username, password and the Mouseion address shown once), and revokes one with no confirmation. | The page that opened the account menu | No Devices, Devices listed with name, username, added time and last seen (Never until it syncs), status badge per Device (Active or Revoked), a Device that sent Page visits in the last seven days but no Read span shows "Update the Mouseion plugin on this Device to record what you read." (absent once it sends a Read span and on a Device with no Page visit in the window), credential shown once after adding in a status region (never on a later load), revoked Device (no Revoke button), revoked notice after revoking, name validation error keeping the input, CSRF refusal, Unlinked documents section (absent when none; each row with title and authors or "Untitled document" and a shortened digest, last pushed percentage, Device and age (or "No position yet" for a document only the KOReader plugin has sent Lookups or Page visits for), Book picker over Books in Reading a Link button and a Dismiss button behind a confirmation that says it cannot be undone; Ambiguous documents section (absent when none; each row with the notice that the document matches several Books, or, for a document whose KOReader statistics hold it under several titles, the notice "KOReader recorded it under these titles" with the titles listed; "No position yet" when only the plugin has sent Lookups or Page visits; the matching Books for a document several Books carry, and the KOReader remedy; a picker over those Books with a Link button, which for a title-only document is a picker over any Book in Reading; and the same confirmed Dismiss); linked and dismissed notices, already-linked and no-Book refusals), Linked documents section (absent when no confirmed links; each row with the Book, shortened digest, last push Device and age, and an Unlink button behind a confirmation of what changes, what remains and that linking again undoes it, returning to Devices with an unlinked notice) |; Reading feed: the address and the sync steps; KOReader plugin: download link, version and setup steps; Calibre libraries: plugin download link and setup steps, none yet, listed with name, username, added time, last push (Never until it pushes) and status badge, credential shown once in a status region, revoked library (no Revoke button), revoked notice after revoking, name validation error keeping the input |

## Reading and book analysis

| Screen | Current/target route | Learner goal | Primary exit | Required states |
|---|---|---|---|---|
| Reading | Shipped `GET /{language}/reading` (`/reading` redirects to the Last study language; `/library` is a retired redirect; `/{language}/reading/switch` is a retired page that redirects to Reading); catalogue browsing is reached through Catalog | Recognize and find a Book in the active language's cover-led collection, understand its one visible workflow bucket, and inspect completion history. | Remove from Reading (the Current reading included), record a prior completion, View in Reading, or Catalog | Started, On hold, To Read and Read sections follow the reading state projection, each Book in exactly one, each section a card headed "<Section> · <count>"; every row shows its Reading status as a Status pill, how far it is read, ready coverage as "<Mature>% Mature · <In study>% in study" with the gap to the next band (otherwise its evidence note), and a row actions menu ("More actions for <title>") holding Mark as previously read and Remove from Reading; the Current reading can be removed, after which the next Started Book with a qualifying Reading day takes the hero; every Book, classical or not, is one ordinary row with its own actions, a classical Book showing its Work title, Edition label, position ("Book 2 of 24" for a leftover per-book Book, none for a whole Work), Greek title and Classical catalog provenance, and two Editions of one Work are two rows told apart by their Edition labels; a leftover Book on a withdrawn per-book definition stays an ordinary row that can be removed; each Book, the Current reading included, carries the ordinary per-Book Analysis update notice; latest completion and total count; the Reading position as a whole percentage on every entry ("35% read", floored, nothing when the Book has no position); imported history distinct from Mouseion completion; empty sections; metadata-only Book, cover states, scoped search by title, author, English or Greek title, accent-insensitive and with no trailing Book number, long content, enhancement unavailable; a recorded EPUB acquisition failure names its reason on the To Read row and offers **Retry** only for entry, fetch and import stages, and the reason stays until an acquisition succeeds |
| Reading Book anchor | Embedded in `GET /{language}/reading`; legacy `/journey/{bookID}` is a compatibility redirect | Understand a Book's identity, current evidence, preparation state, and recovery actions without opening a competing detail page. | Focused deck preparation, Activity, Reading, or Reading actions | Current/stale/unavailable evidence, queued/running/failed analysis, focused preparation state, current-reading state |
| Activity | Shipped `GET /activity` (`?done=all` widens Done); `GET /jobs` redirects to it, `GET /jobs/{id}` and the former polling fragment `GET /jobs/{id}/status` to the job's Book card (an htmx poll gets `HX-Redirect`); `POST /jobs/{id}/cancel` and `/retry` return to it | See what Mouseion is doing in the background for each Book, act on what needs the learner with Reading's actions, and inspect the operational record behind a disclosure. | The Book page, Reading's recovery routes (returning to Activity), How to push again, or Remove | Needs your attention (every Book whose state needs action, the header pill's count; state pill and phrase, Reading's sentence, "Found <local time>", main actions), In progress (every Wait Book and every readable Book with a live job; Step progress with real percent where an analysis reports one and time elapsed, "Usually takes …", timeline, Start now, Cancel analysis), Done (last 7 days by default or All, newest first; Ready to read with "ready since", a Book that left Reading without a link, "Show N older Books"), a blocked Classical catalog, empty history, the timeline's five latest jobs with older ones left to Technical details, Technical details (kind, status, stage, code, attempt, created and finished in UTC) closed by default, compact single column with paired actions |
| Ready notice | Every signed-in page with the site header, filled by the activity pill's poll `GET /shell/activity?preparing=…` | Learn that a Book finished preparing while a page is open, and open it. | The Book page, or Dismiss | No notice on page load or without JavaScript; one polite notice per Book that left preparation and is ready to read; none for a Book that failed, is preparing again or left Reading; dismissible; bottom left, inverted in both themes |
| Exact-analysis compatibility route | Shipped `GET /books/{book-id}/analyses/{analysis-run-id}` redirect | Preserve deep links and references while opening the canonical Book anchor. | Reading anchor for current To Read Books; 404 otherwise | Valid owned current result redirect, non-member or incomplete result, missing or unauthorized reference |
| Deck preparation | Focused `GET /reading/books/{bookID}/deck/preparations/new`; current preparation mutation/status/download routes remain | Prepare an APKG from the Current reading's frozen snapshot (accepted target; shipped pre-reading path still exists), recover failure, and download the ready artifact. | Download deck or return to the Reading anchor | Queued, preparing by phase, long-running Batch, ready, failed/actionable, cancelled, retrying, completeness summary, and item-level contextual-meaning omissions with reasons |

Reading is the canonical home and a moderately dense bibliographic catalog.
The shipped [Book Covers](../features/book-covers.md) surface uses a responsive
grid led by the cover while title and author remain visible beneath it. Reading
communicates workflow placement and Read history; current reading and analysis
evidence remain concerns of Reading. Generic large cards and
metric-first sorting are not the default.

The Reading model includes metadata-only and currently unassessable works.
Each Book occupies exactly one visible workflow bucket, derived from its latest
reading event: a Book status report or a Reading completion. The bucket, the
Current reading and Read history remain distinct facts. Catalog Add
creates a To Read Book and enqueues the durable EPUB acquisition when needed,
and the Book carries its preparation state until its analysis takes over.
Metadata-only rows remain operable without opening a detail page.

### Analysis continuity

| Surface | Canonical responsibility | Primary exit |
|---|---|---|
| Reading Book anchor | Show Book identity, current-reading state, current evidence, and recovery. It does not render a generic Book detail, analysis-result, vocabulary-investment, or top-unknown page. | Activity, focused deck preparation, or Reading decision |
| Activity | Show each Book's background work: queued/running progress, cancellation, retry, attempts, and actionable failure, grouped by Book. | The Book page; the ready notice links there when work completes |
| Exact-analysis compatibility route | Redirect a valid current result URL to the Reading anchor; do not render a distinct insight, identity, provenance, or history surface. | Reading |
| Deck preparation | Provide a coherent focused task and server-rendered status baseline before enhancement. | Download deck or return to the Reading anchor |

Legacy/full-text jobs remain listed on Activity but do not unlock current
deck preparation. The older `POST /jobs/{id}/deck/preparations` path is shipped
for compatibility but will cease new submissions under [ADR 0085](../adr/0085-reading-owned-book-vocabulary.md).
Historical classifier and
recommendation metadata is not a current learner-facing surface.

## Book acquisition

| Screen | Current/target route | Learner goal | Primary exit | Required states |
|---|---|---|---|---|
| Catalog | Current `GET /catalogs`; retired `GET /catalogs/classical` and `GET /catalogs/classical/authors/{author}` permanently redirect to `GET /catalogs?language=grc`; a Classical Work page at `GET /catalogs/classical/works/{work-key}`; an owned entry opens its Book through `GET /catalogs/books/{book-id}/in-my-books`; `GET /catalogs/sources` and legacy `GET /connections` permanently redirect to Calibre library settings (`/devices#calibre-plugin`). | Find a text in the Classical catalog with one search and one language filter, open an owned Book in Reading, and find Calibre library settings when nothing is listed. | An owned Book in Reading, the Classical work page, the next result page, or Calibre library settings | One search and one language filter (defaulting to the Last study language, or all languages when there is none) carried in real links and forms; the Classical section shown only for Ancient Greek or all languages; one card kind (Title plate, title, author, one detail line, ownership, **Add**, **I've read this**) with one card per Reading unit; the Classical work page shows one **Add** and one **I've read this** per Edition with a read-only contents list of the constituent books and their word counts; the section is paged 12 at a time in title-then-author order; entry ownership is **In Reading** linked to the Book, an unowned entry offers **Add** with copy saying it prepares the text for reading and a focused confirmation naming the Book and linking to Reading, plus the secondary **I've read this** that records the Book as Read and prepares it, and entries never show disposition, analysis or preparation state; search ignores accents and case through the Go search key, and a Classical Work matches by author, title and Greek title only; distinct no-match and nothing-in-this-language empty states, each beside one Calibre pointer to Calibre library settings (`/devices#calibre-plugin`); one result-summary live region; withdrawn rows hidden and legacy-rows unavailability with its stable code; works without JavaScript, keyboard order and narrow layouts |
| Book acquisition through reading intent | Classical Add, Catalog I've read this, and Retry | Add a Book or entry, prepare it when needed, and ensure current analysis once; or record an entry as already read and prepare it too. | Reading or analysis status | Adding/analyzing, success, duplicate/idempotent existing run, unsupported/non-EPUB file, import/validation failure; a failed preparation keeps the Book To Read, records the reason on its Reading row and offers Retry for fetch (a missing Library file) and import stages but not for a refused source or for a never-pushed Book, which asks to be pushed from Calibre; a successful Retry clears the reason and starts analysis; I've read this creates or restores the Book as Read with a Previously read record, prepares it, and changes no Known vocabulary |

Adding a Book is the learner-facing acquisition and analysis trigger. It
acquires content when needed and ensures analysis without starting a reading. A push from Calibre updates a pushed Book's metadata, and a new file is prepared and re-analyzed.

## Reading

| Screen | Current/target route | Learner goal | Primary exit | Required states |
|---|---|---|---|---|
| Current reading hero | The top of `GET /{language}/reading`: not a separate screen (ADR 0136) | Open the Current reading's Book, see its coverage, Boost it and see its active Boosts' progress ("N of M"). The hero is a card (Lesepult): cover, "Currently reading" label, title, original title (Classical), author with "· reading since <date>", a status line only when the Book needs action, "How much of this book you can read" with the Comprehension bar and its Mature, In study and "To reach <band>%" figures (no bar while counts are updating or unavailable), a list of its active Boosts with progress ("Boost: N of M"), then **Book details** and Boost with its one-line explanation, then its Reading position (the full position or No position yet; a position KOReader pushed for the analysed file adds "in <chapter>" (or "section N of M") between the percentage and the source, derived on every read for this Book only and absent when it cannot be told; the hero never quotes the sentence, only Book detail does). It records no position. | Reading or the Book's detail page | No Current reading, No position yet, coverage unavailable or stale, queued/running/failed analysis, stale form |
| Book detail (Lesepult) | `GET /books/{id}` (`doc/design/redesign/designs/Book.dc.html`, `BookMobile.dc.html`) | See one Book whole: where the learner is, how much is read and understood, where reading was hard, its words, and its analysis, and Boost it. | Reading (breadcrumb, a back arrow on compact screens), Concordance, Sentence study, Devices & sync (reading feed) | Title page: cover, Reading status as a Status pill, Book language by name ("German"), Literata title and author, "Pushed from <library> on <local date>" and the KOReader hint ("Read it in KOReader; it arrives through the reading feed" only for a Book the Reading feed lists, "Not available for e-readers yet" while its pushed file is acquired, nothing otherwise; no Open book action), the needs-action line, and **Boost this Book** with its explanation and active Boosts. A key-figure strip (Reading position, Reading time, Mature, In study; a figure the Book lacks is left out, never 0; two by two on compact screens). Main column: What you've read, Lookups, Words in this book, Highlights. Side column (below on compact screens): Reading time days, Linked documents, Analysis. Local (Europe/Berlin) dates and times everywhere outside Technical details. Light and dark, no page-level horizontal scrolling at 320px |
| Current Book vocabulary Browse | The Words section of the Book detail page; `GET /{language}/reading` has no working desk | Find a Book's effective lemma + POS identities, most frequent first, narrow them by Study state, and open one in Concordance. A table (Lemma, Part of speech, In this book, All books, Study state with a coloured dot) under "Words in this book" with "N lemmas · Mature words count as known"; a Lemma starts with field, a Study state select (All states, Not yet introduced, In study, Mature, Discarded) and Search, which applies both, with or without JavaScript; htmx swaps only the results, pushes the address (`q`, `state`, `page`, `rev`) and focuses the results heading ("N words in this Book · <state> · starting with “<prefix>”"). On compact screens each row is one line (lemma, count ×, state dot) that expands on tap, or with its own disclosure without JavaScript, to show the state, part of speech, all-books count and Restore. A word the learner looked up while reading this Book shows "looked up N×" (`data-looked-up`) beside the lemma: N counts the Book's Lookups resolved to the word's effective vocabulary identity, so confirmed corrections apply, and excluded occurrences and occurrences with no word count for nothing. It is read with the page and follows its paging and prefix filter; a word without Lookups, or a withheld list, shows nothing. It is display only: Study state, order and Boost are unchanged. A word the learner met while reading this Book shows "met N×" (`data-met`) beside it: N counts the Book's Encounters for the word's effective vocabulary identity, from the placed pieces of the Book's linked Read spans in its current analysis, so confirmed Lemma corrections and Occurrence exclusions apply, a span shorter than 5 seconds or one that does not newly show the word gives nothing, and a placement from an earlier analysis run counts for nothing. It follows the same paging and prefix filter, is absent when N is 0 (and on a withheld list), and is display only: it never changes Study, order or Boost. | Concordance for the identity, or the Book detail page | Prefix search, Study state filter (a filtered empty list says which filter to clear, "Show all states"; an unknown `state` is 400 with Show all states), a looked-up word marked with its count, a met word marked with its count, 25-result pages, include-all, no current analysis, empty inventory, prefix zero, counts unavailable, malformed or out-of-range `?page` with an explanation and First page link (400/404) |
| Book detail: Pushed from | The title page of `GET /books/{id}`, below the author | Tell the learner which Calibre library pushed the Book and when: "Pushed from <Calibre library name> on <local date>", the Europe/Berlin date in a `<time>`, followed by the KOReader hint when the Reading feed lists the Book. Shown only for a Book with push provenance; a pushed Book's title and author stay as pushed. | The same Book detail page | Book never pushed (no line), library name of the library that last pushed the Book |
| Book detail: Reading position | The first key figure of `GET /books/{id}`; the anchored sentence sits in What you've read and the Document links in the side column's Linked documents card | See how far through a Book in Reading the learner is: the latest Position report, with its chapter, source and anchor. | The same Book detail page | No position yet (not 0%), position as a whole percentage rounded down, and "from <Device>, <age>" with the age in a `<time>` for a position KOReader pushed, or "from <Device> statistics, <age>" for one the Page visits of a Reading day gave, and "in <chapter>" (or "section N of M" for a unit titled only by its manifest ID) between the percentage and the source when the pushed file is the analysed one and the position falls in a unit of its text (derived on every read, never stored, nothing when it cannot be told; a Book without text shows its ordinary analysis status in the Book summary instead of a special hint), the sentence the latest device report is anchored to quoted under the chapter line (`data-reading-sentence`, a `reading-position__sentence` blockquote, cut at a word with an ellipsis when long, wrapping long words) when the xpointer was placed in it (matched to a character, or to the start of the deepest element of its path below the body), and only the chapter line otherwise (an xpointer that matches nothing below the body, an earlier analysis, a unit left out of Study, a report not yet anchored), a Linked documents card in the side column (digest shortened to its first and last eight characters, Device that last pushed, linked automatically or by you, last push; an **Unlink** button (`POST /library/books/{id}/links/{digest}/unlink`) on links made by you only, which removes the link and its device positions; absent when the Book has none), Book not in Reading (404). It fits compact layouts without horizontal scrolling. |
| Book detail: Reading days | The Reading time card in the side column of `GET /books/{id}` (`?reading_days=` pages them): each day's short local date, a bar against the longest day on the page, and its time; "Last read on <date>" in the card's note and "on N days" under the Reading time figure | See on how many days the Book was read, the last day and each day's time. A Reading day starts at 05:00 Europe/Berlin, the Study day's boundary, and a Page visit counts for the day it started. Signal only: nothing here changes Study. | The same Book detail page, at the Reading time section | The count of days and the last day as a `<time>`, ten days a page newest first with Previous and Next links, a page past the last saying so and linking back, a failed read saying so with the Reading time while the rest of the page serves, fits compact layouts without horizontal scrolling |
| Book detail: Reading time | The Reading time key figure of `GET /books/{id}` (the total), with its days in the side column's Reading time card | See how long the Book has been read on KOReader: the sum of the Page visits the plugin sent for the Book's linked documents, as hours and minutes in a `<time>`. Reading time is a signal only: nothing here changes Study, a Book's bucket or the Current reading. | The same Book detail page, at the Reading time section | No section when the Book has no Page visits (also for visits of a document not yet linked, which count once it is linked and leave when a confirmed link is unlinked), a Previously read Book's time shown, under a minute shown as "under 1 min", a failed read saying so while the rest of the page serves, fits compact layouts without horizontal scrolling |
| Book detail: What you've read | The first card of the main column of `GET /books/{id}`: one row of cells, one per selected unit, filled by its share (an image whose name lists the read units and how many are not read), the first and last unit's titles, the three units read most recently with bar, share and age, and every unit behind an "All N sections" disclosure | See the shape of the learner's reading: each selected unit of the Book's main text in reading order with its title, the share of its text read as a whole percentage rounded down, and when it was last read, plus the Book total over the selected units. A unit's share is the union of the placed pieces of its Read spans of at least 5 seconds in the current analysis, so overlapping and repeated reading count once. Signal only: nothing here changes Study. | The same Book detail page, at the What you've read section | No section when the Book has no counting placed Read span in its current analysis (also for spans still waiting for placement or placed against an earlier analysis), a skipped unit at 0% with no last read, rereading never above 100%, shares and the total rounded down, last read in the Reading position's age wording, a failed read saying so while the rest of the page serves, fits compact layouts without horizontal scrolling |
| Book detail: Read spans | The last line of the What you've read card of `GET /books/{id}` (`id="book-detail-read-spans"`) | See when some of the Book's linked Read spans could not be placed in its current analysis, and why: one line, "12 reading stretches couldn't be placed: another file (8), position too coarse (4)", with counts by reason. Read spans are a signal only: nothing here changes Study. | The same Book detail page, at the Read spans section | No section when every span is placed or none is linked yet (also for spans of a document not yet linked, which count once it is linked and leave when a confirmed link is unlinked), one reason and several, "1 reading stretch" singular, a span still waiting for placement or placed against an earlier analysis not counted, a failed read saying so while the rest of the page serves, fits compact layouts without horizontal scrolling |
| Book detail: Lookups | The Lookups quote cards of `GET /books/{id}`, after What you've read: the word (resolved identity, the looked-up word, or "no word") with the Device and local date beside the passage, the looked-up text marked (`<mark>`); further pages are `GET /books/{id}?lookups={n}` | Review where reading was hard: the dictionary lookups the KOReader plugin sent for the Book's linked documents, newest first, 20 to a page. Each card is headed by the word looked up (`data-lookup-word`) with the Device and the local date in a `<time>`, beside its context with the selection, or the word, marked (`<mark>`). A Lookup resolved to the word selected in the Book's analysed text instead shows the sentence with the surface marked (`<mark>`, `data-lookup-sentence`) and is headed by the word, by its effective vocabulary identity read when the list is shown so confirmed corrections apply, linked to its Concordance as the Book's word list links it; a resolved occurrence with no identity (a proper noun, a particle, an excluded occurrence) shows "no word". A tried Lookup that could not be resolved keeps its raw strings and shows its reason (`data-lookup-unresolved`): "Not found in the Book's text", "Matches more than once in the Book's text", "Waiting for the Book's analysis" or "Needs the Book's text: add it to To Read". A Lookup not tried yet shows only its raw strings. A Lookup is a signal only: nothing here changes Study, a Book's bucket or the Current reading. | The same Book detail page, at the Lookups section | No section when the Book has none (also for Lookups of a document not yet linked, which appear once it is linked and leave when a confirmed link is unlinked), a selection-less Lookup emphasising its word, a resolved Lookup with its sentence and word, one resolved to "no word", each unresolved reason, a Lookup resolved against an earlier analysis shown as not tried yet, a revoked Device's Lookups kept under its name, Previous and Next links only when another page exists, long context wrapping in compact layouts without horizontal scrolling, learner text escaped |
| Book detail: Highlights | The Highlights quote cards of `GET /books/{id}`, after Words in this book, with local dates; further pages are `GET /books/{id}?highlights={n}` | Review what was marked while reading: the passages the KOReader plugin sent for the Book's linked documents, 20 to a page: those found in the Book's analysed text first, in the Book's order (spine item, then place in it), then the rest by creation time. Each shows the text as a quotation (`<blockquote>`), the note, the chapter, the Device and the date in a `<time>`. A Highlight that is not found in the Book's text shows its reason (`data-highlight-unresolved`): "Waiting to be matched to the Book's text" (not tried yet), "Needs the Book's text: add it to To Read" (a Previously read Book), "Waiting for the Book's analysis", "Runs across chapters", "Outside the analysed text", "Text edited on the device", "Matches more than once in the Book's text" or "Not found in the Book's text". A found Highlight offers **Study this sentence** (`data-highlight-study`), which opens its first covered sentence in Sentence study with the span's first word as the target and the highlighted words emphasised, and returns to this section; there is no link when the Book's language is not an active study language or the sentence overlaps a speaker label (ADR 0103). A Highlight is a signal only: nothing here changes Study, a Book's bucket or the Current reading. | The same Book detail page, at the Highlights section | No section when the Book has none (also for Highlights of a document not yet linked, which appear once it is linked and leave when a confirmed link is unlinked), a Highlight with no note or chapter listing neither, a revoked Device's Highlights kept under its name, Previous and Next links only when another page exists, a long unbroken text wrapping in compact layouts without horizontal scrolling, learner text escaped |
| Book detail: Analysis | The Analysis card in the side column of `GET /books/{id}` | See the state of the Book's analysis in one sentence and act on it: retry or restart, Analysis update, Source structure update, and Download analysis (CoNLL-U). | The same Book detail page with a message, or the download | A coloured dot (red when the Book needs action, blue while a job runs, green once analysed with coverage) beside the evidence sentence (job time and "Taking longer than usual" copy included) or "Analysed.", or "No analysis evidence for this Book yet."; the recovery button, update confirmations and download link; stable codes (evidence, phase, run, failure code, acquisition and preparation states, job kind and state, job start in UTC, analysis run) only behind a closed **Technical details** disclosure |
| Read | The Read section of `GET /{language}/reading` | Inspect prior completion for Books whose visible bucket is Read. | Reading | Imported vs Mouseion completion, multiple completions, empty history, language scope |
| Historical artifact context | Supporting operational status and history surfaces | Inspect prepared-deck and legacy provenance without creating a separate learner workflow. | Reading anchor or focused preparation task | Empty history, preparing, ready, failed artifact, historical provenance |

Reading presents the Current reading hero, then the Started, On hold, To Read
and Read sections, each in neutral title order. A Book is one ordinary entry,
and Reading shows no "Book N of M" line; nothing points to a next Book.
Candidate order is not a recommendation. Coverage bands label current evidence
only. The shipped Book Covers experience keeps title and author authoritative
and does not change this hierarchy.

Reading state follows Device facts, so the app offers no Start, Switch, End or
Finish confirmation. Keyboard order follows Book identity,
status, and actions; mutation feedback is announced. On narrow screens, identity
and primary actions remain visible without horizontal page scrolling.
Occurrence review is a focused Reading task rather than a competing Book detail
surface. Corrected identities participate in Book vocabulary insights and are
frozen into a new current-reading snapshot; the accepted deck path uses that
snapshot rather than independently reselecting. Changes remain unavailable once a reading snapshot is
active, preserving its historical vocabulary.

### Reading completion semantics

A Reading completion is recorded by a Device's Finished Book status (see
[Devices](../features/devices.md)). It has no vocabulary effect and selects no
next Book; Read history shows it with the Device and date. No surface
acknowledges a completion or offers a next-Book choice. Removing and adding the
Book again preserves earlier completions.

## Active study language, derived study languages, and known vocabulary

| Screen | Current/target route | Learner goal | Primary exit | Required states |
|---|---|---|---|---|
| Vocabulary Browse (shipped, working desk) | Embedded in `GET /reading` for the current Book | Discover effective lemma + POS identities in the Current reading Book, most frequent first. | Canonical-lemma prefix search; server-rendered 25-result pages | No study language, no Current reading, no current analysis, empty eligible inventory, prefix zero, recoverable query error, truthful Known/Reserved state |
| Retired known-vocabulary pages | `GET /known-vocab`, `GET`/`POST /vocabulary/import`, and `/vocabulary/imports/{id}/status` | None; the routes return 404 without a redirect (ADR 0092). | Corpus (`/corpus`) | 404 only; not a learner-facing screen |

Corpus is the canonical destination for Concordance,
scoped to the active study language; Browse is the working desk on Reading for the
current Book; its per-page language picker is removed in
favour of the shell-level switcher. Known-vocabulary-only languages (no current
chosen-language Book) remain selectable there as read-only "no books" entries.
Browse does not display
Known-only identities without current evidence. Changing a Book's language state does
not remove books, analyses, prepared artifacts, or historical vocabulary
provenance,
known vocabulary. The `/settings` compatibility route redirects to Reading; it is not a
learner-facing screen.

### Accepted Corpus target — partially shipped

Browse is hosted on Reading as the working desk for the Current reading Book and
ranks by descending effective occurrences in that Book, then across the learner's
current analyses. It retains canonical-lemma prefix search and a single include-all
control for Known, Reserved, and already-in-this-Book-deck identities. No Current
reading or stale analysis leads to a Reading recovery state; opening an identity
starts Concordance in that Book. Concordance is the Corpus landing at
`/corpus`, with no peer views.
Concordance supports cross-Book lookup, grammar exploration, KWIC, and focused
sentence study. The accepted, not-yet-implemented retirement removes Browse
selection and all saved Custom deck UI and HTTP access. See the [current Browse
and Concordance contract](../features/vocabulary-browse-and-concordance.md) and
[Reading-owned deck contract](../archive/features/reading-owned-book-vocabulary.md).

| Screen | Learner goal and primary exit | Required states |
|---|---|---|
| Browse extensions | Open an identity in Concordance and inspect accounted-for words. | Identity handoff and include-all are shipped; Select/Remove and review are shipped but slated for removal |
| Concordance | Search exact surface, effective lemma + POS, or analyzer lemma + POS evidence; scan Books and open a focused study page for occurrence evidence. | Exact modes, applied multi-Book/grammar summary, 25-result KWIC paging, one uninterrupted occurrence list with quiet static page-local source labels (single-line visually ellipsized title, complete accessible text, no dividers or per-row repeats) and an always-visible trailing Study link, one quiet reading-history line per matched identity the learner has met (Encounters across Books, first and last meeting as an age, and the Lookups resolved to it, named by term and part of speech, absent for a form or construction lookup and for an identity never met) with "last met <age>" on every occurrence met (absent otherwise), a **Read by you** filter beside the term field that keeps only occurrences with an Encounter (an effective identity the reading showed) and is applied before paging (carried by its paging, restart, refresh and Study-return links, its empty state saying no sentences you've read match, and its applied state shown in the checkbox), native click/Enter/Space sentence disclosure, a classical occurrence's sentence Citation (for example `3.2.1` or `3.2.1–2`) as its location on the visible result line, beside the Study link, and on Sentence study (modern sentences show none), exclusive named disclosures where supported, no custom row-key shortcuts, and narrow reflow are shipped |
| Focused sentence study | Study a complete sentence with Book/location and analyzer-attributed word evidence; return to the originating applied result: a Concordance result or, when opened from a Highlight (**Study this sentence** on Book detail), that Book's Highlights section ("Return to Highlights"). Any other return falls back to the Concordance landing. | The complete sentence, identified target, a source-aligned interlinear morphology line with a notation key, and a named complete text alternative (per-word surface, UPOS with the raw Native tag and tagset name when the run records a scheme, analyzer/effective lemma, stored morphology features, relation/head, and correction/exclusion state, with unattributable occurrence decisions listed separately) are shipped, including local and whole-line fallback; explained missing parse and return to the originating result are shipped; the optional dependency diagram and per-word source-token evidence remain in later increments |

The accepted [Concordance rendering decision](../adr/0083-concordance-server-rendering-and-htmx-4.md)
ships one Templ-rendered result list, native grouped disclosures, no custom
row-key shortcuts, and pinned app-wide HTMX 4.0.0 for existing enhanced flows.
The handwritten Concordance lookup/history enhancement remains temporarily in
this intermediate slice; a follow-up moves it to HTMX.

## Study overview

Owned by the Study overview section of [`study.md`](../features/study.md).

| Screen | Current/target route | Learner goal | Primary exit | Required states |
|---|---|---|---|---|
| Study overview | `GET /study` | See every study language and how many reviews are due in each today, and open one. | That language's Today, `/{language}/study` | One card (Lesepult; see components.md, Study overview) per study language in the learner's Study priority order, with a **Continue** link to its Today, a **Reported words** link, one line on what each Study status means, and, when no language has a review due or a batch left, a "You're done for today" note naming the next Study day's start (5:00) with a Back to reading link; cards are in this order (placed languages by position, then unplaced ones by language name), each with the name, and "N reviews due" or "Done", the New-word batches left ("2 batches left", "None today", or "No new words (Maintaining)" / "No new words (Paused)" when the language is not Acquiring), and its Study status with a control of three buttons (Acquiring, Maintaining, Paused; the current one is pressed) that posts to `/study/status` and returns with a message naming the language and status, the group labelled with the language and its current status, then Move up and Move down buttons (named "Move Deutsch up", hidden where no move applies, each in its own group of the status control's style) that post to `/study/priority` and return to the moved row with a message naming the language and its new place, within the Paused group for a Paused language; Paused languages sit after the others in a collapsed native `<details>` group whose summary says how many it holds (each row inside keeps its count and control, and the Study tab's due chip leaves them out); a language Study does not serve is last, after that group, with "Study not available yet", no count, no link and no status control; empty state "Nothing to study yet" with Browse the Catalog when there are no study languages; **Start all** above the list, a primary button in a form that posts to `/study/run`, shown only when a language has work left, with "Start all is unavailable because today's review counts could not be read" (`role="status"`) in its place when the due counts cannot be read; opening it changes nothing (no preparation, no batch offer, no Last study language); works at phone width without horizontal overflow |
| Study run: Today | `GET /{language}/study?run=1` | Do a language's Today as a turn of Start all. | The next language's Today (Continue), the overview (Stop) or the language's ordinary Today (Stay for Fluency) | A status line (`role="status"`) "Start all: Deutsch, then Italiano"; every form of Today carries `run=1` as a hidden field and returns with it, links that leave Today do not; at the end of the turn the handoff replaces Fluency: "Deutsch done" (the heading takes focus and is described by the next language), "Next: Italiano, 3 due", **Continue to Italiano** (primary, first; a link to `GET /study/run/continue`, which re-evaluates the next language from the current state, with the skips and the language left),  **Skip** (outline; a GET form to the current Today that adds the next language to the repeated `skip=` values) and **Stop** (outline) and a text link "Stay for Fluency in Deutsch" with no run; with the due counts unreadable it says the next language cannot be chosen, with Reload and Stop; with no next language the handoff says "All done for today" and that the run has no more turns, with a link to the overview and a "Skipped" list of the skipped languages, each linking to its ordinary Today with no run; skips are validated on each request and dropped when the language is not studied or served, repeated, or the language shown, and every form of Today carries them like `run=1`; an invalid `run` value gives the ordinary Today |
| Study run: Continue | `GET /study/run/continue?from={language}&skip=…` | Go on from a finished turn using the current state. | The next language's Today in the run, `/study/run/done`, or the handoff again when the due counts cannot be read | Redirect only; no page; an unknown `from` is a 404 |
| Study run: All done for today | `GET /study/run/done` | End a run that has nothing left. | `/study` | Heading "All done for today", a "Skipped" list when `skip=` values name languages the learner studies (each links to its ordinary Today) and a Back to Study link; `POST /study/run` goes here when no language has work left |
| Study card | Shipped `GET /{language}/study`; `GET /{language}/study?answer=1` | Review a due word or learn a new one from its sentence | Show answer, then Again or Got it (or a Fluency response on a Fluency card) | The sentence with the target marked; **Show answer** reveals the Gloss, translation and citation headword; once the answer is shown, a word card says "Met N× in your reading · last <age>" (`data-study-encounters`) for the word's effective vocabulary identity across all Books, absent before the answer, on an Idiom's card and for a word met 0 times, and display only: it never changes scheduling, ordering or grading |

## Boosts

Owned by [ADR 0141](../adr/0141-boosts-order-new-words-the-current-reading-is-a-focus.md) and the Boosts section
of [`study.md`](../features/study.md).

| Screen | Current/target route | Learner goal | Primary exit | Required states |
|---|---|---|---|---|
| Today's Boosts section | The Boosts section of `GET /{language}/study`; `POST /study/boosts/{id}/remove` | See which Books' words are coming first and how far each has got, and take a Boost off. | The Boost's Book detail page (the title link), or Today | Absent when no Boost is active; one row per Boost: the Book's title as a link, its progress ("N of M"), "Waiting: German is Maintaining" (or Paused) beside it when the language is not Acquiring, and **Remove**, whose accessible name tells two Boosts of one Book apart; a "Boost removed" notice after Remove; a complete Boost is not listed |
| Book detail Boost | The title page's primary action on `GET /books/{id}`; `POST /books/{id}/boost` | Boost the Book's most frequent words that are not in study yet and see the Book's active Boosts. | Book detail, with a message saying how many words were boosted ("Waiting: German is Maintaining" added when the language is not Acquiring) or the reason for a refusal | **Boost this Book** offered for every Book in Reading; the Book's active Boosts with progress ("N of M"); refusal reasons (no Book language, no current analysis, nothing left); no confirmation |

## Study reports

Owned by [ADR 0135](../adr/0135-study-reports.md) and the Study reports section
of [`study.md`](../features/study.md).

| Screen | Current/target route | Learner goal | Primary exit | Required states |
|---|---|---|---|---|
| Study card with Report | Shipped `GET /{language}/study` after Show answer; `POST /study/reports` | Say what is wrong with a card whose answer is shown without grading it: a **Wrong word** (the highlighted word is another word here) or an **Unsuitable context** (the word is right but the sentence does not teach it). | The next card (Wrong word), or the reported card's Undo screen (Unsuitable context) | The Report control is a native disclosure beside the grades, shown only on the answer side; both kinds are always offered, Wrong word preselected, each described in one plain sentence; optional note with a visible bound; an incomplete form shows an error page that names what happened and links back to Study; a repeated tap changes nothing more |
| Reported card with Undo | Shipped `GET /{language}/study?reported={id}`; `POST /study/reports/{id}/undo`; `POST /study/reports/{id}/next` | See what was reported as an unsuitable context, and take it back while its card is still shown. | **Next** (the next card) or **Undo** (the word and its card return) | The reported sentence, Gloss and translation with the answer side open; **Undo** and **Next** are separate buttons that never overlap or wrap off a phone width; Next, or any other Study action, ends the offer, after which Undo is refused and no longer shown, even on Back; no new-word batch is offered behind this screen |
| Study card with Discard | Shipped `GET /{language}/study` after Show answer; `POST /study/discards`; `POST /study/discards/{id}/undo`; `POST /study/discards/{id}/restore` | Remove a word or Idiom from Study everywhere, from its introduction or review card, without grading it ([`study.md` § Discarding](../features/study.md#discarding)). | The next card with an Undo status line; **Restore** from the Corpus page's **Discarded** list or Book detail | An outline **Discard** button beside Report naming the item and its part of speech; the next card carries "Discarded X everywhere" with **Undo**, which any other Study action ends; the Corpus page lists Discarded items with **Restore**, says they could not be loaded when the read failed (never an empty list), and shows "Nothing is discarded" only when none are; Book detail shows a Discarded word as **Discarded** with **Restore**, returning to the Book |
| Reported words | Shipped `GET /{language}/study/reports` (`/study/reports` redirects to the Last study language); `POST /study/reports/{id}/dismiss` | See the words held because a Wrong-word report is open, and release one without a repair. | Repair this word on the remediation screen, **Dismiss**, or Back to Study | One entry per open report: word, the reported sentence with its target marked, Book (or "A Book no longer in your library"), date and note; empty state "No words are held"; Dismiss changes only the report and the word's due time; works without JavaScript and at phone width without horizontal overflow |

## Inactive and supporting implementation

- `Dashboard` is an inactive template and not a canonical destination.
- Shipped navigation is **Reading** / **Study** / **Corpus** /
  **Catalog**; historical **My Library**, **Learning**, queue, and learner-facing
  Campaign labels remain only as compatibility fallbacks/redirects and are not
  part of the canonical IA.
- Enrichment, deck-preparation, import, and recalculation status endpoints are
  supporting asynchronous resources, not global destinations.
- HTMX fragments and JSON responses must have a coherent parent screen and must
  not be treated as complete pages.
- Historical discovery documents are evidence, not additional screen
  contracts.

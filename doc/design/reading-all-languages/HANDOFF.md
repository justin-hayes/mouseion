# Reading across all languages – implementation hand-off

2026-12-04 · Justin

## Summary

The Reading page becomes one surface for all languages: the most recently read book gets the large hero, up to three more books in progress get compact cards, and anything beyond that collapses into one quiet summary row. **Variant A** was chosen; the reference mockups are in `mockups/` (see [Mockups](#mockups)) and in the design canvas "Reading – all languages" (artboards *A · Most recent first* and *A6 · Hero + 3*).

Why: someone reading in several languages only saw the book of the currently selected language. The hero keeps today's look from the German page; what's new is the language label, the cards below it and a language filter in "Your books". The study-language selector leaves the header on this page.

## Mockups

| File | What it shows |
| --- | --- |
| `mockups/reading-A-2-books-desktop.png` / `-phone.png` | Today's real data: Italian book as hero, German book as the only card. |
| `mockups/reading-A6-6-books-desktop.png` / `-phone.png` | Six Started books in four languages: hero + 3 cards + summary row. |
| `mockups/reading-A-2-books.html`, `mockups/reading-A6-6-books.html` | Static HTML of the same screens with exact spacing, sizes and colours as inline styles. Not production code. |

Only the Italian and German books carry real figures. Odyssey, Caesar, Anabasis and Ovid in the six-book mockup are stand-ins: values in [brackets] are placeholders and their bars show sample widths.

**Two books, desktop**

![Reading, two books, desktop](mockups/reading-A-2-books-desktop.png)

**Six books, desktop**

![Reading, six books, desktop](mockups/reading-A6-6-books-desktop.png)

Phone versions (390 px): [two books](mockups/reading-A-2-books-phone.png), [six books](mockups/reading-A6-6-books-phone.png).

## Scope and routes

One new route, `/reading`, replaces the per-language Reading pages; old links keep working through redirects.

| Today | After | Notes |
| --- | --- | --- |
| `/de/reading`, `/it/reading`, … | `/reading` | Old routes redirect to `/reading?lang=<code>` with that language preselected in "Your books". |
| `/de/reading?filter=needs-action` | `/reading?filter=needs-action` | Status filters keep their names and combine with `lang`. |
| `/de/reading?sort=readable` | `/reading?sort=readable` | Unchanged otherwise. |
| Nav "Reading" links to `/<study-lang>/reading` | Links to `/reading` | Study, Corpus and Catalog keep their current links. |
| Header shows "Study language" select | Hidden on `/reading` only | Still shown on Study, Corpus and Catalog. |
| Page subtitle "de collection" | "4 languages · 6 books in progress" | Counts from the reader's own books. |

Out of scope: the book detail page (`/books/<id>`), Boost behaviour, the Palma sync itself, and Study, Corpus and Catalog.

## Featuring rules

At most four books are featured (1 hero + 3 cards), ranked by when they were last read; there is no cap on how many books can be in progress.

1. **Candidates:** every book with status Started, in any language. Preparing and Needs-action books are never featured.
2. **Ranking:** newest `last_read_at` first. `last_read_at` = the timestamp of the latest Palma reading-statistics sync that moved this book's position; without Palma data, fall back to when the book was started. Ties: the more recently started book wins.
3. **Hero:** the top-ranked book, always shown when at least one book is Started, however long ago it was read.
4. **Also reading:** the next up to 3 books whose `last_read_at` is within the last **14 days** (one config value).
5. **Summary row:** every other Started book (beyond the cap or outside the window): "N more books in progress", up to 3 mini covers, the first two titles with their relative time, and a "Show in Your books" link. Hidden when N = 0.
6. **Language label:** the pill (e.g. "Italiano") shows on hero, cards and list rows only when the reader has Started books in two or more languages.

| Started books | What shows |
| --- | --- |
| 0 | No hero; the existing empty state with a link to Catalog. |
| 1 | Hero only; no "Also reading" heading. |
| 2–4 (all read within 14 days) | Hero + 1–3 cards; no summary row. |
| 5 or more, or any older than 14 days | Hero + up to 3 cards + summary row. |

## Page anatomy

Top to bottom, the page has five parts; the hero is today's hero with one added line, everything else is new or reworked.

| Part | Content | Behaviour |
| --- | --- | --- |
| Page title | "Reading" + meta line "{L} languages · {N} books in progress" | Counts only Started books. |
| Hero | Today's hero unchanged (cover 196 px, eyebrow "Currently reading", title, author · reading since, comprehension bar + Mature / In study / To reach 95%, Book details + Boost, Reading position). New: language pill and "· opened {relative time}" beside the eyebrow. | Title and cover link to `/books/<id>`. |
| Also reading | Eyebrow "Also reading · {n}", right-aligned note "Most recently opened · up to 3". Cards in a 3-column grid: cover 88 × 134, language pill + relative time, title (Literata 20 px), author, 8 px bar, "{x}% Mature · {y}% in study", buttons Book details (tinted) and Boost (40 px). | Grid collapses to 1 column on narrow screens. |
| Summary row | `subtle` background, 2–3 mini covers 30 × 46, "**N more books in progress** · {title} {time}, {title} {time}", link "Show in Your books". | Link scrolls to the list with no filter applied. |
| Your books | Heading, segmented language filter "All · N / Deutsch · n / Italiano · n …" (native names, one per language with books), search, status filters, "Most readable first". Rows as today plus "· {language} · {relative time}" in the meta line. Groups: "Started", then "Not opened recently" for Started books older than 14 days. | Language filter = `?lang=`; with 6+ languages the segmented control becomes chips that wrap. |

The header loses the "Study language" select on this page only; the account button keeps its place at the right edge.

## Data needed

The page needs one query across all of the reader's languages instead of one per language; most fields already exist on today's per-language page.

| Field | Per | Status |
| --- | --- | --- |
| `language` (code + native name, e.g. `it` / "Italiano") | book | Exists as the collection; must be returned per book. |
| `status` (Started, Preparing, Needs action) | book | Exists. |
| `started_at` | book | Exists ("reading since"). |
| `last_read_at` | book | **New or to confirm.** Timestamp of the latest Palma sync that changed this book's position (today shown as "from Justin's Palma 2 statistics, 3 minutes ago"). |
| `reading_position` (%) | book | Exists. |
| Comprehension: word occurrences, % Mature, % In study, words to reach 95% | book | Exists, computed per language collection; must be readable across collections in one request. |
| Cover image or generated-cover fallback | book | Exists. |
| Count of Started books per language | reader | New (for the filter labels and page meta line). |

Performance: comprehension figures are the expensive part. Compute them only for featured books plus the visible list page, or serve them from the existing per-collection cache.

## Design tokens and components

Everything comes from the existing Mouseion design system (Lesepult); no new tokens are needed.

| Use | Token / value |
| --- | --- |
| Page ground / cards | `ground` #F5F6F3 / `surface` #FFFFFF, 1 px `line` #DCE0DC, `radius-lg` 16 px, no card shadow |
| Summary row, list group heads | `subtle` #F9FAF8 |
| Language pill | `fill` #EEF1EC background, `text-2` #3A4650, 13 px / 600, `radius-pill` |
| Comprehension bar | 12 px (hero), 8 px (cards): `mature` #0F5E54 then `in-study` #D08A2E on `track` #E6E9E4 |
| Figures | `mature` for Mature %, `in-study-text` #8A520A for In study % |
| Primary button | `ink-blue` #1F4E9E, 46 px, `radius-md` 10 px; one per area (hero only) |
| Card "Book details" | Tinted: `blue-tint` #E8EEF8 with `ink-blue` text, 40 px |
| Covers | `shadow-cover`; generated covers `cover-greek` / `cover-latin` with `on-cover` titles |
| Type | Literata for titles and authors (hero 44 px, card 20 px, list 19 px); Commissioner for interface text; eyebrow 12 px / 600 / 0.08em uppercase |

Spacing: 40 px between page sections, 16 px between cards, 32 px hero padding, 20 px card padding.

## Responsive and accessibility

- **Narrow screens (see the phone mockups):** hero stacks (cover above text, as today); "Also reading" becomes one column; the summary row wraps its link under the text; list rows stack their three columns below 700 px.
- **Language markup:** every book title and author carries its own `lang` (`it`, `de`, `grc`, `la`); the pill's text does too.
- **Bars:** `role="img"` with a label such as "24.2% Mature, 0.9% in study, 74.9% not yet studied"; colours already differ in lightness.
- **Covers:** decorative (`alt=""`, link hidden from assistive tech) because the title next to them is the link.
- **Headings:** h1 Reading; h2 hero title, "Also reading", "Your books"; h3 card titles.
- **Filters:** segmented controls are links with `aria-current` on the active one, as today.
- **Targets:** all buttons and links at least 40 px tall.

## Open questions

- [ ] Does a per-book `last_read_at` already exist, or does the Palma sync need to store it?
- [ ] Header: leave an empty slot where the language select was, or let the header shift between Reading and the other sections?
- [ ] Should "Book details" (and Boost) also switch the study language to that book's language?
- [ ] Is 14 days the right recency window?
- [ ] Pinning a book to a featured slot: now or later?

## Acceptance criteria

- [ ] `/reading` shows Started books from every language; `/de/reading` and `/it/reading` redirect with the language preselected.
- [ ] With the current data (Italian read 3 minutes ago, German 52 minutes ago) the Italian book is the hero and the German book is the only "Also reading" card.
- [ ] With 6 Started books, exactly 1 hero + 3 cards show and the summary row reads "2 more books in progress".
- [ ] A book last read more than 14 days ago never appears as a card, only in the summary row and under "Not opened recently".
- [ ] Language pills appear only when Started books span 2 or more languages.
- [ ] No "Study language" select on `/reading`; it still appears on Study, Corpus and Catalog.
- [ ] Hero, cards and list match the mockups at 1280 px and stack cleanly at 390 px.

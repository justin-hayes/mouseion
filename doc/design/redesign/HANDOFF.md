# Mouseion redesign: implementation handoff

Dec 3, 2026

## Overview

The "Lesepult" redesign changes three things above all: one consistent look built on CSS variables, a shared header with an account menu and a jobs indicator, and clear book states that separate "wait", "retry" and "dead end". Most pages need only template and CSS changes; backend work is limited to book states and jobs (see Book states).

- **Designs:** `designs/` in this folder; rendered in the design canvas https://claude.ai/artifact/8gT4SsYY1yxiqF5UFCuCbm (desktop, mobile and dark).
- **Values:** `tokens.css` / `tokens.json`; design system https://claude.ai/artifact/8Uj6DP5g4vRpRp4n1z7o6U.
- **Principles:** no invented figures; local time (Europe/Berlin) instead of UTC; technical detail (codes, stages, UTC) only behind "Technical details"; reading happens in KOReader, the app has no reader.
- **Sample data:** in the designs every book except "Der ferne Spiegel" is an example. Placeholders sit in square brackets, such as [duration].

## Foundations in app.css

Step one is replacing every colour in `static/app.css` with CSS variables (paste `tokens.css` at the top); after that every page gets dark mode for free.

| Variable | Light | Dark | Used for |
| --- | --- | --- | --- |
| `--ground` | #F5F6F3 | #12181E | Page background |
| `--surface` | #FFFFFF | #1A222A | Cards, header, inputs |
| `--line` | #DCE0DC | #2C3640 | Borders, dividers |
| `--ink` | #16202A | #E8ECEA | Text |
| `--muted` | #4E5B66 | #9AA6AF | Meta lines, labels |
| `--ink-blue` | #1F4E9E | #7FA6E8 | Primary buttons, links, "running" |
| `--mature` | #0F5E54 | #5CC2AC | Known words, done |
| `--in-study` | #D08A2E | #D99A45 | "In study" bars |
| `--in-study-text` | #8A520A | #E0A65A | "In study" as text |
| `--danger` | #A3302A | #F0877F | Errors, remove |
| `--focus` | #16202A | #26323E | The one focus card per page |

- **Dark mode:** `tokens.css` switches on `prefers-color-scheme: dark`, and `data-theme="light|dark"` on `<html>` overrides it (set by the Appearance choice in the account menu, stored in the `mouseion_theme` cookie). In dark, primary buttons use dark text (`--ground`) on `--ink-blue`.
- **Fonts:** Commissioner already lives in `static/vendor/fonts/`. Add Literata (titles, book text, words, Greek), also self-hosted as woff2 with Latin, Latin Extended and Greek subsets.
- **Sizes:** buttons 40 / 46 / 50 px tall, touch targets at least 44 px; cards 16 px radius, buttons 10 px, pills 999 px.
- **Remove:** the blue left border on cards and the green of the old progress bars.

## Shared building blocks

Build these first as template partials. Reference: `designs/Components.dc.html`.

| Block | What it does | Design |
| --- | --- | --- |
| Header | Logo, four sections, study language, jobs pill (only while something runs or fails), account menu | `Header.dc.html` |
| Account menu | Devices & sync, Activity, Reported words, Appearance (System / Light / Dark), Log out (replaces the devices icon and the logout link) | `Header.dc.html` |
| Status pill | One word plus a dot; colour per state group (see Book states) | `Components.dc.html` |
| Comprehension bar | One bar per book: Mature, then In study, the rest empty | `Main.dc.html` |
| Step progress | Three steps (book file, analyse, finish) with percent and time elapsed | `Activity.dc.html` |
| Empty state | Dashed outline, icon, one sentence, one action | `EmptyStates.dc.html` |

- The jobs pill needs the count of running and failed jobs on every page load. With htmx it can refresh itself every few seconds while something is running.
- When a book becomes ready, a short notice appears bottom left ("Der ferne Spiegel is ready to read · View").
- Destructive actions (Revoke, Unlink, Remove) are red text buttons, never large red fills.

## Page by page

| Page | Route | What changes | Design |
| --- | --- | --- | --- |
| Reading | `/de/reading` | Current book as hero with comprehension bar; "Needs your attention" block; book list grouped by state; filter as segmented control (All / Needs action / Preparing); "Open Book" becomes "Book details"; "More actions" becomes a menu | `Main`, `ReadingAttention` |
| Book | `/books/{id}` | Key-figure strip; chapter progress as one row of cells; lookups as quote cards; word list as a real table with state filter; side column for reading time, linked documents, analysis; KOReader hint instead of "Open book" | `Book` |
| Study | `/study`, `/de/study` | Language card with review status and batches left; Acquiring / Maintaining / Paused as a mode switch, not tabs | `Study` |
| Study session | `/de/study` (card flow) | Focus layout without main nav; 10-segment progress; large sentence with marked word; three equal grade buttons with keys 1–3; "Never study …" and "Something wrong with this card?" as quiet links; batch summary at the end | `StudySession` |
| Corpus | `/de/corpus` | Lemma card with form chips; concordance with the keyword in its own column; table-of-contents hits hidden | `Corpus` |
| Catalog | `/catalogs` | One filter bar; language as Greek / Latin buttons; generated covers showing the original title | `Catalog` |
| Devices & sync | `/devices` | Device cards with local times; documents as a worklist with tabs (not linked / several matches / linked); setup guides as three numbered cards; credentials dialog after adding a device | `Devices`, `DeviceAdded` |
| Activity | `/jobs`, `/jobs/{id}` | Renamed Activity; sections Needs attention / In progress / Done, grouped by book; timeline per book; technical table behind a disclosure | `Activity`, `ActivityInline` |
| Sign in | `/login` | Split layout with wordmark and "Learn a language one book at a time." | `Login` |
| New user | `/de/reading` with no books | Three-step checklist (add a book, connect e-reader, learn first words) | `Onboarding` |

One content fix seen along the way: sentence splitting cuts at ordinals, so a study card ends "…die Zeitgenossen des 14." instead of the full sentence.

## Book states and backend changes

Book states are grouped by what the reader can do, and each group has one look; **Needs action** counts Retry, Dead end, Stopped and Maybe stuck (see Open questions). Full catalogue: `designs/BookStates.dc.html`.

| Group | Pill colour | States (from the code) | Main action |
| --- | --- | --- | --- |
| Fine | blue / green | started, to read, finished | none |
| Wait | blue | queued, running, acquisition/preparation incomplete, not analysed yet | Start now (only when no job) |
| Maybe stuck | amber / red | running past a threshold, orphaned job, `analysis_interrupted`, publication failed | Restart / Retry |
| Retry | red | acquisition failed, `analysis_failed`, classical preparation failed; re-analysis failed as an amber warning | Retry |
| Dead end | grey | `AcquisitionSourceFormatUnknown`, `AcquisitionSourceRefused`, `AcquisitionSourceOversize`, `PreparationSourceRefused` | How to push again / Remove |
| Stopped | grey | analysis cancelled | Start again |
| Updates | blue, separate count | analysis update available, main-text update (then `PhaseStale`), `PreparationWithdrawn` | Re-analyse / Review |
| Degraded | no pill | cover pending or unavailable, coverage unavailable | none |

Backend changes, most important first:

1. **Time spent and a stuck threshold.** Reading must know how long a job has run and when that is "longer than usual" (suggestion: twice the typical duration). Today queued and running look the same and never age.
2. **Orphaned jobs on Reading.** Detect them in `ClassifyBookEvidence` (`internal/domain/book_evidence.go:225-262`), not only on the Jobs page.
3. **Publication failed as its own state with Retry.** Today it shows "in progress" forever (`internal/webapp/analysis_evidence.go:5-11`).
4. **Cancelled counts as needs action** (`internal/webapp/analysis_evidence.go:33-44`).
5. **Refuse files over 100 MiB at push.** The server stores at most 100 MiB (`internal/epub/local_file.go:17`) but push accepts 512 MiB, so these files always fail later.
6. **Counts per group** for the attention summary and the header pill; regroup the margin notes in `internal/webapp/library_browse.go:40-174,498-542`.
7. **Copy:** dead-end messages talk about "the pushed file", not "the catalog file".

Not designed on purpose (legacy only or rare): not on the server, no book language, classical catalog unavailable, old KOReader plugin. Pushed-file-missing and `dependency_parsing_unavailable` reuse the dead-end pattern; content unavailable falls back to "Couldn't prepare · Retry".

## Mobile

On phones the header's sections move into a bottom tab bar (Reading, Study, Corpus, Catalog); Book, Activity and Devices are sub-pages with a back arrow instead. Every main page has a mobile design (`*Mobile.dc.html`, 390 px).

- **Breakpoint:** below about 768 px the tab bar replaces the header nav; the jobs pill shrinks to an icon with a count.
- **Lists, not tables:** the book word list and the Devices documents become single-column lists; a row expands on tap to show its actions.
- **Corpus:** the keyword column doesn't fit, so each hit is a sentence snippet with the keyword marked (`CorpusMobile`).
- **Actions:** paired actions sit as two equal-width buttons; study grades sit at the bottom within thumb reach (`StudySessionMobile`).
- **Horizontal scroll** only for chips and lookup cards, never for page content.

## Open questions and assumptions

All questions below were resolved with the owner on Dec 3, 2026.

- [x] **Stuck threshold:** derived from local production data (one 293k-token novel analysed in 567 s; one EPUB acquisition in 0.4 s; no Classical preparation history). Book analysis usually takes "about 10 minutes" and is taking longer than usual after 20 minutes running; EPUB acquisition "under a minute", after 2 minutes; Classical preparation "a few minutes", after 5 minutes (an assumption). Queued jobs never become stuck by time alone; only orphaned detection applies to them. The values live in one table in `internal/domain/book_job.go`; revisit them as analysis history grows.
- [x] **Maybe stuck and Needs action:** **Needs action** counts Retry, Dead end, Stopped *and* Maybe stuck (orphaned job, publication failed, running past the threshold), because the learner has to act or nothing changes. Maybe stuck keeps its own look and copy. This amends the group definition under "Book states and backend changes".
- [x] **Restart while still running:** a job past the threshold whose River job is still alive shows the "Taking longer than usual" hint with no action. The job timeout ends a truly hung job, which then becomes a Retry state. A cancel-and-restart path is out of scope.
- [x] **Study modes:** use the glossary definitions (`CONTEXT.md`, Study status). **Acquiring:** Today offers New-word batches after the reviews. **Maintaining:** reviews and Fluency, no new words. **Paused:** no new words and left out of the cross-language counts; its reviews still fall due. Call the control "Study status", not "mode".
- [x] **Study day:** 5:00 is right, but it is Study's own fixed boundary (`StudyDayStartHour` in `internal/domain/study_day.go`), not the reading-day setting.
- [x] **Fluency layout:** Fluency moves into the Study session's focus layout (grades at the bottom on compact widths) as its own PR after step 7. Done: `FluencyCard` renders inside `StudySession`; see Study session in `components.md`.
- [x] **Credentials dialog:** confirmed; a Device or Calibre password is shown only once, right after creation (`doc/features/devices.md`).
- [x] **Content unavailable:** keep the "Couldn't prepare · Retry" fallback without a dedicated design rather than proving the state unreachable.
- [x] **Reading status:** the domain has **On hold** (ADR 0153), set from KOReader and shown as its own Reading section. Show it as a Fine-group status labelled "On hold" (never "Paused"), beside Started, To Read and Read.
- [x] **Reading feed hint:** the Reading feed lists every Book in Reading that has a Library file. Show the KOReader hint only for such Books; while acquisition runs say "Not available for e-readers yet", and show nothing for Books without a Library file (for example Classical works).

## Suggested order

1. **Variables and fonts** in `app.css`, light and dark at once. Low risk, visible everywhere.
2. **Header and account menu** as one partial on all desktop pages.
3. **Reading and Book** pages, without the new states yet.
4. **Backend: time spent, stuck threshold, orphaned jobs, publication failed.** The biggest gain for users; can start alongside step 1.
5. **Book states on Reading:** attention block, grouped list, filter, then the Activity page that replaces `/jobs`.
6. **Study session**, then Study, Corpus, Catalog and Devices.
7. **Mobile layout** per page, then the onboarding checklist and empty states.
8. **Refuse files over 100 MiB at push** in the Calibre plugin and server, whenever convenient.

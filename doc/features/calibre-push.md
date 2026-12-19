# Calibre push

Status: **Implemented (the plugin's Send to Mouseion; Send as read removed, #3139)** · Date: 2026-12-02

## Motivation

The learner keeps their books in Calibre and wants them in Mouseion without
exporting files by hand. The Mouseion Calibre plugin pushes selected books to
the server with the learner's Calibre library credential (ADR 0144, spec #2934).

## Behaviour

- The plugin adds a **Send to Mouseion** button to Calibre's toolbar with a
  menu of two entries acting on the selected books: **Send to Mouseion** sends
  them, and **Check for Mouseion** reports each book's Main text decision
  without pushing (see [Push check](#push-check)). Settings (address, username,
  password, and whether to check books before sending) come from the plugin's
  configuration. The plugin sends the username
  and the password itself in `x-auth-user` and `x-auth-key`. Mouseion stores
  only the SHA-256 of the password and compares the SHA-256 of the received key
  in constant time.
- Unlike a Device, a Calibre library sends no MD5: a Device's MD5 key is
  KOReader's wire format (ADR 0143), and the plugin has no such constraint. The
  password crosses the tailnet as a Device's MD5 key does (ADR 0009). A Device
  credential is never accepted as a Calibre library credential, in either form,
  and the reverse.
- **Where the plugin keeps the password.** The plugin stores it in the
  operating system's keyring through the `keyring` module Calibre bundles, when
  that module can be imported and the keyring works. When it cannot, the
  password falls back to the plugin's own config file in Calibre's config
  directory (`plugins/mouseion_push_credentials.json`), which is plaintext
  JSON readable by the learner's own account. A password saved to the keyring is
  cleared from that file. The address and username are plain plugin preferences.
- **Test connection** in the plugin's settings runs on a background thread, so a
  slow or unreachable address never freezes Calibre. It reports whether Mouseion
  answered, whether the credential was accepted, and whether a newer plugin is
  available.
- Sending runs in Calibre background jobs, so the GUI stays usable; the job
  can be cancelled from Calibre's jobs list.
- **Check books before sending** (`check_before_send`, default on) makes
  **Send to Mouseion** check each selected book with Mouseion first in that
  job (see [Push check](#push-check)). A book whose Main text is declared by
  landmarks or recognised by the Distributor rule or a Markup convention
  pushes straight away. A check refusal, or an EPUB Mouseion cannot extract,
  is reported in the summary and not pushed. A book without a Main text
  decision is held for the confirmation dialog. With the setting off the
  check is skipped and books push as before.
- When books are held, one dialog on the GUI thread titled **Books without a
  Main text decision** lists each held book's check report in a resizable
  scrolling area, with **The whole book is Main text** unchecked for each
  book, the clickable link **How to prepare an EPUB:**
  `<address>/devices#preparing-epubs`, and **Push checked books** and
  **Cancel** buttons. Checked books push with `main_text_confirmed: true` in
  a second background job, sending the exact bytes the check read; unchecked
  books, and all held books on **Cancel**, are reported as skipped and never
  pushed.
- If the check answers `404`, Mouseion is older than the check: the plugin
  remembers that address for the rest of the Calibre session, checks no more
  books there, and pushes every book unchanged.
- For each book the plugin sends its UUID, title, authors, languages, the
  EPUB format file **unchanged** (no metadata embedding, no conversion) and the
  cover when there is one.
- A network error, or a 502/503/504 answer, is retried after 1, 2 and then 4
  seconds. Rejected credentials from either a check or a push stop the job;
  the rest are reported as not sent.
- A book with no EPUB format is skipped as `no_epub`. The server never sees it.
- A selected EPUB that moved or became unreadable while the job was queued is
  reported for that book and the rest of the batch continues.
- When the job ends, one summary dialog, scrollable for a long report, lists
  every book as added, updated, new file or unchanged, refused with its reason,
  skipped (no Main text decision) or not sent (an EPUB Mouseion cannot
  extract), and shows the clickable Preparing EPUBs guide link when any book
  was not sent.
- **Older plugins.** A plugin from before 0.3.0 does not know the
  `main_text_undeclared` or `not_extractable` refusal reasons. Mouseion still
  refuses the push, but that plugin can only show `Mouseion answered with an
  unexpected response (422).`; updating the plugin to 0.3.0 shows the readable
  reason. A 0.3.0 plugin facing an older Mouseion without the Push check pushes
  as before.

## Identity

A pushed book is identified by the learner plus Calibre's book UUID, whichever
Calibre library sends it, so a second Calibre library of the same learner
reaches the same Book. The first push records a **Calibre-book alias** for the
UUID.

Catalog-entry aliases are retired (ADR 0147). Migration 105 converted the
`urn:uuid:<that UUID>` alias of a Book added from a Calibre-Web Catalog entry
before the retirement into the Calibre-book alias for the same UUID, and
migration 125 removed the alias type. A push therefore matches only a
Calibre-book alias; Catalog entries can no longer be added. Another learner's
Books are never matched.

## Placement

- A book Mouseion has not seen becomes a **To Read** Book. A push never places
  a Book as Read: to record a pushed Book as read, the learner uses **Mark as
  previously read** in Reading (ADR 0144, amendment of 2026-12-02).
- A push from a plugin older than 0.2.0 may carry `as_read`; the server ignores
  it, so such a push places the Book as above. Test connection tells the
  learner a newer plugin is available.
- A Book in Reading **keeps its place**, whatever its bucket, including being
  the Current reading: only its metadata and file change. A language
  correction gives the Book its new language, and the old language promotes
  another Started Book: one with a qualifying Reading day first, otherwise the
  most recently read.

## Results and refusals

A push answers `200` with `{"result", "book_id"}`:

| Result | Meaning |
|---|---|
| `added` | A new Book was created. |
| `new_file` | A known Book gained a changed file, kept as its pending Library file. |
| `updated` | The Book already held the file, and its metadata or provenance changed. |
| `unchanged` | Nothing changed (a retry). |

Pushes are idempotent on the Calibre UUID and the file's SHA-256: a file equal
to the Book's current or pending Library file is never new. Preparation is
submitted for a new Book and a new file; a repeat push of an already-prepared
Book starts no job.

A push answers `422` with `{"reason"}` when it is refused (`413` for
`file_too_large`, whose body is the same `{"reason": "file_too_large"}`; the
plugin reads either status); `reason` is
`language_missing`, `language_multiple`, `language_english`,
`language_not_ready`, `language_unknown`, `file_too_large`, `not_epub`,
`main_text_undeclared` or `not_extractable`.
`ambiguous_book` remains in the plugin's reason vocabulary but the server no
longer sends it: only a Calibre-book alias can match, and an alias names one
Book. A refused push creates and
changes nothing: no Book, file, metadata or cover. The pushed file may be at most
100 MiB, the same limit the server applies when it keeps a file, so an
accepted file never ends as an oversize dead end. When the EPUB is over the
limit the server discards the rest of the upload, up to a fixed bound, before
answering `413`, so the plugin reads the reason. The plugin checks the size
first and does not send a file over 100 MiB; it tells the learner the file is
over 100 MiB and was not sent.

`not_epub` means the upload is not a ZIP with a `mimetype` entry holding
`application/epub+zip`, the same container check the EPUB import applies; the
entry may sit anywhere in the ZIP.

**Main text guard (ADR 0205 §2).** A push whose file is new for its Book — its
bytes differ from the Book's current Library file, or the Book has no Library
file yet — is refused with `not_extractable` when Mouseion cannot extract the
file at all, whatever the confirmation says, or with `main_text_undeclared`
unless the file has a Main text decision: declared or recognised by the same
decision the Push check reports, or confirmed by the push metadata's
`"main_text_confirmed": true`. The extraction refusal runs first, so
`main_text_undeclared` applies only to extractable files, and a confirmation
never overrides `not_extractable`. A push whose bytes equal the Book's current
Library file needs no decision and no confirmation, and the same-bytes
exemption applies to an unextractable file too. A confirmed push records the
confirmation time on the Library file it creates (`main_text_confirmed_at`,
ADR 0205 §5), kept when that pending file becomes current; nothing reads it for
analysis. The confirmation belongs to the file it was given for, so a later,
different file needs its own decision or confirmation.

## Push check

`POST /calibre/v1/books/check` reports what a Push would decide for one file
without writing anything (ADR 0205 §7). It sits beside `POST /books` behind
the same Calibre library credential and takes the same multipart body: a JSON
metadata part and the EPUB part. A cover part is ignored. It applies the
push's size limit, container check and language checks, answering their
refusals the same way, then answers `200` with the report:

| Field | Meaning |
|---|---|
| `epub_version` | The package `version` attribute whenever the package document was readable, including when extraction then failed; empty when the package could not be read. |
| `extractable` | Whether Mouseion can extract the file at all. |
| `extraction_failure` | Present only when `extractable` is `false`: `no_rootfile` (`container.xml` names no package rootfile), `no_package` (the package document can't be read), `no_identifier` (the package metadata has no identifier), `no_readable_text` (the spine has no readable XHTML content) or `malformed` (anything else). `undeclared_reason` stays `not_extractable`. |
| `main_text_decision` | `declared` (one unambiguous EPUB 3 `bodymatter` landmark, whose selected run is non-empty), `recognised` (Distributor text or a Markup convention removes Ancillary text) or `none`. A confirmation is a push input, never a check output. |
| `main_text_source` | `landmarks`, `distributor`, `markup_convention` or `whole_snapshot`; landmarks win when more than one rule applies. |
| `undeclared_reason` | Present only when the decision is `none`: `ambiguous_bodymatter`, `main_text_empty`, `epub2_guide_declares`, `epub2`, `no_bodymatter` or `not_extractable`. |
| `same_as_current_library_file` | True when the file's bytes equal the current Library file of the Book reached by the push's Calibre UUID. Re-pushing those bytes needs no decision (ADR 0205 §2), so Send pushes the file without holding it. |
| `units` | Each readable unit in extraction order: `title` (the first navigation label, else the title extraction resolved), `characters` (rune count) and `main_text` (whether Main text selection analyses it). Empty when extraction fails; every unit is `true` when the decision is `none`. |

The check still reports the file's own decision and source when
`same_as_current_library_file` is true; it is the push admission that the
same-bytes rule exempts.

A check creates no Book, keeps no file or cover and submits no job. It also
ignores a cover part without decoding or normalizing it. The plugin's **Check
for Mouseion** runs the check for each selected book in one background job that
can be cancelled between books and fetches no covers from Calibre. It shows one
scrollable dialog: each book's decision or reason, the EPUB version, the
sections it would analyse and leave out, why an EPUB could not be read, or a
refusal, ending with the clickable link to the **Preparing EPUBs** guide
(`<address>/devices#preparing-epubs`). A server that answers `404` is older
than the check; **Check for Mouseion** says it cannot check books yet, while
**Send to Mouseion** falls back to pushing every selected book as before, and
the plugin remembers that server for the rest of the Calibre session.

## Library files

Mouseion keeps the EPUB exactly as pushed, the **Library file**, in the
S3-compatible object store under `library-files/<sha256>` (ADR 0199); the
database records its SHA-256 and other metadata rather than the bytes, and
backups must cover the bucket together with the database. A Book has at most
one **current** Library file (the one its content revision was prepared from)
and one **pending** one (a pushed file not yet prepared). A new file replaces
any pending file; pushing the current file back cancels a pending one.
Preparation imports the pending file, which then becomes current and
**supersedes** the previous one. A superseded or cancelled
file's object is not deleted inline; it waits for the scheduled cleanup job
that removes unreferenced objects (ADR 0199 §5). Its Document digest stays
recorded on the content revision, so a copy already on a device still links.

## Metadata ownership

Once a Book has been pushed, pushes alone own its title, author and cover:
Add from the Catalog and I've read this no longer change them.
Calibre's title, authors (joined with " & ") and language are the Book's on
every push. The cover is normalized under the Catalog cover bounds and stored
with the push, in the same transaction, so a refused or failed push changes no
cover. **A push without a usable cover keeps the previous pushed cover**; it
does not clear it. A pushed Book never shows a Catalog entry's cover: with no
pushed cover it shows its Title plate, and a later sync's cover does not appear.

## Preparation and Retry

A push is accepted once the file is kept and the Book exists. EPUB preparation
then runs in the background from the Library file and prepares the Book whatever
its bucket, so a Read or Previously read Book gains its text too.
Its failures are Book preparation failures in Reading, and **Retry** works from
the kept file. A missing object in the store is recorded as
`library_file_missing`; any other object-store failure is an ordinary job
error.

## In Mouseion

- The **Devices & sync** page lists each Calibre library as a card beside the
  KOReader Devices, with its last push in local time and a Revoke access button
  behind a confirmation. A **Connect a Calibre library** form adds one and shows
  the username, password and Mouseion address once, in a dialog (see
  [`devices.md`](devices.md#the-credentials-dialog)). The **Calibre plugin** setup
  guide (anchor `#calibre-plugin`) has the plugin download link with its version
  and the steps (install the zip through Preferences, Plugins, Load plugin from
  file; restart Calibre; enter the address, username and password; Test
  connection). The card also links to the **Preparing EPUBs** guide. Revoking
  stops that library's pushes and changes nothing else.
- The **Preparing EPUBs** setup guide (`#preparing-epubs`) explains that
  Mouseion analyses a book's main text and Study quotes only main text read,
  and gives the Calibre steps for checking the EPUB version, upgrading EPUB 2
  to EPUB 3, setting the main text and back matter semantics, pushing again,
  and downloading the new file from the Reading feed. Its Pitfalls disclosure
  covers re-polishing, an added `isbn:` identifier, KOReader's old file, and
  words whose text a push leaves out.
- The **Devices** page also has a **Reading feed (OPDS)** setup guide with the address
  (`http://<host>/opds`) and the KOReader steps for adding it as an OPDS
  catalog with a Device's username and password and syncing it (Sync catalog,
  a sync folder, "max files" raised or Force sync once). The feed is one list, newest
  join first, of every Book in Reading with a current Library file, each labelled
  **Currently reading**, **Started**, **On hold**, **To Read** or **Read** from
  the worked-out reading state, and serves that file unchanged.
- The **Book detail** page shows "Pushed from <Calibre library> on <date>" for a
  pushed Book, and names each Device whose latest report came after the current
  Library file became current under a digest the current revision does not
  accept, with how many of its Read spans from that copy aren't counting and a
  link to how to replace the Book on it.

## The shared contract fixtures

`calibre-plugin/contract/*.json` is one file per result and refusal: the
`setup` pushes that put the server in the right state, the `request`
(metadata and a named test EPUB), and the expected `status` and `answer`. The
plugin's tests (`calibre-plugin/tests/test_push.py`) check that the request the
plugin builds equals the fixture's request and that the answer is read as that
result or refusal. The Go integration test
(`internal/calibrepush/contract_integration_test.go`) replays every fixture
against the push handler. A change to the wire format must change the fixtures,
which fails whichever side was not updated.

## Non-goals

No format conversion, no non-EPUB formats, no metadata embedding.

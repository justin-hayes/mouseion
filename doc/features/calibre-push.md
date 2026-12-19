# Calibre push

Status: **Implemented (the plugin's Send to Mouseion; Send as read removed, #3139)** · Date: 2026-12-02

## Motivation

The learner keeps their books in Calibre and wants them in Mouseion without
exporting files by hand. The Mouseion Calibre plugin pushes selected books to
the server with the learner's Calibre library credential (ADR 0144, spec #2934).

## Behaviour

- The plugin adds a **Send to Mouseion** button to Calibre's toolbar, acting
  on the selected books. It has no menu. Settings (address, username,
  password) come from the plugin's configuration. The plugin sends the username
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
- Sending runs as one Calibre background job, so the GUI stays usable; the job
  can be cancelled from Calibre's jobs list.
- For each book the plugin sends its UUID, title, authors, languages, the
  EPUB format file **unchanged** (no metadata embedding, no conversion) and the
  cover when there is one.
- A network error, or a 502/503/504 answer, is retried after 1, 2 and then 4
  seconds. Rejected credentials stop the job; the rest are reported as not sent.
- A book with no EPUB format is skipped as `no_epub`. The server never sees it.
- When the job ends, one summary dialog lists every book as added, updated,
  new file or unchanged, or refused with its reason.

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
`language_not_ready`, `language_unknown`, `file_too_large` or `not_epub`.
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
  connection). Revoking stops that library's pushes and changes nothing else.
- The **Devices** page also has a **Reading feed (OPDS)** setup guide with the address
  (`http://<host>/opds`) and the KOReader steps for adding it as an OPDS
  catalog with a Device's username and password and syncing it (Sync catalog,
  a sync folder, "max files" raised or Force sync once). The feed is one list, newest
  join first, of every Book in Reading with a current Library file, each labelled
  **Currently reading**, **Started**, **On hold**, **To Read** or **Read** from
  the worked-out reading state, and serves that file unchanged.
- Next to the Calibre plugin card, the **Devices** page has a **Preparing EPUBs**
  setup guide (anchor `#preparing-epubs`). It explains why EPUB 3 with set
  semantics matters — the Book's **Main text** and the **Ancillary text**
  Mouseion leaves out, and that Study quotes only the Main text the learner has
  read — and the Main text decision a push needs: **declared** by an EPUB 3
  landmark declaration that is one unambiguous `bodymatter` start with a
  non-empty selected run, **recognised** by the Distributor text rule or a
  recognised Markup convention, or **confirmed** as the whole file. It gives
  the Calibre steps to check the EPUB version (`Edit book`, the package `.opf`
  file — often `content.opf`, named in `META-INF/container.xml` — and the
  `version` attribute), upgrade EPUB 2 to EPUB 3 (`Polish books` with
  **Upgrade book internals**, or `Edit book` → Tools → **Upgrade book
  internals**; Polish books works on EPUB, AZW3 and KEPUB, and with Calibre's
  save-original option on it normally keeps an `ORIGINAL_EPUB`, though an
  existing one becomes the input to a later polish rather than being replaced,
  so check or back up originals), set semantics at XHTML file boundaries
  (`Edit book` → Tools → **Set semantics**, **Text** for the Main-text file
  and the back-matter types Bibliography, Index, Glossary and Colophon for
  separate back-matter files where present, without putting both in one file
  because Mouseion ignores landmark anchors), push again (when the extracted
  text changes, a re-push starts a new analysis automatically; a change that
  leaves it unchanged, such as metadata, cover or images only, can keep the
  existing analysis; the guide also says what a re-push does to Study words
  and that old Read text does not carry, so new sentences become Read text
  only when read again and reported), replace the book on a Device from the
  Reading feed once preparation promotes the new file (including KOReader's
  long-press → **Reset** workaround when a file is overwritten in place), and
  move the publisher's identifier back ahead of Calibre's `isbn:` identifier
  in the package `.opf` when the first non-blank `<dc:identifier>` changes. It
  states that Mouseion reads EPUB 3 landmarks only and does not read the
  EPUB 2 `<guide>`.
- The **Book detail** page shows "Pushed from <Calibre library> on <date>" for a
  pushed Book.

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

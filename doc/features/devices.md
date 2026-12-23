# Devices

Status: **Implemented (adding, listing, KOReader login, revoking, progress sync, the KOReader plugin with Lookups, Highlights, reading statistics, Read spans and Book status, Document links, and Calibre libraries)** · Date: 2026-12-04

## Motivation

The learner reads on a KOReader e-reader and wants Mouseion to see that
reading without putting the account password on the device. A **Device** is a
named credential with its own username and password that device protocols
accept instead (ADR 0143, spec #2868).

## Goals

- Add a Device by name from **Devices & sync** in the account menu.
- Show its generated username, its password and the `/kosync` server address
  once, right after adding it. The password is never shown again; a lost one
  means adding another Device.
- List the learner's Devices with name, username, when each was added and when
  it was last seen (Never until it first logs in). A learner sees only their own.
- Log in from KOReader with the Device's credential, and refuse anything else.
- Revoke a lost or retired Device so its credential stops working at once.

## Behaviour

- The name is trimmed, non-empty and at most 60 characters. A refused name
  keeps what was typed.
- The username is a slug of the name plus a short random suffix, such as
  `palma-k3f9`. The password is four groups of four lower-case letters and
  digits, such as `k3f9-m2xq-7bnd-hw4t`, without easily confused characters.
- Only a SHA-256 of KOReader's MD5 key is stored; the password cannot be
  recovered from Mouseion.
- The server address is `http://<host>/kosync` or `https://<host>/kosync`,
  matching the scheme and host the learner is using. Mouseion is meant for the tailnet over plain HTTP (ADR 0009).
- Every listed Device shows a status badge, Active or Revoked; a revoked Device
  stays listed.
- **Revoke** on an active Device is a CSRF-protected POST behind a confirmation
  (a native disclosure that says what stops working and that it cannot be
  undone), opened from a red text button, never a red fill. It keeps all data,
  and recovery is adding a new Device. It sets the revocation time and returns to
  the list with a message.
- The credential is shown in a dialog (see "The credentials dialog") with the
  Mouseion address the plugin takes, the username and the password, and, behind a
  disclosure, KOReader's built-in Progress sync steps: Progress sync, Custom
  sync server, Login.
- Every time on the page (last sync, last push, "last pushed") is Europe/Berlin
  local time, such as "Today, 07:22" or "Dec 1, 14:05". UTC appears only behind a
  card's **Technical details** disclosure.

## The credentials dialog

Adding a Device, or a Calibre library, answers with the Devices page itself and a
dialog over it: "<name> is ready", the Mouseion address, username and password
each with a **Copy** button, the warning "This password will not be shown again."
with what to do if it is lost (revoke and add again), a link to the plugin
download and a **Done** link back to `/devices`. The password is never shown on a
later load, and nothing is cached (`Cache-Control: no-store`).

The dialog is a native `<dialog>` rendered open, so without JavaScript it is an
inline card: the password is plain, selectable text, the Copy and Close buttons
stay hidden, and Done is an ordinary link. With JavaScript (`static/devices.js`)
it opens as a modal, focuses its title, reveals Copy (when the browser has a
clipboard) and Close, and on Escape or Close removes the dialog, and the password
with it, from the page and returns focus to the page.
- The page and the add response are served with `Cache-Control: no-store`.

## KOReader login

In KOReader open **Progress sync**, choose **Custom sync server** and enter
`http://<host>/kosync`, then choose **Login**. Enter the Device's username and
password exactly as shown when it was added, and press Login. KOReader sends
the username and the MD5 hex of the password in `x-auth-user` and `x-auth-key`
on every request. To let Mouseion suggest a Book for an unlinked document, also
turn on **Progress sync** > **Send document metadata** (off by default).

- `GET /kosync/users/auth` answers `200 {"authorized":"OK"}` for a valid
  credential. An unknown username, a revoked Device and a wrong password all
  answer the same `401 {"code":2001,"message":"Unauthorized"}`.
- KOReader's **Register** (`POST /kosync/users/create`) is always answered
  `402` without reading the request body; Devices are added only on the Devices page.
- `/kosync` takes only a Device credential. The account password and the
  browser session never open it, and a Device credential opens no web page.
- A successful login records last seen, at most once a minute per Device, and
  the Devices page shows it.
- `Accept: application/vnd.koreader.v1+json` is accepted; a missing or
  different `Accept` is served rather than refused.

### Tailscale notes

Mouseion is reached over the tailnet, so the e-reader must stay connected:

- On Android, keep **Private DNS** on Automatic or Off; a fixed Private DNS
  host stops tailnet names from resolving.
- Exempt Tailscale from battery optimisation so Android does not stop it in
  the background.

## KOReader plugin

The Devices page has a **KOReader plugin** setup guide, the first of four
cards under **Set up**, beside **Reading feed (OPDS)**, **Calibre plugin** and
**Preparing EPUBs**, with a download of the Mouseion plugin (`GET /devices/koreader-plugin.zip`, session-authenticated) and
its version. The **Preparing EPUBs** guide (`#preparing-epubs`) tells the
learner how to mark a book's main text in Calibre, so Mouseion analyses only
the work itself and keeps a foreword, introduction or edition notes out of
Study. The zip holds one `mouseion.koplugin/` folder, packed from files
embedded in the server so it always matches the version the server expects.

1. Unzip it and copy the `mouseion.koplugin` folder into `koreader/plugins/` on
   the device, then restart KOReader.
2. Open **Tools**, then **Mouseion**, and enter the Mouseion address, and the
   username and password of a Device added above. The plugin keeps them in
   KOReader's settings and sends the username and the MD5 hex of the password
   as `x-auth-user` and `x-auth-key`, as kosync does.
3. Choose **Test connection**. The plugin calls `GET /koreader/v1/plugin`
   and reports that it connected, that Mouseion refused the credential, or that
   Mouseion could not be reached.

When an EPUB's file was replaced in place on the Device, the plugin refreshes
the saved Document digest when the document opens, so a replaced book needs no
reset. The refresh happens when the saved digest differs and the file is
readable and a digest is computed: the plugin saves the fresh digest and
flushes the document settings, so KOReader's progress sync (which reads the
saved digest only in its default Binary checksum mode; Filename mode hashes the
file name instead) and Mouseion reports queued after the refresh name the file
actually on the Device. When the saved digest cannot be read or no digest can
be computed, the saved digest is left alone. A failed flush leaves the fresh
value in memory for this session but does not persist it for the next open.

### Pushed files

The KOReader plugin never uploads Book files, so it has no size check. The
Calibre plugin does (see [calibre-push.md](calibre-push.md)): a pushed file may
be at most 100 MiB, the same limit the server keeps files to, and the server
refuses a larger one with `413` and `{"reason": "file_too_large"}`, creating no
Book.

### Updating the plugin

The Devices page shows the plugin version beside the download. The plugin
compares its own version (`MAJOR.MINOR.PATCH`, compared number by number) with
the `expected_version` from `GET /koreader/v1/plugin`. It asks on **Test
connection** and, otherwise, when a book opens and a day has passed since the
last ask. When it is older, KOReader shows **Mouseion plugin update available**,
at most once a day. To update, download the zip again, replace the
`mouseion.koplugin` folder and restart KOReader. The notice is only a signal:
an older plugin keeps capturing and sending Lookups, but only a plugin of version
0.2.0 or later sends reading statistics, only 0.3.0 or later sends Highlights,
only 0.4.0 or later records Read spans, only 0.5.0 or later reports Book
status and only 0.6.0 or later reports a Book KOReader has no status for as
Reading.

The Devices page also tells the learner when a Device reads without recording it.
A Device that sent Page visits in the last seven days and no Read span in the
same seven days shows **Update the Mouseion plugin on this Device to record what
you read.** A revoked Device never shows it. It is advisory: the Device keeps
syncing, and the notice goes away once it sends a Read span.

`GET /koreader/v1/plugin` answers `{"expected_version": "<version>"}` for a
valid Device credential and the same `401` envelope as kosync otherwise. It
takes no session and no CSRF token, and a Device credential opens no web page.

## Lookups

The Mouseion KOReader plugin sends every dictionary lookup the learner makes in
an EPUB. In a document reader it handles KOReader's `WordLookedUp` event for
EPUB documents only (ignoring Vocabulary Builder's manual add, which fires it
again for a word already looked up), and reads the document's partial MD5 from the document
settings (a lookup in a document without one is skipped), the selected text and
its 15-word context either side from the highlight module, and the document's
title and authors. The handler only appends the event to a queue kept in the
plugin's settings directory (`mouseion_queue.lua`) and makes no network call, so
a lookup is never slowed.

A few seconds after the last lookup, when the network is up, the plugin sends
the queue in batches of 50 (`POST /koreader/v1/lookups`, with the Device
credential). Events leave the queue only once Mouseion settles their batch:
accepts it, or refuses it for good (below).
The plugin never turns Wi-Fi on. The body is JSON with `documents` (`digest`,
`title`, `authors`) and
`lookups` (`digest`, `word`, `selection`, `context_before`, `context_after`,
`looked_up_at` in Unix seconds). It is bounded: at most 200 lookups per batch,
a word of at most 256 characters, a selection of at most 1,024, a context of at
most 2,048 each side, and a body of at most 1 MiB. Mouseion answers
`200 {"accepted": n, "duplicates": n}`, `400` for a malformed batch (413 for a
body over the cap) and `401` without a valid credential. A Lookup with the same
learner, digest, word and time as one stored is a duplicate, so a resend after a
dropped connection records it once, while looking a word up again is a second
Lookup.

### Offline queue

The queue file survives closing or restarting KOReader, so Lookups made offline
are sent later. The plugin also sends when the device resumes and when Wi-Fi
connects, each once the reader is idle, and never asks to turn Wi-Fi on. A send
request waits at most 3 seconds per network step and 6 in all, and an
automatic send stops after about 10 seconds and goes on when the reader is
idle again, so an unreachable or slow Mouseion cannot hold up reading. After a network failure the automatic sends back off,
from 1 minute doubling to 15, until a send succeeds or Wi-Fi reconnects. What
happens to a queued Lookup depends on the answer:

- `200` with Mouseion's JSON answer (`accepted` and `duplicates`): removed from
  the queue. A `200` with any other body, such as a captive portal's page, is
  treated as unreachable and keeps the Lookups.
- Network failure, `5xx`, `408` or `429`: kept for the next send.
- `401`: kept, and the menu reports that Mouseion refused the username or
  password.
- Any other `4xx` that carries Mouseion's error envelope (`{"code", "message"}`,
  such as `400`, `413` or `422`): Mouseion will never accept it, so a refused
  batch is split, and a Lookup refused on its own is dropped and written to
  KOReader's log. A Lookup that cannot be encoded is dropped the same way. A
  `4xx` without the envelope (a proxy's `403`, a `404` from a wrong address)
  says nothing about the Lookups and keeps them like an unreachable server.

**Tools > Mouseion** shows how many Lookups are waiting. **Send now** sends them
at once, ignoring the backoff, and says whether Mouseion accepted them, refused
the credential or could not be reached.

Lookups are kept under their Document digest, not a Book. A Book's Lookups are
those of its linked digests, so a Lookup from a document that is not linked yet
is kept and appears on Book detail once the document is linked, and
unlinking a confirmed link takes its Lookups off the Book without moving data,
and linking the document again brings them back. Lookups sent for a document the
learner has dismissed (see "Unlinked documents") are dropped, but counted as
accepted so the plugin does not resend them; ones sent before the dismissal stay
under the digest, which no Book can show. A
revoked Device's Lookups stay, under its name. Book detail lists them in a
**Lookups** section, newest first and 20 to a page: one card per looked-up
occurrence, so a word looked up again at the same occurrence, whichever word was
sent, is one card that takes its date, Device and strings from its newest
Lookup. Each card shows the selection (or the word) emphasised in its context,
the word when it differs, the Device and the date. Counts count each occurrence
once too: a Vocabulary row's "looked up N×" and the Study evidence page's
Lookups. A dictionary retry therefore counts once, not twice.
The section is absent when the Book has no listable Lookup, which includes
every stored one being a resolved occurrence with no word. For a Book with a
current completed analysis, each Lookup is also tied to the word the learner
selected in its sentence: the list then shows the sentence with the surface
emphasised and the word, linked to its Concordance. A proper noun, a particle
or an excluded occurrence is no word and is not listed at all, so a later Lemma
correction brings it back; a Multiword Lookup is listed while at least one of
its words is a word. A Lookup that could not be tied keeps its raw strings and
says why, with "Needs the Book's text: add it to To Read" for a Book that has
no text. How a Lookup resolves is in
[`reading-workflow.md`](reading-workflow.md#lookups-resolve-to-a-word-in-the-books-text). A Lookup is a signal only: it
never adds a word to Study and is never evidence a word is known, but it may
order new words and help choose the sentence that introduces one (ADR 0156). It
never changes Study progress, scheduling or grading.

### Earlier Vocabulary Builder words

On the first successful connection for a server and username, the plugin also
sends the words KOReader's Vocabulary Builder already holds, once. Each word
becomes a Lookup with its context, its highlight as the selection (or the word
itself) and its stored time as the time of the Lookup. A word is matched to its
book by the book's title (or file name) in KOReader's reading history, and only
EPUBs count; a word whose book is not on the device is not sent, and the plugin
says how many it left out. The backfill never reads Vocabulary Builder's review
fields, never changes Study progress, scheduling or grading, and is skipped when
the database is missing or its
schema is newer than the plugin knows (it tries again on a later connection). It runs when Test connection succeeds or
the daily version check does, so it may wait up to a day after an upgrade. A
word also sent live with the same time is stored once.

## Highlights

The Mouseion KOReader plugin (version 0.3.0 or later) sends the passages the
learner highlights in an EPUB (spec #2895). A Highlight is a signal only: it is
kept under its Document digest and changes nothing in Study, the Current
reading or Reading history.

In a document reader the plugin handles KOReader's `AnnotationsModified` event
for EPUB documents only and reads the document's annotations in memory. It
queues an upsert for each Highlight it has not sent: an annotation with no
`pos0`/`pos1` range (a page bookmark) is skipped, as is a document with no
partial MD5. The handler only appends to the same persisted queue as Lookups
(each event carries a `kind`; an event with none is a Lookup, so a queue
written before 0.3.0 still drains) and makes no network call, so highlighting
is never slowed. Each upsert carries the digest, the key (KOReader's `datetime`
for the annotation), the created and updated times as RFC 3339 with the
device's UTC offset, `pos0`, `pos1`, the text, `text_edited`, the note, the
chapter, `drawer` and `color`. The plugin keeps, per digest, a snapshot of the
Highlights Mouseion accepted: each key and a hash of the fields sent. It moves
only once the server accepts the event, so a failed send leaves it alone.
The plugin cuts every bounded field, the title and authors included, to the
server's limits before queueing. A Highlight the server refuses on its own is
dropped and its state remembered, so it is not queued again at every close until
it changes. Deletes are queued only once the reader is ready, so an annotation
list that has not loaded yet never deletes the Highlights. The earlier-Highlights
backfill reads one book per scheduled tick, so the reader stays responsive.

The plugin sends a run of Highlight events (at most 25, upserts and deletes in
queue order) to `POST /koreader/v1/highlights` with the Device credential,
through the same idle trigger, backoff and budget as Lookups. The body is JSON
with `documents` (`digest`, `title`, `authors`), `upserts` and `deletes`
(`digest`, `key`). Bounds: a body of at most 1 MiB, 200 documents, 500 upserts
plus deletes, a key of 64 characters, `pos0` and `pos1` of 2048, text and note of
16384, chapter of 1024, `drawer` and `color` of 32. A batch outside them, or with
a digest that is not 1 to 64 letters, digits or underscores, is refused whole
with `400` and the error envelope (`413` when the body exceeds 1 MiB). The answer is `200 {"upserted": n,
"deleted": n}`, `401` without a valid credential. An upsert replaces the
Highlight with the same owner, digest and key, so a resend is idempotent. A batch's
deletes are applied after its upserts, so an upsert and a delete of one key in a
batch leave nothing. A delete removes the owner's Highlight with that digest and
key; one of a Highlight not stored is a no-op, and `deleted` counts only the
Highlights it removed. A Highlight of
a dismissed digest is dropped and counted as upserted, as a Lookup is. The batch's
documents are registered as for Lookups.

### Edits sync

An edit made on the device updates the stored Highlight; it never adds a second
one. The plugin compares each annotation with the snapshot (its key and a hash of
the fields it sends) on `AnnotationsModified`, when a document closes and when
the device suspends, and queues an upsert with the same key for each one that
changed: an extended or shrunk range (`pos1`), an edited note, or edited text
(`text_edited`). KOReader does not broadcast a text edit, so the close and
suspend checks are what find it. A Highlight already queued in the same state is
not queued again, and the snapshot moves to the new hash only once the server
accepts the upsert, so after a failed send the next check queues it again. The
upsert replaces the stored Highlight whole: every field it carries and the
sending Device (the last applied wins), with a new received time.

### Deletions sync

A Highlight deleted on the device is deleted in Mouseion. On the same checks, the
plugin queues a delete (the digest and the key) for each key in the snapshot, or
waiting in the queue as an upsert, that the document no longer has. A delete
already waiting is not queued again, and a Highlight that returns before its
delete is sent is queued as an upsert again. A reader that reports no annotations
list queues no deletes. The snapshot forgets the key only once the server accepts
the delete. A deletion never changes Study progress, scheduling or grading.

A Book's Highlights are those of its linked digests, so linking or unlinking
moves no data. **Book detail** shows them in a **Highlights** section below
Lookups, paged 20 to a page. A Highlight found in the Book's analysed text comes
first, in the Book's order (spine item, then place in it); the rest follow by
creation time, each saying why it was not found (see
[Highlights resolve to the sentences they cover](reading-workflow.md#highlights-resolve-to-the-sentences-they-cover)).
Each shows the text as a quotation, the note, the chapter, the Device and the
date. The section is absent when the Book has none.
A revoked Device's Highlights are kept under its name.

Dismissing an Unlinked document drops its Highlights as it drops its Lookups:
none sent after the dismissal is stored, and the plugin is told they were accepted, so it does not send
them again. Unlinking a confirmed link takes that digest's Highlights off the
Book without deleting them; linking the digest again brings the same Highlights
back.

### Earlier Highlights

The Highlights already on the device reach Mouseion without the learner
highlighting again. On the first successful connection for a server and
username (a successful Test connection, or the daily update check), the plugin
reads the settings file of every EPUB in KOReader's reading history, wherever
KOReader keeps it (beside the book, in the docsettings folder, or by content
hash), and queues an upsert for each Highlight under `annotations`. It records
that this is done, per server and username, so it runs once.

The settings file is a Lua table, and the plugin parses it as data: it is never
loaded or run, and a file that holds anything other than literals is skipped.
A book with no settings file, or one that is missing, unreadable or cut short,
is skipped without a message, and the rest go on. Page bookmarks (no xpointers)
and books that are not EPUBs are left out. The queue carries the same upserts a
new Highlight does, so they are sent in the same batches, and the snapshot is
updated only once the server accepts them.

A book opened for the first time since the plugin was installed has no snapshot,
so when its reader is ready the plugin reconciles it against an empty one and
queues all its Highlights, as the backfill would. Sending a Highlight Mouseion
already holds replaces it by key and stores nothing twice, so the backfill, the
first open and a resend can overlap. Like Lookups, a backfill sends data only
and changes nothing in Study.

## Reading statistics

The plugin also sends the reading statistics KOReader already keeps, so Mouseion
knows how long the learner reads a Book. It reads `statistics.sqlite3` (schema
`20221111`) in KOReader's settings directory, read-only through KOReader's
SQLite binding: it never writes to the database, never calls the statistics
plugin, and Mouseion never parses an uploaded SQLite file. It joins
`page_stat_data` to `book` and sends each **Page visit** (the page, the page
count of the layout at the time, the start time in Unix seconds and how many
seconds the reader stayed) with its document's title, authors, language and page
count.

- **Cursor.** KOReader keeps visits in memory and writes them every 50 page
  turns, on close and on suspend, so a row can arrive with a start time older
  than rows already sent. The plugin therefore reads past the SQLite rowid of the
  last row Mouseion settled, kept per server and username, and moves it only once
  the server accepts a batch.
- **Backfill.** On the first connection for a server and username the cursor
  starts at rowid 0, so the learner's whole statistics history is sent, in
  batches of 500 under the same queue and network rules as live visits. Later
  connections continue from the cursor. An interrupted backfill resumes from the
  last accepted batch, and a batch sent twice records each visit once, so years
  of earlier reading reach Mouseion without duplicates. The backfill waits for a
  readable statistics database and tries again on a later connection otherwise.
- **Reset on the device.** Before each send the plugin checks that the row at its
  cursor (rowid, digest, page and start) is still there. If the learner reset or
  deleted statistics in KOReader and the row is gone or another row reuses its
  rowid, the plugin starts again from rowid 0 and sends everything it finds; the
  server records each visit once, so nothing is counted twice. Resetting
  statistics on the device keeps what Mouseion already has: deletions are never
  mirrored.
- **When.** On resume, on network connected, on **Send now**, and a few seconds
  after a document closes and after the device suspends, so KOReader has written
  its rows first. It never reads during a page turn and never turns Wi-Fi on.
  Batches of 500 visits go out while the network is up; after a network failure
  the automatic triggers wait out the same backoff as Lookups.
- **Which rows.** Rows whose book has no md5 are skipped, and so are documents
  that KOReader's reading history shows are not EPUBs. A digest absent from
  reading history is sent, since many earlier books are no longer on the device.
  Rows Mouseion would refuse (a page outside 1 to the page count, a duration
  outside 1 to 86,400 seconds, an unreadable digest) are skipped and counted in
  KOReader's log, so one bad row never gets a batch refused.

`POST /koreader/v1/page-visits` takes the Device credential and the JSON body
`{documents: [{digest, title, authors, language, pages}], visits: [{digest, page,
total_pages, start, duration}]}`, of at most 1,000 visits, 200 documents and
1 MiB. It answers `200 {"accepted": n, "duplicates": n}`, `400` for a malformed
batch (413 for a body over the cap) and `401` without a valid credential. A
visit with the same learner, digest, page and start as a stored one is a
duplicate, so a resend after a dropped connection records it once. The batch's
documents are registered as for Lookups, so a document seen only through
statistics (a **statistics-only document**, for example a Previously read Book
the learner read on the device) appears in Unlinked documents with "No position
yet" and links automatically when its digest matches a Book. It is listed under
the title and authors that kosync or the plugin's Lookups sent; for what they
sent none of, the statistics document seen most recently under the digest
supplies them, and the Book suggestion by title uses them. Linking it brings its
Reading time and a statistics position per Reading day onto the Book. Visits for a dismissed document are not stored and
count as accepted; ones sent before the dismissal stay stored but count towards
no Book.

Page visits and the statistics documents (title, authors, language and page
count, one per digest, title and authors) are kept under the Document digest,
not a Book, so a Book's statistics are those of its linked digests: linking
brings them onto the Book, unlinking takes them off without moving data, and a
revoked Device's visits stay, as do a Book's when it is removed from
Reading. Book detail shows the Book's **Reading time**: the
sum of its Page visits' durations over all its linked digests, as hours and
minutes, for Previously read Books too, and nothing when it has none. It is not
KOReader's per-book total, which caps each distinct page at 120 seconds.
Statistics are a signal only: they never change a Book's bucket, the Current
reading or Reading history, nor Study progress, scheduling or grading. They do
place the learner in a linked Book, but a statistics Position report never
orders new words: only a Device's `progress_sync` Reading position starts the
Book's Upcoming text (ADR 0156). Each Reading day a batch touches
replaces that digest's statistics Position report for the day with the position
of the day's last visit, from the Device that sent it, and linking a digest
records them for the visits already stored (see
[`reading-workflow.md`](reading-workflow.md)).

## Read spans

The Mouseion KOReader plugin (version 0.4.0 or later) records a **Read span**
each time the screen shows new text: the screen's start and end positions in
the document (crengine xpointers that begin with a `DocFragment` step), when it
was shown and for how long. Only EPUB documents with a Document digest are
recorded.

The plugin records an EPUB in both of KOReader's view modes, paged and scroll.
It reads the whole screen through crengine's text-from-positions binding, with
word grabbing off.
In paged mode it handles `PageUpdate`; in scroll mode it handles `PosUpdate` as
well, because a small movement often emits both events for the same screen.
Both go through the same recorder, which keys on the start and end xpointers it
reads rather than on the event, so that pair, and a redraw of the same text,
open or extend one span. A two-column spread is drawn inside the same
full-screen rectangle, so its right column is part of the span's end. A span
runs while the same start and end are showing: a redraw of them extends it,
while the next page change, scroll, suspend or document close ends it. Time
asleep is never read time—suspend ends the span and resume starts a new one for
the screen that is showing. A span is capped at 120 seconds and one shorter than
a second is not sent. Values Mouseion would refuse for their shape are dropped
before queueing, so one malformed span never refuses a batch. A batch can still
be refused when a start is later than the server's clock allows, which a Device
whose clock runs fast can produce; the plugin then retries and drops it like any
refused batch.

Spans go into the same persisted queue as Lookups and Highlights, so they
survive closing or restarting KOReader. They are sent in batches of up to 200 to
`POST /koreader/v1/read-spans` with the Device credential, through the same idle
trigger, backoff, budget and network and credential rules as Lookups: the batch
leaves the queue only once Mouseion settles it, a send over the network waits at
most 6 seconds, an automatic send stops after about 10 seconds, and only Mouseion
refusing a batch drops its spans (each is then retried on its own, and the ones
refused are dropped and logged). **Send now** sends them at once.

`POST /koreader/v1/read-spans` takes the Device credential and the JSON body
`{documents: [{digest, title, authors}], spans: [{digest, start_xpointer,
end_xpointer, start, duration}]}`, of at most 200 spans, 200 documents and
1 MiB. `start` is Unix seconds and `duration` whole seconds from 1 to 120. A
span may not start later than a small tolerance after the server receives it,
since it cannot have been read yet. It answers `200 {"accepted": n,
"duplicates": n}`, `400` for a malformed batch (413 for a body over the cap) and
`401` without a valid credential. A span with the same learner, Device, digest,
start time and start xpointer as a stored one is a duplicate, so a resend records
nothing new. One value outside the rules refuses the whole batch.

The batch's documents are registered as for Lookups, so a document seen only
through its Read spans appears in Unlinked documents with its title and authors
and links automatically when its digest matches a Book.

Read spans are kept under their Document digest, not a Book: a Book's Read spans
are those of its linked digests, so linking brings them onto the Book and
unlinking takes them off without moving data, and linking again brings them
back. They are kept indefinitely: unlinking a Document and revoking a Device
keep them. Read spans never change coverage, the Current
reading, Reading position, Reading time, Study progress, scheduling or grading,
but they decide what Study may quote. A Book's **Read text** is the sentences
its counting, placed Read spans cover entirely, taken together across spans: a
span counts when it lasts at least the Encounter threshold, a sentence only
partly covered by any span is not read, and a sentence split across two spans is
read once both parts are. Read text does not depend on the Book's bucket or
Reading position, so a Book with no counting span has none, whatever its bucket.
Study material and Review contexts come only from Read text (ADR 0159; see
[`study.md`](study.md#preparation)). Their Encounters may also choose the
sentence that introduces a new word, because the learner has already met it
(ADR 0156).

A Read span is placed in the linked Book's current analysis: the unit, the
half-open start and end offsets in the unit's stored text (code points), and how
exactly each end was matched (exact, unwrapped or at an element). A start or end
that names an element with no text of its own is placed where the next text in
the unit begins, or at the end of the unit's text when no text follows it, so an
empty padding paragraph at the end of a Calibre-converted chapter still places
the screen that ends on it. A screen whose
ends fall in different units is placed in every unit it crosses in reading order:
a piece from its start to the end of that unit, the whole text of each unit
between, and a piece from the start of the end's unit to the end. A piece in a
unit the analysis leaves out, such as front or back matter, is not placed and the
span says so. So is an end in a spine item the analysis has no unit for, such as
an image-only cover, while the end that is in a unit still keeps its piece.
Placement is a durable job queued when a batch arrives, when a Document is
linked, when an analysis is published, and at startup, so a span stored before
its Book had an analysis is placed once it has one. Placing spans queues Study
planning for the Book's language, because the placed span may change the Book's
Read text. A span with no piece at all
is recorded as outside the analysed text too, so no linked span stays pending
once the job has run. A span whose Document digest the analysis's content
revision does not accept is recorded as **another file**, one whose end could be
placed only to its unit as **position too coarse**, one whose placed start is at
or after its end as **ends out of order**, and one with no piece in the analysed
text as **outside the analysed text**. A span already recorded as position too
coarse is placed again by the one-time catch-up after the upgrade, so the
empty-element rule gets one attempt at what it refused before; a refusal that
still holds is recorded again. A span with at least one placed piece is not
unplaced, even when it also names a piece the analysis could not place.

Book detail says how many of the Book's linked spans its current analysis could
not place, by reason, as one line such as "12 reading stretches couldn't be
placed: another file (8), position too coarse (4)". The line is absent when every
span has a placed piece. A span still waiting for placement is not counted.
While the Book has no analysis, the spans the job recorded wait there and Book
detail says how many, such as "3 reading stretches couldn't be placed: no
analysis yet (3)"; the job does not rewrite those rows, and the first published
analysis places them. Encounters are worked out from the placed pieces of these
spans; see [Encounters](#encounters).

Book detail also names each Device that is reading an older copy of the Book. A
Device is named when its latest report linked to the Book is newer than the
moment the Book's current Library file became current, under a Document digest
the Book's current content revision does not accept. Position reports (any
source, including statistics) and Read spans count as reports, the newest of
either being the Device's latest report, and the report's Document digest must
be linked to the Book. The Book needs a current pushed Library file; a classical
Book's generated Library file is never named, and no current analysis is required
to name a Device. The notice is worked out on every read with no stored state,
so it clears by itself once the Device reports the current file. A Device whose
latest report predates the current file or reports a digest the revision accepts
(an unchanged Library file's, ADR 0149) is not named; revoked Devices are listed
like others. The notice sits above the existing Read span explanation, one line
per Device, such as "Palma is reading an older copy of this Book. Its reading
since February 1, 2026 isn't counting (2 reading stretches)." The count is the
Device's Read spans from that same old copy (the digest of its latest report)
unplaced as another file in the current analysis; while the Book has no current
analysis it is 0, and one span reads "1 reading stretch". One shared line tells
the learner to download the Book again from the Reading feed; in KOReader, reset
the book if it keeps reading the old copy, linking to the Preparing EPUBs guide's
section on replacing a Book on a Device (`/devices#preparing-epubs`). Long Device
names wrap at compact widths; the existing another file explanation stays.

## Encounters

An **Encounter** is one time the learner met a word while reading: the word
began inside a stretch of text a Read span showed. Encounters are worked out
every time a surface reads them, from the Book's [Read spans](#read-spans) and
its current analysis; nothing is stored, so a new analysis, a Lemma correction
or an Occurrence exclusion shows at once and needs no rebuild.

A Read span gives Encounters only when it held the screen's text for at least 5
seconds, so flipping past a page counts nothing. A word counts for a span when
its start offset lies inside one of the span's placed pieces, as a half-open
range, so a word cut by the screen edge counts on the screen where it begins.
Overlapping scroll spans and a redraw of the same text count once. A span gives
nothing for text the previous counting Read span of the same Document digest
showed when that span ended at most 10 minutes before this one started: paging
back and rereading after a longer gap count again, while a quick flip back does
not make the page you return to count twice. Any Device counts, and a span with
no placed piece, one placed only to its unit (too coarse) or one outside the
analysed text gives nothing. A word in a unit the analysis leaves out gives
nothing either, since the span has no piece there.

Encounters use the same effective vocabulary identity as the rest of Mouseion,
read as the Lookups and Vocabulary read it: the Book's confirmed Lemma
corrections apply, an excluded occurrence gives no Encounter, and a word inside
a person entity is not evidence unless a correction names it (ADR 0148). Each
word of a Multiword token is an ordinary occurrence, and a decision on a shared
span applies to its first word only (ADR 0150). A word with no vocabulary
identity, such as a proper noun or a function word, gives no Encounter, and the
identity must be in the Book's study language.

Encounters follow the Document link, because the Read spans stay under the
digest: unlinking a Document removes its Encounters from the Book and linking it
again brings them back. Only pieces placed against the Book's current analysis
run count, so the counts follow an analysis update. The same counting spans
decide the Book's Read text: only sentences they cover entirely may be quoted by
Study (ADR 0159). Encounters may choose the sentence that introduces a new
word, the most recent Encounter first, and they never change the order,
coverage, Study progress, scheduling or grading,
and they are never evidence that a word is known (ADR 0156). A Corpus
Vocabulary row shows "met N×" beside "looked up N×" for a word the learner met
in the selected Books; the mark is scoped to the selected Books, absent when
the count is 0, and display only. Book detail's preview carries neither mark. Once a Study card's
answer is shown, a word card says "Met N× in your reading · last <age>" for the
word's identity across all Books; the line is absent before the answer, on an
Idiom's card and for a word met 0 times, and changes nothing in Study. A
Concordance lemma lookup shows one quiet line for each matched identity the
learner has met, with the Encounters across all Books, when it was first and
last met, and how many of the learner's Lookups resolved to it, and marks every
occurrence met with "last met <age>". Its **Read by you** filter keeps only the
occurrences with an Encounter, applied before paging; an occurrence with no
effective identity, a span shorter than 5 seconds or one placed against an
earlier analysis keeps nothing. See
[`vocabulary-browse-and-concordance.md`](vocabulary-browse-and-concordance.md).

Book detail's **What you've read** section uses the same placed pieces to show
which units of the Book's main text the learner covered: each selected unit in
reading order with its title, the share of its text covered by the union of the
counting spans' pieces (whitespace-only gaps between them count as read) as a
whole percentage rounded down, and when it was last
read, plus the Book total over the selected units. A skipped unit shows 0%, and
rereading never pushes a share above 100%. The section is absent when no counting
span is placed in the Book's current analysis. It is signal only, as the
Encounters are, and it follows the Document link and the analysis run like them.
See [`reading-workflow.md`](reading-workflow.md#what-youve-read).

## Book status

`POST /koreader/v1/book-statuses` takes the Device credential and the JSON body
`{documents: [{digest, title, authors}], statuses: [{digest, status,
status_date, observed_at, backfill}]}`, of at most 200 statuses, 200 documents
and 1 MiB. `status` is `reading`, `abandoned` (KOReader's **On hold**) or
`complete`, `status_date` is a `YYYY-MM-DD` calendar date, `observed_at` is Unix
seconds and `backfill` marks a status from a first-run sweep. A report's
`observed_at` may not be later than five minutes after the server receives it,
since it cannot have been noticed yet. It answers `200 {"accepted": n,
"duplicates": n}`, `400` for a malformed batch (413 for a body over the cap) and
`401` without a valid credential. One value outside the rules refuses the whole
batch.

A report is identified by learner, Device, digest, status, status date and
observed time, so a resend records nothing new. Book status reports are kept
under their Document digest, not a Book, indefinitely: unlinking, removing a
Book from Reading and revoking a Device keep them. The batch's documents are
registered as for Lookups, so a document seen only through its Book status
appears in Unlinked documents with its title and authors and links automatically
when its digest matches a Book.

Every status is a **Reading event** that places the Book in Reading: Reading is
Started, On hold is On hold, and Finished is Read. A Device's first Reading
report for a Book is a **Device opening**; it never overrides a Finished or On
hold report from another Device. A Reading completion, including Previously
read, is also a Reading event and makes the Book Read. Device reading decides
the **Current reading** too: the Started Book in each language with the most
recent Reading day of 5 minutes or more in its current run is the hero; while
no Started Book of the language has such a day, the Started Book whose run has
the latest Page visit stands in, and while none has a Page visit there either,
the most recently reported Started Book. A lower tier always beats a higher
one. The Mouseion KOReader plugin (version 0.6.0 or later) reports the status
KOReader keeps in a book's sidecar summary. When the learner marks a Book
finished (from the end-of-Book dialog or the Book status screen), reading or
**On hold**, the plugin reads the summary and queues the status, the
`YYYY-MM-DD` date it last changed and when it saw it. A Book that KOReader has
never been given a status for has none in its summary, though KOReader's own
Book list shows it as Reading: the plugin reports it as `reading` too, dated by
its last open in KOReader's reading history. It checks on opening a
book, when the document closes, when the device sleeps or wakes, when the
network connects and on **Send now**: marking a status is not broadcast, so
those triggers are when the summary is read. Only EPUB documents with a
Document digest are reported.

The plugin remembers the last status it queued for each Document digest, per
server and Device, so an unchanged status is not queued again at every trigger.
A report waits in the plugin's offline queue until Mouseion accepts it; a
resend of a report Mouseion already holds counts as a duplicate.

### Ancient Greek hyphenation

KOReader chooses hyphenation patterns from a Book's language tag. Its `el`
entry loads the Ancient Greek patterns, but `grc` maps to nothing, so Greek
falls back to English patterns and stays unhyphenated, with wide word gaps in
justified text. Plugin 0.7.0 or later adds `grc` → `el` to KOReader's language
aliases when it loads (leaving any `grc` mapping KOReader already has), so a
Book whose `dc:language` is `grc` opens with the Greek typography rules and
the Ancient Greek hyphenation patterns. No other alias changes.

This works only when the Book's body XHTML carries no `xml:lang`, because an
embedded `xml:lang="grc"` overrides the Book's language. A Book opened before
the alias existed keeps the language KOReader saved for it, which stays
unhyphenated; the learner can choose Greek typography for that Book in
KOReader. Without the plugin, Greek stays unhyphenated, and the same per-Book
choice works.

### Statuses set from the file browser

KOReader's file browser can change a book's status without opening it, and
marking a status is not broadcast, so the plugin also sweeps KOReader's reading
history: it reads the summary of every EPUB in it and queues each status whose
value or date the cache does not hold. The sweep runs when the network
connects, when the device wakes and on **Send now**, so a status set from the
file browser reaches Mouseion at the next of those. A Book whose sidecar holds
no status is reported as Reading, dated by its last open in the reading
history, as KOReader's own Book list shows it. A book whose sidecar is missing
or unreadable is skipped, as is a book listed twice, which is reported once. A
reading history that cannot be read is skipped without an error.

### Finishing a Book

A live (not backfill) `complete` report for a digest linked to a Book in Reading
records a Reading completion for that Book in the same transaction: the Book
becomes Read, and if it holds the Current reading role in its language, the role
ends. It records nothing when the Device's latest report for the digest was
already Finished, so a status the plugin resends, even with a new observed time
or an edited sidecar date, records no second completion, and a Finished report
the plugin observed before a Reading or **On hold** report for the digest,
within the withdrawal window below, records nothing. A status that goes back to
reading or **On hold** withdraws that completion when it is a mistaken tap; see
Taking Finished back below.

The completion is dated `observed_at` when that is within one day of the status
date, since the status date carries no time zone; otherwise it is dated noon UTC
on the status date, which is how a change the plugin noticed late is recorded.

A `complete` report from the first-run sweep (`backfill`) finishes a Book too,
but the sweep knows only the date a status last changed: it records a completion
dated noon UTC on its status date, and only when the Book has no completion on
or after that date. The comparison is by UTC calendar day, the day the recorded
completion is dated in. A completion after the status date blocks the backfill;
an earlier one does not, so a backfilled reread keeps both completions. A
backfill report of another status changes nothing. When several backfill
reports for one Book are stored, they apply oldest status date first. A report
for a digest not linked yet is kept and takes effect when the Document is
linked: linking applies the digest's stored reports in time order, with the same
rules, live reports first and the backfill reports after them oldest status date
first.

Unlinking a Document and revoking a Device never withdraw a completion.
Finishing this way changes no vocabulary, Study or
coverage. Reading history shows the completion as
`<date> · Finished on <Device>`.

### Taking Finished back

Marking a finished Book as reading again, or **On hold**, on the same Device
takes its Finished report back when the new status date is within one day of
the status date of the Finished report that recorded the completion: that is a
mistaken tap, and that Device's most recent completion for the linked Book is
withdrawn. A change more than a day later is a reread: the completion stays,
and finishing again records a second completion. A report withdraws only a
completion whose Finished report the plugin observed before the report itself,
so the order reports reach Mouseion does not matter. Only the Device that
recorded a completion can withdraw it, so a manual completion, a Previously
read record and another Device's completion stay. If the Book has no completion
left, the Reading report is still the latest Reading event, so the Book is
Started; it is not returned to To Read. A Reading
or **On hold** report with no Device completion to withdraw changes nothing.

Withdrawal is the only deletion from Reading history; no other path deletes a
completion.

### The first run

On the first successful connection for a server and username, the plugin queues
a report for every EPUB in KOReader's reading history, whatever status it holds
(a Book with no status is Reading, dated by its last open), and marks each
report as a backfill. It reads one book's settings per scheduled
tick, so a long reading history does not hold the reader, and records that the
sweep is done, per server and username, only after the last book. The cache is
filled as it goes, so a restarted plugin does not send the statuses again and
the later sweeps report only changes; a new server address or username runs the
first-run sweep again. The open Book's sidecar may still hold its previous
status until KOReader flushes it, so the first run leaves that digest out just
as the file-browser sweep does: the open Book's live status is reported by the
ordinary triggers. Mouseion de-duplicates a backfilled report against a status
it already holds.

## Progress sync

A push for a Document digest linked to one of the learner's Books also becomes
that Book's Reading position; see "Device position" and "Document links" in
[`reading-workflow.md`](reading-workflow.md#reading-position).

Once a Device is logged in (see above), KOReader's **Progress sync** pushes and
pulls the reading position of each book through Mouseion's kosync, at
`http://<host>/kosync`. A book is named by its Document digest, the partial MD5
KOReader computes from the file.

- `PUT /kosync/syncs/progress` takes `{document, progress, percentage, device,
  device_id}` and an optional `metadata` object (`title`, `authors`,
  `filename`, sent only when KOReader's "Send document metadata" is on). It
  stores the push as the learner's last progress for that digest, last write
  wins, and answers `200 {"document", "timestamp"}` with the server time in
  Unix seconds. `device_id` is required, which the reference server does not
  require.
- `GET /kosync/syncs/progress/<document>` answers the last push as
  `{document, percentage, progress, device, device_id, timestamp}`, or `{}`
  when nothing was pushed. The learner's own progress is the only thing it
  reads: another learner's push is never visible.
- A pull for a digest that could never have been pushed (outside letters,
  digits and `_`, or over 64 characters) is refused with `403` and error `2004`,
  as the reference server's `get_progress` refuses a document that is not a
  valid key.
- A bad field is refused with `403` and the reference server's body: `2003`
  "Invalid request" (a missing or empty `progress`, `device` or `device_id`, a
  `percentage` outside 0 to 1, or a value over its limit), `2004` "Field
  'document' not provided." (an empty digest or one containing `:`) and `2007`
  "Field 'document' contains characters the read route cannot serve." (a digest
  that is not letters, digits and `_`, or is over 64 characters).
- Limits: the body is at most 16 KiB; `progress` at most 4096 bytes; `device`
  and `device_id` at most 256 bytes; `title`, `authors` and `filename` at most
  1024 bytes each. A push without metadata, or with an empty field, keeps the
  title, authors and filename already stored.
- The push records which Device sent it. That reference stays when the Device is
  revoked, and a revoked Device's last push still answers a pull.
- A push is a signal only (ADR 0143): it changes no Book's workflow bucket,
  Current reading or reading history. It sets the Book's Reading position, whose
  Upcoming text orders new words (ADR 0156); placed Read spans decide the
  sentences Study may quote (ADR 0159). It never changes Study progress,
  scheduling or grading.

### Chapters and the DOM version

Book detail names the chapter of a Device's position by reading the number in
KOReader's `DocFragment[N]`, which counts the spine items of the file. A book
that KOReader first opened under a DOM version before 20240114 may number its
chapters differently, so the chapter shown can be off by some items or absent.
The remedy is to reset this book's settings in KOReader (Book information →
Reset settings) and open it again; the position then pushes in the current
numbering.

## Unlinked documents

A push for a Document digest that is not linked to a Book (see "Document links"
in [`reading-workflow.md`](reading-workflow.md#reading-position)) leaves an
Unlinked document. The Devices page lists them in the **Not linked** tab of its
documents worklist, newest push first, after the Devices. The worklist has three
tabs, each a link (`/devices?documents=unlinked|several|linked`, so it works
without JavaScript) with the count of its documents: **Not linked**, **Several
matches** and **Linked**. Without a `documents` value the page opens the first of
Not linked and Several matches that has documents, then Linked. A tab lists its
first 10 documents with "Showing 10 of N" and **Show all N** (`show=all`). A badge
says how many documents (Not linked plus Several matches) need the learner's
attention. On compact screens a row is one line, with its actions behind a
disclosure that opens on tap. **Link** and **Dismiss** return to the tab they
were taken from, with the notice or refusal, even when that tab is now empty:
the page never falls back to another tab after an action. The tab travels in
the form, so this works without JavaScript too.

- A row shows the title and authors when the push sent metadata, and "Untitled
  document" with the first 8 characters of the digest when it did not. It shows
  the last pushed percentage, the Mouseion Device that pushed it and how long
  ago (a `<time>` with the exact time as its title).
- The KOReader plugin alone is enough for a document to be listed, with no
  progress sync. Each Lookups batch registers its documents with the title and
  authors the plugin sent (kosync's metadata wins when it sent any). A document
  nothing was pushed for shows "No position yet" instead of a percentage and
  sorts after the pushed ones; kosync's `GET /kosync/syncs/progress/<digest>`
  still answers `{}` for it. Registering follows the same automatic-linking
  rules as a push: a digest that exactly one of the learner's Books carries
  links to it, a dismissed one stays hidden. Linking a plugin-only document
  records no push position, since nothing was pushed, but records one statistics
  Reading position per Reading day of its stored Page visits, and puts its
  Lookups on the Book.
- A document that more than one of the learner's Books carries (in any content
  revision, current or superseded), or that KOReader's statistics record under
  several titles, is ambiguous and is not listed here; see "Ambiguous
  documents" below. A dismissed document is not listed either.
- Each row has a picker over the learner's Books in Reading, Previously read
  Books included, and a **Link** button (a CSRF-protected POST to
  `/devices/documents/<digest>/link`). Linking makes a confirmed Document link
  and records the stored push as the Book's Reading position, at the time of the
  push, and one statistics position per Reading day of the digest's stored Page
  visits. It changes no bucket, Current reading or reading history, so a
  Previously read Book stays Previously read.
- A digest links to one Book only. Linking an already linked digest is refused
  with a message and keeps its link; a Book that is another learner's or is not
  in Reading, and a digest Mouseion has not seen, answer not found.
- Each row also has a **Dismiss** button (a CSRF-protected POST to
  `/devices/documents/<digest>/dismiss`) that removes the document from the list
  with a notice. Dismissing marks the stored row; it deletes nothing. Lookups the plugin sends
  for it afterwards are dropped (see "Lookups"). KOReader's
  progress sync keeps working: later pushes still update the stored progress and
  read back, but a dismissed document is never linked automatically, even if a
  Book that carries the digest arrives later, and later pushes create no
  Position reports. Dismissal is one-way; there is no way to undo it. A digest
  nothing was pushed for, another learner's, a linked one and one already
  dismissed answer not found.
- When the push sent a title, the row suggests the one Book in Reading whose
  title matches it, with its own **Link** button beside the picker. Titles
  match after Unicode NFC normalisation, case folding (so the Greek final
  sigma `ς` equals `σ`) and ignoring accents (so it can suggest a Book whose
  title differs from the document's only in accents), with collapsed
  whitespace, dropping a trailing parenthetical
  that ends in "Edition" (for example "(German Edition)"), and dropping a
  subtitle after the first `:` or `·`. A document with no title, no matching
  Book or several matching Books gets no suggestion. A suggestion links
  nothing: only pressing Link does, so nothing links without the learner.
- KOReader sends a title only when **Progress sync** > **Send document
  metadata** is on, and that is off by default. Turn it on to get titles,
  authors and suggestions; without it a row shows only the digest.

### Ambiguous documents

A document is ambiguous in one of two ways. Either more than one of the
learner's Books carries its digest, or KOReader's statistics record the digest
under several titles, as when a stale sidecar cache gave three books one digest.
An ambiguous document stays unlinked, and its pushes create no Position reports,
until the learner chooses a Book. Nothing links it automatically and it gets no
title suggestion. The Devices page lists it in the **Several matches** tab with
the same details as an Unlinked document. Each row says "This document matches
several of your Books" and gives the remedy: reset this book's settings in
KOReader (Book information → Reset settings) and open it again.

- **Several Books carry the digest.** The row lists the matching Books and
  offers a picker over those Books only.
- **Statistics record several titles.** Statistics documents under one digest
  are ambiguous when their titles differ once normalised as for suggestions
  (case, accents, a trailing "(… Edition)", a subtitle after `:` or `·` and
  spacing do not count; a statistics document with no title counts for
  nothing). The row lists the titles KOReader recorded and offers a picker over
  every Book in the learner's Reading, Previously read Books included, since
  none of them need carry the digest. A digest that is both is shown the first
  way.
- **Linked digests stay linked.** A digest that is already linked is never
  ambiguous: a statistics document with another title arriving later changes
  nothing, in either direction.

The **Link** button is a CSRF-protected POST to
`/devices/documents/<digest>/resolve`. Resolving makes a confirmed Document
link and records the stored push as the Book's Reading position, and one
statistics position per Reading day of the digest's stored Page visits, in one
transaction that also checks the chosen Book is a valid choice. A Book that is
not (for a digest several Books carry, one that does not carry it; for a digest
under several titles, one outside the learner's Reading), another learner's
Book, and a digest that is not ambiguous answer not found; a linked digest is
refused and keeps its link. The Unlinked **Link** refuses an ambiguous digest
the same way.

## Unlinking a document

A confirmed Document link, one the learner made with **Link**, can be undone
with **Unlink**. It shows beside the link in the Book detail's Document links
list and in the **Linked** tab on the Devices page, which lists each confirmed
link with its Book and last push (a CSRF-protected POST to
`/library/books/<id>/links/<digest>/unlink`; the form returns to the page it
came from).

- Unlinking deletes the link and the Book's device and statistics reports for
  that digest, and nothing else: the Book's other digests, bucket and
  reading history stay. The Book's Reading position falls back to its latest
  remaining report. Unlinking from the **Linked** tab returns there with the
  notice, even when it was the last link and the tab shows its empty state.
- The digest is listed in the **Not linked** tab again, with its stored push.
- An automatic link has no Unlink button, and a request to unlink one answers
  not found, as does another learner's link or a link of a different Book.

## Revoking a Device

Press **Revoke** beside an active Device on the Devices page. Its credential
stops working on the next request: KOReader's Login answers the same `401` as
for a wrong password. The Device is never deleted. It stays in the list marked
Revoked, without a Revoke button, and nothing it sent is removed.

Revoking is final; a revoked credential cannot be restored. To recover, for
example after losing an e-reader, add a new Device and log in with its new
username and password. A Device that is unknown, belongs to another learner or
is already revoked answers not found.

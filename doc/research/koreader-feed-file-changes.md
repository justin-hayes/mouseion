# What KOReader does when a Reading feed file changes or disappears

**Research date:** 2026-11-30

**Question** (#3032, part of map #3030). When KOReader syncs Mouseion's Reading
feed (ADR 0144 as amended), what happens on the Device when (1) an entry's file
changes to new bytes while the entry keeps its identity, and (2) an entry
leaves the feed? Does it download, keep the old file, or keep both? Which
Document digest does the Device's copy carry, and what becomes of progress,
statistics and Highlights tied to the old digest? Which feed fields drive
re-download?

**Method.** KOReader source read at `koreader/koreader@f748eaa9` (master,
2026-11-30). Files: `plugins/opds.koplugin/opdsbrowser.lua`,
`frontend/util.lua`, `frontend/docsettings.lua`,
`frontend/apps/reader/readerui.lua`, `plugins/kosync.koplugin/main.lua`,
`plugins/statistics.koplugin/main.lua`. Mouseion side read at `origin/main`
(`internal/readingfeed/`). Behaviour is read from code, not run on a Device.

## Answers

### Which feed fields drive re-download

Only the **acquisition link `href`**, and only of the first entry. Entry `id`,
`updated`, and the link's `length` play no part in sync.

- `getSyncDownloadList` treats the first entry as the newest. It takes
  `sub_table[count].acquisitions[1].href`; when that equals the catalog's saved
  `last_download` and Force sync is off, it returns `nil` ("Up to date!")
  (`opdsbrowser.lua`, `getSyncDownloadList`).
- Otherwise it walks entries from the top and stops at the first entry whose
  first acquisition `href` equals `last_download`; everything above it is
  queued (same function).
- `fillPendingSyncs` then saves the first queued entry's first link `href` as
  the new `last_download`. It is a URL compared by string, not a version.
- The parsed entry keeps `link.length` only as `size` for the download dialog;
  the sync path never reads it. `id` and `updated` are not parsed into the item
  at all (`genItemTableFromCatalog`).
- Mouseion's `href` is `/opds/books/<book id>/file` (`fileHref` in
  `internal/readingfeed/readingfeed.go`). It is constant across file revisions,
  so a changed file is invisible to the href comparison. Only its position in
  the list (ADR 0144 amendment, item 2: a re-push moves the Book to the top)
  puts it above `last_download` again.

### 1. An entry's file changes to new bytes, same entry

**Download.** Yes, once the Book is above the remembered mark, KOReader queues
it, but it does not replace the old file silently:

- The local path is `<sync dir>/<Author - Title>.epub` (`getFileName`,
  `getLocalDownloadPath`; `util.getSafeFilename` only sanitises and truncates,
  it never makes the name unique). The path depends on title and author, not
  on the bytes or the entry id.
- In `downloadPendingSyncs`, a queued item whose path already exists
  (`lfs.attributes(item.file)`) is **not downloaded** unless `sync_force` is
  set. It is collected into a "Duplicate files" list: "These files are already
  on the device". The learner then chooses:
  - **Do nothing**: the old file stays; the new bytes never arrive.
  - **Overwrite**: sets `sync_force` and downloads over the same path. The
    download opens the path with `io.open(local_path, "w")`, so the old file
    is truncated first; a failed download deletes the file
    (`util.removeFile`).
  - **Download copies**: sets `sync_force` and downloads into a `copies/`
    subfolder of the sync folder under the same file name. Old and new files
    both stay, in different folders.
- Because `last_download` was already advanced to the top entry in
  `fillPendingSyncs`, before any of this, Do nothing is not retried on the
  next sync; only Force sync, which also re-fetches everything up to "max
  files", brings it back (ADR 0144's amendment already notes this).
- If the entry's title or author changes with the bytes, the path differs, no
  duplicate is detected, and the new file is downloaded **beside** the old one
  with no prompt.

**Digest on the Device.** KOReader never computes the digest at download. It
is computed on first open (`readerui.lua`: `partial_md5_checksum` is read from
the sidecar and only calculated by `util.partialMD5(file)` when absent, then
saved) and thereafter **read from the sidecar, never refreshed**. Nothing in
`frontend` or `plugins` clears or recomputes `partial_md5_checksum` when the
file changes. Consequences by case:

- *Overwrite in place* (default `doc` metadata location, sidecar
  `<file>.sdr/metadata.epub.lua` keyed by path): the old sidecar is kept, so
  an already-opened Book keeps its **old** digest while holding new bytes.
  kosync (`getFileDigest`), the statistics plugin (`doc_md5`, from
  `config:readSetting("partial_md5_checksum")`) and Mouseion's own plugin
  (`main.lua` lines ~333 and ~366) all read that stored value. Progress,
  statistics and Highlights therefore stay attached to the old digest and keep
  linking to the old Mouseion revision's Document link. A never-opened Book
  has no sidecar, so it computes the new digest on first open.
- *Download copies*: the copy has no sidecar, so it gets the **new** digest on
  first open, with fresh progress and Highlights. The original keeps the old
  digest and all its data. Both appear in the Device's library.
- *Hash metadata location* (`document_metadata_folder = "hash"`): the sidecar
  directory is derived from `partialMD5` of the file on disk
  (`DocSettings:getSidecarDir`), so overwritten bytes find a different or
  missing sidecar. Progress and Highlights are then effectively reset to the
  new digest, and the old sidecar is orphaned. Not the default.
- With kosync set to the *Filename* checksum method, the digest is
  `md5(file name)` and does not change with the bytes. Mouseion's integration
  (ADR 0143) uses the binary digest.

**Progress, statistics, Highlights tied to the old digest.** KOReader does
nothing about them. Highlights and progress live in the sidecar (keyed by
path in the default location), so they stay with the file at that path: after
an overwrite they remain, now pointing into text that may have changed (xpath
or page positions can be wrong). The statistics database keys a Book by
`(title, authors, md5)` (`book_title_authors_md5` unique index in
`statistics.koplugin/main.lua`), so a new digest creates a new statistics Book;
old rows stay under the old digest. Already-uploaded server data stays under
the old digest on Mouseion's side; there is no re-keying.

### 2. An entry leaves the feed

Nothing happens on the Device. The sync code has no deletion path: it only
queues downloads and never lists, compares, or removes files that the feed no
longer contains. The file, its sidecar, progress, statistics and Highlights
stay as they were (matching ADR 0144's "the copy on the Device stays"). If the
Book later rejoins the feed with the same file name, the existing file is
treated as a duplicate (the three-way prompt above). The only removals in the
sync code are for failed or empty downloads (`os.remove`/`util.removeFile` on
`size == 0` or HTTP failure).

## Implication for the later decision (a classical Book's Library file taking a new Definition revision)

The feed alone cannot make a Device replace the file or carry the new digest.

1. Keeping the same entry and bytes-changed `href` is **not** a re-download
   signal: it needs the Book to move to the top (it does, per the ADR 0144
   amendment), and then the learner must pick Overwrite or Download copies in
   the duplicate prompt. Do nothing leaves the old file.
2. Whichever they pick, the digest behaviour is a split: **Overwrite keeps the
   old digest** on an opened Book (stale sidecar), **Download copies gives the
   new digest** and a second copy. Mouseion should expect both digests in the
   field, and Document links by digest for the old revision stay valid for the
   old copy.
3. A revision-bearing `href` would not change the outcome. A Book moved to the
   top is queued whatever its `href`, and a Book not at the top is never seen
   as changed. The queue is keyed by file name, so the same duplicate prompt
   appears. The `href` only matters because it is the `last_download` mark.
4. A changed file name (title or author text) skips the duplicate prompt and
   downloads a second file silently, with the new digest and no link to the
   old copy's progress.

## Caveats

- Read from source at one commit; not exercised on a Device. The learner's
  Boox build may be older than master; the files were not diffed against the
  stable release.
- The duplicate prompt is in `downloadPendingSyncs`; it is shown only when at
  least one queued file already exists.
- `util.partialMD5` samples at offsets 0, 1 KiB, 4 KiB … 1 GiB (1024 bytes
  each), so a change confined to the unsampled parts of a larger EPUB would
  not change the digest. Regenerated EPUBs differ in the first KiB (zip local
  headers and the `mimetype` entry), but a replacement with the same leading
  bytes and size is possible in principle.

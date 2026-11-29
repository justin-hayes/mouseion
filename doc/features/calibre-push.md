# Calibre push

Status: **Implemented (the plugin's Send to Mouseion and Send as read)** · Date: 2026-11-29

## Motivation

The learner keeps their books in Calibre and wants them in Mouseion without
exporting files by hand. The Mouseion Calibre plugin pushes selected books to
the server with the learner's Calibre library credential (ADR 0144, spec #2934).

## Behaviour

- The plugin adds **Send to Mouseion** and **Send as read** to Calibre's
  toolbar menu, acting on the selected books. Settings (address, username,
  password) come from the plugin's configuration. The plugin sends the username
  and the password itself in `x-auth-user` and `x-auth-key`. Mouseion stores
  only the SHA-256 of the password and compares the SHA-256 of the received key
  in constant time.
- Unlike a Device, a Calibre library sends no MD5: a Device's MD5 key is
  KOReader's wire format (ADR 0143), and the plugin has no such constraint. The
  password crosses the tailnet as a Device's MD5 key does (ADR 0009). A Device
  credential is never accepted as a Calibre library credential, in either form,
  and the reverse.
- Sending runs as one Calibre background job, so the GUI stays usable; the job
  can be cancelled from Calibre's jobs list.
- For each book the plugin sends its UUID, title, authors, languages, the
  EPUB format file **unchanged** (no metadata embedding, no conversion) and the
  cover when there is one.
- A network error, or a 502/503/504 answer, is retried after 1, 2 and then 4
  seconds. Rejected credentials stop the job; the rest are reported as not sent.
- A book with no EPUB format is skipped as `no_epub`. The server never sees it.
- When the job ends, one summary dialog lists every book as added, restored,
  updated, new file or unchanged, or refused with its reason.

## Results and refusals

A push answers `200` with `{"result", "book_id"}`, where `result` is `added`,
`restored`, `updated`, `new_file` or `unchanged`; or `422` with `{"reason"}`,
where `reason` is `language_missing`, `language_multiple`, `language_english`,
`language_not_ready`, `language_unknown`, `file_too_large`, `not_epub` or
`ambiguous_book`. A refused push creates no Book.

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

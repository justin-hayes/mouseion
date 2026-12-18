"""Send books to Mouseion: build the push request, send it with retries, summarize."""

import json
import urllib.error
import urllib.request
import uuid
from dataclasses import dataclass
from pathlib import Path
from time import sleep as _sleep

from .version import PLUGIN_VERSION

BOOKS_PATH = "/calibre/v1/books"
TIMEOUT_SECONDS = 120
BACKOFF_SECONDS = (1, 2, 4)
RETRIED_STATUSES = (502, 503, 504)
# The most the server keeps (100 MiB); it refuses a larger pushed file with 413.
MAX_EPUB_BYTES = 100 * 1024 * 1024

NO_EPUB = "no_epub"
CANCELLED = "cancelled"
UNAUTHORIZED = "unauthorized"
ERROR = "error"

RESULTS = {
    "added": "added",
    "restored": "restored",
    "updated": "updated",
    "new_file": "new file",
    "unchanged": "unchanged",
}
REFUSALS = {
    "language_missing": "the book has no language",
    "language_multiple": "the book has more than one language",
    "language_english": "English books are not supported",
    "language_not_ready": "Mouseion cannot read that language yet",
    "language_unknown": "the language code is not recognized",
    "file_too_large": "the file is over 100 MiB and was not sent",
    "not_epub": "the file is not a valid EPUB",
    "ambiguous_book": "the book matches more than one Mouseion book",
}


@dataclass(frozen=True)
class BookToSend:
    uuid: str
    title: str
    authors: list
    languages: list
    # Calibre's format_abspath returns a str, not a Path.
    epub_path: str | Path | None
    cover: bytes | None = None

    def __post_init__(self):
        # Calibre's format_abspath returns a str; hold every path as a Path.
        if self.epub_path is not None and not isinstance(self.epub_path, Path):
            object.__setattr__(self, "epub_path", Path(self.epub_path))


@dataclass(frozen=True)
class Outcome:
    title: str
    kind: str
    detail: str = ""


def build_metadata(book: BookToSend) -> dict:
    return {
        "uuid": book.uuid,
        "title": book.title,
        "authors": list(book.authors),
        "languages": list(book.languages),
        "plugin_version": ".".join(map(str, PLUGIN_VERSION)),
    }


def encode_multipart(metadata: dict, epub_path, cover: bytes | None) -> tuple[bytes, str]:
    """The metadata part, then the library's EPUB byte for byte, then the cover."""
    boundary = uuid.uuid4().hex
    crlf = b"\r\n"
    parts = [
        (b'name="metadata"', b"application/json", json.dumps(metadata).encode()),
        (b'name="epub"; filename="book.epub"', b"application/epub+zip", Path(epub_path).read_bytes()),
    ]
    if cover:
        parts.append((b'name="cover"; filename="cover.jpg"', b"image/jpeg", cover))
    body = b""
    for disposition, content_type, data in parts:
        body += b"--" + boundary.encode() + crlf
        body += b"Content-Disposition: form-data; " + disposition + crlf
        body += b"Content-Type: " + content_type + crlf + crlf + data + crlf
    body += b"--" + boundary.encode() + b"--" + crlf
    return body, f"multipart/form-data; boundary={boundary}"


def interpret(title: str, status: int, answer: dict) -> Outcome:
    if status == 200 and answer.get("result") in RESULTS:
        return Outcome(title, answer["result"])
    if status in (413, 422) and answer.get("reason") in REFUSALS:
        return Outcome(title, answer["reason"])
    return Outcome(title, ERROR, f"Mouseion answered with an unexpected response ({status}).")


def _post(request, urlopen):
    try:
        with urlopen(request, timeout=TIMEOUT_SECONDS) as response:
            return getattr(response, "status", 200), json.load(response)
    except urllib.error.HTTPError as error:
        try:
            body = json.load(error)
        except (ValueError, OSError):
            body = {}
        return error.code, body


def send_book(settings, book, urlopen=urllib.request.urlopen, sleep=_sleep) -> Outcome:
    """Send one book, retrying network errors and gateway errors with a growing backoff."""
    if Path(book.epub_path).stat().st_size > MAX_EPUB_BYTES:
        return Outcome(book.title, "file_too_large")
    body, content_type = encode_multipart(build_metadata(book), book.epub_path, book.cover)
    request = urllib.request.Request(  # noqa: S310 - the learner's own Mouseion address
        settings.address.rstrip("/") + BOOKS_PATH,
        data=body,
        method="POST",
        headers={"Content-Type": content_type, "X-Auth-User": settings.username, "X-Auth-Key": settings.password},
    )
    failure = ""
    for attempt in range(len(BACKOFF_SECONDS) + 1):
        if attempt:
            sleep(BACKOFF_SECONDS[attempt - 1])
        try:
            status, answer = _post(request, urlopen)
        except urllib.error.URLError as error:
            failure = f"Could not reach Mouseion: {error.reason}"
            continue
        except (OSError, ValueError) as error:
            failure = f"Could not reach Mouseion: {error}"
            continue
        if status == 401:
            return Outcome(book.title, UNAUTHORIZED, "Mouseion rejected the username or password.")
        if status in RETRIED_STATUSES:
            failure = f"Mouseion answered with an error ({status})."
            continue
        return interpret(book.title, status, answer)
    return Outcome(book.title, ERROR, failure)


def run_push(settings, books, notifications=None, abort=None, send=send_book):
    """The background job: send each book in turn, reporting progress, stopping on abort or bad credentials."""
    outcomes = []
    stopped = False
    for index, book in enumerate(books):
        if stopped or (abort is not None and abort.is_set()):
            stopped = True
            outcomes.append(Outcome(book.title, CANCELLED))
            continue
        if book.epub_path is None:
            outcomes.append(Outcome(book.title, NO_EPUB))
        else:
            outcome = send(settings, book)
            outcomes.append(outcome)
            stopped = outcome.kind == UNAUTHORIZED
        if notifications is not None:
            notifications.put(((index + 1) / len(books), book.title))
    return outcomes


def _line(outcome: Outcome) -> str:
    kind = outcome.kind
    if kind in RESULTS:
        return f"{outcome.title}: {RESULTS[kind]}"
    if kind in REFUSALS:
        return f"{outcome.title}: refused ({REFUSALS[kind]})"
    if kind == NO_EPUB:
        return f"{outcome.title}: no EPUB format"
    if kind == CANCELLED:
        return f"{outcome.title}: not sent"
    return f"{outcome.title}: {outcome.detail}"


def summarize(outcomes) -> str:
    counts = {kind: sum(1 for o in outcomes if o.kind == kind) for kind in RESULTS}
    parts = [f"{counts[kind]} {label}" for kind, label in RESULTS.items() if counts[kind]]
    for label, kinds in (
        ("refused", REFUSALS),
        ("no EPUB", (NO_EPUB,)),
        ("failed", (ERROR, UNAUTHORIZED)),
        ("not sent", (CANCELLED,)),
    ):
        count = sum(1 for o in outcomes if o.kind in kinds)
        if count:
            parts.append(f"{count} {label}")
    noun = "book" if len(outcomes) == 1 else "books"
    head = f"{len(outcomes)} {noun}: " + ", ".join(parts)
    return "\n".join([head, "", *(_line(o) for o in outcomes)])

"""Send books to Mouseion: build the push request, send it with retries, summarize."""

import json
import urllib.error
import urllib.request
import uuid
from dataclasses import dataclass, replace
from pathlib import Path
from time import sleep as _sleep

from .settings import Settings
from .version import PLUGIN_VERSION

BOOKS_PATH = "/calibre/v1/books"
CHECK_PATH = "/calibre/v1/books/check"
TIMEOUT_SECONDS = 120
BACKOFF_SECONDS = (1, 2, 4)
RETRIED_STATUSES = (502, 503, 504)
# The most the server keeps (100 MiB); it refuses a larger pushed file with 413.
MAX_EPUB_BYTES = 100 * 1024 * 1024

NO_EPUB = "no_epub"
CANCELLED = "cancelled"
UNAUTHORIZED = "unauthorized"
ERROR = "error"
SKIPPED = "skipped"
UNREADABLE = "unreadable"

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
    "main_text_undeclared": "no Main text decision: check the book, mark its main text, or confirm the whole book",
    "not_extractable": "Mouseion can't read this file",
}
CHECK_REASONS = {
    "epub2": "EPUB 2: upgrade it to EPUB 3, then set semantics",
    "epub2_guide_declares": "EPUB 2 semantics, which Mouseion doesn't read: use Upgrade book internals",
    "no_bodymatter": "no start of the main text marked: use Set semantics → Text",
    "ambiguous_bodymatter": "the start of the main text is marked more than once",
    "main_text_empty": "the marked main text is empty",
    "not_extractable": "Mouseion can't read this file",
}
EXTRACTION_FAILURES = {
    "no_rootfile": "container.xml names no package file",
    "no_package": "the package file can't be read",
    "no_identifier": "the package has no identifier",
    "no_readable_text": "no readable chapters in the spine",
    "malformed": "the file is damaged",
}
CHECK_UNSUPPORTED = "This Mouseion can't check books yet."
RECOGNISED_SOURCES = {
    "distributor": "Project Gutenberg",
    "markup_convention": "Markup convention",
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
    main_text_confirmed: bool = False

    def __post_init__(self):
        # Calibre's format_abspath returns a str; hold every path as a Path.
        if self.epub_path is not None and not isinstance(self.epub_path, Path):
            object.__setattr__(self, "epub_path", Path(self.epub_path))


@dataclass(frozen=True)
class Outcome:
    title: str
    kind: str
    detail: str = ""


@dataclass(frozen=True)
class SendResult:
    """The Send job's outcomes and the books held for a Main text confirmation."""

    outcomes: list[Outcome]
    held: list[tuple[BookToSend, dict]]
    settings: Settings | None = None


def build_metadata(book: BookToSend) -> dict:
    metadata = {
        "uuid": book.uuid,
        "title": book.title,
        "authors": list(book.authors),
        "languages": list(book.languages),
        "plugin_version": ".".join(map(str, PLUGIN_VERSION)),
    }
    if book.main_text_confirmed:
        metadata["main_text_confirmed"] = True
    return metadata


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


def describe_units(units) -> list[str]:
    """The section lines of one book's Push check answer."""
    if not units:
        return []
    lines = []
    analysed = [unit for unit in units if unit.get("main_text")]
    if analysed:
        lines.append(f"Analysed: {len(analysed)} sections, from “{analysed[0]['title']}” to “{analysed[-1]['title']}”")
    left_out = [unit["title"] for unit in units if not unit.get("main_text")]
    if left_out:
        line = "Left out: " + ", ".join(f"“{title}”" for title in left_out[:8])
        if len(left_out) > 8:
            line += f" and {len(left_out) - 8} more"
        lines.append(line)
    return lines


def describe_check(title: str, answer: dict) -> list[str]:
    """The dialog lines for one book's Push check answer."""
    if answer.get("status") == 404:
        return [CHECK_UNSUPPORTED]
    if answer.get("error"):
        return [f"{title}: {answer['error']}"]
    if "reason" in answer:
        reason = answer["reason"]
        return [f"{title}: refused ({REFUSALS.get(reason, reason)})"]
    decision = answer.get("main_text_decision")
    if decision == "declared":
        line = f"{title}: Main text marked (landmarks)"
    elif decision == "recognised":
        source = answer.get("main_text_source", "")
        line = f"{title}: recognised ({RECOGNISED_SOURCES.get(source, source)})"
    else:
        reason = answer.get("undeclared_reason", "")
        if reason == "not_extractable":
            text = EXTRACTION_FAILURES.get(answer.get("extraction_failure", ""), CHECK_REASONS[reason])
        else:
            text = CHECK_REASONS.get(reason, reason)
        line = f"{title}: no Main text decision — {text}"
    return [line, *describe_units(answer.get("units", []))]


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


def _request(settings, path, body, content_type):
    return urllib.request.Request(  # noqa: S310 - the learner's own Mouseion address
        settings.address.rstrip("/") + path,
        data=body,
        method="POST",
        headers={"Content-Type": content_type, "X-Auth-User": settings.username, "X-Auth-Key": settings.password},
    )


def _post_with_retries(request, urlopen, sleep):
    """Post with a growing backoff on network and gateway errors; returns (status, answer, failure)."""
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
        if status in RETRIED_STATUSES:
            failure = f"Mouseion answered with an error ({status})."
            continue
        return status, answer, ""
    return 0, {}, failure


def send_book(settings, book, urlopen=urllib.request.urlopen, sleep=_sleep) -> Outcome:
    """Send one book, retrying network errors and gateway errors with a growing backoff."""
    if Path(book.epub_path).stat().st_size > MAX_EPUB_BYTES:
        return Outcome(book.title, "file_too_large")
    body, content_type = encode_multipart(build_metadata(book), book.epub_path, book.cover)
    status, answer, failure = _post_with_retries(_request(settings, BOOKS_PATH, body, content_type), urlopen, sleep)
    if status == 0:
        return Outcome(book.title, ERROR, failure)
    if status == 401:
        return Outcome(book.title, UNAUTHORIZED, "Mouseion rejected the username or password.")
    return interpret(book.title, status, answer)


def check_book(settings, book, urlopen=urllib.request.urlopen, sleep=_sleep) -> dict:
    """Check one book with Mouseion without pushing it."""
    if Path(book.epub_path).stat().st_size > MAX_EPUB_BYTES:
        return {"reason": "file_too_large"}
    body, content_type = encode_multipart(build_metadata(book), book.epub_path, None)
    status, answer, failure = _post_with_retries(_request(settings, CHECK_PATH, body, content_type), urlopen, sleep)
    if status == 0:
        return {"error": failure}
    if status == 404:
        return {"status": 404}
    if status == 401:
        return {"error": "Mouseion rejected the username or password."}
    if status in (200, 413, 422) and isinstance(answer, dict):
        return answer
    return {"error": f"Mouseion answered with an unexpected response ({status})."}


def run_check(settings, books, check=None) -> str:
    """The check job: report each book's Main text decision, never pushing."""
    check = check or check_book
    blocks = []
    for book in books:
        if book.epub_path is None:
            blocks.append(f"{book.title}: no EPUB format")
        else:
            blocks.append("\n".join(describe_check(book.title, check(settings, book))))
    link = f"How to prepare an EPUB: {settings.address.rstrip('/')}/devices#preparing-epubs"
    return "\n\n".join([*blocks, link])


def _extraction_failure_text(answer: dict) -> str:
    """Reason text for a file Mouseion can't extract.

    The per-code table is added with extraction-failure reporting; without it,
    or for an unknown code, the generic reason stands.
    """
    failures = globals().get("EXTRACTION_FAILURES") or {}
    return failures.get(answer.get("extraction_failure"), CHECK_REASONS["not_extractable"])


def split_held(held, choices):
    """Turn the dialog's choices into confirmed books for the second job and skipped outcomes."""
    confirmed = []
    skipped = []
    for (book, _answer), choice in zip(held, choices, strict=True):
        if choice:
            confirmed.append(replace(book, main_text_confirmed=True))
        else:
            skipped.append(Outcome(book.title, SKIPPED))
    return confirmed, skipped


def _classify_check(title: str, answer: dict) -> tuple[str, Outcome | None]:
    """What a Push check answer asks the Send job to do: send, report or hold."""
    if answer.get("status") == 404:
        return "unsupported", None
    if answer.get("reason"):
        return "report", Outcome(title, answer["reason"])
    decision = answer.get("main_text_decision")
    if decision in ("declared", "recognised"):
        return "send", None
    if decision == "none":
        if answer.get("undeclared_reason") == "not_extractable":
            return "report", Outcome(title, UNREADABLE, _extraction_failure_text(answer))
        return "held", None
    error = answer.get("error") or "Mouseion answered with an unexpected check response."
    return "report", Outcome(title, ERROR, error)


def _send_one_book(settings, book, check, send, check_unsupported):
    """Check and send one book; returns outcomes, a held entry, whether to stop and whether checks are unsupported."""
    if book.epub_path is None:
        return [Outcome(book.title, NO_EPUB)], None, False, check_unsupported
    if not check_unsupported and settings.check_before_send:
        answer = check(settings, book)
        action, outcome = _classify_check(book.title, answer)
        if action == "report":
            return [outcome], None, False, check_unsupported
        if action == "held":
            return [], (book, answer), False, check_unsupported
        if action == "unsupported":
            check_unsupported = True
    outcome = send(settings, book)
    return [outcome], None, outcome.kind == UNAUTHORIZED, check_unsupported


def run_send(  # noqa: PLR0913 - run_push's injectable collaborators plus the check
    settings, books, notifications=None, abort=None, check=check_book, send=send_book
) -> SendResult:
    """Check each book first, pushing decided books and holding those without a Main text decision."""
    outcomes = []
    held = []
    stopped = False
    check_unsupported = False
    for index, book in enumerate(books):
        if stopped or (abort is not None and abort.is_set()):
            stopped = True
            outcomes.append(Outcome(book.title, CANCELLED))
            continue
        sent, entry, stopped, check_unsupported = _send_one_book(settings, book, check, send, check_unsupported)
        outcomes.extend(sent)
        if entry is not None:
            held.append(entry)
        if notifications is not None:
            notifications.put(((index + 1) / len(books), book.title))
    return SendResult(outcomes, held, settings)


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


_UNSENT_LINES = {
    NO_EPUB: "no EPUB format",
    CANCELLED: "not sent",
    SKIPPED: "skipped (no Main text decision)",
}


def _line(outcome: Outcome) -> str:
    kind = outcome.kind
    if kind in RESULTS:
        return f"{outcome.title}: {RESULTS[kind]}"
    if kind in REFUSALS:
        return f"{outcome.title}: refused ({REFUSALS[kind]})"
    if kind in _UNSENT_LINES:
        return f"{outcome.title}: {_UNSENT_LINES[kind]}"
    if kind == UNREADABLE:
        return f"{outcome.title}: not sent ({outcome.detail})"
    return f"{outcome.title}: {outcome.detail}"


def summarize(outcomes) -> str:
    counts = {kind: sum(1 for o in outcomes if o.kind == kind) for kind in RESULTS}
    parts = [f"{counts[kind]} {label}" for kind, label in RESULTS.items() if counts[kind]]
    for label, kinds in (
        ("refused", REFUSALS),
        ("no EPUB", (NO_EPUB,)),
        ("skipped", (SKIPPED,)),
        ("failed", (ERROR, UNAUTHORIZED)),
        ("not sent", (CANCELLED, UNREADABLE)),
    ):
        count = sum(1 for o in outcomes if o.kind in kinds)
        if count:
            parts.append(f"{count} {label}")
    noun = "book" if len(outcomes) == 1 else "books"
    head = f"{len(outcomes)} {noun}: " + ", ".join(parts)
    return "\n".join([head, "", *(_line(o) for o in outcomes)])

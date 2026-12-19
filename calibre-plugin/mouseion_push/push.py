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
FILE_TOO_LARGE = "file_too_large"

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
GUIDE_LABEL = "How to prepare an EPUB:"

# Mouseion addresses that answered the check endpoint with 404 in this Calibre
# session, so later checks and Send jobs skip the check for the session.
_UNSUPPORTED_CHECK_ADDRESSES: set[str] = set()


def _session_address(address: str) -> str:
    return address.rstrip("/")


def guide_url(address: str) -> str:
    return _session_address(address) + "/devices#preparing-epubs"


def guide_line(address: str) -> str:
    return f"{GUIDE_LABEL} {guide_url(address)}"


def _check_supported(settings: Settings) -> bool:
    return _session_address(settings.address) not in _UNSUPPORTED_CHECK_ADDRESSES


def _remember_check_unsupported(settings: Settings) -> None:
    _UNSUPPORTED_CHECK_ADDRESSES.add(_session_address(settings.address))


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
    # The EPUB bytes read when the book was checked in this job, so a later
    # confirmation sends the exact bytes the learner confirmed (ADR 0205 §5).
    epub_bytes: bytes | None = None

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


def encode_multipart(
    metadata: dict, epub_path, cover: bytes | None, epub_bytes: bytes | None = None
) -> tuple[bytes, str]:
    """The metadata part, then the library's EPUB byte for byte, then the cover."""
    boundary = uuid.uuid4().hex
    crlf = b"\r\n"
    epub = epub_bytes if epub_bytes is not None else Path(epub_path).read_bytes()
    parts = [
        (b'name="metadata"', b"application/json", json.dumps(metadata).encode()),
        (b'name="epub"; filename="book.epub"', b"application/epub+zip", epub),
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
    if answer.get("same_as_current_library_file"):
        lines = [f"{title}: same as the current Library file — no decision needed"]
        if answer.get("epub_version"):
            lines.append(f"EPUB version: {answer['epub_version']}")
        return lines
    decision = answer.get("main_text_decision")
    if decision == "declared":
        line = f"{title}: Main text marked (landmarks)"
    elif decision == "recognised":
        source = answer.get("main_text_source", "")
        line = f"{title}: recognised ({RECOGNISED_SOURCES.get(source, source)})"
    else:
        reason = answer.get("undeclared_reason", "")
        text = _extraction_failure_text(answer) if reason == "not_extractable" else CHECK_REASONS.get(reason, reason)
        line = f"{title}: no Main text decision — {text}"
    lines = [line]
    if answer.get("epub_version"):
        lines.append(f"EPUB version: {answer['epub_version']}")
    return [*lines, *describe_units(answer.get("units", []))]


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


def _load_epub(book: BookToSend) -> tuple[bytes | None, str]:
    """Load one book's EPUB bytes within the size limit, or report why not."""
    if book.epub_bytes is not None:
        if len(book.epub_bytes) > MAX_EPUB_BYTES:
            return None, FILE_TOO_LARGE
        return book.epub_bytes, ""
    try:
        path = Path(book.epub_path)
        if path.stat().st_size > MAX_EPUB_BYTES:
            return None, FILE_TOO_LARGE
        return path.read_bytes(), ""
    except OSError as error:
        return None, f"Could not read the EPUB: {error}"


def send_book(settings, book, urlopen=urllib.request.urlopen, sleep=_sleep) -> Outcome:
    """Send one book, retrying network errors and gateway errors with a growing backoff."""
    epub, failure = _load_epub(book)
    if failure == FILE_TOO_LARGE:
        return Outcome(book.title, FILE_TOO_LARGE)
    if failure:
        return Outcome(book.title, ERROR, failure)
    body, content_type = encode_multipart(build_metadata(book), book.epub_path, book.cover, epub)
    status, answer, failure = _post_with_retries(_request(settings, BOOKS_PATH, body, content_type), urlopen, sleep)
    if status == 0:
        return Outcome(book.title, ERROR, failure)
    if status == 401:
        return Outcome(book.title, UNAUTHORIZED, "Mouseion rejected the username or password.")
    return interpret(book.title, status, answer)


def check_book(settings, book, urlopen=urllib.request.urlopen, sleep=_sleep) -> dict:
    """Check one book with Mouseion without pushing it."""
    epub, read_failure = _load_epub(book)
    if read_failure:
        return {"reason" if read_failure == FILE_TOO_LARGE else "error": read_failure}
    body, content_type = encode_multipart(build_metadata(book), book.epub_path, None, epub)
    status, answer, failure = _post_with_retries(_request(settings, CHECK_PATH, body, content_type), urlopen, sleep)
    if status == 0:
        return {"error": failure}
    if status == 404:
        _remember_check_unsupported(settings)
        return {"status": 404}
    if status == 401:
        return {"status": 401, "error": "Mouseion rejected the username or password."}
    if status in (200, 413, 422) and isinstance(answer, dict):
        return answer
    return {"error": f"Mouseion answered with an unexpected response ({status})."}


class _LoopControl:
    def __init__(self):
        self.stopped = False

    def cancel(self):
        self.stopped = True


def _walk_books(books, abort, notifications):
    """Yield (control, book, cancelled) per book, sharing abort and progress policy."""
    control = _LoopControl()
    for index, book in enumerate(books):
        cancelled = control.stopped or (abort is not None and abort.is_set())
        if cancelled:
            control.stopped = True
        yield control, book, cancelled
        if notifications is not None and not cancelled:
            notifications.put(((index + 1) / len(books), book.title))


def run_check(settings, books, check=None, abort=None, notifications=None) -> str:
    """The check job: report each book's Main text decision, never pushing."""
    check = check or check_book
    blocks = []
    for _, book, cancelled in _walk_books(books, abort, notifications):
        if cancelled:
            blocks.append(f"{book.title}: not checked (cancelled)")
        elif book.epub_path is None:
            blocks.append(f"{book.title}: no EPUB format")
        elif not _check_supported(settings):
            blocks.append("\n".join(describe_check(book.title, {"status": 404})))
        else:
            answer = check(settings, book)
            if answer.get("status") == 404:
                _remember_check_unsupported(settings)
            blocks.append("\n".join(describe_check(book.title, answer)))
    return "\n\n".join([*blocks, guide_line(settings.address)])


def _extraction_failure_text(answer: dict) -> str:
    """Reason text for a file Mouseion can't extract."""
    return EXTRACTION_FAILURES.get(answer.get("extraction_failure"), CHECK_REASONS["not_extractable"])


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
    outcome = None
    if answer.get("status") == 404:
        action = "unsupported"
    elif answer.get("reason"):
        action, outcome = "report", Outcome(title, answer["reason"])
    elif answer.get("error"):
        kind = UNAUTHORIZED if answer.get("status") == 401 else ERROR
        action, outcome = "report", Outcome(title, kind, answer["error"])
    elif answer.get("same_as_current_library_file") or answer.get("main_text_decision") in ("declared", "recognised"):
        action = "send"
    elif answer.get("main_text_decision") == "none":
        if answer.get("undeclared_reason") == "not_extractable":
            action, outcome = "report", Outcome(title, UNREADABLE, _extraction_failure_text(answer))
        else:
            action = "held"
    else:
        action, outcome = "report", Outcome(title, ERROR, "Mouseion answered with an unexpected check response.")
    return action, outcome


def _send_one_book(settings, book, check, send):
    """Check and send one book; returns outcomes, a held entry and whether to stop the batch."""
    if book.epub_path is None:
        return [Outcome(book.title, NO_EPUB)], None, False
    if not settings.check_before_send or not _check_supported(settings):
        outcome = send(settings, book)
        return [outcome], None, outcome.kind == UNAUTHORIZED
    epub, failure = _load_epub(book)
    if failure:
        if failure == FILE_TOO_LARGE:
            outcome = Outcome(book.title, FILE_TOO_LARGE)
        else:
            outcome = Outcome(book.title, ERROR, failure)
        return [outcome], None, False
    checked = replace(book, epub_bytes=epub)
    answer = check(settings, checked)
    action, outcome = _classify_check(book.title, answer)
    if action == "held":
        return [], (checked, answer), False
    if action == "report":
        return [outcome], None, outcome.kind == UNAUTHORIZED
    if action == "unsupported":
        _remember_check_unsupported(settings)
    outcome = send(settings, checked)
    return [outcome], None, outcome.kind == UNAUTHORIZED


def run_send(  # noqa: PLR0913 - run_push's injectable collaborators plus the check
    settings, books, notifications=None, abort=None, check=check_book, send=send_book
) -> SendResult:
    """Check each book first, pushing decided books and holding those without a Main text decision."""
    outcomes = []
    held = []
    for control, book, cancelled in _walk_books(books, abort, notifications):
        if cancelled:
            outcomes.append(Outcome(book.title, CANCELLED))
            continue
        sent, entry, stop = _send_one_book(settings, book, check, send)
        outcomes.extend(sent)
        if entry is not None:
            held.append(entry)
        if stop:
            control.cancel()
    return SendResult(outcomes, held, settings)


def run_push(settings, books, notifications=None, abort=None, send=send_book):
    """The background job: send each book in turn, reporting progress, stopping on abort or bad credentials."""
    outcomes = []
    for control, book, cancelled in _walk_books(books, abort, notifications):
        if cancelled:
            outcomes.append(Outcome(book.title, CANCELLED))
            continue
        if book.epub_path is None:
            outcomes.append(Outcome(book.title, NO_EPUB))
        else:
            outcome = send(settings, book)
            outcomes.append(outcome)
            if outcome.kind == UNAUTHORIZED:
                control.cancel()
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

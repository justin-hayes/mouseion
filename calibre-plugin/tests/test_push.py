import email
import io
import json
import urllib.error
from dataclasses import replace
from functools import partial
from pathlib import Path

import pytest

from mouseion_push.push import (
    CANCELLED,
    CHECK_REASONS,
    CHECK_UNSUPPORTED,
    ERROR,
    EXTRACTION_FAILURES,
    NO_EPUB,
    REFUSALS,
    SKIPPED,
    UNAUTHORIZED,
    UNREADABLE,
    BookToSend,
    Outcome,
    build_metadata,
    check_book,
    describe_check,
    describe_units,
    encode_multipart,
    interpret,
    run_check,
    run_push,
    run_send,
    send_book,
    split_held,
    summarize,
)
from mouseion_push.settings import Settings
from mouseion_push.version import PLUGIN_VERSION

SETTINGS = Settings("http://mouseion.example", "library", "secret")
CONTRACT = sorted((Path(__file__).resolve().parents[1] / "contract").glob("*.json"))
CHECK_CONTRACT = sorted((Path(__file__).resolve().parents[1] / "contract" / "check").glob("*.json"))
CHECK_DIALOG = {
    "declared": [
        "Faust: Main text marked (landmarks)",
        "EPUB version: 3.0",
        "Analysed: 2 sections, from “Kapitel eins” to “Kapitel zwei”",
        "Left out: “Vorwort”, “Bibliographie”",
    ],
    "recognised": [
        "Faust: recognised (Project Gutenberg)",
        "EPUB version: 3.0",
        "Analysed: 3 sections, from “Anfang” to “Lizenz”",
        "Left out: “illustration”",
    ],
    "epub2": [
        f"Faust: no Main text decision — {CHECK_REASONS['epub2']}",
        "EPUB version: 2.0",
        "Analysed: 5 sections, from “Vorspiel” to “excerpt-5”",
    ],
    "not_epub": [f"Faust: refused ({REFUSALS['not_epub']})"],
    "language_missing": [f"Faust: refused ({REFUSALS['language_missing']})"],
    "no_identifier": [
        f"Faust: no Main text decision — {EXTRACTION_FAILURES['no_identifier']}",
        "EPUB version: 3.0",
    ],
    "no_readable_text": [
        f"Faust: no Main text decision — {EXTRACTION_FAILURES['no_readable_text']}",
        "EPUB version: 3.0",
    ],
}
VERSION = ".".join(map(str, PLUGIN_VERSION))


class _Response(io.BytesIO):
    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


def _book(tmp_path, metadata=None, cover=None, epub=True):
    metadata = metadata or {"uuid": "u-1", "title": "Faust", "authors": ["Goethe"], "languages": ["deu"]}
    path = None
    if epub:
        path = tmp_path / "book.epub"
        path.write_bytes(b"PK-epub-bytes")
    return BookToSend(
        metadata["uuid"],
        metadata["title"],
        metadata["authors"],
        metadata["languages"],
        path,
        cover,
        main_text_confirmed=bool(metadata.get("main_text_confirmed", False)),
    )


def _http_error(code, body=b"{}"):
    return urllib.error.HTTPError("http://x", code, "err", {}, io.BytesIO(body))


def _answering(*steps):
    """A urlopen that plays each step: a response body, or an exception to raise."""
    seen = []
    queue = list(steps)

    def urlopen(request, timeout):
        seen.append(request)
        step = queue.pop(0)
        if isinstance(step, Exception):
            raise step
        return _Response(json.dumps(step).encode())

    return urlopen, seen


def _sender(urlopen, sleep=lambda _: None):
    """A send_book bound to the test's transport, for run_push."""
    return partial(send_book, urlopen=urlopen, sleep=sleep)


def test_the_plugin_version_is_0_3_0():
    assert PLUGIN_VERSION == (0, 3, 0)


@pytest.mark.parametrize("path", CONTRACT, ids=lambda p: p.stem)
def test_the_request_built_for_a_contract_case_is_the_fixtures_request(path, tmp_path):
    case = json.loads(path.read_text())
    metadata = case["request"]["metadata"]
    book = _book(tmp_path, metadata)

    built = build_metadata(book)

    assert built == {**metadata, "plugin_version": VERSION}


@pytest.mark.parametrize("path", CONTRACT, ids=lambda p: p.stem)
def test_the_answer_of_a_contract_case_is_interpreted_as_its_result_or_refusal(path):
    case = json.loads(path.read_text())
    answer = case["answer"]

    outcome = interpret("Faust", case["status"], answer)

    assert outcome.kind == answer.get("result", answer.get("reason"))
    assert outcome.title == "Faust"


def test_a_book_given_the_str_path_calibre_returns_is_sent(tmp_path):
    path = tmp_path / "book.epub"
    path.write_bytes(b"PK-epub-bytes")
    book = BookToSend("u-1", "Faust", ["Goethe"], ["deu"], str(path))
    urlopen, _ = _answering({"result": "added", "book_id": "b1"})

    outcome = send_book(SETTINGS, book, urlopen=urlopen, sleep=lambda _: None)

    assert book.epub_path == path
    assert outcome.kind == "added"


def test_the_multipart_body_has_metadata_then_the_unchanged_epub_then_the_cover(tmp_path):
    book = _book(tmp_path, cover=b"jpeg-bytes")

    body, content_type = encode_multipart(build_metadata(book), book.epub_path, book.cover)

    message = email.message_from_bytes(b"Content-Type: " + content_type.encode() + b"\r\n\r\n" + body)
    parts = message.get_payload()
    assert [part.get_param("name", header="content-disposition") for part in parts] == ["metadata", "epub", "cover"]
    assert "as_read" not in json.loads(parts[0].get_payload(decode=True))
    assert parts[1].get_payload(decode=True) == b"PK-epub-bytes"
    assert parts[2].get_payload(decode=True) == b"jpeg-bytes"


def test_a_book_without_a_cover_sends_no_cover_part(tmp_path):
    book = _book(tmp_path)

    body, content_type = encode_multipart(build_metadata(book), book.epub_path, None)

    message = email.message_from_bytes(b"Content-Type: " + content_type.encode() + b"\r\n\r\n" + body)
    assert len(message.get_payload()) == 2


def test_sending_posts_to_the_books_endpoint_with_the_credential_headers(tmp_path):
    urlopen, seen = _answering({"result": "added", "book_id": "b1"})

    outcome = send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)

    assert outcome.kind == "added"
    assert seen[0].full_url == "http://mouseion.example/calibre/v1/books"
    assert seen[0].get_method() == "POST"
    assert seen[0].get_header("X-auth-user") == "library"
    assert seen[0].get_header("X-auth-key") == "secret", "the key is the password itself, not an MD5 of it"


@pytest.mark.parametrize("reason", sorted(REFUSALS))
def test_every_refusal_reason_has_its_own_summary_line(reason):
    assert summarize([Outcome("T", reason)]).splitlines()[-1] == f"T: refused ({REFUSALS[reason]})"


def test_a_network_error_is_retried_with_a_growing_backoff_then_succeeds(tmp_path):
    urlopen, seen = _answering(urllib.error.URLError("down"), TimeoutError(), {"result": "added"})
    delays = []

    outcome = send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=delays.append)

    assert outcome.kind == "added"
    assert len(seen) == 3
    assert delays == [1, 2]


def test_a_network_error_that_never_clears_is_reported_after_the_last_attempt(tmp_path):
    urlopen, seen = _answering(*[urllib.error.URLError("down")] * 4)
    delays = []

    outcome = send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=delays.append)

    assert outcome.kind == "error"
    assert "down" in outcome.detail
    assert len(seen) == 4
    assert delays == [1, 2, 4]


def test_a_gateway_error_is_retried_but_other_server_errors_are_not(tmp_path):
    urlopen, seen = _answering(_http_error(503), {"result": "unchanged"})
    assert send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None).kind == "unchanged"
    assert len(seen) == 2

    urlopen, seen = _answering(_http_error(500))
    outcome = send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)
    assert outcome.kind == "error"
    assert len(seen) == 1


def test_a_refusal_is_read_from_the_422_body_and_not_retried(tmp_path):
    urlopen, seen = _answering(_http_error(422, b'{"reason": "language_english"}'))

    outcome = send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)

    assert outcome.kind == "language_english"
    assert len(seen) == 1


def test_a_413_refusal_is_read_from_the_body_and_not_retried(tmp_path):
    urlopen, seen = _answering(_http_error(413, b'{"reason": "file_too_large"}'))

    outcome = send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)

    assert outcome.kind == "file_too_large"
    assert len(seen) == 1


def test_a_file_over_100_mib_is_not_sent_and_the_summary_says_so(tmp_path, monkeypatch):
    monkeypatch.setattr("mouseion_push.push.MAX_EPUB_BYTES", 4)
    book = _book(tmp_path)
    book.epub_path.write_bytes(b"12345")
    urlopen, seen = _answering()

    outcome = send_book(SETTINGS, book, urlopen=urlopen, sleep=lambda _: None)

    assert outcome.kind == "file_too_large"
    assert seen == []
    assert "over 100 MiB and was not sent" in summarize([outcome])


def test_a_file_of_exactly_the_limit_is_sent(tmp_path, monkeypatch):
    monkeypatch.setattr("mouseion_push.push.MAX_EPUB_BYTES", 5)
    book = _book(tmp_path)
    book.epub_path.write_bytes(b"12345")
    urlopen, seen = _answering({"result": "added"})

    outcome = send_book(SETTINGS, book, urlopen=urlopen, sleep=lambda _: None)

    assert outcome.kind == "added"
    assert len(seen) == 1


def test_a_str_epub_path_as_calibre_gives_it_is_sent(tmp_path):
    book = _book(tmp_path)
    book = BookToSend(book.uuid, book.title, book.authors, book.languages, str(book.epub_path), book.cover)
    urlopen, seen = _answering({"result": "added"})

    outcome = send_book(SETTINGS, book, urlopen=urlopen, sleep=lambda _: None)

    assert outcome.kind == "added"
    assert len(seen) == 1


def test_rejected_credentials_are_an_error_without_retry(tmp_path):
    urlopen, seen = _answering(_http_error(401))

    outcome = send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)

    assert outcome.kind == "unauthorized"
    assert len(seen) == 1


def test_a_book_with_no_epub_is_skipped_without_a_request(tmp_path):
    urlopen, seen = _answering()

    outcomes = run_push(SETTINGS, [_book(tmp_path, epub=False)], send=_sender(urlopen))

    assert [o.kind for o in outcomes] == [NO_EPUB]
    assert seen == []


def test_the_job_sends_each_book_reports_progress_and_stops_on_abort(tmp_path):
    urlopen, seen = _answering({"result": "added"}, {"result": "added"})
    progress = []

    class Notifications:
        def put(self, item):
            progress.append(item)

    class Abort:
        def __init__(self):
            self.calls = 0

        def is_set(self):
            self.calls += 1
            return self.calls > 1

    books = [_book(tmp_path), _book(tmp_path), _book(tmp_path)]
    outcomes = run_push(SETTINGS, books, notifications=Notifications(), abort=Abort(), send=_sender(urlopen))

    assert [o.kind for o in outcomes] == ["added", "cancelled", "cancelled"]
    assert len(seen) == 1
    assert progress == [(pytest.approx(1 / 3), "Faust")]


def test_rejected_credentials_stop_the_remaining_books(tmp_path):
    urlopen, seen = _answering(_http_error(401))

    outcomes = run_push(SETTINGS, [_book(tmp_path), _book(tmp_path)], send=_sender(urlopen))

    assert [o.kind for o in outcomes] == ["unauthorized", "cancelled"]
    assert len(seen) == 1


def test_the_summary_lists_every_result_and_refusal_with_its_reason(tmp_path):
    outcomes = [
        Outcome("A", "added"),
        Outcome("B", "restored"),
        Outcome("C", "updated"),
        Outcome("D", "new_file"),
        Outcome("E", "unchanged"),
        Outcome("F", "language_english"),
        Outcome("G", "ambiguous_book"),
        Outcome("H", NO_EPUB),
        Outcome("I", "error", "Could not reach Mouseion: down"),
    ]

    text = summarize(outcomes)

    assert (
        text.splitlines()[0]
        == "9 books: 1 added, 1 restored, 1 updated, 1 new file, 1 unchanged, 2 refused, 1 no EPUB, 1 failed"
    )
    for line in ["A: added", "B: restored", "C: updated", "D: new file", "E: unchanged", "H: no EPUB format"]:
        assert line in text
    assert "F: refused (" in text
    assert "G: refused (" in text
    assert "I: Could not reach Mouseion: down" in text


def test_an_error_body_that_is_not_json_still_reports_the_status(tmp_path):
    urlopen, _ = _answering(_http_error(500, b"<html>oops</html>"))

    outcome = send_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)

    assert outcome.kind == "error"
    assert "500" in outcome.detail


def test_the_summary_counts_books_left_unsent():
    text = summarize(
        [Outcome("A", "unauthorized", "Mouseion rejected the username or password."), Outcome("B", "cancelled")]
    )

    assert text.splitlines()[0] == "2 books: 1 failed, 1 not sent"
    assert "B: not sent" in text


def test_the_check_contract_covers_every_expected_case():
    assert {path.stem for path in CHECK_CONTRACT} == set(CHECK_DIALOG)


@pytest.mark.parametrize("path", CHECK_CONTRACT, ids=lambda p: p.stem)
def test_every_check_contract_answer_maps_to_its_dialog_lines(path):
    case = json.loads(path.read_text())
    title = case["request"]["metadata"]["title"]

    assert describe_check(title, case["answer"]) == CHECK_DIALOG[path.stem]


def test_describe_units_names_the_first_and_last_analysed_titles():
    units = [
        {"title": "Vorwort", "characters": 26, "main_text": False},
        {"title": "Kapitel eins", "characters": 38, "main_text": True},
        {"title": "Anhang", "characters": 12, "main_text": False},
        {"title": "Kapitel zwei", "characters": 38, "main_text": True},
        {"title": "Bibliographie", "characters": 35, "main_text": False},
    ]

    assert describe_units(units) == [
        "Analysed: 2 sections, from “Kapitel eins” to “Kapitel zwei”",
        "Left out: “Vorwort”, “Anhang”, “Bibliographie”",
    ]


def test_describe_units_lists_eight_left_out_titles_then_the_rest():
    units = [{"title": f"Front {n}", "characters": 10, "main_text": False} for n in range(1, 11)]
    units.append({"title": "Body", "characters": 100, "main_text": True})

    assert describe_units(units) == [
        "Analysed: 1 sections, from “Body” to “Body”",
        "Left out: “Front 1”, “Front 2”, “Front 3”, “Front 4”, “Front 5”, “Front 6”, “Front 7”, “Front 8” and 2 more",
    ]


def test_describe_units_with_nothing_left_out_shows_only_the_analysed_line():
    units = [
        {"title": "First", "characters": 5, "main_text": True},
        {"title": "Last", "characters": 7, "main_text": True},
    ]

    assert describe_units(units) == ["Analysed: 2 sections, from “First” to “Last”"]


def test_describe_units_of_an_unextractable_file_is_empty():
    assert describe_units([]) == []
    assert describe_check(
        "Faust",
        {
            "epub_version": "",
            "main_text_decision": "none",
            "main_text_source": "whole_snapshot",
            "undeclared_reason": "not_extractable",
            "units": [],
        },
    ) == [f"Faust: no Main text decision — {CHECK_REASONS['not_extractable']}"]


@pytest.mark.parametrize("reason", sorted(CHECK_REASONS))
def test_every_check_reason_has_its_own_text(reason):
    assert CHECK_REASONS[reason]

    lines = describe_check(
        "Faust",
        {"main_text_decision": "none", "main_text_source": "whole_snapshot", "undeclared_reason": reason},
    )

    assert lines == [f"Faust: no Main text decision — {CHECK_REASONS[reason]}"]


@pytest.mark.parametrize("failure", sorted(EXTRACTION_FAILURES))
def test_every_extraction_failure_has_its_own_text(failure):
    assert EXTRACTION_FAILURES[failure]

    lines = describe_check(
        "Faust",
        {
            "extractable": False,
            "extraction_failure": failure,
            "main_text_decision": "none",
            "main_text_source": "whole_snapshot",
            "undeclared_reason": "not_extractable",
        },
    )

    assert lines == [f"Faust: no Main text decision — {EXTRACTION_FAILURES[failure]}"]


def test_an_unknown_or_missing_extraction_failure_falls_back_to_the_generic_text():
    for answer in (
        {"extractable": False, "main_text_decision": "none", "undeclared_reason": "not_extractable"},
        {
            "extractable": False,
            "extraction_failure": "something_new",
            "main_text_decision": "none",
            "undeclared_reason": "not_extractable",
        },
    ):
        assert describe_check("Faust", answer) == [f"Faust: no Main text decision — {CHECK_REASONS['not_extractable']}"]


def test_a_markup_convention_check_is_recognised():
    answer = {"main_text_decision": "recognised", "main_text_source": "markup_convention"}

    assert describe_check("Faust", answer) == ["Faust: recognised (Markup convention)"]


def test_an_older_mouseion_check_answer_says_it_cannot_check():
    assert describe_check("Faust", {"status": 404}) == [CHECK_UNSUPPORTED]


def test_checking_posts_to_the_check_endpoint_without_a_cover(tmp_path):
    report = {"epub_version": "3.0", "main_text_decision": "declared", "main_text_source": "landmarks"}
    urlopen, seen = _answering(report)

    answer = check_book(SETTINGS, _book(tmp_path, cover=b"jpeg-bytes"), urlopen=urlopen, sleep=lambda _: None)

    assert answer == report
    assert seen[0].full_url == "http://mouseion.example/calibre/v1/books/check"
    assert seen[0].get_method() == "POST"
    assert seen[0].get_header("X-auth-user") == "library"
    assert seen[0].get_header("X-auth-key") == "secret"
    message = email.message_from_bytes(
        b"Content-Type: " + seen[0].get_header("Content-type").encode() + b"\r\n\r\n" + seen[0].data
    )
    assert [part.get_param("name", header="content-disposition") for part in message.get_payload()] == [
        "metadata",
        "epub",
    ]


def test_checking_a_file_over_100_mib_is_not_sent(tmp_path, monkeypatch):
    monkeypatch.setattr("mouseion_push.push.MAX_EPUB_BYTES", 4)
    book = _book(tmp_path)
    book.epub_path.write_bytes(b"12345")
    urlopen, seen = _answering()

    answer = check_book(SETTINGS, book, urlopen=urlopen, sleep=lambda _: None)

    assert answer == {"reason": "file_too_large"}
    assert seen == []
    assert describe_check("Faust", answer) == [f"Faust: refused ({REFUSALS['file_too_large']})"]


def test_a_check_refusal_is_read_from_the_body_and_not_retried(tmp_path):
    urlopen, seen = _answering(_http_error(422, b'{"reason": "language_missing"}'))

    answer = check_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)

    assert answer == {"reason": "language_missing"}
    assert len(seen) == 1


def test_a_404_from_the_check_endpoint_is_reported_as_unsupported(tmp_path):
    urlopen, seen = _answering(_http_error(404))

    answer = check_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)

    assert answer == {"status": 404}
    assert len(seen) == 1
    assert CHECK_UNSUPPORTED in describe_check("Faust", answer)


def test_a_404_from_the_check_skips_the_check_for_the_session(tmp_path):
    urlopen, seen = _answering(_http_error(404), {"result": "added"}, {"result": "added"})
    settings = Settings("http://mouseion.example", "library", "secret")
    books = [_named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")]

    result = run_send(
        settings,
        books,
        check=partial(check_book, urlopen=urlopen, sleep=lambda _: None),
        send=partial(send_book, urlopen=urlopen, sleep=lambda _: None),
    )

    assert [o.kind for o in result.outcomes] == ["added", "added"]
    assert len(seen) == 3, "the first check answered 404 and the two book pushes followed without another check"

    checked = []

    def should_not_check(settings, book):
        checked.append(book.title)
        raise AssertionError("the session already knows this Mouseion cannot check")

    again = run_send(settings, books, check=should_not_check, send=_successful_send()[0])
    assert [o.kind for o in again.outcomes] == ["added", "added"]
    assert checked == []

    report = run_check(settings, books, check=should_not_check)
    assert CHECK_UNSUPPORTED in report
    assert "First" not in report, "the unsupported check is reported without a book decision"
    assert "Second" not in report
    assert checked == [], "the check action also skips the request for the session"


def test_a_check_retries_a_network_error_then_succeeds(tmp_path):
    report = {"epub_version": "3.0", "main_text_decision": "declared", "main_text_source": "landmarks"}
    urlopen, seen = _answering(urllib.error.URLError("down"), report)
    delays = []

    answer = check_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=delays.append)

    assert answer == report
    assert len(seen) == 2
    assert delays == [1]


def test_a_check_retries_gateway_errors_but_not_other_server_errors(tmp_path):
    report = {"epub_version": "3.0", "main_text_decision": "declared", "main_text_source": "landmarks"}
    urlopen, seen = _answering(_http_error(503), report)
    assert check_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None) == report
    assert len(seen) == 2

    urlopen, seen = _answering(_http_error(500))
    answer = check_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)
    assert "unexpected response (500)" in answer["error"]
    assert len(seen) == 1


def test_a_check_of_rejected_credentials_is_an_error_without_retry(tmp_path):
    urlopen, seen = _answering(_http_error(401))

    answer = check_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=lambda _: None)

    assert answer == {"status": 401, "error": "Mouseion rejected the username or password."}
    assert len(seen) == 1
    assert describe_check("Faust", answer) == ["Faust: Mouseion rejected the username or password."]


def test_a_check_that_cannot_reach_mouseion_reports_the_failure(tmp_path):
    urlopen, _ = _answering(*[urllib.error.URLError("down")] * 4)
    delays = []

    answer = check_book(SETTINGS, _book(tmp_path), urlopen=urlopen, sleep=delays.append)

    assert "down" in answer["error"]
    assert delays == [1, 2, 4]
    assert describe_check("Faust", answer) == ["Faust: Could not reach Mouseion: down"]


def test_the_check_report_lists_books_and_links_to_preparing_epubs(tmp_path):
    checked = []

    def check(settings, book):
        checked.append(book.title)
        return {"epub_version": "3.0", "main_text_decision": "declared", "main_text_source": "landmarks"}

    first = _book(tmp_path)
    no_epub = _book(tmp_path, metadata={"uuid": "u-2", "title": "Second", "authors": [], "languages": []}, epub=False)

    report = run_check(SETTINGS, [first, no_epub], check=check)

    assert checked == ["Faust"]
    assert report == (
        "Faust: Main text marked (landmarks)\nEPUB version: 3.0\n\n"
        "Second: no EPUB format\n\n"
        "How to prepare an EPUB: http://mouseion.example/devices#preparing-epubs"
    )


def _named_book(tmp_path, uuid, title):
    book = _book(tmp_path, metadata={"uuid": uuid, "title": title, "authors": [], "languages": ["deu"]})
    path = tmp_path / f"{uuid}.epub"
    path.write_bytes(b"PK-epub-bytes")
    return replace(book, epub_path=path)


def _successful_send():
    sent = []

    def send(settings, book):
        sent.append(book)
        return Outcome(book.title, "added")

    return send, sent


def test_a_declared_book_pushes_without_being_held(tmp_path):
    book = _book(tmp_path)
    send, sent = _successful_send()
    checked_bytes = b"PK-epub-bytes"

    result = run_send(
        SETTINGS,
        [book],
        check=lambda settings, b: {"main_text_decision": "declared", "main_text_source": "landmarks"},
        send=send,
    )

    assert result.outcomes == [Outcome("Faust", "added")]
    assert result.held == []
    assert result.settings == SETTINGS
    assert sent == [replace(book, epub_bytes=checked_bytes)]


def test_a_recognised_book_pushes_without_being_held(tmp_path):
    book = _book(tmp_path)
    send, sent = _successful_send()

    result = run_send(
        SETTINGS,
        [book],
        check=lambda settings, b: {"main_text_decision": "recognised", "main_text_source": "distributor"},
        send=send,
    )

    assert result.outcomes == [Outcome("Faust", "added")]
    assert result.held == []
    assert sent == [replace(book, epub_bytes=b"PK-epub-bytes")]


def test_an_epub2_book_is_held_and_not_sent(tmp_path):
    book = _book(tmp_path)
    send, sent = _successful_send()
    answer = {"main_text_decision": "none", "main_text_source": "whole_snapshot", "undeclared_reason": "epub2"}

    result = run_send(SETTINGS, [book], check=lambda settings, b: answer, send=send)

    assert result.outcomes == []
    assert result.held == [(replace(book, epub_bytes=b"PK-epub-bytes"), answer)]
    assert sent == []


def test_a_confirmed_held_book_is_sent_with_main_text_confirmed(tmp_path):
    book = _book(tmp_path)
    answer = {"main_text_decision": "none", "undeclared_reason": "epub2"}
    result = run_send(SETTINGS, [book], check=lambda settings, b: answer, send=lambda settings, b: None)
    sent = []

    def send(settings, b):
        sent.append(build_metadata(b))
        return Outcome(b.title, "added")

    confirmed, skipped = split_held(result.held, [True])
    outcomes = run_push(SETTINGS, confirmed, send=send)

    assert skipped == []
    assert len(confirmed) == 1
    assert confirmed[0].main_text_confirmed is True
    assert sent == [{**build_metadata(book), "main_text_confirmed": True}]
    assert outcomes == [Outcome("Faust", "added")]


def test_an_unconfirmed_held_book_is_skipped_and_never_sent(tmp_path):
    book = _book(tmp_path)
    answer = {"main_text_decision": "none", "undeclared_reason": "epub2"}
    result = run_send(SETTINGS, [book], check=lambda settings, b: answer, send=lambda settings, b: None)
    sent = []

    def send(settings, b):
        sent.append(b)
        return Outcome(b.title, "added")

    confirmed, skipped = split_held(result.held, [False])

    assert confirmed == []
    assert skipped == [Outcome("Faust", SKIPPED)]
    assert run_push(SETTINGS, confirmed, send=send) == []
    assert sent == []


def test_an_unextractable_book_is_unreadable_and_never_sent_or_held(tmp_path):
    book = _book(tmp_path)
    send, sent = _successful_send()
    answer = {"main_text_decision": "none", "undeclared_reason": "not_extractable"}

    result = run_send(SETTINGS, [book], check=lambda settings, b: answer, send=send)

    assert result.outcomes == [Outcome("Faust", UNREADABLE, CHECK_REASONS["not_extractable"])]
    assert result.held == []
    assert sent == []
    assert summarize(result.outcomes).splitlines()[-1] == (f"Faust: not sent ({CHECK_REASONS['not_extractable']})")


def test_a_check_refusal_is_reported_and_never_sent(tmp_path):
    book = _book(tmp_path)
    send, sent = _successful_send()
    answer = {"reason": "language_english"}

    result = run_send(SETTINGS, [book], check=lambda settings, b: answer, send=send)

    assert result.outcomes == [Outcome("Faust", "language_english")]
    assert result.held == []
    assert sent == []
    assert f"Faust: refused ({REFUSALS['language_english']})" in summarize(result.outcomes)


def test_a_404_from_the_check_pushes_every_book_unchanged_without_checking_again(tmp_path):
    first, second = _named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")
    checked, sent = [], []

    def check(settings, book):
        checked.append(book.title)
        return {"status": 404}

    def send(settings, book):
        sent.append(build_metadata(book))
        return Outcome(book.title, "added")

    result = run_send(SETTINGS, [first, second], check=check, send=send)

    assert checked == ["First"]
    assert sent == [build_metadata(first), build_metadata(second)]
    assert all("main_text_confirmed" not in metadata for metadata in sent)
    assert result.outcomes == [Outcome("First", "added"), Outcome("Second", "added")]
    assert result.held == []


def test_with_check_before_send_off_the_check_is_never_called(tmp_path):
    first, second = _named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")
    settings = replace(SETTINGS, check_before_send=False)
    send, sent = _successful_send()

    def check(settings, book):
        raise AssertionError("the check must not run when Check books before sending is off")

    result = run_send(settings, [first, second], check=check, send=send)

    assert sent == [first, second]
    assert result.outcomes == [Outcome("First", "added"), Outcome("Second", "added")]
    assert result.held == []


def test_build_metadata_omits_main_text_confirmed_when_false_and_sets_it_when_true(tmp_path):
    book = _book(tmp_path)

    assert "main_text_confirmed" not in build_metadata(book)
    assert "main_text_confirmed" not in build_metadata(replace(book, main_text_confirmed=False))
    assert build_metadata(replace(book, main_text_confirmed=True))["main_text_confirmed"] is True


def test_skipped_and_unreadable_have_their_own_summary_lines():
    text = summarize([Outcome("A", SKIPPED), Outcome("B", UNREADABLE, "the file is damaged")])

    assert text.splitlines()[0] == "2 books: 1 skipped, 1 not sent"
    assert "A: skipped (no Main text decision)" in text
    assert "B: not sent (the file is damaged)" in text


def test_run_send_reports_check_errors_progress_and_stops_on_unauthorized(tmp_path):
    first, second = _named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")
    progress = []

    class Notifications:
        def put(self, item):
            progress.append(item)

    def failing_check(settings, book):
        return {"error": "Could not reach Mouseion: down"}

    result = run_send(SETTINGS, [first], check=failing_check, send=lambda s, b: None, notifications=Notifications())

    assert result.outcomes == [Outcome("First", "error", "Could not reach Mouseion: down")]
    assert progress == [(pytest.approx(1.0), "First")]

    def check(settings, book):
        return {"main_text_decision": "declared", "main_text_source": "landmarks"}

    def unauthorized(settings, book):
        return Outcome(book.title, "unauthorized", "Mouseion rejected the username or password.")

    result = run_send(SETTINGS, [first, second], check=check, send=unauthorized)

    assert result.outcomes[0].kind == "unauthorized"
    assert result.outcomes[1] == Outcome("Second", "cancelled")


def test_run_send_handles_no_epub_unexpected_answers_abort_and_notifications(tmp_path):
    first, second = _named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")
    no_epub = _named_book(tmp_path, "u-3", "Third")
    no_epub = BookToSend(no_epub.uuid, no_epub.title, no_epub.authors, no_epub.languages, None)
    progress = []

    class Notifications:
        def put(self, item):
            progress.append(item)

    class Abort:
        def __init__(self):
            self.calls = 0

        def is_set(self):
            self.calls += 1
            return self.calls > 2

    result = run_send(
        SETTINGS,
        [no_epub, first, second],
        check=lambda settings, book: {},
        send=lambda settings, book: Outcome(book.title, "added"),
        notifications=Notifications(),
        abort=Abort(),
    )

    assert result.outcomes == [
        Outcome("Third", NO_EPUB),
        Outcome("First", "error", "Mouseion answered with an unexpected check response."),
        Outcome("Second", "cancelled"),
    ]
    assert progress == [(pytest.approx(1 / 3), "Third"), (pytest.approx(2 / 3), "First")]


def test_a_same_current_library_file_check_needs_no_decision():
    answer = {
        "epub_version": "3.0",
        "extractable": True,
        "main_text_decision": "none",
        "main_text_source": "whole_snapshot",
        "undeclared_reason": "epub2",
        "same_as_current_library_file": True,
        "units": [],
    }

    assert describe_check("Faust", answer) == [
        "Faust: same as the current Library file — no decision needed",
        "EPUB version: 3.0",
    ]


def test_a_same_current_library_file_check_pushes_without_being_held(tmp_path):
    book = _book(tmp_path)
    send, sent = _successful_send()
    answer = {
        "epub_version": "2.0",
        "extractable": True,
        "main_text_decision": "none",
        "main_text_source": "whole_snapshot",
        "undeclared_reason": "epub2",
        "same_as_current_library_file": True,
        "units": [],
    }

    result = run_send(SETTINGS, [book], check=lambda settings, b: answer, send=send)

    assert result.outcomes == [Outcome("Faust", "added")]
    assert result.held == []
    assert sent == [replace(book, epub_bytes=b"PK-epub-bytes")]


def test_confirmation_sends_the_bytes_the_check_read(tmp_path):
    book = _book(tmp_path)
    path = book.epub_path
    path.write_bytes(b"checked-bytes")
    answer = {"main_text_decision": "none", "undeclared_reason": "epub2"}
    result = run_send(SETTINGS, [book], check=lambda settings, b: answer, send=lambda settings, b: None)
    path.write_bytes(b"replaced-bytes")

    confirmed, skipped = split_held(result.held, [True])
    urlopen, seen = _answering({"result": "added"})
    outcomes = run_push(SETTINGS, confirmed, send=_sender(urlopen))

    assert skipped == []
    assert outcomes == [Outcome("Faust", "added")]
    message = email.message_from_bytes(
        b"Content-Type: " + seen[0].get_header("Content-type").encode() + b"\r\n\r\n" + seen[0].data
    )
    parts = message.get_payload()
    assert parts[1].get_payload(decode=True) == b"checked-bytes", "the confirmed bytes are the ones sent"
    assert json.loads(parts[0].get_payload(decode=True))["main_text_confirmed"] is True


def test_a_send_after_the_check_uses_the_checked_bytes_if_the_file_changes(tmp_path):
    book = _book(tmp_path)
    path = book.epub_path

    def check(settings, b):
        path.write_bytes(b"changed-after-check")
        return {"main_text_decision": "declared", "main_text_source": "landmarks"}

    urlopen, seen = _answering({"result": "added"})
    result = run_send(SETTINGS, [book], check=check, send=_sender(urlopen))

    assert result.outcomes == [Outcome("Faust", "added")]
    message = email.message_from_bytes(
        b"Content-Type: " + seen[0].get_header("Content-type").encode() + b"\r\n\r\n" + seen[0].data
    )
    assert message.get_payload()[1].get_payload(decode=True) == b"PK-epub-bytes"


def test_rejected_credentials_from_a_check_stop_the_remaining_books(tmp_path):
    first, second = _named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")
    send, sent = _successful_send()

    def check(settings, book):
        return {"status": 401, "error": "Mouseion rejected the username or password."}

    result = run_send(SETTINGS, [first, second], check=check, send=send)

    assert result.outcomes == [
        Outcome("First", UNAUTHORIZED, "Mouseion rejected the username or password."),
        Outcome("Second", CANCELLED),
    ]
    assert sent == []


def test_a_missing_epub_during_send_is_reported_and_the_batch_continues(tmp_path):
    first, second = _named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")
    first.epub_path.unlink()
    send, sent = _successful_send()

    result = run_send(
        SETTINGS,
        [first, second],
        check=lambda settings, b: {"main_text_decision": "declared", "main_text_source": "landmarks"},
        send=send,
    )

    assert result.outcomes[0].kind == ERROR
    assert "Could not read the EPUB" in result.outcomes[0].detail
    assert result.outcomes[1] == Outcome("Second", "added")
    assert len(sent) == 1


def test_a_missing_epub_during_push_is_reported_and_the_batch_continues(tmp_path):
    first, second = _named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")
    first.epub_path.unlink()
    urlopen, seen = _answering({"result": "added"})

    outcomes = run_push(SETTINGS, [first, second], send=_sender(urlopen))

    assert outcomes[0].kind == ERROR
    assert "Could not read the EPUB" in outcomes[0].detail
    assert outcomes[1] == Outcome("Second", "added")
    assert len(seen) == 1


def test_the_check_reports_a_missing_epub_and_continues(tmp_path):
    first, second = _named_book(tmp_path, "u-1", "First"), _named_book(tmp_path, "u-2", "Second")
    first.epub_path.unlink()
    report = {"epub_version": "3.0", "main_text_decision": "declared", "main_text_source": "landmarks"}
    urlopen, seen = _answering(report)

    text = run_check(SETTINGS, [first, second], check=partial(check_book, urlopen=urlopen, sleep=lambda _: None))

    assert "First: Could not read the EPUB" in text
    assert "Second: Main text marked (landmarks)\nEPUB version: 3.0" in text
    assert len(seen) == 1


def test_the_check_job_stops_between_books_on_abort_and_reports_progress(tmp_path):
    books = [_named_book(tmp_path, f"u-{i}", title) for i, title in enumerate(("First", "Second", "Third"), 1)]
    checked = []
    progress = []

    class Notifications:
        def put(self, item):
            progress.append(item)

    class Abort:
        def __init__(self):
            self.calls = 0

        def is_set(self):
            self.calls += 1
            return self.calls > 1

    def check(settings, book):
        checked.append(book.title)
        return {"epub_version": "3.0", "main_text_decision": "declared", "main_text_source": "landmarks"}

    text = run_check(SETTINGS, books, check=check, abort=Abort(), notifications=Notifications())

    assert checked == ["First"]
    assert "Second: not checked (cancelled)" in text
    assert "Third: not checked (cancelled)" in text
    assert progress == [(pytest.approx(1 / 3), "First")]

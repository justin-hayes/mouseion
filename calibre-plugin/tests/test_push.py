import email
import io
import json
import urllib.error
from functools import partial
from pathlib import Path

import pytest

from mouseion_push.push import (
    CHECK_REASONS,
    CHECK_UNSUPPORTED,
    NO_EPUB,
    REFUSALS,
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
    send_book,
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
        "Analysed: 2 sections, from “Kapitel eins” to “Kapitel zwei”",
        "Left out: “Vorwort”, “Bibliographie”",
    ],
    "recognised": [
        "Faust: recognised (Project Gutenberg)",
        "Analysed: 3 sections, from “pg-header” to “pg-footer”",
        "Left out: “illustration”",
    ],
    "epub2": [
        f"Faust: no Main text decision — {CHECK_REASONS['epub2']}",
        "Analysed: 5 sections, from “Vorspiel” to “excerpt-5”",
    ],
    "not_epub": [f"Faust: refused ({REFUSALS['not_epub']})"],
    "language_missing": [f"Faust: refused ({REFUSALS['language_missing']})"],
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
    return BookToSend(metadata["uuid"], metadata["title"], metadata["authors"], metadata["languages"], path, cover)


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

    assert answer == {"error": "Mouseion rejected the username or password."}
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
        "Faust: Main text marked (landmarks)\n\n"
        "Second: no EPUB format\n\n"
        "How to prepare an EPUB: http://mouseion.example/devices#preparing-epubs"
    )

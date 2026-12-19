import io
import urllib.error
from dataclasses import replace
from types import SimpleNamespace

import pytest

import mouseion_push
from mouseion_push import ui
from mouseion_push.connection import ConnectionResult
from mouseion_push.push import (
    CHECK_UNSUPPORTED,
    NO_EPUB,
    SKIPPED,
    BookToSend,
    Outcome,
    SendResult,
    summarize,
)
from mouseion_push.settings import Preferences, Settings, system_keyring

COMPLETE = Settings("http://mouseion.example", "library", "secret")


class _Recorder:
    def __init__(self):
        self.calls = []

    def __getattr__(self, name):
        def record(*args, **kwargs):
            self.calls.append((name, args, kwargs))

        return record


class _Database:
    def __init__(self):
        self.cover_calls = 0

    def get_metadata(self, book_id, get_cover=False):
        assert not get_cover
        return SimpleNamespace(uuid=f"u-{book_id}", title=f"Book {book_id}", authors=None, languages=["deu"])

    def format_abspath(self, book_id, fmt):
        return f"/library/{book_id}.{fmt.lower()}"

    def cover(self, book_id):
        self.cover_calls += 1
        return b"cover"


class _Signal:
    def __init__(self):
        self._slots = []

    def connect(self, slot):
        self._slots.append(slot)

    def emit(self, *args):
        for slot in self._slots:
            slot(*args)


class _ActionStub:
    def __init__(self):
        self.menu = None
        self.triggered = _Signal()

    def setMenu(self, menu):  # noqa: N802 - stubs Qt's camelCase method name
        self.menu = menu


def _gui(selected=(1, 2)):
    return SimpleNamespace(
        library_view=SimpleNamespace(get_selected_ids=lambda: list(selected)),
        current_db=SimpleNamespace(new_api=_Database()),
        job_manager=_Recorder(),
        status_bar=_Recorder(),
        job_exception=lambda job, dialog_title: ("job exception", dialog_title),
    )


def _action(gui=None):
    action = ui.MouseionPushAction()
    action.gui = gui or _gui()
    action.qaction = _ActionStub()
    return action


@pytest.fixture
def stored(monkeypatch):
    def store(settings):
        prefs = Preferences({}, {})
        prefs.save(settings)
        monkeypatch.setattr(ui, "preferences", lambda: prefs)
        return prefs

    return store


def test_preferences_keep_the_password_in_its_own_config_file():
    prefs = ui.preferences()

    assert prefs._prefs.name == "plugins/mouseion_push"
    assert prefs._credentials.name == "plugins/mouseion_push_credentials"
    assert prefs._keyring is system_keyring()


def test_the_toolbar_menu_has_send_and_check_entries(monkeypatch):
    action = _action()
    sent, checked = [], []
    monkeypatch.setattr(action, "send", lambda: sent.append(True))
    monkeypatch.setattr(action, "check", lambda: checked.append(True))

    action.genesis()
    entries = action.qaction.menu.actions

    assert [text for text, _ in entries] == [ui.SEND_LABEL, ui.CHECK_LABEL]
    entries[1][1]()
    assert checked == [True]
    assert sent == []

    action.qaction.triggered.emit()
    assert sent == [True], "the primary toolbar click still sends"

    entries[0][1]()
    assert sent == [True, True]


def test_sending_without_settings_asks_for_them(stored, dialogs):
    stored(Settings())

    assert _action().send() == "error dialog"
    assert dialogs[0][:2] == ("error", "Mouseion is not set up")


def test_sending_without_a_selection_asks_for_one(stored, dialogs):
    stored(COMPLETE)

    assert _action(_gui(selected=())).send() == "error dialog"
    assert dialogs[0][:2] == ("error", "No books selected")


def test_sending_runs_one_background_job_for_the_selection(stored):
    stored(COMPLETE)
    action = _action()

    action.send()

    [(name, (job,), _)] = action.gui.job_manager.calls
    assert name == "run_threaded_job"
    assert job.func is ui._send_job
    # Calibre calls the callback on the worker thread; only a Dispatcher brings
    # it back to the GUI thread, where the summary dialog can be built.
    assert isinstance(job.callback, ui.Dispatcher)
    assert job.callback.func == action._done
    assert job.killable
    settings, books = job.args
    assert settings == COMPLETE
    assert books == [
        BookToSend("u-1", "Book 1", [], ["deu"], "/library/1.epub", b"cover"),
        BookToSend("u-2", "Book 2", [], ["deu"], "/library/2.epub", b"cover"),
    ]
    assert action.gui.status_bar.calls == [("show_message", ("Sending 2 book(s) to Mouseion", 3000), {})]


def test_the_job_checks_and_sends_the_books():
    books = [BookToSend("u-1", "Faust", [], ["deu"], None)]

    result = ui._send_job(COMPLETE, books)

    assert result.outcomes == [Outcome("Faust", NO_EPUB)]
    assert result.held == []
    assert result.settings == COMPLETE


def test_checking_without_settings_asks_for_them(stored, dialogs):
    stored(Settings())

    assert _action().check() == "error dialog"
    assert dialogs[0][:2] == ("error", "Mouseion is not set up")


def test_checking_without_a_selection_asks_for_one(stored, dialogs):
    stored(COMPLETE)

    assert _action(_gui(selected=())).check() == "error dialog"
    assert dialogs[0][:2] == ("error", "No books selected")


def test_checking_runs_one_background_job_for_the_selection(stored):
    stored(COMPLETE)
    action = _action()

    action.check()

    [(name, (job,), _)] = action.gui.job_manager.calls
    assert name == "run_threaded_job"
    assert job.func is ui._check_job
    assert isinstance(job.callback, ui.Dispatcher)
    assert job.callback.func == action._done_check
    assert job.killable
    settings, books = job.args
    assert settings == COMPLETE
    assert books == [
        BookToSend("u-1", "Book 1", [], ["deu"], "/library/1.epub", None),
        BookToSend("u-2", "Book 2", [], ["deu"], "/library/2.epub", None),
    ]
    assert action.gui.current_db.new_api.cover_calls == 0, "a check does not fetch covers from Calibre"
    assert action.gui.status_bar.calls == [("show_message", ("Checking 2 book(s) with Mouseion", 3000), {})]


def test_a_finished_check_job_shows_the_scrollable_report(monkeypatch):
    action = _action()
    report = (
        "Faust: Main text marked (landmarks)\n\nHow to prepare an EPUB: http://mouseion.example/devices#preparing-epubs"
    )
    shown = []
    monkeypatch.setattr(ui, "show_report", lambda *args: shown.append(args))

    action._done_check(SimpleNamespace(failed=False, result=report))

    assert shown == [(action.gui, ui.CHECK_LABEL, report)]


def test_the_report_dialog_is_scrollable_and_links_to_preparing_epubs(monkeypatch):
    seen = []

    def drive(dialog):
        seen.append(dialog)
        next(w for w in dialog.layout.widgets if isinstance(w, ui.QPushButton)).clicked.emit()

    monkeypatch.setattr(ui.QDialog, "drive", drive)

    ui.show_report(
        None,
        ui.SEND_LABEL,
        "1 book: 1 refused\n\nFaust: refused (no Main text decision)",
        guide_url="http://mouseion.example/devices#preparing-epubs",
    )

    [dialog] = seen
    assert dialog.window_title == ui.SEND_LABEL
    browser = next(w for w in dialog.layout.widgets if isinstance(w, ui.QTextBrowser))
    assert browser.open_external_links
    assert 'href="http://mouseion.example/devices#preparing-epubs"' in browser.html
    assert "How to prepare an EPUB: http://mouseion.example/devices#preparing-epubs" in browser.html
    assert "Faust: refused" in browser.html


def test_a_failed_check_job_shows_the_exception():
    action = _action()

    assert action._done_check(SimpleNamespace(failed=True)) == ("job exception", "Checking with Mouseion failed")


def test_a_404_from_the_check_endpoint_shows_the_unsupported_line(stored, monkeypatch, tmp_path):
    from mouseion_push import push

    stored(COMPLETE)
    book_path = tmp_path / "book.epub"
    book_path.write_bytes(b"PK-epub-bytes")
    calls = []

    def urlopen(request, timeout):
        calls.append(request.full_url)
        raise urllib.error.HTTPError(request.full_url, 404, "not found", {}, io.BytesIO(b"{}"))

    real_check_book = push.check_book
    monkeypatch.setattr(push, "check_book", lambda settings, book: real_check_book(settings, book, urlopen=urlopen))
    book = BookToSend("u-1", "Faust", [], ["deu"], book_path)
    action = _action()
    shown = []
    monkeypatch.setattr(ui, "show_report", lambda *args: shown.append(args))

    report = ui._check_job(COMPLETE, [book])
    action._done_check(SimpleNamespace(failed=False, result=report))

    assert calls == ["http://mouseion.example/calibre/v1/books/check"]
    assert CHECK_UNSUPPORTED in report
    assert shown == [(action.gui, ui.CHECK_LABEL, report)]


def test_a_finished_job_shows_the_summary(monkeypatch):
    action = _action()
    shown = []
    monkeypatch.setattr(ui, "show_report", lambda *args: shown.append(args))

    action._done(SimpleNamespace(failed=False, result=SendResult([Outcome("Faust", "added")], [])))

    assert shown == [(action.gui, ui.SEND_LABEL, "1 book: 1 added\n\nFaust: added", None)]


def test_a_finished_job_with_held_books_asks_and_pushes_the_checked_ones(dialogs, monkeypatch):
    action = _action()
    held_books = [
        BookToSend("u-1", "Book 1", [], ["deu"], "/library/1.epub", b"cover"),
        BookToSend("u-2", "Book 2", [], ["deu"], "/library/2.epub", b"cover"),
    ]
    answers = [
        {"main_text_decision": "none", "main_text_source": "whole_snapshot", "undeclared_reason": "epub2"},
        {"main_text_decision": "none", "main_text_source": "whole_snapshot", "undeclared_reason": "no_bodymatter"},
    ]
    asked = []

    def ask(held, address):
        asked.append((held, address))
        return [True, False]

    monkeypatch.setattr(action, "_ask_main_text", ask)
    result = SendResult([], list(zip(held_books, answers, strict=True)), COMPLETE)

    action._done(SimpleNamespace(failed=False, result=result))

    assert asked == [(list(zip(held_books, answers, strict=True)), "http://mouseion.example")]
    [(name, (job,), _)] = action.gui.job_manager.calls
    assert name == "run_threaded_job"
    assert job.func is ui._send_confirmed_job
    assert isinstance(job.callback, ui.Dispatcher)
    assert job.callback.func == action._confirmed_done
    assert job.killable
    settings, confirmed, earlier = job.args
    assert settings == COMPLETE
    assert confirmed == [replace(held_books[0], main_text_confirmed=True)]
    assert earlier == [Outcome("Book 2", SKIPPED)]
    assert dialogs == []
    assert action.gui.status_bar.calls == [("show_message", ("Sending 1 book(s) to Mouseion", 3000), {})]


def test_a_finished_job_with_cancelled_confirmation_skips_the_held_books(monkeypatch):
    action = _action()
    book = BookToSend("u-1", "Book 1", [], ["deu"], "/library/1.epub", b"cover")
    answer = {"main_text_decision": "none", "undeclared_reason": "epub2"}
    result = SendResult([Outcome("First", "added")], [(book, answer)], COMPLETE)
    monkeypatch.setattr(action, "_ask_main_text", lambda held, address: [False])
    shown = []
    monkeypatch.setattr(ui, "show_report", lambda *args: shown.append(args))

    action._done(SimpleNamespace(failed=False, result=result))

    outcomes = [Outcome("First", "added"), Outcome("Book 1", SKIPPED)]
    assert action.gui.job_manager.calls == []
    assert shown == [
        (action.gui, ui.SEND_LABEL, summarize(outcomes), "http://mouseion.example/devices#preparing-epubs")
    ]


def test_the_confirmed_job_pushes_the_confirmed_books_after_the_first_job(monkeypatch):
    pushed = []

    def run_push(settings, books, notifications=None, abort=None):
        pushed.append((settings, books))
        return [Outcome("Faust", "added")]

    monkeypatch.setattr(ui, "run_push", run_push)
    confirmed = [BookToSend("u-1", "Faust", [], ["deu"], "/library/1.epub", b"cover", True)]
    earlier = [Outcome("Other", SKIPPED)]

    result = ui._send_confirmed_job(COMPLETE, confirmed, earlier)

    assert result == SendResult([*earlier, Outcome("Faust", "added")], [], COMPLETE)
    assert pushed == [(COMPLETE, confirmed)]


def test_a_finished_confirmed_job_shows_the_combined_summary(monkeypatch):
    action = _action()
    outcomes = [Outcome("Other", SKIPPED), Outcome("Faust", "added")]
    shown = []
    monkeypatch.setattr(ui, "show_report", lambda *args: shown.append(args))

    action._confirmed_done(SimpleNamespace(failed=False, result=SendResult(outcomes, [], COMPLETE)))

    assert shown == [
        (action.gui, ui.SEND_LABEL, summarize(outcomes), "http://mouseion.example/devices#preparing-epubs")
    ]


def test_a_failed_confirmed_job_shows_the_exception():
    action = _action()

    assert action._confirmed_done(SimpleNamespace(failed=True)) == ("job exception", "Sending to Mouseion failed")


def test_the_confirmation_dialog_lists_each_held_book_with_an_unchecked_box_and_a_link(monkeypatch):
    action = _action()
    held = [
        (
            BookToSend("u-1", "Faust", [], ["deu"], "/library/1.epub"),
            {"main_text_decision": "none", "main_text_source": "whole_snapshot", "undeclared_reason": "epub2"},
        ),
        (
            BookToSend("u-2", "Second", [], ["deu"], "/library/2.epub"),
            {"main_text_decision": "none", "main_text_source": "whole_snapshot", "undeclared_reason": "no_bodymatter"},
        ),
    ]
    seen = []

    def drive(dialog):
        seen.append(dialog)
        boxes = [w for w in all_widgets(dialog) if isinstance(w, ui.QCheckBox)]
        assert [box.isChecked() for box in boxes] == [False, False]
        boxes[0].setChecked(True)
        buttons = [w for w in all_widgets(dialog) if isinstance(w, ui.QPushButton)]
        next(b for b in buttons if b.text() == "Push checked books").clicked.emit()

    monkeypatch.setattr(ui.QDialog, "drive", drive)

    choices = action._ask_main_text(held, "http://mouseion.example")

    assert choices == [True, False]
    [dialog] = seen
    assert dialog.window_title == "Books without a Main text decision"
    scroll = next(w for w in dialog.layout.widgets if isinstance(w, ui.QScrollArea))
    assert scroll.widget_resizable
    assert len(scroll.widget.layout.widgets) == 4, "each held row is inside the scrollable area"
    labels = [w for w in all_widgets(dialog) if type(w) is ui.QLabel]
    assert [label.text() for label in labels[:2]] == [
        "Faust: no Main text decision — EPUB 2: upgrade it to EPUB 3, then set semantics",
        "Second: no Main text decision — no start of the main text marked: use Set semantics → Text",
    ]
    guide = labels[2]
    assert guide.text() == (
        '<a href="http://mouseion.example/devices#preparing-epubs">'
        "How to prepare an EPUB: http://mouseion.example/devices#preparing-epubs</a>"
    )
    assert guide.open_external_links, "the guide link opens in the browser"
    assert guide.word_wrap
    assert [box.text() for box in added_widgets(dialog, ui.QCheckBox)] == [
        "The whole book is Main text",
        "The whole book is Main text",
    ]
    assert [button.text() for button in added_widgets(dialog, ui.QPushButton)] == [
        "Push checked books",
        "Cancel",
    ]


def test_the_confirmation_dialog_scrolls_a_large_selection(monkeypatch):
    action = _action()
    held = [
        (
            BookToSend(f"u-{i}", f"Book {i}", [], ["deu"], f"/library/{i}.epub"),
            {"main_text_decision": "none", "undeclared_reason": "epub2"},
        )
        for i in range(20)
    ]

    def drive(dialog):
        assert len(added_widgets(dialog, ui.QCheckBox)) == 20
        assert len([w for w in all_widgets(dialog) if type(w) is ui.QLabel]) == 21, "20 reports and the guide link"
        next(b for b in added_widgets(dialog, ui.QPushButton) if b.text() == "Cancel").clicked.emit()

    monkeypatch.setattr(ui.QDialog, "drive", drive)

    assert action._ask_main_text(held, "http://mouseion.example") == [False] * 20


def test_the_confirmation_dialog_returns_no_choices_on_cancel(monkeypatch):
    action = _action()
    held = [
        (
            BookToSend("u-1", "Faust", [], ["deu"], "/library/1.epub"),
            {"main_text_decision": "none", "undeclared_reason": "epub2"},
        )
    ]

    def drive(dialog):
        added_widgets(dialog, ui.QCheckBox)[0].setChecked(True)
        next(b for b in added_widgets(dialog, ui.QPushButton) if b.text() == "Cancel").clicked.emit()

    monkeypatch.setattr(ui.QDialog, "drive", drive)

    assert action._ask_main_text(held, "http://mouseion.example/") == [False]


def added_widgets(dialog, kind):
    return [w for w in all_widgets(dialog) if isinstance(w, kind)]


def all_widgets(dialog):
    widgets = []

    def walk(layout):
        for widget in layout.widgets:
            widgets.append(widget)
            if isinstance(widget, ui.QScrollArea) and widget.widget is not None:
                walk(widget.widget.layout)

    walk(dialog.layout)
    return widgets


def test_a_failed_job_shows_the_exception():
    action = _action()

    assert action._done(SimpleNamespace(failed=True)) == ("job exception", "Sending to Mouseion failed")


def test_the_settings_widget_loads_tests_and_saves(stored, monkeypatch):
    prefs = stored(COMPLETE)
    checked = []

    def check(settings):
        checked.append(settings)
        return ConnectionResult(True, "Connected to Mouseion.")

    monkeypatch.setattr(ui, "check_connection", check)
    widget = ui.ConfigWidget()
    assert widget._password.echo_mode is ui.QLineEdit.EchoMode.Password
    assert widget._check_before_send.isChecked() is True

    widget._address.setText(" http://other.example/ ")
    widget._password.setText("changed")
    test_button, result = widget.form.rows[-1]
    test_button.clicked.emit()
    widget.save_settings()

    assert checked == [Settings("http://other.example/", "library", "changed")]
    assert result.text() == "Connected to Mouseion."
    assert prefs.load() == Settings("http://other.example", "library", "changed")


def test_the_settings_widget_loads_and_saves_check_before_send(stored):
    prefs = stored(Settings("http://mouseion.example", "library", "secret", False))
    widget = ui.ConfigWidget()

    assert widget._check_before_send.isChecked() is False
    assert widget.form.rows[-2] == (widget._check_before_send,)
    widget._check_before_send.setChecked(True)
    widget.save_settings()

    assert prefs.load().check_before_send is True


def test_the_check_before_send_checkbox_defaults_to_checked_and_saves_false(monkeypatch):
    prefs = Preferences({}, {})
    monkeypatch.setattr(ui, "preferences", lambda: prefs)
    widget = ui.ConfigWidget()

    assert widget._check_before_send.isChecked() is True
    widget._check_before_send.setChecked(False)
    widget.save_settings()

    assert prefs.load() == Settings(check_before_send=False)


def test_the_plugin_is_customised_through_the_settings_widget(stored):
    stored(COMPLETE)
    plugin = mouseion_push.MouseionPush()
    saved = []

    widget = plugin.config_widget()
    plugin.save_settings(SimpleNamespace(save_settings=lambda: saved.append(True)))

    assert plugin.is_customizable()
    assert isinstance(widget, ui.ConfigWidget)
    assert saved == [True]


def test_the_connection_test_runs_off_the_gui_thread_and_reports_when_done(stored, monkeypatch):
    stored(COMPLETE)
    slow = ConnectionResult(False, "Could not reach Mouseion: slow")
    monkeypatch.setattr(ui, "check_connection", lambda settings: slow)
    monkeypatch.setattr(ui.QThread, "deferred", True)
    widget = ui.ConfigWidget()
    test_button, result = widget.form.rows[-1]

    test_button.clicked.emit()

    worker = widget._worker
    assert worker.started, "the check starts on a worker thread"
    assert not test_button.enabled
    assert result.text() == "Testing the connection..."
    test_button.clicked.emit()
    assert widget._worker is worker, "a second click while testing starts nothing"

    worker.run()

    assert result.text() == "Could not reach Mouseion: slow"
    assert test_button.enabled
    assert widget._worker is None

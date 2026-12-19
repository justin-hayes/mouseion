import io
import urllib.error
from types import SimpleNamespace

import pytest

import mouseion_push
from mouseion_push import ui
from mouseion_push.connection import ConnectionResult
from mouseion_push.push import CHECK_UNSUPPORTED, NO_EPUB, BookToSend, Outcome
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
    def get_metadata(self, book_id, get_cover=False):
        assert not get_cover
        return SimpleNamespace(uuid=f"u-{book_id}", title=f"Book {book_id}", authors=None, languages=["deu"])

    def format_abspath(self, book_id, fmt):
        return f"/library/{book_id}.{fmt.lower()}"

    def cover(self, book_id):
        return b"cover"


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
    action.qaction = SimpleNamespace(setMenu=lambda menu: setattr(action.qaction, "menu", menu))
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
    entries[0][1]()
    entries[1][1]()
    assert sent == [True]
    assert checked == [True]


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


def test_the_job_pushes_the_books():
    books = [BookToSend("u-1", "Faust", [], ["deu"], None)]

    assert ui._send_job(COMPLETE, books) == [Outcome("Faust", NO_EPUB)]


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
        BookToSend("u-1", "Book 1", [], ["deu"], "/library/1.epub", b"cover"),
        BookToSend("u-2", "Book 2", [], ["deu"], "/library/2.epub", b"cover"),
    ]
    assert action.gui.status_bar.calls == [("show_message", ("Checking 2 book(s) with Mouseion", 3000), {})]


def test_a_finished_check_job_shows_the_report(dialogs):
    action = _action()
    report = (
        "Faust: Main text marked (landmarks)\n\nHow to prepare an EPUB: http://mouseion.example/devices#preparing-epubs"
    )

    action._done_check(SimpleNamespace(failed=False, result=report))

    assert dialogs == [("info", ui.CHECK_LABEL, report)]


def test_a_failed_check_job_shows_the_exception():
    action = _action()

    assert action._done_check(SimpleNamespace(failed=True)) == ("job exception", "Checking with Mouseion failed")


def test_a_404_from_the_check_endpoint_shows_the_unsupported_line(stored, dialogs, monkeypatch, tmp_path):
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

    report = ui._check_job(COMPLETE, [book])
    action._done_check(SimpleNamespace(failed=False, result=report))

    assert calls == ["http://mouseion.example/calibre/v1/books/check"]
    assert CHECK_UNSUPPORTED in report
    assert dialogs == [("info", ui.CHECK_LABEL, report)]


def test_a_finished_job_shows_the_summary(dialogs):
    action = _action()

    action._done(SimpleNamespace(failed=False, result=[Outcome("Faust", "added")]))

    assert dialogs == [("info", ui.SEND_LABEL, "1 book: 1 added\n\nFaust: added")]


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

    widget._address.setText(" http://other.example/ ")
    widget._password.setText("changed")
    test_button, result = widget.form.rows[-1]
    test_button.clicked.emit()
    widget.save_settings()

    assert checked == [Settings("http://other.example/", "library", "changed")]
    assert result.text() == "Connected to Mouseion."
    assert prefs.load() == Settings("http://other.example", "library", "changed")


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

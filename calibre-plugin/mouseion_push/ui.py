"""Calibre-facing pieces: the toolbar action and the settings widget."""

from calibre.gui2 import Dispatcher, error_dialog, info_dialog
from calibre.gui2.actions import InterfaceAction
from calibre.gui2.threaded_jobs import ThreadedJob
from calibre.utils.config import JSONConfig
from qt.core import (
    QCheckBox,
    QDialog,
    QFormLayout,
    QLabel,
    QLineEdit,
    QMenu,
    QPushButton,
    QThread,
    QVBoxLayout,
    QWidget,
    pyqtSignal,
)

from .connection import check_connection
from .push import BookToSend, describe_check, run_check, run_push, run_send, split_held, summarize
from .settings import Preferences, Settings, system_keyring


def preferences() -> Preferences:
    return Preferences(
        JSONConfig("plugins/mouseion_push"), JSONConfig("plugins/mouseion_push_credentials"), system_keyring()
    )


SEND_LABEL = "Send to Mouseion"
CHECK_LABEL = "Check for Mouseion"


class MouseionPushAction(InterfaceAction):
    name = "Mouseion"
    action_spec = (SEND_LABEL, None, "Send or check the selected books with Mouseion", None)

    def genesis(self):
        menu = QMenu(self.gui)
        menu.addAction(SEND_LABEL, self.send)
        menu.addAction(CHECK_LABEL, self.check)
        self.qaction.setMenu(menu)

    def _selection(self, purpose):
        settings = preferences().load()
        if not settings.complete:
            return (
                None,
                None,
                error_dialog(
                    self.gui,
                    "Mouseion is not set up",
                    "Enter the Mouseion address, username and password in the plugin settings first.",
                    show=True,
                ),
            )
        ids = list(self.gui.library_view.get_selected_ids())
        if not ids:
            return (
                None,
                None,
                error_dialog(self.gui, "No books selected", f"Select the books to {purpose} first.", show=True),
            )
        return settings, self._books(ids), None

    def send(self):
        settings, books, error = self._selection("send")
        if error is not None:
            return error
        # One background job for the whole selection, so the GUI stays usable.
        # Calibre calls the job's callback on the worker thread; the Dispatcher
        # hands it to the GUI thread, where the summary dialog may be built.
        job = ThreadedJob(
            "mouseion_send",
            f"Sending {len(books)} book(s) to Mouseion",
            _send_job,
            (settings, books),
            {},
            Dispatcher(self._done),
            killable=True,
        )
        self.gui.job_manager.run_threaded_job(job)
        self.gui.status_bar.show_message(f"Sending {len(books)} book(s) to Mouseion", 3000)

    def check(self):
        settings, books, error = self._selection("check")
        if error is not None:
            return error
        job = ThreadedJob(
            "mouseion_check",
            f"Checking {len(books)} book(s) with Mouseion",
            _check_job,
            (settings, books),
            {},
            Dispatcher(self._done_check),
            killable=True,
        )
        self.gui.job_manager.run_threaded_job(job)
        self.gui.status_bar.show_message(f"Checking {len(books)} book(s) with Mouseion", 3000)

    def _books(self, ids):
        db = self.gui.current_db.new_api
        books = []
        for book_id in ids:
            mi = db.get_metadata(book_id, get_cover=False)
            path = db.format_abspath(book_id, "EPUB")
            books.append(
                BookToSend(mi.uuid, mi.title, list(mi.authors or []), list(mi.languages or []), path, db.cover(book_id))
            )
        return books

    def _done(self, job):
        if job.failed:
            return self.gui.job_exception(job, dialog_title="Sending to Mouseion failed")
        result = job.result
        if not result.held:
            return info_dialog(self.gui, SEND_LABEL, summarize(result.outcomes), show=True)
        address = result.settings.address if result.settings is not None else ""
        choices = self._ask_main_text(result.held, address)
        confirmed, skipped = split_held(result.held, choices)
        earlier = result.outcomes + skipped
        if not confirmed:
            return info_dialog(self.gui, SEND_LABEL, summarize(earlier), show=True)
        job = ThreadedJob(
            "mouseion_send_confirmed",
            f"Sending {len(confirmed)} book(s) to Mouseion",
            _send_confirmed_job,
            (result.settings, confirmed, earlier),
            {},
            Dispatcher(self._confirmed_done),
            killable=True,
        )
        self.gui.job_manager.run_threaded_job(job)
        self.gui.status_bar.show_message(f"Sending {len(confirmed)} book(s) to Mouseion", 3000)
        return None

    def _ask_main_text(self, held, address):
        dialog = QDialog(self.gui)
        dialog.setWindowTitle("Books without a Main text decision")
        layout = QVBoxLayout(dialog)
        boxes = []
        for book, answer in held:
            layout.addWidget(QLabel("\n".join(describe_check(book.title, answer))))
            box = QCheckBox("The whole book is Main text")
            box.setChecked(False)
            layout.addWidget(box)
            boxes.append(box)
        layout.addWidget(QLabel(f"How to prepare an EPUB: {address.rstrip('/')}/devices#preparing-epubs"))
        push_button = QPushButton("Push checked books")
        cancel_button = QPushButton("Cancel")
        push_button.clicked.connect(dialog.accept)
        cancel_button.clicked.connect(dialog.reject)
        layout.addWidget(push_button)
        layout.addWidget(cancel_button)
        if not dialog.exec():
            return [False] * len(held)
        return [box.isChecked() for box in boxes]

    def _confirmed_done(self, job):
        if job.failed:
            return self.gui.job_exception(job, dialog_title="Sending to Mouseion failed")
        return info_dialog(self.gui, SEND_LABEL, summarize(job.result), show=True)

    def _done_check(self, job):
        if job.failed:
            return self.gui.job_exception(job, dialog_title="Checking with Mouseion failed")
        info_dialog(self.gui, CHECK_LABEL, job.result, show=True)


def _send_job(
    settings,
    books,
    notifications=None,
    abort=None,
    log=None,  # noqa: ARG001 - Calibre's ThreadedJob API supplies this log
):
    return run_send(settings, books, notifications=notifications, abort=abort)


def _send_confirmed_job(  # noqa: PLR0913 - Calibre's ThreadedJob passes the job arguments plus log
    settings,
    confirmed,
    earlier,
    notifications=None,
    abort=None,
    log=None,  # noqa: ARG001 - Calibre's ThreadedJob API supplies this log
):
    return earlier + run_push(settings, confirmed, notifications=notifications, abort=abort)


def _check_job(
    settings,
    books,
    notifications=None,  # noqa: ARG001 - Calibre's ThreadedJob API supplies this
    abort=None,  # noqa: ARG001 - Calibre's ThreadedJob API supplies this
    log=None,  # noqa: ARG001 - Calibre's ThreadedJob API supplies this log
):
    return run_check(settings, books)


class ConnectionTest(QThread):
    """Checks the connection off the GUI thread, so Calibre never freezes on a slow address."""

    tested = pyqtSignal(object)

    def __init__(self, settings, parent=None):
        super().__init__(parent)
        self._settings = settings

    def run(self):
        self.tested.emit(check_connection(self._settings))


class ConfigWidget(QWidget):
    def __init__(self):
        super().__init__()
        self._preferences = preferences()
        current = self._preferences.load()
        layout = QFormLayout(self)
        self._address = QLineEdit(current.address)
        self._username = QLineEdit(current.username)
        self._password = QLineEdit(current.password)
        self._password.setEchoMode(QLineEdit.EchoMode.Password)
        self._check_before_send = QCheckBox("Check books before sending")
        self._check_before_send.setChecked(current.check_before_send)
        self._result = QLabel("")
        self._test_button = QPushButton("Test connection")
        self._test_button.clicked.connect(self._test)
        self._worker = None
        layout.addRow("Mouseion address", self._address)
        layout.addRow("Username", self._username)
        layout.addRow("Password", self._password)
        layout.addRow(self._check_before_send)
        layout.addRow(self._test_button, self._result)

    def _settings(self) -> Settings:
        return Settings(
            self._address.text().strip(),
            self._username.text().strip(),
            self._password.text(),
            self._check_before_send.isChecked(),
        )

    def _test(self):
        if self._worker is not None:
            return
        self._test_button.setEnabled(False)
        self._result.setText("Testing the connection...")
        self._worker = ConnectionTest(self._settings(), self)
        self._worker.tested.connect(self._tested)
        self._worker.start()

    def _tested(self, result):
        self._result.setText(result.message)
        self._test_button.setEnabled(True)
        self._worker = None

    def save_settings(self):
        self._preferences.save(self._settings())

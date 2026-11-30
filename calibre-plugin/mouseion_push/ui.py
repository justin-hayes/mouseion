"""Calibre-facing pieces: the toolbar action and the settings widget."""

from calibre.gui2 import Dispatcher, error_dialog, info_dialog
from calibre.gui2.actions import InterfaceAction
from calibre.gui2.threaded_jobs import ThreadedJob
from calibre.utils.config import JSONConfig
from qt.core import QFormLayout, QLabel, QLineEdit, QMenu, QPushButton, QThread, QWidget, pyqtSignal

from .connection import check_connection
from .push import BookToSend, run_push, summarize
from .settings import Preferences, Settings, system_keyring


def preferences() -> Preferences:
    return Preferences(
        JSONConfig("plugins/mouseion_push"), JSONConfig("plugins/mouseion_push_credentials"), system_keyring()
    )


SEND_LABEL = "Send to Mouseion"


class MouseionPushAction(InterfaceAction):
    name = "Mouseion"
    action_spec = (SEND_LABEL, None, "Send the selected books to Mouseion", None)

    def genesis(self):
        self.qaction.triggered.connect(lambda: self.send(as_read=False))
        menu = QMenu(self.gui)
        self.qaction.setMenu(menu)
        self.create_menu_action(menu, "send_to_mouseion", SEND_LABEL, triggered=lambda: self.send(as_read=False))
        self.create_menu_action(
            menu, "send_as_read_to_mouseion", "Send as read", triggered=lambda: self.send(as_read=True)
        )

    def send(self, as_read):
        settings = preferences().load()
        if not settings.complete:
            return error_dialog(
                self.gui,
                "Mouseion is not set up",
                "Enter the Mouseion address, username and password in the plugin settings first.",
                show=True,
            )
        ids = list(self.gui.library_view.get_selected_ids())
        if not ids:
            return error_dialog(self.gui, "No books selected", "Select the books to send first.", show=True)
        books = self._books(ids)
        # One background job for the whole selection, so the GUI stays usable.
        # Calibre calls the job's callback on the worker thread; the Dispatcher
        # hands it to the GUI thread, where the summary dialog may be built.
        job = ThreadedJob(
            "mouseion_send",
            f"Sending {len(books)} book(s) to Mouseion",
            _send_job,
            (settings, books, as_read),
            {},
            Dispatcher(self._done),
            killable=True,
        )
        self.gui.job_manager.run_threaded_job(job)
        self.gui.status_bar.show_message(f"Sending {len(books)} book(s) to Mouseion", 3000)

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
        info_dialog(self.gui, SEND_LABEL, summarize(job.result), show=True)


def _send_job(settings, books, as_read, notifications=None, abort=None, log=None):
    return run_push(settings, books, as_read, notifications=notifications, abort=abort)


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
        self._result = QLabel("")
        self._test_button = QPushButton("Test connection")
        self._test_button.clicked.connect(self._test)
        self._worker = None
        layout.addRow("Mouseion address", self._address)
        layout.addRow("Username", self._username)
        layout.addRow("Password", self._password)
        layout.addRow(self._test_button, self._result)

    def _settings(self) -> Settings:
        return Settings(self._address.text().strip(), self._username.text().strip(), self._password.text())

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

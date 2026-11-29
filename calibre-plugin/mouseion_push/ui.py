"""Calibre-facing pieces: the toolbar action and the settings widget."""

from calibre.gui2 import error_dialog, info_dialog
from calibre.gui2.actions import InterfaceAction
from calibre.gui2.threaded_jobs import ThreadedJob
from calibre.utils.config import JSONConfig
from qt.core import QFormLayout, QLabel, QLineEdit, QMenu, QPushButton, QWidget

from .connection import check_connection
from .push import BookToSend, run_push, summarize
from .settings import Preferences, Settings


def preferences() -> Preferences:
    return Preferences(JSONConfig("plugins/mouseion_push"), JSONConfig("plugins/mouseion_push_credentials"))


class MouseionPushAction(InterfaceAction):
    name = "Mouseion"
    action_spec = ("Send to Mouseion", None, "Send the selected books to Mouseion", None)

    def genesis(self):
        self.qaction.triggered.connect(lambda: self.send(as_read=False))
        menu = QMenu(self.gui)
        self.qaction.setMenu(menu)
        self.create_menu_action(
            menu, "send_to_mouseion", "Send to Mouseion", triggered=lambda: self.send(as_read=False)
        )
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
        # One background job for the whole selection; the GUI stays usable and the
        # callback runs on the GUI thread with the one summary dialog.
        job = ThreadedJob(
            "mouseion_send",
            f"Sending {len(books)} book(s) to Mouseion",
            _send_job,
            (settings, books, as_read),
            {},
            self._done,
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
        info_dialog(self.gui, "Send to Mouseion", summarize(job.result), show=True)


def _send_job(settings, books, as_read, notifications=None, abort=None, log=None):
    return run_push(settings, books, as_read, notifications=notifications, abort=abort)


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
        test = QPushButton("Test connection")
        test.clicked.connect(self._test)
        layout.addRow("Mouseion address", self._address)
        layout.addRow("Username", self._username)
        layout.addRow("Password", self._password)
        layout.addRow(test, self._result)

    def _settings(self) -> Settings:
        return Settings(self._address.text().strip(), self._username.text().strip(), self._password.text())

    def _test(self):
        self._result.setText(check_connection(self._settings()).message)

    def save_settings(self):
        self._preferences.save(self._settings())

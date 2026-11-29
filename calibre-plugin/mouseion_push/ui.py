"""Calibre-facing pieces: the toolbar action and the settings widget."""

from calibre.gui2.actions import InterfaceAction
from calibre.utils.config import JSONConfig
from qt.core import QFormLayout, QLabel, QLineEdit, QPushButton, QWidget

from .connection import check_connection
from .settings import Preferences, Settings


def preferences() -> Preferences:
    return Preferences(JSONConfig("plugins/mouseion_push"), JSONConfig("plugins/mouseion_push_credentials"))


class MouseionPushAction(InterfaceAction):
    name = "Mouseion"
    action_spec = ("Mouseion", None, "Push books to Mouseion", None)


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

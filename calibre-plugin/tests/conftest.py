"""Stubs for the Calibre and Qt APIs the plugin imports; Calibre is not installed in CI.

The stubs record what the plugin asks of them, so the UI tests can drive the
action and the settings widget without a GUI.
"""

import sys
import types
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

DIALOGS = []


def _module(name, **members):
    module = types.ModuleType(name)
    for key, value in members.items():
        setattr(module, key, value)
    sys.modules.setdefault(name, module)
    return sys.modules[name]


class _InterfaceActionBase:
    pass


class _InterfaceAction:
    def create_menu_action(self, menu, unique_name, text, triggered=None):
        menu.actions.append((unique_name, text, triggered))


def _error_dialog(parent, title, msg, show=False):
    DIALOGS.append(("error", title, msg))
    return "error dialog"


def _info_dialog(parent, title, msg, show=False):
    DIALOGS.append(("info", title, msg))
    return "info dialog"


class _Dispatcher:
    """Calibre's Dispatcher queues a call onto the GUI thread; the stub records the target."""

    def __init__(self, func):
        self.func = func

    def __call__(self, *args, **kwargs):
        return self.func(*args, **kwargs)


class _ThreadedJob:
    def __init__(self, name, description, func, args, kwargs, callback, killable=True):
        self.name = name
        self.description = description
        self.func = func
        self.args = args
        self.kwargs = kwargs
        self.callback = callback
        self.killable = killable


class _JSONConfig(dict):
    def __init__(self, name):
        super().__init__()
        self.name = name


class Signal:
    def __init__(self):
        self._slots = []

    def connect(self, slot):
        self._slots.append(slot)

    def emit(self, *args):
        for slot in self._slots:
            slot(*args)


class _pyqtSignal:
    """A signal declared on a class; each instance gets its own Signal."""

    def __init__(self, *types):
        self._name = None

    def __set_name__(self, owner, name):
        self._name = "_signal_" + name

    def __get__(self, instance, owner=None):
        if instance is None:
            return self
        if self._name not in instance.__dict__:
            instance.__dict__[self._name] = Signal()
        return instance.__dict__[self._name]


class _QThread:
    """Runs on start() unless a test sets ``deferred``, then the test calls run()."""

    deferred = False

    def __init__(self, parent=None):
        self.parent = parent
        self.started = False

    def start(self):
        self.started = True
        if not self.deferred:
            self.run()


class _QWidget:
    def __init__(self, parent=None):
        self.parent = parent


class _QMenu(_QWidget):
    def __init__(self, parent=None):
        super().__init__(parent)
        self.actions = []


class _QFormLayout:
    def __init__(self, parent=None):
        self.rows = []
        if parent is not None:
            parent.form = self

    def addRow(self, label, field):
        self.rows.append((label, field))


class _QLabel:
    def __init__(self, text=""):
        self._text = text

    def text(self):
        return self._text

    def setText(self, text):
        self._text = text


class _QLineEdit(_QLabel):
    class EchoMode:
        Password = object()

    echo_mode = None

    def setEchoMode(self, mode):
        self.echo_mode = mode


class _QPushButton(_QLabel):
    enabled = True

    def __init__(self, text=""):
        super().__init__(text)
        self.clicked = Signal()

    def setEnabled(self, enabled):
        self.enabled = enabled


_customize = _module("calibre.customize", InterfaceActionBase=_InterfaceActionBase)
_gui2 = _module("calibre.gui2", Dispatcher=_Dispatcher, error_dialog=_error_dialog, info_dialog=_info_dialog)
_actions = _module("calibre.gui2.actions", InterfaceAction=_InterfaceAction)
_threaded_jobs = _module("calibre.gui2.threaded_jobs", ThreadedJob=_ThreadedJob)
_config = _module("calibre.utils.config", JSONConfig=_JSONConfig)
_utils = _module("calibre.utils", config=_config)
_calibre = _module("calibre", customize=_customize, gui2=_gui2, utils=_utils)
_gui2.actions = _actions
_gui2.threaded_jobs = _threaded_jobs
_qt_core = _module(
    "qt.core",
    QFormLayout=_QFormLayout,
    QLabel=_QLabel,
    QLineEdit=_QLineEdit,
    QMenu=_QMenu,
    QPushButton=_QPushButton,
    QThread=_QThread,
    QWidget=_QWidget,
    pyqtSignal=_pyqtSignal,
)
_module("qt", core=_qt_core)


@pytest.fixture
def dialogs():
    """The dialogs the plugin showed during the test, in order."""
    DIALOGS.clear()
    yield DIALOGS
    DIALOGS.clear()

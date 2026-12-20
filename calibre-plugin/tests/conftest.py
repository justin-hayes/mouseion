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
    pass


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
    """Calibre's ThreadedJob: the six job fields, then whether it can be killed."""

    def __init__(self, *spec, killable=True):
        self.name, self.description, self.func, self.args, self.kwargs, self.callback = spec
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


class _QFormLayout:
    def __init__(self, parent=None):
        self.rows = []
        if parent is not None:
            parent.form = self

    def addRow(self, label, field=None):
        self.rows.append((label, field) if field is not None else (label,))


class _QVBoxLayout:
    def __init__(self, parent=None):
        self.widgets = []
        if parent is not None:
            parent.layout = self

    def addWidget(self, widget):
        self.widgets.append(widget)

    def addLayout(self, layout):
        self.widgets.append(layout)


class _QLabel:
    def __init__(self, text=""):
        self._text = text
        self.word_wrap = False
        self.open_external_links = False

    def text(self):
        return self._text

    def setText(self, text):
        self._text = text

    def setWordWrap(self, value):
        self.word_wrap = bool(value)

    def setOpenExternalLinks(self, value):
        self.open_external_links = bool(value)


class _QCheckBox(_QLabel):
    def __init__(self, text=""):
        super().__init__(text)
        self._checked = False

    def setChecked(self, checked):
        self._checked = bool(checked)

    def isChecked(self):
        return self._checked


class _QLineEdit(_QLabel):
    class EchoMode:
        Password = object()

    echo_mode = None

    def setEchoMode(self, mode):
        self.echo_mode = mode


class _QScrollArea(_QWidget):
    def __init__(self, parent=None):
        super().__init__(parent)
        self.widget = None
        self.widget_resizable = False

    def setWidgetResizable(self, value):
        self.widget_resizable = bool(value)

    def setWidget(self, widget):
        self.widget = widget


class _QTextBrowser(_QWidget):
    def __init__(self, parent=None):
        super().__init__(parent)
        self.html = ""
        self.open_external_links = False
        self.plain_text = ""

    def setHtml(self, value):
        self.html = value

    def setPlainText(self, value):
        self.plain_text = value

    def setOpenExternalLinks(self, value):
        self.open_external_links = bool(value)


class _QPushButton(_QLabel):
    enabled = True

    def __init__(self, text=""):
        super().__init__(text)
        self.clicked = Signal()

    def setEnabled(self, enabled):
        self.enabled = enabled


class _QDialog(_QWidget):
    """Records its layout; ``exec`` lets a test drive its buttons through ``drive``."""

    drive = None

    def __init__(self, parent=None):
        super().__init__(parent)
        self.window_title = ""
        self.layout = None
        self.accepted = False

    def setWindowTitle(self, title):
        self.window_title = title

    def accept(self):
        self.accepted = True

    def reject(self):
        self.accepted = False

    def exec(self):
        if _QDialog.drive is not None:
            _QDialog.drive(self)
        return self.accepted


class _QMenu:
    """Records each menu entry as (text, callback)."""

    def __init__(self, parent=None):
        self.parent = parent
        self.actions = []

    def addAction(self, text, callback=None):
        self.actions.append((text, callback))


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
    QCheckBox=_QCheckBox,
    QDialog=_QDialog,
    QFormLayout=_QFormLayout,
    QLabel=_QLabel,
    QLineEdit=_QLineEdit,
    QMenu=_QMenu,
    QPushButton=_QPushButton,
    QScrollArea=_QScrollArea,
    QTextBrowser=_QTextBrowser,
    QThread=_QThread,
    QVBoxLayout=_QVBoxLayout,
    QWidget=_QWidget,
    pyqtSignal=_pyqtSignal,
)
_module("qt", core=_qt_core)


@pytest.fixture(autouse=True)
def _reset_plugin_session_state():
    from mouseion_push import push

    push._UNSUPPORTED_CHECK_ADDRESSES.clear()
    yield
    push._UNSUPPORTED_CHECK_ADDRESSES.clear()


@pytest.fixture
def dialogs():
    """The dialogs the plugin showed during the test, in order."""
    DIALOGS.clear()
    yield DIALOGS
    DIALOGS.clear()

"""Stubs for the Calibre APIs the plugin imports; Calibre is not installed in CI."""

import sys
import types
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))


class _InterfaceActionBase:
    pass


_customize = types.ModuleType("calibre.customize")
_customize.InterfaceActionBase = _InterfaceActionBase
_calibre = types.ModuleType("calibre")
_calibre.customize = _customize
sys.modules.setdefault("calibre", _calibre)
sys.modules.setdefault("calibre.customize", _customize)

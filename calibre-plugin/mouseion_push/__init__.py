"""Mouseion: push books from Calibre to Mouseion."""

from calibre.customize import InterfaceActionBase

from .version import PLUGIN_VERSION


class MouseionPush(InterfaceActionBase):
    name = "Mouseion"
    description = "Push books from this Calibre library to Mouseion."
    supported_platforms = ["windows", "osx", "linux"]
    author = "Mouseion"
    version = PLUGIN_VERSION
    minimum_calibre_version = (6, 0, 0)

    actual_plugin = "calibre_plugins.mouseion_push.ui:MouseionPushAction"

    def is_customizable(self):
        return True

    def config_widget(self):
        from .ui import ConfigWidget

        return ConfigWidget()

    def save_settings(self, config_widget):
        config_widget.save_settings()

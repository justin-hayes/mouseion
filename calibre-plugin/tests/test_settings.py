import sys

from mouseion_push.settings import KEYRING_SERVICE, Preferences, Settings, system_keyring


def test_round_trip_keeps_the_password_out_of_the_preferences():
    prefs, credentials = {}, {}
    store = Preferences(prefs, credentials)

    store.save(Settings(" http://mouseion.example/ ", " library ", "secret"))

    assert prefs == {"address": "http://mouseion.example", "username": "library", "check_before_send": True}
    assert credentials == {"password": "secret"}
    assert store.load() == Settings("http://mouseion.example", "library", "secret")


def test_round_trip_keeps_check_before_send_false():
    prefs, credentials = {}, {}
    store = Preferences(prefs, credentials)

    store.save(Settings("http://mouseion.example", "library", "secret", False))

    assert prefs == {"address": "http://mouseion.example", "username": "library", "check_before_send": False}
    assert store.load() == Settings("http://mouseion.example", "library", "secret", False)


def test_empty_stores_load_incomplete_settings():
    settings = Preferences({}, {}).load()

    assert settings == Settings()
    assert not settings.complete


def test_settings_are_complete_only_with_all_three_fields():
    assert Settings("http://m", "u", "p").complete
    assert not Settings("http://m", "u", "").complete


FILE_COPY = "from the file"


class FakeKeyring:
    """Stands in for Calibre's bundled keyring module."""

    def __init__(self, error=None):
        self.stored = {}
        self.error = error

    def set_password(self, service, account, password):
        if self.error:
            raise self.error
        self.stored[(service, account)] = password

    def get_password(self, service, account):
        if self.error:
            raise self.error
        return self.stored.get((service, account))


def test_the_password_goes_to_the_keyring_and_out_of_the_config_file_when_it_is_usable():
    prefs, credentials, keyring = {}, {"password": "old file copy"}, FakeKeyring()
    store = Preferences(prefs, credentials, keyring)

    store.save(Settings("http://mouseion.example/", "library", "secret"))

    assert keyring.stored == {(KEYRING_SERVICE, "library@http://mouseion.example"): "secret"}
    assert credentials == {"password": ""}
    assert store.load() == Settings("http://mouseion.example", "library", "secret")


def test_an_unusable_keyring_falls_back_to_the_config_file():
    credentials = {}
    store = Preferences({}, credentials, FakeKeyring(error=RuntimeError("no keyring backend")))

    store.save(Settings("http://mouseion.example", "library", "secret"))

    assert credentials == {"password": "secret"}
    assert store.load() == Settings("http://mouseion.example", "library", "secret")


def test_a_password_only_in_the_config_file_is_still_loaded_when_the_keyring_is_usable():
    store = Preferences({"address": "http://m", "username": "u"}, {"password": FILE_COPY}, FakeKeyring())

    assert store.load().password == FILE_COPY


def test_without_the_keyring_module_the_system_keyring_is_none(monkeypatch):
    monkeypatch.setitem(sys.modules, "keyring", None)

    assert system_keyring() is None


def test_the_system_keyring_is_the_bundled_module(monkeypatch):
    module = FakeKeyring()
    monkeypatch.setitem(sys.modules, "keyring", module)

    assert system_keyring() is module

from mouseion_push.settings import Preferences, Settings


def test_round_trip_keeps_the_device_password_out_of_the_preferences():
    prefs, credentials = {}, {}
    store = Preferences(prefs, credentials)

    store.save(Settings(" http://mouseion.example/ ", " library ", "secret"))

    assert prefs == {"address": "http://mouseion.example", "username": "library"}
    assert credentials == {"password": "secret"}
    assert store.load() == Settings("http://mouseion.example", "library", "secret")


def test_empty_stores_load_incomplete_settings():
    settings = Preferences({}, {}).load()

    assert settings == Settings()
    assert not settings.complete


def test_settings_are_complete_only_with_all_three_fields():
    assert Settings("http://m", "u", "p").complete
    assert not Settings("http://m", "u", "").complete

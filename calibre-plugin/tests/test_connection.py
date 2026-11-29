import hashlib
import io
import json
import urllib.error

from mouseion_push import MouseionPush
from mouseion_push.connection import UPDATE_AVAILABLE, check_connection, parse_version
from mouseion_push.settings import Settings
from mouseion_push.version import PLUGIN_VERSION

SETTINGS = Settings("http://mouseion.example", "library", "secret")


class _Response(io.BytesIO):
    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


def _answering(version):
    seen = []

    def urlopen(request, timeout):
        seen.append(request)
        return _Response(json.dumps({"plugin_version": version}).encode())

    return urlopen, seen


def _failing(error):
    def urlopen(request, timeout):
        raise error

    return urlopen


def test_matching_version_connects_and_sends_the_credential_headers():
    urlopen, seen = _answering(".".join(map(str, PLUGIN_VERSION)))

    result = check_connection(SETTINGS, urlopen)

    assert result.ok
    assert not result.update_available
    assert seen[0].full_url == "http://mouseion.example/calibre/v1/version"
    assert seen[0].get_header("X-auth-user") == "library"
    assert seen[0].get_header("X-auth-key") == hashlib.md5(b"secret", usedforsecurity=False).hexdigest()


def test_newer_server_version_shows_the_update_notice():
    urlopen, _ = _answering("99.0.0")

    result = check_connection(SETTINGS, urlopen)

    assert result.ok
    assert result.update_available
    assert UPDATE_AVAILABLE in result.message


def test_older_server_version_is_not_an_update():
    urlopen, _ = _answering("0.0.1")

    assert not check_connection(SETTINGS, urlopen).update_available


def test_rejected_credential_is_reported():
    error = urllib.error.HTTPError("u", 401, "Unauthorized", {}, None)

    result = check_connection(SETTINGS, _failing(error))

    assert not result.ok
    assert "rejected" in result.message


def test_other_http_error_is_reported():
    error = urllib.error.HTTPError("u", 500, "Boom", {}, None)

    assert "500" in check_connection(SETTINGS, _failing(error)).message


def test_unreachable_server_is_reported():
    result = check_connection(SETTINGS, _failing(urllib.error.URLError("refused")))

    assert not result.ok
    assert "refused" in result.message


def test_a_reply_that_is_not_mouseion_is_reported():
    def urlopen(request, timeout):
        return _Response(b"<html>")

    assert not check_connection(SETTINGS, urlopen).ok


def test_incomplete_settings_are_not_sent():
    result = check_connection(Settings(), _failing(AssertionError("must not call")))

    assert not result.ok


def test_parse_version_orders_numerically():
    assert parse_version("0.10.0") > parse_version("0.9.0")


def test_the_plugin_declares_its_version_to_calibre():
    assert MouseionPush.version == PLUGIN_VERSION

"""Test connection: ask Mouseion for its expected plugin version."""

import json
import urllib.error
import urllib.request
from dataclasses import dataclass

from .version import PLUGIN_VERSION

VERSION_PATH = "/calibre/v1/version"
TIMEOUT_SECONDS = 15

UPDATE_AVAILABLE = "Mouseion plugin update available"


@dataclass(frozen=True)
class ConnectionResult:
    ok: bool
    message: str
    update_available: bool = False


def parse_version(text: str) -> tuple[int, ...]:
    return tuple(int(part) for part in text.strip().split("."))


def check_connection(settings, urlopen=urllib.request.urlopen) -> ConnectionResult:
    if not settings.complete:
        return ConnectionResult(False, "Enter the Mouseion address, username and password first.")
    request = urllib.request.Request(  # noqa: S310 - the learner's own Mouseion address
        settings.address.rstrip("/") + VERSION_PATH,
        headers={"X-Auth-User": settings.username, "X-Auth-Key": settings.password},
    )
    try:
        with urlopen(request, timeout=TIMEOUT_SECONDS) as response:
            body = json.load(response)
        expected = parse_version(body["plugin_version"])
    except urllib.error.HTTPError as error:
        if error.code == 401:
            return ConnectionResult(False, "Mouseion rejected the username or password.")
        return ConnectionResult(False, f"Mouseion answered with an error ({error.code}).")
    except urllib.error.URLError as error:
        return ConnectionResult(False, f"Could not reach Mouseion: {error.reason}")
    except (OSError, ValueError, KeyError, TypeError):
        return ConnectionResult(False, "That address did not answer like Mouseion.")
    update_available = expected > PLUGIN_VERSION
    message = f"Connected. {UPDATE_AVAILABLE}." if update_available else "Connected to Mouseion."
    return ConnectionResult(True, message, update_available=update_available)

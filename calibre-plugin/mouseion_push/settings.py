"""Plugin settings: Mouseion address and username in preferences, the password apart."""

from dataclasses import dataclass

ADDRESS_KEY = "address"
USERNAME_KEY = "username"
PASSWORD_KEY = "password"  # noqa: S105 - a preference key name, not a password
CHECK_BEFORE_SEND_KEY = "check_before_send"
KEYRING_SERVICE = "Mouseion Calibre plugin"


@dataclass(frozen=True)
class Settings:
    """The connection settings; the plugin sends the password itself as X-Auth-Key."""

    address: str = ""
    username: str = ""
    password: str = ""
    check_before_send: bool = True

    @property
    def complete(self) -> bool:
        return bool(self.address and self.username and self.password)


def system_keyring():
    """Calibre's bundled ``keyring`` module, or None when it cannot be imported."""
    try:
        import keyring
    except ImportError:
        return None
    return keyring


class Preferences:
    """Reads and writes settings over dict-like stores and the OS keyring.

    ``prefs`` holds the address and username. The password goes to the OS
    keyring through Calibre's bundled ``keyring`` module when it is importable
    and usable. When it is not, the password falls back to ``credentials``, a
    separate plugin config file in Calibre's config directory, apart from the
    plain preferences; that file is plaintext JSON, readable by the learner's
    own account. A password saved to the keyring is cleared from the file.
    """

    def __init__(self, prefs, credentials, keyring=None):
        self._prefs = prefs
        self._credentials = credentials
        self._keyring = keyring

    def _account(self, address: str, username: str) -> str:
        return f"{username}@{address}"

    def _read_keyring(self, address: str, username: str) -> str:
        if self._keyring is None or not (address and username):
            return ""
        try:
            return self._keyring.get_password(KEYRING_SERVICE, self._account(address, username)) or ""
        except Exception:  # noqa: BLE001 - any keyring failure means "use the file"
            return ""

    def _write_keyring(self, address: str, username: str, password: str) -> bool:
        if self._keyring is None or not (address and username and password):
            return False
        try:
            self._keyring.set_password(KEYRING_SERVICE, self._account(address, username), password)
        except Exception:  # noqa: BLE001 - an unusable keyring falls back to the file
            return False
        return True

    def load(self) -> Settings:
        address = self._prefs.get(ADDRESS_KEY, "")
        username = self._prefs.get(USERNAME_KEY, "")
        password = self._read_keyring(address, username) or self._credentials.get(PASSWORD_KEY, "")
        check_before_send = bool(self._prefs.get(CHECK_BEFORE_SEND_KEY, True))
        return Settings(address=address, username=username, password=password, check_before_send=check_before_send)

    def save(self, settings: Settings) -> None:
        address = settings.address.strip().rstrip("/")
        username = settings.username.strip()
        self._prefs[ADDRESS_KEY] = address
        self._prefs[USERNAME_KEY] = username
        self._prefs[CHECK_BEFORE_SEND_KEY] = settings.check_before_send
        in_keyring = self._write_keyring(address, username, settings.password)
        self._credentials[PASSWORD_KEY] = "" if in_keyring else settings.password

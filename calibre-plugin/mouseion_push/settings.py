"""Plugin settings: Mouseion address and username in preferences, the password apart."""

from dataclasses import dataclass

ADDRESS_KEY = "address"
USERNAME_KEY = "username"
PASSWORD_KEY = "password"  # noqa: S105 - a preference key name, not a password


@dataclass(frozen=True)
class Settings:
    """The connection settings; the plugin sends the password itself as X-Auth-Key."""

    address: str = ""
    username: str = ""
    password: str = ""

    @property
    def complete(self) -> bool:
        return bool(self.address and self.username and self.password)


class Preferences:
    """Reads and writes settings over two dict-like stores.

    ``prefs`` holds the address and username. ``credentials`` is a separate
    plugin config file in Calibre's config directory (Calibre offers plugins no
    keyring) and holds only the password, apart from the plain preferences. It
    is plaintext JSON, readable by the learner's own account.
    """

    def __init__(self, prefs, credentials):
        self._prefs = prefs
        self._credentials = credentials

    def load(self) -> Settings:
        return Settings(
            address=self._prefs.get(ADDRESS_KEY, ""),
            username=self._prefs.get(USERNAME_KEY, ""),
            password=self._credentials.get(PASSWORD_KEY, ""),
        )

    def save(self, settings: Settings) -> None:
        self._prefs[ADDRESS_KEY] = settings.address.strip().rstrip("/")
        self._prefs[USERNAME_KEY] = settings.username.strip()
        self._credentials[PASSWORD_KEY] = settings.password

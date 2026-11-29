"""Plugin settings: Mouseion address and username in preferences, the password apart."""

from dataclasses import dataclass

ADDRESS_KEY = "address"
USERNAME_KEY = "username"
PASSWORD_KEY = "password"  # noqa: S105 - a preference key name, not a password


@dataclass(frozen=True)
class Settings:
    address: str = ""
    username: str = ""
    password: str = ""

    @property
    def complete(self) -> bool:
        return bool(self.address and self.username and self.password)


class Preferences:
    """Reads and writes settings over two dict-like stores.

    ``prefs`` holds the address and username. ``credentials`` is Calibre's
    credential storage and holds only the password, so the password never sits
    beside the plain preferences.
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

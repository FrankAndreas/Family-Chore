import pytest
from pydantic import ValidationError

from backend.config import Settings


@pytest.mark.parametrize(
    "url", ["sqlite:///./data/chorespec.db", "sqlite:////app/data/chorespec.db", "sqlite:///:memory:"]
)
def test_sqlite_urls_are_accepted(url):
    assert Settings(DATABASE_URL=url).DATABASE_URL == url


@pytest.mark.parametrize("url", ["postgresql://u:p@db:5432/chorespec", "postgres://x", "mysql://x", ""])
def test_other_databases_are_refused(url):
    with pytest.raises(ValidationError, match=r"(?s)DATABASE_URL.*SQLite"):
        Settings(DATABASE_URL=url)


def test_leftover_smtp_settings_are_ignored():
    # An old .env may still have SMTP_*: it must not stop the backend
    assert Settings(DATABASE_URL="sqlite:///x.db", SMTP_SERVER="mail.example.com").DATABASE_URL == "sqlite:///x.db"

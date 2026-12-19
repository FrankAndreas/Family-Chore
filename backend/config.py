from pydantic import field_validator
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    TESTING: str = "False"
    DATABASE_URL: str = "sqlite:///./sql_app.db"
    CORS_ORIGINS: str = ""
    # Set to True only when serving over HTTPS. Defaults to False so the app
    # works on plain HTTP deployments (e.g. home NAS behind a local reverse proxy).

    # SMTP Settings
    SMTP_SERVER: str = ""
    SMTP_PORT: int = 587
    SMTP_USERNAME: str = ""
    SMTP_PASSWORD: str = ""
    DEFAULT_FROM_EMAIL: str = "chorespec@example.com"

    # VAPID Settings
    VAPID_CLAIMS_EMAIL: str = "mailto:admin@example.com"
    VAPID_PRIVATE_KEY: str = ""
    VAPID_PUBLIC_KEY: str = ""

    @field_validator("DATABASE_URL")
    @classmethod
    def _sqlite_only(cls, value: str) -> str:
        if not value.startswith("sqlite:///"):
            raise ValueError(
                "DATABASE_URL must be a SQLite URL (sqlite:///path/to/file.db); "
                "this app no longer supports other databases"
            )
        return value

    model_config = SettingsConfigDict(
        env_file=".env",
        env_file_encoding="utf-8",
        extra="ignore"
    )


settings = Settings()

# The looks of family-hub-theme this app knows (a test keeps it equal to the installed package's list); a person's
# theme comes from the hub, the family dashboard's is picked by a parent
THEMES: tuple[str, ...] = ("aurora", "light", "pastel")
DEFAULT_THEME = "aurora"

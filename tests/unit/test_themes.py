import re
from pathlib import Path

import pytest

from backend import config


def test_themes_match_the_package():
    # The backend knows exactly the themes of the installed family-hub-theme (light themes design 2026-11-29)
    index = Path(__file__).resolve().parents[2] / "frontend" / "node_modules" / "family-hub-theme" / "index.js"
    if not index.exists():
        pytest.skip("frontend dependencies not installed")
    listed = re.search(r"THEMES = Object\.freeze\(\[([^\]]*)\]\)", index.read_text()).group(1)
    assert config.THEMES == tuple(re.findall(r"'([\w-]+)'", listed))

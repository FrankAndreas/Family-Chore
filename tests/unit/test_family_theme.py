from backend import crud, models
from backend.dependencies import get_current_admin_user, get_current_user
from backend.main import app
from tests.people import add_person


# The family dashboard's look (light themes design 2026-11-29): picked by a parent, read by anyone logged in

def test_family_theme_defaults_to_aurora(client):
    assert client.get("/settings/theme/family").json() == {"theme": "aurora"}


def test_a_parent_picks_the_family_theme(client):
    assert client.put("/settings/theme/family", json={"theme": "pastel"}).json() == {"theme": "pastel"}
    assert client.get("/settings/theme/family").json() == {"theme": "pastel"}
    assert client.put("/settings/theme/family", json={"theme": "daely"}).status_code == 422


def test_a_child_reads_but_cannot_pick_it(client, db_session):
    child_role = db_session.query(models.Role).filter(models.Role.name != "Admin").first()
    child = add_person(db_session, "Kim", child_role.id)
    app.dependency_overrides[get_current_user] = lambda: child
    app.dependency_overrides.pop(get_current_admin_user)
    assert client.get("/settings/theme/family").json() == {"theme": "aurora"}
    assert client.put("/settings/theme/family", json={"theme": "light"}).status_code == 403


def test_a_stored_theme_no_longer_known_reads_as_aurora(client, db_session):
    crud.set_system_setting(db_session, "family_dashboard_theme", "neon")
    assert client.get("/settings/theme/family").json() == {"theme": "aurora"}

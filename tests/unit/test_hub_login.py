"""Logging in through the family hub, and the people the hub gives the chores app (spec 2026-10-30). Invented people."""

import threading
import time
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from backend import hub, hub_people, models
from backend.database import get_db
from backend.main import app
from backend.services import scheduler
from tests import fake_hub
from tests.fake_hub import token

ADMIN = "TestAdmin"


def bearer(name):
    return {"Authorization": f"Bearer {token(name)}"}


@pytest.fixture
def family_hub(monkeypatch):
    fake = fake_hub.FakeHub(hub.client, on_change=hub_people.forget)
    monkeypatch.setattr(fake_hub, "current", fake, raising=False)
    monkeypatch.setattr(hub.client, "transport", fake)
    fake.add(ADMIN, "PARENT")
    yield fake
    hub.client.forget()
    hub_people.forget()
    # Hub ids start at 1 in every test: no forced-refresh memory from the last one
    from backend import dependencies

    dependencies._forced_for.clear()


@pytest.fixture
def hub_client(db_session, admin_user, family_hub):
    """A client that logs in through the (fake) hub; TestAdmin is a row from before the hub."""

    def override_get_db():
        yield db_session

    app.dependency_overrides[get_db] = override_get_db
    with TestClient(app) as test_client:
        yield test_client
    app.dependency_overrides.clear()


def me(client, name=ADMIN):
    return client.get("/users/me", headers=bearer(name))


def role_id(db, name):
    return db.query(models.Role).filter(models.Role.name == name).one().id


def row(db, name):
    db.expire_all()
    return db.query(models.User).filter(models.User.nickname == name).one()


# Logging in


def test_no_login_401(hub_client):
    response = hub_client.get("/users/me")
    assert response.status_code == 401 and response.json()["detail"] == "not_logged_in"


def test_unknown_token_401(hub_client):
    assert hub_client.get("/users/me", headers={"Authorization": "Bearer tok-nobody"}).status_code == 401


def test_me(hub_client):
    found = me(hub_client).json()
    assert (found["nickname"], found["role"]["name"]) == (ADMIN, "Admin")


def test_theme_follows_the_hub(hub_client, family_hub):
    assert me(hub_client).json()["theme"] == "aurora"
    # Passed on as the hub sends it: the page decides what it can show
    family_hub.set_theme(ADMIN, "daely")
    assert me(hub_client).json()["theme"] == "daely"


def test_cookie_needs_the_header_for_changes(hub_client):
    hub_client.cookies.set("hub_session", token(ADMIN))
    refused = hub_client.post("/roles/", json={"name": "Helper", "multiplier_value": 1.1})
    assert refused.status_code == 403 and refused.json()["detail"] == "csrf"
    allowed = hub_client.post(
        "/roles/", json={"name": "Helper", "multiplier_value": 1.1}, headers={"X-Requested-With": "chores"}
    )
    assert allowed.status_code == 200


def test_no_access_403(hub_client, family_hub):
    family_hub.add("Max", "PARENT", access=False)
    response = me(hub_client, "Max")
    assert response.status_code == 403 and response.json()["detail"] == "no_access"


def test_hub_down_503(hub_client, family_hub):
    family_hub.down = True
    response = me(hub_client)
    assert response.status_code == 503 and response.json()["detail"] == "hub_unavailable"


def test_no_login_through_the_tunnel(hub_client):
    response = hub_client.get("/users/me", headers={**bearer(ADMIN), "Cf-Connecting-Ip": "203.0.113.7"})
    assert response.status_code == 401


def test_events_need_a_login(hub_client):
    assert hub_client.get("/events").status_code == 401
    # The short-lived token in the address is gone; the hub cookie is the login
    assert hub_client.get("/events", params={"token": "anything"}).status_code == 401


def test_hub_login_url(hub_client, monkeypatch):
    monkeypatch.setenv("HUB_PUBLIC_URL", "https://home.local.example.ch")
    assert hub_client.get("/hub").json() == {
        "login_url": "https://home.local.example.ch",
        "logout_url": "https://home.local.example.ch/logout",
    }


def test_removed_endpoints(hub_client):
    headers = bearer(ADMIN)
    admin_id = me(hub_client).json()["id"]
    assert hub_client.post("/login/", json={"nickname": ADMIN, "login_pin": "1234"}).status_code in (404, 405)
    created = hub_client.post("/users/", json={"nickname": "X", "login_pin": "1234", "role_id": 1}, headers=headers)
    assert created.status_code in (404, 405)
    assert hub_client.put(f"/users/{admin_id}/password", json={"new_pin": "9999"}, headers=headers).status_code in (
        404,
        405,
    )
    assert hub_client.put(
        f"/users/{admin_id}/language", json={"preferred_language": "en"}, headers=headers
    ).status_code in (404, 405)


# The people from the hub


def test_existing_admin_linked_at_the_switch(hub_client, db_session, family_hub, admin_user):
    admin_user.current_points = 42
    db_session.commit()
    me(hub_client)
    linked = row(db_session, ADMIN)
    assert (linked.id, linked.hub_id, linked.current_points) == (admin_user.id, family_hub.people[ADMIN].id, 42)


def test_linking_needs_the_matching_role(hub_client, db_session, family_hub):
    db_session.add(models.User(nickname="Kid", role_id=role_id(db_session, "Teenager")))
    db_session.add(models.User(nickname="Ana", role_id=role_id(db_session, "Child")))
    db_session.commit()
    family_hub.add("Kid", "CHILD")
    # The hub calls Ana a parent: not the old child row
    family_hub.add("Ana", "PARENT")
    me(hub_client)
    kid = row(db_session, "Kid")
    assert kid.hub_id == family_hub.people["Kid"].id and kid.role.name == "Teenager"
    old_ana = db_session.query(models.User).filter(models.User.hub_id.is_(None)).one()
    assert old_ana.is_active is False


def test_old_rows_linked_by_name_only_at_the_switch(hub_client, db_session, family_hub):
    db_session.add(models.User(nickname="Beat", role_id=role_id(db_session, "Child")))
    db_session.commit()
    me(hub_client)
    family_hub.add("Beat", "CHILD")
    me(hub_client, "Beat")
    rows = db_session.query(models.User).filter(models.User.nickname.like("Beat%")).all()
    assert len(rows) == 2
    assert {r.hub_id is None for r in rows} == {True, False}


def test_roles_follow_the_hub(hub_client, db_session, family_hub):
    family_hub.add("Lena", "CHILD", language="en")
    found = me(hub_client, "Lena").json()
    assert (found["role"]["name"], found["preferred_language"]) == ("Child", "en")
    lena = row(db_session, "Lena")
    # A parent picks the game role of a child here
    lena.role_id = role_id(db_session, "Teenager")
    db_session.commit()
    hub_people.forget()
    assert me(hub_client, "Lena").json()["role"]["name"] == "Teenager"
    family_hub.set_role("Lena", "PARENT")
    assert me(hub_client, "Lena").json()["role"]["name"] == "Admin"
    family_hub.set_role("Lena", "CHILD")
    assert me(hub_client, "Lena").json()["role"]["name"] == "Child"


def test_only_children_get_a_game_role_here(hub_client, db_session, family_hub):
    family_hub.add("Lena", "CHILD")
    family_hub.add("Mia", "PARENT")
    me(hub_client, "Lena")
    me(hub_client, "Mia")
    lena, mia = row(db_session, "Lena"), row(db_session, "Mia")
    put = lambda user_id, body: hub_client.put(f"/users/{user_id}", json=body, headers=bearer(ADMIN))  # noqa: E731
    assert put(lena.id, {"role_id": role_id(db_session, "Teenager")}).status_code == 200
    refused = put(lena.id, {"role_id": role_id(db_session, "Admin")})
    assert refused.status_code == 400 and refused.json()["detail"] == "admin_from_hub"
    refused = put(mia.id, {"role_id": role_id(db_session, "Child")})
    assert refused.status_code == 400 and refused.json()["detail"] == "role_from_hub"
    refused = put(lena.id, {"nickname": "Lea"})
    assert refused.status_code == 400 and refused.json()["detail"] == "name_from_hub"
    assert put(lena.id, {"email": "lena@example.ch"}).status_code == 200


# Removed in the hub: hidden with points and history, until a parent deletes them


def test_removed_person_hidden_and_deleted(hub_client, db_session, family_hub):
    family_hub.add("Lena", "CHILD")
    lena_id = me(hub_client, "Lena").json()["id"]
    refused = hub_client.delete(f"/users/{lena_id}", headers=bearer(ADMIN))
    assert refused.status_code == 409 and refused.json()["detail"] == "still_in_hub"
    family_hub.remove_access("Lena")
    names = [u["nickname"] for u in hub_client.get("/users/", headers=bearer(ADMIN)).json()]
    assert "Lena" not in names
    removed = hub_client.get("/users/removed", headers=bearer(ADMIN)).json()
    assert [u["nickname"] for u in removed] == ["Lena"]
    assert hub_client.delete(f"/users/{lena_id}", headers=bearer(ADMIN)).status_code == 200


def test_removed_person_gets_no_daily_tasks(hub_client, db_session, family_hub):
    family_hub.add("Lena", "CHILD")
    me(hub_client, "Lena")
    family_hub.remove_access("Lena")
    hub_client.get("/users/", headers=bearer(ADMIN))
    task = models.Task(
        name="Tisch decken",
        description="Vor dem Essen",
        base_points=10,
        schedule_type="daily",
        default_due_time="18:00",
    )
    db_session.add(task)
    db_session.commit()
    scheduler.generate_daily_instances(db_session)
    lena = row(db_session, "Lena")
    assert db_session.query(models.TaskInstance).filter(models.TaskInstance.user_id == lena.id).count() == 0
    admin = row(db_session, ADMIN)
    assert db_session.query(models.TaskInstance).filter(models.TaskInstance.user_id == admin.id).count() == 1


# From outside (through the Cloudflare tunnel) the Cloudflare Access login counts, passed on to the hub (2026-10-30)
OUTSIDE = {"Cf-Connecting-Ip": "203.0.113.7"}


def outside(name=ADMIN, **extra):
    return {**OUTSIDE, "Cf-Access-Jwt-Assertion": fake_hub.cloudflare_token(name), **extra}


def test_cloudflare_login_from_outside(hub_client):
    found = hub_client.get("/users/me", headers=outside())
    assert found.status_code == 200 and found.json()["nickname"] == ADMIN


def test_a_hub_login_counts_for_nothing_outside(hub_client):
    assert hub_client.get("/users/me", headers={**OUTSIDE, **bearer(ADMIN)}).status_code == 401


def test_changes_from_outside_need_the_header(hub_client):
    body = {"name": "Helper", "multiplier_value": 1.1}
    refused = hub_client.post("/roles/", json=body, headers=outside())
    assert refused.status_code == 403 and refused.json()["detail"] == "csrf"
    assert hub_client.post("/roles/", json=body, headers=outside(**{"X-Requested-With": "chores"})).status_code == 200


def test_unknown_to_the_hub_from_outside(hub_client):
    response = hub_client.get("/users/me", headers=outside("Nobody"))
    assert response.status_code == 403 and response.json()["detail"] == "no_access"


def test_logout_from_outside_is_cloudflares(hub_client, monkeypatch):
    monkeypatch.setenv("HUB_PUBLIC_URL", "https://home.local.example.ch")
    assert hub_client.get("/hub", headers=OUTSIDE).json()["logout_url"] == "/cdn-cgi/access/logout"
    assert hub_client.get("/hub").json()["logout_url"] == "https://home.local.example.ch/logout"


def test_outside_without_cloudflares_login(hub_client):
    assert hub_client.get("/users/me", headers=OUTSIDE).status_code == 401


def test_a_hub_cookie_beside_cloudflares_login_counts_for_nothing(hub_client, family_hub):
    family_hub.add("Mia", "CHILD")
    hub_client.cookies.set("hub_session", token("Mia"))
    assert hub_client.get("/users/me", headers=outside()).json()["nickname"] == ADMIN
    assert hub_client.get("/users/me", headers=outside(**bearer("Mia"))).json()["nickname"] == ADMIN
    hub_client.cookies.clear()


def test_a_cloudflare_token_at_home_is_no_login(hub_client):
    # Which login a request carries depends on where it came from, never on the token's text (security review
    # 2026-10-31): at home Cloudflare's token goes to the hub as a hub login, which it is not
    for text in (fake_hub.cloudflare_token(ADMIN), "cf:" + fake_hub.cloudflare_token(ADMIN)):
        assert hub_client.get("/users/me", headers={"Authorization": f"Bearer {text}"}).status_code == 401
        hub_client.cookies.set("hub_session", text)
        assert hub_client.get("/users/me").status_code == 401
        hub_client.cookies.clear()


def test_the_people_list_from_outside_asks_the_hub_with_cloudflares_login(hub_client, family_hub, monkeypatch):
    family_hub.add("Mia", "CHILD")
    asked = []
    ask = hub.client.fetch_people
    monkeypatch.setattr(hub.client, "fetch_people", lambda login: asked.append(login) or ask(login))
    found = hub_client.get("/users/admin", headers=outside(**bearer("Mia")))
    assert found.status_code == 200 and "Mia" in [u["nickname"] for u in found.json()]
    assert asked and all(a.token == fake_hub.cloudflare_token(ADMIN) and a.outside_ip for a in asked)


def test_someone_unknown_outside_gets_in_once_the_hub_knows_them(hub_client, family_hub):
    # A "not logged in" from outside may be a hub without Cloudflare's keys or a just-confirmed address: not kept
    assert hub_client.get("/users/me", headers=outside("Mia")).status_code == 403
    family_hub.people["Mia"] = hub.HubPerson(id=99, name="Mia", role="CHILD", color=None, language="de")
    family_hub.access.add("Mia")
    assert hub_client.get("/users/me", headers=outside("Mia")).status_code == 200


def test_changes_from_outside_need_the_header_for_uploads_and_deletes_too(hub_client):
    upload = hub_client.post("/tasks/1/upload-photo", files={"file": ("a.jpg", b"x", "image/jpeg")}, headers=outside())
    assert upload.status_code == 403 and upload.json()["detail"] == "csrf"
    deleted = hub_client.delete("/tasks/1", headers=outside())
    assert deleted.status_code == 403 and deleted.json()["detail"] == "csrf"


def test_events_and_uploads_need_a_login_from_outside(hub_client):
    assert hub_client.get("/uploads/x.jpg", headers=OUTSIDE).status_code == 401
    assert hub_client.get("/events", headers=OUTSIDE).status_code == 401


# App integration review 2026-11-07: someone who only opens this app never opens the hub, which renews a login. In its
# last week the hub says so, and the page sends the browser through the hub once (frontend api.ts)
def test_a_login_in_its_last_week_is_renewed_through_the_hub(hub_client, family_hub):
    assert "X-Hub-Renew" not in me(hub_client).headers
    family_hub.renewing.add(ADMIN)
    hub.client.forget()
    assert me(hub_client).headers["X-Hub-Renew"] == "1"
    # A login from outside is Cloudflare's: nothing for the hub to renew
    assert "X-Hub-Renew" not in hub_client.get("/users/me", headers=outside()).headers


# App integration review 2026-11-07 (as in the budget app): the first requests of someone given access come together;
# the one that finds another refreshing waits for it instead of answering "no access"
def test_a_new_persons_requests_at_the_same_moment(hub_client, family_hub, db_session):
    assert me(hub_client).status_code == 200
    family_hub.add("Mia", "CHILD")
    with hub_people._lock:
        hub_people._running = True

    def the_other_request():
        time.sleep(0.2)
        hub_people._apply(db_session, hub.client.fetch_people(hub.Login(token("Mia"))))
        with hub_people._lock:
            hub_people._running = False
            hub_people._lock.notify_all()

    other = threading.Thread(target=the_other_request)
    other.start()
    try:
        assert me(hub_client, "Mia").status_code == 200
    finally:
        other.join()


# The person's look (light themes design 2026-11-29)

def test_theme_change_in_the_hub_is_seen_at_once(hub_client, family_hub):
    # A person picks another look in the hub and comes back: the login is asked anew, but the people kept here are
    # younger than their refresh interval. Their stored theme must not win
    from dataclasses import replace

    assert me(hub_client).json()["theme"] == "aurora"
    family_hub.people[ADMIN] = replace(family_hub.people[ADMIN], theme="pastel")
    hub.client.forget()
    assert me(hub_client).json()["theme"] == "pastel"


def test_a_look_that_differs_during_an_outage_keeps_the_person_in(hub_client, family_hub, db_session):
    # The kept login (or its grace answer while the hub is down) can carry an older theme than the people kept here:
    # during an outage that must not turn into "hub can't be reached"
    assert me(hub_client).status_code == 200
    row(db_session, ADMIN).theme = "pastel"
    db_session.commit()
    family_hub.down = True
    response = me(hub_client)
    assert response.status_code == 200 and response.json()["theme"] == "pastel"


def test_a_look_the_kept_login_lags_behind_is_refreshed_once(hub_client, family_hub, db_session, monkeypatch):
    # The people kept here already have the new theme, the login the client keeps (up to a minute, or its grace answer
    # during an outage) still the old one: one forced refresh can't settle that, so it isn't repeated on every request
    from dataclasses import replace

    assert me(hub_client).json()["theme"] == "aurora"
    family_hub.people[ADMIN] = replace(family_hub.people[ADMIN], theme="pastel")
    row(db_session, ADMIN).theme = "pastel"
    db_session.commit()
    calls = []
    real = hub.client.fetch_people
    monkeypatch.setattr(hub.client, "fetch_people", lambda login_: calls.append(1) or real(login_))
    for _ in range(3):
        assert me(hub_client).status_code == 200
    assert len(calls) <= 1


def test_a_look_set_back_is_seen_at_once(hub_client, family_hub, db_session):
    # A parent changes a colour A to B in the hub: the kept login still says A, one forced refresh is made. Later the
    # person sets A again themselves: login A, stored B. What was forced for the old look must not stand in the way
    from dataclasses import replace

    assert me(hub_client).status_code == 200
    family_hub.people[ADMIN] = replace(family_hub.people[ADMIN], color="#22c55e")
    row(db_session, ADMIN).color = "#22c55e"
    db_session.commit()
    assert me(hub_client).json()["color"] == "#22c55e"  # the kept login says A, stored B: forced once
    hub.client.forget()
    assert me(hub_client).json()["color"] == "#22c55e"  # the login has caught up: nothing to force any more
    family_hub.people[ADMIN] = replace(family_hub.people[ADMIN], color=None)
    hub.client.forget()
    assert me(hub_client).json()["color"] is None


def test_a_skipped_forced_refresh_is_tried_again(hub_client, family_hub, monkeypatch):
    # Another request's refresh was running (it may have fetched the people from before the change): a forced refresh
    # that did nothing must not count as made
    from dataclasses import replace

    assert me(hub_client).json()["theme"] == "aurora"
    family_hub.people[ADMIN] = replace(family_hub.people[ADMIN], theme="pastel")
    hub.client.forget()
    real = hub_people.refresh
    skipped = []

    def refresh(db, login, force=False):
        if force and not skipped:
            skipped.append(1)
            return False
        return real(db, login, force=force)

    monkeypatch.setattr(hub_people, "refresh", refresh)
    assert me(hub_client).json()["theme"] == "aurora"
    assert me(hub_client).json()["theme"] == "pastel"


def test_two_logins_of_one_person_dont_take_turns(hub_client, family_hub, db_session, monkeypatch):
    # Phone and tablet: the phone's login says the look the people kept here have, the tablet's kept login an older
    # one. The phone's requests must not make the tablet's force a hub call again each time, not even with the hub down
    from dataclasses import replace

    from family_hub_client import Login

    from backend import dependencies

    assert me(hub_client).json()["theme"] == "aurora"
    family_hub.people[ADMIN] = replace(family_hub.people[ADMIN], theme="pastel")
    row(db_session, ADMIN).theme = "pastel"
    db_session.commit()
    hub.client.forget()
    real_session = hub.client.session
    real_people = hub.client.fetch_people
    calls = []

    def as_admin(login_):
        return Login(token(ADMIN)) if login_.token == "tablet-tok" else login_

    def session(login_):
        found = real_session(as_admin(login_))
        if login_.token == "tablet-tok":
            found = replace(found, person=replace(found.person, theme="aurora"))
        return found

    def fetch_people(login_):
        if login_.token == "tablet-tok":
            calls.append(1)
        return real_people(as_admin(login_))

    monkeypatch.setattr(hub.client, "session", session)
    monkeypatch.setattr(hub.client, "fetch_people", fetch_people)
    phone, tablet = bearer(ADMIN), {"Authorization": "Bearer tablet-tok"}
    for _ in range(6):
        assert hub_client.get("/users/me", headers=phone).status_code == 200
        assert hub_client.get("/users/me", headers=tablet).status_code == 200
    assert len(calls) <= 1
    dependencies._forced_for.clear()
    calls.clear()
    family_hub.down = True
    for _ in range(6):
        assert hub_client.get("/users/me", headers=phone).status_code == 200
        assert hub_client.get("/users/me", headers=tablet).status_code == 200
    assert len(calls) <= 1


# The person's colour (person colours design 2026-11-29)

def test_colour_follows_the_hub(hub_client, family_hub):
    family_hub.add("Mia", "CHILD", color="#f97316")
    hub.client.forget()
    hub_people.forget()
    assert me(hub_client, "Mia").json()["color"] == "#f97316"
    listed = {u["nickname"]: u["color"] for u in hub_client.get("/users/", headers=bearer(ADMIN)).json()}
    assert listed["Mia"] == "#f97316"


def test_colour_change_in_the_hub_is_seen_at_once(hub_client, family_hub):
    # As the theme: the people kept here are younger than their refresh interval, the stored colour must not win
    from dataclasses import replace

    assert me(hub_client).json()["color"] is None
    family_hub.people[ADMIN] = replace(family_hub.people[ADMIN], color="#22c55e")
    hub.client.forget()
    assert me(hub_client).json()["color"] == "#22c55e"


def test_a_colour_that_differs_during_an_outage_keeps_the_person_in(hub_client, family_hub, db_session):
    assert me(hub_client).status_code == 200
    row(db_session, ADMIN).color = "#22c55e"
    db_session.commit()
    family_hub.down = True
    response = me(hub_client)
    assert response.status_code == 200 and response.json()["color"] == "#22c55e"


def test_a_colour_the_kept_login_lags_behind_is_refreshed_once(hub_client, family_hub, db_session, monkeypatch):
    from dataclasses import replace

    assert me(hub_client).status_code == 200
    family_hub.people[ADMIN] = replace(family_hub.people[ADMIN], color="#22c55e")
    row(db_session, ADMIN).color = "#22c55e"
    db_session.commit()
    calls = []
    real = hub.client.fetch_people
    monkeypatch.setattr(hub.client, "fetch_people", lambda login_: calls.append(1) or real(login_))
    for _ in range(3):
        assert me(hub_client).status_code == 200
    assert len(calls) <= 1


def test_the_migration_leaves_the_colour_empty(tmp_path, monkeypatch):
    # A row from before the colour: null until the first sync
    import sqlite3

    from alembic import command
    from alembic.config import Config

    url = f"sqlite:///{tmp_path}/old.db"
    monkeypatch.setattr("backend.database.SQLALCHEMY_DATABASE_URL", url)
    backend = Path(__file__).resolve().parents[2] / "backend"
    config = Config(str(backend / "alembic.ini"))
    config.set_main_option("script_location", str(backend / "migrations"))
    command.upgrade(config, "b2c3d4e5f6a7")
    with sqlite3.connect(tmp_path / "old.db") as conn:
        conn.execute("INSERT INTO roles (name, multiplier_value) VALUES ('Kid', 1.0)")
        conn.execute(
            "INSERT INTO users (nickname, role_id, current_points, lifetime_points, current_streak)"
            " VALUES ('Old', 1, 0, 0, 0)"
        )
    command.upgrade(config, "head")
    with sqlite3.connect(tmp_path / "old.db") as conn:
        assert conn.execute("SELECT color FROM users WHERE nickname = 'Old'").fetchall() == [(None,)]

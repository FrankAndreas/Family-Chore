"""Who is logged in: the family hub's login (spec 2026-10-30), as in the budget app and the meal planner.

At home the browser sends the hub's cookie `hub_session` (set for local.<domain>, so every family app gets it); tests
and scripts may send the same token as `Authorization: Bearer`. The hub says whose login it is and whether they may
use the chores app; the app's people come from the hub too (hub_people.py). No PINs here any more."""

import logging
from typing import Optional

from fastapi import Depends, HTTPException, Request, Response, status
from sqlalchemy.orm import Session

from . import hub, hub_people, models
from .database import get_db

logger = logging.getLogger(__name__)

# The login theme and colour a people refresh was last forced for, per hub person and login: one person's logins on
# several devices can carry different looks and mustn't take turns forcing (family-sized, so never pruned)
_forced_for: dict[tuple[int, str], tuple[str, Optional[str]]] = {}

COOKIE = "hub_session"
# With the cookie, a change must carry this header: another site can make the browser send the cookie (sibling apps
# share the site), but not a custom header without this app allowing it
CSRF_HEADER = "X-Requested-With"
CSRF_VALUE = "chores"
SAFE_METHODS = {"GET", "HEAD", "OPTIONS"}
TUNNEL_HEADER = "Cf-Connecting-Ip"
# From outside, Cloudflare Access sends the login it checked (the person's e-mail code) in this header
CLOUDFLARE_HEADER = "Cf-Access-Jwt-Assertion"
ADMIN_ROLE_NAME = "Admin"
# The hub login is in its last week: the page sends the browser once through the hub, which renews it (api.ts)
RENEW_HEADER = "X-Hub-Renew"


def request_token(request: Request) -> tuple[Optional[str], bool]:
    """The hub token of the request, and whether it came as the cookie."""
    scheme, _, value = request.headers.get("Authorization", "").partition(" ")
    if scheme.lower() == "bearer" and value.strip():
        return value.strip(), False
    cookie = request.cookies.get(COOKIE)
    return (cookie, True) if cookie else (None, False)


def request_login(request: Request) -> tuple[Optional[hub.Login], bool]:
    """The request's login, and whether a change needs the header. From outside (Cloudflare sets Cf-Connecting-Ip on
    everything through its tunnel) only Cloudflare Access's login counts: a hub login arriving that way can only be a
    stolen home cookie (family-hub README, "For apps"), and Cloudflare's own cookie comes with every request. At home
    the hub's token; a Cloudflare token there is passed on as one and is no login."""
    outside_ip = request.headers.get(TUNNEL_HEADER)
    if outside_ip is not None:
        assertion = request.headers.get(CLOUDFLARE_HEADER)
        return (hub.Login(assertion, outside_ip=outside_ip) if assertion else None), True
    token, from_cookie = request_token(request)
    return (hub.Login(token) if token else None), from_cookie


def _not_logged_in() -> HTTPException:
    return HTTPException(status.HTTP_401_UNAUTHORIZED, "not_logged_in", headers={"WWW-Authenticate": "Bearer"})


def _active(db: Session, hub_id: int) -> Optional[models.User]:
    return db.query(models.User).filter(models.User.hub_id == hub_id, models.User.is_active.is_(True)).first()


def get_current_user(request: Request, response: Response, db: Session = Depends(get_db)) -> models.User:
    """The person behind the request's login. A plain function: FastAPI runs it in a worker thread (the hub)."""
    login, needs_header = request_login(request)
    outside = TUNNEL_HEADER in request.headers
    if login is None:
        raise _not_logged_in()
    if needs_header and request.method not in SAFE_METHODS and request.headers.get(CSRF_HEADER) != CSRF_VALUE:
        raise HTTPException(status.HTTP_403_FORBIDDEN, "csrf")
    try:
        session = hub.client.session(login)
        person = session.person
        if person is None:
            # Outside, Cloudflare let the address in, but the hub knows no one with it (not confirmed there)
            raise HTTPException(status.HTTP_403_FORBIDDEN, "no_access") if outside else _not_logged_in()
        if not session.access:
            raise HTTPException(status.HTTP_403_FORBIDDEN, "no_access")
        hub_people.refresh(db, login)
        user = _active(db, person.id)
        if user is None:
            # Given access a moment ago: the people kept here are older than that
            hub_people.refresh(db, login, force=True)
            user = _active(db, person.id)
        if user is None:
            # Another request of theirs was refreshing at the same moment: wait for it, then look again (app
            # integration review 2026-11-07)
            hub_people.wait_for_running(hub.TIMEOUT_SECONDS)
            user = _active(db, person.id)
        elif is_admin(user) != (person.role == "PARENT"):
            # The hub's role is newer than the row's (refreshed once a minute)
            hub_people.refresh(db, login, force=True)
            db.refresh(user)
        elif (user.theme, user.color) != (person.theme, person.color):
            forced_key = (person.id, hub.client._key(login))
            # The look or colour picked in the hub a moment ago (light themes design 2026-11-29, person colours
            # 2026-11-29). The kept login can also be older than the people: during an outage the person kept here
            # still answers. Once per person and login look: when the login is the older one, another refresh can't
            # settle it (light themes minors)
            if _forced_for.get(forced_key) != (person.theme, person.color):
                try:
                    if hub_people.refresh(db, login, force=True):
                        _forced_for[forced_key] = (person.theme, person.color)
                    else:
                        # Another refresh was running and may have fetched the people from before the change: wait
                        # for it, and leave this unmarked so the next request can force again
                        hub_people.wait_for_running(hub.TIMEOUT_SECONDS)
                except hub.HubUnavailable:
                    # An outage must not cause a hub call per request
                    _forced_for[forced_key] = (person.theme, person.color)
                db.refresh(user)
        else:
            forced_key = (person.id, hub.client._key(login))
            # Row and login agree: what was forced for an older look must not stand in the way when it changes back
            _forced_for.pop(forced_key, None)
    except hub.HubUnavailable as error:
        logger.warning("The family hub can't be reached (%s)", error)
        raise HTTPException(status.HTTP_503_SERVICE_UNAVAILABLE, "hub_unavailable") from None
    if user is None:
        raise HTTPException(status.HTTP_403_FORBIDDEN, "no_access")
    if session.renew:
        response.headers[RENEW_HEADER] = "1"
    return user


def is_admin(user) -> bool:
    return bool(user.role and user.role.name == ADMIN_ROLE_NAME)


def require_self_or_admin(current_user, user_id: int) -> None:
    if current_user.id != user_id and not is_admin(current_user):
        raise HTTPException(
            status_code=status.HTTP_403_FORBIDDEN,
            detail="Not authorized"
        )


def get_current_admin_user(current_user=Depends(get_current_user)):
    if not is_admin(current_user):
        raise HTTPException(
            status_code=status.HTTP_403_FORBIDDEN,
            detail="Not enough permissions"
        )
    return current_user

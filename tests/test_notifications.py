from backend import crud, models, schemas
from backend.services import notifications, scheduler
from backend.notifications_service import send_email_background
from fastapi import BackgroundTasks


def test_create_notification(db_session, admin_user):
    # Create a notification via CRUD
    notif = notifications.create_notification(
        db_session,
        schemas.NotificationCreate(
            user_id=admin_user.id,
            type="SYSTEM",
            title="Test Notification",
            message="This is a test."
        )
    )
    assert notif.id is not None
    assert notif.user_id == admin_user.id
    assert notif.read is False or notif.read == 0


def test_get_notifications_api(client, admin_user, db_session):
    # Create a notification first
    notifications.create_notification(
        db_session,
        schemas.NotificationCreate(
            user_id=admin_user.id,
            type="SYSTEM",
            title="Test API",
            message="Message"
        )
    )

    # Fetch via API
    response = client.get(f"/notifications/{admin_user.id}")
    assert response.status_code == 200
    data = response.json()
    assert len(data) >= 1
    assert data[0]["title"] == "Test API"


def test_mark_read_api(client, admin_user, db_session):
    # Create notification
    notif = notifications.create_notification(
        db_session,
        schemas.NotificationCreate(
            user_id=admin_user.id,
            type="SYSTEM",
            title="Read Me",
            message="Message"
        )
    )

    # Mark as read
    response = client.post(
        f"/notifications/{notif.id}/read?user_id={admin_user.id}")
    assert response.status_code == 200
    assert response.json()["read"] == 1

    # Verify in DB
    db_session.refresh(notif)
    assert notif.read == 1


def test_mark_all_read_api(client, admin_user, db_session):
    # Create two notifications
    notifications.create_notification(
        db_session,
        schemas.NotificationCreate(
            user_id=admin_user.id,
            type="SYS",
            title="1",
            message="1"
        )
    )
    notifications.create_notification(
        db_session,
        schemas.NotificationCreate(
            user_id=admin_user.id,
            type="SYS",
            title="2",
            message="2"
        )
    )

    # Mark all read
    response = client.post(f"/notifications/read-all?user_id={admin_user.id}")
    assert response.status_code == 200
    assert response.json() is True

    # Verify
    unreads = notifications.get_user_notifications(
        db_session, admin_user.id, unread_only=True)
    assert len(unreads) == 0


def test_notifiable_admins_need_no_email(db_session, admin_user):
    crud.update_user(db_session, admin_user.id, schemas.UserUpdate(notifications_enabled=True))
    assert admin_user.email is None
    admins = notifications.get_notifiable_admins(db_session)
    assert [a.id for a in admins] == [admin_user.id]


def test_notifiable_admins_skip_notifications_off(db_session, admin_user):
    crud.update_user(db_session, admin_user.id, schemas.UserUpdate(notifications_enabled=False))
    assert notifications.get_notifiable_admins(db_session) == []


def _child_with_pending_daily_task(db_session, notifications_enabled):
    role = db_session.query(models.Role).filter(models.Role.name == "Child").first()
    child = models.User(nickname="Kid", role_id=role.id, notifications_enabled=notifications_enabled)
    db_session.add(child)
    db_session.add(models.Task(name="Beds", description="Make the bed", base_points=5,
                               schedule_type="daily", default_due_time="23:59", assigned_role_id=role.id))
    db_session.commit()
    assert scheduler.generate_daily_instances(db_session) == 1
    return child


def test_pending_daily_users_need_no_email(db_session, seeded_db):
    child = _child_with_pending_daily_task(db_session, notifications_enabled=True)
    assert child.email is None
    users = notifications.get_users_with_pending_daily_tasks(db_session)
    assert [u.id for u in users] == [child.id]


def test_pending_daily_users_skip_notifications_off(db_session, seeded_db):
    _child_with_pending_daily_task(db_session, notifications_enabled=False)
    assert notifications.get_users_with_pending_daily_tasks(db_session) == []


def test_send_email_background():
    # Test the BackgroundTasks wrapper queues the function correctly
    bg_tasks = BackgroundTasks()
    send_email_background(bg_tasks, "test@example.com", "Subject", "Body")

    assert len(bg_tasks.tasks) == 1
    task_queued = bg_tasks.tasks[0]
    assert task_queued.func.__name__ == "send_email_sync"
    assert task_queued.args == ("test@example.com", "Subject", "Body")

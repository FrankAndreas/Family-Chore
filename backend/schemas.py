from typing import Optional, List
from pydantic import BaseModel, EmailStr, Field, field_validator, model_validator, ConfigDict
from datetime import datetime, date

# --- System Settings Schemas ---


class SystemSettingsBase(BaseModel):
    key: str
    value: str
    description: Optional[str] = None


class SystemSettings(SystemSettingsBase):
    id: int
    model_config = ConfigDict(from_attributes=True)


class FamilyTheme(BaseModel):
    # The family dashboard's look (light themes design 2026-11-29): one of config.THEMES
    theme: str


class UserLanguageUpdate(BaseModel):
    preferred_language: Optional[str] = Field(
        None, pattern=r'^(en|de)?$', description="Language code: 'en', 'de', or null for default")


# Deprecated: Replaced by multipart/form-dataUploadFile in main.py
# class PhotoUploadRequest(BaseModel):
#     photo_url: str = Field(..., description="URL of the uploaded photo")

# --- Role Schemas ---


class RoleBase(BaseModel):
    name: str
    multiplier_value: float


class RoleCreate(RoleBase):
    pass


class RoleUpdate(BaseModel):
    multiplier_value: float


class Role(RoleBase):
    id: int

    model_config = ConfigDict(from_attributes=True)

# --- User Schemas ---


class PenaltyRequest(BaseModel):
    points: int = Field(..., gt=0,
                        description="Points to deduct (must be positive integer)")
    reason: str = Field(..., min_length=1, max_length=500,
                        description="Reason for penalty")


class UserBase(BaseModel):
    nickname: str
    role_id: int


class UserCreate(UserBase):
    login_pin: str = Field(..., pattern=r'^\d{4}$', description="4-digit PIN")
    email: Optional[EmailStr] = Field(None, description="User's email address")
    notifications_enabled: bool = Field(
        True, description="Whether notifications are enabled")

    @field_validator('login_pin')
    @classmethod
    def validate_pin(cls, v):
        if not v.isdigit() or len(v) != 4:
            raise ValueError('PIN must be exactly 4 digits')
        return v


class UserLogin(BaseModel):
    nickname: str
    login_pin: str


class UserUpdate(BaseModel):
    """Schema for updating user profile settings."""
    nickname: Optional[str] = None
    role_id: Optional[int] = None
    email: Optional[EmailStr] = None
    notifications_enabled: Optional[bool] = None


class UserPasswordReset(BaseModel):
    new_pin: str = Field(..., pattern=r'^\d{4}$', description="New 4-digit PIN")


class UserPublic(UserBase):
    """Safe user representation for any authenticated caller — omits email."""
    id: int
    current_points: int
    lifetime_points: int
    current_goal_reward_id: Optional[int] = None
    preferred_language: Optional[str] = None
    current_streak: int = 0
    # The person's colour from the family hub; None: the page shows the default
    color: Optional[str] = None
    last_task_date: Optional[date] = None
    notifications_enabled: bool = True
    role: Role

    model_config = ConfigDict(from_attributes=True)


class User(UserPublic):
    """Full user representation for the owner or an admin — includes email."""
    email: Optional[str] = None
    # The person's look from the family hub (family-hub-theme); the page shows the default for one it doesn't know
    theme: str = "aurora"

    @field_validator("theme", mode="before")
    @classmethod
    def default_theme(cls, value: Optional[str]) -> str:
        return value or "aurora"


class Token(BaseModel):
    access_token: str
    token_type: str
    user: User
    sse_token: str = ""

# --- Task Schemas ---


class TaskBase(BaseModel):
    name: str = Field(..., min_length=1, max_length=100,
                      description="Task name")
    description: str = Field(..., min_length=1,
                             max_length=500, description="Task description")
    base_points: int = Field(..., gt=0, le=1000,
                             description="Base points (1-1000)")
    assigned_role_id: Optional[int] = None
    schedule_type: str = "daily"
    default_due_time: str = Field(
        ...,
        description="Time in HH:MM format for daily, day name for weekly, or any value for recurring"
    )

    # Recurring task fields
    recurrence_min_days: Optional[int] = Field(
        None, ge=1, le=365, description="Minimum days between completions (recurring only)")
    recurrence_max_days: Optional[int] = Field(
        None, ge=1, le=365, description="Maximum days between completions (recurring only)")
    requires_photo_verification: bool = Field(
        False, description="Whether this task requires photo verification")

    @model_validator(mode='after')
    def validate_schedule_and_time(self):
        """Validate default_due_time and recurrence fields based on schedule_type."""
        if self.schedule_type == "daily":
            # Validate HH:MM format
            try:
                hour, minute = map(int, self.default_due_time.split(':'))
                if not (0 <= hour < 24 and 0 <= minute < 60):
                    raise ValueError(
                        'Hour must be 0-23 and minute must be 0-59')
            except (ValueError, AttributeError):
                raise ValueError(
                    'For daily tasks, default_due_time must be in HH:MM format (00:00-23:59)')
        elif self.schedule_type == "weekly":
            # Validate day of week
            valid_days = ["Monday", "Tuesday", "Wednesday",
                          "Thursday", "Friday", "Saturday", "Sunday"]
            if self.default_due_time not in valid_days:
                raise ValueError(
                    f'For weekly tasks, default_due_time must be a day name: {", ".join(valid_days)}')
        elif self.schedule_type == "recurring":
            # Validate recurrence fields
            if self.recurrence_min_days is None or self.recurrence_max_days is None:
                raise ValueError(
                    'For recurring tasks, both recurrence_min_days and recurrence_max_days must be specified')
            if self.recurrence_min_days > self.recurrence_max_days:
                raise ValueError(
                    'recurrence_min_days must be less than or equal to recurrence_max_days')
        else:
            raise ValueError(
                'schedule_type must be "daily", "weekly", or "recurring"')

        return self


class TaskCreate(TaskBase):
    pass


class TaskUpdate(BaseModel):
    """Schema for updating a task. All fields are optional."""
    name: Optional[str] = Field(None, min_length=1, max_length=100)
    description: Optional[str] = Field(None, min_length=1, max_length=500)
    base_points: Optional[int] = Field(None, gt=0, le=1000)
    assigned_role_id: Optional[int] = None
    schedule_type: Optional[str] = None
    default_due_time: Optional[str] = None
    recurrence_min_days: Optional[int] = Field(None, ge=1, le=365)
    recurrence_max_days: Optional[int] = Field(None, ge=1, le=365)
    requires_photo_verification: Optional[bool] = None

    @model_validator(mode='after')
    def validate_update_fields(self):
        """Validate schedule_type and related fields if they're being updated."""
        # If schedule_type is being updated, validate related fields
        if self.schedule_type:
            if self.schedule_type == "daily":
                if not self.default_due_time:
                    raise ValueError('default_due_time (HH:MM) is required when setting schedule_type to daily')
                try:
                    hour, minute = map(int, self.default_due_time.split(':'))
                    if not (0 <= hour < 24 and 0 <= minute < 60):
                        raise ValueError(
                            'Hour must be 0-23 and minute must be 0-59')
                except (ValueError, AttributeError):
                    raise ValueError(
                        'For daily tasks, default_due_time must be in HH:MM format')
            elif self.schedule_type == "weekly":
                valid_days = ["Monday", "Tuesday", "Wednesday",
                              "Thursday", "Friday", "Saturday", "Sunday"]
                if not self.default_due_time:
                    raise ValueError(
                        f'default_due_time is required when setting schedule_type to weekly: {", ".join(valid_days)}')
                if self.default_due_time not in valid_days:
                    raise ValueError(
                        f'For weekly tasks, default_due_time must be a day name: {", ".join(valid_days)}')
            elif self.schedule_type == "recurring":
                if self.recurrence_min_days and self.recurrence_max_days:
                    if self.recurrence_min_days > self.recurrence_max_days:
                        raise ValueError(
                            'recurrence_min_days must be <= recurrence_max_days')
        return self


class Task(TaskBase):
    id: int

    model_config = ConfigDict(from_attributes=True)

# --- TaskInstance Schemas ---


class TaskInstanceBase(BaseModel):
    task_id: int
    user_id: int
    due_time: datetime  # ISO format
    status: str


class TaskInstance(TaskInstanceBase):
    id: int
    completed_at: Optional[datetime] = None
    completion_photo_url: Optional[str] = None
    task: Optional[Task] = None  # Include task details for Family Dashboard
    # Shown to any logged-in person (the family dashboard): the public part only, never the e-mail address or look
    user: Optional[UserPublic] = None

    model_config = ConfigDict(from_attributes=True)


class TaskReviewRequest(BaseModel):
    is_approved: bool
    reject_reason: Optional[str] = None

# --- Reward Schemas ---


class RewardBase(BaseModel):
    name: str = Field(..., min_length=1, max_length=100,
                      description="Reward name")
    cost_points: int = Field(..., gt=0, le=10000,
                             description="Cost in points (1-10000)")
    description: Optional[str] = Field(None, max_length=500)
    tier_level: int = Field(default=0, ge=0, le=10,
                            description="Tier level (0-10)")


class RewardCreate(RewardBase):
    pass


class RewardUpdate(BaseModel):
    """Schema for updating a reward. All fields are optional."""
    name: Optional[str] = Field(None, min_length=1, max_length=100)
    cost_points: Optional[int] = Field(None, gt=0, le=10000)
    description: Optional[str] = Field(None, max_length=500)
    tier_level: Optional[int] = Field(None, ge=0, le=10)


class Reward(RewardBase):
    id: int

    model_config = ConfigDict(from_attributes=True)


class RedemptionResponse(BaseModel):
    """Response from reward redemption endpoint."""
    success: bool
    transaction_id: Optional[int] = None
    reward_name: Optional[str] = None
    points_spent: Optional[int] = None
    remaining_points: Optional[int] = None
    error: Optional[str] = None


class SplitContribution(BaseModel):
    """A single user's contribution to a split redemption."""
    user_id: int
    points: int = Field(..., ge=0,
                        description="Points this user contributes (0 or more)")


class SplitRedemptionRequest(BaseModel):
    """Request to redeem a reward with contributions from multiple users."""
    contributions: list[SplitContribution] = Field(..., min_length=1)


class SplitTransactionDetail(BaseModel):
    """Details of a single transaction within a split redemption."""
    user_id: int
    user_name: Optional[str] = None
    points: int
    transaction_id: Optional[int] = None


class SplitRedemptionResponse(BaseModel):
    """Response from split redemption endpoint."""
    success: bool
    reward_name: Optional[str] = None
    total_points: Optional[int] = None
    # List of {user_id, user_name, points, transaction_id}
    transactions: Optional[list[SplitTransactionDetail]] = None
    error: Optional[str] = None


# --- Penalty Response ---


class PenaltyResponse(BaseModel):
    """Response from user penalty endpoint."""
    success: bool
    transaction_id: int
    points_deducted: int
    remaining_points: int


# --- System / Import Response DTOs ---


class TaskImportResponse(BaseModel):
    """Response from bulk task import endpoint."""
    success: bool
    created: List[str]
    skipped: List[str]
    errors: List[str]
    summary: str


class DailyResetResponse(BaseModel):
    """Response from daily reset endpoint."""
    message: str


# --- Role Users Response ---


class RoleUserInfo(BaseModel):
    """Minimal user info for role membership listing."""
    id: int
    nickname: str


class RoleUsersResponse(BaseModel):
    """Response from GET /roles/{id}/users."""
    count: int
    users: List[RoleUserInfo]


# --- Analytics Distribution ---


class PointsDistributionEntry(BaseModel):
    """Single entry in the points distribution chart."""
    name: str
    value: int
    role: str


# --- Transaction Schemas ---


class TransactionBase(BaseModel):
    user_id: int
    type: str  # 'EARN', 'REDEEM', or 'PENALTY'
    base_points_value: int
    multiplier_used: float
    awarded_points: int
    description: Optional[str] = None
    reference_instance_id: Optional[int] = None
    timestamp: datetime


class Transaction(TransactionBase):
    id: int
    # We might want to include nested objects for display, but for now let's keep it simple
    # or use separate schemas if needed for detailed history views.
    # For now, let's include the user nickname if possible via a validator or separate field,
    # but strictly speaking the model has a relationship.
    # Let's stick to the base fields first.

    model_config = ConfigDict(from_attributes=True)


# --- Task Import/Export Schemas ---


class TaskImportItem(BaseModel):
    """Single task in import format - uses role name instead of ID for readability."""
    name: str = Field(..., min_length=1, max_length=100,
                      description="Task name")
    description: str = Field(..., min_length=1,
                             max_length=500, description="Task description")
    base_points: int = Field(..., gt=0, le=1000,
                             description="Base points (1-1000)")
    assigned_role: Optional[str] = Field(
        None, description="Role name (e.g., 'Child', 'Teenager')")
    schedule_type: str = Field(
        "daily", description="Schedule type: daily, weekly, or recurring")
    default_due_time: str = Field(
        ...,
        description="Time in HH:MM format for daily, day name for weekly, or any value for recurring"
    )
    recurrence_min_days: Optional[int] = Field(None, ge=1, le=365)
    recurrence_max_days: Optional[int] = Field(None, ge=1, le=365)
    requires_photo_verification: bool = False

    @model_validator(mode='after')
    def validate_schedule_and_time(self):
        """Validate default_due_time and recurrence fields based on schedule_type."""
        # Normalize localized schedule types
        if self.schedule_type.lower() == "täglich":
            self.schedule_type = "daily"
        elif self.schedule_type.lower() == "wöchentlich":
            self.schedule_type = "weekly"

        if self.schedule_type == "daily":
            try:
                parts = self.default_due_time.split(':')
                if len(parts) != 2:
                    raise ValueError
                hour, minute = map(int, parts)
            except (ValueError, AttributeError):
                raise ValueError(
                    'For daily tasks, default_due_time must be in HH:MM format')

            if not (0 <= hour < 24 and 0 <= minute < 60):
                raise ValueError('Hour must be 0-23 and minute must be 0-59')
        elif self.schedule_type == "weekly":
            # Check if it's a valid day name
            valid_days = ["Monday", "Tuesday", "Wednesday",
                          "Thursday", "Friday", "Saturday", "Sunday"]
            if self.default_due_time in valid_days:
                return self

            # Check if it looks like a time (HH:MM) - if so, convert to recurring (weekly = 7 days)
            try:
                hour, minute = map(int, self.default_due_time.split(':'))
                if 0 <= hour < 24 and 0 <= minute < 60:
                    # It's a valid time, but schedule is weekly.
                    # Convert to recurring task with 7 days interval
                    self.schedule_type = "recurring"
                    self.recurrence_min_days = 7
                    self.recurrence_max_days = 7
                    # default_due_time remains HH:MM which is valid for recurring tasks?
                    # Actually, recurring tasks usually don't have a specific due time in the same way,
                    # but let's check TaskBase. It has default_due_time.
                    # Wait, for recurring tasks, 'default_due_time' interpretation depends on implementation.
                    # If we look at TaskBase, it says: "any value for recurring".
                    # So keeping HH:MM is fine.
                    return self
            except (ValueError, AttributeError):
                pass

            raise ValueError(
                'For weekly tasks, default_due_time must be a day name (e.g. Monday)')
        elif self.schedule_type == "recurring":
            if self.recurrence_min_days is None or self.recurrence_max_days is None:
                raise ValueError(
                    'For recurring tasks, both recurrence_min_days and recurrence_max_days required')
            if self.recurrence_min_days > self.recurrence_max_days:
                raise ValueError(
                    'recurrence_min_days must be <= recurrence_max_days')
        else:
            raise ValueError(
                'schedule_type must be "daily", "weekly", or "recurring"')
        return self


class TasksImport(BaseModel):
    """Import payload for bulk task creation."""
    tasks: List[TaskImportItem]
    skip_duplicates: bool = Field(
        False, description="Skip tasks with names that already exist")


class TaskExportItem(BaseModel):
    """Single task in export format - uses role name for readability."""
    name: str
    description: str
    base_points: int
    assigned_role: Optional[str] = None
    schedule_type: str
    default_due_time: str
    recurrence_min_days: Optional[int] = None
    recurrence_max_days: Optional[int] = None
    requires_photo_verification: bool = False


class TasksExport(BaseModel):
    """Export payload containing all tasks."""
    version: str = "1.0"
    exported_at: str
    tasks: List[TaskExportItem]


# --- Notification Schemas ---


class NotificationBase(BaseModel):
    type: str  # 'TASK_ASSIGNED', 'TASK_COMPLETED', 'REWARD_REDEEMED', 'SYSTEM'
    title: str
    message: str
    data: Optional[str] = None  # JSON string


class NotificationCreate(NotificationBase):
    user_id: int


class Notification(NotificationBase):
    id: int
    user_id: int
    read: bool = False
    created_at: datetime

    model_config = ConfigDict(from_attributes=True)


# --- Push Subscription Schemas ---


class PushSubscriptionBase(BaseModel):
    endpoint: str = Field(..., description="The endpoint URL of the push service")
    p256dh: str = Field(..., description="The P-256 elliptic curve Diffie-Hellman public key")
    auth: str = Field(..., description="The authentication secret")


class PushSubscriptionCreate(PushSubscriptionBase):
    pass


class PushSubscription(PushSubscriptionBase):
    id: int
    user_id: int
    created_at: datetime

    model_config = ConfigDict(from_attributes=True)


# --- Analytics Schemas ---


class HeatmapDay(BaseModel):
    """A single day's task completion count for a user."""
    date: str
    count: int


class UserHeatmap(BaseModel):
    """Heatmap data for a single user."""
    user_id: int
    nickname: str
    days: List[HeatmapDay]


class HeatmapResponse(BaseModel):
    """Response containing heatmap data for all users."""
    users: List[UserHeatmap]


class StreakInfo(BaseModel):
    """Current streak information for a user."""
    nickname: str
    current_streak: int


class TopPerformer(BaseModel):
    """The user who completed the most tasks this week."""
    nickname: str
    count: int


class AnalyticsSummary(BaseModel):
    """Aggregated summary statistics for the analytics dashboard."""
    week_total_tasks: int
    top_performer: Optional[TopPerformer] = None
    streaks: List[StreakInfo]


class HeatmapTaskDetail(BaseModel):
    """A single completed task in a heatmap drill-down."""
    task_name: str
    base_points: int
    completed_at: str  # ISO timestamp


class HeatmapDayDetails(BaseModel):
    """Detailed tasks for a specific user + date combination."""
    user_id: int
    nickname: str
    date: str
    tasks: List[HeatmapTaskDetail]

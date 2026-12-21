# ChoreSpec MVP - Complete Setup Guide

## 🎉 Current Status: FUNCTIONAL

### ✅ What's Working

#### Backend (Go + SQLite)
- **Database**: Fully initialized with all tables
- **Seeded Data**: 4 roles (Admin, Contributor, Teenager, Child); the people come from the family hub
- **API Endpoints**: All MVP endpoints implemented and tested

#### Frontend (React + Vite + TypeScript)
- **Login**: through the family hub (FrankAndreas/family-hub); one family login for every app
- **Premium Design**: Glassmorphism, gradients, animations
- **API Integration**: Connected to backend

---

## 🚀 How to Run

### Backend Server
The backend is Go (`backend/`). Nothing is installed on the host: `scripts/go-dev.sh` runs Go in a Docker image
(built from `backend/dev.Dockerfile` on first use, with the libvips the photos need).
```bash
cd /home/andreas/work/family-chore
GO_DEV_ARGS="--network host -e HUB_URL=http://localhost:8086" scripts/go-dev.sh go run ./cmd/backend serve --port 8000
scripts/go-dev.sh go test ./...          # the tests
scripts/go-dev.sh sqlc generate          # after changing a query in backend/internal/db/queries
```
The development database is `backend/sql_app.db` (`DATABASE_URL`, default `sqlite:///./sql_app.db`).

### Frontend Server
```bash
cd /home/andreas/work/family-chore/frontend
npm run dev
```
**Status**: ✅ Currently running on http://localhost:5173

### Browser tests
```bash
cd e2e && npm install && npx playwright install chromium
npm test
```
Playwright starts its own family hub (from its Docker image, `HUB_IMAGE`, default `ghcr.io/frankandreas/family-hub/backend:latest`, `docker pull` it for a newer hub; Admin PIN 1111),
the backend on a fresh database and the frontend, on ports of their own (8170, 8160, 3150), and runs axe on every
page for a parent and a child, on a tablet and a phone (`e2e/tests/accessibility.spec.ts`).

---

## 🔑 Logging in

The family logs in at the family hub (FrankAndreas/family-hub); this app has no PINs of its own. The
backend asks the hub (`HUB_URL`, default `http://localhost:8086`) who is logged in and whether they may
use the app (app key `chores`). Parents in the hub are Admin here; a parent picks each child's game role
here. See README_DOCKER.md, "Logging in: the family hub".
Asking the hub, and the tests' fake hub, come from family-hub's Go module (`github.com/frankandreas/family-hub/go`, its
version in `backend/go.mod`). A login in its last week is renewed by one
trip through the hub (the backend's `X-Hub-Renew`, at most once a day).

---

## 📡 API Endpoints (All Functional)

### User Management
- `GET /users/me` - Who is logged in (the family hub's login)
- `GET /users/` - List users (the people the hub lists for the app)
- `GET /users/removed` - People the hub no longer lists (Admin)
- `GET /hub` - Where to log in and out

### Role Management
- `GET /roles/` - List roles
- `PUT /roles/{role_id}` - Update multiplier

### Task Management
- `POST /tasks/` - Create task
- `GET /tasks/` - List tasks
- `POST /daily-reset/` - Generate daily instances
- `GET /tasks/daily/{user_id}` - Get user's tasks
- `POST /tasks/{instance_id}/complete` - Complete task

### Rewards
- `POST /rewards/` - Create reward
- `GET /rewards/` - List rewards
- `POST /users/{user_id}/goal` - Set goal

**Interactive API Docs**: http://localhost:8000/docs

---

## ✅ Verified Functionality

### Implemented Features:
1. ✅ User Management (create users, role assignment)
2. ✅ Role Multiplier Configuration
3. ✅ **Task Creation with 3 Schedule Types:**
   - **Daily**: Tasks that appear every day (e.g., "Make Bed")
   - **Weekly**: Tasks that appear on specific weekdays (e.g., "Mow Lawn" on Saturdays)
   - **Recurring**: Tasks with cooldown periods (e.g., "Vacuum" every 3-5 days)
4. ✅ Daily Task Instance Generation
5. ✅ Task Completion with Point Calculation
6. ✅ Personal Goal Tracking
7. ✅ **Comprehensive Test Coverage**: 41/41 tests passing (80% code coverage)

### Test Sequence Completed:
1. ✅ Created task "Wash Dishes" (10 points, Admin role, daily at 20:00)
2. ✅ Triggered daily reset → 1 instance created
3. ✅ Retrieved user's daily tasks
4. ✅ Completed task → Points calculated (10 × 1.0 = 10)
5. ✅ User points updated (current: 10, lifetime: 10)
6. ✅ Created reward "Ice Cream" (50 points)
7. ✅ Set user goal to Ice Cream
8. ✅ Updated Teenager role multiplier to 1.5
9. ✅ **Recurring Tasks**: Created and tested cooldown behavior

---

## 🎨 Frontend Features

### Fully Implemented:
- ✅ Login page with premium design
- ✅ User authentication
- ✅ **DashboardLayout** with glassmorphism sidebar
- ✅ **Admin Dashboard** with statistics
- ✅ **User Management** page (create users, view roles)
- ✅ **Task Management** page (create daily/weekly/recurring tasks)
- ✅ **Role Management** page (update multipliers)
- ✅ **User Dashboard** (view and complete daily tasks)
- ✅ Responsive layout
- ✅ Smooth animations and transitions

### In Progress:
- 🚧 Reward Hub UI polish
- 🚧 Weekly compliance reporting charts
- 🚧 Task editing capabilities


---

## 📁 Project Structure

```
/home/andreas/work/family-chore/
├── backend/              # Go: Huma API, sqlc queries on SQLite
│   ├── cmd/backend/      # serve, healthcheck, backup, restore, generate-keys
│   └── internal/         # one package per area (tasks, rewards, people, jobs, ...)
├── frontend/
│   ├── src/
│   │   ├── App.tsx       # Main component
│   │   ├── api.ts        # API client
│   │   ├── types.ts      # TypeScript types
│   │   ├── index.css     # Design system
│   │   └── components/
│   │       └── Login.tsx # Login component
│   └── package.json
└── docs/
    ├── master-spec.md            # 🟢 System Truth (Latest)
    ├── product-requirements.md   # 🔵 Original user stories
    ├── guides/                   # 📖 Feature walkthroughs
    ├── reports/                  # 📊 Testing & QA reports
    └── archive/                  # 📦 Legacy/Archive
```

---

## 🔄 Next Steps

### Phase 4: Complete Frontend UI
1. **Admin Dashboard**
   - User management (create users, assign roles)
   - Task creation form
   - Role multiplier editor
   - Weekly compliance report

2. **User Dashboard**
   - Daily task list (interactive cards)
   - Complete task button
   - Real-time point updates
   - Task status indicators

3. **Reward Hub**
   - Reward catalog grid
   - "Set as Goal" functionality
   - Progress bar to goal
   - "READY TO REDEEM!" indicator

### Phase 5: Polish
- Add loading states
- Error handling improvements
- Toast notifications
- Mobile optimization

### Phase 6: Deployment
- Create Dockerfile
- Docker Compose setup
- Environment configuration
- Deployment to Synology NAS

---

## 🧪 Manual Testing Commands

```bash
# Create a new user
curl -X POST http://localhost:8000/users/ \
  -H "Content-Type: application/json" \
  -d '{"nickname": "TestUser", "login_pin": "5678", "role_id": 3}'

# Create a task
curl -X POST http://localhost:8000/tasks/ \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Clean Room",
    "description": "Tidy up bedroom",
    "base_points": 15,
    "assigned_role_id": 3,
    "schedule_type": "daily",
    "default_due_time": "18:00"
  }'

# Create a weekly task (appears on Saturdays)
curl -X POST http://localhost:8000/tasks/ \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Mow Lawn",
    "description": "Cut grass in backyard",
    "base_points": 25,
    "assigned_role_id": 2,
    "schedule_type": "weekly",
    "default_due_time": "Saturday"
  }'

# Create a recurring task with cooldown (every 3-5 days)
curl -X POST http://localhost:8000/tasks/ \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Vacuum House",
    "description": "Vacuum all rooms",
    "base_points": 20,
    "assigned_role_id": null,
    "schedule_type": "recurring",
    "default_due_time": "recurring",
    "recurrence_min_days": 3,
    "recurrence_max_days": 5
  }'

# Trigger daily reset
curl -X POST http://localhost:8000/daily-reset/

# Get user's tasks
curl http://localhost:8000/tasks/daily/1

# Complete a task
curl -X POST http://localhost:8000/tasks/1/complete
```

---

## 🎯 MVP Acceptance Criteria Status

### Story 1: System Initialization ✅
- AC 1.1-1.5: All passed

### Story 2: Role Multiplier Configuration ✅
- AC 2.1-2.5: All passed

### Story 3: Basic Task Creation ✅
- AC 3.1-3.5: All passed

### Story 4: Fairness & Compliance Report 🚧
- Backend ready, UI pending

### Story 5: Personal Goal Tracking ✅
- Backend complete, UI in progress

---

## 📝 Notes

- **Node.js Version**: 22 (required by Vite 8 / Vitest 5)
- **Go Version**: 1.27, in Docker (`scripts/go-dev.sh`); the backend was Python (FastAPI) until December 2026
- **Database**: SQLite (file-based, zero-config)
- **CORS**: May need to enable for production
- **Security**: PINs are stored as bcrypt hashes; legacy plaintext PINs are upgraded on next login

---

**Last Updated**: 2025-11-27 07:02 CET
**Status**: Backend complete, Frontend foundation ready

---

## Pre-commit checks

`.githooks/pre-commit` runs the fast checks CI runs (lint, types) for the parts a commit touches. `npm install` in the repo root enables it; or once per clone: `git config core.hooksPath .githooks`. Skip once with `git commit --no-verify`.

## License

Released under the [MIT License](LICENSE).

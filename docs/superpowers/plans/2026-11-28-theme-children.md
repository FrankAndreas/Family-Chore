# Themes, step 7 part 5 of 5: family-chore child pages, shared classes, preflight – Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** No component uses the app's old CSS classes any more: the child dashboard, the reward hub, Settings, the
language switcher, the family dashboard's tabs and the remaining shared classes (`.btn*`, `.empty-state`, `.data-table`,
`.filters-bar`, `.badge*`, `.tab-btn`, `.page-*`, `.section`, …) move to Tailwind with the theme's roles.
`UserDashboard.css`, `RewardHub.css` and `SharedDashboard.css` are deleted, index.css keeps only the imports, the
theme-derived variables still needed and keyframes; Tailwind's preflight comes in; `check-colors` runs in `lint`.

**Architecture:** As parts 2–4 (`src/ui.ts` constants, roles, no two utilities for one property). Shared look becomes
`ui.ts` constants (`BUTTON*`, `EMPTY`, `TABLE*`, `FILTER*`, `BADGE*`, `TAB*`, `PAGE*`, `SECTION*`). With preflight,
headings, lists, buttons and fields lose the browser's defaults: every heading gets an explicit size, buttons need no
`bg-transparent border-0` any more (kept where harmless).

**Spec:** `family-hub/docs/superpowers/specs/2026-11-28-themes-design.md`.

## Global Constraints

- Small shade shifts are fine and fewer shades on purpose; before/after screenshots of every page (desktop and phone).
- Solid state fills with text on them use `text-page`.
- The guard test (`src/themeColors.test.ts`) grows per task; Task 5 replaces it with `check-colors` in `lint` for all of
  `src/`.
- The whole e2e suite, incl. axe on every page, passes after each task.

## Review Focus

1. A child's day: tasks list, mark complete (with and without a photo), history tab with filters and load-more; the
   reward hub: tiers, locked/affordable cards, set goal, redeem, the split question, a parent creating/editing a reward.
2. After preflight: no heading, list, button or field elsewhere in the app (admin pages, family dashboard, dialogs,
   layout) changes size or loses its look unintentionally — compare every page's screenshots.
3. The family dashboard (no login) tabs, claim and split dialogs still look as in part 3.
4. Leftovers from earlier parts: badge sizes on the child page, focus after a confirm removes its opener, destructive
   triggers, Settings' form groups, stale `!` in TaskForm, check-colors run detection.
5. No test finds elements by deleted classes.

### Task 1: Shared classes into ui.ts; the family dashboard and admin leftovers use them
RED: guard list + the family-dashboard files and AdminDashboard/RoleManagement/TaskManagement; static test that
`index.css` no longer defines `.btn`, `.empty-state`, `.data-table`, `.filters-bar`, `.badge`, `.tab-btn` (fails).
Move FamilyDashboard + tabs + Claim/Split modals, DashboardLayout's and NoAccess/NotFound's buttons and frames, the
admin filter/table/badge/empty-state uses to constants; delete those rules from index.css. e2e: badge on the child
page keeps `text-lg` (part 4 minor).

### Task 2: UserDashboard and PhotoDropzone
Guard (RED); e2e: mark a task complete as a child, history tab loads more. Delete `UserDashboard.css`.

### Task 3: RewardHub and its components
Guard (RED; RewardHub.tsx has `#ffd700`); e2e: a parent creates a reward, a child sees it locked/affordable and sets it
as goal. Delete `RewardHub.css`.

### Task 4: Settings and LanguageSwitcher
Guard (RED); rewrite the spacing e2e that looked for `.mt-4.pt-4`. Delete `SharedDashboard.css`.

### Task 5: Preflight, index.css clean-up, lint
Static test: index.css imports `tailwindcss` (with preflight) and defines no class selectors (RED). Full `@import
"tailwindcss"`; drop the no-preflight workarounds and stale `!`; check-colors via realpath and into `lint`; the guard
test goes. Full e2e + screenshots of every page compared to before.

Each task: before screenshots → RED → rewrite → lint, vitest, build, whole e2e → after screenshots, compare → commit.

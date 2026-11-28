# Themes, step 7 part 4 of 5: family-chore admin pages – Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The admin pages (`AdminDashboard`, `UserManagement`, `TaskManagement` with its cards, `RoleManagement`,
`AnalyticsDashboard`) and `ImportTasksModal` move to Tailwind with the theme's roles; `Dashboard.css` and
`AnalyticsDashboard.css` are deleted; no admin file has a palette colour, hex or rgba left.

**Architecture:** As parts 2–3 (`src/ui.ts`, roles, no class conflicts, buttons with explicit `bg-transparent`/`border-0`
until preflight). The pages are lazy chunks: a chunk's CSS only exists once that page was opened. Rules of
`Dashboard.css` that non-admin code uses (`filters-bar`, `filter-select`, `filter-input`, `badge`, `badge-success`,
`badge-warning`: the family dashboard's history and the child dashboard) move to index.css's "still used by pages"
section with theme variables first — today those are unstyled unless an admin page was opened before. The pages' own
dialogs move onto the shared `Modal` (role, focus, Escape). Charts read axis/grid/tooltip colours from the theme as in
the budget app (`chartColors.ts`); series colours are data in that `.ts` file. `SharedDashboard.css` stays for the
child pages and Settings (part 5); the admin pages stop importing it.

**Spec:** `family-hub/docs/superpowers/specs/2026-11-28-themes-design.md`.

## Global Constraints

- Small shade shifts are fine and fewer shades on purpose; before/after screenshots of each admin page (desktop and
  phone) go into the PR.
- Solid state fills with text on them use `text-page` (Aurora state colours are light).
- A guard test (`src/themeColors.test.ts`) runs `problems()` from `scripts/check-colors.mjs` over the files each task
  has cleaned; each task adds its files first (RED), then cleans them.
- The whole e2e suite, incl. `accessibility.spec.ts` (axe on every admin page), passes after each task.

## Review Focus

1. A child or the family dashboard opened directly (no admin page before) shows the history filters and badges styled.
2. Every admin dialog (reject, deduct points, edit user, delete user, delete role, import) is readable on the theme's
   page colour — the delete-user dialog had dark text (`#1a1a2e`, `#333`) — closes with Escape and returns focus.
3. Destructive buttons look destructive (delete user's red was hidden under `.btn-primary`'s gradient).
4. Charts follow the theme at render time: axis, grid, tooltip and legend text readable; series stay distinguishable.
5. The task form keeps its grid layout on the admin page once `Dashboard.css` is gone (its layout came from there).

### Task 1: Shared rules to index.css
RED: e2e — the child dashboard opened directly, its history filter select has the field border (`--fh-line-strong`).
Move the six rules with roles; badges: `success`/`warning` tints with their role text.

### Task 2: AdminDashboard
Guard list + this file (RED). Stat cards, sections, leaderboard, review queue, activity log (filters keep the shared
classes), pagination in Tailwind; reject dialog onto `Modal`. Drop the CSS imports.

### Task 3: UserManagement
Guard list (RED); e2e — "Deduct Points" opens a `role=dialog` that passes axe and closes with Escape (RED: no role).
Cards and the three dialogs on `Modal`; delete button `bg-danger text-page`; warning box in `danger` tints.

### Task 4: TaskManagement, its cards, TaskForm layout, ImportTasksModal
Guard list (RED). Schedule colours become roles (daily `accent`, weekly `accent-3`, recurring `success`, other `muted`);
role-group headings `success` / `accent-3`; TaskForm gets its own grid classes (3 / 2 / 1 columns as before);
ImportTasksModal loses its `<style>` block. e2e: the add-task form has more than one column on desktop.

### Task 5: RoleManagement
Guard list (RED). Cards, add form, multiplier editor; delete-role dialog's select as `FIELD`, chips `accent-3/20`,
delete button `bg-danger text-page`.

### Task 6: AnalyticsDashboard
Guard list (RED). `src/chartColors.ts` (`SERIES`, `chartTheme()` as the budget app's); tooltip and legend from the
theme; heatmap loading grid with `SHIMMER`. Delete `AnalyticsDashboard.css`.

### Task 7: Clean-up
Delete `Dashboard.css`; remove `modal-overlay`/`modal-content`/`modal-actions` from index.css if nothing uses them;
static test: no `.tsx` imports `Dashboard.css`/`AnalyticsDashboard.css`; whole suite; after screenshots.

Each task: before screenshots → RED → rewrite → lint, vitest, build, whole e2e → after screenshots, compare → commit.

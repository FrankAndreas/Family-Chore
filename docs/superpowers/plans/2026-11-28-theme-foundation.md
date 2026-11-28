# Themes, step 7 part 1 of 5: family-chore foundation – Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** family-chore gets the person's theme from the hub, Tailwind v4 and `family-hub-theme`, and takes the family
look (Aurora) at once by pointing its own colour variables at the theme's — before its ~600 CSS rules move to
Tailwind in parts 2–5 (layout and shared components; family dashboard; admin pages; child pages).

**Architecture:** As the other apps' first tasks. Two differences: (1) Tailwind is imported **without its preflight**
(`tailwindcss/theme.css` + `tailwindcss/utilities.css` in their layers) until part 5, so the old CSS keeps its
look while parts of it move; (2) the old `:root` variables (`--bg-dark`, `--text-primary`, `--primary-gradient`,
...) become aliases of the theme's `--fh-*` values, so every old rule follows the theme.

**Tech Stack:** FastAPI, SQLAlchemy, Alembic, pytest; React 19, Vite 8, Tailwind v4, vitest, Playwright.

**Spec:** `family-hub/docs/superpowers/specs/2026-11-28-themes-design.md` ("family-chore (46 components, ~2400 lines of
CSS)": it is ~4000 lines in 19 files, hence five PRs, the author's call).

## Global Constraints

- Package `theme-v1.0.0` release URL; client `family-hub-client` at `7a9848864c6fad37f791f8ed0f3d4521c4276936` (1.2.0).
- No new palette colours or hex in `.tsx`; `check-colors` joins `lint` only in part 5 (today ~70 hex/rgba in `.tsx`).
- The family dashboard (`/family-dashboard`) has no login: it shows the default theme (a family theme for it, as the
  planner's wall, is a question for the second-theme step).
- Lessons from the other apps (polled checks, no tests by colour classes, no class conflicts, theme-init never cached
  long — this app's nginx has no such rule; checked).

## Review Focus

1. Hub sends no or an unknown theme → `aurora`.
2. Nothing in the old CSS still uses the old dark palette directly (`#0f0f23`, white text rgba) where a variable exists.
3. The existing axe suite (parent and child pages, tablet and phone) passes with the new colours.
4. Without preflight, no Tailwind utility is missing (utilities layer present, `@source` sees `src`).
5. The family dashboard without a login shows Aurora and doesn't keep a person's theme.

---

### Task 1: The person's theme in `/users/me`

**Files:** `backend/requirements.txt` (client pin); `backend/models.py` (`User.theme` `String(20)` nullable);
Alembic migration `b2c3d4e5f6a7_user_theme.py` (down: `a1b2c3d4e5f6`); `backend/hub_people.py:134`
(`row.theme = person.theme`); `backend/schemas.py` (`User.theme: str`, None → `"aurora"`). Test:
`tests/unit/test_hub_login.py` (theme follows the hub with `set_theme`).

- [ ] **Step 1: Write the failing test.** **Step 2: Run** `pytest tests -q` → FAIL. **Step 3: Implement.**
- [ ] **Step 4: Run** `pytest tests -q` → PASS. **Step 5: Commit** `feat(theme): the person's theme from the hub in /users/me`

### Task 2: Tailwind, the package, and the old variables on the theme

**Files:** `frontend/package.json` (`tailwindcss`, `@tailwindcss/vite`, the package; `theme:copy`, `predev`,
`prebuild`; `check-colors` script, not yet in `lint`), `frontend/vite.config.ts` (plugin), `frontend/index.html`
(`/theme-init.js` first), `frontend/scripts/check-colors.mjs`, `frontend/.gitignore`, `frontend/src/index.css`
(top: `@layer theme, base, components, utilities; @import "tailwindcss/theme.css" layer(theme); @import
"tailwindcss/utilities.css" layer(utilities); @import "family-hub-theme/theme.css"; @source not "../scripts";`; the
`:root` colours as aliases: `--bg-dark: var(--fh-page)`, `--bg-card: var(--fh-surface)`, `--bg-card-hover:
var(--fh-hover)`, `--text-primary: var(--fh-ink)`, `--text-secondary`/`--text-muted: var(--fh-muted)`,
`--border-color: var(--fh-line)`, `--field-border: var(--fh-line-strong)`, `--primary-color: var(--fh-accent-3)`,
`--primary-strong: var(--fh-button-from)`, `--primary-gradient: linear-gradient(135deg, var(--fh-button-from),
var(--fh-button-to))`, the decorative gradients on accent pairs; the app's own `body` background and font rules
dropped for the package's); `frontend/src/App.tsx` (`applyTheme(me.theme)` where `/users/me` is applied and in
`refreshUser`; `applyTheme(null)` for no_access/away and on logout; nothing on `/family-dashboard` beyond the
default); `frontend/src/types.ts` (`User.theme`); e2e config (`npm run theme:copy &&` before vite).
Test: `e2e/tests/theme.spec.ts` (theme-init served; data-theme and storage after a parent's login; the family
dashboard without login shows `aurora`).

- [ ] **Step 1: Write the failing test; before screenshots** (throwaway spec: parent admin, users, tasks, analytics,
  family dashboard tabs, child dashboard, rewards, settings; tablet and phone).
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.**
- [ ] **Step 4: Run** lint, unit tests, build, whole e2e (incl. axe) → PASS; after screenshots, compare by eye.
- [ ] **Step 5: Commit** `feat(theme): Tailwind, the family look, and the old colours on the theme`

## Left for parts 2–5 (final review of part 1)

Old palette still written directly in the CSS (move to roles where each file is rewritten):
- `#0f0f23` / `rgba(15,15,35,…)`: RewardHub.css:403 (`option`), DashboardLayout.css:347 (mobile drawer).
- Old primary `rgba(102,126,234,…)` (focus rings, shadows → accent-3): index.css, DashboardLayout.css, Dashboard.css,
  FamilyDashboard.css.
- Light text literals (`#f0f0f0` …) → ink: RewardHub.css (12), NotificationCenter.css (2), LoadingSpinner.css (1).
- `color: white` (page text → ink; on buttons → on-accent): FamilyDashboard.css, RewardHub.css, Heatmap.css, index.css,
  DashboardLayout.css, Dashboard.css, NotificationCenter.css, UserDashboard.css, LoadingSpinner.css.
- `rgba(255,255,255,…)` backgrounds (→ surface/hover) and borders (→ line) in 12 files; LanguageSwitcher.tsx:62 inline.
- Variables used but never defined (resolve to nothing): `--bg-gradient`, `--card-bg`, `--glass-border`
  (FamilyDashboard.css), `--bg-hover`, `--bg-secondary` (UserDashboard.css, ErrorBoundary.css), `--border-radius-md`
  (DashboardLayout.css), `--color-primary`, `--color-text`, `--color-text-secondary` (NotificationCenter.css — Tailwind's
  `--color-*` namespace), `--error`, `--primary` (TaskForm.css).
- Contrast outside axe's reach: `.dashboard-toast` and FamilyDashboard `.btn-success` (white on a light green gradient,
  ~1.6:1); Modal.css's 95 % white panel with light inherited text; heatmap empty cells below 3:1.
- Same-named classes the app defines over the package/Tailwind (`.glass-card`, `.btn-primary`, `.text-muted`, `.grid`,
  `.container`, `.sr-only`, `.mt-sm` …): removed as their files are rewritten; buttons/inputs inherit the font only with
  preflight (part 5) — until then `button, input, select` keep the browser's font.
- The e2e spacing check (`theme.spec.ts`) finds `.mt-4.pt-4` on Settings: rewrite it when Settings moves.

# Light themes, step 3: family-chore – Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** family-chore shows Aurora, Light and Pastel: each person's own look, and on the family dashboard a family
theme a parent picks in Settings; the deferred theme issues of the migration are fixed.

**Architecture:** `family-hub-theme` 1.1.0 brings the themes. A new `config.THEMES` in the backend (kept equal to the
package's list by a test run where the frontend packages are installed) validates the family dashboard theme, stored
as the `SystemSettings` row `family_dashboard_theme` (the pattern of `default_language`). The family dashboard reads
it on load and with its data refreshes. `/api/me`'s theme is current like the planner's (a theme-only mismatch
refreshes the people list, but never turns a hub outage into a 503). The frontend resets the theme only on 401 or
no access.

**Tech Stack:** React 19 + Vite + Tailwind v4, FastAPI, pytest, vitest, Playwright + axe.

**Spec:** `family-hub/docs/superpowers/specs/2026-11-29-light-themes-design.md`.

## Global Constraints

- Package URL `https://github.com/FrankAndreas/family-hub/releases/download/theme-v1.1.0/family-hub-theme-1.1.0.tgz`.
- Theme ids `aurora`, `light`, `pastel`; names de Aurora/Hell/Pastell, en Aurora/Light/Pastel.
- Fields: `focus:ring-2 focus:ring-accent` as in the hub (a colour-only border change is hard to see on white).
- Text on solid fills `text-page`; no translucent fill under `text-page`.
- WCAG AA; axe in every theme. Public repo: invented names. Conventional PR title; the user merges.

## Review Focus

1. The family dashboard on the kitchen tablet: a parent changes the family theme; the dashboard follows without a
   reload, and an open claim or split dialog is not disturbed — Task 2 e2e.
2. The family dashboard whose data requests fail (no login on that device): it shows the default look and no error
   loop from the theme request — Task 2 e2e with `/api/settings/theme/family` answering 401.
3. A hub outage while a child is on their page: their theme stays (no reset to Aurora) — Task 3 e2e.
4. A person changes their theme in the hub and returns: the new theme, without the people refresh's 60 s — Task 3
   pytest.
5. Reward tiers, charts and the heatmap in the light themes: readable (fixed medal colours, chart series on white) —
   Task 1 axe on the admin pages and the reward hub per theme, plus screenshots.

---

### Task 1: Package 1.1.0, theme list, names, focus ring, axe per theme

**Files:** `frontend/package.json` (+ lock); `backend/config.py` (create or extend: `THEMES = ("aurora", "light",
"pastel")`, `DEFAULT_THEME = "aurora"`); `frontend/src/locales/*` (`themes` names, also `settings.familyTheme`);
`frontend/src/ui.ts` (`FIELD` focus ring); `.github/workflows/*` (run the theme-list test after `npm ci` in the
browser-tests job, failing if it skipped); tests `tests/test_themes.py` (new), `e2e/tests/accessibility.spec.ts`,
`e2e/tests/theme.spec.ts`.

- [ ] **Step 1: Failing tests**
  - pytest `test_themes_match_the_package`: `config.THEMES` equals `THEMES` parsed from
    `frontend/node_modules/family-hub-theme/index.js` (skip if not installed).
  - e2e `a focused field shows a ring in the light themes` (as in the hub; `/api/me` answer's theme set to `light`
    via `page.route`).
  - `accessibility.spec.ts`: "a parent's pages" and "a child's pages" run once per theme, the theme set only in the
    `/api/me` answer the page sees.
- [ ] **Step 2:** Run → FAIL (package 1.0.0 lists one theme; no ring; axe per theme fails or `data-theme` is not
  `light`).
- [ ] **Step 3:** Bump; `THEMES`; names; ring; fix what axe finds in the light themes with roles only.
- [ ] **Step 4:** pytest, `npm run lint && npm test && npm run build`, full e2e → PASS; screenshots of every page in
  Light and Pastel, tablet and phone (before = Aurora).
- [ ] **Step 5:** Commit `feat: light and pastel themes in family-chore`.

### Task 2: The family dashboard's theme

**Files:** `backend/routers/system.py` (`GET /settings/theme/family` for any logged-in person → `{"theme": str}`,
default `aurora`, unknown stored value → `aurora`; `PUT` admin only, body `{"theme": str}`, 422 for an unknown theme;
stored as `SystemSettings` key `family_dashboard_theme`), `backend/schemas.py`, `frontend/src/api.ts`
(`getFamilyTheme`, `setFamilyTheme`), `frontend/src/App.tsx` (the family dashboard applies it instead of
`applyTheme(null)`), `frontend/src/components/FamilyDashboard.tsx` or its data hook (re-read every 60 s and on the
dashboard's own refresh), `frontend/src/pages/SettingsPage.tsx` (a parent's "Family dashboard look" select, shown when
`THEMES.length > 1`); tests `tests/test_family_theme.py`, `e2e/tests/theme.spec.ts`.

- [ ] **Step 1: Failing tests**
  - pytest: GET as a child → `aurora`; PUT as a child → 403; PUT `pastel` as a parent → 200, then GET → `pastel`;
    PUT `daely` → 422; a stored unknown value reads as `aurora`.
  - e2e `the family dashboard shows the family theme`: set `pastel` as a parent, open `/family-dashboard` →
    `data-theme="pastel"`; reset to `aurora` after.
  - e2e `the family dashboard follows a new family theme`: open it, PUT `light` → within the refresh `data-theme` is
    `light` (the test shortens the interval the way the app's other tests do, or waits the refresh).
  - e2e `the family dashboard without a login shows the default`: route `/api/settings/theme/family` to 401 → `aurora`,
    no further requests than one per refresh.
  - e2e: Settings has the select for a parent and not for a child.
- [ ] **Step 2:** Run → FAIL (404s, `aurora`).
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** pytest, frontend checks, full e2e → PASS.
- [ ] **Step 5:** Commit `feat: a family theme for the family dashboard, picked by a parent`.

### Task 3: A person's theme is current, also while the hub is away; theme-init never cached long

**Files:** `backend/dependencies.py:~89` (after the role check: a theme-only mismatch `user.theme != person.theme`
forces a refresh; `HubUnavailable` from that refresh keeps the user), `frontend/src/App.tsx:66-72` (`applyTheme(null)`
only for `no_access` and 401), `frontend/nginx.conf` (`location = /theme-init.js` with
`add_header Cache-Control "no-cache"`); tests `tests/test_hub_login.py` (or where login tests live),
`e2e/tests/theme.spec.ts`, `frontend/src/nginx.test.ts` (new, static).

- [ ] **Step 1: Failing tests**
  - pytest `test_theme_change_in_the_hub_is_seen_at_once` and
    `test_a_look_that_differs_during_an_outage_keeps_the_person_in` (as in family-planner: change the fake hub
    person without its `on_change`, forget only the client's cache; and: row theme changed in the DB, hub down → 200).
  - e2e `a hub outage keeps the theme`: logged in with `/api/me` answering `pastel`, then 503 `hub_unavailable` and a
    reload → `data-theme` stays `pastel`.
  - vitest: `nginx.conf` has a `location = /theme-init.js` block with `Cache-Control "no-cache"`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** All suites → PASS.
- [ ] **Step 5:** Commit `fix: the person's theme is current and survives a hub outage`.

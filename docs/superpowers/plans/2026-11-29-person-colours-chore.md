# Person colours, step 3: family-chore – Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Each person's hub colour marks their task cards (a left edge, as the planner's events) and their name and
avatar, so a person finds themselves by the same sign as in the planner.

**Architecture:** `users.color` is filled at the people sync from `HubPerson.color` and sent in `UserPublic`. The
frontend has one `personColor(user)` helper, one `PersonAvatar` component and an `assigneeEdge(user)` style helper;
the places that show people use them.

**Tech Stack:** React 19 + Vite + Tailwind v4, FastAPI, SQLAlchemy + Alembic, pytest, vitest, Playwright + axe.

**Spec:** `family-hub/docs/superpowers/specs/2026-11-29-person-colours-design.md`.

## Global Constraints

- No colour → `#64748b`. Edge: `border-left: 6px solid <colour>` (the planner's stripe width). Unassigned tasks keep
  their neutral edge.
- Text on a person colour only via `textOn` (black/white, copied from family-planner `calendar/colors.ts`); edges and
  dots are `aria-hidden`, the name is always written.
- The same colour in every theme. Conventional PR title; the user merges. Public repo: invented names.

## Review Focus

1. A task card for a person with a light colour (yellow) in Hell: the card's text stays readable (only the edge is
   coloured) — Task 2 axe in Hell with a `#facc15` person.
2. A person without a colour: grey edge and avatar, no crash on `null` — Task 2 vitest.
3. The family dashboard on the tablet without a login of its own: colours come with the users it already loads — Task
   2 e2e on `/family-dashboard`.
4. A person changes their colour in the hub: seen at once on their own page — Task 1 pytest.
5. Rows from before the hub (no `hub_id`): `color` null until the first sync — Task 1 migration test.

---

### Task 1: The colour from the hub

**Files:** `backend/migrations/versions/c3d4e5f6a7b8_user_color.py` (new, down_revision `b2c3d4e5f6a7`,
`users.color` String(7) nullable), `backend/models.py` (`color`), `backend/hub_people.py:~135` (`row.color =
person.color`), `backend/schemas.py` (`UserPublic.color: Optional[str] = None`), `backend/dependencies.py:~96` (the
mismatch compares `(theme, color)`; `_forced_for` keeps `(theme, color)`); tests `tests/unit/test_hub_login.py`.

- [ ] **Step 1: Failing tests**
  - `test_colour_follows_the_hub`: fake hub person `color="#f97316"` → `/users/me` (the tests' `me()` helper)
    `color == "#f97316"` and the users list carries it.
  - `test_colour_change_in_the_hub_is_seen_at_once` and `test_a_colour_that_differs_during_an_outage_keeps_the_person_in`
    (as the theme tests at lines 373-395).
  - Migration: upgrade on a DB at `b2c3d4e5f6a7` with a user → `color` is null.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** pytest → PASS.
- [ ] **Step 5:** Commit `feat: family-chore keeps each person's colour from the hub`.

### Task 2: Cards and avatars in the person's colour

**Files:** `frontend/src/types.ts` (`User.color?: string | null`), new `frontend/src/personColor.ts`
(`DEFAULT_PERSON_COLOR = '#64748b'`, `personColor(user?: {color?: string | null} | null): string`,
`textOn(color: string): string`, `assigneeEdge(user): React.CSSProperties` → `{ borderLeft: '6px solid <c>' }`), new
`frontend/src/components/PersonAvatar.tsx` (`{ user, size?: 'sm' | 'md' }`: circle, initial, `textOn`,
`aria-hidden`); use in `components/FamilyDashboard/TasksTab.tsx` (heading avatar; cards `assigneeEdge`),
`ClaimModal.tsx` (replace the initial circle), `RedeemTab.tsx`, `SplitRedeemModal.tsx` (avatar by the name),
`HistoryTab.tsx` (`sm` avatar by the name), `pages/user/UserDashboard.tsx` (own cards `assigneeEdge`, avatar in the
header); tests `frontend/src/personColor.test.ts` (new), `e2e/tests/person-colours.spec.ts` (new),
`e2e/tests/accessibility.spec.ts`.

- [ ] **Step 1: Failing tests**
  - vitest: `personColor(null)` and `personColor({color: null})` → `#64748b`; `textOn('#facc15') === '#000000'`,
    `textOn('#1e3a8a') === '#ffffff'`; `assigneeEdge({color: '#f97316'}).borderLeft === '6px solid #f97316'`.
  - e2e `the family dashboard marks each person's tasks with their colour`: a child with hub colour `#f97316` and an
    assigned task → that card's computed `border-left-color` is `rgb(249, 115, 22)` and width `6px`; their heading
    shows the avatar with that background; an unassigned card's left border is not that colour.
  - e2e `a child's own tasks have their colour`: on the child's page the cards have the edge.
  - axe: the family dashboard and a child's page in Hell with a `#facc15` child → no violations.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement; keep `check-colors` passing (colours come from data via inline style, not `bg-[#hex]`).
- [ ] **Step 4:** pytest, `npm run lint && npm test && npm run build`, full e2e → PASS; screenshots of the family
  dashboard, claim dialog and a child's page in the three themes.
- [ ] **Step 5:** Commit `feat: chores and people in their person's colour`.

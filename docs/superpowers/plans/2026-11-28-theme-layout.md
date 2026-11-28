# Themes, step 7 part 2 of 5: family-chore layout and shared components – Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The app's frame and shared building blocks move from their own CSS to Tailwind with the theme's roles, and
their CSS files are deleted: `DashboardLayout` (sidebar, phone drawer, header), `Modal`, `NotificationCenter`,
`SkeletonLoader`, `StatCards`, `TimeRangeSelector`, `ErrorBoundary`, `NotFoundPage`, `App.css`; the unused
`LoadingSpinner` is removed.

**Architecture:** Shared classes in a new `frontend/src/ui.ts` (as the hub's and fitness's: CARD, FIELD, BUTTON,
BUTTON_SECONDARY, …, base classes without width/size so no element gets two classes for one property). Each component's
`className`s become utilities with roles; its `.css` import and file go. The old global classes in `index.css` (`.btn`,
`.input`, `.data-table`, …) stay until part 5: the pages still use them.

**Spec:** `family-hub/docs/superpowers/specs/2026-11-28-themes-design.md`; part 1's plan lists what's left
("Left for parts 2–5").

## Global Constraints

- No palette classes, hex or `rgba()` in the moved `.tsx` files; their old literals become roles (list in part 1's plan).
- Tests never find elements by CSS class: `accessibility.spec.ts`'s `.nav-item[aria-current]` and `.skeleton` move to
  roles/`aria-busy`/test ids.
- Covering surfaces (modal panel, phone drawer, notification panel) are solid or blurred: `bg-page/95` or
  `bg-surface-strong backdrop-blur-glass`; text on light solid fills is `text-page`.
- Behaviour kept: skip link, focus outlines, the drawer opening/closing on the phone, the connection dot (online/
  offline), the active nav item, modal focus and close, skeleton loading states.
- Before/after screenshots (tablet and phone; incl. the phone drawer open, a modal, the notification panel).

## Review Focus

1. The phone drawer opens, covers the page readably and closes; nothing scrolls sideways.
2. Modals: readable panel (it was a 95 % white panel with light text), focus inside, Escape closes.
3. The active nav item is visible and announced (`aria-current`).
4. Skeletons show while loading and vanish after (no class-based test hook left).
5. Online/offline connection dot keeps its two distinct states (not by colour alone: title/label).

---

### Task 1: Shared classes and the small components

`ui.ts`; `SkeletonLoader`, `StatCards`, `TimeRangeSelector`, `ErrorBoundary`, `NotFoundPage`, `App.css`, delete
`LoadingSpinner`. Tests: e2e and vitest stay green; `accessibility.spec.ts` no longer uses `.skeleton`.

### Task 2: Modal and NotificationCenter

Readable modal panel (Review Focus 2) and the notification panel/bell on roles. A vitest/e2e check that a modal's text
reaches 4.5:1 (axe on a page with a modal open: the delete-task modal).

### Task 3: DashboardLayout

Sidebar, header, user profile, connection status, nav items, phone drawer; `accessibility.spec.ts` uses
`getByRole('navigation').getByRole('button', { current: 'page' })`-style checks instead of `.nav-item`. A phone e2e:
open the drawer, it covers the page, pick a page, it closes.

Each task: before screenshots → rewrite → lint, vitest, build, whole e2e → after screenshots, compare → commit.

# Themes, step 7 part 3 of 5: family-chore family dashboard, heatmap, task form – Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `FamilyDashboard` and its tabs and modals, `Heatmap` and `TaskForm` move to Tailwind with the theme's roles;
`FamilyDashboard.css`, `Heatmap.css` and `TaskForm.css` are deleted.

**Architecture:** As part 2 (`src/ui.ts`, roles, no class conflicts, buttons with explicit `bg-transparent`/`border-0`
until preflight). Rules of `FamilyDashboard.css` that other pages still use (`btn-success`, `modal-actions`,
`modal-content`, `modal-overlay`, `reward-card`, `reward-cost`, `rewards-grid`, `tab-btn`, `task-card`, `task-info`,
`task-points`, `tasks-grid`) move to index.css's "still used by pages" section with theme variables instead of fixed
colours (`btn-success`: success fill with page-coloured text, it was white on light green, ~1.6:1) until parts 4–5.

**Spec:** `family-hub/docs/superpowers/specs/2026-11-28-themes-design.md`.

## Review Focus

1. The family dashboard (no login) loads its tabs (tasks, rewards, history), and claim/redeem/split dialogs are
   readable and usable.
2. The heatmap's five intensity levels stay distinguishable; its popup is readable; empty cells reach 3:1 against the
   card (they didn't).
3. The admin task page and reward hub, which share the moved rules, look the same as before.
4. Totals in the split dialog (exact / under / over) stay distinguishable, not by colour alone.
5. No test finds elements by the deleted classes.

### Task 1: Shared rules to index.css, FamilyDashboard and its tabs/modals
### Task 2: Heatmap
### Task 3: TaskForm

Each: before screenshots → rewrite → lint, vitest, build, whole e2e (+ new checks for Focus 1, 2, 4) → after
screenshots, compare → commit.

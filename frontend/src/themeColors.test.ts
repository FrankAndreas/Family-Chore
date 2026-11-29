/// <reference types="node" />
import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
// @ts-expect-error a plain .mjs script without types
import { problems } from '../scripts/check-colors.mjs';

// The files already moved to the theme's roles (themes 2026-11-28, family-chore part 4): no palette colour, hex or rgba
// in them. Part 5 puts the checker into lint for all of src/ and this list goes
const CLEAN = [
    'pages/admin/AdminDashboard.tsx',
    'pages/admin/UserManagement.tsx',
    'pages/admin/TaskManagement.tsx',
    'pages/admin/TaskManagement/TaskCard.tsx',
    'pages/admin/TaskManagement/TaskRoleGroup.tsx',
    'pages/admin/TaskManagement/DeleteTaskModal.tsx',
    'components/TaskForm.tsx',
    'components/ImportTasksModal.tsx',
    'pages/admin/RoleManagement.tsx',
    'pages/admin/AnalyticsDashboard.tsx',
    'components/FamilyDashboard.tsx',
    'components/FamilyDashboard/TasksTab.tsx',
    'components/FamilyDashboard/RedeemTab.tsx',
    'components/FamilyDashboard/HistoryTab.tsx',
    'components/FamilyDashboard/ClaimModal.tsx',
    'components/FamilyDashboard/SplitRedeemModal.tsx',
    'layouts/DashboardLayout.tsx',
    'components/NoAccess.tsx',
    'pages/NotFoundPage.tsx',
    'App.tsx',
    'pages/user/UserDashboard.tsx',
    'components/PhotoDropzone.tsx',
    'pages/user/RewardHub.tsx',
    'pages/user/RewardHub/RewardCard.tsx',
    'pages/user/RewardHub/CurrentGoal.tsx',
    'pages/user/RewardHub/RewardForm.tsx',
    'pages/user/RewardHub/TierProgressBar.tsx',
    'pages/SettingsPage.tsx',
    'components/LanguageSwitcher.tsx',
];

// The shared classes moved to ui.ts (part 5): no component uses them any more
const SHARED = ['btn', 'btn-primary', 'btn-secondary', 'btn-success', 'btn-small', 'empty-state', 'empty-state-icon', 'data-table',
    'table-container', 'filters-bar', 'filter-select', 'filter-input', 'badge', 'badge-success', 'badge-warning', 'tab-btn',
    'tasks-grid', 'rewards-grid', 'task-card', 'task-info', 'task-points', 'reward-card', 'reward-cost', 'modal-actions',
    'fade-in', 'glass-panel', 'page-container', 'page-header', 'page-title', 'page-subtitle', 'section', 'dashboard-sections'];

// And no class the remaining old CSS files define (their own names; Tailwind's own names like text-center don't count)
const TAILWIND_NAMES = new Set(['text-center', 'text-muted', 'sr-only', 'hidden', 'flex', 'block', 'grid']);
const root = `${process.cwd()}/src/`;
const DEFINED = new Set((fs.readdirSync(root, { recursive: true }) as string[])
    .filter(f => f.endsWith('.css') && !f.endsWith('index.css'))
    .flatMap(f => [...fs.readFileSync(root + f, 'utf8').matchAll(/\.([a-zA-Z][\w-]*)/g)].map(m => m[1]))
    .filter(c => !TAILWIND_NAMES.has(c)));

describe('files on the theme roles', () => {
    it.each(CLEAN)('%s uses none of the old shared classes', (file) => {
        const text = fs.readFileSync(`${process.cwd()}/src/${file}`, 'utf8');
        const classes = [...text.matchAll(/className=(?:"([^"]*)"|\{`([^`]*)`\})/g)]
            .flatMap(m => (m[1] ?? m[2]).replace(/\$\{[^}]*\}/g, ' ').split(/\s+/));
        expect(classes.filter(c => SHARED.includes(c) || DEFINED.has(c))).toEqual([]);
    });

    it.each(CLEAN)('%s has no fixed colours', (file) => {
        const path = `${process.cwd()}/src/${file}`;
        expect(problems(path, fs.readFileSync(path, 'utf8'))).toEqual([]);
    });
});

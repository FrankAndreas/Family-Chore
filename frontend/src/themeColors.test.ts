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
];

describe('files on the theme roles', () => {
    it.each(CLEAN)('%s has no fixed colours', (file) => {
        const path = `${process.cwd()}/src/${file}`;
        expect(problems(path, fs.readFileSync(path, 'utf8'))).toEqual([]);
    });
});

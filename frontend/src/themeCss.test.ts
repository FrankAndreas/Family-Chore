/// <reference types="node" />
import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { readdirSync } from 'node:fs';

// Read from disk: Vitest hands CSS imported with ?raw over empty
const read = (file: string) => fs.readFileSync(fileURLToPath(new URL(file, import.meta.url)), 'utf8');
const indexCss = read('index.css');
const uiSource = read('ui.ts');
const layoutSource = read('layouts/DashboardLayout.tsx');
const toastSource = read('components/ui/Toast.tsx');
const toastContainerSource = read('components/ui/ToastContainer.tsx');
const rewardHubSource = read('pages/user/RewardHub.tsx');

// The move to the family look (themes 2026-11-28, family-chore part 1): traps the next parts would build on
const PALETTE = /(?<![\w-])(?:[\w-]+:)*(?:bg|text|border|ring)-(?:slate|gray|red|green|blue|yellow|amber|emerald)-\d{2,3}(?:\/\d+)?(?![\w-])/;

describe('the old CSS next to Tailwind and the theme', () => {
    it('reads the files', () => {
        expect(indexCss).toContain(':root');
    });

    it('defines none of Tailwind\'s own variable names (rounded-lg, shadow-md would take the old values)', () => {
        const root = indexCss.slice(indexCss.indexOf(':root {'), indexCss.indexOf('}', indexCss.indexOf(':root {')));
        expect(root).not.toMatch(/--(radius|shadow)-(xs|sm|md|lg|xl|2xl)\s*:/);
    });

    it('keeps its resets in the base layer, so Tailwind utilities (m-*, p-*) can win over them', () => {
        const unlayered = indexCss.replace(/@layer[^{;]*\{(?:[^{}]|\{[^{}]*\})*\}/g, '');
        expect(unlayered).not.toMatch(/(^|\n)\*\s*\{/);
        expect(unlayered).not.toMatch(/(^|\n)body\s*\{/);
    });

    it('draws the titles with a text gradient readable on the page (the button gradient is too dark: <3:1)', () => {
        // The page titles (ui.ts since part 5)
        expect(uiSource).toMatch(/TITLE_TEXT = '[^']*bg-\[image:var\(--title-gradient\)\]/);
        // The sidebar's title (Tailwind since part 2) uses it too
        expect(layoutSource).toContain('bg-[image:var(--title-gradient)]');
        expect(indexCss).toMatch(/--title-gradient:\s*linear-gradient\([^;]*var\(--fh-accent-3\)[^;]*var\(--fh-accent-2\)/);
    });

    it('shows toasts in the theme\'s roles (no light palette boxes on the dark page)', () => {
        expect(toastSource).not.toMatch(PALETTE);
        expect(toastContainerSource).not.toMatch(PALETTE);
        // The close button has a name
        expect(toastSource).toMatch(/aria-label=/);
    });
});


describe('dialog contents on the dark dialog (part 2)', () => {
    it('no fixed dark text or fixed red buttons left in the reward hub\'s dialogs', () => {
        expect(rewardHubSource).not.toMatch(/color:\s*'#333'/);
        expect(rewardHubSource).not.toMatch(/backgroundColor:\s*'#ef4444'/);
    });
});

describe('old classes that share a Tailwind utility\'s name (part 3)', () => {
    it('index.css doesn\'t define .grid (its unlayered gap beat gap-* on every grid, e.g. the heatmap)', () => {
        expect(indexCss).not.toMatch(/(^|\n)\.grid(-[23])?\s*\{/);
    });
});

describe('no page CSS overrides a theme colour utility (part 3)', () => {
    it('no CSS file defines .text-success/.text-danger/.text-warning (Dashboard.css did, with !important)', () => {
        // Vitest runs in frontend/
        const root = `${process.cwd()}/src/`;
        const files = (readdirSync(root, { recursive: true }) as string[]).filter(f => f.endsWith('.css'));
        const found = files.filter(f => /(^|\n|,)\s*\.text-(success|danger|warning)\s*[{,]/.test(fs.readFileSync(root + f, 'utf8')));
        expect(found).toEqual([]);
    });

    it('the claim dialog\'s name buttons take the whole font (size too), not only its family', () => {
        expect(read('components/FamilyDashboard/ClaimModal.tsx')).toContain('[font:inherit]');
    });
});

describe('the admin pages\' CSS is gone (part 4)', () => {
    const root = `${process.cwd()}/src/`;
    const sources = (readdirSync(root, { recursive: true }) as string[]).filter(f => /\.tsx?$/.test(f));

    it('Dashboard.css and AnalyticsDashboard.css don\'t exist and nothing imports them', () => {
        expect(fs.existsSync(`${root}pages/admin/Dashboard.css`)).toBe(false);
        expect(fs.existsSync(`${root}pages/admin/AnalyticsDashboard.css`)).toBe(false);
        expect(sources.filter(f => /import\s+['"][^'"]*\/(Analytics)?Dashboard\.css['"]/.test(fs.readFileSync(root + f, 'utf8')))).toEqual([]);
    });

    it('the admin pages don\'t import the child pages\' frame (SharedDashboard.css)', () => {
        expect(sources.filter(f => f.startsWith('pages/admin/') && fs.readFileSync(root + f, 'utf8').includes('SharedDashboard.css'))).toEqual([]);
    });

    it('index.css has no rules for the pages\' old dialogs (they use the shared Modal)', () => {
        expect(indexCss).not.toMatch(/\.modal-(overlay|content)\s*\{/);
    });
});

describe('index.css after the move (part 5)', () => {
    it('imports all of Tailwind, base styles (preflight) included', () => {
        expect(indexCss).toMatch(/@import\s+["']tailwindcss["'];/);
        expect(indexCss).not.toMatch(/tailwindcss\/(theme|utilities)\.css/);
    });

    it('defines no classes of its own: the look is the theme and ui.ts', () => {
        const withoutKeyframes = indexCss.replace(/@import[^;]*;/g, '').replace(/@keyframes[^{]*\{(?:[^{}]|\{[^{}]*\})*\}/g, '').replace(/\/\*[\s\S]*?\*\//g, '');
        expect(withoutKeyframes.match(/\.[a-zA-Z][\w-]*/g) ?? []).toEqual([]);
    });
});

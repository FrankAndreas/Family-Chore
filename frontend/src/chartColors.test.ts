import { describe, expect, it } from 'vitest';
import { chartTheme } from './chartColors';

// The charts' axes, grid and tooltip follow the theme: read from its variables when a chart renders
describe('chartTheme', () => {
    it('reads the theme roles from the page', () => {
        const root = document.documentElement.style;
        root.setProperty('--fh-line', 'rgb(1, 2, 3)');
        root.setProperty('--fh-muted', 'rgb(4, 5, 6)');
        root.setProperty('--fh-surface-strong', 'rgb(7, 8, 9)');
        root.setProperty('--fh-ink', 'rgb(10, 11, 12)');
        root.setProperty('--fh-hover', 'rgb(13, 14, 15)');
        expect(chartTheme()).toMatchObject({
            grid: 'rgb(1, 2, 3)', axis: 'rgb(4, 5, 6)', tooltip: 'rgb(7, 8, 9)', text: 'rgb(10, 11, 12)', cursor: 'rgb(13, 14, 15)',
        });
    });
});

// The series in the theme's own colours: tuned for its page (the fixed light hex values were 1.7–3:1 on white)
describe('chart series', () => {
    it('are the theme roles', () => {
        const root = document.documentElement.style;
        const roles = ['accent', 'accent-2', 'accent-3', 'success', 'danger', 'warning'];
        roles.forEach((role, i) => root.setProperty(`--fh-${role}`, `rgb(${i}, 0, 0)`));
        expect(chartTheme().series).toEqual(roles.map((_, i) => `rgb(${i}, 0, 0)`));
    });
});

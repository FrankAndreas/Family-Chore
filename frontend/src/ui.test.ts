import { describe, expect, it } from 'vitest';
import * as ui from './ui';

// One utility per property (themes 2026-11-28): a shared class with two text colours depends on Tailwind's CSS order
const COLOUR = /(?<![\w:-])text-(ink|muted|page|on-accent|accent|accent-2|accent-3|success|danger|warning)(?:\/\d+)?(?![\w-])/g;

describe('ui classes', () => {
    it('have at most one resting text colour each', () => {
        const twice = Object.entries(ui)
            .filter(([, value]) => typeof value === 'string')
            .filter(([, value]) => ((value as string).match(COLOUR) ?? []).length > 1)
            .map(([name]) => name);
        expect(twice).toEqual([]);
    });
});

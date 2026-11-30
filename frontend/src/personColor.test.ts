import { describe, expect, it } from 'vitest';
import { assigneeEdge, DEFAULT_PERSON_COLOR, personColor, textOn } from './personColor';

// A person's colour from the family hub (person colours design 2026-11-29)
describe('personColor', () => {
    it('is the hub default for a person without a colour', () => {
        expect(personColor(null)).toBe(DEFAULT_PERSON_COLOR);
        expect(personColor(undefined)).toBe('#64748b');
        expect(personColor({ color: null })).toBe('#64748b');
        expect(personColor({})).toBe('#64748b');
    });

    it('is the person colour', () => {
        expect(personColor({ color: '#f97316' })).toBe('#f97316');
    });
});

describe('textOn', () => {
    it('is black on a light colour and white on a dark one', () => {
        expect(textOn('#facc15')).toBe('#000000');
        expect(textOn('#1e3a8a')).toBe('#ffffff');
    });
});

describe('assigneeEdge', () => {
    it('is a 6px inner left edge in the colour, grey for nobody', () => {
        expect(assigneeEdge({ color: '#f97316' }).boxShadow).toBe('inset 6px 0 0 #f97316, var(--fh-shadow-card)');
        expect(assigneeEdge(null).boxShadow).toBe('inset 6px 0 0 #64748b, var(--fh-shadow-card)');
    });
});

import type { CSSProperties } from 'react';

// What the hub shows for a person without a colour
export const DEFAULT_PERSON_COLOR = '#64748b';

// The person's colour from the family hub: the same sign for them in every app and theme
export function personColor(user?: { color?: string | null } | null): string {
    return user?.color || DEFAULT_PERSON_COLOR;
}

// The planner's stripe: a coloured left edge on a card marks whose it is. Only the edge carries the colour, so the
// card's text keeps the theme's contrast whatever colour a person picks. An inner shadow, not a border: it follows
// the card's rounded corners (a border tapers into a crescent) and shifts nothing; the card's own shadow stays
export function assigneeEdge(user?: { color?: string | null } | null): CSSProperties {
    return { boxShadow: `inset 6px 0 0 ${personColor(user)}, var(--fh-shadow-card)` };
}

// Black or white, whichever is easier to read on the colour: a person picks any colour, and white on a light one
// (yellow, light green) is hard to read (copied from the planner's calendar/colors.ts)
export function textOn(color: string): string {
    const hex = /^#([0-9a-f]{6})$/i.exec(color)?.[1];
    if (!hex) return '#ffffff';
    const channel = (i: number) => {
        const c = parseInt(hex.slice(i, i + 2), 16) / 255;
        return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
    };
    const luminance = 0.2126 * channel(0) + 0.7152 * channel(2) + 0.0722 * channel(4);
    // The contrast with white against the one with black
    return 1.05 / (luminance + 0.05) >= (luminance + 0.05) / 0.05 ? '#ffffff' : '#000000';
}

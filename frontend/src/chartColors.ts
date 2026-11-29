// Charts (Analytics): the series, axes, grid, tooltip and legend follow the theme, read from its variables
// (family-hub-theme) when a chart renders. Recharts sets colours as SVG attributes, where var() doesn't work, so the
// values are read here. The series are the theme's accent and state colours: tuned for its page (fixed light hex
// values were 1.7–3:1 on white, light themes minors 2026-11-29)
const SERIES_ROLES = ['accent', 'accent-2', 'accent-3', 'success', 'danger', 'warning'];

export interface ChartTheme {
    grid: string; axis: string; tooltip: string; text: string; cursor: string; blur: string; series: string[];
}

export function chartTheme(): ChartTheme {
    const style = getComputedStyle(document.documentElement);
    const value = (name: string) => style.getPropertyValue(name).trim();
    return {
        grid: value('--fh-line'), axis: value('--fh-muted'), tooltip: value('--fh-surface-strong'), text: value('--fh-ink'),
        // The highlight behind the bar under the pointer, and the tooltip's blur (its surface is translucent)
        cursor: value('--fh-hover'), blur: `blur(${value('--fh-blur-glass')})`,
        series: SERIES_ROLES.map((role) => value(`--fh-${role}`)),
    };
}

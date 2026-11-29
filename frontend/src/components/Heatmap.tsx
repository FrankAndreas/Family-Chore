import { CARD } from '../ui';
import React, { useState, useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import type { HeatmapDay, HeatmapDayDetails } from '../api';
import { getHeatmapDayDetails } from '../api';

interface HeatmapProps {
    days: HeatmapDay[];
    nickname: string;
    userId: number;
}

const DAY_LABELS = [
    { short: 'Mo', key: 'weekdays.monday' },
    { short: 'Tu', key: 'weekdays.tuesday' },
    { short: 'We', key: 'weekdays.wednesday' },
    { short: 'Th', key: 'weekdays.thursday' },
    { short: 'Fr', key: 'weekdays.friday' },
    { short: 'Sa', key: 'weekdays.saturday' },
    { short: 'Su', key: 'weekdays.sunday' },
];

// Five levels in the theme's success colour (themes 2026-11-28): an empty day is an outline that reaches 3:1 against
// the card, the others fill a quarter, half, three quarters or all of it. The partly filled ones have a success
// outline too: on a white card a quarter fill alone looked weaker than an empty day (light themes review 2026-11-29)
const intensityClass = (count: number): string => {
    if (count === 0) return 'border border-line-strong bg-transparent';
    if (count <= 1) return 'border border-success bg-success/25';
    if (count <= 3) return 'border border-success bg-success/50';
    if (count <= 5) return 'border border-success bg-success/75';
    return 'border-0 bg-success shadow-[0_0_6px_var(--fh-success)]';
};
// One day: 16 px (12 px on a phone), grows when pointed at
const CELL = 'h-4 w-4 rounded-[3px] p-0 outline-none transition max-[600px]:h-3 max-[600px]:w-3';

const Heatmap: React.FC<HeatmapProps> = ({ days, nickname, userId }) => {
    const { t } = useTranslation();
    const [tooltip, setTooltip] = useState<{ x: number; y: number; text: string } | null>(null);
    const [popup, setPopup] = useState<{ x: number; y: number; details: HeatmapDayDetails } | null>(null);
    const [loadingPopup, setLoadingPopup] = useState(false);

    const handleMouseEnter = useCallback(
        (e: React.MouseEvent<HTMLElement> | React.FocusEvent<HTMLElement>, day: HeatmapDay) => {
            if (popup) return; // Don't show tooltip while popup is open
            const rect = e.currentTarget.getBoundingClientRect();
            setTooltip({
                x: rect.left + rect.width / 2,
                y: rect.top - 8,
                text: `${day.date}: ${day.count} ${t('analytics.tasks_count', { count: day.count })}`,
            });
        },
        [t, popup],
    );

    const handleMouseLeave = useCallback(() => {
        if (!popup) setTooltip(null);
    }, [popup]);

    const handleCellClick = useCallback(
        async (e: React.MouseEvent<HTMLElement>, day: HeatmapDay) => {
            if (day.count === 0) return; // Nothing to show
            setTooltip(null);
            setLoadingPopup(true);

            const rect = e.currentTarget.getBoundingClientRect();

            try {
                const res = await getHeatmapDayDetails(userId, day.date);
                setPopup({
                    x: rect.left + rect.width / 2,
                    y: rect.bottom + 8,
                    details: res.data,
                });
            } catch (err) {
                console.error('Failed to load heatmap details', err);
            } finally {
                setLoadingPopup(false);
            }
        },
        [userId],
    );

    const closePopup = useCallback(() => setPopup(null), []);

    // Pad days so the grid starts on Monday
    const firstDate = days.length > 0 ? new Date(days[0].date) : new Date();
    const startDow = (firstDate.getDay() + 6) % 7; // 0=Mon
    const paddedDays: (HeatmapDay | null)[] = [
        ...Array.from<null>({ length: startDow }).fill(null),
        ...days,
    ];

    return (
        <div className={`${CARD} mb-4 p-5`}>
            <h3 className="mt-0 mb-3 text-[1.1rem] font-semibold text-ink">{nickname}</h3>

            {/* Day-of-week labels */}
            <div className="flex gap-1.5">
                <div className="grid grid-rows-[repeat(7,16px)] items-center gap-[3px] max-[600px]:grid-rows-[repeat(7,12px)] max-[600px]:gap-0.5">
                    {DAY_LABELS.map(({ short, key }) => (
                        <span key={key} className="w-3 text-right text-[0.65rem] leading-4 text-muted max-[600px]:text-[0.55rem] max-[600px]:leading-3" aria-label={t(key)}>
                            {short}
                        </span>
                    ))}
                </div>

                <div className="grid auto-cols-[16px] grid-flow-col grid-rows-[repeat(7,16px)] gap-[3px] max-[600px]:auto-cols-[12px] max-[600px]:grid-rows-[repeat(7,12px)] max-[600px]:gap-0.5">
                    {paddedDays.map((day, i) =>
                        day ? (
                            <button
                                key={day.date}
                                className={`${CELL} ${intensityClass(day.count)} ${day.count > 0 ? 'cursor-pointer hover:z-[2] hover:scale-140 focus-visible:z-[2] focus-visible:scale-140 focus-visible:shadow-[0_0_8px_var(--fh-ink)]' : 'cursor-default'}`}
                                onMouseEnter={(e) => handleMouseEnter(e, day)}
                                onMouseLeave={handleMouseLeave}
                                onClick={(e) => handleCellClick(e, day)}
                                onFocus={(e) => handleMouseEnter(e, day)}
                                onBlur={handleMouseLeave}
                                aria-label={`${day.date}: ${day.count} ${t('analytics.tasks_count', { count: day.count })}`}
                                disabled={day.count === 0}
                            >
                                <span className="sr-only">{day.count}</span>
                            </button>
                        ) : (
                            <div key={`pad-${i}`} className={`${CELL} pointer-events-none bg-transparent`} aria-hidden="true" />
                        ),
                    )}
                </div>
            </div>

            {/* Hover tooltip */}
            {tooltip && !loadingPopup && (
                <div
                    className="pointer-events-none fixed z-[100] -translate-x-1/2 -translate-y-full rounded-md border border-line bg-page/95 px-2.5 py-1 text-xs whitespace-nowrap text-ink shadow-card max-md:top-auto! max-md:bottom-5! max-md:left-1/2! max-md:w-[90vw] max-md:max-w-[320px] max-md:translate-y-0! max-md:whitespace-normal"
                    style={{ left: tooltip.x, top: tooltip.y }}
                >
                    {tooltip.text}
                </div>
            )}

            {/* Click popup with task details */}
            {popup && (
                <>
                    <div className="fixed inset-0 z-[99] bg-transparent" onClick={closePopup} />
                    <div
                        className="fixed z-[110] max-w-[320px] min-w-[220px] -translate-x-1/2 animate-[modal-fade-in_0.15s_ease-out] rounded-[10px] border border-line bg-page/95 p-0 shadow-card backdrop-blur-glass max-md:left-1/2! max-md:w-[90vw] max-md:translate-y-2.5!"
                        style={{ left: popup.x, top: popup.y }}
                    >
                        <div className="flex items-center justify-between border-b border-line px-3.5 py-2.5 text-[0.85rem] text-ink">
                            <strong>{popup.details.date}</strong>
                            <button className="cursor-pointer border-0 bg-transparent px-0.5 text-base leading-none text-muted hover:text-ink" onClick={closePopup} aria-label="Close details">✕</button>
                        </div>
                        <ul className="m-0 list-none py-1.5">
                            {popup.details.tasks.map((task, i) => (
                                <li key={i} className="flex items-center justify-between gap-3 px-3.5 py-1.5 hover:bg-hover">
                                    <span className="truncate text-[0.82rem] text-ink">{task.task_name}</span>
                                    <span className="shrink-0 text-xs font-semibold text-success">+{task.base_points} pts</span>
                                </li>
                            ))}
                        </ul>
                        {popup.details.tasks.length === 0 && (
                            <p className="m-0 px-3.5 py-2.5 text-center text-[0.82rem] text-muted">
                                {t('analytics.no_tasks', 'No tasks found')}
                            </p>
                        )}
                    </div>
                </>
            )}
        </div>
    );
};

export default Heatmap;

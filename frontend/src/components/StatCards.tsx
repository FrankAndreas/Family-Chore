import React, { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { AnalyticsSummary } from '../api';
// Three figures in cards that slide in one after the other (themes 2026-11-28: Tailwind with the theme's roles)
const CARD = 'glass-card flex items-center gap-4 border-l-4 px-6 py-5 animate-[stat-slide-up_0.5s_ease-out_both]';
const VALUE = 'truncate text-2xl leading-tight font-bold text-ink max-[600px]:text-xl';
const LABEL = 'mt-0.5 truncate text-[0.8rem] text-muted';

interface StatCardsProps {
    summary: AnalyticsSummary | null;
}

/** Animated count-up hook */
const useCountUp = (target: number, durationMs = 800): number => {
    const [value, setValue] = useState(target);

    useEffect(() => {
        if (target === 0) return;
        let start = 0;
        const step = Math.max(1, Math.ceil(target / (durationMs / 16)));
        const timer = setInterval(() => {
            start += step;
            if (start >= target) {
                setValue(target);
                clearInterval(timer);
            } else {
                setValue(start);
            }
        }, 16);
        return () => clearInterval(timer);
    }, [target, durationMs]);

    return value;
};

const StatCards: React.FC<StatCardsProps> = ({ summary }) => {
    const { t } = useTranslation();

    const weekTotal = useCountUp(summary?.week_total_tasks ?? 0);
    const topCount = useCountUp(summary?.top_performer?.count ?? 0);
    const bestStreak = useCountUp(
        summary?.streaks?.[0]?.current_streak ?? 0,
    );

    const topName = summary?.top_performer?.nickname ?? '—';
    const streakName = summary?.streaks?.[0]?.nickname ?? '—';

    return (
        <div className="mb-6 grid grid-cols-[repeat(auto-fit,minmax(220px,1fr))] gap-4 max-[600px]:grid-cols-1">
            {/* Tasks This Week */}
            <div className={`${CARD} border-l-accent`}>
                <div className="shrink-0 text-[2rem]">📋</div>
                <div className="flex min-w-0 flex-col">
                    <span className={VALUE}>{weekTotal}</span>
                    <span className={LABEL}>
                        {t('analytics.tasks_this_week', 'Tasks This Week')}
                    </span>
                </div>
            </div>

            {/* Top Performer */}
            <div className={`${CARD} border-l-warning [animation-delay:0.1s]`}>
                <div className="shrink-0 text-[2rem]">🏆</div>
                <div className="flex min-w-0 flex-col">
                    <span className={VALUE}>{topName}</span>
                    <span className={LABEL}>
                        {topCount} {t('analytics.tasks_count', { count: topCount })} ·{' '}
                        {t('analytics.top_performer', 'Top Performer')}
                    </span>
                </div>
            </div>

            {/* Longest Active Streak */}
            <div className={`${CARD} border-l-accent-2 [animation-delay:0.2s]`}>
                <div className="shrink-0 text-[2rem]">🔥</div>
                <div className="flex min-w-0 flex-col">
                    <span className={VALUE}>
                        {bestStreak} {t('analytics.days_count', { count: bestStreak })}
                    </span>
                    <span className={LABEL}>
                        {streakName} · {t('analytics.best_streak', 'Best Streak')}
                    </span>
                </div>
            </div>
        </div>
    );
};

export default StatCards;

import { useTranslation } from 'react-i18next';
import { triggerConfetti } from '../../../utils/confetti';
import { CARD } from '../../../ui';
import { TIER_GRADIENT } from './tiers';

interface TierStats {
    current: string;
    next: string;
    target: number;
    percent: number;
}

interface TierProgressBarProps {
    tierStats: TierStats;
    lifetimePoints: number;
}

export default function TierProgressBar({ tierStats, lifetimePoints }: TierProgressBarProps) {
    const { t } = useTranslation();

    return (
        <div className={`${CARD} mb-8 p-5`}>
            <div className="mb-3 flex items-center justify-between gap-3">
                <h2 className="m-0 flex items-center gap-2 text-lg font-bold text-ink">
                    <span className="cursor-pointer text-2xl" onClick={triggerConfetti}>
                        {tierStats.current === 'Gold' ? '🥇' : tierStats.current === 'Silver' ? '🥈' : '🥉'}
                    </span>
                    {t('rewards.tier_progress.title', { tier: tierStats.current })}
                </h2>
                <span className="text-sm font-semibold text-muted">
                    {tierStats.current === 'Gold'
                        ? t('rewards.tier_progress.max_level')
                        : `${lifetimePoints} / ${tierStats.target} LP`}
                </span>
            </div>
            <div className="relative h-4 overflow-hidden rounded-lg bg-hover">
                <div
                    className="h-full rounded-lg transition-[width] duration-1000 ease-in-out"
                    style={{ width: `${tierStats.percent}%`, background: TIER_GRADIENT }}
                ></div>
            </div>
        </div>
    );
}

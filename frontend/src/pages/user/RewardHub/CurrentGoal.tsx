import { useTranslation } from 'react-i18next';
import type { Reward } from '../../../types';
import { CARD, PROGRESS_FILL, PROGRESS_TRACK } from '../../../ui';

interface CurrentGoalProps {
    goal: Reward;
    currentPoints: number;
    canAfford: boolean;
    getProgressPercentage: (cost: number) => number;
    getTierBadge: (tier: number) => React.ReactNode;
}

export default function CurrentGoal({ goal, currentPoints, canAfford, getProgressPercentage, getTierBadge }: CurrentGoalProps) {
    const { t } = useTranslation();
    const progress = getProgressPercentage(goal.cost_points);

    return (
        <div className={`${CARD} mb-8 border-2 border-accent-3/40 bg-accent-3/10 p-6`}>
            <div className="mb-5 flex items-center justify-between gap-3">
                <h2 className="m-0 text-2xl font-bold text-ink">{t('rewards.card.goal_indicator')}</h2>
                {canAfford && (
                    <div className="animate-[ready-pulse_2s_ease-in-out_infinite] rounded-[20px] bg-success px-4 py-2 text-sm font-semibold text-page shadow-card">{t('rewards.current_goal.ready')}</div>
                )}
            </div>
            <div className="grid grid-cols-1 gap-[30px] md:grid-cols-2">
                <div>
                    <h3 className="mb-3 text-[28px] font-bold text-accent-3">{goal.name}</h3>
                    <p className="mb-4 leading-relaxed text-muted">{goal.description}</p>
                    <div className="flex items-center gap-4">
                        <span className="text-lg font-semibold text-ink">{t('rewards.card.points_val', { points: goal.cost_points })}</span>
                        {getTierBadge(goal.tier_level)}
                    </div>
                </div>
                <div className="flex flex-col justify-center gap-3">
                    <div className="flex justify-between text-base font-semibold text-ink">
                        <span>{currentPoints} / {goal.cost_points}</span>
                        <span>{progress}%</span>
                    </div>
                    <div className={`${PROGRESS_TRACK} h-6`}>
                        <div
                            className={PROGRESS_FILL}
                            style={{ width: `${progress}%` }}
                        ></div>
                    </div>
                    <div className="text-center text-sm text-muted italic">
                        {canAfford
                            ? t('rewards.current_goal.achieved')
                            : t('rewards.current_goal.points_needed', { points: goal.cost_points - currentPoints })
                        }
                    </div>
                </div>
            </div>
        </div>
    );
}

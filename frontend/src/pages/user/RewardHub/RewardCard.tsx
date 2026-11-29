import { useTranslation } from 'react-i18next';
import type { Reward } from '../../../types';
import { BUTTON_SECONDARY, BUTTON_SUCCESS, CARD, ICON_BUTTON, PROGRESS_FILL, PROGRESS_TRACK } from '../../../ui';

interface RewardCardProps {
    reward: Reward;
    affordable: boolean;
    isLocked: boolean;
    isCurrentGoal: boolean;
    isAdmin: boolean;
    progress: number;
    getTierBadge: (tier: number) => React.ReactNode;
    onSetGoal: (rewardId: number) => void;
    onRedeem: (reward: Reward) => void;
    onEdit: (reward: Reward) => void;
    onDelete: (reward: Reward) => void;
}

export default function RewardCard({
    reward,
    affordable,
    isLocked,
    isCurrentGoal,
    isAdmin,
    progress,
    getTierBadge,
    onSetGoal,
    onRedeem,
    onEdit,
    onDelete,
}: RewardCardProps) {
    const { t } = useTranslation();
    // One look per state (a goal before affordable), so no two border colours compete
    const state = isLocked ? 'cursor-default opacity-70 grayscale'
        : isCurrentGoal ? 'border-2 border-accent-3 bg-accent-3/10'
            : affordable ? 'animate-[affordable-glow_2s_ease-in-out_infinite] border-2 border-success/60 bg-success/5' : '';

    return (
        <div className={`${CARD} relative p-6 transition ${isLocked ? '' : 'hover:-translate-y-1 hover:shadow-card'} ${state}`}>
            {isLocked && (
                <div className="absolute top-1/2 left-1/2 z-10 flex -translate-x-1/2 -translate-y-1/2 items-center gap-2 rounded-[30px] bg-page/85 px-6 py-3 font-bold whitespace-nowrap text-ink shadow-card">
                    🔒 {t('rewards.card.locked_label', { tier: t(`rewards.tier_names.${reward.tier_level}`) })}
                </div>
            )}

            {isCurrentGoal && <div className="absolute -top-3 right-5 rounded-[20px] bg-[image:var(--primary-gradient)] px-4 py-1.5 text-xs font-semibold text-on-accent shadow-card">{t('rewards.card.goal_indicator')}</div>}

            <div className="mb-3 flex items-start justify-between gap-3">
                <h3 className="m-0 flex-1 text-xl font-bold text-ink">{reward.name}</h3>
                <div className="flex items-center gap-2">
                    {getTierBadge(reward.tier_level)}
                    {isAdmin && (
                        <div className="flex gap-1 rounded-xl bg-hover px-1.5 py-0.5">
                            <button
                                className={ICON_BUTTON}
                                onClick={() => onEdit(reward)}
                                title="Edit Reward"
                            >
                                ✏️
                            </button>
                            <button
                                className={ICON_BUTTON}
                                onClick={() => onDelete(reward)}
                                title="Delete Reward"
                            >
                                🗑️
                            </button>
                        </div>
                    )}
                </div>
            </div>

            <p className="mb-4 min-h-[60px] leading-normal text-muted">{reward.description || t('rewards.card.no_description')}</p>

            <div className="mb-4 flex items-center justify-between rounded-lg bg-surface p-3">
                <span className="text-sm text-muted">{t('rewards.card.cost_label')}</span>
                <span className="text-lg font-bold text-ink">{t('rewards.card.points_val', { points: reward.cost_points })}</span>
            </div>

            <div className="mb-4 flex items-center gap-3">
                <div className={`${PROGRESS_TRACK} h-3 flex-1`}>
                    <div
                        className={PROGRESS_FILL}
                        style={{ width: `${progress}%` }}
                    ></div>
                </div>
                <span className="min-w-[45px] text-right text-sm font-semibold text-muted">{progress}%</span>
            </div>

            {!isCurrentGoal && (
                <button
                    className={`${BUTTON_SECONDARY} w-full`}
                    onClick={() => onSetGoal(reward.id)}
                >
                    {t('rewards.card.set_goal_button')}
                </button>
            )}

            {affordable && !isLocked && (
                <button
                    className={`${BUTTON_SUCCESS} mt-2 w-full`}
                    onClick={() => onRedeem(reward)}
                >
                    🎉 {t('rewards.redeem_button')}
                </button>
            )}

            {affordable && !isLocked && (
                // On the card's top edge, as the goal's badge: at the bottom it covered the Redeem button
                <div className="absolute -top-3 left-5 rounded-xl bg-success px-3 py-1 text-xs font-semibold text-page shadow-card">{t('rewards.card.can_afford_badge')}</div>
            )}
        </div>
    );
}

import { useTranslation } from 'react-i18next';
import type { User, Reward } from '../../types';
import PersonAvatar from '../PersonAvatar';
import { BUTTON_SUCCESS, CARD, CARD_GRID, EMPTY, EMPTY_ICON, FADE_IN } from '../../ui';

export interface RedeemTabProps {
    users: User[];
    rewards: Reward[];
    redeeming: boolean;
    handleRedeemClick: (reward: Reward) => void;
}

export default function RedeemTab({
    users,
    rewards,
    redeeming,
    handleRedeemClick,
}: RedeemTabProps) {
    const { t } = useTranslation();

    const getAffordableRewards = (user: User) => {
        return rewards.filter(r => user.current_points >= r.cost_points);
    };

    return (
        <div className={FADE_IN}>
            {users.map(user => {
                const affordable = getAffordableRewards(user);
                if (affordable.length === 0) return null;

                return (
                    <div key={user.id} className="mb-8">
                        <h3 className="mb-4 flex items-center gap-2 border-b border-line pb-2 text-[1.17em] font-bold text-ink">
                            <PersonAvatar user={user} />
                            {user.nickname}
                            <span className="ml-3 rounded-[20px] bg-warning/15 px-3 py-1 text-[0.9rem] text-ink">💎 {user.current_points} {t('common.pts', 'pts')}</span>
                        </h3>
                        <div className={CARD_GRID}>
                            {affordable.map(reward => (
                                <div key={reward.id} className={`${CARD} flex min-h-[120px] flex-col justify-between p-6`}>
                                    <div>
                                        <h4 className="mb-2 text-[1.2rem] font-bold">{reward.name}</h4>
                                        {reward.description && (
                                            <p className="mb-3 text-[0.9rem] text-muted">{reward.description}</p>
                                        )}
                                        <div className="text-[1.1rem] font-bold text-warning">
                                            💰 {reward.cost_points} {t('common.pts', 'pts')}
                                        </div>
                                    </div>
                                    <button
                                        className={`${BUTTON_SUCCESS} mt-4`}
                                        disabled={redeeming}
                                        onClick={() => handleRedeemClick(reward)}
                                    >
                                        {t('dashboard.redeemReward', '🎁 Redeem')}
                                    </button>
                                </div>
                            ))}
                        </div>
                    </div>
                );
            })}

            {users.every(u => getAffordableRewards(u).length === 0) && (
                <div className={EMPTY}>
                    <div className={EMPTY_ICON}>😢</div>
                    <h3>{t('dashboard.noAffordableRewardsTitle', 'No affordable rewards yet')}</h3>
                    <p>{t('dashboard.noAffordableRewardsDesc', 'Complete more tasks to earn points!')}</p>
                </div>
            )}
        </div>
    );
}

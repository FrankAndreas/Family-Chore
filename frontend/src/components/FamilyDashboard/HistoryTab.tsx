import React from 'react';
import { useTranslation } from 'react-i18next';
import type { User, Transaction } from '../../types';
import PersonAvatar from '../PersonAvatar';
import { BADGE_SUCCESS, BADGE_WARNING, BUTTON_SECONDARY, CARD, EMPTY, EMPTY_ICON, FADE_IN, FILTER, FILTERS, FILTER_SEARCH, OPTION, TABLE, TABLE_WRAP } from '../../ui';

export interface HistoryTabProps {
    users: User[];
    transactions: Transaction[];
    refreshTransactions: (filters: Record<string, unknown>, reset: boolean) => void;
    searchTerm: string;
    setSearchTerm: React.Dispatch<React.SetStateAction<string>>;
    hasMoreHistory: boolean;
    loadMoreHistory: () => void;
}

export default function HistoryTab({
    users,
    transactions,
    refreshTransactions,
    searchTerm,
    setSearchTerm,
    hasMoreHistory,
    loadMoreHistory,
}: HistoryTabProps) {
    const { t } = useTranslation();

    const formatDate = (dateString: string) => {
        return new Date(dateString).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
    };

    const historyUser = (userId: number) => users.find(u => u.id === userId);

    const getUserName = (userId: number) => {
        return users.find(u => u.id === userId)?.nickname || `User #${userId}`;
    };

    return (
        <div className={FADE_IN}>
            <div className={`${CARD} p-8`}>
                <h2 className="mb-6 text-xl font-bold">📜 {t('dashboard.recentActivity', 'Recent Activity')}</h2>

                {/* Filters */}
                <div className={FILTERS}>
                    <select
                        onChange={(e) => refreshTransactions({ user_id: e.target.value ? Number(e.target.value) : undefined }, true)}
                        className={FILTER}
                        aria-label={t('admin.filterUser', 'Whose activity')}
                    >
                        <option className={OPTION} value="">{t('dashboard.allUsers', 'All Users')}</option>
                        {users.map(u => <option className={OPTION} key={u.id} value={u.id}>{u.nickname}</option>)}
                    </select>

                    <select
                        onChange={(e) => refreshTransactions({ txn_type: e.target.value || undefined }, true)}
                        className={FILTER}
                        aria-label={t('admin.filterType', 'Kind of activity')}
                    >
                        <option className={OPTION} value="">{t('dashboard.allActivity', 'All Activity')}</option>
                        <option className={OPTION} value="EARN">{t('dashboard.earned', 'Earned')}</option>
                        <option className={OPTION} value="REDEEM">{t('dashboard.redeemed', 'Redeemed')}</option>
                    </select>

                    <input
                        type="text"
                        placeholder={t('dashboard.search', 'Search...')}
                        onChange={(e) => setSearchTerm(e.target.value)}
                        className={FILTER_SEARCH}
                        aria-label={t('dashboard.search', 'Search...')}
                        value={searchTerm}
                    />
                </div>

                {transactions.length === 0 ? (
                    <div className={EMPTY}>
                        <div className={EMPTY_ICON}>📭</div>
                        <h3>{t('dashboard.noHistoryFound', 'No History Found')}</h3>
                        <p>{t('dashboard.noActivityMatchingFilters', 'No recent activity matching your filters.')}</p>
                    </div>
                ) : (
                    <div className={TABLE_WRAP} tabIndex={0} role="region" aria-label={t('dashboard.recentActivity', 'Recent Activity')}>
                        <table className={TABLE}>
                            <thead>
                                <tr>
                                    <th>{t('history.time')}</th>
                                    <th>{t('history.who')}</th>
                                    <th>{t('history.action')}</th>
                                    <th>{t('history.points')}</th>
                                    <th>{t('history.details')}</th>
                                </tr>
                            </thead>
                            <tbody>
                                {transactions.map(tx => (
                                    <tr key={tx.id}>
                                        <td>{formatDate(tx.timestamp)}</td>
                                        <td>
                                            <span className="flex items-center gap-2">
                                                {historyUser(tx.user_id) && <PersonAvatar user={historyUser(tx.user_id)!} />}
                                                <strong>{getUserName(tx.user_id)}</strong>
                                            </span>
                                        </td>
                                        <td>
                                            <span className={tx.type === 'EARN' ? BADGE_SUCCESS : BADGE_WARNING}>
                                                <span aria-hidden="true">{tx.type === 'EARN' ? '📈 ' : '📉 '}</span>{tx.type === 'EARN' ? t('dashboard.earnType', 'EARN') : t('dashboard.redeemType', 'REDEEM')}
                                            </span>
                                        </td>
                                        <td className={`font-semibold ${tx.awarded_points >= 0 ? 'text-success' : 'text-danger'}`}>
                                            {tx.awarded_points > 0 ? '+' : ''}{tx.awarded_points}
                                        </td>
                                        <td>
                                            {tx.description || (tx.type === 'EARN' ? t('dashboard.completedTaskDef', 'Completed task') : t('dashboard.redeemedRewardDef', 'Redeemed reward'))}
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                        {hasMoreHistory && (
                            <div className="py-4 text-center">
                                <button className={BUTTON_SECONDARY} onClick={loadMoreHistory}>
                                    {t('dashboard.loadMore', 'Load More')}
                                </button>
                            </div>
                        )}
                    </div>
                )}
            </div>
        </div>
    );
}

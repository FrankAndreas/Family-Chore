import React, { useState, useEffect, useCallback, useMemo } from 'react';
import { useNavigate } from 'react-router-dom';
import { getUsersAdmin, getTasks, triggerDailyReset, getAllTransactions, getReviewQueue, reviewTask } from '../../api';
import type { User, Task, Transaction, TransactionFilters, TaskInstance } from '../../types';
import { useTranslation } from 'react-i18next';
import { SkeletonLoader } from '../../components/SkeletonLoader';
import { useToast } from '../../context/ToastContext';
import { useDebounce } from '../../hooks/useDebounce';
import Modal from '../../components/Modal';
import { SECTIONS, BADGE_SUCCESS, BADGE_WARNING, BUTTON, BUTTON_DANGER, BUTTON_SECONDARY, CARD, CHIP, EMPTY, FIELD, FILTER, FILTERS, FILTER_SEARCH, OPTION, PAGE, PAGE_HEADER, PAGE_SUBTITLE, PAGE_TITLE, SECTION, SECTION_TITLE, TABLE, TABLE_WRAP } from '../../ui';

const STATS = 'mb-12 grid grid-cols-[repeat(auto-fit,minmax(240px,1fr))] gap-8';

const AdminDashboard: React.FC = () => {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const [users, setUsers] = useState<User[]>([]);
    const [tasks, setTasks] = useState<Task[]>([]);
    const [transactions, setTransactions] = useState<Transaction[]>([]);
    const [reviewQueue, setReviewQueue] = useState<TaskInstance[]>([]);
    const [loading, setLoading] = useState(true);
    const [resetting, setResetting] = useState(false);
    const [reviewingId, setReviewingId] = useState<number | null>(null);
    const { showToast } = useToast();

    // Rejection modal state
    const [rejectModal, setRejectModal] = useState<{ instanceId: number; show: boolean } | null>(null);
    const [rejectReason, setRejectReason] = useState('');

    const [searchTerm, setSearchTerm] = useState('');
    const debouncedSearch = useDebounce(searchTerm, 300);
    const [filters, setFilters] = useState<TransactionFilters>({});
    const [txPage, setTxPage] = useState(0);
    const TX_PAGE_SIZE = 10;

    // Search is derived from the debounced input rather than copied into filters by an effect
    const txFilters = useMemo<TransactionFilters>(
        () => ({ ...filters, search: debouncedSearch || undefined }),
        [filters, debouncedSearch]
    );

    // Back to the first page whenever the search term settles on a new value
    const [pagedSearch, setPagedSearch] = useState(debouncedSearch);
    if (debouncedSearch !== pagedSearch) {
        setPagedSearch(debouncedSearch);
        setTxPage(0);
    }

    const loadDashboard = useCallback(() => Promise.all([
        getUsersAdmin(),
        getTasks(),
        getAllTransactions({ limit: 50, ...txFilters }),
        getReviewQueue()
    ]), [txFilters]);

    const applyDashboard = useCallback(
        ([usersRes, tasksRes, transactionsRes, reviewRes]: Awaited<ReturnType<typeof loadDashboard>>) => {
            setUsers(usersRes.data);
            setTasks(tasksRes.data);
            setTransactions(transactionsRes.data);
            setReviewQueue(reviewRes.data);
        }, []);

    const fetchData = async () => {
        try {
            applyDashboard(await loadDashboard());
        } catch (err) {
            console.error('Failed to fetch dashboard data', err);
        }
    };

    useEffect(() => {
        let ignore = false;
        loadDashboard()
            .then((data) => {
                if (!ignore) applyDashboard(data);
            })
            .catch((err) => console.error('Failed to fetch dashboard data', err))
            .finally(() => {
                if (!ignore) setLoading(false);
            });
        return () => {
            ignore = true;
        };
    }, [loadDashboard, applyDashboard]);

    const handleDailyReset = async () => {
        setResetting(true);
        try {
            await triggerDailyReset();
            showToast('Daily reset completed! Task instances generated.', 'success');
        } catch (err) {
            console.error('Failed to trigger daily reset', err);
            showToast('Failed to trigger daily reset', 'error');
        } finally {
            setResetting(false);
        }
    };

    const handleApprove = async (instanceId: number) => {
        setReviewingId(instanceId);
        try {
            await reviewTask(instanceId, true, undefined);
            showToast('Task approved and points awarded!', 'success');
            fetchData();
        } catch (err) {
            console.error('Failed to approve task', err);
            showToast('Failed to submit review.', 'error');
        } finally {
            setReviewingId(null);
        }
    };

    const handleRejectClick = (instanceId: number) => {
        setRejectModal({ instanceId, show: true });
        setRejectReason('');
    };

    const handleRejectConfirm = async () => {
        if (!rejectModal) return;
        setReviewingId(rejectModal.instanceId);
        try {
            await reviewTask(rejectModal.instanceId, false, rejectReason || undefined);
            showToast('Task rejected.', 'success');
            setRejectModal(null);
            fetchData();
        } catch (err) {
            console.error('Failed to reject task', err);
            showToast('Failed to submit review.', 'error');
        } finally {
            setReviewingId(null);
        }
    };

    const formatDate = (dateString: string) => {
        return new Date(dateString).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
    };

    const getUserName = (userId: number) => {
        return users.find(u => u.id === userId)?.nickname || `User #${userId}`;
    };

    if (loading) {
        return (
            <div className={PAGE}>
                <header className={PAGE_HEADER}>
                    <SkeletonLoader type="title" className="mb-2" />
                    <SkeletonLoader type="text" className="w-64" />
                </header>
                <div className={STATS}>
                    <SkeletonLoader type="stat" count={4} />
                </div>
                <div className={SECTIONS}>
                    <div className={SECTION}>
                        <SkeletonLoader type="title" className="mb-4" />
                        <div className="flex flex-col gap-3">
                            <SkeletonLoader type="card" count={3} />
                        </div>
                    </div>
                    <div className={SECTION}>
                        <SkeletonLoader type="title" className="mb-4" />
                        <div className="flex flex-col gap-3">
                            <SkeletonLoader type="text" count={5} />
                        </div>
                    </div>
                </div>
            </div>
        );
    }

    // Calculate stats
    const totalUsers = users.length;
    const totalTasks = tasks.length;
    const totalPoints = users.reduce((sum, user) => sum + user.lifetime_points, 0);
    const totalCurrentPoints = users.reduce((sum, user) => sum + user.current_points, 0);

    return (
        <div className={PAGE}>
            <header className={PAGE_HEADER}>
                <h1 className={PAGE_TITLE}>Admin Dashboard</h1>
                <p className={PAGE_SUBTITLE}>{t('dashboard.subtitle', 'Overview of family performance and system status')}</p>
            </header>

            <div className={STATS}>
                <div className={`${CARD} flex items-center gap-8 p-8 transition-transform hover:-translate-y-1`}>
                    <div className="flex h-16 w-16 shrink-0 items-center justify-center rounded-full bg-hover text-[2.5rem]">👥</div>
                    <div>
                        <h2 className="mb-2 text-sm font-semibold uppercase tracking-[0.5px] text-muted">Total Users</h2>
                        <p className="text-2xl font-bold text-ink">{totalUsers}</p>
                    </div>
                </div>
                <div className={`${CARD} flex items-center gap-8 p-8 transition-transform hover:-translate-y-1`}>
                    <div className="flex h-16 w-16 shrink-0 items-center justify-center rounded-full bg-hover text-[2.5rem]">📋</div>
                    <div>
                        <h2 className="mb-2 text-sm font-semibold uppercase tracking-[0.5px] text-muted">Active Tasks</h2>
                        <p className="text-2xl font-bold text-ink">{totalTasks}</p>
                    </div>
                </div>
                <div className={`${CARD} flex items-center gap-8 p-8 transition-transform hover:-translate-y-1`}>
                    <div className="flex h-16 w-16 shrink-0 items-center justify-center rounded-full bg-hover text-[2.5rem]">💰</div>
                    <div>
                        <h2 className="mb-2 text-sm font-semibold uppercase tracking-[0.5px] text-muted">Current Points</h2>
                        <p className="text-2xl font-bold text-ink">{totalCurrentPoints.toLocaleString()}</p>
                    </div>
                </div>
                <div className={`${CARD} flex items-center gap-8 p-8 transition-transform hover:-translate-y-1`}>
                    <div className="flex h-16 w-16 shrink-0 items-center justify-center rounded-full bg-hover text-[2.5rem]">🏆</div>
                    <div>
                        <h2 className="mb-2 text-sm font-semibold uppercase tracking-[0.5px] text-muted">Lifetime Points</h2>
                        <p className="text-2xl font-bold text-ink">{totalPoints.toLocaleString()}</p>
                    </div>
                </div>
            </div>

            <div className={SECTIONS}>
                <div className={SECTION}>
                    <h2 className={SECTION_TITLE}>Top Performers</h2>
                    <div className="flex flex-col gap-4">
                        {[...users]
                            .sort((a, b) => b.current_points - a.current_points)
                            .slice(0, 5)
                            .map((user, index) => (
                                <div key={user.id} className="flex items-center gap-6 rounded-control border border-line bg-surface p-4 hover:bg-hover">
                                    <span className="min-w-10 text-lg font-bold text-warning">#{index + 1}</span>
                                    <span className="flex-1 font-semibold">{user.nickname}</span>
                                    <span className={CHIP}>{user.role.name}</span>
                                    <span className="font-bold text-accent-3">{user.current_points} pts</span>
                                </div>
                            ))}
                        {users.length === 0 && (
                            <div className={EMPTY}>
                                <p>No users yet. Create some users to get started!</p>
                            </div>
                        )}
                    </div>
                </div>

                <div className={SECTION}>
                    <h2 className={SECTION_TITLE}>Quick Actions</h2>
                    <div className="flex flex-col gap-6">
                        <button
                            className={BUTTON}
                            onClick={() => navigate('/admin/tasks')}
                        >
                            📋 Create Task
                        </button>
                        <button
                            className={BUTTON_SECONDARY}
                            onClick={() => navigate('/admin/users')}
                        >
                            👥 Add User
                        </button>
                        <button
                            className={BUTTON_SECONDARY}
                            onClick={handleDailyReset}
                            disabled={resetting}
                        >
                            {resetting ? '⏳ Resetting...' : '🔄 Daily Reset'}
                        </button>
                    </div>
                </div>
            </div>

            {reviewQueue.length > 0 && (
                <div className={`${SECTION} mt-8`}>
                    <h2 className={SECTION_TITLE}>📸 Review Queue</h2>
                    <div className="flex flex-col gap-6">
                        {reviewQueue.map(instance => (
                            <div key={instance.id} className="flex items-center justify-between gap-8 rounded-control border border-line bg-surface p-8 hover:bg-hover max-md:flex-col max-md:items-stretch">
                                <div className="flex-1">
                                    <h3 className="mb-2 text-lg font-bold">{instance.task?.name || `Task #${instance.task_id}`}</h3>
                                    <p className="text-sm text-muted">Completed by: {getUserName(instance.user_id)}</p>
                                    {instance.completion_photo_url && (
                                        <div className="mt-2.5">
                                            <a href={instance.completion_photo_url} target="_blank" rel="noopener noreferrer" className={`${BUTTON_SECONDARY} no-underline`}>
                                                View Photo 🖼️
                                            </a>
                                        </div>
                                    )}
                                </div>
                                <div className="flex gap-2.5">
                                    <button
                                        className={BUTTON}
                                        onClick={() => handleApprove(instance.id)}
                                        disabled={reviewingId === instance.id}
                                    >
                                        ✅ Approve
                                    </button>
                                    <button
                                        className={BUTTON_DANGER}
                                        onClick={() => handleRejectClick(instance.id)}
                                        disabled={reviewingId === instance.id}
                                    >
                                        ❌ Reject
                                    </button>
                                </div>
                            </div>
                        ))}
                    </div>
                </div>
            )}

            <div className={`${SECTION} mt-8`}>
                <h2 className={SECTION_TITLE}>📜 Global Activity Log</h2>

                {/* Filters */}
                <div className={FILTERS}>
                    <select
                        onChange={(e) => setFilters((prev: TransactionFilters) => ({ ...prev, user_id: e.target.value ? Number(e.target.value) : undefined }))}
                        className={FILTER}
                        aria-label={t('admin.filterUser', 'Whose activity')}
                        value={filters.user_id || ''}
                    >
                        <option className={OPTION} value="">All Users</option>
                        {users.map(u => <option className={OPTION} key={u.id} value={u.id}>{u.nickname}</option>)}
                    </select>

                    <select
                        onChange={(e) => setFilters((prev: TransactionFilters) => ({ ...prev, txn_type: e.target.value || undefined }))}
                        className={FILTER}
                        aria-label={t('admin.filterType', 'Kind of activity')}
                        value={filters.txn_type || ''}
                    >
                        <option className={OPTION} value="">All Activity</option>
                        <option className={OPTION} value="EARN">Earned</option>
                        <option className={OPTION} value="REDEEM">Redeemed</option>
                    </select>

                    <input
                        type="text"
                        placeholder="Search description..."
                        onChange={(e) => setSearchTerm(e.target.value)}
                        className={FILTER_SEARCH}
                        aria-label="Search description"
                        value={searchTerm}
                    />
                </div>

                {transactions.length === 0 ? (
                    <div className={EMPTY}>
                        <p>No recent activity matching your filters.</p>
                    </div>
                ) : (() => {
                    const pageStart = txPage * TX_PAGE_SIZE;
                    const paginated = transactions.slice(pageStart, pageStart + TX_PAGE_SIZE);
                    const totalPages = Math.ceil(transactions.length / TX_PAGE_SIZE);
                    return (
                        <>
                            <div className={TABLE_WRAP} tabIndex={0} role="region" aria-label="Activity log">
                                <table className={TABLE}>
                                    <thead>
                                        <tr>
                                            <th>Date</th>
                                            <th>User</th>
                                            <th>Action</th>
                                            <th>Points</th>
                                            <th>Details</th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {paginated.map(tx => (
                                            <tr key={tx.id}>
                                                <td>{formatDate(tx.timestamp)}</td>
                                                <td>{getUserName(tx.user_id)}</td>
                                                <td>
                                                    <span className={tx.type === 'EARN' ? BADGE_SUCCESS : BADGE_WARNING}>
                                                        {tx.type}
                                                    </span>
                                                </td>
                                                <td className={`font-semibold ${tx.awarded_points >= 0 ? 'text-success' : 'text-danger'}`}>
                                                    {tx.awarded_points > 0 ? '+' : ''}{tx.awarded_points}
                                                </td>
                                                <td>
                                                    {tx.description || (tx.type === 'EARN' ?
                                                        `Task Completion (Base: ${tx.base_points_value})` :
                                                        'Reward Redemption')}
                                                </td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                            {totalPages > 1 && (
                                <div className="mt-4 flex items-center justify-center gap-4">
                                    <button
                                        className={BUTTON_SECONDARY}
                                        onClick={() => setTxPage(p => p - 1)}
                                        disabled={txPage === 0}
                                    >
                                        ← Prev
                                    </button>
                                    <span className="min-w-16 text-center text-sm text-muted">
                                        {txPage + 1} / {totalPages}
                                    </span>
                                    <button
                                        className={BUTTON_SECONDARY}
                                        onClick={() => setTxPage(p => p + 1)}
                                        disabled={txPage >= totalPages - 1}
                                    >
                                        Next →
                                    </button>
                                </div>
                            )}
                        </>
                    );
                })()}
            </div>

            {/* Rejection Reason Modal */}
            <Modal isOpen={!!rejectModal?.show} onClose={() => setRejectModal(null)} title="Reject Task" size="small">
                <label htmlFor="rejectReason" className="mb-3 block">Please provide a reason for rejecting this task:</label>
                <textarea
                    id="rejectReason"
                    value={rejectReason}
                    onChange={(e) => setRejectReason(e.target.value)}
                    placeholder="Reason for rejection (optional)"
                    rows={3}
                    className={`${FIELD} mb-4`}
                />
                <div className="flex justify-end gap-2.5">
                    <button
                        className={BUTTON_SECONDARY}
                        onClick={() => setRejectModal(null)}
                        disabled={reviewingId !== null}
                    >
                        Cancel
                    </button>
                    <button
                        className={BUTTON_DANGER}
                        onClick={handleRejectConfirm}
                        disabled={reviewingId !== null}
                    >
                        {reviewingId !== null ? 'Rejecting...' : 'Confirm Rejection'}
                    </button>
                </div>
            </Modal>
        </div>
    );
};

export default AdminDashboard;

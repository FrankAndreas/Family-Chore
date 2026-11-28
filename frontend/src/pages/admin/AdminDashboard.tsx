import React, { useState, useEffect, useCallback, useMemo } from 'react';
import { useNavigate } from 'react-router-dom';
import { getUsersAdmin, getTasks, triggerDailyReset, getAllTransactions, getReviewQueue, reviewTask } from '../../api';
import type { User, Task, Transaction, TransactionFilters, TaskInstance } from '../../types';
import { useTranslation } from 'react-i18next';
import { SkeletonLoader } from '../../components/SkeletonLoader';
import { useToast } from '../../context/ToastContext';
import { useDebounce } from '../../hooks/useDebounce';
import '../../styles/SharedDashboard.css';
import './Dashboard.css';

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
            <div className="page-container fade-in">
                <header className="page-header mb-xl">
                    <SkeletonLoader type="title" className="mb-2" />
                    <SkeletonLoader type="text" className="w-64" />
                </header>
                <div className="stats-grid mb-xl">
                    <SkeletonLoader type="stat" count={4} />
                </div>
                <div className="dashboard-sections">
                    <div className="section glass-card">
                        <SkeletonLoader type="title" className="mb-4" />
                        <div className="flex flex-col gap-3">
                            <SkeletonLoader type="card" count={3} />
                        </div>
                    </div>
                    <div className="section glass-card">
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
        <div className="page-container fade-in">
            <header className="page-header">
                <h1 className="page-title">Admin Dashboard</h1>
                <p className="page-subtitle">{t('dashboard.subtitle', 'Overview of family performance and system status')}</p>
            </header>

            <div className="stats-grid">
                <div className="stat-card glass-panel">
                    <div className="stat-icon">👥</div>
                    <div className="stat-content">
                        <h2>Total Users</h2>
                        <p className="stat-value">{totalUsers}</p>
                    </div>
                </div>
                <div className="stat-card glass-panel">
                    <div className="stat-icon">📋</div>
                    <div className="stat-content">
                        <h2>Active Tasks</h2>
                        <p className="stat-value">{totalTasks}</p>
                    </div>
                </div>
                <div className="stat-card glass-panel">
                    <div className="stat-icon">💰</div>
                    <div className="stat-content">
                        <h2>Current Points</h2>
                        <p className="stat-value">{totalCurrentPoints.toLocaleString()}</p>
                    </div>
                </div>
                <div className="stat-card glass-panel">
                    <div className="stat-icon">🏆</div>
                    <div className="stat-content">
                        <h2>Lifetime Points</h2>
                        <p className="stat-value">{totalPoints.toLocaleString()}</p>
                    </div>
                </div>
            </div>

            <div className="dashboard-sections">
                <div className="section glass-panel">
                    <h2>Top Performers</h2>
                    <div className="leaderboard">
                        {[...users]
                            .sort((a, b) => b.current_points - a.current_points)
                            .slice(0, 5)
                            .map((user, index) => (
                                <div key={user.id} className="leaderboard-item">
                                    <span className="rank">#{index + 1}</span>
                                    <span className="name">{user.nickname}</span>
                                    <span className="role-badge">{user.role.name}</span>
                                    <span className="points">{user.current_points} pts</span>
                                </div>
                            ))}
                        {users.length === 0 && (
                            <div className="empty-state">
                                <p>No users yet. Create some users to get started!</p>
                            </div>
                        )}
                    </div>
                </div>

                <div className="section glass-panel">
                    <h2>Quick Actions</h2>
                    <div className="action-buttons">
                        <button
                            className="btn btn-primary"
                            onClick={() => navigate('/admin/tasks')}
                        >
                            📋 Create Task
                        </button>
                        <button
                            className="btn btn-secondary"
                            onClick={() => navigate('/admin/users')}
                        >
                            👥 Add User
                        </button>
                        <button
                            className="btn btn-secondary"
                            onClick={handleDailyReset}
                            disabled={resetting}
                        >
                            {resetting ? '⏳ Resetting...' : '🔄 Daily Reset'}
                        </button>
                    </div>
                </div>
            </div>

            {reviewQueue.length > 0 && (
                <div className="section glass-panel full-width">
                    <h2>📸 Review Queue</h2>
                    <div className="tasks-list">
                        {reviewQueue.map(instance => (
                            <div key={instance.id} className="task-item-card">
                                <div className="task-item-content">
                                    <h3>{instance.task?.name || `Task #${instance.task_id}`}</h3>
                                    <p className="task-description">Completed by: {getUserName(instance.user_id)}</p>
                                    <div className="task-meta-info" style={{ marginTop: '10px' }}>
                                        {instance.completion_photo_url && (
                                            <a href={instance.completion_photo_url} target="_blank" rel="noopener noreferrer" className="btn btn-secondary">
                                                View Photo 🖼️
                                            </a>
                                        )}
                                    </div>
                                </div>
                                <div style={{ display: 'flex', gap: '10px' }}>
                                    <button
                                        className="btn btn-primary"
                                        onClick={() => handleApprove(instance.id)}
                                        disabled={reviewingId === instance.id}
                                    >
                                        ✅ Approve
                                    </button>
                                    <button
                                        className="btn btn-danger"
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

            <div className="section glass-panel full-width">
                <h2>📜 Global Activity Log</h2>

                {/* Filters */}
                <div className="filters-bar">
                    <select
                        onChange={(e) => setFilters((prev: TransactionFilters) => ({ ...prev, user_id: e.target.value ? Number(e.target.value) : undefined }))}
                        className="filter-select"
                        aria-label={t('admin.filterUser', 'Whose activity')}
                        value={filters.user_id || ''}
                    >
                        <option value="">All Users</option>
                        {users.map(u => <option key={u.id} value={u.id}>{u.nickname}</option>)}
                    </select>

                    <select
                        onChange={(e) => setFilters((prev: TransactionFilters) => ({ ...prev, txn_type: e.target.value || undefined }))}
                        className="filter-select"
                        aria-label={t('admin.filterType', 'Kind of activity')}
                        value={filters.txn_type || ''}
                    >
                        <option value="">All Activity</option>
                        <option value="EARN">Earned</option>
                        <option value="REDEEM">Redeemed</option>
                    </select>

                    <input
                        type="text"
                        placeholder="Search description..."
                        onChange={(e) => setSearchTerm(e.target.value)}
                        className="filter-input"
                        value={searchTerm}
                    />
                </div>

                {transactions.length === 0 ? (
                    <div className="empty-state">
                        <p>No recent activity matching your filters.</p>
                    </div>
                ) : (() => {
                    const pageStart = txPage * TX_PAGE_SIZE;
                    const paginated = transactions.slice(pageStart, pageStart + TX_PAGE_SIZE);
                    const totalPages = Math.ceil(transactions.length / TX_PAGE_SIZE);
                    return (
                        <>
                            <div className="table-container">
                                <table className="data-table">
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
                                                    <span className={`badge ${tx.type === 'EARN' ? 'badge-success' : 'badge-warning'}`}>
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
                                <div className="pagination-bar">
                                    <button
                                        className="btn btn-secondary"
                                        onClick={() => setTxPage(p => p - 1)}
                                        disabled={txPage === 0}
                                    >
                                        ← Prev
                                    </button>
                                    <span className="pagination-info">
                                        {txPage + 1} / {totalPages}
                                    </span>
                                    <button
                                        className="btn btn-secondary"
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
            {rejectModal && rejectModal.show && (
                <div className="modal-overlay" onClick={() => setRejectModal(null)}>
                    <div className="modal-content glass-panel" onClick={e => e.stopPropagation()}>
                        <h2>Reject Task</h2>
                        <p>Please provide a reason for rejecting this task:</p>
                        <textarea
                            value={rejectReason}
                            onChange={(e) => setRejectReason(e.target.value)}
                            placeholder="Reason for rejection (optional)"
                            rows={3}
                            className="filter-input"
                            style={{ width: '100%', marginBottom: '16px' }}
                        />
                        <div className="modal-actions" style={{ display: 'flex', gap: '10px', justifyContent: 'flex-end' }}>
                            <button
                                className="btn btn-secondary"
                                onClick={() => setRejectModal(null)}
                                disabled={reviewingId !== null}
                            >
                                Cancel
                            </button>
                            <button
                                className="btn btn-danger"
                                onClick={handleRejectConfirm}
                                disabled={reviewingId !== null}
                            >
                                {reviewingId !== null ? 'Rejecting...' : 'Confirm Rejection'}
                            </button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
};

export default AdminDashboard;

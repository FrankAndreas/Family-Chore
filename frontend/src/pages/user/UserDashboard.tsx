import React, { useState, useEffect, useMemo, useCallback } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useUser } from '../../context/UserContext';
import { useTranslation } from 'react-i18next';
import { getUserDailyTasks, completeTask, getTasks, getUserTransactions, uploadTaskPhoto } from '../../api';
import type { TaskInstance, Task, Transaction, TransactionFilters } from '../../types';
import { SkeletonLoader } from '../../components/SkeletonLoader';
import PersonAvatar from '../../components/PersonAvatar';
import { assigneeEdge } from '../../personColor';
import PhotoDropzone from '../../components/PhotoDropzone';
import { useToast } from '../../context/ToastContext';
import { useDebounce } from '../../hooks/useDebounce';
import { useSwipeTabs } from '../../hooks/useSwipeTabs';
import { BADGE_SUCCESS, BADGE_WARNING, BUTTON, BUTTON_SECONDARY, EMPTY, EMPTY_ICON, FILTER, FILTERS, FILTER_SEARCH, OPTION, PAGE, PAGE_HEADER, PAGE_SUBTITLE, PAGE_TITLE, PILL, SECTION, SECTIONS, SECTION_TITLE, TABLE, TABLE_WRAP, TAB_ACTIVE, TAB_IDLE, TONE_SUCCESS, TONE_WARNING } from '../../ui';

// Extended TaskInstance with task details
interface TaskInstanceWithDetails extends TaskInstance {
    taskDetails?: Task;
}

// PhotoPreview component moved to PhotoDropzone.tsx

const HISTORY_PAGE_SIZE = 50;

const UserDashboard: React.FC = () => {
    const { t } = useTranslation();
    const { currentUser, refreshUser } = useUser();
    const [tasks, setTasks] = useState<TaskInstanceWithDetails[]>([]);
    const [transactions, setTransactions] = useState<Transaction[]>([]);
    // The tab shown is in the address (?tab=history), so the breadcrumb names it and a reload keeps it
    const [params, setParams] = useSearchParams();
    const activeTab: 'tasks' | 'history' = params.get('tab') === 'history' ? 'history' : 'tasks';
    const setActiveTab = useCallback((tab: 'tasks' | 'history') => {
        setParams(tab === 'history' ? { tab: 'history' } : {}, { replace: true });
    }, [setParams]);
    const TABS = ['tasks', 'history'] as const;
    const swipeHandlers = useSwipeTabs(TABS, activeTab, setActiveTab as (tab: string) => void);
    const [historyPage, setHistoryPage] = useState(1);
    const [hasMoreHistory, setHasMoreHistory] = useState(true);
    const [completingId, setCompletingId] = useState<number | null>(null);
    const [photoUrls, setPhotoUrls] = useState<Record<number, File | null>>({});
    const { showToast } = useToast();

    const [searchTerm, setSearchTerm] = useState('');
    const debouncedSearch = useDebounce(searchTerm, 300);
    const [filters, setFilters] = useState<TransactionFilters>({});
    const txFilters = useMemo<TransactionFilters>(
        () => ({ ...filters, search: debouncedSearch || undefined }),
        [filters, debouncedSearch]
    );

    // Bumped to reload the task list after completing a task
    const [tasksVersion, setTasksVersion] = useState(0);

    // Restart history paging whenever the tab or the history filters change
    const historyQuery = `${activeTab}|${JSON.stringify(txFilters)}`;
    const [pagedQuery, setPagedQuery] = useState(historyQuery);
    if (historyQuery !== pagedQuery) {
        setPagedQuery(historyQuery);
        setHistoryPage(1);
    }

    // Identifies the data the current view needs; loading until that request has finished
    const requestKey = activeTab === 'tasks'
        ? `tasks|${tasksVersion}`
        : `${historyQuery}|${historyPage}`;
    const [loadedKey, setLoadedKey] = useState<string | null>(null);
    const loading = loadedKey !== requestKey;

    // Removed redundant effect for resolving photoUrls memory leaks because PhotoPreview handles it.

    useEffect(() => {
        let ignore = false;
        const userId = currentUser.id;

        const request = activeTab === 'tasks'
            // Fetch both task instances and task templates
            ? Promise.all([getUserDailyTasks(userId), getTasks()]).then(([instancesRes, templatesRes]) => {
                if (ignore) return;
                const instances: TaskInstance[] = instancesRes.data;
                const templates: Task[] = templatesRes.data;

                // Merge instances with their task details
                const instancesWithDetails = instances.map(instance => ({
                    ...instance,
                    taskDetails: templates.find(t => t.id === instance.task_id)
                }));
                // Only show PENDING or IN_REVIEW tasks on the dashboard actively
                setTasks(instancesWithDetails.filter(t => t.status === 'PENDING' || t.status === 'IN_REVIEW'));
            })
            : getUserTransactions(userId, {
                skip: (historyPage - 1) * HISTORY_PAGE_SIZE,
                limit: HISTORY_PAGE_SIZE,
                ...txFilters
            }).then((transactionsRes) => {
                if (ignore) return;
                // Page 1 replaces the list; later pages append to it
                setTransactions(prev => historyPage === 1 ? transactionsRes.data : [...prev, ...transactionsRes.data]);
                setHasMoreHistory(transactionsRes.data.length === HISTORY_PAGE_SIZE);
            });

        request
            .catch((err) => {
                console.error('Failed to fetch data', err);
                if (!ignore) showToast('Failed to load dashboard data. Please try again.', 'error');
            })
            .finally(() => {
                if (!ignore) setLoadedKey(requestKey);
            });

        return () => {
            ignore = true;
        };
    }, [currentUser.id, activeTab, historyPage, txFilters, tasksVersion, requestKey, showToast]);

    const loadMoreHistory = () => {
        setHistoryPage(prev => prev + 1);
    };

    const handleComplete = async (instance: TaskInstanceWithDetails) => {
        setCompletingId(instance.id);
        try {
            const task = instance.taskDetails;
            if (task?.requires_photo_verification && !photoUrls[instance.id] && instance.status !== 'IN_REVIEW') {
                showToast(t('dashboard.photoRequiredError', { defaultValue: `Photo verification required for "${task.name}".`, task: task.name }), 'error');
                setCompletingId(null);
                return;
            }

            if (task?.requires_photo_verification && photoUrls[instance.id] && instance.status !== 'IN_REVIEW') {
                // First upload photo, then call completeTask
                await uploadTaskPhoto(instance.id, photoUrls[instance.id]!);
            }

            const res = await completeTask(instance.id);
            if (res.data.status === 'IN_REVIEW') {
                showToast(t('dashboard.taskSubmittedReview', 'Task submitted for review! 📸'), 'success');
                setPhotoUrls(prev => { const next = { ...prev }; delete next[instance.id]; return next; });
            } else {
                showToast(t('dashboard.taskCompletedSuccess', 'Task completed! Points awarded. 🎉'), 'success');
                await refreshUser();
            }
            setTasksVersion(v => v + 1); // Refresh list to show updated status
        } catch (err) {
            console.error('Failed to complete task', err);
            showToast(t('dashboard.errorCompletingTaskContext', { defaultValue: `Error completing "${instance.taskDetails?.name || 'Task'}". Please try again.`, task: instance.taskDetails?.name || 'Task' }), 'error');
        } finally {
            setCompletingId(null);
        }
    };

    const formatDate = (dateString: string) => {
        return new Date(dateString).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
    };

    if (!currentUser) return (
        <div className={PAGE}>
            <header className="mb-4">
                <SkeletonLoader type="avatar" className="mb-2" />
                <SkeletonLoader type="title" className="mb-2" />
                <SkeletonLoader type="text" className="w-64" />
            </header>
            <div>
                <SkeletonLoader type="card" count={3} />
            </div>
        </div>
    );

    // const completedTasks = tasks.filter(t => t.status === 'COMPLETED'); // Keep logic for now but unused

    return (
        <div className={PAGE}>
            <header className={PAGE_HEADER}>
                <h1 className={PAGE_TITLE}>{t('dashboard.myDashboard', 'My Dashboard')}</h1>
                <p className={PAGE_SUBTITLE}>
                    <PersonAvatar user={currentUser} className="mr-2 align-middle" />
                    {t('dashboard.welcome', { defaultValue: 'Welcome, {{name}}!', name: currentUser.nickname })} 
                    {' '}
                    {t('dashboard.youHave', 'You have')} {currentUser.current_points} {t('dashboard.points', 'points')}.
                </p>
                <div className="mt-2 flex flex-wrap items-center gap-2">
                    {currentUser.current_streak > 0 && (
                        <span className={`${PILL} px-2 py-1 text-lg ${TONE_WARNING}`}>
                            🔥 {currentUser.current_streak} {t('dashboard.dayStreak', { count: currentUser.current_streak })}
                        </span>
                    )}
                    {currentUser.last_task_date !== new Date().toISOString().split('T')[0] && (
                        <span className={`${PILL} px-2 py-1 text-lg ${TONE_SUCCESS}`}>
                            🎁 {t('dashboard.dailyBonus', '+5 Daily Bonus Available!')}
                        </span>
                    )}
                </div>
            </header>

            <div className="mb-8 flex gap-2">
                <button
                    className={activeTab === 'tasks' ? TAB_ACTIVE : TAB_IDLE}
                    aria-pressed={activeTab === 'tasks'}
                    onClick={() => setActiveTab('tasks')}
                >
                    📝 {t('dashboard.myTasks', 'My Tasks')}
                </button>
                <button
                    className={activeTab === 'history' ? TAB_ACTIVE : TAB_IDLE}
                    aria-pressed={activeTab === 'history'}
                    onClick={() => setActiveTab('history')}
                >
                    📜 {t('navigation.history', 'History')}
                </button>
            </div>

            {loading ? (
                <div className={SECTIONS}>
                    <div className={SECTION}>
                        <SkeletonLoader type="title" className="mb-3" />
                        <SkeletonLoader type="card" count={3} />
                    </div>
                </div>
            ) : (
                <div {...swipeHandlers}>
                    {activeTab === 'tasks' && (
                        <div className={SECTIONS}>
                            <div className={SECTION}>
                                <h2 className={SECTION_TITLE}>📅 {t('dashboard.todaysToDo', "Today's To-Do")}</h2>
                                {tasks.length === 0 ? (
                                    <div className={EMPTY}>
                                        <div className={EMPTY_ICON}>🏖️</div>
                                        <h3>{t('dashboard.allCaughtUpUserTitle')}</h3>
                                        <p>{t('dashboard.noPendingTasksDesc', 'No pending tasks for today. Enjoy your free time or check back later! 🌟')}</p>
                                    </div>
                                ) : (
                                    <div className="flex flex-col gap-6">
                                        {tasks.map(instance => {
                                            const task = instance.taskDetails;
                                            const calculatedPoints = task ? Math.round(task.base_points * currentUser.role.multiplier_value) : 0;
                                            const isInReview = instance.status === 'IN_REVIEW';
                                            return (
                                                <div key={instance.id} style={assigneeEdge(currentUser)} className="flex items-center justify-between gap-8 rounded-control border border-line bg-surface p-8 transition-colors hover:bg-hover max-md:flex-col max-md:items-stretch">
                                                    <div className="flex-1">
                                                        <h3 className="mb-1 text-base font-bold">{task?.name || `Task #${instance.task_id}`}</h3>
                                                        <p className="mb-4 text-sm leading-snug text-muted">{task?.description || t('dashboard.noDescription', 'No description')}</p>
                                                        <div className="flex flex-wrap gap-8 text-sm">
                                                            <span className="text-warning">
                                                                🕒 {t('dashboard.due', 'Due')}: {new Date(instance.due_time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
                                                            </span>
                                                            <span className="font-semibold text-warning">
                                                                💰 {calculatedPoints} {t('dashboard.points', 'points')}
                                                            </span>
                                                            {isInReview && (
                                                                <span className={`${BADGE_WARNING} ml-2`}>
                                                                    ⏳ {t('dashboard.inReview', 'In Review')}
                                                                </span>
                                                            )}
                                                        </div>
                                                        {task?.requires_photo_verification && !isInReview && (
                                                            <PhotoDropzone
                                                                instanceId={instance.id}
                                                                photo={photoUrls[instance.id] || null}
                                                                onPhotoChange={(id, file) => setPhotoUrls(prev => ({ ...prev, [id]: file }))}
                                                            />
                                                        )}
                                                    </div>
                                                    <button
                                                        className={isInReview ? BUTTON_SECONDARY : BUTTON}
                                                        onClick={() => handleComplete(instance)}
                                                        disabled={completingId === instance.id || isInReview}
                                                    >
                                                        {completingId === instance.id ? t('dashboard.submitting', 'Submitting...') : (isInReview ? t('dashboard.pendingAdminReview', 'Pending Admin Review') : t('dashboard.markComplete', 'Mark Complete'))}
                                                    </button>
                                                </div>
                                            );
                                        })}
                                    </div>
                                )}
                            </div>
                        </div>
                    )}

                    {activeTab === 'history' && (
                        <div className={SECTION}>
                            <h2 className={SECTION_TITLE}>📜 {t('dashboard.transactionHistory', 'Transaction History')}</h2>

                            {/* Filters */}
                            <div className={FILTERS}>
                                <select
                                    onChange={(e) => setFilters((prev: TransactionFilters) => ({ ...prev, txn_type: e.target.value as 'EARN' | 'REDEEM' | undefined || undefined }))}
                                    className={FILTER}
                                    aria-label={t('admin.filterType', 'Kind of activity')}
                                    value={filters.txn_type || ''}
                                >
                                    <option className={OPTION} value="">{t('dashboard.allActivity', 'All Activity')}</option>
                                    <option className={OPTION} value="EARN">{t('dashboard.earned', 'Earned')}</option>
                                    <option className={OPTION} value="REDEEM">{t('dashboard.redeemed', 'Redeemed')}</option>
                                </select>

                                <input
                                    type="text"
                                    placeholder={t('dashboard.searchDescription', 'Search description...')}
                                    onChange={(e) => setSearchTerm(e.target.value)}
                                    className={FILTER_SEARCH}
                                    aria-label={t('dashboard.searchDescription', 'Search description...')}
                                    value={searchTerm}
                                />
                            </div>

                            {transactions.length === 0 ? (
                                <div className={EMPTY}>
                                    <p>{t('dashboard.noTransactionsMatchingFilters', 'No transactions found matching your filters.')}</p>
                                </div>
                            ) : (
                                <div className={TABLE_WRAP} tabIndex={0} role="region" aria-label={t('dashboard.transactionHistory', 'Transaction History')}>
                                    <table className={TABLE}>
                                        <thead>
                                            <tr>
                                                <th>{t('history.date')}</th>
                                                <th>{t('history.type')}</th>
                                                <th>{t('history.points')}</th>
                                                <th>{t('history.details')}</th>
                                            </tr>
                                        </thead>
                                        <tbody>
                                            {transactions.map(tx => (
                                                <tr key={tx.id}>
                                                    <td>{formatDate(tx.timestamp)}</td>
                                                    <td>
                                                        <span className={tx.type === 'EARN' ? BADGE_SUCCESS : BADGE_WARNING}>
                                                            {tx.type === 'EARN' ? t('dashboard.earnType', 'EARN') : t('dashboard.redeemType', 'REDEEM')}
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
                    )}
                </div>
            )}
        </div>
    );
};

export default UserDashboard;


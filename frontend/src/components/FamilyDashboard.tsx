import { useState, useEffect, useMemo } from 'react';
import { completeTask, redeemRewardSplit } from '../api';
import { useTranslation } from 'react-i18next';
import type { TaskInstance, Reward } from '../types';
import { useDebounce } from '../hooks/useDebounce';
import { useToast } from '../context/ToastContext';
import { useSwipeTabs } from '../hooks/useSwipeTabs';
import { SkeletonLoader } from './SkeletonLoader';
import { useFamilyDashboardData } from "../hooks/useFamilyDashboardData";
import { useFamilyTheme } from '../hooks/useFamilyTheme';
import { useTransactions } from "../hooks/useTransactions";

// Extracted sub-components (C1 decomposition)
import ClaimModal from './FamilyDashboard/ClaimModal';
import SplitRedeemModal from './FamilyDashboard/SplitRedeemModal';
import TasksTab from './FamilyDashboard/TasksTab';
import RedeemTab from './FamilyDashboard/RedeemTab';
import HistoryTab from './FamilyDashboard/HistoryTab';
import { BUTTON_SECONDARY, FADE_IN, SECTION, SECTIONS, TAB_ACTIVE, TAB_IDLE } from '../ui';


export default function FamilyDashboard({ onExit }: { onExit: () => void }) {
    useFamilyTheme();
    const { t } = useTranslation();
    const [activeTab, setActiveTab] = useState<"tasks" | "redeem" | "history">("tasks");
    const FAMILY_TABS = ["tasks", "redeem", "history"] as const;
    const swipeHandlers = useSwipeTabs(FAMILY_TABS, activeTab, setActiveTab as (tab: string) => void);
    const { showToast } = useToast();

    const [selectedTask, setSelectedTask] = useState<TaskInstance | null>(null);
    const [selectedRedeem, setSelectedRedeem] = useState<Reward | null>(null);
    const [redeeming, setRedeeming] = useState(false);
    const [collapsedUsers, setCollapsedUsers] = useState<Set<number>>(new Set());
    const [searchTerm, setSearchTerm] = useState("");
    const debouncedSearch = useDebounce(searchTerm, 300);

    const { transactions, hasMoreHistory, refreshTransactions, loadMoreHistory, setFilters } = useTransactions();

    const { tasks, setTasks, users, rewards, loading, connected, lastUpdate, refreshData } = useFamilyDashboardData(
        () => {
            if (activeTab === "history") refreshTransactions({}, true);
        },
        (data) => {
            showToast(`🎉 ${data?.reward_name || "Reward"} redeemed!`, 'success');
            if (activeTab === "history") refreshTransactions({}, true);
        }
    );

    useEffect(() => {
        setFilters(prev => ({ ...prev, search: debouncedSearch || undefined }));
    }, [debouncedSearch, setFilters]);

    useEffect(() => {
        if (activeTab === "history") {
            refreshTransactions({}, true);
        }
    }, [activeTab, refreshTransactions]);
    const handleCompleteClick = (task: TaskInstance) => {
        setSelectedTask(task);
    };

    const handleUserSelect = async (userId: number) => {
        if (!selectedTask) return;

        try {
            await completeTask(selectedTask.id, userId);
            setTasks(prev => prev.filter(t => t.id !== selectedTask.id));
            setSelectedTask(null);
            if (activeTab === 'history') refreshTransactions({}, true); // Refresh history if needed
        } catch (error) {
            console.error("Failed to complete task", error);
            showToast(`Error completing "${selectedTask.task?.name || `Task #${selectedTask.task_id}`}". Please try again.`, 'error');
        }
    };

    const handleRedeemClick = (reward: Reward) => {
        setSelectedRedeem(reward);
    };

    const handleSplitRedeemConfirm = async (contributions: { user_id: number; points: number }[]) => {
        if (!selectedRedeem) return;

        setRedeeming(true);
        try {
            const result = await redeemRewardSplit(selectedRedeem.id, contributions);
            const contributors = result.data.transactions?.map(t => t.user_name).join(', ') || '';
            showToast(`🎉 ${selectedRedeem.name} redeemed by ${contributors}!`, 'success');
            setSelectedRedeem(null);
            refreshData();
            if (activeTab === 'history') refreshTransactions({}, true);
        } catch (error) {
            console.error("Failed to redeem", error);
            showToast(`❌ Failed to redeem "${selectedRedeem.name}". Check contributions?`, 'error');
        } finally {
            setRedeeming(false);
        }
    };

    // formatDate, getUserName, getAffordableRewards moved to sub-components

    const groupedTasks = useMemo(() => {
        return users.reduce((acc, user) => {
            acc[user.id] = tasks.filter(t => t.user_id === user.id);
            return acc;
        }, {} as Record<number, TaskInstance[]>);
    }, [users, tasks]);

    const unknownTasks = useMemo(() => {
        return tasks.filter(t => !users.find(u => u.id === t.user_id));
    }, [users, tasks]);

    if (loading) return (
        <main className={`${FADE_IN} min-h-screen p-8 focus:outline-none`} tabIndex={-1}>
            <div className="mb-8 flex items-center justify-between text-ink">
                <div>
                    <h1 className="mb-2 text-[2em] font-bold">🏡 {t('dashboard.familyDashboard')}</h1>
                    <SkeletonLoader type="text" className="w-64" />
                </div>
                <SkeletonLoader type="text" className="w-32" style={{ height: '38px', borderRadius: 'var(--app-radius-md)' }} />
            </div>
            <div className={`${SECTIONS} mt-4`}>
                <div className={SECTION}>
                    <SkeletonLoader type="title" className="mb-3" />
                    <SkeletonLoader type="card" count={4} />
                </div>
            </div>
        </main>
    );

    return (
        <main className="min-h-screen p-8 focus:outline-none" tabIndex={-1}>
            <div className="mb-8 flex items-center justify-between text-ink">
                <div>
                    <h1 className="text-[2em] font-bold">🏡 {t('dashboard.familyDashboard')}</h1>
                    <small className="text-sm text-muted">
                        {connected ? `🟢 ${t('dashboard.liveUpdates')}` : `🔴 ${t('dashboard.reconnecting')}...`} • {t('dashboard.last')}: {lastUpdate.toLocaleTimeString()}
                    </small>
                </div>
                <button className={BUTTON_SECONDARY} onClick={onExit}>
                    {t('dashboard.backToLogin')}
                </button>
            </div>

            <div className="mb-8 flex gap-2">
                <button
                    className={activeTab === 'tasks' ? TAB_ACTIVE : TAB_IDLE}
                    aria-pressed={activeTab === 'tasks'}
                    onClick={() => setActiveTab('tasks')}
                >
                    📋 {t('navigation.tasks', 'Tasks')}
                </button>
                <button
                    className={activeTab === 'redeem' ? TAB_ACTIVE : TAB_IDLE}
                    aria-pressed={activeTab === 'redeem'}
                    onClick={() => setActiveTab('redeem')}
                >
                    🎁 {t('navigation.rewards')}
                </button>
                <button
                    className={activeTab === 'history' ? TAB_ACTIVE : TAB_IDLE}
                    aria-pressed={activeTab === 'history'}
                    onClick={() => setActiveTab('history')}
                >
                    📜 {t('navigation.history', 'History')}
                </button>
            </div>

            <div {...swipeHandlers}>
            <h2 className="sr-only">
                {activeTab === 'tasks' ? t('navigation.tasks', 'Tasks') : activeTab === 'redeem' ? t('navigation.rewards') : t('navigation.history', 'History')}
            </h2>
            {activeTab === 'tasks' && (
                <TasksTab
                    users={users}
                    groupedTasks={groupedTasks}
                    unknownTasks={unknownTasks}
                    tasks={tasks}
                    collapsedUsers={collapsedUsers}
                    setCollapsedUsers={setCollapsedUsers}
                    handleCompleteClick={handleCompleteClick}
                />
            )}

            {activeTab === 'redeem' && (
                <RedeemTab
                    users={users}
                    rewards={rewards}
                    redeeming={redeeming}
                    handleRedeemClick={handleRedeemClick}
                />
            )}

            {activeTab === 'history' && (
                <HistoryTab
                    users={users}
                    transactions={transactions}
                    refreshTransactions={refreshTransactions}
                    searchTerm={searchTerm}
                    setSearchTerm={setSearchTerm}
                    hasMoreHistory={hasMoreHistory}
                    loadMoreHistory={loadMoreHistory}
                />
            )}
            </div>

            {selectedTask && (
                <ClaimModal
                    taskName={selectedTask.task?.name || 'Task'}
                    users={users}
                    onSelectUser={handleUserSelect}
                    onClose={() => setSelectedTask(null)}
                />
            )}

            {selectedRedeem && (
                <SplitRedeemModal
                    reward={selectedRedeem}
                    users={users}
                    onConfirm={handleSplitRedeemConfirm}
                    onClose={() => setSelectedRedeem(null)}
                    redeeming={redeeming}
                />
            )}
        </main>
    );
}


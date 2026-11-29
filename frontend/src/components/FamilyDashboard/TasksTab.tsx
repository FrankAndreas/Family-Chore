import React from 'react';
import { useTranslation } from 'react-i18next';
import type { TaskInstance, User } from '../../types';
import PersonAvatar from '../PersonAvatar';
import { assigneeEdge } from '../../personColor';
import { BUTTON, CARD_GRID, EMPTY, EMPTY_ICON, FADE_IN, ITEM_CARD } from '../../ui';

export interface TasksTabProps {
    users: User[];
    groupedTasks: Record<number, TaskInstance[]>;
    unknownTasks: TaskInstance[];
    tasks: TaskInstance[];
    collapsedUsers: Set<number>;
    setCollapsedUsers: React.Dispatch<React.SetStateAction<Set<number>>>;
    handleCompleteClick: (task: TaskInstance) => void;
}

export default function TasksTab({
    users,
    groupedTasks,
    unknownTasks,
    tasks,
    collapsedUsers,
    setCollapsedUsers,
    handleCompleteClick,
}: TasksTabProps) {
    const { t } = useTranslation();

    return (
        <div className={FADE_IN}>
            {users.map(user => {
                const userTasks = groupedTasks[user.id] || [];
                if (userTasks.length === 0) return null;
                const isCollapsed = collapsedUsers.has(user.id);

                return (
                    <div key={user.id} className="mb-8">
                        {/* A heading with its button inside (a heading inside a button isn't one for screen readers) */}
                        <h3 className="mb-4 border-b border-line pb-2 text-[1.17em] font-bold text-ink">
                            <button
                                type="button"
                                className="flex w-full cursor-pointer items-center gap-2 border-0 bg-transparent p-0 text-left font-[inherit] text-ink"
                                onClick={() => {
                                    setCollapsedUsers(prev => {
                                        const next = new Set(prev);
                                        if (next.has(user.id)) {
                                            next.delete(user.id);
                                        } else {
                                            next.add(user.id);
                                        }
                                        return next;
                                    });
                                }}
                                aria-expanded={!isCollapsed}
                                aria-controls={`user-tasks-${user.id}`}
                            >
                                <span
                                    className={`inline-block transition-transform ${isCollapsed ? '-rotate-90' : ''}`}
                                    aria-hidden="true"
                                >
                                    ▾
                                </span>
                                <PersonAvatar user={user} />
                                {user.nickname}
                                <span className="text-base font-normal text-muted">
                                    ({userTasks.length})
                                </span>
                            </button>
                        </h3>
                        {!isCollapsed && (
                            <div className={CARD_GRID} id={`user-tasks-${user.id}`}>
                                {userTasks.map(instance => (
                                    <div key={instance.id} className={ITEM_CARD} style={assigneeEdge(user)}>
                                        <div>
                                            <h4 className="mb-2 text-xl font-bold">{instance.task?.name || `Task #${instance.task_id}`}</h4>
                                            <p className="mb-2 text-muted">{instance.task?.description}</p>
                                            <div className="mb-4 flex gap-4 text-[0.9rem] text-muted">
                                                <span className="font-bold text-warning">💎 {instance.task?.base_points} {t('common.pts', 'pts')}</span>
                                                <span>📅 {instance.due_time.split('T')[0]}</span>
                                            </div>
                                        </div>
                                        <button
                                            className={`${BUTTON} mt-auto`}
                                            onClick={() => handleCompleteClick(instance)}
                                        >
                                            {t('dashboard.doneAction', '✅ Done')}
                                        </button>
                                    </div>
                                ))}
                            </div>
                        )}
                    </div>
                );
            })}

            {unknownTasks.length > 0 && (
                <div className="mb-8">
                    <h3 className="mb-4 border-b border-line pb-2 text-[1.17em] font-bold text-ink">{t('dashboard.unassignedOther', 'Unassigned / Other')}</h3>
                    <div className={CARD_GRID}>
                        {unknownTasks.map(instance => (
                            <div key={instance.id} className={ITEM_CARD}>
                                <div>
                                    <h4 className="mb-2 text-xl font-bold">{instance.task?.name || `Task #${instance.task_id}`}</h4>
                                    <p className="mb-2 text-muted">{instance.task?.description}</p>
                                    <div className="mb-4 flex gap-4 text-[0.9rem] text-muted">
                                        <span className="font-bold text-warning">💎 {instance.task?.base_points} {t('common.pts')}</span>
                                        <span>📅 {instance.due_time.split('T')[0]}</span>
                                    </div>
                                </div>
                                <button
                                    className={BUTTON}
                                    onClick={() => handleCompleteClick(instance)}
                                >
                                    {t('dashboard.done', 'Done')}
                                </button>
                            </div>
                        ))}
                    </div>
                </div>
            )}

            {tasks.length === 0 && (
                <div className={EMPTY}>
                    <div className={EMPTY_ICON}>🎉</div>
                    <h3>{t('dashboard.allCaughtUpTitle')}</h3>
                    <p>{t('tasks.noPendingTasks')}</p>
                </div>
            )}
        </div>
    );
}

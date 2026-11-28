import { useTranslation } from 'react-i18next';
import type { Task, Role } from '../../../types';
import { BUTTON_SMALL, CARD, CHIP, ICON_BUTTON } from '../../../ui';

// How a schedule shows: its icon, name and the classes of its pill (border, tint and text in one role)
export interface ScheduleInfo { icon: string; label: string; tone: string }

interface TaskCardProps {
    task: Task;
    roles: Role[];
    getScheduleInfo: (type: string) => ScheduleInfo;
    onEdit: (task: Task) => void;
    onCopy: (task: Task) => void;
    onDelete: (task: Task) => void;
}

export default function TaskCard({ task, roles, getScheduleInfo, onEdit, onCopy, onDelete }: TaskCardProps) {
    const { t } = useTranslation();
    const role = task.assigned_role_id ? roles.find(r => r.id === task.assigned_role_id) : null;
    const assignedTo = role ? role.name : `🏠 ${t('tasks.allFamilyMembers', 'All Family Members')}`;
    const scheduleInfo = getScheduleInfo(task.schedule_type);

    return (
        <div className={`${CARD} flex h-full flex-col p-8 transition-transform hover:-translate-y-1`}>
            <div className="mb-6 flex items-start gap-6">
                <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-control bg-hover text-2xl">{scheduleInfo.icon}</div>
                <div className="min-w-0 flex-1">
                    <h3 className="mb-1 text-lg font-bold">{task.name}</h3>
                    <div className="mt-1 flex flex-wrap gap-2">
                        <span className={CHIP}>{assignedTo}</span>
                        <span className={`rounded-xl border px-2 py-0.5 text-xs font-semibold ${scheduleInfo.tone}`}>
                            {scheduleInfo.icon} {scheduleInfo.label}
                        </span>
                    </div>
                </div>
                <div className="flex flex-col items-center rounded-control border border-warning/30 bg-warning/10 px-3 py-2">
                    <span className="text-lg leading-none font-bold text-warning">{task.base_points}</span>
                    <span className="text-[0.7rem] text-warning uppercase">{t('common.pts', 'pts')}</span>
                </div>
            </div>
            <p className="mb-8 flex-1 text-sm leading-normal text-muted">{task.description}</p>
            <div className="flex items-center justify-between gap-6 border-t border-line pt-6">
                <div className="flex flex-1 gap-8 text-xs text-muted">
                    {task.schedule_type === 'daily' && (
                        <span>🕒 {t('tasks.dueAt', 'Due at')} {task.default_due_time}</span>
                    )}
                    {task.schedule_type === 'weekly' && (
                        <span>📅 {t('tasks.every', 'Every')} {task.default_due_time}</span>
                    )}
                    {task.schedule_type === 'recurring' && (
                        <span>⏳ {t('tasks.cooldown', 'Cooldown')}: {task.recurrence_min_days}-{task.recurrence_max_days} {t('common.days', 'days')}</span>
                    )}
                </div>
                <div className="ml-auto flex gap-2">
                    <button
                        className={ICON_BUTTON}
                        onClick={() => onCopy(task)}
                        title={t('tasks.copyTask', 'Copy Task')}
                    >
                        📋
                    </button>
                    <button
                        className={ICON_BUTTON}
                        onClick={() => onDelete(task)}
                        title={t('tasks.deleteTask', 'Delete Task')}
                    >
                        🗑️
                    </button>
                    <button
                        className={BUTTON_SMALL}
                        onClick={() => onEdit(task)}
                    >
                        ✏️ {t('common.edit', 'Edit')}
                    </button>
                </div>
            </div>
        </div>
    );
}

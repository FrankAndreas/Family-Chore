import { useTranslation } from 'react-i18next';
import type { Task, Role } from '../../../types';
import { TASK_GRID } from '../../../ui';
import TaskCard, { type ScheduleInfo } from './TaskCard';

// The family's tasks in the success colour, a role's in accent-3 (full class names, so Tailwind finds them); the count
// in ink on the tint, which a coloured text doesn't reach on white (light themes 2026-11-29)
const TONES = {
    family: { title: 'text-success', chip: 'bg-success/20 text-ink' },
    role: { title: 'text-accent-3', chip: 'bg-accent-3/20 text-ink' },
};

interface TaskRoleGroupProps {
    title: string;
    tone: keyof typeof TONES;
    titleEmoji: string;
    tasks: Task[];
    roles: Role[];
    subtitle?: string;
    getScheduleInfo: (type: string) => ScheduleInfo;
    onEdit: (task: Task) => void;
    onCopy: (task: Task) => void;
    onDelete: (task: Task) => void;
}

export default function TaskRoleGroup({
    title,
    tone,
    titleEmoji,
    tasks,
    roles,
    subtitle,
    getScheduleInfo,
    onEdit,
    onCopy,
    onDelete,
}: TaskRoleGroupProps) {
    const { t } = useTranslation();

    if (tasks.length === 0) return null;

    return (
        <div className="mb-8">
            {/* h2 under the page's h1 (the task cards below are h3); the size of the h3 it was */}
            <h2 className={`mb-4 flex items-center gap-2 text-[1.17em] font-bold ${TONES[tone].title}`}>
                {titleEmoji} {title}
                <span className={`rounded-xl px-3 py-1 text-sm ${TONES[tone].chip}`}>
                    {tasks.length} {t('common.tasks', 'tasks')}{subtitle ? ` • ${subtitle}` : ''}
                </span>
            </h2>
            <div className={TASK_GRID}>
                {tasks.map(task => (
                    <TaskCard
                        key={task.id}
                        task={task}
                        roles={roles}
                        getScheduleInfo={getScheduleInfo}
                        onEdit={onEdit}
                        onCopy={onCopy}
                        onDelete={onDelete}
                    />
                ))}
            </div>
        </div>
    );
}

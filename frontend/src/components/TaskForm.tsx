import React from 'react';
import { useTranslation } from 'react-i18next';
import type { Role } from '../types';
import { BUTTON, BUTTON_SECONDARY, ERROR_BOX, FIELD, OPTION } from '../ui';

// Three columns, two on a tablet, one on a phone (was Dashboard.css's .form-grid)
// Mobile first, so no two width variants compete: one column, two from 481px, three from 768px
const GRID = 'grid grid-cols-1 items-start gap-8 min-[481px]:grid-cols-2 md:grid-cols-3';
const GROUP = 'flex flex-col gap-2';
const LABEL = 'text-sm font-semibold text-ink';
// The field; a field with an error gets the danger border (important: it replaces FIELD's own border colour, two border
// colours on one element would leave the winner to the CSS order)
const field = (error?: string) => (error ? `${FIELD} border-danger!` : FIELD);

export interface TaskFormData {
    name: string;
    description: string;
    basePoints: number;
    assignedRoleId: number;
    scheduleType: string;
    defaultDueTime: string;
    recurrenceMinDays: number;
    recurrenceMaxDays: number;
}

interface TaskFormProps {
    formData: TaskFormData;
    onChange: (updates: Partial<TaskFormData>) => void;
    roles: Role[];
    onSubmit: (e: React.FormEvent) => void;
    onCancel?: () => void;
    error: string;
    submitButtonText?: string;
    submitting?: boolean;
}

const TaskForm: React.FC<TaskFormProps> = ({
    formData,
    onChange,
    roles,
    onSubmit,
    onCancel,
    error,
    submitButtonText,
    submitting = false,
}) => {
    const { t } = useTranslation();
    const [nameError, setNameError] = React.useState('');
    const [descError, setDescError] = React.useState('');
    const [pointsError, setPointsError] = React.useState('');
    const [minDaysError, setMinDaysError] = React.useState('');

    const validateField = (field: string) => {
        if (field === 'name' || field === 'all') {
            if (!formData.name.trim()) {
                setNameError(t('tasks.validation.nameRequired'));
            } else {
                setNameError('');
            }
        }
        if (field === 'description' || field === 'all') {
            if (!formData.description.trim()) {
                setDescError(t('tasks.validation.descRequired'));
            } else {
                setDescError('');
            }
        }
        if (field === 'basePoints' || field === 'all') {
            if (formData.basePoints < 1) {
                setPointsError(t('tasks.validation.pointsMin'));
            } else {
                setPointsError('');
            }
        }
        if ((field === 'recurrenceMinDays' || field === 'all') && formData.scheduleType === 'recurring') {
            if (formData.recurrenceMinDays < 1) {
                setMinDaysError(t('tasks.validation.minDaysMin'));
            } else if (formData.recurrenceMinDays > formData.recurrenceMaxDays) {
                setMinDaysError(t('tasks.validation.minDaysExceedsMax'));
            } else {
                setMinDaysError('');
            }
        }
    };

    const validateAll = (): boolean => {
        let valid = true;

        if (!formData.name.trim()) {
            setNameError(t('tasks.validation.nameRequired'));
            valid = false;
        } else {
            setNameError('');
        }
        if (!formData.description.trim()) {
            setDescError(t('tasks.validation.descRequired'));
            valid = false;
        } else {
            setDescError('');
        }
        if (formData.basePoints < 1) {
            setPointsError(t('tasks.validation.pointsMin'));
            valid = false;
        } else {
            setPointsError('');
        }
        if (formData.scheduleType === 'recurring') {
            if (formData.recurrenceMinDays < 1) {
                setMinDaysError(t('tasks.validation.minDaysMin'));
                valid = false;
            } else if (formData.recurrenceMinDays > formData.recurrenceMaxDays) {
                setMinDaysError(t('tasks.validation.minDaysExceedsMax'));
                valid = false;
            } else {
                setMinDaysError('');
            }
        }

        return valid;
    };

    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        if (validateAll()) {
            onSubmit(e);
        }
    };

    const WEEKDAY_OPTIONS = [
        { value: 'Monday', label: t('weekdays.monday') },
        { value: 'Tuesday', label: t('weekdays.tuesday') },
        { value: 'Wednesday', label: t('weekdays.wednesday') },
        { value: 'Thursday', label: t('weekdays.thursday') },
        { value: 'Friday', label: t('weekdays.friday') },
        { value: 'Saturday', label: t('weekdays.saturday') },
        { value: 'Sunday', label: t('weekdays.sunday') },
    ];

    return (
        <form onSubmit={handleSubmit} className={GRID}>
            <div className={GROUP}>
                <label className={LABEL} htmlFor="taskName">{t('tasks.fields.name')}</label>
                <input
                    id="taskName"
                    type="text"
                    value={formData.name}
                    className={field(nameError)}
                    onChange={(e) => {
                        onChange({ name: e.target.value });
                        if (nameError) setNameError('');
                    }}
                    onBlur={() => validateField('name')}
                    required
                    placeholder="e.g. Wash Dishes"
                />
                {nameError && <small className="mt-1 block text-danger">{nameError}</small>}
            </div>
            <div className={GROUP}>
                <label className={LABEL} htmlFor="taskDescription">{t('tasks.fields.description')}</label>
                <input
                    id="taskDescription"
                    type="text"
                    value={formData.description}
                    className={field(descError)}
                    onChange={(e) => {
                        onChange({ description: e.target.value });
                        if (descError) setDescError('');
                    }}
                    onBlur={() => validateField('description')}
                    required
                    placeholder="e.g. Load and start the dishwasher"
                />
                {descError && <small className="mt-1 block text-danger">{descError}</small>}
            </div>
            <div className={GROUP}>
                <label className={LABEL} htmlFor="taskBasePoints">{t('tasks.fields.basePoints')}</label>
                <input
                    id="taskBasePoints"
                    type="number"
                    value={formData.basePoints}
                    className={field(pointsError)}
                    onChange={(e) => {
                        onChange({ basePoints: Number(e.target.value) });
                        if (pointsError) setPointsError('');
                    }}
                    onBlur={() => validateField('basePoints')}
                    min={1}
                    max={1000}
                    required
                />
                {pointsError && <small className="mt-1 block text-danger">{pointsError}</small>}
            </div>
            <div className={GROUP}>
                <label className={LABEL} htmlFor="taskAssignedTo">{t('tasks.fields.assignedTo')}</label>
                <select
                    id="taskAssignedTo"
                    className={FIELD}
                    value={formData.assignedRoleId || 0}
                    onChange={(e) => {
                        const value = Number(e.target.value);
                        onChange({ assignedRoleId: value === 0 ? 0 : value });
                    }}
                >
                    <option className={OPTION} value={0}>🏠 {t('tasks.assignedToAll')}</option>
                    {roles.map(role => (
                        <option className={OPTION} key={role.id} value={role.id}>
                            {role.name}
                        </option>
                    ))}
                </select>
                <small className="text-xs text-muted">{t('tasks.assignedToHint')}</small>
            </div>
            <div className={GROUP}>
                <label className={LABEL} htmlFor="taskScheduleType">{t('tasks.fields.scheduleType')}</label>
                <select
                    id="taskScheduleType"
                    value={formData.scheduleType}
                    onChange={(e) => {
                        const newType = e.target.value;
                        const updates: Partial<TaskFormData> = { scheduleType: newType };
                        if (newType === 'daily') {
                            updates.defaultDueTime = '17:00';
                        } else if (newType === 'weekly') {
                            updates.defaultDueTime = 'Monday';
                        } else {
                            updates.defaultDueTime = 'recurring';
                        }
                        onChange(updates);
                    }}
                    className={FIELD}
                >
                    <option className={OPTION} value="daily">📅 {t('tasks.scheduleTypes.daily')}</option>
                    <option className={OPTION} value="weekly">📆 {t('tasks.scheduleTypes.weekly')}</option>
                    <option className={OPTION} value="recurring">🔄 {t('tasks.scheduleTypes.recurring')}</option>
                </select>
                <small className="text-xs text-muted">
                    {formData.scheduleType === 'daily' && `⏰ ${t('tasks.scheduleInfo.daily')}`}
                    {formData.scheduleType === 'weekly' && `🗓️ ${t('tasks.scheduleInfo.weekly')}`}
                    {formData.scheduleType === 'recurring' && `⏳ ${t('tasks.scheduleInfo.recurring')}`}
                </small>
            </div>

            {formData.scheduleType === 'recurring' ? (
                <div className="col-span-full mt-2 rounded-xl border border-accent-3/20 bg-[linear-gradient(135deg,color-mix(in_oklab,var(--fh-accent-3)_10%,transparent),color-mix(in_oklab,var(--fh-accent)_10%,transparent))] p-6">
                    <h4 className="mt-0 mb-4 flex items-center gap-2 text-base font-semibold text-accent-3">
                        🔄 {t('tasks.cooldownSettings')}
                    </h4>

                    <div className="grid grid-cols-2 gap-4">
                        <div className={GROUP}>
                            <label className={LABEL} htmlFor="taskMinDays">{t('tasks.fields.minDays')} ⏱️</label>
                            <input
                                id="taskMinDays"
                                type="number"
                                value={formData.recurrenceMinDays}
                                className={field(minDaysError)}
                                onChange={(e) => {
                                    const val = Number(e.target.value);
                                    const updates: Partial<TaskFormData> = { recurrenceMinDays: val };
                                    if (val > formData.recurrenceMaxDays) {
                                        updates.recurrenceMaxDays = val;
                                    }
                                    onChange(updates);
                                    if (minDaysError) setMinDaysError('');
                                }}
                                onBlur={() => validateField('recurrenceMinDays')}
                                min={1}
                                max={365}
                                required
                            />
                            {minDaysError && <small className="mt-1 block text-danger">{minDaysError}</small>}
                            <small className="text-xs text-muted">
                                {t('tasks.waitAtLeast')} <strong>{formData.recurrenceMinDays}</strong>{' '}
                                {t('tasks.days_count', { count: formData.recurrenceMinDays })}{' '}
                                {t('tasks.afterCompletion')}
                            </small>
                        </div>

                        <div className={GROUP}>
                            <label className={LABEL} htmlFor="taskMaxDays">{t('tasks.fields.maxDays')} ⌛</label>
                            <input
                                id="taskMaxDays"
                                className={FIELD}
                                type="number"
                                value={formData.recurrenceMaxDays}
                                onChange={(e) => {
                                    const val = Number(e.target.value);
                                    const updates: Partial<TaskFormData> = { recurrenceMaxDays: val };
                                    if (val < formData.recurrenceMinDays) {
                                        updates.recurrenceMinDays = val;
                                    }
                                    onChange(updates);
                                }}
                                min={1}
                                max={365}
                                required
                            />
                            <small className="text-xs text-muted">
                                {t('tasks.shouldBeDoneWithin')} <strong>{formData.recurrenceMaxDays}</strong>{' '}
                                {t('tasks.days_count', { count: formData.recurrenceMaxDays })}
                            </small>
                        </div>
                    </div>
                </div>
            ) : (
                <div className={GROUP}>
                    <label className={LABEL} htmlFor="taskDueTime">
                        {formData.scheduleType === 'daily' ? t('tasks.fields.dueTime') : t('tasks.fields.dueDay')}
                    </label>
                    {formData.scheduleType === 'daily' ? (
                        <input
                            id="taskDueTime"
                            type="time"
                            className={FIELD}
                            value={formData.defaultDueTime}
                            onChange={(e) => onChange({ defaultDueTime: e.target.value })}
                            required
                        />
                    ) : (
                        <select
                            id="taskDueTime"
                            className={FIELD}
                            value={formData.defaultDueTime}
                            onChange={(e) => onChange({ defaultDueTime: e.target.value })}
                            required
                        >
                            {WEEKDAY_OPTIONS.map(({ value, label }) => (
                                <option className={OPTION} key={value} value={value}>{label}</option>
                            ))}
                        </select>
                    )}
                    <small className="text-xs text-muted">
                        {formData.scheduleType === 'daily' ? t('tasks.dueTimeHint') : t('tasks.dueDayHint')}
                    </small>
                </div>
            )}

            <div className="col-span-full flex gap-3">
                {onCancel && (
                    <button type="button" className={BUTTON_SECONDARY} onClick={onCancel}>
                        {t('common.cancel')}
                    </button>
                )}
                <button type="submit" className={BUTTON} disabled={submitting}>
                    {submitting ? t('tasks.saving') : (submitButtonText ?? t('tasks.createTask'))}
                </button>
            </div>

            {error && <div role="alert" className={`${ERROR_BOX} col-span-full`}>{error}</div>}
        </form>
    );
};

export default TaskForm;

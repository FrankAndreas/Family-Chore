import { useId } from 'react';
import type React from 'react';
import { useTranslation } from 'react-i18next';
import { BUTTON, BUTTON_SECONDARY, FIELD, LABEL, OPTION } from '../../../ui';

export interface RewardFormData {
    name: string;
    description: string;
    cost_points: number;
    tier_level: number;
}

interface RewardFormProps {
    formData: RewardFormData;
    onChange: (data: RewardFormData) => void;
    onSubmit: (e: React.FormEvent) => void;
    onCancel: () => void;
    submitting: boolean;
    submitButtonText?: string;
}

export default function RewardForm({ formData, onChange, onSubmit, onCancel, submitting, submitButtonText }: RewardFormProps) {
    const { t } = useTranslation();
    // Each field named by its label (two forms can be on the page: create and edit)
    const id = useId();

    return (
        <form onSubmit={onSubmit} className="mt-5">
            <div className="mb-5 grid grid-cols-1 gap-5 md:grid-cols-3">
                <div>
                    <label className={LABEL} htmlFor={`${id}-name`}>{t('rewards.create_form.name_label')}</label>
                    <input
                        id={`${id}-name`}
                        className={FIELD}
                        type="text"
                        required
                        value={formData.name}
                        onChange={(e) => onChange({ ...formData, name: e.target.value })}
                        placeholder={t('rewards.create_form.name_placeholder')}
                    />
                </div>

                <div>
                    <label className={LABEL} htmlFor={`${id}-cost`}>{t('rewards.create_form.cost_label')}</label>
                    <input
                        id={`${id}-cost`}
                        className={FIELD}
                        type="number"
                        required
                        min="1"
                        value={formData.cost_points}
                        onChange={(e) => onChange({ ...formData, cost_points: parseInt(e.target.value) })}
                        placeholder="50"
                    />
                </div>

                <div>
                    <label className={LABEL} htmlFor={`${id}-tier`}>{t('rewards.create_form.tier_label')}</label>
                    <select
                        id={`${id}-tier`}
                        className={FIELD}
                        value={formData.tier_level}
                        onChange={(e) => onChange({ ...formData, tier_level: parseInt(e.target.value) })}
                    >
                        <option className={OPTION} value={1}>{t('rewards.create_form.tiers.bronze', '🥉 Bronze (Small rewards)')}</option>
                        <option className={OPTION} value={2}>{t('rewards.create_form.tiers.silver', '🥈 Silver (Medium rewards)')}</option>
                        <option className={OPTION} value={3}>{t('rewards.create_form.tiers.gold', '🥇 Gold (Big rewards)')}</option>
                    </select>
                </div>

                <div className="md:col-span-3">
                    <label className={LABEL} htmlFor={`${id}-description`}>{t('rewards.create_form.description_label')}</label>
                    <textarea
                        id={`${id}-description`}
                        className={FIELD}
                        value={formData.description}
                        onChange={(e) => onChange({ ...formData, description: e.target.value })}
                        placeholder={t('rewards.create_form.description_placeholder')}
                        rows={3}
                    />
                </div>
            </div>

            <div className="flex justify-end gap-3">
                <button type="button" className={BUTTON_SECONDARY} onClick={onCancel} disabled={submitting}>
                    {t('rewards.cancel_button')}
                </button>
                <button type="submit" className={BUTTON} disabled={submitting}>
                    {submitting
                        ? t('rewards.create_form.submitting')
                        : (submitButtonText || t('rewards.create_form.submit_button'))
                    }
                </button>
            </div>
        </form>
    );
}

import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { THEMES } from 'family-hub-theme';
import { getFamilyTheme, setFamilyTheme } from '../api';
import { CARD, FIELD, LABEL } from '../ui';

// The family dashboard's look, for a parent (light themes design 2026-11-29): each person picks their own in the hub,
// but the family dashboard shows no person
export default function FamilyThemePicker() {
    const { t } = useTranslation();
    const id = useId();
    const [theme, setTheme] = useState<string | null>(null);

    useEffect(() => {
        getFamilyTheme().then((res) => setTheme(res.data.theme), () => setTheme('aurora'));
    }, []);

    const pick = async (next: string) => {
        const before = theme;
        setTheme(next);
        try {
            await setFamilyTheme(next);
        } catch (err) {
            console.error('Failed to save the family dashboard look', err);
            setTheme(before);
        }
    };

    if (theme === null) return null;
    return (
        <div className={`${CARD} p-6`}>
            <label htmlFor={id} className={LABEL}>{t('settings.familyTheme')}</label>
            <select id={id} className={FIELD} value={theme} onChange={(e) => void pick(e.target.value)}>
                {THEMES.map((name) => <option key={name} value={name}>{t(`themes.${name}`, { defaultValue: name })}</option>)}
            </select>
        </div>
    );
}

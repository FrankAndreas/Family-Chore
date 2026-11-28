import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { BUTTON, CARD, FADE_IN, PAGE_TITLE } from '../ui';

interface NoAccessProps {
    // The family hub (or the NAS) doesn't answer, rather than "not given this app"
    hubDown: boolean;
    onRetry: () => void;
    onLogout: () => void;
}

// Logged in at the family hub, but the chores app isn't ticked for this person; or the hub doesn't answer
export default function NoAccess({ hubDown, onRetry, onLogout }: NoAccessProps) {
    const { t } = useTranslation();
    return (
        <div className={`${FADE_IN} mx-auto max-w-[32rem] pt-12`}>
            <div className={`${CARD} p-6`}>
                <h1 className={PAGE_TITLE}>{hubDown ? t('access.hubDownTitle') : t('access.noAccessTitle')}</h1>
                <p className="mb-3 text-muted">{hubDown ? t('access.hubDown') : t('access.noAccess')}</p>
                {hubDown ? (
                    <button type="button" className={BUTTON} onClick={onRetry}>{t('access.retry')}</button>
                ) : (
                    <button type="button" className={BUTTON} onClick={onLogout}>{t('access.otherPerson')}</button>
                )}
                <p className="mt-3">
                    <Link className="text-accent underline" to="/family-dashboard">{t('login.familyDashboard')}</Link>
                </p>
            </div>
        </div>
    );
}

import React, { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import LanguageSwitcher from '../components/LanguageSwitcher';
import FamilyThemePicker from '../components/FamilyThemePicker';
import { THEMES } from 'family-hub-theme';
import { useUser } from '../context/UserContext';
import { useNotifications } from '../context/NotificationContext';
import { getMailStatus, getVapidPublicKey, sendTestMail, updateUser } from '../api';
import { useToast } from '../context/ToastContext';
import { ADMIN_ROLE_NAME } from '../constants';

import { BUTTON, BUTTON_SECONDARY, FIELD_BASE, PAGE, PAGE_HEADER, PAGE_SUBTITLE, PAGE_TITLE, SECTION, SECTIONS } from '../ui';

// The details the backend gives for a failed test mail, and the locale key of each (anything else: the generic text).
const TEST_MAIL_DETAILS: Record<string, string> = {
    'Mails are not set up on this server': 'settings.testMailErrors.notConfigured',
    'You have no e-mail address': 'settings.testMailErrors.noAddress',
    'The mail service refused the test mail': 'settings.testMailErrors.refused',
    'The mail service could not be reached': 'settings.testMailErrors.unreachable',
    'Too many test mails today': 'settings.testMailErrors.tooMany',
};

const SettingsPage: React.FC = () => {
    const { t } = useTranslation();
    const { currentUser } = useUser();
    const { isPushSupported, pushSubscribed, subscribeToPush, unsubscribeFromPush } = useNotifications();
    const { showToast } = useToast();

    const [email, setEmail] = useState(currentUser?.email || '');
    const [notificationsEnabled, setNotificationsEnabled] = useState(currentUser?.notifications_enabled ?? true);
    const [isSavingSettings, setIsSavingSettings] = useState(false);

    // Push needs the server's VAPID keys; without them (an empty public key) it is not available on this server.
    // null: the server hasn't answered yet.
    const [pushConfigured, setPushConfigured] = useState<boolean | null>(null);
    useEffect(() => {
        if (!isPushSupported) return;
        let ignore = false;
        getVapidPublicKey()
            .then((res) => { if (!ignore) setPushConfigured(!!res.data.public_key); })
            .catch(() => { if (!ignore) setPushConfigured(false); });
        return () => {
            ignore = true;
        };
    }, [isPushSupported]);

    // Mails need the server's Resend settings (the Go backend; Python answers 404 and has no mails).
    // null: the server hasn't answered yet.
    const [mailConfigured, setMailConfigured] = useState<boolean | null>(null);
    const [isSendingTestMail, setIsSendingTestMail] = useState(false);
    useEffect(() => {
        let ignore = false;
        getMailStatus()
            .then((res) => { if (!ignore) setMailConfigured(!!res.data.configured); })
            .catch(() => { if (!ignore) setMailConfigured(false); });
        return () => {
            ignore = true;
        };
    }, []);
    const emailFromHub = !!currentUser?.email_from_hub;

    // Re-sync the form when the user record changes (adjust state during render, not in an effect)
    const [syncedUser, setSyncedUser] = useState(currentUser);
    if (currentUser !== syncedUser) {
        setSyncedUser(currentUser);
        if (currentUser) {
            setEmail(currentUser.email || '');
            setNotificationsEnabled(currentUser.notifications_enabled ?? true);
        }
    }

    const handleSaveSettings = async () => {
        if (!currentUser) return;
        setIsSavingSettings(true);
        try {
            // An address from the family hub is the hub's to change: not sent back
            await updateUser(currentUser.id, {
                ...(emailFromHub ? {} : { email: email || null }),
                notifications_enabled: notificationsEnabled
            });
            showToast(t('settings.settingsSavedSuccess', 'Settings saved successfully!'), 'success');
        } catch (err) {
            console.error('Failed to save settings', err);
            showToast(t('settings.settingsSavedError', 'Failed to save settings. Please try again.'), 'error');
        } finally {
            setIsSavingSettings(false);
        }
    };

    const handleSendTestMail = async () => {
        setIsSendingTestMail(true);
        try {
            await sendTestMail();
            showToast(t('settings.testMailSent', 'Test mail sent'), 'success');
        } catch (err) {
            const detail = (err as { response?: { data?: { detail?: unknown } } })?.response?.data?.detail;
            const key = typeof detail === 'string' ? TEST_MAIL_DETAILS[detail] : undefined;
            showToast(key ? t(key, detail as string) : t('settings.testMailError', 'Could not send the test mail.'), 'error');
        } finally {
            setIsSendingTestMail(false);
        }
    };

    return (
        <div className={PAGE}>
            <header className={PAGE_HEADER}>
                <h1 className={PAGE_TITLE}>{t('settings.title')}</h1>
                <p className={PAGE_SUBTITLE}>{t('settings.subtitle')}</p>
            </header>

            <div className={SECTIONS}>
                <div>
                    <LanguageSwitcher
                        userId={currentUser?.id}
                        isAdmin={currentUser?.role.name === ADMIN_ROLE_NAME}
                    />
                </div>
                {/* Shown once there is more than one theme; only a parent picks the family's */}
                {currentUser?.role.name === ADMIN_ROLE_NAME && THEMES.length > 1 && <FamilyThemePicker />}

                <div className={SECTION}>
                    <h3 className="mb-2 text-[1.17em] font-bold">🔔 {t('settings.notifications', 'Notifications')}</h3>
                    <p className="mb-3 text-muted">{t('settings.notificationsDesc', 'Configure how you receive updates and reminders.')}</p>

                    <div className="mt-3 flex flex-col gap-1">
                        <label className="text-sm font-semibold" htmlFor="settingsEmail">{t('settings.emailAddress', 'Email Address')}</label>
                        <input
                            id="settingsEmail"
                            type="email"
                            className={`${FIELD_BASE} block w-full max-w-sm px-4 py-2.5 font-[inherit] text-sm`}
                            value={email}
                            onChange={(e) => setEmail(e.target.value)}
                            placeholder={t('settings.enterEmail', 'Enter your email')}
                            readOnly={emailFromHub}
                            disabled={mailConfigured !== true && mailConfigured !== null}
                        />
                        {emailFromHub && (
                            <small className="block text-muted">{t('settings.emailFromHub', 'From the family hub')}</small>
                        )}
                        {mailConfigured === false && (
                            <small className="block text-muted">{t('settings.mailNotConfigured', 'Mails are not set up on this server.')}</small>
                        )}
                        <div>
                            <button
                                type="button"
                                className={`${BUTTON_SECONDARY} mt-1`}
                                disabled={mailConfigured !== true || isSendingTestMail}
                                onClick={handleSendTestMail}
                            >
                                {t('settings.sendTestMail', 'Send test mail')}
                            </button>
                            <small className="block text-muted">{t('settings.testMailNote', 'Sent to your saved address.')}</small>
                        </div>
                    </div>

                    <div className="mt-3 flex flex-col gap-1">
                        <label className="flex cursor-pointer items-center gap-2">
                            <input
                                type="checkbox"
                                checked={notificationsEnabled}
                                onChange={(e) => setNotificationsEnabled(e.target.checked)}
                            />
                            {t('settings.enableNotifications', 'Enable notifications')}
                        </label>
                        <small className="block text-muted">{t('settings.emailNotificationsDesc', 'Receive daily reminders and approval requests.')}</small>
                    </div>

                    {isPushSupported ? (
                        <div className="mt-4 flex items-center justify-between gap-4 border-t border-line pt-4">
                            <div>
                                <h4 className="font-bold">{t('settings.pushNotifications', 'Push Notifications')}</h4>
                                <p className="text-sm text-muted">
                                    {pushSubscribed
                                        ? t('settings.pushNotificationsEnabled', "Notifications are enabled for this device.")
                                        : t('settings.pushNotificationsDisabled', "Enable notifications to stay updated on chores and rewards.")}
                                </p>
                                {pushConfigured === false && (
                                    <p className="mt-1 text-sm text-muted">
                                        {t('settings.pushNotConfigured', 'Push notifications are not set up on this server.')}
                                    </p>
                                )}
                            </div>
                            {/* A device that is subscribed can always switch push off */}
                            <button
                                className={pushSubscribed ? BUTTON_SECONDARY : BUTTON}
                                disabled={!pushSubscribed && pushConfigured !== true}
                                onClick={() => pushSubscribed ? unsubscribeFromPush() : subscribeToPush()}
                            >
                                {pushSubscribed ? t('common.disable', 'Disable') : t('common.enable', 'Enable')}
                            </button>
                        </div>
                    ) : (
                        <p className="mt-2 text-muted">
                            {t('settings.pushNotSupported', 'Push notifications are not supported by this browser.')}
                        </p>
                    )}

                    <button
                        className={`${BUTTON} mt-4`}
                        onClick={handleSaveSettings}
                        disabled={isSavingSettings}
                    >
                        {isSavingSettings ? t('common.saving', 'Saving...') : t('settings.saveSettings', 'Save Settings')}
                    </button>
                </div>


            </div>
        </div>
    );
};

export default SettingsPage;

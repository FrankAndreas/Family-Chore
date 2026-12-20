import type { ReactNode } from 'react';
import { render, screen, waitFor } from '@testing-library/react';
import { createInstance } from 'i18next';
import { I18nextProvider, initReactI18next } from 'react-i18next';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { UserContext } from '../context/UserContext';
import type { UserContextType } from '../context/UserContext';
import * as api from '../api';
import en from '../locales/en.json';
import de from '../locales/de.json';
import SettingsPage from './SettingsPage';

vi.mock('../api', () => ({
    getVapidPublicKey: vi.fn(),
    updateUser: vi.fn(),
}));

vi.mock('../context/ToastContext', () => ({
    useToast: () => ({ showToast: vi.fn() }),
}));

// The page's own parts are not under test here
vi.mock('../components/LanguageSwitcher', () => ({ default: () => null }));
vi.mock('../components/FamilyThemePicker', () => ({ default: () => null }));

const notifications = vi.hoisted(() => ({
    isPushSupported: true,
    pushSubscribed: false,
    subscribeToPush: vi.fn(),
    unsubscribeFromPush: vi.fn(),
}));
vi.mock('../context/NotificationContext', () => ({
    useNotifications: () => notifications,
}));

const role = { id: 1, name: 'Admin', multiplier_value: 1 };
const user = {
    id: 1, nickname: 'Admin', role_id: 1, role, current_points: 0, lifetime_points: 0, current_streak: 0,
    last_task_date: null, current_goal_reward_id: null, email: null, notifications_enabled: true,
};

const renderPage = async (language: 'en' | 'de') => {
    const i18n = createInstance();
    await i18n.use(initReactI18next).init({
        lng: language,
        fallbackLng: 'en',
        resources: { en: { translation: en }, de: { translation: de } },
        interpolation: { escapeValue: false },
    });
    const wrap = (children: ReactNode) => (
        <I18nextProvider i18n={i18n}>
            <UserContext.Provider value={{ currentUser: user, refreshUser: async () => {}, logout: () => {} } as unknown as UserContextType}>
                {children}
            </UserContext.Provider>
        </I18nextProvider>
    );
    return render(wrap(<SettingsPage />));
};

const pushButton = () => screen.getByRole('button', { name: /^(Enable|Disable|Aktivieren|Deaktivieren)$/ });

describe('SettingsPage push', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        notifications.isPushSupported = true;
        notifications.pushSubscribed = false;
    });

    it('disables push and says it is not set up when the server has no key (en)', async () => {
        vi.mocked(api.getVapidPublicKey).mockResolvedValue({ data: { public_key: '' } } as never);
        await renderPage('en');
        expect(await screen.findByText('Push notifications are not set up on this server.')).toBeInTheDocument();
        expect(pushButton()).toBeDisabled();
    });

    it('disables push and says it is not set up when the server has no key (de)', async () => {
        vi.mocked(api.getVapidPublicKey).mockResolvedValue({ data: { public_key: '' } } as never);
        await renderPage('de');
        expect(await screen.findByText('Push-Benachrichtigungen sind auf diesem Server nicht eingerichtet.')).toBeInTheDocument();
        expect(pushButton()).toBeDisabled();
    });

    it('keeps the button disabled until the server has answered', async () => {
        vi.mocked(api.getVapidPublicKey).mockReturnValue(new Promise(() => {}));
        await renderPage('en');
        expect(pushButton()).toBeDisabled();
        expect(screen.queryByText('Push notifications are not set up on this server.')).not.toBeInTheDocument();
    });

    it('enables push when the server has a key', async () => {
        vi.mocked(api.getVapidPublicKey).mockResolvedValue({ data: { public_key: 'BPublicKey' } } as never);
        await renderPage('en');
        await waitFor(() => expect(pushButton()).toBeEnabled());
        expect(screen.queryByText('Push notifications are not set up on this server.')).not.toBeInTheDocument();
    });

    it('lets a device that is subscribed switch push off even if the key is gone', async () => {
        notifications.pushSubscribed = true;
        vi.mocked(api.getVapidPublicKey).mockResolvedValue({ data: { public_key: '' } } as never);
        await renderPage('en');
        await screen.findByText('Push notifications are not set up on this server.');
        expect(pushButton()).toBeEnabled();
    });

    it('does not ask for the key in a browser without push', async () => {
        notifications.isPushSupported = false;
        await renderPage('en');
        expect(screen.getByText('Push notifications are not supported by this browser.')).toBeInTheDocument();
        expect(api.getVapidPublicKey).not.toHaveBeenCalled();
    });

    it('treats a failed key request as not set up', async () => {
        vi.mocked(api.getVapidPublicKey).mockRejectedValue(new Error('offline'));
        await renderPage('en');
        expect(await screen.findByText('Push notifications are not set up on this server.')).toBeInTheDocument();
        expect(pushButton()).toBeDisabled();
    });
});

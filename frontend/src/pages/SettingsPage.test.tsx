import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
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
    getMailStatus: vi.fn(),
    sendTestMail: vi.fn(),
}));

const showToast = vi.hoisted(() => vi.fn());
vi.mock('../context/ToastContext', () => ({
    useToast: () => ({ showToast }),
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

const renderPage = async (language: 'en' | 'de', userOverrides: Record<string, unknown> = {}) => {
    const i18n = createInstance();
    await i18n.use(initReactI18next).init({
        lng: language,
        fallbackLng: 'en',
        resources: { en: { translation: en }, de: { translation: de } },
        interpolation: { escapeValue: false },
    });
    const wrap = (children: ReactNode) => (
        <I18nextProvider i18n={i18n}>
            <UserContext.Provider value={{ currentUser: { ...user, ...userOverrides }, refreshUser: async () => {}, logout: () => {} } as unknown as UserContextType}>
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
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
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

describe('SettingsPage mail', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        notifications.isPushSupported = false;
        notifications.pushSubscribed = false;
    });

    const emailField = () => screen.getByLabelText(/^(Email Address|E-Mail Adresse)$/i);
    const testButton = () => screen.getByRole('button', { name: /^(Send test mail|Test-Mail senden)$/ });

    it('shows the hub address read-only with the hub note', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        await renderPage('en', { email: 'kid@example.com', email_from_hub: true });
        expect(emailField()).toHaveAttribute('readonly');
        expect(emailField()).toHaveValue('kid@example.com');
        expect(screen.getByText('From the family hub')).toBeInTheDocument();
    });

    it('has the hub note in German', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        await renderPage('de', { email: 'kid@example.com', email_from_hub: true });
        expect(screen.getByText('Aus dem Familien-Hub')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Test-Mail senden' })).toBeInTheDocument();
    });

    it('leaves the field editable when the address is not from the hub', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        await renderPage('en');
        expect(emailField()).not.toHaveAttribute('readonly');
        expect(screen.queryByText('From the family hub')).not.toBeInTheDocument();
        await waitFor(() => expect(testButton()).toBeEnabled());
    });

    it('disables field and button with a note when mail is not configured', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: false } } as never);
        await renderPage('en');
        expect(await screen.findByText('Mails are not set up on this server.')).toBeInTheDocument();
        expect(emailField()).toBeDisabled();
        expect(testButton()).toBeDisabled();
    });

    it('treats a failed status call (Python: 404) as not set up', async () => {
        vi.mocked(api.getMailStatus).mockRejectedValue(new Error('404'));
        await renderPage('de');
        expect(await screen.findByText('E-Mails sind auf diesem Server nicht eingerichtet.')).toBeInTheDocument();
        expect(emailField()).toBeDisabled();
        expect(testButton()).toBeDisabled();
    });

    it('keeps the button disabled until the server has answered', async () => {
        vi.mocked(api.getMailStatus).mockReturnValue(new Promise(() => {}));
        await renderPage('en');
        expect(testButton()).toBeDisabled();
        expect(screen.queryByText('Mails are not set up on this server.')).not.toBeInTheDocument();
    });

    it('posts the test mail and says it was sent', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        vi.mocked(api.sendTestMail).mockResolvedValue({ data: { message: 'Test mail sent' } } as never);
        await renderPage('en', { email: 'kid@example.com' });
        await waitFor(() => expect(testButton()).toBeEnabled());
        fireEvent.click(testButton());
        expect(api.sendTestMail).toHaveBeenCalledTimes(1);
        await waitFor(() => expect(showToast).toHaveBeenCalledWith('Test mail sent', 'success'));
    });

    it('shows the backend detail when the test mail fails', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        vi.mocked(api.sendTestMail).mockRejectedValue({ response: { data: { detail: 'You have no e-mail address' } } });
        await renderPage('en');
        await waitFor(() => expect(testButton()).toBeEnabled());
        fireEvent.click(testButton());
        await waitFor(() => expect(showToast).toHaveBeenCalledWith('You have no e-mail address', 'error'));
    });

    it.each([
        ['Mails are not set up on this server', 'Mails are not set up on this server'],
        ['You have no e-mail address', 'You have no e-mail address'],
        ['The mail service refused the test mail', 'The mail service refused the test mail'],
        ['The mail service could not be reached', 'The mail service could not be reached'],
        ['Too many test mails today', 'Too many test mails today'],
    ])('maps the detail "%s" to its English text', async (detail, text) => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        vi.mocked(api.sendTestMail).mockRejectedValue({ response: { data: { detail } } });
        await renderPage('en');
        await waitFor(() => expect(testButton()).toBeEnabled());
        fireEvent.click(testButton());
        await waitFor(() => expect(showToast).toHaveBeenCalledWith(text, 'error'));
    });

    it.each([
        ['Mails are not set up on this server', 'Auf diesem Server sind keine E-Mails eingerichtet'],
        ['You have no e-mail address', 'Du hast keine E-Mail-Adresse'],
        ['The mail service refused the test mail', 'Der Mail-Dienst hat die Test-Mail abgelehnt'],
        ['The mail service could not be reached', 'Der Mail-Dienst ist nicht erreichbar'],
        ['Too many test mails today', 'Heute zu viele Test-Mails'],
    ])('maps the detail "%s" to German', async (detail, text) => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        vi.mocked(api.sendTestMail).mockRejectedValue({ response: { data: { detail } } });
        await renderPage('de');
        await waitFor(() => expect(testButton()).toBeEnabled());
        fireEvent.click(testButton());
        await waitFor(() => expect(showToast).toHaveBeenCalledWith(text, 'error'));
    });

    it('falls back to the generic text for an unknown detail', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        vi.mocked(api.sendTestMail).mockRejectedValue({ response: { data: { detail: 'Something odd at 10.0.0.1' } } });
        await renderPage('en');
        await waitFor(() => expect(testButton()).toBeEnabled());
        fireEvent.click(testButton());
        await waitFor(() => expect(showToast).toHaveBeenCalledWith('Could not send the test mail.', 'error'));
    });

    it('says the test goes to the saved address', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        await renderPage('en');
        expect(screen.getByText('Sent to your saved address.')).toBeInTheDocument();
    });

    it('says the test goes to the saved address in German', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        await renderPage('de');
        expect(screen.getByText('Geht an deine gespeicherte Adresse.')).toBeInTheDocument();
    });

    it('omits the email from the saved body when it comes from the hub', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        vi.mocked(api.updateUser).mockResolvedValue({ data: {} } as never);
        await renderPage('en', { email: 'kid@example.com', email_from_hub: true });
        fireEvent.click(screen.getByRole('button', { name: 'Save Settings' }));
        expect(api.updateUser).toHaveBeenCalledWith(1, { notifications_enabled: true });
    });

    it('sends the email when it is the person\'s own', async () => {
        vi.mocked(api.getMailStatus).mockResolvedValue({ data: { configured: true } } as never);
        vi.mocked(api.updateUser).mockResolvedValue({ data: {} } as never);
        await renderPage('en', { email: 'kid@example.com' });
        fireEvent.click(screen.getByRole('button', { name: 'Save Settings' }));
        expect(api.updateUser).toHaveBeenCalledWith(1, { email: 'kid@example.com', notifications_enabled: true });
    });
});

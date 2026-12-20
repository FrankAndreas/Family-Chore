import axios from 'axios';

import type { User } from './types';
import { loginAddress, renewNow, type HubLinks } from './utils/hubAddress';
import { shrinkPhoto } from './utils/shrinkPhoto';

// ── Logged out: the API's 401 sends the browser to the family hub's login ──
// The login is the family hub's cookie (spec 2026-10-30), which the browser sends by itself (withCredentials)
const API_BASE_URL = import.meta.env.VITE_API_BASE_URL || 'http://localhost:8000';

const api = axios.create({
    baseURL: API_BASE_URL,
    headers: {
        'Content-Type': 'application/json',
        // The backend takes changes made with the hub cookie only with this header: another site can make a browser
        // send the cookie, but not the header
        'X-Requested-With': 'chores',
    },
    withCredentials: true,
});

// Extend AxiosRequestConfig to support skipAuthRedirect flag
declare module 'axios' {
    interface AxiosRequestConfig {
        skipAuthRedirect?: boolean;
    }
}

// Add response interceptor to handle 401s: the login ended (logged out in the hub, a new PIN), so log in at the
// family hub, which sends the browser back here afterwards
api.interceptors.response.use(
    (response) => response,
    (error) => {
        if (error.response && error.response.status === 401) {
            // Skip redirect for requests that opt out (e.g. FamilyDashboard, which works without a login)
            const skipRedirect = error.config?.skipAuthRedirect || error.config?.url?.endsWith('/hub');
            if (!skipRedirect) void goToHub();
        }
        return Promise.reject(error);
    }
);

// Where the family hub is (HUB_PUBLIC_URL), and where "Logout" goes (at home the hub, outside Cloudflare Access)
async function hubLinks(): Promise<HubLinks> {
    return (await api.get<HubLinks>('/hub')).data;
}

// To the hub's login; with next=, the hub sends the browser back here afterwards. Outside the page stays and shows
// the error
export async function goToHub(next: string | null = window.location.href): Promise<void> {
    const address = loginAddress(await hubLinks(), next);
    if (address) window.location.href = address;
}

// The browser's storage, if it may be used (blocked site data, private windows: null)
function storage(): Storage | null {
    try {
        return window.localStorage;
    } catch {
        return null;
    }
}

// The hub login is in its last week: through the hub once (hubAddress.renewNow), which sends the browser back here
export function renewsAtHub(headers: Record<string, unknown>): boolean {
    if (!renewNow(headers, storage())) return false;
    void goToHub();
    return true;
}

// "Log out": the hub ends the login, for this app and every other family app, then shows its login (back here after)
export async function goToHubLogout(): Promise<void> {
    const { logout_url } = await hubLinks();
    // Outside, Cloudflare's logout (an address on this site) ends the e-mail-code login; at home the hub's page does,
    // and leads back here after the next login
    window.location.href = logout_url.startsWith('/')
        ? logout_url
        : `${logout_url}?next=${encodeURIComponent(window.location.origin)}`;
}

// User APIs
export const getMe = () => api.get<User>('/users/me');
// The family dashboard's look, picked by a parent (light themes design 2026-11-29)
export const getFamilyTheme = () => api.get<{ theme: string }>('/settings/theme/family', { skipAuthRedirect: true });
export const setFamilyTheme = (theme: string) => api.put<{ theme: string }>('/settings/theme/family', { theme });

export const getUsers = () => api.get('/users/');
export const getUsersAdmin = () => api.get('/users/admin');


export const updateUser = (id: number, data: Partial<User>) =>
    api.put(`/users/${id}`, data);

export const getRemovedUsers = () => api.get<User[]>('/users/removed');

export const deleteUser = (id: number) =>
    api.delete(`/users/${id}`);

export const penalizeUser = (user_id: number, points: number, reason: string) =>
    api.post(`/users/${user_id}/penalize`, { points, reason });

// Role APIs
export const getRoles = () => api.get('/roles/');

export const updateRole = (role_id: number, multiplier_value: number) =>
    api.put(`/roles/${role_id}`, { multiplier_value });

export const createRole = (name: string, multiplier_value: number) =>
    api.post('/roles/', { name, multiplier_value });

export const deleteRole = (role_id: number, reassign_to_role_id?: number) =>
    api.delete(`/roles/${role_id}`, { params: { reassign_to_role_id } });

export const getRoleUsers = (role_id: number) =>
    api.get(`/roles/${role_id}/users`);

// Task APIs
export const getTasks = () => api.get('/tasks/');

export const createTask = (taskData: {
    name: string;
    description: string;
    base_points: number;
    assigned_role_id: number | null;  // Can be null for "All Family Members" tasks
    schedule_type: string;
    default_due_time: string;
    recurrence_min_days?: number | null;  // For recurring tasks
    recurrence_max_days?: number | null;  // For recurring tasks
    requires_photo_verification?: boolean;
}) => api.post('/tasks/', taskData);

export const triggerDailyReset = () => api.post('/daily-reset/');

export const getUserDailyTasks = (user_id: number) =>
    api.get(`/tasks/daily/${user_id}`);

export const getPendingTasks = () => api.get('/tasks/pending');

export const completeTask = (instance_id: number, actual_user_id?: number) =>
    api.post(`/tasks/${instance_id}/complete`, null, {
        params: { actual_user_id }
    });

export const updateTask = (task_id: number, taskData: Partial<{
    name: string;
    description: string;
    base_points: number;
    assigned_role_id: number | null;
    schedule_type: string;
    default_due_time: string;
    recurrence_min_days?: number | null;
    recurrence_max_days?: number | null;
    requires_photo_verification?: boolean;
}>) => api.put(`/tasks/${task_id}`, taskData);

export const uploadTaskPhoto = async (instance_id: number, photo_file: File) => {
    const formData = new FormData();
    const photo = await shrinkPhoto(photo_file);
    formData.append('file', photo, photo === photo_file ? photo_file.name : 'photo.jpg');
    return api.post(`/tasks/${instance_id}/upload-photo`, formData, {
        headers: {
            'Content-Type': 'multipart/form-data'
        }
    });
};

export const getReviewQueue = () => api.get('/tasks/review-queue');

export const reviewTask = (instance_id: number, is_approved: boolean, reject_reason?: string) =>
    api.post(`/tasks/${instance_id}/review`, { is_approved, reject_reason });

export const deleteTask = (task_id: number) => api.delete(`/tasks/${task_id}`);

// Task Import/Export APIs
export interface TaskImportItem {
    name: string;
    description: string;
    base_points: number;
    assigned_role: string | null;
    schedule_type: string;
    default_due_time: string;
    recurrence_min_days?: number | null;
    recurrence_max_days?: number | null;
    requires_photo_verification?: boolean;
}

export interface TasksExport {
    version: string;
    exported_at: string;
    tasks: TaskImportItem[];
}

export interface ImportResult {
    success: boolean;
    created: string[];
    skipped: string[];
    errors: string[];
    summary: string;
}

export const exportTasks = () => api.get<TasksExport>('/tasks/export');

export const importTasks = (data: { tasks: TaskImportItem[], skip_duplicates?: boolean }) =>
    api.post<ImportResult>('/tasks/import', data);


// Reward APIs
// The list is cached for 60 s (the server's Cache-Control); after a change of one's own, ask for it fresh: deleting or
// editing /rewards/{id} doesn't clear the browser's copy of /rewards/
export const getRewards = (fresh = false) => api.get('/rewards/', fresh ? { headers: { 'Cache-Control': 'no-cache' } } : undefined);

export const createReward = (rewardData: {
    name: string;
    cost_points: number;
    description?: string;
    tier_level?: number;
}) => api.post('/rewards/', rewardData);

export const updateReward = (reward_id: number, rewardData: Partial<{
    name: string;
    cost_points: number;
    description: string;
    tier_level: number;
}>) => api.put(`/rewards/${reward_id}`, rewardData);

export const deleteReward = (reward_id: number) => api.delete(`/rewards/${reward_id}`);

export const setUserGoal = (user_id: number, reward_id: number) =>
    api.post(`/users/${user_id}/goal?reward_id=${reward_id}`);

export interface RedemptionResponse {
    success: boolean;
    transaction_id?: number;
    reward_name?: string;
    points_spent?: number;
    remaining_points?: number;
    error?: string;
}

export const redeemReward = (reward_id: number) =>
    api.post<RedemptionResponse>(`/rewards/${reward_id}/redeem`);

export interface SplitContribution {
    user_id: number;
    points: number;
}

export interface SplitRedemptionResponse {
    success: boolean;
    reward_name?: string;
    total_points?: number;
    transactions?: { user_id: number; user_name: string; points: number; transaction_id: number }[];
    error?: string;
}


export const redeemRewardSplit = (reward_id: number, contributions: SplitContribution[]) =>
    api.post<SplitRedemptionResponse>(`/rewards/${reward_id}/redeem-split`, { contributions });


// Transaction APIs
export interface TransactionHeader {
    skip?: number;
    limit?: number;
    txn_type?: string;
    search?: string;
    start_date?: string;
    end_date?: string;
    user_id?: number;
}

export const getUserTransactions = (user_id: number, filters: TransactionHeader = {}) =>
    api.get(`/users/${user_id}/transactions`, { params: { skip: 0, limit: 100, ...filters } });


export const getAllTransactions = (filters: TransactionHeader = {}) =>
    api.get('/transactions', { params: { skip: 0, limit: 100, ...filters } });

// Analytics APIs
export interface WeeklyStats {
    date: string;
    [user: string]: number | string; // Date + dynamic user keys
}

export interface DistributionStat {
    name: string;
    value: number;
    role: string;
}

export const getWeeklyStats = () => api.get<WeeklyStats[]>('/analytics/weekly');

export const getPointsDistribution = () => api.get<DistributionStat[]>('/analytics/distribution');

// Analytics — Heatmap & Summary
export interface HeatmapDay {
    date: string;
    count: number;
}

export interface UserHeatmap {
    user_id: number;
    nickname: string;
    days: HeatmapDay[];
}

export interface HeatmapResponse {
    users: UserHeatmap[];
}

export interface StreakInfo {
    nickname: string;
    current_streak: number;
}

export interface TopPerformer {
    nickname: string;
    count: number;
}

export interface AnalyticsSummary {
    week_total_tasks: number;
    top_performer: TopPerformer | null;
    streaks: StreakInfo[];
}

export const getHeatmapData = (days = 30) =>
    api.get<HeatmapResponse>('/analytics/heatmap', { params: { days } });

export const getAnalyticsSummary = () =>
    api.get<AnalyticsSummary>('/analytics/summary');

export interface HeatmapTaskDetail {
    task_name: string;
    base_points: number;
    completed_at: string;
}

export interface HeatmapDayDetails {
    user_id: number;
    nickname: string;
    date: string;
    tasks: HeatmapTaskDetail[];
}

export const getHeatmapDayDetails = (userId: number, date: string) =>
    api.get<HeatmapDayDetails>('/analytics/heatmap/details', { params: { user_id: userId, date } });

// Notification APIs
export const getUserNotifications = (user_id: number, unreadOnly = false) =>
    api.get<import('./types').Notification[]>(`/notifications/${user_id}`, { params: { unread_only: unreadOnly } });

export const markNotificationRead = (notification_id: number) =>
    api.post<import('./types').Notification>(`/notifications/${notification_id}/read`);

export const markAllNotificationsRead = () =>
    api.post<boolean>('/notifications/read-all');

export const getVapidPublicKey = () =>
    api.get<{ public_key: string }>('/notifications/push/vapid-public-key');

export const getMailStatus = () =>
    api.get<{ configured: boolean }>('/notifications/mail/status');

export const sendTestMail = () =>
    api.post<{ message: string }>('/notifications/mail/test');

export const subscribePush = (subscription: { endpoint: string; p256dh: string; auth: string }) =>
    api.post('/notifications/push/subscribe', subscription);

export const unsubscribePush = (endpoint: string) =>
    api.delete('/notifications/push/unsubscribe', { data: { endpoint } });

export default api;


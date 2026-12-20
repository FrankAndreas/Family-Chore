import path from 'node:path';
import { expect, request as playwrightRequest, test as base, type APIRequestContext, type APIResponse, type Page } from '@playwright/test';

// The Python with the backend's packages; a path is made absolute (Python warns about relative ones with "..")
const configured = process.env.E2E_PYTHON ?? 'python3';
export const PYTHON = configured.includes('/') ? path.resolve(configured) : configured;

export const HUB = 'http://localhost:8170';
export const FRONTEND = 'http://localhost:3150';
// The hub takes changes only with its own header
const HUB_HEADERS = { 'X-Requested-With': 'hub' };
const ADMIN_PIN = '1111';
const PIN = '1234';

// A login at the hub, in a throwaway API context: its cookies (hub_session, and hub_manage to change things there)
async function hubCookies(name: string, pin: string): Promise<{ token: string; cookies: string }> {
    const context = await playwrightRequest.newContext();
    try {
        const response = await context.post(`${HUB}/api/login`, { data: { name, pin }, headers: HUB_HEADERS });
        expect(response.ok(), await response.text()).toBeTruthy();
        const found = response.headersArray()
            .filter(h => h.name.toLowerCase() === 'set-cookie' && /^hub_(session|manage)=/.test(h.value))
            .map(h => h.value.split(';')[0]);
        const session = found.find(c => c.startsWith('hub_session='));
        expect(session, 'the hub sets hub_session').toBeTruthy();
        return { token: session!.slice('hub_session='.length), cookies: found.join('; ') };
    } finally {
        await context.dispose();
    }
}

// The Admin's login at the hub is kept for the worker (a bcrypt PIN check each time made every test slower); a 401 logs
// in again
let adminCookies: string | undefined;

async function asHubAdmin<T = any>(request: APIRequestContext, method: string, path: string, data?: unknown): Promise<T> {
    let response: APIResponse | undefined;
    for (let attempt = 0; attempt < 2; attempt++) {
        adminCookies ??= (await hubCookies('Admin', ADMIN_PIN)).cookies;
        response = await request.fetch(`${HUB}${path}`, { method, data, headers: { ...HUB_HEADERS, Cookie: adminCookies } });
        if (response.status() !== 401) break;
        adminCookies = undefined;
    }
    expect(response!.ok(), `${method} ${path}: ${await response!.text()}`).toBeTruthy();
    return response!.json();
}

// A person of the test's own in the hub, with access to this app (the hub tile with the key "chores", made on first
// use); returns their hub login. Invented names only: the repository is public
export async function newPerson(request: APIRequestContext, role: 'PARENT' | 'CHILD' = 'PARENT'): Promise<{ name: string; token: string; id: number }> {
    const name = `${role === 'PARENT' ? 'Eli' : 'Kim'}${Date.now().toString(36).slice(-4)}${Math.random().toString(36).slice(2, 5)}`;
    const person = await asHubAdmin(request, 'POST', '/api/people', { name, pin: PIN, role });
    const tiles = await asHubAdmin<{ id: number; app_key: string | null; people: number[] }[]>(request, 'GET', '/api/tiles/manage');
    let tile = tiles.find(t => t.app_key === 'chores');
    if (!tile) tile = await asHubAdmin(request, 'POST', '/api/tiles', { name: 'Ämtli', local_url: FRONTEND, app_key: 'chores' });
    await asHubAdmin(request, 'PATCH', `/api/tiles/${tile!.id}`, { people: [...new Set([...tile!.people, person.id])] });
    const { token } = await hubCookies(name, PIN);
    return { name, token, id: person.id };
}

// A person's colour in the hub, which the app takes over with the people (a parent sets it, as in the people management)
export async function setHubColour(request: APIRequestContext, person: { id: number }, color: string): Promise<void> {
    await asHubAdmin(request, 'PATCH', `/api/people/${person.id}`, { color });
}

// Logged in as at home: the hub's cookie in the browser. Collects errors in the browser console for the test to check
export async function login(page: Page, person: { token: string }, path = '/'): Promise<string[]> {
    const errors: string[] = [];
    page.on('pageerror', e => errors.push(String(e)));
    // The Python backend has no mails and answers 404 to the Settings page's status call: the page treats that as "not set up"
    page.on('console', m => {
        if (m.type() === 'error' && !m.location().url.endsWith('/notifications/mail/status')) errors.push(m.text());
    });
    await page.context().addCookies([{ name: 'hub_session', value: person.token, url: FRONTEND }]);
    await page.goto(path);
    return errors;
}

// A task for the test, deleted with its instances when the test is over. Every instance a test leaves is one more in
// the lists of the tests after it (the daily reset makes one for each active person), which made the run slower and
// slower
const API = 'http://localhost:8160';
const made: { id: number; headers: Record<string, string> }[] = [];

export async function createTask(request: APIRequestContext, person: { token: string }, data: Record<string, unknown>): Promise<APIResponse> {
    const headers = { Authorization: `Bearer ${person.token}` };
    const response = await request.post(`${API}/tasks/`, { headers, data });
    if (response.ok()) made.push({ id: (await response.json()).id, headers });
    return response;
}

export const test = base.extend<{ cleanUpTasks: void }>({
    cleanUpTasks: [async ({ request }, use) => {
        await use();
        for (const { id, headers } of made.splice(0)) await request.delete(`${API}/tasks/${id}`, { headers }).catch(() => {});
    }, { auto: true }],
});
export { expect };

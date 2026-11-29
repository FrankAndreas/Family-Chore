import { expect, test, type APIRequestContext } from '@playwright/test';
import { login, newPerson } from './helpers';

// The small things left from the family-look migration (2026-11-29)
const API = 'http://localhost:8160';
type Person = { name: string; token: string };
const auth = (p: Person) => ({ Authorization: `Bearer ${p.token}` });
const unique = (prefix: string) => `${prefix} ${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`;

// A task of a person's own for today, done, so they have points (or left open)
async function ownTask(request: APIRequestContext, parent: Person, doer: Person, fields: Record<string, unknown> = {}, done = true) {
    const name = unique('Aufgabe');
    expect((await request.post(`${API}/tasks/`, { headers: auth(parent), data: { name, description: 'Etwas', base_points: 5,
        schedule_type: 'daily', default_due_time: '08:00', recurrence_min_days: 3, recurrence_max_days: 5, ...fields } })).ok()).toBe(true);
    await request.get(`${API}/users/me`, { headers: auth(doer) });
    await request.post(`${API}/daily-reset/`, { headers: auth(parent) });
    const pending: { id: number; task?: { name: string }; user?: { nickname: string } }[] = await (await request.get(`${API}/tasks/pending`, { headers: auth(parent) })).json();
    const mine = pending.find(i => i.task?.name === name && i.user?.nickname === doer.name);
    expect(mine).toBeTruthy();
    if (done) expect((await request.post(`${API}/tasks/${mine!.id}/complete`, { headers: auth(doer) })).ok()).toBe(true);
    return name;
}

test('the "can afford" badge doesn\'t cover the redeem button', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    const reward = unique('Glace');
    expect((await request.post(`${API}/rewards/`, { headers: auth(parent), data: { name: reward, cost_points: 1, description: 'Kalt', tier_level: 1 } })).ok()).toBe(true);
    await ownTask(request, parent, parent);
    await login(page, parent, '/rewards');
    const card = page.getByRole('heading', { name: reward, exact: true }).locator('xpath=ancestor::div[contains(@class,"glass-card")][1]');
    const badge = card.getByText(/Can afford/);
    const redeem = card.getByRole('button', { name: /Redeem/ });
    await expect(redeem).toBeVisible();
    const [a, b] = [await badge.boundingBox(), await redeem.boundingBox()];
    const overlap = a!.x < b!.x + b!.width && b!.x < a!.x + a!.width && a!.y < b!.y + b!.height && b!.y < a!.y + a!.height;
    expect(overlap).toBe(false);
});

test('a locked reward doesn\'t lift on hover', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    const reward = unique('Ausflug');
    expect((await request.post(`${API}/rewards/`, { headers: auth(parent), data: { name: reward, cost_points: 900, description: 'Weit', tier_level: 3 } })).ok()).toBe(true);
    await login(page, await newPerson(request, 'CHILD'), '/rewards');
    const card = page.getByRole('heading', { name: reward, exact: true }).locator('xpath=ancestor::div[contains(@class,"glass-card")][1]');
    await expect(card.getByText(/Locked/)).toBeVisible();
    await card.hover();
    await page.waitForTimeout(300);
    expect(await card.evaluate(e => getComputedStyle(e).translate)).toMatch(/^(none|0px( 0px)?)$/);
});

test('the photo of a task can be chosen with the keyboard', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    const child = await newPerson(request, 'CHILD');
    await ownTask(request, parent, child, { requires_photo_verification: true }, false);
    await login(page, child, '/dashboard');
    const input = page.locator('input[type="file"]').first();
    await input.focus();
    await expect(input).toBeFocused();
});

test('the breadcrumb names the history tab', async ({ page, request }) => {
    await login(page, await newPerson(request, 'CHILD'), '/dashboard');
    await page.getByRole('button', { name: /History/ }).click();
    await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText('History');
});

test('a person\'s tasks on the family dashboard: a heading with a button, not a heading inside a button', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    await ownTask(request, parent, parent, {}, false);
    await login(page, parent, '/family-dashboard');
    const heading = page.getByRole('heading', { name: new RegExp(parent.name) });
    await expect(heading.getByRole('button')).toHaveCount(1);
    expect(await page.locator('button h3, button h2, button h4').count()).toBe(0);
});

test('the heatmap has a card frame', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    await ownTask(request, parent, parent);
    await login(page, parent, '/admin/analytics');
    const frame = page.getByRole('button', { name: /: 1 task/ }).first().locator('xpath=ancestor::div[contains(@class,"glass-card")][1]');
    await expect(frame).toBeVisible();
});

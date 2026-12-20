import { FRONTEND, createTask, expect, login, newPerson, test } from './helpers';

// Themes (family-hub design 2026-11-28): the family look from family-hub-theme, with the person's theme from the hub
test('the page loads theme-init.js', async ({ request }) => {
    const response = await request.get(`${FRONTEND}/theme-init.js`);
    expect(response.status()).toBe(200);
    expect(response.headers()['content-type']).toContain('javascript');
    expect(await response.text()).toContain('family-theme');
});

test('the person theme is applied after login', async ({ page, request }) => {
    // A static file of the app's origin: a page without a login goes on to the hub's login at once
    await page.goto('/theme-init.js');
    await page.evaluate(() => localStorage.removeItem('family-theme'));
    const errors = await login(page, await newPerson(request, 'PARENT'));
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'aurora');
    // Applied from who is logged in (written to storage), not only from the last page load
    await expect.poll(() => page.evaluate(() => localStorage.getItem('family-theme'))).toBe('aurora');
    expect(errors).toEqual([]);
});

// The family dashboard has no login: the default look, never the last person's
test('the family dashboard shows the default theme', async ({ page }) => {
    await page.goto('/theme-init.js');
    await page.evaluate(() => localStorage.setItem('family-theme', 'stale'));
    await page.goto('/family-dashboard');
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'aurora');
    // Applied by the page (written to storage), not only the start script's fallback for an unknown name
    await expect.poll(() => page.evaluate(() => localStorage.getItem('family-theme'))).toBe('aurora');
});

// Tailwind's spacing utilities work next to the old CSS (its reset is in the base layer, not above every layer)
test('Tailwind spacing utilities take effect', async ({ page, request }) => {
    await login(page, await newPerson(request, 'PARENT'), '/settings');
    const save = page.getByRole('button', { name: 'Save Settings' });
    await expect(save).toBeVisible();
    await expect.poll(() => save.evaluate(e => getComputedStyle(e).marginTop)).toBe('16px');
    // The email field is named by its label
    await expect(page.getByLabel('Email Address')).toBeVisible();
});

// The history filters and badges are shared by the child dashboard and the family dashboard; their rules lived in the
// admin pages' CSS, which only loads once an admin page was opened (lazy chunks), so a child's page had them unstyled
test('a child page opened directly styles its badges and filters', async ({ page, request }) => {
    await login(page, await newPerson(request, 'CHILD'), '/dashboard');
    const bonus = page.getByText(/Daily Bonus Available/);
    await expect(bonus).toBeVisible();
    await expect.poll(() => bonus.evaluate(e => getComputedStyle(e).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)');
    await page.getByRole('button', { name: /History/ }).click();
    const search = page.getByPlaceholder(/Search description/);
    await expect(search).toBeVisible();
    const strong = await page.evaluate(() => {
        const probe = document.createElement('div');
        probe.style.color = 'var(--fh-line-strong)';
        document.body.append(probe);
        const value = getComputedStyle(probe).color;
        probe.remove();
        return value;
    });
    await expect.poll(() => search.evaluate(e => getComputedStyle(e).borderTopColor)).toBe(strong);
});

// A child's day: the bonus pill at its large size (an always-loaded .badge rule shrank it), a task marked complete
test('a child marks a task complete', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    const auth = { Authorization: `Bearer ${parent.token}` };
    // Its own name: the tests share one database
    const name = `Zimmer lüften ${Date.now().toString(36)}`;
    const created = await createTask(request, parent, { name, description: 'Fenster auf', base_points: 5, schedule_type: 'daily', default_due_time: '23:00' });
    expect(created.ok(), await created.text()).toBeTruthy();
    const child = await newPerson(request, 'CHILD');
    await login(page, child, '/dashboard');
    await page.waitForResponse(r => r.url().includes('/users/me') || r.url().includes('/tasks/daily'), { timeout: 5000 }).catch(() => {});
    await request.post('http://localhost:8160/daily-reset/', { headers: auth });
    await page.reload();
    const bonus = page.getByText(/Daily Bonus Available/);
    await expect(bonus).toBeVisible();
    expect(await bonus.evaluate(e => getComputedStyle(e).fontSize)).toBe('18px');
    const card = page.getByRole('heading', { name });
    await expect(card).toBeVisible();
    await page.locator('div').filter({ has: card }).getByRole('button', { name: 'Mark Complete' }).last().click();
    await expect(card).toBeHidden();
    await expect(page.getByText(/You have [1-9]\d* points/)).toBeVisible();
});

// The reward hub: a parent adds a reward with the form (its fields named by their labels), a child picks it as goal
test('a parent adds a reward, a child makes it the goal', async ({ page, request, browser }, info) => {
    const reward = `Glace ${Date.now().toString(36)}`;
    await login(page, await newPerson(request, 'PARENT'), '/rewards');
    await page.getByRole('button', { name: /Add New Reward/ }).click();
    await page.getByLabel('Reward Name').fill(reward);
    await page.getByLabel('Cost (Points)').fill('30');
    await page.getByRole('button', { name: 'Create Reward' }).click();
    await expect(page.getByRole('heading', { name: reward })).toBeVisible();

    const context = await browser.newContext({ ...info.project.use });
    const child = await context.newPage();
    await login(child, await newPerson(request, 'CHILD'), '/rewards');
    const card = child.getByRole('heading', { name: reward, exact: true }).locator('xpath=ancestor::div[contains(@class,"glass-card")][1]');
    await card.getByRole('button', { name: 'Set as Goal' }).click();
    await expect(child.getByRole('heading', { name: '🎯 Current Goal' })).toBeVisible();
    await context.close();
});

// A reward of a higher tier is locked for a new child, and says which tier opens it
test('a locked reward names its tier', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    const name = `Ausflug ${Date.now().toString(36)}`;
    const created = await request.post('http://localhost:8160/rewards/', {
        headers: { Authorization: `Bearer ${parent.token}` },
        data: { name, cost_points: 400, description: 'Weit weg', tier_level: 3 },
    });
    expect(created.ok(), await created.text()).toBeTruthy();
    await login(page, await newPerson(request, 'CHILD'), '/rewards');
    const card = page.getByRole('heading', { name, exact: true }).locator('xpath=ancestor::div[contains(@class,"glass-card")][1]');
    await expect(card.getByText(/Locked/)).toHaveText(/Locked \(Reach Gold tier\)/);
});

// On a white card a 1px border changing colour is hard to see: a focused field also gets a ring (light themes design)
test('a focused field shows a ring in the light themes', async ({ page, request }) => {
    await page.route('**/users/me', async route => {
        if (route.request().method() !== 'GET') return route.fallback();
        const response = await route.fetch();
        await route.fulfill({ response, json: { ...(await response.json()), theme: 'light' } });
    });
    // The e-mail field is disabled where mails are not set up (as in this test backend): pretend they are
    await page.route('**/notifications/mail/status', route => route.fulfill({ json: { configured: true } }));
    await login(page, await newPerson(request, 'PARENT'), '/settings');
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    const field = page.getByLabel('Email Address');
    await field.focus();
    await expect.poll(() => field.evaluate(e => getComputedStyle(e).boxShadow)).toMatch(/rgb.*\dpx/);
});

// The family dashboard's own look, picked by a parent (light themes design 2026-11-29). One worker: the setting is
// the family's, so each test puts it back
const API = 'http://localhost:8160';
const pickFamilyTheme = (request: import('@playwright/test').APIRequestContext, token: string, theme: string) =>
    request.put(`${API}/settings/theme/family`, { data: { theme }, headers: { Authorization: `Bearer ${token}` } });

test('the family dashboard shows the family theme', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    expect((await pickFamilyTheme(request, parent.token, 'pastel')).ok()).toBe(true);
    try {
        await login(page, parent, '/family-dashboard');
        await expect(page.locator('html')).toHaveAttribute('data-theme', 'pastel');
    } finally {
        await pickFamilyTheme(request, parent.token, 'aurora');
    }
});

test('the family dashboard follows a new family theme', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    await pickFamilyTheme(request, parent.token, 'aurora');
    try {
        await login(page, parent, '/family-dashboard?themeRefresh=1000');
        await expect(page.locator('html')).toHaveAttribute('data-theme', 'aurora');
        expect((await pickFamilyTheme(request, parent.token, 'light')).ok()).toBe(true);
        await expect(page.locator('html')).toHaveAttribute('data-theme', 'light', { timeout: 5000 });
    } finally {
        await pickFamilyTheme(request, parent.token, 'aurora');
    }
});

test('a parent picks the family theme in Settings, a child cannot', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    await login(page, parent, '/settings');
    const select = page.getByLabel('Family dashboard look');
    await expect(select).toBeVisible();
    try {
        await select.selectOption({ label: 'Pastel' });
        await expect.poll(async () => (await (await request.get(`${API}/settings/theme/family`, { headers: { Authorization: `Bearer ${parent.token}` } })).json()).theme).toBe('pastel');
    } finally {
        await pickFamilyTheme(request, parent.token, 'aurora');
    }
    const child = await newPerson(request, 'CHILD');
    await page.context().clearCookies();
    await login(page, child, '/settings');
    await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
    await expect(page.getByLabel('Family dashboard look')).toHaveCount(0);
});

// A short hub outage must not reset a person's look to the default (only a logout or no access does)
test('a hub outage keeps the theme', async ({ page, request }) => {
    let down = false;
    await page.route('**/users/me', async route => {
        if (down) return route.fulfill({ status: 503, json: { detail: 'hub_unavailable' } });
        const response = await route.fetch();
        await route.fulfill({ response, json: { ...(await response.json()), theme: 'pastel' } });
    });
    await login(page, await newPerson(request, 'CHILD'), '/dashboard');
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'pastel');
    down = true;
    await page.reload();
    await expect(page.getByRole('button', { name: /try again|nochmals|erneut/i })).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'pastel');
});

// The family dashboard on the kitchen tablet: no flash of the default look before its family theme answers
test('the family dashboard keeps its look while the family theme loads', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    await pickFamilyTheme(request, parent.token, 'pastel');
    try {
        await login(page, parent, '/family-dashboard');
        await expect(page.locator('html')).toHaveAttribute('data-theme', 'pastel');
        let release = () => {};
        const held = new Promise<void>(resolve => { release = resolve; });
        await page.route('**/settings/theme/family', async route => { await held; await route.fallback(); });
        try {
            await page.reload();
            await page.waitForTimeout(500);
            await expect(page.locator('html')).toHaveAttribute('data-theme', 'pastel');
        } finally {
            release();
        }
    } finally {
        await pickFamilyTheme(request, parent.token, 'aurora');
    }
});

// A parent's failed save of the family theme says so, and the select shows what is stored
test('a failed save of the family theme says so', async ({ page, request }) => {
    await login(page, await newPerson(request, 'PARENT'), '/settings');
    await page.route('**/settings/theme/family', route => route.request().method() === 'PUT'
        ? route.fulfill({ status: 500, json: { detail: 'boom' } }) : route.fallback());
    await page.getByLabel('Family dashboard look').selectOption({ label: 'Pastel' });
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(page.getByLabel('Family dashboard look')).toHaveValue('aurora');
});

// The phone's browser bar takes the theme's page colour, after the login and from the first paint of the next load
test("the phone's browser bar has the theme's colour", async ({ page, request }) => {
    await page.route('**/users/me', async route => {
        const response = await route.fetch();
        await route.fulfill({ response, json: { ...(await response.json()), theme: 'pastel' } });
    });
    await login(page, await newPerson(request, 'CHILD'), '/dashboard');
    const bar = page.locator('meta[name="theme-color"]');
    await expect(bar).toHaveAttribute('content', '#fbf7f1');
    await page.reload();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'pastel');
    await expect(bar).toHaveAttribute('content', '#fbf7f1');
});

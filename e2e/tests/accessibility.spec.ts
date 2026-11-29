import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { login, newPerson, setHubColour } from './helpers';

// Accessibility review 2026-11-08: axe finds nothing on any page, for a parent and a child, on the tablet and a phone,
// so a change that breaks a label, a contrast, a landmark or a heading fails here
async function noViolations(page: Page, state: string) {
    // Loaded: the page's heading is there and the skeletons are gone
    await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
    await expect(page.getByTestId('skeleton-loader')).toHaveCount(0);
    // Cards that slide or fade in: measured once they're there (a spinner or a pulsing dot runs for ever, not waited for)
    await page.waitForFunction(() => document.getAnimations().every(a =>
        a.playState !== 'running' || a.effect?.getTiming().iterations === Infinity));
    const { violations } = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice'])
        .analyze();
    expect(violations.map(v => `${v.id}: ${v.nodes.map(n => n.target.join(' ')).join(', ')}`), state).toEqual([]);
}

// Every theme (light themes design 2026-11-29): only the person's theme in the answer the page sees is changed
const THEMES = ['aurora', 'light', 'pastel'];
async function showTheme(page: Page, theme: string) {
    await page.route('**/users/me', async route => {
        if (route.request().method() !== 'GET') return route.fallback();
        const response = await route.fetch();
        await route.fulfill({ response, json: { ...(await response.json()), theme } });
    });
}

for (const theme of THEMES) test(`a parent's pages (${theme})`, async ({ page, request }) => {
    test.setTimeout(120_000);
    await showTheme(page, theme);
    const errors = await login(page, await newPerson(request, 'PARENT'));
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await expect(page).toHaveURL(/\/admin$/);
    for (const path of ['/admin', '/admin/users', '/admin/tasks', '/admin/roles', '/admin/analytics', '/dashboard', '/rewards', '/settings', '/family-dashboard']) {
        await page.goto(path);
        await noViolations(page, path);
    }
    expect(errors).toEqual([]);
});

for (const theme of THEMES) test(`a child's pages (${theme})`, async ({ page, request }) => {
    await showTheme(page, theme);
    const errors = await login(page, await newPerson(request, 'CHILD'), '/dashboard');
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    for (const path of ['/dashboard', '/rewards', '/settings']) {
        await page.goto(path);
        await noViolations(page, path);
    }
    expect(errors).toEqual([]);
});

// An unknown address: the page that says so, not a crash (it read the dashboard layout's context, which isn't there)
test('an unknown address', async ({ page, request }) => {
    const errors = await login(page, await newPerson(request, 'PARENT'), '/nowhere');
    await expect(page.getByRole('heading', { name: /404/ })).toBeVisible();
    await noViolations(page, '404');
    await page.getByRole('button', { name: /Take Me Home/ }).click();
    await expect(page).toHaveURL(/\/admin$/);
    expect(errors).toEqual([]);
});

// The menu and the family dashboard's tabs say which is shown, not only by colour
test('the page and the tab shown are said', async ({ page, request }, info) => {
    test.skip(info.project.name === 'phone', 'the phone menu is a drawer');
    await login(page, await newPerson(request, 'PARENT'), '/admin/users');
    await expect(page.getByRole('navigation', { name: 'Main Navigation' }).locator('[aria-current="page"]')).toHaveCount(1);
    await page.goto('/family-dashboard');
    const rewards = page.getByRole('button', { name: /Rewards/ });
    await rewards.click();
    await expect(rewards).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByRole('button', { name: /Tasks/ }).first()).toHaveAttribute('aria-pressed', 'false');
});

// A dialog is readable (its panel was 95 % white with the page's light text), keeps the focus inside and closes with
// Escape (themes 2026-11-28, family-chore part 2)
test('a dialog', async ({ page, request }) => {
    const errors = await login(page, await newPerson(request, 'PARENT'), '/admin/tasks');
    await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
    await page.getByRole('button', { name: /Import/ }).click();
    const dialog = page.getByRole('dialog', { name: 'Import Tasks' });
    await expect(dialog).toBeVisible();
    await page.waitForFunction(() => document.getAnimations().every(a =>
        a.playState !== 'running' || a.effect?.getTiming().iterations === Infinity));
    const { violations } = await new AxeBuilder({ page }).include('[role="dialog"]')
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
        .analyze();
    expect(violations.map(v => `${v.id}: ${v.nodes.map(n => n.target.join(' ')).join(', ')}`)).toEqual([]);
    await expect.poll(() => dialog.evaluate(d => d.contains(document.activeElement))).toBe(true);
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    expect(errors).toEqual([]);
});

// The delete-task question in its dialog is readable (its text was a fixed dark grey)
test('the delete-task dialog', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    const created = await request.post('http://localhost:8160/tasks/', {
        headers: { Authorization: `Bearer ${parent.token}` },
        data: { name: 'Plant giessen', description: 'Die Pflanzen im Wohnzimmer', base_points: 5, schedule_type: 'daily', default_due_time: '08:00' },
    });
    expect(created.ok(), await created.text()).toBeTruthy();
    await login(page, parent, '/admin/tasks');
    await page.getByTitle('Delete Task').first().click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await page.waitForFunction(() => document.getAnimations().every(a =>
        a.playState !== 'running' || a.effect?.getTiming().iterations === Infinity));
    const { violations } = await new AxeBuilder({ page }).include('[role="dialog"]')
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
        .analyze();
    expect(violations.map(v => `${v.id}: ${v.nodes.map(n => n.target.join(' ')).join(', ')}`)).toEqual([]);
});

// The phone menu: opens over the page (readable, nearly solid), takes you to a page and closes again
test('the phone menu', async ({ page, request }, info) => {
    test.skip(info.project.name !== 'phone', 'the drawer is the phone layout');
    const errors = await login(page, await newPerson(request, 'PARENT'), '/admin');
    const menu = page.getByRole('navigation', { name: 'Main Navigation' });
    await expect(menu).toBeHidden();
    // The closed bar spans the screen, and the skip link stays out of sight until focused
    const bar = await page.locator('aside').boundingBox();
    expect(bar!.width).toBeGreaterThanOrEqual(page.viewportSize()!.width - 1);
    const skip = await page.getByRole('link', { name: /Skip to main content/ }).boundingBox();
    expect(skip!.y + skip!.height).toBeLessThanOrEqual(0);
    await page.getByRole('button', { name: 'Toggle menu' }).click();
    await expect(menu).toBeVisible();
    const drawer = page.locator('aside');
    const alpha = await drawer.evaluate(e => {
        const m = getComputedStyle(e).backgroundColor.match(/rgba?\(([^)]+)\)/);
        const parts = m ? m[1].split(/[ ,/]+/).filter(Boolean) : [];
        return parts.length === 4 ? Number(parts[3]) : 1;
    });
    expect(alpha).toBeGreaterThanOrEqual(0.9);
    await menu.getByRole('button', { name: /Settings/ }).click();
    await expect(page).toHaveURL(/\/settings$/);
    await expect(menu).toBeHidden();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    expect(errors).toEqual([]);
});

// The analytics figures keep their coloured edge (the old unlayered .glass-card rule won over the utilities)
test('the stat cards keep their coloured edge', async ({ page, request }, info) => {
    test.skip(info.project.name !== 'tablet');
    await login(page, await newPerson(request, 'PARENT'), '/admin/analytics');
    const card = page.getByText('Tasks This Week').locator('xpath=ancestor::div[contains(@class,"glass-card")][1]');
    await expect(card).toBeVisible();
    await expect.poll(() => card.evaluate(e => getComputedStyle(e).borderLeftWidth)).toBe('4px');
});

// On a phone the notification panel stays on the screen inside the open drawer
test('the notification panel fits a phone', async ({ page, request }, info) => {
    test.skip(info.project.name !== 'phone');
    await login(page, await newPerson(request, 'PARENT'), '/admin');
    await page.getByRole('button', { name: 'Toggle menu' }).click();
    await page.getByRole('button', { name: 'Notifications', exact: true }).click();
    const panel = await page.getByRole('menu', { name: 'Notifications menu' }).boundingBox();
    expect(panel!.x).toBeGreaterThanOrEqual(0);
    expect(panel!.x + panel!.width).toBeLessThanOrEqual(page.viewportSize()!.width);
});

// Heatmap: an empty day is still visible against its card (an outline of 3:1, it was a 6 % white square)
test('the heatmap shows empty days', async ({ page, request }, info) => {
    test.skip(info.project.name !== 'tablet');
    await login(page, await newPerson(request, 'PARENT'), '/admin/analytics');
    const empty = page.getByRole('button', { name: /: 0 / }).first();
    await expect(empty).toBeVisible();
    await expect.poll(() => empty.evaluate(e => getComputedStyle(e).borderTopWidth)).toBe('1px');
    expect(await empty.evaluate(e => getComputedStyle(e).borderTopColor)).toBe('rgb(100, 116, 139)');
});

// A missing task name is marked on the field and said below it (the field's old global rules must not hide it)
test('the task form marks a missing name', async ({ page, request }, info) => {
    test.skip(info.project.name !== 'tablet');
    await login(page, await newPerson(request, 'PARENT'), '/admin/tasks');
    await page.getByRole('button', { name: '+ Add New Task' }).click();
    const name = page.locator('#taskName');
    await name.focus();
    await name.blur();
    const error = name.locator('xpath=following-sibling::small[1]');
    await expect(error).toBeVisible();
    const danger = await error.evaluate(e => getComputedStyle(e).color);
    await expect.poll(() => name.evaluate(e => getComputedStyle(e).borderTopColor)).toBe(danger);
});

// The admin dashboard's figures are cards, and the top performers' rank, name, role and points don't run together
// (their classes were never defined on this page)
test('the admin dashboard figures and top performers', async ({ page, request }) => {
    await login(page, await newPerson(request, 'PARENT'), '/admin');
    const figure = page.getByRole('heading', { name: 'Total Users' }).locator('xpath=ancestor::*[contains(@class,"glass-card")][1]');
    await expect(figure).toBeVisible();
    const row = page.getByText(/^#1$/).locator('..');
    const parts = await row.evaluate(e => [...e.children].map(c => c.getBoundingClientRect()).map(r => [r.left, r.right]));
    for (let i = 1; i < parts.length; i++) expect(parts[i][0] - parts[i - 1][1]).toBeGreaterThanOrEqual(8);
});

// The pages' own dialogs are readable on the page colour, close with Escape and give the focus back
test('the deduct-points dialog', async ({ page, request }) => {
    await login(page, await newPerson(request, 'PARENT'), '/admin/users');
    const opener = page.getByRole('button', { name: 'Deduct Points' }).first();
    await opener.click();
    const dialog = page.getByRole('dialog', { name: 'Deduct Points' });
    await expect(dialog).toBeVisible();
    await page.waitForFunction(() => document.getAnimations().every(a =>
        a.playState !== 'running' || a.effect?.getTiming().iterations === Infinity));
    const { violations } = await new AxeBuilder({ page }).include('[role="dialog"]')
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
        .analyze();
    expect(violations.map(v => `${v.id}: ${v.nodes.map(n => n.target.join(' ')).join(', ')}`)).toEqual([]);
    // Fields in the page's font, not the browser's small form font (13.33px)
    const field = dialog.getByLabel('Reason');
    expect(await field.evaluate(e => getComputedStyle(e).fontSize)).toBe(await page.evaluate(() => getComputedStyle(document.body).fontSize));
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(opener).toBeFocused();
});

// The add-task form keeps its columns side by side on a wide screen and one on a phone (its grid came from the admin
// pages' CSS)
test('the add-task form has columns', async ({ page, request }, info) => {
    await login(page, await newPerson(request, 'PARENT'), '/admin/tasks');
    await page.getByRole('button', { name: /Add New Task/ }).click();
    // Measured after the form's fade-in (it slides up)
    await page.waitForFunction(() => document.getAnimations().every(a =>
        a.playState !== 'running' || a.effect?.getTiming().iterations === Infinity));
    const name = await page.getByLabel('Task Name').boundingBox();
    const description = await page.getByLabel('Description').boundingBox();
    if (info.project.name === 'phone') {
        // One column on a phone: the description under the name
        expect(description!.y).toBeGreaterThan(name!.y + name!.height);
        return;
    }
    expect(Math.abs(name!.y - description!.y)).toBeLessThan(2);
    expect(description!.x).toBeGreaterThan(name!.x + name!.width);
});

// The delete-role question is readable, its role picker too
test('the delete-role dialog', async ({ page, request }) => {
    await login(page, await newPerson(request, 'PARENT'), '/admin/roles');
    const opener = page.getByTitle('Delete Role').first();
    await opener.click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await page.waitForFunction(() => document.getAnimations().every(a =>
        a.playState !== 'running' || a.effect?.getTiming().iterations === Infinity));
    const { violations } = await new AxeBuilder({ page }).include('[role="dialog"]')
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
        .analyze();
    expect(violations.map(v => `${v.id}: ${v.nodes.map(n => n.target.join(' ')).join(', ')}`)).toEqual([]);
    // Escape closes it and gives the focus back to the button that opened it
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(opener).toBeFocused();
});

// Fields keep the font their page gives them: the import box is monospace, the multiplier editor large (a font
// shorthand on every field once reset both)
test('fields keep their own font', async ({ page, request }) => {
    await login(page, await newPerson(request, 'PARENT'), '/admin/tasks');
    await page.getByRole('button', { name: /Import/ }).click();
    const json = page.getByRole('dialog').getByLabel('Task JSON');
    await expect(json).toBeVisible();
    expect(await json.evaluate(e => getComputedStyle(e).fontFamily)).toMatch(/mono/i);
    await page.keyboard.press('Escape');
    await page.goto('/admin/roles');
    await page.getByTitle('Edit Multiplier').first().click();
    const multiplier = page.getByLabel(/Multiplier for/);
    expect(await multiplier.evaluate(e => getComputedStyle(e).fontSize)).toBe('20px');
});

// A confirm that removes the button that opened its dialog (a deleted reward) leaves the keyboard in the page's main
// region, not at the start of the page
test('focus after deleting a reward', async ({ page, request }) => {
    const parent = await newPerson(request, 'PARENT');
    const name = `Kuchen ${Date.now().toString(36)}`;
    const created = await request.post('http://localhost:8160/rewards/', {
        headers: { Authorization: `Bearer ${parent.token}` },
        data: { name, cost_points: 10, description: 'Süss', tier_level: 1 },
    });
    expect(created.ok(), await created.text()).toBeTruthy();
    await login(page, parent, '/rewards');
    const card = page.getByRole('heading', { name, exact: true }).locator('xpath=ancestor::div[contains(@class,"glass-card")][1]');
    await card.getByTitle('Delete Reward').focus();
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    // The dialog puts the focus on its first button first
    await expect.poll(() => page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]'))).toBe(true);
    await dialog.getByRole('button', { name: 'Delete' }).focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('heading', { name, exact: true })).toBeHidden();
    await expect.poll(() => page.evaluate(() => document.activeElement?.tagName)).toBe('MAIN');
});

// The task cards' schedule chips are tinted by role: readable on white too (light themes design 2026-11-29)
for (const theme of ['light', 'pastel']) test(`the task cards' chips (${theme})`, async ({ page, request }, info) => {
    test.skip(info.project.name !== 'tablet');
    const parent = await newPerson(request, 'PARENT');
    const headers = { Authorization: `Bearer ${parent.token}` };
    for (const [prefix, schedule_type] of [['Giessen', 'daily'], ['Putzen', 'weekly'], ['Fenster', 'recurring']] as const) {
        const made = await request.post('http://localhost:8160/tasks/', { headers, data: {
            name: `${prefix} ${theme} ${Date.now().toString(36)}`, description: 'Eine Aufgabe', base_points: 5, schedule_type,
            default_due_time: schedule_type === 'weekly' ? 'Monday' : '08:00', recurrence_min_days: 3, recurrence_max_days: 5 } });
        expect(made.ok()).toBe(true);
    }
    await showTheme(page, theme);
    await login(page, parent, '/admin/tasks');
    await expect(page.getByText('Daily').first()).toBeVisible();
    await noViolations(page, '/admin/tasks');
});

// The family dashboard in the light family themes: its tabs and the split dialog (tinted state boxes) stay readable
for (const theme of ['light', 'pastel']) test(`the family dashboard (${theme})`, async ({ page, request }, info) => {
    test.skip(info.project.name !== 'tablet');
    const parent = await newPerson(request, 'PARENT');
    const headers = { Authorization: `Bearer ${parent.token}` };
    const reward = `Kino ${theme} ${Date.now().toString(36)}`;
    expect((await request.post('http://localhost:8160/rewards/', { headers, data: { name: reward, cost_points: 1, description: 'Ein Film', tier_level: 1 } })).ok()).toBe(true);
    // Points to spend (the tab lists only rewards someone can afford): the parent does a task of their own
    const task = `Tisch ${theme} ${Date.now().toString(36)}`;
    expect((await request.post('http://localhost:8160/tasks/', { headers, data: { name: task,
        description: 'Decken', base_points: 5, schedule_type: 'daily', default_due_time: '08:00', recurrence_min_days: 3, recurrence_max_days: 5 } })).ok()).toBe(true);
    await request.post('http://localhost:8160/daily-reset/', { headers });
    const pending: { id: number; task?: { name: string }; user?: { nickname: string } }[] = await (await request.get('http://localhost:8160/tasks/pending', { headers })).json();
    const mine = pending.find(i => i.task?.name === task && i.user?.nickname === parent.name);
    expect(mine).toBeTruthy();
    expect((await request.post(`http://localhost:8160/tasks/${mine!.id}/complete`, { headers })).ok()).toBe(true);
    expect((await request.put('http://localhost:8160/settings/theme/family', { headers, data: { theme } })).ok()).toBe(true);
    try {
        await login(page, parent, '/family-dashboard');
        await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
        await noViolations(page, 'tasks');
        await page.getByRole('button', { name: /Rewards/ }).click();
        await noViolations(page, 'rewards');
        const card = page.getByRole('heading', { name: reward, exact: true }).first().locator('xpath=ancestor::div[.//button][1]');
        await card.getByRole('button', { name: /Redeem/ }).first().click();
        await expect(page.getByRole('dialog')).toBeVisible();
        await noViolations(page, 'split dialog');
    } finally {
        await request.put('http://localhost:8160/settings/theme/family', { headers, data: { theme: 'aurora' } });
    }
});

// A day with one chore must not look weaker than a day with none (an outline) on a white card: every filled day has
// a success outline too (final review 2026-11-29)
test('a light day in the heatmap stays visible on white', async ({ page, request }, info) => {
    test.skip(info.project.name !== 'tablet');
    const parent = await newPerson(request, 'PARENT');
    const headers = { Authorization: `Bearer ${parent.token}` };
    const task = `Blumen ${Date.now().toString(36)}`;
    expect((await request.post('http://localhost:8160/tasks/', { headers, data: { name: task,
        description: 'Giessen', base_points: 5, schedule_type: 'daily', default_due_time: '08:00', recurrence_min_days: 3, recurrence_max_days: 5 } })).ok()).toBe(true);
    await request.post('http://localhost:8160/daily-reset/', { headers });
    const pending: { id: number; task?: { name: string }; user?: { nickname: string } }[] = await (await request.get('http://localhost:8160/tasks/pending', { headers })).json();
    const mine = pending.find(i => i.task?.name === task && i.user?.nickname === parent.name);
    expect((await request.post(`http://localhost:8160/tasks/${mine!.id}/complete`, { headers })).ok()).toBe(true);
    await showTheme(page, 'light');
    await login(page, parent, '/admin/analytics');
    const day = page.getByRole('button', { name: /: 1 task/ }).first();
    await expect(day).toBeVisible();
    expect(await day.evaluate(e => getComputedStyle(e).borderTopWidth)).not.toBe('0px');
});

// A light person colour (yellow): the cards' text stays readable, because only the edge and the avatar carry it
test('person colours in the light look', async ({ page, request }) => {
    test.setTimeout(120_000);
    const API = 'http://localhost:8160';
    const parent = await newPerson(request, 'PARENT');
    const child = await newPerson(request, 'CHILD');
    await setHubColour(request, child, '#facc15');
    const auth = { Authorization: `Bearer ${parent.token}` };
    const name = `Bett machen ${Date.now().toString(36)}`;
    expect((await request.post(`${API}/tasks/`, { headers: auth, data: { name, description: 'Morgens', base_points: 5, schedule_type: 'daily', default_due_time: '23:00' } })).ok()).toBe(true);
    await request.post(`${API}/daily-reset/`, { headers: auth });
    await showTheme(page, 'light');
    await login(page, child, '/dashboard');
    await expect(page.getByRole('heading', { name })).toBeVisible();
    await noViolations(page, 'child, yellow');
    // The family dashboard has the family's look, not the person's
    expect((await request.put(`${API}/settings/theme/family`, { data: { theme: 'light' }, headers: auth })).ok()).toBe(true);
    try {
        await page.goto('/family-dashboard');
        await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
        await expect(page.getByRole('heading', { name }).first()).toBeVisible();
        await noViolations(page, 'family dashboard, yellow');
    } finally {
        await request.put(`${API}/settings/theme/family`, { data: { theme: 'aurora' }, headers: auth });
    }
});

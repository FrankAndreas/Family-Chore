import { expect, test } from '@playwright/test';
import { FRONTEND, login, newPerson } from './helpers';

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
    const spaced = page.locator('.mt-4.pt-4').first();
    await expect(spaced).toBeVisible();
    await expect.poll(() => spaced.evaluate(e => getComputedStyle(e).marginTop)).toBe('16px');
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
    const created = await request.post('http://localhost:8160/tasks/', {
        headers: auth,
        data: { name, description: 'Fenster auf', base_points: 5, schedule_type: 'daily', default_due_time: '23:00' },
    });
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

import { expect, test, type APIRequestContext } from '@playwright/test';
import { login, newPerson, setHubColour } from './helpers';

// Person colours (design 2026-11-29): the hub's colour marks a person's task cards (a 6px left edge, as the planner's
// events) and their avatar
const API = 'http://localhost:8160';
const ORANGE = '#f97316';

// A parent, a child with the colour and a task for them; the task has a name of its own (the tests share a database).
// The colour is set before the parent's first request, which makes the app read the people
async function family(request: APIRequestContext, color = ORANGE) {
    const parent = await newPerson(request, 'PARENT');
    const child = await newPerson(request, 'CHILD');
    await setHubColour(request, child, color);
    const auth = { Authorization: `Bearer ${parent.token}` };
    const name = `Tisch decken ${Date.now().toString(36)}`;
    const created = await request.post(`${API}/tasks/`, {
        headers: auth,
        data: { name, description: 'Für alle', base_points: 5, schedule_type: 'daily', default_due_time: '23:00' },
    });
    expect(created.ok(), await created.text()).toBeTruthy();
    await request.post(`${API}/daily-reset/`, { headers: auth });
    return { parent, child, name };
}

test("the family dashboard marks each person's tasks with their colour", async ({ page, request }) => {
    const { parent, child, name } = await family(request);
    await login(page, parent, '/family-dashboard');
    const heading = page.getByRole('heading', { level: 3 }).filter({ hasText: child.name });
    await expect(heading).toBeVisible();
    // The group of this child: its heading's parent
    const group = heading.locator('xpath=..');
    const card = group.locator('.glass-card').filter({ has: page.getByRole('heading', { name }) });
    await expect(card).toBeVisible();
    // An inner shadow, not a border: it follows the card's rounded corners and shifts nothing
    await expect(card).toHaveCSS('box-shadow', /rgb\(249, 115, 22\) 6px 0px 0px 0px inset/);
    await expect(card).toHaveCSS('border-left-width', '1px');
    // The avatar by their name: a circle in their colour
    const avatar = heading.locator('[data-person-avatar]');
    await expect(avatar).toHaveCSS('background-color', 'rgb(249, 115, 22)');
    // The name is written next to it
    await expect(heading).toContainText(child.name);
});

test("a child's own tasks have their colour", async ({ page, request }) => {
    const { child, name } = await family(request);
    await login(page, child, '/dashboard');
    const card = page.locator('div.rounded-control').filter({ has: page.getByRole('heading', { name }) });
    await expect(card).toBeVisible();
    await expect(card).toHaveCSS('box-shadow', /rgb\(249, 115, 22\) 6px 0px 0px 0px inset/);
    // Their avatar by the welcome line
    await expect(page.locator('[data-person-avatar]').first()).toHaveCSS('background-color', 'rgb(249, 115, 22)');
});

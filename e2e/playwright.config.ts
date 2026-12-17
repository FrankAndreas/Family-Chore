import { defineConfig, devices } from '@playwright/test';
import path from 'node:path';
import { PYTHON as python } from './tests/helpers';

// The tests start their own family hub (Admin PIN 1111), backend (fresh SQLite database) and frontend, on ports of their
// own, so a dev server and its data are never touched. E2E_PYTHON: the Python with the backend's packages. The hub runs
// from its Docker image (HUB_IMAGE, default ghcr.io/frankandreas/family-hub/backend:latest; `docker pull` it for a newer hub)
export const BACKEND = 'http://localhost:8160';
export const FRONTEND = 'http://localhost:3150';
export const HUB = 'http://localhost:8170';
const tmp = path.resolve(__dirname, '.tmp');
const hubData = path.join(tmp, 'hub');
const database = path.join(tmp, 'e2e.db');
const hubImage = process.env.HUB_IMAGE || 'ghcr.io/frankandreas/family-hub/backend:latest';
const hubContainer = 'chore-e2e-hub';
const hubEnv: Record<string, string> = {
    DATABASE_URL: `sqlite:///${hubData}/hub.db`,
    DATA_DIR: hubData,
    INITIAL_ADMIN_PIN: '1111',
    DEFAULT_LANGUAGE: 'en',
    // Plain http in the tests: a Secure cookie would never come back
    COOKIE_INSECURE: '1',
};
const hubCommand = `docker rm -f ${hubContainer} >/dev/null 2>&1; rm -rf "${hubData}" && mkdir -p "${hubData}" && exec docker run --rm `
    + `--name ${hubContainer} --network host --user "$(id -u):$(id -g)" -v "${hubData}:${hubData}" `
    + Object.keys(hubEnv).map(name => `-e ${name} `).join('') + `${hubImage} serve --port 8170`;

export default defineConfig({
    testDir: './tests',
    // One backend and database for all tests; each test works with people of its own
    workers: 1,
    retries: process.env.CI ? 1 : 0,
    reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
    use: {
        baseURL: FRONTEND,
        locale: 'en-US',
        trace: 'retain-on-failure',
        screenshot: 'only-on-failure',
    },
    projects: [
        { name: 'tablet', use: { ...devices['Desktop Chrome'], viewport: { width: 1180, height: 820 } } },
        { name: 'phone', use: { ...devices['Pixel 7'] } },
    ],
    webServer: [
        {
            // The family hub: people, PINs and the login
            command: hubCommand,
            cwd: __dirname,
            url: `${HUB}/health`,
            env: hubEnv,
            gracefulShutdown: { signal: 'SIGTERM' as const, timeout: 10_000 },
            reuseExistingServer: false,
            timeout: 120_000,
        },
        {
            // TESTING: tables made directly (no migrations) and no rate limits
            command: `mkdir -p "${tmp}" && rm -f "${database}" && "${python}" -m uvicorn backend.main:app --port 8160`,
            cwd: path.resolve(__dirname, '..'),
            url: `${BACKEND}/docs`,
            env: {
                TESTING: 'True',
                DATABASE_URL: `sqlite:///${database}`,
                HUB_URL: HUB,
                HUB_PUBLIC_URL: HUB,
                CORS_ORIGINS: FRONTEND,
            },
            reuseExistingServer: false,
            timeout: 60_000,
        },
        {
            // theme:copy as predev does: the page loads /theme-init.js first
            command: 'npm run theme:copy && npx vite --port 3150 --strictPort',
            cwd: path.resolve(__dirname, '..', 'frontend'),
            url: FRONTEND,
            // The hub's cookie is for localhost, so the browser sends it to the backend's port too (as at home, where
            // it is for local.<domain>)
            env: { VITE_API_BASE_URL: BACKEND },
            reuseExistingServer: false,
            timeout: 60_000,
        },
    ],
});

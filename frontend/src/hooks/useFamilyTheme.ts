import { useEffect } from 'react';
import { applyTheme } from 'family-hub-theme';
import { getFamilyTheme } from '../api';

// The family dashboard's look (light themes design 2026-11-29): it shows no person, so the family's theme a parent
// picked. Asked again every minute, so the kitchen tablet follows a new pick without a reload; the browser tests
// shorten it with ?themeRefresh=<ms>. No login on this device: the default look, never the last person's; the NAS
// away keeps what is shown
export const FAMILY_THEME_REFRESH_MS = 60_000;

export function useFamilyTheme() {
    useEffect(() => {
        const ms = Number(new URLSearchParams(window.location.search).get('themeRefresh')) || FAMILY_THEME_REFRESH_MS;
        let shown = true;
        const load = () => getFamilyTheme().then(
            (res) => { if (shown) applyTheme(res.data.theme); },
            (err) => {
                const status = err?.response?.status;
                if (shown && (status === 401 || status === 403)) applyTheme(null);
            },
        );
        void load();
        const timer = window.setInterval(load, ms);
        return () => {
            shown = false;
            window.clearInterval(timer);
        };
    }, []);
}

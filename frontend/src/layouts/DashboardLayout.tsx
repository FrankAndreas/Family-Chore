import React from 'react';
import { Outlet, useNavigate, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useUser } from '../context/UserContext';
import { NotificationCenter } from '../components/NotificationCenter';
import { useNotifications } from '../context/NotificationContext';
import { useKeyboardShortcuts } from '../hooks/useKeyboardShortcuts';
import Modal from '../components/Modal';

// The frame in the family look (themes 2026-11-28, family-chore part 2): Tailwind with the theme's roles. On a phone the
// sidebar is a bar that opens into a nearly solid drawer
const NAV_ITEM =
    'flex min-h-11 cursor-pointer items-center gap-6 rounded-[var(--app-radius-md)] border-0 p-6 text-left text-base transition focus-visible:text-ink focus-visible:shadow-[inset_0_0_0_2px_var(--fh-accent-3)] focus-visible:outline-none max-md:border-b max-md:border-line max-md:px-0 max-md:py-6 max-md:text-[1.1rem]';
const NAV_ACTIVE = 'border-l-[3px] border-l-accent-3 bg-accent-3/10 font-semibold text-ink';
const NAV_IDLE = 'bg-transparent text-muted hover:translate-x-1 hover:bg-hover hover:text-ink';
const SECTION_TITLE = 'mt-6 mb-2 pl-4 text-xs font-semibold tracking-[1px] text-muted uppercase';
const POINTS = 'mb-6 flex items-center justify-between rounded-[var(--app-radius-md)] border border-line bg-hover p-6';
// Online: a steady green dot; offline: a pulsing red one (and said in words, not only by colour)
const dot = (online: boolean) =>
    `h-1.5 w-1.5 rounded-full ${online ? 'bg-success shadow-[0_0_4px_var(--fh-success)]' : 'animate-[pulse-dot_2s_infinite] bg-danger'}`;
import { ADMIN_ROLE_NAME } from '../constants';
import { OUTLINED } from '../ui';

const DashboardLayout: React.FC = () => {
    const { currentUser, logout: onLogout } = useUser();
    const navigate = useNavigate();
    const location = useLocation();
    const { t } = useTranslation();
    const { sseConnected } = useNotifications();
    const [mobileMenuOpen, setMobileMenuOpen] = React.useState(false);
    const [showShortcutsHelp, setShowShortcutsHelp] = React.useState(false);

    // Keyboard shortcuts
    const shortcuts = useKeyboardShortcuts(
        currentUser.role.name === 'Admin',
        () => setShowShortcutsHelp(true)
    );

    // Sidebar Resizing Logic
    const [sidebarWidth, setSidebarWidth] = React.useState(280);
    const [isResizing, setIsResizing] = React.useState(false);

    const startResizing = React.useCallback(() => {
        setIsResizing(true);
    }, []);

    const stopResizing = React.useCallback(() => {
        setIsResizing(false);
    }, []);

    const resize = React.useCallback((e: MouseEvent | TouchEvent) => {
        if (isResizing) {
            const clientX = 'touches' in e ? e.touches[0].clientX : e.clientX;
            const newWidth = clientX;
            if (newWidth > 200 && newWidth < 480) { // Min/Max constraints
                setSidebarWidth(newWidth);
            }
        }
    }, [isResizing]);

    React.useEffect(() => {
        if (isResizing) {
            window.addEventListener('mousemove', resize);
            window.addEventListener('mouseup', stopResizing);
            window.addEventListener('touchmove', resize as EventListener, { passive: false });
            window.addEventListener('touchend', stopResizing);
        } else {
            window.removeEventListener('mousemove', resize);
            window.removeEventListener('mouseup', stopResizing);
            window.removeEventListener('touchmove', resize as EventListener);
            window.removeEventListener('touchend', stopResizing);
        }

        return () => {
            window.removeEventListener('mousemove', resize);
            window.removeEventListener('mouseup', stopResizing);
            window.removeEventListener('touchmove', resize as EventListener);
            window.removeEventListener('touchend', stopResizing);
        };
    }, [isResizing, resize, stopResizing]);

    const isAdmin = currentUser.role.name === ADMIN_ROLE_NAME;

    const isActive = (path: string) => location.pathname === path;

    const handleNavigation = (path: string) => {
        navigate(path);
        setMobileMenuOpen(false);
    };

    const getBreadcrumbs = () => {
        const path = location.pathname;
        if (path === '/dashboard') {
            const tab = new URLSearchParams(location.search).get('tab') === 'history' ? t('navigation.history', 'History') : t('navigation.tasks');
            return [t('navigation.my_chores', 'MY CHORES'), tab];
        }
        if (path === '/rewards') return [t('navigation.my_chores', 'MY CHORES'), t('navigation.rewards')];
        if (path === '/settings') return [t('navigation.my_chores', 'MY CHORES'), t('navigation.settings')];
        if (path === '/admin') return [t('navigation.admin'), t('navigation.dashboard')];
        if (path.startsWith('/admin/users')) return [t('navigation.admin'), t('navigation.users')];
        if (path.startsWith('/admin/tasks')) return [t('navigation.admin'), t('navigation.tasks')];
        if (path.startsWith('/admin/roles')) return [t('navigation.admin'), t('navigation.roles')];
        if (path === '/admin/analytics') return [t('navigation.admin'), t('analytics.title')];
        return [];
    };

    const breadcrumbs = getBreadcrumbs();

    return (
        <div className="flex h-screen w-screen overflow-hidden bg-page max-md:flex-col min-[1440px]:mx-auto min-[1440px]:max-w-[1600px] min-[1440px]:shadow-card">
            <a href="#main-content" className="absolute top-0 left-0 z-[1000] -translate-y-full rounded-br-[var(--app-radius-md)] bg-button-from px-6 py-4 font-semibold text-on-accent no-underline transition-transform focus:translate-y-0">
                {t('navigation.skip_to_content', 'Skip to main content')}
            </a>
            <aside
                className={`relative z-10 flex h-full w-[var(--sidebar-w)] flex-col border-r border-line bg-hover backdrop-blur-[20px] max-md:z-[100] max-md:w-full max-md:p-0 ${mobileMenuOpen ? 'max-md:fixed max-md:top-0 max-md:left-0 max-md:h-screen max-md:bg-page/95' : 'max-md:h-auto max-md:min-h-[70px]'}`}
                // The width the person dragged applies from the tablet up; on a phone the bar spans the screen
                style={{ '--sidebar-w': `${sidebarWidth}px` } as React.CSSProperties}
            >
                <div className="border-b border-line p-8 max-lg:p-6 max-md:flex max-md:w-full max-md:flex-col max-md:items-start max-md:border-b-0 max-md:px-6 max-md:py-4">
                    <div className="flex w-full items-center justify-between">
                        <h1 className="mb-8 bg-[image:var(--title-gradient)] bg-clip-text text-2xl font-extrabold text-transparent max-md:mb-0 max-md:text-xl">ChoreSpec</h1>
                        <div className="hidden items-center gap-2 max-md:flex">
                            <span
                                role="img"
                                className={`hidden h-6 w-6 items-center justify-center rounded-full max-md:inline-flex ${sseConnected ? 'bg-success/15' : 'bg-danger/15'}`}
                                title={sseConnected ? t('navigation.live_updates_active', 'Live updates active') : t('navigation.live_updates_disconnected', 'Live updates disconnected')}
                                aria-label={sseConnected ? t('navigation.live_updates_active', 'Live updates active') : t('navigation.live_updates_disconnected', 'Live updates disconnected')}
                            >
                                <span className={dot(sseConnected)}></span>
                            </span>
                            <button
                                className="hidden cursor-pointer border-0 bg-transparent p-2 text-2xl text-ink max-md:block"
                                onClick={() => setMobileMenuOpen(!mobileMenuOpen)}
                                aria-label="Toggle menu"
                            >
                                {mobileMenuOpen ? '✕' : '☰'}
                            </button>
                        </div>
                    </div>
                    <div className={`flex items-center gap-6 ${mobileMenuOpen ? 'max-md:mt-6 max-md:w-full max-md:rounded-[var(--app-radius-md)] max-md:bg-hover max-md:p-4' : 'max-md:hidden'}`}>
                        <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-[image:var(--primary-gradient)] text-lg font-bold text-on-accent shadow-card">{currentUser.nickname[0]}</div>
                        <div className="flex flex-col">
                            <span className="font-semibold text-ink">{currentUser.nickname}</span>
                            <div className="mt-1 flex items-center gap-2">
                                <span className="text-xs tracking-[0.5px] text-muted uppercase">{currentUser.role.name}</span>
                                <span className={`inline-flex items-center gap-1 rounded-[10px] px-1.5 py-0.5 text-[0.65rem] font-semibold tracking-[0.5px] uppercase ${sseConnected ? 'bg-success/10 text-success' : 'bg-danger/10 text-danger'}`} title={sseConnected ? 'Live updates active' : 'Live updates disconnected'}>
                                    <span className={dot(sseConnected)}></span>
                                    {sseConnected ? 'Online' : 'Offline'}
                                </span>
                            </div>
                        </div>
                        <NotificationCenter />
                    </div>
                </div>
                <nav className={`flex flex-1 flex-col gap-2 overflow-y-auto p-8 max-md:w-full ${mobileMenuOpen ? 'max-md:h-full max-md:animate-[modal-fade-in_0.3s_ease-out]' : 'max-md:hidden'}`} aria-label={t('navigation.main', 'Main Navigation')}>
                    {isAdmin && (
                        <>
                            <div className={SECTION_TITLE}>{t('navigation.admin')}</div>
                            <button
                                className={`${NAV_ITEM} ${isActive('/admin') ? NAV_ACTIVE : NAV_IDLE}`}
                                aria-current={isActive('/admin') ? 'page' : undefined}
                                onClick={() => handleNavigation('/admin')}
                            >
                                <span aria-hidden="true">📊</span> {t('navigation.dashboard')}
                            </button>
                            <button
                                className={`${NAV_ITEM} ${isActive('/admin/users') ? NAV_ACTIVE : NAV_IDLE}`}
                                aria-current={isActive('/admin/users') ? 'page' : undefined}
                                onClick={() => handleNavigation('/admin/users')}
                            >
                                <span aria-hidden="true">👥</span> {t('navigation.users')}
                            </button>
                            <button
                                className={`${NAV_ITEM} ${isActive('/admin/tasks') ? NAV_ACTIVE : NAV_IDLE}`}
                                aria-current={isActive('/admin/tasks') ? 'page' : undefined}
                                onClick={() => handleNavigation('/admin/tasks')}
                            >
                                <span aria-hidden="true">📋</span> {t('navigation.tasks')}
                            </button>
                            <button
                                className={`${NAV_ITEM} ${isActive('/admin/roles') ? NAV_ACTIVE : NAV_IDLE}`}
                                aria-current={isActive('/admin/roles') ? 'page' : undefined}
                                onClick={() => handleNavigation('/admin/roles')}
                            >
                                <span aria-hidden="true">⚙️</span> {t('navigation.roles')}
                            </button>
                            <button
                                className={`${NAV_ITEM} ${isActive('/admin/analytics') ? NAV_ACTIVE : NAV_IDLE}`}
                                aria-current={isActive('/admin/analytics') ? 'page' : undefined}
                                onClick={() => handleNavigation('/admin/analytics')}
                            >
                                <span aria-hidden="true">📈</span> {t('analytics.title')}
                            </button>
                        </>
                    )}

                    <div className={SECTION_TITLE}>{t('navigation.my_chores', 'MY CHORES')}</div>
                    <button
                        className={`${NAV_ITEM} ${isActive('/dashboard') ? NAV_ACTIVE : NAV_IDLE}`}
                                aria-current={isActive('/dashboard') ? 'page' : undefined}
                        onClick={() => handleNavigation('/dashboard')}
                    >
                        <span aria-hidden="true">✅</span> {t('navigation.tasks')}
                    </button>
                    <button
                        className={`${NAV_ITEM} ${isActive('/rewards') ? NAV_ACTIVE : NAV_IDLE}`}
                                aria-current={isActive('/rewards') ? 'page' : undefined}
                        onClick={() => handleNavigation('/rewards')}
                    >
                        <span aria-hidden="true">🎁</span> {t('navigation.rewards')}
                    </button>
                    <div className={SECTION_TITLE}>{t('navigation.general', 'GENERAL')}</div>
                    <button
                        className={`${NAV_ITEM} ${isActive('/settings') ? NAV_ACTIVE : NAV_IDLE}`}
                                aria-current={isActive('/settings') ? 'page' : undefined}
                        onClick={() => handleNavigation('/settings')}
                    >
                        <span aria-hidden="true">🔧</span> {t('navigation.settings')}
                    </button>

                    <div className="mt-auto hidden border-t border-line pt-6 max-md:block">
                        <div className={POINTS}>
                            <span className="text-sm text-muted">{t('common.points')}</span>
                            <span className="text-lg font-bold text-warning">{currentUser.current_points}</span>
                        </div>
                        <button className={`${OUTLINED} w-full px-6 py-4 text-sm`} onClick={onLogout}>
                            {t('navigation.logout')}
                        </button>
                    </div>
                </nav>

                <div className="border-t border-line bg-page/30 p-8 max-md:hidden">
                    <div className={POINTS}>
                        <span className="text-sm text-muted">{t('common.points')}</span>
                        <span className="text-lg font-bold text-warning">{currentUser.current_points}</span>
                    </div>
                    <button className={`${OUTLINED} w-full px-6 py-4 text-sm`} onClick={onLogout}>
                        {t('navigation.logout')}
                    </button>
                </div>

                {/* Resizer Handle */}
                <div
                    className="absolute top-0 right-0 bottom-0 z-20 w-[5px] cursor-col-resize bg-transparent transition-colors hover:bg-accent-3/50 active:bg-accent-3/50 max-md:hidden"
                    onMouseDown={startResizing}
                    onTouchStart={startResizing}
                />
            </aside >

            <main id="main-content" className="relative flex-1 overflow-y-auto p-12 focus:outline-none max-lg:p-8" tabIndex={-1}>
                {breadcrumbs.length > 0 && (
                    <nav className="mb-6" aria-label="Breadcrumb">
                        <ol className="m-0 flex list-none items-center gap-2 p-0 text-sm">
                            {breadcrumbs.map((bc, idx) => (
                                <li key={idx} className="flex items-center gap-2 text-muted aria-[current=page]:font-semibold aria-[current=page]:text-ink" aria-current={idx === breadcrumbs.length - 1 ? 'page' : undefined}>
                                    {bc}
                                    {idx < breadcrumbs.length - 1 && <span className="text-sm text-muted select-none" aria-hidden="true">›</span>}
                                </li>
                            ))}
                        </ol>
                    </nav>
                )}
                <Outlet />
            </main>

            {showShortcutsHelp && (
                <Modal
                    isOpen={showShortcutsHelp}
                    onClose={() => setShowShortcutsHelp(false)}
                    title={t('navigation.keyboard_shortcuts', 'Keyboard Shortcuts')}
                    size="small"
                >
                    <div>
                        {shortcuts.map((s, i) => (
                            <div key={i} className="flex items-center justify-between border-b border-line py-2">
                                <span className="text-sm text-muted">{s.description}</span>
                                <kbd className="rounded-[var(--app-radius-sm)] border border-line bg-hover px-2 py-0.5 font-mono text-xs">
                                    {s.altKey ? 'Alt+' : ''}{s.ctrlKey ? 'Ctrl+' : ''}{s.key}
                                </kbd>
                            </div>
                        ))}
                        <p className="mt-4 text-center text-xs text-muted">
                            {t('navigation.press_question', 'Press ? to show this help')}
                        </p>
                    </div>
                </Modal>
            )}
        </div >
    );
};

export default DashboardLayout;

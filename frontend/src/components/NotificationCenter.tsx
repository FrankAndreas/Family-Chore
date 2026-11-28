import React, { useState, useRef, useEffect } from 'react';
import { useNotifications } from '../context/NotificationContext';

export const NotificationCenter: React.FC = () => {
    const { notifications, unreadCount, markAsRead, markAllAsRead } = useNotifications();
    const [isOpen, setIsOpen] = useState(false);
    const dropdownRef = useRef<HTMLDivElement>(null);

    // Close dropdown when clicking outside
    useEffect(() => {
        const handleClickOutside = (event: MouseEvent) => {
            if (dropdownRef.current && !dropdownRef.current.contains(event.target as Node)) {
                setIsOpen(false);
            }
        };

        if (isOpen) {
            document.addEventListener('mousedown', handleClickOutside);
        }

        return () => {
            document.removeEventListener('mousedown', handleClickOutside);
        };
    }, [isOpen]);

    const handleNotificationClick = async (id: number) => {
        await markAsRead(id);
        // Optionally keep open or close
    };

    const getIcon = (type: string) => {
        switch (type) {
            case 'TASK_ASSIGNED': return '📋';
            case 'TASK_COMPLETED': return '✅';
            case 'REWARD_REDEEMED': return '🎁';
            default: return '📢';
        }
    };

    const formatTime = (isoString: string) => {
        const date = new Date(isoString);
        const now = new Date();
        const diffMs = now.getTime() - date.getTime();
        const diffMins = Math.round(diffMs / 60000);
        const diffHours = Math.round(diffMs / 3600000);
        const diffDays = Math.round(diffMs / 86400000);

        if (diffMins < 1) return 'Just now';
        if (diffMins < 60) return `${diffMins}m ago`;
        if (diffHours < 24) return `${diffHours}h ago`;
        return `${diffDays}d ago`;
    };

    return (
        <div className="relative inline-block" ref={dropdownRef}>
            <button
                className="relative cursor-pointer border-0 bg-transparent p-2 text-2xl transition-transform hover:scale-110"
                onClick={() => setIsOpen(!isOpen)}
                aria-label="Notifications"
                aria-expanded={isOpen}
                aria-haspopup="menu"
            >
                🔔
                {unreadCount > 0 && <span className="absolute top-0 right-0 min-w-[1.2rem] rounded-full bg-danger px-1.5 py-0.5 text-center text-[0.7rem] font-bold text-page">{unreadCount}</span>}
            </button>

            {isOpen && (
                <div className="absolute top-full left-0 z-[1000] flex max-h-[400px] w-[300px] max-md:fixed max-md:top-20 max-md:right-4 max-md:left-4 max-md:w-auto animate-[modal-fade-in_0.2s_ease-out] flex-col overflow-hidden rounded-xl border border-line bg-page/95 shadow-card backdrop-blur-glass" role="menu" aria-label="Notifications menu">
                    <div className="flex items-center justify-between border-b border-line bg-hover p-4">
                        <h3 className="m-0 text-base text-ink">Notifications</h3>
                        {unreadCount > 0 && (
                            <button className="cursor-pointer border-0 bg-transparent p-0 text-[0.8rem] text-accent hover:underline" onClick={markAllAsRead}>
                                Mark all read
                            </button>
                        )}
                    </div>
                    <div className="max-h-[300px] overflow-y-auto">
                        {notifications.length === 0 ? (
                            <div className="p-8 text-center text-muted italic" role="menuitem">No notifications</div>
                        ) : (
                            notifications.map(notification => (
                                <div
                                    key={notification.id}
                                    className={`flex cursor-pointer items-start gap-3 border-b border-line p-4 transition-colors ${!notification.read ? 'bg-accent/10 hover:bg-accent/15' : 'hover:bg-hover'}`}
                                    onClick={() => handleNotificationClick(notification.id)}
                                    role="menuitem"
                                    tabIndex={0}
                                    onKeyDown={(e) => {
                                        if (e.key === 'Enter' || e.key === ' ') handleNotificationClick(notification.id);
                                    }}
                                >
                                    <div className="text-xl" aria-hidden="true">{getIcon(notification.type)}</div>
                                    <div className="flex-1">
                                        <div className="mb-1 text-[0.9rem] font-semibold text-ink">{notification.title}</div>
                                        <div className="text-[0.85rem] leading-snug text-muted">{notification.message}</div>
                                        <span className="mt-1.5 block text-[0.7rem] text-muted">{formatTime(notification.created_at)}</span>
                                    </div>
                                    {!notification.read && <div className="mt-1.5 h-2 w-2 shrink-0 rounded-full bg-accent" role="img" aria-label="Unread" />}
                                </div>
                            ))
                        )}
                    </div>
                </div>
            )}
        </div>
    );
};

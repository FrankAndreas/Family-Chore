import { useTranslation } from 'react-i18next';
import Modal from '../Modal';
import type { User } from '../../types';
import { BUTTON_SECONDARY } from '../../ui';

export interface ClaimModalProps {
    taskName: string;
    users: User[];
    onSelectUser: (userId: number) => void;
    onClose: () => void;
}

export default function ClaimModal({ taskName, users, onSelectUser, onClose }: ClaimModalProps) {
    const { t } = useTranslation();
    return (
        <Modal isOpen={true} onClose={onClose} title={t('dashboard.whoDidIt')}>
            <p>{t('dashboard.completing')} <strong>{taskName}</strong></p>

            <div className="mt-6 grid grid-cols-[repeat(auto-fill,minmax(100px,1fr))] gap-4">
                {users.map(user => (
                    <button
                        key={user.id}
                        className="w-full cursor-pointer rounded-xl border-0 bg-hover p-4 text-center [font:inherit] text-ink transition hover:-translate-y-0.5 hover:bg-pressed focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-3"
                        onClick={() => onSelectUser(user.id)}
                    >
                        <div className="mx-auto mb-2 flex h-12 w-12 items-center justify-center rounded-full bg-[image:var(--primary-gradient)] text-2xl" aria-hidden="true">
                            {user.nickname.charAt(0).toUpperCase()}
                        </div>
                        <div className="font-semibold">{user.nickname}</div>
                    </button>
                ))}
            </div>

            <button className={`${BUTTON_SECONDARY} mt-4 w-full`} onClick={onClose}>
                {t('common.cancel')}
            </button>
        </Modal>
    );
}

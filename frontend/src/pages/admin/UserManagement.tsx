import React, { useState, useEffect, useCallback } from 'react';
import { ADMIN_ROLE_NAME } from '../../constants';
import { getUsersAdmin, getRemovedUsers, getRoles, penalizeUser, updateUser, deleteUser } from '../../api';
import type { User, Role } from '../../types';
import { SkeletonLoader } from '../../components/SkeletonLoader';
import { useTranslation } from 'react-i18next';
import { useToast } from '../../context/ToastContext';
import Modal from '../../components/Modal';
import { BUTTON, BUTTON_DANGER, BUTTON_SECONDARY, BUTTON_SMALL, CARD, CHIP, FIELD, LABEL, PAGE, PAGE_HEADER, PAGE_SUBTITLE, PAGE_TITLE, SECTION, SECTION_TITLE } from '../../ui';

const USERS = 'grid grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-8 max-md:grid-cols-1';
const ERROR = 'rounded-control border border-danger/40 bg-danger/10 p-3 text-danger';

const UserManagement: React.FC = () => {
    const { t } = useTranslation();
    const { showToast } = useToast();
    const [users, setUsers] = useState<User[]>([]);
    // Removed in the family hub: hidden with points and history until deleted here
    const [removed, setRemoved] = useState<User[]>([]);
    const [roles, setRoles] = useState<Role[]>([]);
    const [loading, setLoading] = useState(true);

    // Form state

    // Penalty state
    const [selectedUserForPenalty, setSelectedUserForPenalty] = useState<User | null>(null);
    const [penaltyPoints, setPenaltyPoints] = useState<number | ''>('');
    const [penaltyReason, setPenaltyReason] = useState<string>('');
    const [penaltyError, setPenaltyError] = useState<string>('');


    // Edit/Delete state
    const [selectedUserForEdit, setSelectedUserForEdit] = useState<User | null>(null);
    const [editRoleId, setEditRoleId] = useState<number>(0);
    const [editError, setEditError] = useState('');

    const [selectedUserForDelete, setSelectedUserForDelete] = useState<User | null>(null);
    const [deleteError, setDeleteError] = useState('');

    const loadData = () => Promise.all([getUsersAdmin(), getRoles(), getRemovedUsers()]);

    const applyData = useCallback(([usersRes, rolesRes, removedRes]: Awaited<ReturnType<typeof loadData>>) => {
        setUsers(usersRes.data);
        setRoles(rolesRes.data);
        setRemoved(removedRes.data);
    }, []);

    const fetchData = async () => {
        try {
            applyData(await loadData());
        } catch (err) {
            console.error('Failed to fetch data', err);
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        let ignore = false;
        loadData()
            .then((data) => {
                if (!ignore) applyData(data);
            })
            .catch((err) => console.error('Failed to fetch data', err))
            .finally(() => {
                if (!ignore) setLoading(false);
            });
        return () => {
            ignore = true;
        };
    }, [applyData]);

    const handlePenalize = async (e: React.FormEvent) => {
        e.preventDefault();
        setPenaltyError('');

        if (!selectedUserForPenalty) return;

        if (!penaltyPoints || penaltyPoints <= 0) {
            setPenaltyError('Points must be greater than 0');
            return;
        }

        if (!penaltyReason.trim()) {
            setPenaltyError('Reason is required');
            return;
        }

        try {
            await penalizeUser(selectedUserForPenalty.id, Number(penaltyPoints), penaltyReason);
            setSelectedUserForPenalty(null);
            setPenaltyPoints(0);
            setPenaltyReason('');
            fetchData(); // Refresh list to get updated points
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
        } catch (err: any) {
            setPenaltyError(err.response?.data?.detail || 'Failed to penalize user');
        }
    };

    // The Admin role belongs to the family hub's parents: a child gets one of the others
    const gameRoles = roles.filter(role => role.name !== ADMIN_ROLE_NAME);

    const handleEditClick = (user: User) => {
        setSelectedUserForEdit(user);
        setEditRoleId(user.role?.id || gameRoles[0]?.id || 0);
        setEditError('');
    };

    const handleUpdateUser = async (e: React.FormEvent) => {
        e.preventDefault();
        setEditError('');

        if (!selectedUserForEdit) return;

        try {
            // A child's game role; the name, the PIN and who is Admin (a parent) come from the family hub
            await updateUser(selectedUserForEdit.id, { role_id: editRoleId });

            showToast(`${selectedUserForEdit.nickname} updated successfully`, 'success');
            setSelectedUserForEdit(null);
            fetchData();
        } catch (err: unknown) {
            const errorObj = err as { response?: { data?: { detail?: string } } };
            setEditError(errorObj.response?.data?.detail || 'Failed to update user');
        }
    };

    const handleDeleteUser = async () => {
        setDeleteError('');
        if (!selectedUserForDelete) return;

        try {
            await deleteUser(selectedUserForDelete.id);
            showToast(`${selectedUserForDelete.nickname} deleted`, 'success');
            setSelectedUserForDelete(null);
            fetchData();
        } catch (err: unknown) {
            const errorObj = err as { response?: { data?: { detail?: string } } };
            setDeleteError(errorObj.response?.data?.detail || 'Failed to delete user');
        }
    };

    if (loading) {
        return (
            <div className={PAGE}>
                <header className={PAGE_HEADER}>
                    <SkeletonLoader type="title" className="mb-2" />
                    <SkeletonLoader type="text" className="w-64" />
                </header>
                <div className={USERS}>
                    <SkeletonLoader type="card" count={4} />
                </div>
            </div>
        );
    }

    return (
        <div className={PAGE}>
            <header className={PAGE_HEADER}>
                <h1 className={PAGE_TITLE}>User Management</h1>
                <p className={PAGE_SUBTITLE}>{t('users.subtitle', 'Manage family members and their roles')}</p>
            </header>

            <p className="mb-3 text-muted">{t('users.fromHub')}</p>

            <div className={USERS}>
                {users.map(user => (
                    <div key={user.id} className={`${CARD} p-8 transition-transform hover:-translate-y-1`}>
                        <div className="mb-8 flex items-center gap-6 border-b border-line pb-6">
                            <div className="flex h-[60px] w-[60px] shrink-0 items-center justify-center rounded-full bg-[image:var(--primary-gradient)] text-2xl font-bold text-on-accent shadow-card">{user.nickname[0]}</div>
                            <div>
                                <h2 className="mb-2 text-xl font-bold">{user.nickname}</h2>
                                <span className={CHIP}>{user.role?.name || 'Unknown Role'}</span>
                            </div>
                        </div>
                        <div className="grid grid-cols-2 gap-6">
                            {([['Current Points', user.current_points], ['Lifetime Points', user.lifetime_points]] as const).map(([label, value]) => (
                                <div key={label} className="flex flex-col items-center rounded-control bg-surface p-6">
                                    <span className="mb-1 text-xs text-muted">{label}</span>
                                    <span className="text-lg font-bold text-ink">{value}</span>
                                </div>
                            ))}
                        </div>
                        <div className="mt-4 flex justify-end gap-2 border-t border-line pt-4">
                            {user.role?.name !== ADMIN_ROLE_NAME && (
                                <button className={BUTTON_SMALL} onClick={() => handleEditClick(user)}>
                                    Edit
                                </button>
                            )}
                            <button className={BUTTON_SMALL} onClick={() => setSelectedUserForPenalty(user)}>
                                Deduct Points
                            </button>
                        </div>
                    </div>
                ))}
            </div>

            {removed.length > 0 && (
                <section className={`${SECTION} mt-8`}>
                    <h2 className={SECTION_TITLE}>{t('users.removedTitle')}</h2>
                    <p className="mb-3 text-muted">{t('users.removedHint')}</p>
                    <ul>
                        {removed.map(user => (
                            <li key={user.id} className="flex items-center justify-between gap-4 py-2">
                                <span>{user.nickname} ({user.current_points} pts)</span>
                                <button className={BUTTON_SMALL} onClick={() => setSelectedUserForDelete(user)}>
                                    {t('users.deleteData', { name: user.nickname })}
                                </button>
                            </li>
                        ))}
                    </ul>
                </section>
            )}

            <Modal isOpen={!!selectedUserForPenalty} onClose={() => setSelectedUserForPenalty(null)} title="Deduct Points" size="small">
                {selectedUserForPenalty && (
                    <>
                        <p className="mb-6 text-muted">
                            Deducting points from <strong className="text-ink">{selectedUserForPenalty.nickname}</strong>.
                            Current balance: <strong className="text-ink">{selectedUserForPenalty.current_points}</strong> pts.
                        </p>

                        <form onSubmit={handlePenalize} className="flex flex-col gap-6">
                            <div>
                                <label className={LABEL} htmlFor="penaltyPoints">Points to Deduct</label>
                                <input
                                    id="penaltyPoints"
                                    type="number"
                                    className={FIELD}
                                    value={penaltyPoints}
                                    onChange={(e) => setPenaltyPoints(e.target.value ? Number(e.target.value) : '')}
                                    required
                                    min="1"
                                    placeholder="e.g. 50"
                                />
                            </div>
                            <div>
                                <label className={LABEL} htmlFor="penaltyReason">Reason</label>
                                <input
                                    id="penaltyReason"
                                    type="text"
                                    className={FIELD}
                                    value={penaltyReason}
                                    onChange={(e) => setPenaltyReason(e.target.value)}
                                    required
                                    placeholder="e.g. Missed taking out the trash"
                                />
                            </div>

                            {penaltyError && <div role="alert" className={ERROR}>{penaltyError}</div>}

                            <div className="mt-4 flex justify-end gap-3">
                                <button type="button" className={BUTTON_SECONDARY} onClick={() => setSelectedUserForPenalty(null)}>
                                    Cancel
                                </button>
                                <button type="submit" className={BUTTON_DANGER}>
                                    Deduct {penaltyPoints || 0} Points
                                </button>
                            </div>
                        </form>
                    </>
                )}
            </Modal>

            <Modal isOpen={!!selectedUserForEdit} onClose={() => setSelectedUserForEdit(null)} title={`Edit User: ${selectedUserForEdit?.nickname ?? ''}`} size="small">
                <form onSubmit={handleUpdateUser} className="flex flex-col gap-6">
                    <div>
                        <label className={LABEL} htmlFor="editUserRole">Role</label>
                        <select
                            id="editUserRole"
                            className={FIELD}
                            value={editRoleId}
                            onChange={(e) => setEditRoleId(Number(e.target.value))}
                        >
                            {gameRoles.map(role => (
                                <option key={role.id} value={role.id} className="bg-page text-ink">
                                    {role.name} (x{role.multiplier_value})
                                </option>
                            ))}
                        </select>
                    </div>
                    {editError && <div role="alert" className={ERROR}>{editError}</div>}

                    <div className="mt-4 flex justify-end gap-3">
                        <button type="button" className={BUTTON_SECONDARY} onClick={() => setSelectedUserForEdit(null)}>
                            Cancel
                        </button>
                        <button type="submit" className={BUTTON}>
                            Save Changes
                        </button>
                    </div>
                </form>
            </Modal>

            <Modal isOpen={!!selectedUserForDelete} onClose={() => setSelectedUserForDelete(null)} title="Delete User" size="small">
                {selectedUserForDelete && (
                    <>
                        <div className="mb-6 rounded-control border border-danger/40 bg-danger/10 p-5">
                            <strong className="mb-2 block text-lg text-danger">Warning: Permanent Action</strong>
                            <p className="leading-normal text-ink">
                                Are you sure you want to delete <strong>{selectedUserForDelete.nickname}</strong>?
                                This will permanently remove their profile, assigned tasks, and entire transaction history.
                            </p>
                        </div>

                        {deleteError && <div role="alert" className={ERROR}>{deleteError}</div>}

                        <div className="mt-8 flex justify-between gap-3">
                            <button className={BUTTON_SECONDARY} onClick={() => setSelectedUserForDelete(null)}>
                                Cancel
                            </button>
                            <button className={BUTTON_DANGER} onClick={handleDeleteUser}>
                                Yes, Delete User
                            </button>
                        </div>
                    </>
                )}
            </Modal>
        </div>
    );
};

export default UserManagement;

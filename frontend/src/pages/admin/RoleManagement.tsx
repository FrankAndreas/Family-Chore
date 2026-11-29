import React, { useState, useEffect } from 'react';
import { getRoles, updateRole, createRole, deleteRole, getRoleUsers } from '../../api';
import type { Role } from '../../types';
import { useTranslation } from 'react-i18next';
import { ADMIN_ROLE_NAME } from '../../constants';
import { SkeletonLoader } from '../../components/SkeletonLoader';
import Modal from '../../components/Modal';
import { BUTTON, BUTTON_DANGER, BUTTON_SECONDARY, BUTTON_SMALL, BUTTON_SMALL_PRIMARY, CARD, EMPTY, ERROR_BOX, FIELD, FIELD_BASE, ICON_BUTTON, LABEL, OPTION, PAGE, PAGE_HEADER, PAGE_SUBTITLE, PAGE_TITLE } from '../../ui';

const ROLES = 'grid grid-cols-[repeat(auto-fit,minmax(280px,1fr))] gap-8';

interface RoleUser {
    id: number;
    nickname: string;
}

interface DeleteModalProps {
    role: Role;
    users: RoleUser[];
    roles: Role[];
    onConfirm: (reassignToRoleId: number) => void;
    onCancel: () => void;
}

function DeleteRoleModal({ role, users, roles, onConfirm, onCancel }: DeleteModalProps) {
    const [selectedRoleId, setSelectedRoleId] = useState<number | null>(null);
    const availableRoles = roles.filter(r => r.id !== role.id);

    return (
        <Modal
            isOpen={true}
            onClose={onCancel}
            title={`⚠️ Delete Role: ${role.name}`}
        >
            {users.length > 0 ? (
                <>
                    <p className="mb-4">
                        This role has <strong>{users.length} user(s)</strong> assigned:
                    </p>
                    <div className="mb-4 flex flex-wrap gap-2 rounded-control bg-surface p-3">
                        {users.map(u => (
                            <span key={u.id} className="rounded-xl bg-accent-3/20 px-2 py-1">
                                {u.nickname}
                            </span>
                        ))}
                    </div>

                    <label className="mb-2 block" htmlFor="reassignRole">
                        <strong>Select a new role</strong> for these users:
                    </label>
                    <select
                        id="reassignRole"
                        value={selectedRoleId || ''}
                        onChange={e => setSelectedRoleId(Number(e.target.value))}
                        className={`${FIELD} mb-6`}
                    >
                        <option className={OPTION} value="">-- Select Role --</option>
                        {availableRoles.map(r => (
                            <option key={r.id} value={r.id} className={OPTION}>
                                {r.name} (×{r.multiplier_value})
                            </option>
                        ))}
                    </select>
                </>
            ) : (
                <p className="mb-6">
                    No users are assigned to this role. It can be deleted safely.
                </p>
            )}

            <div className="flex gap-4">
                <button className={`${BUTTON_SECONDARY} flex-1`} onClick={onCancel}>
                    Cancel
                </button>
                <button
                    className={`${BUTTON_DANGER} flex-1`}
                    onClick={() => {
                        if (users.length === 0) {
                            onConfirm(0);
                        } else if (selectedRoleId) {
                            onConfirm(selectedRoleId);
                        }
                    }}
                    disabled={users.length > 0 && !selectedRoleId}
                >
                    🗑️ Delete Role
                </button>
            </div>
        </Modal>
    );
}

const RoleManagement: React.FC = () => {
    const { t } = useTranslation();
    const [roles, setRoles] = useState<Role[]>([]);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState('');
    const [editingId, setEditingId] = useState<number | null>(null);
    const [editValue, setEditValue] = useState<string>('');
    const [error, setError] = useState('');
    const [success, setSuccess] = useState('');

    // Add role form
    const [showAddForm, setShowAddForm] = useState(false);
    const [newRoleName, setNewRoleName] = useState('');
    const [newRoleMultiplier, setNewRoleMultiplier] = useState('1.0');

    // Delete modal
    const [deleteTarget, setDeleteTarget] = useState<Role | null>(null);
    const [deleteUsers, setDeleteUsers] = useState<RoleUser[]>([]);

    const fetchRoles = async () => {
        setLoadError('');
        try {
            const response = await getRoles();
            setRoles(response.data);
        } catch (err) {
            console.error('Failed to fetch roles', err);
            setLoadError(t('roles.messages.loadFailed'));
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        let ignore = false;
        getRoles()
            .then((response) => {
                if (!ignore) setRoles(response.data);
            })
            .catch((err) => {
                console.error('Failed to fetch roles', err);
                if (!ignore) setLoadError(t('roles.messages.loadFailed'));
            })
            .finally(() => {
                if (!ignore) setLoading(false);
            });
        return () => {
            ignore = true;
        };
    }, [t]);

    const startEditing = (role: Role) => {
        setEditingId(role.id);
        setEditValue(role.multiplier_value.toString());
        setError('');
        setSuccess('');
    };

    const cancelEditing = () => {
        setEditingId(null);
        setEditValue('');
        setError('');
    };

    const handleUpdate = async (roleId: number) => {
        const value = parseFloat(editValue);
        if (isNaN(value) || value < 0.1) {
            setError('Multiplier must be at least 0.1');
            return;
        }

        try {
            await updateRole(roleId, value);
            setSuccess('Multiplier updated successfully');
            setEditingId(null);
            fetchRoles();
            setTimeout(() => setSuccess(''), 3000);
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
        } catch (err: any) {
            setError(err.response?.data?.detail || 'Failed to update multiplier');
        }
    };

    const handleCreateRole = async () => {
        if (!newRoleName.trim()) {
            setError('Role name is required');
            return;
        }
        const value = parseFloat(newRoleMultiplier);
        if (isNaN(value) || value < 0.1) {
            setError('Multiplier must be at least 0.1');
            return;
        }

        try {
            await createRole(newRoleName.trim(), value);
            setSuccess(`Role "${newRoleName}" created successfully`);
            setNewRoleName('');
            setNewRoleMultiplier('1.0');
            setShowAddForm(false);
            fetchRoles();
            setTimeout(() => setSuccess(''), 3000);
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
        } catch (err: any) {
            setError(err.response?.data?.detail || 'Failed to create role');
        }
    };

    const initiateDelete = async (role: Role) => {
        try {
            const response = await getRoleUsers(role.id);
            setDeleteUsers(response.data.users);
            setDeleteTarget(role);
        } catch {
            setError('Failed to check role usage');
        }
    };

    const handleDeleteRole = async (reassignToRoleId: number) => {
        if (!deleteTarget) return;

        try {
            await deleteRole(deleteTarget.id, reassignToRoleId || undefined);
            setSuccess(`Role "${deleteTarget.name}" deleted successfully`);
            setDeleteTarget(null);
            setDeleteUsers([]);
            fetchRoles();
            setTimeout(() => setSuccess(''), 3000);
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
        } catch (err: any) {
            setError(err.response?.data?.detail || 'Failed to delete role');
            setDeleteTarget(null);
        }
    };

    if (loading) {
        return (
            <div className={PAGE}>
                <header className={PAGE_HEADER}>
                    <SkeletonLoader type="title" className="mb-2" />
                    <SkeletonLoader type="text" className="w-64" />
                </header>
                <div className={ROLES}>
                    <SkeletonLoader type="card" count={4} />
                </div>
            </div>
        );
    }

    return (
        <div className={PAGE}>
            <header className={`${PAGE_HEADER} flex items-center justify-between gap-6 max-md:flex-col max-md:items-start`}>
                <div>
                    <h1 className={PAGE_TITLE}>Role Management</h1>
                    <p className={PAGE_SUBTITLE}>{t('roles.subtitle', 'Configure point multipliers for each family role')}</p>
                </div>
                <button
                    className={BUTTON}
                    onClick={() => setShowAddForm(!showAddForm)}
                >
                    {showAddForm ? '✕ Cancel' : '+ Add Role'}
                </button>
            </header>

            {success && <div role="status" className="mb-8 rounded-control border border-success/40 bg-success/15 p-6 text-center text-success">{success}</div>}
            {error && <div role="alert" className={`${ERROR_BOX} mb-8`}>{error}</div>}

            {loadError && (
                <div className={`${EMPTY} border-danger!`}>
                    <p role="alert" className="text-danger">⚠️ {loadError}</p>
                    <button className={BUTTON_SMALL} onClick={fetchRoles}>
                        Retry Loading
                    </button>
                </div>
            )}

            {/* Add Role Form */}
            {showAddForm && (
                <div className={`${CARD} mb-8 animate-[fadeIn_250ms_ease-out] p-6`}>
                    <h2 className="mb-4 text-[1.17em] font-bold">➕ Create New Role</h2>
                    <div className="flex flex-wrap gap-4">
                        <div className="min-w-[200px] flex-[2]">
                            <label className={LABEL} htmlFor="newRoleName">Role Name</label>
                            <input
                                id="newRoleName"
                                type="text"
                                className={FIELD}
                                placeholder="e.g., Grandparent"
                                value={newRoleName}
                                onChange={e => setNewRoleName(e.target.value)}
                            />
                        </div>
                        <div className="min-w-[120px] flex-1">
                            <label className={LABEL} htmlFor="newRoleMultiplier">Multiplier</label>
                            <input
                                id="newRoleMultiplier"
                                type="number"
                                step="0.1"
                                min="0.1"
                                className={FIELD}
                                value={newRoleMultiplier}
                                onChange={e => setNewRoleMultiplier(e.target.value)}
                            />
                        </div>
                        <div className="flex items-end">
                            <button className={BUTTON} onClick={handleCreateRole}>
                                Create Role
                            </button>
                        </div>
                    </div>
                </div>
            )}

            <div className={ROLES}>
                {roles.map(role => (
                    <div key={role.id} className={`${CARD} flex flex-col items-center p-8 text-center`}>
                        <div className="mb-8 flex w-full flex-col items-center">
                            <div className="mx-auto mb-6 flex h-20 w-20 items-center justify-center rounded-full bg-hover text-5xl">
                                {role.name === ADMIN_ROLE_NAME ? '👑' :
                                    role.name === 'Teenager' ? '🎧' :
                                        role.name === 'Child' ? '🧸' :
                                            role.name === 'Contributor' ? '👤' : '🏷️'}
                            </div>
                            <h2 className="text-[1.17em] font-bold">{role.name}</h2>
                            <button
                                className={`${ICON_BUTTON} ml-auto`}
                                onClick={() => initiateDelete(role)}
                                title="Delete Role"
                            >
                                🗑️
                            </button>
                        </div>

                        <div className="w-full">
                            <div className="mb-6 rounded-control bg-surface p-6">
                                <span className="mb-2 block text-xs text-muted uppercase">Point Multiplier</span>
                                {editingId === role.id ? (
                                    <div className="flex flex-col gap-4">
                                        <input
                                            type="number"
                                            step="0.1"
                                            min="0.1"
                                            aria-label={`Multiplier for ${role.name}`}
                                            value={editValue}
                                            onChange={(e) => setEditValue(e.target.value)}
                                            className={`${FIELD_BASE} w-full p-2 text-center font-[inherit] text-xl`}
                                        />
                                        <div className="flex justify-center gap-2">
                                            <button className={BUTTON_SMALL_PRIMARY} onClick={() => handleUpdate(role.id)}>
                                                Save
                                            </button>
                                            <button className={BUTTON_SMALL} onClick={cancelEditing}>
                                                Cancel
                                            </button>
                                        </div>
                                    </div>
                                ) : (
                                    <div className="flex items-center justify-center gap-6">
                                        <span className="text-2xl font-bold text-accent-3">x{role.multiplier_value}</span>
                                        <button
                                            className={ICON_BUTTON}
                                            onClick={() => startEditing(role)}
                                            title="Edit Multiplier"
                                        >
                                            ✏️
                                        </button>
                                    </div>
                                )}
                            </div>
                            <p className="text-sm leading-snug text-muted">
                                {role.name === ADMIN_ROLE_NAME ? 'System administrators with full access.' :
                                    role.name === 'Teenager' ? 'Older children with higher responsibility.' :
                                        role.name === 'Child' ? 'Younger children with basic chores.' :
                                            role.name === 'Contributor' ? 'Standard contributors.' :
                                                'Custom role with configurable permissions.'}
                            </p>
                        </div>
                    </div>
                ))}
            </div>

            {/* Delete Confirmation Modal */}
            {deleteTarget && (
                <DeleteRoleModal
                    role={deleteTarget}
                    users={deleteUsers}
                    roles={roles}
                    onConfirm={handleDeleteRole}
                    onCancel={() => {
                        setDeleteTarget(null);
                        setDeleteUsers([]);
                    }}
                />
            )}
        </div>
    );
};

export default RoleManagement;

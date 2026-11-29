import type { TaskInstance, User } from '../types';
import TasksTab from './FamilyDashboard/TasksTab';
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import PersonAvatar from './PersonAvatar';

// A person without a colour shows the hub's grey, no crash on null
describe('PersonAvatar', () => {
    it('is grey for a person whose colour is null', () => {
        const { container } = render(<PersonAvatar user={{ nickname: 'Kim', color: null }} />);
        const avatar = container.querySelector('[data-person-avatar]') as HTMLElement;
        expect(avatar.style.backgroundColor).toBe('rgb(100, 116, 139)');
        expect(avatar.textContent).toBe('K');
    });

    it('takes the colour of the person', () => {
        const { container } = render(<PersonAvatar user={{ nickname: 'Eli', color: '#f97316' }} />);
        expect((container.querySelector('[data-person-avatar]') as HTMLElement).style.backgroundColor).toBe('rgb(249, 115, 22)');
    });
});

describe('TasksTab edges', () => {
    const user = { id: 1, nickname: 'Kim', color: null } as unknown as User;
    const instance = (id: number) => ({ id, task_id: id, user_id: 1, due_time: '2026-11-29T10:00:00', completed_at: null, status: 'PENDING', completion_photo_url: null, task: { name: `T${id}`, description: '', base_points: 1 } }) as unknown as TaskInstance;

    it('marks a person without a colour in grey and leaves an unassigned task neutral', () => {
        const { container } = render(
            <TasksTab users={[user]} groupedTasks={{ 1: [instance(1)] }} unknownTasks={[instance(2)]} tasks={[instance(1), instance(2)]}
                collapsedUsers={new Set()} setCollapsedUsers={() => {}} handleCompleteClick={() => {}} />,
        );
        const cards = [...container.querySelectorAll<HTMLElement>('.glass-card')];
        expect(cards).toHaveLength(2);
        expect(cards[0].style.boxShadow).toContain('#64748b');
        expect(cards[1].style.boxShadow).toBe('');
    });
});

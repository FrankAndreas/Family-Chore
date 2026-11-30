import type { User } from '../types';
import { personColor, textOn } from '../personColor';

const SIZES = { sm: 'h-6 w-6 text-xs', md: 'h-12 w-12 text-2xl' };

// A person's circle with their initial in their colour. Decoration only: the name is always written next to it
export default function PersonAvatar({ user, size = 'sm', className = '' }: {
    user: Pick<User, 'nickname' | 'color'>;
    size?: keyof typeof SIZES;
    className?: string;
}) {
    const color = personColor(user);
    return (
        <span
            data-person-avatar
            aria-hidden="true"
            className={`inline-flex shrink-0 items-center justify-center rounded-full font-bold ${SIZES[size]} ${className}`}
            style={{ backgroundColor: color, color: textOn(color) }}
        >
            {user.nickname.charAt(0).toUpperCase()}
        </span>
    );
}

import { TIER_COLORS } from '../pages/user/RewardHub/tiers';
import confetti from 'canvas-confetti';

export const triggerConfetti = () => {
    const duration = 3 * 1000;
    const end = Date.now() + duration;

    (function frame() {
        confetti({
            particleCount: 5,
            angle: 60,
            spread: 55,
            origin: { x: 0 },
            colors: Object.values(TIER_COLORS), // Bronze, Silver, Gold
        });
        confetti({
            particleCount: 5,
            angle: 120,
            spread: 55,
            origin: { x: 1 },
            colors: Object.values(TIER_COLORS),
        });

        if (Date.now() < end) {
            requestAnimationFrame(frame);
        }
    })();
};

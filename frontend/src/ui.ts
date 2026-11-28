// The app's shared classes, in Tailwind with the family look's roles (family-hub-theme, themes 2026-11-28): as in the
// hub. Base classes carry no width or size, so no element gets two classes for one property. Until Tailwind's
// preflight comes (part 5), buttons keep the browser's grey background and border: set them (bg-transparent, border-0)
export const CARD = 'glass-card';
export const FIELD_BASE =
    'rounded-control border border-line-strong bg-field text-ink placeholder:text-muted focus:border-accent focus:outline-none';
export const FIELD = `${FIELD_BASE} w-full p-3`;
// The size of the old .btn (1rem × 1.5rem), which the pages still use until they move (parts 3-5)
export const BUTTON = 'btn-primary inline-flex items-center justify-center gap-2 px-6 py-4 text-base disabled:cursor-not-allowed disabled:opacity-50';
const OUTLINED =
    'inline-flex items-center justify-center gap-2 rounded-control border border-line-strong bg-transparent font-semibold text-ink hover:bg-hover disabled:cursor-not-allowed disabled:opacity-50';
export const BUTTON_SECONDARY = `${OUTLINED} px-6 py-4 text-base`;
export const BUTTON_SMALL = `${OUTLINED} px-3 py-1.5 text-sm`;
// A loading placeholder: a soft shimmer between the theme's hover and pressed tints
export const SHIMMER =
    'animate-[skeleton-shimmer_1.5s_linear_infinite] bg-[linear-gradient(90deg,var(--fh-hover)_25%,var(--fh-pressed)_50%,var(--fh-hover)_75%)] bg-[length:200%_100%]';

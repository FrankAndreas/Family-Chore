// The app's shared classes, in Tailwind with the family look's roles (family-hub-theme, themes 2026-11-28): as in the
// hub. Base classes carry no width or size, so no element gets two classes for one property. Until Tailwind's
// preflight comes (part 5), buttons keep the browser's grey background and border: set them (bg-transparent, border-0)
export const CARD = 'glass-card';
export const FIELD_BASE =
    'rounded-control border border-line-strong bg-field text-ink placeholder:text-muted focus:border-accent focus:outline-none';
// The page's font at body size (without preflight a field has the browser's 13.33px form font). A field with a font of
// its own (monospace, larger) takes FIELD_BASE and its own font classes: two font utilities on one element compete
export const FIELD = `${FIELD_BASE} w-full p-3 font-[inherit] text-base`;
// The size of the old .btn (1rem × 1.5rem), which the pages still use until they move (parts 3-5)
export const BUTTON = 'btn-primary inline-flex items-center justify-center gap-2 px-6 py-4 text-base disabled:cursor-not-allowed disabled:opacity-50';
const OUTLINED =
    'inline-flex items-center justify-center gap-2 rounded-control border border-line-strong bg-transparent font-semibold text-ink hover:bg-hover disabled:cursor-not-allowed disabled:opacity-50';
export const BUTTON_SECONDARY = `${OUTLINED} px-6 py-4 text-base`;
export const BUTTON_SMALL = `${OUTLINED} px-3 py-1.5 text-sm`;
export const BUTTON_SMALL_PRIMARY = 'btn-primary inline-flex items-center justify-center gap-2 px-3 py-1.5 text-sm disabled:cursor-not-allowed disabled:opacity-50';
// A loading placeholder: a soft shimmer between the theme's hover and pressed tints
export const SHIMMER =
    'animate-[skeleton-shimmer_1.5s_linear_infinite] bg-[linear-gradient(90deg,var(--fh-hover)_25%,var(--fh-pressed)_50%,var(--fh-hover)_75%)] bg-[length:200%_100%]';
export const BUTTON_DANGER =
    'inline-flex items-center justify-center gap-2 rounded-control border-0 bg-danger px-6 py-4 text-base font-semibold text-page hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50';
// An icon-only button (copy, delete, edit): no frame, the icon dims until hovered
export const ICON_BUTTON =
    'inline-flex cursor-pointer items-center justify-center rounded-control border-0 bg-transparent px-2 py-1 text-lg opacity-80 hover:bg-hover hover:opacity-100';

// The page frame (was SharedDashboard.css; the admin pages in part 4, the child pages and Settings in part 5)
export const PAGE = 'mx-auto max-w-[1200px] animate-[fadeIn_250ms_ease-out]';
export const PAGE_HEADER = 'mb-12';
// Title text in the gradient; an emoji goes outside it (the gradient would fill the emoji's shape: a coloured block)
export const TITLE_TEXT = 'bg-[image:var(--title-gradient)] bg-clip-text text-transparent';
export const PAGE_TITLE_FRAME = 'mb-2 text-[2rem] font-bold';
export const PAGE_TITLE = `${PAGE_TITLE_FRAME} ${TITLE_TEXT}`;
export const PAGE_SUBTITLE = 'text-lg text-muted';
export const SECTION = `${CARD} p-8`;
export const SECTION_TITLE = 'mb-8 border-b border-line pb-4 text-xl font-bold';
// A small pill: a person's role, a count
export const CHIP = 'inline-block rounded-full border border-line-strong bg-hover px-3 py-1 text-xs uppercase tracking-[0.5px]';
// A form's label above its field
export const LABEL = 'mb-2 block text-sm font-semibold text-ink';
// An error under a form, in the danger tint
export const ERROR_BOX = 'rounded-control border border-danger/40 bg-danger/10 p-3 text-danger';
// A select's options: the open list is drawn by the browser, on a solid background (the field's fill is translucent)
export const OPTION = 'bg-page text-ink';
// The admin task cards: one column on a phone, more as the screen allows (was Dashboard.css's .tasks-grid)
export const TASK_GRID = 'grid grid-cols-[repeat(auto-fill,minmax(320px,1fr))] gap-8 max-md:grid-cols-1';

/**
 * Phosphor icon glyphs, inlined.
 *
 * The runtime used Unicode characters (⤢, ↓, ↻, →) which differ from the
 * host application's Phosphor set in shape, weight and baseline, and which
 * change with whatever font the host page loads. These are the same regular
 * (16px stroke on a 256 grid) paths Granite emits through
 * github.com/iota-uz/icons/phosphor, inlined so no request leaves the page.
 *
 * Every glyph is decorative: the interactive element around it carries the
 * accessible name.
 */

import type { JSX } from 'solid-js'

export interface IconProps {
  /** Square size in CSS pixels. Defaults match Granite's standard usage. */
  size?: number
  className?: string
}

function glyph(children: () => JSX.Element, defaultSize: number) {
  return function Glyph(props: IconProps): JSX.Element {
    return (
      <svg
        aria-hidden="true"
        class={props.className ? `lens-icon ${props.className}` : 'lens-icon'}
        height={props.size ?? defaultSize}
        viewBox="0 0 256 256"
        width={props.size ?? defaultSize}
        xmlns="http://www.w3.org/2000/svg"
      >
        {children()}
      </svg>
    )
  }
}

/** Expand a panel to fullscreen. */
export const ArrowsOut = glyph(
  () => <>
    <polyline points="160 48 208 48 208 96" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="152" y1="104" x2="208" y2="48" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="96 208 48 208 48 160" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="104" y1="152" x2="48" y2="208" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="208 160 208 208 160 208" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="152" y1="152" x2="208" y2="208" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="48 96 48 48 96 48" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="104" y1="104" x2="48" y2="48" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Collapse an expanded panel. */
export const ArrowsIn = glyph(
  () => <>
    <polyline points="192 104 152 104 152 64" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="208" y1="48" x2="152" y2="104" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="64 152 104 152 104 192" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="48" y1="208" x2="104" y2="152" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="152 192 152 152 192 152" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="208" y1="208" x2="152" y2="152" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="104 64 104 104 64 104" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="48" y1="48" x2="104" y2="104" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Export / download. */
export const DownloadSimple = glyph(
  () => <>
    <line x1="128" y1="144" x2="128" y2="32" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="216 144 216 208 40 208 40 144" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="168 104 128 144 88 104" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Saved dashboard slice. */
export const BookmarkSimple = glyph(
  () => <path d="M48 216V48a16 16 0 0 1 16-16h128a16 16 0 0 1 16 16v168l-80-48Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />,
  14,
)

/** Retry a failed export. */
export const ArrowClockwise = glyph(
  () => <>
    <polyline points="184 104 232 104 232 56" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M188.4,192a88,88,0,1,1,1.83-126.23L232,104" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Pending spinner; pair with the lens-icon-spin class. */
export const CircleNotch = glyph(
  () => <>
    <path d="M168,40a97,97,0,0,1,56,88,96,96,0,0,1-192,0A97,97,0,0,1,88,40" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Dismiss an overlay. */
export const X = glyph(
  () => <>
    <line x1="200" y1="56" x2="56" y2="200" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" fill="currentColor" />
    <line x1="200" y1="200" x2="56" y2="56" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" fill="currentColor" />
  </>,
  12,
)

/** Go back one drill level. */
export const CaretLeft = glyph(
  () => <>
    <polyline points="160 208 80 128 160 48" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  16,
)

/** Trail separator and breakdown row chevron. */
export const CaretRight = glyph(
  () => <>
    <polyline points="96 48 176 128 96 208" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  11,
)

/** Explore affordance in a panel header. */
export const CaretDown = glyph(
  () => <>
    <polyline points="208 96 128 176 48 96" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Year-step navigation: back one year. */
export const CaretDoubleLeft = glyph(
  () => <>
    <polyline points="200 208 120 128 200 48" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="120 208 40 128 120 48" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Year-step navigation: forward one year. */
export const CaretDoubleRight = glyph(
  () => <>
    <polyline points="56 48 136 128 56 208" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="136 48 216 128 136 208" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Period trigger and date-field adornment. */
export const CalendarBlank = glyph(
  () => <>
    <rect x="40" y="40" width="176" height="176" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="176" y1="24" x2="176" y2="56" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="80" y1="24" x2="80" y2="56" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="40" y1="88" x2="216" y2="88" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Copy the segment value to the clipboard. */
export const Copy = glyph(
  () => <>
    <rect x="88" y="88" width="128" height="128" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M40,168H32a8,8,0,0,1-8-8V40a8,8,0,0,1,8-8H160a8,8,0,0,1,8,8v8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  13,
)

/** Confirmation that the value was copied. */
export const Check = glyph(
  () => <>
    <polyline points="216 72 104 184 48 128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  13,
)

/** Leaf link: open the underlying records. */
export const ArrowUpRight = glyph(
  () => <>
    <line x1="64" y1="192" x2="192" y2="64" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="88 64 192 64 192 168" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Trend chip: metric rising. */
export const TrendUp = glyph(
  () => <>
    <polyline points="32 192 96 128 144 160 224 64" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="160 64 224 64 224 128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Trend chip: metric falling. */
export const TrendDown = glyph(
  () => <>
    <polyline points="32 64 96 128 144 96 224 192" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="160 192 224 192 224 128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Trend chip: metric unchanged. */
export const TrendFlat = glyph(
  () => <>
    <line x1="40" y1="128" x2="216" y2="128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Empty panel state: no data to plot. */
export const ChartLine = glyph(
  () => <>
    <polyline points="32 208 32 48" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="32 208 224 208" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="56 160 112 104 152 144 208 72" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  20,
)

/** Quality: verified — a sealed check (direct measurement). */
export const SealCheck = glyph(
  () => <>
    <circle cx="128" cy="128" r="88" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="88 128 116 156 168 100" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Quality: calculated — a documented formula (bracketed expression). */
export const Brackets = glyph(
  () => <>
    <path d="M96,48H72a16,16,0,0,0-16,16V192a16,16,0,0,0,16,16H96" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M160,48h24a16,16,0,0,1,16,16V192a16,16,0,0,1-16,16H160" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="128" y1="104" x2="128" y2="152" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Invert a selection: what was on goes off and what was off comes on. */
export const ArrowsLeftRight = glyph(
  () => <>
    <line x1="24" y1="88" x2="216" y2="88" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="176 48 216 88 176 128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="232" y1="168" x2="40" y2="168" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="80 208 40 168 80 128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Quality: proxy — an approximate reconstruction (≈). */
export const Approximate = glyph(
  () => <>
    <path d="M40,104c20-28,50-28,70,0s50,28,70,0" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M40,168c20-28,50-28,70,0s50,28,70,0" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Quality: requires reconciliation — a warning triangle. */
export const WarningTriangle = glyph(
  () => <>
    <path d="M114.2,40,26.3,192a16,16,0,0,0,13.8,24H215.9a16,16,0,0,0,13.8-24L141.8,40A16,16,0,0,0,114.2,40Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="128" y1="104" x2="128" y2="144" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="128" y1="180" x2="128" y2="180" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="18" />
  </>,
  12,
)

/** The filter menu's trigger: a funnel narrowing what the page shows. */
export const FunnelSimple = glyph(
  () => <>
    <line x1="32" y1="72" x2="224" y2="72" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="64" y1="128" x2="192" y2="128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="104" y1="184" x2="152" y2="184" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/**
 * A plot that answers a click. The notes row states the affordance at rest with
 * this glyph rather than a sentence; what the click actually does is on the
 * element's accessible name and title (`chart.drillHint` / `chart.filterHint`).
 */
export const CursorClick = glyph(
  () => <>
    <line x1="96" y1="16" x2="96" y2="24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="16" y1="96" x2="24" y2="96" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="128" y1="32" x2="136" y2="16" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="32" y1="128" x2="16" y2="136" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M162.35,138.35a8,8,0,0,1,2.46-13l46.41-17.82a8,8,0,0,0-.71-14.85L50.44,40.41a8,8,0,0,0-10,10L92.68,210.51a8,8,0,0,0,14.85.71l17.82-46.41a8,8,0,0,1,13-2.46l51.31,51.31a8,8,0,0,0,11.31,0L213.66,201a8,8,0,0,0,0-11.31Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Quality: configuration required — sliders to be set. */
export const Sliders = glyph(
  () => <>
    <line x1="40" y1="80" x2="216" y2="80" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <circle cx="96" cy="80" r="18" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="40" y1="176" x2="216" y2="176" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <circle cx="160" cy="176" r="18" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Quality: empty source — an empty tray. */
export const Tray = glyph(
  () => <>
    <rect x="40" y="40" width="176" height="176" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="40 144 76 144 92 168 164 168 180 144 216 144" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/** Quality: unavailable — a prohibiting slash. */
export const SlashCircle = glyph(
  () => <>
    <circle cx="128" cy="128" r="88" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="65" y1="65" x2="191" y2="191" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  12,
)

/**
 * The panel's ⓘ affordance. Long-form explanation costs nothing until asked
 * for, so the note lives behind this glyph instead of a paragraph of chrome.
 */
export const Info = glyph(
  () => <>
    <circle cx="128" cy="128" r="96" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="120 120 128 120 128 176 136 176" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <circle cx="126" cy="84" r="12" />
  </>,
  14,
)

/**
 * The ƒ affordance of a figure that carries a methodology formula. A drawn
 * italic f, not a text glyph, so it sits at the same optical weight as ⓘ.
 */
export const FormulaMark = glyph(
  () => <>
    <path
      d="M168 48c-24-8-44 4-44 32v128c0 24-12 36-40 28M92 120h72"
      fill="none"
      stroke="currentColor"
      stroke-linecap="round"
      stroke-linejoin="round"
      stroke-width="18"
    />
  </>,
  14,
)

/**
 * A legend row that is on the plot, and the way from a row to its record.
 *
 * The pair below replaces a `◎` — the one glyph in the runtime that was a
 * Unicode character rather than a Phosphor path, and which said nothing about
 * what it did or what state the row was in.
 */
export const Eye = glyph(
  () => <>
    <path d="M128,56C48,56,16,128,16,128s32,72,112,72,112-72,112-72S208,56,128,56Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <circle cx="128" cy="128" r="40" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** A legend row that is currently off the plot. */
export const EyeSlash = glyph(
  () => <>
    <line x1="48" y1="40" x2="208" y2="216" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M154.9,157.6A40,40,0,0,1,101.1,98.4" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M73.8,69.7C33.2,89.6,16,128,16,128s32,72,112,72a118.1,118.1,0,0,0,54.2-12.3" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M208.6,169.1C230.4,149.6,240,128,240,128S208,56,128,56a125.2,125.2,0,0,0-16.4,1.1" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/**
 * An unbounded period — the picker's "All time", which is not a range but the
 * absence of one.
 *
 * Phosphor calls this glyph `infinity`; exported under a different name because
 * that one is a JavaScript global and `const Infinity` shadows a restricted
 * name. The path is the regular variant verbatim.
 */
export const InfinityLoop = glyph(
  () => <>
    <path d="M106.63,152.13l-8.69,9.81a48,48,0,1,1,0-67.88l60.12,67.88a48,48,0,1,0,0-67.88l-8.69,9.81" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/**
 * How old the figures are. The freshness stamp is the one fact a reader checks
 * before trusting a number, so it carries a mark of its own instead of hiding
 * at the end of a sentence of prose.
 */
export const Clock = glyph(
  () => <>
    <circle cx="128" cy="128" r="96" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <polyline points="128 72 128 128 184 128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** A card's own actions menu (Phosphor DotsThree). */
export const DotsThree = glyph(
  () => <>
    <circle cx="128" cy="128" r="12" fill="currentColor" />
    <circle cx="196" cy="128" r="12" fill="currentColor" />
    <circle cx="60" cy="128" r="12" fill="currentColor" />
  </>,
  16,
)

/** Enter a dashboard's edit mode (Phosphor PencilSimple). */
export const PencilSimple = glyph(
  () => <>
    <path d="M92.69,216H48a8,8,0,0,1-8-8V163.31a8,8,0,0,1,2.34-5.65L165.66,34.34a8,8,0,0,1,11.31,0L221.66,79a8,8,0,0,1,0,11.31L98.34,213.66A8,8,0,0,1,92.69,216Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="136" y1="64" x2="192" y2="120" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  16,
)

/** Add something (Phosphor Plus). */
export const Plus = glyph(
  () => <>
    <line x1="40" y1="128" x2="216" y2="128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="128" y1="40" x2="128" y2="216" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  16,
)

/** An empty dashboard (Phosphor SquaresFour). */
export const SquaresFour = glyph(
  () => <>
    <rect x="48" y="48" width="64" height="64" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <rect x="144" y="48" width="64" height="64" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <rect x="48" y="144" width="64" height="64" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <rect x="144" y="144" width="64" height="64" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  32,
)

/** Generate with AI: a four-point spark. */
export const Sparkle = glyph(
  () => <path d="M128,32 L150,106 L224,128 L150,150 L128,224 L106,150 L32,128 L106,106 Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />,
  16,
)

/** A table row's related business record set (e.g. a product's portfolio). */
export const Briefcase = glyph(
  () => <>
    <rect x="32" y="72" width="192" height="136" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M168,72V56a16,16,0,0,0-16-16H104A16,16,0,0,0,88,56V72" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M224,126.32A191.11,191.11,0,0,1,128,152a191.14,191.14,0,0,1-96-25.68" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="112" y1="120" x2="144" y2="120" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** A folder of related records. */
export const Folder = glyph(
  () => <>
    <path d="M216,208H40a8,8,0,0,1-8-8V64a8,8,0,0,1,8-8H93.33a8,8,0,0,1,4.8,1.6L128,80h88a8,8,0,0,1,8,8V200A8,8,0,0,1,216,208Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** A registry of documents behind a row (policies, contracts). */
export const Files = glyph(
  () => <>
    <path d="M168,224H56a8,8,0,0,1-8-8V72a8,8,0,0,1,8-8h80l40,40V216A8,8,0,0,1,168,224Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M80,64V40a8,8,0,0,1,8-8h80l40,40V184a8,8,0,0,1-8,8H176" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="88" y1="152" x2="136" y2="152" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="88" y1="184" x2="136" y2="184" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Opens a related page. */
export const ArrowSquareOut = glyph(
  () => <>
    <polyline points="216 104 216 40 152 40" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="136" y1="120" x2="216" y2="40" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <path d="M184,136v72a8,8,0,0,1-8,8H48a8,8,0,0,1-8-8V80a8,8,0,0,1,8-8h72" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Search a list. */
export const MagnifyingGlass = glyph(
  () => <>
    <circle cx="112" cy="112" r="72" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="163" y1="163" x2="216" y2="216" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** Which columns a table shows. */
export const Columns = glyph(
  () => <>
    <rect x="56" y="40" width="56" height="176" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <rect x="144" y="40" width="56" height="176" rx="8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
  </>,
  14,
)

/** A list of records. */
export const ListBullets = glyph(
  () => <>
    <line x1="88" y1="64" x2="216" y2="64" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="88" y1="128" x2="216" y2="128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <line x1="88" y1="192" x2="216" y2="192" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    <circle cx="44" cy="64" r="12" fill="currentColor" />
    <circle cx="44" cy="128" r="12" fill="currentColor" />
    <circle cx="44" cy="192" r="12" fill="currentColor" />
  </>,
  14,
)

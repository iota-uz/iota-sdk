import { splitProps, type JSX } from 'solid-js'

export interface IconProps extends JSX.SvgSVGAttributes<SVGSVGElement> {
  size?: number | string
}

function Icon(props: IconProps & { children: JSX.Element }) {
  const [local, native] = splitProps(props, ['children', 'size', 'class'])
  return (
    <svg
      {...native}
      aria-hidden="true"
      class={local.class}
      height={local.size ?? 16}
      viewBox="0 0 256 256"
      width={local.size ?? 16}
      xmlns="http://www.w3.org/2000/svg"
    >
      {local.children}
    </svg>
  )
}

// Geometry mirrors github.com/iota-uz/icons/phosphor Check (regular variant),
// which templ primitives render; templ-parity VR compares them pixel-for-pixel.
export function CheckIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <polyline points="40 144 96 200 224 72" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    </Icon>
  )
}

export function MinusIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <line x1="40" y1="128" x2="216" y2="128" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    </Icon>
  )
}

export function ArrowsDownUpIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <polyline points="112 176 80 208 48 176" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
      <line x1="80" y1="48" x2="80" y2="208" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
      <polyline points="144 80 176 48 208 80" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
      <line x1="176" y1="208" x2="176" y2="48" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    </Icon>
  )
}

export function CaretDownIcon(props: IconProps) {
  const [local, native] = splitProps(props, ['size', 'class'])
  return (
    <svg {...native} aria-hidden="true" class={local.class} height={local.size ?? 16} viewBox="0 0 16 16" width={local.size ?? 16} xmlns="http://www.w3.org/2000/svg">
      <polyline points="3 6 8 10 13 6" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1" />
    </svg>
  )
}

export function EyeIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M128 56C48 56 16 128 16 128s32 72 112 72 112-72 112-72-32-72-112-72Z" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
      <circle cx="128" cy="128" r="32" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    </Icon>
  )
}

export function EyeSlashIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M52.4 36.5 219.5 203.6M167.8 172.8A68 68 0 0 1 128 184c-80 0-112-56-112-56a134.8 134.8 0 0 1 39.6-41.4M104.5 73.7A75.6 75.6 0 0 1 128 72c80 0 112 56 112 56a132.6 132.6 0 0 1-18.7 25.4M148.7 148.7a29.3 29.3 0 0 1-41.4-41.4" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" />
    </Icon>
  )
}

const stroke = { fill: 'none', stroke: 'currentColor', 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'stroke-width': '16' } as const

// Regular-variant geometry of github.com/iota-uz/icons/phosphor, which the templ
// Metrics band renders.
export function CalendarBlankIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="40" y="40" width="176" height="176" rx="8" {...stroke} />
      <line x1="176" y1="24" x2="176" y2="56" {...stroke} />
      <line x1="80" y1="24" x2="80" y2="56" {...stroke} />
      <line x1="40" y1="88" x2="216" y2="88" {...stroke} />
    </Icon>
  )
}

export function FunnelIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M34.1,61.38A8,8,0,0,1,40,48H216a8,8,0,0,1,5.92,13.38L152,136v58.65a8,8,0,0,1-3.56,6.66l-32,21.33A8,8,0,0,1,104,216V136Z" {...stroke} />
    </Icon>
  )
}

export function InfoIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="128" cy="128" r="96" {...stroke} />
      <path d="M120,120a8,8,0,0,1,8,8v40a8,8,0,0,0,8,8" {...stroke} />
      <circle cx="124" cy="84" r="12" fill="currentColor" />
    </Icon>
  )
}

export function ArrowDownLeftIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <line x1="192" y1="64" x2="64" y2="192" {...stroke} />
      <polyline points="168 192 64 192 64 88" {...stroke} />
    </Icon>
  )
}

export function ArrowUpRightIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <line x1="64" y1="192" x2="192" y2="64" {...stroke} />
      <polyline points="88 64 192 64 192 168" {...stroke} />
    </Icon>
  )
}

export function ScalesIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <line x1="128" y1="40" x2="128" y2="216" {...stroke} />
      <line x1="104" y1="216" x2="152" y2="216" {...stroke} />
      <line x1="56" y1="88" x2="200" y2="56" {...stroke} />
      <path d="M24,168c0,17.67,20,24,32,24s32-6.33,32-24L56,88Z" {...stroke} />
      <path d="M168,136c0,17.67,20,24,32,24s32-6.33,32-24L200,56Z" {...stroke} />
    </Icon>
  )
}

// Geometry of the icons the templ register and export window render.
export function GearIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="128" cy="128" r="40" {...stroke} />
      <path d="M41.43,178.09A99.14,99.14,0,0,1,31.36,153.8l16.78-21a81.59,81.59,0,0,1,0-9.64l-16.77-21a99.43,99.43,0,0,1,10.05-24.3l26.71-3a81,81,0,0,1,6.81-6.81l3-26.7A99.14,99.14,0,0,1,102.2,31.36l21,16.78a81.59,81.59,0,0,1,9.64,0l21-16.77a99.43,99.43,0,0,1,24.3,10.05l3,26.71a81,81,0,0,1,6.81,6.81l26.7,3a99.14,99.14,0,0,1,10.07,24.29l-16.78,21a81.59,81.59,0,0,1,0,9.64l16.77,21a99.43,99.43,0,0,1-10,24.3l-26.71,3a81,81,0,0,1-6.81,6.81l-3,26.7a99.14,99.14,0,0,1-24.29,10.07l-21-16.78a81.59,81.59,0,0,1-9.64,0l-21,16.77a99.43,99.43,0,0,1-24.3-10l-3-26.71a81,81,0,0,1-6.81-6.81Z" {...stroke} />
    </Icon>
  )
}

export function MagnifyingGlassIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="112" cy="112" r="80" {...stroke} />
      <line x1="168.57" y1="168.57" x2="224" y2="224" {...stroke} />
    </Icon>
  )
}

export function PlusIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <line x1="40" y1="128" x2="216" y2="128" {...stroke} />
      <line x1="128" y1="40" x2="128" y2="216" {...stroke} />
    </Icon>
  )
}

export function DownloadSimpleIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <line x1="128" y1="144" x2="128" y2="32" {...stroke} />
      <polyline points="216 144 216 208 40 208 40 144" {...stroke} />
      <polyline points="168 104 128 144 88 104" {...stroke} />
    </Icon>
  )
}

export function DotsThreeVerticalIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="128" cy="128" r="12" fill="currentColor" />
      <circle cx="128" cy="60" r="12" fill="currentColor" />
      <circle cx="128" cy="196" r="12" fill="currentColor" />
    </Icon>
  )
}

export function ClockCounterClockwiseIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <polyline points="128 80 128 128 168 152" {...stroke} />
      <polyline points="72 104 32 104 32 64" {...stroke} />
      <path d="M67.6,192A88,88,0,1,0,65.77,65.77C54,77.69,44.28,88.93,32,104" {...stroke} />
    </Icon>
  )
}

export function CheckCircleIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <polyline points="88 136 112 160 168 104" {...stroke} />
      <circle cx="128" cy="128" r="96" {...stroke} />
    </Icon>
  )
}

export function WarningCircleIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="128" cy="128" r="96" fill="none" stroke="currentColor" stroke-miterlimit="10" stroke-width="16" />
      <line x1="128" y1="136" x2="128" y2="80" {...stroke} />
      <circle cx="128" cy="172" r="12" fill="currentColor" />
    </Icon>
  )
}

export function XIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <line x1="200" y1="56" x2="56" y2="200" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" fill="currentColor" />
      <line x1="200" y1="200" x2="56" y2="56" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="16" fill="currentColor" />
    </Icon>
  )
}

export function FileXlsIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <polyline points="148 208 120 208 120 152" {...stroke} />
      <path d="M48,112V40a8,8,0,0,1,8-8h96l56,56v24" {...stroke} />
      <polyline points="152 32 152 88 208 88" {...stroke} />
      <line x1="48" y1="152" x2="88" y2="208" {...stroke} />
      <line x1="88" y1="152" x2="48" y2="208" {...stroke} />
      <path d="M203.9,153.6s-29.43-7.78-31.8,11,38.43,10.12,35.78,30.72c-2.47,19.16-31.78,11-31.78,11" {...stroke} />
    </Icon>
  )
}

export function FileCsvIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M80,200.87A22.12,22.12,0,0,1,64,208c-13.26,0-24-12.54-24-28s10.74-28,24-28a22.12,22.12,0,0,1,16,7.13" {...stroke} />
      <path d="M139.9,153.6s-29.43-7.78-31.8,11,38.43,10.12,35.78,30.72c-2.47,19.16-31.78,11-31.78,11" {...stroke} />
      <path d="M48,112V40a8,8,0,0,1,8-8h96l56,56v24" {...stroke} />
      <polyline points="152 32 152 88 208 88" {...stroke} />
      <polyline points="168 152 188 208 208 152" {...stroke} />
    </Icon>
  )
}

export function FileDocIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M36,152v56H52a28,28,0,0,0,0-56Z" {...stroke} />
      <path d="M216,200.87A22.12,22.12,0,0,1,200,208c-13.26,0-24-12.54-24-28s10.74-28,24-28a22.12,22.12,0,0,1,16,7.13" {...stroke} />
      <path d="M48,112V40a8,8,0,0,1,8-8h96l56,56v24" {...stroke} />
      <polyline points="152 32 152 88 208 88" {...stroke} />
      <ellipse cx="128" cy="180" rx="24" ry="28" {...stroke} />
    </Icon>
  )
}

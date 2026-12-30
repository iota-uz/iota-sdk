import { createRoot, createSignal } from 'solid-js'

/**
 * How a formula is typeset: with its symbols (`N_appr / N_dec`) or with the
 * values this calculation substituted for them (`58 / 61`).
 */
export type FormulaMode = 'symbols' | 'values'

const storageKey = 'lens.formula.mode'

function storedMode(): FormulaMode {
  try {
    return globalThis.localStorage?.getItem(storageKey) === 'values' ? 'values' : 'symbols'
  } catch {
    return 'symbols'
  }
}

/**
 * One choice for every ƒ on the page, remembered per viewer. A reader who
 * checks the arithmetic of one figure checks the next one the same way; making
 * them flip each popover separately would turn a preference into a chore.
 */
const [mode, setModeSignal] = createRoot(() => createSignal<FormulaMode>(storedMode()))

export const formulaMode = mode

export function setFormulaMode(next: FormulaMode): void {
  setModeSignal(next)
  try {
    globalThis.localStorage?.setItem(storageKey, next)
  } catch {
    // Storage may be unavailable (private mode, sandboxed frame); the choice
    // still holds for this page.
  }
}

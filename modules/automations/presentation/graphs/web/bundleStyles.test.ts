import { readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const dist = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../dist')
const manifest = JSON.parse(readFileSync(path.join(dist, 'bundle.json'), 'utf8')) as { styles: string[] }
const css = manifest.styles.map((file) => readFileSync(path.join(dist, file), 'utf8')).join('\n')

// The bundle runs on a host stylesheet it does not build: a host that predates the --clr-toast-*
// tokens (erp.eai.uz) left the toasts transparent with a currentColor border. Every toast colour
// therefore falls back to a general token and a literal.
describe('the embedded bundle stylesheet', () => {
  it('declares the toast surface, border and text colours', () => {
    for (const utility of ['.bg-toast{', '.border-toast{', '.text-toast{', '.text-toast-success{', '.text-toast-error{', '.text-toast-warning{', '.text-toast-info{']) {
      expect(css).toContain(utility)
    }
  })

  it('never reads a toast token without a fallback', () => {
    expect(css.match(/var\(--clr-toast-[\w-]+\)/g) ?? []).toEqual([])
    expect(css).toContain('.bg-toast{background-color:oklch(var(--clr-toast-surface,var(--clr-surface-300,')
  })
})

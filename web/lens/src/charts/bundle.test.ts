import { readFile } from 'node:fs/promises'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

interface ManifestEntry {
  file: string
  imports?: string[]
  dynamicImports?: string[]
}

describe('chart bundle boundary', () => {
  it('keeps ECharts out of the core entry bundle', async () => {
    const distPath = path.resolve(import.meta.dirname, '../../../../pkg/lens/render/solid/dist')
    const manifestPath = path.join(distPath, '.vite/manifest.json')
    const manifest = JSON.parse(await readFile(manifestPath, 'utf8')) as Record<string, ManifestEntry>
    const entry = manifest['index.html']

    expect(entry).toBeDefined()

    const staticGraph = new Set<string>()
    const visit = (key: string) => {
      if (staticGraph.has(key)) return
      staticGraph.add(key)
      for (const imported of manifest[key]?.imports ?? []) visit(imported)
    }
    visit('index.html')

    expect([...staticGraph].some((key) => key.includes('echarts'))).toBe(false)

    const dynamicGraph = new Set<string>()
    const visitDynamic = (key: string) => {
      if (dynamicGraph.has(key) || staticGraph.has(key)) return
      dynamicGraph.add(key)
      for (const imported of manifest[key]?.imports ?? []) visitDynamic(imported)
      for (const imported of manifest[key]?.dynamicImports ?? []) visitDynamic(imported)
    }
    for (const key of staticGraph) {
      for (const imported of manifest[key]?.dynamicImports ?? []) visitDynamic(imported)
    }
    const echartsEntries = Object.keys(manifest).filter((key) => key.includes('echarts'))

    expect(echartsEntries.every((key) => dynamicGraph.has(key))).toBe(true)

    // KaTeX is reached only through the shared math module's dynamic import.
    const katexEntries = Object.keys(manifest).filter((key) => /katex/i.test(key) && !key.endsWith('.css') && !/\.(woff2?|ttf)$/.test(key))
    expect(katexEntries.length).toBeGreaterThan(0)
    expect([...staticGraph].some((key) => /katex/i.test(key))).toBe(false)
    expect(katexEntries.every((key) => dynamicGraph.has(key))).toBe(true)
    const optionalInstallers = echartsEntries.filter((key) => key.endsWith('/install.js'))
    expect(optionalInstallers).toHaveLength(4)
    expect(new Set(optionalInstallers.map((key) => manifest[key]!.file)).size).toBe(4)

    const staticChunks = await Promise.all(
      [...staticGraph].map((key) => readFile(path.join(distPath, manifest[key]!.file), 'utf8')),
    )
    const echartsRuntimeMarker = 'zrender'

    expect(staticChunks.join('\n')).not.toContain(echartsRuntimeMarker)
    // Budget raised from 350k for the metric panel kinds (flow/hierarchy/
    // relationship + quality chips), from 400k for the tooltip-dismissal
    // listeners, the waterfall axis search, and the document retry/slow-load
    // states, and from 410k for the info tips and the panel-scoped series
    // order that pins a series' colour across a legend toggle: the core entry
    // measured 410,462 bytes after those intentional additions, and 422,622
    // once the nine facet dropdowns collapsed into one filter menu (a rail, a
    // staged multi-dimension apply, and the chip row), and 432,039 after stat
    // drawers joined the bounded idle child-prefetch queue, and 435,754 after
    // drawers moved onto the standard client-host portal lifecycle, and 437,517
    // after the period picker's expanded calendar, the cascade's honest
    // unknown-value gaps, and failure copy that names what broke, and 438,274
    // after filters gained tab-local placement, and 439,014 after the React
    // and Solid runtimes began sharing the standard portal host, and 440,995
    // once the ƒ popover took over the ⓘ note, the unabbreviated operands, the
    // availability reasons and the click hint (#1284), and 461,733 once the
    // drill card stated the figure's provenance and ratio parts, links into
    // host pages carried the return context and an expired snapshot offered
    // recalculation (#1061; the save form itself loads lazily), and 476,664
    // once the built-in ru and uz catalogues translated the report composition
    // and shared-report editors (#1060), and 482,422 once table columns
    // carried a per-row ƒ, a secondary icon link and pinned summary rows, and
    // 494,355 once the period picker gained typed-date masking, paste, step and
    // shortcut handling and the ƒ panel its Formula/Values switch (#1597). The
    // cap still
    // catches accidental bloat — it is a tripwire for a chart library wandering
    // into the core entry, not a per-byte budget.
    expect(staticChunks.reduce((size, chunk) => size + Buffer.byteLength(chunk), 0)).toBeLessThan(500_000)
  })
})

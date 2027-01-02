// @vitest-environment node
import { init } from 'echarts'
import { describe, expect, it } from 'vitest'
import { formatAxis } from '../../runtime/format'
import type { ChartInput } from '../adapter'
import { overlayId } from '../overlays'
import { buildChartOption } from './options'
import type { EChartsTheme } from './theme'

const theme: EChartsTheme = {
  card: '#fff', text: '#334155', mutedText: '#64748b', border: '#e2e8f0', divider: '#f1f5f9',
  faintText: '#94a3b8', warn: '#d97706', warnSoft: '#fffbeb', accent: '#2563eb', trend: '#7c3aed',
  selectedBorder: '#0f172a', fontFamily: 'sans-serif', colors: ['#2563eb'], seriesColor: () => undefined,
  popoverShadow: '', quietOpacity: 0.38, cardRadius: 8, type: { xs: 10, sm: 11, base: 12, md: 14 },
}

const count = { kind: 'number', minorUnits: false, precision: 0 } as const

function countInput(kind: ChartInput['kind']): ChartInput {
  const format = (_field: string, value: unknown) => formatAxis(value, count, 'ru')
  return {
    kind,
    frame: {
      columns: [{ name: 'category', type: 'string' }, { name: 'value', type: 'number' }],
      rows: [['Jan', 0], ['Feb', 1]],
    },
    encoding: { category: 'category', value: 'value' },
    fieldFormats: { value: count },
    format,
    theme: { palette: {}, series: {} },
  }
}

describe('integer value axes', () => {
  it.each(['line', 'hbar'] as const)('renders only 0 and 1 for a %s count series with a maximum of 1', (kind) => {
    const request = countInput(kind)
    const options = buildChartOption(request, theme)
    expect(kind === 'hbar' ? options.xAxis : options.yAxis).toMatchObject({ minInterval: 1 })

    const chart = init(null, undefined, { renderer: 'svg', ssr: true, width: 600, height: 360 })
    try {
      chart.setOption({ ...options, animation: false })
      const labels = Array.from(chart.renderToSVGString().matchAll(/<text[^>]*>([\d,]+)<\/text>/g), ([, label]) => label)
      expect(labels.sort()).toEqual(['0', '1'])
    } finally {
      chart.dispose()
    }
  })

  it('keeps fractional intervals when a visible comparison series has a different precision', () => {
    const request = countInput('line')
    request.encoding.previous = 'previous'
    request.frame.columns.push({ name: 'previous', type: 'number' })
    request.frame.rows.forEach((row) => row.push(0.5))
    request.fieldFormats = { value: count, previous: { ...count, precision: 1 } }

    expect(buildChartOption(request, theme).yAxis).toHaveProperty('minInterval', undefined)
    request.hiddenOverlays = new Set([overlayId.comparison])
    expect(buildChartOption(request, theme).yAxis).toHaveProperty('minInterval', 1)
  })
})

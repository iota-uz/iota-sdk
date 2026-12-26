import type { EChartsOption } from 'echarts'
import { describe, expect, it, vi } from 'vitest'
import type { ChartInput } from '../adapter'
import { fallbackMarkKey } from '../keys'
import {
  buildChartOption, categoryLabelLimit, categoryLabelWidth, categoryTickBudget, categoryTickInterval, donutSliceLabel, middleEllipsis,
  niceLogMaximum, rawPercentPrecision, slicePercentLabel, slightBound,
} from './options'
import type { EChartsTheme } from './theme'

const theme: EChartsTheme = {
  card: '#fff',
  text: '#334155',
  mutedText: '#64748b',
  border: '#e2e8f0',
  divider: '#f1f5f9',
  faintText: '#94a3b8',
  warn: '#d97706',
  warnSoft: '#fffbeb',
  accent: '#2563eb',
  trend: '#7c3aed',
  selectedBorder: '#0f172a',
  fontFamily: 'Inter',
  colors: ['#2563eb', '#059669'],
  popoverShadow: '0 1px 2px rgba(0,0,0,0.1)', quietOpacity: 0.38, cardRadius: 8, type: { xs: 10, sm: 11, base: 12, md: 14 },
  seriesColor: (name) => name === 'Revenue' ? '#059669' : undefined,
}

function input(kind: ChartInput['kind']): ChartInput {
  return {
    kind,
    frame: {
      columns: [
        { name: 'id', type: 'string' },
        { name: 'category', type: 'string' },
        { name: 'series', type: 'string' },
        { name: 'value', type: 'number' },
      ],
      rows: [
        ['jan-revenue', 'Jan', 'Revenue', 1200],
        ['jan-cost', 'Jan', 'Cost', 700],
        ['feb-revenue', 'Feb', 'Revenue', 1500],
        ['feb-cost', 'Feb', 'Cost', 800],
      ],
    },
    encoding: { id: 'id', label: 'category', category: 'category', series: 'series', value: 'value' },
    format: (_field, value) => `$${String(value)}`,
    theme: { palette: { success: '#059669' }, series: { Revenue: 'success' } },
    selectedKey: 'feb-revenue',
  }
}

interface TestDataItem {
  name?: string
  nodeKey?: string
  itemStyle?: { borderColor?: string; borderWidth?: number; color?: string; opacity?: number }
  value?: unknown
  ringKey?: string
  categoryKey?: string
  share?: number
  remainder?: boolean
  symbol?: string
  label?: unknown
}

interface TestSeries {
  id?: string
  percentPrecision?: number
  minAngle?: number
  label?: {
    show?: boolean
    position?: string
    formatter?: (params: { percent?: number; name?: string; value?: unknown; data?: { share?: number } }) => string
  }
  labelLayout?: { hideOverlap?: boolean }
  type?: string
  name?: string
  stack?: string
  silent?: boolean
  tooltip?: { show?: boolean }
  lineStyle?: { type?: string | number[]; width?: number; color?: string }
  endLabel?: { formatter?: string }
  areaStyle?: unknown
  radius?: string[]
  emphasis?: { focus?: string; blurScope?: string; disabled?: boolean }
  blur?: { itemStyle?: { opacity?: number }; label?: { opacity?: number }; labelLine?: { lineStyle?: { opacity?: number } } }
  itemStyle?: { color?: string }
  data?: Array<TestDataItem | null>
  markLine?: {
    data?: Array<{
      name?: string
      xAxis?: unknown
      yAxis?: number
      lineStyle?: { type?: string; color?: string; width?: number }
      label?: { formatter?: string; position?: string; backgroundColor?: string }
    }>
  }
  markArea?: {
    data?: Array<Array<{ xAxis?: unknown; itemStyle?: { color?: string; opacity?: number } }>>
  }
}

interface TestAxis {
  type?: string
  logBase?: number
  max?: number
  min?: number
  show?: boolean
  data?: string[]
  axisLabel?: { formatter?: (value: unknown) => string }
  triggerEvent?: boolean
}

interface TestTooltip {
  formatter?: (params: unknown) => string
  renderMode?: string
  valueFormatter?: (value: unknown) => string
}

interface TestGraphic {
  children?: Array<{ style?: { text?: string } }>
}

function testOption(option: EChartsOption) {
  return option as unknown as {
    animation: boolean
    series: TestSeries[]
    tooltip: TestTooltip
    xAxis: TestAxis
    yAxis: TestAxis
    grid?: { left?: number; right?: number; bottom?: number; containLabel?: boolean }
    media?: Array<{ query?: { maxWidth?: number }, option?: { series?: TestSeries[] } }>
    graphic?: TestGraphic[]
    dataZoom?: Array<{ type?: string }>
  }
}

function logarithmicInput(kind: 'bar' | 'hbar'): ChartInput {
  const chartInput = input(kind)
  chartInput.frame.rows = [
    ['tiny', 'Tiny', 'Revenue', 2],
    ['middle', 'Middle', 'Revenue', 50],
    ['large', 'Large', 'Revenue', 1200],
  ]
  chartInput.valueAxis = { scale: 'logarithmic', logBase: 10 }
  chartInput.presentation = { valueSpreadThreshold: 100 }
  return chartInput
}

describe('slice percentages', () => {
  it('rounds the true share once, not the share ECharts already rounded', () => {
    // «Распределение риска»: 104 119 330 137 of 118 795 253 476 is 87.6459…%,
    // which reads 87.6. Rounded to ECharts' default two decimals first (87.65)
    // it reads 87.7, exposing the double rounding this helper prevents.
    const share = (100 * 104_119_330_137) / (104_119_330_137 + 14_675_923_339)
    expect(slicePercentLabel(share)).toBe('87.6%')
    expect(slicePercentLabel(100 - share)).toBe('12.4%')
    expect(slicePercentLabel(Number(share.toFixed(2)))).toBe('87.7%')
  })

  it.each([
    [12.351, '12.4%'],
    [12.349, '12.3%'],
    [87.6459, '87.6%'],
    [87.66, '87.7%'],
    // A literal x.x5 resolves by the binary value it actually holds — 12.35 is
    // stored as 12.3499…, so one decimal reads 12.3. The server's %.1f agrees.
    [12.35, '12.3%'],
    [0.4999, ''],
    [3.99, ''],
    [4, '4.0%'],
    [undefined, ''],
  ])('formats %s as %s', (percent, expected) => {
    expect(slicePercentLabel(percent)).toBe(expected)
  })

  it('renders explicit partition rings with stable composite mark identity', () => {
    const chartInput = input('radial')
    chartInput.frame = {
      columns: chartInput.frame.columns,
      rows: [
        ['north', 'North', 'actual', 60],
        ['south', 'South', 'actual', 40],
        ['north', 'North', 'plan', 55],
        ['south', 'South', 'plan', 45],
      ],
    }
    chartInput.radial = {
      mode: 'partition',
      rings: [
        { key: 'plan', label: 'Plan', order: 2, total: 100 },
        { key: 'actual', label: 'Actual', order: 1, total: 100 },
      ],
    }
    chartInput.frame.total = 100
    chartInput.tooltipTotalLabel = 'Итого'

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series.map((series) => series.id)).toEqual(['actual', 'plan'])
    // Equal bands around a hub that stays clear — the hub is where the total
    // badge sits, and a ring thicker than the hole reads as a filled disc.
    expect(chart.series.map((series) => series.radius)).toEqual([
      ['66.5%', '90%'],
      ['40%', '63.5%'],
    ])
    expect(chart.series[1]?.data?.[0]).toMatchObject({
      name: 'North',
      value: 55,
      nodeKey: 'radial:["plan","north"]',
      ringKey: 'plan',
      categoryKey: 'north',
    })
    expect(chart.series[0]?.data?.[0]?.itemStyle?.color).toBe(chart.series[1]?.data?.[0]?.itemStyle?.color)
    expect(chart.graphic?.[0]?.children?.[0]?.style?.text).toBe('Итого')
    expect(chart.graphic?.[0]?.children?.[1]?.style?.text).toBe('$100')
  })

  it('does not invent a total for partition rings without an authoritative frame total', () => {
    const chartInput = input('radial')
    chartInput.radial = {
      mode: 'partition',
      rings: [
        { key: 'Revenue', label: 'Revenue', order: 0, total: 2700 },
        { key: 'Cost', label: 'Cost', order: 1, total: 1500 },
      ],
    }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.graphic).toBeUndefined()
  })

  it('never draws a sub-percent ring slice as an unclickable hairline', () => {
    // «Накопленная премия»: 99.1% collected against 0.9% still owed. The owed
    // share is the reason the ring exists, and inside the arc it has nowhere
    // to print and nothing to click.
    const chartInput = input('radial')
    chartInput.presentation = { sliceLabels: 'percent' }
    chartInput.frame = {
      columns: chartInput.frame.columns,
      rows: [
        ['collected', 'Собрано', 'payment', 99.1],
        ['receivable', 'Дебиторка', 'payment', 0.9],
      ],
    }
    chartInput.radial = { mode: 'partition', rings: [{ key: 'payment', label: 'Оплата', order: 1, total: 100 }] }

    const chart = testOption(buildChartOption(chartInput, theme))
    const [, thin] = (chart.series[0]?.data ?? []) as TestDataItem[]

    // Without a floor the 0.9% arc is a sub-pixel line — invisible, and
    // unclickable as a drill target. The widening is bounded well below the 4%
    // floor where slices start carrying their own labels, and the true share
    // still travels on the data item for the legend and the tooltip to print.
    expect(chart.series[0]?.minAngle).toBeGreaterThan(0)
    expect(chart.series[0]?.minAngle).toBeLessThanOrEqual(2)
    expect(thin?.share).toBeCloseTo(0.9, 5)
  })

  it('uses one preferred partition ring below 220px', () => {
    const chartInput = input('radial')
    chartInput.radial = {
      mode: 'partition',
      rings: [
        { key: 'Revenue', label: 'Revenue', order: 1, total: 2700 },
        { key: 'Cost', label: 'Cost', order: 2, total: 1500 },
      ],
    }

    const chart = testOption(buildChartOption(chartInput, theme))
    const responsive = chart.media?.[0]

    expect(responsive?.query?.maxWidth).toBe(220)
    expect(responsive?.option?.series?.[0]?.data).toHaveLength(2)
    expect(responsive?.option?.series?.[1]?.data).toEqual([])
  })

  it('renders progress arcs against an explicit maximum without assuming 100', () => {
    const chartInput = input('radial')
    chartInput.frame = {
      columns: chartInput.frame.columns,
      rows: [
        ['revenue', 'Revenue', '', 1200],
        ['cost', 'Cost', '', 700],
      ],
    }
    chartInput.radial = { mode: 'progress', max: 2000 }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series).toHaveLength(2)
    expect(chart.series[0]?.data?.[0]).toMatchObject({ nodeKey: 'revenue', value: 1200 })
    expect(chart.series[0]?.data?.[1]).toMatchObject({ remainder: true, value: 800 })
    expect(chart.series[1]?.data?.[1]).toMatchObject({ remainder: true, value: 1300 })
  })

  it('asks ECharts for an unrounded share', () => {
    const chart = testOption(buildChartOption(
      { ...input('pie'), presentation: { sliceLabels: 'percent' } },
      theme,
    ))

    expect(chart.series[0]?.percentPrecision).toBe(rawPercentPrecision)
    expect(chart.series[0]?.label?.formatter?.({ percent: 87.6459 })).toBe('87.6%')
  })

  it('measures slice shares against the frame total, not the rows', () => {
    const source = input('pie')
    const chart = testOption(buildChartOption(
      // Rows sum to 4200; the producer says the whole is 8400, because half of
      // it was collapsed into a bucket that is not in this frame.
      { ...source, frame: { ...source.frame, total: 8400 }, presentation: { sliceLabels: 'percent' } },
      theme,
    ))

    expect(chart.series[0]?.data?.[0]).toMatchObject({ share: 14.3 })
  })

  it('prefers our share over the share ECharts computed', () => {
    const chart = testOption(buildChartOption(
      { ...input('pie'), presentation: { sliceLabels: 'percent' } },
      theme,
    ))

    expect(chart.series[0]?.label?.formatter?.({ percent: 87.6459, data: { share: 12.5 } })).toBe('12.5%')
  })

  it('renders real-shaped expense amounts as shares of their truthful money total', () => {
    const total = 45_561_778_243.57
    const chartInput: ChartInput = {
      ...input('donut'),
      frame: {
        columns: [
          { name: 'ring_id', type: 'string' },
          { name: 'category_id', type: 'string' },
          { name: 'category', type: 'string' },
          { name: 'amount', type: 'number' },
        ],
        rows: [
          ['components', 'acquisition_cost', 'Acquisition', 1_068_717_254.18],
          ['components', 'operating_expenses', 'Operating', 29_812_997_444.63],
          ['components', 'reinsurance_cost', 'Reinsurance', 14_680_063_544.76],
        ],
        total,
      },
      encoding: { id: 'category_id', label: 'category', value: 'amount' },
      format: (_field, value) => `${(Number(value) / 1_000_000_000).toFixed(2)} млрд UZS`,
      presentation: { sliceLabels: 'percent' },
    }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series[0]?.data).toEqual(expect.arrayContaining([
      expect.objectContaining({ nodeKey: 'acquisition_cost', value: 1_068_717_254.18, share: 2.4 }),
      expect.objectContaining({ nodeKey: 'operating_expenses', value: 29_812_997_444.63, share: 65.4 }),
      expect.objectContaining({ nodeKey: 'reinsurance_cost', value: 14_680_063_544.76, share: 32.2 }),
    ]))
    expect(chart.series[0]?.label?.formatter?.({ data: { share: 65.4 } })).toBe('65.4%')
    expect(chart.graphic?.[0]?.children?.[1]?.style?.text).toBe('45.56 млрд UZS')
  })

  it('writes the category on the slice when asked, and only when it fits', () => {
    const chart = testOption(buildChartOption(
      { ...input('pie'), presentation: { sliceLabels: 'label' } },
      theme,
    ))
    const formatter = chart.series[0]?.label?.formatter

    expect(formatter?.({ name: '2024', data: { share: 28.6 } })).toBe('2024')
    // Too narrow an arc to hold any label at all.
    expect(formatter?.({ name: '2024', data: { share: 1.2 } })).toBe('')
  })

  it('measures the label against the chord it has to fit, not its character count', () => {
    const chartInput = { ...input('pie'), presentation: { sliceLabels: 'label' as const }, viewportWidth: 400 }
    const formatter = testOption(buildChartOption(chartInput, theme)).series[0]?.label?.formatter
    const product = 'Обязательное страхование гражданской ответственности'

    // Wide enough for a year, nowhere near enough for a product name — and the
    // difference is decided by the measured width at the ring's own radius.
    expect(formatter?.({ name: '2024', data: { share: 28.6 } })).toBe('2024')
    expect(formatter?.({ name: product, data: { share: 5 } })).toBe('')
  })

  it('keeps a label it could not measure rather than dropping data on a guess', () => {
    const chartInput = { ...input('pie'), presentation: { sliceLabels: 'label' as const } }
    const formatter = testOption(buildChartOption(chartInput, theme)).series[0]?.label?.formatter

    expect(formatter?.({ name: 'Обязательное страхование', data: { share: 28.6 } })).toBe('Обязательное страхование')
  })

  it('picks readable ink for the slice label from the slice fill', () => {
    const chart = testOption(buildChartOption(
      // `seriesColor` gives Revenue a dark green and Cost nothing, so the two
      // rows exercise both branches.
      { ...input('pie'), presentation: { sliceLabels: 'percent' } },
      theme,
    ))

    expect(chart.series[0]?.data?.[0]).toMatchObject({ label: { color: '#ffffff' } })
  })

  it('marks which slices expand and which are leaves', () => {
    const chart = testOption(buildChartOption(
      { ...input('pie'), expandable: (key: string) => key === 'jan-revenue' },
      theme,
    ))

    expect(chart.series[0]?.data?.[0]).toMatchObject({ cursor: 'pointer' })
    expect(chart.series[0]?.data?.[1]).toMatchObject({ cursor: 'default' })
  })

  it('measures each ring against its own declared total', () => {
    const source = input('radial')
    const chart = testOption(buildChartOption(
      {
        ...source,
        radial: {
          mode: 'partition',
          rings: [
            { key: 'Revenue', label: 'Revenue', order: 0, total: 5400 },
            { key: 'Cost', label: 'Cost', order: 1, total: 1500 },
          ],
        },
        presentation: { sliceLabels: 'percent' },
      },
      theme,
    ))

    // 1200 of a 5400 ring, not of the 2700 the two revenue rows sum to.
    expect(chart.series[0]?.data?.[0]).toMatchObject({ share: 22.2 })
    expect(chart.series[1]?.data?.[0]).toMatchObject({ share: 46.7 })
  })
})

describe('buildChartOption', () => {
  it('disables animation in visual regression mode', () => {
    document.documentElement.dataset.lensVr = 'true'
    const chart = testOption(buildChartOption(input('bar'), theme))
    delete document.documentElement.dataset.lensVr

    expect(chart.animation).toBe(false)
  })

  // Callouts buy their room from the ring once, instead of being truncated to
  // whatever the ring left them.
  it.each([
    ['pie', ['0%', '64%']],
    ['donut', ['40%', '64%']],
  ] as const)('maps %s labels, values, stable keys, and radius', (kind, radius) => {
    const chart = testOption(buildChartOption(input(kind), theme))
    const series = chart.series[0]

    expect(series?.type).toBe('pie')
    expect(series?.radius).toEqual(radius)
    expect(series?.data?.[0]).toMatchObject({ name: 'Jan', value: 1200, nodeKey: 'jan-revenue' })
    // Selection outlines the chosen mark; the rest keep their colour, so a
    // pick never reads as the chart having changed.
    expect(series?.data?.[2]).toMatchObject({ nodeKey: 'feb-revenue', itemStyle: { borderWidth: 3 } })
    expect(series?.data?.[0]?.itemStyle?.opacity).toBeUndefined()
    expect(series?.data?.[0]).toMatchObject({ itemStyle: { borderWidth: 0 } })
  })

  it('gives every id-less multi-series mark a stable selectable key', () => {
    const chartInput = input('bar')
    chartInput.encoding = { category: 'category', series: 'series', value: 'value' }
    chartInput.selectedKey = undefined

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series[0]?.data?.[0]).toMatchObject({
      nodeKey: fallbackMarkKey('Jan', 'Revenue'),
      itemStyle: { borderWidth: 0 },
    })
    expect(chart.series[1]?.data?.[0]).toMatchObject({ nodeKey: fallbackMarkKey('Jan', 'Cost') })
    expect(chart.series[0]?.data?.[0]?.nodeKey).not.toBe(chart.series[1]?.data?.[0]?.nodeKey)
    expect(chart.series[0]?.data?.[0]?.itemStyle?.borderColor).toBeUndefined()
  })

  it.each([
    ['bar', 'category', 'value'],
    ['hbar', 'value', 'category'],
  ] as const)('maps %s categories and grouped series to the correct axes', (kind, xType, yType) => {
    const chart = testOption(buildChartOption(input(kind), theme))

    expect(chart.xAxis.type).toBe(xType)
    expect(chart.yAxis.type).toBe(yType)
    expect(chart.series.every((series) => series.type === 'bar')).toBe(true)
    expect(chart.series.map((series) => series.name)).toEqual(['Revenue', 'Cost'])
    expect(chart.series[0]?.data?.[1]).toMatchObject({ value: 1500, nodeKey: 'feb-revenue' })
  })

  it('uses the requested logarithmic value axis and base', () => {
    const chart = testOption(buildChartOption(logarithmicInput('hbar'), theme))

    expect(chart.xAxis.type).toBe('log')
    expect(chart.xAxis.logBase).toBe(10)
    expect(chart.xAxis.max).toBe(1200)
    expect(chart.yAxis.type).toBe('category')
    expect(chart.series[0]?.label).toBeUndefined()
    expect(chart.series[0]?.labelLayout).toBeUndefined()
  })

  it('keeps both ends of long horizontal category labels recoverable', () => {
    expect(middleEllipsis('Группа с очень длинным уточняющим названием для отчёта', 24)).toMatch(/^Группа с оче….*отчёта$/)
    expect(niceLogMaximum(1700)).toBe(1800)
  })

  it('does not interpret the ECharts category index as an ellipsis width', () => {
    const chart = testOption(buildChartOption(input('hbar'), theme))
    const formatter = chart.yAxis.axisLabel?.formatter
    const echartsFormatter = formatter as ((value: string, index: number) => string) | undefined
    expect(echartsFormatter?.('Apr', 0)).toBe('Apr')
    expect(echartsFormatter?.('Mar', 1)).toBe('Mar')
  })

  it('suppresses a fabricated value axis when every value is zero', () => {
    const chartInput = input('bar')
    chartInput.frame.rows = chartInput.frame.rows.map((row) => [...row.slice(0, 3), 0])
    const chart = testOption(buildChartOption(chartInput, theme))
    expect(chart.yAxis.show).toBe(false)
  })

  it('collapses a degenerate map domain to one swatch and value', () => {
    const chartInput = input('map')
    chartInput.frame.rows = [['north', 'North', 'Revenue', 42]]
    chartInput.map = {
      name: 'regions', featureProperty: 'code',
      geoJSON: { type: 'FeatureCollection', features: [{ type: 'Feature', properties: { code: 'north' }, geometry: { type: 'Polygon', coordinates: [] } }] },
    }
    const chart = buildChartOption(chartInput, theme) as Record<string, unknown>
    expect(chart.visualMap).toMatchObject({ show: false, min: 42, max: 42 })
    expect(chart.graphic).toBeDefined()
  })

  it('keeps logarithmic vertical-bar labels opt-in', () => {
    const chart = testOption(buildChartOption(logarithmicInput('bar'), theme))

    expect(chart.series[0]?.label).toBeUndefined()
  })

  it('does not infer data labels from a small mark count', () => {
    const chart = testOption(buildChartOption(input('bar'), theme))

    expect(chart.series.every((series) => series.label?.show !== true)).toBe(true)
  })

  it('drops the labels once there are more marks than a plot can label reliably', () => {
    const chartInput = input('bar')
    chartInput.frame = {
      columns: chartInput.frame.columns,
      rows: Array.from({ length: 40 }, (_, index) => ['Revenue', `M${index}`, 100 + index, 0]),
    }

    const chart = testOption(buildChartOption(chartInput, theme))

    // All of them or none: a subset dropped by collision reads as missing data.
    expect(chart.series.every((series) => series.label === undefined)).toBe(true)
  })

  it('does not infer data labels from an obscured linear reading', () => {
    const chartInput = input('bar')
    chartInput.frame = {
      columns: chartInput.frame.columns,
      rows: [['Revenue', 'Jan', 25_000_000_000, 0], ['Revenue', 'Feb', 41_000, 0], ['Revenue', 'Mar', 60_000, 0]],
    }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series[0]?.label).toBeUndefined()
  })

  it('caps bar width and keeps a gap between categories', () => {
    const chart = testOption(buildChartOption(input('bar'), theme)) as unknown as {
      series: Array<{ barMaxWidth?: number; barCategoryGap?: string }>
    }

    expect(chart.series[0]?.barMaxWidth).toBe(96)
    expect(chart.series[0]?.barCategoryGap).toBe('28%')
  })

  it('names every short category that fits and gives a long one its room', () => {
    expect(categoryTickBudget(700, 28)).toBe(12)
    expect(categoryTickBudget(700, 60)).toBe(9)
    // However long the name, its slot stops at 80px.
    expect(categoryTickBudget(700, 400)).toBe(categoryTickBudget(700))
  })

  it('leaves the slices of a legended ring unlabelled and gives it the room', () => {
    const chartInput = { ...input('donut'), viewportWidth: 1200 }
    const alone = buildChartOption(chartInput, theme) as { series: Array<{ radius: string[]; label: { show?: boolean } }> }
    const legended = buildChartOption({ ...chartInput, presentation: { legend: 'below' as const } }, theme) as typeof alone
    expect(alone.series[0]?.label.show).toBeUndefined()
    expect(legended.series[0]?.label.show).toBe(false)
    expect(legended.series[0]?.radius).toEqual(['60%', '90%'])
  })

  it('derives the category tick stride from the domain', () => {
    expect(categoryTickInterval(8)).toBe(0)
    expect(categoryTickInterval(24)).toBe(2)
    // Two panels over the same domain therefore agree, whatever they label.
    expect(categoryTickInterval(24)).toBe(categoryTickInterval(24))
  })

  it.each([360, 390, 430])('keeps monthly categories readable in a %ipx plot', (width) => {
    const value = input('bar')
    value.viewportWidth = width
    value.frame.rows = Array.from({ length: 12 }, (_, month) => [String(month), `${month + 1}.2026`, 'Revenue', 1200])
    const chart = buildChartOption(value, theme) as { xAxis: { axisLabel: { interval: number, hideOverlap: boolean } } }
    const visibleTicks = Math.ceil(12 / (chart.xAxis.axisLabel.interval + 1))
    // «12.2026» is about 49px in the axis type, and never closer than its gap.
    expect(visibleTicks).toBeLessThanOrEqual(categoryTickBudget(width, 49))
    expect(chart.xAxis.axisLabel.hideOverlap).toBe(true)
    const desktop = buildChartOption({ ...value, viewportWidth: 1200 }, theme) as typeof chart
    expect(desktop.xAxis.axisLabel.interval).toBeLessThan(chart.xAxis.axisLabel.interval)
  })

  it.each([360, 390, 430])('uses the legend instead of clipped outside pie labels at %ipx', (width) => {
    const value = { ...input('pie'), viewportWidth: width }
    const chart = buildChartOption(value, theme) as { series: Array<{ label: { show?: boolean }, labelLine: { show?: boolean }, data: unknown[] }> }
    expect(chart.series[0]?.label.show).toBe(false)
    expect(chart.series[0]?.labelLine.show).toBe(false)
    expect(chart.series[0]?.data).toHaveLength(value.frame.rows.length)
    const desktop = buildChartOption({ ...value, viewportWidth: 1200 }, theme) as typeof chart
    expect(desktop.series[0]?.label.show).not.toBe(false)
  })

  it('sizes the horizontal-bar name column off the plot instead of a constant', () => {
    expect(categoryLabelWidth(1200)).toBe(260)
    expect(categoryLabelWidth(407)).toBe(155)
    expect(categoryLabelWidth(undefined)).toBe(260)
  })

  it('shortens the name to the same allowance that clips it', () => {
    // The drawn width and the string length are one decision, so the ellipsis
    // cannot land somewhere other than the clip.
    expect(categoryLabelLimit(407)).toBe(Math.round(categoryLabelWidth(407) / 6.5))
    expect(categoryLabelLimit(1200)).toBe(40)
    // Narrow enough that a proportional share would leave no readable name.
    expect(categoryLabelLimit(120)).toBe(11)
    // The decision is stable across the pixels between two allowances, which is
    // what keeps the mounted adapter off a rebuild-per-pixel resize path, and
    // changes once the reader would actually see a different string.
    expect(categoryLabelLimit(1000)).toBe(categoryLabelLimit(1010))
    expect(categoryLabelLimit(407)).not.toBe(categoryLabelLimit(900))
  })

  it('hangs horizontal-bar names above their bars on a phone-width plot', () => {
    const single = (width: number): ChartInput => {
      const base = input('hbar')
      return {
        ...base,
        frame: { columns: base.frame.columns, rows: base.frame.rows.filter((row) => row[2] === 'Revenue') },
        encoding: { ...base.encoding, series: undefined },
        viewportWidth: width,
      }
    }
    const narrow = single(390)
    const option = buildChartOption(narrow, theme) as unknown as {
      yAxis: { axisLabel: { show?: boolean } }
      series: Array<{ label?: { show?: boolean, position?: unknown, formatter: (params: { name: string, value: number }) => string } }>
    }
    expect(option.yAxis.axisLabel.show).toBe(false)
    const label = option.series[0]?.label
    expect(label?.show).toBe(true)
    expect(Array.isArray(label?.position)).toBe(true)
    expect(label?.formatter({ name: 'Расчётный счёт', value: 1 })).toContain('Расчётный счёт')

    const wide = buildChartOption(single(900), theme) as unknown as typeof option
    expect(wide.yAxis.axisLabel.show).not.toBe(false)
    expect(Array.isArray(wide.series[0]?.label?.position)).toBe(false)

    // Several series share one band, so there is no single bar to name.
    const grouped = buildChartOption({ ...input('hbar'), viewportWidth: 390 }, theme) as unknown as typeof option
    expect(grouped.yAxis.axisLabel.show).not.toBe(false)
  })

  it('names the unit of a horizontal axis on its zero, where no tick label is in the way', () => {
    const chartInput = { ...input('hbar'), valueUnit: 'UZS', viewportWidth: 390 }
    const option = buildChartOption(chartInput, theme) as unknown as {
      xAxis: { name?: string, splitNumber: number, axisLabel: { formatter: (value: number) => string } }
    }
    expect(option.xAxis.name).toBeUndefined()
    expect(option.xAxis.axisLabel.formatter(0)).toBe('0 UZS')
    expect(option.xAxis.axisLabel.formatter(10)).toBe('$10')
    // Names beside the bars leave the axis two thirds of the width, names above
    // them the whole of it.
    expect(option.xAxis.splitNumber).toBe(2)
    chartInput.frame = { ...chartInput.frame, rows: [['a', 'Jan', 'Revenue', 10], ['b', 'Feb', 'Revenue', 20]] }
    expect((buildChartOption(chartInput, theme) as unknown as typeof option).xAxis.splitNumber).toBe(4)
  })

  it('writes a value at the end of every horizontal bar and keeps room for the longest', () => {
    const chartInput = input('hbar')
    chartInput.presentation = { dataLabels: true }
    chartInput.viewportWidth = 900
    chartInput.frame = {
      ...chartInput.frame,
      rows: Array.from({ length: 30 }, (_, index) => [String(index), `Row ${index}`, 'Revenue', index * 1_000_000]),
    }
    const option = buildChartOption(chartInput, theme) as unknown as {
      grid: { right: number }
      series: Array<{ label?: { show: boolean, position: string } }>
    }
    expect(option.series[0]?.label).toMatchObject({ show: true, position: 'right' })
    expect(option.grid.right).toBeGreaterThan(40)
    // The same count of vertical bars has no such room and stays bare.
    expect((buildChartOption({ ...chartInput, kind: 'bar' }, theme) as unknown as typeof option).series[0]?.label).toBeUndefined()
  })

  it('shortens the name above a phone bar, never the figure after it', () => {
    const chartInput = input('hbar')
    chartInput.presentation = { dataLabels: true }
    chartInput.viewportWidth = 340
    const name = 'A product whose catalogue name is far longer than any phone is wide'
    chartInput.frame = { ...chartInput.frame, rows: [['a', name, 'Revenue', 1_500_000]] }
    const option = buildChartOption(chartInput, theme) as unknown as {
      series: Array<{ label: { formatter: (params: { name: string, value: unknown }) => string } }>
    }
    const label = option.series[0]!.label.formatter({ name, value: 1_500_000 })
    expect(label).toContain('…')
    expect(label.endsWith(' · $1500000')).toBe(true)
  })

  it('does not open a whole axis step for a value barely past zero', () => {
    expect(slightBound([100, 40])).toBeUndefined()
    expect(slightBound([100, -40])).toBeUndefined()
    expect(slightBound([100, -1])).toEqual({ min: -2 })
    expect(slightBound([100, -4])).toEqual({ min: -4 })
    expect(slightBound([-100, 1])).toEqual({ max: 2 })
  })

  it('draws a short bar, paints no zero, and floors no stacked segment', () => {
    const chartInput = input('bar')
    chartInput.frame.rows = [['a', 'Jan', 'Revenue', 1_000_000], ['b', 'Feb', 'Revenue', 1], ['c', 'Mar', 'Revenue', 0]]
    const chart = testOption(buildChartOption(chartInput, theme)) as unknown as { series: Array<{ barMinHeight?: number, data: TestDataItem[] }> }
    expect(chart.series[0]?.barMinHeight).toBe(2)
    expect(chart.series[0]?.data[1]?.itemStyle?.color).not.toBe('transparent')
    expect(chart.series[0]?.data[2]?.itemStyle?.color).toBe('transparent')

    chartInput.presentation = { stack: true }
    const stacked = testOption(buildChartOption(chartInput, theme)) as unknown as { series: Array<{ barMinHeight?: number }> }
    expect(stacked.series[0]?.barMinHeight).toBeUndefined()
  })

  it('gives a ring of zeros no arcs and still names its total', () => {
    const chartInput = input('donut')
    chartInput.encoding = { id: 'id', label: 'category', category: 'category', value: 'value' }
    chartInput.frame.rows = [['a', 'Jan', '', 0], ['b', 'Feb', '', 0]]
    const chart = buildChartOption(chartInput, theme) as unknown as {
      series: Array<{ data: unknown[] }>
      graphic: Array<{ children: Array<{ style: { text: string } }> }>
    }
    expect(chart.series[0]?.data).toEqual([])
    expect(chart.graphic[0]?.children[1]?.style.text).toBe('$0')
  })

  it('states the value unit once on the axis instead of on every tick', () => {
    const chartInput = input('bar')
    chartInput.valueUnit = 'UZS'

    const chart = testOption(buildChartOption(chartInput, theme)) as unknown as { yAxis: { name?: string } }

    expect(chart.yAxis.name).toBe('UZS')
  })

  it.each(['bar', 'line'] as const)('enables formatted data labels for %s only when requested', (kind) => {
    const chartInput = input(kind)
    chartInput.presentation = { dataLabels: true }
    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series.every((series) => series.label?.show === true)).toBe(true)
    expect(chart.series[0]?.label?.formatter?.({ value: 1200 })).toBe('$1200')
  })

  it('places neighbouring line-series labels on opposite sides of their marks', () => {
    const chartInput = input('line')
    chartInput.presentation = { dataLabels: true }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series[0]?.label?.position).toBe('top')
    expect(chart.series[1]?.label?.position).toBe('bottom')
  })

  it('adds a muted prior-period series and zoom controls to time series', () => {
    const chartInput = input('line')
    chartInput.frame.columns[1] = { name: 'category', type: 'time' }
    chartInput.frame.columns.push({ name: 'previous', type: 'number' })
    chartInput.frame.rows = chartInput.frame.rows.map((row, index) => [row[0], `2026-0${index + 1}-01`, row[2], row[3], 900 + index * 100])
    chartInput.encoding = { ...chartInput.encoding, previous: 'previous' }
    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series[0]?.name).toContain('Previous')
    expect(chart.series[0]?.silent).toBe(true)
    expect(chart.series[0]?.lineStyle).toMatchObject({ type: 'dashed' })
    expect(chart.dataZoom?.map((zoom) => zoom.type)).toEqual(['inside', 'slider'])
  })

  it('falls back from log to linear for fewer than three categories or less than 100x spread', () => {
    const few = input('hbar')
    few.valueAxis = { scale: 'logarithmic', logBase: 10 }
    few.presentation = { valueSpreadThreshold: 100 }
    expect(testOption(buildChartOption(few, theme)).xAxis.type).toBe('value')

    const narrow = logarithmicInput('hbar')
    narrow.frame.rows = [
      ['a', 'A', 'Revenue', 10], ['b', 'B', 'Revenue', 20], ['c', 'C', 'Revenue', 99],
    ]
    expect(testOption(buildChartOption(narrow, theme)).xAxis.type).toBe('value')
  })

  it('makes category labels emit hover events for their full-name tooltip', () => {
    const chart = testOption(buildChartOption(input('hbar'), theme))
    expect(chart.yAxis.triggerEvent).toBe(true)
  })

  it('falls back to an available label column when the declared category is absent', () => {
    const chartInput = input('hbar')
    chartInput.encoding = { ...chartInput.encoding, category: 'future_category', label: 'category' }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.yAxis.data).toEqual(['Jan', 'Feb'])
    expect(chart.series[0]?.data).toHaveLength(2)
  })

  it('prints donut value and share labels and the total in its center', () => {
    const chartInput = input('donut')
    chartInput.tooltipTotalLabel = 'Итого'
    const chart = testOption(buildChartOption(chartInput, theme))
    const first = chart.series[0]?.data?.[0]

    expect(donutSliceLabel({ name: first?.name, data: first }, chartInput)).toBe('Jan\n$1200 · 28.6%')
    expect(chart.graphic).toHaveLength(1)
    expect(chart.tooltip.formatter?.({ name: 'Jan', data: first })).toContain('$1200 · 28.6%')
  })

  it('keeps the share on outside donut labels in a narrow plot, and drops the amount', () => {
    const chartInput = input('donut')
    chartInput.viewportWidth = 480
    const chart = testOption(buildChartOption(chartInput, theme))
    const first = chart.series[0]?.data?.[0]

    // A screenshot of a compact donut has to carry a quantity; the share is the
    // one that fits, and the amount is the one that truncated the name.
    expect(donutSliceLabel({ name: first?.name, data: first }, chartInput)).toBe('Jan\n28.6%')
  })

  it.each(['bar', 'line'] as const)('applies configured series brand colors to %s series', (kind) => {
    const chart = testOption(buildChartOption(input(kind), theme))

    expect(chart.series[0]?.itemStyle?.color).toBe('#059669')
  })

  it.each([
    ['line', false],
    ['area', true],
  ] as const)('maps %s to line series with the expected fill', (kind, hasArea) => {
    const chart = testOption(buildChartOption(input(kind), theme))

    expect(chart.series.every((series) => series.type === 'line')).toBe(true)
    expect(chart.series[0]?.areaStyle !== undefined).toBe(hasArea)
    expect(chart.yAxis.axisLabel?.formatter?.(1200)).toBe('$1200')
  })

  it('uses formatAxis for value-axis ticks while tooltips keep the full format', () => {
    const chartInput = input('bar')
    chartInput.format = (_field, value) => `$${String(value)}`
    chartInput.formatAxis = (_field, value) => `${String(value)} compact`

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.yAxis.axisLabel?.formatter?.(1200)).toBe('1200 compact')
    expect(chart.tooltip.valueFormatter?.(1200)).toBe('$1200')
  })

  it('falls back to format for axis ticks when formatAxis is absent', () => {
    const chart = testOption(buildChartOption(input('bar'), theme))

    expect(chart.yAxis.axisLabel?.formatter?.(1200)).toBe('$1200')
  })

  it('does not expose ECharts synthetic series names for a single-series chart', () => {
    const chartInput = input('bar')
    chartInput.encoding = { id: 'id', category: 'category', value: 'value' }
    const chart = testOption(buildChartOption(chartInput, theme))

    const tooltip = chart.tooltip.formatter?.([
      { axisValueLabel: 'Jan', marker: '<span class="marker"></span>', seriesName: 'series0', value: 1200 },
    ]) ?? ''

    expect(tooltip).toContain('Jan')
    expect(tooltip).toContain('$1200')
    expect(tooltip).not.toContain('series0')
  })

  it('ignores a declared series role the frame does not carry', () => {
    // A progressive dashboard publishes the panel's *declaration*, built before
    // any frame exists — and every panel declares the default field names
    // whether it uses them or not. So a single-measure bar arrives claiming a
    // "series" column it does not have, and the tooltip printed ECharts'
    // internal "series0" beside the figure as if it were a label the reader
    // had asked for.
    const chartInput = input('hbar')
    chartInput.frame = {
      columns: [
        { name: 'measure_id', type: 'string' },
        { name: 'measure', type: 'string' },
        { name: 'amount', type: 'number' },
      ],
      rows: [['class5_assets_proxy', 'Баланс счетов класса 5 — прокси', 198_467_392_963]],
    }
    chartInput.encoding = {
      id: 'measure_id', label: 'measure', value: 'amount',
      series: 'series', category: 'category', cut: 'cut', final: 'final',
    }
    const chart = testOption(buildChartOption(chartInput, theme))

    const tooltip = chart.tooltip.formatter?.([
      {
        axisValueLabel: 'Баланс счетов класса 5 — прокси',
        marker: '<span class="marker"></span>',
        seriesName: 'series0',
        value: 198_467_392_963,
      },
    ]) ?? ''

    expect(tooltip).toContain('Баланс счетов класса 5 — прокси')
    // Dropping the name must not drop the figure with it.
    expect(tooltip).toContain('$198467392963')
    expect(tooltip).not.toContain('series0')
  })

  it('keeps an overlay label on a chart whose own series is unnamed', () => {
    // Suppressing the synthetic "series0" must not suppress the overlays: on a
    // single-measure chart their label is the only thing separating last
    // year's row from this year's.
    const chartInput = input('bar')
    chartInput.frame = {
      columns: [
        { name: 'id', type: 'string' },
        { name: 'category', type: 'string' },
        { name: 'value', type: 'number' },
        { name: 'previous', type: 'number' },
      ],
      rows: [['jan', 'Jan', 1200, 900], ['feb', 'Feb', 1500, 1100]],
    }
    chartInput.encoding = {
      id: 'id', label: 'category', category: 'category', value: 'value',
      previous: 'previous', series: 'series',
    }
    const chart = testOption(buildChartOption(chartInput, theme))

    const comparison = chart.series.find((entry) => entry.name === 'Previous')
    expect(comparison, 'the comparison overlay must be drawn for this test to mean anything').toBeDefined()

    const tooltip = chart.tooltip.formatter?.([
      { axisValueLabel: 'Jan', marker: '<span class="marker"></span>', seriesName: 'series0', value: 1200 },
      { axisValueLabel: 'Jan', marker: '<span class="marker"></span>', seriesName: 'Previous', value: 900 },
    ]) ?? ''

    expect(tooltip).toContain('Previous')
    expect(tooltip).not.toContain('series0')
  })

  it('keeps numeric-looking categorical years literal and marks an incomplete period', () => {
    const chartInput = input('bar')
    chartInput.frame.rows = [['2025', '2025', 'Revenue', 1200]]
    chartInput.temporal = { period: { category: '2025', state: 'ytd', label: 'YTD' } }
    const chart = testOption(buildChartOption(chartInput, theme))

    const tooltip = chart.tooltip.formatter?.([
      { axisValueLabel: '2025', seriesName: 'Revenue', value: 1200 },
    ]) ?? ''

    expect(tooltip).toContain('2025 · YTD')
    expect(tooltip).not.toContain('2,025')
    expect(chart.series[0]?.data?.[0]?.itemStyle).toMatchObject({ borderWidth: 2 })
  })

  it('omits zero-valued stack entries and restores the localized column total', () => {
    const chartInput = input('bar')
    chartInput.presentation = { stack: true }
    chartInput.tooltipTotalLabel = 'Итого'
    const chart = testOption(buildChartOption(chartInput, theme))

    const tooltip = chart.tooltip.formatter?.([
      { axisValueLabel: 'Jan', marker: '<span class="marker"></span>', seriesName: 'Revenue', value: 1200 },
      { axisValueLabel: 'Jan', marker: '<span class="marker"></span>', seriesName: 'Cost', value: 0 },
    ]) ?? ''

    expect(tooltip).toContain('Jan')
    expect(tooltip).toContain('Revenue')
    expect(tooltip).not.toContain('Cost')
    expect(tooltip).toContain('Итого')
    expect(tooltip).toContain('$1200')
  })

  it('sorts tooltip series by amount before the total', () => {
    const chartInput = input('bar')
    chartInput.frame.rows = [
      ['jan-small', 'Jan', 'Small', 20],
      ['jan-largest', 'Jan', 'Largest', 300],
      ['jan-middle', 'Jan', 'Middle', 80],
    ]
    chartInput.presentation = { stack: true }
    chartInput.tooltipTotalLabel = 'Итого'
    const chart = testOption(buildChartOption(chartInput, theme))

    const tooltip = chart.tooltip.formatter?.([
      { axisValueLabel: 'Jan', seriesName: 'Small', value: 20 },
      { axisValueLabel: 'Jan', seriesName: 'Largest', value: 300 },
      { axisValueLabel: 'Jan', seriesName: 'Middle', value: 80 },
    ]) ?? ''

    expect(tooltip.indexOf('Largest')).toBeLessThan(tooltip.indexOf('Middle'))
    expect(tooltip.indexOf('Middle')).toBeLessThan(tooltip.indexOf('Small'))
    expect(tooltip.indexOf('Small')).toBeLessThan(tooltip.indexOf('Итого'))
  })

  it('does not add an overlaid line series to a stacked column total', () => {
    const chartInput = input('bar')
    chartInput.presentation = { stack: true, lineSeries: ['Cost'] }
    chartInput.tooltipTotalLabel = 'Итого'
    const chart = testOption(buildChartOption(chartInput, theme))

    const tooltip = chart.tooltip.formatter?.([
      { axisValueLabel: 'Jan', seriesName: 'Revenue', value: 1200 },
      { axisValueLabel: 'Jan', seriesName: 'Cost', value: 700 },
    ]) ?? ''

    expect(tooltip).toContain('Cost')
    expect(tooltip).toContain('Итого')
    expect(tooltip).not.toContain('$1900')
  })

  it.each(['line', 'area'] as const)('uses sorted timestamp pairs on a time axis for %s', (kind) => {
    const chartInput = input(kind)
    chartInput.frame.columns[1] = { name: 'category', type: 'time' }
    chartInput.frame.rows = [
      ['late', '2026-04-10T00:00:00Z', 'Revenue', 300],
      ['early', '2026-01-01T00:00:00Z', 'Revenue', 100],
      ['middle', '2026-01-03T00:00:00Z', 'Revenue', 200],
    ]

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.xAxis.type).toBe('time')
    expect(chart.xAxis.data).toBeUndefined()
    expect(chart.series[0]?.data?.map((item) => item?.value)).toEqual([
      [Date.parse('2026-01-01T00:00:00Z'), 100],
      [Date.parse('2026-01-03T00:00:00Z'), 200],
      [Date.parse('2026-04-10T00:00:00Z'), 300],
    ])
  })

  it('keeps non-time line categories unchanged', () => {
    const chart = testOption(buildChartOption(input('line'), theme))

    expect(chart.xAxis).toMatchObject({ type: 'category', data: ['Jan', 'Feb'] })
    expect(chart.series[0]?.data?.map((item) => item?.value)).toEqual([1200, 1500])
  })

  it('keeps bars categorical even when the category column is time', () => {
    const chartInput = input('bar')
    chartInput.frame.columns[1] = { name: 'category', type: 'time' }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.xAxis).toMatchObject({ type: 'category', data: ['Jan', 'Feb'] })
  })

  it('delegates time axis and tooltip formatting to the chart input', () => {
    const chartInput = input('line')
    const format = vi.fn((field: string, value: unknown) => `${field}=${String(value)}`)
    const time = Date.parse('2026-01-01T00:00:00Z')
    chartInput.frame.columns[1] = { name: 'category', type: 'time' }
    chartInput.format = format
    chartInput.categoryFormatDefined = true

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.xAxis.axisLabel?.formatter?.(time)).toBe(`category=${time}`)
    expect(chart.tooltip.renderMode).toBe('richText')
    expect(chart.tooltip.formatter?.([{ axisValue: time, seriesName: 'Revenue', value: [time, 1200] }]))
      .toBe(`category=${time}\nRevenue: value=1200`)
    expect(format).toHaveBeenCalledWith('category', time)
    expect(format).toHaveBeenCalledWith('value', 1200)
  })

  it('uses a readable calendar label when a time field has no explicit format', () => {
    const chartInput = input('line')
    const time = Date.parse('2026-01-01T00:00:00Z')
    chartInput.frame.columns[1] = { name: 'category', type: 'time' }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.xAxis.axisLabel?.formatter?.(time)).toBe('Jan 2026')
    expect(chart.tooltip.formatter?.([{ axisValue: time, seriesName: 'Revenue', value: [time, 1200] }]))
      .toContain('Jan 2026')
  })

  it('places time ticks in the zone their labels are written in, never closer than one label apart', () => {
    const chartInput = { ...input('line'), viewportWidth: 1200 }
    chartInput.frame.columns[1] = { name: 'category', type: 'time' }
    const day = 86_400_000
    const step = () => (buildChartOption(chartInput, theme) as { xAxis: { minInterval?: number } }).xAxis.minInterval

    expect(buildChartOption(chartInput, theme).useUTC).toBe(true)
    expect(step()).toBe(28 * day)
    chartInput.categoryFormatDefined = true
    chartInput.format = (_field, value) => String(new Date(value as number).getUTCFullYear())
    expect(step()).toBe(365 * day)
    chartInput.format = (_field, value) => new Date(value as number).toISOString().slice(0, 10)
    expect(step()).toBeUndefined()
    chartInput.format = (_field, value) => new Date(value as number).toISOString().slice(11, 16)
    expect(step()).toBeUndefined()
  })

  it('reserves right inset for the last bar label only as far as it overhangs its bar', () => {
    const chartInput = { ...input('bar'), viewportWidth: 600 }
    const short = testOption(buildChartOption(chartInput, theme))
    expect(short.xAxis).toMatchObject({ type: 'category' })
    expect(short.grid).toMatchObject({ right: 16, bottom: 10, containLabel: true })

    const name = 'Voluntary insurance of property'
    chartInput.frame.rows = Array.from({ length: 12 }, (_, index) => [`${index}`, `${name} ${index}`, 'Revenue', index + 1])
    const long = testOption(buildChartOption(chartInput, theme))
    expect((long.grid as { right: number }).right).toBeGreaterThan(48)
  })

  it('omits zero-valued series from time-axis tooltips too', () => {
    const chartInput = input('line')
    chartInput.frame.columns[1] = { name: 'category', type: 'time' }
    const chart = testOption(buildChartOption(chartInput, theme))

    const tooltip = chart.tooltip.formatter?.([
      { axisValue: 1, seriesName: 'Revenue', value: [1, 1200] },
      { axisValue: 1, seriesName: 'Cost', value: [1, 0] },
    ]) ?? ''

    expect(tooltip).toContain('Revenue')
    expect(tooltip).not.toContain('Cost')
  })

  it('omits an all-zero time-axis tooltip', () => {
    const chartInput = input('line')
    chartInput.frame.columns[1] = { name: 'category', type: 'time' }
    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.tooltip.formatter?.([
      { axisValue: 1, seriesName: 'Revenue', value: [1, 0] },
      { axisValue: 1, seriesName: 'Cost', value: [1, 0] },
    ])).toBe('')
  })

  it('stacks the parts of a whole and keeps another basis beside them', () => {
    const chartInput = input('bar')
    chartInput.presentation = { stack: true, lineSeries: ['Cost'] }

    const chart = testOption(buildChartOption(chartInput, theme))

    // 'Revenue' is a segment of the column; 'Cost' is measured on another
    // basis, so it runs over the stack instead of claiming to be part of it.
    expect(chart.series.map((series) => [series.type, series.stack])).toEqual([
      ['bar', 'total'],
      ['line', undefined],
    ])
  })

  it('draws each series in the colour its legend prints', () => {
    // A dashboard pins colours to the n-th series of a panel, and only the
    // panel can resolve those pins. Left to ECharts the lines walk a default
    // palette, and the legend beside them names a different colour.
    const chartInput = input('line')
    chartInput.seriesColor = (_label, index) => ['#111111', '#222222'][index]

    const chart = testOption(buildChartOption(chartInput, theme))

    // The panel resolver is authoritative — it is the very function the
    // legend calls — so both series take its colour even though the theme
    // also names 'Revenue' directly; a raw theme lookup only applies when the
    // panel has no resolver at all.
    expect(chart.series.map((series) => series.itemStyle?.color)).toEqual(['#111111', '#222222'])
  })

  it('renders temporal readability overlays as distinct, labelled chart layers', () => {
    const chartInput = input('line')
    chartInput.frame.columns.push(
      { name: 'regression', type: 'number' },
      { name: 'sma_3', type: 'number' },
      { name: 'annualized', type: 'number' },
      { name: 'forecast', type: 'number' },
      { name: 'forecast_lower', type: 'number' },
      { name: 'forecast_upper', type: 'number' },
    )
    chartInput.frame.rows = chartInput.frame.rows.map((row, index) => [
      ...row,
      1100 + index * 100,
      index < 2 ? null : 1000 + index * 100,
      index === 2 ? 1700 : null,
      index >= 2 ? 1600 + index * 100 : null,
      index >= 2 ? 1450 + index * 100 : null,
      index >= 2 ? 1750 + index * 100 : null,
    ])
    chartInput.temporal = {
      regression: { field: 'regression', label: 'Trend' },
      movingAverages: [{ window: 3, field: 'sma_3', label: 'SMA 3' }],
      referenceLines: [{ value: 1400, label: 'Threshold' }],
      period: { category: 'Feb', state: 'annualized', label: 'Estimate', annualizedField: 'annualized' },
      annotations: [{ at: 'Feb', label: 'Method changed' }],
      forecast: {
        start: 'Feb', valueField: 'forecast', lowerField: 'forecast_lower', upperField: 'forecast_upper', label: 'Projection',
      },
    }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series.map((series) => series.name)).toEqual(expect.arrayContaining([
      'Revenue · Trend', 'Revenue · SMA 3', 'Estimate', 'Revenue · Projection', 'Projection confidence',
    ]))
    // Each derived overlay has a stroke of its own: a fitted line is a wide
    // dash, an estimate a dot, a smoothed reading an unbroken line.
    expect(chart.series.find((series) => series.name === 'Revenue · Trend')?.lineStyle).toMatchObject({ type: [10, 5] })
    expect(chart.series.find((series) => series.name === 'Estimate')?.lineStyle).toMatchObject({ type: 'dotted' })
    expect(chart.series.find((series) => series.name === 'Revenue · SMA 3')?.lineStyle?.type).toBeUndefined()
    // A stated threshold is the one solid hairline, in the warning ink, with
    // the value on a chip at the axis end instead of its name in the plot.
    const marked = chart.series.find((series) => series.markLine)
    expect(marked?.markLine?.data).toEqual([
      expect.objectContaining({
        name: 'Threshold',
        yAxis: 1400,
        lineStyle: { type: 'solid', color: theme.warn, width: 1 },
      }),
    ])
    // The plot keeps the number on a chip at the axis end; the name is the
    // legend's business now.
    expect(marked?.markLine?.data?.[0]?.label).toMatchObject({
      formatter: '$1400', position: 'insideStartTop', backgroundColor: theme.warnSoft,
    })
    // An event and a projection are regions of the axis, not more lines.
    const bands = chart.series.find((series) => series.markArea)?.markArea?.data ?? []
    expect(bands).toEqual(expect.arrayContaining([
      [expect.objectContaining({ xAxis: 'Feb', itemStyle: { color: theme.faintText, opacity: 0.12 } }), { xAxis: 'Feb' }],
      [expect.objectContaining({ xAxis: 'Feb', itemStyle: { color: theme.accent, opacity: 0.09 } }), { xAxis: 'Feb' }],
      [expect.objectContaining({ xAxis: 'Feb', itemStyle: { color: theme.faintText, opacity: 0.08 } }), { xAxis: 'Feb' }],
    ]))
    expect(chart.series.some((series) => series.name === 'Threshold' || series.name === 'Method changed')).toBe(false)
    expect(chart.series.find((series) => series.name === 'Projection lower')?.tooltip).toEqual({ show: false })
    expect(chart.series.find((series) => series.name === 'Projection confidence')?.tooltip).toEqual({ show: false })
    // The unfinished period is marked on its own datapoint but never named
    // there: one panel's worth of text, printed once by the legend.
    const revenue = chart.series.filter((series) => series.name === 'Revenue').at(-1)
    expect(revenue?.data?.[1]).toMatchObject({ symbol: 'emptyCircle' })
    expect(revenue?.data?.[1]?.label).toBeUndefined()
  })

  it('lets a reference line run edge to edge instead of reserving width for a label it no longer prints', () => {
    const chartInput = input('line')
    chartInput.temporal = { referenceLines: [{ value: 1400, label: 'Threshold' }] }

    const withReference = testOption(buildChartOption(chartInput, theme))
    const without = testOption(buildChartOption(input('line'), theme))

    expect(withReference.grid?.right).toBe(without.grid?.right)
    expect(withReference.grid?.containLabel).toBe(true)
  })

  it('keeps an extrapolation from redefining the axis the measurements are read on', () => {
    // «Поступления денежных средств»: the fitted line runs below zero and the
    // axis used to grow to accommodate it, flattening the series it explains.
    const chartInput = input('line')
    chartInput.frame.columns.push({ name: 'regression', type: 'number' })
    chartInput.frame.rows = chartInput.frame.rows.map((row, index) => [...row, 900 - index * 900])
    chartInput.temporal = { regression: { field: 'regression', label: 'Trend' } }

    const chart = testOption(buildChartOption(chartInput, theme))

    // Readings that never go negative keep their zero baseline; the fitted
    // line runs off the bottom of the plot instead of moving it.
    expect(chart.yAxis.min).toBe(0)
    // Nothing pushed the top, so the top stays ECharts' own.
    expect(chart.yAxis.max).toBeUndefined()
  })

  it('draws the unfinished end of a line as a dashed tail of the same series', () => {
    const chartInput = input('line')
    chartInput.temporal = { period: { category: 'Feb', state: 'ytd', label: 'YTD' } }

    const chart = testOption(buildChartOption(chartInput, theme))
    const body = chart.series.filter((series) => series.name === 'Revenue')

    // The body stops one point short; the tail carries the boundary point and
    // the partial one, dashed.
    expect(body).toHaveLength(2)
    expect(body[0]?.data?.at(-1)).toBeNull()
    expect(body[1]?.lineStyle).toMatchObject({ type: 'dashed' })
    expect(body[1]?.data?.filter((item) => item !== null)).toHaveLength(2)
  })

  it('hangs the incomplete band on a stacked column without disturbing the stack', () => {
    // A band on a category axis needs a bar's sense of where a category starts
    // and ends. A bar panel already has one, so the band rides on its first
    // column series rather than on a host of its own — nothing is added to the
    // chart that could take a column slot away from the stack.
    const chartInput = input('bar')
    chartInput.presentation = { stack: true }
    chartInput.temporal = { period: { category: 'Feb', state: 'ytd', label: 'YTD' } }

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series.map((series) => series.type)).toEqual(['bar', 'bar'])
    expect(chart.series.every((series) => series.stack === 'total')).toBe(true)
    expect(chart.series[0]?.markArea?.data).toEqual([
      [expect.objectContaining({ xAxis: 'Feb' }), { xAxis: 'Feb' }],
    ])
    // The partial column is hatched; it is not labelled once per series.
    expect(chart.series[0]?.data?.[1]?.itemStyle).toMatchObject({ borderWidth: 2 })
    expect(chart.series[0]?.data?.[1]?.label).toBeUndefined()
  })

  it('draws nothing for an overlay the reader switched off', () => {
    const chartInput = input('line')
    chartInput.temporal = {
      referenceLines: [{ value: 1400, label: 'Threshold' }],
      annotations: [{ at: 'Feb', label: 'Method changed' }],
    }
    chartInput.hiddenOverlays = new Set(['reference:0', 'annotation:0'])

    const chart = testOption(buildChartOption(chartInput, theme))

    expect(chart.series.some((series) => series.markLine)).toBe(false)
    expect(chart.series.some((series) => series.markArea)).toBe(false)
  })

  it('uses localized generated temporal labels when producer labels are absent', () => {
    const chartInput = input('line')
    chartInput.encoding.previous = 'previous'
    chartInput.frame.columns.push(
      { name: 'previous', type: 'number' },
      { name: 'regression', type: 'number' },
      { name: 'sma', type: 'number' },
      { name: 'forecast', type: 'number' },
      { name: 'lower', type: 'number' },
      { name: 'upper', type: 'number' },
      { name: 'annualized', type: 'number' },
    )
    chartInput.frame.rows = chartInput.frame.rows.map((row) => [...row, 1, 2, 3, 4, 3, 5, 6])
    chartInput.labels = {
      previous: 'Прошлый', trend: 'Тренд', movingAverage: (window) => `Сск ${window}`,
      estimate: 'Оценка', ytd: 'С начала года', forecast: 'Прогноз',
      forecastLower: (forecast) => `${forecast}: низ`, forecastConfidence: (forecast) => `${forecast}: интервал`,
      boxplot: ['Мин', 'Q1', 'Медиана', 'Q3', 'Макс'],
      noData: 'No data',
    }
    chartInput.temporal = {
      regression: { field: 'regression' }, movingAverages: [{ window: 3, field: 'sma' }],
      period: { category: 'Feb', state: 'annualized', annualizedField: 'annualized' },
      forecast: { start: 'Feb', valueField: 'forecast', lowerField: 'lower', upperField: 'upper' },
    }

    const chart = testOption(buildChartOption(chartInput, theme))
    expect(chart.series.map((series) => series.name)).toEqual(expect.arrayContaining([
      'Revenue · Прошлый', 'Revenue · Тренд', 'Revenue · Сск 3', 'Оценка',
      'Revenue · Прогноз', 'Прогноз: низ', 'Прогноз: интервал',
    ]))
  })

  it('paints pie slices from the panel resolver when the theme names no colour', () => {
    // A slice is a row, so it resolves through the row-indexed half of the
    // panel's resolver — the same one its legend swatches come from.
    const chartInput = input('pie')
    chartInput.rowColor = (_label, index) => ['#111111', '#222222', '#333333', '#444444'][index]

    const chart = testOption(buildChartOption(chartInput, theme))
    const colors = (chart.series[0]?.data ?? []).map((item) => item?.itemStyle?.color)

    expect(colors).toEqual(['#111111', '#222222', '#333333', '#444444'])
  })
})

/**
 * The board answers a pointer in one of two ways, and which one is not a matter
 * of taste per chart: a figure read against its whole quiets everything else so
 * the share can be seen, and a figure read by comparing neighbours leaves them
 * alone, because they are what the pointed mark is being compared to. The same
 * split is stated in the stylesheet for the panels drawn in DOM.
 */
describe('quieting the siblings', () => {
  it.each(['pie', 'donut'] as const)('%s is read against its whole, so it quiets them', (kind) => {
    const chart = testOption(buildChartOption(input(kind), theme))
    const series = chart.series[0]

    expect(series?.emphasis?.focus).toBe('self')
    // The number is the stylesheet's, carried through the theme — a literal
    // here is how the canvas and the DOM come to disagree by a hundredth.
    expect(series?.blur?.itemStyle?.opacity).toBe(theme.quietOpacity)
    expect(series?.blur?.label?.opacity).toBe(theme.quietOpacity)
    // The leader line rides with the label it points from: a crisp line to a
    // faded name is the state coming apart mid-figure.
    expect(series?.blur?.labelLine?.lineStyle?.opacity).toBe(theme.quietOpacity)
  })

  it('keeps a concentric partition to its own ring', () => {
    const chartInput = input('radial')
    chartInput.radial = {
      mode: 'partition',
      rings: [
        { key: 'plan', label: 'Plan', order: 2, total: 100 },
        { key: 'actual', label: 'Actual', order: 1, total: 100 },
      ],
    }

    const chart = testOption(buildChartOption(chartInput, theme))

    // Each ring reconciles against a whole of its own, so pointing at a slice
    // of one must not fade the other — which is what the ECharts default
    // (`coordinateSystem`) would do.
    expect(chart.series.map((series) => series.emphasis?.blurScope)).toEqual(['series', 'series'])
    expect(chart.series.every((series) => series.blur?.itemStyle?.opacity === theme.quietOpacity)).toBe(true)
  })

  it.each(['bar', 'line', 'area'] as const)('%s is a sequence, so its neighbours stay as drawn', (kind) => {
    const chart = testOption(buildChartOption(input(kind), theme))

    expect(chart.series.some((series) => series.blur !== undefined)).toBe(false)
    expect(chart.series.some((series) => series.emphasis?.focus === 'self')).toBe(false)
  })
})

// Falsely green if tooltip input uses a hand-written name rather than the name emitted by the adapter.
describe('comparison period names', () => {
  it.each(['bar', 'hbar', 'line', 'area'] as const)('names both periods for an unnamed %s measure', (kind) => {
    const chartInput = input(kind)
    chartInput.frame = { columns: [{ name: 'category', type: 'string' }, { name: 'value', type: 'number' }, { name: 'previous', type: 'number' }], rows: [['Jan', 1200, 900], ['Feb', 1500, 1100]] }
    chartInput.encoding = { category: 'category', value: 'value', previous: 'previous' }
    const chart = testOption(buildChartOption(chartInput, theme))
    const current = chart.series.find((entry) => entry.name === 'Current period')
    const previous = chart.series.find((entry) => entry.name === 'Previous')
    expect(current).toBeDefined()
    expect(previous).toBeDefined()
    const tooltip = chart.tooltip.formatter?.([
      { axisValueLabel: 'Jan', seriesName: current?.name, value: 1200 },
      { axisValueLabel: 'Jan', seriesName: previous?.name, value: 900 },
    ]) ?? ''
    expect(tooltip).toContain('Current period')
    expect(tooltip).toContain('Previous')
  })
})

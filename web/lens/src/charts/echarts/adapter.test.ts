import { waitFor } from '@solidjs/testing-library'
import type { EChartsOption } from 'echarts'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChartInput } from '../adapter'
import { createEChartsAdapter, prepareEChartsKind } from './adapter'

class FakeResizeObserver {
  static instances: FakeResizeObserver[] = []
  readonly disconnect = vi.fn()
  readonly observe = vi.fn()
  private readonly callback: ResizeObserverCallback

  constructor(callback: ResizeObserverCallback) {
    this.callback = callback
    FakeResizeObserver.instances.push(this)
  }

  resize(box: { width: number; height: number } = { width: 640, height: 320 }) {
    const entry = { contentRect: { width: box.width, height: box.height } } as ResizeObserverEntry
    this.callback([entry], this as unknown as ResizeObserver)
  }
}

class FakeChart {
  readonly handlers = new Map<string, (event: Record<string, unknown>) => void>()
  readonly options: EChartsOption[] = []
  readonly mergeOptions: Array<{ notMerge?: boolean; replaceMerge?: string[] }> = []
  readonly resize = vi.fn()
  readonly dispose = vi.fn()
  readonly dispatchAction = vi.fn()

  on(name: string, handler: (event: Record<string, unknown>) => void) {
    this.handlers.set(name, handler)
  }

  setOption(option: EChartsOption, mergeOptions: { notMerge?: boolean; replaceMerge?: string[] }) {
    this.options.push(option)
    this.mergeOptions.push(mergeOptions)
  }

  emit(name: string, event: Record<string, unknown> = {}) {
    this.handlers.get(name)?.(event)
  }
}

function chartInput(): ChartInput {
  return {
    kind: 'bar',
    frame: {
      columns: [
        { name: 'id', type: 'string' },
        { name: 'label', type: 'string' },
        { name: 'value', type: 'number' },
      ],
      rows: [['stable/key', 'Localized label', 42]],
    },
    encoding: { id: 'id', label: 'label', value: 'value' },
    format: (_field, value) => String(value),
    theme: { palette: {}, series: {} },
  }
}

function multiSeriesInput(seriesNames: string[]): ChartInput {
  return {
    ...chartInput(),
    frame: {
      columns: [
        { name: 'id', type: 'string' },
        { name: 'label', type: 'string' },
        { name: 'series', type: 'string' },
        { name: 'value', type: 'number' },
      ],
      rows: seriesNames.map((name, index) => [`${name}/key`, 'Localized label', name, index + 1]),
    },
    encoding: { id: 'id', label: 'label', series: 'series', value: 'value' },
  }
}

function mapInput(): ChartInput {
  return {
    ...chartInput(),
    kind: 'map',
    map: {
      name: 'regions',
      featureProperty: 'id',
      geoJSON: { type: 'FeatureCollection', features: [] },
    },
  }
}

describe('ECharts adapter', () => {
  let originalFonts: PropertyDescriptor | undefined

  beforeEach(() => {
    originalFonts = Object.getOwnPropertyDescriptor(document, 'fonts')
    FakeResizeObserver.instances = []
    vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  })

  afterEach(() => {
    if (originalFonts) Object.defineProperty(document, 'fonts', originalFonts)
    else Reflect.deleteProperty(document, 'fonts')
    vi.unstubAllGlobals()
  })

  it('waits for the requested font before the first canvas draw', async () => {
    let finishLoading: ((faces: FontFace[]) => void) | undefined
    const load = vi.fn(() => new Promise<FontFace[]>((resolve) => { finishLoading = resolve }))
    Object.defineProperty(document, 'fonts', { configurable: true, value: { load } })
    const chart = new FakeChart()
    const element = document.createElement('div')
    document.body.append(element)

    const instance = createEChartsAdapter(() => chart as never).mount(element, chartInput(), {
      onSelect: vi.fn(), onHover: vi.fn(),
    })

    expect(load).toHaveBeenCalledOnce()
    expect(chart.options).toHaveLength(0)
    expect(element).not.toHaveAttribute('data-chart-ready')
    finishLoading?.([])
    await waitFor(() => expect(chart.options).toHaveLength(1))
    expect(element).not.toHaveAttribute('data-chart-ready')
    chart.emit('finished')
    expect(element).not.toHaveAttribute('data-chart-ready')
    await waitFor(() => expect(element).toHaveAttribute('data-chart-ready', 'true'))

    FakeResizeObserver.instances[0]?.resize()
    expect(element).not.toHaveAttribute('data-chart-ready')
    chart.emit('finished')
    expect(element).not.toHaveAttribute('data-chart-ready')
    await waitFor(() => expect(element).toHaveAttribute('data-chart-ready', 'true'))

    instance.dispose()
    expect(element).not.toHaveAttribute('data-chart-ready')
  })

  it('emits NodeKeys for selection and hover and clears hover on exit', () => {
    const chart = new FakeChart()
    const onSelect = vi.fn()
    const onHover = vi.fn()
    const element = document.createElement('div')
    document.body.append(element)
    const instance = createEChartsAdapter(() => chart as never).mount(element, chartInput(), { onSelect, onHover })

    chart.emit('click', { data: { nodeKey: 'stable/key' } })
    chart.emit('click', { data: { value: 42 } })
    chart.emit('mouseover', { data: { nodeKey: 'stable/key' } })
    chart.emit('mouseout')

    expect(onSelect).toHaveBeenCalledOnce()
    expect(onSelect).toHaveBeenCalledWith('stable/key', undefined, { newTab: false })
    expect(onHover).toHaveBeenNthCalledWith(1, 'stable/key')
    expect(onHover).toHaveBeenNthCalledWith(2, null)

    FakeResizeObserver.instances[0]?.resize()
    expect(chart.resize).toHaveBeenCalledOnce()
    instance.dispose()
    expect(chart.dispose).toHaveBeenCalledOnce()
    expect(FakeResizeObserver.instances[0]?.disconnect).toHaveBeenCalledOnce()
  })

  it('carries Ctrl/Cmd activation and resets the time zoom window', () => {
    const chart = new FakeChart()
    const onSelect = vi.fn()
    const element = document.createElement('div')
    document.body.append(element)
    const instance = createEChartsAdapter(() => chart as never).mount(element, chartInput(), { onSelect, onHover: vi.fn() })

    chart.emit('click', { data: { nodeKey: 'stable/key' }, event: { event: { ctrlKey: true, metaKey: false } } })
    expect(onSelect).toHaveBeenCalledWith('stable/key', undefined, { newTab: true })
    instance.resetZoom?.()
    expect(chart.dispatchAction).toHaveBeenCalledWith({ type: 'dataZoom', start: 0, end: 100 })
    instance.dispose()
  })

  it('leaves static-map wheel scrolling to the page and releases interception on dispose', async () => {
    await prepareEChartsKind('map')
    const chart = new FakeChart()
    const scroller = document.createElement('div')
    const element = document.createElement('div')
    scroller.append(element)
    document.body.append(scroller)
    const pageCapture = vi.fn()
    const echartsWheel = vi.fn((event: WheelEvent) => event.preventDefault())
    const onSelect = vi.fn()
    scroller.addEventListener('wheel', pageCapture, { capture: true })
    element.addEventListener('wheel', echartsWheel)
    const instance = createEChartsAdapter(() => chart as never).mount(element, mapInput(), {
      onSelect, onHover: vi.fn(),
    })

    const mapWheel = new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: 120 })
    expect(element.dispatchEvent(mapWheel)).toBe(true)
    expect(pageCapture).toHaveBeenCalledOnce()
    expect(echartsWheel).not.toHaveBeenCalled()
    expect(mapWheel.defaultPrevented).toBe(false)
    chart.emit('click', { data: { nodeKey: 'stable/key' } })
    expect(onSelect).toHaveBeenCalledWith('stable/key', undefined, { newTab: false })

    instance.update(chartInput())
    const barWheel = new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: 120 })
    expect(element.dispatchEvent(barWheel)).toBe(false)
    expect(echartsWheel).toHaveBeenCalledOnce()
    expect(barWheel.defaultPrevented).toBe(true)

    instance.update(mapInput())
    instance.dispose()
    const afterDispose = new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: 120 })
    expect(element.dispatchEvent(afterDispose)).toBe(false)
    expect(echartsWheel).toHaveBeenCalledTimes(2)
    expect(afterDispose.defaultPrevented).toBe(true)
  })

  it('shows the full axis label on hover and removes it on exit', () => {
    const chart = new FakeChart()
    const element = document.createElement('div')
    document.body.append(element)
    const instance = createEChartsAdapter(() => chart as never).mount(element, chartInput(), {
      onSelect: vi.fn(), onHover: vi.fn(),
    })

    chart.emit('mouseover', {
      componentType: 'xAxis',
      value: 'A very long insurance product name',
      event: { event: new MouseEvent('mousemove', { clientX: 120, clientY: 80 }) },
    })
    expect(document.querySelector('.lens-axis-label-tooltip')).toHaveTextContent('A very long insurance product name')

    chart.emit('mouseout')
    expect(document.querySelector('.lens-axis-label-tooltip')).toBeNull()
    instance.dispose()
  })

  it('ignores self-fed height growth so the chart converges instead of inflating', () => {
    const chart = new FakeChart()
    const element = document.createElement('div')
    document.body.append(element)
    const instance = createEChartsAdapter(() => chart as never).mount(element, chartInput(), {
      onSelect: vi.fn(),
      onHover: vi.fn(),
    })
    const observer = FakeResizeObserver.instances[0]!

    // Width is settled; the canvas then reports an ever-growing height — the
    // ECharts resize-feedback loop the sidebar animation triggers.
    observer.resize({ width: 640, height: 300 })
    observer.resize({ width: 640, height: 320 })
    observer.resize({ width: 640, height: 340 })
    observer.resize({ width: 640, height: 360 })

    // Only the first, non-inflated height is applied; the growth is suppressed,
    // so the chart converges rather than climbing without bound.
    expect(chart.resize.mock.calls.map((call) => call[0] as { width: number; height: number })).toEqual([{ width: 640, height: 300 }])

    // A width change (sidebar toggling the layout) is always honored so the
    // chart still fits its new column.
    observer.resize({ width: 520, height: 300 })
    expect(chart.resize).toHaveBeenLastCalledWith({ width: 520, height: 300 })

    // A genuine shrink is honored too — only self-inflating growth is ignored.
    observer.resize({ width: 520, height: 260 })
    expect(chart.resize).toHaveBeenLastCalledWith({ width: 520, height: 260 })

    instance.dispose()
  })

  it('rebuilds a bar chart\'s name column when the box stops affording the old one', () => {
    // ECharts settles axis-label layout when the option is built, so resizing
    // alone re-fits the plot while the name allowance stays at the width the
    // chart was built at. A horizontal bar built full-width and then narrowed
    // kept a 260px name column in a 438px canvas: the names took the plot and
    // the bars drew at zero width — the picture the flat cap used to produce.
    const chart = new FakeChart()
    const element = document.createElement('div')
    let clientWidth = 960
    Object.defineProperty(element, 'clientWidth', { get: () => clientWidth })
    document.body.append(element)
    const input = { ...chartInput(), kind: 'hbar' as const }
    const instance = createEChartsAdapter(() => chart as never).mount(element, input, {
      onSelect: vi.fn(),
      onHover: vi.fn(),
    })
    const observer = FakeResizeObserver.instances[0]!
    const nameColumn = () => {
      const option = chart.options.at(-1) as unknown as { yAxis?: { axisLabel?: { width?: number } } }
      return option.yAxis?.axisLabel?.width
    }
    const built = chart.options.length
    expect(nameColumn()).toBe(260)

    // Same allowance either side: a resize that changes no label decision must
    // not put a rebuild on the per-pixel resize path.
    clientWidth = 950
    observer.resize({ width: 950, height: 320 })
    expect(chart.options).toHaveLength(built)

    clientWidth = 520
    observer.resize({ width: 520, height: 320 })
    expect(chart.options.length).toBeGreaterThan(built)
    expect(nameColumn()).toBe(198)

    // Below a phone-width plot the names leave the column altogether and sit
    // above their bars, which is a decision of its own and rebuilds too.
    const columnBuilt = chart.options.length
    clientWidth = 438
    observer.resize({ width: 438, height: 320 })
    expect(chart.options.length).toBeGreaterThan(columnBuilt)
    const narrow = chart.options.at(-1) as unknown as { yAxis?: { axisLabel?: { show?: boolean } } }
    expect(narrow.yAxis?.axisLabel?.show).toBe(false)

    instance.dispose()
  })

  it('rebuilds category tick density when a chart is narrowed or expanded', () => {
    const chart = new FakeChart()
    const element = document.createElement('div')
    let clientWidth = 1200
    Object.defineProperty(element, 'clientWidth', { get: () => clientWidth })
    document.body.append(element)
    const input = chartInput()
    input.frame.rows = Array.from({ length: 12 }, (_, month) => [String(month), `${month + 1}.2026`, month])
    const instance = createEChartsAdapter(() => chart as never).mount(element, input, { onSelect: vi.fn(), onHover: vi.fn() })
    const observer = FakeResizeObserver.instances[0]!
    const stride = () => (chart.options.at(-1) as { xAxis: { axisLabel: { interval: number } } }).xAxis.axisLabel.interval
    observer.resize({ width: clientWidth, height: 320 })
    expect(stride()).toBe(0)
    clientWidth = 360
    observer.resize({ width: clientWidth, height: 320 })
    expect(stride()).toBe(2)
    clientWidth = 1200
    observer.resize({ width: clientWidth, height: 320 })
    expect(stride()).toBe(0)
    instance.dispose()
  })

  it('prints the ticks a width affords, however it was reached', () => {
    const strideAfter = (widths: number[]) => {
      const chart = new FakeChart()
      const element = document.createElement('div')
      let clientWidth = widths[0]!
      Object.defineProperty(element, 'clientWidth', { get: () => clientWidth })
      document.body.append(element)
      const input = chartInput()
      input.frame.rows = Array.from({ length: 12 }, (_, index) => [String(index), `A long category name ${index}`, index])
      const observers = FakeResizeObserver.instances.length
      const instance = createEChartsAdapter(() => chart as never).mount(element, input, { onSelect: vi.fn(), onHover: vi.fn() })
      for (clientWidth of widths) FakeResizeObserver.instances[observers]!.resize({ width: clientWidth, height: 320 })
      instance.dispose()
      return (chart.options.at(-1) as { xAxis: { axisLabel: { interval: number } } }).xAxis.axisLabel.interval
    }
    expect(strideAfter([271])).not.toBe(strideAfter([272]))
    expect(strideAfter([271, 272])).toBe(strideAfter([272]))
  })

  it('grows with the rows of a ranked list, once per change', () => {
    const chart = new FakeChart()
    const element = document.createElement('div')
    document.body.append(element)
    const input = (rows: number) => {
      const next = chartInput()
      return { ...next, kind: 'hbar' as const, frame: { ...next.frame, rows: Array.from({ length: rows }, (_, index) => [String(index), `Row ${index}`, index]) } }
    }
    const instance = createEChartsAdapter(() => chart as never).mount(element, input(12), { onSelect: vi.fn(), onHover: vi.fn() })
    const observer = FakeResizeObserver.instances[0]!
    observer.resize({ width: 640, height: 400 })
    instance.update(input(5))
    observer.resize({ width: 640, height: 260 })
    instance.update(input(12))
    observer.resize({ width: 640, height: 400 })
    expect(chart.resize).toHaveBeenLastCalledWith({ width: 640, height: 400 })
    observer.resize({ width: 640, height: 420 })
    expect(chart.resize).toHaveBeenLastCalledWith({ width: 640, height: 400 })
    instance.dispose()
  })

  it('rebuilds width-dependent labels when a hidden chart becomes visible', () => {
    const chart = new FakeChart()
    const element = document.createElement('div')
    let clientWidth = 0
    Object.defineProperty(element, 'clientWidth', { get: () => clientWidth })
    document.body.append(element)
    const input = chartInput()
    input.frame.rows = Array.from({ length: 12 }, (_, month) => [String(month), `${month + 1}.2026`, month])
    const instance = createEChartsAdapter(() => chart as never).mount(element, input, { onSelect: vi.fn(), onHover: vi.fn() })
    const stride = () => (chart.options.at(-1) as { xAxis: { axisLabel: { interval: number } } }).xAxis.axisLabel.interval
    expect(stride()).toBe(11)
    clientWidth = 1200
    FakeResizeObserver.instances[0]!.resize({ width: clientWidth, height: 320 })
    expect(stride()).toBe(0)
    instance.dispose()
  })

  it('rebuilds centralized theme options when CSS variables change', async () => {
    const chart = new FakeChart()
    const root = document.createElement('div')
    root.className = 'lens-root'
    root.dataset.theme = 'light'
    root.style.setProperty('--lens-text', '#111111')
    const element = document.createElement('div')
    root.append(element)
    document.body.append(root)
    const instance = createEChartsAdapter(() => chart as never).mount(element, chartInput(), {
      onSelect: vi.fn(),
      onHover: vi.fn(),
    })

    expect(chart.options[0]?.textStyle).toMatchObject({ color: '#111111' })
    root.dataset.theme = 'dark'
    root.style.setProperty('--lens-text', '#eeeeee')

    await waitFor(() => expect(chart.options.at(-1)?.textStyle).toMatchObject({ color: '#eeeeee' }))
    expect(chart.options.length).toBeGreaterThan(1)
    instance.dispose()
  })

  it('rebuilds dark theme fallbacks when the root dark class changes', async () => {
    const chart = new FakeChart()
    const root = document.createElement('div')
    root.className = 'lens-root'
    const element = document.createElement('div')
    root.append(element)
    document.body.append(root)
    const instance = createEChartsAdapter(() => chart as never).mount(element, chartInput(), {
      onSelect: vi.fn(),
      onHover: vi.fn(),
    })

    expect(chart.options[0]?.textStyle).toMatchObject({ color: '#334155' })
    root.classList.add('dark')

    await waitFor(() => expect(chart.options.at(-1)?.textStyle).toMatchObject({ color: '#e2e8f0' }))
    instance.dispose()
  })

  it('restyles a selection in place without replacing the series or re-running entrance animation', () => {
    const chart = new FakeChart()
    const element = document.createElement('div')
    document.body.append(element)
    const base = chartInput()
    const instance = createEChartsAdapter(() => chart as never).mount(element, base, {
      onSelect: vi.fn(),
      onHover: vi.fn(),
    })

    // Only the selected mark changes; every other input reference is identical.
    instance.update({ ...base, selectedKey: 'stable/key' })

    expect(chart.options).toHaveLength(2)
    // A selection-only change merges in place — no series-replacing merge.
    expect(chart.mergeOptions[1]).toEqual({ notMerge: false })
    expect(chart.mergeOptions[1]?.replaceMerge).toBeUndefined()
    // The restyle suppresses animation, so the outline appears without the
    // series tearing down and re-entering.
    expect((chart.options[1] as { animation?: boolean }).animation).toBe(false)
    // The first paint still animated normally.
    expect((chart.options[0] as { animation?: boolean }).animation).toBe(true)
    expect(chart.dispose).not.toHaveBeenCalled()
    instance.dispose()
  })

  it('replaces shrinking series and axes without disposing the chart', () => {
    const chart = new FakeChart()
    const element = document.createElement('div')
    document.body.append(element)
    const instance = createEChartsAdapter(() => chart as never).mount(element, multiSeriesInput(['Revenue', 'Cost', 'Profit']), {
      onSelect: vi.fn(),
      onHover: vi.fn(),
    })

    instance.update(multiSeriesInput(['Revenue']))

    expect(chart.options).toHaveLength(2)
    expect(chart.mergeOptions).toHaveLength(2)
    expect(chart.mergeOptions[1]).toEqual({
      notMerge: false,
      replaceMerge: ['series', 'xAxis', 'yAxis'],
    })
    expect(chart.options[0]?.series).toHaveLength(3)
    expect(chart.options[1]?.series).toHaveLength(1)
    expect(chart.options[1]?.series).toMatchObject([{ name: 'Revenue' }])
    expect(chart.dispose).not.toHaveBeenCalled()
    instance.dispose()
  })

  // A tooltip that outlives the pointer is worse than no tooltip: it keeps
  // asserting a number about whatever it happens to be covering. ECharts only
  // hides it from events over the canvas, so every way of leaving the chart
  // without crossing that canvas has to be closed here.
  describe('tooltip dismissal', () => {
    function mountInScroller() {
      const chart = new FakeChart()
      const scroller = document.createElement('div')
      scroller.style.overflowY = 'auto'
      const element = document.createElement('div')
      scroller.append(element)
      document.body.append(scroller)
      const instance = createEChartsAdapter(() => chart as never).mount(element, chartInput(), {
        onSelect: vi.fn(),
        onHover: vi.fn(),
      })
      const hideCalls = () => chart.dispatchAction.mock.calls
        .filter((call) => (call[0] as { type?: string } | undefined)?.type === 'hideTip').length
      return { chart, scroller, element, instance, hideCalls }
    }

    it('hides the tooltip when the pointer leaves, the page scrolls, or the tab goes away', () => {
      const { scroller, element, instance, hideCalls } = mountInScroller()

      element.dispatchEvent(new MouseEvent('mouseleave'))
      expect(hideCalls()).toBe(1)

      // The dashboard scrolls an inner container, not the document — this is
      // the case that stranded tooltips mid-page.
      scroller.dispatchEvent(new Event('scroll'))
      expect(hideCalls()).toBe(2)

      window.dispatchEvent(new Event('scroll'))
      expect(hideCalls()).toBe(3)

      document.dispatchEvent(new Event('visibilitychange'))
      expect(hideCalls()).toBe(4)

      window.dispatchEvent(new Event('blur'))
      expect(hideCalls()).toBe(5)

      instance.dispose()
    })

    it('stops listening once disposed so a torn-down chart cannot be poked', () => {
      const { chart, scroller, element, instance, hideCalls } = mountInScroller()

      instance.dispose()
      const afterDispose = hideCalls()
      expect(chart.dispose).toHaveBeenCalledOnce()

      element.dispatchEvent(new MouseEvent('mouseleave'))
      scroller.dispatchEvent(new Event('scroll'))
      window.dispatchEvent(new Event('blur'))
      expect(hideCalls()).toBe(afterDispose)
    })
  })
})

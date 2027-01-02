import { cleanup, fireEvent, render, screen, waitFor } from '@solidjs/testing-library'
import { afterEach, describe, expect, it, vi } from 'vitest'
import fixture from '../../fixtures/small.json'
import { parseDocument } from '../contract'
import { DashboardPanels } from '../DashboardPanels'
import { DashboardRuntimeProvider, DocumentProvider } from '../runtime'
import * as runtime from '../runtime'
import { menuOffset, menuPlacement, menuRoom, menuShift } from './useMenuButton'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('PanelExportMenu', () => {
  it('offers XLSX, PNG, and SVG for an individual panel', async () => {
    const document_ = parseDocument({ ...fixture, endpoints: { ...fixture.endpoints, export: '/lens/export' } })
    render(() =>
      <DocumentProvider initialDocument={document_}>
        <DashboardRuntimeProvider locale="en">{() => (<>(
          <DashboardPanels />
          )</>)}</DashboardRuntimeProvider>
      </DocumentProvider>,
    )

    fireEvent.click((await screen.findAllByRole('button', { name: 'Export panel' }))[0]!)
    expect(screen.getAllByRole('button', { name: 'Export panel' })[0]).toHaveClass('lens-panel-export-button')
    expect(screen.getByRole('menuitem', { name: 'Data (XLSX)' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Image (PNG)' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Image (SVG)' })).toBeInTheDocument()
  })

  it('supports keyboard navigation and returns focus to the trigger on Escape', async () => {
    const document_ = parseDocument({ ...fixture, endpoints: { ...fixture.endpoints, export: '/lens/export' } })
    render(() =>
      <DocumentProvider initialDocument={document_}>
        <DashboardRuntimeProvider locale="en">{() => (<>(
          <DashboardPanels />
          )</>)}</DashboardRuntimeProvider>
      </DocumentProvider>,
    )

    const trigger = (await screen.findAllByRole('button', { name: 'Export panel' }))[0]!
    fireEvent.click(trigger)
    const data = screen.getByRole('menuitem', { name: 'Data (XLSX)' })
    const png = screen.getByRole('menuitem', { name: 'Image (PNG)' })
    await waitFor(() => expect(data).toHaveFocus())
    fireEvent.keyDown(data, { key: 'ArrowDown' })
    expect(png).toHaveFocus()
    fireEvent.keyDown(png, { key: 'End' })
    expect(screen.getByRole('menuitem', { name: 'Image (SVG)' })).toHaveFocus()
    fireEvent.keyDown(screen.getByRole('menuitem', { name: 'Image (SVG)' }), { key: 'Home' })
    expect(data).toHaveFocus()
    fireEvent.keyDown(data, { key: 'Escape' })
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
  })

  it('unmounts the open menu before capturing the panel image', async () => {
    const capture = vi.spyOn(runtime, 'downloadPanelImage').mockImplementation(() => {
      expect(screen.queryByRole('menu')).not.toBeInTheDocument()
      return Promise.resolve()
    })
    const document_ = parseDocument({ ...fixture, endpoints: { ...fixture.endpoints, export: '/lens/export' } })
    render(() =>
      <DocumentProvider initialDocument={document_}>
        <DashboardRuntimeProvider locale="en">{() => (<>(<DashboardPanels />)</>)}</DashboardRuntimeProvider>
      </DocumentProvider>,
    )
    fireEvent.click((await screen.findAllByRole('button', { name: 'Export panel' }))[0]!)
    fireEvent.click(screen.getByRole('menuitem', { name: 'Image (PNG)' }))
    await waitFor(() => expect(capture).toHaveBeenCalled())
  })
})

describe('menu placement', () => {
  const viewport = { width: 1280, height: 900 }
  const menu = { width: 200, height: 120 }

  it('keeps a menu on the trigger edge it prefers when there is room', () => {
    const trigger = { left: 600, right: 640, top: 100, bottom: 128 }
    expect(menuPlacement(trigger, menu, viewport, 'start')).toEqual({ side: 'down', align: 'start' })
    expect(menuPlacement(trigger, menu, viewport, 'end')).toEqual({ side: 'down', align: 'end' })
  })

  it('flips upward rather than running an item below the fold', () => {
    // The daily-revenue case: the trigger sits low enough that the third item
    // would land past the viewport's bottom edge.
    const trigger = { left: 600, right: 640, top: 820, bottom: 848 }
    expect(menuPlacement(trigger, menu, viewport, 'end').side).toBe('up')
  })

  it('takes the other edge when the preferred one leaves the viewport', () => {
    expect(menuPlacement({ left: 1200, right: 1240, top: 100, bottom: 128 }, menu, viewport, 'start').align)
      .toBe('end')
    expect(menuPlacement({ left: 20, right: 60, top: 100, bottom: 128 }, menu, viewport, 'end').align)
      .toBe('start')
  })

  it('opens a menu taller than both sides where there is more room, and keeps it on screen', () => {
    const tall = { width: 200, height: 600 }
    for (const [trigger, side] of [
      [{ left: 600, right: 640, top: 380, bottom: 408 }, 'down'],
      [{ left: 600, right: 640, top: 500, bottom: 528 }, 'up'],
    ] as const) {
      const placement = menuPlacement(trigger, tall, viewport, 'end')
      expect(placement.side).toBe(side)
      const room = menuRoom({ top: trigger.top, bottom: trigger.bottom }, viewport, side)
      const { top } = menuOffset(trigger, { ...tall, height: room }, placement, 0)
      expect(top).toBeGreaterThanOrEqual(8)
      expect(top + room).toBeLessThanOrEqual(viewport.height - 8)
      // Once capped, the menu measures as its room and has to stay on its side.
      expect(menuPlacement(trigger, { ...tall, height: room }, viewport, 'end').side).toBe(side)
    }
  })

  it('resolves the placement to viewport coordinates the portal can use', () => {
    const trigger = { left: 600, right: 640, top: 100, bottom: 128 }
    expect(menuOffset(trigger, menu, { side: 'down', align: 'end' }, 0)).toEqual({ left: 440, top: 132 })
    expect(menuOffset(trigger, menu, { side: 'down', align: 'start' }, 0)).toEqual({ left: 600, top: 132 })
    expect(menuOffset(trigger, menu, { side: 'up', align: 'start' }, 0)).toEqual({ left: 600, top: -24 })
  })

  it('places a chart toolbar menu inside the viewport, not inside the card that clipped it', () => {
    // The reported case: a chart panel's own toolbar sits 16px inside a card
    // whose left edge is at 143. The menu is right-aligned to that trigger, so
    // in the flow it started 116px outside the card and the card sliced it.
    const trigger = { left: 159, right: 187, top: 743, bottom: 771 }
    const placement = menuPlacement(trigger, menu, viewport, 'end')
    const offset = menuOffset(trigger, menu, placement, menuShift(trigger, menu, viewport, placement.align))
    expect(offset.left).toBeGreaterThanOrEqual(8)
    expect(offset.left + menu.width).toBeLessThanOrEqual(viewport.width - 8)
  })
  it('folds export and expand into one «⋯» menu when the tile header is narrow', async () => {
    const observers: Array<() => void> = []
    class FakeObserver {
      constructor(callback: () => void) { observers.push(callback) }
      observe() {}
      disconnect() {}
      unobserve() {}
    }
    vi.stubGlobal('ResizeObserver', FakeObserver)
    const widthSpy = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(150)
    const document_ = parseDocument({ ...fixture, endpoints: { ...fixture.endpoints, export: '/lens/export' } })
    render(() =>
      <DocumentProvider initialDocument={document_}>
        <DashboardRuntimeProvider locale="en">{() => <DashboardPanels />}</DashboardRuntimeProvider>
      </DocumentProvider>,
    )

    const trigger = await screen.findByRole('button', { name: 'Panel actions' })
    expect(screen.queryByRole('button', { name: 'Export panel' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Expand panel' })).not.toBeInTheDocument()
    fireEvent.click(trigger)
    expect(screen.getByRole('menuitem', { name: 'Image (PNG)' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Expand panel' })).toBeInTheDocument()

    widthSpy.mockReturnValue(420)
    observers.forEach((callback) => callback())
    expect(await screen.findByRole('button', { name: 'Expand panel' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Export panel' })).toBeInTheDocument()
    vi.unstubAllGlobals()
  })
})

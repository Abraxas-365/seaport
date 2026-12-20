import { describe, expect, it } from "vitest"

import { addWheel, clampZoom, isTap, maxZoom, movePinch, startPinch, tapSlop, tapTime } from "./touch"

describe("isTap", () => {
  it("is a short touch that barely moves", () => {
    expect(isTap({ x: 10, y: 10 }, { x: 13, y: 14 }, 120)).toBe(true)
    expect(isTap({ x: 10, y: 10 }, { x: 10 + tapSlop + 1, y: 10 }, 120)).toBe(false)
    expect(isTap({ x: 10, y: 10 }, { x: 10, y: 10 }, tapTime + 1)).toBe(false)
  })
})

describe("pinch", () => {
  const origin = { x: 0, y: 100 }

  it("keeps the point under the fingers while it zooms", () => {
    // Fingers 100 px apart around (200, 300) of the screen, view at zoom 1, unscrolled.
    const p = startPinch({ x: 150, y: 300 }, { x: 250, y: 300 }, 1, { x: 0, y: 0 }, origin)
    expect(p.content).toEqual({ x: 200, y: 200 })
    // They spread to 200 px apart, same midpoint: zoom 2, the content point
    // (400, 400 at zoom 2) still under (200, 200) of the view.
    const m = movePinch(p, { x: 100, y: 300 }, { x: 300, y: 300 }, origin)
    expect(m.zoom).toBe(2)
    expect(m.scroll).toEqual({ x: 200, y: 200 })
  })

  it("pans with two fingers at the same zoom", () => {
    const p = startPinch({ x: 100, y: 200 }, { x: 200, y: 200 }, 2, { x: 300, y: 0 }, origin)
    const m = movePinch(p, { x: 50, y: 200 }, { x: 150, y: 200 }, origin)
    expect(m.zoom).toBe(2)
    expect(m.scroll.x).toBe(350)
  })

  it("stays within the zoom range and never scrolls past the start", () => {
    expect(clampZoom(0.2)).toBe(1)
    expect(clampZoom(99)).toBe(maxZoom)
    const p = startPinch({ x: 0, y: 100 }, { x: 100, y: 100 }, 1, { x: 0, y: 0 }, origin)
    const m = movePinch(p, { x: 40, y: 100 }, { x: 60, y: 100 }, origin)
    expect(m.zoom).toBe(1)
    expect(m.scroll.x).toBeGreaterThanOrEqual(0)
    expect(m.scroll.y).toBeGreaterThanOrEqual(0)
  })
})

describe("addWheel", () => {
  it("adds the deltas up and keeps the newest place and keys", () => {
    const a = { x: 1, y: 2, deltaX: 3, deltaY: 10, modifiers: 0 }
    expect(addWheel(null, a)).toEqual(a)
    expect(addWheel(a, { x: 5, y: 6, deltaX: -1, deltaY: 20, modifiers: 8 })).toEqual({ x: 5, y: 6, deltaX: 2, deltaY: 30, modifiers: 8 })
  })
})

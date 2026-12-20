// Touch on the browser viewer (a phone opening a takeover link): one
// finger taps (a click) or drags (scrolls the page in the slot's browser);
// two fingers pinch to zoom the view here, without touching the page.
// The geometry is pure so it is tested apart from the pointer events.

export interface Point {
  x: number
  y: number
}

/** The view's zoom range (1 = the frame fits the viewer's width). */
export const minZoom = 1
export const maxZoom = 4

/** How far (CSS px) a finger may move and still tap. */
export const tapSlop = 10
/** How long (ms) a tap may last; a longer touch does nothing. */
export const tapTime = 600

export function distance(a: Point, b: Point): number {
  return Math.hypot(a.x - b.x, a.y - b.y)
}

export function midpoint(a: Point, b: Point): Point {
  return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
}

export function clampZoom(z: number): number {
  return Math.min(maxZoom, Math.max(minZoom, z))
}

/** Whether a touch that went from start to end in ms is a tap. */
export function isTap(start: Point, end: Point, ms: number): boolean {
  return distance(start, end) <= tapSlop && ms <= tapTime
}

/**
 * A pinch in progress: the zoom and the fingers' distance when it began,
 * and the content point under their midpoint (in zoom-1 pixels of the
 * scrolled view), which stays under the fingers while they move.
 */
export interface Pinch {
  zoom: number
  dist: number
  content: Point
}

/**
 * Starts a pinch. Points are client coordinates; origin is the scrolling
 * view's top-left corner, scroll its scroll offset.
 */
export function startPinch(a: Point, b: Point, zoom: number, scroll: Point, origin: Point): Pinch {
  const mid = midpoint(a, b)
  return {
    zoom,
    dist: Math.max(distance(a, b), 1),
    content: { x: (scroll.x + mid.x - origin.x) / zoom, y: (scroll.y + mid.y - origin.y) / zoom },
  }
}

/** The zoom and scroll offset that keep the pinch's content point under the fingers. */
export function movePinch(p: Pinch, a: Point, b: Point, origin: Point): { zoom: number; scroll: Point } {
  const zoom = clampZoom((p.zoom * distance(a, b)) / p.dist)
  const mid = midpoint(a, b)
  return {
    zoom,
    scroll: { x: Math.max(0, p.content.x * zoom - (mid.x - origin.x)), y: Math.max(0, p.content.y * zoom - (mid.y - origin.y)) },
  }
}

/** A mouseWheel's parameters (CDP Input.dispatchMouseEvent). */
export interface Wheel {
  x: number
  y: number
  deltaX: number
  deltaY: number
  modifiers: number
}

/** Wheels waiting to be sent, as one: the deltas add up, the newest place and keys win. */
export function addWheel(pending: Wheel | null, w: Wheel): Wheel {
  return pending ? { ...w, deltaX: pending.deltaX + w.deltaX, deltaY: pending.deltaY + w.deltaY } : w
}

/**
 * Whether the page's focused element takes typing (Runtime.evaluate in the
 * slot's page, after a tap): then the phone's keyboard opens. A frame of
 * another site (a sign-in widget) counts, since its field can't be seen
 * from the page. A takeover link's viewer may run this script only
 * (hosting.EditableFocus, which must stay the same text).
 */
export const editableFocus = `(() => {
  let e = document.activeElement
  while (e && e.shadowRoot && e.shadowRoot.activeElement) e = e.shadowRoot.activeElement
  if (!e) return false
  if (e.isContentEditable) return true
  const t = e.tagName
  if (t === "TEXTAREA" || t === "IFRAME" || t === "SELECT") return t !== "SELECT"
  if (t !== "INPUT") return false
  return !["button", "checkbox", "radio", "submit", "reset", "file", "image", "color", "range", "hidden"].includes(e.type)
})()`

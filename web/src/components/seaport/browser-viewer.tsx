import * as React from "react"
import {
  ArrowLeft,
  ArrowRight,
  AppWindow,
  Cookie as CookieIcon,
  ExternalLink,
  Hand,
  Keyboard,
  Lock,
  Plus,
  RotateCw,
  ShieldAlert,
  Trash2,
  X,
  ZoomOut,
} from "lucide-react"

import { CDPClient, groupCookies, pickPage, keyParams, modifiers, mouseButtons, refusedSignIn, type Cookie, type CookieSite, type PageTarget } from "@/lib/cdp"
import { api } from "@/lib/api"
import { formatRelative } from "@/lib/format"
import { addWheel, distance, editableFocus, isTap, movePinch, startPinch, tapSlop, type Pinch, type Point, type Wheel } from "@/lib/touch"
import { useCrew, useEndTakeover, useNow } from "@/lib/hooks"
import type { LibraryAgent, Slot, TakeoverKind } from "@/lib/types"
import { cn } from "@/lib/utils"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { Mono } from "./layout"
import { StatusBadge } from "./status"

/** The screencast's largest size (the page area of the browser's window is about 1280×800). */
const width = 1280
const height = 800

type Phase = "connecting" | "live" | "closed"

/** A touch gesture in progress on the screen (see lib/touch.ts). */
type Gesture = { kind: "tap" | "scroll"; start: Point; at: number; last: Point } | { kind: "pinch"; pinch: Pinch } | null

/**
 * The browser viewer: watches a slot's managed browser live (a CDP
 * screencast) and lets the person drive it (mouse, keyboard, address bar,
 * tabs) to sign in to sites for the agent. While the agent works a
 * delivery, the view is read-only until the person takes the control.
 */
export function BrowserViewer({
  agent,
  slot,
  startUrl,
  onClose,
  className,
}: {
  agent: LibraryAgent
  slot: Slot
  /** Opened in a new tab once connected (a login request's site). */
  startUrl?: string
  onClose: () => void
  className?: string
}) {
  const [taken, setTaken] = React.useState(false)
  const crew = useCrew()
  const working = (crew.data?.agents ?? []).some((c) => c.agent_id === agent.id && c.deliveries.length > 0)
  const readOnly = working && !taken
  return (
    <BrowserScreen
      socket={api.browserSocket(agent.id, slot.index)}
      title={
        <>
          Navegador de <Mono>{`${agent.name}-${slot.index}`}</Mono>
        </>
      }
      startUrl={startUrl}
      readOnly={readOnly}
      onTake={() => setTaken(true)}
      onClose={onClose}
      className={className}
    />
  )
}

/**
 * The screen of a slot's browser over a CDP WebSocket (the admin viewer's,
 * or a takeover link's): screencast, mouse, keyboard, touch (a tap clicks,
 * one finger scrolls the page, two pinch and pan the view here), address
 * bar, tabs and the profile's sessions. `fill` makes it take its parent's
 * height (the link's full-screen page).
 */
export function BrowserScreen({
  socket,
  title,
  startUrl,
  readOnly = false,
  onTake,
  onClose,
  sessions = true,
  fill = false,
  footer,
  className,
}: {
  /** The viewer's WebSocket URL. */
  socket: string
  title: React.ReactNode
  /** Opened in a new tab once connected (a login request's site). */
  startUrl?: string
  /** The agent works: input waits until the person takes the control (onTake). */
  readOnly?: boolean
  onTake?: () => void
  onClose?: () => void
  /** The Sesiones panel (the profile's cookies). */
  sessions?: boolean
  fill?: boolean
  footer?: React.ReactNode
  className?: string
}) {
  const clientRef = React.useRef<CDPClient | null>(null)
  const client = clientRef.current
  const [phase, setPhase] = React.useState<Phase>("connecting")
  const [reason, setReason] = React.useState("")
  const [pages, setPages] = React.useState<PageTarget[]>([])
  const [page, setPage] = React.useState<{ targetId: string; sessionId: string } | null>(null)
  const [frame, setFrame] = React.useState<string>("")
  // The page's CSS size the frames show (Page.screencastFrame metadata):
  // input coordinates map to it, whatever the frame's pixels.
  const [size, setSize] = React.useState({ w: width, h: height })
  const [url, setUrl] = React.useState("")
  const [typing, setTyping] = React.useState<string | null>(null)
  // null: panel closed; "loading": open, cookies on their way; else the sites.
  const [sites, setSites] = React.useState<CookieSite[] | "loading" | null>(null)
  // The view's zoom (pinch), and whether a finger drove it (the Teclado button).
  const [zoom, setZoom] = React.useState(1)
  const [touched, setTouched] = React.useState(false)
  const viewRef = React.useRef<HTMLDivElement>(null)
  const canvasRef = React.useRef<HTMLDivElement>(null)
  const sinkRef = React.useRef<HTMLTextAreaElement>(null)
  const touches = React.useRef(new Map<number, Point>())
  const gesture = React.useRef<Gesture>(null)
  const wantScroll = React.useRef<Point | null>(null)
  const lastPress = React.useRef({ at: 0, x: 0, y: 0, count: 0 })
  // Wheel events come faster than the browser answers (a drag, a
  // trackpad): one is in flight at a time and the rest add up meanwhile.
  const wheelQueue = React.useRef<{ busy: boolean; next: Wheel | null }>({ busy: false, next: null })

  // Connect once; the client lives as long as the screen.
  React.useEffect(() => {
    const c = new CDPClient(socket)
    clientRef.current = c
    let cancelled = false
    c.ready
      .then(async () => {
        if (cancelled) return
        setPhase("live") // re-renders with clientRef.current set
        const list = await c.pages()
        if (cancelled) return
        setPages(list)
        const first = startUrl ? await c.newPage(startUrl) : (pickPage(list)?.targetId ?? (await c.newPage()))
        await attach(c, first)
      })
      .catch((err: Error) => {
        setReason(err.message)
        setPhase("closed")
      })
    c.closed.then((r) => {
      if (cancelled) return
      setReason(r)
      setPhase("closed")
    })
    return () => {
      cancelled = true
      c.close()
      clientRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [socket])

  async function attach(c: CDPClient, targetId: string) {
    const sessionId = await c.attach(targetId)
    await c.send("Page.enable", {}, sessionId)
    await startScreencast(c, sessionId)
    setPage({ targetId, sessionId })
    const info = (await c.send("Target.getTargetInfo", { targetId })) as { targetInfo: PageTarget }
    setUrl(info.targetInfo.url === "about:blank" ? "" : info.targetInfo.url)
  }
  function startScreencast(c: CDPClient, sessionId: string) {
    return c.send("Page.startScreencast", { format: "jpeg", quality: 70, maxWidth: width, maxHeight: height, everyNthFrame: 1 }, sessionId)
  }

  // Frames, navigations and target changes.
  React.useEffect(() => {
    if (!client || !page) return
    return client.on((ev) => {
      if (ev.method === "Page.screencastFrame" && ev.sessionId === page.sessionId) {
        setFrame(`data:image/jpeg;base64,${ev.params.data as string}`)
        const m = ev.params.metadata as { deviceWidth: number; deviceHeight: number } | undefined
        if (m && m.deviceWidth > 0 && m.deviceHeight > 0)
          setSize((s) => (s.w === m.deviceWidth && s.h === m.deviceHeight ? s : { w: m.deviceWidth, h: m.deviceHeight }))
        client.send("Page.screencastFrameAck", { sessionId: ev.params.sessionId }, page.sessionId).catch(() => {})
      } else if (ev.method === "Page.frameNavigated" && ev.sessionId === page.sessionId) {
        const f = ev.params.frame as { parentId?: string; url: string }
        if (f.parentId) return
        setUrl(f.url === "about:blank" ? "" : f.url)
        // A navigation to another site swaps the page's renderer, and the
        // screencast stays on the old one (white until the tab changes):
        // start it again on every main-frame navigation.
        client
          .send("Page.stopScreencast", {}, page.sessionId)
          .then(() => startScreencast(client, page.sessionId))
          .catch(() => {})
      } else if (ev.method === "Target.targetCreated" || ev.method === "Target.targetDestroyed" || ev.method === "Target.targetInfoChanged") {
        client.pages().then(setPages).catch(() => {})
      }
    })
  }, [client, page])
  React.useEffect(() => {
    if (!client || phase !== "live") return
    client.send("Target.setDiscoverTargets", { discover: true }).catch(() => {})
  }, [client, phase])

  // A pinch's scroll applies once the zoomed canvas is laid out.
  React.useLayoutEffect(() => {
    const view = viewRef.current
    if (view && wantScroll.current) view.scrollTo({ left: wantScroll.current.x, top: wantScroll.current.y })
    wantScroll.current = null
  }, [zoom])

  const switchPage = async (targetId: string) => {
    if (!client || !page) return
    await client.send("Page.stopScreencast", {}, page.sessionId).catch(() => {})
    await client.send("Target.detachFromTarget", { sessionId: page.sessionId }).catch(() => {})
    await client.send("Target.activateTarget", { targetId }).catch(() => {})
    await attach(client, targetId)
  }
  const navigate = async (to: string) => {
    if (!client || !page) return
    const target = /^[a-z]+:\/\//i.test(to) ? to : `https://${to}`
    setTyping(null)
    await client.send("Page.navigate", { url: target }, page.sessionId).catch(() => {})
  }
  // A client point → the page's CSS pixels (the zoomed canvas's rect).
  const point = (p: Point) => {
    const r = canvasRef.current!.getBoundingClientRect()
    return { x: Math.round(((p.x - r.left) / r.width) * size.w), y: Math.round(((p.y - r.top) / r.height) * size.h) }
  }
  const dispatchMouse = (params: Record<string, unknown>) => {
    if (!client || !page || readOnly) return Promise.resolve()
    return client.send("Input.dispatchMouseEvent", params, page.sessionId).then(
      () => {},
      () => {},
    )
  }
  const mouse = (type: "mousePressed" | "mouseReleased" | "mouseMoved", e: React.PointerEvent, clicks = 0) => {
    const { x, y } = point({ x: e.clientX, y: e.clientY })
    void dispatchMouse({
      type,
      x,
      y,
      button: type === "mouseMoved" ? "none" : (mouseButtons[e.button] ?? "left"),
      buttons: e.buttons,
      clickCount: clicks,
      modifiers: modifiers(e),
    })
  }
  // Pointer events carry no click count (detail is 0): a press close in
  // time and place to the last one counts up (double click selects a word).
  const clickCount = (e: React.PointerEvent) => {
    const l = lastPress.current
    const count = e.timeStamp - l.at < 500 && Math.abs(e.clientX - l.x) < 5 && Math.abs(e.clientY - l.y) < 5 ? l.count + 1 : 1
    lastPress.current = { at: e.timeStamp, x: e.clientX, y: e.clientY, count }
    return count
  }
  const scrollBy = (w: Wheel) => {
    const q = wheelQueue.current
    if (q.busy) {
      q.next = addWheel(q.next, w)
      return
    }
    q.busy = true
    void dispatchMouse({ type: "mouseWheel", ...w }).then(() => {
      q.busy = false
      const next = q.next
      q.next = null
      if (next) scrollBy(next)
    })
  }
  const wheel = (e: React.WheelEvent) => {
    const { x, y } = point({ x: e.clientX, y: e.clientY })
    scrollBy({ x, y, deltaX: e.deltaX, deltaY: e.deltaY, modifiers: modifiers(e) })
  }
  const key = (type: "keyDown" | "keyUp", e: React.KeyboardEvent) => {
    if (!client || !page || readOnly) return
    client.send("Input.dispatchKeyEvent", keyParams(e, type), page.sessionId).catch(() => {})
  }
  // Stable between frames: KeySink listens with it.
  const press = React.useCallback(
    (k: "Backspace" | "Enter") => {
      if (!client || !page || readOnly) return
      const code = k === "Backspace" ? 8 : 13
      const base = { key: k, code: k, windowsVirtualKeyCode: code, nativeVirtualKeyCode: code }
      client
        .send("Input.dispatchKeyEvent", { type: "keyDown", ...base, ...(k === "Enter" ? { text: "\r" } : {}) }, page.sessionId)
        .then(() => client.send("Input.dispatchKeyEvent", { type: "keyUp", ...base }, page.sessionId))
        .catch(() => {})
    },
    [client, page, readOnly],
  )
  const insert = (text: string) => {
    if (!client || !page || readOnly) return
    client.send("Input.insertText", { text }, page.sessionId).catch(() => {})
  }

  // Touch: a tap clicks, then opens the phone's keyboard when the page's
  // focus takes text (and closes it otherwise).
  const tap = async (p: Point) => {
    if (!client || !page || readOnly) return
    const { x, y } = point(p)
    await dispatchMouse({ type: "mousePressed", x, y, button: "left", buttons: 1, clickCount: 1 })
    await dispatchMouse({ type: "mouseReleased", x, y, button: "left", buttons: 0, clickCount: 1 })
    const res = (await client
      .send("Runtime.evaluate", { expression: editableFocus, returnByValue: true }, page.sessionId)
      .catch(() => null)) as { result?: { value?: unknown } } | null
    if (res?.result?.value === true) sinkRef.current?.focus({ preventScroll: true })
    else sinkRef.current?.blur()
  }
  const viewAt = () => {
    const v = viewRef.current!
    const r = v.getBoundingClientRect()
    return { origin: { x: r.left, y: r.top }, scroll: { x: v.scrollLeft, y: v.scrollTop } }
  }
  const pinchTo = (a: Point, b: Point, p: Pinch) => {
    const next = movePinch(p, a, b, viewAt().origin)
    if (next.zoom === zoom) viewRef.current?.scrollTo({ left: next.scroll.x, top: next.scroll.y })
    else {
      wantScroll.current = next.scroll
      setZoom(next.zoom)
    }
  }
  const touchDown = (e: React.PointerEvent) => {
    setTouched(true)
    const p = { x: e.clientX, y: e.clientY }
    touches.current.set(e.pointerId, p)
    if (touches.current.size === 1) gesture.current = { kind: "tap", start: p, at: e.timeStamp, last: p }
    else if (touches.current.size === 2) {
      const [a, b] = [...touches.current.values()]
      const { origin, scroll } = viewAt()
      gesture.current = { kind: "pinch", pinch: startPinch(a, b, zoom, scroll, origin) }
    } else gesture.current = null
  }
  const touchMove = (e: React.PointerEvent) => {
    if (!touches.current.has(e.pointerId)) return
    const p = { x: e.clientX, y: e.clientY }
    touches.current.set(e.pointerId, p)
    const g = gesture.current
    if (!g) return
    if (g.kind === "pinch") {
      const [a, b] = [...touches.current.values()]
      if (a && b) pinchTo(a, b, g.pinch)
      return
    }
    if (g.kind === "tap" && distance(g.start, p) > tapSlop) g.kind = "scroll"
    if (g.kind !== "scroll") return
    // The finger drags the page: scroll it the other way, in page pixels.
    const r = canvasRef.current!.getBoundingClientRect()
    const scale = size.w / r.width
    const at = point(g.start)
    scrollBy({ x: at.x, y: at.y, deltaX: (g.last.x - p.x) * scale, deltaY: (g.last.y - p.y) * scale, modifiers: 0 })
    g.last = p
  }
  const touchUp = (e: React.PointerEvent, cancelled: boolean) => {
    if (!touches.current.delete(e.pointerId)) return
    const g = gesture.current
    if (!cancelled && g?.kind === "tap" && isTap(g.start, { x: e.clientX, y: e.clientY }, e.timeStamp - g.at)) void tap(g.start)
    // A pinch that loses a finger ends; the other finger does nothing.
    if (g?.kind === "pinch" || touches.current.size === 0) gesture.current = null
  }

  const loadSites = async () => {
    if (!client) return
    const res = (await client.send("Storage.getCookies")) as { cookies: Cookie[] }
    setSites(groupCookies(res.cookies))
  }
  // The browser target has no deleteCookies; Network.deleteCookies on any
  // page's session deletes from the profile's shared jar.
  const forget = async (site: CookieSite) => {
    if (!client || !page) return
    await Promise.all(
      site.cookies.map((c) =>
        client.send("Network.deleteCookies", { name: c.name, domain: c.domain, path: c.path }, page.sessionId).catch(() => {}),
      ),
    )
    await loadSites()
  }

  return (
    <div className={cn("flex flex-col overflow-hidden rounded-xl border bg-card", fill && "h-full", className)}>
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
        <AppWindow className="size-4 text-muted-foreground" />
        <span className="text-sm font-medium">{title}</span>
        {phase === "connecting" && <StatusBadge tone="info">Conectando…</StatusBadge>}
        {phase === "live" && <StatusBadge tone={readOnly ? "warning" : "success"}>{readOnly ? "El agente trabaja" : "En vivo"}</StatusBadge>}
        {phase === "closed" && <StatusBadge tone="neutral">Cerrado</StatusBadge>}
        <span className="ml-auto flex items-center gap-1">
          {phase === "live" && readOnly && onTake && (
            <Button size="sm" variant="outline" onClick={onTake}>
              <Hand /> Tomar el control
            </Button>
          )}
          {phase === "live" && touched && !readOnly && (
            <Button
              size="sm"
              variant="ghost"
              // Synchronous in the tap: the only way some phones open the keyboard.
              onClick={() => sinkRef.current?.focus({ preventScroll: true })}
            >
              <Keyboard /> Teclado
            </Button>
          )}
          {zoom > 1 && (
            <Button size="sm" variant="ghost" aria-label="Quitar el zoom" onClick={() => setZoom(1)}>
              <ZoomOut />
            </Button>
          )}
          {sessions && (
            <Button
              size="sm"
              variant="ghost"
              disabled={phase !== "live"}
              onClick={() => {
                if (sites) setSites(null)
                else {
                  setSites("loading")
                  void loadSites()
                }
              }}
            >
              <CookieIcon /> Sesiones
            </Button>
          )}
          {onClose && (
            <Button size="icon-sm" variant="ghost" aria-label="Cerrar el navegador" onClick={onClose}>
              <X />
            </Button>
          )}
        </span>
      </div>

      {phase === "live" && (
        <div className="flex items-center gap-1 border-b px-2 py-1.5">
          <Button size="icon-sm" variant="ghost" aria-label="Atrás" disabled={readOnly} onClick={() => history(client, page, -1)}>
            <ArrowLeft />
          </Button>
          <Button size="icon-sm" variant="ghost" aria-label="Adelante" disabled={readOnly} onClick={() => history(client, page, 1)}>
            <ArrowRight />
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Recargar"
            disabled={readOnly}
            onClick={() => page && client?.send("Page.reload", {}, page.sessionId).catch(() => {})}
          >
            <RotateCw />
          </Button>
          <form
            className="flex min-w-0 flex-1 items-center gap-1"
            onSubmit={(e) => {
              e.preventDefault()
              if (typing !== null && typing.trim()) navigate(typing.trim())
            }}
          >
            {url.startsWith("https://") && <Lock className="size-3.5 shrink-0 text-success" />}
            <Input
              aria-label="Dirección"
              value={typing ?? url}
              readOnly={readOnly}
              onChange={(e) => setTyping(e.target.value)}
              onBlur={() => setTyping(null)}
              placeholder="Escribe una dirección y pulsa Enter"
              className="h-7 font-mono text-xs"
            />
          </form>
          <Button size="icon-sm" variant="ghost" aria-label="Pestaña nueva" disabled={readOnly} onClick={() => client?.newPage().then((t) => switchPage(t))}>
            <Plus />
          </Button>
        </div>
      )}

      {phase === "live" && pages.length > 1 && (
        <div className="flex gap-1 overflow-x-auto border-b px-2 py-1 scrollbar-thin">
          {pages.map((p) => (
            <button
              key={p.targetId}
              type="button"
              className={cn(
                "max-w-48 truncate rounded-md px-2 py-0.5 text-xs",
                p.targetId === page?.targetId ? "bg-accent text-accent-foreground" : "text-muted-foreground hover:bg-accent/50",
              )}
              title={p.url}
              onClick={() => switchPage(p.targetId)}
            >
              {p.title || p.url || "Nueva pestaña"}
            </button>
          ))}
        </div>
      )}

      {phase === "live" && refusedSignIn(url) && <RefusedSignIn />}

      <div className={cn("flex min-h-0", fill && "flex-1")}>
        {/* The view scrolls the canvas when zoomed (pinch); at zoom 1 it is the canvas's size. */}
        <div
          ref={viewRef}
          // Filling a screen, the view is a size container so the canvas fits
          // it both ways (a phone held either way).
          style={fill ? { containerType: "size" } : { aspectRatio: `${size.w} / ${size.h}` }}
          className={cn("flex min-w-0 flex-1 overflow-auto bg-muted", zoom === 1 && "overflow-hidden")}
        >
          <div
            ref={canvasRef}
            role="application"
            aria-label="Página del navegador"
            style={{
              aspectRatio: `${size.w} / ${size.h}`,
              width: fill ? `min(${zoom * 100}cqw, ${(zoom * 100 * size.w) / size.h}cqh)` : `${zoom * 100}%`,
            }}
            className={cn(
              "relative m-auto shrink-0 touch-none select-none outline-none focus-within:ring-2 focus-within:ring-ring",
              readOnly ? "cursor-not-allowed" : "cursor-default",
            )}
            onPointerDown={(e) => {
              if (e.pointerType === "touch") return touchDown(e)
              sinkRef.current?.focus({ preventScroll: true })
              mouse("mousePressed", e, clickCount(e))
            }}
            onPointerUp={(e) => {
              if (e.pointerType === "touch") return touchUp(e, false)
              mouse("mouseReleased", e, lastPress.current.count)
            }}
            onPointerCancel={(e) => e.pointerType === "touch" && touchUp(e, true)}
            onPointerMove={(e) => {
              if (e.pointerType === "touch") return touchMove(e)
              mouse("mouseMoved", e)
            }}
            // Keeps the focus on the key sink (a click would blur it).
            onMouseDown={(e) => e.preventDefault()}
            onWheel={wheel}
            onContextMenu={(e) => e.preventDefault()}
          >
            <KeySink inputRef={sinkRef} onKey={key} onText={insert} onPress={press} />
            {frame ? (
              <img src={frame} alt="" draggable={false} className="size-full object-fill" />
            ) : (
              <div className="flex size-full items-center justify-center p-4 text-center text-sm text-muted-foreground">
                {phase === "closed" ? reason || "La sesión del navegador terminó." : <Spinner />}
              </div>
            )}
            {phase === "closed" && frame && (
              <div className="absolute inset-0 flex items-center justify-center bg-background/70 p-4 text-center text-sm">
                {reason || "La sesión del navegador terminó."}
              </div>
            )}
          </div>
        </div>
        {sessions && sites && <SessionsPanel sites={sites} onRefresh={loadSites} onForget={readOnly ? undefined : forget} />}
      </div>
      {footer ?? (
        <p className="border-t px-3 py-1.5 text-xs text-muted-foreground">
          Lo que inicies sesión aquí queda en el perfil del navegador de la instancia: el agente lo usa después. Nada del
          vídeo se guarda; el puerto registra quién abrió y cerró.
        </p>
      )}
    </div>
  )
}

async function history(client: CDPClient | null, page: { sessionId: string } | null, delta: number) {
  if (!client || !page) return
  const h = (await client.send("Page.getNavigationHistory", {}, page.sessionId).catch(() => null)) as {
    currentIndex: number
    entries: { id: number }[]
  } | null
  const entry = h?.entries[h.currentIndex + delta]
  if (entry) await client.send("Page.navigateToHistoryEntry", { entryId: entry.id }, page.sessionId).catch(() => {})
}

/** The sites the browser holds cookies of (its sessions), with forget. */
function SessionsPanel({
  sites,
  onRefresh,
  onForget,
}: {
  sites: CookieSite[] | "loading"
  onRefresh: () => void
  onForget?: (site: CookieSite) => void
}) {
  const now = useNow(60_000)
  return (
    <div className="flex w-64 shrink-0 flex-col border-l">
      <div className="flex items-center justify-between px-3 py-2 text-xs font-medium">
        Sesiones
        <Button size="icon-sm" variant="ghost" aria-label="Actualizar" onClick={onRefresh}>
          <RotateCw />
        </Button>
      </div>
      <ul className="min-h-0 flex-1 divide-y overflow-y-auto text-xs scrollbar-thin">
        {sites === "loading" && <li className="px-3 py-4 text-center text-muted-foreground">Leyendo…</li>}
        {sites !== "loading" && sites.length === 0 && <li className="px-3 py-4 text-center text-muted-foreground">Sin cookies todavía.</li>}
        {sites !== "loading" && sites.map((s) => (
          <li key={s.domain} className="flex items-center gap-2 px-3 py-2">
            <div className="min-w-0 flex-1">
              <div className="truncate font-mono">{s.domain}</div>
              <div className="text-muted-foreground">
                {s.cookies.length} {s.cookies.length === 1 ? "cookie" : "cookies"}
                {s.expires > 0 && <> · expira {formatRelative(new Date(s.expires * 1000).toISOString(), now)}</>}
              </div>
            </div>
            {onForget && (
              <Button size="icon-sm" variant="ghost" aria-label={`Olvidar ${s.domain}`} title="Olvidar" onClick={() => onForget(s)}>
                <Trash2 />
              </Button>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}

/**
 * Shown over a sign-in page that refuses automated browsers (Google's
 * "Couldn't sign you in"): the agent's browser is driven over DevTools,
 * so neither the agent nor a person in the viewer gets past it.
 */
/**
 * The viewer's keyboard: a hidden textarea that holds the focus while the
 * person drives the page. Keys go to the slot's browser as key events; text
 * the system composes (dead-key accents, IME) and pasted text go as
 * inserted text. Being an editable field that stops the keys' propagation,
 * the web's own shortcuts (the theme's "d") never see what is typed here.
 */
export function KeySink({
  inputRef,
  onKey,
  onText,
  onPress,
}: {
  inputRef: React.Ref<HTMLTextAreaElement>
  onKey: (type: "keyDown" | "keyUp", e: React.KeyboardEvent) => void
  onText: (text: string) => void
  /** Backspace and Enter a phone's keyboard sends as input, not keys. */
  onPress?: (key: "Backspace" | "Enter") => void
}) {
  // Phone keyboards send most keys as keyCode 229 (left to the system):
  // a delete or a line break then arrives only as beforeinput, which
  // React doesn't expose. A key handled on keydown never gets here.
  const own = React.useRef<HTMLTextAreaElement | null>(null)
  React.useEffect(() => {
    const el = own.current
    if (!el || !onPress) return
    const before = (e: InputEvent) => {
      const key =
        e.inputType === "deleteContentBackward"
          ? "Backspace"
          : e.inputType === "insertLineBreak" || e.inputType === "insertParagraph"
            ? "Enter"
            : null
      // Mid-composition the key edits the word still in the field.
      if (!key || el.value !== "") return
      e.preventDefault()
      onPress(key)
    }
    el.addEventListener("beforeinput", before)
    return () => el.removeEventListener("beforeinput", before)
  }, [onPress])
  React.useImperativeHandle(inputRef, () => own.current!, [])
  // Composed text sits in the field until the composition ends; browsers
  // order compositionend and the last input event differently, so whichever
  // comes second finds the field already emptied.
  const flush = (el: HTMLTextAreaElement) => {
    const text = el.value
    el.value = ""
    if (text) onText(text)
  }
  return (
    <textarea
      ref={own}
      aria-label="Teclado del navegador"
      autoCapitalize="off"
      autoComplete="off"
      autoCorrect="off"
      spellCheck={false}
      className="pointer-events-none absolute left-0 top-0 size-px resize-none opacity-0"
      onKeyDown={(e) => {
        e.stopPropagation()
        if (composing(e) || pasting(e)) return
        e.preventDefault()
        onKey("keyDown", e)
      }}
      onKeyUp={(e) => {
        e.stopPropagation()
        if (composing(e) || pasting(e)) return
        e.preventDefault()
        onKey("keyUp", e)
      }}
      onCompositionEnd={(e) => flush(e.currentTarget)}
      onInput={(e) => {
        if (!(e.nativeEvent as InputEvent).isComposing) flush(e.currentTarget)
      }}
      onPaste={(e) => {
        e.preventDefault()
        const text = e.clipboardData.getData("text/plain")
        if (text) onText(text)
      }}
    />
  )
}

// A key the system turns into text itself: a dead key or one inside a
// composition (229 is the keyCode of a key the IME took).
function composing(e: React.KeyboardEvent) {
  return e.nativeEvent.isComposing || e.key === "Dead" || e.keyCode === 229
}

// Cmd/Ctrl+V: the paste event brings the person's clipboard (the slot's
// browser has its own, empty one).
function pasting(e: React.KeyboardEvent) {
  return (e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === "v"
}

export function RefusedSignIn() {
  return (
    <div role="alert" className="flex gap-2 border-b border-warning/40 bg-warning/5 px-3 py-2 text-sm">
      <ShieldAlert className="mt-0.5 size-4 shrink-0 text-warning" />
      <div className="min-w-0">
        <p className="font-medium">Google no deja iniciar sesión en este navegador</p>
        <p className="text-muted-foreground">
          Bloquea los navegadores automatizados como el del agente, también cuando entras tú desde aquí; reintentar no
          sirve. Usa el inicio de sesión propio del sitio (correo y contraseña) o conecta el agente a la API del servicio
          con claves guardadas como secretos del agente.
        </p>
      </div>
    </div>
  )
}

/** What a person must do in the browser, per takeover kind. */
export const takeoverLabel: Record<TakeoverKind, string> = {
  login: "inicies sesión en",
  captcha: "resuelvas un captcha en",
  "2fa": "introduzcas el código 2FA en",
  other: "hagas algo en",
}

/**
 * The sites where a person must take over the agent's browser: asked by the
 * agent (ask_takeover) or found by the connector's page detector (the
 * profile's browser_detect), which names the page's path.
 */
export function Takeovers({ agent, canClear, onOpen }: { agent: LibraryAgent; canClear: boolean; onOpen?: (host: string) => void }) {
  const end = useEndTakeover(agent.id)
  const now = useNow()
  const list = agent.takeovers ?? []
  if (list.length === 0) return null
  return (
    <ul className="divide-y rounded-lg border border-warning/40 bg-warning/5 text-sm">
      {list.map((r) => (
        <li key={r.host} className="flex flex-wrap items-center gap-2 px-3 py-2">
          <Lock className="size-3.5 text-warning" />
          <span className="min-w-0 flex-1">
            {r.by === "detector" ? "Seaport detectó que el navegador necesita que" : "El agente necesita que"}{" "}
            {takeoverLabel[r.kind] ?? takeoverLabel.other}{" "}
            <Mono>
              {r.host}
              {r.by === "detector" && r.path ? r.path : ""}
            </Mono>
            {r.by !== "detector" && r.note && <span className="text-muted-foreground"> · {r.note}</span>}
            <span className="text-xs text-muted-foreground"> · {formatRelative(r.at, now)}</span>
          </span>
          {onOpen && (
            <Button size="sm" variant="outline" onClick={() => onOpen(r.host)}>
              <ExternalLink /> Abrir
            </Button>
          )}
          {canClear && (
            <Button size="sm" variant="ghost" disabled={end.isPending} onClick={() => end.mutate(r.host)}>
              Listo
            </Button>
          )}
        </li>
      ))}
    </ul>
  )
}

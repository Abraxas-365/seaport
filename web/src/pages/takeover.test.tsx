import { screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import type { TakeoverView } from "@/lib/types"
import { newClient } from "@/test/query"
import { renderAt } from "@/test/render"
import { apiData } from "@/test/wire"
import { TakeoverPage } from "./takeover"

const view = (over: Partial<TakeoverView> = {}): TakeoverView => ({ ...apiData<TakeoverView>("takeover_view"), ...over })
// Tokens differ per test: the page trades each one once per load.
const token = "A".repeat(43)

/** A socket that never opens (the screen stays connecting). */
class IdleSocket extends EventTarget {
  static OPEN = 1
  readyState = 0
  close() {}
  send() {}
}

function json(status: number, body?: unknown) {
  return Promise.resolve(new Response(body === undefined ? null : JSON.stringify(body), { status }))
}

/** Answers the link's routes per "METHOD path"; records the calls. */
function serve(routes: Record<string, () => Promise<Response>>) {
  const calls: string[] = []
  vi.stubGlobal("fetch", (path: string, init?: RequestInit) => {
    const k = `${init?.method ?? "GET"} ${path}`
    calls.push(k)
    return routes[k]?.() ?? json(404, { error: { message: "not found" } })
  })
  return calls
}

function open(hash = `#${token}`) {
  history.replaceState(null, "", `/takeover${hash}`)
  const qc = newClient()
  qc.setDefaultOptions({ queries: { retry: false } })
  return renderAt(<TakeoverPage />, qc, { pattern: "/takeover", path: "/takeover" })
}

describe("TakeoverPage", () => {
  beforeEach(() => vi.stubGlobal("WebSocket", IdleSocket))
  afterEach(() => vi.unstubAllGlobals())

  it("trades the token once, drops it from the address and shows who asks and why", async () => {
    const calls = serve({ "POST /takeover/session": () => json(200, view({ note: "revisar el tablero" })) })
    open()
    expect(await screen.findByText(/necesita que inicies sesión en/)).toHaveTextContent(view().agent)
    expect(screen.getByText(/Qué hacía: revisar el tablero/)).toBeInTheDocument()
    expect(location.hash).toBe("")
    expect(calls.filter((c) => c === "POST /takeover/session")).toHaveLength(1)
    expect(screen.getByRole("button", { name: "Listo" })).toBeEnabled()
    expect(screen.getByRole("application", { name: "Página del navegador" })).toBeInTheDocument()
  })

  it("says the link was opened already when someone else has it", async () => {
    serve({
      "POST /takeover/session": () => json(409, { error: { message: "this link was opened already" } }),
      "GET /takeover/session": () => json(401, { error: { message: "no takeover session" } }),
    })
    open(`#${"D".repeat(43)}`)
    expect(await screen.findByText("Este enlace ya se abrió")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Listo" })).not.toBeInTheDocument()
  })

  it("goes on through its cookie when the same browser opens the link again", async () => {
    serve({
      "POST /takeover/session": () => json(409, { error: { message: "this link was opened already" } }),
      "GET /takeover/session": () => json(200, view()),
    })
    open(`#${"B".repeat(43)}`)
    expect(await screen.findByRole("button", { name: "Listo" })).toBeInTheDocument()
  })

  it("says the link no longer works once it expired or the takeover ended", async () => {
    serve({ "POST /takeover/session": () => json(404, { error: { message: "the link expired" } }) })
    open(`#${"C".repeat(43)}`)
    expect(await screen.findByText("El enlace ya no sirve")).toBeInTheDocument()
    expect(location.hash).toBe("")
  })

  it("keeps the token in the address when Seaport didn't answer, so a reload tries again", async () => {
    serve({ "POST /takeover/session": () => json(502, { error: { message: "bad gateway" } }) })
    open(`#${"E".repeat(43)}`)
    expect(await screen.findByText("No se pudo abrir")).toBeInTheDocument()
    expect(location.hash).toBe(`#${"E".repeat(43)}`)
  })

  it("says the browser is off when no slot runs", async () => {
    serve({ "GET /takeover/session": () => json(200, view({ slots: [] })) })
    open("")
    expect(await screen.findByText("El navegador está apagado")).toBeInTheDocument()
  })

  it("ends the takeover with Listo", async () => {
    const calls = serve({
      "GET /takeover/session": () => json(200, view()),
      "POST /takeover/done": () => json(204),
    })
    open("")
    await userEvent.click(await screen.findByRole("button", { name: "Listo" }))
    expect(await screen.findByText(/El agente recibe el aviso/)).toBeInTheDocument()
    await waitFor(() => expect(calls).toContain("POST /takeover/done"))
  })
})

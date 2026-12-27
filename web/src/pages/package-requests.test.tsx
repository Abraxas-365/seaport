import { screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { currentPackageRequests, packageFailure, packageStep } from "@/lib/packages"
import { Perm, type Permission } from "@/lib/permissions.gen"
import { keys } from "@/lib/query"
import type { Conversation, Dock, Hosted, InboxItem, PackageRequest } from "@/lib/types"
import { infinite, page } from "@/test/query"
import { renderAt, seededClient, stubNetwork } from "@/test/render"
import { apiData, eventData } from "@/test/wire"
import { CustomsPage } from "./customs"
import { LastPackages, PackageBanners } from "./package-requests"

beforeEach(() => {
  stubNetwork()
  localStorage.clear()
})
afterEach(() => vi.unstubAllGlobals())

const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString()

function request(over: Partial<PackageRequest> = {}): PackageRequest {
  return { ...eventData("agent.packages"), agent_name: "soporte", packages: ["ffmpeg"], reason: "Convertir videos", created_at: ago(2), updated_at: ago(2), ...over }
}

function seeded(items: PackageRequest[], held?: Permission[]) {
  const qc = seededClient(held)
  const r = items[0]
  qc.setQueryData(keys.packages, { items })
  qc.setQueryData(keys.inbox({ status: "pending" }), infinite<InboxItem>([]))
  qc.setQueryData(keys.docks, page<Dock>([]))
  if (r) {
    qc.setQueryData(keys.hosted(r.agent_id), null)
    qc.setQueryData(keys.conversation(r.conversation_id), { ...apiData<Conversation>("conversation"), id: r.conversation_id, title: "Soporte" })
  }
  return qc
}

describe("Aduana", () => {
  it("lists who asks for what, why and where, and installs it", async () => {
    const r = request()
    const fetched = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() =>
      Promise.resolve(new Response(JSON.stringify({ ...r, state: "building", decided_by: "Luis", updated_at: ago(0) }), { status: 200, headers: { "Content-Type": "application/json" } })),
    )
    vi.stubGlobal("fetch", fetched)
    renderAt(<CustomsPage />, seeded([r]))
    const card = screen.getByRole("group", { name: "soporte quiere instalar ffmpeg" })
    expect(within(card).getByText("Convertir videos")).toBeInTheDocument()
    expect(within(card).getByRole("link", { name: "Soporte" })).toHaveAttribute("href", `/inbox/${r.conversation_id}`)
    expect(screen.queryByText("Nadie esperando")).not.toBeInTheDocument()

    await userEvent.setup().click(within(card).getByRole("button", { name: "Instalar" }))
    const progress = await screen.findByRole("list", { name: "Progreso" })
    expect(within(progress).getByText("Preparando").closest("li")).toHaveAttribute("aria-current", "step")
    // Decided: it leaves the waiting list, and its card has the focus the button lost.
    const decided = within(screen.getByRole("list", { name: "Programas ya decididos" })).getByRole("group", { name: "Instalando ffmpeg en soporte" })
    expect(decided).toHaveFocus()
    expect(within(decided).getByText("Luis")).toBeInTheDocument()
    expect(screen.queryByRole("list", { name: "Programas que piden los agentes" })).not.toBeInTheDocument()
    const [url, init] = fetched.mock.calls[0]
    expect(url).toBe(`/api/v1/package-requests/${r.id}/answer`)
    expect(JSON.parse(String(init?.body))).toEqual({ install: true })
  })

  it("shows it without buttons to who can't edit agents", () => {
    renderAt(<CustomsPage />, seeded([request()], [Perm.ConversationsRead, Perm.AgentsRead, Perm.ShipsWrite, Perm.CustomsRead]))
    expect(screen.getByRole("group", { name: /soporte quiere instalar/ })).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Instalar" })).not.toBeInTheDocument()
    expect(screen.getByText("Decide alguien con permiso para editar agentes.")).toBeInTheDocument()
  })

  it("says what installing means, and that the chat can approve too", () => {
    const { unmount } = renderAt(<CustomsPage />, seeded([request({ approval_id: undefined })]))
    expect(screen.getByText(/queda en la máquina de soporte para todas sus conversaciones/)).toBeInTheDocument()
    expect(screen.queryByText(/También se preguntó en el chat/)).not.toBeInTheDocument()
    unmount()
    renderAt(<CustomsPage />, seeded([request({ approval_id: "ap-1" })]))
    expect(screen.getByText(/También se preguntó en el chat: cualquiera que esté en él puede aprobarlo/)).toBeInTheDocument()
  })

  it("never says nobody waits when the requests couldn't be loaded", async () => {
    vi.stubGlobal("fetch", () => Promise.resolve(new Response("{}", { status: 500 })))
    const qc = seeded([])
    qc.removeQueries({ queryKey: keys.packages })
    renderAt(<CustomsPage />, qc)
    expect(await screen.findByText(/No se pudieron cargar los pedidos de programas/)).toBeInTheDocument()
    expect(screen.queryByText("Nadie esperando")).not.toBeInTheDocument()
  })
})

describe("the agent's page", () => {
  it("keeps how the last request ended, who decided it and when", () => {
    const old = request({ state: "done", decided_by: "Luis", ended_at: ago(180) })
    renderAt(<LastPackages agent={old.agent_id} />, seeded([old]))
    expect(screen.getByText("Se instaló ffmpeg en soporte")).toBeInTheDocument()
    expect(screen.getByText("Luis")).toBeInTheDocument()
    expect(screen.getByRole("link", { name: "hace 3 horas" })).toBeInTheDocument()
  })

  it("says that the last one expired with no answer", () => {
    const old = request({ state: "expired", ended_at: ago(5) })
    renderAt(<LastPackages agent={old.agent_id} />, seeded([old]))
    expect(screen.getByText("Nadie decidió si instalar ffmpeg en soporte")).toBeInTheDocument()
  })
})

describe("the conversation's banner", () => {
  it("shows only the requests asked in it", () => {
    const r = request()
    renderAt(<PackageBanners conversations={["another"]} />, seeded([r]))
    expect(screen.queryByRole("group")).not.toBeInTheDocument()
    renderAt(<PackageBanners conversations={[r.conversation_id]} />, seeded([r]))
    expect(screen.getByRole("button", { name: "Instalar" })).toBeEnabled()
  })

  it("says that nobody approved an automatic one, and when that was turned off meanwhile", () => {
    const auto = request({ state: "building", automatic: true, approval_id: undefined })
    const { unmount } = renderAt(<PackageBanners conversations={[auto.conversation_id]} />, seeded([auto]))
    expect(screen.getByText(/instalación automática, sin aprobación/)).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Instalar" })).not.toBeInTheDocument()
    unmount()

    const off = { ...auto, state: "failed" as const, ended_at: ago(1), detail: "the agent's config no longer installs packages without approval" }
    renderAt(<PackageBanners conversations={[off.conversation_id]} />, seeded([off]))
    expect(screen.getByText("Alguien quitó la instalación sin aprobación mientras se preparaba.")).toBeInTheDocument()
    expect(screen.queryByText(/Su configuración no cambió/)).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Reintentar" })).toBeEnabled()
  })

  it("says why it failed and offers a retry only when it could work", () => {
    const failed = request({ state: "failed", decided_by: "Ana", decided_in_chat: true, ended_at: ago(1), detail: "the build took too long" })
    const { unmount } = renderAt(<PackageBanners conversations={[failed.conversation_id]} />, seeded([failed]))
    expect(screen.getByText("La instalación tardó demasiado y se canceló.")).toBeInTheDocument()
    expect(screen.getByText(/en el chat/)).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Reintentar" })).toBeEnabled()
    unmount()

    const unknown = { ...failed, packages: ["ffmpegg"], unknown_package: "ffmpegg" }
    renderAt(<PackageBanners conversations={[unknown.conversation_id]} />, seeded([unknown]))
    expect(screen.getByText("Debian no tiene ningún programa llamado «ffmpegg».")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Reintentar" })).not.toBeInTheDocument()
  })

  it("puts a failed one away until it fails again", async () => {
    const failed = request({ state: "failed", ended_at: ago(1), detail: "engine down" })
    const { unmount } = renderAt(<PackageBanners conversations={[failed.conversation_id]} />, seeded([failed]))
    expect(screen.getByText("La instalación falló.")).toBeInTheDocument()
    await userEvent.setup().click(screen.getByRole("button", { name: "Descartar" }))
    expect(screen.queryByRole("group")).not.toBeInTheDocument()
    unmount()
    renderAt(<PackageBanners conversations={[failed.conversation_id]} />, seeded([{ ...failed, ended_at: ago(0) }]))
    expect(screen.getByRole("group", { name: /No se pudo instalar/ })).toBeInTheDocument()
  })
})

describe("currentPackageRequests", () => {
  const now = Date.now()
  const ids = (items: PackageRequest[]) => currentPackageRequests(items, now).map((r) => r.id)

  it("puts those to decide first and drops what ended a while ago", () => {
    expect(
      ids([
        request({ id: "building", agent_id: "a", state: "building" }),
        request({ id: "pending", agent_id: "b" }),
        request({ id: "just-done", agent_id: "c", state: "done", ended_at: ago(5) }),
        request({ id: "done", agent_id: "d", state: "done", ended_at: ago(30) }),
        request({ id: "failed", agent_id: "e", state: "failed", ended_at: ago(30) }),
        request({ id: "expired", agent_id: "f", state: "expired", ended_at: ago(1) }),
      ]),
    ).toEqual(["pending", "building", "just-done", "failed"])
  })

  it("drops a failed one once its agent asked again", () => {
    expect(ids([request({ id: "new" }), request({ id: "old", state: "failed", ended_at: ago(5) })])).toEqual(["new"])
  })
})

it("the restart step follows the agent's slots", () => {
  const hosted = apiData<Hosted>("hosted")
  const slot = hosted.slots[0]
  const r = request({ state: "restarting" })
  expect(packageStep(r, { ...hosted, slots: [{ ...slot, state: "running" }] })).toBe(1)
  expect(packageStep(r, { ...hosted, slots: [{ ...slot, state: "starting" }] })).toBe(2)
  expect(packageStep(request({ state: "done" }))).toBe(3)
})

it("a failure with no known reason still reads as one", () => {
  expect(packageFailure(request({ state: "failed", detail: "the build failed (see the log)" }))).toBe("La instalación falló.")
})

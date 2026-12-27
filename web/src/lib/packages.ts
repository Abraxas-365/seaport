// Package requests: a hosted agent asks for Debian packages and a person
// decides (hosting.PackageRequest). One list, newest first, feeds Aduana, the
// conversation and the agent's page.

import type { QueryClient } from "@tanstack/react-query"

import { installed } from "./package-notice"
import { keys } from "./query"
import type { Hosted, PackageRequest } from "./types"

export interface PackageRequestList {
  items: PackageRequest[]
}

/** Puts a request in the cached list, unless the list has a newer state of it. */
export function upsertPackageRequest(qc: QueryClient, r: PackageRequest) {
  // A fetch in flight may have read the state before this one: ask again.
  if (qc.isFetching({ queryKey: keys.packages }) > 0) {
    void qc.invalidateQueries({ queryKey: keys.packages })
    return
  }
  qc.setQueryData<PackageRequestList>(keys.packages, (old) => {
    if (!old) return old
    const known = old.items.find((x) => x.id === r.id)
    if (!known) return { items: [r, ...old.items] }
    if (Date.parse(known.updated_at) > Date.parse(r.updated_at)) return old
    return { items: old.items.map((x) => (x.id === r.id ? r : x)) }
  })
}

const minute = 60_000
/** How long a finished request stays in view, so who decided it sees the end. */
const settledFor = 10 * minute
/** How long a failed one does: someone may still retry it. */
const failedFor = 24 * 60 * minute

export function packagesOpen(r: PackageRequest): boolean {
  return r.state === "pending" || r.state === "building" || r.state === "restarting"
}

/**
 * The requests worth showing where people decide: the open ones, those that
 * ended a moment ago and the failed ones the agent hasn't asked again after.
 * Those to decide go first.
 */
export function currentPackageRequests(items: PackageRequest[], now: number): PackageRequest[] {
  const seen = new Set<string>()
  const shown = items.filter((r) => {
    const latest = !seen.has(r.agent_id)
    seen.add(r.agent_id)
    if (packagesOpen(r)) return true
    if (!latest || r.state === "expired" || !r.ended_at) return false
    return now - Date.parse(r.ended_at) < (r.state === "failed" ? failedFor : settledFor)
  })
  return [...shown.filter((r) => r.state === "pending"), ...shown.filter((r) => r.state !== "pending")]
}

/** The agent's last request that ended, for when it is no longer in view. */
export function lastPackageRequest(items: PackageRequest[], agent: string): PackageRequest | undefined {
  return items.find((r) => r.agent_id === agent && !packagesOpen(r))
}

/** The steps after an approval, as people read them. */
export const packageSteps = ["Preparando", "Esperando que el agente termine", "Reiniciando", "Listo"] as const

/** The step a request is at (an index of packageSteps; -1: in none). */
export function packageStep(r: PackageRequest, hosted?: Hosted | null): number {
  switch (r.state) {
    case "building":
      return 0
    case "restarting":
      return hosted?.slots.some((s) => s.state === "starting" || s.state === "stopping") ? 2 : 1
    case "done":
      return 3
    default:
      return -1
  }
}

/** What it is about, before the programs' names ("Se instaló ffmpeg en soporte"). */
export function packageVerb(r: PackageRequest): string {
  switch (r.state) {
    case "pending":
      return "quiere instalar"
    case "building":
    case "restarting":
      return "Instalando"
    case "done":
      return installed(r.packages)
    case "denied":
      return r.packages.length === 1 ? "No se instaló" : "No se instalaron"
    case "expired":
      return "Nadie decidió si instalar"
    case "failed":
      return "No se pudo instalar"
  }
}

/** The request's title as plain text. */
export function packageTitle(r: PackageRequest): string {
  const names = r.packages.join(", ")
  return r.state === "pending" ? `${r.agent_name} ${packageVerb(r)} ${names}` : `${packageVerb(r)} ${names} en ${r.agent_name}`
}

const configChanged = (r: PackageRequest) => r.detail.includes("config was changed meanwhile")
const autoTurnedOff = (r: PackageRequest) => r.detail.includes("no longer installs packages without approval")

/** Why it couldn't be installed, in plain words (packageDetail has the technical ones). */
export function packageFailure(r: PackageRequest): string {
  if (r.unknown_package) return `Debian no tiene ningún programa llamado «${r.unknown_package}».`
  if (r.detail.includes("took too long")) return "La instalación tardó demasiado y se canceló."
  if (configChanged(r)) return "Alguien cambió la configuración mientras tanto y quitó los programas."
  if (autoTurnedOff(r)) return "Alguien quitó la instalación sin aprobación mientras se preparaba."
  if (r.detail.includes("can have at most")) return "La máquina ya tiene el máximo de programas."
  return "La instalación falló."
}

/** Whether the failure left the agent's config as it was. */
export const configKept = (r: PackageRequest) => !configChanged(r) && !autoTurnedOff(r)

/** The server's reason and the end of the build's output. */
export function packageDetail(r: PackageRequest): string {
  return [r.detail, r.log].filter(Boolean).join("\n\n")
}

// Failed requests this browser's user put away: `<id>@<ended_at>`, so one
// that is retried and fails again shows once more.
const dismissedKey = "packages-dismissed"
const maxDismissed = 50
const dismissedListeners = new Set<() => void>()
const dismissal = (r: PackageRequest) => `${r.id}@${r.ended_at ?? ""}`

/** The stored list, as a string: a snapshot for useSyncExternalStore. */
export function dismissedPackages(): string {
  try {
    return localStorage.getItem(dismissedKey) ?? ""
  } catch {
    return ""
  }
}

export function onDismissedPackages(listener: () => void) {
  dismissedListeners.add(listener)
  window.addEventListener("storage", listener)
  return () => {
    dismissedListeners.delete(listener)
    window.removeEventListener("storage", listener)
  }
}

export function dismissPackages(r: PackageRequest) {
  const kept = dismissedPackages().split(" ").filter(Boolean)
  try {
    localStorage.setItem(dismissedKey, [dismissal(r), ...kept].slice(0, maxDismissed).join(" "))
  } catch {
    // No storage: it stays in view.
  }
  dismissedListeners.forEach((listener) => listener())
}

export function isDismissed(r: PackageRequest, dismissed: string): boolean {
  return r.state === "failed" && dismissed.split(" ").includes(dismissal(r))
}

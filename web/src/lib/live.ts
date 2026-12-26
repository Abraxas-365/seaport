// Live updates: one EventSource on /api/v1/events patches the React Query
// cache, so screens don't poll. On "reset" (server restart or a gap older
// than the replay window) everything is refetched. When the stream can't
// get through (a proxy or tunnel that buffers it, e.g. a Cloudflare quick
// tunnel: headers arrive, events never do), the app falls back to
// refetching what is on screen every few seconds until it is live again.

import { useEffect, useState } from "react"
import type { InfiniteData, QueryClient } from "@tanstack/react-query"

import { applyActivity, clearActivity, deliveryChanged, turnStored } from "./activity"
import { upsertPackageRequest } from "./packages"
import { keys } from "./query"
import type {
  Build,
  Conversation,
  CrewStatus,
  Dock,
  EventMap,
  EventType,
  InboxItem,
  Paginated,
  Ship,
  Turn,
  Approval,
} from "./types"

/** polling: no live stream for a while; screens refetch every pollEvery. */
export type LiveState = "connecting" | "live" | "polling" | "offline"

/** How long the stream may stay without "ready" before polling starts. */
const fallbackAfter = 10_000
/** How often active queries refetch while polling. */
export const pollEvery = 15_000

type Listener = (state: LiveState) => void

/** History is an infinite query of pages, newest first. */
function upsertShip(qc: QueryClient, ship: Ship) {
  // Thread views (ships of every door) may include this ship's door: refetch
  // the active ones (which doors a thread has is not known here).
  qc.invalidateQueries({ queryKey: ["ships"], predicate: (q) => q.queryKey[2] === "thread" })
  qc.setQueryData<InfiniteData<Paginated<Ship>>>(keys.ships(ship.conversation_id), (old) => {
    if (!old) return old
    for (let p = 0; p < old.pages.length; p++) {
      const i = old.pages[p].items.findIndex((s) => s.id === ship.id)
      if (i >= 0) {
        const pages = old.pages.slice()
        const items = pages[p].items.slice()
        items[i] = ship
        pages[p] = { ...pages[p], items }
        return { ...old, pages }
      }
    }
    const [first, ...rest] = old.pages
    if (!first) return old
    return {
      ...old,
      pages: [{ items: [ship, ...first.items], page: { ...first.page, total: first.page.total + 1 } }, ...rest],
    }
  })
}

function patchPage(old: Paginated<InboxItem>, conv: Conversation) {
  const i = old.items.findIndex((c) => c.id === conv.id)
  if (i < 0) return old
  const items = old.items.slice()
  items[i] = { ...items[i], ...conv }
  return { ...old, items }
}

/** Inbox caches are infinite (lists) or single pages (counters). */
function patchInboxConversation(qc: QueryClient, conv: Conversation) {
  qc.setQueriesData<InfiniteData<Paginated<InboxItem>> | Paginated<InboxItem>>(
    { queryKey: keys.inboxAll },
    (old) => {
      if (!old) return old
      if ("pages" in old) return { ...old, pages: old.pages.map((p) => patchPage(p, conv)) }
      return patchPage(old, conv)
    },
  )
}

function patchDock(qc: QueryClient, dock: Dock) {
  if (dock.status === "linking") {
    // Events never carry the pairing QR (they are stored): keep the one we
    // have and fetch the new one.
    const old = qc.getQueryData<Dock>(keys.dock(dock.id))
    dock = { ...dock, qr_code: old?.qr_code }
    void qc.invalidateQueries({ queryKey: keys.dock(dock.id), exact: true })
  }
  // A GitHub dock's state follows its installations: refetch them.
  if (dock.channel === "github") void qc.invalidateQueries({ queryKey: keys.github(dock.id) })
  if (dock.channel === "jira") void qc.invalidateQueries({ queryKey: keys.jira(dock.id) })
  if (dock.channel === "notion") void qc.invalidateQueries({ queryKey: keys.notion(dock.id) })
  // An email dock's connection state (connected, last error) follows its dock.
  if (dock.channel === "email") void qc.invalidateQueries({ queryKey: keys.email(dock.id) })
  // So does a Slack dock's: its app is installed or forgotten.
  if (dock.channel === "slack") void qc.invalidateQueries({ queryKey: keys.slack(dock.id) })
  if (dock.channel === "webhook") void qc.invalidateQueries({ queryKey: keys.webhook(dock.id) })
  qc.setQueryData(keys.dock(dock.id), dock)
  qc.setQueryData<Paginated<Dock>>(keys.docks, (old) => {
    if (!old) return old
    const i = old.items.findIndex((d) => d.id === dock.id)
    const items = old.items.slice()
    if (i >= 0) items[i] = dock
    else items.push(dock)
    return { ...old, items }
  })
}

/** One handler per event type (exported for tests; TestEveryEventTypeHasALiveHandler reads its keys). */
export const handlers: { [K in EventType]: (qc: QueryClient, data: EventMap[K]) => void } = {
  "dock.updated": patchDock,
  "dock.deleted": (qc, { id }) => {
    qc.setQueryData<Paginated<Dock>>(keys.docks, (old) =>
      old ? { ...old, items: old.items.filter((d) => d.id !== id) } : old,
    )
    qc.removeQueries({ queryKey: keys.dock(id) })
    qc.removeQueries({ queryKey: keys.customs(id) })
    qc.invalidateQueries({ queryKey: keys.inboxAll })
  },
  "conversation.updated": (qc, conv) => {
    qc.setQueryData(keys.conversation(conv.id), conv)
    patchInboxConversation(qc, conv)
    // Order, status filters and new chats: let the list refetch.
    qc.invalidateQueries({ queryKey: keys.inboxAll })
  },
  "customs.updated": (qc, customs) => {
    qc.setQueryData(keys.customs(customs.policy.dock_id), customs)
  },
  "ship.created": (qc, ship) => {
    upsertShip(qc, ship)
    qc.invalidateQueries({ queryKey: keys.inboxAll })
    if (ship.agent_id) qc.invalidateQueries({ queryKey: keys.hosted(ship.agent_id), exact: true }) // its waiting count
  },
  "ship.updated": (qc, ship) => {
    upsertShip(qc, ship)
    qc.invalidateQueries({ queryKey: keys.inboxAll })
    if (ship.agent_id) qc.invalidateQueries({ queryKey: keys.hosted(ship.agent_id), exact: true })
  },
  "delivery.changed": (qc, ev) => {
    deliveryChanged(ev)
    if (ev.conversation_id) qc.invalidateQueries({ queryKey: keys.ships(ev.conversation_id) })
    else qc.invalidateQueries({ queryKey: ["ships"] })
    qc.invalidateQueries({ queryKey: keys.inboxAll })
    // Conversations move from waiting to working (the event names no agent).
    qc.invalidateQueries({ queryKey: keys.hosting, predicate: (q) => q.queryKey.length === 2 })
  },
  "ship.turn": (qc, turn) => {
    const key = keys.turns(turn.conversation_id)
    // A fetch in flight (the page just opened) may have been answered before
    // the turn was stored, and would overwrite a patch: refetch instead.
    if (qc.isFetching({ queryKey: key }) > 0) {
      void qc.invalidateQueries({ queryKey: key })
    } else {
      qc.setQueryData<Paginated<Turn>>(key, (old) =>
        old && !old.items.some((t) => t.delivery_id === turn.delivery_id)
          ? { items: [turn, ...old.items], page: { ...old.page, total: old.page.total + 1 } }
          : old,
      )
    }
    turnStored(turn)
  },
  "ship.approval": (qc, a: Approval) => {
    qc.setQueryData<Paginated<Approval>>(keys.approvals(a.conversation_id), (old) => {
      if (!old) return old
      const known = old.items.some((x) => x.id === a.id)
      return known
        ? { ...old, items: old.items.map((x) => (x.id === a.id ? a : x)) }
        : { items: [a, ...old.items], page: { ...old.page, total: old.page.total + 1 } }
    })
  },
  "agent.packages": (qc, r) => upsertPackageRequest(qc, r),
  // A fetch in flight may answer a status older than this event (it read the
  // presence before the change) and would overwrite it: refetch instead.
  "crew.changed": (qc, crew: CrewStatus) => {
    qc.setQueryData(keys.crew, crew)
    if (qc.isFetching({ queryKey: keys.crew, exact: true }) > 0) {
      void qc.invalidateQueries({ queryKey: keys.crew, exact: true })
    }
  },
  // Live only, outside the query cache (src/lib/activity.ts).
  "crew.activity": (_qc, ev) => applyActivity(ev),
  // A default demotes another agent without its own event: refetch.
  // Unassigning or deleting an agent holds what waited for it (no ship
  // events): refetch histories and the inbox too.
  "agent.updated": (qc) => {
    qc.invalidateQueries({ queryKey: keys.agents })
    qc.invalidateQueries({ queryKey: keys.profileAll }) // a saved profile or secret
    qc.invalidateQueries({ queryKey: ["secrets"] })
    qc.invalidateQueries({ queryKey: keys.buildAll }) // a new machine has another build
    qc.invalidateQueries({ queryKey: keys.hosting }) // and outdates the slots
    qc.invalidateQueries({ queryKey: keys.teamAll })
    qc.invalidateQueries({ queryKey: keys.crewTokens })
    qc.invalidateQueries({ queryKey: ["ships"] })
    qc.invalidateQueries({ queryKey: keys.inboxAll })
  },
  "agent.deleted": (qc) => {
    qc.invalidateQueries({ queryKey: keys.agents })
    qc.invalidateQueries({ queryKey: keys.teamAll })
    qc.invalidateQueries({ queryKey: keys.crewTokens })
    qc.invalidateQueries({ queryKey: ["ships"] })
    qc.invalidateQueries({ queryKey: keys.inboxAll })
    qc.invalidateQueries({ queryKey: keys.hosting }) // its hosting went with it
  },
  // A schedule changed (or fired, which moves its next time and posts a ship).
  "schedule.created": (qc, s) => qc.invalidateQueries({ queryKey: keys.schedules(s.conversation_id) }),
  "schedule.updated": (qc, s) => qc.invalidateQueries({ queryKey: keys.schedules(s.conversation_id) }),
  "schedule.deleted": (qc, s) => qc.invalidateQueries({ queryKey: keys.schedules(s.conversation_id) }),
  "schedule.fired": (qc, s) => qc.invalidateQueries({ queryKey: keys.schedules(s.conversation_id) }),
  // Events carry no log: a running build's query refetches for it. The
  // build is the agent's current config's only while the digest matches.
  "agent.build": (qc, b) => {
    qc.setQueryData<Build | null>(keys.build(b.agent_id), (old) =>
      !old || old.digest === b.digest ? { ...b, log: old?.log } : old,
    )
    qc.invalidateQueries({ queryKey: keys.build(b.agent_id) })
  },
  // Unhosting sends the agent with no slots.
  "slot.updated": (qc, h) => {
    qc.setQueryData(keys.hosted(h.agent_id), h.slots.length ? h : null)
    qc.invalidateQueries({ queryKey: keys.hosting, exact: true })
  },
  // A vault changed or a grant did (vault.updated also covers grants): the
  // detail, the list and every agent's/dock's grants refetch. Entry events
  // carry no body: the vault's entries, entry and versions refetch.
  "vault.created": (qc) => qc.invalidateQueries({ queryKey: keys.vaults, exact: true }),
  "vault.updated": (qc, v) => {
    qc.invalidateQueries({ queryKey: keys.vault(v.id), exact: true })
    qc.invalidateQueries({ queryKey: keys.vaults, exact: true })
    qc.invalidateQueries({ queryKey: ["agent-vaults"] })
    qc.invalidateQueries({ queryKey: ["dock-vaults"] })
  },
  "vault.deleted": (qc, v) => {
    qc.invalidateQueries({ queryKey: keys.vaults, exact: true })
    qc.removeQueries({ queryKey: keys.vault(v.id) })
    qc.invalidateQueries({ queryKey: ["agent-vaults"] })
    qc.invalidateQueries({ queryKey: ["dock-vaults"] })
  },
  "vault.entry": (qc, ev) => {
    qc.invalidateQueries({ queryKey: keys.vaultEntries(ev.vault_id) })
    // Its entry count (and last change) moved.
    qc.invalidateQueries({ queryKey: keys.vault(ev.vault_id), exact: true })
    qc.invalidateQueries({ queryKey: keys.vaults, exact: true })
  },
}

/** One shared stream for the whole app. */
class LiveStream {
  private source: EventSource | null = null
  private qc: QueryClient | null = null
  /** The stream's own state; what listeners see is shown(). */
  private state: LiveState = "connecting"
  private listeners = new Set<Listener>()
  private watchdog: ReturnType<typeof setTimeout> | undefined
  private poller: ReturnType<typeof setInterval> | undefined

  start(qc: QueryClient) {
    if (this.source) return
    this.qc = qc
    const src = new EventSource("/api/v1/events", { withCredentials: true })
    this.source = src
    this.set("connecting")
    // The first "ready" of a new source: what the screens fetched before the
    // stream subscribed may have missed events published in between (a new
    // source has no Last-Event-ID to replay them), so refetch what is shown.
    // Reconnects resend Last-Event-ID and replay instead.
    let first = true
    src.addEventListener("ready", () => {
      this.set("live")
      if (first) {
        first = false
        void qc.invalidateQueries({ type: "active" })
      }
    })
    src.addEventListener("reset", () => {
      clearActivity()
      qc.invalidateQueries()
    })
    src.onerror = () => {
      // EventSource reconnects by itself (retry: 3000) and resends
      // Last-Event-ID; a closed source (e.g. 401) does not.
      this.set(src.readyState === EventSource.CLOSED ? "offline" : "connecting")
    }
    for (const type of Object.keys(handlers) as EventType[]) {
      src.addEventListener(type, (e) => {
        try {
          const data = JSON.parse((e as MessageEvent).data)
          ;(handlers[type] as (qc: QueryClient, d: unknown) => void)(qc, data)
        } catch (err) {
          console.warn("seaport event", type, err)
        }
      })
    }
  }

  stop() {
    this.source?.close()
    this.source = null
    this.set("offline")
    clearTimeout(this.watchdog)
    this.watchdog = undefined
    clearInterval(this.poller)
    this.poller = undefined
    this.qc = null
    this.emit()
  }

  private set(s: LiveState) {
    this.state = s
    if (s === "live") {
      clearTimeout(this.watchdog)
      this.watchdog = undefined
      if (this.poller) {
        // Back live after polling: events of the gap may never come (a
        // stream that never got through has no Last-Event-ID).
        clearInterval(this.poller)
        this.poller = undefined
        clearActivity()
        void this.qc?.invalidateQueries()
      }
    } else if (this.source && !this.watchdog && !this.poller) {
      this.watchdog = setTimeout(() => this.startPolling(), fallbackAfter)
    }
    this.emit()
  }

  private startPolling() {
    this.watchdog = undefined
    if (!this.source || this.state === "live" || this.poller) return
    const refetch = () => {
      // Only what is on screen, and not while the tab is hidden.
      if (document.visibilityState === "visible") void this.qc?.invalidateQueries({ type: "active" })
    }
    refetch()
    this.poller = setInterval(refetch, pollEvery)
    this.emit()
  }

  private shown(): LiveState {
    return this.state !== "live" && this.poller ? "polling" : this.state
  }

  private emit() {
    const s = this.shown()
    this.listeners.forEach((l) => l(s))
  }

  subscribe(l: Listener) {
    this.listeners.add(l)
    l(this.shown())
    return () => {
      this.listeners.delete(l)
    }
  }
}

export const live = new LiveStream()

export function useLiveEvents(qc: QueryClient, enabled: boolean) {
  useEffect(() => {
    if (!enabled) return
    live.start(qc)
    return () => live.stop()
  }, [qc, enabled])
}

export function useLiveState() {
  const [state, setState] = useState<LiveState>("connecting")
  useEffect(() => live.subscribe(setState), [])
  return state
}

import * as React from "react"

import { useAnswerPackages, useCan, useConversation, useHosted, useNow, usePackageRequests, useRetryPackages } from "@/lib/hooks"
import { conversationName } from "@/lib/format"
import {
  currentPackageRequests,
  dismissedPackages,
  dismissPackages,
  isDismissed,
  lastPackageRequest,
  onDismissedPackages,
  packageStep,
} from "@/lib/packages"
import { Perm } from "@/lib/permissions.gen"
import type { PackageRequest } from "@/lib/types"
import { LastPackageRequest, PackageRequestCard } from "@/components/seaport"
import { Button } from "@/components/ui/button"

/** The package requests to show now, of an agent or of a conversation's doors when given. */
export function useCurrentPackages({ agent, conversations }: { agent?: string; conversations?: string[] } = {}): PackageRequest[] {
  const now = useNow(30_000)
  const list = usePackageRequests()
  const dismissed = React.useSyncExternalStore(onDismissedPackages, dismissedPackages)
  return currentPackageRequests(list.data?.items ?? [], now).filter(
    (r) =>
      !isDismissed(r, dismissed) &&
      (!agent || r.agent_id === agent) &&
      (!conversations || conversations.includes(r.conversation_id)),
  )
}

// The request this person just acted on: its card takes the focus the button
// had, also when it moves to another list (Aduana).
let acted: string | undefined

/** A package request with its live progress and what the caller may do. */
export function PackageRequestItem({
  request: r,
  variant,
  linked = true,
}: {
  request: PackageRequest
  variant?: "card" | "banner"
  /** Name and link the conversation it was asked in. */
  linked?: boolean
}) {
  const can = useCan()
  const now = useNow(30_000)
  const hosted = useHosted(r.agent_id)
  const conversation = useConversation(r.conversation_id)
  const answer = useAnswerPackages()
  const retry = useRetryPackages()
  const card = React.useRef<HTMLDivElement>(null)
  React.useEffect(() => {
    if (acted !== r.id || r.state === "pending" || r.state === "failed") return
    acted = undefined
    card.current?.focus({ preventScroll: true })
  }, [r.id, r.state])
  const act = { onError: () => (acted = undefined) }
  return (
    <PackageRequestCard
      ref={card}
      request={r}
      step={packageStep(r, hosted.data)}
      now={now}
      conversation={linked && conversation.data ? { id: r.conversation_id, name: conversationName(conversation.data) } : undefined}
      canDecide={can(Perm.AgentsWrite)}
      busy={answer.isPending ? (answer.variables.install ? "install" : "deny") : retry.isPending ? "retry" : undefined}
      onAnswer={(install) => {
        acted = r.id
        answer.mutate({ id: r.id, install }, act)
      }}
      onRetry={() => {
        acted = r.id
        retry.mutate(r.id, act)
      }}
      onDismiss={() => dismissPackages(r)}
      variant={variant}
    />
  )
}

/** On top of a conversation: what its agent asks for, decided right there. */
export function PackageBanners({ conversations }: { conversations: string[] }) {
  const items = useCurrentPackages({ conversations })
  return items.map((r) => <PackageRequestItem key={r.id} request={r} variant="banner" linked={false} />)
}

/** How the agent's last request ended, for when no card shows it. */
export function LastPackages({ agent, className }: { agent: string; className?: string }) {
  const now = useNow(30_000)
  const list = usePackageRequests()
  const last = lastPackageRequest(list.data?.items ?? [], agent)
  return last ? <LastPackageRequest request={last} now={now} className={className} /> : null
}

/** Says that the list couldn't be loaded: a request may be waiting unseen. */
export function PackagesError() {
  const list = usePackageRequests()
  if (!list.isError) return null
  return (
    <div role="alert" className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm">
      <span>No se pudieron cargar los pedidos de programas: puede haber alguno esperando.</span>
      <Button size="sm" variant="outline" disabled={list.isFetching} onClick={() => list.refetch()}>
        Reintentar
      </Button>
    </div>
  )
}

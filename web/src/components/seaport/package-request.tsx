import * as React from "react"
import { Link } from "react-router"
import { Check, PackagePlus, RotateCcw, X } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { formatRelative } from "@/lib/format"
import { configKept, packageDetail, packageFailure, packageSteps, packageTitle, packageVerb } from "@/lib/packages"
import type { PackageRequest } from "@/lib/types"
import { cn } from "@/lib/utils"
import { LogView } from "./hosting"
import { StatusBadge } from "./status"
import { packagesTone, toneClasses } from "./tone"

/** What a person can do with a request (the one being sent shows a spinner). */
export type PackageAction = "install" | "deny" | "retry"

// A finger needs more than the compact desktop button.
const touchable = "max-md:h-11 max-md:flex-1 max-md:text-sm"

/**
 * An agent asking for programs in its machine: who asks for what and why,
 * the decision while it is pending (and what it means), then how far the
 * installation is and how it ended. `banner` is the full-width strip on top
 * of a conversation.
 */
export function PackageRequestCard({
  request: r,
  step,
  now,
  conversation,
  canDecide = false,
  busy,
  onAnswer,
  onRetry,
  onDismiss,
  variant = "card",
  className,
  ref,
}: {
  request: PackageRequest
  /** Where it is in packageSteps (packageStep). */
  step: number
  now: number
  /** The conversation it was asked in, to link it. */
  conversation?: { id: string; name: string }
  canDecide?: boolean
  busy?: PackageAction
  onAnswer?: (install: boolean) => void
  onRetry?: () => void
  /** Puts a failed one away. */
  onDismiss?: () => void
  variant?: "card" | "banner"
  className?: string
  ref?: React.Ref<HTMLDivElement>
}) {
  const pending = r.state === "pending"
  const failed = r.state === "failed"
  const progress = r.state === "building" || r.state === "restarting" || r.state === "done"
  const one = r.packages.length === 1
  const retry = failed && canDecide && !r.unknown_package // a name that doesn't exist fails the same way every time
  const detail = failed ? packageDetail(r) : ""
  return (
    <div
      ref={ref}
      tabIndex={-1}
      role="group"
      aria-label={packageTitle(r)}
      data-slot="package-request"
      data-state={r.state}
      className={cn(
        "flex flex-wrap items-start gap-3 px-4 py-3 text-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset",
        variant === "banner" && "border-b",
        variant === "banner" && (pending ? "border-warning/40 bg-warning/10" : "bg-muted/40"),
        className,
      )}
    >
      {/* Read out as it advances. */}
      <span role="status" className="sr-only">
        {packageTitle(r)}
        {progress && r.state !== "done" && step >= 0 ? `: ${packageSteps[step]}` : ""}
      </span>
      <span
        className={cn(
          "mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-lg",
          toneClasses[packagesTone[r.state]].soft,
        )}
      >
        <PackagePlus className="size-4" />
      </span>
      <div className="min-w-0 flex-1 basis-64 space-y-1.5">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <p className="min-w-0 break-words">
            {pending && <b>{r.agent_name} </b>}
            {packageVerb(r)}{" "}
            {r.packages.map((name, i) => (
              <React.Fragment key={name}>
                {i > 0 && (i === r.packages.length - 1 ? " y " : ", ")}
                <code className="inline-block max-w-full rounded bg-foreground/[0.07] px-1 font-mono text-[0.85em]">
                  {name}
                </code>
              </React.Fragment>
            ))}
            {!pending && (
              <>
                {" en "}
                <b>{r.agent_name}</b>
              </>
            )}
          </p>
          {pending && <StatusBadge tone={packagesTone.pending}>Esperando decisión</StatusBadge>}
        </div>
        <p className="break-words text-muted-foreground">
          <span className="font-medium">Motivo del agente:</span> {r.reason}
        </p>
        {pending && canDecide && (
          <p className="break-words">
            {one ? "Si lo instalas, queda" : "Si los instalas, quedan"} en la máquina de {r.agent_name} para todas sus
            conversaciones, y {r.agent_name} se reinicia cuando termine lo que está haciendo.
          </p>
        )}
        {pending && r.approval_id && (
          <p className={toneClasses.warning.text}>También se preguntó en el chat: cualquiera que esté en él puede aprobarlo.</p>
        )}
        <p className="text-xs text-muted-foreground">
          {conversation && (
            <>
              <Link to={`/inbox/${conversation.id}`} className="underline-offset-2 hover:text-foreground hover:underline">
                {conversation.name}
              </Link>
              {" · "}
            </>
          )}
          {formatRelative(r.created_at, now)}
          {pending && ` · vence ${formatRelative(r.expires_at, now)}`}
          <DecidedBy request={r} />
        </p>
        {progress && <Steps step={step} />}
        {r.state === "restarting" && step === 1 && (
          <p className="text-xs text-muted-foreground">
            Ya está preparado: {r.agent_name} se reinicia en cuanto termine lo que está haciendo.
          </p>
        )}
        {failed && (
          <div className="space-y-1.5">
            <p className={toneClasses.danger.text}>{packageFailure(r)}</p>
            <p className="text-xs text-muted-foreground">
              {configKept(r) && "Su configuración no cambió: "}
              {r.agent_name} sigue trabajando como antes.
            </p>
            {detail && (
              <details className="text-xs">
                <summary className="cursor-pointer text-muted-foreground hover:text-foreground">Ver detalle</summary>
                <LogView text={detail} className="mt-1.5 max-h-48 text-xs" />
              </details>
            )}
          </div>
        )}
        {pending && !canDecide && (
          <p className="text-xs text-muted-foreground">Decide alguien con permiso para editar agentes.</p>
        )}
      </div>
      {pending && canDecide && (
        <div className="flex gap-2 max-md:w-full">
          <Button size="sm" variant="outline" className={touchable} disabled={!!busy} onClick={() => onAnswer?.(false)}>
            {busy === "deny" ? <Spinner /> : <X />} No instalar
          </Button>
          <Button size="sm" className={touchable} disabled={!!busy} onClick={() => onAnswer?.(true)}>
            {busy === "install" ? <Spinner /> : <Check />} Instalar
          </Button>
        </div>
      )}
      {failed && (retry || onDismiss) && (
        <div className="flex gap-2 max-md:w-full">
          {onDismiss && (
            <Button size="sm" variant="ghost" className={touchable} disabled={!!busy} onClick={onDismiss}>
              <X /> Descartar
            </Button>
          )}
          {retry && (
            <Button size="sm" variant="outline" className={touchable} disabled={!!busy} onClick={onRetry}>
              {busy === "retry" ? <Spinner /> : <RotateCcw />} Reintentar
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

function DecidedBy({ request: r }: { request: PackageRequest }) {
  if (r.automatic) return " · instalación automática, sin aprobación"
  if (!r.decided_by) return null
  return (
    <>
      {" · "}
      {r.state === "denied" ? "lo rechazó" : "lo aprobó"} <b className="font-medium">{r.decided_by}</b>
      {r.decided_in_chat && " en el chat"}
    </>
  )
}

/** One line for a request that ended a while ago: what came of it, who decided and when. */
export function LastPackageRequest({ request: r, now, className }: { request: PackageRequest; now: number; className?: string }) {
  return (
    <p className={cn("flex items-start gap-2 text-sm text-muted-foreground", className)}>
      <PackagePlus className="mt-0.5 size-4 shrink-0" />
      <span className="min-w-0 break-words">
        Último pedido de programas: <span className="text-foreground">{packageTitle(r)}</span>
        <DecidedBy request={r} />
        {" · "}
        <Link to={`/inbox/${r.conversation_id}`} className="underline-offset-2 hover:text-foreground hover:underline">
          {formatRelative(r.ended_at ?? r.updated_at, now)}
        </Link>
      </span>
    </p>
  )
}

function Steps({ step }: { step: number }) {
  const last = packageSteps.length - 1
  return (
    <ol aria-label="Progreso" className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
      {packageSteps.map((label, i) => {
        const done = i < step || step === last
        const current = i === step && !done
        return (
          <li
            key={label}
            aria-current={current ? "step" : undefined}
            className={cn(
              "flex items-center gap-1.5",
              current ? "font-medium text-foreground" : done ? toneClasses.success.text : "text-muted-foreground",
            )}
          >
            {done ? (
              <Check className="size-3.5" />
            ) : current ? (
              <Spinner className="size-3.5" />
            ) : (
              <span className="size-1.5 rounded-full bg-muted-foreground/40" />
            )}
            {label}
          </li>
        )
      })}
    </ol>
  )
}

// Tone: the one place status → color meaning lives (see index.css).

import type {
  ApprovalStatus,
  BuildState,
  CustomsStatus,
  DockStatus,
  PackageState,
  ShipStatus,
  SlotState,
  ToolStatus,
  TurnOutcome,
  VaultMode,
} from "@/lib/types"

export type Tone = "neutral" | "brand" | "success" | "warning" | "danger" | "info"

/** Classes per tone, by surface. Use these instead of raw colors. */
export const toneClasses: Record<Tone, { dot: string; soft: string; text: string; ring: string; on: string }> = {
  neutral: {
    dot: "bg-muted-foreground/60",
    soft: "bg-muted text-muted-foreground",
    text: "text-muted-foreground",
    ring: "ring-border",
    on: "data-[state=on]:bg-muted data-[state=on]:text-foreground",
  },
  brand: {
    dot: "bg-primary",
    soft: "bg-primary/10 text-primary",
    text: "text-primary",
    ring: "ring-primary/30",
    on: "data-[state=on]:bg-primary/10 data-[state=on]:text-primary",
  },
  success: {
    dot: "bg-success",
    soft: "bg-success/12 text-success dark:bg-success/15",
    text: "text-success",
    ring: "ring-success/30",
    on: "data-[state=on]:bg-success/12 data-[state=on]:text-success",
  },
  warning: {
    dot: "bg-warning",
    soft: "bg-warning/15 text-[color-mix(in_oklch,var(--warning),var(--foreground)_35%)] dark:text-warning",
    text: "text-[color-mix(in_oklch,var(--warning),var(--foreground)_35%)] dark:text-warning",
    ring: "ring-warning/35",
    on: "data-[state=on]:bg-warning/15 data-[state=on]:text-[color-mix(in_oklch,var(--warning),var(--foreground)_35%)] dark:data-[state=on]:text-warning",
  },
  danger: {
    dot: "bg-destructive",
    soft: "bg-destructive/10 text-destructive dark:bg-destructive/15",
    text: "text-destructive",
    ring: "ring-destructive/30",
    on: "data-[state=on]:bg-destructive/10 data-[state=on]:text-destructive",
  },
  info: {
    dot: "bg-info",
    soft: "bg-info/12 text-info dark:bg-info/15",
    text: "text-info",
    ring: "ring-info/30",
    on: "data-[state=on]:bg-info/12 data-[state=on]:text-info",
  },
}

export const customsTone: Record<CustomsStatus, Tone> = {
  allowed: "success",
  pending: "warning",
  denied: "danger",
}

export const customsLabel: Record<CustomsStatus, string> = {
  allowed: "Permitido",
  pending: "En aduana",
  denied: "Bloqueado",
}

export const dockTone: Record<DockStatus, Tone> = {
  linked: "success",
  linking: "warning",
  logged_out: "neutral",
  failed: "danger",
}

export const dockLabel: Record<DockStatus, string> = {
  linked: "Conectado",
  linking: "Vinculando",
  logged_out: "Desvinculado",
  failed: "Falló",
}

export const shipTone: Record<ShipStatus, Tone> = {
  held: "warning",
  queued: "neutral",
  claimed: "info",
  handled: "success",
  pending: "neutral",
  sent: "success",
  failed: "danger",
}

export const shipLabel: Record<ShipStatus, string> = {
  held: "Retenido",
  queued: "En cola",
  claimed: "Con el agente",
  handled: "Atendido",
  pending: "Enviando",
  sent: "Enviado",
  failed: "Falló",
}

export const slotTone: Record<SlotState, Tone> = {
  stopped: "neutral",
  starting: "warning",
  running: "success",
  stopping: "warning",
  failed: "danger",
}

export const slotLabel: Record<SlotState, string> = {
  stopped: "Detenida",
  starting: "Arrancando",
  running: "En marcha",
  stopping: "Deteniéndose",
  failed: "Falló",
}

export const buildTone: Record<BuildState, Tone> = {
  building: "warning",
  ready: "success",
  failed: "danger",
}

export const buildLabel: Record<BuildState, string> = {
  building: "Construyendo",
  ready: "Lista",
  failed: "Falló",
}

/** What a vault grant allows: write includes read. */
export const vaultModeTone: Record<VaultMode, Tone> = {
  read: "info",
  write: "brand",
}

export const vaultModeLabel: Record<VaultMode, string> = {
  read: "Lectura",
  write: "Escritura",
}

/** How a home's file differs from the version it's compared with. */
export type HomeChange = "added" | "changed" | "removed"

/** A tool call an agent is making (live activity). */
export const toolTone: Record<ToolStatus, Tone> = {
  pending: "neutral",
  in_progress: "info",
  completed: "success",
  failed: "danger",
}

export const turnTone: Record<TurnOutcome, Tone> = {
  acked: "neutral",
  released: "danger",
  dropped: "warning",
}

/** An approval an agent asked people (pending = waiting on someone). */
export const approvalTone: Record<ApprovalStatus, Tone> = {
  pending: "warning",
  answered: "success",
  cancelled: "neutral",
  expired: "neutral",
}

export const approvalLabel: Record<ApprovalStatus, string> = {
  pending: "Esperando respuesta",
  answered: "Respondida",
  cancelled: "Cancelada",
  expired: "Venció",
}

/** An agent's package request (pending = waiting on someone). */
export const packagesTone: Record<PackageState, Tone> = {
  pending: "warning",
  building: "info",
  restarting: "info",
  done: "success",
  denied: "neutral",
  expired: "neutral",
  failed: "danger",
}

export const toolLabel: Record<ToolStatus, string> = {
  pending: "En espera",
  in_progress: "Ejecutando",
  completed: "Listo",
  failed: "Falló",
}

export const homeChangeTone: Record<HomeChange, Tone> = {
  added: "success",
  changed: "warning",
  removed: "danger",
}

export const homeChangeLabel: Record<HomeChange, string> = {
  added: "Nuevo",
  changed: "Cambiado",
  removed: "Quitado",
}

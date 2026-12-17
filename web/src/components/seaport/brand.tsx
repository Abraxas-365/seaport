import * as React from "react"
import { Activity, Mail, MessageCircle, Webhook, Zap } from "lucide-react"

import type { Channel } from "@/lib/types"
import { cn } from "@/lib/utils"

/** Seaport's mark: an anchor ring, drawn so it reads at 16px. */
export function SeaportMark({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg viewBox="0 0 32 32" fill="none" aria-hidden className={cn("size-6", className)} {...props}>
      <rect width="32" height="32" rx="9" className="fill-primary" />
      <g
        className="stroke-primary-foreground"
        strokeWidth="2.2"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <circle cx="16" cy="9.5" r="2.6" />
        <path d="M16 12.1V25" />
        <path d="M11.5 16h9" />
        <path d="M8.5 19.5c.6 3.4 3.7 5.5 7.5 5.5s6.9-2.1 7.5-5.5" />
      </g>
    </svg>
  )
}

export function SeaportLogo({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-2", className)}>
      <SeaportMark />
      <span className="font-heading text-[0.95rem] font-semibold tracking-tight">Seaport</span>
    </span>
  )
}

export const channelLabel: Record<Channel, string> = {
  whatsapp: "WhatsApp",
  api: "API",
  github: "GitHub",
  jira: "Jira",
  slack: "Slack",
  webhook: "Webhook",
  email: "Correo",
  datadog: "Datadog",
  notion: "Notion",
}

/** Whether the crew can answer on a channel (mirrors dock.Channel.Replies). */
export const channelReplies: Record<Channel, boolean> = {
  whatsapp: true,
  api: true,
  github: true,
  jira: true,
  slack: true,
  webhook: false,
  email: true,
  datadog: false,
  notion: true,
}

/** Whether a channel can open a conversation at a destination (mirrors dock.Channel.Opens). */
export const channelOpens: Record<Channel, boolean> = {
  whatsapp: true,
  api: true,
  github: false,
  jira: false,
  slack: true,
  webhook: false,
  email: false,
  datadog: false,
  notion: false,
}

/** GitHub's mark (lucide has no brand icons). */
export function GitHubMark({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden className={className} {...props}>
      <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8Z" />
    </svg>
  )
}

/** Jira's mark (lucide has no brand icons). */
export function JiraMark({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden className={className} {...props}>
      <path d="M11.571 11.513H0a5.218 5.218 0 0 0 5.232 5.215h2.13v2.057A5.215 5.215 0 0 0 12.575 24V12.518a1.005 1.005 0 0 0-1.005-1.005zm5.723-5.756H5.736a5.215 5.215 0 0 0 5.215 5.214h2.129v2.058a5.218 5.218 0 0 0 5.215 5.214V6.758a1.001 1.001 0 0 0-1.001-1.001zM23.013 0H11.455a5.215 5.215 0 0 0 5.215 5.215h2.129v2.057A5.215 5.215 0 0 0 24 12.483V1.005A1.001 1.001 0 0 0 23.013 0Z" />
    </svg>
  )
}

/** Notion's "N" cube, simplified (lucide has no brand icons). */
export function NotionMark({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" aria-hidden className={className} {...props}>
      <path d="M2.5 3.2 10.6 2.5l2.9 2v9l-9.1.6-1.9-2.4z" />
      <path d="M2.5 3.2 4.6 5.2l8.9-.7M4.6 5.2v8.9" />
      <path d="M6.6 12V7.2l3.7 4.6V6.9" strokeLinecap="round" />
    </svg>
  )
}

/** Slack's hash, simplified (lucide has no brand icons). */
export function SlackMark({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" aria-hidden className={className} {...props}>
      <path d="M6 2 4.8 14M11.2 2 10 14M2.5 5.8h11M2 10.2h11" />
    </svg>
  )
}

/** Channel glyph on a channel-colored tile. */
export function ChannelIcon({
  channel,
  size = "md",
  className,
}: {
  channel: Channel
  size?: "sm" | "md" | "lg"
  className?: string
}) {
  const Icon =
    channel === "whatsapp"
      ? MessageCircle
      : channel === "github"
        ? GitHubMark
        : channel === "jira"
          ? JiraMark
          : channel === "slack"
            ? SlackMark
            : channel === "webhook"
              ? Zap
              : channel === "email"
                ? Mail
                : channel === "datadog"
                  ? Activity
                  : channel === "notion"
                    ? NotionMark
                    : Webhook
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center justify-center rounded-lg",
        channel === "whatsapp"
          ? "bg-[oklch(0.94_0.06_155)] text-[oklch(0.45_0.13_155)] dark:bg-[oklch(0.3_0.06_155)] dark:text-[oklch(0.85_0.12_155)]"
          : channel === "github"
            ? "bg-foreground text-background"
            : channel === "jira"
              ? "bg-[oklch(0.94_0.04_255)] text-[oklch(0.45_0.17_255)] dark:bg-[oklch(0.3_0.07_255)] dark:text-[oklch(0.82_0.1_255)]"
              : channel === "slack"
                ? "bg-[oklch(0.35_0.1_330)] text-white dark:bg-[oklch(0.4_0.1_330)]"
                : channel === "webhook"
                  ? "bg-[oklch(0.95_0.07_85)] text-[oklch(0.5_0.13_70)] dark:bg-[oklch(0.32_0.07_75)] dark:text-[oklch(0.87_0.12_85)]"
                  : channel === "email"
                    ? "bg-[oklch(0.94_0.05_45)] text-[oklch(0.5_0.14_45)] dark:bg-[oklch(0.3_0.06_45)] dark:text-[oklch(0.85_0.1_45)]"
                    : channel === "datadog"
                      ? "bg-[oklch(0.93_0.07_300)] text-[oklch(0.45_0.18_300)] dark:bg-[oklch(0.3_0.08_300)] dark:text-[oklch(0.85_0.1_300)]"
                      : channel === "notion"
                        ? "bg-background text-foreground ring-1 ring-border"
                        : "bg-secondary text-secondary-foreground",
        size === "sm" && "size-6 [&_svg]:size-3.5",
        size === "md" && "size-8 [&_svg]:size-4",
        size === "lg" && "size-11 rounded-xl [&_svg]:size-5",
        className,
      )}
      aria-label={channelLabel[channel]}
    >
      <Icon />
    </span>
  )
}

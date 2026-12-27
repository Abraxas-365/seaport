// What Seaport tells an agent when its package request ends is written for the
// agent, in English (packagesOutcome in internal/hosting/hostingsvc/packages.go,
// sent by Packages.Tell in internal/ship/shipsvc/packages.go). People read this.

import type { Ship } from "./types"

/** ship.SystemPackages: the sender of those notices. */
export const packagesSender = "system:packages"

const names = String.raw`([^\s,]+(?:, [^\s,]+)*)`
const outcomes: [RegExp, (m: RegExpMatchArray) => string][] = [
  [new RegExp(`^installed: ${names}\\. `), (m) => `${installed(m[1].split(", "))} ${list(m[1])}.`],
  [new RegExp(`^denied by (.+): ${names}\\. Go on`), (m) => `${m[1]} decidió no instalar ${list(m[2])}.`],
  [new RegExp(`^nobody decided in time: ${names}\\. `), (m) => `Nadie decidió a tiempo si instalar ${list(m[1])}.`],
  [
    new RegExp(`^(?:approved, but they )?could not be installed: ${names}\\. (?:Debian has no package "([^"]+)")?`),
    (m) => `No se pudo instalar ${list(m[1])}${m[2] ? `: Debian no tiene ningún programa llamado «${m[2]}»` : ""}.`,
  ],
]

/** "Se instaló" for one program, "Se instalaron" for more. */
export function installed(packages: string[]): string {
  return packages.length === 1 ? "Se instaló" : "Se instalaron"
}

function list(joined: string): string {
  const all = joined.split(", ")
  return all.length === 1 ? all[0] : `${all.slice(0, -1).join(", ")} y ${all[all.length - 1]}`
}

/** The notice in plain Spanish; null for any other message (or a wording this doesn't know). */
export function packageNotice(s: Pick<Ship, "sender_id" | "text">): string | null {
  if (s.sender_id !== packagesSender) return null
  const text = s.text.replace(/^@\S+ \[packages\] /, "")
  for (const [pattern, say] of outcomes) {
    const m = text.match(pattern)
    if (m) return say(m)
  }
  return null
}

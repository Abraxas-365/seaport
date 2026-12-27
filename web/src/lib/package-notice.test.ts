import { expect, it } from "vitest"

import { shipPreview } from "./format"
import { packageNotice, packagesSender } from "./package-notice"
import type { Ship } from "./types"

const notice = (text: string, sender_id = packagesSender) => packageNotice({ sender_id, text: `@worker [packages] ${text}` })

// The texts of packagesOutcome (internal/hosting/hostingsvc/packages.go).
it.each([
  ["installed: ffmpeg. You were restarted on the new machine (running processes and /tmp are gone).", "Se instaló ffmpeg."],
  ["installed: a, python3.11, c. You were restarted on the new machine.", "Se instalaron a, python3.11 y c."],
  ["denied by Luis: ops: ffmpeg, tree. Go on without them; don't ask for them again.", "Luis: ops decidió no instalar ffmpeg y tree."],
  ["nobody decided in time: ffmpeg. Go on without them, or ask again if you still need them.", "Nadie decidió a tiempo si instalar ffmpeg."],
  [
    'approved, but they could not be installed: ffmpegg. Debian has no package "ffmpegg": look for the right name before asking again.',
    "No se pudo instalar ffmpegg: Debian no tiene ningún programa llamado «ffmpegg».",
  ],
  ["approved, but they could not be installed: ffmpeg. Why: the build took too long. End of the build's output:\nE: x", "No se pudo instalar ffmpeg."],
  ["could not be installed: ffmpeg. Why: the build took too long.", "No se pudo instalar ffmpeg."],
])("%s", (text, said) => expect(notice(text)).toBe(said))

it("leaves alone what isn't a notice, or one it doesn't know", () => {
  expect(notice("installed: ffmpeg. You were restarted.", "+34600000001")).toBeNull()
  expect(notice("something new")).toBeNull()
})

it("the inbox shows the notice as people read it", () => {
  const ship = { direction: "in", sender_id: packagesSender, text: "@worker [packages] installed: ffmpeg. You were restarted." } as Ship
  expect(shipPreview(ship)).toBe("Se instaló ffmpeg.")
})

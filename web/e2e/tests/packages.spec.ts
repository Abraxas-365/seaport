import { join } from "node:path"
import { test, expect, type Page } from "@playwright/test"

// `TestUIPackages` (internal/bootstrap/ui_packages_test.go): a hosted agent on
// a fake container engine; the control server makes the agent ask and work,
// and ends the builds. Skipped in the other runs.
const control = process.env.SEAPORT_UI_PACKAGES_CONTROL
const agent = process.env.SEAPORT_UI_PACKAGES_AGENT
const conversation = process.env.SEAPORT_UI_PACKAGES_CONVERSATION
test.skip(!control, "run through `SEAPORT_TEST_UI=1 go test -run TestUIPackages ./internal/bootstrap/`")

async function step(name: string, body = "") {
  const res = await fetch(`${control}/${name}`, { method: "POST", body })
  if (!res.ok) throw new Error(`${name}: ${res.status}`)
}
const ask = (packages: string[], reason: string) => step("ask", JSON.stringify({ packages, reason }))

/** Saves a screenshot when SEAPORT_UI_SHOTS names a directory. */
async function shot(page: Page, name: string) {
  const dir = process.env.SEAPORT_UI_SHOTS
  if (dir) await page.screenshot({ path: join(dir, `${name}.png`), animations: "disabled" })
}

/** The card of a request, whatever its state (its title names the programs). */
const request = (page: Page, names: string) =>
  page.getByRole("group", { name: new RegExp(`(instalar|Instalando|instaló|instalaron) ${names}( en worker)?$`) })
const current = (page: Page, label: string) =>
  request(page, "ffmpeg").getByRole("listitem").filter({ hasText: label })

/** The same screen in both themes. */
async function shots(page: Page, name: string) {
  await shot(page, name)
  if (!process.env.SEAPORT_UI_SHOTS) return
  await page.evaluate(() => document.documentElement.classList.add("dark"))
  await shot(page, `${name}-oscuro`)
  await page.evaluate(() => document.documentElement.classList.remove("dark"))
}

test("a person approves a package from Aduana and follows it to the end; a failed one says why", async ({ page }) => {
  await page.goto("/")
  await page.getByLabel("Token de administrador").fill(process.env.SEAPORT_UI_TOKEN!)
  await page.getByRole("button", { name: "Entrar" }).click()
  await expect(page.getByRole("link", { name: "Muelles" })).toBeVisible()

  // The setting.
  await page.goto(`/agents/${agent}#configuracion`)
  const setting = page.getByRole("radiogroup", { name: "¿Puede pedir que le instalen programas?" })
  await expect(setting.getByRole("radio", { name: /apruebo en la plataforma/ })).toBeChecked()
  await expect(setting.getByText(/Cualquiera en el chat podrá aprobar/)).toBeVisible()
  await setting.scrollIntoViewIfNeeded()
  await shot(page, "1-ajuste")

  // Asked: it appears live in Aduana, on the agent's page and in the conversation.
  await page.goto("/customs")
  await expect(page.getByText("Nadie esperando")).toBeVisible()
  await ask(["ffmpeg"], "Para convertir a MP4 el video que mandó la clienta.")
  const card = request(page, "ffmpeg")
  await expect(card.getByText("Para convertir a MP4 el video que mandó la clienta.")).toBeVisible()
  await expect(card.getByText(/queda en la máquina de worker para todas sus conversaciones/)).toBeVisible()
  await shots(page, "2-aduana")
  await page.goto(`/agents/${agent}`)
  await expect(card.getByRole("button", { name: "Instalar", exact: true })).toBeVisible()
  await shot(page, "3-agente")
  await page.goto(`/inbox/${conversation}`)
  await expect(card.getByRole("button", { name: "No instalar" })).toBeVisible()
  await shots(page, "4-conversacion")

  // Approved while the agent works.
  await step("work")
  await card.getByRole("button", { name: "Instalar", exact: true }).click()
  await expect(current(page, "Preparando")).toHaveAttribute("aria-current", "step")
  await expect(card.getByRole("button")).toHaveCount(0)
  await shot(page, "5-preparando")
  await step("build", "sha256:img2")
  await expect(current(page, "Esperando que el agente termine")).toHaveAttribute("aria-current", "step")
  await expect(card.getByText(/se reinicia en cuanto termine/)).toBeVisible()
  await shot(page, "6-esperando")
  await step("finish")
  await expect(page.getByRole("group", { name: "Se instaló ffmpeg en worker" })).toBeVisible()
  // The agent's notice reads as a sentence for people.
  await expect(page.getByText("Lo que leyó el agente")).toBeVisible()
  await shots(page, "7-listo")
  await step("connect")

  // A package Debian doesn't have.
  await ask(["ffmpegg"], "Para cortar el audio.")
  const failed = request(page, "ffmpegg")
  await failed.getByRole("button", { name: "Instalar", exact: true }).click()
  await step("build", "fail:E: Unable to locate package ffmpegg")
  await expect(failed.getByText("Debian no tiene ningún programa llamado «ffmpegg».")).toBeVisible()
  await expect(failed.getByText(/no cambió: worker sigue trabajando/)).toBeVisible()
  await shots(page, "8-fallo")
  await page.goto("/customs")
  await expect(failed).toBeVisible()
  await shot(page, "8-fallo-aduana")
  await failed.getByRole("button", { name: "Descartar" }).click()
  await expect(failed).toHaveCount(0)
  await page.goto(`/agents/${agent}`)
  await expect(page.getByText("No se pudo instalar ffmpegg en worker")).toBeVisible()
  await shot(page, "8-agente-ultimo")

  // Phone width: nothing overflows sideways.
  await page.setViewportSize({ width: 390, height: 844 })
  await ask(["imagemagick", "poppler-utils"], "Para leer los PDF escaneados que llegan al chat y sacar las imágenes.")
  await page.goto("/customs")
  const two = request(page, "imagemagick, poppler-utils")
  await expect(two.getByRole("button", { name: "Instalar", exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  await shots(page, "9-movil")
  await page.goto(`/inbox/${conversation}`)
  await expect(two.getByRole("button", { name: "Instalar", exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  await shot(page, "9-movil-conversacion")
  await two.getByRole("button", { name: "No instalar" }).click()
  await expect(page.getByRole("group", { name: "No se instalaron imagemagick, poppler-utils en worker" })).toBeVisible()
})

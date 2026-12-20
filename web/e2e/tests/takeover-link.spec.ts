import { request } from "@playwright/test"

import { test, expect, unique } from "../fixtures"

// A takeover notice's one-time link, opened on a phone with no Seaport
// session: who asks and why, the agent's browser (off here: the runtime is
// off in TestUI), Listo; the link opens once. The takeover is asked over
// the crew API as the connector's page detector would, with a crew token.
test.use({ storageState: { cookies: [], origins: [] }, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })

test("a takeover link opens once, without signing in, and Listo ends the takeover", async ({ page, browser, api, baseURL }) => {
  const ag = await api.post<{ id: string; name: string }>("/api/v1/agents", { name: unique("phone") })
  await api.put(`/api/v1/agents/${ag.id}/config`, {
    base: 0,
    browser: true,
    browser_assist: "conversation",
    browser_link: "direct",
  })
  const dock = await api.post<{ id: string }>("/api/v1/docks", { channel: "api", name: unique("link") })
  await api.put(`/api/v1/docks/${dock.id}/agents/${ag.id}`, { default: true })
  await api.allow(dock.id)
  const { conversation } = await api.inject(dock.id, unique("+3460000"), "hola")
  const tok = await api.post<{ value: string }>("/api/v1/crew/tokens", { name: "laptop", agent_id: ag.id })
  const crew = await request.newContext({ baseURL, extraHTTPHeaders: { Authorization: `Bearer ${tok.value}` } })
  const asked = await crew.post("/crew/takeovers", {
    data: { host: "app.example.com", kind: "2fa", note: "pagar la factura", conversation_id: conversation },
  })
  expect(asked.status()).toBe(201)
  expect((await asked.json()).notified).toBe(true)
  await crew.dispose()

  const ships = await api.get<{ items: { text: string }[] }>(`/api/v1/conversations/${conversation}/ships`)
  const link = ships.items.map((s) => /\S+\/takeover#[A-Za-z0-9_-]{43}/.exec(s.text)?.[0]).find(Boolean)
  expect(link).toBeTruthy()

  await page.goto(link!)
  await expect(page.getByText(/necesita que introduzcas el código 2FA en/)).toBeVisible()
  await expect(page.getByText("Qué hacía: pagar la factura")).toBeVisible()
  await expect(page.getByText("El navegador está apagado")).toBeVisible()
  // The token leaves the address once traded; a reload goes on with the cookie.
  expect(new URL(page.url()).hash).toBe("")
  await page.reload()
  await expect(page.getByRole("button", { name: "Listo" })).toBeVisible()

  // Whoever got the message second sees it was opened.
  const other = await browser.newContext({ storageState: { cookies: [], origins: [] } })
  const second = await other.newPage()
  await second.goto(link!)
  await expect(second.getByText("Este enlace ya se abrió")).toBeVisible()
  await other.close()
  const after = await api.get<{ items: { text: string }[] }>(`/api/v1/conversations/${conversation}/ships`)
  expect(after.items[0].text).toContain("Alguien abrió el enlace")

  await page.getByRole("button", { name: "Listo" }).click()
  await expect(page.getByText(/El agente recibe el aviso/)).toBeVisible()
  const done = await api.get<{ takeovers: unknown[] }>(`/api/v1/agents/${ag.id}`)
  expect(done.takeovers).toHaveLength(0)

  await api.delete(`/api/v1/agents/${ag.id}`)
})

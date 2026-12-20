import * as React from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { Check, Clock, Lock } from "lucide-react"

import { api, ApiError } from "@/lib/api"
import { formatRelative, formatTime } from "@/lib/format"
import { useNow } from "@/lib/hooks"
import type { TakeoverView } from "@/lib/types"
import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { BrowserScreen, Mono, SeaportMark, takeoverLabel } from "@/components/seaport"

/** The takeover link's query (the cookie's session; the token's answer seeds it). */
const sessionKey = ["takeover-link"] as const

// One trade per token, whatever React does with effects (StrictMode runs
// them twice): a second POST of the same token is refused as opened.
const trades = new Map<string, Promise<TakeoverView>>()
function trade(token: string) {
  let p = trades.get(token)
  if (!p) {
    p = api.openTakeoverLink(token)
    trades.set(token, p)
  }
  return p
}

type Failure = "opened" | "ended" | "error"

/**
 * A takeover link's page (`/takeover#<token>`, from the notice in a chat):
 * no Seaport session. The token is traded once for the takeover cookie and
 * dropped from the address; then the page shows who asks and why, the
 * agent's browser full screen (made for a phone: tap, drag, pinch) and
 * Listo. Reloading keeps working through the cookie until the takeover
 * ends.
 */
export function TakeoverPage() {
  const qc = useQueryClient()
  // The token, read once: the fragment never reaches the server or a preview.
  const [token] = React.useState(() => location.hash.replace(/^#/, ""))
  const [traded, setTraded] = React.useState(token === "")
  const [failure, setFailure] = React.useState<Failure | null>(null)
  const [done, setDone] = React.useState(false)

  React.useEffect(() => {
    if (!token) return
    // The fragment leaves the address once the token is spent (traded, or
    // refused for good); a failure that may pass (network, 5xx) keeps it,
    // so reloading tries again.
    const forget = () => history.replaceState(null, "", location.pathname + location.search)
    let cancelled = false
    trade(token)
      .then((v) => {
        forget()
        if (cancelled) return
        qc.setQueryData(sessionKey, v)
        setTraded(true)
      })
      .catch(async (err: unknown) => {
        const final = err instanceof ApiError && err.status >= 400 && err.status < 500
        if (final) forget()
        else trades.delete(token)
        if (cancelled) return
        // Opened already: by this browser (the link tapped again) its
        // cookie still works; else someone else has it.
        try {
          qc.setQueryData(sessionKey, await api.takeoverSession())
          forget()
          setTraded(true)
        } catch {
          setFailure(err instanceof ApiError && err.status === 409 ? "opened" : err instanceof ApiError && err.status === 404 ? "ended" : "error")
        }
      })
    return () => {
      cancelled = true
    }
  }, [token, qc])

  const session = useQuery({
    queryKey: sessionKey,
    queryFn: api.takeoverSession,
    enabled: traded && !failure && !done,
    // Listo elsewhere or the sweep ends it: the page follows.
    refetchInterval: 20_000,
    retry: false,
  })
  const ended = session.error instanceof ApiError && (session.error.status === 401 || session.error.status === 404)

  if (done) return <Notice icon="done" title="Listo" body="El agente recibe el aviso y sigue con su trabajo. Ya puedes cerrar esta página." />
  if (failure === "opened")
    return (
      <Notice
        title="Este enlace ya se abrió"
        body="Sirve una sola vez y ya lo abrió alguien. Si no fuiste tú, avisa a quien administre Seaport; quien tenga acceso a la app web puede abrir el navegador del agente desde allí."
      />
    )
  if (failure === "ended" || (traded && ended))
    return (
      <Notice
        title="El enlace ya no sirve"
        body="Caducó o el agente ya no necesita a nadie en su navegador. Si te lo vuelve a pedir, llegará un aviso nuevo."
      />
    )
  if (failure === "error" || session.isError)
    return <Notice title="No se pudo abrir" body="El enlace no es válido o Seaport no respondió. Prueba otra vez en un momento." />
  if (!session.data)
    return (
      <div className="flex min-h-svh items-center justify-center bg-canvas">
        <Spinner className="size-6" />
      </div>
    )
  return <Takeover view={session.data} onDone={() => setDone(true)} />
}

function Takeover({ view, onDone }: { view: TakeoverView; onDone: () => void }) {
  const now = useNow(15_000)
  const [slot, setSlot] = React.useState<number | null>(view.slots[0] ?? null)
  const [ending, setEnding] = React.useState(false)
  const [error, setError] = React.useState("")
  const listo = async () => {
    setEnding(true)
    setError("")
    try {
      await api.takeoverDone()
      onDone()
    } catch (err) {
      setError(err instanceof Error ? err.message : "No se pudo")
      setEnding(false)
    }
  }
  const asked = view.by === "detector" ? "Seaport detectó que el navegador de" : "El agente"
  return (
    <div className="flex h-svh flex-col bg-canvas">
      <header className="space-y-1 border-b bg-card px-3 py-2 text-sm">
        <div className="flex items-center gap-2">
          <SeaportMark className="size-5 shrink-0" />
          <p className="min-w-0 flex-1">
            {asked} <strong>{view.agent}</strong> necesita que {takeoverLabel[view.kind] ?? takeoverLabel.other}{" "}
            <Mono>
              {view.host}
              {view.by === "detector" && view.path ? view.path : ""}
            </Mono>
          </p>
        </div>
        {view.by !== "detector" && view.note && <p className="text-muted-foreground">Qué hacía: {view.note}</p>}
        <p className="flex items-center gap-1 text-xs text-muted-foreground">
          <Clock className="size-3" /> Lo pidió {formatRelative(view.asked_at, now)} · el enlace sirve hasta las{" "}
          {formatTime(view.expires_at)}
        </p>
      </header>

      <main className="min-h-0 flex-1 p-2">
        {slot === null ? (
          <Notice
            inline
            title="El navegador está apagado"
            body="El agente no tiene ninguna instancia en marcha. Cuando arranque, recarga esta página."
          />
        ) : (
          <BrowserScreen
            key={slot}
            socket={api.takeoverSocket(slot)}
            title={
              view.slots.length > 1 ? (
                <select
                  aria-label="Instancia"
                  value={slot}
                  onChange={(e) => setSlot(Number(e.target.value))}
                  className="rounded border bg-background px-1 text-sm"
                >
                  {view.slots.map((s) => (
                    <option key={s} value={s}>
                      {view.agent}-{s}
                    </option>
                  ))}
                </select>
              ) : (
                <>
                  Navegador de <Mono>{view.agent}</Mono>
                </>
              )
            }
            sessions={false}
            fill
            footer={
              <p className="border-t px-3 py-1.5 text-xs text-muted-foreground">
                Toca para pulsar, arrastra para desplazar y pellizca para acercar. Lo que hagas aquí lo usa el agente;
                nada del vídeo se guarda.
              </p>
            }
          />
        )}
      </main>

      <footer className="flex items-center gap-2 border-t bg-card px-3 py-2">
        <p className="min-w-0 flex-1 text-xs text-muted-foreground">
          {error || "Cuando termines, pulsa Listo: el agente sigue."}
        </p>
        <Button size="lg" disabled={ending} onClick={listo}>
          {ending ? <Spinner /> : <Check />} Listo
        </Button>
      </footer>
    </div>
  )
}

function Notice({ title, body, icon, inline }: { title: string; body: string; icon?: "done"; inline?: boolean }) {
  return (
    <div className={inline ? "flex h-full items-center justify-center p-6" : "flex min-h-svh items-center justify-center bg-canvas p-6"}>
      <div className="w-full max-w-sm space-y-3 rounded-2xl border bg-card p-6 text-center shadow-sm">
        <div className="flex justify-center">
          {icon === "done" ? <Check className="size-8 text-success" /> : <Lock className="size-8 text-muted-foreground" />}
        </div>
        <h1 className="font-heading text-lg font-semibold">{title}</h1>
        <p className="text-sm text-muted-foreground">{body}</p>
      </div>
    </div>
  )
}

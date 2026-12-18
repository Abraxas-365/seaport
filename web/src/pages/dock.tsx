import * as React from "react"
import { Link, useNavigate, useParams, useSearchParams } from "react-router"
import {
  Activity,
  ArrowLeft,
  Check,
  Copy,
  ExternalLink,
  Eye,
  Link2,
  Link2Off,
  Mail,
  MapPin,
  MessageSquareOff,
  MoreHorizontal,
  Pencil,
  Plus,
  RefreshCw,
  Send,
  ShieldCheck,
  Star,
  Trash2,
  Users,
  Wrench,
  X,
  Zap,
} from "lucide-react"
import { toast } from "sonner"

import { useQueryClient } from "@tanstack/react-query"

import { api } from "@/lib/api"
import { keys } from "@/lib/query"
import {
  flatten,
  useAgents,
  useAssignAgent,
  useCan,
  useCrew,
  useDatadog,
  useDestinationActions,
  useDestinations,
  useDock,
  useDockAction,
  useDocks,
  useDockTeam,
  useGitHub,
  useEmail,
  useJira,
  useNotion,
  useSlack,
  useWebhook,
  useWhatsAppSettings,
  useSaveWhatsAppSettings,
  useInbox,
  useUnassignAgent,
} from "@/lib/hooks"
import { Perm } from "@/lib/permissions.gen"
import { formatFull, prettyHandle } from "@/lib/format"
import type {
  DockMirror,
  Destination,
  Dock,
  DockTools,
  EmailEndpoint,
  WebhookPreview,
  WebhookTemplate,
} from "@/lib/types"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import {
  AgentChip,
  ChannelIcon,
  ConfirmAction,
  ConversationRow,
  DataItem,
  DataList,
  EmptyState,
  ErrorState,
  GitHubMark,
  JiraMark,
  NotionMark,
  SlackMark,
  Mono,
  PairingPanel,
  StatusBadge,
  VaultsCard,
  channelLabel,
  channelReplies,
  dockLabel,
  dockTone,
} from "@/components/seaport"

export function DockPage() {
  const { dockId = "" } = useParams()
  const dock = useDock(dockId)
  if (dock.isError) return <ErrorState error={dock.error} onRetry={() => dock.refetch()} className="flex-1" />
  if (!dock.data)
    return (
      <div className="space-y-4 p-6">
        <Skeleton className="h-10 w-64" />
        <Skeleton className="h-64 rounded-xl" />
      </div>
    )
  return <DockDetail dock={dock.data} />
}

function DockDetail({ dock }: { dock: Dock }) {
  const navigate = useNavigate()
  const actions = useDockAction()
  const can = useCan()
  const write = can(Perm.DocksWrite)
  const wa = dock.channel === "whatsapp"
  const needsPairing = wa && dock.status !== "linked" && write

  return (
    <div className="min-h-0 flex-1 overflow-y-auto scrollbar-thin">
      <div className="border-b px-6 py-5">
        <Link
          to="/docks"
          className="mb-3 inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
        >
          <ArrowLeft className="size-3.5" /> Muelles
        </Link>
        <div className="flex flex-wrap items-center gap-3">
          <ChannelIcon channel={dock.channel} size="lg" />
          <div className="min-w-0 flex-1">
            <RenameTitle dock={dock} editable={write} />
            <div className="mt-0.5 text-sm text-muted-foreground">
              {channelLabel[dock.channel]}
              {dock.address && <> · {prettyHandle(dock.address)}</>}
            </div>
          </div>
          <StatusBadge tone={dockTone[dock.status]} pulse={dock.status === "linking"}>
            {dockLabel[dock.status]}
          </StatusBadge>
          {can(Perm.CustomsRead) && (
            <Button asChild variant="outline" size="sm">
              <Link to="/customs">
                <ShieldCheck /> Aduana
              </Link>
            </Button>
          )}
          {write && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="ghost" size="icon" aria-label="Más acciones">
                  <MoreHorizontal />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-52">
                {wa && (
                  <DropdownMenuItem onSelect={() => actions.relink.mutate(dock.id)}>
                    <RefreshCw /> {dock.status === "linked" ? "Volver a vincular" : "Generar nuevo QR"}
                  </DropdownMenuItem>
                )}
                {dock.channel === "github" && (
                  <ConfirmAction
                    trigger={
                      <DropdownMenuItem onSelect={(e) => e.preventDefault()}>
                        <Link2Off /> Desconectar la GitHub App
                      </DropdownMenuItem>
                    }
                    title="¿Desconectar la GitHub App?"
                    description={
                      <>
                        <p>Seaport desinstala la App de las cuentas donde está y olvida sus credenciales.</p>
                        <p>
                          La App sigue existiendo en GitHub (bórrala en sus ajustes si ya no la usas). Las
                          conversaciones se conservan; puedes crear otra App desde este muelle.
                        </p>
                      </>
                    }
                    actionLabel="Desconectar"
                    onConfirm={() => actions.unlink.mutateAsync(dock.id)}
                  />
                )}
                {dock.channel === "jira" && (
                  <ConfirmAction
                    trigger={
                      <DropdownMenuItem onSelect={(e) => e.preventDefault()}>
                        <Link2Off /> Desconectar Jira
                      </DropdownMenuItem>
                    }
                    title="¿Desconectar Jira?"
                    description={
                      <>
                        <p>Seaport olvida el token de API y el secreto del webhook; dejan de llegar comentarios.</p>
                        <p>
                          No se revoca nada en Jira: revoca el token en la cuenta de servicio y borra el webhook o la
                          regla de Automation. Las conversaciones se conservan.
                        </p>
                      </>
                    }
                    actionLabel="Desconectar"
                    onConfirm={() => actions.unlink.mutateAsync(dock.id)}
                  />
                )}
                {dock.channel === "notion" && (
                  <ConfirmAction
                    trigger={
                      <DropdownMenuItem onSelect={(e) => e.preventDefault()}>
                        <Link2Off /> Desconectar Notion
                      </DropdownMenuItem>
                    }
                    title="¿Desconectar Notion?"
                    description={
                      <>
                        <p>Seaport olvida el token de la conexión y el de verificación del webhook; dejan de llegar comentarios.</p>
                        <p>
                          No se borra nada en Notion: borra la suscripción del webhook y, si ya no la usas, la conexión. Las
                          conversaciones se conservan.
                        </p>
                      </>
                    }
                    actionLabel="Desconectar"
                    onConfirm={() => actions.unlink.mutateAsync(dock.id)}
                  />
                )}
                {dock.channel === "email" && (
                  <ConfirmAction
                    trigger={
                      <DropdownMenuItem onSelect={(e) => e.preventDefault()}>
                        <Link2Off /> Desconectar el buzón
                      </DropdownMenuItem>
                    }
                    title="¿Desconectar el buzón?"
                    description={
                      <>
                        <p>Seaport olvida la contraseña y deja de leer y de responder correo.</p>
                        <p>
                          No se borra nada del buzón. Si usaste una contraseña de aplicación, revócala en tu proveedor.
                          Las conversaciones se conservan; puedes conectar el buzón de nuevo.
                        </p>
                      </>
                    }
                    actionLabel="Desconectar"
                    onConfirm={() => actions.unlink.mutateAsync(dock.id)}
                  />
                )}
                {dock.channel === "slack" && (
                  <ConfirmAction
                    trigger={
                      <DropdownMenuItem onSelect={(e) => e.preventDefault()}>
                        <Link2Off /> Desconectar la Slack App
                      </DropdownMenuItem>
                    }
                    title="¿Desconectar la Slack App?"
                    description={
                      <>
                        <p>Seaport desinstala la App del espacio de trabajo (si la creó él) y olvida sus credenciales.</p>
                        <p>
                          Si la creaste a mano, bórrala en api.slack.com. Las conversaciones se conservan; puedes
                          conectar otra App desde este muelle.
                        </p>
                      </>
                    }
                    actionLabel="Desconectar"
                    onConfirm={() => actions.unlink.mutateAsync(dock.id)}
                  />
                )}
                {dock.channel === "webhook" && dock.status === "linked" && (
                  <ConfirmAction
                    trigger={
                      <DropdownMenuItem onSelect={(e) => e.preventDefault()}>
                        <Link2Off /> Cerrar el webhook
                      </DropdownMenuItem>
                    }
                    title="¿Cerrar el webhook?"
                    description={
                      <>
                        <p>Seaport olvida el secreto y la plantilla: la dirección deja de responder.</p>
                        <p>Las conversaciones se conservan; al reconectar se genera un secreto nuevo.</p>
                      </>
                    }
                    actionLabel="Cerrar"
                    onConfirm={() => actions.unlink.mutateAsync(dock.id)}
                  />
                )}
                {dock.channel === "datadog" && dock.status === "linked" && (
                  <ConfirmAction
                    trigger={
                      <DropdownMenuItem onSelect={(e) => e.preventDefault()}>
                        <Link2Off /> Cerrar el webhook
                      </DropdownMenuItem>
                    }
                    title="¿Cerrar el webhook de Datadog?"
                    description={
                      <>
                        <p>Seaport olvida el secreto: la dirección deja de responder.</p>
                        <p>Las conversaciones se conservan; al reconectar se genera un secreto nuevo.</p>
                      </>
                    }
                    actionLabel="Cerrar"
                    onConfirm={() => actions.unlink.mutateAsync(dock.id)}
                  />
                )}
                {wa && dock.status === "linked" && (
                  <ConfirmAction
                    trigger={
                      <DropdownMenuItem onSelect={(e) => e.preventDefault()}>
                        <Link2Off /> Desvincular
                      </DropdownMenuItem>
                    }
                    title="¿Desvincular este WhatsApp?"
                    description={
                      <>
                        <p>Se cierra la sesión del dispositivo en el teléfono y dejan de llegar mensajes.</p>
                        <p>Las conversaciones y el historial se conservan; puedes volver a vincularlo con un QR.</p>
                      </>
                    }
                    actionLabel="Desvincular"
                    onConfirm={() => actions.unlink.mutateAsync(dock.id)}
                  />
                )}
                <DropdownMenuSeparator />
                <ConfirmAction
                  trigger={
                    <DropdownMenuItem variant="destructive" onSelect={(e) => e.preventDefault()}>
                      <Trash2 /> Eliminar muelle
                    </DropdownMenuItem>
                  }
                  title={`¿Eliminar ${dock.name}?`}
                  description={
                    <p>
                      Se borran para siempre el muelle, <b>todas sus conversaciones, mensajes y reglas de aduana</b>.
                      Esto no se puede deshacer.
                    </p>
                  }
                  destructive
                  confirmText={dock.name}
                  actionLabel="Eliminar"
                  onConfirm={() =>
                    actions.remove.mutateAsync(dock.id).then(() => navigate("/docks", { replace: true }))
                  }
                />
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </div>
      </div>

      <div className="mx-auto max-w-4xl space-y-6 p-6">
        {needsPairing && (
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Link2 className="size-4" />
                {dock.status === "linking" ? "Escanea para vincular" : "Este muelle no está vinculado"}
              </CardTitle>
              <CardDescription>
                {dock.status === "linking"
                  ? "Seaport se conectará como un dispositivo vinculado de tu WhatsApp."
                  : dock.status === "failed"
                    ? "La vinculación falló o el código expiró."
                    : "La sesión se cerró. Genera un QR nuevo para volver a recibir mensajes."}
              </CardDescription>
            </CardHeader>
            <CardContent>
              {dock.status === "linking" ? (
                <PairingPanel qr={dock.qr_code} />
              ) : (
                <PairingPanel
                  failed
                  onRetry={() => actions.relink.mutate(dock.id)}
                  retrying={actions.relink.isPending}
                />
              )}
            </CardContent>
          </Card>
        )}

        {dock.channel === "github" && <GitHubDockCard dock={dock} write={write} />}

        {dock.channel === "jira" && <JiraDockCard dock={dock} write={write} />}
        {dock.channel === "notion" && <NotionDockCard dock={dock} write={write} />}
        {dock.channel === "slack" && <SlackDockCard dock={dock} write={write} />}
        {dock.channel === "webhook" && <WebhookDockCard dock={dock} write={write} />}
        {dock.channel === "datadog" && <DatadogDockCard dock={dock} write={write} />}
        {dock.channel === "email" && <EmailDockCard dock={dock} write={write} />}

        {can(Perm.AgentsRead) && <DockTeam dock={dock} />}

        {can(Perm.VaultsRead) && <VaultsCard kind="dock" id={dock.id} channel={dock.channel} />}

        {dock.channel === "api" && can(Perm.ShipsWrite) && <ApiDockCard dock={dock} />}

        {can(Perm.ConversationsRead) && <DockConversations dock={dock} />}

        {channelReplies[dock.channel] ? (
          <RepliesCard dock={dock} write={write} />
        ) : (
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <MessageSquareOff className="size-4" /> Respuestas
              </CardTitle>
              <CardDescription>
                Este canal solo dispara: sus mensajes despiertan al agente, pero nada se publica aquí. El agente
                responde en otra conversación del hilo (enlázala desde la conversación) o se queda callado.
              </CardDescription>
            </CardHeader>
          </Card>
        )}

        {(!channelReplies[dock.channel] || !dock.replies) && <MirrorCard dock={dock} write={write} />}

        {channelReplies[dock.channel] && dock.replies && <DestinationsCard dock={dock} write={write} />}

        {wa && <WhatsAppSeenCard dock={dock} write={write} />}

        <AgentToolsCard dock={dock} write={write} />

        <Card>
          <CardHeader>
            <CardTitle>Detalles</CardTitle>
          </CardHeader>
          <CardContent>
            <DataList>
              <DataItem label="ID">
                <Mono>{dock.id}</Mono>
              </DataItem>
              <DataItem label="Canal">{channelLabel[dock.channel]}</DataItem>
              {dock.address && (
                <DataItem label="Dirección">
                  <Mono title={dock.address}>{dock.address}</Mono>
                </DataItem>
              )}
              <DataItem label="Creado">{formatFull(dock.created_at)}</DataItem>
              <DataItem label="Actualizado">{formatFull(dock.updated_at)}</DataItem>
            </DataList>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}

/**
 * The owner's switch: may the crew answer on this dock? Off, the dock is a
 * trigger: its messages still wake the agent, but a reply here is refused
 * and the agent is told to answer on another conversation of the thread.
 */
function RepliesCard({ dock, write }: { dock: Dock; write: boolean }) {
  const { replies } = useDockAction()
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <MessageSquareOff className="size-4" /> Respuestas
        </CardTitle>
        <CardDescription>
          Con las respuestas apagadas el muelle solo dispara: sus mensajes despiertan al agente, pero nada se
          publica aquí. El agente responde en otra conversación del hilo o se queda callado.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className="flex items-center justify-between gap-4 rounded-md border px-3 py-2">
          <div className="min-w-0">
            <div className="text-sm font-medium">{dock.replies ? "La tripulación puede responder" : "Solo dispara"}</div>
            <div className="text-xs text-muted-foreground">
              {dock.replies
                ? "Las respuestas del agente se publican en este canal."
                : dock.mirror
                  ? "Tiene un espejo: quítalo antes de activar las respuestas."
                  : "Las respuestas aquí se rechazan; los mensajes siguen llegando."}
            </div>
          </div>
          <Switch
            aria-label="Permitir respuestas"
            checked={dock.replies}
            disabled={!write || replies.isPending || !!dock.mirror}
            onCheckedChange={(on) => replies.mutate({ id: dock.id, replies: on })}
          />
        </div>
      </CardContent>
    </Card>
  )
}

/** Reactions offered with one click; any other single emoji can be typed. */
const seenEmojis = ["👀", "✅", "👍", "🙏", "🫡", "⏳"]

/**
 * What a WhatsApp dock does to a message once an agent has it (queued for
 * one): react with an emoji and/or send the read receipt. Both off until
 * the owner turns them on.
 */
function WhatsAppSeenCard({ dock, write }: { dock: Dock; write: boolean }) {
  const settings = useWhatsAppSettings(dock.id)
  const save = useSaveWhatsAppSettings(dock.id)
  const [custom, setCustom] = React.useState("")

  if (settings.isError) return <ErrorState error={settings.error} onRetry={() => settings.refetch()} />
  if (!settings.data) return <Skeleton className="h-40 rounded-xl" />
  const s = settings.data
  const busy = !write || save.isPending
  const pick = (emoji: string) => save.mutate({ emoji }, { onSuccess: () => setCustom("") })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Eye className="size-4" /> Visto por el agente
        </CardTitle>
        <CardDescription>
          Qué hace el muelle cuando un mensaje le llega a un agente. En grupos, solo con los mensajes que mencionan
          al número; nunca con los retenidos por la aduana ni en tu propio chat.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        <div className="space-y-3 rounded-md border px-3 py-2">
          <div className="flex items-center justify-between gap-4">
            <div className="min-w-0">
              <div className="text-sm font-medium">Reaccionar</div>
              <div className="text-xs text-muted-foreground">
                {s.react ? `Reacciona con ${s.emoji} al mensaje.` : "No reacciona a los mensajes."}
              </div>
            </div>
            <Switch
              aria-label="Reaccionar"
              checked={s.react}
              disabled={busy}
              onCheckedChange={(v) => save.mutate({ react: v })}
            />
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {seenEmojis.map((e) => (
              <Button
                key={e}
                type="button"
                size="sm"
                variant={s.emoji === e ? "secondary" : "ghost"}
                aria-label={`Reaccionar con ${e}`}
                aria-pressed={s.emoji === e}
                disabled={busy}
                onClick={() => pick(e)}
              >
                {e}
              </Button>
            ))}
            {write && (
              <form
                className="flex items-center gap-1.5"
                onSubmit={(ev) => {
                  ev.preventDefault()
                  if (custom.trim()) pick(custom.trim())
                }}
              >
                <Input
                  aria-label="Otro emoji"
                  placeholder="Otro"
                  value={custom}
                  onChange={(ev) => setCustom(ev.target.value)}
                  className="h-8 w-20 text-center"
                  disabled={busy}
                />
                <Button type="submit" size="sm" variant="outline" disabled={busy || !custom.trim()}>
                  Usar
                </Button>
              </form>
            )}
          </div>
        </div>
        <div className="flex items-center justify-between gap-4 rounded-md border px-3 py-2">
          <div className="min-w-0">
            <div className="text-sm font-medium">Marcar como leído</div>
            <div className="text-xs text-muted-foreground">
              {s.mark_read
                ? "Envía la confirmación de lectura (doble check azul). Si la cuenta tiene las confirmaciones apagadas, WhatsApp no la muestra."
                : "Los mensajes quedan sin leer en WhatsApp."}
            </div>
          </div>
          <Switch
            aria-label="Marcar como leído"
            checked={s.mark_read}
            disabled={busy}
            onCheckedChange={(v) => save.mutate({ mark_read: v })}
          />
        </div>
      </CardContent>
    </Card>
  )
}

/** The dock's agent tool switches (dock.Tools), in the order the card shows them. */
const agentTools: { key: keyof DockTools; label: string; on: string; off: string }[] = [
  {
    key: "history",
    label: "Leer el historial",
    on: "El agente puede leer mensajes anteriores de las conversaciones de este muelle.",
    off: "El agente solo ve los mensajes que le llegan; no puede leer los anteriores.",
  },
  {
    key: "conversations",
    label: "Listar las conversaciones",
    on: "El agente puede ver la lista de chats de este muelle.",
    off: "Los chats de este muelle no aparecen en la lista del agente.",
  },
  {
    key: "attachments",
    label: "Abrir archivos",
    on: "El agente ve las imágenes y archivos que la gente envía aquí.",
    off: "El agente sabe que llegó un archivo, pero no puede abrirlo.",
  },
]

/**
 * What agents may read on this dock besides the messages they are handed.
 * People keep reading everything their role allows; only agents are bound.
 */
function AgentToolsCard({ dock, write }: { dock: Dock; write: boolean }) {
  const { tools } = useDockAction()
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Wrench className="size-4" /> Herramientas del agente
        </CardTitle>
        <CardDescription>
          Qué puede consultar el agente en este muelle además de los mensajes que recibe. Solo limita a los
          agentes; las personas siguen viendo todo según su rol.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        {agentTools.map((t) => {
          const on = dock.tools[t.key]
          return (
            <div key={t.key} className="flex items-center justify-between gap-4 rounded-md border px-3 py-2">
              <div className="min-w-0">
                <div className="text-sm font-medium">{t.label}</div>
                <div className="text-xs text-muted-foreground">{on ? t.on : t.off}</div>
              </div>
              <Switch
                aria-label={t.label}
                checked={on}
                disabled={!write || tools.isPending}
                onCheckedChange={(v) => tools.mutate({ id: dock.id, tools: { [t.key]: v } })}
              />
            </div>
          )
        })}
      </CardContent>
    </Card>
  )
}

/**
 * The places where agents may open conversations on this dock: a name, the
 * channel's id of the place (Slack channel, WhatsApp number or group, api
 * chat id) and what it is for. Agents see them in the MCP `destinations`
 * tool and start conversations there with `open`.
 */
function DestinationsCard({ dock, write }: { dock: Dock; write: boolean }) {
  const can = useCan()
  const { data, isLoading, error, refetch } = useDestinations(dock.id)
  const actions = useDestinationActions(dock.id)
  const [adding, setAdding] = React.useState(false)
  const list = data ?? []
  return (
    <Card>
      <CardHeader>
        <div className="flex items-start justify-between gap-4">
          <div className="space-y-1.5">
            <CardTitle className="flex items-center gap-2">
              <MapPin className="size-4" /> Destinos
            </CardTitle>
            <CardDescription>
              Lugares donde los agentes pueden abrir una conversación: un canal de Slack, un número o grupo de
              WhatsApp, un chat de la API. El agente los ve por nombre y abre la conversación con su primer mensaje.
            </CardDescription>
          </div>
          {write && !adding && (
            <Button variant="secondary" size="sm" onClick={() => setAdding(true)}>
              <Plus /> Añadir
            </Button>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {adding && (
          <DestinationForm
            channel={dock.channel}
            busy={actions.put.isPending}
            onCancel={() => setAdding(false)}
            onSubmit={(d) => actions.put.mutateAsync(d).then(() => setAdding(false))}
          />
        )}
        {isLoading ? (
          <Skeleton className="h-12" />
        ) : error ? (
          <ErrorState error={error} onRetry={() => refetch()} />
        ) : list.length === 0 && !adding ? (
          <EmptyState
            icon={MapPin}
            title="Sin destinos"
            description="Sin destinos el agente solo responde donde le escriben. Añade uno para que pueda abrir conversaciones aquí."
          />
        ) : (
          <ul className="divide-y rounded-md border">
            {list.map((d) => (
              <DestinationRow
                key={d.name}
                destination={d}
                write={write}
                canOpen={can(Perm.ShipsWrite)}
                onRemove={() => actions.remove.mutateAsync(d.name)}
                onOpen={(text) => actions.open.mutateAsync({ name: d.name, text })}
              />
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

const targetHint: Record<Dock["channel"], string> = {
  slack: "ID del canal (C0123…), en los detalles del canal en Slack",
  whatsapp: "+34600000000 o el JID de un grupo (…@g.us)",
  api: "chat_id que leerá tu sistema",
  github: "Los muelles de GitHub aún no tienen destinos",
  jira: "Los muelles de Jira aún no tienen destinos",
  webhook: "Los muelles webhook no tienen destinos: solo disparan",
  email: "Los muelles de correo aún no tienen destinos",
  datadog: "Los muelles de Datadog no tienen destinos: solo disparan",
  notion: "Los muelles de Notion aún no tienen destinos",
}

function DestinationForm({
  channel,
  busy,
  onCancel,
  onSubmit,
}: {
  channel: Dock["channel"]
  busy: boolean
  onCancel: () => void
  onSubmit: (d: { name: string; target: string; title: string }) => Promise<unknown>
}) {
  const [name, setName] = React.useState("")
  const [target, setTarget] = React.useState("")
  const [title, setTitle] = React.useState("")
  const valid = /^[a-z0-9][a-z0-9_-]{0,63}$/.test(name) && target.trim() !== ""
  return (
    <form
      className="space-y-3 rounded-md border bg-muted/30 p-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (!valid) return
        void onSubmit({ name, target: target.trim(), title: title.trim() }).catch(() => {})
      }}
    >
      <FieldGroup className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="d-name">Nombre</FieldLabel>
          <Input
            id="d-name"
            placeholder="ops"
            value={name}
            onChange={(e) => setName(e.target.value.toLowerCase())}
            className="font-mono text-sm"
            autoFocus
          />
          <p className="text-xs text-muted-foreground">Minúsculas, dígitos, guiones; así lo nombra el agente.</p>
        </Field>
        <Field>
          <FieldLabel htmlFor="d-target">Lugar</FieldLabel>
          <Input
            id="d-target"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            className="font-mono text-sm"
          />
          <p className="text-xs text-muted-foreground">{targetHint[channel]}</p>
        </Field>
      </FieldGroup>
      <Field>
        <FieldLabel htmlFor="d-title">Para qué es</FieldLabel>
        <Input
          id="d-title"
          placeholder="El canal de guardia: alertas y su seguimiento"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
        />
      </Field>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" size="sm" onClick={onCancel} disabled={busy}>
          Cancelar
        </Button>
        <Button type="submit" size="sm" disabled={!valid || busy}>
          {busy ? <Spinner /> : <Check />} Guardar
        </Button>
      </div>
    </form>
  )
}

function DestinationRow({
  destination: d,
  write,
  canOpen,
  onRemove,
  onOpen,
}: {
  destination: Destination
  write: boolean
  canOpen: boolean
  onRemove: () => Promise<unknown>
  onOpen: (text: string) => Promise<unknown>
}) {
  const [opening, setOpening] = React.useState(false)
  const [text, setText] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  return (
    <li className="space-y-2 px-3 py-2">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2 text-sm">
            <Mono>{d.name}</Mono>
            <span className="text-muted-foreground">→</span>
            <Mono title={d.target}>{d.target}</Mono>
          </div>
          {d.title && <div className="truncate text-xs text-muted-foreground">{d.title}</div>}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {canOpen && (
            <Button variant="ghost" size="sm" onClick={() => setOpening((o) => !o)} aria-label="Abrir conversación">
              <Send /> Abrir
            </Button>
          )}
          {write && (
            <ConfirmAction
              trigger={
                <Button variant="ghost" size="icon-sm" aria-label="Eliminar destino">
                  <Trash2 />
                </Button>
              }
              title={`¿Eliminar el destino ${d.name}?`}
              description={<p>Los agentes dejarán de poder abrir conversaciones ahí. Las ya abiertas se conservan.</p>}
              actionLabel="Eliminar"
              destructive
              onConfirm={onRemove}
            />
          )}
        </div>
      </div>
      {opening && (
        <form
          className="flex gap-2"
          onSubmit={async (e) => {
            e.preventDefault()
            if (!text.trim()) return
            setBusy(true)
            try {
              await onOpen(text.trim())
              setText("")
              setOpening(false)
            } catch {
              // the hook reports it
            } finally {
              setBusy(false)
            }
          }}
        >
          <Input
            placeholder="Primer mensaje"
            value={text}
            onChange={(e) => setText(e.target.value)}
            autoFocus
            disabled={busy}
          />
          <Button type="submit" size="sm" disabled={!text.trim() || busy}>
            {busy ? <Spinner /> : <Send />} Enviar
          </Button>
        </form>
      )}
    </li>
  )
}

function RenameTitle({ dock, editable }: { dock: Dock; editable: boolean }) {
  const { rename } = useDockAction()
  const [editing, setEditing] = React.useState(false)
  const [name, setName] = React.useState(dock.name)
  if (!editable) return <h1 className="truncate font-heading text-xl font-semibold tracking-tight">{dock.name}</h1>
  if (!editing)
    return (
      <div className="group/title flex items-center gap-1">
        <h1 className="truncate font-heading text-xl font-semibold tracking-tight">{dock.name}</h1>
        <Button
          variant="ghost"
          size="icon-xs"
          aria-label="Renombrar"
          className="opacity-0 group-hover/title:opacity-100 focus-visible:opacity-100"
          onClick={() => {
            setName(dock.name)
            setEditing(true)
          }}
        >
          <Pencil />
        </Button>
      </div>
    )
  return (
    <form
      className="flex max-w-sm items-center gap-1"
      onSubmit={(e) => {
        e.preventDefault()
        const n = name.trim()
        if (!n || n === dock.name) return setEditing(false)
        rename.mutate({ id: dock.id, name: n }, { onSuccess: () => setEditing(false) })
      }}
    >
      <Input
        value={name}
        autoFocus
        onChange={(e) => setName(e.target.value)}
        onKeyDown={(e) => e.key === "Escape" && setEditing(false)}
        className="h-8 text-base font-semibold"
      />
      <Button type="submit" size="icon-sm" disabled={rename.isPending} aria-label="Guardar">
        {rename.isPending ? <Spinner /> : <Check />}
      </Button>
    </form>
  )
}

/**
 * The agents working this dock. One gets every message; with several, @name
 * calls one, a chat stays with the agent it was talking to, and the default
 * takes the rest (none: held).
 */
function DockTeam({ dock }: { dock: Dock }) {
  const can = useCan()
  const write = can(Perm.AgentsWrite)
  const team = useDockTeam(dock.id)
  const agents = useAgents()
  const crew = useCrew()
  const assign = useAssignAgent()
  const unassign = useUnassignAgent()
  const [pick, setPick] = React.useState("")
  const members = team.data?.agents ?? []
  const online = (id: string) => (crew.data ? crew.data.agents.some((c) => c.agent_id === id) : undefined)
  const free = (agents.data?.items ?? []).filter((a) => !members.some((m) => m.agent_id === a.id))
  const hasDefault = members.some((m) => m.default)
  const description =
    members.length === 0
      ? "Nadie atiende este muelle: los mensajes quedan retenidos hasta que asignes un agente (le llegan los de las últimas 24 h)."
      : members.length === 1
        ? "Recibe todos los mensajes del muelle."
        : hasDefault
          ? "Se llama a uno con @nombre; un chat sigue con el agente con el que hablaba; el resto va al de por defecto."
          : "Se llama a uno con @nombre; un chat sigue con el agente con el que hablaba; sin agente por defecto, lo que no llama a nadie queda retenido hasta que elijas uno."

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Users className="size-4" /> Agentes
        </CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {team.isPending ? (
          <Skeleton className="h-8 w-48" />
        ) : team.isError ? (
          <ErrorState error={team.error} onRetry={() => team.refetch()} />
        ) : (
          members.length > 0 && (
            <ul className="divide-y rounded-lg border">
              {members.map((m) => (
                <li key={m.agent_id} className="flex items-center gap-2 px-3 py-2">
                  <AgentChip name={m.name} online={online(m.agent_id)} isDefault={m.default} />
                  {m.default && <span className="text-xs text-muted-foreground">por defecto</span>}
                  <span className="flex-1" />
                  {write && !m.default && members.length > 1 && (
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => assign.mutate({ dock: dock.id, agent: m.agent_id, isDefault: true })}
                    >
                      <Star /> Por defecto
                    </Button>
                  )}
                  {write && m.default && members.length > 1 && (
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => assign.mutate({ dock: dock.id, agent: m.agent_id, isDefault: false })}
                    >
                      Quitar por defecto
                    </Button>
                  )}
                  {write && (
                    <ConfirmAction
                      trigger={
                        <Button variant="ghost" size="icon-sm" aria-label={`Quitar @${m.name}`}>
                          <X />
                        </Button>
                      }
                      title={`¿Quitar @${m.name} de ${dock.name}?`}
                      description={<p>Los mensajes que esperaban por este agente en el muelle quedan retenidos.</p>}
                      actionLabel="Quitar"
                      onConfirm={() => unassign.mutateAsync({ dock: dock.id, agent: m.agent_id })}
                    />
                  )}
                </li>
              ))}
            </ul>
          )
        )}
        {write && free.length > 0 && (
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              assign.mutate(
                { dock: dock.id, agent: pick, isDefault: false },
                { onSuccess: () => setPick("") },
              )
            }}
          >
            <Select value={pick} onValueChange={setPick}>
              <SelectTrigger className="w-56" aria-label="Agente">
                <SelectValue placeholder="Agregar un agente" />
              </SelectTrigger>
              <SelectContent>
                {free.map((a) => (
                  <SelectItem key={a.id} value={a.id} className="font-mono">
                    @{a.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button type="submit" variant="secondary" disabled={!pick || assign.isPending}>
              {assign.isPending ? <Spinner /> : <Plus />} Asignar
            </Button>
          </form>
        )}
        {write && agents.data && agents.data.items.length === 0 && (
          <p className="text-sm text-muted-foreground">
            Todavía no hay agentes. <Link to="/agents" className="text-primary hover:underline">Crea uno</Link>.
          </p>
        )}
      </CardContent>
    </Card>
  )
}

function DockConversations({ dock }: { dock: Dock }) {
  const navigate = useNavigate()
  const inbox = useInbox({ dock_id: dock.id })
  const items = flatten(inbox.data).slice(0, 8)
  const total = inbox.data?.pages[0]?.page.total ?? 0
  return (
    <Card className="gap-0 pb-2">
      <CardHeader className="pb-3">
        <CardTitle>Conversaciones</CardTitle>
        <CardDescription>
          {total === 0 ? "Todavía no llega ningún barco a este muelle." : `${total} en total, las más recientes primero.`}
        </CardDescription>
      </CardHeader>
      <CardContent className="px-2">
        {inbox.isPending ? (
          <Skeleton className="mx-2 h-14" />
        ) : items.length === 0 ? (
          <EmptyState
            title="Sin conversaciones"
            description={
              dock.channel === "whatsapp"
                ? "Escribe a este número desde otro teléfono para probar."
                : dock.channel === "github"
                  ? "Menciona a un agente del equipo en un issue o pull request de un repositorio con la App instalada."
                  : dock.channel === "jira"
                    ? "Menciona a un agente del equipo (o a la cuenta de servicio) en un comentario de un issue de Jira."
                    : dock.channel === "slack"
                      ? "Invita a la App a un canal y menciónala (@app o @agente), o escríbele por mensaje directo."
                      : dock.channel === "email"
                        ? "Envía un correo al buzón conectado: solo se leen los mensajes que llegan después de conectarlo."
                        : dock.channel === "datadog"
                          ? "Menciona el webhook en un monitor de Datadog (@webhook-…) o envía una alerta de prueba a la URL del webhook."
                          : dock.channel === "notion"
                            ? "Comparte una página con la conexión y menciónala (o escribe @agente) en un comentario."
                            : "Envía un mensaje de prueba con el formulario de arriba."
            }
          />
        ) : (
          items.map((c) => <ConversationRow key={c.id} item={c} onSelect={() => navigate(`/inbox/${c.id}`)} />)
        )}
      </CardContent>
    </Card>
  )
}

function ApiDockCard({ dock }: { dock: Dock }) {
  const [chat, setChat] = React.useState("demo-chat")
  const [sender, setSender] = React.useState("Cliente de prueba")
  const [text, setText] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const url = `${window.location.origin}/api/v1/docks/${dock.id}/ships`
  const curl = `curl -X POST ${url} \\
  -H "Authorization: Bearer $SEAPORT_ADMIN_TOKEN" \\
  -H "Content-Type: application/json" \\
  -d '{"chat_id":"cliente-42","message_id":"m-1","sender_name":"Ana","text":"Hola"}'`

  return (
    <Card>
      <CardHeader>
        <CardTitle>Recibir por HTTP</CardTitle>
        <CardDescription>
          Tu sistema envía cada mensaje entrante a este endpoint; <code>message_id</code> evita duplicados.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-6">
        <div className="relative">
          <pre className="scrollbar-thin overflow-x-auto rounded-lg bg-muted p-3 pr-12 font-mono text-xs leading-relaxed">
            {curl}
          </pre>
          <Button
            variant="ghost"
            size="icon-sm"
            className="absolute top-2 right-2"
            aria-label="Copiar"
            onClick={() => navigator.clipboard.writeText(curl).then(() => toast.success("Copiado"))}
          >
            <Copy />
          </Button>
        </div>
        <form
          className="space-y-3"
          onSubmit={async (e) => {
            e.preventDefault()
            if (!text.trim()) return
            setBusy(true)
            try {
              await api.inject(dock.id, {
                chat_id: chat.trim() || "demo-chat",
                chat_title: chat.trim() || "demo-chat",
                message_id: crypto.randomUUID(),
                sender_id: sender.trim(),
                sender_name: sender.trim(),
                text: text.trim(),
              })
              setText("")
              toast.success("Barco recibido", { description: "Míralo en la bandeja o en aduana." })
            } catch (err) {
              toast.error("No se pudo enviar", { description: (err as Error).message })
            } finally {
              setBusy(false)
            }
          }}
        >
          <h3 className="text-sm font-medium">Mensaje de prueba</h3>
          <FieldGroup className="grid gap-3 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="t-chat">Chat</FieldLabel>
              <Input id="t-chat" value={chat} onChange={(e) => setChat(e.target.value)} className="font-mono text-sm" />
            </Field>
            <Field>
              <FieldLabel htmlFor="t-sender">Remitente</FieldLabel>
              <Input id="t-sender" value={sender} onChange={(e) => setSender(e.target.value)} />
            </Field>
          </FieldGroup>
          <Textarea placeholder="Hola, ¿tienen stock?" value={text} onChange={(e) => setText(e.target.value)} />
          <Button type="submit" variant="secondary" disabled={!text.trim() || busy}>
            {busy ? <Spinner /> : <Send />} Enviar al puerto
          </Button>
        </form>
      </CardContent>
    </Card>
  )
}

/** Posts the App manifest to GitHub (a top-level form POST: GitHub's manifest flow). */
function postManifest(action: string, manifest: string) {
  const form = document.createElement("form")
  form.method = "post"
  form.action = action
  const field = document.createElement("input")
  field.type = "hidden"
  field.name = "manifest"
  field.value = manifest
  form.appendChild(field)
  document.body.appendChild(form)
  form.submit()
}

function GitHubDockCard({ dock, write }: { dock: Dock; write: boolean }) {
  const info = useGitHub(dock.id)
  const [params, setParams] = useSearchParams()
  const [organization, setOrganization] = React.useState("")
  const [name, setName] = React.useState(`Seaport ${dock.name}`)
  const [busy, setBusy] = React.useState(false)

  // GitHub's redirects come back here with the outcome.
  React.useEffect(() => {
    const ok = params.get("github")
    const problem = params.get("github_error")
    if (!ok && !problem) return
    if (problem) toast.error("GitHub no completó el paso", { description: problem })
    else toast.success("GitHub App instalada", { description: "Menciona a tus agentes en un issue o pull request." })
    setParams({}, { replace: true })
  }, [params, setParams])

  if (info.isError) return <ErrorState error={info.error} onRetry={() => info.refetch()} />
  if (!info.data) return <Skeleton className="h-48 rounded-xl" />
  const gh = info.data
  const app = gh.app
  const active = gh.installations.filter((i) => !i.suspended)

  const unreachable = !gh.reachable && (
    <p className="rounded-lg border border-warning/40 bg-warning/10 p-3 text-sm">
      GitHub no puede llegar a esta dirección (<Mono>{gh.webhook_url}</Mono>): necesita HTTPS público. Configura{" "}
      <code>SEAPORT_PUBLIC_URL</code> o usa un túnel{app ? "; la App se creó con esta dirección, así que vuelve a crearla después." : " antes de crear la App."}
    </p>
  )

  if (!app)
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <GitHubMark className="size-4" /> Conectar con GitHub
          </CardTitle>
          <CardDescription>
            Seaport crea una GitHub App propia de este muelle (con sus permisos sobre issues, pull requests y
            contenido) y luego la instalas en los repositorios que quieras.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {unreachable}
          {write ? (
            <form
              className="space-y-4"
              onSubmit={async (e) => {
                e.preventDefault()
                setBusy(true)
                try {
                  const m = await api.githubManifest(dock.id, {
                    organization: organization.trim() || undefined,
                    name: name.trim() || undefined,
                  })
                  postManifest(m.action_url, m.manifest)
                } catch (err) {
                  toast.error("No se pudo preparar la App", { description: (err as Error).message })
                  setBusy(false)
                }
              }}
            >
              <FieldGroup className="grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="gh-org">Organización de GitHub</FieldLabel>
                  <Input
                    id="gh-org"
                    value={organization}
                    onChange={(e) => setOrganization(e.target.value)}
                    placeholder="Vacío: tu cuenta personal"
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="gh-name">Nombre de la App</FieldLabel>
                  <Input id="gh-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={34} />
                </Field>
              </FieldGroup>
              <p className="text-xs text-muted-foreground">
                GitHub pide que el nombre sea único. Su identificador (<code>@nombre-de-la-app</code>) también sirve
                para llamar a los agentes.
              </p>
              <Button type="submit" disabled={busy}>
                {busy ? <Spinner /> : <GitHubMark className="size-4" />} Crear GitHub App
              </Button>
            </form>
          ) : (
            <p className="text-sm text-muted-foreground">Este muelle aún no tiene una GitHub App.</p>
          )}
        </CardContent>
      </Card>
    )

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GitHubMark className="size-4" /> {app.name}
        </CardTitle>
        <CardDescription>
          {active.length === 0
            ? "La App existe pero no está instalada en ninguna cuenta: instálala para recibir menciones."
            : `Menciona @${app.slug} o a un agente del equipo (@nombre) en un issue o pull request; la respuesta llega como comentario.`}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {unreachable}
        <div className="flex flex-wrap gap-2">
          {write && gh.install_url && (
            <Button asChild size="sm" variant={active.length === 0 ? "default" : "outline"}>
              <a href={gh.install_url}>
                <Plus /> {active.length === 0 ? "Instalar la App" : "Instalar en otra cuenta o repositorio"}
              </a>
            </Button>
          )}
          <Button asChild size="sm" variant="ghost">
            <a href={app.html_url} target="_blank" rel="noreferrer">
              <ExternalLink /> Ver en GitHub
            </a>
          </Button>
        </div>
        {gh.installations.length > 0 && (
          <div className="divide-y rounded-lg border">
            {gh.installations.map((i) => (
              <div key={i.id} className="flex items-center gap-3 px-3 py-2 text-sm">
                <span className="font-medium">{i.account}</span>
                <span className="text-muted-foreground">
                  {i.account_type === "Organization" ? "organización" : "usuario"}
                </span>
                <span className="ml-auto">
                  <StatusBadge tone={i.suspended ? "warning" : "success"}>
                    {i.suspended ? "Suspendida" : "Instalada"}
                  </StatusBadge>
                </span>
              </div>
            ))}
          </div>
        )}
        <DataList>
          <DataItem label="Identificador">
            <Mono>@{app.slug}</Mono>
          </DataItem>
          <DataItem label="Propietario">{app.owner}</DataItem>
          <DataItem label="Webhook">
            <Mono title={gh.webhook_url}>{gh.webhook_url}</Mono>
          </DataItem>
        </DataList>
        <p className="text-xs text-muted-foreground">
          Consejo: en Aduana, permite el muelle por defecto y deniega <code>github:outsider</code> para que en
          repositorios públicos solo despierten a tus agentes los miembros y colaboradores.
        </p>
      </CardContent>
    </Card>
  )
}

/** Copy-to-clipboard block for a value shown once (the webhook secret). */
function CopyField({ label, value, mono = true }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="space-y-1.5">
      <div className="text-xs font-medium text-muted-foreground">{label}</div>
      <div className="flex items-center gap-2 rounded-lg bg-muted p-2 pl-3">
        <span className={mono ? "min-w-0 flex-1 truncate font-mono text-xs" : "min-w-0 flex-1 truncate text-sm"} title={value}>
          {value}
        </span>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Copiar ${label.toLowerCase()}`}
          onClick={() => navigator.clipboard.writeText(value).then(() => toast.success("Copiado"))}
        >
          <Copy />
        </Button>
      </div>
    </div>
  )
}

const templateExample = `{
  "chat_id": "{{.issue.id}}",
  "chat_title": "{{.issue.title}}",
  "text": "[{{.level}}] {{.issue.title}}"
}`

const templateFields: [string, string][] = [
  ["chat_id", "conversación (por defecto \"webhook\": una por muelle)"],
  ["chat_title", "título de la conversación"],
  ["external_id", "evita duplicados en reintentos (por defecto: hash del cuerpo y el minuto; mejor un id del evento)"],
  ["sender_id", "quién envía (por defecto \"webhook\")"],
  ["sender_name", "nombre visible (por defecto el del muelle)"],
  ["text", "el mensaje (por defecto: el JSON entero)"],
  ["tags", "etiquetas separadas por comas, para reglas de aduana"],
  ["agent", "agente al que llamar (por defecto el del equipo)"],
]

/** A webhook dock: its URL, secret (shown once) and the template that turns a body into a message. */
function WebhookDockCard({ dock, write }: { dock: Dock; write: boolean }) {
  const info = useWebhook(dock.id)
  const qc = useQueryClient()
  const { relink } = useDockAction()
  const [secret, setSecret] = React.useState<string>()
  const [template, setTemplate] = React.useState<string>()
  const [sample, setSample] = React.useState("")
  const [preview, setPreview] = React.useState<WebhookPreview>()
  const [busy, setBusy] = React.useState(false)

  if (dock.status !== "linked")
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Zap className="size-4" /> Webhook cerrado
          </CardTitle>
          <CardDescription>
            La dirección no responde. Reconecta el muelle para generar una dirección nueva con otro secreto.
          </CardDescription>
        </CardHeader>
        {write && (
          <CardContent>
            <Button onClick={() => relink.mutate(dock.id)} disabled={relink.isPending}>
              {relink.isPending ? <Spinner /> : <RefreshCw />} Reconectar
            </Button>
          </CardContent>
        )}
      </Card>
    )
  if (info.isError) return <ErrorState error={info.error} onRetry={() => info.refetch()} />
  if (!info.data) return <Skeleton className="h-48 rounded-xl" />
  const hook = info.data
  const stored = JSON.stringify(hook.template ?? {}, null, 2)
  const text = template ?? (stored === "{}" ? "" : stored)

  const accept = (next: typeof hook) => {
    qc.setQueryData(keys.webhook(dock.id), { ...next, secret: undefined, preview: undefined })
    if (next.secret) setSecret(next.secret)
  }

  // Parses the editor's JSON, or tells why not.
  const parse = (): WebhookTemplate | undefined => {
    if (text.trim() === "") return {}
    try {
      const v = JSON.parse(text)
      if (v === null || typeof v !== "object" || Array.isArray(v)) throw new Error("debe ser un objeto JSON")
      return v as WebhookTemplate
    } catch (err) {
      toast.error("La plantilla no es JSON válido", { description: (err as Error).message })
      return undefined
    }
  }

  const save = async () => {
    const tpl = parse()
    if (!tpl) return
    let body: unknown
    if (sample.trim() !== "") {
      try {
        body = JSON.parse(sample)
      } catch (err) {
        toast.error("El cuerpo de ejemplo no es JSON válido", { description: (err as Error).message })
        return
      }
    }
    setBusy(true)
    try {
      const next = await api.saveWebhook(dock.id, { template: tpl, sample: body })
      setPreview(next.preview)
      accept(next)
      setTemplate(undefined)
      toast.success("Plantilla guardada")
    } catch (err) {
      toast.error("No se pudo guardar la plantilla", { description: (err as Error).message })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Zap className="size-4" /> Webhook
        </CardTitle>
        <CardDescription>
          Cualquier sistema que pueda enviar JSON por POST a esta dirección despierta al agente del equipo. La plantilla
          decide cómo se ve el mensaje.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {!hook.reachable && (
          <p className="rounded-lg border border-warning/40 bg-warning/10 p-3 text-sm">
            Los servicios externos no pueden llegar a esta dirección (<Mono>{hook.url}</Mono>): necesita HTTPS público.
            Configura <code>SEAPORT_PUBLIC_URL</code> o usa un túnel.
          </p>
        )}
        <CopyField label="URL del webhook" value={hook.url} />
        {secret ? (
          <>
            <CopyField label="Secreto" value={secret} />
            <p className="text-xs text-muted-foreground">
              Cópialo ahora: Seaport lo guarda cifrado y no lo vuelve a mostrar. Envíalo como{" "}
              <code>Authorization: Bearer …</code> o <code>X-Seaport-Token</code>, o firma el cuerpo con HMAC-SHA256 en{" "}
              <code>X-Seaport-Signature: sha256=…</code>.
            </p>
          </>
        ) : (
          <p className="text-xs text-muted-foreground">
            El secreto no se puede volver a ver. Genera uno nuevo para copiarlo (el anterior deja de valer).
          </p>
        )}
        {write && (
          <ConfirmAction
            trigger={
              <Button size="sm" variant="outline">
                <RefreshCw /> {secret ? "Generar otro secreto" : "Generar secreto"}
              </Button>
            }
            title="¿Generar un secreto nuevo?"
            description={<p>El anterior deja de valer: actualiza el sistema que llama a este webhook.</p>}
            actionLabel="Generar"
            onConfirm={async () => {
              try {
                accept(await api.rotateWebhookSecret(dock.id))
              } catch (err) {
                toast.error("No se pudo generar el secreto", { description: (err as Error).message })
              }
            }}
          />
        )}

        <div className="space-y-2">
          <FieldLabel htmlFor="webhook-template">Plantilla (JSON)</FieldLabel>
          <Textarea
            id="webhook-template"
            value={text}
            onChange={(e) => setTemplate(e.target.value)}
            placeholder={templateExample}
            readOnly={!write}
            rows={8}
            className="font-mono text-xs"
          />
          <ul className="space-y-0.5 text-xs text-muted-foreground">
            {templateFields.map(([name, hint]) => (
              <li key={name}>
                <code>{name}</code>: {hint}
              </li>
            ))}
            <li>
              Cada campo es una plantilla de Go sobre el cuerpo: <code>{"{{.campo.sub}}"}</code>, y las funciones{" "}
              <code>json</code>, <code>join</code>, <code>lower</code>, <code>trunc</code> y <code>default</code>. Las
              cabeceras están en <code>{'{{index .seaport.headers "x-event"}}'}</code>. Sin <code>printf</code>,{" "}
              <code>call</code> ni <code>range</code> anidados.
            </li>
          </ul>
        </div>
        {write && (
          <div className="space-y-2">
            <FieldLabel htmlFor="webhook-sample">Cuerpo de ejemplo (opcional)</FieldLabel>
            <Textarea
              id="webhook-sample"
              value={sample}
              onChange={(e) => setSample(e.target.value)}
              placeholder='{"issue": {"id": "WEB-1", "title": "Falla el pago"}, "level": "error"}'
              rows={4}
              className="font-mono text-xs"
            />
            <Button onClick={save} disabled={busy}>
              {busy ? <Spinner /> : <Check />} {sample.trim() ? "Guardar y probar" : "Guardar plantilla"}
            </Button>
          </div>
        )}
        {preview && (
          <div className="space-y-1.5 rounded-lg border p-3">
            <div className="text-xs font-medium text-muted-foreground">Así se vería</div>
            <div className="text-xs text-muted-foreground">
              Conversación <Mono>{preview.chat_id}</Mono> · {preview.chat_title}
            </div>
            <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded-md bg-muted p-2 font-mono text-xs">{preview.text}</pre>
            {preview.errors && Object.keys(preview.errors).length > 0 && (
              <p className="text-xs text-warning">
                Con error (se usó el valor por defecto): {Object.keys(preview.errors).join(", ")}
              </p>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

/** A Datadog dock: its URL, secret (shown once) and the payload for Datadog. Its mirror is the MirrorCard. */
function DatadogDockCard({ dock, write }: { dock: Dock; write: boolean }) {
  const info = useDatadog(dock.id)
  const qc = useQueryClient()
  const { relink } = useDockAction()
  const [secret, setSecret] = React.useState<string>()

  if (dock.status !== "linked")
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Activity className="size-4" /> Webhook de Datadog cerrado
          </CardTitle>
          <CardDescription>
            La dirección no responde. Reconecta el muelle para generar una dirección nueva con otro secreto.
          </CardDescription>
        </CardHeader>
        {write && (
          <CardContent>
            <Button onClick={() => relink.mutate(dock.id)} disabled={relink.isPending}>
              {relink.isPending ? <Spinner /> : <RefreshCw />} Reconectar
            </Button>
          </CardContent>
        )}
      </Card>
    )
  if (info.isError) return <ErrorState error={info.error} onRetry={() => info.refetch()} />
  if (!info.data) return <Skeleton className="h-48 rounded-xl" />
  const dd = info.data

  const accept = (next: typeof dd) => {
    qc.setQueryData(keys.datadog(dock.id), { ...next, secret: undefined })
    if (next.secret) setSecret(next.secret)
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Activity className="size-4" /> Datadog
        </CardTitle>
        <CardDescription>
          Cada alerta de un monitor despierta al agente del equipo; las alertas de un mismo monitor y alcance son una
          conversación (la recuperación llega al mismo hilo). El agente no responde aquí: lo hace en el espejo (más abajo) o
          en otra puerta del hilo.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {!dd.reachable && (
          <p className="rounded-lg border border-warning/40 bg-warning/10 p-3 text-sm">
            Datadog no puede llegar a esta dirección (<Mono>{dd.url}</Mono>): necesita HTTPS público. Configura{" "}
            <code>SEAPORT_PUBLIC_URL</code> o usa un túnel.
          </p>
        )}
        <CopyField label="URL del webhook" value={dd.url} />
        {secret ? (
          <>
            <CopyField label="Secreto" value={secret} />
            <p className="text-xs text-muted-foreground">
              Cópialo ahora: Seaport lo guarda cifrado y no lo vuelve a mostrar. En la integración Webhooks de Datadog va
              como cabecera personalizada: <code>{`{"X-Seaport-Token": "…"}`}</code>.
            </p>
          </>
        ) : (
          <p className="text-xs text-muted-foreground">
            El secreto no se puede volver a ver. Genera uno nuevo para copiarlo (el anterior deja de valer).
          </p>
        )}
        {write && (
          <ConfirmAction
            trigger={
              <Button size="sm" variant="outline">
                <RefreshCw /> {secret ? "Generar otro secreto" : "Generar secreto"}
              </Button>
            }
            title="¿Generar un secreto nuevo?"
            description={<p>El anterior deja de valer: actualiza la cabecera del webhook en Datadog.</p>}
            actionLabel="Generar"
            onConfirm={async () => {
              try {
                accept(await api.rotateDatadogSecret(dock.id))
              } catch (err) {
                toast.error("No se pudo generar el secreto", { description: (err as Error).message })
              }
            }}
          />
        )}
        <div className="space-y-1.5">
          <div className="text-xs font-medium text-muted-foreground">Payload (pégalo en el webhook de Datadog)</div>
          <div className="flex items-start gap-2 rounded-lg bg-muted p-2 pl-3">
            <pre className="min-w-0 flex-1 overflow-auto whitespace-pre font-mono text-xs">{dd.payload}</pre>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label="Copiar payload"
              onClick={() => navigator.clipboard.writeText(dd.payload).then(() => toast.success("Copiado"))}
            >
              <Copy />
            </Button>
          </div>
        </div>
      </CardContent>
    </Card>
  )
}

/**
 * The mirror of a dock that only triggers: a destination of another dock
 * (one that replies) where Seaport opens a conversation for each new thread,
 * so people and the agent talk there.
 */
function MirrorCard({ dock, write }: { dock: Dock; write: boolean }) {
  const docks = useDocks()
  const { mirror: setMirror } = useDockAction()
  const [mirrorDock, setMirrorDock] = React.useState<string>()
  const busy = setMirror.isPending
  const current = dock.mirror
  const candidates = (docks.data?.items ?? []).filter((d) => d.id !== dock.id && channelReplies[d.channel] && d.replies)
  const pickedDock = mirrorDock ?? current?.dock_id ?? ""
  const mirrorName = docks.data?.items.find((d) => d.id === current?.dock_id)?.name ?? current?.dock_id

  const save = (mirror: DockMirror | null) =>
    setMirror.mutate({ id: dock.id, mirror }, { onSuccess: () => setMirrorDock(undefined) })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Copy className="size-4" /> Espejo
        </CardTitle>
        <CardDescription>
          Un destino de otro muelle donde Seaport publica cada hilo nuevo que llega aquí y el agente responde debajo: un
          canal de Slack, un grupo de WhatsApp… Los mensajes siguientes del hilo llegan a la misma conversación.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        {current && !mirrorDock && (
          <p className="text-sm">
            Ahora: <Mono>{mirrorName}</Mono> · <Mono>{current.destination}</Mono>
          </p>
        )}
        {!current && !mirrorDock && (
          <p className="text-sm text-muted-foreground">Sin espejo: los mensajes solo despiertan al agente.</p>
        )}
        {write && (
          <div className="flex flex-wrap items-end gap-2">
            <Select value={pickedDock} onValueChange={setMirrorDock}>
              <SelectTrigger id="mirror-dock" className="w-56" aria-label="Muelle del espejo">
                <SelectValue placeholder="Elegir un muelle" />
              </SelectTrigger>
              <SelectContent>
                {candidates.map((d) => (
                  <SelectItem key={d.id} value={d.id}>
                    {d.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {pickedDock && (
              <MirrorDestinationPicker
                dock={pickedDock}
                current={current}
                busy={busy}
                onPick={(name) => save({ dock_id: pickedDock, destination: name })}
              />
            )}
            {current && (
              <Button size="sm" variant="ghost" onClick={() => save(null)} disabled={busy}>
                <X /> Quitar el espejo
              </Button>
            )}
          </div>
        )}
        {write && candidates.length === 0 && (
          <p className="text-xs text-muted-foreground">
            Ningún otro muelle puede responder. Crea uno (Slack, WhatsApp, API) y dale un destino.
          </p>
        )}
      </CardContent>
    </Card>
  )
}

/** The destinations of the mirror's dock, one to pick. */
function MirrorDestinationPicker({
  dock,
  current,
  busy,
  onPick,
}: {
  dock: string
  current: DockMirror | undefined
  busy: boolean
  onPick: (name: string) => void
}) {
  const dests = useDestinations(dock)
  if (dests.isLoading) return <Skeleton className="h-9 w-56" />
  const items = dests.data ?? []
  if (items.length === 0)
    return (
      <p className="text-xs text-muted-foreground">
        Ese muelle no tiene destinos:{" "}
        <Link to={`/docks/${dock}`} className="underline">
          crea uno
        </Link>{" "}
        y vuelve aquí.
      </p>
    )
  const value = current?.dock_id === dock ? current.destination : undefined
  return (
    <Select value={value} onValueChange={onPick} disabled={busy}>
      <SelectTrigger className="w-56" aria-label="Destino del espejo">
        <SelectValue placeholder="Elegir un destino" />
      </SelectTrigger>
      <SelectContent>
        {items.map((d) => (
          <SelectItem key={d.name} value={d.name}>
            {d.name}
            {d.title ? ` · ${d.title}` : ""}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

function JiraDockCard({ dock, write }: { dock: Dock; write: boolean }) {
  const info = useJira(dock.id)
  const qc = useQueryClient()
  const [site, setSite] = React.useState("")
  const [email, setEmail] = React.useState("")
  const [token, setToken] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const [relinking, setRelinking] = React.useState(false)
  // The secret is shown only by the answers that made it: keep it here.
  const [secret, setSecret] = React.useState<string>()

  if (info.isError) return <ErrorState error={info.error} onRetry={() => info.refetch()} />
  if (!info.data) return <Skeleton className="h-48 rounded-xl" />
  const jira = info.data
  const linked = jira.site
  const form = !linked || relinking

  const accept = (next: typeof jira) => {
    qc.setQueryData(keys.jira(dock.id), { ...next, secret: undefined })
    void qc.invalidateQueries({ queryKey: keys.docks, exact: true })
    void qc.invalidateQueries({ queryKey: keys.dock(dock.id) })
    if (next.secret) setSecret(next.secret)
  }

  const unreachable = !jira.reachable && (
    <p className="rounded-lg border border-warning/40 bg-warning/10 p-3 text-sm">
      Jira no puede llegar a esta dirección (<Mono>{jira.webhook_url}</Mono>): necesita HTTPS público. Configura{" "}
      <code>SEAPORT_PUBLIC_URL</code> o usa un túnel.
    </p>
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <JiraMark className="size-4" /> {linked ? linked.site.replace(/^https?:\/\//, "") : "Conectar con Jira"}
        </CardTitle>
        <CardDescription>
          {linked
            ? `Menciona a @${linked.display_name} o a un agente del equipo (@nombre) en un comentario; la respuesta llega como comentario del issue.`
            : "Crea una cuenta de servicio en tu sitio de Jira Cloud, genera su token de API y pégalo aquí. Seaport comprueba las credenciales antes de guardarlas."}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {unreachable}
        {linked && (
          <DataList>
            <DataItem label="Cuenta">{linked.display_name || linked.email}</DataItem>
            <DataItem label="Correo">
              <Mono>{linked.email}</Mono>
            </DataItem>
            <DataItem label="Estado">
              <StatusBadge tone={dockTone[dock.status]}>{dockLabel[dock.status]}</StatusBadge>
            </DataItem>
          </DataList>
        )}
        {write && form && (
          <form
            className="space-y-4"
            onSubmit={async (e) => {
              e.preventDefault()
              setBusy(true)
              try {
                const next = await api.linkJira(dock.id, { site: site.trim(), email: email.trim(), api_token: token.trim() })
                accept(next)
                setToken("")
                setRelinking(false)
                toast.success("Jira conectado", { description: "Configura ahora el webhook con la dirección y el secreto." })
              } catch (err) {
                toast.error("No se pudo conectar", { description: (err as Error).message })
              } finally {
                setBusy(false)
              }
            }}
          >
            <FieldGroup className="grid gap-3 sm:grid-cols-2">
              <Field className="sm:col-span-2">
                <FieldLabel htmlFor="jira-site">Sitio</FieldLabel>
                <Input
                  id="jira-site"
                  value={site}
                  onChange={(e) => setSite(e.target.value)}
                  placeholder={linked?.site ?? "https://tu-empresa.atlassian.net"}
                  className="font-mono text-sm"
                  required
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="jira-email">Correo de la cuenta</FieldLabel>
                <Input
                  id="jira-email"
                  type="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="bot@example.com"
                  required
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="jira-token">Token de API</FieldLabel>
                <Input
                  id="jira-token"
                  type="password"
                  autoComplete="off"
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                  required
                />
              </Field>
            </FieldGroup>
            <div className="flex gap-2">
              <Button type="submit" disabled={busy || !site.trim() || !email.trim() || !token.trim()}>
                {busy ? <Spinner /> : <JiraMark className="size-4" />} {linked ? "Guardar credenciales" : "Conectar"}
              </Button>
              {relinking && (
                <Button type="button" variant="ghost" onClick={() => setRelinking(false)}>
                  Cancelar
                </Button>
              )}
            </div>
          </form>
        )}
        {linked && (
          <div className="space-y-3">
            <CopyField label="URL del webhook" value={jira.webhook_url} />
            {secret ? (
              <>
                <CopyField label="Secreto del webhook" value={secret} />
                <p className="text-xs text-muted-foreground">
                  Cópialo ahora: Seaport lo guarda cifrado y no lo vuelve a mostrar. En el webhook de Jira va como
                  secreto; en una regla de Automation, como <code>Authorization: Bearer …</code>.
                </p>
              </>
            ) : (
              <p className="text-xs text-muted-foreground">
                El secreto del webhook se mostró al conectar. Si lo perdiste, genera uno nuevo (hay que actualizarlo en Jira).
              </p>
            )}
            {write && (
              <div className="flex flex-wrap gap-2">
                {!relinking && (
                  <Button size="sm" variant="outline" onClick={() => setRelinking(true)}>
                    <RefreshCw /> Cambiar credenciales
                  </Button>
                )}
                <ConfirmAction
                  trigger={
                    <Button size="sm" variant="outline">
                      <RefreshCw /> Nuevo secreto
                    </Button>
                  }
                  title="¿Generar un secreto nuevo?"
                  description={<p>El anterior deja de valer: actualiza el webhook o la regla de Automation en Jira.</p>}
                  actionLabel="Generar"
                  onConfirm={async () => {
                    try {
                      accept(await api.rotateJiraSecret(dock.id))
                    } catch (err) {
                      toast.error("No se pudo generar el secreto", { description: (err as Error).message })
                    }
                  }}
                />
              </div>
            )}
          </div>
        )}
        {!linked && !write && <p className="text-sm text-muted-foreground">Este muelle aún no está conectado a Jira.</p>}
      </CardContent>
    </Card>
  )
}

function NotionDockCard({ dock, write }: { dock: Dock; write: boolean }) {
  const info = useNotion(dock.id)
  const qc = useQueryClient()
  const [token, setToken] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const [relinking, setRelinking] = React.useState(false)

  if (info.isError) return <ErrorState error={info.error} onRetry={() => info.refetch()} />
  if (!info.data) return <Skeleton className="h-48 rounded-xl" />
  const notion = info.data
  const linked = notion.workspace
  const form = !linked || relinking
  const verification = notion.verification

  const accept = (next: typeof notion) => {
    qc.setQueryData(keys.notion(dock.id), next)
    void qc.invalidateQueries({ queryKey: keys.docks, exact: true })
    void qc.invalidateQueries({ queryKey: keys.dock(dock.id) })
  }
  const run = async (what: string, call: () => Promise<typeof notion>) => {
    try {
      accept(await call())
      return true
    } catch (err) {
      toast.error(what, { description: (err as Error).message })
      return false
    }
  }

  const unreachable = !notion.reachable && (
    <p className="rounded-lg border border-warning/40 bg-warning/10 p-3 text-sm">
      Notion no puede llegar a esta dirección (<Mono>{notion.webhook_url}</Mono>): necesita HTTPS público. Configura{" "}
      <code>SEAPORT_PUBLIC_URL</code> o usa un túnel.
    </p>
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <NotionMark className="size-4" /> {linked ? linked.workspace_name || "Notion" : "Conectar con Notion"}
        </CardTitle>
        <CardDescription>
          {linked
            ? `Menciona a @${linked.bot_name || "la conexión"} o escribe @agente en un comentario de una página compartida con la conexión; la respuesta llega en el mismo hilo.`
            : "Crea una conexión interna en el portal de desarrolladores de Notion (autenticación por token de API) con permisos para leer contenido, leer comentarios e insertar comentarios, y pega aquí su token. Seaport lo comprueba antes de guardarlo."}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {unreachable}
        {linked && (
          <DataList>
            <DataItem label="Espacio de trabajo">{linked.workspace_name || <Mono>{linked.workspace_id}</Mono>}</DataItem>
            <DataItem label="Conexión">{linked.bot_name || <Mono>{linked.bot_id}</Mono>}</DataItem>
            <DataItem label="Estado">
              <StatusBadge tone={dockTone[dock.status]}>{dockLabel[dock.status]}</StatusBadge>
            </DataItem>
            <DataItem label="Webhook">
              {verification.state === "verified" ? (
                <StatusBadge tone="success">Verificado</StatusBadge>
              ) : verification.state === "pending" ? (
                <StatusBadge tone="warning">Por confirmar</StatusBadge>
              ) : (
                <StatusBadge tone="neutral">Sin suscripción</StatusBadge>
              )}
            </DataItem>
          </DataList>
        )}
        {write && form && (
          <form
            className="space-y-4"
            onSubmit={async (e) => {
              e.preventDefault()
              setBusy(true)
              const ok = await run("No se pudo conectar", () => api.linkNotion(dock.id, token.trim()))
              setBusy(false)
              if (ok) {
                setToken("")
                setRelinking(false)
                toast.success("Notion conectado", { description: "Crea ahora la suscripción del webhook con la dirección de abajo." })
              }
            }}
          >
            <Field>
              <FieldLabel htmlFor="notion-token">Token de la conexión</FieldLabel>
              <Input
                id="notion-token"
                type="password"
                autoComplete="off"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                placeholder="ntn_…"
                className="font-mono text-sm"
                required
              />
            </Field>
            <div className="flex gap-2">
              <Button type="submit" disabled={busy || !token.trim()}>
                {busy ? <Spinner /> : <NotionMark className="size-4" />} {linked ? "Guardar token" : "Conectar"}
              </Button>
              {relinking && (
                <Button type="button" variant="ghost" onClick={() => setRelinking(false)}>
                  Cancelar
                </Button>
              )}
            </div>
          </form>
        )}
        {linked && (
          <div className="space-y-3">
            <CopyField label="URL del webhook" value={notion.webhook_url} />
            {verification.state === "none" && (
              <p className="text-xs text-muted-foreground">
                En la conexión, pestaña Webhooks, crea una suscripción con esta URL y el evento <code>comment.created</code>.
                Notion enviará un token de verificación que aparecerá aquí.
              </p>
            )}
            {verification.state === "pending" && !verification.token && (
              <p className="text-xs text-muted-foreground">
                Notion envió un token de verificación: un administrador con permiso de escritura debe confirmarlo.
              </p>
            )}
            {verification.state === "pending" && verification.token && (
              <div className="space-y-3 rounded-lg border border-warning/40 bg-warning/5 p-3">
                <CopyField label="Token de verificación recibido" value={verification.token} />
                <p className="text-xs text-muted-foreground">
                  Pégalo en Notion (Verificar suscripción). Confírmalo aquí solo después de que Notion lo acepte: hasta
                  entonces no se acepta ningún evento. Si Notion lo rechaza, no lo confirmes: alguien más pudo enviarlo a
                  esta URL.
                  {verification.received_at && <> Recibido {formatFull(verification.received_at)}.</>}
                </p>
                {verification.offers > 1 && (
                  <p className="text-xs text-warning">
                    Llegaron {verification.offers} tokens a esta URL. Notion envía uno por suscripción y otro cada vez que
                    pulsas «Reenviar token»: si son más de los que esperabas, alguien más está enviando tokens. Olvida el
                    token y vuelve a pedirlo en Notion.
                  </p>
                )}
                {write && (
                  <Button
                    size="sm"
                    onClick={async () => {
                      if (await run("No se pudo confirmar", () => api.confirmNotionVerification(dock.id, verification.token!)))
                        toast.success("Webhook verificado")
                    }}
                  >
                    <ShieldCheck /> Notion lo aceptó: confirmar
                  </Button>
                )}
              </div>
            )}
            {verification.state === "verified" && verification.verified_at && (
              <p className="text-xs text-muted-foreground">Webhook verificado {formatFull(verification.verified_at)}.</p>
            )}
            {write && (
              <div className="flex flex-wrap gap-2">
                {!relinking && (
                  <Button size="sm" variant="outline" onClick={() => setRelinking(true)}>
                    <RefreshCw /> Cambiar token
                  </Button>
                )}
                {verification.state !== "none" && (
                  <ConfirmAction
                    trigger={
                      <Button size="sm" variant="outline">
                        <RefreshCw /> Nueva suscripción
                      </Button>
                    }
                    title="¿Olvidar el token de verificación?"
                    description={
                      <p>
                        Dejan de aceptarse eventos hasta que una suscripción nueva envíe su token y lo confirmes. Úsalo si
                        recreaste la suscripción en Notion.
                      </p>
                    }
                    actionLabel="Olvidar"
                    onConfirm={async () => {
                      await run("No se pudo olvidar el token", () => api.forgetNotionVerification(dock.id))
                    }}
                  />
                )}
              </div>
            )}
          </div>
        )}
        {!linked && !write && <p className="text-sm text-muted-foreground">Este muelle aún no está conectado a Notion.</p>}
      </CardContent>
    </Card>
  )
}

function SlackDockCard({ dock, write }: { dock: Dock; write: boolean }) {
  const info = useSlack(dock.id)
  const [params, setParams] = useSearchParams()
  const [mode, setMode] = React.useState<"auto" | "manual">("auto")
  const [configToken, setConfigToken] = React.useState("")
  const [name, setName] = React.useState(`Seaport ${dock.name}`)
  const [signing, setSigning] = React.useState("")
  const [botToken, setBotToken] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const qc = useQueryClient()

  // Slack's OAuth redirect comes back here with the outcome.
  React.useEffect(() => {
    const ok = params.get("slack")
    const problem = params.get("slack_error")
    if (!ok && !problem) return
    if (problem) toast.error("Slack no completó el paso", { description: problem })
    else toast.success("Slack App instalada", { description: "Invítala a un canal y menciónala." })
    setParams({}, { replace: true })
  }, [params, setParams])

  if (info.isError) return <ErrorState error={info.error} onRetry={() => info.refetch()} />
  if (!info.data) return <Skeleton className="h-48 rounded-xl" />
  const sl = info.data
  const app = sl.app

  const unreachable = !sl.reachable && (
    <p className="rounded-lg border border-warning/40 bg-warning/10 p-3 text-sm">
      Slack no puede llegar a esta dirección (<Mono>{sl.events_url}</Mono>): necesita HTTPS público. Configura{" "}
      <code>SEAPORT_PUBLIC_URL</code> o usa un túnel antes de conectar la App.
    </p>
  )

  const copy = (text: string) => navigator.clipboard.writeText(text).then(() => toast.success("Copiado"))

  if (!app || !app.installed)
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <SlackMark className="size-4" /> Conectar con Slack
          </CardTitle>
          <CardDescription>
            {app
              ? `La App ${app.name} está creada pero no instalada en el espacio de trabajo.`
              : "Seaport usa una Slack App propia de este muelle. Créala con un token de configuración, o hazla tú con el manifiesto y pega sus credenciales."}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {unreachable}
          {!write ? (
            <p className="text-sm text-muted-foreground">Este muelle aún no tiene una Slack App conectada.</p>
          ) : (
            <>
              {app?.managed && (
                <Button
                  disabled={busy}
                  onClick={async () => {
                    setBusy(true)
                    try {
                      // The install link is minted on click (it can replace the bot token).
                      const r = await api.slackInstall(dock.id)
                      window.location.href = r.install_url
                    } catch (err) {
                      toast.error("No se pudo iniciar la instalación", { description: (err as Error).message })
                      setBusy(false)
                    }
                  }}
                >
                  {busy ? <Spinner /> : <Plus />} Instalar la App
                </Button>
              )}
              {!app && (
                <>
                  <div className="flex gap-2">
                    <Button size="sm" variant={mode === "auto" ? "default" : "outline"} onClick={() => setMode("auto")}>
                      Crear automáticamente
                    </Button>
                    <Button size="sm" variant={mode === "manual" ? "default" : "outline"} onClick={() => setMode("manual")}>
                      Ya tengo la App
                    </Button>
                  </div>
                  {mode === "auto" ? (
                    <form
                      className="space-y-4"
                      onSubmit={async (e) => {
                        e.preventDefault()
                        setBusy(true)
                        try {
                          const r = await api.slackCreate(dock.id, {
                            config_token: configToken.trim(),
                            name: name.trim() || undefined,
                          })
                          window.location.href = r.install_url
                        } catch (err) {
                          toast.error("No se pudo crear la App", { description: (err as Error).message })
                          setBusy(false)
                        }
                      }}
                    >
                      <FieldGroup className="grid gap-3 sm:grid-cols-2">
                        <Field>
                          <FieldLabel htmlFor="sl-config">Token de configuración</FieldLabel>
                          <Input
                            id="sl-config"
                            type="password"
                            autoComplete="off"
                            value={configToken}
                            onChange={(e) => setConfigToken(e.target.value)}
                            placeholder="xoxe.xoxp-…"
                          />
                        </Field>
                        <Field>
                          <FieldLabel htmlFor="sl-name">Nombre de la App</FieldLabel>
                          <Input id="sl-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={35} />
                        </Field>
                      </FieldGroup>
                      <p className="text-xs text-muted-foreground">
                        Genéralo en api.slack.com/apps (“Your App Configuration Tokens”). Seaport lo usa una vez y no lo
                        guarda.
                      </p>
                      <Button type="submit" disabled={busy || !configToken.trim()}>
                        {busy ? <Spinner /> : <SlackMark className="size-4" />} Crear e instalar
                      </Button>
                    </form>
                  ) : (
                    <form
                      className="space-y-4"
                      onSubmit={async (e) => {
                        e.preventDefault()
                        setBusy(true)
                        try {
                          await api.slackConnect(dock.id, { signing_secret: signing.trim(), bot_token: botToken.trim() })
                          setSigning("")
                          setBotToken("")
                          await qc.invalidateQueries({ queryKey: keys.slack(dock.id) })
                          await qc.invalidateQueries({ queryKey: keys.dock(dock.id), exact: true })
                          toast.success("Slack App conectada")
                        } catch (err) {
                          toast.error("No se pudo conectar la App", { description: (err as Error).message })
                        } finally {
                          setBusy(false)
                        }
                      }}
                    >
                      <ol className="list-decimal space-y-1 pl-5 text-sm">
                        <li>
                          En api.slack.com/apps elige “Create New App” → “From a manifest” y pega este manifiesto.
                        </li>
                        <li>Instala la App en tu espacio de trabajo.</li>
                        <li>Pega aquí el “Signing Secret” y el “Bot User OAuth Token” (<code>xoxb-…</code>).</li>
                      </ol>
                      <div className="relative">
                        <pre className="scrollbar-thin max-h-48 overflow-auto rounded-lg bg-muted p-3 pr-12 font-mono text-xs leading-relaxed">
                          {JSON.stringify(sl.manifest, null, 2)}
                        </pre>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          className="absolute top-2 right-2"
                          aria-label="Copiar el manifiesto"
                          onClick={() => copy(JSON.stringify(sl.manifest, null, 2))}
                        >
                          <Copy />
                        </Button>
                      </div>
                      <FieldGroup className="grid gap-3 sm:grid-cols-2">
                        <Field>
                          <FieldLabel htmlFor="sl-signing">Signing Secret</FieldLabel>
                          <Input
                            id="sl-signing"
                            type="password"
                            autoComplete="off"
                            value={signing}
                            onChange={(e) => setSigning(e.target.value)}
                          />
                        </Field>
                        <Field>
                          <FieldLabel htmlFor="sl-bot">Bot token</FieldLabel>
                          <Input
                            id="sl-bot"
                            type="password"
                            autoComplete="off"
                            value={botToken}
                            onChange={(e) => setBotToken(e.target.value)}
                            placeholder="xoxb-…"
                          />
                        </Field>
                      </FieldGroup>
                      <Button type="submit" disabled={busy || !signing.trim() || !botToken.trim()}>
                        {busy ? <Spinner /> : <SlackMark className="size-4" />} Conectar
                      </Button>
                    </form>
                  )}
                </>
              )}
            </>
          )}
        </CardContent>
      </Card>
    )

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <SlackMark className="size-4" /> {app.name || "Slack"}
        </CardTitle>
        <CardDescription>
          Invita a la App a un canal y menciónala (@{app.name || "app"}) o a un agente del equipo (@nombre); también
          responde a mensajes directos. Las respuestas van al hilo.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {unreachable}
        <DataList>
          <DataItem label="Espacio de trabajo">
            {app.team_url ? (
              <a href={app.team_url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 underline-offset-4 hover:underline">
                {app.team_name} <ExternalLink className="size-3" />
              </a>
            ) : (
              app.team_name
            )}
          </DataItem>
          <DataItem label="App">
            <Mono>{app.app_id || "—"}</Mono>
          </DataItem>
          <DataItem label="Bot">
            <Mono>{app.bot_user_id}</Mono>
          </DataItem>
          <DataItem label="Eventos">
            <Mono title={sl.events_url}>{sl.events_url}</Mono>
          </DataItem>
        </DataList>
        <p className="text-xs text-muted-foreground">
          Consejo: en Aduana, permite el muelle por defecto; los canales solo despiertan a un agente cuando lo mencionan
          o escriben en un hilo donde ya participa.
        </p>
      </CardContent>
    </Card>
  )
}

type EmailPreset = { imap: string; smtp: string; hint: string }
const emailPresets: Record<string, EmailPreset> = {
  gmail: {
    imap: "imap.gmail.com",
    smtp: "smtp.gmail.com",
    hint: "Gmail pide una contraseña de aplicación (verificación en dos pasos activada) y IMAP habilitado.",
  },
  outlook: {
    imap: "outlook.office365.com",
    smtp: "smtp.office365.com",
    hint: "Outlook y Microsoft 365 pueden exigir una contraseña de aplicación o tener la autenticación básica desactivada.",
  },
  icloud: {
    imap: "imap.mail.me.com",
    smtp: "smtp.mail.me.com",
    hint: "iCloud pide una contraseña específica de la app, creada en la cuenta de Apple.",
  },
}

/** "host" or "host:port"; 143 and 587 are STARTTLS, everything else implicit TLS. */
function emailEndpoint(spec: string, tlsPort: number, startPort: number): EmailEndpoint {
  const [host, port] = spec.trim().split(":")
  const n = port ? Number(port) : tlsPort
  return { host, port: n, tls: n === startPort ? "starttls" : "tls" }
}

const showEndpoint = (e: EmailEndpoint) => `${e.host}:${e.port}${e.tls === "starttls" ? " (STARTTLS)" : ""}`

function EmailDockCard({ dock, write }: { dock: Dock; write: boolean }) {
  const info = useEmail(dock.id)
  const qc = useQueryClient()
  const [preset, setPreset] = React.useState("gmail")
  const [address, setAddress] = React.useState("")
  const [displayName, setDisplayName] = React.useState("")
  const [imap, setImap] = React.useState(emailPresets.gmail.imap)
  const [smtp, setSmtp] = React.useState(emailPresets.gmail.smtp)
  const [username, setUsername] = React.useState("")
  const [folder, setFolder] = React.useState("")
  const [password, setPassword] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const [editing, setEditing] = React.useState(false)

  if (info.isError) return <ErrorState error={info.error} onRetry={() => info.refetch()} />
  if (!info.data) return <Skeleton className="h-48 rounded-xl" />
  const account = info.data.account
  const form = !account || editing
  const custom = preset === "other"

  const pick = (value: string) => {
    setPreset(value)
    const p = emailPresets[value]
    if (p) {
      setImap(p.imap)
      setSmtp(p.smtp)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Mail className="size-4" /> {account ? account.address : "Conectar un buzón"}
        </CardTitle>
        <CardDescription>
          {account
            ? "Cada hilo de correo es una conversación; la respuesta sale por SMTP en el mismo hilo. Solo se leen los mensajes que llegan después de conectar."
            : "Seaport lee la carpeta por IMAP y responde por SMTP. Comprueba el acceso a ambos servidores antes de guardar la contraseña."}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {account && (
          <DataList>
            <DataItem label="Estado">
              <StatusBadge tone={account.connected ? "success" : dock.status === "linked" ? "warning" : "neutral"}>
                {account.connected ? "Conectado" : dock.status === "linked" ? "Reconectando" : dockLabel[dock.status]}
              </StatusBadge>
            </DataItem>
            {account.last_error && !account.connected && <DataItem label="Último error">{account.last_error}</DataItem>}
            <DataItem label="Entrada (IMAP)">
              <Mono>{showEndpoint(account.imap)}</Mono> · {account.folder}
            </DataItem>
            <DataItem label="Salida (SMTP)">
              <Mono>{showEndpoint(account.smtp)}</Mono>
            </DataItem>
            <DataItem label="Usuario">
              <Mono>{account.username}</Mono>
            </DataItem>
            {account.display_name && <DataItem label="Nombre en las respuestas">{account.display_name}</DataItem>}
            {account.seen_at && <DataItem label="Última conexión">{formatFull(account.seen_at)}</DataItem>}
          </DataList>
        )}
        {write && form && (
          <form
            className="space-y-4"
            onSubmit={async (e) => {
              e.preventDefault()
              setBusy(true)
              try {
                const next = await api.linkEmail(dock.id, {
                  address: address.trim(),
                  display_name: displayName.trim(),
                  imap: emailEndpoint(imap, 993, 143),
                  smtp: emailEndpoint(smtp, 465, 587),
                  username: username.trim(),
                  folder: folder.trim(),
                  password,
                })
                qc.setQueryData(keys.email(dock.id), next)
                void qc.invalidateQueries({ queryKey: keys.docks, exact: true })
                void qc.invalidateQueries({ queryKey: keys.dock(dock.id) })
                setPassword("")
                setEditing(false)
                toast.success("Buzón conectado")
              } catch (err) {
                toast.error("No se pudo conectar", { description: (err as Error).message })
              } finally {
                setBusy(false)
              }
            }}
          >
            <FieldGroup className="grid gap-3 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="email-preset">Proveedor</FieldLabel>
                <Select value={preset} onValueChange={pick}>
                  <SelectTrigger id="email-preset" aria-label="Proveedor">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="gmail">Gmail</SelectItem>
                    <SelectItem value="outlook">Outlook / Microsoft 365</SelectItem>
                    <SelectItem value="icloud">iCloud</SelectItem>
                    <SelectItem value="other">Otro (IMAP/SMTP)</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor="email-address">Dirección</FieldLabel>
                <Input
                  id="email-address"
                  type="email"
                  value={address}
                  onChange={(e) => setAddress(e.target.value)}
                  placeholder={account?.address ?? "soporte@example.com"}
                  required
                />
              </Field>
              {custom && (
                <>
                  <Field>
                    <FieldLabel htmlFor="email-imap">Servidor IMAP</FieldLabel>
                    <Input
                      id="email-imap"
                      value={imap}
                      onChange={(e) => setImap(e.target.value)}
                      placeholder="imap.example.com:993"
                      className="font-mono text-sm"
                      required
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="email-smtp">Servidor SMTP</FieldLabel>
                    <Input
                      id="email-smtp"
                      value={smtp}
                      onChange={(e) => setSmtp(e.target.value)}
                      placeholder="smtp.example.com:465"
                      className="font-mono text-sm"
                      required
                    />
                  </Field>
                </>
              )}
              <Field>
                <FieldLabel htmlFor="email-password">Contraseña</FieldLabel>
                <Input
                  id="email-password"
                  type="password"
                  autoComplete="off"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="email-name">Nombre en las respuestas (opcional)</FieldLabel>
                <Input
                  id="email-name"
                  value={displayName}
                  onChange={(e) => setDisplayName(e.target.value)}
                  placeholder="Soporte"
                />
              </Field>
              {custom && (
                <>
                  <Field>
                    <FieldLabel htmlFor="email-user">Usuario (si no es la dirección)</FieldLabel>
                    <Input id="email-user" value={username} onChange={(e) => setUsername(e.target.value)} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="email-folder">Carpeta (INBOX por defecto)</FieldLabel>
                    <Input id="email-folder" value={folder} onChange={(e) => setFolder(e.target.value)} placeholder="INBOX" />
                  </Field>
                </>
              )}
            </FieldGroup>
            <p className="text-xs text-muted-foreground">
              {emailPresets[preset]?.hint ??
                "Solo se aceptan conexiones cifradas: TLS (993, 465) o STARTTLS (143, 587). Usa una contraseña de aplicación si tu proveedor la ofrece."}{" "}
              La contraseña se guarda cifrada y no se vuelve a mostrar.
            </p>
            <div className="flex gap-2">
              <Button type="submit" disabled={busy || !address.trim() || !password}>
                {busy ? <Spinner /> : <Mail className="size-4" />} {account ? "Guardar cambios" : "Conectar"}
              </Button>
              {editing && (
                <Button type="button" variant="ghost" onClick={() => setEditing(false)}>
                  Cancelar
                </Button>
              )}
            </div>
          </form>
        )}
        {account && write && !editing && (
          <Button size="sm" variant="outline" onClick={() => setEditing(true)}>
            <RefreshCw /> Cambiar credenciales
          </Button>
        )}
        {!account && !write && <p className="text-sm text-muted-foreground">Este muelle aún no tiene un buzón conectado.</p>}
      </CardContent>
    </Card>
  )
}

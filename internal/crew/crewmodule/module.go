// Package crewmodule wires the crew adapters: the WebSocket hub agents dial
// into and the MCP tools they work with.
package crewmodule

import (
	"net/http"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/conversation"
	"github.com/Abraxas-365/seaport/internal/crew/adapters/crewhttp"
	"github.com/Abraxas-365/seaport/internal/crew/adapters/crewmcp"
	"github.com/Abraxas-365/seaport/internal/crew/adapters/crewpg"
	"github.com/Abraxas-365/seaport/internal/crew/adapters/crewws"
	"github.com/Abraxas-365/seaport/internal/crew/crewsvc"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/event"
	"github.com/Abraxas-365/seaport/internal/httpx"
	"github.com/Abraxas-365/seaport/internal/httpx/stdhttp"
	"github.com/Abraxas-365/seaport/internal/permission"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/Abraxas-365/seaport/internal/vault"
	"github.com/jmoiron/sqlx"
)

type Module struct {
	// Hub is the ship domain's Notifier.
	Hub *crewws.Hub
	// Tokens are the organizations' crew tokens.
	Tokens *crewsvc.Service
	// Resolver authenticates agents with crew tokens.
	Resolver httpx.CrewResolver
	tokens   *crewhttp.Handler
	mcp      http.Handler
	deps     crewmcp.Deps
	kit      crewhttp.Kit
	media    crewhttp.Attachment
	reply    crewhttp.Reply
	approve  crewhttp.Approvals
	takeover crewhttp.Takeovers
	version  string
}

// New builds the crew module; maxConns bounds each organization's live
// agent connections (≤ 0: unlimited).
func New(db *sqlx.DB, process string, lease time.Duration, mcpURL, version string, events event.Stream, maxConns int) *Module {
	hub := crewws.New(process, lease, mcpURL, events, maxConns, crewpg.NewPresence(db))
	svc := crewsvc.New(crewpg.New(db), hub)
	return &Module{Hub: hub, Tokens: svc, Resolver: crewhttp.Resolver{Tokens: svc},
		tokens: crewhttp.New(svc, svc), version: version}
}

// Register mounts the admin routes (GET /api/v1/crew: connected agents;
// /api/v1/crew/tokens).
func (m *Module) Register(r httpx.Router) {
	r.Get("/api/v1/crew", httpx.RequireFunc(permission.CrewRead, crewhttp.ServeStatus(m.Hub)))
	m.tokens.Register(r)
}

// Bind connects the crew to the ship, conversation and agent domains
// (built after the hub, which they use as Notifier and Revoker).
func (m *Module) Bind(ships interface {
	ship.Commands
	ship.Queries
}, convs conversation.Queries, agents interface {
	agent.Commands
	agent.Queries
	agent.Kits
}, docks dock.Queries, vaults interface {
	vault.Queries
	vault.Writer
}, alarms crewmcp.AlarmDeps) {
	m.deps = crewmcp.Deps{Ships: ships, Reads: ships, Conversations: convs, Agents: agents, Takeovers: agents, Docks: docks,
		Alarms: alarms, Vaults: vaults, VaultWrites: vaults, Version: m.version}
	m.mcp = crewmcp.Handler(m.deps)
	m.kit = crewhttp.Kit{Kits: agents, Agents: agents}
	m.media = crewhttp.Attachment{Ships: ships}
	m.reply = crewhttp.Reply{Ships: ships}
	m.approve = crewhttp.Approvals{Ships: ships}
	m.takeover = crewhttp.Takeovers{Agents: agents, Conversations: convs}
	m.Hub.Bind(ships, agents)
}

// BindPackages adds the package requests (hosting is built after the crew,
// which it uses): call it after Bind, before MCP.
func (m *Module) BindPackages(packages crewmcp.PackageDeps) {
	m.deps.Packages = packages
	m.mcp = crewmcp.Handler(m.deps)
}

// WS is the /crew/ws handler, MCP the /mcp handler, Kit GET /crew/profile,
// Attachment GET /crew/attachments/{id}, Reply POST /crew/reply.
func (m *Module) WS() httpx.Handler         { return m.Hub.Handle }
func (m *Module) MCP() httpx.Handler        { return stdhttp.Handler(m.mcp) }
func (m *Module) Kit() httpx.Handler        { return m.kit.Handle }
func (m *Module) Attachment() httpx.Handler { return m.media.Handle }
func (m *Module) Reply() httpx.Handler      { return m.reply.Handle }

// AskApproval POST /crew/approvals, Approval GET /crew/approvals/{id}.
func (m *Module) AskApproval() httpx.Handler { return m.approve.Ask }
func (m *Module) Approval() httpx.Handler    { return m.approve.Get }

// AskTakeover POST /crew/takeovers (the connector's page detector).
func (m *Module) AskTakeover() httpx.Handler { return m.takeover.Ask }

// Package dockmodule wires the dock adapters (Postgres, gateways, HTTP) to
// its service.
package dockmodule

import (
	"context"
	"time"

	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockapi"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockdatadog"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockemail"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockgithub"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockhttp"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockjira"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/docknotion"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockpg"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockslack"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockwa"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockwebhook"
	"github.com/Abraxas-365/seaport/internal/dock/docksvc"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/event"
	"github.com/Abraxas-365/seaport/internal/httpx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/jmoiron/sqlx"
)

type Deps struct {
	DB *sqlx.DB
	// SecretKey (SEAPORT_SECRET_KEY) seals the WhatsApp store.
	SecretKey string
	// WhatsApp enables the WhatsApp gateway (off in tests).
	WhatsApp bool
	Events   event.Publisher
	// MaxDocks bounds each organization's docks (≤ 0: unlimited).
	MaxDocks int
	// Process names this process among those serving the database; it
	// owns docks for DockLease at a time (renewed while it lives).
	Process   string
	DockLease time.Duration
	// Gateways are extra gateways (tests: a fake exclusive channel); one
	// with a BindReceiver(Receiver) method gets inbound messages' receiver.
	Gateways []dock.Gateway
	// GitHub configures GitHub docks (on with a secret key: it seals the
	// Apps' credentials).
	GitHub dockgithub.Config
	// Jira configures Jira docks (on with a secret key, like GitHub's).
	Jira dockjira.Config
	// Slack configures Slack docks (on with a secret key, like GitHub).
	Slack dockslack.Config
	// Webhook configures webhook docks (on with a secret key, like GitHub's).
	Webhook dockwebhook.Config
	// Email configures email docks (on with a secret key: it seals the
	// mailboxes' passwords).
	Email dockemail.Config
	// Datadog configures Datadog docks (on with a secret key, like webhook's).
	Datadog dockdatadog.Config
	// Notion configures Notion docks (on with a secret key: it seals the
	// connections' tokens).
	Notion docknotion.Config
}

// Receiver takes inbound messages (the ship domain, bound late).
type Receiver interface {
	Receive(ctx context.Context, organization identity.OrganizationID, input ship.Inbound) (ship.Ship, bool, error)
}

type Module struct {
	Service  *docksvc.Service
	http     *dockhttp.Handler
	wa       *dockwa.Gateway
	gh       *dockgithub.Gateway
	ghHTTP   *dockgithub.Handler
	jira     *dockjira.Gateway
	jiraHTTP *dockjira.Handler
	sl       *dockslack.Gateway
	slHTTP   *dockslack.Handler
	wh       *dockwebhook.Gateway
	whHTTP   *dockwebhook.Handler
	email    *dockemail.Gateway
	emHTTP   *dockemail.Handler
	dd       *dockdatadog.Gateway
	ddHTTP   *dockdatadog.Handler
	notion   *docknotion.Gateway
	ntHTTP   *docknotion.Handler
	extra    []dock.Gateway

	// waHTTP serves WhatsApp docks' settings, stored data that needs no
	// running gateway (always mounted).
	waHTTP *dockwa.Handler
}

func New(ctx context.Context, d Deps) (*Module, error) {
	gateways := append([]dock.Gateway{dockapi.New()}, d.Gateways...)
	var wa *dockwa.Gateway
	if d.WhatsApp {
		var err error
		if wa, err = dockwa.Open(ctx, d.DB, d.SecretKey); err != nil {
			return nil, err
		}
		gateways = append(gateways, wa)
	}
	var gh *dockgithub.Gateway
	if d.SecretKey != "" {
		var err error
		if gh, err = dockgithub.Open(ctx, d.DB, d.SecretKey, d.GitHub); err != nil {
			return nil, err
		}
		gateways = append(gateways, gh)
	}
	var jira *dockjira.Gateway
	var sl *dockslack.Gateway
	if d.SecretKey != "" {
		var err error
		if jira, err = dockjira.Open(ctx, d.DB, d.SecretKey, d.Jira); err != nil {
			return nil, err
		}
		if sl, err = dockslack.Open(ctx, d.DB, d.SecretKey, d.Slack); err != nil {
			return nil, err
		}
		gateways = append(gateways, jira, sl)
	}
	var wh *dockwebhook.Gateway
	if d.SecretKey != "" {
		var err error
		if wh, err = dockwebhook.Open(ctx, d.DB, d.SecretKey, d.Webhook); err != nil {
			return nil, err
		}
		gateways = append(gateways, wh)
	}
	var em *dockemail.Gateway
	if d.SecretKey != "" {
		var err error
		if em, err = dockemail.Open(ctx, d.DB, d.SecretKey, d.Email); err != nil {
			return nil, err
		}
		gateways = append(gateways, em)
	}
	var dd *dockdatadog.Gateway
	if d.SecretKey != "" {
		var err error
		if dd, err = dockdatadog.Open(ctx, d.DB, d.SecretKey, d.Datadog); err != nil {
			return nil, err
		}
		gateways = append(gateways, dd)
	}
	var notion *docknotion.Gateway
	if d.SecretKey != "" {
		var err error
		if notion, err = docknotion.Open(ctx, d.DB, d.SecretKey, d.Notion); err != nil {
			return nil, err
		}
		gateways = append(gateways, notion)
	}
	cluster := docksvc.Cluster{Owners: dockpg.NewOwners(d.DB), Relay: dockpg.NewRelay(d.DB), Process: d.Process, TTL: d.DockLease}
	svc := docksvc.New(dockpg.New(d.DB), d.Events, d.MaxDocks, cluster, gateways...)
	if wa != nil {
		wa.Bind(svc, nil)
	}
	m := &Module{Service: svc, http: dockhttp.New(svc, svc), waHTTP: dockwa.NewHandler(dockwa.NewSettingsStore(d.DB), svc),
		wa: wa, gh: gh, jira: jira, sl: sl, email: em, extra: d.Gateways}
	if jira != nil {
		jira.Bind(svc, nil, nil)
		m.jiraHTTP = dockjira.NewHandler(jira, svc)
	}
	if gh != nil {
		gh.Bind(svc, nil, nil)
		m.ghHTTP = dockgithub.NewHandler(gh, svc)
	}
	if sl != nil {
		sl.Bind(svc, nil, nil)
		m.slHTTP = dockslack.NewHandler(sl, svc)
	}
	if wh != nil {
		m.wh = wh
		m.whHTTP = dockwebhook.NewHandler(wh, svc)
	}
	if em != nil {
		em.Bind(svc, nil)
		m.emHTTP = dockemail.NewHandler(em, svc, svc)
	}
	if dd != nil {
		m.dd = dd
		m.ddHTTP = dockdatadog.NewHandler(dd, svc, svc)
	}
	if notion != nil {
		notion.Bind(svc, nil, nil)
		m.notion = notion
		m.ntHTTP = docknotion.NewHandler(notion, svc)
	}
	return m, nil
}

// BindReceiver hands inbound messages to the ship domain (built later).
func (m *Module) BindReceiver(r Receiver) {
	if m.wa != nil {
		m.wa.Bind(m.Service, r)
	}
	if m.gh != nil {
		m.gh.Bind(nil, r, nil)
	}
	if m.jira != nil {
		m.jira.Bind(nil, r, nil)
	}
	if m.sl != nil {
		m.sl.Bind(nil, r, nil)
	}
	if m.wh != nil {
		m.wh.BindReceiver(r)
	}
	if m.email != nil {
		m.email.Bind(nil, r)
	}
	if m.dd != nil {
		m.dd.Bind(r)
	}
	if m.notion != nil {
		m.notion.Bind(nil, r, nil)
	}
	for _, g := range m.extra {
		if b, ok := g.(interface{ BindReceiver(Receiver) }); ok {
			b.BindReceiver(r)
		}
	}
}

// BindTeams tells GitHub, Jira, Slack and Notion docks which agents work
// on a dock (a mention of one is for the crew; the agent domain is built
// later).
func (m *Module) BindTeams(t dockgithub.Teams) {
	if m.gh != nil {
		m.gh.Bind(nil, nil, t)
	}
	if m.jira != nil {
		m.jira.Bind(nil, nil, t)
	}
	if m.sl != nil {
		m.sl.Bind(nil, nil, t)
	}
	if m.notion != nil {
		m.notion.Bind(nil, nil, t)
	}
}

func (m *Module) Register(r httpx.Router) {
	m.http.Register(r)
	m.waHTTP.Register(r)
	if m.ghHTTP != nil {
		m.ghHTTP.Register(r)
	}
	if m.jiraHTTP != nil {
		m.jiraHTTP.Register(r)
	}
	if m.slHTTP != nil {
		m.slHTTP.Register(r)
	}
	if m.whHTTP != nil {
		m.whHTTP.Register(r)
	}
	if m.emHTTP != nil {
		m.emHTTP.Register(r)
	}
	if m.ddHTTP != nil {
		m.ddHTTP.Register(r)
	}
	if m.ntHTTP != nil {
		m.ntHTTP.Register(r)
	}
}

// RegisterPublic mounts the routes GitHub calls without a Seaport
// credential (App flows, webhooks; each checks its own proof).
func (m *Module) RegisterPublic(r httpx.Router) {
	if m.ghHTTP != nil {
		m.ghHTTP.RegisterPublic(r)
	}
	if m.jiraHTTP != nil {
		m.jiraHTTP.RegisterPublic(r)
	}
	if m.slHTTP != nil {
		m.slHTTP.RegisterPublic(r)
	}
	if m.whHTTP != nil {
		m.whHTTP.RegisterPublic(r)
	}
	if m.ddHTTP != nil {
		m.ddHTTP.RegisterPublic(r)
	}
	if m.ntHTTP != nil {
		m.ntHTTP.RegisterPublic(r)
	}
}

// GitHubToken serves POST /crew/github/token (mounted behind crew auth):
// App tokens for the agent's repos. Without GitHub docks (no secret key)
// it answers 404.
func (m *Module) GitHubToken() httpx.Handler {
	if m.ghHTTP == nil {
		return func(httpx.Ctx) error {
			return errx.NotFound("GitHub docks are off on this port (no secret key)")
		}
	}
	return m.ghHTTP.Token()
}

// Start runs dock ownership (serving other processes' requests, renewing
// leases, taking over the docks of stopped processes).
func (m *Module) Start(ctx context.Context) { m.Service.Start(ctx) }

// Close hands the docks over (other processes take them at once) and
// disconnects the gateways.
func (m *Module) Close() {
	m.Service.Stop()
	if m.wa != nil {
		m.wa.Close()
	}
	if m.email != nil {
		m.email.Close()
	}
}

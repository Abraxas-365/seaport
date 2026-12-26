package shipsvc

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/ship"
)

// Packages is hosting's PackageChat: a package request's question is an
// approval of kind ship.ApprovalPackages, and the agent is told how it
// ended with a system inbound ship.
type Packages struct{ s *Service }

// Packages returns the service as a hosting.PackageChat.
func (s *Service) Packages() Packages { return Packages{s: s} }

var _ hosting.PackageChat = Packages{}

func (p Packages) Check(ctx context.Context, org identity.OrganizationID, agent identity.AgentID, conversation identity.ConversationID) error {
	conv, err := p.s.convs.Find(ctx, org, conversation)
	if err != nil {
		return errx.Wrap(err, "find conversation", errx.TypeInternal)
	}
	return p.s.onDock(ctx, org, agent, conv.Dock)
}

func (p Packages) Ask(ctx context.Context, org identity.OrganizationID, r hosting.PackageRequest) error {
	if r.Approval == nil {
		return errx.Business("the package request is decided in Seaport only")
	}
	_, err := p.s.ask(ctx, org, r.Conversation, question{id: *r.Approval, agent: r.Agent, kind: ship.ApprovalPackages,
		text: packagesQuestion(r), options: []string{ship.PackagesInstall, ship.PackagesDeny}, expires: r.ExpiresAt})
	return err
}

// packagesQuestion is what people read (Spanish, like the approval card).
func packagesQuestion(r hosting.PackageRequest) string {
	names := make([]string, len(r.Packages))
	for i, name := range r.Packages {
		names[i] = "`" + name + "`"
	}
	return fmt.Sprintf("El agente *%s* pide que se instale %s en su máquina.\nPara qué: %s\nSi lo apruebas, se instalará y el agente se reiniciará cuando termine lo que está haciendo.",
		r.AgentName, strings.Join(names, ", "), r.Reason)
}

func (p Packages) Answer(ctx context.Context, org identity.OrganizationID, r hosting.PackageRequest, d hosting.PackageDecision) (hosting.PackageAnswer, bool, error) {
	if err := d.Validate(); err != nil {
		return hosting.PackageAnswer{}, false, err
	}
	mine := hosting.PackageAnswer{Answered: true, Install: d.Install, By: d.By}
	if r.Approval == nil {
		return mine, true, nil
	}
	option := ship.PackagesDeny
	if d.Install {
		option = ship.PackagesInstall
	}
	a, found, err := p.s.repo.AnswerApproval(ctx, org, *r.Approval, ship.Answer{Option: option, By: d.By}, p.s.now())
	if err != nil {
		return hosting.PackageAnswer{}, false, errx.Wrap(err, "answer package approval", errx.TypeInternal)
	}
	if found {
		p.s.events.Publish(org, ship.EventApproval, a)
		p.s.wake(ctx, org, a) // nothing to tell yet: recorded so the sweeper leaves it
		return mine, true, nil
	}
	cur, err := p.Question(ctx, org, *r.Approval)
	if errx.IsType(err, errx.TypeNotFound) { // the question never went out
		return mine, true, nil
	}
	if err == nil && !cur.Answered && p.s.now().Before(r.ExpiresAt) { // withdrawn: Seaport decides
		return mine, true, nil
	}
	return cur, false, err
}

func (p Packages) Question(ctx context.Context, org identity.OrganizationID, id identity.ApprovalID) (hosting.PackageAnswer, error) {
	a, err := p.s.repo.FindApproval(ctx, org, id)
	if err != nil {
		return hosting.PackageAnswer{}, errx.Wrap(err, "find package approval", errx.TypeInternal)
	}
	out := hosting.PackageAnswer{Pending: a.Status == ship.ApprovalPending && p.s.now().Before(a.ExpiresAt)}
	if a.Status == ship.ApprovalAnswered && a.Answer != nil {
		out.Answered, out.Install, out.By = true, *a.Answer == ship.PackagesInstall, a.AnsweredBy
		out.InChat = a.AnsweredShip != nil
	}
	return out, nil
}

func (p Packages) Withdraw(ctx context.Context, org identity.OrganizationID, id identity.ApprovalID) error {
	a, found, err := p.s.repo.CancelApproval(ctx, org, id)
	if err != nil {
		return errx.Wrap(err, "withdraw package approval", errx.TypeInternal)
	}
	if found {
		p.s.events.Publish(org, ship.EventApproval, a)
		p.s.wake(ctx, org, a) // nothing to tell: recorded so the sweeper leaves it
	}
	return nil
}

func (p Packages) Tell(ctx context.Context, org identity.OrganizationID, r hosting.PackageRequest, text string) error {
	conv, err := p.s.convs.Find(ctx, org, r.Conversation)
	if err != nil {
		return errx.Wrap(err, "find conversation", errx.TypeInternal)
	}
	if err := p.s.onDock(ctx, org, r.Agent, conv.Dock); err != nil {
		if errx.IsType(err, errx.TypeNotFound) {
			slog.Info("package request ended; its agent left the dock's team, not woken", "agent", r.AgentName, "request", r.ID)
			return nil
		}
		return err
	}
	st, _, err := p.s.Receive(ctx, org, ship.Inbound{
		Dock: conv.Dock, Channel: conv.Channel, ChatID: conv.ExternalID, ChatKind: conv.Kind, ChatTitle: conv.Title,
		ExternalID: "packages-" + r.ID.String() + "-" + strconv.Itoa(r.Attempt),
		SenderID:   ship.SystemPackages, SenderName: "Seaport",
		Text:   "@" + r.AgentName + " [packages] " + text,
		SentAt: p.s.now(), Addressed: true,
	})
	if err != nil {
		return err
	}
	if st.Status == ship.StatusHeld {
		slog.Info("package request wake held", "agent", r.AgentName, "request", r.ID, "reason", st.HoldReason)
	}
	return nil
}

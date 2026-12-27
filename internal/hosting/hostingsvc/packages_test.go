package hostingsvc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/event"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/identity"
)

type modeAgents struct {
	agent.Queries
	mode string
}

func (a modeAgents) Profile(context.Context, identity.OrganizationID, identity.AgentID, int) (agent.Profile, error) {
	return agent.Profile{PackageRequests: a.mode}, nil
}

// answeredChat is a question the chat answered before it was withdrawn.
type answeredChat struct {
	hosting.PackageChat
	answer    hosting.PackageAnswer
	withdrawn bool
}

func (c *answeredChat) Withdraw(context.Context, identity.OrganizationID, identity.ApprovalID) error {
	c.withdrawn = true
	return nil
}

func (c *answeredChat) Question(context.Context, identity.OrganizationID, identity.ApprovalID) (hosting.PackageAnswer, error) {
	return c.answer, nil
}

type packageRow struct {
	hosting.Repository
	row hosting.PackageRequest
}

func (p *packageRow) UnlinkPackageApproval(context.Context, identity.OrganizationID, identity.PackageRequestID) (hosting.PackageRequest, error) {
	p.row.Approval = nil
	return p.row, nil
}

func (p *packageRow) MovePackageRequest(_ context.Context, _ identity.OrganizationID, m hosting.PackageMove) (hosting.PackageRequest, bool, error) {
	if m.From != p.row.State {
		return hosting.PackageRequest{}, false, nil
	}
	p.row.State, p.row.DecidedBy, p.row.DecidedInChat, p.row.Automatic = m.To, m.By, m.InChat, m.Automatic
	return p.row, true, nil
}

// The chat answered and, before the supervisor took it, the config stopped
// letting the chat decide: a "no" is never installed over.
func TestChatAnswerWhenTheModeChanges(t *testing.T) {
	for name, c := range map[string]struct {
		mode      string
		install   bool
		state     hosting.PackageState
		automatic bool
	}{
		"auto, denied":       {agent.PackagesAuto, false, hosting.PackagesDenied, false},
		"auto, approved":     {agent.PackagesAuto, true, hosting.PackagesBuilding, true},
		"platform, denied":   {agent.PackagesPlatform, false, hosting.PackagesPending, false},
		"platform, approved": {agent.PackagesPlatform, true, hosting.PackagesPending, false},
		"off, approved":      {"", true, hosting.PackagesPending, false},
	} {
		t.Run(name, func(t *testing.T) {
			question := identity.NewApprovalID()
			now := time.Now()
			repo := &packageRow{row: hosting.PackageRequest{ID: identity.NewPackageRequestID(), State: hosting.PackagesPending,
				Approval: &question, ExpiresAt: now.Add(time.Hour)}}
			chat := &answeredChat{answer: hosting.PackageAnswer{Answered: true, Install: c.install, By: "Ana", InChat: true}}
			s := &Service{repo: repo, agents: modeAgents{mode: c.mode}, events: event.Nop{}, packages: &packagesCfg{chat: chat}}
			if _, _, err := s.pendingPackages(context.Background(), repo.row, now); err != nil {
				t.Fatal(err)
			}
			if !chat.withdrawn || repo.row.State != c.state || repo.row.Automatic != c.automatic {
				t.Fatalf("withdrawn %v, request %+v", chat.withdrawn, repo.row)
			}
			if c.state == hosting.PackagesDenied && repo.row.DecidedBy != "Ana" {
				t.Fatalf("denied by %q", repo.row.DecidedBy)
			}
		})
	}
}

func TestFailedOutcomeSaysWhetherItWasApproved(t *testing.T) {
	r := hosting.PackageRequest{State: hosting.PackagesFailed, Packages: []string{"ffmpeg"}, Detail: "x"}
	if got := packagesOutcome(r); !strings.HasPrefix(got, "approved, but they could not be installed: ffmpeg. ") {
		t.Fatal(got)
	}
	r.Automatic = true
	if got := packagesOutcome(r); !strings.HasPrefix(got, "could not be installed: ffmpeg. ") {
		t.Fatal(got)
	}
}

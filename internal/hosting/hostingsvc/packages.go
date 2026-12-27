package hostingsvc

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/text"
)

// Package requests: a hosted agent (no root) asks for Debian packages and a
// person decides, or its config approves them all. The row holds the state;
// the supervisor moves it on, one conditional step at a time, so a port that
// stops at any point leaves something the next round (here or in another
// process) goes on from.

// packagesCfg is what package requests need besides hosting (BindPackages).
type packagesCfg struct {
	chat    hosting.PackageChat
	configs configs
}

// configs saves the config with the packages (the agent service).
type configs interface {
	SaveProfile(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input agent.SaveProfile) (agent.Profile, error)
}

// BindPackages wires package requests: chat asks and tells people and
// agents (the ship service), configs saves the agent's config.
func (s *Service) BindPackages(chat hosting.PackageChat, configs configs) {
	s.packages.chat, s.packages.configs = chat, configs
}

func (s *Service) RequestPackages(ctx context.Context, org identity.OrganizationID, input hosting.RequestPackages) (hosting.PackageRequest, error) {
	if err := input.Validate(); err != nil {
		return hosting.PackageRequest{}, err
	}
	if s.runtime() == nil || s.packages.chat == nil {
		return hosting.PackageRequest{}, errx.Business("hosted agents are off on this port (SEAPORT_RUNTIME=off)")
	}
	p, err := s.agents.Profile(ctx, org, input.Agent, 0)
	if err != nil {
		return hosting.PackageRequest{}, err
	}
	if p.PackageRequests == "" {
		return hosting.PackageRequest{}, errx.Business("the agent's config doesn't let it ask for packages (package_requests)")
	}
	if _, err := s.repo.Hosted(ctx, org, input.Agent); err != nil {
		return hosting.PackageRequest{}, err
	}
	want, _ := hosting.AddPackages(nil, input.Packages) // trimmed, one of each
	if _, changed, err := withPackages(p, want); err != nil {
		return hosting.PackageRequest{}, err
	} else if !changed {
		return hosting.PackageRequest{}, errx.Business("the agent's machine already has them: if a command is missing, the slot hasn't restarted on the new machine yet, or the package names it differently")
	}
	if err := s.packages.chat.Check(ctx, org, input.Agent, input.Conversation); err != nil {
		return hosting.PackageRequest{}, err
	}
	req := hosting.PackageRequest{ID: identity.NewPackageRequestID(), Agent: input.Agent, Conversation: input.Conversation,
		Packages: want, Reason: text.Clean(input.Reason), ExpiresAt: time.Now().Add(hosting.PackageRequestTTL),
		Automatic: p.PackageRequests == agent.PackagesAuto}
	if p.PackageRequests == agent.PackagesConversation {
		id := identity.NewApprovalID()
		req.Approval = &id
	}
	r, err := s.repo.CreatePackageRequest(ctx, org, req)
	if errx.IsType(err, errx.TypeConflict) {
		return hosting.PackageRequest{}, errx.Business("an earlier package request of this agent is still open: wait for its answer")
	}
	if err != nil {
		return hosting.PackageRequest{}, errx.Wrap(err, "store package request", errx.TypeInternal)
	}
	if r.Approval != nil {
		if err := s.packages.chat.Ask(ctx, org, r); err != nil {
			slog.Info("package request not asked in the chat: it is decided in Seaport", "agent", r.AgentName, "request", r.ID, "err", err)
			if out, err := s.repo.UnlinkPackageApproval(context.WithoutCancel(ctx), org, r.ID); err != nil {
				slog.Warn("unlink package approval", "request", r.ID, "err", err)
				r.Approval = nil
			} else {
				r = out
			}
		}
	}
	s.events.Publish(org, hosting.EventPackages, r)
	if r.Automatic {
		slog.Info("package request", "agent", r.AgentName, "request", r.ID, "state", r.State, "packages", r.Packages, "automatic", true)
		s.Wake(org, r.Agent)
	}
	return r, nil
}

func (s *Service) DecidePackages(ctx context.Context, org identity.OrganizationID, id identity.PackageRequestID, decision hosting.PackageDecision) (hosting.PackageRequest, error) {
	if id.IsZero() {
		return hosting.PackageRequest{}, errx.InvalidField("package_request_id", "package_request_id is required")
	}
	if err := decision.Validate(); err != nil {
		return hosting.PackageRequest{}, err
	}
	decision.By = text.Clean(decision.By)
	r, err := s.repo.PackageRequest(ctx, org, id)
	if err != nil {
		return hosting.PackageRequest{}, err
	}
	if r, err = s.chatStillDecides(ctx, r); err != nil {
		return hosting.PackageRequest{}, err
	}
	switch {
	case r.State != hosting.PackagesPending:
		return hosting.PackageRequest{}, decided(r)
	case !time.Now().Before(r.ExpiresAt):
		return hosting.PackageRequest{}, errx.Business("the package request expired")
	}
	answer := hosting.PackageAnswer{Answered: true, Install: decision.Install, By: decision.By}
	mine := true
	if r.Approval != nil && s.packages.chat != nil {
		// The question's row says who was first: the chat or this.
		if answer, mine, err = s.packages.chat.Answer(ctx, org, r, decision); err != nil {
			return hosting.PackageRequest{}, err
		}
		if !answer.Answered {
			return hosting.PackageRequest{}, errx.Business("the package request expired")
		}
	}
	out, moved, err := s.settle(context.WithoutCancel(ctx), r, answer)
	if err != nil {
		return hosting.PackageRequest{}, err
	}
	s.Wake(org, r.Agent)
	if !moved || !mine {
		if cur, err := s.repo.PackageRequest(ctx, org, id); err == nil {
			// This answer won, but the supervisor or another caller recorded
			// it first: it is the one that counted.
			if mine && cur.DecidedBy == decision.By && cur.State != hosting.PackagesExpired &&
				(cur.State != hosting.PackagesDenied) == decision.Install {
				return cur, nil
			}
			return hosting.PackageRequest{}, decided(cur)
		}
		return hosting.PackageRequest{}, errx.Business("the package request was already decided")
	}
	return out, nil
}

// decided says a request can't be answered any more, and by whom it was.
func decided(r hosting.PackageRequest) error {
	if r.State == hosting.PackagesExpired {
		return errx.Business("the package request expired")
	}
	if r.DecidedBy != "" {
		return errx.Business("the package request was already decided by " + r.DecidedBy)
	}
	return errx.Business("the package request was already decided")
}

func (s *Service) RetryPackages(ctx context.Context, org identity.OrganizationID, id identity.PackageRequestID, input hosting.RetryPackages) (hosting.PackageRequest, error) {
	if id.IsZero() {
		return hosting.PackageRequest{}, errx.InvalidField("package_request_id", "package_request_id is required")
	}
	if err := input.Validate(); err != nil {
		return hosting.PackageRequest{}, err
	}
	r, err := s.repo.PackageRequest(ctx, org, id)
	if err != nil {
		return hosting.PackageRequest{}, err
	}
	if r.State != hosting.PackagesFailed {
		return hosting.PackageRequest{}, errx.Business("only a failed package request can be retried")
	}
	out, moved, err := s.move(ctx, r, hosting.PackageMove{To: hosting.PackagesBuilding, By: text.Clean(input.By)})
	if errx.IsType(err, errx.TypeConflict) {
		return hosting.PackageRequest{}, errx.Business("the agent has a newer package request open: decide it first")
	}
	if err != nil {
		return hosting.PackageRequest{}, err
	}
	if !moved {
		return hosting.PackageRequest{}, errx.Business("only a failed package request can be retried")
	}
	s.Wake(org, r.Agent)
	return out, nil
}

func (s *Service) PackageRequest(ctx context.Context, org identity.OrganizationID, id identity.PackageRequestID) (hosting.PackageRequest, error) {
	if id.IsZero() {
		return hosting.PackageRequest{}, errx.InvalidField("package_request_id", "package_request_id is required")
	}
	return s.repo.PackageRequest(ctx, org, id)
}

func (s *Service) PackageRequests(ctx context.Context, org identity.OrganizationID, filter hosting.PackageFilter) ([]hosting.PackageRequest, error) {
	if err := filter.Validate(); err != nil {
		return nil, err
	}
	return s.repo.PackageRequests(ctx, org, filter)
}

// move applies m from where r stands and publishes the request; moved is
// false when someone moved it first.
func (s *Service) move(ctx context.Context, r hosting.PackageRequest, m hosting.PackageMove) (hosting.PackageRequest, bool, error) {
	m.ID, m.From, m.Attempt = r.ID, r.State, r.Attempt
	out, moved, err := s.repo.MovePackageRequest(ctx, r.Organization, m)
	if err != nil {
		return hosting.PackageRequest{}, false, errx.Wrap(err, "move package request", errx.TypeInternal)
	}
	if moved {
		slog.Info("package request", "agent", out.AgentName, "request", out.ID, "state", out.State, "packages", out.Packages, "detail", out.Detail)
		s.events.Publish(r.Organization, hosting.EventPackages, out)
	}
	return out, moved, nil
}

// settle records a person's answer.
func (s *Service) settle(ctx context.Context, r hosting.PackageRequest, a hosting.PackageAnswer) (hosting.PackageRequest, bool, error) {
	to := hosting.PackagesDenied
	if a.Install {
		to = hosting.PackagesBuilding
	}
	return s.move(ctx, r, hosting.PackageMove{To: to, By: a.By, InChat: a.InChat})
}

// movePackages is the supervisor's turn on the package requests: each goes
// as far as it can now. Errors are logged; the next round tries again.
func (s *Service) movePackages(ctx context.Context, now time.Time) {
	if s.packages.chat == nil {
		return
	}
	open, err := s.repo.UnfinishedPackageRequests(ctx, now.Add(-hosting.PackageWakeWindow))
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("package requests: list", "err", err)
		}
		return
	}
	for _, r := range open {
		if err := s.movePackage(ctx, r, now); err != nil && ctx.Err() == nil {
			slog.Warn("package request (tried again next round)", "agent", r.AgentName, "request", r.ID, "state", r.State, "err", err)
		}
	}
}

// movePackage takes one request through every step it can do now.
func (s *Service) movePackage(ctx context.Context, r hosting.PackageRequest, now time.Time) error {
	for {
		step := s.tellPackages
		switch r.State {
		case hosting.PackagesPending:
			step = func(ctx context.Context, r hosting.PackageRequest) (hosting.PackageRequest, bool, error) {
				return s.pendingPackages(ctx, r, now)
			}
		case hosting.PackagesBuilding:
			step = s.buildPackages
		case hosting.PackagesRestarting:
			step = s.restartPackages
		}
		next, moved, err := step(ctx, r)
		if err != nil || !moved {
			return err
		}
		r = next
	}
}

// chatStillDecides withdraws a pending request's question once the agent's
// config no longer lets the chat decide: an answer given there, even one not
// taken yet, doesn't count and the request waits for one in Seaport. When
// nobody has to approve any more, a "no" already given still denies it:
// installing it anyway would go over what a person said.
func (s *Service) chatStillDecides(ctx context.Context, r hosting.PackageRequest) (hosting.PackageRequest, error) {
	if r.State != hosting.PackagesPending || r.Approval == nil || s.packages.chat == nil {
		return r, nil
	}
	p, err := s.agents.Profile(ctx, r.Organization, r.Agent, 0)
	if err != nil || p.PackageRequests == agent.PackagesConversation {
		return r, err
	}
	if err := s.packages.chat.Withdraw(ctx, r.Organization, *r.Approval); err != nil {
		return r, err
	}
	if p.PackageRequests == agent.PackagesAuto { // read once withdrawn: the answer is final
		a, err := s.packages.chat.Question(ctx, r.Organization, *r.Approval)
		if err != nil && !errx.IsType(err, errx.TypeNotFound) {
			return r, err
		}
		if err == nil && a.Answered && !a.Install {
			out, moved, err := s.settle(ctx, r, a)
			if err != nil || !moved {
				return r, err
			}
			return out, nil
		}
	}
	out, err := s.repo.UnlinkPackageApproval(ctx, r.Organization, r.ID)
	if err != nil {
		return r, err
	}
	s.events.Publish(r.Organization, hosting.EventPackages, out)
	return out, nil
}

// pendingPackages takes the chat's answer, expires the request, or approves
// it when the agent's config was changed meanwhile to need nobody.
func (s *Service) pendingPackages(ctx context.Context, r hosting.PackageRequest, now time.Time) (hosting.PackageRequest, bool, error) {
	r, err := s.chatStillDecides(ctx, r)
	if err != nil || r.State != hosting.PackagesPending { // decided meanwhile
		return r, false, err
	}
	if r.Approval != nil {
		a, err := s.packages.chat.Question(ctx, r.Organization, *r.Approval)
		switch {
		case errx.IsType(err, errx.TypeNotFound): // never asked: decided in Seaport
		case err != nil:
			return r, false, err
		case a.Answered:
			return s.settle(ctx, r, a)
		}
	}
	if !now.Before(r.ExpiresAt) {
		return s.move(ctx, r, hosting.PackageMove{To: hosting.PackagesExpired})
	}
	p, err := s.agents.Profile(ctx, r.Organization, r.Agent, 0)
	if err != nil || p.PackageRequests != agent.PackagesAuto {
		return r, false, err
	}
	return s.move(ctx, r, hosting.PackageMove{To: hosting.PackagesBuilding, Automatic: true})
}

// buildPackages builds the image of the agent's current config with the
// packages added, and saves that config once the image is there. A config
// saved meanwhile is read again each time, so both changes stay and the
// image is the one of what is saved.
func (s *Service) buildPackages(ctx context.Context, r hosting.PackageRequest) (hosting.PackageRequest, bool, error) {
	p, err := s.agents.Profile(ctx, r.Organization, r.Agent, 0)
	if err != nil {
		return r, false, err
	}
	spec, changed, err := withPackages(p, r.Packages)
	if err != nil {
		return s.failPackages(ctx, r, hosting.PackageMove{Detail: message(err)})
	}
	if !changed { // saved already (by this, before a restart, or by a person)
		return s.move(ctx, r, hosting.PackageMove{To: hosting.PackagesRestarting, ConfigVersion: p.Version})
	}
	// The config is what approved it: turned off before the packages are
	// saved (savePackages saves on this same version), they aren't.
	if r.Automatic && p.PackageRequests != agent.PackagesAuto {
		return s.failPackages(ctx, r, hosting.PackageMove{Detail: "the agent's config no longer installs packages without approval"})
	}
	req, err := s.buildRequest(r.Organization, hosting.Normalize(spec))
	if err != nil {
		return s.failPackages(ctx, r, hosting.PackageMove{Detail: message(err)})
	}
	b, err := s.repo.Build(ctx, r.Organization, req.Digest())
	switch {
	case err != nil && !errx.IsType(err, errx.TypeNotFound):
		return r, false, err
	case err == nil && b.State == hosting.BuildReady:
		return s.savePackages(ctx, r, p, spec)
	case err == nil && b.State == hosting.BuildFailed && b.Detail != hosting.BuildInterrupted &&
		b.FinishedAt != nil && r.AttemptedAt != nil && b.FinishedAt.After(*r.AttemptedAt):
		return s.failPackages(ctx, r, hosting.PackageMove{Detail: b.Detail, UnknownPackage: hosting.UnknownPackage(b.Log), Log: logEnd(b.Log)})
	case err == nil && b.State == hosting.BuildBuilding && time.Since(b.UpdatedAt) < hosting.BuildStale:
		// Under way, here or in another process. Not claimed: it could fail
		// right now, and the claim would start it over and lose why.
		return r, false, nil
	}
	if s.builds.ctx.Err() != nil { // closing: start nothing new
		return r, false, nil
	}
	b, claimed, err := s.repo.ClaimBuild(ctx, r.Organization, req.Digest(), r.Agent, req.Base, false)
	if err != nil || !claimed { // building already, here or in another process
		return r, false, err
	}
	s.events.Publish(r.Organization, hosting.EventAgentBuild, withoutLog(b))
	s.background(func(context.Context) {
		s.runBuild(req)
		s.Wake(r.Organization, r.Agent)
	})
	return r, false, nil
}

// savePackages saves the config with the packages, whose image is built.
func (s *Service) savePackages(ctx context.Context, r hosting.PackageRequest, p agent.Profile, spec hosting.Spec) (hosting.PackageRequest, bool, error) {
	machine, err := json.Marshal(spec.Machine)
	if err != nil {
		return r, false, errx.Wrap(err, "encode machine", errx.TypeInternal)
	}
	by := clip(r.DecidedBy, text.MaxName/2) + " (lo pidió " + clip(r.AgentName, text.MaxName/3) + ")"
	if r.Automatic {
		by = clip(r.AgentName, text.MaxName/2) + " (instalación automática)"
	}
	input := p.Edit(by)
	input.Machine = machine
	saved, err := s.packages.configs.SaveProfile(ctx, r.Organization, r.Agent, input)
	switch {
	case errx.IsType(err, errx.TypeConflict): // saved by someone meanwhile: next round, on theirs
		return r, false, nil
	case errx.IsType(err, errx.TypeValidation), errx.IsType(err, errx.TypeBusiness):
		return s.failPackages(ctx, r, hosting.PackageMove{Detail: message(err)})
	case err != nil:
		return r, false, err
	}
	return s.move(ctx, r, hosting.PackageMove{To: hosting.PackagesRestarting, ConfigVersion: saved.Version})
}

func (s *Service) failPackages(ctx context.Context, r hosting.PackageRequest, m hosting.PackageMove) (hosting.PackageRequest, bool, error) {
	m.To = hosting.PackagesFailed
	return s.move(ctx, r, m)
}

// restartPackages waits until no slot runs the machine without the
// packages. The agent is told only then: a message sent earlier would be
// taken by the old slot, and one waiting keeps that slot from being idle.
func (s *Service) restartPackages(ctx context.Context, r hosting.PackageRequest) (hosting.PackageRequest, bool, error) {
	p, err := s.agents.Profile(ctx, r.Organization, r.Agent, 0)
	if err != nil {
		return r, false, err
	}
	if _, changed, err := withPackages(p, r.Packages); err != nil || changed {
		return s.failPackages(ctx, r, hosting.PackageMove{Detail: "the agent's config was changed meanwhile and no longer has the packages"})
	}
	h, err := s.repo.Hosted(ctx, r.Organization, r.Agent)
	if err != nil {
		return r, false, err
	}
	for _, slot := range h.Slots {
		if slot.Outdated || slot.State == hosting.SlotStarting || slot.State == hosting.SlotStopping {
			return r, false, nil
		}
	}
	return s.move(ctx, r, hosting.PackageMove{To: hosting.PackagesDone})
}

// tellPackages wakes the agent with how its request ended.
func (s *Service) tellPackages(ctx context.Context, r hosting.PackageRequest) (hosting.PackageRequest, bool, error) {
	if err := s.packages.chat.Tell(ctx, r.Organization, r, packagesOutcome(r)); err != nil {
		return r, false, err
	}
	return r, false, s.repo.PackageRequestTold(ctx, r.Organization, r.ID, r.Attempt)
}

// packagesOutcome is what the agent reads. The web says it to people in
// Spanish by matching these sentences (web/src/lib/package-notice.ts).
func packagesOutcome(r hosting.PackageRequest) string {
	names := strings.Join(r.Packages, ", ")
	switch r.State {
	case hosting.PackagesDone:
		return "installed: " + names + ". You were restarted on the new machine (running processes and /tmp are gone). Check they work and go on with what you were doing."
	case hosting.PackagesDenied:
		return "denied by " + r.DecidedBy + ": " + names + ". Go on without them; don't ask for them again unless a person tells you to."
	case hosting.PackagesExpired:
		return "nobody decided in time: " + names + ". Go on without them, or ask again if you still need them."
	}
	var b strings.Builder
	if !r.Automatic {
		b.WriteString("approved, but they ")
	}
	b.WriteString("could not be installed: " + names + ". ")
	if r.UnknownPackage != "" {
		b.WriteString("Debian has no package " + strconv.Quote(r.UnknownPackage) + ": look for the right name before asking again.")
		return b.String()
	}
	b.WriteString("Why: " + r.Detail + ".")
	if r.Log != "" {
		b.WriteString(" End of the build's output:\n" + r.Log)
	}
	return b.String()
}

// withPackages is the config's spec with the packages added (changed: it
// didn't have them all).
func withPackages(p agent.Profile, want []string) (hosting.Spec, bool, error) {
	spec, err := hosting.SpecOf(p.Harness, p.Machine)
	if err != nil {
		return hosting.Spec{}, false, err
	}
	packages, changed := hosting.AddPackages(spec.Packages, want)
	if len(packages) > hosting.MaxPackages {
		return hosting.Spec{}, false, errx.Business(fmt.Sprintf("a machine can have at most %d packages", hosting.MaxPackages))
	}
	spec.Packages = slices.Clip(packages)
	return spec, changed, nil
}

// message is an error as people read it.
func message(err error) string {
	return buildFailure(context.Background(), err)
}

// logEnd is the last lines of a build's log, within MaxPackageLog bytes.
func logEnd(log string) string {
	log = strings.TrimSpace(log)
	if len(log) <= hosting.MaxPackageLog {
		return log
	}
	log = log[len(log)-hosting.MaxPackageLog:]
	if i := strings.IndexByte(log, '\n'); i >= 0 {
		log = log[i+1:]
	}
	return strings.ToValidUTF8(log, "")
}

func clip(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

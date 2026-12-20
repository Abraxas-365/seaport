package agentsvc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log/slog"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
)

// Takeover links (agent/link.go): the token and the session secret are 32
// random bytes, base64url; only their sha256 is stored.

// SetLinkTTL sets how long a takeover link waits to be opened
// (SEAPORT_TAKEOVER_LINK_TTL; zero keeps agent.LinkTTL), within
// agent.MinLinkTTL and agent.MaxLinkTTL.
func (s *Service) SetLinkTTL(ttl time.Duration) {
	if ttl >= agent.MinLinkTTL && ttl <= agent.MaxLinkTTL {
		s.linkTTL = ttl
	}
}

func newSecret() string {
	var b [32]byte
	_, _ = rand.Read(b[:]) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func hashSecret(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// openedTimeout bounds telling the conversation a link was opened.
const openedTimeout = 2 * time.Minute

// offerLink stores a new link for the host's takeover and returns it (the
// zero Link when the profile has none or it can't be stored: the notice
// then goes without it).
func (s *Service) offerLink(ctx context.Context, a agent.Agent, t agent.Takeover, p agent.Profile) agent.Link {
	if p.BrowserLink == "" {
		return agent.Link{}
	}
	link := agent.Link{Token: newSecret(), Expires: s.now().Add(s.linkTTL), Groups: p.BrowserLink == agent.LinkAlways}
	if err := s.repo.SaveLink(ctx, a.Organization, a.ID, t.Host, hashSecret(link.Token), link.Expires); err != nil {
		// Conflict: a notice racing this one carries the host's link (or
		// it was opened); this notice points at the web app instead.
		if !errx.IsType(err, errx.TypeConflict) {
			slog.Warn("save takeover link", "agent", a.Name, "host", t.Host, "err", err)
		}
		return agent.Link{}
	}
	return link
}

func (s *Service) OpenTakeoverLink(ctx context.Context, token string) (agent.LinkSession, error) {
	if err := agent.ValidLinkSecret("token", token); err != nil {
		return agent.LinkSession{}, err
	}
	secret := newSecret()
	now := s.now()
	rec, err := s.repo.OpenLink(ctx, hashSecret(token), hashSecret(secret), now)
	if err != nil {
		return agent.LinkSession{}, errx.Wrap(err, "open takeover link", errx.TypeInternal)
	}
	access, a, t, err := s.access(ctx, rec)
	if err != nil {
		return agent.LinkSession{}, err
	}
	s.events.Publish(rec.Organization, agent.EventTakeover, t.Event(a.ID, agent.TakeoverStateOpened, ""))
	if s.assistant != nil && t.NotifiedIn != nil {
		// Told in the background: a slow channel doesn't hold the page of
		// the person who opened it (nor fails with its deadline).
		go func(org identity.OrganizationID, in identity.ConversationID) {
			octx, cancel := context.WithTimeout(context.WithoutCancel(ctx), openedTimeout)
			defer cancel()
			if err := s.assistant.Opened(octx, org, a, t, in); err != nil {
				slog.Warn("tell the takeover link was opened", "agent", a.Name, "host", t.Host, "err", err)
			}
		}(rec.Organization, *t.NotifiedIn)
	}
	return agent.LinkSession{Secret: secret, Access: access}, nil
}

func (s *Service) TakeoverSession(ctx context.Context, secret string) (agent.TakeoverAccess, error) {
	if err := agent.ValidLinkSecret("session", secret); err != nil {
		return agent.TakeoverAccess{}, errx.Unauthorized("no takeover session")
	}
	rec, err := s.repo.LinkBySession(ctx, hashSecret(secret), s.now().Add(-agent.LinkSessionTTL))
	if err != nil {
		return agent.TakeoverAccess{}, errx.Wrap(err, "find takeover session", errx.TypeInternal)
	}
	access, _, _, err := s.access(ctx, rec)
	return access, err
}

// access is what an opened link reaches: its agent's takeover at the host,
// while it is open (the row goes with it; this re-reads the agent).
func (s *Service) access(ctx context.Context, rec agent.LinkRecord) (agent.TakeoverAccess, agent.Agent, agent.Takeover, error) {
	a, err := s.repo.Find(ctx, rec.Organization, rec.Agent)
	if err != nil {
		if errx.IsType(err, errx.TypeNotFound) {
			return agent.TakeoverAccess{}, a, agent.Takeover{}, errx.NotFound("the takeover ended")
		}
		return agent.TakeoverAccess{}, a, agent.Takeover{}, errx.Wrap(err, "find agent", errx.TypeInternal)
	}
	t, ok := a.Takeovers.Find(rec.Host)
	if !ok {
		return agent.TakeoverAccess{}, a, t, errx.NotFound("the takeover ended")
	}
	expires := t.At.Add(agent.TakeoverTTL)
	if rec.OpenedAt != nil {
		if end := rec.OpenedAt.Add(agent.LinkSessionTTL); end.Before(expires) {
			expires = end
		}
	}
	// Past its time the session ends, sweeper or not.
	if !s.now().Before(expires) {
		return agent.TakeoverAccess{}, a, t, errx.NotFound("the takeover ended")
	}
	return agent.TakeoverAccess{Organization: rec.Organization, Agent: a.ID, AgentName: a.Name, Takeover: t, Expires: expires}, a, t, nil
}

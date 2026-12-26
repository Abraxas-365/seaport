package hostinghttp

import (
	"encoding/json"
	"net/http"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/httpx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// registerPackages mounts the package requests. Approving one changes the
// agent's config, so deciding is agents:write's, not ships:write's.
func (h *Handler) registerPackages(r httpx.Router) {
	r.Get("/api/v1/package-requests", httpx.RequireFunc(permission.AgentsRead, h.packageRequests))
	r.Get("/api/v1/package-requests/:id", httpx.RequireFunc(permission.AgentsRead, h.packageRequest))
	r.Post("/api/v1/package-requests/:id/answer", httpx.RequireFunc(permission.AgentsWrite, h.answerPackages))
	r.Post("/api/v1/package-requests/:id/retry", httpx.RequireFunc(permission.AgentsWrite, h.retryPackages))
}

// packageRequests is ?agent_id=&conversation_id=&open=true, newest first.
func (h *Handler) packageRequests(c fiber.Ctx) error {
	org, err := httpx.Organization(c)
	if err != nil {
		return err
	}
	var f hosting.PackageFilter
	if raw := c.Query("agent_id"); raw != "" {
		id, err := identity.ParseAgentID(raw)
		if err != nil {
			return err
		}
		f.Agent = &id
	}
	if raw := c.Query("conversation_id"); raw != "" {
		id, err := identity.ParseConversationID(raw)
		if err != nil {
			return err
		}
		f.Conversation = &id
	}
	open, err := httpx.BoolQuery(c, "open")
	if err != nil {
		return err
	}
	f.Open = open != nil && *open
	out, err := h.queries.PackageRequests(c.Context(), org, f)
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) packageRequest(c fiber.Ctx) error {
	p, id, err := packageCaller(c)
	if err != nil {
		return err
	}
	out, err := h.queries.PackageRequest(c.Context(), p.Organization, id)
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, out)
}

type packageAnswer struct {
	// Install has no default: an empty body decides nothing.
	Install *bool `json:"install"`
}

func (h *Handler) answerPackages(c fiber.Ctx) error {
	p, id, err := packageCaller(c)
	if err != nil {
		return err
	}
	var in packageAnswer
	if err := json.Unmarshal(c.Body(), &in); err != nil {
		return errx.Validation("invalid JSON body")
	}
	if in.Install == nil {
		return errx.InvalidField("install", "install must be true or false")
	}
	out, err := h.commands.DecidePackages(c.Context(), p.Organization, id, hosting.PackageDecision{Install: *in.Install, By: by(p)})
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, out)
}

func (h *Handler) retryPackages(c fiber.Ctx) error {
	p, id, err := packageCaller(c)
	if err != nil {
		return err
	}
	out, err := h.commands.RetryPackages(c.Context(), p.Organization, id, hosting.RetryPackages{By: by(p)})
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, out)
}

func packageCaller(c fiber.Ctx) (httpx.Principal, identity.PackageRequestID, error) {
	p, err := httpx.Caller(c)
	if err != nil {
		return p, identity.PackageRequestID{}, err
	}
	id, err := identity.ParsePackageRequestID(httpx.Param(c, "id"))
	return p, id, err
}

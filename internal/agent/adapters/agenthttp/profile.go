package agenthttp

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gofiber/fiber/v3"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/httpx"
	"github.com/Abraxas-365/seaport/internal/identity"
)

func (h *Handler) profile(c fiber.Ctx) error {
	org, err := httpx.Organization(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseAgentID(httpx.Param(c, "id"))
	if err != nil {
		return err
	}
	version := 0
	if v := httpx.Param(c, "version"); v != "" {
		if version, err = strconv.Atoi(v); err != nil || version <= 0 {
			return errx.InvalidField("version", "version must be a positive number")
		}
	}
	p, err := h.queries.Profile(c.Context(), org, id, version)
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, p)
}

type profileRequest struct {
	// Base is the version the edit started from (the current one).
	Base         int               `json:"base"`
	Instructions string            `json:"instructions"`
	Skills       []agent.Skill     `json:"skills"`
	MCPServers   []agent.MCPServer `json:"mcp_servers"`
	Approve      string            `json:"approve"`
	Model        string            `json:"model"`
	Effort       string            `json:"effort"`
	Browser      bool              `json:"browser"`
	// BrowserAssist: "", "conversation" or a destination name.
	BrowserAssist string `json:"browser_assist"`
	// BrowserLink: "", "direct" or "always" (a one-time link in the notice).
	BrowserLink string `json:"browser_link"`
	// BrowserDetect: the connector asks takeovers itself; BrowserIgnoreHosts
	// are the sites it leaves alone.
	BrowserDetect      bool     `json:"browser_detect"`
	BrowserIgnoreHosts []string `json:"browser_ignore_hosts"`
	// Alarms: the agent may set alarms for itself.
	Alarms bool `json:"alarms"`
	// PackageRequests: "", "platform", "conversation" or "auto" (who may
	// approve the packages a hosted agent asks for; auto: nobody has to).
	PackageRequests string `json:"package_requests"`
	// Harness: rness | claude-code ("" = not set).
	Harness string `json:"harness"`
	// Machine is how the agent runs when hosted (hosting.Machine; null =
	// none). The answer carries it normalized.
	Machine json.RawMessage `json:"machine"`
}

func (h *Handler) saveProfile(c fiber.Ctx) error {
	p, err := httpx.Caller(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseAgentID(httpx.Param(c, "id"))
	if err != nil {
		return err
	}
	var req profileRequest
	if err := httpx.DecodeJSON(c, &req); err != nil {
		return err
	}
	by := p.Name
	if by == "" {
		by = p.Subject
	}
	out, err := h.commands.SaveProfile(c.Context(), p.Organization, id, agent.SaveProfile{Base: req.Base,
		Instructions: req.Instructions, Skills: req.Skills, MCPServers: req.MCPServers, Approve: req.Approve,
		Model: req.Model, Effort: req.Effort, Browser: req.Browser, BrowserAssist: req.BrowserAssist, BrowserLink: req.BrowserLink,
		BrowserDetect: req.BrowserDetect, BrowserIgnoreHosts: req.BrowserIgnoreHosts, Alarms: req.Alarms, PackageRequests: req.PackageRequests, Harness: req.Harness, Machine: req.Machine, CreatedBy: by})
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, out)
}

func (h *Handler) versions(c fiber.Ctx) error {
	org, err := httpx.Organization(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseAgentID(httpx.Param(c, "id"))
	if err != nil {
		return err
	}
	out, err := h.queries.Versions(c.Context(), org, id)
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, map[string]any{"versions": out})
}

func (h *Handler) secrets(c fiber.Ctx) error {
	org, err := httpx.Organization(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseAgentID(httpx.Param(c, "id"))
	if err != nil {
		return err
	}
	out, err := h.queries.Secrets(c.Context(), org, id)
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, map[string]any{"secrets": out})
}

type secretRequest struct {
	Value string `json:"value"`
	Env   bool   `json:"env"`
}

// setSecret answers with the secret's name and flags, never its value.
func (h *Handler) setSecret(c fiber.Ctx) error {
	org, err := httpx.Organization(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseAgentID(httpx.Param(c, "id"))
	if err != nil {
		return err
	}
	var req secretRequest
	if err := httpx.DecodeJSON(c, &req); err != nil {
		return err
	}
	out, err := h.commands.SetSecret(c.Context(), org, id, agent.SetSecret{Name: httpx.Param(c, "name"), Value: req.Value, Env: req.Env})
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, out)
}

func (h *Handler) deleteSecret(c fiber.Ctx) error {
	org, err := httpx.Organization(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseAgentID(httpx.Param(c, "id"))
	if err != nil {
		return err
	}
	if err := h.commands.DeleteSecret(c.Context(), org, id, httpx.Param(c, "name")); err != nil {
		return err
	}
	return c.SendStatus(http.StatusNoContent)
}

func (h *Handler) endTakeover(c fiber.Ctx) error {
	p, err := httpx.Caller(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseAgentID(httpx.Param(c, "id"))
	if err != nil {
		return err
	}
	by := p.Name
	if by == "" {
		by = p.Subject
	}
	a, err := h.commands.EndTakeover(c.Context(), p.Organization, id, agent.EndTakeover{Host: httpx.Param(c, "host"), By: by})
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, a)
}

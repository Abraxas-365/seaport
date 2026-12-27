package connector

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
)

// relayed are the port's paths the harness reaches through the relay.
var relayed = []string{"/mcp"}

// relayedServers is where the relay serves the profile's MCP servers, by
// name.
const relayedServers = "/servers/"

// mcpRelay serves MCP servers to the slot's harness on loopback: the
// port's, since harnesses take plain-HTTP MCP servers only there and the
// port may be reached over plain HTTP on the host's network; and the
// profile's, since the slot's way out is the egress proxy and a harness's
// MCP client may not use one (rness's doesn't). It holds no credential:
// the harness sends each server's headers with its requests.
type mcpRelay struct {
	base      string
	transport http.RoundTripper

	mu      sync.Mutex
	servers map[string]*url.URL
}

// startRelay serves the relay until ctx ends. proxy picks the proxy of a
// request to one of the profile's servers (http.ProxyFromEnvironment in a
// slot).
func startRelay(ctx context.Context, server string, proxy func(*http.Request) (*url.URL, error)) (*mcpRelay, error) {
	target, err := url.Parse(server)
	if err != nil {
		return nil, errx.Wrap(err, "port URL", errx.TypeValidation)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, errx.Wrap(err, "start the MCP relay", errx.TypeInternal)
	}
	transport := &http.Transport{
		Proxy:               proxy,
		DialContext:         (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	r := &mcpRelay{base: "http://" + ln.Addr().String(), transport: transport, servers: map[string]*url.URL{}}
	port := &httputil.ReverseProxy{
		Rewrite:       func(r *httputil.ProxyRequest) { r.SetURL(target); r.Out.Host = target.Host },
		FlushInterval: -1, // streamed MCP responses
	}
	mux := http.NewServeMux()
	for _, p := range relayed {
		mux.Handle(p, port)
		mux.Handle(p+"/", port)
	}
	mux.HandleFunc(relayedServers+"{name}", r.serve)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
		transport.CloseIdleConnections()
	}()
	return r, nil
}

// portURL is the port's MCP on the relay.
func (r *mcpRelay) portURL() string { return r.base + "/mcp" }

// serverURL is where the harness reaches the profile's MCP server name,
// whose address is raw (the latest one given for the name counts).
func (r *mcpRelay) serverURL(name, raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw // the port validates the profile's URLs
	}
	r.mu.Lock()
	r.servers[name] = u
	r.mu.Unlock()
	return r.base + relayedServers + name
}

// serve forwards a request to the MCP server it names, at exactly the
// address the profile gives.
func (r *mcpRelay) serve(w http.ResponseWriter, req *http.Request) {
	name := req.PathValue("name")
	r.mu.Lock()
	target, ok := r.servers[name]
	r.mu.Unlock()
	if !ok {
		http.NotFound(w, req)
		return
	}
	(&httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			u := *target
			p.Out.URL, p.Out.Host = &u, u.Host
		},
		Transport:     r.transport,
		FlushInterval: -1, // streamed MCP responses
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			if req.Context().Err() == nil {
				slog.Warn("could not reach the profile's MCP server (does the machine's network.egress allow its host?)",
					"server", name, "host", target.Host, "err", err)
			}
			w.WriteHeader(http.StatusBadGateway)
		},
	}).ServeHTTP(w, req)
}

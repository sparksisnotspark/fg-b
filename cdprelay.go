package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"time"

	"fg-b/internal/browserapi"
)

// Tickets belong to one API server instance and one browser lifetime.
// Only a successful lookup for a WebSocket upgrade consumes a ticket.
type cdpTicket struct {
	owner   int64
	target  cdpInfo
	ws      string
	expires time.Time
}

type cdpTickets struct {
	mu      sync.Mutex
	pending map[string]cdpTicket
}

func (c *builtinAPIController) issueCDP(ctx context.Context, host string, owner int64, target cdpInfo) browserapi.CDPInfo {
	addr := ctx.Value(http.LocalAddrContextKey).(*net.TCPAddr)
	authority := net.JoinHostPort(cdpExposedHost(c.app.builtinAPI.BindHost(), host), strconv.Itoa(addr.Port))
	token := rand.Text()
	base := authority + "/cdp/" + token
	ws := "ws://" + base
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = make(map[string]cdpTicket)
	}
	now := time.Now()
	for k, v := range c.pending {
		if !now.Before(v.expires) {
			delete(c.pending, k)
		}
	}
	c.pending[token] = cdpTicket{owner, target, ws, now.Add(time.Minute)}
	return browserapi.CDPInfo{WS: ws, CDPUrl: ws, HTTP: base, DebugPort: addr.Port}
}

func (c *builtinAPIController) ServeCDP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	discovery := strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/json/version")
	upgrade := strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		r.Header.Get("Sec-WebSocket-Key") != "" &&
		r.Header.Get("Sec-WebSocket-Version") == "13" &&
		strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
	if r.Method != "GET" || r.Header.Get("Origin") != "" || (!discovery && !upgrade) {
		http.Error(w, "Invalid CDP request", http.StatusBadRequest)
		return
	}
	token := r.PathValue("ticket")
	c.mu.Lock()
	t, ok := c.pending[token]
	expired := !time.Now().Before(t.expires)
	if !discovery || expired {
		delete(c.pending, token)
	}
	c.mu.Unlock()
	if !ok || expired {
		http.NotFound(w, r)
		return
	}
	current, live := c.app.procs.getCDP(t.owner)
	if !live || current != t.target {
		http.NotFound(w, r)
		return
	}
	if discovery {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": t.ws})
		return
	}
	// Forward only the stored Chromium endpoint, never a client-supplied host,
	// path, query, API credential or cookie.
	proxy := httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		out := p.Out
		out.URL.Scheme = "http"
		out.URL.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(current.Port))
		out.Host = out.URL.Host
		out.URL.Path = current.Path
		out.URL.RawPath = ""
		out.URL.RawQuery = ""
		out.Header = http.Header{}
		out.Header.Set("Connection", "Upgrade")
		out.Header.Set("Upgrade", "websocket")
		out.Header.Set("Sec-WebSocket-Key", r.Header.Get("Sec-WebSocket-Key"))
		out.Header.Set("Sec-WebSocket-Version", "13")
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "CDP unavailable", http.StatusBadGateway)
	}}
	proxy.ServeHTTP(w, r)
}

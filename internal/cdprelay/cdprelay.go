// Package cdprelay implements one-time CDP tickets and the WebSocket HTTP
// reverse proxy that exposes a running browser's DevTools endpoint through the
// built-in API port.
package cdprelay

import (
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Target is the loopback CDP endpoint of a running browser.
type Target struct {
	Port int
	WS   string
	HTTP string
	Path string
}

type ticket struct {
	owner   int64
	target  Target
	ws      string
	expires time.Time
	inUse   bool
}

// Manager stores pending tickets. Tickets belong to one API server instance
// and one browser lifetime; a WebSocket upgrade consumes its ticket only once
// the browser accepts the upgrade, so transient dial/connection failures can
// be retried until the ticket expires.
type Manager struct {
	mu      sync.Mutex
	pending map[string]ticket
}

// NewManager creates an empty ticket manager.
func NewManager() *Manager {
	return &Manager{pending: make(map[string]ticket)}
}

// Issue reserves a one-minute ticket for owner and target. wsBase is the
// WebSocket URL prefix (ending in "/"); it returns the token and full ws URL.
func (m *Manager) Issue(owner int64, target Target, wsBase string) (token, ws string) {
	token = rand.Text()
	ws = wsBase + token
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for k, v := range m.pending {
		if !now.Before(v.expires) {
			delete(m.pending, k)
		}
	}
	m.pending[token] = ticket{owner: owner, target: target, ws: ws, expires: now.Add(time.Minute)}
	return token, ws
}

// Expire marks a ticket as expired. Primarily useful for deterministic tests.
func (m *Manager) Expire(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.pending[token]
	if !ok {
		return
	}
	t.expires = time.Now().Add(-time.Second)
	m.pending[token] = t
}

// Serve handles discovery and WebSocket upgrade requests for a ticket. current
// returns the live CDP target for the ticket owner, if the browser lifetime is
// still current.
func (m *Manager) Serve(w http.ResponseWriter, r *http.Request, current func(owner int64) (Target, bool)) {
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
	m.mu.Lock()
	t, ok := m.pending[token]
	expired := ok && !time.Now().Before(t.expires)
	if expired {
		delete(m.pending, token)
		ok = false
	}
	if ok && !discovery && t.inUse {
		ok = false
	}
	m.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	liveTarget, live := current(t.owner)
	if !live || liveTarget != t.target {
		http.NotFound(w, r)
		return
	}
	if discovery {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": t.ws})
		return
	}

	m.mu.Lock()
	cur, ok := m.pending[token]
	if !ok || cur.inUse {
		m.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	cur.inUse = true
	m.pending[token] = cur
	m.mu.Unlock()
	release := func() {
		m.mu.Lock()
		if cur, ok := m.pending[token]; ok && cur.inUse {
			cur.inUse = false
			m.pending[token] = cur
		}
		m.mu.Unlock()
	}

	// Forward only the stored Chromium endpoint, never a client-supplied host,
	// path, query, API credential or cookie.
	proxy := httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		out := p.Out
		out.URL.Scheme = "http"
		out.URL.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(liveTarget.Port))
		out.Host = out.URL.Host
		out.URL.Path = liveTarget.Path
		out.URL.RawPath = ""
		out.URL.RawQuery = ""
		out.Header = http.Header{}
		out.Header.Set("Connection", "Upgrade")
		out.Header.Set("Upgrade", "websocket")
		out.Header.Set("Sec-WebSocket-Key", r.Header.Get("Sec-WebSocket-Key"))
		out.Header.Set("Sec-WebSocket-Version", "13")
	}, ModifyResponse: func(res *http.Response) error {
		if res.StatusCode == http.StatusSwitchingProtocols {
			m.mu.Lock()
			delete(m.pending, token)
			m.mu.Unlock()
		} else {
			release()
		}
		return nil
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		release()
		http.Error(w, "CDP unavailable", http.StatusBadGateway)
	}}
	proxy.ServeHTTP(w, r)
}

package main

import (
	"io"
	"net"
	"strconv"
	"sync"
)

// cdpRelay forwards TCP connections from a configurable listener address to a
// browser's loopback CDP port. The modified Chromium build only exposes CDP on
// 127.0.0.1, so the built-in API starts one relay per opened browser when the
// API itself listens on a non-loopback address.
type cdpRelay struct {
	ln     net.Listener
	target string

	mu     sync.Mutex
	closed bool
	conns  map[net.Conn]struct{}
	done   chan struct{}
}

// startCDPRelay listens on bindHost:0 and forwards every connection to
// 127.0.0.1:targetPort.
func startCDPRelay(bindHost string, targetPort int) (*cdpRelay, error) {
	if bindHost == "" {
		bindHost = "127.0.0.1"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(bindHost, "0"))
	if err != nil {
		return nil, err
	}
	r := &cdpRelay{
		ln:     ln,
		target: net.JoinHostPort("127.0.0.1", strconv.Itoa(targetPort)),
		conns:  map[net.Conn]struct{}{},
		done:   make(chan struct{}),
	}
	go r.serve()
	return r, nil
}

// Port is the ephemeral port the relay listens on.
func (r *cdpRelay) Port() int {
	return r.ln.Addr().(*net.TCPAddr).Port
}

// Close stops the listener and closes active connections.
func (r *cdpRelay) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	close(r.done)
	for c := range r.conns {
		_ = c.Close()
	}
	r.mu.Unlock()
	return r.ln.Close()
}

func (r *cdpRelay) track(c net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.conns[c] = struct{}{}
	return true
}

func (r *cdpRelay) untrack(c net.Conn) {
	r.mu.Lock()
	delete(r.conns, c)
	r.mu.Unlock()
}

func (r *cdpRelay) serve() {
	for {
		c, err := r.ln.Accept()
		if err != nil {
			select {
			case <-r.done:
				return
			default:
			}
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				continue
			}
			return
		}
		go r.handle(c)
	}
}

func (r *cdpRelay) handle(client net.Conn) {
	if !r.track(client) {
		_ = client.Close()
		return
	}
	defer func() {
		r.untrack(client)
		_ = client.Close()
	}()

	upstream, err := net.Dial("tcp", r.target)
	if err != nil {
		return
	}
	if !r.track(upstream) {
		_ = upstream.Close()
		return
	}
	defer func() {
		r.untrack(upstream)
		_ = upstream.Close()
	}()

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, client)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, upstream)
		done <- struct{}{}
	}()
	<-done
	_ = client.Close()
	_ = upstream.Close()
	<-done
}

// cdpRelayManager tracks per-environment CDP relays so they are closed when
// the browser process exits or is stopped.
type cdpRelayManager struct {
	mu     sync.Mutex
	relays map[int64]*cdpRelay
}

func newCDPRelayManager() *cdpRelayManager {
	return &cdpRelayManager{relays: map[int64]*cdpRelay{}}
}

func (m *cdpRelayManager) set(owner int64, r *cdpRelay) {
	m.mu.Lock()
	old := m.relays[owner]
	m.relays[owner] = r
	m.mu.Unlock()
	if old != nil && old != r {
		_ = old.Close()
	}
}

func (m *cdpRelayManager) close(owner int64) {
	m.mu.Lock()
	r := m.relays[owner]
	delete(m.relays, owner)
	m.mu.Unlock()
	if r != nil {
		_ = r.Close()
	}
}

func (m *cdpRelayManager) closeAll() {
	m.mu.Lock()
	rels := m.relays
	m.relays = map[int64]*cdpRelay{}
	m.mu.Unlock()
	for _, r := range rels {
		_ = r.Close()
	}
}

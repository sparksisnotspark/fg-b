// Package proxy implements the loopback SOCKS5 relay used to chain an
// environment proxy through an outer/system proxy.
package proxy

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"fg-b/internal/apitypes"
)

// Relay is a loopback SOCKS5 proxy that forwards each connection through
// a chain of proxies: inner (the environment's proxy, optional) and outer (the
// global forwarding proxy, optional). Chromium only accepts a single
// --proxy-server, so a chain needs this local hop.
type Relay struct {
	ln    net.Listener
	inner *apitypes.Proxy
	outer *apitypes.Proxy

	mu     sync.Mutex
	closed bool
	conns  map[net.Conn]struct{}
	done   chan struct{}
}

func StartLocalRelay(inner, outer *apitypes.Proxy) (*Relay, error) {
	if inner == nil && outer == nil {
		return nil, errors.New("没有可用的代理")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &Relay{ln: ln, inner: inner, outer: outer, conns: map[net.Conn]struct{}{}, done: make(chan struct{})}
	go r.serve()
	return r, nil
}

func (r *Relay) Port() int {
	return r.ln.Addr().(*net.TCPAddr).Port
}

func (r *Relay) Close() error {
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

func (r *Relay) track(c net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.conns[c] = struct{}{}
	return true
}

func (r *Relay) untrack(c net.Conn) {
	r.mu.Lock()
	delete(r.conns, c)
	r.mu.Unlock()
}

func (r *Relay) serve() {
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

func (r *Relay) handle(client net.Conn) {
	if !r.track(client) {
		_ = client.Close()
		return
	}
	defer func() {
		r.untrack(client)
		_ = client.Close()
	}()

	_ = client.SetDeadline(time.Now().Add(20 * time.Second))
	br := bufio.NewReader(client)
	target, err := socks5ServerHandshake(client, br)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	upstream, err := dialProxyChain(ctx, r.inner, r.outer, target)
	if err != nil {
		_, _ = client.Write([]byte{5, 0x05, 0, 1, 0, 0, 0, 0, 0, 0})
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
	if _, err := client.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	_ = client.SetDeadline(time.Time{})
	_ = upstream.SetDeadline(time.Time{})

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, br)
		closeWrite(upstream)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, upstream)
		closeWrite(client)
		done <- struct{}{}
	}()
	select {
	case <-done:
	case <-r.done:
		return
	}
	// After one side half-closes, give the other direction a bounded window
	// to drain instead of hanging forever on a silent peer.
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
	case <-r.done:
	case <-timer.C:
	}
}

// closeWrite propagates a TCP half-close (FIN) without closing the read side.
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

// socks5ServerHandshake performs the no-auth SOCKS5 handshake on the client
// side and returns the requested host:port target.
func socks5ServerHandshake(conn net.Conn, br *bufio.Reader) (string, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(br, head); err != nil || head[0] != 5 {
		return "", errors.New("bad socks5 greeting")
	}
	if head[1] > 0 {
		methods := make([]byte, head[1])
		if _, err := io.ReadFull(br, methods); err != nil {
			return "", err
		}
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return "", err
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(br, req); err != nil || req[0] != 5 {
		return "", errors.New("bad socks5 request")
	}
	if req[1] != 1 { // CONNECT only
		_, _ = conn.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0})
		return "", errors.New("unsupported socks5 command")
	}
	var host string
	switch req[3] {
	case 1:
		ip := make([]byte, 4)
		if _, err := io.ReadFull(br, ip); err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	case 3:
		lb := make([]byte, 1)
		if _, err := io.ReadFull(br, lb); err != nil {
			return "", err
		}
		name := make([]byte, int(lb[0]))
		if _, err := io.ReadFull(br, name); err != nil {
			return "", err
		}
		host = string(name)
	case 4:
		ip := make([]byte, 16)
		if _, err := io.ReadFull(br, ip); err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	default:
		return "", errors.New("unsupported socks5 address type")
	}
	pb := make([]byte, 2)
	if _, err := io.ReadFull(br, pb); err != nil {
		return "", err
	}
	port := int(binary.BigEndian.Uint16(pb))
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// dialProxyChain opens a TCP connection to target through outer (optional)
// and inner (optional) proxies. The context deadline bounds both dialing and
// each upstream proxy handshake.
func dialProxyChain(ctx context.Context, inner, outer *apitypes.Proxy, target string) (net.Conn, error) {
	d := &net.Dialer{}
	dial := func(p *apitypes.Proxy) (net.Conn, error) {
		conn, err := d.DialContext(ctx, "tcp", proxyAddr(*p))
		if err != nil {
			return nil, err
		}
		setHandshakeDeadline(ctx, conn)
		return conn, nil
	}
	// SetDeadline on a bufferedConn forwards to the embedded socket.
	handshake := func(conn net.Conn, p *apitypes.Proxy, dst string) (net.Conn, error) {
		setHandshakeDeadline(ctx, conn)
		return proxyHandshake(conn, *p, dst)
	}
	finish := func(conn net.Conn, err error) (net.Conn, error) {
		if err != nil {
			return nil, err
		}
		_ = conn.SetDeadline(time.Time{})
		return conn, nil
	}
	switch {
	case inner == nil && outer == nil:
		return d.DialContext(ctx, "tcp", target)
	case inner == nil:
		conn, err := dial(outer)
		if err != nil {
			return nil, err
		}
		return finish(handshake(conn, outer, target))
	case outer == nil:
		conn, err := dial(inner)
		if err != nil {
			return nil, err
		}
		return finish(handshake(conn, inner, target))
	default:
		conn, err := dial(outer)
		if err != nil {
			return nil, err
		}
		upstream, err := handshake(conn, outer, proxyAddr(*inner))
		if err != nil {
			return nil, err
		}
		return finish(handshake(upstream, inner, target))
	}
}

func setHandshakeDeadline(ctx context.Context, conn net.Conn) {
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	}
}

func proxyAddr(p apitypes.Proxy) string {
	return net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
}

// bufferedConn keeps unread bytes from an HTTP CONNECT response reader.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *bufferedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Close()
}

// proxyHandshake establishes a tunnel to target through p over conn, returning
// the connection to use (possibly wrapped to keep buffered bytes).
func proxyHandshake(conn net.Conn, p apitypes.Proxy, target string) (net.Conn, error) {
	typ := strings.ToLower(strings.TrimSpace(p.Type))
	if typ == "socks5" || typ == "socks5h" || typ == "socks" {
		if err := socks5ClientConnect(conn, p, target); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return conn, nil
	}
	bc, err := httpConnect(conn, p, target)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return bc, nil
}

func httpConnect(conn net.Conn, p apitypes.Proxy, target string) (net.Conn, error) {
	var req strings.Builder
	fmt.Fprintf(&req, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n", target, target)
	if p.Username != "" || p.Password != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(p.Username + ":" + p.Password))
		fmt.Fprintf(&req, "Proxy-Authorization: Basic %s\r\n", cred)
	}
	req.WriteString("\r\n")
	if _, err := io.WriteString(conn, req.String()); err != nil {
		return nil, err
	}
	lr := &budgetReader{r: conn, left: 64 << 10}
	br := bufio.NewReader(lr)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return nil, err
	}
	// Unbound the reader for tunnel traffic after the header budget is used.
	lr.left = 1 << 62
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("代理 %s 返回 HTTP %d", proxyAddr(p), resp.StatusCode)
	}
	return &bufferedConn{Conn: conn, r: br}, nil
}

type budgetReader struct {
	r    io.Reader
	left int64
}

func (b *budgetReader) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errors.New("代理响应头过大")
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	return n, err
}

func socks5ClientConnect(conn net.Conn, p apitypes.Proxy, target string) error {
	hasAuth := p.Username != "" || p.Password != ""
	methods := []byte{0}
	if hasAuth {
		methods = []byte{0, 2}
	}
	greeting := append([]byte{5, byte(len(methods))}, methods...)
	if _, err := conn.Write(greeting); err != nil {
		return err
	}
	rep := make([]byte, 2)
	if _, err := io.ReadFull(conn, rep); err != nil {
		return err
	}
	if rep[0] != 5 {
		return errors.New("代理不是有效的 SOCKS5 服务")
	}
	switch rep[1] {
	case 0:
	case 2:
		if len(p.Username) > 255 || len(p.Password) > 255 {
			return errors.New("SOCKS5 用户名或密码过长")
		}
		auth := []byte{1, byte(len(p.Username))}
		auth = append(auth, p.Username...)
		auth = append(auth, byte(len(p.Password)))
		auth = append(auth, p.Password...)
		if _, err := conn.Write(auth); err != nil {
			return err
		}
		ar := make([]byte, 2)
		if _, err := io.ReadFull(conn, ar); err != nil {
			return err
		}
		if ar[0] != 1 || ar[1] != 0 {
			return fmt.Errorf("代理 %s SOCKS5 认证失败", proxyAddr(p))
		}
	case 0xff:
		return fmt.Errorf("代理 %s 不接受认证方式", proxyAddr(p))
	default:
		return fmt.Errorf("代理 %s 要求不支持的 SOCKS5 认证方式 %d", proxyAddr(p), rep[1])
	}
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return fmt.Errorf("目标端口无效: %s", portStr)
	}
	req := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			req = append(req, 1)
			req = append(req, v4...)
		} else {
			req = append(req, 4)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return errors.New("目标主机名过长")
		}
		req = append(req, 3, byte(len(host)))
		req = append(req, host...)
	}
	req = binary.BigEndian.AppendUint16(req, uint16(port))
	if _, err := conn.Write(req); err != nil {
		return err
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return err
	}
	if head[0] != 5 {
		return errors.New("代理不是有效的 SOCKS5 服务")
	}
	if head[1] != 0 {
		return fmt.Errorf("SOCKS5 代理 %s 连接目标失败（代码 %d）", proxyAddr(p), head[1])
	}
	// Consume the bound address and port.
	switch head[3] {
	case 1:
		_, err = io.ReadFull(conn, make([]byte, 4+2))
	case 4:
		_, err = io.ReadFull(conn, make([]byte, 16+2))
	case 3:
		lb := make([]byte, 1)
		if _, err = io.ReadFull(conn, lb); err == nil {
			_, err = io.ReadFull(conn, make([]byte, int(lb[0])+2))
		}
	default:
		err = errors.New("无效的 SOCKS5 响应地址类型")
	}
	return err
}

// RelayManager tracks the per-environment relays started for launches so they
// are closed when the browser process exits.
type RelayManager struct {
	mu     sync.Mutex
	relays map[int64]*Relay
}

func NewRelayManager() *RelayManager {
	return &RelayManager{relays: map[int64]*Relay{}}
}

func (m *RelayManager) Set(owner int64, r *Relay) {
	m.mu.Lock()
	old := m.relays[owner]
	m.relays[owner] = r
	m.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}

// CloseIf closes and removes the relay for owner only when it is still the
// exact relay instance passed in, so a late-exiting old browser cannot close
// a newer launch's relay.
func (m *RelayManager) CloseIf(owner int64, r *Relay) {
	if r == nil {
		return
	}
	m.mu.Lock()
	cur := m.relays[owner]
	if cur != r {
		m.mu.Unlock()
		return
	}
	delete(m.relays, owner)
	m.mu.Unlock()
	_ = cur.Close()
}

func (m *RelayManager) CloseAll() {
	m.mu.Lock()
	rels := m.relays
	m.relays = map[int64]*Relay{}
	m.mu.Unlock()
	for _, r := range rels {
		_ = r.Close()
	}
}

package proxy

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"fg-b/internal/apitypes"
)

func TestDialProxyChainHandshakeDeadline(t *testing.T) {
	// A proxy that accepts TCP connections and never sends handshake bytes.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	for _, typ := range []string{"http", "socks5"} {
		t.Run(typ, func(t *testing.T) {
			p := &apitypes.Proxy{Type: typ, Host: "127.0.0.1", Port: port}
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			start := time.Now()
			conn, err := dialProxyChain(ctx, p, nil, "example.com:80")
			if conn != nil {
				_ = conn.Close()
			}
			if err == nil {
				t.Fatal("expected handshake timeout error")
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Fatalf("handshake took %v despite 300ms context deadline", elapsed)
			}
		})
	}

	t.Run("chain inner handshake stall", func(t *testing.T) {
		// Outer accepts CONNECT and replies 200, then stalls on inner SOCKS5.
		outerLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer outerLn.Close()
		go func() {
			c, err := outerLn.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			br := bufio.NewReader(c)
			for {
				line, err := br.ReadString('\n')
				if err != nil || line == "\r\n" {
					break
				}
			}
			_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
			_, _ = io.Copy(io.Discard, br)
		}()
		outer := &apitypes.Proxy{Type: "http", Host: "127.0.0.1", Port: outerLn.Addr().(*net.TCPAddr).Port}
		inner := &apitypes.Proxy{Type: "socks5", Host: "10.255.255.1", Port: 1080}
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		start := time.Now()
		conn, err := dialProxyChain(ctx, inner, outer, "example.com:80")
		if conn != nil {
			_ = conn.Close()
		}
		if err == nil {
			t.Fatal("expected inner handshake timeout error")
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("chained handshake took %v despite 300ms context deadline", elapsed)
		}
	})
}

func TestRelayHalfCloseDeliversResponse(t *testing.T) {
	// Target waits for EOF (client half-close) before sending its response.
	targetLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer targetLn.Close()
	go func() {
		for {
			c, err := targetLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				data, err := io.ReadAll(c)
				if err != nil {
					return
				}
				_, _ = fmt.Fprintf(c, "REPLY[%s]", data)
			}(c)
		}
	}()

	// HTTP CONNECT proxy forwarding half-closes between client and target.
	proxyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxyLn.Close()
	go func() {
		for {
			c, err := proxyLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				up, err := net.Dial("tcp", req.Host)
				if err != nil {
					return
				}
				defer up.Close()
				_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
				go func() {
					_, _ = io.Copy(up, br)
					closeWrite(up)
				}()
				_, _ = io.Copy(c, up)
			}(c)
		}
	}()

	outer := &apitypes.Proxy{Type: "http", Host: "127.0.0.1", Port: proxyLn.Addr().(*net.TCPAddr).Port}
	r, err := StartLocalRelay(nil, outer)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	client, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(r.Port())))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))

	if _, err := client.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	greetRep := make([]byte, 2)
	if _, err := io.ReadFull(client, greetRep); err != nil || greetRep[1] != 0 {
		t.Fatalf("socks5 greeting reply %v err=%v", greetRep, err)
	}
	targetHost, targetPortStr, _ := net.SplitHostPort(targetLn.Addr().String())
	targetPort, _ := strconv.Atoi(targetPortStr)
	req := []byte{5, 1, 0, 1}
	req = append(req, net.ParseIP(targetHost).To4()...)
	req = binary.BigEndian.AppendUint16(req, uint16(targetPort))
	if _, err := client.Write(req); err != nil {
		t.Fatal(err)
	}
	rep := make([]byte, 10)
	if _, err := io.ReadFull(client, rep); err != nil || rep[1] != 0 {
		t.Fatalf("socks5 connect reply %v err=%v", rep, err)
	}

	payload := "hello-through-chain"
	if _, err := client.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := client.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(client)
	if err != nil {
		t.Fatalf("read response after half-close: %v", err)
	}
	if string(got) != "REPLY["+payload+"]" {
		t.Fatalf("got %q, want full response after half-close", string(got))
	}
}

func TestRelayManagerCloseIfOnlyClosesMatchingInstance(t *testing.T) {
	outer := &apitypes.Proxy{Type: "http", Host: "127.0.0.1", Port: 1}
	r, err := StartLocalRelay(nil, outer)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	m := NewRelayManager()
	m.Set(1, r)
	// A stale close referencing another relay instance must not touch owner 1's relay.
	m.CloseIf(1, &Relay{})
	m.CloseIf(1, nil)
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(r.Port())), time.Second)
	if err != nil {
		t.Fatalf("current relay was closed by non-matching CloseIf: %v", err)
	}
	_ = c.Close()

	// Matching CloseIf closes it.
	m.CloseIf(1, r)
	if c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(r.Port())), 300*time.Millisecond); err == nil {
		_ = c.Close()
		t.Fatal("relay still listening after matching CloseIf")
	}
}

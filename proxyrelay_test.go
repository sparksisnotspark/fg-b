package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"fg-b/internal/apitypes"
)

func splitHostPort(t *testing.T, addr string) (string, int) {
	t.Helper()
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	return h, n
}

// startFakeConnectProxy runs a minimal HTTP CONNECT proxy. When redirect is
// set it always dials redirect instead of the requested target. Observed
// Proxy-Authorization headers are appended to auths.
func startFakeConnectProxy(t *testing.T, redirect string) (apitypes.Proxy, func() []string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	var auths []string
	go func() {
		for {
			c, err := ln.Accept()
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
				mu.Lock()
				auths = append(auths, req.Header.Get("Proxy-Authorization"))
				mu.Unlock()
				target := req.Host
				if req.URL != nil && req.URL.Host != "" {
					target = req.URL.Host
				}
				if redirect != "" {
					target = redirect
				}
				up, err := net.Dial("tcp", target)
				if err != nil {
					_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer up.Close()
				_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(up, br); done <- struct{}{} }()
				go func() { _, _ = io.Copy(c, up); done <- struct{}{} }()
				<-done
			}(c)
		}
	}()
	h, p := splitHostPort(t, ln.Addr().String())
	return apitypes.Proxy{Type: "http", Host: h, Port: p}, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), auths...)
	}
}

// startFakeSOCKS5Proxy runs a no-auth SOCKS5 CONNECT proxy that dials
// redirect instead of the requested target.
func startFakeSOCKS5Proxy(t *testing.T, redirect string) apitypes.Proxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				head := make([]byte, 2)
				if _, err := io.ReadFull(br, head); err != nil || head[0] != 5 {
					return
				}
				methods := make([]byte, int(head[1]))
				if _, err := io.ReadFull(br, methods); err != nil {
					return
				}
				_, _ = c.Write([]byte{5, 0})
				req := make([]byte, 4)
				if _, err := io.ReadFull(br, req); err != nil || req[0] != 5 {
					return
				}
				switch req[3] {
				case 1:
					_, _ = io.ReadFull(br, make([]byte, 4))
				case 3:
					lb := make([]byte, 1)
					if _, err := io.ReadFull(br, lb); err != nil {
						return
					}
					_, _ = io.ReadFull(br, make([]byte, int(lb[0])))
				case 4:
					_, _ = io.ReadFull(br, make([]byte, 16))
				}
				_, _ = io.ReadFull(br, make([]byte, 2))
				up, err := net.Dial("tcp", redirect)
				if err != nil {
					_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				defer up.Close()
				_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(up, br); done <- struct{}{} }()
				go func() { _, _ = io.Copy(c, up); done <- struct{}{} }()
				<-done
			}(c)
		}
	}()
	h, p := splitHostPort(t, ln.Addr().String())
	return apitypes.Proxy{Type: "socks5", Host: h, Port: p}
}

func startFakeIPAPI(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success", "query": "198.51.100.7", "countryCode": "JP",
			"regionName": "Tokyo", "city": "Tokyo",
		})
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func TestLookupChainThroughHTTPProxies(t *testing.T) {
	apiAddr := startFakeIPAPI(t)
	inner, innerAuths := startFakeConnectProxy(t, apiAddr)
	inner.Username, inner.Password = "iu", "ip"
	outer, outerAuths := startFakeConnectProxy(t, "")
	outer.Username, outer.Password = "ou", "op"

	info, err := lookupChainExit(context.Background(), &inner, &outer)
	if err != nil {
		t.Fatalf("lookupChainExit: %v", err)
	}
	if info.IP != "198.51.100.7" || info.Location != "Tokyo, Tokyo, JP" {
		t.Fatalf("unexpected exit info: %+v", info)
	}
	wantInner := "Basic " + base64.StdEncoding.EncodeToString([]byte("iu:ip"))
	wantOuter := "Basic " + base64.StdEncoding.EncodeToString([]byte("ou:op"))
	if got := innerAuths(); len(got) != 1 || got[0] != wantInner {
		t.Fatalf("inner auth = %v, want %q", got, wantInner)
	}
	if got := outerAuths(); len(got) != 1 || got[0] != wantOuter {
		t.Fatalf("outer auth = %v, want %q", got, wantOuter)
	}
}

func TestLookupChainWithSOCKS5InnerAndHTTPOuter(t *testing.T) {
	apiAddr := startFakeIPAPI(t)
	inner := startFakeSOCKS5Proxy(t, apiAddr)
	outer, _ := startFakeConnectProxy(t, "")

	info, err := lookupChainExit(context.Background(), &inner, &outer)
	if err != nil {
		t.Fatalf("lookupChainExit: %v", err)
	}
	if info.IP != "198.51.100.7" {
		t.Fatalf("unexpected exit info: %+v", info)
	}
}

func TestLocalRelayOnlyOuterProxy(t *testing.T) {
	apiAddr := startFakeIPAPI(t)
	outer, _ := startFakeConnectProxy(t, apiAddr)

	// No inner proxy: the outer proxy is the only hop.
	info, err := lookupChainExit(context.Background(), nil, &outer)
	if err != nil {
		t.Fatalf("lookupChainExit: %v", err)
	}
	if info.IP != "198.51.100.7" {
		t.Fatalf("unexpected exit info: %+v", info)
	}
}

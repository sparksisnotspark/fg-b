package cdprelay

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTicketConsumedOnlyOnSuccessfulUpgrade(t *testing.T) {
	var mode atomic.Int32 // 0: drop connection, 1: accept WebSocket upgrade
	mode.Store(0)
	var live atomic.Bool
	live.Store(true)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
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
			if mode.Load() == 0 {
				_ = c.Close()
				continue
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
			go func(c net.Conn) {
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil {
					_ = c.Close()
					return
				}
				key := req.Header.Get("Sec-WebSocket-Key")
				sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
				_, _ = fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
					base64.StdEncoding.EncodeToString(sum[:]))
				_, _ = io.Copy(io.Discard, br)
				_ = c.Close()
			}(c)
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	target := Target{Port: port, WS: "ws://127.0.0.1:" + strconv.Itoa(port) + "/devtools/browser/x", Path: "/devtools/browser/x"}
	m := NewManager()
	token, _ := m.Issue(42, target, "ws://127.0.0.1:54033/cdp/")

	current := func(owner int64) (Target, bool) {
		if !live.Load() || owner != 42 {
			return Target{}, false
		}
		return target, true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenPart := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/cdp/"), "/json/version")
		r.SetPathValue("ticket", tokenPart)
		m.Serve(w, r, current)
	}))
	defer srv.Close()
	base := srv.URL

	doReq := func(path string, upgrade bool) int {
		req, err := http.NewRequest("GET", base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if upgrade {
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			req.Header.Set("Sec-WebSocket-Version", "13")
		}
		client := &http.Client{
			Timeout:   3 * time.Second,
			Transport: &http.Transport{Proxy: nil},
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("request %s: %v", path, err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	path := "/cdp/" + token
	// 1. Browser lifetime not live -> 404, ticket must remain usable.
	live.Store(false)
	if code := doReq(path, true); code != http.StatusNotFound {
		t.Fatalf("not-live upgrade status = %d, want 404", code)
	}
	live.Store(true)

	// 2. Backend unreachable / drops connection -> 502, ticket must remain usable.
	if code := doReq(path, true); code != http.StatusBadGateway {
		t.Fatalf("failed dial upgrade status = %d, want 502", code)
	}
	if code := doReq(path+"/json/version", false); code != http.StatusOK {
		t.Fatalf("discovery after failed upgrade status = %d, want 200 (ticket still valid)", code)
	}

	// 3. Backend now ready -> upgrade succeeds and consumes ticket.
	mode.Store(1)
	if code := doReq(path, true); code != http.StatusSwitchingProtocols {
		t.Fatalf("ready upgrade status = %d, want 101", code)
	}
	if code := doReq(path, true); code != http.StatusNotFound {
		t.Fatalf("second upgrade with consumed ticket = %d, want 404", code)
	}
	if code := doReq(path+"/json/version", false); code != http.StatusNotFound {
		t.Fatalf("discovery with consumed ticket = %d, want 404", code)
	}
}

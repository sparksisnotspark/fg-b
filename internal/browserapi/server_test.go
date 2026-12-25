package browserapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type fakeController struct {
	mu        sync.Mutex
	envs      []Environment
	running   int
	openErr   error
	closeErr  error
	proxyErr  error
	opened    []OpenRequest
	closed    []OpenRequest
	proxyReqs  []ProxyTestRequest
	arrangeErr error
	arrangeReqs []ArrangeRequest
}

func (f *fakeController) ListEnvironments(context.Context) ([]Environment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Environment(nil), f.envs...), nil
}

func (f *fakeController) OpenBrowser(_ context.Context, req OpenRequest) (OpenResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, req)
	if f.openErr != nil {
		return OpenResult{}, f.openErr
	}
	env := Environment{ID: req.EnvironmentID, ProfileName: "shop-us", Running: true, LastIP: "203.0.113.9"}
	return OpenResult{
		Environment: env,
		IP:          "203.0.113.9",
		Location:    "Seattle, US",
		CDPInfo: CDPInfo{
			WS:        "ws://127.0.0.1:50106/devtools/browser/test",
			HTTP:      "127.0.0.1:50106",
			CDPUrl:    "ws://127.0.0.1:50106/devtools/browser/test",
			DebugPort: 50106,
		},
	}, nil
}

func (f *fakeController) CloseBrowser(_ context.Context, req OpenRequest) (CloseResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, req)
	if f.closeErr != nil {
		return CloseResult{}, f.closeErr
	}
	return CloseResult{EnvironmentID: req.EnvironmentID, Closed: true}, nil
}

func (f *fakeController) TestProxy(_ context.Context, req ProxyTestRequest) (ProxyTestResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proxyReqs = append(f.proxyReqs, req)
	if f.proxyErr != nil {
		return ProxyTestResult{}, f.proxyErr
	}
	return ProxyTestResult{IP: "198.51.100.7", Location: "Tokyo, JP"}, nil
}

func (f *fakeController) ArrangeWindows(_ context.Context, req ArrangeRequest) (ArrangeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.arrangeReqs = append(f.arrangeReqs, req)
	if f.arrangeErr != nil {
		return ArrangeResult{}, f.arrangeErr
	}
	return ArrangeResult{
		Arranged: 2, Matched: 2,
		Rects: []WindowRectInfo{{X: 0, Y: 0, W: 960, H: 1040}, {X: 960, Y: 0, W: 960, H: 1040}},
	}, nil
}

func (f *fakeController) RunningBrowsers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func startTestServer(t *testing.T, ctrl Controller, key string) *Server {
	t.Helper()
	srv := New(ctrl, key, "0.1.0")
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func doJSON(t *testing.T, method, url, key string, body any, headers map[string]string) (int, map[string]any, []byte) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	raw := buf.Bytes()
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded, raw
}

func TestAuthHealthAndStatus(t *testing.T) {
	ctrl := &fakeController{running: 2}
	srv := startTestServer(t, ctrl, "secret-key")

	if status, _, _ := doJSON(t, http.MethodGet, srv.BaseURL()+"/healthz", "", nil, nil); status != http.StatusOK {
		t.Fatalf("healthz status = %d", status)
	}
	if status, _, _ := doJSON(t, http.MethodGet, srv.BaseURL()+"/api/status", "", nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("missing key status = %d, want 401", status)
	}
	if status, _, _ := doJSON(t, http.MethodGet, srv.BaseURL()+"/api/status", "wrong", nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("wrong key status = %d, want 401", status)
	}
	status, body, _ := doJSON(t, http.MethodGet, srv.BaseURL()+"/api/status", "secret-key", nil, nil)
	if status != http.StatusOK || body["status"] != "ok" || body["version"] != "0.1.0" || body["apiVersion"] != APIVersion {
		t.Fatalf("status = %d body=%v", status, body)
	}
	if body["runningBrowsers"].(float64) != 2 {
		t.Fatalf("runningBrowsers = %v", body["runningBrowsers"])
	}
	if status, _, _ := doJSON(t, http.MethodGet, srv.BaseURL()+"/api/status", "", nil, map[string]string{"Authorization": "Bearer secret-key"}); status != http.StatusOK {
		t.Fatalf("bearer auth status = %d, want 200", status)
	}
}

func TestEnvironmentAndBrowserEndpoints(t *testing.T) {
	ctrl := &fakeController{envs: []Environment{{ID: 3, BrowserID: 1700000000100, ProfileName: "shop-us", ProfileDir: `E:\profiles\shop-us`, Running: false}}}
	srv := startTestServer(t, ctrl, "secret-key")

	status, body, _ := doJSON(t, http.MethodGet, srv.BaseURL()+"/api/environments", "secret-key", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d body=%v", status, body)
	}
	envs := body["environments"].([]any)
	if len(envs) != 1 || envs[0].(map[string]any)["profileName"] != "shop-us" {
		t.Fatalf("list body = %v", body)
	}

	status, body, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/open", "secret-key", map[string]any{"environmentId": 3}, nil)
	if status != http.StatusOK || body["ip"] != "203.0.113.9" || body["location"] != "Seattle, US" {
		t.Fatalf("open = %d body=%v", status, body)
	}
	if body["ws"] != "ws://127.0.0.1:50106/devtools/browser/test" ||
		body["http"] != "127.0.0.1:50106" ||
		body["cdpUrl"] != body["ws"] ||
		body["debugPort"].(float64) != 50106 {
		t.Fatalf("open CDP fields = %v", body)
	}
	env := body["environment"].(map[string]any)
	if env["running"] != true || env["profileName"] != "shop-us" {
		t.Fatalf("open environment = %v", env)
	}
	ctrl.mu.Lock()
	if len(ctrl.opened) != 1 || ctrl.opened[0].EnvironmentID != 3 {
		t.Fatalf("opened requests = %+v", ctrl.opened)
	}
	if ctrl.opened[0].RequestHost == "" || !strings.HasPrefix(ctrl.opened[0].RequestHost, "127.0.0.1:") {
		t.Fatalf("open RequestHost = %q", ctrl.opened[0].RequestHost)
	}
	ctrl.mu.Unlock()

	// Body validation: unknown fields, empty selector, malformed JSON.
	for name, payload := range map[string]string{
		"unknown field":  `{"environmentId":3,"extra":true}`,
		"empty selector": `{}`,
		"bad json":       `{"environmentId":`,
	} {
		req, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/browser/open", strings.NewReader(payload))
		req.Header.Set("X-API-Key", "secret-key")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", name, resp.StatusCode)
		}
	}

	// Close by path id and by body selector.
	status, body, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/close/3", "secret-key", nil, nil)
	if status != http.StatusOK || body["closed"] != true || body["environmentId"].(float64) != 3 {
		t.Fatalf("close by path = %d body=%v", status, body)
	}
	status, _, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/close", "secret-key", map[string]any{"browserId": 1700000000100}, nil)
	if status != http.StatusOK {
		t.Fatalf("close by body status = %d", status)
	}
	status, _, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/close/abc", "secret-key", nil, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("close bad id status = %d, want 400", status)
	}
	ctrl.mu.Lock()
	if len(ctrl.closed) != 2 || ctrl.closed[1].BrowserID != 1700000000100 {
		t.Fatalf("closed requests = %+v", ctrl.closed)
	}
	ctrl.mu.Unlock()

	// Controller errors keep their HTTP status.
	ctrl.mu.Lock()
	ctrl.openErr = Errorf(http.StatusConflict, "该环境已在运行")
	ctrl.closeErr = Errorf(http.StatusNotFound, "未找到该环境")
	ctrl.mu.Unlock()
	status, body, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/open", "secret-key", map[string]any{"environmentId": 3}, nil)
	if status != http.StatusConflict || body["error"] != "该环境已在运行" {
		t.Fatalf("conflict open = %d body=%v", status, body)
	}
	status, body, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/close/9", "secret-key", nil, nil)
	if status != http.StatusNotFound || body["error"] != "未找到该环境" {
		t.Fatalf("missing close = %d body=%v", status, body)
	}

	// Proxy test validation and result.
	status, body, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/proxies/test", "secret-key", map[string]any{"type": "http", "host": " 127.0.0.1 ", "port": 7897}, nil)
	if status != http.StatusOK || body["ip"] != "198.51.100.7" || body["location"] != "Tokyo, JP" {
		t.Fatalf("proxy test = %d body=%v", status, body)
	}
	ctrl.mu.Lock()
	ctrl.proxyErr = errors.New("代理连接失败")
	ctrl.mu.Unlock()
	status, body, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/proxies/test", "secret-key", map[string]any{"host": "127.0.0.1", "port": 7897}, nil)
	if status != http.StatusInternalServerError || body["error"] != "代理连接失败" {
		t.Fatalf("proxy failure = %d body=%v", status, body)
	}
	for _, bad := range []map[string]any{
		{"type": "ftp", "host": "127.0.0.1", "port": 21},
		{"type": "http", "host": "", "port": 8080},
		{"type": "http", "host": "127.0.0.1", "port": 0},
	} {
		if status, _, _ := doJSON(t, http.MethodPost, srv.BaseURL()+"/api/proxies/test", "secret-key", bad, nil); status != http.StatusBadRequest {
			t.Fatalf("bad proxy %v: status = %d, want 400", bad, status)
		}
	}
	ctrl.mu.Lock()
	if len(ctrl.proxyReqs) != 2 || ctrl.proxyReqs[0].Type != "http" || ctrl.proxyReqs[0].Host != "127.0.0.1" || ctrl.proxyReqs[0].Port != 7897 {
		t.Fatalf("proxy requests = %+v", ctrl.proxyReqs)
	}
	ctrl.mu.Unlock()
}

func TestListenNonLoopback(t *testing.T) {
	srv := New(&fakeController{}, "secret-key", "0.1.0")
	if err := srv.Listen("0.0.0.0:0"); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Addr())
	if err != nil {
		t.Fatal(err)
	}
	status, _, _ := doJSON(t, http.MethodGet, "http://127.0.0.1:"+port+"/healthz", "", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("healthz on non-loopback listener = %d", status)
	}
}

func TestListenRequiresKeyAndClose(t *testing.T) {
	srv := New(&fakeController{}, "  ", "0.1.0")
	if err := srv.Listen("127.0.0.1:0"); err == nil {
		t.Fatal("Listen accepted an empty API key")
	}
	srv = New(&fakeController{}, "key", "0.1.0")
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	base := srv.BaseURL()
	if base == "" || !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatalf("base URL = %q", base)
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if srv.BaseURL() != "" || srv.Addr() != "" {
		t.Fatalf("server still listening after Close: %q", srv.BaseURL())
	}
	// Closing twice is harmless.
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArrangeEndpoint(t *testing.T) {
	ctrl := &fakeController{}
	srv := startTestServer(t, ctrl, "secret-key")

	// Auth required.
	if code, _, _ := doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/arrange", "", map[string]any{}, nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthorized arrange status = %d, want 401", code)
	}

	// Empty body defaults to arrange all running.
	code, body, _ := doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/arrange", "secret-key", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("empty body arrange status = %d body=%v", code, body)
	}
	if body["arranged"].(float64) != 2 || body["matched"].(float64) != 2 {
		t.Fatalf("unexpected arrange body: %v", body)
	}

	// Explicit ids, mode and pointer params (explicit 0 gap must be preserved).
	ctrl.arrangeErr = nil
	gap := 0
	reqBody := map[string]any{
		"environmentIds": []int64{10, 20},
		"mode":           "grid",
		"width":          640,
		"gapX":           gap,
	}
	code, body, _ = doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/arrange", "secret-key", reqBody, nil)
	if code != http.StatusOK {
		t.Fatalf("explicit arrange status = %d body=%v", code, body)
	}
	last := ctrl.arrangeReqs[len(ctrl.arrangeReqs)-1]
	if len(last.EnvironmentIDs) != 2 || last.EnvironmentIDs[0] != 10 || last.Mode != "grid" || last.GapX == nil || *last.GapX != 0 {
		t.Fatalf("arrange request not decoded properly: %+v", last)
	}

	// Invalid JSON / unknown fields / non-positive ids -> 400.
	for _, bad := range []any{
		map[string]any{"unknownField": 1},
		map[string]any{"environmentIds": []int64{0}},
		map[string]any{"environmentIds": []int64{-3}},
	} {
		if code, _, _ := doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/arrange", "secret-key", bad, nil); code != http.StatusBadRequest {
			t.Errorf("bad body %v returned %d, want 400", bad, code)
		}
	}

	// Controller 400 error propagates.
	ctrl.arrangeErr = Errorf(http.StatusBadRequest, "bad mode")
	if code, _, _ := doJSON(t, http.MethodPost, srv.BaseURL()+"/api/browser/arrange", "secret-key", map[string]any{}, nil); code != http.StatusBadRequest {
		t.Errorf("controller 400 error returned %d, want 400", code)
	}
}

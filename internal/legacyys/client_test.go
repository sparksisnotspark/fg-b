package legacyys

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func mockServer(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"message":"unauthorized"}`))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	c := NewClient("secret-key")
	c.BaseURL = srv.URL
	return c
}

func TestStatusAndAuthHeader(t *testing.T) {
	c := mockServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" || r.Method != http.MethodGet {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"version":"1.8.6","proxyType":"glider","language":"zh-CN","runningBrowsers":2,"uptime":12.5}}`))
	})
	st, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != "1.8.6" || st.RunningBrowsers != 2 || st.Uptime != 12.5 {
		t.Fatalf("unexpected status: %+v", st)
	}

	bad := NewClient("wrong")
	bad.BaseURL = c.BaseURL
	if _, err := bad.Status(context.Background()); err == nil {
		t.Fatal("expected error with wrong API key")
	}
}

func TestListEnvironmentsPaging(t *testing.T) {
	c := mockServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/environments/list" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("pageNum") == "1" {
			_, _ = w.Write([]byte(`{"success":true,"data":{"total":2,"rows":[{
				"browserId":3240519,"profileName":"105923","profileId":"mu7yr32yQ9","groupId":1059,"groupName":"ysbrowser",
				"tabs":"https://www.ysbrowser.com/","browserType":1,"browserVersion":139,"osName":1,"osVersion":15,
				"screenResolution":"1920x1080","canvasEnabled":1,"webglEnabled":0,"audioEnabled":1,"fontEnabled":0,
				"hardwareConcurrency":0,"deviceMemory":0,"webrtcEnabled":1,
				"proxyConfig":"{\"password\":\"ysbrowser\",\"port\":3000,\"proxyType\":\"http\",\"host\":\"us.1024proxy.io\",\"proxyMode\":\"batch\",\"username\":\"u\"}",
				"status":0,"groupName":"ysbrowser","createTime":"2025-09-19 13:45:14"}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"total":2,"rows":[{
			"browserId":3240520,"profileName":"105924","profileId":"abc","groupId":1059,"groupName":"ysbrowser",
			"browserType":1,"browserVersion":"148","osName":0,"osVersion":11,"proxyConfig":"{}","status":1,"createTime":"2025-09-19 13:45:14"}]}}`))
	})
	envs, err := c.ListAllEnvironments(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(envs) != 2 {
		t.Fatalf("want 2 environments, got %d", len(envs))
	}
	first := envs[0]
	if first.BrowserID != 3240519 || string(first.BrowserVersion) != "139" {
		t.Fatalf("unexpected env: %+v", first)
	}
	if string(envs[1].BrowserVersion) != "148" {
		t.Fatalf("string browserVersion not parsed: %q", envs[1].BrowserVersion)
	}
	pc, err := ParseProxyConfig(first.ProxyConfig)
	if err != nil || pc.Host != "us.1024proxy.io" || pc.Port != 3000 || pc.ProxyMode != "batch" {
		t.Fatalf("proxy config: %+v err %v", pc, err)
	}
	req := OpenBrowserRequest(first)
	if req.BrowserVersion != "139" || req.OSName != 1 || req.ProxyConfig == "" || req.Tabs == "" {
		t.Fatalf("open request: %+v", req)
	}
}

func TestAddDeleteOpenClose(t *testing.T) {
	var gotAdd []AddEnvironmentRequest
	var gotOpen OpenRequest
	var deleted map[string][]string
	c := mockServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/environments/add":
			if err := json.NewDecoder(r.Body).Decode(&gotAdd); err != nil {
				t.Errorf("decode add: %v", err)
			}
			_, _ = w.Write([]byte(`{"success":true,"data":null,"message":"操作成功"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/environments/del":
			_ = json.NewDecoder(r.Body).Decode(&deleted)
			_, _ = w.Write([]byte(`{"success":true,"data":null,"message":"操作成功"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/browser/open":
			if err := json.NewDecoder(r.Body).Decode(&gotOpen); err != nil {
				t.Errorf("decode open: %v", err)
			}
			_, _ = w.Write([]byte(`{"success":true,"message":"浏览器启动成功","ipInfo":{"ip":"86.133.133.88","country_code":"GB","city":"London"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/browser/close/3240519":
			_, _ = w.Write([]byte(`{"success":true,"message":"浏览器已关闭"}`))
		case r.URL.Path == "/api/proxies/test":
			_, _ = w.Write([]byte(`{"success":true,"ip":"149.40.62.17","ipInfo":{"ip":"149.40.62.17","country_code":"US","city":"Seattle"},"proxyUrl":"http://u:p@h:1"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()

	pc := ProxyConfig{ProxyMode: "batch", ProxyType: "http", Host: "proxy.test", Port: 8080, Username: "u", Password: "p"}
	err := c.AddEnvironments(ctx, []AddEnvironmentRequest{{
		GroupID: 1059, BrowserType: 1, Browsers: "chrome_139", OS: "Windows 11", Resolutions: "1920x1080",
		WebRTC: 1, Canvas: 1, WebGL: 0, Audio: 1, FontMode: "default", ProxyConfig: pc.String(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotAdd) != 1 || gotAdd[0].Browsers != "chrome_139" || !strings.Contains(gotAdd[0].ProxyConfig, `"host":"proxy.test"`) {
		t.Fatalf("add payload: %+v", gotAdd)
	}

	ip, err := c.OpenBrowser(ctx, OpenRequest{
		BrowserID: 3240519, ProfileName: "p", ProfileID: "id", BrowserVersion: "139",
		OSName: 0, OSVersion: 11, ProxyConfig: pc.String(), Tabs: "https://example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ip == nil || ip.IP != "86.133.133.88" || ip.CountryCode != "GB" {
		t.Fatalf("ip info: %+v", ip)
	}
	if gotOpen.BrowserID != 3240519 || gotOpen.ProfileID != "id" {
		t.Fatalf("open payload: %+v", gotOpen)
	}

	if err := c.CloseBrowser(ctx, 3240519); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteEnvironments(ctx, []string{"3240519"}); err != nil {
		t.Fatal(err)
	}
	if len(deleted["browserIds"]) != 1 || deleted["browserIds"][0] != "3240519" {
		t.Fatalf("delete payload: %+v", deleted)
	}

	res, err := c.TestProxy(ctx, "proxy.test", 8080, "u", "p")
	if err != nil {
		t.Fatal(err)
	}
	if res.IP != "149.40.62.17" || res.IPInfo.City != "Seattle" {
		t.Fatalf("proxy test result: %+v", res)
	}
}

func TestOpenBrowserFailureMessage(t *testing.T) {
	c := mockServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"message":"Proxy verification failed."}`))
	})
	_, err := c.OpenBrowser(context.Background(), OpenRequest{BrowserID: 1, ProfileID: "x"})
	if err == nil || !strings.Contains(err.Error(), "Proxy verification failed") {
		t.Fatalf("want proxy verification error, got %v", err)
	}
}

func TestTimeoutAndUnreachable(t *testing.T) {
	c := NewClient("k")
	c.BaseURL = "http://127.0.0.1:1"
	if _, err := c.Status(context.Background()); err == nil {
		t.Fatal("expected unreachable error")
	}
}

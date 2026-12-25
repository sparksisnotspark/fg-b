package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"fg-b/internal/apitypes"
)

func TestBuildCLIArgs(t *testing.T) {
	row := envRow{
		ProfileDir:      `D:\YSbrowser\profiles\shop-1`,
		FPSeed:          "seed-1",
		Timezone:        "Asia/Shanghai",
		Lang:            "zh-CN",
		AcceptLang:      "zh-CN,zh",
		BrowserVersion:  "148",
		PlatformVersion: "15.0.0",
		Tabs:            "https://a.example.com\nhttps://b.example.com",
		ExtraArgs:       `--window-size=1280,800 "--user-agent=My Browser"`,
	}
	proxy := &apitypes.Proxy{Type: "http", Host: "us.proxy.test", Port: 8080, Username: "u", Password: "p"}
	args := buildCLIArgs(row, proxy)

	for _, want := range []string{
		`--user-data-dir=D:\YSbrowser\profiles\shop-1`,
		"--fpseed=seed-1",
		"--timezone=Asia/Shanghai",
		"--lang=zh-CN",
		"--accept-lang=zh-CN,zh",
		"--chrome-version=148",
		"--platformversion=15.0.0",
		defaultWebRTCPolicyArg,
		defaultWebRTCProxyPolicyArg,
		"--proxy-server=http://us.proxy.test:8080",
		"--proxy-auth=u:p",
		"https://a.example.com",
		"https://b.example.com",
		"--window-size=1280,800",
		"--user-agent=My Browser",
	} {
		if !slices.Contains(args, want) {
			t.Errorf("missing arg %q in %v", want, args)
		}
	}
	for _, a := range args {
		if strings.Contains(strings.ToLower(a), "api-key") {
			t.Errorf("CLI args must not contain an API key: %q", a)
		}
	}

	// No proxy: no proxy flags at all.
	noProxy := buildCLIArgs(envRow{ProfileDir: "/p", FPSeed: "s"}, nil)
	for _, a := range noProxy {
		if strings.HasPrefix(a, "--proxy-") {
			t.Errorf("unexpected proxy arg without proxy: %q", a)
		}
	}

	// SOCKS5 proxy uses the socks5 scheme and omits auth without credentials.
	socks := buildCLIArgs(envRow{ProfileDir: "/p"}, &apitypes.Proxy{Type: "socks5", Host: "::1", Port: 1080})
	if !slices.Contains(socks, "--proxy-server=socks5://[::1]:1080") {
		t.Errorf("bad socks5 proxy arg: %v", socks)
	}
	for _, a := range socks {
		if strings.HasPrefix(a, "--proxy-auth") {
			t.Errorf("unexpected proxy auth without credentials: %q", a)
		}
	}

	// WebRTC leak protection is on by default and can be overridden explicitly
	// through extra launch flags. YSbrowser's fail-closed proxy policy is only
	// added when an effective proxy (or local relay) is used.
	if !slices.Contains(noProxy, defaultWebRTCPolicyArg) {
		t.Errorf("default WebRTC protection missing without proxy: %v", noProxy)
	}
	if slices.Contains(noProxy, defaultWebRTCProxyPolicyArg) || slices.Contains(noProxy, "--webrtc-ip-policy=proxy") {
		t.Errorf("proxy-only WebRTC policy should be omitted without proxy: %v", noProxy)
	}
	override := buildCLIArgs(envRow{ProfileDir: "/p", ExtraArgs: "--webrtc-ip-handling-policy=default"}, proxy)
	if slices.Contains(override, defaultWebRTCPolicyArg) {
		t.Errorf("default WebRTC protection should be omitted when overridden: %v", override)
	}
	if !slices.Contains(override, "--webrtc-ip-handling-policy=default") {
		t.Errorf("WebRTC override missing: %v", override)
	}
	if !slices.Contains(override, defaultWebRTCProxyPolicyArg) {
		t.Errorf("proxy policy should still default when only native policy is overridden: %v", override)
	}
	proxyOverride := buildCLIArgs(envRow{ProfileDir: "/p", ExtraArgs: "--webrtc-ip-policy=disabled"}, proxy)
	if slices.Contains(proxyOverride, defaultWebRTCProxyPolicyArg) {
		t.Errorf("proxy-only WebRTC policy should be omitted when overridden: %v", proxyOverride)
	}
	if !slices.Contains(proxyOverride, "--webrtc-ip-policy=disabled") || !slices.Contains(proxyOverride, defaultWebRTCPolicyArg) {
		t.Errorf("proxy WebRTC override result unexpected: %v", proxyOverride)
	}
	if err := validateExtraArgs("--webrtc-ip-handling-policy=default"); err != nil {
		t.Errorf("WebRTC override should be allowed in extra args: %v", err)
	}
	if err := validateExtraArgs("--webrtc-ip-policy=disabled"); err != nil {
		t.Errorf("--webrtc-ip-policy override should be allowed in extra args: %v", err)
	}

	if !slices.Contains(args, "--remote-debugging-port=0") {
		t.Fatalf("missing loopback CDP: %v", args)
	}
	for _, flag := range []string{"--remote-debugging-port=9222", "--remote-debugging-address=0.0.0.0", "--remote-debugging-pipe"} {
		if validateExtraArgs(flag) == nil {
			t.Errorf("CDP override accepted: %s", flag)
		}
	}

}

func TestBuildCLIArgsWithGlobalLaunchConfig(t *testing.T) {
	row := envRow{ProfileDir: "/p", Tabs: "https://a.example.com"}
	args := buildCLIArgsWithConfig(row, nil, launchFlags{disableImages: true, startURL: "https://ipinfo.io/json"})
	if !slices.Contains(args, "--blink-settings=imagesEnabled=false") {
		t.Fatalf("missing disable-images flag: %v", args)
	}
	ai, ui := slices.Index(args, "https://a.example.com"), slices.Index(args, "https://ipinfo.io/json")
	if ai < 0 || ui < 0 || ui < ai {
		t.Fatalf("startup URL should be appended after environment tabs: %v", args)
	}
	// The startup URL is not duplicated when the environment already opens it.
	dup := buildCLIArgsWithConfig(envRow{ProfileDir: "/p", Tabs: "https://ipinfo.io/json"}, nil,
		launchFlags{startURL: " https://ipinfo.io/json "})
	n := 0
	for _, a := range dup {
		if a == "https://ipinfo.io/json" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("startup URL duplicated: %v", dup)
	}
	// Without global config no global flags appear.
	plain := buildCLIArgsWithConfig(row, nil, launchFlags{})
	if slices.Contains(plain, "--blink-settings=imagesEnabled=false") || slices.Contains(plain, "https://ipinfo.io/json") {
		t.Fatalf("unexpected global flags: %v", plain)
	}
}

func TestWaitForDevToolsActivePort(t *testing.T) {
	start := time.Now()
	if _, err := waitForDevToolsActivePort(t.TempDir(), 120*time.Millisecond); err == nil {
		t.Fatal("waitForDevToolsActivePort succeeded without a file")
	} else if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("timeout returned early after %v", elapsed)
	}

	dir := t.TempDir()
	go func() {
		time.Sleep(80 * time.Millisecond)
		_ = os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte("41234\n/devtools/browser/abc-123\n"), 0o600)
	}()
	info, err := waitForDevToolsActivePort(dir, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if info.Port != 41234 || info.WS != "ws://127.0.0.1:41234/devtools/browser/abc-123" || info.HTTP != "127.0.0.1:41234" {
		t.Fatalf("unexpected CDP info: %+v", info)
	}
}

func TestProxyFormValuesCompositeAndDirect(t *testing.T) {
	a := newTestApp()
	a.pType.Set("http")
	a.pHost.Set("us.proxy.test")
	a.pPort.Set("8080")
	p, err := a.proxyFormValues()
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "us.proxy.test:8080" || p.Host != "us.proxy.test" || p.Port != 8080 {
		t.Fatalf("auto name failed: %+v", p)
	}

	// A pasted composite address fills type, host, port, account and password.
	p2, err := validateProxyForm("n", "http", "socks5://host.test:1080:u:p", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if p2.Type != "socks5" || p2.Host != "host.test" || p2.Port != 1080 || p2.Username != "u" || p2.Password != "p" {
		t.Fatalf("composite parse failed: %+v", p2)
	}

	// Direct connection is accepted for CLI environments.
	if got, ok := resolveCLIProxy(nil, directProxyLabel); !ok || got != nil {
		t.Fatalf("direct proxy rejected: got=%v ok=%v", got, ok)
	}
	if _, ok := resolveCLIProxy(nil, "missing"); ok {
		t.Fatalf("unknown proxy should fail")
	}
}

func TestValidateExtraArgs(t *testing.T) {
	for _, bad := range []string{
		"--user-data-dir=C:\\other",
		"--fpseed=override",
		"--proxy-server=http://1.2.3.4:80",
		"--proxy-auth=u:p",
		"--chrome-version=148",
		"--platformversion=15.0.0",
		`--window-size=800 "--proxy-auth=u:p"`,
	} {
		if err := validateExtraArgs(bad); err == nil {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
	for _, good := range []string{"", "--window-size=1280,800", "--disable-gpu --lang=en", `--window-size="1280,800"`} {
		if err := validateExtraArgs(good); err != nil {
			t.Errorf("unexpected error for %q: %v", good, err)
		}
	}
}

func TestValidVersionString(t *testing.T) {
	for _, good := range []string{"148", "148.0.0.0", "15.0.0", "154.0.7727.119"} {
		if !validVersionString(good) {
			t.Errorf("validVersionString(%q) = false", good)
		}
	}
	for _, bad := range []string{"", "abc", "148.", ".148", "148..0", "1.2.3.4.5", "148.0-beta", "1234567"} {
		if validVersionString(bad) {
			t.Errorf("validVersionString(%q) = true", bad)
		}
	}
}

func TestSplitArgsAndAcceptLang(t *testing.T) {
	got := splitArgs(`--a=1 "two words" 'three four' --b`)
	want := []string{"--a=1", "two words", "three four", "--b"}
	if !slices.Equal(got, want) {
		t.Fatalf("splitArgs = %v, want %v", got, want)
	}
	if acceptLangFor("zh-CN") != "zh-CN,zh" || acceptLangFor("en") != "en" || acceptLangFor("") != "" {
		t.Fatalf("acceptLangFor bad results")
	}
}

func TestMakeCLIProfileSpecAndDirs(t *testing.T) {
	root := t.TempDir()
	spec1, err := makeCLIProfileSpec("shop us/1", "", "", "", "https://a.com", "--window-size=1280,800", root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(spec1.ProfileID, "local-") || spec1.BrowserID <= 0 {
		t.Fatalf("bad ids: %+v", spec1)
	}
	if spec1.FPSeed == "" || len(spec1.FPSeed) != 16 {
		t.Fatalf("bad auto seed: %q", spec1.FPSeed)
	}
	if spec1.Timezone != "Asia/Shanghai" || spec1.Lang != "zh-CN" || spec1.AcceptLang != "zh-CN,zh" {
		t.Fatalf("bad defaults: %+v", spec1)
	}
	if !filepath.IsAbs(spec1.ProfileDir) || !strings.HasPrefix(spec1.ProfileDir, root) {
		t.Fatalf("profile dir not under root: %s", spec1.ProfileDir)
	}
	if base := filepath.Base(spec1.ProfileDir); !strings.HasPrefix(base, "shop-us-1-") {
		t.Fatalf("dir not sanitized: %s", base)
	}
	spec2, err := makeCLIProfileSpec("shop us/1", "seed-x", "", "", "", "", root)
	if err != nil {
		t.Fatal(err)
	}
	if spec2.ProfileID == spec1.ProfileID || spec2.ProfileDir == spec1.ProfileDir {
		t.Fatalf("profiles collide: %+v vs %+v", spec1, spec2)
	}
	if spec2.FPSeed != "seed-x" {
		t.Fatalf("explicit seed lost: %q", spec2.FPSeed)
	}
	if _, err := makeCLIProfileSpec("x", "", "", "", "", "--user-data-dir=/evil", root); err == nil {
		t.Fatalf("managed arg must be rejected")
	}

	if err := ensureProfileDir(spec1.ProfileDir); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(spec1.ProfileDir); err != nil || !st.IsDir() {
		t.Fatalf("profile dir not created: %v", err)
	}
	removed, err := removeProfileDir(root, spec1.ProfileDir)
	if err != nil || !removed {
		t.Fatalf("removeProfileDir failed: removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(spec1.ProfileDir); !os.IsNotExist(err) {
		t.Fatalf("profile dir still exists")
	}

	// Outside the profiles root must never be removed.
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	removed, err = removeProfileDir(root, outside)
	if err != nil || removed {
		t.Fatalf("outside dir must not be removed: removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("outside file deleted: %v", err)
	}
}

func TestLookupProxyExitThroughHTTPProxy(t *testing.T) {
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:pass"))
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Proxy-Authorization")
		if r.URL.Host != "ip-api.com" {
			t.Errorf("unexpected target host through proxy: %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success", "query": "203.0.113.9", "countryCode": "US",
			"regionName": "Washington", "city": "Seattle",
		})
	}))
	defer srv.Close()

	host, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	info, err := lookupProxyExit(context.Background(), apitypes.Proxy{
		Type: "http", Host: host, Port: port, Username: "user", Password: "pass",
	})
	if err != nil {
		t.Fatalf("lookupProxyExit: %v", err)
	}
	if gotAuth != wantAuth {
		t.Fatalf("proxy auth header = %q, want %q", gotAuth, wantAuth)
	}
	if info.IP != "203.0.113.9" || info.Location != "Seattle, Washington, US" {
		t.Fatalf("unexpected exit info: %+v", info)
	}

	// Upstream error status from ip-api is surfaced.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"fail","message":"reserved range"}`))
	}))
	defer bad.Close()
	bh, bp, _ := net.SplitHostPort(strings.TrimPrefix(bad.URL, "http://"))
	bpNum, _ := strconv.Atoi(bp)
	if _, err := lookupProxyExit(context.Background(), apitypes.Proxy{Type: "http", Host: bh, Port: bpNum}); err == nil || !strings.Contains(err.Error(), "reserved range") {
		t.Fatalf("expected upstream failure, got %v", err)
	}
}

package browser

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

	"fg-b/internal/apitypes"
)

func TestBuildCLIArgs(t *testing.T) {
	row := EnvSpec{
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
	args := BuildCLIArgs(row, proxy)

	for _, want := range []string{
		`--user-data-dir=D:\YSbrowser\profiles\shop-1`,
		"--fpseed=seed-1",
		"--timezone=Asia/Shanghai",
		"--lang=zh-CN",
		"--accept-lang=zh-CN,zh",
		"--chrome-version=148",
		"--platformversion=15.0.0",
		DefaultWebRTCPolicyArg,
		DefaultWebRTCProxyPolicyArg,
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
	noProxy := BuildCLIArgs(EnvSpec{ProfileDir: "/p", FPSeed: "s"}, nil)
	for _, a := range noProxy {
		if strings.HasPrefix(a, "--proxy-") {
			t.Errorf("unexpected proxy arg without proxy: %q", a)
		}
	}

	// SOCKS5 proxy uses the socks5 scheme and omits auth without credentials.
	socks := BuildCLIArgs(EnvSpec{ProfileDir: "/p"}, &apitypes.Proxy{Type: "socks5", Host: "::1", Port: 1080})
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
	if !slices.Contains(noProxy, DefaultWebRTCPolicyArg) {
		t.Errorf("default WebRTC protection missing without proxy: %v", noProxy)
	}
	if slices.Contains(noProxy, DefaultWebRTCProxyPolicyArg) || slices.Contains(noProxy, "--webrtc-ip-policy=proxy") {
		t.Errorf("proxy-only WebRTC policy should be omitted without proxy: %v", noProxy)
	}
	override := BuildCLIArgs(EnvSpec{ProfileDir: "/p", ExtraArgs: "--webrtc-ip-handling-policy=default"}, proxy)
	if slices.Contains(override, DefaultWebRTCPolicyArg) {
		t.Errorf("default WebRTC protection should be omitted when overridden: %v", override)
	}
	if !slices.Contains(override, "--webrtc-ip-handling-policy=default") {
		t.Errorf("WebRTC override missing: %v", override)
	}
	if !slices.Contains(override, DefaultWebRTCProxyPolicyArg) {
		t.Errorf("proxy policy should still default when only native policy is overridden: %v", override)
	}
	proxyOverride := BuildCLIArgs(EnvSpec{ProfileDir: "/p", ExtraArgs: "--webrtc-ip-policy=disabled"}, proxy)
	if slices.Contains(proxyOverride, DefaultWebRTCProxyPolicyArg) {
		t.Errorf("proxy-only WebRTC policy should be omitted when overridden: %v", proxyOverride)
	}
	if !slices.Contains(proxyOverride, "--webrtc-ip-policy=disabled") || !slices.Contains(proxyOverride, DefaultWebRTCPolicyArg) {
		t.Errorf("proxy WebRTC override result unexpected: %v", proxyOverride)
	}
	if err := ValidateExtraArgs("--webrtc-ip-handling-policy=default"); err != nil {
		t.Errorf("WebRTC override should be allowed in extra args: %v", err)
	}
	if err := ValidateExtraArgs("--webrtc-ip-policy=disabled"); err != nil {
		t.Errorf("--webrtc-ip-policy override should be allowed in extra args: %v", err)
	}

	if !slices.Contains(args, "--remote-debugging-port=0") {
		t.Fatalf("missing loopback CDP: %v", args)
	}
	for _, flag := range []string{"--remote-debugging-port=9222", "--remote-debugging-address=0.0.0.0", "--remote-debugging-pipe"} {
		if ValidateExtraArgs(flag) == nil {
			t.Errorf("CDP override accepted: %s", flag)
		}
	}

}

func TestBuildCLIArgsWithGlobalLaunchConfig(t *testing.T) {
	row := EnvSpec{ProfileDir: "/p", Tabs: "https://a.example.com"}
	args := BuildCLIArgsWithConfig(row, nil, LaunchFlags{DisableImages: true, StartURL: "https://ipinfo.io/json"})
	if !slices.Contains(args, "--blink-settings=imagesEnabled=false") {
		t.Fatalf("missing disable-images flag: %v", args)
	}
	ai, ui := slices.Index(args, "https://a.example.com"), slices.Index(args, "https://ipinfo.io/json")
	if ai < 0 || ui < 0 || ui < ai {
		t.Fatalf("startup URL should be appended after environment tabs: %v", args)
	}
	// The startup URL is not duplicated when the environment already opens it.
	dup := BuildCLIArgsWithConfig(EnvSpec{ProfileDir: "/p", Tabs: "https://ipinfo.io/json"}, nil,
		LaunchFlags{StartURL: " https://ipinfo.io/json "})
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
	plain := BuildCLIArgsWithConfig(row, nil, LaunchFlags{})
	if slices.Contains(plain, "--blink-settings=imagesEnabled=false") || slices.Contains(plain, "https://ipinfo.io/json") {
		t.Fatalf("unexpected global flags: %v", plain)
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
		`-user-data-dir=C:\other`,
		`--user_data_dir=C:\other`,
		`--User_Data_Dir=C:\other`,
		`/user-data-dir=C:\other`,
		`-proxy-server http://1.2.3.4:80`,
		`--proxy_server=http://1.2.3.4:80`,
		`--REMOTE_DEBUGGING_PORT=9222`,
		`-fpseed=abc`,
		`--chrome_version=154`,
		`--platform_version=15`,
	} {
		if err := ValidateExtraArgs(bad); err == nil {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
	for _, good := range []string{"", "--window-size=1280,800", "--disable-gpu --lang=en", `--window-size="1280,800"`, "--webrtc-ip-handling-policy=default"} {
		if err := ValidateExtraArgs(good); err != nil {
			t.Errorf("unexpected error for %q: %v", good, err)
		}
	}
}

func TestWebRTCOverrideSpellingVariants(t *testing.T) {
	if !HasWebRTCPolicyOverride([]string{"-webrtc_ip_handling_policy=default"}) {
		t.Fatal("single-dash underscore WebRTC policy override not recognized")
	}
	if !HasWebRTCProxyPolicyOverride([]string{"/WEBRTC_IP_POLICY=disabled"}) {
		t.Fatal("slash uppercase WebRTC proxy policy override not recognized")
	}
	args := BuildCLIArgs(EnvSpec{ProfileDir: "/p", ExtraArgs: "-webrtc_ip_handling_policy=default -webrtc_ip_policy=disabled"},
		&apitypes.Proxy{Type: "http", Host: "127.0.0.1", Port: 8080})
	if slices.Contains(args, DefaultWebRTCPolicyArg) || slices.Contains(args, DefaultWebRTCProxyPolicyArg) {
		t.Fatalf("default WebRTC flags appended despite variant override: %v", args)
	}
}

func TestValidateTabsAndProfileSpecTabs(t *testing.T) {
	if err := ValidateTabs("https://a.example.com\nhttp://b.example.com:8080/x?q=1, https://c.example.com"); err != nil {
		t.Fatalf("valid tabs rejected: %v", err)
	}
	if err := ValidateTabs(""); err != nil {
		t.Fatalf("empty tabs rejected: %v", err)
	}
	for _, bad := range []string{
		"--remote-debugging-address=0.0.0.0",
		"https://ok.example --no-sandbox",
		"javascript:alert(1)",
		"file:///C:/Windows/win.ini",
		"not-a-url",
		"-https://evil.example",
	} {
		if err := ValidateTabs(bad); err == nil {
			t.Errorf("expected tabs %q to be rejected", bad)
		}
	}
	if _, err := MakeCLIProfileSpec("shop", "", "", "", "--proxy-server=http://evil", "", t.TempDir()); err == nil {
		t.Fatal("MakeCLIProfileSpec accepted switch in tabs")
	}
}

func TestValidVersionString(t *testing.T) {
	for _, good := range []string{"148", "148.0.0.0", "15.0.0", "154.0.7727.119"} {
		if !ValidVersionString(good) {
			t.Errorf("ValidVersionString(%q) = false", good)
		}
	}
	for _, bad := range []string{"", "abc", "148.", ".148", "148..0", "1.2.3.4.5", "148.0-beta", "1234567"} {
		if ValidVersionString(bad) {
			t.Errorf("ValidVersionString(%q) = true", bad)
		}
	}
}

func TestSplitArgsAndAcceptLang(t *testing.T) {
	got := SplitArgs(`--a=1 "two words" 'three four' --b`)
	want := []string{"--a=1", "two words", "three four", "--b"}
	if !slices.Equal(got, want) {
		t.Fatalf("SplitArgs = %v, want %v", got, want)
	}
	if AcceptLangFor("zh-CN") != "zh-CN,zh" || AcceptLangFor("en") != "en" || AcceptLangFor("") != "" {
		t.Fatalf("AcceptLangFor bad results")
	}
}

func TestMakeCLIProfileSpecAndDirs(t *testing.T) {
	root := t.TempDir()
	spec1, err := MakeCLIProfileSpec("shop us/1", "", "", "", "https://a.com", "--window-size=1280,800", root)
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
	spec2, err := MakeCLIProfileSpec("shop us/1", "seed-x", "", "", "", "", root)
	if err != nil {
		t.Fatal(err)
	}
	if spec2.ProfileID == spec1.ProfileID || spec2.ProfileDir == spec1.ProfileDir {
		t.Fatalf("profiles collide: %+v vs %+v", spec1, spec2)
	}
	if spec2.FPSeed != "seed-x" {
		t.Fatalf("explicit seed lost: %q", spec2.FPSeed)
	}
	if _, err := MakeCLIProfileSpec("x", "", "", "", "", "--user-data-dir=/evil", root); err == nil {
		t.Fatalf("managed arg must be rejected")
	}

	if err := EnsureProfileDir(spec1.ProfileDir); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(spec1.ProfileDir); err != nil || !st.IsDir() {
		t.Fatalf("profile dir not created: %v", err)
	}
	removed, err := RemoveProfileDir(root, spec1.ProfileDir)
	if err != nil || !removed {
		t.Fatalf("RemoveProfileDir failed: removed=%v err=%v", removed, err)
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
	removed, err = RemoveProfileDir(root, outside)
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
	info, err := LookupProxyExit(context.Background(), apitypes.Proxy{
		Type: "http", Host: host, Port: port, Username: "user", Password: "pass",
	})
	if err != nil {
		t.Fatalf("LookupProxyExit: %v", err)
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
	if _, err := LookupProxyExit(context.Background(), apitypes.Proxy{Type: "http", Host: bh, Port: bpNum}); err == nil || !strings.Contains(err.Error(), "reserved range") {
		t.Fatalf("expected upstream failure, got %v", err)
	}
}

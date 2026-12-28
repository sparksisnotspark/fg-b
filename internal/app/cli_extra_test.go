package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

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

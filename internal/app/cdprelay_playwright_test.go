package app

import (
	"context"
	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	fgcfg "fg-b/internal/config"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Opt-in smoke test. Uses two disposable headless profiles and no external pages.
func TestSharedCDPPlaywright(t *testing.T) {
	exe := os.Getenv("FGB_TEST_CHROME")
	if exe == "" {
		t.Skip("set FGB_TEST_CHROME and install Python Playwright")
	}
	fgcfg.SetDirOverride(t.TempDir())
	defer func() { fgcfg.SetDirOverride("") }()
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	a.snapshotUser(apitypes.User{YSPath: exe})
	manual := envRow{RecordID: 1, Mode: "cli", ProfileDir: t.TempDir()}
	a.snapshotEnvs([]envRow{manual, {RecordID: 2, Mode: "cli", ProfileDir: t.TempDir()}})
	a.startProc = func(path string, args []string) (browser.BrowserProcess, error) {
		return browser.StartOSProcess(path, append([]string{"--headless=new", "--disable-background-networking", "--no-default-browser-check"}, args...))
	}
	defer a.stopAllProcesses()
	// Start one environment through the desktop path before enabling the API.
	if _, err := a.launchCLIProcess(manual, exe, nil); err != nil {
		t.Fatal(err)
	}
	key := newBuiltinAPIKey()
	base, err := a.startBuiltinAPIServer("127.0.0.1", 0, key)
	if err != nil {
		t.Fatal(err)
	}
	defer a.stopBuiltinAPIServer()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python", "-B", "-c", `
import sys,os,json,urllib.request as u
from playwright.sync_api import sync_playwright,Error
base=sys.argv[1]
def endpoint(i,method='open'):
    req=u.Request(base+'/api/browser/'+method,json.dumps({'environmentId':i}).encode(),{'X-API-Key':os.environ['TEST_API_KEY'],'Content-Type':'application/json'})
    with u.build_opener(u.ProxyHandler({})).open(req,timeout=20) as r:
        data=json.load(r)
    assert data['ws'].startswith('ws://'+base.split('//')[1]+'/cdp/')
    return data
with sync_playwright() as p:
    first,second=endpoint(1,'connect'),endpoint(2)
    connect=p.chromium.connect_over_cdp
    a=connect(first['ws'],timeout=5000)
    b=connect('http://'+second['http'],timeout=5000)
    x,y=[browser.contexts[0].new_page() for browser in (a,b)]
    x.set_content('<title>one</title>one')
    y.set_content('<title>two</title>two')
    assert x.title()=='one' and y.title()=='two'
    assert x.screenshot()!=y.screenshot()
    try: connect(first['ws'],timeout=3000)
    except Error as e: assert '404' in str(e)
    else: raise AssertionError('ticket accepted twice')
    a.close()
    a=connect(endpoint(1,'connect')['ws'],timeout=5000)
    assert 'one' in [page.title() for page in a.contexts[0].pages]
    assert y.title()=='two'
`, base)
	cmd.Env = append(os.Environ(), "TEST_API_KEY="+key)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

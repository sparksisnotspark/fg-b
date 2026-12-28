package app

import (
	"context"
	"net"
	"net/http"
	"strconv"

	"fg-b/internal/browser"
	"fg-b/internal/browserapi"
	"fg-b/internal/cdprelay"
	fgcfg "fg-b/internal/config"
)

func (c *builtinAPIController) cdpManager() *cdprelay.Manager {
	c.cdpOnce.Do(func() {
		c.cdp = cdprelay.NewManager()
	})
	return c.cdp
}

func (c *builtinAPIController) issueCDP(ctx context.Context, host string, owner int64, target browser.CDPInfo) browserapi.CDPInfo {
	addr := ctx.Value(http.LocalAddrContextKey).(*net.TCPAddr)
	authority := net.JoinHostPort(fgcfg.CDPExposedHost(c.app.builtinAPI.BindHost(), host), strconv.Itoa(addr.Port))
	base := authority + "/cdp/"
	wsBase := "ws://" + base
	relayTarget := cdprelay.Target{Port: target.Port, WS: target.WS, HTTP: target.HTTP, Path: target.Path}
	token, ws := c.cdpManager().Issue(owner, relayTarget, wsBase)
	return browserapi.CDPInfo{
		WS:        ws,
		CDPUrl:    ws,
		HTTP:      base + token,
		DebugPort: addr.Port,
	}
}

func (c *builtinAPIController) ServeCDP(w http.ResponseWriter, r *http.Request) {
	c.cdpManager().Serve(w, r, func(owner int64) (cdprelay.Target, bool) {
		current, live := c.app.procs.GetCDP(owner)
		if !live {
			return cdprelay.Target{}, false
		}
		return cdprelay.Target{Port: current.Port, WS: current.WS, HTTP: current.HTTP, Path: current.Path}, true
	})
}

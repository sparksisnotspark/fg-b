package app

import (
	"context"
	"errors"

	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	"fg-b/internal/proxy"
	"fg-b/locales"
)

// lookupChainExit queries the exit IP through the proxy chain by starting an
// ephemeral local relay and asking through it.
func lookupChainExit(ctx context.Context, inner, outer *apitypes.Proxy) (browser.ProxyExitInfo, error) {
	rl, err := proxy.StartLocalRelay(inner, outer)
	if err != nil {
		return browser.ProxyExitInfo{}, errors.New(locales.CliProxyConnectFailed(err.Error()))
	}
	defer rl.Close()
	return browser.LookupProxyExit(ctx, apitypes.Proxy{Type: "socks5", Host: "127.0.0.1", Port: rl.Port()})
}

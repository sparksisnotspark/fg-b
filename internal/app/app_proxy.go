package app

import (
	"context"
	"errors"
	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	"fg-b/locales"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *App) openNewProxyDialog() {
	a.editingProxyID = 0
	a.proxyDialogTitle.Set(locales.ProxyDialogAdd())
	a.proxyError.Set("")
	a.proxyTestResult.Set("")
	a.pCheckDup.Set(true)
	a.pName.Set("")
	a.pLink.Set("")
	a.pType.Set("http")
	a.pHost.Set("")
	a.pPort.Set("8080")
	a.pUser.Set("")
	a.pPass.Set("")
	a.pRemark.Set("")
	a.showProxyDialog.Set(true)
}

func (a *App) openEditProxyDialog(p apitypes.Proxy) {
	a.editingProxyID = p.ID
	a.proxyDialogTitle.Set(locales.ProxyDialogEdit())
	a.proxyError.Set("")
	a.proxyTestResult.Set("")
	a.pCheckDup.Set(true)
	a.pName.Set(p.Name)
	a.pLink.Set("")
	a.pType.Set(p.Type)
	a.pHost.Set(p.Host)
	a.pPort.Set(strconv.Itoa(p.Port))
	a.pUser.Set(p.Username)
	a.pPass.Set(p.Password)
	a.pRemark.Set(p.Remark)
	a.showProxyDialog.Set(true)
}

func proxyPortValid(port string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(port))
	return err == nil && n >= 1 && n <= 65535
}

// parseProxyLink extracts proxy fields from a pasted link. It accepts
// "scheme://user:pass@host:port" and "scheme://host:port:user:pass", with the
// scheme optional for the userinfo form. typ is empty when no scheme is given.
func parseProxyLink(raw string) (typ, host, port, user, pass string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", "", "", "", false
	}
	if i := strings.Index(s, "://"); i > 0 {
		switch strings.ToLower(strings.TrimSpace(s[:i])) {
		case "http", "https":
			typ = "http"
		case "socks5", "socks5h", "socks":
			typ = "socks5"
		default:
			return "", "", "", "", "", false
		}
		s = strings.TrimSpace(s[i+3:])
	}
	if s == "" {
		return "", "", "", "", "", false
	}
	if at := strings.LastIndex(s, "@"); at >= 0 {
		info, hostport := s[:at], s[at+1:]
		if u, p, has := strings.Cut(info, ":"); has {
			user, pass = u, p
		} else {
			user = info
		}
		if dec, err := url.PathUnescape(user); err == nil {
			user = dec
		}
		if dec, err := url.PathUnescape(pass); err == nil {
			pass = dec
		}
		h, p, err := net.SplitHostPort(hostport)
		if err != nil || !proxyPortValid(p) {
			return "", "", "", "", "", false
		}
		return typ, strings.Trim(h, "[]"), p, user, pass, true
	}
	parts := strings.SplitN(s, ":", 4)
	if len(parts) < 2 || !proxyPortValid(parts[1]) {
		return "", "", "", "", "", false
	}
	host = parts[0]
	port = parts[1]
	if len(parts) >= 3 {
		user = parts[2]
	}
	if len(parts) >= 4 {
		pass = parts[3]
	}
	return typ, host, port, user, pass, true
}

// applyProxyLink fills the proxy dialog fields from the pasted link.
func (a *App) applyProxyLink() {
	typ, host, port, user, pass, ok := parseProxyLink(a.pLink.Get())
	if !ok {
		return
	}
	if typ != "" {
		a.pType.Set(typ)
	}
	a.pHost.Set(host)
	a.pPort.Set(port)
	a.pUser.Set(user)
	a.pPass.Set(pass)
}

func validateProxyForm(name, typ, host, portStr, username, password, remark string) (apitypes.Proxy, error) {
	host = strings.TrimSpace(host)
	typ = strings.ToLower(strings.TrimSpace(typ))
	// Accept a pasted proxy link in the host field as well.
	if strings.Contains(host, "://") || strings.Contains(host, "@") || strings.Count(host, ":") >= 2 {
		if pt, ph, pp, pu, pw, ok := parseProxyLink(host); ok {
			if pt != "" {
				typ = pt
			}
			host = ph
			if strings.TrimSpace(portStr) == "" {
				portStr = pp
			}
			if strings.TrimSpace(username) == "" {
				username = pu
			}
			if password == "" {
				password = pw
			}
		}
	}
	p := apitypes.Proxy{
		Name: strings.TrimSpace(name), Type: typ, Host: host,
		Username: strings.TrimSpace(username), Password: password, Remark: strings.TrimSpace(remark),
	}
	if p.Name == "" {
		return p, errors.New(locales.ProxyErrName())
	}
	if p.Type != "http" && p.Type != "socks5" {
		return p, errors.New(locales.ProxyErrType())
	}
	if p.Host == "" {
		return p, errors.New(locales.ProxyErrHost())
	}
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if err != nil || port < 1 || port > 65535 {
		return p, errors.New(locales.ProxyErrPort())
	}
	p.Port = port
	return p, nil
}

// proxyFormValues validates the proxy dialog fields. An empty name falls back
// to "host:port", matching BitBrowser where proxies have no separate name.
func (a *App) proxyFormValues() (apitypes.Proxy, error) {
	rawName := strings.TrimSpace(a.pName.Peek())
	name := rawName
	if name == "" {
		name = locales.ProxyDefaultName()
	}
	p, err := validateProxyForm(name, a.pType.Peek(), a.pHost.Peek(), a.pPort.Peek(),
		a.pUser.Peek(), a.pPass.Peek(), a.pRemark.Peek())
	if err != nil {
		return p, err
	}
	if rawName == "" {
		p.Name = p.Host + ":" + strconv.Itoa(p.Port)
	}
	return p, nil
}

func (a *App) saveProxy(c *ui.Context) {
	p, err := a.proxyFormValues()
	if err != nil {
		a.proxyError.Set(err.Error())
		return
	}
	if a.pCheckDup.Peek() {
		for _, ex := range a.proxies.Peek() {
			if ex.ID == a.editingProxyID {
				continue
			}
			if strings.EqualFold(ex.Host, p.Host) && ex.Port == p.Port && strings.EqualFold(ex.Type, p.Type) {
				a.proxyError.Set(locales.ProxyErrDuplicate(ex.Host, strconv.Itoa(ex.Port)))
				return
			}
		}
	}
	a.proxyError.Set("")
	editID := a.editingProxyID
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		if editID > 0 {
			_, err = api.UpdateProxy(ctx, editID, p)
		} else {
			_, err = api.CreateProxy(ctx, p)
		}
		if err != nil {
			e := friendlyErr(err)
			c.Post(func() { a.proxyError.Set(e) })
			return
		}
		c.Post(func() {
			a.showProxyDialog.Set(false)
			a.editingProxyID = 0
			if editID > 0 {
				// Connection details changed: the previous test result is stale.
				a.proxyTestStateSignal(editID).Set(proxyTestState{})
				c.Toast(locales.ToastProxyUpdated())
			} else {
				c.Toast(locales.ToastProxyAdded())
			}
			a.refreshData(c)
		})
	})
}

// testProxyDraft checks the values currently typed into the proxy dialog
// without saving them first.
func (a *App) testProxyDraft(c *ui.Context) {
	p, err := a.proxyFormValues()
	if err != nil {
		a.proxyError.Set(err.Error())
		return
	}
	// Draft testing does not need a stored name; fall back to the host.
	if strings.TrimSpace(a.pName.Peek()) == "" {
		p.Name = p.Host
	}
	a.proxyError.Set("")
	a.testProxy(c, p)
}

func (a *App) testProxy(c *ui.Context, p apitypes.Proxy) {
	a.proxyTestResult.Set(locales.ProxyTesting(p.Name))
	if p.ID > 0 {
		a.proxyTestStateSignal(p.ID).Set(proxyTestState{Status: testStateTesting})
	}
	if a.mode() == "cli" {
		lookup := a.lookupExit
		lookupChain := a.lookupChain
		cfg, proxies := a.readLaunchSnapshot()
		outer, outerErr := resolveGlobalOuter(cfg, proxies)
		var stateSig *ui.Signal[proxyTestState]
		if p.ID > 0 {
			stateSig = a.proxyTestStateSignal(p.ID)
		}
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			var info browser.ProxyExitInfo
			var err error
			switch {
			case outerErr != nil:
				err = outerErr
			case outer != nil:
				info, err = lookupChain(ctx, &p, outer)
			default:
				info, err = lookup(ctx, p)
			}
			if err != nil {
				msg := friendlyErr(err)
				if stateSig != nil {
					c.Post(func() { stateSig.Set(proxyTestState{Status: testStateFail, Text: msg}) })
				}
				c.Post(func() {
					a.proxyTestResult.Set(locales.ProxyTestFail(p.Name, msg))
					c.Toast(locales.ToastProxyTestFailed(msg))
				})
				return
			}
			c.Post(func() {
				if stateSig != nil {
					stateSig.Set(proxyTestState{Status: testStateOK, Text: joinNonEmpty(info.IP, info.Location)})
				}
				txt := proxyTestSuccessText(p.Name, info.IP, info.Location)
				a.proxyTestResult.Set(txt)
				c.Toast(txt)
			})
		})
		return
	}
	apiKey := strings.TrimSpace(a.ysKey.Peek())
	if apiKey == "" {
		a.proxyTestResult.Set("")
		if p.ID > 0 {
			a.proxyTestStateSignal(p.ID).Set(proxyTestState{})
		}
		c.Toast(locales.ErrApiKeyMissing())
		return
	}
	factory := a.ysFactory
	var stateSig *ui.Signal[proxyTestState]
	if p.ID > 0 {
		stateSig = a.proxyTestStateSignal(p.ID)
	}
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		yc := factory(apiKey)
		res, err := yc.TestProxy(ctx, p.Host, p.Port, p.Username, p.Password)
		if err != nil {
			msg := friendlyErr(err)
			if stateSig != nil {
				c.Post(func() { stateSig.Set(proxyTestState{Status: testStateFail, Text: msg}) })
			}
			c.Post(func() {
				a.proxyTestResult.Set(locales.ProxyTestFail(p.Name, msg))
				c.Toast(locales.ToastProxyTestFailed(msg))
			})
			return
		}
		loc := joinNonEmpty(res.IPInfo.City, res.IPInfo.CountryCode)
		c.Post(func() {
			if stateSig != nil {
				stateSig.Set(proxyTestState{Status: testStateOK, Text: joinNonEmpty(res.IP, loc)})
			}
			txt := proxyTestSuccessText(p.Name, res.IP, loc)
			a.proxyTestResult.Set(txt)
			c.Toast(txt)
		})
	})
}

// --- group actions ---

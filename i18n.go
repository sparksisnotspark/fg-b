package main

import (
	"fg-b/locales"
)

// languageOptions are the values of the interface-language selector: ""
// follows the system, the others are catalog tags.
var languageOptions = []string{"", "zh-Hans", "en"}

// languageOptionLabel names a language option in the current interface
// language.
func (a *App) languageOptionLabel(tag string) string {
	switch tag {
	case "":
		return locales.LanguageSystem()
	case "en":
		return locales.LanguageEn()
	default:
		return locales.LanguageZhHans()
	}
}

// groupOptionLabel displays the "no group" sentinel in the current language
// while the env dialog keeps the sentinel as its value. Group labels are
// already user data and pass through unchanged.
func (a *App) groupOptionLabel(v string) string {
	if v == ungroupedLabel {
		return locales.UngroupedOption()
	}
	return v
}

// proxyOptionLabel displays the "direct" sentinel in the current language
// while the env dialog keeps the sentinel as its value.
func (a *App) proxyOptionLabel(v string) string {
	if v == directProxyLabel {
		return locales.DirectProxyOption()
	}
	return v
}

// proxyTestSuccessText formats the result line of a successful proxy test.
func proxyTestSuccessText(name, ip, loc string) string {
	switch {
	case ip == "":
		return locales.ProxyTestOK(name)
	case loc != "":
		return locales.ProxyTestOKIPLoc(name, ip, loc)
	default:
		return locales.ProxyTestOKIP(name, ip)
	}
}

// applyLanguageChoice applies the language chosen in a selector. MyGo's
// SetLocale persists the choice and rerenders the native UI in place.
func (a *App) applyLanguageChoice(tag string) {
	if a.localeSetter != nil {
		a.localeSetter(tag)
	}
	a.authError.Set("")
	a.settingsError.Set("")
	a.builtinAPIError.Set("")
	a.proxyTestResult.Set("")
}

// onLocaleChanged refreshes messages that were stored as strings (the
// YSBrowser status line and transient results) after the language changes.
func (a *App) onLocaleChanged() {
	a.uiCtxMu.RLock()
	c := a.uiCtx
	a.uiCtxMu.RUnlock()
	if c == nil {
		return
	}
	c.Post(func() {
		a.proxyTestResult.Set("")
		a.builtinAPIError.Set("")
		a.authError.Set("")
		if a.loggedIn.Peek() && !a.busy.Peek() {
			a.refreshData(c)
		}
	})
}

package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/ttyob/jeex-terminal/internal/security"
	"github.com/ttyob/jeex-terminal/internal/tailnet"
)

const httpCookieName = "jeex_terminal_session_http"
const httpCSRFCookieName = "jeex_terminal_csrf_http"
const legacyHTTPCookieName = "velin_session_http"
const legacyHTTPCSRFCookieName = "velin_csrf_http"

// Browsers share cookies across ports. Scope names to both the installation and
// the request authority, including its port, without setting a cookie Domain.
// The v2 namespace also leaves historical path and Secure cookies behind.
func (a *API) sessionCookieName(r *http.Request) string {
	if !a.cookieSecure(r) {
		return a.scopedCookieName(httpCookieName, r)
	}
	return a.scopedCookieName(cookieName, r)
}

func (a *API) csrfCookieName(r *http.Request) string {
	name := csrfCookieName
	if !a.cookieSecure(r) {
		name = httpCSRFCookieName
	}
	return a.scopedCookieName(name, r)
}

func (a *API) legacySessionCookieNames(r *http.Request) []string {
	if !a.cookieSecure(r) {
		return []string{a.scopedCookieName(legacyHTTPCookieName, r)}
	}
	return []string{a.scopedCookieName(legacyCookieName, r)}
}

func (a *API) legacyCSRFCookieNames(r *http.Request) []string {
	if !a.cookieSecure(r) {
		return []string{a.scopedCookieName(legacyHTTPCSRFCookieName, r)}
	}
	return []string{a.scopedCookieName(legacyCSRFCookieName, r)}
}

func (a *API) cookieSecure(r *http.Request) bool {
	// The Tailnet listener carries traffic inside WireGuard and has no TLS
	// terminator. Marking these cookies Secure would make login impossible.
	return a.cfg.CookieSecure && !tailnet.IsPlainHTTP(r.Context())
}

func (a *API) scopedCookieName(name string, r *http.Request) string {
	// Host is present on bootstrap, API and WebSocket requests alike. Do not use
	// Origin (absent on GET) or untrusted forwarded headers to select a scope.
	scope := a.cfg.DeploymentID + "\x00" + strings.ToLower(r.Host)
	return name + "_v2_" + security.TokenHash(scope)[:22]
}

func (a *API) sessionCookie(r *http.Request) (*http.Cookie, error) {
	if cookie, err := r.Cookie(a.sessionCookieName(r)); err == nil {
		return cookie, nil
	}
	for _, name := range a.legacySessionCookieNames(r) {
		if cookie, err := r.Cookie(name); err == nil {
			return cookie, nil
		}
	}
	return nil, http.ErrNoCookie
}

func (a *API) csrfCookie(r *http.Request) (*http.Cookie, error) {
	if cookie, err := r.Cookie(a.csrfCookieName(r)); err == nil {
		return cookie, nil
	}
	for _, name := range a.legacyCSRFCookieNames(r) {
		if cookie, err := r.Cookie(name); err == nil {
			return cookie, nil
		}
	}
	return nil, http.ErrNoCookie
}

func (a *API) revokeBrowserSessions(r *http.Request) {
	for _, cookie := range r.Cookies() {
		if cookie.Name == a.sessionCookieName(r) || slices.Contains(a.legacySessionCookieNames(r), cookie.Name) {
			_ = a.store.DeleteAuthSession(security.TokenHash(cookie.Value))
		}
	}
}

func (a *API) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	// Never clear cookies owned by another address/instance.
	http.SetCookie(w, &http.Cookie{Name: a.sessionCookieName(r), Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.cookieSecure(r), SameSite: http.SameSiteStrictMode})
	for _, name := range a.legacySessionCookieNames(r) {
		http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.cookieSecure(r), SameSite: http.SameSiteStrictMode})
	}
}

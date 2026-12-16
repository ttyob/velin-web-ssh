package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ttyob/jeex-terminal/internal/config"
	"github.com/ttyob/jeex-terminal/internal/security"
	"github.com/ttyob/jeex-terminal/internal/store"
)

func TestSaveWebServiceAcceptsOnlyOwnedSSHHostsWithSavedAuthentication(t *testing.T) {
	for _, tc := range []struct {
		name, protocol, password, credential, owner string
		status                                      int
	}{
		{"saved password", "ssh", "encrypted", "", "user", 200},
		{"saved credential", "ssh", "", "credential", "user", 200},
		{"legacy SSH", "", "encrypted", "", "user", 200},
		{"prompt authentication", "ssh", "", "", "user", 400},
		{"RDP", "rdp", "encrypted", "", "user", 400},
		{"VNC", "vnc", "", "credential", "user", 400},
		{"another owner", "ssh", "encrypted", "", "other", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := store.Open(filepath.Join(t.TempDir(), "proxy.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, id := range []string{"user", "other"} {
				if err := db.CreateUser(id, id, "hash", "user"); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.SaveCredential(store.Credential{ID: "credential", UserID: tc.owner, Name: "key", Kind: "key", Secret: "encrypted"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveHost(store.Host{ID: "host", UserID: tc.owner, Name: "server", Address: "127.0.0.1", Port: 22, Username: "dev", Protocol: tc.protocol, PasswordEnc: tc.password, CredentialID: tc.credential}); err != nil {
				t.Fatal(err)
			}
			a := &API{store: db, webProxies: &webProxyManager{}}
			r := httptest.NewRequest(http.MethodPost, "/api/web-services", strings.NewReader(`{"hostID":"host","name":"preview","targetURL":"http://127.0.0.1:5173"}`))
			r = r.WithContext(context.WithValue(r.Context(), userKey, store.User{ID: "user"}))
			w := httptest.NewRecorder()
			a.saveWebService(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			services, err := db.WebServices("user")
			if err != nil {
				t.Fatal(err)
			}
			if tc.status == 200 {
				var saved store.WebService
				if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
					t.Fatal(err)
				}
				if len(services) != 1 || saved.HostID != "host" || saved.ProxyMode != "path" {
					t.Fatalf("unexpected service: %+v", saved)
				}
			} else if len(services) != 0 {
				t.Fatal("invalid proxy configuration was persisted")
			}
		})
	}
}

func TestValidateWebProxyInput(t *testing.T) {
	// Shared mobile fixture: cookie names use raw URL base64, not hexadecimal.
	if actual := webServiceAccessCookieName("proxy"); actual != "jeex_terminal_web_service_EkGTbU3TqtaP" {
		t.Fatalf("mobile access-cookie contract changed: %q", actual)
	}
	valid, host, err := validateWebProxyInput(webProxyInput{HostID: "ssh-host", TargetURL: "https://192.168.1.1:8443/admin"})
	if err != nil || valid.String() != "https://192.168.1.1:8443/admin" || host != "192.168.1.1:8443" {
		t.Fatalf("valid target=%v host=%q err=%v", valid, host, err)
	}
	for name, value := range map[string]webProxyInput{
		"missing ssh host": {TargetURL: "http://192.168.1.1"},
		"unknown scheme":   {HostID: "ssh-host", TargetURL: "ftp://192.168.1.1"},
		"credentials":      {HostID: "ssh-host", TargetURL: "http://admin:secret@192.168.1.1"},
		"fragment":         {HostID: "ssh-host", TargetURL: "http://192.168.1.1/#settings"},
		"bad host header":  {HostID: "ssh-host", TargetURL: "http://192.168.1.1", UpstreamHost: "safe\r\nX-Bad: yes"},
	} {
		if _, _, err := validateWebProxyInput(value); err == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
}

func TestRewriteProxyURL(t *testing.T) {
	target, _ := url.Parse("http://192.168.1.1/admin")
	prefix := "/web-proxy/token"
	for input, expected := range map[string]string{
		"/assets/app.js?v=1":                     prefix + "/assets/app.js?v=1",
		"http://192.168.1.1/admin/login#form":    prefix + "/login#form",
		"//192.168.1.1/admin/image.png":          prefix + "/image.png",
		prefix + "/assets/already-proxied.js":    prefix + "/assets/already-proxied.js",
		"relative/page":                          "relative/page",
		"https://cdn.example.invalid/library.js": "https://cdn.example.invalid/library.js",
		"data:image/png;base64,AAAA":             "data:image/png;base64,AAAA",
	} {
		if actual := rewriteProxyURL(input, prefix, target); actual != expected {
			t.Errorf("rewriteProxyURL(%q)=%q, want %q", input, actual, expected)
		}
	}
}

func TestRewriteProxyURLAcceptsLoopbackTargetAlias(t *testing.T) {
	target, _ := url.Parse("http://192.168.0.111:9117")
	prefix := "/web-service-proxy/service-id"
	for _, input := range []string{
		"http://127.0.0.1:9117/UI/Login?ReturnUrl=%2FUI%2FDashboard",
		"//localhost:9117/UI/Login",
		"http://192.168.0.111/UI/Login",
	} {
		if actual := rewriteProxyURL(input, prefix, target); !strings.HasPrefix(actual, prefix+"/UI/Login") {
			t.Errorf("rewriteProxyURL(%q)=%q, want proxied login URL", input, actual)
		}
	}
	if actual := rewriteProxyURL("http://127.0.0.1:80/UI/Login", prefix, target); actual != "http://127.0.0.1:80/UI/Login" {
		t.Fatalf("rewriteProxyURL rewrote a different port: %q", actual)
	}
}

func TestModifyResponseRewritesTargetRedirect(t *testing.T) {
	target, _ := url.Parse("http://192.168.0.111:9117")
	session := &webProxySession{routePrefix: "/web-service-proxy/service-id", target: target}
	request, _ := http.NewRequest(http.MethodGet, "https://velin.example/web-service-proxy/service-id/UI/Dashboard", nil)
	request.Host = "velin.example"
	request.Header.Set("X-Forwarded-Host", "velin.example")
	response := &http.Response{
		Header:  http.Header{"Location": {"http://192.168.0.111/UI/Login?ReturnUrl=%2FUI%2FDashboard"}},
		Body:    io.NopCloser(strings.NewReader("")),
		Request: request,
	}
	if err := session.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	if actual := response.Header.Get("Location"); actual != "/web-service-proxy/service-id/UI/Login?ReturnUrl=%2FUI%2FDashboard" {
		t.Fatalf("rewritten redirect=%q", actual)
	}
	response.Header.Set("Location", "http://velin.example/UI/Login?ReturnUrl=%2FUI%2FDashboard")
	if err := session.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	if actual := response.Header.Get("Location"); actual != "/web-service-proxy/service-id/UI/Login?ReturnUrl=%2FUI%2FDashboard" {
		t.Fatalf("rewritten public-host redirect=%q", actual)
	}
}

func TestRewriteHTML(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	body := rewriteHTML([]byte(`<html><head><link rel="manifest" href="/manifest.json"><style>.hero{background:url('/hero.jpg')}</style><script src="/dashboard.js"></script></head><body><a href="/login">Login</a><img src="/logo.png" srcset="/small.png 1x, /large.png 2x"><div style="background-image:url(/wall.jpg)"></div><form action="/save"></form><script>if (1 < 2) console.log("ok")</script></body></html>`), "/web-proxy/token", target)
	text := string(body)
	for _, expected := range []string{
		`data-velin-web-proxy="runtime"`,
		`const prefix="/web-proxy/token"`,
		`window.fetch=function(input,init)`,
		`XMLHttpRequest.prototype.open=function(method,url)`,
		`href="/web-proxy/token/login"`,
		`src="/web-proxy/token/logo.png"`,
		`srcset="/web-proxy/token/small.png 1x, /web-proxy/token/large.png 2x"`,
		`href="/web-proxy/token/manifest.json"`,
		`background:url('/web-proxy/token/hero.jpg')`,
		`background-image:url(/web-proxy/token/wall.jpg)`,
		`action="/web-proxy/token/save"`,
		`if (1 < 2) console.log("ok")`,
	} {
		if !strings.Contains(text, expected) {
			t.Errorf("rewritten HTML missing %q: %s", expected, text)
		}
	}
	if bootstrap, dashboard := strings.Index(text, `data-velin-web-proxy="runtime"`), strings.Index(text, `src="/web-proxy/token/dashboard.js"`); bootstrap < 0 || dashboard < 0 || bootstrap > dashboard {
		t.Fatalf("runtime bootstrap must precede target scripts: %s", text)
	}
}

func TestRewriteHTMLUsesDocumentDirectoryForRelativeURLs(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	body := string(rewriteHTMLAtPath([]byte(`<html><head><script src="../libs/jquery.min.js"></script></head><body><img src="../jacket_medium.png"></body></html>`), "/web-service-proxy/service-id", target, "/UI/Login"))
	if strings.Contains(body, `data-velin-web-proxy="base"`) {
		t.Fatalf("ordinary HTML received a proxy base: %s", body)
	}
	if !strings.Contains(body, `src="../libs/jquery.min.js"`) || !strings.Contains(body, `src="../jacket_medium.png"`) {
		t.Fatalf("relative URLs should remain relative to the document directory: %s", body)
	}
}

func TestRewriteHTMLKeepsMetaRefreshInsideStableService(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	prefix := "/web-service-proxy/openwrt"
	body := string(rewriteHTMLAtPath([]byte(`<html><head><meta http-equiv="refresh" content="0; URL=cgi-bin/luci/"></head></html>`), prefix, target, "/"))

	if !strings.Contains(body, `content="0; url=/cgi-bin/luci/?__jeex_terminal_web_service=openwrt"`) {
		t.Fatalf("meta refresh escaped stable service: %s", body)
	}
}

func TestRewriteHTMLRemovesOnlyUpstreamCSPMeta(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	prefix := "/web-service-proxy/service-id"
	original := `<html><head><meta http-equiv="Content-Security-Policy" content="script-src 'self' http: https: 'unsafe-inline' 'unsafe-eval'"><meta HTTP-EQUIV="content-security-policy-report-only" content="default-src 'none'"><meta name="viewport" content="width=device-width"><script type="module">import'data:text/javascript,if(!import.meta.resolve)throw Error("import.meta.resolve not supported")'</script><script type="module" src="/static/js/login.js"></script></head><body></body></html>`
	body := string(rewriteHTMLAtPath([]byte(original), prefix, target, "/login"))

	if strings.Contains(strings.ToLower(body), "content-security-policy") {
		t.Fatalf("upstream CSP meta was not removed: %s", body)
	}
	for _, expected := range []string{
		`<meta name="viewport" content="width=device-width"/>`,
		`data-velin-web-proxy="runtime"`,
		`import'data:text/javascript,if(!import.meta.resolve)throw Error("import.meta.resolve not supported")'`,
		`src="/web-service-proxy/service-id/static/js/login.js"`,
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("rewritten HTML missing %q: %s", expected, body)
		}
	}
}

func TestRewriteHTMLRewritesInlineModuleImportsOnly(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	prefix := "/web-service-proxy/service-id"
	original := `<html><head><script type="module">import RefreshRuntime from "/@react-refresh"; import "/src/main.tsx";</script><script type="module" crossorigin="anonymous" src="/@vite/client"></script><script>const root = "/must-stay";</script></head></html>`
	body := string(rewriteHTMLAtPathMode([]byte(original), prefix, target, "/", true))

	if !strings.Contains(body, `from "/web-service-proxy/service-id/@react-refresh"`) ||
		!strings.Contains(body, `import "/web-service-proxy/service-id/src/main.tsx"`) {
		t.Fatalf("inline module imports were not rewritten: %s", body)
	}
	if !strings.Contains(body, `const root = "/must-stay";`) {
		t.Fatalf("ordinary inline script was modified: %s", body)
	}
	if strings.Count(body, `crossorigin="use-credentials"`) != 2 ||
		!strings.Contains(body, `src="/web-service-proxy/service-id/@vite/client"`) ||
		!strings.Contains(body, `<base href="/web-service-proxy/service-id/" data-velin-web-proxy="base"/>`) {
		t.Fatalf("module scripts do not carry proxy authentication: %s", body)
	}
	ordinary := string(rewriteHTML([]byte(original), prefix, target))
	if strings.Contains(ordinary, `crossorigin="use-credentials"`) ||
		strings.Contains(ordinary, `from "/web-service-proxy/service-id/@react-refresh"`) {
		t.Fatalf("ordinary HTML received Vite-only rewrites: %s", ordinary)
	}
}

func TestRewriteStableWebServiceNavigation(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	prefix := "/web-service-proxy/service-id"
	body := string(rewriteHTML([]byte(`<html><head><link rel="stylesheet" href="/web-service-proxy/assets/app.css"><script src="/web-service-proxy/assets/app.js"></script></head><body><a href="/admin">Admin</a><img src="/logo.png"></body></html>`), prefix, target))
	if !strings.Contains(body, `href="/admin?__jeex_terminal_web_service=service-id"`) {
		t.Fatalf("ordinary navigation link did not use parameter mode: %s", body)
	}
	if !strings.Contains(body, `src="/web-service-proxy/service-id/logo.png"`) {
		t.Fatalf("resource URL did not use proxy path: %s", body)
	}
	for _, expected := range []string{
		`href="/web-service-proxy/service-id/web-service-proxy/assets/app.css"`,
		`src="/web-service-proxy/service-id/web-service-proxy/assets/app.js"`,
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("reserved proxy-like resource path missing %q: %s", expected, body)
		}
	}
	if actual := rewriteBrowserRouteURL("/admin?tab=users", prefix, target); actual != "/admin?__jeex_terminal_web_service=service-id&tab=users" {
		t.Fatalf("browser route=%q", actual)
	}
	viteBody := string(rewriteHTMLAtPathMode([]byte(`<html><head></head><body><a href="/admin">Admin</a></body></html>`), prefix, target, "/", true))
	if !strings.Contains(viteBody, `href="/admin?__jeex_terminal_web_service=service-id"`) {
		t.Fatalf("Vite navigation did not use its browser route: %s", viteBody)
	}
}

func TestModifyResponseRewritesGenericHTMLByExtension(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	request, _ := http.NewRequest(http.MethodGet, "http://router.internal/api/plugin-pages/jackett.html", nil)
	original := `<html><head><link rel="stylesheet" href="/web-service-proxy/assets/plugin.css"><script src="/web-service-proxy/assets/plugin.js"></script></head></html>`
	session := &webProxySession{routePrefix: "/web-service-proxy/service-id", target: target}
	response := &http.Response{
		Header:        http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
		Body:          io.NopCloser(strings.NewReader(original)),
		ContentLength: int64(len(original)),
		Request:       request,
	}
	if err := session.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`href="/web-service-proxy/service-id/web-service-proxy/assets/plugin.css"`,
		`src="/web-service-proxy/service-id/web-service-proxy/assets/plugin.js"`,
	} {
		if !strings.Contains(string(body), expected) {
			t.Fatalf("generic HTML response missing %q: %s", expected, body)
		}
	}
	if actual := response.Header.Get("Content-Type"); actual != "text/html; charset=utf-8" {
		t.Fatalf("content type=%q", actual)
	}
}

func TestWebProxyBootstrapIncludesTargetMapping(t *testing.T) {
	target, _ := url.Parse("http://192.168.1.1/admin")
	script := webProxyBootstrap("/web-proxy/token", target, false)
	for _, expected := range []string{
		`const targetHost="192.168.1.1"`,
		`const targetPort="80"`,
		`const targetPath="/admin"`,
		`const serviceID=""`,
		`const hideStablePrefix=false`,
		`function browserRoute(value)`,
		`history.pushState=function`,
		`navigationAttributes`,
		`parsed.pathname=prefix+`,
		`window.WebSocket=new Proxy`,
		`navigator.sendBeacon=function`,
		`Element.prototype.setAttribute=function`,
		`window.open=function(url)`,
		`function targetHostMatches(value)`,
	} {
		if !strings.Contains(script, expected) {
			t.Errorf("bootstrap missing %q", expected)
		}
	}
}

func TestRewriteCSS(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	body := rewriteCSS([]byte(`body{background:url('/wall.png')} @import "/theme.css"; .icon{background:url(data:image/png;base64,AAAA)}`), "/web-proxy/token", target)
	text := string(body)
	for _, expected := range []string{
		`url('/web-proxy/token/wall.png')`,
		`@import "/web-proxy/token/theme.css"`,
		`url(data:image/png;base64,AAAA)`,
	} {
		if !strings.Contains(text, expected) {
			t.Errorf("rewritten CSS missing %q: %s", expected, text)
		}
	}
}

func TestModifyResponseDoesNotRewriteJavaScript(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	request, _ := http.NewRequest(http.MethodGet, "https://velin.example/web-service-proxy/id/app.js", nil)
	original := `const base="/api/v1";const endpoint=base+"/themes";const route="/admin/*";`
	session := &webProxySession{routePrefix: "/web-service-proxy/id", target: target}
	response := &http.Response{
		Header: http.Header{
			"Content-Type":  {"application/javascript; charset=utf-8"},
			"ETag":          {`"upstream-version"`},
			"Last-Modified": {"Thu, 13 Aug 2026 00:00:00 GMT"},
		},
		Body:          io.NopCloser(strings.NewReader(original)),
		ContentLength: int64(len(original)),
		Request:       request,
	}
	if err := session.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != original {
		t.Fatalf("JavaScript response was modified: %q", body)
	}
	if response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("ETag") != "" || response.Header.Get("Last-Modified") != "" {
		t.Fatalf("unsafe proxy cache headers: %v", response.Header)
	}
}

func TestModifyResponseAllowsOnlySandboxOrigin(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	session := &webProxySession{routePrefix: "/web-service-proxy/id", target: target, pageMode: webPageModeVite}
	request, _ := http.NewRequest(http.MethodGet, "https://velin.example/web-service-proxy/id/src/main.tsx", nil)
	request.Header.Set("Origin", "null")
	response := &http.Response{Header: make(http.Header), Request: request}
	if err := session.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	if response.Header.Get("Access-Control-Allow-Origin") != "null" || response.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("sandbox CORS headers=%v", response.Header)
	}
	if !strings.Contains(strings.Join(response.Header.Values("Vary"), ","), "Origin") {
		t.Fatalf("sandbox CORS response does not vary by origin: %v", response.Header)
	}

	request.Header.Set("Origin", "https://attacker.example")
	response = &http.Response{Header: make(http.Header), Request: request}
	if err := session.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	if response.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("ordinary cross-origin request was allowed: %v", response.Header)
	}
}

func TestRewriteViteDevelopmentJavaScript(t *testing.T) {
	target, _ := url.Parse("http://cleaner.internal")
	prefix := "/web-service-proxy/cleaner"
	source := `import'data:text/javascript,if(!import.meta.resolve)throw Error("import.meta.resolve not supported")'; import RefreshRuntime from "/@react-refresh"; import App from "/src/App.tsx"; import("/src/lazy.tsx"); const api = "/api/status";`
	actual := string(rewriteViteJavaScript([]byte(source), prefix, target))
	for _, expected := range []string{
		`import'data:text/javascript,if(!import.meta.resolve)throw Error("import.meta.resolve not supported")'`,
		`from "/web-service-proxy/cleaner/@react-refresh"`,
		`from "/web-service-proxy/cleaner/src/App.tsx"`,
		`import("/web-service-proxy/cleaner/src/lazy.tsx")`,
		`const api = "/api/status"`,
	} {
		if !strings.Contains(actual, expected) {
			t.Errorf("rewritten Vite JavaScript missing %q: %s", expected, actual)
		}
	}
}

func TestViteModeOnlyRewritesJavaScriptAfterDevelopmentHTML(t *testing.T) {
	target, _ := url.Parse("http://cleaner.internal")
	session := &webProxySession{routePrefix: "/web-service-proxy/cleaner", target: target, stable: true, pageMode: webPageModeVite}
	htmlRequest, _ := http.NewRequest(http.MethodGet, "http://velin.example/web-service-proxy/cleaner/", nil)
	htmlResponse := &http.Response{
		Header:  http.Header{"Content-Type": {"text/html; charset=utf-8"}},
		Body:    io.NopCloser(strings.NewReader(`<html><head><script type="module" src="/@vite/client"></script></head></html>`)),
		Request: htmlRequest,
	}
	if err := session.modifyResponse(htmlResponse); err != nil {
		t.Fatal(err)
	}
	jsRequest, _ := http.NewRequest(http.MethodGet, "http://velin.example/web-service-proxy/cleaner/src/main.tsx", nil)
	jsResponse := &http.Response{
		Header:  http.Header{"Content-Type": {"application/javascript; charset=utf-8"}},
		Body:    io.NopCloser(strings.NewReader(`import App from "/src/App.tsx";`)),
		Request: jsRequest,
	}
	if err := session.modifyResponse(jsResponse); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(jsResponse.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `from "/web-service-proxy/cleaner/src/App.tsx"`) {
		t.Fatalf("Vite module import was not rewritten: %s", body)
	}
}

func TestStableViteFirstResponseAllowsNASAuthorizationCookie(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<html><head><script type="module" src="/@vite/client"></script></head></html>`)
	}))
	defer upstream.Close()

	target, _ := url.Parse(upstream.URL)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	session := &webProxySession{
		target: target, upstream: target.Host, transport: transport,
		routePrefix: "/web-service-proxy/cleaner", stable: true, pageMode: webPageModeVite,
	}
	session.proxy = session.reverseProxy()
	request := httptest.NewRequest(http.MethodGet, "https://velin.example/web-service-proxy/cleaner/", nil)
	recorder := httptest.NewRecorder()

	serveWebProxySession(recorder, request, session)

	policies := recorder.Result().Header.Values("Content-Security-Policy")
	if len(policies) != 1 || !strings.Contains(policies[0], "allow-same-origin") {
		t.Fatalf("first Vite response CSP=%q", policies)
	}
	if !strings.Contains(policies[0], "base-uri http://velin.example/web-service-proxy/cleaner/ https://velin.example/web-service-proxy/cleaner/") {
		t.Fatalf("first Vite response does not allow the rewritten base URI: %q", policies)
	}
	if !strings.Contains(recorder.Body.String(), `src="/web-service-proxy/cleaner/@vite/client"`) {
		t.Fatalf("first Vite response body=%s", recorder.Body.String())
	}
}

func TestStableOrdinaryResponseKeepsPathsAndNASAuthorization(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<html><head><title>OpenWrt</title></head><body><a href="admin/status">Status</a></body></html>`)
	}))
	defer upstream.Close()

	target, _ := url.Parse(upstream.URL)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	session := &webProxySession{
		target: target, upstream: target.Host, transport: transport,
		routePrefix: "/web-service-proxy/openwrt", stable: true, pageMode: webPageModeHTML,
	}
	session.proxy = session.reverseProxy()
	request := httptest.NewRequest(http.MethodGet, "https://velin.example/web-service-proxy/openwrt/cgi-bin/luci/", nil)
	recorder := httptest.NewRecorder()

	serveWebProxySession(recorder, request, session)

	policies := recorder.Result().Header.Values("Content-Security-Policy")
	if len(policies) != 1 || !strings.Contains(policies[0], "base-uri http://velin.example/web-service-proxy/openwrt/ https://velin.example/web-service-proxy/openwrt/") || !strings.Contains(policies[0], "allow-same-origin") || !strings.Contains(policies[0], "'unsafe-eval'") {
		t.Fatalf("ordinary stable response CSP=%q", policies)
	}
	if strings.Contains(recorder.Body.String(), `data-velin-web-proxy="base"`) {
		t.Fatalf("ordinary stable response received a proxy base: %s", recorder.Body.String())
	}
}

func TestProxyResponseStripsUpstreamFrameRestrictions(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		_, _ = io.WriteString(w, `<html><body><iframe src="/nested"></iframe></body></html>`)
	}))
	defer upstream.Close()

	target, _ := url.Parse(upstream.URL)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	session := &webProxySession{
		target: target, upstream: target.Host, transport: transport,
		routePrefix: "/web-service-proxy/service-id", stable: true, pageMode: webPageModeHTML,
	}
	session.proxy = session.reverseProxy()
	request := httptest.NewRequest(http.MethodGet, "https://velin.example/web-service-proxy/service-id/nested", nil)
	recorder := httptest.NewRecorder()

	serveWebProxySession(recorder, request, session)

	if actual := recorder.Header().Get("X-Frame-Options"); actual != "" {
		t.Fatalf("upstream X-Frame-Options reached the proxied frame: %q", actual)
	}
	policies := recorder.Result().Header.Values("Content-Security-Policy")
	if len(policies) != 1 || strings.Contains(policies[0], "frame-ancestors") {
		t.Fatalf("upstream frame restriction reached the proxied frame: %q", policies)
	}
	if !strings.Contains(recorder.Body.String(), `src="/web-service-proxy/service-id/nested"`) {
		t.Fatalf("nested iframe URL was not rewritten: %s", recorder.Body.String())
	}
}

func TestNestedFrameKeepsRewrittenBaseURIAllowed(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	prefix := "/web-service-proxy/service-id"
	body := string(rewriteHTMLAtPath(
		[]byte(`<html><head><base href="/"></head><body><iframe src="nested"></iframe></body></html>`),
		prefix, target, "/apps/dashboard/",
	))
	if !strings.Contains(body, `<base href="/web-service-proxy/service-id/" data-velin-web-proxy="base"`) {
		// Ordinary HTML does not inject a base, but an upstream base must still be proxied.
		if !strings.Contains(body, `<base href="/web-service-proxy/service-id/"`) {
			t.Fatalf("upstream base URI was not rewritten: %s", body)
		}
	}
	if !strings.Contains(body, `<iframe src="nested"></iframe>`) {
		t.Fatalf("relative nested frame was changed: %s", body)
	}
	policy := webProxyCSP("velin.example", prefix, true, true)
	if !strings.Contains(policy, "base-uri http://velin.example/web-service-proxy/service-id/ https://velin.example/web-service-proxy/service-id/") {
		t.Fatalf("CSP blocks the rewritten base URI: %q", policy)
	}
	if !strings.Contains(policy, "frame-src http://velin.example/web-service-proxy/service-id/ https://velin.example/web-service-proxy/service-id/ blob: data:") {
		t.Fatalf("CSP blocks generated nested frames: %q", policy)
	}
}

func TestPathProxyDisablesConditionalUpstreamCache(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	session := &webProxySession{routePrefix: "/web-service-proxy/id", target: target, upstream: "router.internal"}
	request, _ := http.NewRequest(http.MethodGet, "https://velin.example/web-service-proxy/id/app.js", nil)
	request.Header.Set("If-None-Match", `"cached"`)
	request.Header.Set("If-Modified-Since", "Thu, 13 Aug 2026 00:00:00 GMT")
	session.reverseProxy().Director(request)
	if request.Header.Get("If-None-Match") != "" || request.Header.Get("If-Modified-Since") != "" {
		t.Fatalf("conditional cache headers reached upstream: %v", request.Header)
	}
}

func TestProxyCookieIsolation(t *testing.T) {
	request := &http.Request{Header: http.Header{"Cookie": {"jeex_terminal_session=secret; csrf=upstream"}}}
	if actual := upstreamCookies(request); actual != "csrf=upstream" {
		t.Fatalf("upstream cookies=%q", actual)
	}
	policy := webProxyCSP("velin.example", "/web-proxy/token", false, false)
	if strings.Contains(policy, "allow-same-origin") {
		t.Fatal("ordinary proxy pages share the Jeex Terminal origin")
	}
	if strings.Contains(policy, "connect-src 'self'") {
		t.Fatal("proxy CSP allows root-origin API connections")
	}
	if !strings.Contains(policy, "script-src http://velin.example/web-proxy/token/ https://velin.example/web-proxy/token/ data: 'unsafe-inline'") {
		t.Fatalf("proxy CSP does not allow Vite legacy detection modules: %q", policy)
	}
	if !strings.Contains(policy, "manifest-src http://velin.example/web-proxy/token/ https://velin.example/web-proxy/token/") {
		t.Fatalf("proxy CSP does not allow rewritten manifests: %q", policy)
	}
}

func TestProxyCookieJarRestoresCookiesForRootNavigation(t *testing.T) {
	target, _ := url.Parse("http://music.internal")
	session := &webProxySession{routePrefix: "/web-service-proxy/service-id", target: target, upstream: target.Host}
	upstreamRequest, _ := http.NewRequest(http.MethodGet, "http://music.internal/login", nil)
	upstreamRequest.Header.Set("X-Forwarded-Proto", "https")
	session.captureUpstreamCookies(upstreamRequest, []string{"JEEX_SID=session-value; Path=/; Secure; HttpOnly"})
	request, _ := http.NewRequest(http.MethodGet, "http://music.internal/", nil)
	request.Header.Set("X-Forwarded-Proto", "https")
	if actual := session.upstreamCookieHeader(request); actual != "JEEX_SID=session-value" {
		t.Fatalf("restored upstream cookie=%q", actual)
	}
	request.Header.Set("Cookie", "JEEX_SID=new-value")
	if actual := session.upstreamCookieHeader(request); actual != "JEEX_SID=session-value" {
		t.Fatalf("proxy cookie jar should override browser path cookies=%q", actual)
	}
}

func TestProxyCookieJarFallsBackToBrowserCookieOutsideManagedPath(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	session := &webProxySession{target: target, upstream: target.Host}
	loginRequest, _ := http.NewRequest(http.MethodGet, "https://router.internal/cgi-bin/luci/", nil)
	session.captureUpstreamCookies(loginRequest, []string{"SID=managed; Path=/cgi-bin/luci/; Secure"})

	request, _ := http.NewRequest(http.MethodGet, "https://router.internal/other", nil)
	request.Header.Set("Cookie", "SID=browser-value")
	if actual := session.upstreamCookieHeader(request); actual != "SID=browser-value" {
		t.Fatalf("browser cookie fallback=%q", actual)
	}
}

func TestProxyCookieJarPreservesSameNameCookiesByPath(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	session := &webProxySession{target: target, upstream: target.Host}
	loginRequest, _ := http.NewRequest(http.MethodGet, "http://router.internal/cgi-bin/luci/", nil)
	loginRequest.Header.Set("X-Forwarded-Proto", "https")
	session.captureUpstreamCookies(loginRequest, []string{
		"sysauth=root-value; Path=/; Secure; HttpOnly",
		"sysauth=luci-value; Path=/cgi-bin/luci/; Secure; HttpOnly",
	})

	pageRequest, _ := http.NewRequest(http.MethodGet, "http://router.internal/cgi-bin/luci/admin/status/overview", nil)
	pageRequest.Header.Set("X-Forwarded-Proto", "https")
	if actual := session.upstreamCookieHeader(pageRequest); actual != "sysauth=luci-value; sysauth=root-value" {
		t.Fatalf("path-scoped cookies=%q", actual)
	}

	session.captureUpstreamCookies(pageRequest, []string{"sysauth=; Path=/cgi-bin/luci/; Max-Age=0"})
	if actual := session.upstreamCookieHeader(pageRequest); actual != "sysauth=root-value" {
		t.Fatalf("deleting path-scoped cookie removed another path=%q", actual)
	}
}

func TestRewriteRequestOrigin(t *testing.T) {
	target, _ := url.Parse("http://router.internal/admin")
	request, _ := http.NewRequest(http.MethodGet, "http://velin.example/web-proxy/token/socket", nil)
	request.Header.Set("Origin", "https://velin.example")
	request.Header.Set("Referer", "https://velin.example/web-proxy/token/device.html?device=abc")

	rewriteRequestOrigin(request, "/web-proxy/token", target, "dashboard.internal:8080")

	if actual := request.Header.Get("Origin"); actual != "http://dashboard.internal:8080" {
		t.Fatalf("origin=%q", actual)
	}
	if actual := request.Header.Get("Referer"); actual != "http://dashboard.internal:8080/admin/device.html?device=abc" {
		t.Fatalf("referer=%q", actual)
	}
}

func TestRequestProto(t *testing.T) {
	request, _ := http.NewRequest(http.MethodGet, "http://velin.example/", nil)
	request.Header.Set("X-Forwarded-Proto", "https")
	if actual := requestProto(request); actual != "https" {
		t.Fatalf("proto=%q", actual)
	}
}

func TestJoinRawQuery(t *testing.T) {
	if actual := joinRawQuery("view=full", "page=2"); actual != "view=full&page=2" {
		t.Fatalf("query=%q", actual)
	}
}

func TestLogRequestPathRedactsProxyToken(t *testing.T) {
	if actual := logRequestPath("/web-proxy/secret-token/assets/app.js"); actual != "/web-proxy/[redacted]/assets/app.js" {
		t.Fatalf("redacted path=%q", actual)
	}
	if actual := logRequestPath("/api/hosts"); actual != "/api/hosts" {
		t.Fatalf("regular path=%q", actual)
	}
	if actual := logRequestPath("/web-service-proxy/service-id/assets/app.js"); actual != "/web-service-proxy/[redacted]/assets/app.js" {
		t.Fatalf("stable proxy path=%q", actual)
	}
}

func TestStableWebProxyPrefix(t *testing.T) {
	session := &webProxySession{token: "temporary", routePrefix: stableWebProxyPrefix("service-id")}
	if actual := session.prefix(); actual != "/web-service-proxy/service-id" {
		t.Fatalf("stable prefix=%q", actual)
	}
	session.routePrefix = ""
	if actual := session.prefix(); actual != "/web-proxy/temporary" {
		t.Fatalf("temporary prefix=%q", actual)
	}
	session.rootProxy = true
	if actual := session.prefix(); actual != "" {
		t.Fatalf("root proxy prefix=%q", actual)
	}
}

func TestServiceIDFromStableProxyPath(t *testing.T) {
	for path, expected := range map[string]string{
		"/web-service-proxy/service-id":              "service-id",
		"/web-service-proxy/service-id/cgi-bin/luci": "service-id",
		"/api/web-services/service-id":               "",
	} {
		if actual := serviceIDFromStableProxyPath(path); actual != expected {
			t.Fatalf("service ID for %q=%q, want %q", path, actual, expected)
		}
	}
}

func TestServiceIDFromReferer(t *testing.T) {
	request, _ := http.NewRequest(http.MethodGet, "https://velin.example/UI/Login", nil)
	request.Host = "velin.example"
	request.Header.Set("Referer", "https://velin.example/web-service-proxy/service-id/UI/Dashboard")
	if actual := serviceIDFromReferer(request); actual != "service-id" {
		t.Fatalf("service id from proxy referer=%q", actual)
	}
	request.Header.Set("Referer", "https://velin.example/?__jeex_terminal_web_service=service-id")
	if actual := serviceIDFromReferer(request); actual != "service-id" {
		t.Fatalf("service id from marked referer=%q", actual)
	}
	request.Header.Set("Referer", "https://other.example/web-service-proxy/service-id/UI/Dashboard")
	if actual := serviceIDFromReferer(request); actual != "" {
		t.Fatalf("cross-origin referer leaked service id=%q", actual)
	}
}

func TestRootProxyKeepsRequestAtRoot(t *testing.T) {
	target, _ := url.Parse("http://router.internal/admin")
	session := &webProxySession{rootProxy: true, target: target, upstream: "router.internal"}
	request, _ := http.NewRequest(http.MethodGet, "http://velin.example:18080/assets/app.js?x=1", nil)
	session.reverseProxy().Director(request)
	if request.URL.String() != "http://router.internal/admin/assets/app.js?x=1" {
		t.Fatalf("root proxy URL=%q", request.URL.String())
	}
	if request.Header.Get("X-Forwarded-Prefix") != "" {
		t.Fatalf("root proxy forwarded prefix=%q", request.Header.Get("X-Forwarded-Prefix"))
	}
}

func TestRootProxyCannotOverwriteVelinSession(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	session := &webProxySession{rootProxy: true, target: target}
	request, _ := http.NewRequest(http.MethodGet, "http://velin.example:18080/", nil)
	response := &http.Response{
		Header:  http.Header{"Set-Cookie": {cookieName + "=attacker; Path=/", httpCookieName + "=attacker; Path=/", httpCSRFCookieName + "=attacker; Path=/", "upstream=value; Path=/"}},
		Body:    io.NopCloser(bytes.NewReader(nil)),
		Request: request,
	}
	if err := session.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	cookies := response.Header.Values("Set-Cookie")
	if len(cookies) != 4 {
		t.Fatalf("root proxy cookies=%v", cookies)
	}
	for _, cookie := range response.Cookies() {
		if isWebProxyControlCookie(cookie.Name) && !strings.HasPrefix(cookie.Name, proxyControlCookie) {
			t.Fatal("root proxy overwrote an outer security cookie")
		}
	}
}

func TestPathProxyCannotOverwriteVelinSecurityCookies(t *testing.T) {
	target, _ := url.Parse("http://router.internal")
	session := &webProxySession{routePrefix: "/web-service-proxy/id", target: target}
	request, _ := http.NewRequest(http.MethodGet, "https://velin.example/web-service-proxy/id/", nil)
	response := &http.Response{
		Header: http.Header{"Set-Cookie": {cookieName + "=attacker; Path=/", csrfCookieName + "=attacker; Path=/", httpCookieName + "=attacker; Path=/", httpCSRFCookieName + "=attacker; Path=/", pathAccessCookie + "abcd=attacker; Path=/", "upstream=value; Path=/"}},
		Body:   io.NopCloser(bytes.NewReader(nil)), Request: request,
	}
	if err := session.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	cookies := response.Header.Values("Set-Cookie")
	if len(cookies) != 6 {
		t.Fatalf("path proxy cookies=%v", cookies)
	}
	for _, cookie := range response.Cookies() {
		if isWebProxyControlCookie(cookie.Name) && (!strings.HasPrefix(cookie.Name, proxyControlCookie) || cookie.Path != "/") {
			t.Fatal("path proxy overwrote an outer security cookie")
		}
	}
}

func TestProxyControlCookiesAreServiceAndBrowserScoped(t *testing.T) {
	target, _ := url.Parse("http://velin.internal:8377")
	first := &webProxySession{serviceID: "first", userID: "owner", routePrefix: stableWebProxyPrefix("first"), target: target, upstream: target.Host}
	second := &webProxySession{serviceID: "second", userID: "owner", routePrefix: stableWebProxyPrefix("second"), target: target, upstream: target.Host}
	request := httptest.NewRequest(http.MethodGet, "https://public.example/login?__jeex_terminal_web_service=first", nil)
	response := &http.Response{Header: http.Header{"Set-Cookie": {"jeex_terminal_csrf_http=inner-token; Path=/; SameSite=Strict", "jeex_terminal_session_http=inner-session; Path=/; HttpOnly"}}, Body: io.NopCloser(strings.NewReader("")), Request: request}
	if err := first.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	for _, cookie := range response.Cookies() {
		if !strings.HasPrefix(cookie.Name, first.controlCookiePrefix(request)) || cookie.Path != "/" || cookie.Domain != "" {
			t.Fatal("inner cookie was not isolated for root navigation")
		}
		request.AddCookie(cookie)
	}
	request.AddCookie(&http.Cookie{Name: httpCookieName, Value: "outer-session"})
	request.AddCookie(&http.Cookie{Name: httpCSRFCookieName, Value: "outer-csrf"})
	if got := first.upstreamCookieHeader(request); got != "jeex_terminal_csrf_http=inner-token; jeex_terminal_session_http=inner-session" {
		t.Fatalf("inner cookies were not restored, or outer cookies leaked: %q", got)
	}
	if got := second.upstreamCookieHeader(request); got != "" {
		t.Fatalf("another service received cookies: %q", got)
	}
	// The same parent account in a second browser cannot inherit an inner login
	// from the shared cookie jar, and a proxy reconnect keeps browser cookies valid.
	anonymous := httptest.NewRequest(http.MethodGet, request.URL.String(), nil)
	if got := first.upstreamCookieHeader(anonymous); got != "" {
		t.Fatal("inner login was shared between browsers")
	}
	reconnected := &webProxySession{serviceID: first.serviceID, userID: first.userID, routePrefix: first.routePrefix, target: target, upstream: target.Host}
	if got := reconnected.upstreamCookieHeader(request); got != first.upstreamCookieHeader(request) {
		t.Fatal("proxy reconnect lost the browser's inner login")
	}
	request.AddCookie(&http.Cookie{Name: first.controlCookiePrefix(request) + base64.RawURLEncoding.EncodeToString([]byte("unrelated")), Value: "invalid"})
	request.AddCookie(&http.Cookie{Name: first.controlCookiePrefix(request) + "not-valid!", Value: "invalid"})
	if strings.Contains(first.upstreamCookieHeader(request), "invalid") {
		t.Fatal("malformed or unsupported cookie names were forwarded")
	}
}

func TestVelinLoginThroughSavedWebProxy(t *testing.T) {
	openStore := func(name string) *store.Store {
		t.Helper()
		db, err := store.Open(filepath.Join(t.TempDir(), name+".db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	outerDB, innerDB := openStore("outer"), openStore("inner")
	hash, err := security.HashPassword("test-password")
	if err != nil {
		t.Fatal(err)
	}
	if err = outerDB.CreateUser("owner", "outer-user", hash, "admin"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"inner-a", "inner-b"} {
		if err = innerDB.CreateUser(name, name, hash, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	inner := httptest.NewServer((&API{store: innerDB, cfg: config.Config{DeploymentID: "inner"}}).Router())
	defer inner.Close()
	target, _ := url.Parse(inner.URL)
	if err = outerDB.SaveHost(store.Host{ID: "host", UserID: "owner", Name: "SSH", Address: "127.0.0.1", Port: 22, Username: "dev"}); err != nil {
		t.Fatal(err)
	}
	manager := &webProxyManager{stableSessions: make(map[string]*webProxySession)}
	for _, id := range []string{"first", "second"} {
		if err = outerDB.SaveWebService(store.WebService{ID: id, UserID: "owner", HostID: "host", Name: id, TargetURL: inner.URL, ProxyMode: "path", PageMode: "html"}); err != nil {
			t.Fatal(err)
		}
		session := &webProxySession{serviceID: id, userID: "owner", routePrefix: stableWebProxyPrefix(id), target: target, upstream: target.Host, stable: true, pageMode: "html", createdAt: time.Now(), lastUsedAt: time.Now(), transport: http.DefaultTransport.(*http.Transport).Clone()}
		session.proxy = session.reverseProxy()
		manager.stableSessions[stableWebProxyKey("owner", id)] = session
		defer session.transport.CloseIdleConnections()
	}
	outer := httptest.NewServer((&API{store: outerDB, cfg: config.Config{DeploymentID: "outer"}, webProxies: manager}).Router())
	defer outer.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	request := func(method, path, body, csrf string, want int) map[string]any {
		t.Helper()
		r, err := http.NewRequest(method, outer.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var result map[string]any
		if err = json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != want {
			t.Fatalf("%s %s status=%d, want %d: %v", method, path, response.StatusCode, want, result)
		}
		return result
	}
	login := func(prefix, name string) string {
		t.Helper()
		csrf := request(http.MethodGet, prefix+"/api/csrf", "", "", http.StatusOK)["token"].(string)
		request(http.MethodPost, prefix+"/api/auth/login", `{"username":"`+name+`","password":"test-password"}`, csrf, http.StatusOK)
		return csrf
	}
	outerCSRF := login("", "outer-user")
	firstCSRF := login(stableWebProxyPrefix("first"), "inner-a")
	request(http.MethodGet, stableWebProxyPrefix("second")+"/api/auth/me", "", "", http.StatusUnauthorized)
	secondCSRF := login(stableWebProxyPrefix("second"), "inner-b")
	for prefix, want := range map[string]string{"": "outer-user", stableWebProxyPrefix("first"): "inner-a", stableWebProxyPrefix("second"): "inner-b"} {
		if got := request(http.MethodGet, prefix+"/api/auth/me", "", "", http.StatusOK)["username"]; got != want {
			t.Fatalf("session mixed between control and proxied services: %v != %v", got, want)
		}
	}
	// A root URL with the marker must also carry only the selected inner session.
	if got := request(http.MethodGet, "/api/auth/me?__jeex_terminal_web_service=first", "", "", http.StatusOK)["username"]; got != "inner-a" {
		t.Fatal("marked root navigation lost the inner session")
	}
	request(http.MethodPost, stableWebProxyPrefix("first")+"/api/auth/logout", "{}", firstCSRF, http.StatusOK)
	request(http.MethodGet, stableWebProxyPrefix("first")+"/api/auth/me", "", "", http.StatusUnauthorized)
	request(http.MethodGet, "/api/auth/me", "", "", http.StatusOK)
	request(http.MethodGet, stableWebProxyPrefix("second")+"/api/auth/me", "", "", http.StatusOK)
	request(http.MethodPost, stableWebProxyPrefix("second")+"/api/auth/logout", "{}", secondCSRF, http.StatusOK)
	request(http.MethodPost, "/api/auth/logout", "{}", outerCSRF, http.StatusOK)
}

func TestHostPortValidation(t *testing.T) {
	manager := &webProxyManager{listenAddress: "127.0.0.1", hostPorts: make(map[string]*hostPortWebProxy)}
	if err := manager.checkHostPort("service", 0); err == nil {
		t.Fatal("invalid host port was accepted")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	if err = manager.checkHostPort("service", port); err == nil {
		t.Fatal("occupied host port was accepted")
	}
	manager.hostPorts["other"] = &hostPortWebProxy{port: port + 1}
	if err = manager.checkHostPort("service", port+1); err == nil {
		t.Fatal("duplicate configured host port was accepted")
	}
}

func TestHostPortListenerLifecycle(t *testing.T) {
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()
	manager := &webProxyManager{listenAddress: "127.0.0.1", hostPorts: make(map[string]*hostPortWebProxy)}
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	if err = manager.setHostPort("service", port, handler); err != nil {
		t.Fatal(err)
	}
	response, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/health")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("host port response=%d %q", response.StatusCode, body)
	}
	manager.deleteHostPort("service")
	released, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("host port was not released: %v", err)
	}
	_ = released.Close()
}

func TestHostPortAccessIsSingleUseAndServiceScoped(t *testing.T) {
	manager := &webProxyManager{hostPortAccess: make(map[string]*hostPortAccess)}
	token, err := manager.issueHostPortAccess("user", "service", "auth-hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := manager.hostPortAuthorization(token, "user", "other", true); ok {
		t.Fatal("access token was accepted for another service")
	}
	token, _ = manager.issueHostPortAccess("user", "service", "auth-hash")
	if hash, ok := manager.hostPortAuthorization(token, "user", "service", true); !ok || hash != "auth-hash" {
		t.Fatalf("activation hash=%q ok=%v", hash, ok)
	}
	if _, ok := manager.hostPortAuthorization(token, "user", "service", true); ok {
		t.Fatal("access token activated twice")
	}
	if hash, ok := manager.hostPortAuthorization(token, "user", "service", false); !ok || hash != "auth-hash" {
		t.Fatalf("activated access hash=%q ok=%v", hash, ok)
	}
}

func TestPathAccessIsReusableAndServiceScoped(t *testing.T) {
	manager := &webProxyManager{hostPortAccess: make(map[string]*hostPortAccess)}
	token, err := manager.issuePathAccess("user", "service", "auth-hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := manager.pathAuthorization(token, "other"); ok {
		t.Fatal("path access token was accepted for another service")
	}
	token, _ = manager.issuePathAccess("user", "service", "auth-hash")
	for range 2 {
		userID, hash, ok := manager.pathAuthorization(token, "service")
		if !ok || userID != "user" || hash != "auth-hash" {
			t.Fatalf("path access user=%q hash=%q ok=%v", userID, hash, ok)
		}
	}
}

func TestUpstreamCookiesRemoveVelinSecurityCookies(t *testing.T) {
	request := &http.Request{Header: http.Header{"Cookie": {"jeex_terminal_session=secret; jeex_terminal_csrf=token; jeex_terminal_session_http=secret; jeex_terminal_session_abcd=secret; jeex_terminal_session_http_abcd=secret; jeex_terminal_csrf_http=token; jeex_terminal_csrf_abcd=token; jeex_terminal_csrf_http_abcd=token; jeex_terminal_host_port_abcd=ticket; jeex_terminal_web_service_abcd=ticket; upstream=value"}}}
	if actual := upstreamCookies(request); actual != "upstream=value" {
		t.Fatalf("upstream cookies=%q", actual)
	}
}

func TestHostPortURL(t *testing.T) {
	request, _ := http.NewRequest(http.MethodGet, "https://[2001:db8::1]:8377/api/web-services/id/open", nil)
	if actual := hostPortWebProxyURL(request, 18080); actual != "http://[2001:db8::1]:18080/" {
		t.Fatalf("host port URL=%q", actual)
	}
	request.Host = "velin.example"
	if actual := hostPortWebProxyURL(request, 18080); actual != "http://velin.example:18080/" {
		t.Fatalf("domain host port URL=%q", actual)
	}
	if actual := configuredListenPort("0.0.0.0:8377"); actual != 8377 {
		t.Fatalf("configured listen port=%d", actual)
	}
}

func TestRootProxyCSPUsesRootPath(t *testing.T) {
	policy := webProxyCSP("velin.example:18080", "", false, false)
	if strings.Contains(policy, "velin.example:18080//") || !strings.Contains(policy, "ws://velin.example:18080/") ||
		!strings.Contains(policy, "base-uri 'none'") {
		t.Fatalf("root proxy CSP=%q", policy)
	}
}

package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

func TestAIInteractionRequestOwnerExpiryAndSingleUse(t *testing.T) {
	registry := aiInteractionRegistry{requests: make(map[string]aiInteractionRequest)}
	a, otherAPI := &API{}, &API{}
	now := time.Now()
	fingerprint := strings.Repeat("a", 64)
	item := aiInteractionRequest{api: a, userID: "owner", sessionID: "session", fingerprint: fingerprint, expires: now.Add(aiInteractionTTL)}
	id, ok := registry.issue(item, now)
	if !ok || len(id) != 64 {
		t.Fatal("request not issued")
	}
	for _, mismatch := range []struct {
		api                        *API
		user, session, fingerprint string
	}{
		{a, "other", "session", fingerprint}, {a, "owner", "other", fingerprint},
		{otherAPI, "owner", "session", fingerprint}, {a, "owner", "session", strings.Repeat("b", 64)},
	} {
		if _, ok := registry.consume(id, mismatch.api, mismatch.user, mismatch.session, mismatch.fingerprint, now); ok {
			t.Fatal("cross-scope reply accepted")
		}
	}
	if _, ok := registry.consume(id, a, "owner", "session", fingerprint, now); !ok {
		t.Fatal("owner request was consumed by attacker")
	}
	if _, ok := registry.consume(id, a, "owner", "session", fingerprint, now); ok {
		t.Fatal("duplicate accepted")
	}
	id, _ = registry.issue(item, now)
	if _, ok := registry.consume(id, a, "owner", "session", fingerprint, item.expires); ok {
		t.Fatal("expired request accepted")
	}
	id, _ = registry.issue(item, now)
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := registry.consume(id, a, "owner", "session", fingerprint, now); ok {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatal("duplicate concurrent consumption", accepted.Load())
	}
}

func TestAIInteractionRegistryBoundsAndSweeps(t *testing.T) {
	registry := aiInteractionRegistry{requests: make(map[string]aiInteractionRequest)}
	now := time.Now()
	for i := range aiInteractionCapacity {
		registry.requests[strings.Repeat("a", i+1)] = aiInteractionRequest{expires: now.Add(time.Hour)}
	}
	if _, ok := registry.issue(aiInteractionRequest{}, now); ok {
		t.Fatal("registry exceeded capacity")
	}
	if _, ok := registry.issue(aiInteractionRequest{expires: now.Add(2 * time.Hour)}, now.Add(time.Hour)); !ok || len(registry.requests) != 1 {
		t.Fatal("expired records not evicted")
	}
}

func TestAIInteractionReplyRejectsPromptControlAndUnissuedOptions(t *testing.T) {
	for _, body := range []string{
		`{"action":"text","text":"bad\nline"}`,
		`{"action":"text","text":"\u001b[201~yes\r"}`,
		`{"action":"text","text":"\u0000"}`,
		`{"action":"text","text":"\u007f"}`,
		`{"action":"text","text":"\u0085"}`,
		`{"action":"enter","text":"yes"}`,
		`{"action":"option","optionID":"yes"}`,
		`{"action":"yes"}`,
		`{"action":"text","text":""}`,
		`{"action":"text","text":"` + strings.Repeat("a", 4001) + `"}`,
	} {
		w := httptest.NewRecorder()
		(&API{}).replyAIInteraction(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_interaction") {
			t.Fatalf("body=%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	for _, body := range []string{`{"action":"text","text":"Other answer"}`, `{"action":"enter"}`} {
		w := httptest.NewRecorder()
		(&API{}).replyAIInteraction(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 409 || !strings.Contains(w.Body.String(), "interaction_stale") {
			t.Fatalf("missing identity: %d %s", w.Code, w.Body.String())
		}
	}
}

func TestAIInteractionRoutesRequireAuthenticationAndCSRF(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "interaction.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.CreateUser("owner", "owner", "hash", "user"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateAuthSession("auth", "owner", security.TokenHash("token"), "test", "127.0.0.1", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	a := &API{store: db}
	handler := a.Router()
	url := "/api/sessions/session/ai-conversation/interaction"
	csrf := strings.Repeat("c", 32)
	for _, test := range []struct {
		method     string
		auth, csrf bool
		want       int
	}{
		{"GET", false, false, 401}, {"POST", false, true, 401},
		{"POST", true, false, 403}, {"POST", true, true, 409},
	} {
		r := httptest.NewRequest(test.method, url, strings.NewReader(`{"action":"text","text":"Other answer"}`))
		if test.auth {
			r.AddCookie(&http.Cookie{Name: a.sessionCookieName(r), Value: "token"})
		}
		if test.csrf {
			r.AddCookie(&http.Cookie{Name: a.csrfCookieName(r), Value: csrf})
			r.Header.Set("X-CSRF-Token", csrf)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.want {
			t.Fatalf("%+v: %d %s", test, w.Code, w.Body.String())
		}
	}
}

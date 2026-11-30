package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/ttyob/velin-web-ssh/internal/agent"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

func TestGitCommitMessageRequiresRepositoryAndConnection(t *testing.T) {
	modelCalls := 0
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { modelCalls++; w.WriteHeader(500) }))
	defer model.Close()
	for _, test := range []struct {
		name, body string
		configured bool
		status     int
	}{
		{"missing path", `{}`, true, 400},
		{"invalid path", `{"repository":"/tmp/\u0000x"}`, true, 400},
		{"oversized path", `{"repository":"` + strings.Repeat("x", 4097) + `"}`, true, 400},
		{"model unconfigured", `{"repository":"/repo"}`, false, 503},
		{"missing SSH connection", `{"repository":"/repo"}`, true, 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := agent.AIConfig{}
			if test.configured {
				config = agent.AIConfig{BaseURL: model.URL, Model: "fixture"}
			}
			a := &API{agents: agent.NewManager(nil, config)}
			r := httptest.NewRequest(http.MethodPost, "/api/hosts/host/agent/git-commit-message", strings.NewReader(test.body))
			route := chi.NewRouteContext()
			route.URLParams.Add("id", "host")
			ctx := context.WithValue(r.Context(), chi.RouteCtxKey, route)
			ctx = context.WithValue(ctx, userKey, store.User{ID: "user"})
			w := httptest.NewRecorder()
			a.agentGitCommitMessage(w, r.WithContext(ctx))
			if w.Code != test.status {
				t.Fatalf("status %d, want %d: %s", w.Code, test.status, w.Body.String())
			}
		})
	}
	if modelCalls != 0 {
		t.Fatal("AI was called without validated repository/SSH context")
	}
}

func TestGitAssistConflictCompatibility(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		if len(input.Messages) != 2 || !strings.Contains(input.Messages[1].Content, "<<<<<<< HEAD") || !strings.Contains(input.Messages[1].Content, "src/app.ts") {
			t.Error("conflict context was lost")
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "保留双方修改并检查调用。"}}}})
	}))
	defer model.Close()
	a := &API{agents: agent.NewManager(nil, agent.AIConfig{BaseURL: model.URL, Model: "fixture"})}
	w := httptest.NewRecorder()
	a.agentGitAssist(w, httptest.NewRequest(http.MethodPost, "/api/agent/git-assist", strings.NewReader(`{"kind":"conflict_analysis","branch":"main","path":"src/app.ts","content":"<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> incoming"}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "保留双方修改") {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
}

func TestGitMergeResolveRejectsInvalidRequestBeforeConnection(t *testing.T) {
	a := &API{agents: agent.NewManager(nil, agent.AIConfig{})}
	r := httptest.NewRequest(http.MethodPost, "/api/hosts/host/agent/git-merge/resolve", strings.NewReader(`{"repository":"/repo","path":"../secret","resolution":"content","content":"x","expectedVersion":"oid","expectedStages":{}}`))
	route := chi.NewRouteContext()
	route.URLParams.Add("id", "host")
	ctx := context.WithValue(r.Context(), chi.RouteCtxKey, route)
	ctx = context.WithValue(ctx, userKey, store.User{ID: "user"})
	w := httptest.NewRecorder()
	a.agentGitMergeResolve(w, r.WithContext(ctx))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400: %s", w.Code, w.Body.String())
	}
}

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDetectAICLIRequiresKnownProcessMarker(t *testing.T) {
	tests := []struct {
		lines []string
		id    string
	}{
		{lines: []string{"bash"}, id: ""},
		{lines: []string{"codex"}, id: "codex"},
		{lines: []string{"node /usr/local/lib/claude-code/cli.js"}, id: "claude"},
		{lines: []string{"/usr/bin/opencode --model test"}, id: "opencode"},
		{lines: []string{"npm exec semantic-ui"}, id: ""},
		{lines: []string{"node /srv/codex/report.js"}, id: ""},
	}
	for _, test := range tests {
		id, _ := detectAICLI(test.lines)
		if id != test.id {
			t.Fatalf("lines=%q id=%q want=%q", test.lines, id, test.id)
		}
	}
}

func TestAIConversationCapabilityRejectsOrdinaryShell(t *testing.T) {
	// User-facing names are never passed here. Even if the user calls a session
	// "Codex 开发", a foreground bash remains unavailable.
	if id, _ := detectAICLI([]string{"bash"}); id != "" {
		t.Fatal("ordinary shell was treated as an AI CLI")
	}
}

func TestAIConversationInputRejectsEmptyMessage(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/sessions/missing/ai-conversation/input", strings.NewReader(`{"text":""}`))
	recorder := httptest.NewRecorder()
	(&API{}).sessionAIConversationInput(recorder, request)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "invalid_ai_input") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

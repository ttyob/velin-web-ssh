package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ttyob/velin-web-ssh/internal/store"
)

func TestLocalTerminalRequiresAdministrator(t *testing.T) {
	a := &API{}
	for _, handler := range []http.HandlerFunc{a.localTerminalInfo, a.createLocalTerminal} {
		r := httptest.NewRequest("POST", "/api/local-terminal", strings.NewReader(`{}`))
		r = r.WithContext(context.WithValue(r.Context(), userKey, store.User{ID: "ordinary", Role: "user"}))
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != 403 {
			t.Fatalf("non-admin local access: %d", w.Code)
		}
	}
}

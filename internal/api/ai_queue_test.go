package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ttyob/velin-web-ssh/internal/config"
	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/store"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

func aiDispatchFixture(t *testing.T) (*aiQueueDispatcher, store.AIQueue) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = db.CreateUser("owner", "owner", "hash", "user"); err != nil {
		t.Fatal(err)
	}
	if err = db.SaveTerminal(store.TerminalSession{ID: "session", UserID: "owner", HostID: "host", Status: "attached"}); err != nil {
		t.Fatal(err)
	}
	task := store.AIPromptTask{ID: "task-first", Text: "first", CLI: "claude", Directory: "/project", Record: "record.jsonl"}
	q, err := db.EnqueueAIPrompt("owner", "session", task, false)
	if err != nil {
		t.Fatal(err)
	}
	d := &aiQueueDispatcher{api: &API{store: db}}
	d.probe = func(context.Context, store.AIQueue, *aiQueueEntry) (aiQueueObservation, error) {
		return aiQueueObservation{State: aiTaskStateIdle, CLI: "claude", Directory: "/project", Record: "record.jsonl", Signature: "before", Fingerprint: strings.Repeat("a", 64)}, nil
	}
	return d, q
}
func readyEntry() *aiQueueEntry { return &aiQueueEntry{idleSince: time.Now().Add(-3 * time.Second)} }
func TestAIPromptDispatchWaitsForBusyApprovalAndTurnAcknowledgement(t *testing.T) {
	d, q := aiDispatchFixture(t)
	task := q.Tasks[0]
	task.ID = "task-second"
	task.Text = "second"
	if _, err := d.api.store.EnqueueAIPrompt("owner", "session", task, false); err != nil {
		t.Fatal(err)
	}
	state, signature := aiTaskStateRunning, "before"
	sent := []string{}
	d.probe = func(context.Context, store.AIQueue, *aiQueueEntry) (aiQueueObservation, error) {
		return aiQueueObservation{State: state, CLI: "claude", Directory: "/project", Record: "record.jsonl", Signature: signature}, nil
	}
	d.send = func(_ context.Context, _ store.AIQueue, t store.AIPromptTask, _ aiQueueObservation) (int, error) {
		sent = append(sent, t.ID)
		return len(t.Text), nil
	}
	e := readyEntry()
	d.step(context.Background(), q, e)
	state = aiTaskStateAwaiting
	d.step(context.Background(), q, e)
	if len(sent) != 0 {
		t.Fatal("sent into busy/approval")
	}
	state = aiTaskStateIdle
	d.step(context.Background(), q, e)
	e.idleSince = time.Now().Add(-3 * time.Second)
	d.step(context.Background(), q, e)
	if len(sent) != 1 || sent[0] != "task-first" {
		t.Fatal(sent)
	}
	d.step(context.Background(), q, readyEntry())
	if len(sent) != 1 {
		t.Fatal("second sent before first entered CLI")
	}
	state = aiTaskStateRunning
	signature = "first-started"
	d.step(context.Background(), q, e)
	state = aiTaskStateIdle
	signature = "first-finished"
	d.step(context.Background(), q, e)
	e.idleSince = time.Now().Add(-3 * time.Second)
	d.step(context.Background(), q, e)
	if len(sent) != 2 || sent[1] != "task-second" {
		t.Fatal("FIFO failed", sent)
	}
}
func TestAIPromptConcurrentWorkersClaimOnlyOnce(t *testing.T) {
	d, q := aiDispatchFixture(t)
	var writes atomic.Int32
	d.send = func(context.Context, store.AIQueue, store.AIPromptTask, aiQueueObservation) (int, error) {
		writes.Add(1)
		return 5, nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); d.step(context.Background(), q, readyEntry()) }()
	}
	wg.Wait()
	if writes.Load() != 1 {
		t.Fatal("duplicate write", writes.Load())
	}
}
func TestAIPromptUnknownDeliveryIsPausedAndNeverAutomaticallyRetried(t *testing.T) {
	for _, failure := range []error{context.DeadlineExceeded, errors.New("SSH connection lost"), errAIQueueAttachment} {
		t.Run(failure.Error(), func(t *testing.T) {
			d, q := aiDispatchFixture(t)
			writes := 0
			d.send = func(context.Context, store.AIQueue, store.AIPromptTask, aiQueueObservation) (int, error) {
				writes++
				return 0, failure
			}
			d.step(context.Background(), q, readyEntry())
			d.step(context.Background(), q, readyEntry())
			got, _ := d.api.store.AIQueue("owner", "session")
			expected := "unknown"
			if errors.Is(failure, errAIQueueAttachment) {
				expected = "failed"
			}
			if writes != 1 || !got.Paused || got.Tasks[0].Status != expected {
				t.Fatal(writes, got)
			}
		})
	}
}
func TestAIPromptStaleScreenIsSafeToReprobeAndChangedRecordIsNot(t *testing.T) {
	d, q := aiDispatchFixture(t)
	d.send = func(context.Context, store.AIQueue, store.AIPromptTask, aiQueueObservation) (int, error) {
		return 0, terminal.ErrInteractionStale
	}
	d.step(context.Background(), q, readyEntry())
	got, _ := d.api.store.AIQueue("owner", "session")
	if got.Paused || got.Tasks[0].Status != "queued" {
		t.Fatal(got)
	}
	d.probe = func(context.Context, store.AIQueue, *aiQueueEntry) (aiQueueObservation, error) {
		return aiQueueObservation{State: aiTaskStateIdle, CLI: "claude", Directory: "/project", Record: "different.jsonl"}, nil
	}
	d.step(context.Background(), q, readyEntry())
	got, _ = d.api.store.AIQueue("owner", "session")
	if !got.Paused {
		t.Fatal("record mismatch accepted")
	}
}
func TestAIPromptRoutesOwnershipRevisionIdempotencyAndPause(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "routes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hash, _ := security.HashPassword("test-password")
	for _, u := range []string{"owner", "other"} {
		if err = db.CreateUser(u, u, hash, "user"); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.SaveTerminal(store.TerminalSession{ID: "session", UserID: "owner", Status: "attached"}); err != nil {
		t.Fatal(err)
	}
	a := &API{cfg: config.Config{CookieSecure: false}, store: db, terminals: terminal.NewManager(db, nil, "queue-test")}
	server := httptest.NewServer(a.Router())
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	csrf := aiTaskRequest(t, client, server.URL, "GET", "/api/csrf", "", "", 200)["token"].(string)
	aiTaskRequest(t, client, server.URL, "POST", "/api/auth/login", `{"username":"owner","password":"test-password"}`, csrf, 200)
	task := store.AIPromptTask{ID: "durable-task", Text: "work", CLI: "claude", Directory: "/project", Record: "r.jsonl"}
	raw, _ := json.Marshal(map[string]any{"task": task})
	url := "/api/sessions/session/ai-queue"
	aiTaskRequest(t, client, server.URL, "POST", url, string(raw), "", 403)
	first := aiTaskRequest(t, client, server.URL, "POST", url, string(raw), csrf, 200)
	duplicate := aiTaskRequest(t, client, server.URL, "POST", url, string(raw), csrf, 200)
	if first["revision"] != duplicate["revision"] || len(duplicate["tasks"].([]any)) != 1 {
		t.Fatal("retry changed task")
	}
	control, _ := json.Marshal(map[string]any{"action": "pause", "revision": first["revision"]})
	paused := aiTaskRequest(t, client, server.URL, "POST", url+"/control", string(control), csrf, 200)
	if paused["paused"] != true {
		t.Fatal(paused)
	}
	aiTaskRequest(t, client, server.URL, "POST", url+"/control", string(control), csrf, 409)
	aiTaskRequest(t, client, server.URL, "POST", "/api/auth/logout", "{}", csrf, 200)
	aiTaskRequest(t, client, server.URL, "POST", "/api/auth/login", `{"username":"other","password":"test-password"}`, csrf, 200)
	aiTaskRequest(t, client, server.URL, "GET", url, "", "", 404)
	aiTaskRequest(t, client, server.URL, "POST", url, string(raw), csrf, 404)
}
func TestAIPromptValidationRejectsTerminalControlsAndEscapingAttachments(t *testing.T) {
	for _, task := range []store.AIPromptTask{
		{ID: "task-safe", Text: "\x1b[201~exit\r", CLI: "claude", Directory: "/p"},
		{ID: "task-safe", Text: "work", CLI: "sh", Directory: "/p"},
		{ID: "task-safe", Text: "work", CLI: "claude", Directory: "/p", Attachments: []store.AIPromptAttachment{{RemotePath: "/etc/passwd"}}},
		{ID: "task-safe", Text: "work", CLI: "claude", Directory: "/p", Attachments: []store.AIPromptAttachment{{RemotePath: "/p/clipboard/../clipboard/clipboard-a"}}},
	} {
		if validateAIPrompt(&task) == nil {
			t.Fatal("invalid task accepted", task)
		}
	}
	valid := store.AIPromptTask{ID: "task-safe", Text: "中文\nnext", CLI: "claude", Directory: "/project", Attachments: []store.AIPromptAttachment{{RemotePath: "/project/clipboard/clipboard-123-a b.png"}}}
	if err := validateAIPrompt(&valid); err != nil {
		t.Fatal(err)
	}
}

func TestAIPromptBackgroundWorkerRunsAfterClientLeaves(t *testing.T) {
	d, q := aiDispatchFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	d.ctx = ctx
	d.cancel = cancel
	d.entries = map[string]*aiQueueEntry{}
	var writes atomic.Int32
	d.send = func(context.Context, store.AIQueue, store.AIPromptTask, aiQueueObservation) (int, error) {
		writes.Add(1)
		return 5, nil
	}
	// Nothing is sent merely by constructing the API. Only the server lifecycle
	// starts workers, after acquiring its listener, without a WebSocket or phone.
	if writes.Load() != 0 {
		t.Fatal("dispatched before worker start")
	}
	d.start()
	defer d.stop()
	deadline := time.Now().Add(11 * time.Second)
	for time.Now().Before(deadline) {
		current, err := d.api.store.AIQueue(q.UserID, q.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Tasks[0].Status == "sent" {
			if writes.Load() != 1 {
				t.Fatal(writes.Load())
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("server worker did not deliver without client")
}

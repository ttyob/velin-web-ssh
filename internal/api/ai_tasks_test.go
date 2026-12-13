package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/ttyob/velin-web-ssh/internal/config"
	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/store"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

func TestAITaskDelayTiers(t *testing.T) {
	cases := map[string]time.Duration{
		aiTaskStateRunning:     aiTaskPollRunning,
		aiTaskStateAwaiting:    aiTaskPollRunning,
		aiTaskStateIdle:        aiTaskPollIdle,
		aiTaskStatePending:     aiTaskPollUnavailable,
		aiTaskStateUnavailable: aiTaskPollUnavailable,
		aiTaskStateError:       aiTaskPollUnavailable,
	}
	for state, want := range cases {
		if got := aiTaskDelay(state); got != want {
			t.Fatalf("aiTaskDelay(%q)=%v want %v", state, got, want)
		}
	}
	if !(aiTaskPollRunning < aiTaskPollIdle && aiTaskPollIdle < aiTaskPollUnavailable) {
		t.Fatalf("poll tiers are not increasing: %v %v %v", aiTaskPollRunning, aiTaskPollIdle, aiTaskPollUnavailable)
	}
}

func TestAITaskStateRankPutsApprovalFirst(t *testing.T) {
	order := []string{aiTaskStateAwaiting, aiTaskStateRunning, aiTaskStateError, aiTaskStatePending, aiTaskStateIdle, aiTaskStateUnavailable}
	for index := 1; index < len(order); index++ {
		if aiTaskStateRank(order[index-1]) >= aiTaskStateRank(order[index]) {
			t.Fatalf("rank(%q) >= rank(%q)", order[index-1], order[index])
		}
	}
}

func TestAITaskLastMessageSkipsThinkingAndEmptyReplies(t *testing.T) {
	messages := []aiTranscriptMessage{
		{ID: "a", Role: "assistant", Content: "旧回答"},
		{ID: "b", Role: "user", Content: "继续"},
		{ID: "c", Role: "assistant", Content: "<thinking>先分析</thinking>还剩两段"},
		{ID: "d", Role: "assistant", Content: "只有结论\n\n第二段"},
	}
	if got := aiTaskLastMessage(messages); got != "只有结论 第二段" {
		t.Fatalf("last message=%q", got)
	}
	closed := []aiTranscriptMessage{{Role: "assistant", Content: "  <think>内部推理</think>  最终结论  "}}
	if got := aiTaskLastMessage(closed); got != "最终结论" {
		t.Fatalf("thinking block leaked: %q", got)
	}
	if got := aiTaskLastMessage([]aiTranscriptMessage{{Role: "assistant", Content: "<thinking>没写完的推理"}}); got != "" {
		t.Fatalf("think-only reply leaked: %q", got)
	}
	if got := aiTaskLastMessage(nil); got != "" {
		t.Fatalf("empty transcript=%q", got)
	}
	long := strings.Repeat("多", 260)
	capped := aiTaskLastMessage([]aiTranscriptMessage{{Role: "assistant", Content: long}})
	if runes := []rune(capped); len(runes) != 201 || !strings.HasSuffix(capped, "…") {
		t.Fatalf("long message not capped: %d runes", len(runes))
	}
}

func aiTaskTestWatch(now time.Time) *aiTaskWatch {
	return &aiTaskWatch{
		userID:       "owner",
		sessionID:    "session-1",
		notify:       true,
		lastClientAt: now.Add(-5 * time.Minute),
		snapshot: aiTaskSnapshot{
			SessionID: "session-1",
			Name:      "后端开发",
			State:     aiTaskStatePending,
			Notify:    true,
			UpdatedAt: now.UTC(),
		},
	}
}

func drainAITaskNotices(center *aiTaskCenter) []aiTaskNotice {
	notices := make([]aiTaskNotice, 0, 4)
	for {
		select {
		case notice := <-center.notices:
			notices = append(notices, notice)
		default:
			return notices
		}
	}
}

func drainAITaskEvents(events chan aiTaskEvent) []string {
	states := make([]string, 0, 4)
	for {
		select {
		case event := <-events:
			states = append(states, event.Task.State)
		default:
			return states
		}
	}
}

func TestAITaskApplyDebouncesAndNotifiesEachAttentionStateOnce(t *testing.T) {
	center := newAITaskCenter(nil)
	center.notify = func(context.Context, aiTaskNotice) {}
	now := time.Now()
	watch := aiTaskTestWatch(now)
	subID, events := center.subscribe("owner")
	defer center.unsubscribe(subID)

	apply := func(state string, at time.Time) {
		t.Helper()
		center.apply(watch, aiTaskSnapshot{SessionID: watch.sessionID, State: state, UpdatedAt: at.UTC()}, at)
	}

	// A new state has to survive aiTaskStateDebounce before it is committed.
	apply(aiTaskStateRunning, now)
	apply(aiTaskStateRunning, now.Add(400*time.Millisecond))
	if watch.snapshot.State != aiTaskStatePending {
		t.Fatalf("running was committed before the debounce window: %s", watch.snapshot.State)
	}
	apply(aiTaskStateRunning, now.Add(aiTaskStateDebounce+100*time.Millisecond))
	if watch.snapshot.State != aiTaskStateRunning {
		t.Fatalf("running was not committed: %s", watch.snapshot.State)
	}
	if watch.snapshot.TurnStarted.IsZero() {
		t.Fatal("running turn did not record a start time")
	}

	apply(aiTaskStateAwaiting, now.Add(2*time.Second))
	apply(aiTaskStateAwaiting, now.Add(2*time.Second+aiTaskStateDebounce+100*time.Millisecond))
	if watch.snapshot.State != aiTaskStateAwaiting {
		t.Fatalf("awaiting was not committed: %s", watch.snapshot.State)
	}

	apply(aiTaskStateIdle, now.Add(4*time.Second))
	apply(aiTaskStateIdle, now.Add(4*time.Second+aiTaskStateDebounce+100*time.Millisecond))
	if watch.snapshot.State != aiTaskStateIdle {
		t.Fatalf("idle was not committed: %s", watch.snapshot.State)
	}
	if !watch.snapshot.TurnStarted.IsZero() {
		t.Fatal("finished turn kept a start time")
	}

	notices := drainAITaskNotices(center)
	if len(notices) != 2 {
		t.Fatalf("notices=%d want 2: %+v", len(notices), notices)
	}
	if notices[0].kind != "awaiting" || notices[0].task.State != aiTaskStateAwaiting {
		t.Fatalf("first notice=%+v", notices[0])
	}
	if notices[1].kind != "finished" || notices[1].task.State != aiTaskStateIdle {
		t.Fatalf("second notice=%+v", notices[1])
	}
	if notices[1].duration <= 0 {
		t.Fatalf("finished notice lost the turn duration: %v", notices[1].duration)
	}
	if notices[1].task.LastSeconds <= 0 {
		t.Fatalf("finished snapshot lost the turn duration: %d", notices[1].task.LastSeconds)
	}

	if states := drainAITaskEvents(events); strings.Join(states, ",") != "running,awaiting_input,idle" {
		t.Fatalf("events=%v", states)
	}
}

func TestAITaskApplyIgnoresTransientBlip(t *testing.T) {
	center := newAITaskCenter(nil)
	center.notify = func(context.Context, aiTaskNotice) {}
	now := time.Now()
	watch := aiTaskTestWatch(now)
	watch.snapshot.State = aiTaskStateRunning
	watch.snapshot.TurnStarted = now.Add(-time.Minute)

	apply := func(state string, at time.Time) {
		t.Helper()
		center.apply(watch, aiTaskSnapshot{SessionID: watch.sessionID, State: state, UpdatedAt: at.UTC()}, at)
	}

	// A capture hiccup that reports "awaiting" for one probe must not notify...
	apply(aiTaskStateAwaiting, now)
	apply(aiTaskStateRunning, now.Add(500*time.Millisecond))
	if watch.snapshot.State != aiTaskStateRunning {
		t.Fatalf("blip was committed: %s", watch.snapshot.State)
	}
	if notices := drainAITaskNotices(center); len(notices) != 0 {
		t.Fatalf("blip produced notices: %+v", notices)
	}

	// ...and it must not prime the debounce for the next real approval either.
	apply(aiTaskStateAwaiting, now.Add(time.Second))
	apply(aiTaskStateAwaiting, now.Add(time.Second+aiTaskStateDebounce/2))
	if watch.snapshot.State != aiTaskStateRunning {
		t.Fatalf("second blip was committed: %s", watch.snapshot.State)
	}
	apply(aiTaskStateAwaiting, now.Add(time.Second+aiTaskStateDebounce+100*time.Millisecond))
	if watch.snapshot.State != aiTaskStateAwaiting {
		t.Fatalf("real approval was not committed: %s", watch.snapshot.State)
	}
	if notices := drainAITaskNotices(center); len(notices) != 1 || notices[0].kind != "awaiting" {
		t.Fatalf("notices=%+v", notices)
	}
}

func TestAITaskApplySkipsNoticesWhileTheConversationIsOpen(t *testing.T) {
	center := newAITaskCenter(nil)
	center.notify = func(context.Context, aiTaskNotice) {}
	now := time.Now()
	watch := aiTaskTestWatch(now)
	watch.snapshot.State = aiTaskStateRunning
	watch.snapshot.TurnStarted = now.Add(-time.Minute)
	watch.lastClientAt = now.Add(-time.Second)

	center.apply(watch, aiTaskSnapshot{SessionID: watch.sessionID, State: aiTaskStateIdle, UpdatedAt: now.UTC()}, now)
	center.apply(watch, aiTaskSnapshot{SessionID: watch.sessionID, State: aiTaskStateIdle, UpdatedAt: now.Add(2 * time.Second).UTC()}, now.Add(2*time.Second))
	if watch.snapshot.State != aiTaskStateIdle {
		t.Fatalf("state=%s", watch.snapshot.State)
	}
	if notices := drainAITaskNotices(center); len(notices) != 0 {
		t.Fatalf("open conversation still notified: %+v", notices)
	}
}

func TestAITaskPublishIsScopedToOneUser(t *testing.T) {
	center := newAITaskCenter(nil)
	ownerID, owner := center.subscribe("owner")
	defer center.unsubscribe(ownerID)
	otherID, other := center.subscribe("other")
	defer center.unsubscribe(otherID)

	center.publish(aiTaskEventOf("owner", aiTaskSnapshot{SessionID: "session-1", State: aiTaskStateAwaiting}, aiTaskStateRunning))
	if states := drainAITaskEvents(owner); len(states) != 1 {
		t.Fatalf("owner events=%v", states)
	}
	if states := drainAITaskEvents(other); len(states) != 0 {
		t.Fatalf("other user received %v", states)
	}
}

func TestAITaskSeenRefreshesOnlyWatchedSessions(t *testing.T) {
	center := newAITaskCenter(nil)
	now := time.Now()
	watch := aiTaskTestWatch(now)
	watch.lastClientAt = now.Add(-2 * time.Minute)
	center.watches[aiTaskKey("owner", watch.sessionID)] = watch

	center.seen("owner", watch.sessionID)
	watch.mu.Lock()
	fresh := watch.lastClientAt
	watch.mu.Unlock()
	if time.Since(fresh) > time.Second {
		t.Fatalf("seen did not refresh the clock: %v", fresh)
	}

	// Unwatched and foreign sessions must not be registered as a side effect.
	center.seen("owner", "not-watched")
	center.seen("other", watch.sessionID)
	center.mu.Lock()
	count := len(center.watches)
	center.mu.Unlock()
	if count != 1 {
		t.Fatalf("seen created watches: %d", count)
	}
}

func TestAITaskDueWatchesCapsWithoutStallingTheRest(t *testing.T) {
	center := newAITaskCenter(nil)
	now := time.Now()
	ordered := make([]*aiTaskWatch, 0, aiTaskMaxPerTick+2)
	for index := 0; index < aiTaskMaxPerTick+2; index++ {
		watch := &aiTaskWatch{
			userID:    "owner",
			sessionID: fmt.Sprintf("session-%d", index),
			nextAt:    now.Add(-time.Duration(aiTaskMaxPerTick+2-index) * time.Second),
			snapshot:  aiTaskSnapshot{SessionID: fmt.Sprintf("session-%d", index), State: aiTaskStateIdle},
		}
		center.watches[aiTaskKey("owner", watch.sessionID)] = watch
		ordered = append(ordered, watch)
	}

	first := center.dueWatches(now)
	if len(first) != aiTaskMaxPerTick {
		t.Fatalf("first batch=%d want %d", len(first), aiTaskMaxPerTick)
	}
	if first[0] != ordered[0] || first[1] != ordered[1] {
		t.Fatal("batch did not start with the longest-waiting watches")
	}
	second := center.dueWatches(now)
	if len(second) != 2 || second[0] != ordered[aiTaskMaxPerTick] {
		t.Fatalf("leftover batch=%d, watches past the cap were starved", len(second))
	}
	if third := center.dueWatches(now); len(third) != 0 {
		t.Fatalf("third batch=%d", len(third))
	}
}

func TestAITaskPublishRacesUnsubscribeSafely(t *testing.T) {
	center := newAITaskCenter(nil)
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for index := 0; index < 500; index++ {
			center.publish(aiTaskEventOf("owner", aiTaskSnapshot{SessionID: "session-1", State: aiTaskStateRunning}, ""))
		}
	}()
	go func() {
		defer wg.Done()
		for index := 0; index < 200; index++ {
			id, channel := center.subscribe("owner")
			_ = channel
			center.unsubscribe(id)
		}
	}()
	go func() {
		defer wg.Done()
		for index := 0; index < 200; index++ {
			id, channel := center.subscribe("other")
			_ = channel
			center.unsubscribe(id)
		}
	}()
	// Drain what arrives so buffered sends stay non-blocking under contention.
	done := make(chan struct{})
	go func() {
		defer close(done)
		wg.Wait()
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("publish/unsubscribe deadlocked")
	}
}

func aiTaskRequest(t *testing.T, client *http.Client, base, method, path, body, csrf string, want int) map[string]any {
	t.Helper()
	request, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	if csrf != "" {
		request.Header.Set("X-CSRF-Token", csrf)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload map[string]any
	_ = json.NewDecoder(response.Body).Decode(&payload)
	if response.StatusCode != want {
		t.Fatalf("%s %s status=%d want %d: %v", method, path, response.StatusCode, want, payload)
	}
	return payload
}

func TestAITaskRoutesDeliverScopedSnapshots(t *testing.T) {
	database, err := store.Open(filepath.Join(t.TempDir(), "ai-tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	hash, err := security.HashPassword("test-password")
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"owner", "other"} {
		if err = database.CreateUser(user, user, hash, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	a := &API{
		cfg:       config.Config{CookieSecure: false, DeploymentID: "ai-task-routes"},
		store:     database,
		terminals: terminal.NewManager(database, nil, "ai-task-routes"),
	}
	a.aiTasks = newAITaskCenter(a)
	a.aiTasks.start()
	defer a.aiTasks.stop()
	server := httptest.NewServer(a.Router())
	defer server.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}

	csrf := aiTaskRequest(t, client, server.URL, http.MethodGet, "/api/csrf", "", "", http.StatusOK)["token"].(string)
	aiTaskRequest(t, client, server.URL, http.MethodPost, "/api/auth/login",
		"{\"username\":\"owner\",\"password\":\"test-password\"}", csrf, http.StatusOK)

	list := aiTaskRequest(t, client, server.URL, http.MethodGet, "/api/ai/tasks", "", "", http.StatusOK)
	if tasks, ok := list["tasks"].([]any); !ok || len(tasks) != 0 {
		t.Fatalf("initial list=%v", list["tasks"])
	}
	failed := aiTaskRequest(t, client, server.URL, http.MethodPost, "/api/ai/tasks", "{\"sessionID\":\"missing\"}", csrf, http.StatusConflict)
	if failed["code"] != "ai_task_watch_failed" {
		t.Fatalf("watch error=%v", failed)
	}
	aiTaskRequest(t, client, server.URL, http.MethodDelete, "/api/ai/tasks/missing", "", csrf, http.StatusNotFound)

	dialer := websocket.Dialer{Jar: jar}
	conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws/ai/tasks", http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var initial map[string]any
	if err = conn.ReadJSON(&initial); err != nil {
		t.Fatal(err)
	}
	if initial["type"] != "tasks" {
		t.Fatalf("initial frame=%v", initial)
	}
	if tasks, ok := initial["tasks"].([]any); !ok || len(tasks) != 0 {
		t.Fatalf("initial tasks=%v", initial["tasks"])
	}

	// Publish another account's transition first: if it leaked, it would arrive
	// before the owner's event and the next read would decode the wrong session.
	a.aiTasks.publish(aiTaskEventOf("other", aiTaskSnapshot{SessionID: "other-session", State: aiTaskStateAwaiting}, aiTaskStateRunning))
	a.aiTasks.publish(aiTaskEventOf("owner", aiTaskSnapshot{SessionID: "session-1", State: aiTaskStateAwaiting}, aiTaskStateRunning))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var event aiTaskEvent
	if err = conn.ReadJSON(&event); err != nil {
		t.Fatal(err)
	}
	if event.Type != "task" || event.Task.SessionID != "session-1" || event.Task.State != aiTaskStateAwaiting || event.Previous != aiTaskStateRunning {
		t.Fatalf("event=%+v", event)
	}
}

func TestAITaskSnapshotExposesCompletionSignature(t *testing.T) {
	data, err := json.Marshal(aiTaskSnapshot{
		SessionID: "session", State: aiTaskStateIdle, TranscriptSignature: "turn-signature",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"turnSignature":"turn-signature"`) {
		t.Fatalf("snapshot=%s", data)
	}
}

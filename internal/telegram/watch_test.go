package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
)

func TestWatchMaintainsOneMessagePerActivity(t *testing.T) {
	m, sessions, api, binding, token := setup(t)
	ctx := context.Background()
	client := clientFor(t, m, api)
	if err := m.toggleWatch(ctx, binding, token, sessions.sessions[0], 0); err != nil {
		t.Fatal(err)
	}
	load := func() watchState {
		t.Helper()
		var raw string
		if err := m.store.DB.QueryRow("SELECT state FROM telegram_subscriptions WHERE user_id=? AND session_id=?", binding.UserID, "session-1").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var state watchState
		if err := json.Unmarshal([]byte(raw), &state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	advance := func(output bool, input bool) {
		sessions.mu.Lock()
		if output {
			sessions.offset++
			sessions.last = time.Now()
		}
		if input {
			sessions.lastInput = time.Now()
		}
		sessions.mu.Unlock()
	}

	advance(false, true)
	m.watchOnce(ctx, client, m.cfg)
	messages := api.all()
	if len(messages) != 1 || messages[0].Method != "sendMessage" || !strings.Contains(messages[0].Text, "会话开始有新活动") {
		t.Fatal("input-only activity did not create one notification", messages)
	}
	if !strings.Contains(messages[0].Text, "test passed") || !strings.Contains(messages[0].Text, "ready") {
		t.Fatal("notification omitted recent terminal content", messages[0].Text)
	}
	notificationID := messages[0].ID

	state := load()
	state.LastRefresh = time.Now().Add(-31 * time.Second)
	state.LastActivity = time.Now().Add(-time.Minute)
	raw, _ := json.Marshal(state)
	if _, err := m.store.DB.Exec("UPDATE telegram_subscriptions SET state=? WHERE user_id=? AND session_id=?", string(raw), binding.UserID, "session-1"); err != nil {
		t.Fatal(err)
	}
	sessions.mu.Lock()
	sessions.output = "build step 2\nstill running"
	sessions.mu.Unlock()
	advance(true, false)
	m.watchOnce(ctx, client, m.cfg)
	messages = api.all()
	if len(messages) != 2 || messages[1].Method != "editMessageText" || messages[1].ID != notificationID || !strings.Contains(messages[1].Text, "still running") {
		t.Fatal("continuous output did not edit the same notification", messages)
	}

	state = load()
	state.LastActivity = time.Now().Add(-91 * time.Second)
	state.LastRefresh = time.Now().Add(-31 * time.Second)
	raw, _ = json.Marshal(state)
	if _, err := m.store.DB.Exec("UPDATE telegram_subscriptions SET state=? WHERE user_id=? AND session_id=?", string(raw), binding.UserID, "session-1"); err != nil {
		t.Fatal(err)
	}
	m.watchOnce(ctx, client, m.cfg)
	messages = api.all()
	if len(messages) != 3 || messages[2].Method != "editMessageText" || messages[2].ID != notificationID || !strings.Contains(messages[2].Text, "会话已静止") || !strings.Contains(messages[2].Text, "静默不代表任务完成") {
		t.Fatal("idle state did not finalize the same notification", messages)
	}
	m.watchOnce(ctx, client, m.cfg)
	if len(api.all()) != 3 {
		t.Fatal("idle state spammed messages")
	}

	advance(true, false)
	m.watchOnce(ctx, client, m.cfg)
	messages = api.all()
	if len(messages) != 4 || messages[3].Method != "sendMessage" || messages[3].ID == notificationID {
		t.Fatal("new activity did not create a new alert", messages)
	}
	newID := messages[3].ID
	var routed string
	if err := m.store.DB.QueryRow("SELECT session_id FROM telegram_routes WHERE chat_id=? AND message_id=?", binding.ChatID, newID).Scan(&routed); err != nil || routed != "session-1" {
		t.Fatal("notification replies have no session route", routed, err)
	}

	if _, err := m.store.DB.Exec("UPDATE session_bridge_tokens SET enabled=0 WHERE id=?", token.ID); err != nil {
		t.Fatal(err)
	}
	advance(true, false)
	m.watchOnce(ctx, client, m.cfg)
	if len(api.all()) != 4 {
		t.Fatal("revoked token continued notifying")
	}
	if _, err := m.store.DB.Exec(`UPDATE session_bridge_tokens SET enabled=1,host_ids='[]',session_ids='["session-2"]' WHERE id=?`, token.ID); err != nil {
		t.Fatal(err)
	}
	m.watchOnce(ctx, client, m.cfg)
	if m.subscribed(binding, "session-1") || len(api.all()) != 4 {
		t.Fatal("inaccessible session subscription was not removed")
	}
}

func TestNotificationTextIsCompleteWithinTelegramLimit(t *testing.T) {
	now := time.Now()
	state := watchState{LastInput: now, LastOutput: now, LastActivity: now}
	output := strings.Repeat("line with <tag> and 中文\n", 2000)
	message := notificationMessage(sessionbridge.Session{Name: "Codex", HostName: "prod", Attached: true}, "refreshed", output, "当前仍在执行测试。", state, now)
	if utf16Length(message) > telegramTextLimit {
		t.Fatalf("message has %d units", utf16Length(message))
	}
	if !strings.Contains(message, "line with &lt;tag&gt;") || !strings.Contains(message, "当前仍在执行测试") {
		t.Fatal("message lost escaping or content", message)
	}
	if strings.Contains(message, "查看全文") || strings.Contains(message, "expandable") {
		t.Fatal("notification contains an expansion control")
	}
}

func TestTelegramOutputSummaryCollapsesSpinnerRedraws(t *testing.T) {
	got := telegramOutputSummary("⠋ build\n⠙ build\n⠹ build\nwarning: retry\nwarning: retry", 20)
	if got != "⠋ build\nwarning: retry" {
		t.Fatalf("spinner redraw was not collapsed: %q", got)
	}
	unchanged := telegramOutputSummary("same log\nreal work\nsame log", 20)
	if unchanged != "same log\nreal work\nsame log" {
		t.Fatalf("non-adjacent logs were removed: %q", unchanged)
	}
}

func TestPauseSkipsWatcherUntilExpiry(t *testing.T) {
	m, sessions, api, binding, token := setup(t)
	ctx := context.Background()
	c := clientFor(t, m, api)
	if err := m.toggleWatch(ctx, binding, token, sessions.sessions[0], 0); err != nil {
		t.Fatal(err)
	}
	if err := m.Pause(binding.UserID, "session-1", time.Now().Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	sessions.mu.Lock()
	sessions.offset++
	sessions.last = time.Now()
	sessions.mu.Unlock()
	m.watchOnce(ctx, c, m.cfg)
	if messages := api.all(); len(messages) != 0 {
		t.Fatal("paused subscription sent a notification", messages)
	}
	items, err := m.Subscriptions(binding.UserID)
	if err != nil || len(items) != 1 || items[0].PausedUntil == nil {
		t.Fatal("pause was not exposed", items, err)
	}
	if _, err = m.store.DB.Exec("UPDATE telegram_subscriptions SET paused_until=? WHERE user_id=? AND session_id=?", stamp(time.Now().Add(-time.Minute)), binding.UserID, "session-1"); err != nil {
		t.Fatal(err)
	}
	m.watchOnce(ctx, c, m.cfg)
	if messages := api.all(); len(messages) != 1 {
		t.Fatal("expired pause did not resume notifications", messages)
	}
}

func TestRefreshedNotificationSkipsStableContent(t *testing.T) {
	m, sessions, api, binding, token := setup(t)
	ctx := context.Background()
	c := clientFor(t, m, api)
	if err := m.toggleWatch(ctx, binding, token, sessions.sessions[0], 0); err != nil {
		t.Fatal(err)
	}
	sessions.mu.Lock()
	sessions.offset++
	sessions.last = time.Now()
	sessions.mu.Unlock()
	m.watchOnce(ctx, c, m.cfg)
	first := api.all()
	if len(first) != 1 || first[0].Method != "sendMessage" {
		t.Fatalf("initial notification=%+v", first)
	}
	var raw string
	if err := m.store.DB.QueryRow("SELECT state FROM telegram_subscriptions WHERE user_id=? AND session_id=?", binding.UserID, "session-1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var state watchState
	_ = json.Unmarshal([]byte(raw), &state)
	state.LastRefresh = time.Now().Add(-time.Minute)
	state.LastActivity = time.Now().Add(-time.Minute)
	rawBytes, _ := json.Marshal(state)
	if _, err := m.store.DB.Exec("UPDATE telegram_subscriptions SET state=? WHERE user_id=? AND session_id=?", string(rawBytes), binding.UserID, "session-1"); err != nil {
		t.Fatal(err)
	}
	// A cursor change triggers refreshed, while capture text remains stable.
	sessions.mu.Lock()
	sessions.offset++
	sessions.last = time.Now()
	sessions.mu.Unlock()
	m.watchOnce(ctx, c, m.cfg)
	if messages := api.all(); len(messages) != 1 {
		t.Fatal("stable content edited Telegram again", messages)
	}
}

func TestForegroundProcessEndIsReportedFromObservedState(t *testing.T) {
	m, sessions, api, binding, token := setup(t)
	ctx := context.Background()
	c := clientFor(t, m, api)
	if err := m.toggleWatch(ctx, binding, token, sessions.sessions[0], 0); err != nil {
		t.Fatal(err)
	}
	sessions.mu.Lock()
	sessions.foreground = []string{"codex --resume"}
	sessions.offset++
	sessions.last = time.Now()
	sessions.mu.Unlock()
	m.watchOnce(ctx, c, m.cfg)
	sessions.mu.Lock()
	sessions.foreground = nil
	sessions.mu.Unlock()
	var raw string
	if err := m.store.DB.QueryRow("SELECT state FROM telegram_subscriptions WHERE user_id=? AND session_id=?", binding.UserID, "session-1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var state watchState
	_ = json.Unmarshal([]byte(raw), &state)
	state.LastActivity = time.Now().Add(-2 * time.Minute)
	rawBytes, _ := json.Marshal(state)
	if _, err := m.store.DB.Exec("UPDATE telegram_subscriptions SET state=? WHERE user_id=? AND session_id=?", string(rawBytes), binding.UserID, "session-1"); err != nil {
		t.Fatal(err)
	}
	m.watchOnce(ctx, c, m.cfg)
	messages := api.all()
	if len(messages) < 2 || !strings.Contains(messages[len(messages)-1].Text, "codex --resume（已结束）") {
		t.Fatalf("observed process completion missing: %+v", messages)
	}
}

func TestOnlyIdleNotificationUsesAISummary(t *testing.T) {
	ai := &fakeAI{configured: true, result: "测试仍在运行。"}
	m, sessions, api, binding, token, _ := setupWithAI(t, ai)
	ctx := context.Background()
	c := clientFor(t, m, api)
	m.cfg.AISummary = true
	if err := m.toggleWatch(ctx, binding, token, sessions.sessions[0], 0); err != nil {
		t.Fatal(err)
	}
	sessions.mu.Lock()
	sessions.offset++
	sessions.last = time.Now()
	sessions.mu.Unlock()
	m.watchOnce(ctx, c, m.cfg)
	if ai.calls != 0 {
		t.Fatalf("start notification called AI %d times", ai.calls)
	}
	var raw string
	if err := m.store.DB.QueryRow("SELECT state FROM telegram_subscriptions WHERE user_id=? AND session_id=?", binding.UserID, "session-1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var state watchState
	_ = json.Unmarshal([]byte(raw), &state)
	state.LastActivity = time.Now().Add(-2 * time.Minute)
	state.LastRefresh = time.Now().Add(-time.Minute)
	rawBytes, _ := json.Marshal(state)
	if _, err := m.store.DB.Exec("UPDATE telegram_subscriptions SET state=? WHERE user_id=? AND session_id=?", string(rawBytes), binding.UserID, "session-1"); err != nil {
		t.Fatal(err)
	}
	m.watchOnce(ctx, c, m.cfg)
	if ai.calls != 1 {
		t.Fatalf("idle notification called AI %d times", ai.calls)
	}
}

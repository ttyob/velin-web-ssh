package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAITaskNotifyDefaultsToEnabledAndPersists(t *testing.T) {
	m, _, _, binding, _ := setup(t)
	enabled, err := m.AITaskNotify(binding.UserID)
	if err != nil || !enabled {
		t.Fatalf("default=%v err=%v want enabled", enabled, err)
	}
	if err = m.SetAITaskNotify(binding.UserID, false); err != nil {
		t.Fatal(err)
	}
	if enabled, err = m.AITaskNotify(binding.UserID); err != nil || enabled {
		t.Fatalf("after opt-out=%v err=%v want disabled", enabled, err)
	}
	if err = m.SetAITaskNotify(binding.UserID, true); err != nil {
		t.Fatal(err)
	}
	if enabled, err = m.AITaskNotify(binding.UserID); err != nil || !enabled {
		t.Fatalf("after opt-in=%v err=%v want enabled", enabled, err)
	}
	if enabled, err = m.AITaskNotify("other"); err != nil || !enabled {
		t.Fatalf("unbound user default=%v err=%v want enabled", enabled, err)
	}
	// telegram_ai_tasks references telegram_bindings, so an unbound account must
	// be told to pair first rather than failing on a foreign key.
	if err = m.SetAITaskNotify("other", true); !errors.Is(err, ErrNotBound) {
		t.Fatalf("unbound save err=%v want ErrNotBound", err)
	}
}

func TestAITaskMessageFormats(t *testing.T) {
	base := AITaskNotice{SessionName: "后端开发", HostName: "开发服务器", Directory: "/srv/app", CLI: "codex", Label: "Codex"}
	awaiting := base
	awaiting.State = "awaiting_input"
	awaiting.PendingTitle = "是否允许执行 go test"
	content := aiTaskMessage(awaiting)
	for _, want := range []string{"Codex · 等待确认", "后端开发 · 开发服务器", "/srv/app", "是否允许执行 go test", "请打开会话查看选项后确认"} {
		if !strings.Contains(content, want) {
			t.Fatalf("awaiting message missing %q: %s", want, content)
		}
	}

	finished := base
	finished.State = "idle"
	finished.TurnDuration = 95 * time.Second
	finished.LastMessage = "全部测试通过"
	content = aiTaskMessage(finished)
	for _, want := range []string{"Codex · 任务完成", "本次执行 1 分 35 秒", "全部测试通过"} {
		if !strings.Contains(content, want) {
			t.Fatalf("finished message missing %q: %s", want, content)
		}
	}

	exited := base
	exited.State = "unavailable"
	if content = aiTaskMessage(exited); !strings.Contains(content, "Codex · 会话结束") {
		t.Fatalf("exited message=%s", content)
	}

	if content = aiTaskMessage(AITaskNotice{State: "running"}); content != "" {
		t.Fatalf("running state should not notify: %s", content)
	}
	upper := AITaskNotice{State: "idle", CLI: "claude"}
	if content = aiTaskMessage(upper); !strings.Contains(content, "CLAUDE · 任务完成") {
		t.Fatalf("cli fallback label=%s", content)
	}
}

func TestAITaskDurationFormatting(t *testing.T) {
	cases := map[time.Duration]string{
		0:                             "0 秒",
		42 * time.Second:              "42 秒",
		2*time.Minute + 5*time.Second: "2 分 5 秒",
		3*time.Hour + 20*time.Minute:  "3 小时 20 分",
	}
	for input, want := range cases {
		if got := aiTaskDuration(input); got != want {
			t.Fatalf("aiTaskDuration(%v)=%q want %q", input, got, want)
		}
	}
	if got := aiTaskDuration(-time.Minute); got != "0 秒" {
		t.Fatalf("negative duration=%q", got)
	}
}

func attachNotificationClient(t *testing.T, m *Module, api *fakeAPI) {
	t.Helper()
	client := clientFor(t, m, api)
	done := make(chan struct{})
	close(done)
	m.control.Lock()
	m.run = &runtime{cancel: func() {}, done: done, client: client}
	m.control.Unlock()
}

func TestNotifyAITaskSendsOneMessageWithSessionButton(t *testing.T) {
	m, _, api, binding, _ := setup(t)
	attachNotificationClient(t, m, api)
	notice := AITaskNotice{SessionID: "session-1", SessionName: "后端开发", HostName: "开发服务器", CLI: "codex", Label: "Codex", State: "awaiting_input", PendingTitle: "是否允许执行 go test"}
	if err := m.NotifyAITask(context.Background(), binding.UserID, notice); err != nil {
		t.Fatal(err)
	}
	messages := api.all()
	if len(messages) != 1 || messages[0].Method != "sendMessage" {
		t.Fatalf("messages=%+v", messages)
	}
	if messages[0].Chat != binding.ChatID {
		t.Fatalf("chat=%d want %d", messages[0].Chat, binding.ChatID)
	}
	if !strings.Contains(messages[0].Text, "等待确认") {
		t.Fatalf("text=%s", messages[0].Text)
	}
	rows := messages[0].Markup.Rows
	if len(rows) != 1 || len(rows[0]) != 1 || rows[0][0].Text != "打开终端" {
		t.Fatalf("markup=%+v", messages[0].Markup)
	}
	if !strings.Contains(rows[0][0].URL, "session=session-1") {
		t.Fatalf("button url=%s", rows[0][0].URL)
	}

	// Opting out must silence later transitions without touching the bot itself.
	if err := m.SetAITaskNotify(binding.UserID, false); err != nil {
		t.Fatal(err)
	}
	if err := m.NotifyAITask(context.Background(), binding.UserID, notice); err != nil {
		t.Fatal(err)
	}
	if messages = api.all(); len(messages) != 1 {
		t.Fatalf("opt-out still delivered: %d messages", len(messages))
	}
}

func TestNotifyAITaskIsSilentWhenBotStopped(t *testing.T) {
	m, _, api, binding, _ := setup(t)
	notice := AITaskNotice{SessionID: "session-1", CLI: "codex", State: "idle"}
	if err := m.NotifyAITask(context.Background(), binding.UserID, notice); err != nil {
		t.Fatal(err)
	}
	if messages := api.all(); len(messages) != 0 {
		t.Fatalf("stopped bot delivered %d messages", len(messages))
	}
}

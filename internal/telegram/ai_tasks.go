package telegram

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// AITaskNotice is one AI task state change worth telling the user about. It is
// filled by the server-side task center; Telegram only formats and delivers it.
type AITaskNotice struct {
	SessionID    string
	SessionName  string
	HostName     string
	CLI          string
	Label        string
	Directory    string
	State        string
	PendingTitle string
	LastMessage  string
	TurnDuration time.Duration
	URL          string
}

// AITaskNotify reports whether the user wants AI task notifications. A missing
// row means enabled (the default for bound users).
func (m *Module) AITaskNotify(userID string) (bool, error) {
	var enabled int
	err := m.store.DB.QueryRow("SELECT enabled FROM telegram_ai_tasks WHERE user_id=?", userID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return enabled != 0, nil
}

func (m *Module) SetAITaskNotify(userID string, enabled bool) error {
	// telegram_ai_tasks references telegram_bindings, so an unbound account must
	// get a clear answer instead of a foreign-key error.
	if _, err := m.Binding(userID); err != nil {
		if errors.Is(err, ErrNotBound) {
			return ErrNotBound
		}
		return err
	}
	value := 0
	if enabled {
		value = 1
	}
	_, err := m.store.DB.Exec(`INSERT INTO telegram_ai_tasks(user_id,enabled) VALUES(?,?)
ON CONFLICT(user_id) DO UPDATE SET enabled=excluded.enabled`, userID, value)
	return err
}

func (m *Module) notificationClient() *Client {
	m.control.Lock()
	defer m.control.Unlock()
	if m.closed || m.run == nil {
		return nil
	}
	return m.run.client
}

// NotifyAITask delivers one AI task transition. Missing bindings, disabled
// notifications or a bot restart all degrade to a no-op.
func (m *Module) NotifyAITask(ctx context.Context, userID string, notice AITaskNotice) error {
	cfg := m.configuration()
	if !cfg.Enabled || cfg.Bot.ID == 0 {
		return nil
	}
	enabled, err := m.AITaskNotify(userID)
	if err != nil || !enabled {
		return nil
	}
	binding, err := m.Binding(userID)
	if err != nil || binding.ChatID == 0 || binding.BotID != cfg.Bot.ID {
		return nil
	}
	content := aiTaskMessage(notice)
	if content == "" {
		return nil
	}
	client := m.notificationClient()
	if client == nil {
		return nil
	}
	var buttons [][]Button
	link := notice.URL
	if link == "" {
		link = workspaceURL(cfg, notice.SessionID)
	}
	if link != "" {
		buttons = append(buttons, []Button{{Text: "打开终端", URL: link}})
	}
	_, err = client.send(ctx, binding.ChatID, content, Keyboard{Rows: buttons})
	return err
}

func aiTaskMessage(notice AITaskNotice) string {
	label := strings.TrimSpace(notice.Label)
	if label == "" {
		label = strings.ToUpper(strings.TrimSpace(notice.CLI))
	}
	if label == "" {
		label = "AI 任务"
	}
	headline := ""
	switch notice.State {
	case "awaiting_input":
		headline = label + " · 等待确认"
	case "idle":
		headline = label + " · 任务完成"
	case "unavailable":
		headline = label + " · 会话结束"
	default:
		return ""
	}
	lines := []string{"<b>" + esc(headline) + "</b>"}
	where := make([]string, 0, 2)
	if name := strings.TrimSpace(notice.SessionName); name != "" {
		where = append(where, esc(text(name, 90)))
	}
	if host := strings.TrimSpace(notice.HostName); host != "" {
		where = append(where, esc(text(host, 90)))
	}
	if len(where) > 0 {
		lines = append(lines, strings.Join(where, " · "))
	}
	if directory := strings.TrimSpace(notice.Directory); directory != "" {
		lines = append(lines, "<code>"+esc(text(directory, 200))+"</code>")
	}
	switch notice.State {
	case "awaiting_input":
		detail := strings.TrimSpace(notice.PendingTitle)
		if detail == "" {
			detail = "终端需要确认"
		}
		lines = append(lines, "", "终端正在等待："+esc(text(detail, 120)))
		lines = append(lines, "请打开会话查看选项后确认。")
	case "idle":
		if notice.TurnDuration > 0 {
			lines = append(lines, "", "本次执行 "+aiTaskDuration(notice.TurnDuration))
		}
		if message := strings.TrimSpace(notice.LastMessage); message != "" {
			lines = append(lines, "", "<pre>"+esc(text(message, 800))+"</pre>")
		}
	case "unavailable":
		lines = append(lines, "", "CLI 已退出或终端断开，任务可能被中断。")
	}
	return strings.Join(lines, "\n")
}

func aiTaskDuration(value time.Duration) string {
	if value < 0 {
		value = 0
	}
	if value < time.Minute {
		return fmt.Sprintf("%d 秒", int(value.Seconds()))
	}
	if value < time.Hour {
		return fmt.Sprintf("%d 分 %d 秒", int(value.Minutes()), int(value.Seconds())%60)
	}
	return fmt.Sprintf("%d 小时 %d 分", int(value.Hours()), int(value.Minutes())%60)
}

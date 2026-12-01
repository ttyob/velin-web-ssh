package telegram

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
)

const (
	watchPhaseIdle   = "idle"
	watchPhaseActive = "active"

	watchRefreshInterval = 30 * time.Second
	telegramTextLimit    = 4096
	notificationTextMax  = 3900
)

type watchState struct {
	Connected             bool                 `json:"connected"`
	Status                string               `json:"status"`
	Cursor                sessionbridge.Cursor `json:"cursor"`
	LastOutput            time.Time            `json:"lastOutput"`
	LastInput             time.Time            `json:"lastInput"`
	Phase                 string               `json:"phase"`
	NotificationMessageID int64                `json:"notificationMessageID"`
	ActivitySince         time.Time            `json:"activitySince,omitempty"`
	LastActivity          time.Time            `json:"lastActivity,omitempty"`
	LastRefresh           time.Time            `json:"lastRefresh,omitempty"`
	NotificationDigest    string               `json:"notificationDigest,omitempty"`
	ForegroundProcesses   []string             `json:"foregroundProcesses,omitempty"`
	ForegroundStopped     bool                 `json:"foregroundStopped,omitempty"`
}

type Subscription struct {
	SessionID   string     `json:"sessionID"`
	Name        string     `json:"name"`
	HostName    string     `json:"hostName"`
	PausedUntil *time.Time `json:"pausedUntil,omitempty"`
}

func (m *Module) Subscriptions(userID string) ([]Subscription, error) {
	rows, err := m.store.DB.Query("SELECT session_id,paused_until FROM telegram_subscriptions WHERE user_id=? ORDER BY session_id", userID)
	if err != nil {
		return nil, err
	}
	items := []Subscription{}
	for rows.Next() {
		var item Subscription
		var paused string
		if err = rows.Scan(&item.SessionID, &paused); err != nil {
			rows.Close()
			return nil, err
		}
		if value, parseErr := time.Parse(time.RFC3339Nano, paused); parseErr == nil && value.After(time.Now()) {
			item.PausedUntil = &value
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range items {
		if session, err := m.store.Terminal(userID, items[i].SessionID); err == nil {
			items[i].Name = session.Name
			if host, err := m.store.Host(userID, session.HostID); err == nil {
				items[i].HostName = host.Name
			}
		}
	}
	return items, nil
}

func (m *Module) Pause(userID, id string, until time.Time) error {
	if !until.After(time.Now()) || until.After(time.Now().Add(7*24*time.Hour)) {
		return errors.New("暂停时间须在未来 7 天内")
	}
	result, err := m.store.DB.Exec("UPDATE telegram_subscriptions SET paused_until=? WHERE user_id=? AND session_id=?", stamp(until), userID, id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return errors.New("该会话尚未开启通知")
	}
	return nil
}

func (m *Module) Resume(userID, id string) error {
	result, err := m.store.DB.Exec("UPDATE telegram_subscriptions SET paused_until='' WHERE user_id=? AND session_id=?", userID, id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return errors.New("该会话尚未开启通知")
	}
	return nil
}

func (m *Module) pausedUntil(b Binding, id string) (bool, time.Time) {
	var value string
	if err := m.store.DB.QueryRow("SELECT paused_until FROM telegram_subscriptions WHERE user_id=? AND session_id=?", b.UserID, id).Scan(&value); err != nil {
		return false, time.Time{}
	}
	until, err := time.Parse(time.RFC3339Nano, value)
	return err == nil && until.After(time.Now()), until
}

func (m *Module) Unsubscribe(userID, id string) error {
	_, err := m.store.DB.Exec("DELETE FROM telegram_subscriptions WHERE user_id=? AND session_id=?", userID, id)
	return err
}

func (m *Module) toggleWatch(ctx context.Context, b Binding, token sessionbridge.Token, s sessionbridge.Session, _ int64) error {
	if m.subscribed(b, s.ID) {
		return m.Unsubscribe(b.UserID, s.ID)
	}
	var count int
	if err := m.store.DB.QueryRow("SELECT COUNT(*) FROM telegram_subscriptions WHERE user_id=?", b.UserID).Scan(&count); err != nil {
		return err
	}
	if count >= 20 {
		return errors.New("最多同时订阅 20 个会话，请先关闭部分通知")
	}
	state := watchState{Connected: s.Attached, Status: stateLabel(s), Phase: watchPhaseIdle}
	if s.Attached {
		snapshot, err := m.bridge.SessionCursor(ctx, token, s.ID)
		if err != nil {
			return err
		}
		state.Cursor = snapshot.Cursor
		state.LastOutput = snapshot.LastOutputAt
		state.LastInput = snapshot.LastInputAt
	}
	encoded, _ := json.Marshal(state)
	_, err := m.store.DB.Exec("INSERT INTO telegram_subscriptions(user_id,session_id,state,paused_until) VALUES(?,?,?,'')", b.UserID, s.ID, string(encoded))
	return err
}

// transition keeps one notification message per continuous activity period.
// The first input/output transition starts it, changes refresh it at a bounded
// interval, and a sufficiently long quiet period edits the same message once.
func transition(previous watchState, session sessionbridge.Session, snapshot sessionbridge.Snapshot, now time.Time, idle time.Duration) (watchState, string) {
	next := previous
	next.Connected = session.Attached
	next.Status = stateLabel(session)
	if !session.Attached {
		// Connection state is metadata, not an activity transition. Keep the
		// current notification and wait for a real input/output baseline next.
		next.Phase = watchPhaseIdle
		next.NotificationMessageID = 0
		next.NotificationDigest = ""
		next.ActivitySince = time.Time{}
		next.LastActivity = time.Time{}
		next.LastRefresh = time.Time{}
		return next, ""
	}
	// States written by older versions only establish a fresh baseline.
	if previous.Phase != watchPhaseIdle && previous.Phase != watchPhaseActive {
		next.Phase = watchPhaseIdle
		next.Cursor = snapshot.Cursor
		next.LastOutput = snapshot.LastOutputAt
		next.LastInput = snapshot.LastInputAt
		next.NotificationMessageID = 0
		next.NotificationDigest = ""
		next.ActivitySince = time.Time{}
		next.LastActivity = time.Time{}
		next.LastRefresh = time.Time{}
		return next, ""
	}
	changed := snapshot.Cursor != previous.Cursor || !snapshot.LastInputAt.IsZero() && snapshot.LastInputAt.After(previous.LastInput)
	if changed {
		next.Cursor = snapshot.Cursor
		next.LastOutput = snapshot.LastOutputAt
		next.LastInput = snapshot.LastInputAt
		next.LastActivity = now
		if previous.Phase != watchPhaseActive {
			next.Phase = watchPhaseActive
			next.NotificationMessageID = 0
			next.NotificationDigest = ""
			next.ActivitySince = now
			next.LastRefresh = now
			return next, "started"
		}
		if next.LastRefresh.IsZero() || now.Sub(next.LastRefresh) >= watchRefreshInterval {
			next.LastRefresh = now
			return next, "refreshed"
		}
		return next, ""
	}
	if previous.Phase == watchPhaseActive {
		lastActivity := previous.LastActivity
		if lastActivity.IsZero() {
			lastActivity = previous.LastOutput
		}
		if lastActivity.IsZero() {
			next.LastActivity = now
			return next, ""
		}
		if idle <= 0 {
			idle = 90 * time.Second
		}
		if !now.Before(lastActivity.Add(idle)) {
			next.Phase = watchPhaseIdle
			return next, "idle"
		}
	}
	return next, ""
}

func (m *Module) watch(ctx context.Context, c *Client, cfg config) {
	interval := m.options.PollInterval
	if interval <= 0 {
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.watchOnce(ctx, c, cfg)
		}
	}
}

func (m *Module) watchActivity(ctx context.Context, c *Client, cfg config) {
	debounce := make(map[string]time.Time)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case signal := <-m.activity:
			key := signal.userID + "\x00" + signal.sessionID
			if time.Since(debounce[key]) >= 2*time.Second {
				debounce[key] = time.Now()
				opCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
				m.watchSessionByKey(opCtx, c, cfg, signal.userID, signal.sessionID)
				cancel()
			}
		case now := <-ticker.C:
			for key, seen := range debounce {
				if now.Sub(seen) > time.Minute {
					delete(debounce, key)
				}
			}
		}
	}
}

func (m *Module) watchSessionByKey(ctx context.Context, c *Client, cfg config, userID, id string) {
	var raw string
	if err := m.store.DB.QueryRow("SELECT state FROM telegram_subscriptions WHERE user_id=? AND session_id=?", userID, id).Scan(&raw); err != nil {
		return
	}
	m.watchSession(ctx, c, cfg, userID, id, raw)
}

func (m *Module) watchOnce(ctx context.Context, c *Client, cfg config) {
	type watched struct{ user, id, raw string }
	rows, err := m.store.DB.Query("SELECT user_id,session_id,state FROM telegram_subscriptions")
	if err != nil {
		return
	}
	items := []watched{}
	for rows.Next() {
		var item watched
		if err = rows.Scan(&item.user, &item.id, &item.raw); err != nil {
			break
		}
		items = append(items, item)
	}
	rows.Close()
	if err != nil {
		return
	}
	for _, item := range items {
		if ctx.Err() != nil {
			return
		}
		opCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		m.watchSession(opCtx, c, cfg, item.user, item.id, item.raw)
		cancel()
	}
}

func (m *Module) watchSession(ctx context.Context, c *Client, cfg config, userID, id, raw string) {
	var paused string
	if err := m.store.DB.QueryRow("SELECT paused_until FROM telegram_subscriptions WHERE user_id=? AND session_id=?", userID, id).Scan(&paused); err != nil {
		return
	}
	if until, parseErr := time.Parse(time.RFC3339Nano, paused); parseErr == nil && until.After(time.Now()) {
		return
	}
	b, err := m.Binding(userID)
	if err != nil || b.ChatID == 0 || b.BotID != cfg.Bot.ID {
		return
	}
	token, err := m.authorized(b)
	if err != nil {
		return
	}
	s, err := m.bridge.CheckSession(ctx, token, id, sessionbridge.Read)
	if err != nil {
		_ = m.Unsubscribe(userID, id)
		return
	}
	var previous watchState
	if json.Unmarshal([]byte(raw), &previous) != nil {
		return
	}
	var snapshot sessionbridge.Snapshot
	if s.Attached {
		snapshot, err = m.bridge.SessionCursor(ctx, token, id)
		if err != nil {
			return
		}
	}
	now := time.Now()
	next, event := transition(previous, s, snapshot, now, time.Duration(cfg.IdleSeconds)*time.Second)
	if event == "started" || event == "idle" {
		processes, processErr := m.bridge.ForegroundProcesses(ctx, token, id)
		if processErr == nil {
			if len(processes) > 0 {
				next.ForegroundProcesses = compactProcesses(processes)
				next.ForegroundStopped = false
			} else if len(previous.ForegroundProcesses) > 0 && !previous.ForegroundStopped {
				next.ForegroundProcesses = append([]string(nil), previous.ForegroundProcesses...)
				next.ForegroundStopped = true
			}
		}
	}
	if event != "" {
		result, readErr := m.bridge.ReadSession(ctx, token, id, 120)
		output := "暂无可读取的终端输出"
		if readErr == nil {
			output = telegramOutputSummary(result.Text, 120)
			if strings.TrimSpace(output) == "" {
				output = "暂无可读取的终端输出"
			}
		} else if event != "idle" {
			output = "读取最近输出失败：" + readErr.Error()
		}
		summary := ""
		if cfg.AISummary && m.aiConfigured() && event == "idle" {
			summaryCtx, cancelSummary := context.WithTimeout(ctx, 30*time.Second)
			summary, _ = m.summarizeTransition(summaryCtx, cfg, token, s, notificationHeadline(event))
			cancelSummary()
		}
		content := notificationMessage(s, event, output, summary, next, now)
		digest := notificationDigest(event, output, summary, next)
		buttons := [][]Button{
			{{Text: "暂停 30 分钟", Data: "P30:" + id}, {Text: "暂停 2 小时", Data: "P120:" + id}},
			{{Text: "暂停到今天结束", Data: "Peod:" + id}, {Text: "关闭通知", Data: "w:" + id}},
		}
		if link := workspaceURL(cfg, id); link != "" && event != "idle" {
			buttons = append([][]Button{{{Text: "打开终端", URL: link}}}, buttons...)
		}
		if event == "started" || next.NotificationMessageID == 0 {
			message, sendErr := c.send(ctx, b.ChatID, content, Keyboard{Rows: buttons})
			if sendErr != nil {
				return
			}
			next.NotificationMessageID = message.ID
			next.NotificationDigest = digest
			_ = m.route(b, message.ID, id, "input")
		} else if next.NotificationMessageID != 0 {
			if digest == previous.NotificationDigest {
				next.LastRefresh = now
				encoded, _ := json.Marshal(next)
				_, _ = m.store.DB.Exec("UPDATE telegram_subscriptions SET state=? WHERE user_id=? AND session_id=? AND state=?", string(encoded), userID, id, raw)
				return
			}
			messageID := next.NotificationMessageID
			if err = c.edit(ctx, b.ChatID, messageID, content, Keyboard{Rows: buttons}); err != nil {
				var apiErr *apiError
				if errors.As(err, &apiErr) && strings.Contains(strings.ToLower(apiErr.DescriptionText), "message to edit not found") {
					next.NotificationMessageID = 0
					message, sendErr := c.send(ctx, b.ChatID, content, Keyboard{Rows: buttons})
					if sendErr != nil {
						return
					}
					next.NotificationMessageID = message.ID
					next.NotificationDigest = digest
					_ = m.route(b, message.ID, id, "input")
				} else {
					// Keep the ID so a later poll retries a transient failure.
					return
				}
			}
			next.NotificationDigest = digest
		}
	}
	encoded, _ := json.Marshal(next)
	// A concurrent unsubscribe or re-subscribe must not be overwritten by an
	// older poll that was waiting on SSH or Telegram.
	_, _ = m.store.DB.Exec("UPDATE telegram_subscriptions SET state=? WHERE user_id=? AND session_id=? AND state=?", string(encoded), userID, id, raw)
}

func cryptoDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return fmt.Sprintf("%x", sum[:])
}

func notificationDigest(event, output, summary string, state watchState) string {
	phase := "active"
	if event == "idle" {
		phase = "idle"
	}
	stable := strings.Join([]string{
		phase,
		output,
		summary,
		strings.Join(state.ForegroundProcesses, "\n"),
		fmt.Sprintf("%t", state.ForegroundStopped),
	}, "\x00")
	return cryptoDigest(stable)
}

func compactProcesses(values []string) []string {
	result := make([]string, 0, min(len(values), 8))
	seen := make(map[string]struct{})
	for _, value := range values {
		value = strings.TrimSpace(text(value, 240))
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
		if len(result) == cap(result) {
			break
		}
	}
	return result
}

func notificationHeadline(event string) string {
	switch event {
	case "started":
		return "会话开始有新的终端输入或输出"
	case "refreshed":
		return "会话持续输出，正在刷新最后内容"
	case "idle":
		return "会话已持续一段时间没有新的终端输入或输出"
	default:
		return "会话活动更新"
	}
}

func notificationMessage(session sessionbridge.Session, event, output, summary string, state watchState, now time.Time) string {
	headline := "🟢 <b>会话开始有新活动</b>"
	detail := "检测到新的终端输入或输出"
	switch event {
	case "refreshed":
		headline = "🟢 <b>会话仍在输出</b>"
		detail = "正在刷新同一条通知中的最后内容"
	case "idle":
		headline = "⚪ <b>会话已静止</b>"
		detail = "已持续一段时间没有新的终端输入或输出"
	}
	meta := []string{headline, "<b>" + sessionLabel(session) + "</b>", esc(detail)}
	if !state.LastInput.IsZero() {
		meta = append(meta, "最后输入："+state.LastInput.Local().Format("01-02 15:04:05"))
	}
	if !state.LastOutput.IsZero() {
		meta = append(meta, "最后输出："+state.LastOutput.Local().Format("01-02 15:04:05"))
	}
	if event == "idle" {
		meta = append(meta, "最后活动："+state.LastActivity.Local().Format("01-02 15:04:05"))
	}
	if len(state.ForegroundProcesses) > 0 {
		label := "前台进程：" + text(strings.Join(state.ForegroundProcesses, " / "), 500)
		if state.ForegroundStopped {
			label += "（已结束）"
		}
		meta = append(meta, esc(label))
	}
	if event == "idle" {
		if len(state.ForegroundProcesses) > 0 && state.ForegroundStopped {
			meta = append(meta, "终端已回到前台 Shell；这表示观察到的前台进程已结束。")
		} else {
			meta = append(meta, "静默不代表任务完成。")
		}
	}
	if strings.TrimSpace(summary) != "" {
		meta = append(meta, "", "<b>AI 总结</b>", esc(text(summary, 900)))
	}
	base := strings.Join(meta, "\n") + "\n\n<b>最近终端内容</b>\n<pre>"
	limit := notificationTextMax - utf16Length(stripHTMLTags(base)) - utf16Length("</pre>")
	if limit < 200 {
		limit = 200
	}
	return base + escapedTail(output, limit) + "</pre>"
}

func utf16Length(value string) int {
	length := 0
	for _, r := range value {
		length += utf16.RuneLen(r)
	}
	return length
}

func stripHTMLTags(value string) string {
	var out strings.Builder
	inTag := false
	for _, r := range value {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' && inTag {
			inTag = false
			continue
		}
		if !inTag {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func escapedTail(value string, maxUnits int) string {
	if value == "" || maxUnits <= 0 {
		return ""
	}
	runes := []rune(value)
	units := 0
	start := len(runes)
	for start > 0 {
		piece := esc(string(runes[start-1]))
		n := utf16Length(piece)
		if units+n > maxUnits-utf16Length("…") {
			break
		}
		start--
		units += n
	}
	result := esc(string(runes[start:]))
	if start > 0 {
		result = "…" + result
	}
	return result
}

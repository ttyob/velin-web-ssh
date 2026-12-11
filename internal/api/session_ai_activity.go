package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

const (
	aiActivityTailBytes   = 1 << 20
	aiActivityMaxLine     = 256 << 10
	aiActivityMaxText     = 2048
	aiActivityCacheLimit  = 64
	aiActivityMaxMessages = 600
)

// Activities contain only fields the CLI publishes for display. In particular,
// raw reasoning, thinking, encrypted content and tool result bodies have no
// decoded fields in the structs below. A summary is accepted only from an
// explicitly labelled summary field, never from a generic reasoning message.
type aiTranscriptActivity struct {
	ID         string   `json:"id"`
	TurnID     string   `json:"turnID"`
	Text       string   `json:"text"`
	Kind       string   `json:"kind"`
	Timestamp  string   `json:"timestamp"`
	MessageIDs []string `json:"messageIDs,omitempty"`
}

type aiTranscriptActivityBundle struct {
	Activities    []aiTranscriptActivity `json:"activity"`
	MessageTurns  map[string]string      `json:"messageTurns"`
	MessagePhases map[string]string      `json:"messagePhases"`
}

type aiActivityRecord struct {
	Type             string          `json:"type"`
	Timestamp        string          `json:"timestamp"`
	UUID             string          `json:"uuid"`
	ParentUUID       string          `json:"parentUuid"`
	TurnID           string          `json:"turn_id"`
	IsSidechain      bool            `json:"isSidechain"`
	IsMeta           bool            `json:"isMeta"`
	IsCompactSummary bool            `json:"isCompactSummary"`
	Payload          json.RawMessage `json:"payload"`
	Message          json.RawMessage `json:"message"`
}

type aiActivityBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
}

type agyActivityToolCall struct {
	Name string            `json:"name"`
	Args map[string]string `json:"args"`
}

type agyActivityRecord struct {
	Type      string                `json:"type"`
	StepIndex int                   `json:"step_index"`
	CreatedAt string                `json:"created_at"`
	Content   string                `json:"content"`
	Thinking  string                `json:"thinking"`
	ToolCalls []agyActivityToolCall `json:"tool_calls"`
}

type aiActivityPayload struct {
	Type             string            `json:"type"`
	ID               string            `json:"id"`
	TurnID           string            `json:"turn_id"`
	Phase            string            `json:"phase"`
	Role             string            `json:"role"`
	Message          string            `json:"message"`
	LastAgentMessage string            `json:"last_agent_message"`
	Name             string            `json:"name"`
	CallID           string            `json:"call_id"`
	Arguments        json.RawMessage   `json:"arguments"`
	Input            json.RawMessage   `json:"input"`
	Command          json.RawMessage   `json:"command"`
	Status           string            `json:"status"`
	ExitCode         *int              `json:"exit_code"`
	Summary          []aiActivityBlock `json:"summary"`
	SummaryText      []string          `json:"summary_text"`
	Content          []aiActivityBlock `json:"content"`
	Item             json.RawMessage   `json:"item"`
	Metadata         struct {
		TurnID string `json:"turn_id"`
	} `json:"internal_chat_message_metadata_passthrough"`
}

type aiActivityMessage struct {
	ID         string          `json:"id"`
	Role       string          `json:"role"`
	StopReason string          `json:"stop_reason"`
	Content    json.RawMessage `json:"content"`
}

func parseAITranscriptActivity(data []byte, cli string) []aiTranscriptActivity {
	return parseAITranscriptActivityBundle(data, cli).Activities
}

// encoding/json sorts map keys, so cache clones and map insertion order cannot
// change the signature. Association/phase changes also invalidate the bundle.
func activitySignature(bundle aiTranscriptActivityBundle) string {
	encoded, _ := json.Marshal(bundle)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// Parse a complete bounded read window. No process-global turn state is used:
// identities never depend on which unrelated session was polled previously.
func parseAITranscriptActivityBundle(data []byte, cli string) aiTranscriptActivityBundle {
	bundle := aiTranscriptActivityBundle{Activities: []aiTranscriptActivity{}, MessageTurns: map[string]string{}, MessagePhases: map[string]string{}}
	if cli != "codex" && cli != "claude" && cli != "agy" {
		return bundle
	}
	if len(data) > aiActivityTailBytes {
		data = data[len(data)-aiActivityTailBytes:]
		if n := bytes.IndexByte(data, '\n'); n >= 0 {
			data = data[n+1:]
		} else {
			return bundle
		}
	}
	type candidate struct {
		activity aiTranscriptActivity
		identity string
	}
	items := []candidate{}
	turn := ""
	provisional := false
	codexTurnOpen := false
	parents := map[string]string{}
	tools := map[string]string{}
	claudeGroups := map[string][]string{}
	claudePhases := map[string]string{}
	messageOrder := []string{}
	setMessage := func(id, phase string) {
		if id == "" || len(id) > 512 {
			return
		}
		if _, ok := bundle.MessageTurns[id]; !ok {
			messageOrder = append(messageOrder, id)
		}
		bundle.MessageTurns[id], bundle.MessagePhases[id] = turn, phase
	}
	bindTurn := func(id string) {
		if id == "" {
			return
		}
		id = cli + ":" + aiActivityBound(id, 256)
		if provisional || turn == "" {
			old := turn
			for i := range items {
				if items[i].activity.TurnID == old {
					items[i].activity.TurnID = id
				}
			}
			for key, value := range bundle.MessageTurns {
				if value == old {
					bundle.MessageTurns[key] = id
				}
			}
		}
		turn, provisional = id, false
	}
	add := func(kind, text, identity, stamp string) {
		text = aiActivityBound(strings.TrimSpace(text), aiActivityMaxText)
		if text == "" {
			return
		}
		if turn == "" {
			turn = cli + ":window:" + aiActivityHash(stamp+"\x00"+identity)
			provisional = true
		}
		items = append(items, candidate{aiTranscriptActivity{TurnID: turn, Kind: kind, Text: text, Timestamp: aiActivityBound(stamp, 80)}, aiActivityBound(identity, 256)})
	}
	for len(data) > 0 {
		line, rest, found := bytes.Cut(data, []byte{'\n'})
		data = rest
		if !found {
			data = nil
		}
		if len(line) > aiActivityMaxLine {
			continue
		}
		if cli == "agy" {
			var ar agyActivityRecord
			if json.Unmarshal(line, &ar) != nil {
				continue
			}
			switch ar.Type {
			case "USER_INPUT":
				if visibleUserText(agyUserText(ar.Content)) {
					turn = fmt.Sprintf("agy:%d", ar.StepIndex)
				}
			case "PLANNER_RESPONSE":
				if turn == "" {
					turn = fmt.Sprintf("agy:window:%d", ar.StepIndex)
				}
				if strings.TrimSpace(ar.Thinking) != "" {
					add("summary", ar.Thinking, fmt.Sprintf("agy:think:%d", ar.StepIndex), ar.CreatedAt)
				}
				for j, tc := range ar.ToolCalls {
					label := formatAgyToolCall(tc)
					if label != "" {
						add("tool", label, fmt.Sprintf("agy:tool:%d:%d", ar.StepIndex, j), ar.CreatedAt)
					}
				}
				if visibleUserText(strings.TrimSpace(ar.Content)) {
					msgID := fmt.Sprintf("agy:%d", ar.StepIndex)
					thinkPart, answerPart := splitThinkingTags(ar.Content)
					if thinkPart != "" {
						add("summary", thinkPart, fmt.Sprintf("agy:thinktag:%d", ar.StepIndex), ar.CreatedAt)
					}
					if len(ar.ToolCalls) == 0 {
						setMessage(msgID, "final")
					} else {
						setMessage(msgID, "commentary")
						if answerPart != "" {
							add("commentary", answerPart, msgID, ar.CreatedAt)
						}
					}
				}
			}
			continue
		}
		var r aiActivityRecord
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		if r.IsMeta || r.IsSidechain || r.IsCompactSummary {
			continue
		}
		if cli == "codex" {
			var p aiActivityPayload
			if json.Unmarshal(r.Payload, &p) != nil {
				continue
			}
			explicit := p.TurnID
			if explicit == "" {
				explicit = p.Metadata.TurnID
			}
			if explicit == "" {
				explicit = r.TurnID
			}
			if explicit != "" {
				bindTurn(explicit)
			}
			if r.Type == "turn_context" {
				codexTurnOpen = true
				continue
			}
			if r.Type == "event_msg" {
				switch p.Type {
				case "task_started":
					if explicit == "" {
						turn = "codex:window:" + aiActivityHash(r.Timestamp)
						provisional = true
					}
					codexTurnOpen = true
				case "user_message":
					if explicit == "" && !codexTurnOpen {
						turn = "codex:window:" + aiActivityHash(r.Timestamp+"\x00"+p.Message)
						provisional = true
					}
					codexTurnOpen = true
				case "agent_message":
					if p.Phase == "commentary" {
						add("commentary", p.Message, "", r.Timestamp)
						setMessage(aiActivityCodexCommentaryID(r.Timestamp, p.Message), "commentary")
					}
				case "task_complete":
					if p.TurnID != "" && strings.TrimSpace(p.LastAgentMessage) != "" {
						if thinkPart, _ := splitThinkingTags(p.LastAgentMessage); thinkPart != "" {
							add("summary", thinkPart, "codex:thinktag:"+p.TurnID, r.Timestamp)
						}
						setMessage("codex:"+p.TurnID, "final")
					}
					codexTurnOpen = false
				case "turn_aborted":
					codexTurnOpen = false
				case "exec_command_begin", "exec_command_end":
					text := aiActivityCommand(p.Command)
					if p.Type == "exec_command_begin" {
						add("tool", "执行："+text, p.CallID+":begin", r.Timestamp)
					} else {
						add("status", aiActivityStatus(text, p.Status, p.ExitCode), p.CallID+":end", r.Timestamp)
					}
				case "item_started", "item_completed":
					var item aiActivityPayload
					if json.Unmarshal(p.Item, &item) != nil {
						continue
					}
					switch item.Type {
					case "Reasoning":
						for _, text := range item.SummaryText {
							add("summary", text, "", r.Timestamp)
						}
					case "CommandExecution":
						text := aiActivityCommand(item.Command)
						if p.Type == "item_started" {
							add("tool", "执行："+text, item.ID+":begin", r.Timestamp)
						} else {
							add("status", aiActivityStatus(text, item.Status, item.ExitCode), item.ID+":end", r.Timestamp)
						}
					case "FileChange":
						add("status", aiActivityStatus("文件修改", item.Status, item.ExitCode), item.ID, r.Timestamp)
					}
				}
			} else if r.Type == "response_item" {
				switch p.Type {
				case "reasoning":
					for _, block := range p.Summary {
						if block.Type == "summary_text" {
							add("summary", block.Text, "", r.Timestamp)
						}
					}
				case "message":
					if p.Role == "user" {
						if explicit == "" && !codexTurnOpen {
							identity := p.ID
							if identity == "" {
								identity = aiActivityHash(r.Timestamp + string(r.Payload))
							}
							turn = "codex:user:" + aiActivityBound(identity, 256)
							provisional = true
						}
						codexTurnOpen = true
						continue
					}
					if p.Role != "assistant" {
						continue
					}
					phase := p.Phase
					if phase == "final_answer" {
						phase = "final"
					}
					if phase != "commentary" && phase != "final" {
						continue
					}
					for _, block := range p.Content {
						if block.Type != "output_text" && block.Type != "text" {
							continue
						}
						if phase == "commentary" {
							add("commentary", block.Text, "", r.Timestamp)
							setMessage(aiActivityCodexCommentaryID(r.Timestamp, block.Text), "commentary")
						}
					}
				case "function_call", "custom_tool_call":
					name := aiActivityBound(p.Name, 128)
					tools[p.CallID] = name
					command := aiActivityToolCommand(p.Arguments)
					if command == "" {
						command = aiActivityToolCommand(p.Input)
					}
					if command != "" {
						name += ": " + command
					}
					add("tool", name, p.CallID+":begin", r.Timestamp)
				case "function_call_output", "custom_tool_call_output":
					name := tools[p.CallID]
					if name == "" {
						name = "工具"
					}
					add("status", name+" 已返回", p.CallID+":end", r.Timestamp)
				}
			}
		} else {
			if r.Type != "assistant" && r.Type != "user" {
				continue
			}
			var m aiActivityMessage
			if json.Unmarshal(r.Message, &m) != nil {
				continue
			}
			var blocks []aiActivityBlock
			if json.Unmarshal(m.Content, &blocks) != nil {
				var text string
				if json.Unmarshal(m.Content, &text) == nil {
					blocks = []aiActivityBlock{{Type: "text", Text: text}}
				}
			}
			toolResult, toolUse := false, false
			for _, b := range blocks {
				toolResult = toolResult || b.Type == "tool_result"
				toolUse = toolUse || b.Type == "tool_use"
			}
			if r.Type == "user" && !toolResult {
				if r.UUID != "" {
					turn = "claude:" + aiActivityBound(r.UUID, 256)
				} else {
					turn = "claude:window:" + aiActivityHash(r.Timestamp+string(m.Content))
				}
			} else if inherited := parents[r.ParentUUID]; inherited != "" {
				turn = inherited
			}
			if turn == "" {
				turn = "claude:window:" + aiActivityHash(r.ParentUUID+r.UUID+m.ID)
			}
			if r.UUID != "" {
				parents[r.UUID] = turn
			}
			if r.Type == "user" {
				for _, b := range blocks {
					if b.Type == "tool_result" {
						name := tools[b.ToolUseID]
						if name == "" {
							name = "工具"
						}
						state := "已返回"
						if b.IsError {
							state = "执行失败"
						}
						add("status", name+" "+state, b.ToolUseID+":end", r.Timestamp)
					}
				}
				continue
			}
			id := "claude:" + aiActivityBound(r.UUID, 256)
			phase := "unknown"
			if toolUse || m.StopReason == "tool_use" {
				phase = "commentary"
				// Some Claude versions split prose and tool_use across distinct
				// message IDs. A subsequent tool call proves the earlier prose
				// in this user turn was an intermediate update.
				for _, prior := range messageOrder {
					if bundle.MessageTurns[prior] == turn && bundle.MessagePhases[prior] == "unknown" {
						bundle.MessagePhases[prior] = "commentary"
					}
				}
			} else if m.StopReason == "end_turn" || m.StopReason == "stop_sequence" || m.StopReason == "max_tokens" {
				phase = "final"
			}
			if m.ID != "" {
				claudeGroups[m.ID] = append(claudeGroups[m.ID], id)
				if phase != "unknown" {
					claudePhases[m.ID] = phase
				}
			}
			setMessage(id, phase)
			for _, b := range blocks {
				switch b.Type {
				case "thinking":
					if strings.TrimSpace(b.Thinking) != "" {
						add("summary", b.Thinking, id+":think", r.Timestamp)
					}
				case "text":
					if thinkPart, answerPart := splitThinkingTags(b.Text); thinkPart != "" {
						add("summary", thinkPart, id+":thinktag", r.Timestamp)
						if answerPart != "" {
							add("commentary", answerPart, id, r.Timestamp)
						}
					} else {
						// Provisional assistant prose is retained until later records
						// establish whether this message ended or called a tool.
						add("commentary", b.Text, id, r.Timestamp)
					}
				case "tool_use":
					tools[b.ID] = aiActivityBound(b.Name, 128)
					text := tools[b.ID]
					if cmd := aiActivityToolCommand(b.Input); cmd != "" {
						text += ": " + cmd
					}
					add("tool", text, b.ID+":begin", r.Timestamp)
				}
			}
		}
	}
	for group, ids := range claudeGroups {
		if phase := claudePhases[group]; phase != "" {
			for _, id := range ids {
				bundle.MessagePhases[id] = phase
			}
		}
	}
	explicitFinalTurns := map[string]bool{}
	for _, id := range messageOrder {
		if bundle.MessagePhases[id] == "final" {
			explicitFinalTurns[bundle.MessageTurns[id]] = true
		}
	}
	if cli == "claude" {
		for _, id := range messageOrder {
			if bundle.MessagePhases[id] == "unknown" && explicitFinalTurns[bundle.MessageTurns[id]] {
				bundle.MessagePhases[id] = "commentary"
			}
		}
	}
	finals := map[string][]string{}
	for _, id := range messageOrder {
		phase := bundle.MessagePhases[id]
		// Unknown legacy answers stay in primary history; they are valid
		// association targets without inventing a terminal turn boundary.
		if phase == "final" || phase == "unknown" {
			key := bundle.MessageTurns[id]
			if len(finals[key]) < 16 {
				finals[key] = append(finals[key], id)
			}
		}
	}
	seen := map[string]bool{}
	for _, candidate := range items {
		a := candidate.activity
		if cli == "claude" && a.Kind == "commentary" && bundle.MessagePhases[candidate.identity] != "commentary" {
			continue
		}
		// Deduplicate mirrored response_item/event_msg summaries/commentary;
		// preserve distinct tool calls and distinct turns with identical text.
		key := a.TurnID + "\x00" + a.Kind + "\x00" + a.Text
		if a.Kind == "tool" || a.Kind == "status" {
			key += "\x00" + candidate.identity
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		a.ID = "activity:" + aiActivityHash(key)
		a.MessageIDs = finals[a.TurnID]
		bundle.Activities = append(bundle.Activities, a)
	}
	bundle.Activities = recentAIActivityTurns(bundle.Activities, bundle.MessageTurns, bundle.MessagePhases, messageOrder)
	if len(messageOrder) > aiActivityMaxMessages {
		for _, id := range messageOrder[:len(messageOrder)-aiActivityMaxMessages] {
			delete(bundle.MessageTurns, id)
			delete(bundle.MessagePhases, id)
		}
	}
	return bundle
}

// Keep the complete process for the latest completed answer and, while a turn
// is running, the complete process for that current turn. Older completed
// turns are intentionally omitted so their displayed step counts cannot fall
// as newer activities enter a shared sliding window.
func recentAIActivityTurns(activities []aiTranscriptActivity, messageTurns, messagePhases map[string]string, messageOrder []string) []aiTranscriptActivity {
	latestFinalTurn := ""
	for _, id := range messageOrder {
		phase := messagePhases[id]
		if phase == "final" || phase == "unknown" {
			latestFinalTurn = messageTurns[id]
		}
	}
	liveTurn, hasLiveTurn := "", false
	if len(activities) > 0 && len(activities[len(activities)-1].MessageIDs) == 0 {
		liveTurn, hasLiveTurn = activities[len(activities)-1].TurnID, true
	}
	if latestFinalTurn == "" && !hasLiveTurn {
		return []aiTranscriptActivity{}
	}
	kept := make([]aiTranscriptActivity, 0, len(activities))
	for _, activity := range activities {
		if latestFinalTurn != "" && activity.TurnID == latestFinalTurn {
			kept = append(kept, activity)
			continue
		}
		if hasLiveTurn && activity.TurnID == liveTurn && len(activity.MessageIDs) == 0 {
			kept = append(kept, activity)
		}
	}
	return kept
}

// Known commentary moves out of the main history; unknown legacy messages stay.
// Inline <think>/<thinking>/<thought> blocks are also stripped from final replies
// so reasoning always stays in the collapsible process area.
func filterFinalAITranscriptMessages(messages []aiTranscriptMessage, bundle aiTranscriptActivityBundle) []aiTranscriptMessage {
	result := make([]aiTranscriptMessage, 0, len(messages))
	for _, m := range messages {
		phase := bundle.MessagePhases[m.ID]
		if m.Role == "assistant" && (phase == "commentary" || strings.HasPrefix(m.ID, "codex:progress:")) {
			continue
		}
		if m.Role == "assistant" {
			think, clean := splitThinkingTags(m.Content)
			if think != "" {
				if strings.TrimSpace(clean) == "" {
					continue
				}
				m.Content = clean
			}
		}
		result = append(result, m)
	}
	return result
}

// splitThinkingTags separates inline <think>...</think>, <thinking>...</thinking>,
// and <thought>...</thought> blocks (including an unclosed trailing block during
// streaming) from the visible assistant answer.
func splitThinkingTags(text string) (thinking string, answer string) {
	if !strings.Contains(text, "<") {
		return "", text
	}
	type tagPair struct{ open, close string }
	pairs := []tagPair{
		{"<think>", "</think>"},
		{"<thinking>", "</thinking>"},
		{"<thought>", "</thought>"},
	}
	lower := strings.ToLower(text)
	var thinkParts []string
	var answerBuf strings.Builder
	pos := 0
	for pos < len(text) {
		bestIdx := -1
		var bestPair tagPair
		for _, p := range pairs {
			if idx := strings.Index(lower[pos:], p.open); idx >= 0 {
				abs := pos + idx
				if bestIdx < 0 || abs < bestIdx {
					bestIdx = abs
					bestPair = p
				}
			}
		}
		if bestIdx < 0 {
			answerBuf.WriteString(text[pos:])
			break
		}
		answerBuf.WriteString(text[pos:bestIdx])
		contentStart := bestIdx + len(bestPair.open)
		if closeRel := strings.Index(lower[contentStart:], bestPair.close); closeRel >= 0 {
			closeAbs := contentStart + closeRel
			if part := strings.TrimSpace(text[contentStart:closeAbs]); part != "" {
				thinkParts = append(thinkParts, part)
			}
			pos = closeAbs + len(bestPair.close)
		} else {
			// Unclosed thinking tag (e.g., mid-stream): keep it as thinking, hide from answer.
			if part := strings.TrimSpace(text[contentStart:]); part != "" {
				thinkParts = append(thinkParts, part)
			}
			break
		}
	}
	return strings.TrimSpace(strings.Join(thinkParts, "\n\n")), strings.TrimSpace(answerBuf.String())
}

func aiActivityBound(text string, limit int) string {
	text = strings.ToValidUTF8(text, "")
	if len(text) <= limit {
		return text
	}
	text = text[:limit]
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text
}

func aiActivityHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:12])
}

func aiActivityCommand(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return aiActivityBound(text, 1024)
	}
	var args []string
	if json.Unmarshal(raw, &args) == nil {
		return aiActivityBound(strings.Join(args, " "), 1024)
	}
	return "命令"
}

func aiActivityToolCommand(raw json.RawMessage) string {
	var encoded string
	if json.Unmarshal(raw, &encoded) == nil {
		raw = json.RawMessage(encoded)
	}
	var input struct {
		Command  string `json:"command"`
		Cmd      string `json:"cmd"`
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
	}
	if json.Unmarshal(raw, &input) != nil {
		return ""
	}
	for _, text := range []string{input.Command, input.Cmd, input.FilePath, input.Path} {
		if text != "" {
			return aiActivityBound(text, 1024)
		}
	}
	return ""
}

func aiActivityStatus(command, state string, exit *int) string {
	if exit != nil {
		return fmt.Sprintf("%s · 退出码 %d", command, *exit)
	}
	if state != "" {
		return command + " · " + aiActivityBound(state, 80)
	}
	return command + " · 已结束"
}

type cachedAIActivity struct {
	mu      sync.Mutex
	size    int64
	mtime   int64
	checked time.Time
	bundle  aiTranscriptActivityBundle
}

var aiActivityCache sync.Map
var aiActivityCacheMu sync.Mutex

// The caller must resolve and authorize this exact CLI path before calling.
// Stat validates each poll; unchanged size/mtime avoids opening or rereading it.
func readAITranscriptActivity(client *sftp.Client, path, cli, scope string) (aiTranscriptActivityBundle, error) {
	if cli != "codex" && cli != "claude" && cli != "agy" {
		return aiTranscriptActivityBundle{}, fmt.Errorf("unsupported activity CLI %q", cli)
	}
	key := scope + "\x00" + cli + "\x00" + path
	aiActivityCacheMu.Lock()
	value, exists := aiActivityCache.Load(key)
	if !exists {
		count := 0
		oldestKey := ""
		oldest := time.Now()
		aiActivityCache.Range(func(k, v any) bool {
			count++
			entry := v.(*cachedAIActivity)
			entry.mu.Lock()
			checked := entry.checked
			entry.mu.Unlock()
			if checked.Before(oldest) {
				oldest, oldestKey = checked, k.(string)
			}
			return true
		})
		if count >= aiActivityCacheLimit {
			aiActivityCache.Delete(oldestKey)
		}
		value = &cachedAIActivity{size: -1}
		aiActivityCache.Store(key, value)
	}
	aiActivityCacheMu.Unlock()
	entry := value.(*cachedAIActivity)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	info, err := client.Stat(path)
	if err != nil {
		return aiTranscriptActivityBundle{}, err
	}
	if info.Size() == entry.size && info.ModTime().UnixNano() == entry.mtime {
		entry.checked = time.Now()
		return cloneAIActivityBundle(entry.bundle), nil
	}
	file, err := client.Open(path)
	if err != nil {
		return aiTranscriptActivityBundle{}, err
	}
	defer file.Close()
	start := info.Size() - aiActivityTailBytes
	if start < 0 {
		start = 0
	}
	seek := start
	if seek > 0 {
		seek--
	}
	if _, err = file.Seek(seek, io.SeekStart); err != nil {
		return aiTranscriptActivityBundle{}, err
	}
	data, err := io.ReadAll(io.LimitReader(file, aiActivityTailBytes+1))
	if err != nil {
		return aiTranscriptActivityBundle{}, err
	}
	if start > 0 {
		if n := bytes.IndexByte(data, '\n'); n >= 0 {
			data = data[n+1:]
		} else {
			data = nil
		}
	}
	// An in-flight partial last record is ignored and retried when stat changes.
	entry.bundle = parseAITranscriptActivityBundle(data, cli)
	entry.size, entry.mtime, entry.checked = info.Size(), info.ModTime().UnixNano(), time.Now()
	return cloneAIActivityBundle(entry.bundle), nil
}

func cloneAIActivityBundle(b aiTranscriptActivityBundle) aiTranscriptActivityBundle {
	copy := aiTranscriptActivityBundle{Activities: append([]aiTranscriptActivity{}, b.Activities...), MessageTurns: map[string]string{}, MessagePhases: map[string]string{}}
	for i := range copy.Activities {
		copy.Activities[i].MessageIDs = append([]string(nil), copy.Activities[i].MessageIDs...)
	}
	for k, v := range b.MessageTurns {
		copy.MessageTurns[k] = v
	}
	for k, v := range b.MessagePhases {
		copy.MessagePhases[k] = v
	}
	return copy
}

// Match the existing commentary history ID without depending on transcript
// parser internals, so activity consumers can identify legacy progress rows.
func aiActivityCodexCommentaryID(stamp, text string) string {
	h := fnv.New64a()
	_, _ = io.WriteString(h, stamp+"\x00"+text)
	return fmt.Sprintf("codex:progress:%x", h.Sum64())
}

func formatAgyToolCall(tc agyActivityToolCall) string {
	name := strings.TrimSpace(tc.Name)
	if name == "" {
		return ""
	}
	unquote := func(s string) string {
		s = strings.TrimSpace(s)
		if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
			var out string
			if json.Unmarshal([]byte(s), &out) == nil {
				return out
			}
		}
		return s
	}
	for _, key := range []string{"toolSummary", "CommandLine", "Path", "query"} {
		if raw := tc.Args[key]; raw != "" {
			val := strings.TrimSpace(unquote(raw))
			if val != "" {
				return name + ": " + aiActivityBound(val, 160)
			}
		}
	}
	return name
}

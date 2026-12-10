package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

type GeneralMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}
type GeneralDelta struct {
	Content     string `json:"content"`
	Reasoning   string `json:"reasoning"`
	TotalTokens int    `json:"totalTokens"`
}

// GeneralChatStream shares the configured transport, without SSH tools or host context.
func (m *Manager) GeneralChatStream(ctx context.Context, messages []GeneralMessage, options ChatOptions, emit func(GeneralDelta) error) error {
	config, client, err := m.aiHTTPClient(0)
	if err != nil {
		return err
	}
	if !config.Configured() {
		return errors.New("请先在设置中配置 AI 模型服务")
	}
	model := strings.TrimSpace(options.Model)
	if model == "" {
		model = config.Model
	}
	body := map[string]any{"model": model, "messages": append([]GeneralMessage{{Role: "system", Content: "You are a helpful assistant. Reply in the user's language. You have no access to SSH or command execution."}}, messages...), "stream": true, "stream_options": map[string]bool{"include_usage": true}}
	if options.ReasoningEffort != "" {
		body["reasoning_effort"] = options.ReasoningEffort
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(config.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	if config.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+config.APIKey)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return modelHTTPError(response.StatusCode, raw)
	}
	type message struct {
		Content   string `json:"content"`
		Reasoning string `json:"reasoning_content"`
	}
	type envelope struct {
		Choices []struct {
			Delta        message `json:"delta"`
			Message      message `json:"message"`
			FinishReason *string `json:"finish_reason"`
		} `json:"choices"`
		Usage chatUsage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	complete := false
	ended := false
	process := func(data string) error {
		if strings.TrimSpace(data) == "[DONE]" {
			complete = true
			ended = true
			return nil
		}
		var chunk envelope
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return errors.New("AI 返回了无效的流数据")
		}
		if chunk.Error != nil {
			return errors.New(chunk.Error.Message)
		}
		if len(chunk.Choices) > 0 {
			choice := chunk.Choices[0]
			delta := choice.Delta
			if choice.FinishReason != nil {
				complete = true
			}
			if delta.Content == "" && delta.Reasoning == "" {
				delta = choice.Message
			}
			if delta.Content != "" || delta.Reasoning != "" {
				if err := emit(GeneralDelta{Content: delta.Content, Reasoning: delta.Reasoning}); err != nil {
					return err
				}
			}
		}
		if chunk.Usage.TotalTokens > 0 {
			return emit(GeneralDelta{TotalTokens: chunk.Usage.TotalTokens})
		}
		return nil
	}
	if !strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
		raw, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
		if err != nil {
			return err
		}
		return process(string(raw))
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 65536), 2<<20)
	var data []string
	total := 0
	flush := func() error {
		if len(data) == 0 {
			return nil
		}
		payload := strings.Join(data, "\n")
		data = nil
		return process(payload)
	}
	for scanner.Scan() {
		line := scanner.Text()
		total += len(line)
		if total > 8<<20 {
			return errors.New("AI 输出过长")
		}
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			if ended {
				break
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	if !complete {
		return errors.New("AI 连接中断，可重新生成回复")
	}
	return nil
}
